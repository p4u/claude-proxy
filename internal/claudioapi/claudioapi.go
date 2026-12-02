// Package claudioapi implements the /v1/claudio/* HTTP endpoints for the
// claudio session manager.
//
// The entire /v1/claudio subtree is claimed locally: requests are never
// forwarded upstream, never written to request_log, and never bound to a
// credential. Requests are authenticated through the same AuthMiddleware as
// all other /v1/* traffic, so a valid user token or admin token is required
// when the proxy is configured with auth.
//
// Routes
//
//	GET /v1/claudio            — discovery ({version, capabilities})
//	GET /v1/claudio/config     — recommended Claude Code env vars
//	GET /v1/claudio/models     — augmented model catalogue
//	GET /v1/claudio/me/stats   — per-user request/token statistics
//	GET /v1/claudio/pool/health — coarse per-provider availability
//	GET /v1/claudio/session?id= — which credential serves a Claude Code session
//	POST /v1/claudio/session/switch — move a session to another credential
//	GET /v1/claudio/plugins    — plugins to load, with their env (user token only)
//	POST /v1/claudio/login/start, /login/poll — device login (no credential; login.go)
//
// Security isolation
//
//   - /session answers only for sessions recorded under the caller's own
//     identity (user token, admin, or anonymous); anything else is a 404 so
//     existence is not leaked across users. It exposes the credential's id,
//     label, provider and plan, never tokens or other secrets. /session/switch
//     is scoped the same way.
//   - /me/stats and /plugins require a non-empty, non-admin UserTokenID;
//     anonymous callers and admin tokens receive 403. /plugins carries
//     secrets: no-store, and logged without values.
//   - /pool/health exposes no credential IDs, labels, percentages or counts —
//     only a coarse status string per provider name.
//   - All caches are keyed by identity so cross-user data is impossible.
//   - A per-identity in-memory token bucket limits query rates to prevent
//     enumeration and abuse.
package claudioapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/plugins"
	"github.com/p4u/claude-proxy/internal/pool"
	"github.com/p4u/claude-proxy/internal/provider"
	"github.com/p4u/claude-proxy/internal/sessionbind"
	"github.com/p4u/claude-proxy/internal/store"
	"github.com/p4u/claude-proxy/internal/usage"
	"github.com/p4u/claude-proxy/internal/usertoken"
)

// Handler mounts all /v1/claudio/* endpoints on the provided mux.
// It holds no upstream connections and never forwards traffic.
type Handler struct {
	db  *store.DB
	cat CatalogueSource

	// sessions backs GET /v1/claudio/session; nil until SetSessions is called,
	// in which case every lookup is a 404.
	sessions *sessionbind.Registry

	// pool executes POST /v1/claudio/session/switch; nil until SetPool is
	// called, in which case every switch request is a 404.
	pool *pool.Pool

	// poolHealth cache: lastGood is only replaced on a successful refresh;
	// inFlight gates concurrent refreshes so only one query runs at a time.
	poolMu       sync.Mutex
	poolLastGood []providerHealth // last successful result (nil = never computed)
	poolCachedAt time.Time
	poolInFlight bool
	poolDone     chan struct{} // non-nil while a refresh is in flight

	// per-identity rate limiter
	rateMu   sync.Mutex
	rateBkts map[string]*bucket

	// logins backs the device login; nil (no SSO) answers both routes 404.
	logins *Logins
	// Per-IP limits of the login routes, which skip the identity bucket.
	startLimit *ipLimiter
	pollLimit  *ipLimiter
}

// CatalogueSource is the subset of the proxy.Handler interface that the
// claudio API needs: a way to read the augmented model catalogue.
type CatalogueSource interface {
	// GetCatalogue returns the augmented model entries and the time at which
	// they were last refreshed from upstream. ok is false when no catalogue
	// has been fetched yet (fresh proxy start before the first /v1/models
	// call); callers should treat an empty slice as a valid response.
	GetCatalogue() (entries []map[string]any, refreshedAt time.Time, ok bool)
}

// New creates a Handler and registers all /v1/claudio routes on mux.
//
// mux must be the same http.ServeMux that the proxy already uses so that
// /v1/claudio and /v1/claudio/ are resolved before the /v1/ catch-all.
//
// IMPORTANT: registering on the mux is NOT sufficient to prevent bypass.
// ServeMux canonicalises paths before matching, so percent-encoded slashes
// (/v1/claudio%2Fmodels), dot segments (/v1/claudio/../messages) and
// /v1/claudiox all fall through to the /v1/ catch-all.  Callers must wrap
// the mux with WrapHandler so that any raw/escaped path that starts with
// "/v1/claudio" is intercepted before ServeMux sees it.
func New(mux *http.ServeMux, db *store.DB, cat CatalogueSource) *Handler {
	h := &Handler{
		db:         db,
		cat:        cat,
		rateBkts:   make(map[string]*bucket),
		startLimit: newIPLimiter(loginStartPerMinute),
		pollLimit:  newIPLimiter(loginPollPerMinute),
	}
	// Belt-and-suspenders: also register on the mux for the plain (non-encoded)
	// case so that any path-through the guard reaches the correct handler.
	mux.Handle("/v1/claudio", h)
	mux.Handle("/v1/claudio/", h)
	return h
}

