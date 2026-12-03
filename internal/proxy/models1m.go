package proxy

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/p4u/claude-proxy/internal/codexgateway"
	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/pool"
	"github.com/p4u/claude-proxy/internal/provider"
)

// Claude Code's gateway model discovery (CLAUDE_CODE_ENABLE_GATEWAY_MODEL_DISCOVERY=1)
// issues GET /v1/models at startup and reads only `id` and `display_name` per
// entry — context-window sizes are pinned client-side per model ID, and the 1M
// window is selected with the client-side "[1m]" alias suffix. Anthropic's
// /v1/models never lists those variants, so the proxy appends "<id>[1m]"
// entries for 1M-capable models, making them selectable in the /model picker
// without per-client env overrides.

// The "[1m]" suffix matters even for models that are natively 1M upstream. In
// gateway mode Claude Code (verified on 2.1.259 and 2.1.280) trusts a bare
// model ID's 1M catalog window only when its baked-in catalog marks the model
// native-1M on every third-party cloud; otherwise it "believes" 200K and
// auto-compacts there. Fable 5.1, Opus 5 and Opus 5.5 are not so marked, so
// without a "[1m]" row a gateway user of any of them gets a 200K session. The
// suffix short-circuits that check — and it does so for model IDs the client
// has never heard of, which is what makes discovery of a brand-new model work
// on a client that predates it.
//
// Which models qualify is read from the upstream catalogue itself:
// Anthropic's /v1/models publishes max_input_tokens per entry (1000000 for
// every 1M-capable model, 200000 otherwise), so a model released tomorrow
// gets its "[1m]" row without a proxy release. See entry1M.
const oneMillionInputTokens = 1_000_000

// oneMillionModels is the fallback list used only for entries whose upstream
// does not publish max_input_tokens — older Anthropic deployments and custom
// Anthropic hosts. Dated snapshot IDs are matched by prefix (e.g.
// "claude-sonnet-4-6-20260101"). It is a safety net, not the source of truth;
// new models do not need to be added here.
var oneMillionModels = []string{
	"claude-fable-5-1",
	"claude-fable-5",
	"claude-mythos-5-1",
	"claude-mythos-5",
	"claude-opus-5",
	"claude-opus-4-8",
	"claude-opus-4-7",
	"claude-opus-4-6",
	"claude-sonnet-5",
	"claude-sonnet-4-6",
}

// gatewayPickerHidden lists Anthropic models Claude Code's /model picker
// cannot reach through a gateway, even though this proxy advertises them.
//
// The client filters gateway-discovered models twice (verified against the
// Claude Code 2.1.259 binary): entries whose ID its bundled model catalog
// recognises by EXACT match are dropped, on the assumption that a built-in
// picker row already covers them — only unrecognised IDs (Fable, "[1m]"
// variants, this proxy's prefixed aliases) survive. But in gateway mode the
// built-in rows resolve through the catalog's per-provider alias table, and
// that table pins gateway users to OLDER models:
//
//	aliases.opus:   { default: "claude-opus-5",   per_provider: { gateway: "claude-opus-4-7" } }
//	aliases.sonnet: { default: "claude-sonnet-5", per_provider: { gateway: "claude-sonnet-4-6" } }
//
// So the picker's "Opus" row — labelled "Opus 5" — silently selects
// claude-opus-4-7, and the real claude-opus-5 is unreachable: its gateway row
// is deduplicated away and no built-in row resolves to it. For these IDs the
// proxy therefore advertises an extra "<id>-gw" row: the suffix defeats the
// exact-match dedup so the row reaches the picker, and rewriteModel strips it
// again before the request goes upstream (stripPickerAlias). Models reachable
// through an honest built-in row (Haiku, the legacy Opus 4.x rows) are not
// listed — an alias row would only duplicate them.
//
// Unlike the "[1m]" rows, this list cannot be derived from the upstream
// catalogue: whether a bare ID is deduplicated depends on the CLIENT's baked-in
// model list, which /v1/models says nothing about. It only needs an entry for a
// model whose family alias the client pins to an older ID (as of 2.1.280,
// opus -> claude-opus-4-7 and sonnet -> claude-sonnet-4-6); a 1M model is in any
// case already reachable through its "[1m]" row, so a missing entry here costs
// the 200K variant, never the model.
var gatewayPickerHidden = []string{
	"claude-opus-5",
	"claude-opus-5-5",
	"claude-sonnet-5",
}

