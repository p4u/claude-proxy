// Package openrouter reads OpenRouter's public model catalogue and an API
// key's credit. Routing lives in provider and proxy; this package only calls
// OpenRouter's metadata endpoints, which spend nothing.
package openrouter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/p4u/claude-proxy/internal/provider"
)

const (
	catalogueCap = 8 << 20
	keyBodyCap   = 64 << 10
	catalogueTTL = time.Hour
	maxIDBytes   = 256
	maxNameRunes = 200
)

// ErrKeyRejected is OpenRouter answering 401 or 403 to GET /v1/key.
var ErrKeyRejected = errors.New("OpenRouter rejected the API key")

// baseURL overrides provider.OpenRouterBaseURL in tests only.
var baseURL atomic.Pointer[string]

func base() string {
	if p := baseURL.Load(); p != nil {
		return *p
	}
	return provider.OpenRouterBaseURL
}

// SetBaseURLForTest points the package at a test server and clears its
// caches; restore undoes both. Exported because the ingest, webui and CLI
// tests must reach a fake OpenRouter from other packages. Not for production.
func SetBaseURLForTest(u string) (restore func()) {
	if !testing.Testing() {
		panic("openrouter: SetBaseURLForTest called outside a test")
	}
	baseURL.Store(&u)
	resetCaches()
	return func() {
		baseURL.Store(nil)
		resetCaches()
	}
}

// now is the package clock, replaced by tests.
var now = time.Now

// Redirects are refused: the key goes to openrouter.ai and nowhere else.
func noRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

var (
	catalogueClient = &http.Client{Timeout: 20 * time.Second, CheckRedirect: noRedirect}
	keyClient       = &http.Client{Timeout: 10 * time.Second, CheckRedirect: noRedirect}
)

// Model is one tool-capable catalogue entry. Prices are USD per million
// tokens, 0 when OpenRouter publishes none that parses.
type Model struct {
	ID              string  `json:"id"`
	Name            string  `json:"name"`
	ContextLength   int     `json:"context_length"`
	MaxOutput       int     `json:"max_output"`
	PromptPrice     float64 `json:"prompt_usd_per_mtok"`
	CompletionPrice float64 `json:"completion_usd_per_mtok"`
}

type catalogueCall struct {
	done chan struct{}
	list []Model
	err  error
}

var cat struct {
	mu   sync.Mutex
	list []Model
	at   time.Time
	call *catalogueCall
}