// SetSessions wires the session-to-credential registry that the proxy request
// path fills (proxy.Handler.Sessions). Without it GET /v1/claudio/session
// reports every session as unknown.
func (h *Handler) SetSessions(r *sessionbind.Registry) { h.sessions = r }

// SetPool wires the credential pool that POST /v1/claudio/session/switch asks
// to schedule a switch. Without it every switch request is a 404.
func (h *Handler) SetPool(p *pool.Pool) { h.pool = p }

// WrapHandler returns an http.Handler that intercepts ALL requests whose
// raw/escaped path starts with "/v1/claudio" BEFORE http.ServeMux sees them.
//
// This is necessary because ServeMux canonicalises paths (cleans dot segments,
// decodes percent-encoded slashes) before route matching, which causes:
//
//   - /v1/claudio%2Fmodels  — %2F is an encoded slash; ServeMux never matches
//     the /v1/claudio/ pattern and falls through to /v1/
//   - /v1/claudiox          — starts with the reserved prefix but has no
//     matching pattern; ServeMux routes it to /v1/
//   - /v1/claudio/../messages — ServeMux redirects to /v1/messages (dot-clean)
//   - //v1/claudio/config    — ServeMux redirects to /v1/claudio/config
//
// Any path whose raw/escaped form starts with "/v1/claudio" is considered
// reserved and handled locally.  The claudio ServeHTTP returns a local 404
// for unrecognised paths and rejects encoded characters and dot segments with
// 404 as well — none of these requests reach the forwarding proxy.
//
// WrapHandler must be applied to the mux BEFORE it is passed to
// proxy.AuthMiddleware so that auth still runs first.
func (h *Handler) WrapHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// EscapedPath returns RawPath when set (i.e. the path contains
		// percent-encoding), otherwise it returns Path.  This lets us see
		// the path as the client actually sent it, before any canonicalisation.
		if strings.HasPrefix(r.URL.EscapedPath(), "/v1/claudio") {
			h.ServeHTTP(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ServeHTTP dispatches to the appropriate sub-handler or returns 404/405.
//
// Raw path validation: percent-encoding in the path and dot segments are
// rejected with 404.  These are potential bypass attempts; a legitimate client
// always sends a clean ASCII path such as /v1/claudio/models.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Reject any request whose path has percent-encoding or dot segments.
	// r.URL.RawPath is only set when the path contains characters that required
	// encoding, so a non-empty RawPath means something like %2F was present.
	// Dot segments (".." or "." components) in the decoded path cover the
	// redirect-based bypass (/v1/claudio/../messages → ServeMux 301).
	if r.URL.RawPath != "" ||
		strings.Contains(r.URL.Path, "..") ||
		strings.Contains(r.URL.Path, "//") {
		writeJSON(w, http.StatusNotFound, apiError("not_found", "claudio: invalid path encoding"))
		return
	}

	// The device-login routes carry no credential (every caller would share
	// the "anon" bucket): they replace it with per-IP limits of their own.
	// Matched exactly, like the AuthMiddleware exemption.
	if r.URL.Path == loginStartPath || r.URL.Path == loginPollPath {
		h.serveLogin(w, r)
		return
	}

	// Strip trailing slash for matching (GET /v1/claudio/ == GET /v1/claudio).
	path := strings.TrimRight(r.URL.Path, "/")

	// Per-identity rate limiting (1 req/s, burst 10).
	id := identityKey(r)
	if !h.allow(id) {
		writeJSON(w, http.StatusTooManyRequests, apiError("rate_limit_error", "claudio: too many requests"))
		return
	}

	switch path {
	case "/v1/claudio":
		h.methodOnly(w, r, http.MethodGet, h.serveRoot)
	case "/v1/claudio/config":
		h.methodOnly(w, r, http.MethodGet, h.serveConfig)
	case "/v1/claudio/models":
		h.methodOnly(w, r, http.MethodGet, h.serveModels)
	case "/v1/claudio/me/stats":
		h.methodOnly(w, r, http.MethodGet, h.serveStats)
	case "/v1/claudio/pool/health":
		h.methodOnly(w, r, http.MethodGet, h.servePoolHealth)
	case "/v1/claudio/session":
		h.methodOnly(w, r, http.MethodGet, h.serveSession)
	case "/v1/claudio/session/switch":
		h.methodOnly(w, r, http.MethodPost, h.serveSessionSwitch)
	case "/v1/claudio/plugins":
		h.methodOnly(w, r, http.MethodGet, h.servePlugins)
	default:
		// Includes /v1/claudiox and any other path that starts with
		// /v1/claudio but does not match a known route.
		writeJSON(w, http.StatusNotFound, apiError("not_found", "claudio: unknown endpoint"))
	}
}

// methodOnly calls fn when the method matches, otherwise writes 405.
func (h *Handler) methodOnly(w http.ResponseWriter, r *http.Request, method string, fn http.HandlerFunc) {
	if r.Method != method {
		w.Header().Set("Allow", method)
		writeJSON(w, http.StatusMethodNotAllowed, apiError("method_not_allowed", "claudio: method not allowed"))
		return
	}
	fn(w, r)
}

// ---------------------------------------------------------------------------
// GET /v1/claudio
// ---------------------------------------------------------------------------

// rootResponse is returned by GET /v1/claudio.
type rootResponse struct {
	Version      int      `json:"version"`
	Capabilities []string `json:"capabilities"`
}

func (h *Handler) serveRoot(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, rootResponse{
		Version:      1,
		Capabilities: []string{"config", "models", "me/stats", "pool/health", "session", "session_switch", "plugins"},
	})
}