// gatewayPickerSuffix marks a picker-alias row. Chosen to be meaningless to
// every upstream so it can never collide with a real model ID the proxy would
// then mangle; stripPickerAlias additionally requires the remaining stem to be
// in gatewayPickerHidden before stripping.
const gatewayPickerSuffix = "-gw"

const modelsCacheTTL = 5 * time.Minute

func has1MVariant(id string) bool {
	for _, m := range oneMillionModels {
		if id == m || strings.HasPrefix(id, m+"-2") {
			return true
		}
	}
	return false
}

// entry1M reports whether a /v1/models entry deserves a "[1m]" row.
//
// The upstream's own max_input_tokens is authoritative when present, so no
// hand-maintained list has to be updated when Anthropic ships a model. A
// declared window of 1M means either a natively-1M model or one that reaches
// 1M through the context-1m beta (Sonnet 4.5 reports 1000000 for that reason);
// both are served correctly by the "[1m]" row, which is the only way a gateway
// client is willing to believe a window above 200K. Entries without the field
// fall back to oneMillionModels.
func entry1M(e map[string]any) bool {
	id, _ := e["id"].(string)
	if id == "" {
		return false
	}
	if n, ok := maxInputTokens(e); ok {
		return n >= oneMillionInputTokens
	}
	return has1MVariant(id)
}

// maxInputTokens reads the entry's declared input window. JSON numbers decode
// as float64 through map[string]any, but a json.Number or an integer-typed
// value can arrive from other call paths, so all three are accepted.
func maxInputTokens(e map[string]any) (int64, bool) {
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

// pickerHidden reports whether id may carry a "-gw" alias; dated snapshots
// (e.g. "claude-opus-5-20260825") match their base entry so stripPickerAlias
// can undo one wherever a client learned it. Only exact matches actually NEED
// the alias — the client's dedup is exact, so dated IDs already reach the
// picker — which is why addPickerAliases uses pickerHiddenExact instead.
func pickerHidden(id string) bool {
	for _, m := range gatewayPickerHidden {
		if id == m || strings.HasPrefix(id, m+"-2") {
			return true
		}
	}
	return false
}

func pickerHiddenExact(id string) bool {
	return slices.Contains(gatewayPickerHidden, id)
}

// stripPickerAlias undoes the "-gw" picker alias before a model name goes
// upstream. Only IDs this proxy itself advertises are stripped — the stem must
// be a pickerHidden model — so a genuine upstream model whose name happens to
// end in "-gw" can never be mangled.
func stripPickerAlias(model string) string {
	base, found := strings.CutSuffix(model, gatewayPickerSuffix)
	if !found || !pickerHidden(base) {
		return model
	}
	return base
}

// addPickerAliases inserts a "<id>-gw" row after each hidden model so the
// /model picker can reach it (see gatewayPickerHidden). The display name is
// kept as-is: the alias row is the only one of the pair the client shows, and
// it delivers exactly the model the name claims.
func addPickerAliases(entries []map[string]any) []map[string]any {
	existing := make(map[string]bool, len(entries))
	for _, e := range entries {
		if id, ok := e["id"].(string); ok {
			existing[id] = true
		}
	}
	out := make([]map[string]any, 0, len(entries)+len(gatewayPickerHidden))
	for _, e := range entries {
		out = append(out, e)
		id, ok := e["id"].(string)
		if ok && pickerHiddenExact(id) && !existing[id+gatewayPickerSuffix] {
			alias := maps.Clone(e)
			alias["id"] = id + gatewayPickerSuffix
			out = append(out, alias)
		}
	}
	return out
}

// parseModelEntries extracts the "data" array from a /v1/models response.
// Returns ok=false when the body is not a models envelope.
func parseModelEntries(raw []byte) ([]map[string]any, bool) {
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, false
	}
	data, present := envelope["data"]
	if !present {
		return nil, false
	}
	var entries []map[string]any
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, false
	}
	return entries, true
}

