// Package boundless reads the Boundless inference API's model catalogue and a
// key's plan allowance and credit. Routing lives in provider and proxy; this
// package only calls Boundless's metadata endpoints, which spend nothing.
package boundless

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/p4u/claude-proxy/internal/modelmeta"
	"github.com/p4u/claude-proxy/internal/provider"
)

const (
	catalogueCap = 1 << 20
	creditsCap   = 64 << 10
	// catalogueTTL covers "Load models" followed by "Add" in the browser.
	catalogueTTL = 10 * time.Minute
	// lastGoodTTL bounds how long a failed refresh serves a key's old list.
	lastGoodTTL      = time.Hour
	maxCatalogueKeys = 16
	maxModels        = 1000
	maxTextRunes     = 64
)

// ErrKeyRejected is Boundless answering 401 or 403 to a metadata request.
var ErrKeyRejected = errors.New("the API key was rejected by Boundless")

// baseURL overrides provider.BoundlessBaseURL in tests only.
var baseURL atomic.Pointer[string]

func base() string {
	if p := baseURL.Load(); p != nil {
		return *p
	}
	return provider.BoundlessBaseURL
}

// SetBaseURLForTest points the package at a test server and clears its
// caches; restore undoes both. Exported because the ingest, webui, proxy and
// CLI tests must reach a fake Boundless from other packages. Not for
// production: it moves where the API key is sent.
func SetBaseURLForTest(u string) (restore func()) {
	if !testing.Testing() {
		panic("boundless: SetBaseURLForTest called outside a test")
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

// Redirects are refused: the key goes to the inference API and nowhere else.
func noRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

var (
	catalogueClient = &http.Client{Timeout: 20 * time.Second, CheckRedirect: noRedirect}
	creditsClient   = &http.Client{Timeout: 10 * time.Second, CheckRedirect: noRedirect}
)

// Model is one zero-retention, tool-calling catalogue entry, in the shape of
// openrouter.Model so one picker reads both. Boundless publishes no display
// name or output cap: Name is the ID and MaxOutput 0. ContextLength is 0 when
// unknown. Prices are USD per million tokens, 0 when absent.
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

// catalogueEntry is one key's cached list. started orders eviction.
type catalogueEntry struct {
	list    []Model
	at      time.Time
	started time.Time
	call    *catalogueCall
}

var cat = struct {
	mu sync.Mutex
	m  map[[32]byte]*catalogueEntry
}{m: map[[32]byte]*catalogueEntry{}}

// Catalogue returns the models key may select, sorted by ID. Lists are cached
// ten minutes per SHA-256 of the key, for at most 16 keys, with one fetch in
// flight per key. A rejected key loses its entry; any other failure serves
// the key's last good list while it is under an hour old.
func Catalogue(ctx context.Context, key string) ([]Model, error) {
	h := sha256.Sum256([]byte(key))
	cat.mu.Lock()
	e := cat.m[h]
	if e != nil && e.list != nil && now().Sub(e.at) < catalogueTTL {
		list := slices.Clone(e.list)
		cat.mu.Unlock()
		return list, nil
	}
	if e == nil {
		if len(cat.m) >= maxCatalogueKeys {
			evictOldestCatalogueLocked()
		}
		e = &catalogueEntry{}
		cat.m[h] = e
	}
	call := e.call
	if call == nil {
		call = &catalogueCall{done: make(chan struct{})}
		e.call, e.started = call, now()
		cat.mu.Unlock()
		list, err := fetchCatalogue(ctx, key)
		cat.mu.Lock()
		switch {
		case err == nil:
			e.list, e.at = list, now()
			call.list = list
		case errors.Is(err, ErrKeyRejected):
			if cat.m[h] == e {
				delete(cat.m, h)
			}
			call.err = err
		default:
			if e.list != nil && now().Sub(e.at) < lastGoodTTL {
				call.list = e.list
			}
			call.err = err
		}
		if e.call == call {
			e.call = nil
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

func evictOldestCatalogueLocked() {
	var oldest [32]byte
	var at time.Time
	found := false
	for h, e := range cat.m {
		if !found || e.started.Before(at) {
			oldest, at, found = h, e.started, true
		}
	}
	delete(cat.m, oldest)
}

func fetchCatalogue(ctx context.Context, key string) ([]Model, error) {
	body, err := get(ctx, catalogueClient, "/v1/model/info", key, catalogueCap)
	if err != nil {
		return nil, err
	}
	return parseCatalogue(body)
}

// get sends an authenticated GET to the inference API and reads at most
// limit bytes. 401 and 403 are ErrKeyRejected; other non-200s name the status.
func get(ctx context.Context, client *http.Client, path, key string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base()+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("contacting Boundless: %w", err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return nil, ErrKeyRejected
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("unexpected HTTP %d from Boundless %s", resp.StatusCode, path)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("reading Boundless %s: %w", path, err)
	}
	if int64(len(body)) > limit {
		return nil, fmt.Errorf("the Boundless %s answer is larger than %s", path, sizeName(limit))
	}
	return body, nil
}

func sizeName(n int64) string {
	if n >= 1<<20 {
		return fmt.Sprintf("%d MiB", n>>20)
	}
	return fmt.Sprintf("%d KiB", n>>10)
}

func parseCatalogue(body []byte) ([]Model, error) {
	var env struct {
		Data []json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, fmt.Errorf("the Boundless catalogue is not valid JSON: %w", err)
	}
	if env.Data == nil {
		return nil, errors.New("the Boundless catalogue has no data list")
	}
	kept := make([]Model, 0, min(len(env.Data), maxModels))
	seen := make(map[string]bool, len(env.Data))
	for _, raw := range env.Data {
		if len(kept) == maxModels {
			break
		}
		if m, ok := parseEntry(raw); ok && !seen[m.ID] {
			seen[m.ID] = true
			kept = append(kept, m)
		}
	}
	// Boundless lists some models twice, bare and namespaced
	// (glm-5.3-flash = z-ai/glm-5.3-flash); the bare alias is dropped.
	tails := make(map[string]bool, len(kept))
	for _, m := range kept {
		if i := strings.LastIndexByte(m.ID, '/'); i >= 0 {
			tails[strings.ToLower(m.ID[i+1:])] = true
		}
	}
	out := kept[:0]
	for _, m := range kept {
		if !strings.Contains(m.ID, "/") && tails[strings.ToLower(m.ID)] {
			continue
		}
		out = append(out, m)
	}
	if len(out) == 0 {
		return nil, errors.New("the Boundless catalogue lists no zero-retention model with tool calling")
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// parseEntry type-checks one untrusted /v1/model/info entry; ok is false for
// one that is malformed, retains data, cannot call tools, or carries a name
// the proxy reserves.
func parseEntry(raw json.RawMessage) (Model, bool) {
	var e map[string]json.RawMessage
	if json.Unmarshal(raw, &e) != nil {
		return Model{}, false
	}
	var id string
	if json.Unmarshal(e["model_name"], &id) != nil || !modelmeta.ValidID(id) {
		return Model{}, false
	}
	low := strings.ToLower(id)
	if strings.HasSuffix(low, "[1m]") || strings.HasPrefix(low, provider.Get(provider.Boundless).AdvertisePrefix) {
		return Model{}, false
	}
	var info map[string]json.RawMessage
	if json.Unmarshal(e["model_info"], &info) != nil {
		return Model{}, false
	}
	var retention string
	var tools bool
	if json.Unmarshal(info["data_retention"], &retention) != nil || retention != "zdr" ||
		json.Unmarshal(info["supports_function_calling"], &tools) != nil || !tools {
		return Model{}, false
	}
	return Model{
		ID:              id,
		Name:            id,
		ContextLength:   positiveInt(info["max_input_tokens"]),
		PromptPrice:     perMillion(info["input_cost_per_token"]),
		CompletionPrice: perMillion(info["output_cost_per_token"]),
	}, true
}

// positiveInt reads a positive JSON number, 0 otherwise: an unknown window is
// never guessed.
func positiveInt(raw json.RawMessage) int {
	var f float64
	if json.Unmarshal(raw, &f) != nil || f <= 0 || f > math.MaxInt32 {
		return 0
	}
	return int(f)
}

// perMillion converts a USD-per-token JSON number to USD per million tokens;
// absent, negative or non-number prices read as 0 (unknown).
func perMillion(raw json.RawMessage) float64 {
	var v float64
	if json.Unmarshal(raw, &v) != nil || v < 0 {
		return 0
	}
	return math.Round(v*1e12) / 1e6
}

// Plan is the team plan a key draws on, in USD.
type Plan struct {
	Name      string
	Allowance float64
	Used      float64
	Left      float64
	Percent   float64
	PeriodEnd time.Time // zero when absent or unparseable
	Status    string
}

// Credits is what GET /v1/credits reports, in USD. KeyLimit is nil for a key
// without a spending limit; Plan is nil without a plan whose allowance is a
// positive number. Missing or non-number amounts read as 0.
type Credits struct {
	Balance  float64
	KeyLimit *float64
	KeySpent float64
	Plan     *Plan
}

// CheckKey reads the key's credits, which also proves it is accepted.
func CheckKey(ctx context.Context, key string) (Credits, error) {
	body, err := get(ctx, creditsClient, "/v1/credits", key, creditsCap)
	if err != nil {
		return Credits{}, err
	}
	return parseCredits(body)
}

func parseCredits(body []byte) (Credits, error) {
	var d map[string]json.RawMessage
	if json.Unmarshal(body, &d) != nil || d == nil {
		return Credits{}, errors.New("the Boundless credits answer is not a JSON object")
	}
	c := Credits{Balance: number(d["balance"])}
	var key map[string]json.RawMessage
	if json.Unmarshal(d["key"], &key) == nil {
		c.KeyLimit = optNumber(key["limit"])
		c.KeySpent = number(key["spent"])
	}
	var plan map[string]json.RawMessage
	if json.Unmarshal(d["plan"], &plan) == nil && number(plan["allowance"]) > 0 {
		p := &Plan{
			Name:      modelmeta.CleanText(text(plan["name"]), maxTextRunes),
			Allowance: number(plan["allowance"]),
			Used:      number(plan["used"]),
			Left:      number(plan["left"]),
			Percent:   number(plan["percent"]),
			Status:    modelmeta.CleanText(text(plan["status"]), maxTextRunes),
		}
		if t, err := time.Parse(time.RFC3339, text(plan["period_end"])); err == nil {
			p.PeriodEnd = t
		}
		c.Plan = p
	}
	return c, nil
}

func number(raw json.RawMessage) float64 {
	var f float64
	if json.Unmarshal(raw, &f) != nil {
		return 0
	}
	return f
}

func optNumber(raw json.RawMessage) *float64 {
	var f *float64
	if json.Unmarshal(raw, &f) != nil {
		return nil
	}
	return f
}

func text(raw json.RawMessage) string {
	var s string
	_ = json.Unmarshal(raw, &s)
	return s
}

func resetCaches() {
	cat.mu.Lock()
	clear(cat.m)
	cat.mu.Unlock()
	credit.mu.Lock()
	clear(credit.m)
	credit.mu.Unlock()
}