// ---------------------------------------------------------------------------
// GET /v1/claudio/config
// ---------------------------------------------------------------------------

// configResponse is returned by GET /v1/claudio/config.
type configResponse struct {
	Version           int               `json:"version"`
	Env               map[string]string `json:"env"`
	ModelsRefreshedAt *string           `json:"models_refreshed_at,omitempty"`
}

// defaultEnv is the fixed set of env vars recommended for every claudio session.
// The ANTHROPIC_DEFAULT_*_MODEL values are filled from the live catalogue.
//
// CLAUDE_CODE_AUTO_COMPACT_WINDOW is deliberately absent: Claude Code clamps it
// to the window it believes the model has (its model table, or 1M for a "[1m]"
// id), so it can never raise a window. It only hides the "model not recognized,
// 200k assumed" notice and locks /autocompact.
var defaultEnv = map[string]string{
	"CLAUDE_CODE_USE_GATEWAY":                    "1",
	"CLAUDE_CODE_ENABLE_GATEWAY_MODEL_DISCOVERY": "1",
	"CLAUDE_CODE_GATEWAY_HINT_HEADERS":           "1",
	"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC":   "1",
	"API_TIMEOUT_MS":                             "30000",
}

// modelFamilyEnvKey maps a detected family name to the env var that sets it.
var modelFamilyEnvKey = map[string]string{
	"fable":  "ANTHROPIC_DEFAULT_FABLE_MODEL",
	"opus":   "ANTHROPIC_DEFAULT_OPUS_MODEL",
	"sonnet": "ANTHROPIC_DEFAULT_SONNET_MODEL",
	"haiku":  "ANTHROPIC_DEFAULT_HAIKU_MODEL",
}

func (h *Handler) serveConfig(w http.ResponseWriter, r *http.Request) {
	env := make(map[string]string, len(defaultEnv)+4)
	for k, v := range defaultEnv {
		env[k] = v
	}

	entries, refreshedAt, ok := h.cat.GetCatalogue()
	var refreshedAtStr *string
	if ok {
		s := refreshedAt.UTC().Format(time.RFC3339)
		refreshedAtStr = &s
		// Pick the first [1m] entry per family; the catalogue is ordered so
		// that the most recently published model comes first (see augment1M
		// in models1m.go, which inserts [1m] rows before their base models,
		// preserving upstream ordering which is newest-first on Anthropic).
		for _, e := range entries {
			id, _ := e["id"].(string)
			fam := defaultFamily(id)
			if fam == "" {
				continue
			}
			envKey := modelFamilyEnvKey[fam]
			if _, already := env[envKey]; already {
				continue // keep the first (newest) entry per family
			}
			env[envKey] = id
		}
	}

	writeJSON(w, http.StatusOK, configResponse{
		Version:           1,
		Env:               env,
		ModelsRefreshedAt: refreshedAtStr,
	})
}

// defaultFamily is the family a catalogue row may be the default for: only
// an Anthropic "[1m]" row qualifies. An aliased row (claude-or-anthropic/…)
// also names a family, but is billed elsewhere.
func defaultFamily(id string) string {
	if !strings.HasSuffix(id, "[1m]") || provider.ForModel(id) != provider.Anthropic {
		return ""
	}
	return modelFamily(id)
}

// modelFamily extracts the family name (fable/opus/sonnet/haiku) from a model
// ID. The [1m] suffix is stripped before matching. Returns "" for unrecognised
// IDs.
func modelFamily(id string) string {
	base := strings.TrimSuffix(id, "[1m]")
	switch {
	case strings.Contains(base, "-fable-") || strings.Contains(base, "-mythos-"):
		return "fable"
	case strings.Contains(base, "-opus-"):
		return "opus"
	case strings.Contains(base, "-sonnet-"):
		return "sonnet"
	case strings.Contains(base, "-haiku-"):
		return "haiku"
	}
	return ""
}

// ---------------------------------------------------------------------------
// GET /v1/claudio/models
// ---------------------------------------------------------------------------