// augment1M returns entries with "[1m]" picker rows inserted.
//
// The variant goes BEFORE its base model: Claude Code's /model picker collapses
// long gateway lists behind a "+N models" tail, and models without a built-in
// picker row (e.g. Fable) are only reachable through these gateway rows — so
// putting the 1M variant first makes it the visible, default pick instead of
// the 200K bare entry.
func augment1M(entries []map[string]any) []map[string]any {
	existing := make(map[string]bool, len(entries))
	for _, e := range entries {
		if id, ok := e["id"].(string); ok {
			existing[id] = true
		}
	}

	out := make([]map[string]any, 0, len(entries)*2)
	for _, e := range entries {
		id, ok := e["id"].(string)
		if ok && entry1M(e) && !existing[id+"[1m]"] {
			variant := maps.Clone(e)
			variant["id"] = id + "[1m]"
			if dn, ok := e["display_name"].(string); ok {
				variant["display_name"] = dn + " (1M context)"
			}
			out = append(out, variant)
		}
		out = append(out, e)
	}
	return out
}

// enrichFromSidecar fills display names and context sizes into a sidecar
// provider's catalogue entries from the sidecar's model definitions. Entries
// that already carry a value keep it; a failed lookup changes nothing.
func (h *Handler) enrichFromSidecar(ctx context.Context, p provider.Provider, entries []map[string]any) []map[string]any {
	if h.Sidecar == nil {
		return entries
	}
	ch, ok := codexgateway.ChannelFor(p.ID)
	if !ok {
		return entries
	}
	defs, err := h.Sidecar.ModelDefinitions(ctx, ch)
	if err != nil || len(defs) == 0 {
		return entries
	}
	out := make([]map[string]any, 0, len(entries))
	for _, e := range entries {
		id, _ := e["id"].(string)
		def, found := defs[id]
		if !found {
			out = append(out, e)
			continue
		}
		e = maps.Clone(e)
		if name, _ := e["display_name"].(string); name == "" && def.DisplayName != "" {
			e["display_name"] = def.DisplayName
		}
		if _, has := maxInputTokens(e); !has && def.ContextLength > 0 {
			e["max_input_tokens"] = def.ContextLength
		}
		out = append(out, e)
	}
	return out
}

// filterUnoffered drops the sidecar catalogue entries that the upstream offers
// to none of the provider's signed-in accounts (see
// codexgateway.AvailableModels), so the picker does not offer a model that can
// only 404 — Gemini 4 Argon on an AI Pro account. The account list follows the
// subscription: once an account gains a model it is advertised again.
//
// It fails open. Without a sidecar client, without a known account list, or
// when the filter would leave nothing (more likely an ID scheme change than an
// account that serves no models at all), the catalogue passes unchanged.
func (h *Handler) filterUnoffered(ctx context.Context, p provider.Provider, entries []map[string]any) []map[string]any {
	if h.Sidecar == nil || len(entries) == 0 {
		return entries
	}
	ch, ok := codexgateway.ChannelFor(p.ID)
	if !ok {
		return entries
	}
	offered, known := h.Sidecar.AvailableModels(ctx, ch)
	if !known {
		return entries
	}
	out := make([]map[string]any, 0, len(entries))
	var dropped []string
	for _, e := range entries {
		id, _ := e["id"].(string)
		if offered[id] {
			out = append(out, e)
		} else {
			dropped = append(dropped, id)
		}
	}
	if len(out) == 0 {
		h.log.Warn("models: no catalogue entry is offered to any account, keeping the full catalogue",
			"provider", string(p.ID), "models", len(entries))
		return entries
	}
	if len(dropped) > 0 {
		h.log.Info("models: omitting models no account is offered",
			"provider", string(p.ID), "models", dropped)
	}
	return out
}