// Catalogue returns OpenRouter's tool-capable models, sorted by ID. The list
// is cached for an hour and fetched by one caller at a time; a failed refresh
// serves the last good list, and with none the error is returned.
func Catalogue(ctx context.Context) ([]Model, error) {
	cat.mu.Lock()
	if cat.list != nil && now().Sub(cat.at) < catalogueTTL {
		list := slices.Clone(cat.list)
		cat.mu.Unlock()
		return list, nil
	}
	call := cat.call
	if call == nil {
		call = &catalogueCall{done: make(chan struct{})}
		cat.call = call
		cat.mu.Unlock()
		list, err := fetchCatalogue(ctx)
		cat.mu.Lock()
		if err == nil {
			cat.list, cat.at = list, now()
		}
		call.list, call.err = cat.list, err
		if cat.call == call {
			cat.call = nil
		}
		close(call.done)
		cat.mu.Unlock()
	} else {
		cat.mu.Unlock()
		select {
		case <-call.done:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if call.list == nil {
		return nil, call.err
	}
	return slices.Clone(call.list), nil
}

func fetchCatalogue(ctx context.Context) ([]Model, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base()+"/v1/models", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := catalogueClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetching the OpenRouter catalogue: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("OpenRouter catalogue: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, catalogueCap+1))
	if err != nil {
		return nil, fmt.Errorf("reading the OpenRouter catalogue: %w", err)
	}
	if len(body) > catalogueCap {
		return nil, errors.New("the OpenRouter catalogue is larger than 8 MiB")
	}
	return parseCatalogue(body)
}

func parseCatalogue(body []byte) ([]Model, error) {
	var env struct {
		Data []json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, fmt.Errorf("OpenRouter catalogue: %w", err)
	}
	if env.Data == nil {
		return nil, errors.New("OpenRouter catalogue has no data list")
	}
	out := make([]Model, 0, len(env.Data))
	seen := make(map[string]bool, len(env.Data))
	for _, raw := range env.Data {
		if m, ok := parseEntry(raw); ok && !seen[m.ID] {
			seen[m.ID] = true
			out = append(out, m)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("OpenRouter catalogue lists no model with tool calling")
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// parseEntry type-checks one untrusted catalogue entry; ok is false for one
// that is malformed or that Claude Code could not use.
func parseEntry(raw json.RawMessage) (Model, bool) {
	var e map[string]json.RawMessage
	if json.Unmarshal(raw, &e) != nil {
		return Model{}, false
	}
	var id string
	if json.Unmarshal(e["id"], &id) != nil || !validID(id) || strings.HasSuffix(id, ":batch") {
		return Model{}, false
	}
	var params []string
	if json.Unmarshal(e["supported_parameters"], &params) != nil || !slices.Contains(params, "tools") {
		return Model{}, false
	}
	if arch, ok := e["architecture"]; ok && string(arch) != "null" {
		var a map[string]json.RawMessage
		if json.Unmarshal(arch, &a) != nil {
			return Model{}, false
		}
		if mods, ok := a["output_modalities"]; ok && string(mods) != "null" {
			var list []string
			if json.Unmarshal(mods, &list) != nil || !slices.Contains(list, "text") {
				return Model{}, false
			}
		}
	}
	m := Model{ID: id, ContextLength: intField(e["context_length"])}
	var name string
	_ = json.Unmarshal(e["name"], &name)
	if m.Name = cleanText(name, maxNameRunes); m.Name == "" {
		m.Name = id
	}
	var top map[string]json.RawMessage
	if json.Unmarshal(e["top_provider"], &top) == nil {
		m.MaxOutput = intField(top["max_completion_tokens"])
	}
	var pricing map[string]json.RawMessage
	if json.Unmarshal(e["pricing"], &pricing) == nil {
		m.PromptPrice = perMillion(pricing["prompt"])
		m.CompletionPrice = perMillion(pricing["completion"])
	}
	return m, true
}

// validID keeps IDs that are safe to store, route and print.
func validID(id string) bool {
	if id == "" || len(id) > maxIDBytes || !utf8.ValidString(id) {
		return false
	}
	for _, r := range id {
		if unicode.IsControl(r) || unicode.IsSpace(r) || unicode.Is(unicode.Cf, r) {
			return false
		}
	}
	return true
}

// cleanText drops control characters, collapses whitespace runs to one space
// and truncates to limit runes: names reach terminals, not only the browser.
func cleanText(s string, limit int) string {
	var b strings.Builder
	space := false
	for _, r := range s {
		switch {
		case unicode.IsSpace(r):
			space = b.Len() > 0
		case unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == utf8.RuneError:
		default:
			if space {
				b.WriteByte(' ')
				space = false
			}
			b.WriteRune(r)
		}
	}
	out := b.String()
	if utf8.RuneCountInString(out) > limit {
		out = strings.TrimRight(string([]rune(out)[:limit]), " ")
	}
	return out
}

func intField(raw json.RawMessage) int {
	var f float64
	if json.Unmarshal(raw, &f) != nil || f < 0 || f > math.MaxInt32 {
		return 0
	}
	return int(f)
}

// perMillion converts OpenRouter's USD-per-token string to USD per million
// tokens. Negative values (the auto router's "-1") read as unknown.
func perMillion(raw json.RawMessage) float64 {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return 0
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || v < 0 || math.IsInf(v, 0) || math.IsNaN(v) {
		return 0
	}
	return math.Round(v*1e12) / 1e6
}

// KeyInfo is what GET /v1/key reports. Amounts are USD; a nil Limit means the
// key has no spending limit. Missing or wrong-typed fields read as absent.
type KeyInfo struct {
	Usage          float64
	UsageDaily     float64
	UsageWeekly    float64
	UsageMonthly   float64
	Limit          *float64
	LimitRemaining *float64
	LimitReset     string
	IsFreeTier     bool
	ExpiresAt      time.Time
	// Provisioning is true for provisioning and management keys, which
	// cannot run inference.
	Provisioning bool
}

// CheckKey reads the key's metadata, which also proves it is accepted.
func CheckKey(ctx context.Context, key string) (KeyInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base()+"/v1/key", nil)
	if err != nil {
		return KeyInfo{}, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Accept", "application/json")
	resp, err := keyClient.Do(req)
	if err != nil {
		return KeyInfo{}, fmt.Errorf("contacting OpenRouter: %w", err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return KeyInfo{}, ErrKeyRejected
	case resp.StatusCode != http.StatusOK:
		return KeyInfo{}, fmt.Errorf("OpenRouter key check: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, keyBodyCap+1))
	if err != nil {
		return KeyInfo{}, fmt.Errorf("reading OpenRouter key info: %w", err)
	}
	if len(body) > keyBodyCap {
		return KeyInfo{}, errors.New("OpenRouter key info is larger than 64 KiB")
	}
	return parseKeyInfo(body)
}

func parseKeyInfo(body []byte) (KeyInfo, error) {
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	var d map[string]json.RawMessage
	if json.Unmarshal(body, &env) != nil || json.Unmarshal(env.Data, &d) != nil || d == nil {
		return KeyInfo{}, errors.New("OpenRouter key info has no data object")
	}
	k := KeyInfo{
		Usage:          floatField(d["usage"]),
		UsageDaily:     floatField(d["usage_daily"]),
		UsageWeekly:    floatField(d["usage_weekly"]),
		UsageMonthly:   floatField(d["usage_monthly"]),
		Limit:          optFloat(d["limit"]),
		LimitRemaining: optFloat(d["limit_remaining"]),
		IsFreeTier:     boolField(d["is_free_tier"]),
		Provisioning:   boolField(d["is_provisioning_key"]) || boolField(d["is_management_key"]),
	}
	var reset, expires string
	if json.Unmarshal(d["limit_reset"], &reset) == nil {
		k.LimitReset = cleanText(reset, 32)
	}
	if json.Unmarshal(d["expires_at"], &expires) == nil {
		if t, err := time.Parse(time.RFC3339, expires); err == nil {
			k.ExpiresAt = t
		}
	}
	return k, nil
}

func floatField(raw json.RawMessage) float64 {
	var f float64
	if json.Unmarshal(raw, &f) != nil {
		return 0
	}
	return f
}

func optFloat(raw json.RawMessage) *float64 {
	var f *float64
	if json.Unmarshal(raw, &f) != nil {
		return nil
	}
	return f
}

func boolField(raw json.RawMessage) bool {
	var b bool
	return json.Unmarshal(raw, &b) == nil && b
}

func resetCaches() {
	cat.mu.Lock()
	cat.list, cat.at, cat.call = nil, time.Time{}, nil
	cat.mu.Unlock()
	credit.mu.Lock()
	clear(credit.m)
	credit.mu.Unlock()
}