// modelEntry is one row in the models response.
type modelEntry struct {
	ID                 string `json:"id"`
	DisplayName        string `json:"display_name"`
	Provider           string `json:"provider"`
	Family             string `json:"family,omitempty"`
	MaxInputTokens     int64  `json:"max_input_tokens,omitempty"`
	RecommendedDefault bool   `json:"recommended_default"`
}

// modelsResponse is returned by GET /v1/claudio/models.
type modelsResponse struct {
	Version     int          `json:"version"`
	Data        []modelEntry `json:"data"`
	RefreshedAt *string      `json:"refreshed_at,omitempty"`
}

func (h *Handler) serveModels(w http.ResponseWriter, r *http.Request) {
	entries, refreshedAt, ok := h.cat.GetCatalogue()

	// Determine the recommended defaults (first [1m] per family).
	defaults := pickDefaults(entries)

	data := make([]modelEntry, 0, len(entries))
	for _, e := range entries {
		id, _ := e["id"].(string)
		if id == "" {
			continue
		}
		dn, _ := e["display_name"].(string)
		prov := ""
		if p := providerFromID(id); p != "" {
			prov = p
		}
		var maxIn int64
		if n, hasN := maxInputTokensEntry(e); hasN {
			maxIn = n
		}
		data = append(data, modelEntry{
			ID:                 id,
			DisplayName:        dn,
			Provider:           prov,
			Family:             modelFamily(id),
			MaxInputTokens:     maxIn,
			RecommendedDefault: defaults[id],
		})
	}

	var refreshedAtStr *string
	if ok {
		s := refreshedAt.UTC().Format(time.RFC3339)
		refreshedAtStr = &s
	}

	writeJSON(w, http.StatusOK, modelsResponse{
		Version:     1,
		Data:        data,
		RefreshedAt: refreshedAtStr,
	})
}

// pickDefaults returns the set of model IDs that are the recommended default
// for their family: the first [1m] entry per family in catalogue order.
func pickDefaults(entries []map[string]any) map[string]bool {
	seen := make(map[string]bool)
	defaults := make(map[string]bool)
	for _, e := range entries {
		id, _ := e["id"].(string)
		fam := defaultFamily(id)
		if fam == "" || seen[fam] {
			continue
		}
		seen[fam] = true
		defaults[id] = true
	}
	return defaults
}

// providerFromID returns the provider string for a model ID by delegating to
// provider.ForModel, which already handles advertised aliases (e.g.
// "claude-glm-*" → glm, "claude-gemini-*" → gemini) without duplicating
// the routing table here.
func providerFromID(id string) string {
	return string(provider.ForModel(id))
}

// maxInputTokensEntry reads max_input_tokens from a catalogue entry.
// JSON numbers decode as float64 through map[string]any.
func maxInputTokensEntry(e map[string]any) (int64, bool) {
	switch v := e["max_input_tokens"].(type) {
	case float64:
		return int64(v), true
	case int:
		return int64(v), true
	case int64:
		return v, true
	case json.Number:
		n, err := v.Int64()
		return n, err == nil
	}
	return 0, false
}

// ---------------------------------------------------------------------------
// GET /v1/claudio/me/stats
// ---------------------------------------------------------------------------

// statsResponse is returned by GET /v1/claudio/me/stats.
type statsResponse struct {
	Version  int          `json:"version"`
	UserName string       `json:"user_name"`
	Period   string       `json:"period"`
	Totals   statsTotals  `json:"totals"`
	ByModel  []statsModel `json:"by_model"`
	Limit    *limitInfo   `json:"limit,omitempty"`
}

type statsTotals struct {
	Requests      int64 `json:"requests"`
	Errors        int64 `json:"errors"`
	InputTokens   int64 `json:"input_tokens"`
	OutputTokens  int64 `json:"output_tokens"`
	CacheRead     int64 `json:"cache_read"`
	CacheCreation int64 `json:"cache_creation"`
}

type statsModel struct {
	Model         string `json:"model"`
	Requests      int64  `json:"requests"`
	Errors        int64  `json:"errors"`
	InputTokens   int64  `json:"input_tokens"`
	OutputTokens  int64  `json:"output_tokens"`
	CacheRead     int64  `json:"cache_read"`
	CacheCreation int64  `json:"cache_creation"`
}

type limitInfo struct {
	OutputTokens     int64   `json:"output_tokens"`
	WindowSeconds    int64   `json:"window_seconds"`
	UsedOutputTokens int64   `json:"used_output_tokens"`
	UsedPct          float64 `json:"used_pct"`
	Blocked          bool    `json:"blocked"`
	BlockedUntil     *string `json:"blocked_until,omitempty"`
}

// parsePeriod parses the ?period= query parameter into a time.Duration.
// Accepted values: 24h (default), 7d, 30d.
func parsePeriod(s string) (time.Duration, string, bool) {
	switch s {
	case "", "24h":
		return 24 * time.Hour, "24h", true
	case "7d":
		return 7 * 24 * time.Hour, "7d", true
	case "30d":
		return 30 * 24 * time.Hour, "30d", true
	}
	return 0, "", false
}