// filterCatalog keeps only the entries this provider can actually serve, and
// fills in its default context window where the upstream publishes none.
//
// It matters for the providers that share the CLIProxyAPI sidecar: its model
// list is the union of every signed-in account, so without CatalogOwner the
// Codex rows would include Antigravity's catalogue and vice versa — including
// Antigravity's claude-* and gpt-oss-* models, which would collide with the
// Anthropic and Codex routes. Providers without a CatalogOwner pass through
// untouched. Entries are cloned before the context default is written, since
// the caller may reuse the upstream slice.
func filterCatalog(entries []map[string]any, p provider.Provider) []map[string]any {
	if p.CatalogOwner == "" && len(p.CatalogExclude) == 0 && p.DefaultMaxInputTokens == 0 &&
		p.CatalogTask == "" && len(p.ContextWindows) == 0 {
		return entries
	}
	out := make([]map[string]any, 0, len(entries))
	for _, e := range entries {
		id, _ := e["id"].(string)
		if id == "" {
			continue
		}
		if p.CatalogOwner != "" {
			// A missing owned_by falls back to the prefix test alone, so a
			// sidecar build that stops sending it degrades to the old
			// behaviour instead of emptying the provider's catalogue.
			if owner, ok := e["owned_by"].(string); ok && owner != p.CatalogOwner {
				continue
			}
			if !hasAnyPrefix(id, p.ModelPrefixes) {
				continue
			}
		}
		if containsAny(id, p.CatalogExclude) {
			continue
		}
		if p.CatalogTask != "" && !hasTask(e, p.CatalogTask) {
			continue
		}
		_, hasWindow := maxInputTokens(e)
		window := defaultWindow(id, p)
		name, _ := e["display_name"].(string)
		if (window > 0 && !hasWindow) || name == "" {
			e = maps.Clone(e)
			if window > 0 && !hasWindow {
				e["max_input_tokens"] = window
			}
			// The sidecar's OpenAI-shaped list has no display names. Naming
			// the entry after its ID lets augment1M label the "[1m]" twin
			// "(1M context)" instead of showing the raw suffix.
			if name == "" {
				e["display_name"] = id
			}
		}
		out = append(out, e)
	}
	return out
}

// hasTask reports whether a catalogue entry's "tasks" list contains task. An
// entry without the list is assumed capable: an upstream that stops publishing
// it must not empty the catalogue.
func hasTask(e map[string]any, task string) bool {
	tasks, ok := e["tasks"].([]any)
	if !ok {
		return true
	}
	for _, t := range tasks {
		if s, _ := t.(string); s == task {
			return true
		}
	}
	return false
}

// defaultWindow is the input window assumed for a catalogue entry that
// publishes none: the longest matching ContextWindows prefix, else the
// provider's DefaultMaxInputTokens.
func defaultWindow(id string, p provider.Provider) int64 {
	best, bestLen := p.DefaultMaxInputTokens, -1
	for _, w := range p.ContextWindows {
		if strings.HasPrefix(id, w.Prefix) && len(w.Prefix) > bestLen {
			best, bestLen = w.Tokens, len(w.Prefix)
		}
	}
	return best
}