// ---------------------------------------------------------------------------
// GET /v1/claudio/plugins
// ---------------------------------------------------------------------------

type pluginsResponse struct {
	Plugins []pluginEntry `json:"plugins"`
}

type pluginEntry struct {
	Name        string            `json:"name"`
	Version     string            `json:"version"`
	Bundle      pluginBundle      `json:"bundle"`
	InstalledID string            `json:"installed_id"`
	Env         map[string]string `json:"env"`
}

type pluginBundle struct {
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
}

// servePlugins tells a member's claudio which plugins to load. The reply
// holds the plugins' secrets: user tokens only, never cached, never logged.
func (h *Handler) servePlugins(w http.ResponseWriter, r *http.Request) {
	id := usertoken.FromContext(r.Context())
	if id == nil || id.IsAdmin || id.UserTokenID == "" {
		writeJSON(w, http.StatusForbidden, apiError("authentication_error",
			"claudio: /plugins requires a user token identity (admin and anonymous callers not allowed)"))
		return
	}
	list, err := plugins.ListForClient(r.Context(), h.db)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, apiError("api_error", "claudio: plugins query failed"))
		return
	}
	resp := pluginsResponse{Plugins: make([]pluginEntry, 0, len(list))}
	keys := 0
	for _, p := range list {
		resp.Plugins = append(resp.Plugins, pluginEntry{
			Name:        p.Name,
			Version:     p.Version,
			Bundle:      pluginBundle{URL: p.BundleURL, SHA256: p.BundleSHA256},
			InstalledID: p.InstalledID,
			Env:         p.Env,
		})
		keys += len(p.Env)
	}
	slog.Debug("claudio plugins served", "user", id.UserName, "plugins", len(resp.Plugins), "env_keys", keys)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) serveStats(w http.ResponseWriter, r *http.Request) {
	id := usertoken.FromContext(r.Context())
	// Admin, anonymous (nil identity), or empty UserTokenID → 403.
	if id == nil || id.IsAdmin || id.UserTokenID == "" {
		writeJSON(w, http.StatusForbidden, apiError("authentication_error",
			"claudio: /me/stats requires a user token identity (admin and anonymous callers not allowed)"))
		return
	}

	period, periodStr, ok := parsePeriod(r.URL.Query().Get("period"))
	if !ok {
		writeJSON(w, http.StatusBadRequest, apiError("invalid_request_error",
			"claudio: period must be 24h, 7d, or 30d"))
		return
	}

	now := time.Now()
	since := now.Add(-period)

	totals, err := queryTotals(r.Context(), h.db, id.UserTokenID, since)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, apiError("api_error", "claudio: stats query failed"))
		return
	}

	byModel, err := queryByModel(r.Context(), h.db, id.UserTokenID, since)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, apiError("api_error", "claudio: by-model stats query failed"))
		return
	}

	resp := statsResponse{
		Version:  1,
		UserName: id.UserName,
		Period:   periodStr,
		Totals:   totals,
		ByModel:  byModel,
	}

	if usertoken.HasLimit(id.LimitOutputTokens, id.LimitWindowSeconds) {
		ls, lerr := usertoken.LimitStatus(r.Context(), h.db, id.UserTokenID,
			id.LimitOutputTokens, id.LimitWindowSeconds, now)
		if lerr == nil && ls.Active {
			li := &limitInfo{
				OutputTokens:     ls.LimitOutputTokens,
				WindowSeconds:    id.LimitWindowSeconds,
				UsedOutputTokens: ls.UsageOutputTokens,
				UsedPct:          ls.UsagePct(),
				Blocked:          ls.Blocked,
			}
			if ls.Blocked {
				s := ls.BlockedUntil.UTC().Format(time.RFC3339)
				li.BlockedUntil = &s
			}
			resp.Limit = li
		}
	}

	writeJSON(w, http.StatusOK, resp)
}

// queryTotals aggregates request_log for one user since `since`.
func queryTotals(ctx context.Context, db *store.DB, userID string, since time.Time) (statsTotals, error) {
	var t statsTotals
	err := db.QueryRowContext(ctx, `
		SELECT
			COUNT(*),
			COALESCE(SUM(CASE WHEN status_code>=400 OR status_code=-1 THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(input_tokens), 0),
			COALESCE(SUM(output_tokens), 0),
			COALESCE(SUM(cache_read_tokens), 0),
			COALESCE(SUM(cache_creation_tokens), 0)
		FROM request_log
		WHERE user_token_id=? AND ts>=?`,
		userID, since.Unix()).
		Scan(&t.Requests, &t.Errors, &t.InputTokens, &t.OutputTokens, &t.CacheRead, &t.CacheCreation)
	return t, err
}