func hasAnyPrefix(s string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

func containsAny(s string, subs []string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// advertise rewrites entry IDs into the form clients are offered.
//
// For providers with no AdvertisePrefix this is a no-op. For GLM it prefixes
// each ID so Claude Code's client-side filter (which drops any gateway model
// not matching /^(claude|anthropic)/i) lets it through, and tags the display
// name so the picker still shows plainly which upstream serves it — the
// prefix is a transport detail, not a claim that this is a Claude model.
func advertise(entries []map[string]any, p provider.Provider) []map[string]any {
	if p.AdvertisePrefix == "" {
		return entries
	}
	out := make([]map[string]any, 0, len(entries))
	for _, e := range entries {
		id, ok := e["id"].(string)
		if !ok {
			continue
		}
		clone := maps.Clone(e)
		clone["id"] = provider.AdvertisedID(id, p.ID)
		name, _ := e["display_name"].(string)
		if name == "" {
			name = id
		}
		clone["display_name"] = name + " (" + p.Name + ")"
		out = append(out, clone)
	}
	return out
}

// modelsEnvelope renders merged entries as an Anthropic /v1/models response.
//
// The envelope is rebuilt rather than carried over from any one upstream: the
// pagination fields describe the merged list, not whichever provider happened
// to answer first, and Z.AI spells them camelCase (firstId/lastId) while
// Anthropic uses first_id/last_id. Claude Code reads only id and display_name
// per entry, but emitting a coherent envelope keeps the response honest for
// anything else that consumes it.
func modelsEnvelope(entries []map[string]any) ([]byte, error) {
	if entries == nil {
		entries = []map[string]any{}
	}
	env := map[string]any{
		"data":     entries,
		"has_more": false,
	}
	if len(entries) > 0 {
		if id, ok := entries[0]["id"].(string); ok {
			env["first_id"] = id
		}
		if id, ok := entries[len(entries)-1]["id"].(string); ok {
			env["last_id"] = id
		}
	}
	return json.Marshal(env)
}

// augmentModels appends "[1m]" picker entries to a single /v1/models response
// body. Returns nil when the body can't be parsed (caller passes the original
// through). Retained for its tests; the merge path composes the helpers above.
func augmentModels(raw []byte) []byte {
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil
	}
	entries, ok := parseModelEntries(raw)
	if !ok {
		return nil
	}
	data, err := json.Marshal(augment1M(entries))
	if err != nil {
		return nil
	}
	envelope["data"] = data
	body, err := json.Marshal(envelope)
	if err != nil {
		return nil
	}
	return body
}

// modelsCache holds the last augmented /v1/models response so discovery
// requests answer well inside Claude Code's 3-second timeout, and so a stale
// copy can be served when upstream is unreachable.
type modelsCache struct {
	mu          sync.Mutex
	body        []byte
	ct          string
	exp         time.Time
	refreshedAt time.Time // when the current body was fetched from upstream
	// fingerprint is the catalogueFingerprint the body was built from. A
	// different one means a credential was added, removed or changed
	// usability since, so the body may advertise models nothing can serve —
	// or miss a provider that just became available — and is stale whatever
	// its age.
	fingerprint string
}

func (c *modelsCache) get(now time.Time, fingerprint string) ([]byte, string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.body == nil || now.After(c.exp) || c.fingerprint != fingerprint {
		return nil, "", false
	}
	return c.body, c.ct, true
}

// catalogueFingerprint summarises everything about the credential list that
// shapes GET /v1/models: which credentials can serve (active or limited, the
// pickFrom rule — so a 429 flipping active↔limited does not invalidate), their
// provider and endpoint, and a custom host's declared models. It is computed
// from the list on every read, so a change made by any process sharing the
// database — the web UI, the CLI, the TUI — is seen on the next request
// instead of after the cache TTL.
func catalogueFingerprint(list []*creds.Credential) string {
	rows := make([]string, 0, len(list))
	for _, c := range list {
		if c.Status != creds.StatusActive && c.Status != creds.StatusLimited {
			continue
		}
		models := make([]string, 0, len(c.Models))
		for _, m := range c.Models {
			// Name and limits too: they are advertised, so editing one must
			// not wait out the TTL.
			models = append(models, strings.Join([]string{m.ID, m.DisplayName, strconv.Itoa(m.ContextWindow), strconv.Itoa(m.MaxOutput)}, "\x1f"))
		}
		rows = append(rows, string(credProvider(c))+"|"+c.ID+"|"+c.BaseURL+"|"+strings.Join(models, ","))
	}
	slices.Sort(rows)
	sum := sha256.Sum256([]byte(strings.Join(rows, "\n")))
	return hex.EncodeToString(sum[:8])
}

func (c *modelsCache) getStale() ([]byte, string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.body, c.ct, c.body != nil
}

func (c *modelsCache) set(body []byte, ct string, now time.Time, fingerprint string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.body, c.ct, c.exp, c.refreshedAt, c.fingerprint = body, ct, now.Add(modelsCacheTTL), now, fingerprint
}

// GetCatalogue implements claudioapi.CatalogueSource. It parses the cached
// /v1/models JSON body into individual entries. The claudio API uses this to
// derive per-family default model IDs without making a synthetic HTTP request.
// Returns ok=false when no catalogue has been fetched yet.
func (h *Handler) GetCatalogue() (entries []map[string]any, refreshedAt time.Time, ok bool) {
	h.modelsCache.mu.Lock()
	body := h.modelsCache.body
	refreshedAt = h.modelsCache.refreshedAt
	h.modelsCache.mu.Unlock()
	if body == nil {
		return nil, time.Time{}, false
	}
	entries, eok := parseModelEntries(body)
	if !eok {
		return nil, time.Time{}, false
	}
	return entries, refreshedAt, true
}

// refreshCatalogueOnce fetches a fresh model catalogue from upstream providers
// (exactly as GET /v1/models would) and stores the result in the shared cache.
// It is a no-op when the cache is still fresh.
//
// The request is synthetic and never forwarded from a client: the claudio API
// can therefore serve /v1/claudio/models and /v1/claudio/config on a cold
// start without waiting for any /v1/models client traffic.
func (h *Handler) refreshCatalogueOnce(ctx context.Context) {
	if list, err := creds.List(ctx, h.db); err == nil {
		if _, _, ok := h.modelsCache.get(time.Now(), catalogueFingerprint(list)); ok {
			return // already fresh — nothing to do
		}
	}
	// Build a minimal synthetic GET /v1/models request. forward() needs the
	// request to construct the upstream URL; the URL host is overwritten by
	// the pool-selected credential's base URL, so the host here is only a
	// placeholder.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		"https://api.anthropic.com/v1/models", nil)
	if err != nil {
		return
	}
	req.Header.Set("Anthropic-Version", "2023-06-01")
	rec := newBufferedRW()
	h.serveModels(rec, req, time.Now())
}

// StartCatalogueRefresh refreshes the model catalogue immediately (so it is
// available to the claudio API before any client sends GET /v1/models), then
// repeats on the catalogue TTL so Augment1M-generated entries remain fresh.
//
// It must be called after New() and before accepting traffic.  It launches a
// background goroutine that exits when ctx is cancelled.
func (h *Handler) StartCatalogueRefresh(ctx context.Context) {
	go func() {
		h.refreshCatalogueOnce(ctx)
		ticker := time.NewTicker(modelsCacheTTL)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				h.refreshCatalogueOnce(ctx)
			}
		}
	}()
}

// bufferedRW captures a forward() response instead of streaming it to the client.
type bufferedRW struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func newBufferedRW() *bufferedRW {
	return &bufferedRW{header: make(http.Header), status: http.StatusOK}
}

func (b *bufferedRW) Header() http.Header         { return b.header }
func (b *bufferedRW) WriteHeader(status int)      { b.status = status }
func (b *bufferedRW) Write(p []byte) (int, error) { return b.body.Write(p) }
func (b *bufferedRW) Flush()                      {}

// serveModels handles GET /v1/models: forward upstream via the regular path
// (401 refresh, credential accounting), augment the JSON with [1m] variants,
// and cache the result.
// serveModels answers GET /v1/models with the union of every provider that can
// currently serve traffic.
//
// A provider contributes rows only if it has a usable credential and answers
// successfully. That is the whole mechanism behind "unusable models are not
// offered": with no GLM key configured (or every GLM key revoked), no glm-*
// entry is advertised, so Claude Code never shows a model the proxy would have
// to reject. One provider being down degrades the list rather than failing
// discovery, since a partial picker beats no picker at all.
func (h *Handler) serveModels(w http.ResponseWriter, r *http.Request, start time.Time) {
	now := time.Now()
	list, err := creds.List(r.Context(), h.db)
	if err != nil {
		h.log.Error("models: list credentials", "err", err)
		if body, ct, ok := h.modelsCache.getStale(); ok {
			writeModels(w, body, ct)
			return
		}
		h.failBind(w, err, provider.Default)
		return
	}
	fingerprint := catalogueFingerprint(list)
	if body, ct, ok := h.modelsCache.get(now, fingerprint); ok {
		h.log.Debug("models served from cache", "bytes", len(body))
		writeModels(w, body, ct)
		return
	}

	// Without Accept-Encoding, Go's transport negotiates gzip itself and
	// transparently decompresses, so the buffered body is plain JSON.
	r.Header.Del("Accept-Encoding")

	// The client's Anthropic-Version travels with every forward; on providers
	// that translate to Anthropic (the CLIProxyAPI sidecar for Codex) its
	// presence flips the response into an Anthropic-shaped, obfuscated
	// catalogue that hides the real OpenAI model IDs. Strip it here and
	// re-inject only for the Anthropic provider itself (which does need it,
	// or upstream 400s and its catalogue drops out of the merged list).
	originalVersion := r.Header.Get("Anthropic-Version")
	r.Header.Del("Anthropic-Version")

	var (
		merged    []map[string]any
		answered  int
		lastErr   = pool.ErrNoCredentials
		lastRec   *bufferedRW
		lastState int
	)
	for _, p := range provider.All() {
		// Custom hosts have no single catalogue: each credential declares its
		// own, so they are merged from the credential list rather than fetched.
		// A SelectedModels provider's is the operator's selection, stored the
		// same way.
		if p.ID == provider.Custom || p.ID == provider.CustomOpenAI || p.SelectedModels {
			entries := customModels(list, p.ID)
			if len(entries) == 0 {
				continue
			}
			if p.Augment1M {
				entries = augment1M(entries)
			}
			merged = append(merged, advertise(entries, p)...)
			answered++
			lastErr = nil
			h.log.Info("models credential catalogue", "provider", string(p.ID), "models", len(entries))
			continue
		}
		cred, perr := pickFrom(list, p.ID)
		if perr != nil {
			h.log.Debug("models: provider has no usable credential, omitting its models",
				"provider", string(p.ID))
			continue
		}

		// Providers with no /v1/models (MiMo answers nginx 404) contribute
		// their static catalogue instead. Advertising it is still gated on
		// having a usable credential, so the "unusable models are never
		// offered" guarantee holds identically for them.
		if !p.HasModelsAPI {
			entries := make([]map[string]any, 0, len(p.StaticModels))
			for _, m := range p.StaticModels {
				entries = append(entries, map[string]any{
					"id": m.ID, "display_name": m.DisplayName, "type": "model",
				})
			}
			merged = append(merged, advertise(entries, p)...)
			answered++
			lastErr = nil
			h.log.Info("models static catalogue",
				"provider", string(p.ID), "cred", cred.ID, "models", len(entries))
			continue
		}

		if p.ID == provider.Anthropic {
			v := originalVersion
			if v == "" {
				v = "2023-06-01"
			}
			r.Header.Set("Anthropic-Version", v)
		} else {
			r.Header.Del("Anthropic-Version")
		}

		rec := newBufferedRW()
		result := h.forward(rec, r, nil, "", cred, true, false, false)
		status := result.status
		h.logRequest(r.Context(), r.URL.Path, "", cred.ID, status, 0, result.rxBytes, time.Since(start), tokenUsage{})

		if status != http.StatusOK {
			h.log.Warn("models: provider fetch failed, omitting its models",
				"provider", string(p.ID), "cred", cred.ID, "status", status)
			lastRec, lastState = rec, status
			continue
		}
		entries, ok := parseModelEntries(rec.body.Bytes())
		if !ok {
			h.log.Warn("models: provider response not parseable, omitting its models",
				"provider", string(p.ID), "bytes", rec.body.Len())
			continue
		}
		entries = h.filterUnoffered(r.Context(), p, filterCatalog(h.enrichFromSidecar(r.Context(), p, entries), p))
		if p.Augment1M {
			entries = augment1M(entries)
		}
		if p.ID == provider.Anthropic {
			entries = addPickerAliases(entries)
		}
		entries = advertise(entries, p)
		merged = append(merged, entries...)
		answered++
		lastErr = nil
		h.log.Info("models discovery",
			"provider", string(p.ID), "cred", cred.ID, "label", cred.Label,
			"models", len(entries), "bytes_received", result.rxBytes)
	}

	if answered == 0 {
		// Nothing usable anywhere: prefer a stale copy so client discovery
		// still succeeds, then the upstream's own error, then a clean 503.
		if body, ct, ok := h.modelsCache.getStale(); ok {
			h.log.Warn("models: no provider answered, serving stale cache")
			writeModels(w, body, ct)
			return
		}
		if lastRec != nil && lastState > 0 && lastState < 500 {
			replayBuffered(w, lastRec)
			return
		}
		h.failBind(w, lastErr, provider.Default)
		return
	}

	body, merr := modelsEnvelope(merged)
	if merr != nil {
		h.log.Error("models: encode merged envelope", "err", merr)
		h.failBind(w, merr, provider.Default)
		return
	}
	h.log.Info("models merged",
		"providers", answered, "models", len(merged),
		"latency_ms", time.Since(start).Milliseconds())

	h.modelsCache.set(body, "application/json", now, fingerprint)
	writeModels(w, body, "application/json")
}

func writeModels(w http.ResponseWriter, body []byte, ct string) {
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func replayBuffered(w http.ResponseWriter, rec *bufferedRW) {
	for k, vs := range rec.header {
		if k == "Content-Length" {
			continue
		}
		for _, v := range vs {
			w.Header().Add(k, v)
		}
	}
	w.WriteHeader(rec.status)
	_, _ = w.Write(rec.body.Bytes())
}