// queryByModel aggregates request_log grouped by model for one user since `since`.
func queryByModel(ctx context.Context, db *store.DB, userID string, since time.Time) ([]statsModel, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT
			model,
			COUNT(*),
			COALESCE(SUM(CASE WHEN status_code>=400 OR status_code=-1 THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(input_tokens), 0),
			COALESCE(SUM(output_tokens), 0),
			COALESCE(SUM(cache_read_tokens), 0),
			COALESCE(SUM(cache_creation_tokens), 0)
		FROM request_log
		WHERE user_token_id=? AND ts>=?
		GROUP BY model
		ORDER BY SUM(output_tokens) DESC`,
		userID, since.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]statsModel, 0)
	for rows.Next() {
		var m statsModel
		if err := rows.Scan(&m.Model, &m.Requests, &m.Errors,
			&m.InputTokens, &m.OutputTokens, &m.CacheRead, &m.CacheCreation); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// ---------------------------------------------------------------------------
// GET /v1/claudio/pool/health
// ---------------------------------------------------------------------------

// Pool health status thresholds.
//
// These match the pool package's saturation semantics: a credential is
// saturated when either its 5-hour or 7-day usage percentage hits 100%.
// For the aggregate per-provider status, the thresholds below apply to the
// fraction of saturated active credentials:
//
//   - ok:          fewer than saturatedBusyThreshold of active creds saturated
//   - busy:        at or above saturatedBusyThreshold but not all saturated
//   - saturated:   every active credential is saturated
//   - unavailable: no active credential exists for this provider
const (
	// saturatedBusyThreshold: when ≥50% of active credentials are saturated,
	// the provider is reported as "busy" rather than "ok".
	saturatedBusyThreshold = 0.5
	// poolHealthCacheTTL is how long the health response is cached.
	poolHealthCacheTTL = 30 * time.Second
)

type providerHealth struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}

type poolHealthResponse struct {
	Version   int              `json:"version"`
	Providers []providerHealth `json:"providers"`
}

func (h *Handler) servePoolHealth(w http.ResponseWriter, r *http.Request) {
	// Fast path: return the cached result if it is fresh enough.
	h.poolMu.Lock()
	if time.Since(h.poolCachedAt) < poolHealthCacheTTL && h.poolLastGood != nil {
		cached := h.poolLastGood
		h.poolMu.Unlock()
		writeJSON(w, http.StatusOK, poolHealthResponse{Version: 1, Providers: cached})
		return
	}

	// Coalesce concurrent refreshes: only the first goroutine that sees an
	// expired cache starts a DB query; the others wait on its channel and
	// share the result.
	if h.poolInFlight {
		done := h.poolDone
		h.poolMu.Unlock()
		<-done // wait for the in-flight refresh to complete
		h.poolMu.Lock()
		cached := h.poolLastGood
		h.poolMu.Unlock()
		if cached == nil {
			writeJSON(w, http.StatusServiceUnavailable, apiError("api_error", "claudio: pool health unavailable"))
			return
		}
		writeJSON(w, http.StatusOK, poolHealthResponse{Version: 1, Providers: cached})
		return
	}
	done := make(chan struct{})
	h.poolInFlight = true
	h.poolDone = done
	h.poolMu.Unlock()

	// Compute outside the lock.
	fresh, err := h.computePoolHealth(r.Context())

	h.poolMu.Lock()
	h.poolInFlight = false
	close(done) // wake any waiters
	h.poolDone = nil
	if err == nil {
		// Only replace the last-good cache on a fully successful query.
		h.poolLastGood = fresh
		h.poolCachedAt = time.Now()
	}
	result := h.poolLastGood
	h.poolMu.Unlock()

	if result == nil {
		writeJSON(w, http.StatusServiceUnavailable, apiError("api_error", "claudio: pool health unavailable"))
		return
	}
	writeJSON(w, http.StatusOK, poolHealthResponse{Version: 1, Providers: result})
}

// computePoolHealth queries the DB for per-provider credential health using
// the same saturation signals the pool uses (latest usage_history entry per
// credential). Only provider names are exposed; credential IDs, labels,
// emails and raw percentages are not included in the result.
//
// A "limited" credential (429-blocked by upstream) is always counted as
// saturated when its retry_after deadline is in the future, regardless of
// its usage_history snapshot.  Absent snapshots (COALESCE → 0) do NOT
// imply health for limited credentials.
//
// Returns a non-nil error if the DB query fails or rows.Err() is set; in
// that case the caller must NOT update the cache.
func (h *Handler) computePoolHealth(ctx context.Context) ([]providerHealth, error) {
	// For each well-known provider, count active credentials and how many are
	// saturated according to their most recent usage_history snapshot.
	type provStats struct {
		active    int
		saturated int
	}
	stats := make(map[provider.ID]*provStats)
	for _, p := range provider.All() {
		stats[p.ID] = &provStats{}
	}

	now := time.Now().Unix()
	rows, err := h.db.QueryContext(ctx, `
		SELECT c.provider,
		       c.status,
		       c.retry_after,
		       COALESCE(u.five_hour_pct, 0),
		       COALESCE(u.seven_day_pct, 0)
		FROM credentials c
		LEFT JOIN usage_history u
		  ON u.credential_id = c.id
		  AND u.captured_at = (
		        SELECT MAX(captured_at) FROM usage_history WHERE credential_id = c.id
		      )
		WHERE c.status IN ('active', 'limited')`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			provID       provider.ID
			credStatus   string
			retryAfter   *int64
			fhPct, sdPct float64
		)
		if err := rows.Scan(&provID, &credStatus, &retryAfter, &fhPct, &sdPct); err != nil {
			return nil, err
		}
		ps := stats[provID]
		if ps == nil {
			continue
		}
		ps.active++
		// A limited credential whose retry deadline is still in the future is
		// always saturated — absent snapshots never imply health.
		if credStatus == "limited" && (retryAfter == nil || *retryAfter > now) {
			ps.saturated++
			continue
		}
		if pool.Saturated(fhPct, sdPct) {
			ps.saturated++
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	out := make([]providerHealth, 0, len(provider.All()))
	for _, p := range provider.All() {
		ps := stats[p.ID]
		var status string
		switch {
		case ps == nil || ps.active == 0:
			status = "unavailable"
		case ps.saturated == ps.active:
			status = "saturated"
		case float64(ps.saturated)/float64(ps.active) >= saturatedBusyThreshold:
			status = "busy"
		default:
			status = "ok"
		}
		out = append(out, providerHealth{Name: string(p.ID), Status: status})
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// GET /v1/claudio/session?id=<claude_session_id>
// ---------------------------------------------------------------------------

type sessionCredential struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Provider string `json:"provider"`
	Plan     string `json:"plan"`
}

// sessionUtilization is the credential's latest stored usage snapshot (the
// same usage_history row the pool uses for saturation), in percent of each
// quota window. Only present for providers that report utilization.
type sessionUtilization struct {
	FiveHourPct float64 `json:"five_hour_pct"`
	SevenDayPct float64 `json:"seven_day_pct"`
	CapturedAt  string  `json:"captured_at"`
}

type sessionResponse struct {
	SessionID   string              `json:"session_id"`
	Credential  sessionCredential   `json:"credential"`
	BoundAt     string              `json:"bound_at"`
	LastSeen    string              `json:"last_seen"`
	SwitchedAt  *string             `json:"switched_at,omitempty"`
	Utilization *sessionUtilization `json:"utilization,omitempty"`
}

func (h *Handler) serveSession(w http.ResponseWriter, r *http.Request) {
	sid := r.URL.Query().Get("id")
	if !sessionbind.ValidID(sid) {
		writeJSON(w, http.StatusBadRequest, apiError("invalid_request_error",
			"claudio: id must be a Claude Code session id (8-64 chars of [0-9A-Za-z_-])"))
		return
	}

	owner := sessionbind.OwnerKey(usertoken.FromContext(r.Context()))
	b, ok := h.sessions.Lookup(owner, sid)
	if !ok {
		writeJSON(w, http.StatusNotFound, apiError("not_found", "claudio: unknown session"))
		return
	}

	c, err := creds.Get(r.Context(), h.db, b.CredentialID)
	if err != nil {
		if errors.Is(err, creds.ErrNotFound) {
			// The credential was deleted since the binding was recorded.
			writeJSON(w, http.StatusNotFound, apiError("not_found", "claudio: unknown session"))
			return
		}
		writeJSON(w, http.StatusInternalServerError, apiError("api_error", "claudio: credential lookup failed"))
		return
	}

	prov := provider.Get(c.Provider)
	resp := sessionResponse{
		SessionID:  sid,
		Credential: credentialView(c),
		BoundAt:    b.BoundAt.UTC().Format(time.RFC3339),
		LastSeen:   b.LastSeen.UTC().Format(time.RFC3339),
	}
	if !b.SwitchedAt.IsZero() {
		s := b.SwitchedAt.UTC().Format(time.RFC3339)
		resp.SwitchedAt = &s
	}
	if prov.PollsUsage {
		// Best effort: a missing snapshot or a failed read just omits the field.
		if snap, serr := usage.LastSnapshot(r.Context(), h.db, c.ID); serr == nil && snap != nil {
			resp.Utilization = &sessionUtilization{
				FiveHourPct: snap.FiveHourPct,
				SevenDayPct: snap.SevenDayPct,
				CapturedAt:  snap.CapturedAt.UTC().Format(time.RFC3339),
			}
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

// credentialView is the public face of a credential: no tokens, no secrets.
func credentialView(c *creds.Credential) sessionCredential {
	label := c.Label
	if label == "" {
		label = c.SubscriptionType
	}
	if label == "" {
		label = c.ID
	}
	return sessionCredential{
		ID:       c.ID,
		Label:    label,
		Provider: string(provider.Get(c.Provider).ID),
		Plan:     c.SubscriptionType,
	}
}

// ---------------------------------------------------------------------------
// POST /v1/claudio/session/switch  {"id":"<claude_session_id>"}
// ---------------------------------------------------------------------------

// maxSwitchBody bounds the request body; a valid one is under 100 bytes.
const maxSwitchBody = 4 << 10

type switchRequest struct {
	ID string `json:"id"`
}

// switchResponse is the 202 body. To is null when the destination cannot be
// determined yet; State is always "pending" — the move happens on the
// session's next request (see pool.RequestSwitch).
type switchResponse struct {
	SessionID string             `json:"session_id"`
	From      sessionCredential  `json:"from"`
	To        *sessionCredential `json:"to"`
	State     string             `json:"state"`
}

// serveSessionSwitch schedules a user-requested move of a session to another
// credential, picked by the pool's normal rules with the current one
// excluded. Nothing moves until the session's next request, which drains the
// old credential's in-flight requests first and then carries
// X-Router-Rebalance: switched. Repeating the call while the plan is pending
// returns the same plan.
func (h *Handler) serveSessionSwitch(w http.ResponseWriter, r *http.Request) {
	var req switchRequest
	body, err := io.ReadAll(io.LimitReader(r.Body, maxSwitchBody+1))
	if err != nil || len(body) > maxSwitchBody || json.Unmarshal(body, &req) != nil || !sessionbind.ValidID(req.ID) {
		writeJSON(w, http.StatusBadRequest, apiError("invalid_request_error",
			`claudio: body must be {"id":"<claude session id>"} (8-64 chars of [0-9A-Za-z_-])`))
		return
	}
	notFound := func() {
		writeJSON(w, http.StatusNotFound, apiError("not_found", "claudio: unknown session"))
	}

	owner := sessionbind.OwnerKey(usertoken.FromContext(r.Context()))
	b, ok := h.sessions.Lookup(owner, req.ID)
	if !ok || h.pool == nil || b.Route.ConvID == "" {
		notFound()
		return
	}
	// Same answer as GET /session when the recorded credential was deleted.
	if _, err := creds.Get(r.Context(), h.db, b.CredentialID); err != nil {
		if errors.Is(err, creds.ErrNotFound) {
			notFound()
			return
		}
		writeJSON(w, http.StatusInternalServerError, apiError("api_error", "claudio: credential lookup failed"))
		return
	}

	plan, err := h.pool.RequestSwitch(r.Context(), b.Route.ConvID, b.Route.Provider, b.Route.Scope, b.Route.Allowed)
	switch {
	case errors.Is(err, pool.ErrNotBound):
		notFound()
		return
	case errors.Is(err, pool.ErrNoAlternative):
		writeJSON(w, http.StatusConflict, apiError("no_alternative",
			"claudio: no other eligible credential can serve this session"))
		return
	case errors.Is(err, pool.ErrAccountBound):
		writeJSON(w, http.StatusConflict, apiError("no_alternative",
			"claudio: this session uses account-scoped resources and must keep its credential"))
		return
	case err != nil:
		writeJSON(w, http.StatusInternalServerError, apiError("api_error", "claudio: switch failed"))
		return
	}
	resp := switchResponse{SessionID: req.ID, From: credentialView(plan.From), State: "pending"}
	if plan.To != nil {
		to := credentialView(plan.To)
		resp.To = &to
	}
	writeJSON(w, http.StatusAccepted, resp)
}

// ---------------------------------------------------------------------------
// Rate limiting
// ---------------------------------------------------------------------------

// bucket is a simple token-bucket rate limiter. Each identity gets 10 tokens
// initially and refills at 1 token per second, capped at 10.
type bucket struct {
	mu     sync.Mutex
	tokens float64
	last   time.Time
}

const (
	ratePerSecond = 1.0
	rateBurst     = 10.0
)

func (b *bucket) take() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := time.Now()
	elapsed := now.Sub(b.last).Seconds()
	b.last = now
	b.tokens = min(rateBurst, b.tokens+elapsed*ratePerSecond)
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// allow reports whether the identity is within its rate limit.
func (h *Handler) allow(key string) bool {
	h.rateMu.Lock()
	b, ok := h.rateBkts[key]
	if !ok {
		b = &bucket{tokens: rateBurst, last: time.Now()}
		h.rateBkts[key] = b
	}
	h.rateMu.Unlock()
	return b.take()
}

// identityKey returns a stable string identifying the caller.
func identityKey(r *http.Request) string {
	id := usertoken.FromContext(r.Context())
	if id == nil {
		return "anon"
	}
	if id.IsAdmin {
		return "admin"
	}
	if id.UserTokenID != "" {
		return "user:" + id.UserTokenID
	}
	return "anon"
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

// apiError returns a JSON error envelope in the Anthropic style.
func apiError(errType, msg string) map[string]any {
	return map[string]any{
		"type": "error",
		"error": map[string]any{
			"type":    errType,
			"message": msg,
		},
	}
}

// writeJSON encodes v as JSON and writes it with the given status code.
func writeJSON(w http.ResponseWriter, status int, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		http.Error(w, `{"type":"error","error":{"type":"api_error","message":"json marshal failed"}}`,
			http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}
