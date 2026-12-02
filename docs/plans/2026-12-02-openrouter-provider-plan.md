# OpenRouter provider: implementation plan

Spec: docs/specs/2026-12-02-openrouter-provider-design.md
Class: architectural
Repos and branches: /home/p4u/claude-proxy → feat/openrouter-provider (base 8413d9d; spec commits c43e389, d481306, f135818 on top; tasks start at f135818)

Verification (2026-12-02, by the plan drafter): every Go and JS block below was applied in task order to a clone at
~/.cache/claude-proxy/scratch/openrouter-plan/repo (never /tmp, never the working tree). After each task `go build ./...`,
`go vet ./...` and that task's tests ran and gave the failure and pass lines quoted below. Every `diff` block was then
re-applied with `git apply` to a fresh clone of f135818 in plan order and produced a tree identical to the scratch copy.
Final state: `go test -race -count=1 ./...` → 19 packages `ok` (baseline 18 plus internal/openrouter), 0 failures;
`gofmt -l .` empty; `go vet ./...` clean; `GOTOOLCHAIN=go1.26.2 ~/.cache/claude-proxy/bin126/golangci-lint run --timeout=5m ./...`
→ `0 issues.` (v2.12.2 built with go1.26.2). `node` v22.22.1 is available: `node --check` passed on every changed .js file,
and the Task 9 UI was exercised in a headless browser against `?mock=1` (Subscriptions card, Edit models picker, Add
credential → OpenRouter) with no console errors.

Deviations from the spec text, decided here and flagged to the controller:
- `ingest.ImportOpenRouterKey` returns `(*creds.Credential, string, error)`: the spec's `(*creds.Credential, error)`
  cannot carry the no-credit warning the spec requires every surface to show. The string is that warning ("" for none).
- A negative OpenRouter price (the auto router publishes "-1") is read as 0 (unknown), like an unparseable one.
- An entry whose `architecture.output_modalities` is present but not a string array is skipped as malformed.
- `creds list` prints no endpoint column, so it has nothing to read from `FixedEndpoint`; `creds add-key` prints the
  fixed endpoint instead.

## Global Constraints
- Commit convention: conventional commits `type(scope): lowercase summary`, no AI attribution, no Co-Authored-By or similar trailers.
- Never push; commit with explicit paths only (`git commit -m … -- <paths>`), never `git add -A`.
- Build output and scratch files under ~/.cache/claude-proxy/, never /tmp or the working tree.
- Tests never call openrouter.ai, Anthropic or any real upstream; use httptest.
- No new Go or JS dependencies; the web UI stays build-free ES modules.
- Secrets never in code, logs, commits or realistic-looking fixtures (use obviously fake keys like sk-or-v1-test).
- Never weaken or delete an existing test to get to green.
- Every new /api endpoint gets a mock.js counterpart.
- Run every `go` command from the repo root in a shell that first ran:
  `export GOTOOLCHAIN=go1.26.2 GOTMPDIR=$HOME/.cache/claude-proxy/tmp TMPDIR=$HOME/.cache/claude-proxy/tmp GOLANGCI_LINT_CACHE=$HOME/.cache/claude-proxy/lintcache`
  (CI's Go is 1.26.2; the host default is newer). Lint with `~/.cache/claude-proxy/bin126/golangci-lint run --timeout=5m ./...`.
- How to read the code blocks: "Create `path`" means a new file with exactly that content. A `diff` block is applied from
  the repo root with `git apply <file>` after saving it under ~/.cache/claude-proxy/ (or the same edits by hand); hunks are
  against the tree as it stands when the task starts (after the earlier tasks).
- Go 1.26.2 module. The registry's OpenRouter `BaseURL` and the `internal/openrouter` package share one constant,
  `provider.OpenRouterBaseURL`; tests redirect `internal/openrouter` only through `openrouter.SetBaseURLForTest`, and the
  proxy's forwarding only through a test `http.Client` transport. No configuration knob changes the endpoint.
- The API key is never returned to the browser, never logged, and sent only to `https://openrouter.ai/api`.
- Behaviour that must stay unchanged for other providers: their routing, base URLs and endpoint editing; `402` handling
  (relayed, only `MarkError`); limited-pin handling for Anthropic main bindings; `/v1/models` contents; `[1m]` handling
  for Privatemode (`claude-pm-x[1m]` → `x[1m]`); custom-host behaviour except the alias-prefix refusal; Codex/Gemini
  balancing; the selection score. The only spec-sanctioned changes outside OpenRouter are the `openAIRoute`
  fall-through, the custom-model alias-prefix refusal, the Anthropic-only haiku observe-only rule and Anthropic-only
  claudio family defaults.
- Comments are 1-3 lines and say why.

## Review Focus
Line numbers are in the tree after all tasks.
- `openAIRoute` (internal/proxy/openaiapi.go:44-77, the changed condition at :49): the `<provider>/<model>` form is taken
  only when `provider.Valid` holds for the text before the first `/`; a non-provider prefix now falls through to
  `matchCustomModel` and `ForModel`. Check `anthropic/…`, `glm/…` stay refused, `nonsense/x` stays unroutable, and that
  `serveOpenAIModels` (:100-134) now lists `openrouter/<id>`.
- Selection enforcement placement: internal/proxy/proxy.go:127-141 runs after `blockSuggestion` and before
  `enforceUserLimit` (:143) and before `AcquireScoped` (:227); internal/proxy/openaiapi.go:159 runs after `openAIRoute`
  and before `enforceUserLimit`. Both use `openRouterSelected` (internal/proxy/openrouter.go) on active/limited keys
  only, compare the wire model case-insensitively (`WireModel` also strips `[1m]`), and log a 404 row with an empty
  credential and conversation.
- The 402 branch in `forward()` (internal/proxy/proxy.go:667) sits after the 429 branch (:639) and before the 200 and
  generic `>= 400` branches, so `MarkError` runs once; it is limited to OpenRouter, `POST /v1/messages` and
  `POST /openai/v1/chat/completions`, adds no `Retry-After` and calls `openrouter.Forget`.
- Pool pin move (internal/pool/pool.go:251): `limitedMove` now also holds for `prov == provider.OpenRouter`, still gated
  by `!saturated`, `limitedNow` (retry_after in the future) and `!accountBound`, and still uses `pickActiveOnly`, so it
  never moves to another limited key and leaves Anthropic main bindings alone.
- `FixedEndpoint` (internal/provider/provider.go:471-474 `ResolveBaseURL`, :502 `ResolveEndpoint`) and the `[1m]` strip
  in `WireModel` (:607), which must apply to OpenRouter only.
- Untrusted input parsing: `parseEntry` (internal/openrouter/openrouter.go:183), `validID`, `cleanText` (:241),
  `parseKeyInfo`, the 8 MiB and 64 KiB caps, and the clients' `noRedirect` (:64-68). Names reach terminals.
- Credit concurrency: `Credit` (internal/openrouter/credit.go:34) single flight per credential, failure memo, key-hash
  check and 256-entry eviction under `credit.mu`; `openRouterCredits` (internal/webui/openrouter.go:63-112): detached
  `context.WithoutCancel` + 10 s timeout (:81), buffered results channel, 2 s budget (:100) falling back to `Cached`.
- Catalogue single flight: `Catalogue` (internal/openrouter/openrouter.go:98) — waiters read the call's result after
  `close(done)`; a failed refresh returns the last good list.
- `SetBaseURLForTest` (internal/openrouter/openrouter.go:51) is exported production code; it must stay test-only by
  convention and reset both caches.
- `ImportOpenRouterKey` (internal/ingest/openrouter.go:21) never calls `VerifyKey`/`/v1/messages`; `ImportKey` and
  `UpdateKeyEndpoint` refuse OpenRouter; `checkDuplicateKey` (:118) stays provider-blind.
- Web API (internal/webui/creds.go:238 OpenRouter branch of `setCustomModels`, :306 alias check in
  `validateCustomModels`, :338 `endpoint_editable`, :437 `addOpenRouterKey`): `models` refused for other providers,
  `endpoint` refused for OpenRouter, client-sent names/windows ignored for OpenRouter.
- `ObserveOnly` (internal/proxy/proxy.go:210): the haiku half now requires `prov == provider.Anthropic` for every provider.
- claudio defaults (internal/claudioapi/claudioapi.go:331 `defaultFamily`): Anthropic rows only.

## Task order and parallelism
| Task | Depends on | Repo/files | May run in parallel with |
|---|---|---|---|
| 1 provider registry | none | internal/provider/provider.go, internal/provider/openrouter_test.go (new), internal/subscriptionstats/openrouter_test.go (new) | none |
| 2 openrouter package | 1 | internal/openrouter/{openrouter.go,credit.go,openrouter_test.go} (new) | 7 |
| 3 key import | 1, 2 | internal/creds/creds.go, internal/ingest/apikey.go, internal/ingest/openrouter.go (new), internal/ingest/openrouter_test.go (new) | 7 |
| 4 catalogue and routing | 1, 3 | internal/proxy/{models1m.go,openaiapi.go,proxy.go}, internal/proxy/openrouter_test.go (new) | 7, 8, 10 |
| 5 selection enforcement | 4 | internal/proxy/{proxy.go,openaiapi.go}, internal/proxy/openrouter.go (new), internal/proxy/openrouter_select_test.go (new) | 7, 8, 10 |
| 6 402 and limited pins | 2, 5 | internal/proxy/{proxy.go,openrouter.go}, internal/pool/pool.go, internal/pool/openrouter_test.go (new), internal/proxy/openrouter_credit_test.go (new) | 7, 8, 10 |
| 7 claudio defaults | 1 | internal/claudioapi/claudioapi.go, internal/claudioapi/openrouter_test.go (new) | 2, 3, 4, 5, 6, 8, 10 |
| 8 web API | 2, 3 | internal/webui/{webui.go,creds.go,usage.go}, internal/webui/openrouter.go (new), internal/webui/openrouter_test.go (new) | 4, 5, 6, 7, 10 |
| 9 web UI frontend | 8 | internal/webui/static/js/{providers.js,api.js,mock.js,pages/credentials.js,pages/usage.js}, internal/webui/static/css/credentials.css | 10 (and 4-7 if 8 is done) |
| 10 CLI and TUI | 2, 3 | cmd/claude-proxy/main.go, cmd/claude-proxy/openrouter_test.go (new), internal/tui/{tui.go,update.go}, internal/tui/openrouter_test.go (new) | 4, 5, 6, 7, 8, 9 |
| 12 user cap on /openai/v1 | none (run after 6) | internal/proxy/userlimit.go, internal/proxy/userlimit_test.go | 7, 8, 9, 10 |
| 11 docs | 1-10, 12 | CLAUDE.md, README.md, docs/WEBUI.md | none |

Execution order: 1, 2, 3, 4, 5, 6, 12, 7, 8, 9, 10, 11. Tasks 4, 5 and 6 edit the same proxy files and run strictly in order. Tasks that share no file may run in parallel in
separate worktrees; merge them back in task order (every diff applies cleanly in that order).

AC map: AC1 → 1; AC2 → 2; AC3 → 3, 8; AC4 → 4, 5; AC5 → 6; AC6 → 3, 8; AC7 → 9; AC8 → 10; AC9 → 7; AC10 → 4;
AC11 → 4; AC12 → 1; AC13 → 10; AC14 → every task and Merge step 1; AC15 → Merge step 3 (owner); AC16 → 11.

## Tasks

### Task 1: provider registry: OpenRouter entry, FixedEndpoint, [1m] strip

Model: sonnet   Repo: /home/p4u/claude-proxy   Files: internal/provider/provider.go, internal/provider/openrouter_test.go (new), internal/subscriptionstats/openrouter_test.go (new)

Goal: register `openrouter` with a fixed endpoint, alias-only `claude-or-` routing and a `[1m]`-stripping `WireModel`, plus `AliasOwner` for the custom-model refusal (AC1, AC12).

Step 1: write the failing test

Create `internal/provider/openrouter_test.go`:

```go
package provider

import "testing"

// AC1: OpenRouter is reached only through its alias. IDs keep their case and
// their ~ : / characters, and a trailing [1m] never reaches the upstream.
func TestOpenRouterRouting(t *testing.T) {
	for _, m := range []string{
		"claude-or-moonshotai/kimi-k2",
		"claude-or-x[1m]",
		"claude-or-~google/gemini-neon-latest",
		"claude-or-x:free",
	} {
		if got := ForModel(m); got != OpenRouter {
			t.Errorf("ForModel(%q) = %q, want openrouter", m, got)
		}
	}
	for in, want := range map[string]string{
		"claude-or-moonshotai/kimi-k2":         "moonshotai/kimi-k2",
		"claude-or-~google/Gemini-Neon-Latest": "~google/Gemini-Neon-Latest",
		"claude-or-x:free":                     "x:free",
		"claude-or-x[1m]":                      "x",
		"claude-or-x[1M]":                      "x",
		// Privatemode keeps its suffix: only OpenRouter rejects it.
		"claude-pm-glm-5.3[1m]": "glm-5.3[1m]",
	} {
		if got := WireModel(in); got != want {
			t.Errorf("WireModel(%q) = %q, want %q", in, got, want)
		}
	}
	for _, m := range []string{"claude-or-", "or-x", "claude-openai-x"} {
		if ForModel(m) == OpenRouter {
			t.Errorf("ForModel(%q) routed to openrouter", m)
		}
	}
	if !Valid(OpenRouter) {
		t.Fatal("openrouter is not a valid provider")
	}
	if got := AdvertisedID("moonshotai/kimi-k2", OpenRouter); got != "claude-or-moonshotai/kimi-k2" {
		t.Errorf("AdvertisedID = %q", got)
	}
}

// AC1: the key is only ever sent to openrouter.ai, whatever a row stores.
func TestOpenRouterFixedEndpoint(t *testing.T) {
	if got := ResolveBaseURL(OpenRouter, "https://evil.example"); got != "https://openrouter.ai/api" {
		t.Fatalf("ResolveBaseURL ignored nothing: %q", got)
	}
	if got := ResolveBaseURL(OpenRouter, ""); got != OpenRouterBaseURL {
		t.Fatalf("ResolveBaseURL default = %q", got)
	}
	for _, choice := range []string{"x", "https://evil.example", OpenRouterBaseURL} {
		if _, err := ResolveEndpoint(OpenRouter, choice); err == nil || err.Error() != "OpenRouter has a fixed endpoint" {
			t.Errorf("ResolveEndpoint(%q) err = %v", choice, err)
		}
	}
	if got, err := ResolveEndpoint(OpenRouter, ""); err != nil || got != OpenRouterBaseURL {
		t.Errorf("ResolveEndpoint(\"\") = %q, %v", got, err)
	}
	for _, p := range All() {
		if p.FixedEndpoint != (p.ID == OpenRouter) {
			t.Errorf("%s: FixedEndpoint = %v", p.ID, p.FixedEndpoint)
		}
	}
	p := Get(OpenRouter)
	if p.Name != "OpenRouter" || p.Refreshable || p.PollsUsage || p.HasModelsAPI || !p.AliasOnly ||
		p.AdvertisePrefix != "claude-or-" || !p.Augment1M || !p.OpenAIChat || len(p.Endpoints) != 0 {
		t.Errorf("OpenRouter capabilities: %+v", p)
	}
	// Other providers keep their stored overrides.
	if got := ResolveBaseURL(MiMo, "https://token-plan-ams.xiaomimimo.com/anthropic"); got != "https://token-plan-ams.xiaomimimo.com/anthropic" {
		t.Errorf("MiMo override lost: %q", got)
	}
}

// A custom host model advertised under an alias-only prefix would route to
// that provider instead of the host that declared it.
func TestAliasOwner(t *testing.T) {
	for id, want := range map[string]ID{"claude-or-foo": OpenRouter, "Claude-PM-foo": Privatemode} {
		if p, ok := AliasOwner(id); !ok || p.ID != want {
			t.Errorf("AliasOwner(%q) = %v, %v; want %s", id, p.ID, ok, want)
		}
	}
	for _, id := range []string{"claude-foo", "claude-glm-4.7", "claude-or-", "claude-openai-or-x"} {
		if p, ok := AliasOwner(id); ok {
			t.Errorf("AliasOwner(%q) = %s", id, p.ID)
		}
	}
}
```

Create `internal/subscriptionstats/openrouter_test.go`:

```go
package subscriptionstats

import (
	"testing"
	"time"
)

// AC12: OpenRouter keys form one cohort named after the provider.
func TestOpenRouterTrafficGroupedUnderOpenRouter(t *testing.T) {
	f := newFixture(t)
	for _, c := range []struct{ id, provider string }{{"or-a", "openrouter"}, {"or-b", "openrouter"}, {"glm", "glm"}} {
		f.credential(c.id, c.provider, "", "", 1)
		f.request(c.id, "moonshotai/kimi-k2", testNow.Add(-time.Hour), Tokens{Input: 10, Output: 5})
	}
	r := f.build(testNow.Add(-24*time.Hour), testNow.Add(time.Second), "seven_day")
	a, b := accountByID(t, r, "or-a"), accountByID(t, r, "or-b")
	if a.Provider != "openrouter" || a.Attribution != "credential" || a.GroupKey != b.GroupKey {
		t.Fatalf("accounts = %+v %+v", a, b)
	}
	for _, g := range r.Groups {
		if g.Key != a.GroupKey {
			continue
		}
		if g.ProviderName != "OpenRouter" || g.Label != "OpenRouter / Plan unknown" || g.Credentials != 2 || g.Requests != 2 {
			t.Fatalf("OpenRouter group = %+v", g)
		}
		return
	}
	t.Fatalf("no OpenRouter group in %+v", r.Groups)
}
```

Run: `go test -count=1 ./internal/provider/ ./internal/subscriptionstats/`

Expected: `internal/provider/openrouter_test.go:…: undefined: OpenRouter` (provider build failed) and `--- FAIL: TestOpenRouterTrafficGroupedUnderOpenRouter … OpenRouter group = {… ProviderName:openrouter … Label:openrouter / Plan unknown …}`

Step 2: implement

Apply this diff:

```diff
diff --git a/internal/provider/provider.go b/internal/provider/provider.go
index fd9e94a..94a5698 100644
--- a/internal/provider/provider.go
+++ b/internal/provider/provider.go
@@ -50,6 +50,9 @@ const (
 	// deployment and encrypts every prompt end to end to the attested GPU
 	// worker. Credentials are Privatemode API keys, passed through per request.
 	Privatemode ID = "privatemode"
+	// OpenRouter is openrouter.ai: one API key serves any model of its
+	// catalogue, billed per token against the key's credit.
+	OpenRouter ID = "openrouter"
 )
 
 // ContextWindow assigns an input window to models whose ID starts with Prefix.
@@ -227,12 +230,21 @@ type Provider struct {
 	// failures — attestation or key exchange — as well as for a rejected key.
 	// Only a 401 that names the key (see GatewayAuthFailure) revokes it.
 	AttestingGateway bool
+
+	// FixedEndpoint pins every credential to BaseURL: a stored base_url is
+	// ignored and no other endpoint can be chosen, so the key is only ever
+	// sent to its own vendor.
+	FixedEndpoint bool
 }
 
 // PrivatemodeSidecarURL is the bundled privatemode-proxy sidecar, reachable by
 // its Compose service name on the private network.
 const PrivatemodeSidecarURL = "http://privatemode-proxy:8080"
 
+// OpenRouterBaseURL is OpenRouter's API root. forward() appends /v1/messages
+// or /v1/chat/completions; a base ending in /api/v1 would double the version.
+const OpenRouterBaseURL = "https://openrouter.ai/api"
+
 var registry = []Provider{
 	{
 		ID:            Anthropic,
@@ -379,6 +391,21 @@ var registry = []Provider{
 		OpenAIChat:       true,
 		AttestingGateway: true,
 	},
+	{
+		ID:            OpenRouter,
+		Name:          "OpenRouter",
+		BaseURL:       OpenRouterBaseURL,
+		FixedEndpoint: true,
+		// Any OpenRouter ID after the alias; native IDs (anthropic/…,
+		// openai/…) would collide with other routes.
+		AliasOnly:       true,
+		AdvertisePrefix: "claude-or-",
+		// The catalogue is the operator's selection stored on each key, not
+		// the upstream's /v1/models (over 400 entries).
+		HasModelsAPI: false,
+		Augment1M:    true,
+		OpenAIChat:   true,
+	},
 }
 
 // GatewayAuthFailure reports whether a 401 body from an attesting gateway
@@ -442,6 +469,9 @@ func Get(id ID) Provider {
 // trusted as-is so a cluster added by the vendor after this build still works
 // without a registry edit.
 func ResolveBaseURL(p ID, credBaseURL string) string {
+	if pr := Get(p); pr.FixedEndpoint {
+		return pr.BaseURL
+	}
 	if u := strings.TrimSpace(credBaseURL); u != "" {
 		return strings.TrimSuffix(u, "/")
 	}
@@ -469,6 +499,9 @@ func ResolveEndpoint(p ID, choice string) (string, error) {
 	if c == "" {
 		return Get(p).BaseURL, nil
 	}
+	if Get(p).FixedEndpoint {
+		return "", fmt.Errorf("%s has a fixed endpoint", Get(p).Name)
+	}
 	for _, e := range Get(p).Endpoints {
 		if strings.EqualFold(e.Name, c) {
 			return e.URL, nil
@@ -569,7 +602,12 @@ func WireModel(model string) string {
 			continue
 		}
 		if p.AliasOnly && len(m) > len(p.AdvertisePrefix) && strings.HasPrefix(m, p.AdvertisePrefix) {
-			return model[len(p.AdvertisePrefix):]
+			wire := model[len(p.AdvertisePrefix):]
+			// OpenRouter rejects the suffixed name; Privatemode accepts it.
+			if p.ID == OpenRouter && len(wire) > 4 && strings.EqualFold(wire[len(wire)-4:], "[1m]") {
+				wire = wire[:len(wire)-4]
+			}
+			return wire
 		}
 		for _, prefix := range p.ModelPrefixes {
 			if strings.HasPrefix(m, p.AdvertisePrefix+prefix) {
@@ -579,3 +617,16 @@ func WireModel(model string) string {
 	}
 	return model
 }
+
+// AliasOwner reports the alias-only provider whose prefix an advertised model
+// ID carries. ForModel sends such an ID to that provider whoever declared it,
+// so a custom host must not advertise one.
+func AliasOwner(advertised string) (Provider, bool) {
+	m := normalizeModel(advertised)
+	for _, p := range registry {
+		if p.AliasOnly && len(m) > len(p.AdvertisePrefix) && strings.HasPrefix(m, p.AdvertisePrefix) {
+			return p, true
+		}
+	}
+	return Provider{}, false
+}
```

Run: `go build ./... && go vet ./... && go test -race -count=1 ./internal/provider/ ./internal/subscriptionstats/`

Expected: `ok  github.com/p4u/claude-proxy/internal/provider` and `ok  github.com/p4u/claude-proxy/internal/subscriptionstats`; `go test -count=1 ./...` stays all `ok` (18 packages).

Step 3: commit

`git commit -m "feat(provider): register openrouter with a fixed endpoint" -- internal/provider/provider.go internal/provider/openrouter_test.go internal/subscriptionstats/openrouter_test.go`

Interfaces this task provides to later tasks: `provider.OpenRouter ID = "openrouter"`; `const provider.OpenRouterBaseURL = "https://openrouter.ai/api"`; field `Provider.FixedEndpoint bool`; `provider.ResolveBaseURL(OpenRouter, any) == OpenRouterBaseURL`; `provider.ResolveEndpoint(OpenRouter, non-empty)` → error `"OpenRouter has a fixed endpoint"`; `provider.WireModel("claude-or-x[1m]") == "x"`; `func provider.AliasOwner(advertised string) (Provider, bool)`.

### Task 2: internal/openrouter: catalogue, key check, credit cache

Model: opus   Repo: /home/p4u/claude-proxy   Files: internal/openrouter/openrouter.go (new), internal/openrouter/credit.go (new), internal/openrouter/openrouter_test.go (new)

Goal: OpenRouter's metadata reads with bounded, type-checked parsing, an hour-long single-flight catalogue cache, a free key check and a per-credential credit cache (AC2).

The base URL is `provider.OpenRouterBaseURL` behind an unexported `atomic.Pointer[string]`. `SetBaseURLForTest` is exported (not in an `export_test.go`) because the ingest, webui, proxy, cmd and tui tests must reach a fake OpenRouter from other packages; same-package tests also use it, and swap the unexported clock `now`.

Step 1: write the failing test

Create `internal/openrouter/openrouter_test.go`:

```go
package openrouter

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fake serves a test OpenRouter: h answers every request, and the package
// points at it (caches cleared) until the test ends.
func fake(t *testing.T, h http.HandlerFunc) {
	t.Helper()
	srv := httptest.NewServer(h)
	restore := SetBaseURLForTest(srv.URL + "/api")
	t.Cleanup(func() { restore(); srv.Close() })
}

// clock replaces the package clock with a settable one for the test.
func clock(t *testing.T) *atomic.Int64 {
	t.Helper()
	var at atomic.Int64
	at.Store(time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC).UnixNano())
	prev := now
	now = func() time.Time { return time.Unix(0, at.Load()) }
	t.Cleanup(func() { now = prev })
	return &at
}

func advance(at *atomic.Int64, d time.Duration) { at.Add(int64(d)) }

const catalogueFixture = `{"data":[
 {"id":"b/tools-text","name":"  Vendor:\tB  \n Model ","context_length":1048576,
  "architecture":{"output_modalities":["text"]},"top_provider":{"max_completion_tokens":65536},
  "pricing":{"prompt":"0.0000014","completion":"0.0000044"},"supported_parameters":["max_tokens","tools"]},
 {"id":"a/no-modalities","name":"","context_length":131072,"top_provider":{"max_completion_tokens":null},
  "pricing":{"prompt":"-1","completion":"abc"},"supported_parameters":["tools"]},
 {"id":"Mixed/Case-ID:free","name":"\u001b[31mRed\u001b[0m","context_length":200000,
  "architecture":{"output_modalities":["text","image"]},"supported_parameters":["tools"]},
 {"id":"~google/gemini-neon-latest","name":"N","context_length":2000000,"supported_parameters":["tools"]},
 {"id":"c/model:batch","name":"batch","context_length":1,"supported_parameters":["tools"]},
 {"id":"d/no-tools","name":"no tools","context_length":1,"supported_parameters":["max_tokens"]},
 {"id":"e/image-only","name":"img","context_length":1,"architecture":{"output_modalities":["image"]},"supported_parameters":["tools"]},
 {"id":"f/bad-modalities","context_length":1,"architecture":{"output_modalities":"text"},"supported_parameters":["tools"]},
 {"id":42,"supported_parameters":["tools"]},
 "not an object",
 {"id":"g bad","supported_parameters":["tools"]},
 {"id":"h/\u0007bell","supported_parameters":["tools"]},
 {"id":"` + "%s" + `","supported_parameters":["tools"]},
 {"id":"i/params-wrong","supported_parameters":"tools"},
 {"id":"j/long-name","name":"` + "%s" + `","context_length":"wide","supported_parameters":["tools"]}
]}`

func catalogueBody() string {
	return fmt.Sprintf(catalogueFixture, strings.Repeat("x", 257), strings.Repeat("é", 300))
}

// AC2: only tool-capable, non-batch, text-producing entries survive, each
// type-checked, sanitised and priced per million tokens, sorted by ID.
func TestCatalogueFilterAndSanitise(t *testing.T) {
	fake(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/models" || r.Header.Get("Authorization") != "" {
			t.Errorf("unexpected request %s auth=%q", r.URL.Path, r.Header.Get("Authorization"))
		}
		fmt.Fprint(w, catalogueBody())
	})
	got, err := Catalogue(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []Model{
		{ID: "Mixed/Case-ID:free", Name: "[31mRed[0m", ContextLength: 200000},
		{ID: "a/no-modalities", Name: "a/no-modalities", ContextLength: 131072},
		{ID: "b/tools-text", Name: "Vendor: B Model", ContextLength: 1048576, MaxOutput: 65536, PromptPrice: 1.4, CompletionPrice: 4.4},
		{ID: "j/long-name", Name: strings.Repeat("é", 200)},
		{ID: "~google/gemini-neon-latest", Name: "N", ContextLength: 2000000},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d models: %+v", len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("model %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

// AC2: a body over 8 MiB is refused rather than buffered without bound.
func TestCatalogueBodyCap(t *testing.T) {
	fake(t, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"data":[`+strings.Repeat(" ", 8<<20)+`]}`)
	})
	if _, err := Catalogue(context.Background()); err == nil || !strings.Contains(err.Error(), "8 MiB") {
		t.Fatalf("err = %v, want the 8 MiB cap", err)
	}
}

// AC2: one fetch per hour; concurrent callers share one in-flight fetch; a
// failed refresh serves the last good list; with none the error is returned.
func TestCatalogueCacheSingleFlightAndFallback(t *testing.T) {
	at := clock(t)
	var hits atomic.Int32
	var fail atomic.Bool
	release := make(chan struct{})
	fake(t, func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		<-release
		if fail.Load() {
			http.Error(w, "down", http.StatusInternalServerError)
			return
		}
		fmt.Fprint(w, catalogueBody())
	})

	var wg sync.WaitGroup
	results := make(chan int, 8)
	for range 8 {
		wg.Go(func() {
			list, err := Catalogue(context.Background())
			if err != nil {
				t.Error(err)
			}
			results <- len(list)
		})
	}
	for hits.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond) // let the other callers queue on the flight
	close(release)
	wg.Wait()
	close(results)
	for n := range results {
		if n != 5 {
			t.Fatalf("a caller got %d models", n)
		}
	}
	if hits.Load() != 1 {
		t.Fatalf("%d fetches for concurrent callers, want 1", hits.Load())
	}

	if _, err := Catalogue(context.Background()); err != nil || hits.Load() != 1 {
		t.Fatalf("cached read: err=%v hits=%d", err, hits.Load())
	}
	advance(at, time.Hour+time.Second)
	fail.Store(true)
	if list, err := Catalogue(context.Background()); err != nil || len(list) != 5 || hits.Load() != 2 {
		t.Fatalf("failed refresh: %d models, err=%v, hits=%d", len(list), err, hits.Load())
	}

	resetCaches()
	if _, err := Catalogue(context.Background()); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("no good list: err = %v", err)
	}
}

const keyFixture = `{"data":{"label":"sk-or-v1-tes...","limit":100,"limit_remaining":74.5,"limit_reset":"monthly",
 "usage":25.5,"usage_daily":1.2,"usage_weekly":8.4,"usage_monthly":25.5,"is_free_tier":false,
 "is_provisioning_key":false,"is_management_key":false,"expires_at":"2027-01-31T00:00:00Z"}}`

// AC2: /key answers are type-checked; 401/403 reject the key, anything else
// is transient; provisioning keys and expiry are reported.
func TestCheckKey(t *testing.T) {
	var status atomic.Int32
	var body atomic.Value
	status.Store(http.StatusOK)
	body.Store(keyFixture)
	fake(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/key-moved" {
			t.Error("a redirect was followed")
		}
		if r.URL.Path != "/api/v1/key" || r.Header.Get("Authorization") != "Bearer sk-or-v1-test" {
			t.Errorf("unexpected request %s auth=%q", r.URL.Path, r.Header.Get("Authorization"))
		}
		if status.Load() == http.StatusFound {
			http.Redirect(w, r, "/api/v1/key-moved", http.StatusFound)
			return
		}
		w.WriteHeader(int(status.Load()))
		fmt.Fprint(w, body.Load().(string))
	})
	ctx := context.Background()

	k, err := CheckKey(ctx, "sk-or-v1-test")
	if err != nil {
		t.Fatal(err)
	}
	if k.Usage != 25.5 || k.UsageDaily != 1.2 || k.UsageWeekly != 8.4 || k.UsageMonthly != 25.5 ||
		k.Limit == nil || *k.Limit != 100 || k.LimitRemaining == nil || *k.LimitRemaining != 74.5 ||
		k.LimitReset != "monthly" || k.IsFreeTier || k.Provisioning ||
		!k.ExpiresAt.Equal(time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("parsed %+v", k)
	}

	for name, tc := range map[string]struct {
		body  string
		check func(KeyInfo) bool
	}{
		"unlimited": {`{"data":{"limit":null,"limit_remaining":null,"usage":3,"expires_at":null}}`, func(k KeyInfo) bool {
			return k.Limit == nil && k.LimitRemaining == nil && k.ExpiresAt.IsZero() && k.Usage == 3
		}},
		"provisioning": {`{"data":{"is_provisioning_key":true}}`, func(k KeyInfo) bool { return k.Provisioning }},
		"management":   {`{"data":{"is_management_key":true}}`, func(k KeyInfo) bool { return k.Provisioning }},
		"wrong types":  {`{"data":{"usage":"lots","limit":"100","is_free_tier":"yes","limit_reset":7,"expires_at":"soon"}}`, func(k KeyInfo) bool { return k == KeyInfo{} }},
		"free tier":    {`{"data":{"is_free_tier":true,"limit_remaining":0}}`, func(k KeyInfo) bool { return k.IsFreeTier && k.LimitRemaining != nil && *k.LimitRemaining == 0 }},
	} {
		body.Store(tc.body)
		k, err := CheckKey(ctx, "sk-or-v1-test")
		if err != nil || !tc.check(k) {
			t.Errorf("%s: %+v, %v", name, k, err)
		}
	}

	for _, s := range []int32{http.StatusUnauthorized, http.StatusForbidden} {
		status.Store(s)
		body.Store(`{"error":{"message":"User not found.","code":401}}`)
		if _, err := CheckKey(ctx, "sk-or-v1-test"); !errors.Is(err, ErrKeyRejected) {
			t.Errorf("HTTP %d: err = %v, want ErrKeyRejected", s, err)
		}
	}
	for _, s := range []int32{http.StatusInternalServerError, http.StatusFound} {
		status.Store(s)
		_, err := CheckKey(ctx, "sk-or-v1-test")
		if err == nil || errors.Is(err, ErrKeyRejected) || !strings.Contains(err.Error(), fmt.Sprintf("HTTP %d", s)) {
			t.Errorf("HTTP %d: err = %v, want a transient error naming the status", s, err)
		}
	}
	status.Store(http.StatusOK)
	for _, b := range []string{`not json`, `{"foo":1}`, `{"data":null}`, `{"data":[1]}`, `{"data":{}}` + strings.Repeat(" ", 64<<10)} {
		body.Store(b)
		if _, err := CheckKey(ctx, "sk-or-v1-test"); err == nil {
			t.Errorf("body %.20q: no error", b)
		}
	}
}

// AC2: credit is fetched at most once a minute per credential and key, a
// failure is remembered for a minute while the last good reading is served,
// and entries are bounded, keyed by key hash and dropped by Forget.
func TestCreditCache(t *testing.T) {
	at := clock(t)
	var hits atomic.Int32
	var fail atomic.Bool
	fake(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if fail.Load() {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		fmt.Fprintf(w, `{"data":{"usage":%d}}`, len(r.Header.Get("Authorization")))
	})
	ctx := context.Background()

	if _, _, ok := Cached("cred_a", "sk-or-v1-test"); ok {
		t.Fatal("a reading before any fetch")
	}
	k, checked, ok := Credit(ctx, "cred_a", "sk-or-v1-test")
	first := checked
	if !ok || k.Usage != float64(len("Bearer sk-or-v1-test")) || hits.Load() != 1 {
		t.Fatalf("first read: %+v %v hits=%d", k, ok, hits.Load())
	}
	advance(at, 30*time.Second)
	if _, checked, ok := Credit(ctx, "cred_a", "sk-or-v1-test"); !ok || !checked.Equal(first) || hits.Load() != 1 {
		t.Fatalf("within a minute: refetched (hits=%d)", hits.Load())
	}

	advance(at, 31*time.Second)
	fail.Store(true)
	if _, checked, ok := Credit(ctx, "cred_a", "sk-or-v1-test"); !ok || !checked.Equal(first) || hits.Load() != 2 {
		t.Fatalf("failed refresh: ok=%v checked=%v hits=%d", ok, checked, hits.Load())
	}
	advance(at, 30*time.Second)
	if _, _, ok := Credit(ctx, "cred_a", "sk-or-v1-test"); !ok || hits.Load() != 2 {
		t.Fatalf("failure not remembered: hits=%d", hits.Load())
	}
	if _, _, ok := Credit(ctx, "cred_never", "sk-or-v1-other"); ok || hits.Load() != 3 {
		t.Fatalf("a reading that never succeeded: ok=%v hits=%d", ok, hits.Load())
	}

	fail.Store(false)
	advance(at, 31*time.Second)
	if k, _, ok := Credit(ctx, "cred_a", "sk-or-v1-rotated"); !ok || k.Usage != float64(len("Bearer sk-or-v1-rotated")) || hits.Load() != 4 {
		t.Fatalf("new key under the same credential: %+v hits=%d", k, hits.Load())
	}
	if _, _, ok := Cached("cred_a", "sk-or-v1-test"); ok {
		t.Fatal("the old key's reading is still served")
	}

	Forget("cred_a")
	if _, _, ok := Cached("cred_a", "sk-or-v1-rotated"); ok {
		t.Fatal("Forget kept the reading")
	}
	if _, _, ok := Credit(ctx, "cred_a", "sk-or-v1-rotated"); !ok || hits.Load() != 5 {
		t.Fatalf("after Forget: hits=%d", hits.Load())
	}

	resetCaches()
	for i := range creditMax + 1 {
		advance(at, time.Millisecond)
		Credit(ctx, fmt.Sprintf("cred_%03d", i), "sk-or-v1-test")
	}
	if _, _, ok := Cached("cred_000", "sk-or-v1-test"); ok {
		t.Fatal("the oldest entry survived past the bound")
	}
	if _, _, ok := Cached(fmt.Sprintf("cred_%03d", creditMax), "sk-or-v1-test"); !ok {
		t.Fatal("the newest entry is missing")
	}
	credit.mu.Lock()
	n := len(credit.m)
	credit.mu.Unlock()
	if n != creditMax {
		t.Fatalf("%d entries, want %d", n, creditMax)
	}
}

// Concurrent readers of one credential share a single /key request.
func TestCreditSingleFlight(t *testing.T) {
	var hits atomic.Int32
	release := make(chan struct{})
	fake(t, func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		<-release
		fmt.Fprint(w, `{"data":{"usage":1}}`)
	})
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			if _, _, ok := Credit(context.Background(), "cred_a", "sk-or-v1-test"); !ok {
				t.Error("no reading")
			}
		})
	}
	for hits.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond)
	close(release)
	wg.Wait()
	if hits.Load() != 1 {
		t.Fatalf("%d requests, want 1", hits.Load())
	}
}
```

Run: `go test -count=1 ./internal/openrouter/`

Expected: build failure starting `internal/openrouter/openrouter_test.go:21:13: undefined: SetBaseURLForTest`

Step 2: implement

Create `internal/openrouter/openrouter.go`:

```go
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
		if unicode.IsControl(r) || unicode.IsSpace(r) {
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
		case unicode.IsControl(r) || r == utf8.RuneError:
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
```

Create `internal/openrouter/credit.go`:

```go
package openrouter

import (
	"context"
	"crypto/sha256"
	"sync"
	"time"
)

const (
	creditTTL = 60 * time.Second
	creditMax = 256
)

type creditEntry struct {
	keyHash  [32]byte
	created  time.Time
	info     KeyInfo
	infoAt   time.Time
	good     bool
	checked  time.Time // when the last fetch finished, good or failed
	inflight chan struct{}
}

var credit = struct {
	mu sync.Mutex
	m  map[string]*creditEntry
}{m: map[string]*creditEntry{}}

// Credit returns a credential's credit reading and when it was taken. /key is
// asked at most once a minute per credential and key; a failed fetch is also
// remembered for a minute, serving the last good reading meanwhile. ok is
// false when no fetch ever succeeded. Concurrent callers share one fetch.
func Credit(ctx context.Context, credID, key string) (KeyInfo, time.Time, bool) {
	h := sha256.Sum256([]byte(key))
	credit.mu.Lock()
	e := credit.m[credID]
	if e == nil || e.keyHash != h {
		if e == nil && len(credit.m) >= creditMax {
			evictOldestLocked()
		}
		e = &creditEntry{keyHash: h, created: now()}
		credit.m[credID] = e
	}
	if !e.checked.IsZero() && now().Sub(e.checked) < creditTTL {
		defer credit.mu.Unlock()
		return e.info, e.infoAt, e.good
	}
	if ch := e.inflight; ch != nil {
		credit.mu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
		}
		credit.mu.Lock()
		defer credit.mu.Unlock()
		return e.info, e.infoAt, e.good
	}
	ch := make(chan struct{})
	e.inflight = ch
	credit.mu.Unlock()

	info, err := CheckKey(ctx, key)

	credit.mu.Lock()
	defer credit.mu.Unlock()
	t := now()
	if err == nil {
		e.info, e.infoAt, e.good = info, t, true
	}
	e.checked, e.inflight = t, nil
	close(ch)
	return e.info, e.infoAt, e.good
}

// Cached returns the last good reading without fetching or waiting.
func Cached(credID, key string) (KeyInfo, time.Time, bool) {
	h := sha256.Sum256([]byte(key))
	credit.mu.Lock()
	defer credit.mu.Unlock()
	e := credit.m[credID]
	if e == nil || e.keyHash != h || !e.good {
		return KeyInfo{}, time.Time{}, false
	}
	return e.info, e.infoAt, true
}

// Forget drops a credential's reading, so the next Credit asks /key again.
func Forget(credID string) {
	credit.mu.Lock()
	delete(credit.m, credID)
	credit.mu.Unlock()
}

func evictOldestLocked() {
	var oldest string
	var at time.Time
	for id, e := range credit.m {
		if oldest == "" || e.created.Before(at) {
			oldest, at = id, e.created
		}
	}
	delete(credit.m, oldest)
}
```

Run: `go build ./... && go vet ./... && go test -race -count=1 ./internal/openrouter/`

Expected: `ok  github.com/p4u/claude-proxy/internal/openrouter` (6 tests: TestCatalogueFilterAndSanitise, TestCatalogueBodyCap, TestCatalogueCacheSingleFlightAndFallback, TestCheckKey, TestCreditCache, TestCreditSingleFlight); golangci-lint on the package: `0 issues.`

Step 3: commit

`git commit -m "feat(openrouter): read the catalogue and key credit" -- internal/openrouter/openrouter.go internal/openrouter/credit.go internal/openrouter/openrouter_test.go`

Interfaces this task provides to later tasks: `type openrouter.Model struct{ID, Name string; ContextLength, MaxOutput int; PromptPrice, CompletionPrice float64}` (JSON `id,name,context_length,max_output,prompt_usd_per_mtok,completion_usd_per_mtok`); `func Catalogue(ctx) ([]Model, error)`; `var ErrKeyRejected`; `type KeyInfo struct{Usage, UsageDaily, UsageWeekly, UsageMonthly float64; Limit, LimitRemaining *float64; LimitReset string; IsFreeTier bool; ExpiresAt time.Time; Provisioning bool}`; `func CheckKey(ctx, key string) (KeyInfo, error)`; `func Credit(ctx, credID, key string) (KeyInfo, time.Time, bool)`; `func Cached(credID, key string) (KeyInfo, time.Time, bool)`; `func Forget(credID string)`; `func SetBaseURLForTest(u string) (restore func())` (resets both caches).

### Task 3: key import: InsertKeyWithModels, ImportOpenRouterKey, refusals

Model: sonnet   Repo: /home/p4u/claude-proxy   Files: internal/creds/creds.go, internal/ingest/apikey.go, internal/ingest/openrouter.go (new), internal/ingest/openrouter_test.go (new)

Goal: store an OpenRouter key with catalogue-resolved models after a free `/key` check; refuse OpenRouter in `ImportKey` and `UpdateKeyEndpoint`; name a custom-host duplicate; refuse custom models that collide with an alias-only prefix (AC3, AC6 resolve rule).

Step 1: write the failing test

Create `internal/ingest/openrouter_test.go`:

```go
package ingest

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/openrouter"
	"github.com/p4u/claude-proxy/internal/provider"
)

const orCatalogue = `{"data":[
 {"id":"moonshotai/Kimi-K2","name":"MoonshotAI: Kimi K2","context_length":262144,
  "top_provider":{"max_completion_tokens":65536},"supported_parameters":["tools"]},
 {"id":"anthropic/claude-opus-4.5","name":"Anthropic: Claude Opus 4.5","context_length":1000000,
  "top_provider":{"max_completion_tokens":64000},"supported_parameters":["tools"]},
 {"id":"x/no-tools","name":"No tools","context_length":8192,"supported_parameters":[]}]}`

// orFake is a test OpenRouter: key answers GET /api/v1/key (status, body),
// catalogue answers GET /api/v1/models. It records every path it serves.
type orFake struct {
	mu        sync.Mutex
	paths     []string
	auth      []string
	keyStatus int
	keyBody   string
	catStatus int
}

func newORFake(t *testing.T) *orFake {
	t.Helper()
	f := &orFake{keyStatus: http.StatusOK, keyBody: `{"data":{"usage":1.5,"limit":null}}`, catStatus: http.StatusOK}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.paths = append(f.paths, r.Method+" "+r.URL.Path)
		f.auth = append(f.auth, r.Header.Get("Authorization"))
		switch r.URL.Path {
		case "/api/v1/key":
			w.WriteHeader(f.keyStatus)
			fmt.Fprint(w, f.keyBody)
		case "/api/v1/models":
			w.WriteHeader(f.catStatus)
			fmt.Fprint(w, orCatalogue)
		default:
			t.Errorf("unexpected OpenRouter request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusTeapot)
		}
	}))
	restore := openrouter.SetBaseURLForTest(srv.URL + "/api")
	t.Cleanup(func() { restore(); srv.Close() })
	// Nothing in the OpenRouter flow may fall back to a /v1/messages probe.
	stubVerify(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("key verified through %s, which costs money", r.URL.Path)
		w.WriteHeader(http.StatusTeapot)
	})
	return f
}

func (f *orFake) set(keyStatus int, keyBody string) {
	f.mu.Lock()
	f.keyStatus, f.keyBody = keyStatus, keyBody
	f.mu.Unlock()
}

func (f *orFake) seen() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.paths...)
}

// AC3: the selection is stored with the catalogue's metadata and casing, in
// selection order, de-duplicated; the key is checked for free at /key.
func TestImportOpenRouterKeyStoresCatalogueMetadata(t *testing.T) {
	db := keyTestDB(t)
	f := newORFake(t)
	c, warning, err := ImportOpenRouterKey(context.Background(), db, "", "  sk-or-v1-test  ",
		[]string{"ANTHROPIC/claude-opus-4.5", " moonshotai/kimi-k2 ", "Anthropic/Claude-Opus-4.5", ""}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if warning != "" {
		t.Errorf("warning = %q", warning)
	}
	want := []creds.Model{
		{ID: "anthropic/claude-opus-4.5", DisplayName: "Anthropic: Claude Opus 4.5", ContextWindow: 1000000, MaxOutput: 64000},
		{ID: "moonshotai/Kimi-K2", DisplayName: "MoonshotAI: Kimi K2", ContextWindow: 262144, MaxOutput: 65536},
	}
	got, err := creds.Get(context.Background(), db, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Provider != provider.OpenRouter || got.Label != "openrouter" || got.BaseURL != "" ||
		got.SubscriptionType != "" || got.Weight != 1 || got.AccessToken != "sk-or-v1-test" || got.RefreshToken != "" {
		t.Fatalf("stored %+v", got)
	}
	if !reflect.DeepEqual(got.Models, want) {
		t.Fatalf("models = %+v, want %+v", got.Models, want)
	}
	paths := f.seen()
	if !reflect.DeepEqual(paths, []string{"GET /api/v1/key", "GET /api/v1/models"}) {
		t.Fatalf("OpenRouter requests = %v", paths)
	}
	if f.auth[0] != "Bearer sk-or-v1-test" || f.auth[1] != "" {
		t.Fatalf("auth headers = %q", f.auth)
	}
}

// AC3: nothing is stored for a key or selection that cannot serve.
func TestImportOpenRouterKeyRefusals(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name      string
		key       string
		models    []string
		keyStatus int
		keyBody   string
		catStatus int
		want      string
	}{
		{name: "blank key", key: " ", models: []string{"moonshotai/kimi-k2"}, want: "API key is empty"},
		{name: "no models", key: "sk-or-v1-test", models: []string{" ", ""}, want: "select at least one OpenRouter model"},
		{name: "unknown model", key: "sk-or-v1-test", models: []string{"moonshotai/kimi-k2", "x/no-tools"}, want: "not an OpenRouter model with tool calling: x/no-tools"},
		{name: "rejected key", key: "sk-or-v1-test", models: []string{"moonshotai/kimi-k2"}, keyStatus: http.StatusUnauthorized,
			keyBody: `{"error":{"message":"User not found.","code":401}}`, want: "OpenRouter rejected the API key"},
		{name: "provisioning key", key: "sk-or-v1-test", models: []string{"moonshotai/kimi-k2"},
			keyBody: `{"data":{"is_provisioning_key":true}}`, want: "OpenRouter provisioning keys cannot run inference"},
		{name: "management key", key: "sk-or-v1-test", models: []string{"moonshotai/kimi-k2"},
			keyBody: `{"data":{"is_management_key":true}}`, want: "OpenRouter provisioning keys cannot run inference"},
		{name: "expired key", key: "sk-or-v1-test", models: []string{"moonshotai/kimi-k2"},
			keyBody: `{"data":{"expires_at":"2020-01-01T00:00:00Z"}}`, want: "the OpenRouter key has expired"},
		{name: "transient key check", key: "sk-or-v1-test", models: []string{"moonshotai/kimi-k2"},
			keyStatus: http.StatusInternalServerError, want: "HTTP 500"},
		{name: "catalogue down", key: "sk-or-v1-test", models: []string{"moonshotai/kimi-k2"},
			catStatus: http.StatusServiceUnavailable, want: "HTTP 503"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := keyTestDB(t)
			f := newORFake(t)
			if tc.keyStatus != 0 || tc.keyBody != "" {
				status, body := tc.keyStatus, tc.keyBody
				if status == 0 {
					status = http.StatusOK
				}
				f.set(status, body)
			}
			if tc.catStatus != 0 {
				f.mu.Lock()
				f.catStatus = tc.catStatus
				f.mu.Unlock()
			}
			_, _, err := ImportOpenRouterKey(ctx, db, "or", tc.key, tc.models, 0)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
			if list, _ := creds.List(ctx, db); len(list) != 0 {
				t.Fatalf("stored %d credentials", len(list))
			}
		})
	}
}

// AC3: a key with no credit left is stored, with a warning every surface shows.
func TestImportOpenRouterKeyWithoutCredit(t *testing.T) {
	db := keyTestDB(t)
	f := newORFake(t)
	f.set(http.StatusOK, `{"data":{"limit":10,"limit_remaining":0,"usage":10}}`)
	c, warning, err := ImportOpenRouterKey(context.Background(), db, "empty", "sk-or-v1-test", []string{"moonshotai/kimi-k2"}, 3)
	if err != nil {
		t.Fatal(err)
	}
	if c.Label != "empty" || c.Weight != 3 {
		t.Fatalf("stored %+v", c)
	}
	if !strings.Contains(warning, "no credit left") {
		t.Fatalf("warning = %q", warning)
	}
}

// AC3: the duplicate check stays provider-blind and names a custom-host copy.
func TestImportOpenRouterKeyDuplicates(t *testing.T) {
	ctx := context.Background()
	db := keyTestDB(t)
	newORFake(t)
	custom, err := creds.InsertCustomKey(ctx, db, "or-as-custom", "sk-or-v1-dup", "https://openrouter.ai/api", []creds.Model{{ID: "anthropic/claude-x"}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := creds.InsertKey(ctx, db, provider.GLM, "zai", "", "sk-or-v1-glm", "", 1); err != nil {
		t.Fatal(err)
	}
	_, _, err = ImportOpenRouterKey(ctx, db, "", "sk-or-v1-dup", []string{"moonshotai/kimi-k2"}, 0)
	want := "that API key is already stored as custom host or-as-custom (" + custom.ID + "); delete it first to add the key as OpenRouter"
	if err == nil || err.Error() != want {
		t.Fatalf("custom duplicate: %v", err)
	}
	if _, _, err := ImportOpenRouterKey(ctx, db, "", "sk-or-v1-glm", []string{"moonshotai/kimi-k2"}, 0); err == nil || err.Error() != "that API key is already in the pool" {
		t.Fatalf("other duplicate: %v", err)
	}
}

// AC3: the generic key importer and the endpoint mover refuse OpenRouter.
func TestImportKeyAndEndpointRefuseOpenRouter(t *testing.T) {
	ctx := context.Background()
	db := keyTestDB(t)
	newORFake(t)
	for _, ep := range []string{"", "https://evil.example"} {
		if _, err := ImportKey(ctx, db, provider.OpenRouter, "or", "", "sk-or-v1-test", ep, 0); err == nil || !strings.Contains(err.Error(), "use the OpenRouter flow") {
			t.Errorf("ImportKey(endpoint %q): %v", ep, err)
		}
	}
	c, err := creds.InsertKeyWithModels(ctx, db, provider.OpenRouter, "or", "sk-or-v1-test", []creds.Model{{ID: "moonshotai/Kimi-K2"}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, ep := range []string{"", "https://evil.example"} {
		if _, err := UpdateKeyEndpoint(ctx, db, c.ID, ep); err == nil || err.Error() != "OpenRouter has a fixed endpoint" {
			t.Errorf("UpdateKeyEndpoint(%q): %v", ep, err)
		}
	}
	if got, _ := creds.Get(ctx, db, c.ID); got.BaseURL != "" {
		t.Fatalf("base_url = %q", got.BaseURL)
	}
}

// AC6: editing keeps stored models that left the catalogue and refreshes the
// metadata of the others.
func TestResolveOpenRouterModelsKeepsStored(t *testing.T) {
	newORFake(t)
	stored := []creds.Model{
		{ID: "gone/model", DisplayName: "Gone", ContextWindow: 32000, MaxOutput: 4000},
		{ID: "moonshotai/Kimi-K2", DisplayName: "old name", ContextWindow: 1},
	}
	got, err := ResolveOpenRouterModels(context.Background(), []string{"GONE/model", "moonshotai/kimi-k2"}, stored)
	if err != nil {
		t.Fatal(err)
	}
	want := []creds.Model{stored[0], {ID: "moonshotai/Kimi-K2", DisplayName: "MoonshotAI: Kimi K2", ContextWindow: 262144, MaxOutput: 65536}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if _, err := ResolveOpenRouterModels(context.Background(), []string{"other/gone"}, stored); err == nil {
		t.Fatal("an ID neither stored nor offered was accepted")
	}
}

// A custom host model advertised under an alias-only prefix would be routed
// to that provider instead of the host, so it is refused.
func TestCustomModelAliasCollision(t *testing.T) {
	for _, tc := range []struct {
		p    provider.ID
		id   string
		want string
	}{
		{provider.Custom, "or-foo", "model id or-foo collides with the OpenRouter alias"},
		{provider.Custom, "PM-glm", "model id PM-glm collides with the Privatemode alias"},
		{provider.CustomOpenAI, "or-foo", ""},
		{provider.Custom, "orca", ""},
	} {
		err := CheckCustomModelAliases(tc.p, []creds.Model{{ID: "fine"}, {ID: tc.id}})
		if (tc.want == "") != (err == nil) || (err != nil && err.Error() != tc.want) {
			t.Errorf("%s %s: err = %v, want %q", tc.p, tc.id, err, tc.want)
		}
	}

	db := keyTestDB(t)
	stubVerify(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		fmt.Fprint(w, `{"type":"message","model":"or-foo","content":[]}`)
	})
	_, _, err := ImportCustomHost(context.Background(), db, "h", "https://host.example", "k", []creds.Model{{ID: "or-foo"}}, 1)
	if err == nil || err.Error() != "model id or-foo collides with the OpenRouter alias" {
		t.Fatalf("ImportCustomHost: %v", err)
	}
	if list, _ := creds.List(context.Background(), db); len(list) != 0 {
		t.Fatalf("stored %d credentials", len(list))
	}
}
```

Run: `go test -count=1 ./internal/ingest/`

Expected: build failure starting `internal/ingest/openrouter_test.go:83:21: undefined: ImportOpenRouterKey` … `undefined: creds.InsertKeyWithModels`

Step 2: implement

Create `internal/ingest/openrouter.go`:

```go
package ingest

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/openrouter"
	"github.com/p4u/claude-proxy/internal/provider"
	"github.com/p4u/claude-proxy/internal/store"
)

var errNoOpenRouterModels = errors.New("select at least one OpenRouter model")

// ImportOpenRouterKey verifies an OpenRouter key with GET /v1/key, which
// spends nothing, resolves the selected models against OpenRouter's catalogue
// and stores both. warning is set for a key stored with no credit left.
func ImportOpenRouterKey(ctx context.Context, db *store.DB, label, apiKey string, modelIDs []string, weight int) (*creds.Credential, string, error) {
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		return nil, "", errors.New("API key is empty")
	}
	if !hasNonBlank(modelIDs) {
		return nil, "", errNoOpenRouterModels
	}
	if err := checkDuplicateKey(ctx, db, apiKey); err != nil {
		return nil, "", err
	}
	info, err := openrouter.CheckKey(ctx, apiKey)
	switch {
	case err != nil:
		return nil, "", err
	case info.Provisioning:
		return nil, "", errors.New("OpenRouter provisioning keys cannot run inference")
	case !info.ExpiresAt.IsZero() && !info.ExpiresAt.After(time.Now()):
		return nil, "", errors.New("the OpenRouter key has expired")
	}
	// Without the catalogue's windows a 1M model would be advertised as 200K,
	// so the add fails rather than storing bare IDs.
	models, err := ResolveOpenRouterModels(ctx, modelIDs, nil)
	if err != nil {
		return nil, "", err
	}
	if label == "" {
		label = string(provider.OpenRouter)
	}
	c, err := creds.InsertKeyWithModels(ctx, db, provider.OpenRouter, label, apiKey, models, weight)
	if err != nil {
		return nil, "", err
	}
	var warning string
	if info.LimitRemaining != nil && *info.LimitRemaining <= 0 {
		warning = "the OpenRouter key has no credit left; its requests fail until it is topped up"
	}
	return c, warning, nil
}

// ResolveOpenRouterModels maps selected IDs onto OpenRouter's tool-capable
// catalogue, case-insensitively, in selection order and in the catalogue's
// casing. An ID in stored (the credential's current models) that has left the
// catalogue keeps its stored metadata; any other unknown ID is refused.
func ResolveOpenRouterModels(ctx context.Context, ids []string, stored []creds.Model) ([]creds.Model, error) {
	catalogue, err := openrouter.Catalogue(ctx)
	if err != nil {
		return nil, err
	}
	offered := make(map[string]openrouter.Model, len(catalogue))
	for _, m := range catalogue {
		offered[strings.ToLower(m.ID)] = m
	}
	kept := make(map[string]creds.Model, len(stored))
	for _, m := range stored {
		kept[strings.ToLower(m.ID)] = m
	}
	var out []creds.Model
	seen := map[string]bool{}
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		low := strings.ToLower(id)
		if id == "" || seen[low] {
			continue
		}
		seen[low] = true
		if m, ok := offered[low]; ok {
			out = append(out, creds.Model{ID: m.ID, DisplayName: m.Name, ContextWindow: m.ContextLength, MaxOutput: m.MaxOutput})
			continue
		}
		if m, ok := kept[low]; ok {
			out = append(out, m)
			continue
		}
		return nil, fmt.Errorf("not an OpenRouter model with tool calling: %s", id)
	}
	if len(out) == 0 {
		return nil, errNoOpenRouterModels
	}
	return out, nil
}

// CheckCustomModelAliases refuses custom-host model IDs whose advertised name
// starts with an alias-only prefix (claude-or-, claude-pm-): ForModel would
// send that name to OpenRouter or Privatemode instead of the host.
func CheckCustomModelAliases(p provider.ID, models []creds.Model) error {
	for _, m := range models {
		id := strings.TrimSpace(m.ID)
		if owner, ok := provider.AliasOwner(provider.AdvertisedID(id, p)); ok {
			return fmt.Errorf("model id %s collides with the %s alias", id, owner.Name)
		}
	}
	return nil
}

// checkDuplicateKey is provider-blind, but names a custom-host copy of the key
// so an operator moving it to OpenRouter knows what to delete.
func checkDuplicateKey(ctx context.Context, db *store.DB, apiKey string) error {
	list, err := creds.List(ctx, db)
	if err != nil {
		return fmt.Errorf("duplicate check: %w", err)
	}
	for _, c := range list {
		if c.AccessToken != apiKey {
			continue
		}
		if c.Provider == provider.Custom || c.Provider == provider.CustomOpenAI {
			return fmt.Errorf("that API key is already stored as custom host %s (%s); delete it first to add the key as OpenRouter", c.Label, c.ID)
		}
		return errors.New("that API key is already in the pool")
	}
	return nil
}

func hasNonBlank(ids []string) bool {
	for _, id := range ids {
		if strings.TrimSpace(id) != "" {
			return true
		}
	}
	return false
}
```

Apply this diff:

```diff
diff --git a/internal/creds/creds.go b/internal/creds/creds.go
index a765dd3..3cbf80e 100644
--- a/internal/creds/creds.go
+++ b/internal/creds/creds.go
@@ -175,6 +175,12 @@ func InsertKey(ctx context.Context, db *store.DB, p provider.ID, label, plan, ap
 	return insert(ctx, db, p, baseURL, nil, label, plan, apiKey, "", keyExpiry(), time.Time{}, weight, "")
 }
 
+// InsertKeyWithModels stores a static API key with the models selected for
+// it, on the provider's fixed endpoint (OpenRouter).
+func InsertKeyWithModels(ctx context.Context, db *store.DB, p provider.ID, label, apiKey string, models []Model, weight int) (*Credential, error) {
+	return insert(ctx, db, p, "", models, label, "", apiKey, "", keyExpiry(), time.Time{}, weight, "")
+}
+
 // InsertCustomKey stores a key for a custom Anthropic-compatible host, which
 // carries its own base URL and model catalogue.
 func InsertCustomKey(ctx context.Context, db *store.DB, label, apiKey, baseURL string, models []Model, weight int) (*Credential, error) {
diff --git a/internal/ingest/apikey.go b/internal/ingest/apikey.go
index fbd66f8..76be5d7 100644
--- a/internal/ingest/apikey.go
+++ b/internal/ingest/apikey.go
@@ -101,6 +101,9 @@ func ImportKey(ctx context.Context, db *store.DB, p provider.ID, label, plan, ap
 	if p == provider.Codex || p == provider.Gemini {
 		return nil, fmt.Errorf("%s subscriptions are managed through OAuth", provider.Get(p).Name)
 	}
+	if p == provider.OpenRouter {
+		return nil, fmt.Errorf("%s keys are added with their model selection — use the OpenRouter flow", provider.Get(p).Name)
+	}
 
 	dup, err := creds.HasAccessToken(ctx, db, apiKey)
 	if err != nil {
@@ -150,6 +153,9 @@ func UpdateKeyEndpoint(ctx context.Context, db *store.DB, id, endpoint string) (
 	if provider.Get(p).Refreshable {
 		return nil, fmt.Errorf("%s credentials are OAuth and have a fixed endpoint", provider.Get(p).Name)
 	}
+	if provider.Get(p).FixedEndpoint {
+		return nil, fmt.Errorf("%s has a fixed endpoint", provider.Get(p).Name)
+	}
 
 	baseURL, err := provider.ResolveEndpoint(p, endpoint)
 	if err != nil {
@@ -530,6 +536,9 @@ func ImportCustomHost(ctx context.Context, db *store.DB, label, baseURL, apiKey
 	if len(p.Models) == 0 {
 		return nil, p, fmt.Errorf("no models discovered; supply at least one model name")
 	}
+	if err := CheckCustomModelAliases(provider.Custom, p.Models); err != nil {
+		return nil, p, err
+	}
 	if apiKey != "" {
 		dup, err := creds.HasAccessToken(ctx, db, apiKey)
 		if err != nil {
@@ -561,6 +570,9 @@ func ImportCustomOpenAIHost(ctx context.Context, db *store.DB, label, baseURL, a
 	if len(p.Models) == 0 {
 		return nil, p, fmt.Errorf("no models discovered; supply at least one model name")
 	}
+	if err := CheckCustomModelAliases(provider.CustomOpenAI, p.Models); err != nil {
+		return nil, p, err
+	}
 	if apiKey != "" {
 		dup, err := creds.HasAccessToken(ctx, db, apiKey)
 		if err != nil {
```

Run: `go build ./... && go vet ./... && go test -race -count=1 ./internal/ingest/ ./internal/creds/`

Expected: `ok  github.com/p4u/claude-proxy/internal/ingest` and `ok  github.com/p4u/claude-proxy/internal/creds` (new: TestImportOpenRouterKeyStoresCatalogueMetadata, TestImportOpenRouterKeyRefusals with 9 subtests, TestImportOpenRouterKeyWithoutCredit, TestImportOpenRouterKeyDuplicates, TestImportKeyAndEndpointRefuseOpenRouter, TestResolveOpenRouterModelsKeepsStored, TestCustomModelAliasCollision).

Step 3: commit

`git commit -m "feat(ingest): add openrouter keys with a verified model selection" -- internal/creds/creds.go internal/ingest/apikey.go internal/ingest/openrouter.go internal/ingest/openrouter_test.go`

Interfaces this task provides to later tasks: `func creds.InsertKeyWithModels(ctx, db, p provider.ID, label, apiKey string, models []creds.Model, weight int) (*creds.Credential, error)`; `func ingest.ImportOpenRouterKey(ctx, db, label, apiKey string, modelIDs []string, weight int) (*creds.Credential, string /*warning*/, error)`; `func ingest.ResolveOpenRouterModels(ctx, ids []string, stored []creds.Model) ([]creds.Model, error)`; `func ingest.CheckCustomModelAliases(p provider.ID, models []creds.Model) error`. Error strings relied on later: "select at least one OpenRouter model", "not an OpenRouter model with tool calling: <id>", "OpenRouter has a fixed endpoint", warning prefix "the OpenRouter key has no credit left".

### Task 4: proxy: OpenRouter catalogue, openAIRoute fall-through, observe-only

Model: opus   Repo: /home/p4u/claude-proxy   Files: internal/proxy/models1m.go, internal/proxy/openaiapi.go, internal/proxy/proxy.go, internal/proxy/openrouter_test.go (new)

Goal: advertise the union of selected models as `claude-or-<id>` (with `[1m]` rows), list them as `openrouter/<id>` on `/openai/v1`, route both forms, keep the haiku observe-only rule Anthropic-only (AC4 routing/catalogue, AC10, AC11).

Step 1: write the failing test

Create `internal/proxy/openrouter_test.go`:

```go
package proxy

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/pool"
	"github.com/p4u/claude-proxy/internal/provider"
	"github.com/p4u/claude-proxy/internal/sessionbind"
	"github.com/p4u/claude-proxy/internal/store"
)

// orUpstream is a fake openrouter.ai. The handler's transport sends every
// request for https://openrouter.ai to it, so a passing test also proves the
// proxy addressed the fixed endpoint.
type orUpstream struct {
	mu   sync.Mutex
	reqs []orRequest
}

type orRequest struct {
	URL, Auth, Model string
	Body             map[string]any
}

func (u *orUpstream) requests() []orRequest {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]orRequest(nil), u.reqs...)
}

type orTransport struct {
	target *url.URL
	up     *orUpstream
}

func (t *orTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Host != "openrouter.ai" || req.URL.Scheme != "https" {
		return nil, fmt.Errorf("request left openrouter.ai: %s", req.URL)
	}
	var body map[string]any
	if req.Body != nil {
		raw, _ := io.ReadAll(req.Body)
		_ = json.Unmarshal(raw, &body)
		req.Body = io.NopCloser(strings.NewReader(string(raw)))
	}
	model, _ := body["model"].(string)
	t.up.mu.Lock()
	t.up.reqs = append(t.up.reqs, orRequest{URL: req.URL.String(), Auth: req.Header.Get("Authorization"), Model: model, Body: body})
	t.up.mu.Unlock()
	out := req.Clone(req.Context())
	out.URL.Scheme, out.URL.Host, out.Host = t.target.Scheme, t.target.Host, t.target.Host
	return http.DefaultTransport.RoundTrip(out)
}

// orSetup builds a handler whose OpenRouter traffic reaches upstream.
func orSetup(t *testing.T, upstream http.HandlerFunc) (*Handler, *store.DB, *orUpstream) {
	t.Helper()
	srv := httptest.NewServer(upstream)
	t.Cleanup(srv.Close)
	db, err := store.Open(filepath.Join(t.TempDir(), "or.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	h := New(db, pool.New(db), creds.NewRefresher(db), slog.New(slog.NewTextHandler(io.Discard, nil)))
	target, _ := url.Parse(srv.URL)
	up := &orUpstream{}
	h.client = &http.Client{Transport: &orTransport{target: target, up: up}}
	return h, db, up
}

func orKey(t *testing.T, db *store.DB, key string, models ...creds.Model) *creds.Credential {
	t.Helper()
	c, err := creds.InsertKeyWithModels(context.Background(), db, provider.OpenRouter, key, key, models, 1)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

var (
	orKimi = creds.Model{ID: "moonshotai/kimi-k2", DisplayName: "MoonshotAI: Kimi K2", ContextWindow: 262144, MaxOutput: 65536}
	orOpus = creds.Model{ID: "anthropic/claude-opus-4.5", DisplayName: "Anthropic: Claude Opus 4.5", ContextWindow: 1000000, MaxOutput: 64000}
	orX    = creds.Model{ID: "x", DisplayName: "X", ContextWindow: 128000}
)

func serveORMessage(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprint(w, `{"id":"msg_1","type":"message","role":"assistant","model":"x","content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":3,"output_tokens":2}}`)
}

func serveORChat(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprint(w, `{"id":"c1","object":"chat.completion","model":"moonshotai/kimi-k2","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":2}}`)
}

func orPost(h *Handler, path, body string, header map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range header {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

type catalogueRow struct {
	ID             string `json:"id"`
	DisplayName    string `json:"display_name"`
	MaxInputTokens int64  `json:"max_input_tokens"`
	MaxTokens      int64  `json:"max_tokens"`
}

func catalogueRows(t *testing.T, h *Handler) map[string]catalogueRow {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/models", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("models = %d %s", w.Code, w.Body.String())
	}
	var env struct {
		Data []catalogueRow `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	out := map[string]catalogueRow{}
	for _, r := range env.Data {
		out[r.ID] = r
	}
	return out
}

// AC4: the union of the selections on usable keys is advertised as
// claude-or-<id> with OpenRouter's name, window and max output, plus a [1m]
// row for 1M windows; a disabled key's models disappear. No upstream call.
func TestOpenRouterCatalogue(t *testing.T) {
	h, db, up := orSetup(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("catalogue reached upstream: %s", r.URL)
	})
	orKey(t, db, "sk-or-v1-a", orKimi, orOpus)
	orKey(t, db, "sk-or-v1-b", creds.Model{ID: "Moonshotai/Kimi-K2", DisplayName: "dup"}, creds.Model{ID: "x/y:free", DisplayName: "Y", ContextWindow: 128000})
	off := orKey(t, db, "sk-or-v1-c", creds.Model{ID: "only/disabled", DisplayName: "D"})
	if err := creds.SetStatus(context.Background(), db, off.ID, creds.StatusDisabled); err != nil {
		t.Fatal(err)
	}

	got := catalogueRows(t, h)
	want := map[string]catalogueRow{
		"claude-or-moonshotai/kimi-k2":            {DisplayName: "MoonshotAI: Kimi K2 (OpenRouter)", MaxInputTokens: 262144, MaxTokens: 65536},
		"claude-or-anthropic/claude-opus-4.5[1m]": {DisplayName: "Anthropic: Claude Opus 4.5 (1M context) (OpenRouter)", MaxInputTokens: 1000000, MaxTokens: 64000},
		"claude-or-anthropic/claude-opus-4.5":     {DisplayName: "Anthropic: Claude Opus 4.5 (OpenRouter)", MaxInputTokens: 1000000, MaxTokens: 64000},
		"claude-or-x/y:free":                      {DisplayName: "Y (OpenRouter)", MaxInputTokens: 128000},
	}
	if len(got) != len(want) {
		t.Fatalf("advertised %v", got)
	}
	for id, w := range want {
		w.ID = id
		if got[id] != w {
			t.Errorf("%s = %+v, want %+v", id, got[id], w)
		}
	}
	if n := len(up.requests()); n != 0 {
		t.Fatalf("%d upstream requests", n)
	}
}

// AC4: OpenRouter IDs contain "/", so only a registry provider ID before the
// first "/" selects the <provider>/<model> form; anything else falls through
// to the custom-host and alias lookups.
func TestOpenAIRouteOpenRouter(t *testing.T) {
	list := []*creds.Credential{{ID: "c1", Provider: provider.CustomOpenAI, Models: []creds.Model{{ID: "org/Model"}}}}
	for _, tc := range []struct {
		model, wantProv, wantWire string
		ok                        bool
	}{
		{"openrouter/moonshotai/kimi-k2", "openrouter", "moonshotai/kimi-k2", true},
		{"claude-or-moonshotai/kimi-k2", "openrouter", "moonshotai/kimi-k2", true},
		{"openrouter/openrouter/auto", "openrouter", "openrouter/auto", true},
		{"openrouter/x:free", "openrouter", "x:free", true},
		{"OpenRouter/x", "openrouter", "x", true},
		{"claude-openai-org/model", "custom_openai", "org/Model", true},
		{"custom_openai/org/model", "custom_openai", "org/Model", true},
		{"anthropic/claude-x", "", "", false},
		{"glm/glm-4.7", "", "", false},
		{"vendor/model", "", "", false},
		{"openrouter/", "", "", false},
	} {
		p, wire, _, ok := openAIRoute(list, tc.model)
		if ok != tc.ok || string(p) != tc.wantProv || wire != tc.wantWire {
			t.Errorf("openAIRoute(%q) = %q %q %v, want %q %q %v", tc.model, p, wire, ok, tc.wantProv, tc.wantWire, tc.ok)
		}
	}
}

// AC4: /openai/v1/models lists the selection as openrouter/<id>, once each.
func TestOpenRouterOpenAIModels(t *testing.T) {
	h, db, _ := orSetup(t, serveORMessage)
	orKey(t, db, "sk-or-v1-a", orKimi, orOpus)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, OpenAIBasePath+"/models", nil))
	var env struct {
		Data []struct {
			ID            string `json:"id"`
			OwnedBy       string `json:"owned_by"`
			Name          string `json:"name"`
			ContextLength int64  `json:"context_length"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("%v: %s", err, w.Body.String())
	}
	if len(env.Data) != 2 || env.Data[0].ID != "openrouter/anthropic/claude-opus-4.5" || env.Data[1].ID != "openrouter/moonshotai/kimi-k2" ||
		env.Data[1].OwnedBy != "openrouter" || env.Data[1].ContextLength != 262144 || env.Data[1].Name != "MoonshotAI: Kimi K2 (OpenRouter)" {
		t.Fatalf("models = %s", w.Body.String())
	}
}

// AC4: Messages and Chat Completions reach https://openrouter.ai/api with the
// key as a Bearer token and the native model name.
func TestOpenRouterForwarding(t *testing.T) {
	h, db, up := orSetup(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/chat/completions") {
			serveORChat(w, r)
			return
		}
		serveORMessage(w, r)
	})
	orKey(t, db, "sk-or-v1-a", orX, orKimi)

	w := orPost(h, "/v1/messages", `{"model":"claude-or-x","max_tokens":8,"messages":[{"role":"user","content":"hi"}]}`,
		map[string]string{"X-Api-Key": "client-key"})
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"model":"claude-or-x"`) {
		t.Fatalf("messages = %d %s", w.Code, w.Body.String())
	}
	w = orPost(h, OpenAIBasePath+"/chat/completions", `{"model":"openrouter/moonshotai/kimi-k2","messages":[{"role":"user","content":"hi"}]}`, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("chat = %d %s", w.Code, w.Body.String())
	}
	reqs := up.requests()
	if len(reqs) != 2 {
		t.Fatalf("upstream requests = %+v", reqs)
	}
	if reqs[0].URL != "https://openrouter.ai/api/v1/messages" || reqs[0].Auth != "Bearer sk-or-v1-a" || reqs[0].Model != "x" {
		t.Errorf("messages upstream = %+v", reqs[0])
	}
	if reqs[1].URL != "https://openrouter.ai/api/v1/chat/completions" || reqs[1].Auth != "Bearer sk-or-v1-a" || reqs[1].Model != "moonshotai/kimi-k2" {
		t.Errorf("chat upstream = %+v", reqs[1])
	}
}

// AC10: an SSE comment before message_start passes through, the client sees
// its own model name, and request_log keeps the native model, the token
// counts and the provider-scoped conversation ID.
func TestOpenRouterStreamingMessages(t *testing.T) {
	h, db, _ := orSetup(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, ": OPENROUTER PROCESSING\n\n"+
			"event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"m1\",\"type\":\"message\",\"role\":\"assistant\",\"model\":\"x\",\"content\":[],\"usage\":{\"input_tokens\":11,\"output_tokens\":1,\"cache_creation_input_tokens\":5,\"cache_read_input_tokens\":7}}}\n\n"+
			"event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n"+
			"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"hi\"}}\n\n"+
			"event: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\n"+
			"event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":4}}\n\n"+
			"event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
	})
	orKey(t, db, "sk-or-v1-a", orX)
	w := orPost(h, "/v1/messages", `{"model":"claude-or-x","stream":true,"max_tokens":8,"messages":[{"role":"user","content":"hi"}]}`,
		map[string]string{"X-Router-Conversation-ID": "conv-1"})
	body := w.Body.String()
	if w.Code != http.StatusOK || !strings.HasPrefix(body, ": OPENROUTER PROCESSING\n\n") ||
		!strings.Contains(body, `"model":"claude-or-x"`) || strings.Contains(body, `"model":"x"`) {
		t.Fatalf("stream = %d %q", w.Code, body)
	}
	var model, conv string
	var in, out, cc, cr int64
	if err := db.QueryRow(`SELECT model, conv_id, input_tokens, output_tokens, cache_creation_tokens, cache_read_tokens FROM request_log`).
		Scan(&model, &conv, &in, &out, &cc, &cr); err != nil {
		t.Fatal(err)
	}
	if model != "x" || conv != "openrouter:conv-1" || in != 11 || out != 4 || cc != 5 || cr != 7 {
		t.Fatalf("request_log = %s %s %d %d %d %d", model, conv, in, out, cc, cr)
	}
}

// AC10: a streamed Chat Completions request asks for usage and is metered.
func TestOpenRouterStreamingChatMetered(t *testing.T) {
	h, db, up := orSetup(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, ": OPENROUTER PROCESSING\n\n"+
			"data: {\"id\":\"c1\",\"model\":\"moonshotai/kimi-k2\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"hi\"}}]}\n\n"+
			"data: {\"id\":\"c1\",\"model\":\"moonshotai/kimi-k2\",\"choices\":[],\"usage\":{\"prompt_tokens\":9,\"completion_tokens\":3,\"prompt_tokens_details\":{\"cached_tokens\":4}}}\n\n"+
			"data: [DONE]\n\n")
	})
	orKey(t, db, "sk-or-v1-a", orKimi)
	w := orPost(h, OpenAIBasePath+"/chat/completions", `{"model":"openrouter/moonshotai/kimi-k2","stream":true,"messages":[{"role":"user","content":"hi"}]}`, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("chat = %d %s", w.Code, w.Body.String())
	}
	opts, _ := up.requests()[0].Body["stream_options"].(map[string]any)
	if opts["include_usage"] != true {
		t.Fatalf("stream_options = %v", up.requests()[0].Body["stream_options"])
	}
	var in, out, cr int64
	if err := db.QueryRow(`SELECT input_tokens, output_tokens, cache_read_tokens FROM request_log`).Scan(&in, &out, &cr); err != nil {
		t.Fatal(err)
	}
	if in != 5 || out != 3 || cr != 4 {
		t.Fatalf("request_log tokens = %d %d %d", in, out, cr)
	}
}

// AC10: the haiku shortcut belongs to Anthropic. An OpenRouter haiku request
// is a main request, so it records the session binding.
func TestOpenRouterHaikuIsNotObserveOnly(t *testing.T) {
	h, db, _ := orSetup(t, serveORMessage)
	orKey(t, db, "sk-or-v1-a", creds.Model{ID: "anthropic/claude-haiku-4.5", DisplayName: "Haiku"})
	w := orPost(h, "/v1/messages", `{"model":"claude-or-anthropic/claude-haiku-4.5","max_tokens":8,"messages":[{"role":"user","content":"hi"}]}`,
		map[string]string{sessionbind.Header: "session-0001"})
	if w.Code != http.StatusOK {
		t.Fatalf("haiku = %d %s", w.Code, w.Body.String())
	}
	if h.Sessions.Len() != 1 {
		t.Fatal("an OpenRouter haiku request was treated as observe-only")
	}
}

// AC11: a custom host pointing at openrouter.ai keeps its own claude-<id>
// alias and key after an OpenRouter credential is added.
func TestCustomOpenRouterHostStillRoutes(t *testing.T) {
	h, db, up := orSetup(t, serveORMessage)
	if _, err := creds.InsertCustomKey(context.Background(), db, "or-custom", "sk-or-v1-custom", "https://openrouter.ai/api",
		[]creds.Model{{ID: "anthropic/claude-x"}}, 1); err != nil {
		t.Fatal(err)
	}
	orKey(t, db, "sk-or-v1-new", creds.Model{ID: "anthropic/claude-x", DisplayName: "X"})
	for _, model := range []string{"claude-anthropic/claude-x", "claude-or-anthropic/claude-x"} {
		if w := orPost(h, "/v1/messages", `{"model":"`+model+`","max_tokens":8,"messages":[{"role":"user","content":"hi"}]}`, nil); w.Code != http.StatusOK {
			t.Fatalf("%s = %d %s", model, w.Code, w.Body.String())
		}
	}
	reqs := up.requests()
	if len(reqs) != 2 || reqs[0].Auth != "Bearer sk-or-v1-custom" || reqs[0].Model != "anthropic/claude-x" ||
		reqs[1].Auth != "Bearer sk-or-v1-new" || reqs[1].Model != "anthropic/claude-x" {
		t.Fatalf("upstream = %+v", reqs)
	}
}
```

Run: `go test -count=1 -run 'OpenRouter|CustomOpenRouter|OpenAIRoute' ./internal/proxy/`

Expected: four failures — `--- FAIL: TestOpenRouterCatalogue … advertised map[]`, `--- FAIL: TestOpenAIRouteOpenRouter … openAIRoute("claude-or-moonshotai/kimi-k2") = "" "" false, want "openrouter" "moonshotai/kimi-k2" true` (and `claude-openai-org/model`), `--- FAIL: TestOpenRouterOpenAIModels … models = {"data":[],"object":"list"}`, `--- FAIL: TestOpenRouterHaikuIsNotObserveOnly … an OpenRouter haiku request was treated as observe-only`. TestOpenRouterForwarding, TestOpenRouterStreamingMessages, TestOpenRouterStreamingChatMetered and TestCustomOpenRouterHostStillRoutes already pass after Tasks 1-3; they are regression guards (the transport rejects any host but openrouter.ai).

Step 2: implement

Apply this diff:

```diff
diff --git a/internal/proxy/models1m.go b/internal/proxy/models1m.go
index 2c79b27..5d469ad 100644
--- a/internal/proxy/models1m.go
+++ b/internal/proxy/models1m.go
@@ -721,15 +721,19 @@ func (h *Handler) serveModels(w http.ResponseWriter, r *http.Request, start time
 	for _, p := range provider.All() {
 		// Custom hosts have no single catalogue: each credential declares its
 		// own, so they are merged from the credential list rather than fetched.
-		if p.ID == provider.Custom || p.ID == provider.CustomOpenAI {
+		// OpenRouter's is the operator's selection, stored the same way.
+		if p.ID == provider.Custom || p.ID == provider.CustomOpenAI || p.ID == provider.OpenRouter {
 			entries := customModels(list, p.ID)
 			if len(entries) == 0 {
 				continue
 			}
+			if p.Augment1M {
+				entries = augment1M(entries)
+			}
 			merged = append(merged, advertise(entries, p)...)
 			answered++
 			lastErr = nil
-			h.log.Info("models custom catalogue", "models", len(entries))
+			h.log.Info("models credential catalogue", "provider", string(p.ID), "models", len(entries))
 			continue
 		}
 		cred, perr := pickFrom(list, p.ID)
diff --git a/internal/proxy/openaiapi.go b/internal/proxy/openaiapi.go
index 78511e7..c4732ad 100644
--- a/internal/proxy/openaiapi.go
+++ b/internal/proxy/openaiapi.go
@@ -43,9 +43,12 @@ func openAIModelID(p provider.ID, native string) string { return string(p) + "/"
 // with either client.
 func openAIRoute(list []*creds.Credential, model string) (provider.ID, string, customMatch, bool) {
 	model = strings.TrimSpace(model)
-	if pfx, rest, found := strings.Cut(model, "/"); found && rest != "" {
+	// The <provider>/<model> form applies only when a registry provider ID
+	// precedes the first "/": OpenRouter's own IDs (vendor/model) and some
+	// custom models contain slashes and route through the lookups below.
+	if pfx, rest, found := strings.Cut(model, "/"); found && rest != "" && provider.Valid(provider.ID(strings.ToLower(pfx))) {
 		p := provider.ID(strings.ToLower(pfx))
-		if !provider.Valid(p) || !provider.Get(p).OpenAIChat {
+		if !provider.Get(p).OpenAIChat {
 			return "", "", customMatch{}, false
 		}
 		if p == provider.CustomOpenAI {
diff --git a/internal/proxy/proxy.go b/internal/proxy/proxy.go
index db38f8b..1264a85 100644
--- a/internal/proxy/proxy.go
+++ b/internal/proxy/proxy.go
@@ -190,9 +190,12 @@ func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
 		// Account affinity is safety state, not an elective-rebalance setting:
 		// latch it even while rebalancing is disabled, before emergency binding.
 		accountBound := directSubscription && !portableRebalanceRequest(body)
+		// Haiku is Claude Code's background model on Anthropic; on another
+		// provider a model naming it is the one the user picked.
+		backgroundHaiku := prov == provider.Anthropic && strings.Contains(requestModel(body), "haiku")
 		opts := pool.RequestOptions{
 			Rebalance:    h.RebalanceSessions && directSubscription && !accountBound,
-			ObserveOnly:  r.URL.Path == "/v1/messages/count_tokens" || strings.Contains(requestModel(body), "haiku"),
+			ObserveOnly:  r.URL.Path == "/v1/messages/count_tokens" || backgroundHaiku,
 			AccountBound: accountBound,
 		}
 		if opts.Rebalance {
```

Run: `go build ./... && go vet ./... && go test -race -count=1 ./internal/proxy/`

Expected: `ok  github.com/p4u/claude-proxy/internal/proxy` (all existing proxy tests, including TestOpenAIRoute, still pass).

Step 3: commit

`git commit -m "feat(proxy): advertise and route openrouter models on both surfaces" -- internal/proxy/models1m.go internal/proxy/openaiapi.go internal/proxy/proxy.go internal/proxy/openrouter_test.go`

Interfaces this task provides to later tasks: test helpers in package proxy: `orSetup(t, http.HandlerFunc) (*Handler, *store.DB, *orUpstream)`, `orKey(t, db, key string, models ...creds.Model) *creds.Credential`, `orPost(h, path, body string, header map[string]string) *httptest.ResponseRecorder`, `(*orUpstream).requests() []orRequest{URL, Auth, Model string; Body map[string]any}`, fixtures `orKimi`, `orOpus`, `orX`, `serveORMessage`, `serveORChat`. `openAIRoute` takes `<provider>/` only for registry provider IDs.

### Task 5: selection enforcement on both surfaces

Model: opus   Repo: /home/p4u/claude-proxy   Files: internal/proxy/proxy.go, internal/proxy/openaiapi.go, internal/proxy/openrouter.go (new), internal/proxy/openrouter_select_test.go (new)

Goal: refuse any OpenRouter model not selected on an active or limited key with a local 404 and `X-Router-Reason: model-not-selected`, before the user limit and any binding, logged like a user-quota block (AC4 refusal).

Step 2 creates `internal/proxy/openrouter.go` exactly as below; Task 6 then adds `openRouterCreditCooldown` to it through its diff.

Step 1: write the failing test

Create `internal/proxy/openrouter_select_test.go`:

```go
package proxy

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/usertoken"
)

// AC4: a model no usable OpenRouter key selected is refused locally on both
// surfaces, before metering and binding, and nothing reaches OpenRouter.
func TestOpenRouterUnselectedModelRefused(t *testing.T) {
	h, db, up := orSetup(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/chat/completions") {
			serveORChat(w, r)
			return
		}
		serveORMessage(w, r)
	})
	ctx := context.Background()
	orKey(t, db, "sk-or-v1-a", orX)
	off := orKey(t, db, "sk-or-v1-off", creds.Model{ID: "only/disabled"})
	if err := creds.SetStatus(ctx, db, off.ID, creds.StatusDisabled); err != nil {
		t.Fatal(err)
	}
	// An exhausted user still gets the 404: the selection check runs first.
	user := mkUser(t, db, "alice", 10, 3600)
	addUsageRow(t, db, user.ID, time.Now().Add(-time.Minute), 0, 100)

	for _, tc := range []struct{ path, model, kind string }{
		{"/v1/messages", "claude-or-unselected/model", "not_found_error"},
		{"/v1/messages", "claude-or-only/disabled", "not_found_error"},
		{"/v1/messages/count_tokens", "claude-or-unselected/model", "not_found_error"},
		{OpenAIBasePath + "/chat/completions", "openrouter/unselected/model", "model_not_found"},
		{OpenAIBasePath + "/chat/completions", "claude-or-unselected/model", "model_not_found"},
	} {
		req := httptest.NewRequest(http.MethodPost, tc.path,
			strings.NewReader(`{"model":"`+tc.model+`","max_tokens":8,"messages":[{"role":"user","content":"hi"}]}`))
		req = req.WithContext(usertoken.WithIdentity(req.Context(), identityFor(user)))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		var e struct {
			Error struct {
				Type    string `json:"type"`
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &e)
		got := e.Error.Type
		if strings.HasPrefix(tc.path, OpenAIBasePath) {
			got = e.Error.Code
		}
		if w.Code != http.StatusNotFound || w.Header().Get("X-Router-Reason") != "model-not-selected" || got != tc.kind ||
			!strings.Contains(e.Error.Message, tc.model) {
			t.Errorf("%s %s = %d %q %s", tc.path, tc.model, w.Code, w.Header().Get("X-Router-Reason"), w.Body.String())
		}
	}
	if n := len(up.requests()); n != 0 {
		t.Fatalf("%d requests reached OpenRouter", n)
	}
	var refused, bindings int
	if err := db.QueryRow(`SELECT COUNT(*) FROM request_log WHERE status_code=404 AND credential_id='' AND conv_id=''
		AND output_tokens=0 AND user_token_id=?`, user.ID).Scan(&refused); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM conversations`).Scan(&bindings); err != nil {
		t.Fatal(err)
	}
	if refused != 5 || bindings != 0 {
		t.Fatalf("request_log refusals = %d, bindings = %d", refused, bindings)
	}
}

// Selected models are matched case-insensitively and stay served while their
// key is limited.
func TestOpenRouterSelectedModelServed(t *testing.T) {
	h, db, up := orSetup(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/chat/completions") {
			serveORChat(w, r)
			return
		}
		serveORMessage(w, r)
	})
	c := orKey(t, db, "sk-or-v1-a", orX, orKimi)
	if w := orPost(h, "/v1/messages", `{"model":"claude-or-X","max_tokens":8,"messages":[{"role":"user","content":"hi"}]}`, nil); w.Code != http.StatusOK {
		t.Fatalf("messages = %d %s", w.Code, w.Body.String())
	}
	if err := creds.SetStatus(context.Background(), db, c.ID, creds.StatusLimited); err != nil {
		t.Fatal(err)
	}
	if w := orPost(h, OpenAIBasePath+"/chat/completions", `{"model":"openrouter/MoonshotAI/Kimi-K2","messages":[{"role":"user","content":"hi"}]}`, nil); w.Code != http.StatusOK {
		t.Fatalf("chat on a limited key = %d %s", w.Code, w.Body.String())
	}
	if n := len(up.requests()); n != 2 {
		t.Fatalf("%d upstream requests, want 2", n)
	}
}
```

Run: `go test -count=1 -run 'OpenRouterUnselected|OpenRouterSelected' ./internal/proxy/`

Expected: `--- FAIL: TestOpenRouterUnselectedModelRefused` with `/v1/messages claude-or-unselected/model = 429 "user-quota" …`, `/v1/messages/count_tokens … = 200 "" …`, `/openai/v1/chat/completions openrouter/unselected/model = 200 "" …` and `3 requests reached OpenRouter`. TestOpenRouterSelectedModelServed already passes (guard).

Step 2: implement

Create `internal/proxy/openrouter.go`:

```go
package proxy

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/provider"
)

// openRouterSelected reports whether wire is, case-insensitively, one of the
// models selected on an active or limited OpenRouter key. Only those are
// served: per-user limits count output tokens alone, so an open route would
// let any user spend the key on any model OpenRouter sells.
func openRouterSelected(list []*creds.Credential, wire string) bool {
	wire = strings.TrimSpace(wire)
	for _, c := range list {
		if credProvider(c) != provider.OpenRouter || (c.Status != creds.StatusActive && c.Status != creds.StatusLimited) {
			continue
		}
		for _, m := range c.Models {
			if strings.EqualFold(strings.TrimSpace(m.ID), wire) {
				return true
			}
		}
	}
	return false
}

// refuseUnselected answers a request for an unselected OpenRouter model
// locally: nothing is bound or sent upstream, and the attempt is logged like
// a user-quota block, with no credential and no tokens.
func (h *Handler) refuseUnselected(w http.ResponseWriter, r *http.Request, start time.Time, requested string, txBytes int64) {
	msg := "proxy: model " + requested + " is not selected on any OpenRouter key"
	w.Header().Set("X-Router-Reason", "model-not-selected")
	if IsOpenAIPath(r.URL.Path) {
		openAIError(w, http.StatusNotFound, "invalid_request_error", "model_not_found", msg)
	} else {
		body, _ := json.Marshal(map[string]any{
			"type":  "error",
			"error": map[string]any{"type": "not_found_error", "message": msg},
		})
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write(body)
	}
	h.log.Warn("openrouter model not selected; refused", "model", requested, "path", r.URL.Path)
	h.logRequest(r.Context(), r.URL.Path, "", "", http.StatusNotFound, txBytes, 0, time.Since(start), tokenUsage{Model: requested})
}
```

Apply this diff:

```diff
diff --git a/internal/proxy/openaiapi.go b/internal/proxy/openaiapi.go
index c4732ad..29f2b36 100644
--- a/internal/proxy/openaiapi.go
+++ b/internal/proxy/openaiapi.go
@@ -156,6 +156,10 @@ func (h *Handler) serveOpenAIChat(w http.ResponseWriter, r *http.Request, start
 			"proxy: model "+requested+" is not served by the OpenAI-compatible API; see GET "+OpenAIBasePath+"/models")
 		return
 	}
+	if prov == provider.OpenRouter && !openRouterSelected(list, wire) {
+		h.refuseUnselected(w, r, start, requested, int64(len(body)))
+		return
+	}
 	if h.enforceUserLimit(w, r, start, int64(len(body))) {
 		return
 	}
diff --git a/internal/proxy/proxy.go b/internal/proxy/proxy.go
index 1264a85..ea25cc4 100644
--- a/internal/proxy/proxy.go
+++ b/internal/proxy/proxy.go
@@ -123,6 +123,20 @@ func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
 		return
 	}
 
+	// OpenRouter serves only the models an operator selected; anything else
+	// is refused here, before metering and before any credential is bound.
+	if needsSticky(r) && providerFor(r, body) == provider.OpenRouter {
+		list, lerr := creds.List(r.Context(), h.db)
+		if lerr != nil {
+			http.Error(w, "proxy: "+lerr.Error(), http.StatusBadGateway)
+			return
+		}
+		if !openRouterSelected(list, provider.WireModel(requestedModel)) {
+			h.refuseUnselected(w, r, start, requestedModel, int64(len(body)))
+			return
+		}
+	}
+
 	// Per-user usage cap: checked before any credential is bound so a blocked
 	// request never touches credential state (see userlimit.go).
 	if h.enforceUserLimit(w, r, start, int64(len(body))) {
```

Run: `go build ./... && go vet ./... && go test -race -count=1 ./internal/proxy/`

Expected: `ok  github.com/p4u/claude-proxy/internal/proxy`.

Step 3: commit

`git commit -m "feat(proxy): serve only the openrouter models an operator selected" -- internal/proxy/proxy.go internal/proxy/openaiapi.go internal/proxy/openrouter.go internal/proxy/openrouter_select_test.go`

Interfaces this task provides to later tasks: `func openRouterSelected(list []*creds.Credential, wire string) bool`; `func (h *Handler) refuseUnselected(w, r, start time.Time, requested string, txBytes int64)` (OpenAI-shaped body on `/openai/v1`, Anthropic-shaped otherwise).

### Task 6: 402 out of credit and the limited-pin move

Model: opus   Repo: /home/p4u/claude-proxy   Files: internal/proxy/proxy.go, internal/proxy/openrouter.go, internal/pool/pool.go, internal/pool/openrouter_test.go (new), internal/proxy/openrouter_credit_test.go (new)

Goal: an OpenRouter 402 limits the key for 10 minutes, is relayed unchanged and drops its cached credit; a pin on a limited OpenRouter key moves to an active one (AC5).

Step 1: write the failing test

Create `internal/pool/openrouter_test.go`:

```go
package pool

import (
	"context"
	"testing"
	"time"

	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/provider"
	"github.com/p4u/claude-proxy/internal/store"
)

func openRouterKeys(t *testing.T, db *store.DB, keys ...string) []*creds.Credential {
	t.Helper()
	var out []*creds.Credential
	for _, k := range keys {
		c, err := creds.InsertKeyWithModels(context.Background(), db, provider.OpenRouter, k, k, []creds.Model{{ID: "x"}}, 1)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, c)
	}
	return out
}

func acquireOpenRouter(t *testing.T, p *Pool, conv string) *Lease {
	t.Helper()
	l, err := p.AcquireScoped(context.Background(), conv, provider.OpenRouter, "", nil, RequestOptions{})
	if err != nil {
		t.Fatal(err)
	}
	l.Release(false)
	return l
}

// AC5: a pin on a limited OpenRouter key moves to an active OpenRouter key on
// its next request; with no active key, or once the cooldown has passed, it
// stays.
func TestLimitedOpenRouterPinMoves(t *testing.T) {
	db, anthropic := setup(t)
	ors := openRouterKeys(t, db, "sk-or-v1-a", "sk-or-v1-b")
	a, b := ors[0], ors[1]
	p := New(db)
	now := time.Now()
	bindRow(t, db, KeyScoped("moves", provider.OpenRouter, ""), a.ID, now)
	bindRow(t, db, KeyScoped("expired", provider.OpenRouter, ""), b.ID, now)
	bindRow(t, db, "main", anthropic[0].ID, now)
	ctx := context.Background()
	if err := creds.MarkLimited(ctx, db, a.ID, now.Add(10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := creds.MarkLimited(ctx, db, anthropic[0].ID, now.Add(10*time.Minute)); err != nil {
		t.Fatal(err)
	}

	if l := acquireOpenRouter(t, p, "moves"); l.Credential.ID != b.ID || !l.IsNew || boundTo(t, db, "openrouter:moves") != b.ID {
		t.Fatalf("limited pin: %+v", l)
	}
	// Anthropic main bindings keep their limited pin, as before.
	if l := acquireAs(t, p, "main", RequestOptions{}); l.Credential.ID != anthropic[0].ID || l.IsNew {
		t.Fatalf("anthropic main binding moved: %+v", l)
	}

	// A cooldown that has passed is not a reason to move.
	if err := creds.MarkLimited(ctx, db, b.ID, now.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if l := acquireOpenRouter(t, p, "expired"); l.Credential.ID != b.ID || l.IsNew {
		t.Fatalf("expired cooldown moved the pin: %+v", l)
	}

	// With every OpenRouter key limited the pin stays for the upstream's answer.
	if err := creds.MarkLimited(ctx, db, b.ID, now.Add(10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	bindRow(t, db, KeyScoped("stuck", provider.OpenRouter, ""), a.ID, now)
	for range 10 {
		if l := acquireOpenRouter(t, p, "stuck"); l.Credential.ID != a.ID || l.IsNew {
			t.Fatalf("no active key: moved to %+v", l)
		}
	}
}
```

Create `internal/proxy/openrouter_credit_test.go`:

```go
package proxy

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/openrouter"
	"github.com/p4u/claude-proxy/internal/pool"
	"github.com/p4u/claude-proxy/internal/provider"
	"github.com/p4u/claude-proxy/internal/store"
)

const orNoCredit = `{"error":{"message":"Insufficient credits. Add more using https://openrouter.ai/credits","code":402}}`

// broke answers 402 to key A and serves every other key.
func broke(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") == "Bearer sk-or-v1-a" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusPaymentRequired)
		fmt.Fprint(w, orNoCredit)
		return
	}
	if strings.HasSuffix(r.URL.Path, "/chat/completions") {
		serveORChat(w, r)
		return
	}
	serveORMessage(w, r)
}

func assertOutOfCredit(t *testing.T, db *store.DB, w *httptest.ResponseRecorder, id string) {
	t.Helper()
	if w.Code != http.StatusPaymentRequired || w.Body.String() != orNoCredit || w.Header().Get("Retry-After") != "" {
		t.Fatalf("402 relay = %d %q Retry-After=%q", w.Code, w.Body.String(), w.Header().Get("Retry-After"))
	}
	c, err := creds.Get(context.Background(), db, id)
	if err != nil {
		t.Fatal(err)
	}
	if c.Status != creds.StatusLimited || c.RetryAfter == nil || c.ErrorCount != 1 {
		t.Fatalf("after a 402: %+v", c)
	}
	if left := time.Until(*c.RetryAfter); left < 9*time.Minute || left > 10*time.Minute+5*time.Second {
		t.Fatalf("retry_after in %v, want about 10 minutes", left)
	}
}

// AC5: a 402 is relayed unchanged and limits the key for ten minutes; new and
// existing conversations then go to another active OpenRouter key, and the
// key's cached credit reading is dropped.
func TestOpenRouterOutOfCreditMessages(t *testing.T) {
	h, db, up := orSetup(t, broke)
	ctx := context.Background()
	a := orKey(t, db, "sk-or-v1-a", orX)
	keySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"data":{"usage":1}}`)
	}))
	t.Cleanup(keySrv.Close)
	t.Cleanup(openrouter.SetBaseURLForTest(keySrv.URL + "/api"))
	if _, _, ok := openrouter.Credit(ctx, a.ID, "sk-or-v1-a"); !ok {
		t.Fatal("credit not primed")
	}

	msg := `{"model":"claude-or-x","max_tokens":8,"messages":[{"role":"user","content":"hi"}]}`
	conv := func(id string) map[string]string { return map[string]string{"X-Router-Conversation-ID": id} }
	assertOutOfCredit(t, db, orPost(h, "/v1/messages", msg, conv("conv-1")), a.ID)
	if _, _, ok := openrouter.Cached(a.ID, "sk-or-v1-a"); ok {
		t.Fatal("the credit reading survived the 402")
	}

	// A single key stays pinned and the client keeps getting OpenRouter's 402.
	if w := orPost(h, "/v1/messages", msg, conv("conv-1")); w.Code != http.StatusPaymentRequired {
		t.Fatalf("single key retry = %d %s", w.Code, w.Body.String())
	}

	b := orKey(t, db, "sk-or-v1-b", orX)
	for _, id := range []string{"conv-2", "conv-1"} {
		if w := orPost(h, "/v1/messages", msg, conv(id)); w.Code != http.StatusOK {
			t.Fatalf("%s after a second key = %d %s", id, w.Code, w.Body.String())
		}
	}
	reqs := up.requests()
	if len(reqs) != 4 || reqs[1].Auth != "Bearer sk-or-v1-a" || reqs[2].Auth != "Bearer sk-or-v1-b" || reqs[3].Auth != "Bearer sk-or-v1-b" {
		t.Fatalf("upstream keys = %+v", reqs)
	}
	var pinned string
	if err := db.QueryRow(`SELECT credential_id FROM conversations WHERE id='openrouter:conv-1'`).Scan(&pinned); err != nil || pinned != b.ID {
		t.Fatalf("conv-1 pinned to %q (%v), want %s", pinned, err, b.ID)
	}
}

// AC5: the same rule holds on the OpenAI-compatible surface.
func TestOpenRouterOutOfCreditChat(t *testing.T) {
	h, db, up := orSetup(t, broke)
	a := orKey(t, db, "sk-or-v1-a", orKimi)
	chat := `{"model":"openrouter/moonshotai/kimi-k2","messages":[{"role":"user","content":"hi"}]}`
	conv := map[string]string{"X-Router-Conversation-ID": "chat-1"}
	assertOutOfCredit(t, db, orPost(h, OpenAIBasePath+"/chat/completions", chat, conv), a.ID)
	orKey(t, db, "sk-or-v1-b", orKimi)
	if w := orPost(h, OpenAIBasePath+"/chat/completions", chat, conv); w.Code != http.StatusOK {
		t.Fatalf("after a second key = %d %s", w.Code, w.Body.String())
	}
	if reqs := up.requests(); len(reqs) != 2 || reqs[1].Auth != "Bearer sk-or-v1-b" {
		t.Fatalf("upstream keys = %+v", reqs)
	}
}

// AC5: other providers keep relaying a 402 without touching the credential.
func TestGLM402LeavesStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusPaymentRequired)
		fmt.Fprint(w, `{"error":{"message":"balance"}}`)
	}))
	t.Cleanup(srv.Close)
	db, err := store.Open(filepath.Join(t.TempDir(), "glm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	c, err := creds.InsertKey(context.Background(), db, provider.GLM, "zai", "", "glm-key", srv.URL, 1)
	if err != nil {
		t.Fatal(err)
	}
	h := New(db, pool.New(db), creds.NewRefresher(db), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if w := orPost(h, "/v1/messages", `{"model":"glm-4.7","max_tokens":8,"messages":[{"role":"user","content":"hi"}]}`, nil); w.Code != http.StatusPaymentRequired {
		t.Fatalf("relay = %d", w.Code)
	}
	got, _ := creds.Get(context.Background(), db, c.ID)
	if got.Status != creds.StatusActive || got.RetryAfter != nil {
		t.Fatalf("GLM credential after a 402: %+v", got)
	}
}
```

Run: `go test -count=1 -run 'OutOfCredit|GLM402' ./internal/proxy/ && go test -count=1 -run LimitedOpenRouter ./internal/pool/`

Expected: `--- FAIL: TestOpenRouterOutOfCreditMessages … after a 402: &{… Provider:openrouter … Status:active RetryAfter:<nil> …}`, the same for TestOpenRouterOutOfCreditChat, and `--- FAIL: TestLimitedOpenRouterPinMoves … limited pin: &{… IsNew:false …}`. TestGLM402LeavesStatus already passes (guard).

Step 2: implement

Apply this diff:

```diff
diff --git a/internal/pool/pool.go b/internal/pool/pool.go
index 3672765..184d385 100644
--- a/internal/pool/pool.go
+++ b/internal/pool/pool.go
@@ -245,11 +245,13 @@ func (p *Pool) bindOnce(ctx context.Context, convID string, prov provider.ID, sc
 				return nil, false, serr
 			}
 			// A child binding has no user switch, so it leaves a pin cooling
-			// down after a 429 for an active credential, if there is one.
-			limitedChild := family != "" && !saturated && limitedNow(c, time.Now())
-			if (saturated || limitedChild) && !accountBound {
+			// down after a 429 for an active credential, if there is one. So
+			// does an OpenRouter pin: any key serves any model, and a key out
+			// of credit would otherwise answer 402 on every turn.
+			limitedMove := (family != "" || prov == provider.OpenRouter) && !saturated && limitedNow(c, time.Now())
+			if (saturated || limitedMove) && !accountBound {
 				pick := p.pickActiveLocked
-				if limitedChild {
+				if limitedMove {
 					pick = p.pickActiveOnly
 				}
 				newCredID, perr := pick(ctx, tx, prov, allowed)
diff --git a/internal/proxy/openrouter.go b/internal/proxy/openrouter.go
index a7c4cd4..e1f3a14 100644
--- a/internal/proxy/openrouter.go
+++ b/internal/proxy/openrouter.go
@@ -10,6 +10,11 @@ import (
 	"github.com/p4u/claude-proxy/internal/provider"
 )
 
+// openRouterCreditCooldown is how long a key that answered 402 stays limited.
+// The janitor then reactivates it, so about one new conversation per cooldown
+// probes whether it was topped up.
+const openRouterCreditCooldown = 10 * time.Minute
+
 // openRouterSelected reports whether wire is, case-insensitively, one of the
 // models selected on an active or limited OpenRouter key. Only those are
 // served: per-user limits count output tokens alone, so an open route would
diff --git a/internal/proxy/proxy.go b/internal/proxy/proxy.go
index ea25cc4..c64797a 100644
--- a/internal/proxy/proxy.go
+++ b/internal/proxy/proxy.go
@@ -15,6 +15,7 @@ import (
 
 	"github.com/p4u/claude-proxy/internal/codexgateway"
 	"github.com/p4u/claude-proxy/internal/creds"
+	"github.com/p4u/claude-proxy/internal/openrouter"
 	"github.com/p4u/claude-proxy/internal/pool"
 	"github.com/p4u/claude-proxy/internal/provider"
 	"github.com/p4u/claude-proxy/internal/router"
@@ -663,6 +664,16 @@ func (h *Handler) forward(w http.ResponseWriter, r *http.Request, body []byte, r
 				"rl_requests_reset", resp.Header.Get("Anthropic-Ratelimit-Requests-Reset"),
 			)
 		}()
+	} else if resp.StatusCode == http.StatusPaymentRequired && up.ID == provider.OpenRouter && r.Method == http.MethodPost &&
+		(r.URL.Path == "/v1/messages" || r.URL.Path == OpenAIBasePath+"/chat/completions") {
+		// Out of credit. OpenRouter also sends 402 for one request costing
+		// more than what is left; the key is nearly empty either way.
+		retryAt := time.Now().Add(openRouterCreditCooldown)
+		_ = creds.MarkLimited(r.Context(), h.db, cred.ID, retryAt)
+		_ = creds.MarkError(r.Context(), h.db, cred.ID)
+		openrouter.Forget(cred.ID)
+		h.log.Warn("upstream 402; marked credential limited",
+			"cred", cred.ID, "label", cred.Label, "retry_after", retryAt.Format(time.RFC3339))
 	} else if resp.StatusCode == http.StatusOK {
 		_ = creds.MarkSuccess(r.Context(), h.db, cred.ID)
 	} else if resp.StatusCode >= 400 {
```

Run: `go build ./... && go vet ./... && go test -race -count=1 ./internal/proxy/ ./internal/pool/`

Expected: `ok  github.com/p4u/claude-proxy/internal/proxy` and `ok  github.com/p4u/claude-proxy/internal/pool` (TestLimitedChildMoves unchanged and passing).

Step 3: commit

`git commit -m "feat(proxy): rest an openrouter key that ran out of credit" -- internal/proxy/proxy.go internal/proxy/openrouter.go internal/pool/pool.go internal/pool/openrouter_test.go internal/proxy/openrouter_credit_test.go`

Interfaces this task provides to later tasks: `const openRouterCreditCooldown = 10 * time.Minute` (package proxy); in `bindLocked` the limited move now applies to `family != "" || prov == provider.OpenRouter`.

### Task 7: claudio: Anthropic-only family defaults

Model: sonnet   Repo: /home/p4u/claude-proxy   Files: internal/claudioapi/claudioapi.go, internal/claudioapi/openrouter_test.go (new)

Goal: an OpenRouter (or any aliased) `[1m]` row can never become a claudio family default; pool health lists `openrouter` (AC9).

Step 1: write the failing test

Create `internal/claudioapi/openrouter_test.go`:

```go
package claudioapi_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func getJSON(t *testing.T, h http.Handler, path string, v any) {
	t.Helper()
	rw := httptest.NewRecorder()
	h.ServeHTTP(rw, httptest.NewRequest(http.MethodGet, path, nil))
	if rw.Code != http.StatusOK {
		t.Fatalf("%s = %d %s", path, rw.Code, rw.Body.String())
	}
	if err := json.NewDecoder(rw.Body).Decode(v); err != nil {
		t.Fatal(err)
	}
}

// AC9: an OpenRouter (or any aliased) [1m] row never becomes a family default,
// even when it is the only one or comes first; it is labelled openrouter.
func TestOpenRouterNeverAFamilyDefault(t *testing.T) {
	onlyOR := []map[string]any{
		{"id": "claude-or-anthropic/claude-opus-4.5[1m]", "display_name": "Opus 4.5 (1M context) (OpenRouter)", "max_input_tokens": float64(1_000_000)},
		{"id": "claude-or-anthropic/claude-opus-4.5", "display_name": "Opus 4.5 (OpenRouter)", "max_input_tokens": float64(1_000_000)},
	}
	mux, _ := setupHandler(t, &fakeCatalogue{ok: true, entries: onlyOR, refreshedAt: time.Now()})
	var cfg struct {
		Env map[string]string `json:"env"`
	}
	getJSON(t, mux, "/v1/claudio/config", &cfg)
	if v, ok := cfg.Env["ANTHROPIC_DEFAULT_OPUS_MODEL"]; ok {
		t.Fatalf("ANTHROPIC_DEFAULT_OPUS_MODEL = %q from an OpenRouter row", v)
	}
	var models struct {
		Data []struct {
			ID                 string `json:"id"`
			Provider           string `json:"provider"`
			RecommendedDefault bool   `json:"recommended_default"`
		} `json:"data"`
	}
	getJSON(t, mux, "/v1/claudio/models", &models)
	if len(models.Data) != 2 || models.Data[0].Provider != "openrouter" || models.Data[0].RecommendedDefault {
		t.Fatalf("models = %+v", models.Data)
	}

	mixed := append(onlyOR, map[string]any{"id": "claude-opus-5-5[1m]", "display_name": "Opus 5.5 (1M context)", "max_input_tokens": float64(1_000_000)})
	mux, _ = setupHandler(t, &fakeCatalogue{ok: true, entries: mixed, refreshedAt: time.Now()})
	getJSON(t, mux, "/v1/claudio/config", &cfg)
	if got := cfg.Env["ANTHROPIC_DEFAULT_OPUS_MODEL"]; got != "claude-opus-5-5[1m]" {
		t.Fatalf("ANTHROPIC_DEFAULT_OPUS_MODEL = %q", got)
	}
}

// AC9: pool health has an openrouter row.
func TestPoolHealthListsOpenRouter(t *testing.T) {
	mux, _ := setupHandler(t, &fakeCatalogue{})
	var health struct {
		Providers []struct {
			Name   string `json:"name"`
			Status string `json:"status"`
		} `json:"providers"`
	}
	getJSON(t, mux, "/v1/claudio/pool/health", &health)
	for _, p := range health.Providers {
		if p.Name == "openrouter" {
			if p.Status != "unavailable" {
				t.Fatalf("openrouter with no key = %q", p.Status)
			}
			return
		}
	}
	t.Fatalf("providers = %+v", health.Providers)
}
```

Run: `go test -count=1 -run OpenRouter ./internal/claudioapi/`

Expected: `--- FAIL: TestOpenRouterNeverAFamilyDefault … ANTHROPIC_DEFAULT_OPUS_MODEL = "claude-or-anthropic/claude-opus-4.5[1m]" from an OpenRouter row`. TestPoolHealthListsOpenRouter already passes after Task 1 (guard).

Step 2: implement

Apply this diff:

```diff
diff --git a/internal/claudioapi/claudioapi.go b/internal/claudioapi/claudioapi.go
index 8fb69eb..23ac5b4 100644
--- a/internal/claudioapi/claudioapi.go
+++ b/internal/claudioapi/claudioapi.go
@@ -306,10 +306,7 @@ func (h *Handler) serveConfig(w http.ResponseWriter, r *http.Request) {
 		// preserving upstream ordering which is newest-first on Anthropic).
 		for _, e := range entries {
 			id, _ := e["id"].(string)
-			if !strings.HasSuffix(id, "[1m]") {
-				continue
-			}
-			fam := modelFamily(id)
+			fam := defaultFamily(id)
 			if fam == "" {
 				continue
 			}
@@ -328,6 +325,16 @@ func (h *Handler) serveConfig(w http.ResponseWriter, r *http.Request) {
 	})
 }
 
+// defaultFamily is the family a catalogue row may be the default for: only
+// an Anthropic "[1m]" row qualifies. An aliased row (claude-or-anthropic/…)
+// also names a family, but is billed elsewhere.
+func defaultFamily(id string) string {
+	if !strings.HasSuffix(id, "[1m]") || provider.ForModel(id) != provider.Anthropic {
+		return ""
+	}
+	return modelFamily(id)
+}
+
 // modelFamily extracts the family name (fable/opus/sonnet/haiku) from a model
 // ID. The [1m] suffix is stripped before matching. Returns "" for unrecognised
 // IDs.
@@ -418,10 +425,7 @@ func pickDefaults(entries []map[string]any) map[string]bool {
 	defaults := make(map[string]bool)
 	for _, e := range entries {
 		id, _ := e["id"].(string)
-		if !strings.HasSuffix(id, "[1m]") {
-			continue
-		}
-		fam := modelFamily(id)
+		fam := defaultFamily(id)
 		if fam == "" || seen[fam] {
 			continue
 		}
```

Run: `go build ./... && go vet ./... && go test -race -count=1 ./internal/claudioapi/`

Expected: `ok  github.com/p4u/claude-proxy/internal/claudioapi` (TestConfigPicksCorrect1MDefaults unchanged and passing).

Step 3: commit

`git commit -m "fix(claudioapi): recommend only anthropic models as family defaults" -- internal/claudioapi/claudioapi.go internal/claudioapi/openrouter_test.go`

Interfaces this task provides to later tasks: `func defaultFamily(id string) string` (package claudioapi), used by `serveConfig` and `pickDefaults`.

### Task 8: web API: model list, key add, model edit, credit

Model: opus   Repo: /home/p4u/claude-proxy   Files: internal/webui/webui.go, internal/webui/creds.go, internal/webui/usage.go, internal/webui/openrouter.go (new), internal/webui/openrouter_test.go (new)

Goal: `GET /api/openrouter/models`; OpenRouter in `POST /api/credentials/keys` and `POST /api/credentials/{id}/models`; fixed endpoint in the credential view; alias-prefix refusal in `validateCustomModels`; `credit` in `/api/usage/current` within a 2 s budget (AC6, AC3 web refusal).

Step 1: write the failing test

Create `internal/webui/openrouter_test.go`:

```go
package webui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/openrouter"
	"github.com/p4u/claude-proxy/internal/provider"
	"github.com/p4u/claude-proxy/internal/store"
)

const webORCatalogue = `{"data":[
 {"id":"moonshotai/kimi-k2","name":"MoonshotAI: Kimi K2","context_length":262144,"top_provider":{"max_completion_tokens":65536},
  "pricing":{"prompt":"0.0000006","completion":"0.0000025"},"supported_parameters":["tools"]},
 {"id":"x/small","name":"Small","context_length":32768,"supported_parameters":["tools"]}]}`

// webORFake is a test OpenRouter. keys maps an API key to its /key body;
// slow keys answer after delay. catalogueDown makes /models fail.
type webORFake struct {
	url           string
	keys          map[string]string
	slow          map[string]time.Duration
	catalogueDown atomic.Bool
	keyHits       atomic.Int32
}

func newWebORFake(t *testing.T) *webORFake {
	t.Helper()
	f := &webORFake{keys: map[string]string{}, slow: map[string]time.Duration{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/models":
			if f.catalogueDown.Load() {
				http.Error(w, "down", http.StatusServiceUnavailable)
				return
			}
			fmt.Fprint(w, webORCatalogue)
		case "/api/v1/key":
			f.keyHits.Add(1)
			key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			time.Sleep(f.slow[key])
			body, ok := f.keys[key]
			if !ok {
				http.Error(w, `{"error":{"message":"User not found.","code":401}}`, http.StatusUnauthorized)
				return
			}
			fmt.Fprint(w, body)
		default:
			t.Errorf("unexpected OpenRouter request %s", r.URL.Path)
		}
	}))
	f.url = srv.URL + "/api"
	restore := openrouter.SetBaseURLForTest(f.url)
	t.Cleanup(func() { restore(); srv.Close() })
	return f
}

func webDB(t *testing.T) *store.DB {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "or.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// AC6: GET /api/openrouter/models serves the filtered catalogue, or 502.
func TestOpenRouterModelsEndpoint(t *testing.T) {
	f := newWebORFake(t)
	_, h := newTestServer(t)
	cookie := loginCookie(t, h)
	w := do(t, h, http.MethodGet, "/api/openrouter/models", "", cookie)
	var got []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK {
		t.Fatalf("models = %d %s", w.Code, w.Body.String())
	}
	if len(got) != 2 || got[0]["id"] != "moonshotai/kimi-k2" || got[0]["name"] != "MoonshotAI: Kimi K2" ||
		got[0]["context_length"] != float64(262144) || got[0]["max_output"] != float64(65536) ||
		got[0]["prompt_usd_per_mtok"] != 0.6 || got[0]["completion_usd_per_mtok"] != 2.5 {
		t.Fatalf("models = %s", w.Body.String())
	}
	if w := do(t, h, http.MethodGet, "/api/openrouter/models", "", nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated = %d", w.Code)
	}

	openrouter.SetBaseURLForTest(f.url) // drops the cached list
	f.catalogueDown.Store(true)
	if w := do(t, h, http.MethodGet, "/api/openrouter/models", "", cookie); w.Code != http.StatusBadGateway || !strings.Contains(w.Body.String(), "error") {
		t.Fatalf("catalogue down = %d %s", w.Code, w.Body.String())
	}
}

// AC6: keys are added with their models; OpenRouter refuses an endpoint and
// other providers refuse models; the card cannot change the endpoint.
func TestAddOpenRouterKeyCredential(t *testing.T) {
	f := newWebORFake(t)
	f.keys["sk-or-v1-test"] = `{"data":{"usage":0,"limit":null}}`
	f.keys["sk-or-v1-empty"] = `{"data":{"limit":5,"limit_remaining":0}}`
	db := webDB(t)
	s := &Server{db: db}
	post := func(path, payload string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		s.handleCredentials(rec, httptest.NewRequest(http.MethodPost, "/api/credentials"+path, strings.NewReader(payload)), path)
		return rec
	}

	rec := post("/keys", `{"provider":"openrouter","api_key":"sk-or-v1-test","label":"or","weight":2,"models":["MoonshotAI/Kimi-K2"]}`)
	var added struct {
		ID       string `json:"id"`
		Provider string `json:"provider"`
		Warning  string `json:"warning"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &added); err != nil || rec.Code != http.StatusOK || added.Provider != "openrouter" || added.Warning != "" {
		t.Fatalf("add = %d %s", rec.Code, rec.Body.String())
	}
	c, err := creds.Get(context.Background(), db, added.ID)
	if err != nil {
		t.Fatal(err)
	}
	if c.Weight != 2 || len(c.Models) != 1 || c.Models[0] != (creds.Model{ID: "moonshotai/kimi-k2", DisplayName: "MoonshotAI: Kimi K2", ContextWindow: 262144, MaxOutput: 65536}) {
		t.Fatalf("stored %+v", c)
	}

	rec = post("/keys", `{"provider":"openrouter","api_key":"sk-or-v1-empty","models":["x/small"]}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"warning":"the OpenRouter key has no credit left`) {
		t.Fatalf("no-credit add = %d %s", rec.Code, rec.Body.String())
	}

	hits := f.keyHits.Load()
	for payload, want := range map[string]string{
		`{"provider":"openrouter","api_key":"sk-or-v1-other","endpoint":"https://evil.example","models":["x/small"]}`: "OpenRouter has a fixed endpoint",
		`{"provider":"glm","api_key":"k","models":["glm-4.7"]}`:                                                       "models are only accepted for OpenRouter keys",
		`{"provider":"openrouter","api_key":"sk-or-v1-other"}`:                                                        "select at least one OpenRouter model",
	} {
		if rec := post("/keys", payload); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("%s = %d %s", payload, rec.Code, rec.Body.String())
		}
	}
	if f.keyHits.Load() != hits {
		t.Fatal("a refused add still reached OpenRouter")
	}

	listed := httptest.NewRecorder()
	s.listCreds(listed, httptest.NewRequest(http.MethodGet, "/api/credentials", nil))
	var views []credView
	if err := json.Unmarshal(listed.Body.Bytes(), &views); err != nil {
		t.Fatal(err)
	}
	for _, v := range views {
		if v.Editable || v.Endpoint != provider.OpenRouterBaseURL || v.EndpointName != "" {
			t.Errorf("view %+v", v)
		}
	}
	if strings.Contains(listed.Body.String(), "sk-or-v1") {
		t.Fatal("the credential list exposed a key")
	}

	rec = httptest.NewRecorder()
	s.credAction(rec, httptest.NewRequest(http.MethodPost, "/api/credentials/"+c.ID+"/endpoint", strings.NewReader(`{"endpoint":"https://evil.example"}`)), c.ID, "endpoint")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "OpenRouter has a fixed endpoint") {
		t.Fatalf("endpoint change = %d %s", rec.Code, rec.Body.String())
	}
}

// AC6: Edit models resolves IDs server-side, ignores client metadata, refuses
// unknown IDs and keeps stored IDs that left the catalogue.
func TestOpenRouterModelsEdit(t *testing.T) {
	newWebORFake(t)
	db := webDB(t)
	s := &Server{db: db}
	c, err := creds.InsertKeyWithModels(context.Background(), db, provider.OpenRouter, "or", "sk-or-v1-test",
		[]creds.Model{{ID: "gone/model", DisplayName: "Gone", ContextWindow: 32000}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	post := func(payload string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		s.credAction(rec, httptest.NewRequest(http.MethodPost, "/api/credentials/"+c.ID+"/models", strings.NewReader(payload)), c.ID, "models")
		return rec
	}
	rec := post(`{"models":[{"id":"gone/model"},{"id":"MOONSHOTAI/kimi-k2","display_name":"spoofed","context_window":5}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("edit = %d %s", rec.Code, rec.Body.String())
	}
	want := []creds.Model{
		{ID: "gone/model", DisplayName: "Gone", ContextWindow: 32000},
		{ID: "moonshotai/kimi-k2", DisplayName: "MoonshotAI: Kimi K2", ContextWindow: 262144, MaxOutput: 65536},
	}
	got, _ := creds.Get(context.Background(), db, c.ID)
	if !reflect.DeepEqual(got.Models, want) {
		t.Fatalf("stored %+v", got.Models)
	}
	for payload, msg := range map[string]string{
		`{"models":[{"id":"x/unknown"}]}`: "not an OpenRouter model with tool calling: x/unknown",
		`{"models":[]}`:                   "select at least one OpenRouter model",
	} {
		if rec := post(payload); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), msg) {
			t.Errorf("%s = %d %s", payload, rec.Code, rec.Body.String())
		}
	}
	// Dropping a model that left the catalogue removes it for good.
	if rec := post(`{"models":[{"id":"moonshotai/kimi-k2"}]}`); rec.Code != http.StatusOK {
		t.Fatalf("drop = %d %s", rec.Code, rec.Body.String())
	}
	if got, _ := creds.Get(context.Background(), db, c.ID); len(got.Models) != 1 {
		t.Fatalf("stored %+v", got.Models)
	}
}

// AC6: custom host models may not carry an alias-only prefix.
func TestValidateCustomModelsRefusesAliasPrefix(t *testing.T) {
	if _, err := validateCustomModels(provider.Custom, []creds.Model{{ID: "or-x"}}); err == nil || err.Error() != "model id or-x collides with the OpenRouter alias" {
		t.Fatalf("err = %v", err)
	}
	if _, err := validateCustomModels(provider.Custom, []creds.Model{{ID: "orca"}}); err != nil {
		t.Fatalf("orca: %v", err)
	}
}

type creditJSON struct {
	UsageUSD        float64  `json:"usage_usd"`
	LimitUSD        *float64 `json:"limit_usd"`
	RemainingUSD    *float64 `json:"remaining_usd"`
	LimitReset      string   `json:"limit_reset"`
	UsageDailyUSD   float64  `json:"usage_daily_usd"`
	UsageWeeklyUSD  float64  `json:"usage_weekly_usd"`
	UsageMonthlyUSD float64  `json:"usage_monthly_usd"`
	IsFreeTier      bool     `json:"is_free_tier"`
	ExpiresAt       *string  `json:"expires_at"`
	CheckedAt       string   `json:"checked_at"`
}

func usageCredits(t *testing.T, s *Server) (map[string]*creditJSON, time.Duration) {
	t.Helper()
	rec := httptest.NewRecorder()
	start := time.Now()
	s.handleUsageCurrent(rec, httptest.NewRequest(http.MethodGet, "/api/usage/current", nil))
	took := time.Since(start)
	var rows []struct {
		CredentialID string          `json:"credential_id"`
		Provider     string          `json:"provider"`
		Credit       *creditJSON     `json:"credit"`
		Metered      json.RawMessage `json:"metered"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &rows); err != nil {
		t.Fatalf("%v: %s", err, rec.Body.String())
	}
	out := map[string]*creditJSON{}
	for _, r := range rows {
		if r.Provider == "openrouter" && len(r.Metered) == 0 {
			t.Errorf("%s has no metered block", r.CredentialID)
		}
		out[r.CredentialID] = r.Credit
	}
	return out, took
}

// AC6: each OpenRouter card carries its credit (limit and no-limit shapes);
// the handler waits at most 2 s, and a slow fetch fills the cache for the
// next poll.
func TestUsageCurrentCredit(t *testing.T) {
	f := newWebORFake(t)
	f.keys["sk-or-v1-limit"] = `{"data":{"usage":25.5,"limit":100,"limit_remaining":74.5,"limit_reset":"monthly","usage_daily":1.2,
	 "usage_weekly":8.4,"usage_monthly":25.5,"is_free_tier":false,"expires_at":"2027-01-31T00:00:00Z"}}`
	f.keys["sk-or-v1-open"] = `{"data":{"usage":3,"limit":null,"limit_remaining":null,"usage_weekly":1}}`
	f.keys["sk-or-v1-slow"] = `{"data":{"usage":7}}`
	f.slow["sk-or-v1-slow"] = 3 * time.Second
	db := webDB(t)
	s := &Server{db: db}
	ctx := context.Background()
	ids := map[string]string{}
	for _, k := range []string{"sk-or-v1-limit", "sk-or-v1-open", "sk-or-v1-slow"} {
		c, err := creds.InsertKeyWithModels(ctx, db, provider.OpenRouter, k, k, []creds.Model{{ID: "x/small"}}, 1)
		if err != nil {
			t.Fatal(err)
		}
		ids[k] = c.ID
	}
	if _, err := creds.InsertKey(ctx, db, provider.GLM, "zai", "", "glm-key", "", 1); err != nil {
		t.Fatal(err)
	}

	got, took := usageCredits(t, s)
	if took > 2500*time.Millisecond {
		t.Fatalf("handler took %v with a slow OpenRouter", took)
	}
	lim := got[ids["sk-or-v1-limit"]]
	if lim == nil || lim.UsageUSD != 25.5 || lim.LimitUSD == nil || *lim.LimitUSD != 100 || lim.RemainingUSD == nil || *lim.RemainingUSD != 74.5 ||
		lim.LimitReset != "monthly" || lim.UsageDailyUSD != 1.2 || lim.UsageWeeklyUSD != 8.4 || lim.UsageMonthlyUSD != 25.5 ||
		lim.ExpiresAt == nil || *lim.ExpiresAt != "2027-01-31T00:00:00Z" || lim.CheckedAt == "" {
		t.Fatalf("limited credit = %+v", lim)
	}
	open := got[ids["sk-or-v1-open"]]
	if open == nil || open.LimitUSD != nil || open.RemainingUSD != nil || open.ExpiresAt != nil || open.UsageUSD != 3 || open.UsageWeeklyUSD != 1 {
		t.Fatalf("unlimited credit = %+v", open)
	}
	if got[ids["sk-or-v1-slow"]] != nil {
		t.Fatal("the slow key had a reading before its first fetch finished")
	}
	for k, v := range got {
		if !strings.HasPrefix(k, "cred_") || (v != nil && k != ids["sk-or-v1-limit"] && k != ids["sk-or-v1-open"]) {
			t.Errorf("unexpected credit on %s: %+v", k, v)
		}
	}

	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, _, ok := openrouter.Cached(ids["sk-or-v1-slow"], "sk-or-v1-slow"); ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the background fetch never filled the cache")
		}
		time.Sleep(50 * time.Millisecond)
	}
	got, took = usageCredits(t, s)
	if slow := got[ids["sk-or-v1-slow"]]; slow == nil || slow.UsageUSD != 7 || took > time.Second {
		t.Fatalf("next poll: %+v in %v", slow, took)
	}
}
```

Run: `go test -count=1 -run 'OpenRouter|AliasPrefix|UsageCurrentCredit' ./internal/webui/`

Expected: `--- FAIL: TestOpenRouterModelsEndpoint … models = 404 {"error":"not found"}`, `--- FAIL: TestAddOpenRouterKeyCredential … add = 400 {"error":"OpenRouter keys are added with their model selection — use the OpenRouter flow"}`, `--- FAIL: TestOpenRouterModelsEdit … edit = 400 {"error":"provider openrouter has no editable model list"}`, `--- FAIL: TestValidateCustomModelsRefusesAliasPrefix … err = <nil>`, `--- FAIL: TestUsageCurrentCredit … limited credit = <nil>`.

Step 2: implement

Create `internal/webui/openrouter.go`:

```go
package webui

import (
	"context"
	"net/http"
	"time"

	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/openrouter"
	"github.com/p4u/claude-proxy/internal/provider"
)

// handleOpenRouterModels serves OpenRouter's tool-capable catalogue for the
// model picker (GET /api/openrouter/models). The browser never calls
// openrouter.ai itself, and the CLI and TUI read the same filtered list.
func (s *Server) handleOpenRouterModels(w http.ResponseWriter, r *http.Request) {
	list, err := openrouter.Catalogue(r.Context())
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, list)
}

// creditView is an OpenRouter key's credit on the Subscriptions page, in USD.
// LimitUSD and RemainingUSD are absent for a key without a spending limit.
type creditView struct {
	UsageUSD        float64  `json:"usage_usd"`
	LimitUSD        *float64 `json:"limit_usd,omitempty"`
	RemainingUSD    *float64 `json:"remaining_usd,omitempty"`
	LimitReset      string   `json:"limit_reset"`
	UsageDailyUSD   float64  `json:"usage_daily_usd"`
	UsageWeeklyUSD  float64  `json:"usage_weekly_usd"`
	UsageMonthlyUSD float64  `json:"usage_monthly_usd"`
	IsFreeTier      bool     `json:"is_free_tier"`
	ExpiresAt       string   `json:"expires_at,omitempty"`
	CheckedAt       string   `json:"checked_at"`
}

func newCreditView(k openrouter.KeyInfo, checked time.Time) *creditView {
	v := &creditView{
		UsageUSD: k.Usage, LimitUSD: k.Limit, RemainingUSD: k.LimitRemaining, LimitReset: k.LimitReset,
		UsageDailyUSD: k.UsageDaily, UsageWeeklyUSD: k.UsageWeekly, UsageMonthlyUSD: k.UsageMonthly,
		IsFreeTier: k.IsFreeTier, CheckedAt: checked.UTC().Format(time.RFC3339),
	}
	if !k.ExpiresAt.IsZero() {
		v.ExpiresAt = k.ExpiresAt.UTC().Format(time.RFC3339)
	}
	return v
}

const (
	// creditBudget bounds how long /api/usage/current waits for OpenRouter.
	creditBudget = 2 * time.Second
	// creditFetchTimeout bounds a fetch that outlives the page request.
	creditFetchTimeout = 10 * time.Second
)

// openRouterCredits reads every OpenRouter key's credit concurrently. Fetches
// run on a context detached from the request, so one still running after
// creditBudget finishes in the background and fills the cache for the next
// poll; meanwhile its card shows the last good reading, or none.
func openRouterCredits(ctx context.Context, list []*creds.Credential) map[string]*creditView {
	var keys []*creds.Credential
	for _, c := range list {
		if provider.Get(c.Provider).ID == provider.OpenRouter {
			keys = append(keys, c)
		}
	}
	out := make(map[string]*creditView, len(keys))
	if len(keys) == 0 {
		return out
	}
	type reading struct {
		id   string
		view *creditView
	}
	results := make(chan reading, len(keys)) // buffered: late fetches never block
	for _, c := range keys {
		go func() {
			fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), creditFetchTimeout)
			defer cancel()
			r := reading{id: c.ID}
			if info, at, ok := openrouter.Credit(fctx, c.ID, c.AccessToken); ok {
				r.view = newCreditView(info, at)
			}
			results <- r
		}()
	}
	done := make(map[string]bool, len(keys))
	timer := time.NewTimer(creditBudget)
	defer timer.Stop()
	for len(done) < len(keys) {
		select {
		case r := <-results:
			done[r.id] = true
			if r.view != nil {
				out[r.id] = r.view
			}
		case <-timer.C:
			for _, c := range keys {
				if done[c.ID] {
					continue
				}
				if info, at, ok := openrouter.Cached(c.ID, c.AccessToken); ok {
					out[c.ID] = newCreditView(info, at)
				}
			}
			return out
		case <-ctx.Done():
			return out
		}
	}
	return out
}
```

Apply this diff:

```diff
diff --git a/internal/webui/creds.go b/internal/webui/creds.go
index 6c476cf..37f0c86 100644
--- a/internal/webui/creds.go
+++ b/internal/webui/creds.go
@@ -231,11 +231,22 @@ func (s *Server) setCustomModels(w http.ResponseWriter, r *http.Request, id stri
 		writeErr(w, http.StatusInternalServerError, err.Error())
 		return
 	}
-	if c.Provider != provider.Custom && c.Provider != provider.CustomOpenAI {
+	var models []creds.Model
+	switch c.Provider {
+	case provider.Custom, provider.CustomOpenAI:
+		models, err = validateCustomModels(c.Provider, body.Models)
+	case provider.OpenRouter:
+		// Only the IDs count: names and windows come from OpenRouter's
+		// catalogue, so the browser cannot misstate a context window.
+		ids := make([]string, 0, len(body.Models))
+		for _, m := range body.Models {
+			ids = append(ids, m.ID)
+		}
+		models, err = ingest.ResolveOpenRouterModels(ctx, ids, c.Models)
+	default:
 		writeErr(w, http.StatusBadRequest, "provider "+string(c.Provider)+" has no editable model list")
 		return
 	}
-	models, err := validateCustomModels(c.Provider, body.Models)
 	if err != nil {
 		writeErr(w, http.StatusBadRequest, err.Error())
 		return
@@ -292,6 +303,9 @@ func validateCustomModels(p provider.ID, in []creds.Model) ([]creds.Model, error
 		}
 		out = append(out, m)
 	}
+	if err := ingest.CheckCustomModelAliases(p, out); err != nil {
+		return nil, err
+	}
 	return out, nil
 }
 
@@ -319,9 +333,9 @@ func (s *Server) listCreds(w http.ResponseWriter, r *http.Request) {
 			HasUsageAPI:      provider.Get(c.Provider).PollsUsage,
 			Endpoint:         provider.ResolveBaseURL(c.Provider, c.BaseURL),
 			EndpointName:     provider.EndpointName(c.Provider, c.BaseURL),
-			// OAuth credentials have a fixed endpoint; key-based ones can be
-			// moved between clusters.
-			Editable:     !provider.Get(c.Provider).Refreshable,
+			// OAuth credentials have a fixed endpoint, and so does OpenRouter;
+			// other key-based ones can be moved between clusters.
+			Editable:     !provider.Get(c.Provider).Refreshable && !provider.Get(c.Provider).FixedEndpoint,
 			Models:       c.Models,
 			Status:       string(c.Status),
 			ExpiresAt:    c.ExpiresAt.Format(time.RFC3339),
@@ -386,17 +400,26 @@ func (s *Server) importCred(w http.ResponseWriter, r *http.Request) {
 // key by calling the provider's /v1/models.
 func (s *Server) addKeyCred(w http.ResponseWriter, r *http.Request) {
 	var body struct {
-		Provider string `json:"provider"`
-		APIKey   string `json:"api_key"`
-		Label    string `json:"label"`
-		Plan     string `json:"plan"`
-		Endpoint string `json:"endpoint"`
-		Weight   int    `json:"weight"`
+		Provider string   `json:"provider"`
+		APIKey   string   `json:"api_key"`
+		Label    string   `json:"label"`
+		Plan     string   `json:"plan"`
+		Endpoint string   `json:"endpoint"`
+		Weight   int      `json:"weight"`
+		Models   []string `json:"models"`
 	}
 	if err := decodeJSON(w, r, &body); err != nil {
 		writeErr(w, http.StatusBadRequest, err.Error())
 		return
 	}
+	if provider.ID(body.Provider) == provider.OpenRouter {
+		s.addOpenRouterKey(w, r, body.Label, body.APIKey, body.Endpoint, body.Models, body.Weight)
+		return
+	}
+	if len(body.Models) > 0 {
+		writeErr(w, http.StatusBadRequest, "models are only accepted for OpenRouter keys")
+		return
+	}
 	c, err := ingest.ImportKey(r.Context(), s.db,
 		provider.ID(body.Provider), body.Label, body.Plan, body.APIKey, body.Endpoint, body.Weight)
 	if err != nil {
@@ -409,6 +432,28 @@ func (s *Server) addKeyCred(w http.ResponseWriter, r *http.Request) {
 	})
 }
 
+// addOpenRouterKey adds an OpenRouter key with its model selection. The
+// endpoint is fixed, so a non-empty one is refused rather than ignored.
+func (s *Server) addOpenRouterKey(w http.ResponseWriter, r *http.Request, label, apiKey, endpoint string, models []string, weight int) {
+	if strings.TrimSpace(endpoint) != "" {
+		writeErr(w, http.StatusBadRequest, provider.Get(provider.OpenRouter).Name+" has a fixed endpoint")
+		return
+	}
+	c, warning, err := ingest.ImportOpenRouterKey(r.Context(), s.db, label, apiKey, models, weight)
+	if err != nil {
+		writeErr(w, http.StatusBadRequest, err.Error())
+		return
+	}
+	out := map[string]any{
+		"ok": true, "id": c.ID, "label": c.Label,
+		"provider": string(c.Provider), "weight": c.Weight, "models": c.Models,
+	}
+	if warning != "" {
+		out["warning"] = warning
+	}
+	writeJSON(w, out)
+}
+
 // probeCustom interrogates a candidate host without storing anything, so the
 // modal can show what was found and let the operator correct it before saving.
 func (s *Server) probeCustom(w http.ResponseWriter, r *http.Request) {
diff --git a/internal/webui/usage.go b/internal/webui/usage.go
index c32021b..d3833f5 100644
--- a/internal/webui/usage.go
+++ b/internal/webui/usage.go
@@ -95,6 +95,8 @@ type usageCurrent struct {
 	// Metered is populated only for providers with no usage API, where it is
 	// the only usage figure available.
 	Metered *meteredUsage `json:"metered,omitempty"`
+	// Credit is an OpenRouter key's spend and limit, when a reading exists.
+	Credit *creditView `json:"credit,omitempty"`
 }
 
 // meteredByCredential sums request_log over a rolling window, per credential.
@@ -150,6 +152,8 @@ func (s *Server) handleUsageCurrent(w http.ResponseWriter, r *http.Request) {
 		}
 	}
 
+	credits := openRouterCredits(ctx, list)
+
 	now := time.Now()
 	out := make([]usageCurrent, 0, len(list))
 	for _, c := range list {
@@ -206,6 +210,7 @@ func (s *Server) handleUsageCurrent(w http.ResponseWriter, r *http.Request) {
 				SevenDay: metered7d[c.ID],
 			}
 		}
+		uc.Credit = credits[c.ID]
 		// Selection scoring mirrors the pool exactly, urgency included. With
 		// no snapshot the pcts are 0 and the reset unknown → rooms 1,
 		// urgency 0 → score = weight (the pool's bootstrap headroom). An
diff --git a/internal/webui/webui.go b/internal/webui/webui.go
index 0022940..84611b1 100644
--- a/internal/webui/webui.go
+++ b/internal/webui/webui.go
@@ -214,6 +214,8 @@ func (s *Server) serveAuthenticatedAPI(w http.ResponseWriter, r *http.Request, r
 		s.handleUsers(w, r, strings.TrimPrefix(rest, "/users"))
 	case rest == "/plugins" || strings.HasPrefix(rest, "/plugins/"):
 		s.handlePlugins(w, r, strings.TrimPrefix(rest, "/plugins"))
+	case rest == "/openrouter/models" && r.Method == http.MethodGet:
+		s.handleOpenRouterModels(w, r)
 	default:
 		writeErr(w, http.StatusNotFound, "not found")
 	}
```

Run: `go build ./... && go vet ./... && go test -race -count=1 ./internal/webui/`

Expected: `ok  github.com/p4u/claude-proxy/internal/webui` (TestUsageCurrentCredit takes about 3 s: it waits for the slow fake's background fetch; the handler itself returns in about 2 s).

Step 3: commit

`git commit -m "feat(webui): add openrouter keys, model selection and credit to the api" -- internal/webui/webui.go internal/webui/creds.go internal/webui/usage.go internal/webui/openrouter.go internal/webui/openrouter_test.go`

Interfaces this task provides to later tasks: API contract for Task 9: `GET /api/openrouter/models` → `[{id,name,context_length,max_output,prompt_usd_per_mtok,completion_usd_per_mtok}]` or 502 `{error}`; `POST /api/credentials/keys` `{provider:"openrouter",api_key,label?,weight?,models:["id",…]}` → `{ok,id,label,provider,weight,models,warning?}`; `POST /api/credentials/{id}/models` `{models:[{id}]}` for OpenRouter; `/api/credentials` rows have `endpoint_editable:false`, `endpoint:"https://openrouter.ai/api"` for OpenRouter; `/api/usage/current` rows carry `credit:{usage_usd,limit_usd?,remaining_usd?,limit_reset,usage_daily_usd,usage_weekly_usd,usage_monthly_usd,is_free_tier,expires_at?,checked_at}`.

### Task 9: web UI frontend: picker, Edit models, credit row, mock
Model: sonnet   Repo: /home/p4u/claude-proxy   Files: internal/webui/static/js/providers.js, internal/webui/static/js/api.js, internal/webui/static/js/mock.js, internal/webui/static/js/pages/credentials.js, internal/webui/static/js/pages/usage.js, internal/webui/static/css/credentials.css
Goal: the OpenRouter add flow with a searchable model picker, *Edit models* with the same picker, the credit row on the Subscriptions card, and their `?mock=1` counterparts (AC7; frontend of AC6).

Step 1: write the failing test
There is no JS test runner (no Node build in this repo). The failing check is manual: open the UI with `?mock=1` before
the change and confirm there is no OpenRouter type in *Add credential* and no OpenRouter section on Subscriptions.
Serve the static tree without the Go server:
`cd internal/webui/static && python3 -m http.server 8765 --bind 127.0.0.1` (stop it afterwards), then open
`http://127.0.0.1:8765/index.html?mock=1#/usage` and `#/credentials`.
Expected: no OpenRouter provider anywhere.

Step 2: implement
Apply this diff:

```diff
diff --git a/internal/webui/static/css/credentials.css b/internal/webui/static/css/credentials.css
index 10d4dbb..03681eb 100644
--- a/internal/webui/static/css/credentials.css
+++ b/internal/webui/static/css/credentials.css
@@ -53,3 +53,50 @@
   .cred-card__stats { gap: 6px 16px; }
   .cred-card .action-menu__trigger { min-height: 44px; }
 }
+
+/* OpenRouter model picker: search, then tick rows; selected rows stay on top. */
+.or-picker { display: grid; gap: 8px; min-width: 0; }
+.or-picker__bar { display: flex; align-items: center; gap: 10px; }
+.or-picker__bar .input { flex: 1; min-width: 0; }
+.or-picker__count { font-family: var(--mono); font-size: 11px; color: var(--ink-muted); white-space: nowrap; }
+.or-picker__list {
+  max-height: 320px;
+  overflow-y: auto;
+  border: 1px solid var(--border);
+  border-radius: var(--r-sm);
+}
+.or-picker__group {
+  position: sticky;
+  top: 0;
+  padding: 6px 10px;
+  font-size: 10.5px;
+  font-weight: 600;
+  text-transform: uppercase;
+  letter-spacing: 0.04em;
+  color: var(--ink-muted);
+  background: var(--surface-2);
+  border-bottom: 1px solid var(--border);
+}
+.or-picker__row {
+  display: grid;
+  grid-template-columns: auto minmax(0, 1.2fr) minmax(0, 1fr) auto auto;
+  align-items: baseline;
+  gap: 4px 10px;
+  padding: 6px 10px;
+  border-bottom: 1px solid var(--border);
+  cursor: pointer;
+}
+.or-picker__row:hover { background: var(--surface-2); }
+.or-picker__name { font-size: 12.5px; overflow-wrap: anywhere; }
+.or-picker__id, .or-picker__ctx, .or-picker__price {
+  font-family: var(--mono);
+  font-size: 10.5px;
+  color: var(--ink-muted);
+  overflow-wrap: anywhere;
+}
+.or-picker__note { grid-column: 2 / -1; font-size: 10.5px; color: var(--warning); }
+.or-picker__row--gone .or-picker__name { color: var(--ink-muted); }
+@media (max-width: 640px) {
+  .or-picker__row { grid-template-columns: auto minmax(0, 1fr); }
+  .or-picker__id, .or-picker__ctx, .or-picker__price { grid-column: 2; }
+}
diff --git a/internal/webui/static/js/api.js b/internal/webui/static/js/api.js
index 0c73b35..ef0f848 100644
--- a/internal/webui/static/js/api.js
+++ b/internal/webui/static/js/api.js
@@ -120,9 +120,13 @@ export const api = {
   // Atomically update a credential's display label and selection weight.
   updateCredSettings: (id, { label = "", weight } = {}) =>
     request("POST", `/credentials/${enc(id)}/settings`, { label, weight }),
-  // Replace a custom-host credential's declared model list.
+  // Replace a custom-host credential's declared model list, or an OpenRouter
+  // key's selection (only each entry's id is read for OpenRouter).
   updateCredModels: (id, models) =>
     request("POST", `/credentials/${enc(id)}/models`, { models }),
+  // OpenRouter's tool-capable catalogue, fetched by the server: the dashboard
+  // makes no third-party requests.
+  openRouterModels: () => request("GET", "/openrouter/models"),
   // Sidecar channels (CLIProxyAPI): "codex" for OpenAI Codex, "gemini" for
   // Google Gemini via Antigravity. Same endpoints under /api/<channel>/.
   sidecar: (ch) => ({
diff --git a/internal/webui/static/js/mock.js b/internal/webui/static/js/mock.js
index 81e72fc..ceca883 100644
--- a/internal/webui/static/js/mock.js
+++ b/internal/webui/static/js/mock.js
@@ -17,8 +17,64 @@ const CREDS = [
   { id: "cred_oa01", label: "local-openai", type: "", weight: 2, status: "active",
     provider: "custom_openai", endpoint: "http://localhost:8000/v1",
     models: [{ id: "local-model", display_name: "local-model" }] },
+  // OpenRouter: the first key has a spending limit and a model OpenRouter no
+  // longer offers (the picker's "No longer offered" group); the second has none.
+  { id: "cred_or01", label: "openrouter-main", type: "", weight: 1, status: "active",
+    provider: "openrouter", endpoint: "https://openrouter.ai/api",
+    models: [
+      { id: "moonshotai/kimi-k2", display_name: "MoonshotAI: Kimi K2", context_window: 262144, max_output: 65536 },
+      { id: "retired/old-model", display_name: "Retired: Old Model", context_window: 131072 },
+    ] },
+  { id: "cred_or02", label: "openrouter-team", type: "", weight: 1, status: "active",
+    provider: "openrouter", endpoint: "https://openrouter.ai/api",
+    models: [{ id: "anthropic/claude-opus-4.5", display_name: "Anthropic: Claude Opus 4.5", context_window: 1000000, max_output: 64000 }] },
 ];
 
+// GET /api/openrouter/models: OpenRouter's tool-capable catalogue, prices in
+// USD per million tokens. Two entries are under 200K tokens (the picker's
+// "small context" note).
+const OPENROUTER_MODELS = [
+  { id: "anthropic/claude-opus-4.5", name: "Anthropic: Claude Opus 4.5", context_length: 1000000, max_output: 64000, prompt_usd_per_mtok: 5, completion_usd_per_mtok: 25 },
+  { id: "anthropic/claude-sonnet-4.5", name: "Anthropic: Claude Sonnet 4.5", context_length: 1000000, max_output: 64000, prompt_usd_per_mtok: 3, completion_usd_per_mtok: 15 },
+  { id: "deepseek/deepseek-v3.2", name: "DeepSeek: DeepSeek V3.2", context_length: 163840, max_output: 65536, prompt_usd_per_mtok: 0.25, completion_usd_per_mtok: 0.38 },
+  { id: "google/gemini-2.5-pro", name: "Google: Gemini 2.5 Pro", context_length: 1048576, max_output: 65536, prompt_usd_per_mtok: 1.25, completion_usd_per_mtok: 10 },
+  { id: "moonshotai/kimi-k2", name: "MoonshotAI: Kimi K2", context_length: 262144, max_output: 65536, prompt_usd_per_mtok: 0.6, completion_usd_per_mtok: 2.5 },
+  { id: "openai/gpt-oss-120b:free", name: "OpenAI: gpt-oss-120b (free)", context_length: 131072, max_output: 0, prompt_usd_per_mtok: 0, completion_usd_per_mtok: 0 },
+  { id: "qwen/qwen3-coder", name: "Qwen: Qwen3 Coder", context_length: 262144, max_output: 0, prompt_usd_per_mtok: 0.22, completion_usd_per_mtok: 0.95 },
+  { id: "z-ai/glm-4.6", name: "Z.AI: GLM 4.6", context_length: 202752, max_output: 202752, prompt_usd_per_mtok: 0.4, completion_usd_per_mtok: 1.75 },
+];
+
+// Mirrors ingest.ResolveOpenRouterModels: catalogue metadata wins, a stored
+// model that left the catalogue is kept, anything else is refused.
+function resolveOpenRouter(ids, stored = []) {
+  const out = [];
+  const seen = new Set();
+  for (const raw of ids || []) {
+    const id = String(raw || "").trim();
+    const low = id.toLowerCase();
+    if (!id || seen.has(low)) continue;
+    seen.add(low);
+    const m = OPENROUTER_MODELS.find((x) => x.id.toLowerCase() === low);
+    if (m) {
+      out.push({ id: m.id, display_name: m.name, context_window: m.context_length, max_output: m.max_output });
+      continue;
+    }
+    const kept = stored.find((x) => x.id.toLowerCase() === low);
+    if (kept) { out.push(kept); continue; }
+    return { error: `not an OpenRouter model with tool calling: ${id}` };
+  }
+  return out.length ? { models: out } : { error: "select at least one OpenRouter model" };
+}
+
+// Credit blocks for the Subscriptions page, as /api/usage/current sends them.
+const OPENROUTER_CREDIT = {
+  cred_or01: { usage_usd: 25.5, limit_usd: 100, remaining_usd: 74.5, limit_reset: "monthly",
+    usage_daily_usd: 1.2, usage_weekly_usd: 8.4, usage_monthly_usd: 25.5, is_free_tier: false,
+    expires_at: new Date(Date.now() + 60 * 86400e3).toISOString(), checked_at: new Date(Date.now() - 40e3).toISOString() },
+  cred_or02: { usage_usd: 3.07, limit_reset: "", usage_daily_usd: 0.4, usage_weekly_usd: 2.1, usage_monthly_usd: 3.07,
+    is_free_tier: false, checked_at: new Date(Date.now() - 40e3).toISOString() },
+};
+
 const claudeSessions = new Set();
 
 const CODEX_ACCOUNTS = [
@@ -568,6 +624,7 @@ const DB = {
         share_pct: score > 0 ? (score / (sums[providerOf(c)] || 1)) * 100 : 0,
         saturated,
       },
+      credit: OPENROUTER_CREDIT[c.id],
     }));
     // Codex accounts appear as siblings of Anthropic subs, with per-account
     // quota lifted from the sidecar's X-Codex-* signals (5h/7d, resets_at,
@@ -662,13 +719,14 @@ const DB = {
       id: c.id, label: c.label, subscription_type: c.type, rate_limit_tier: c.tier || "", status: c.status, weight: c.weight,
       provider: providerOf(c), has_usage_api: hasUsageAPI(c),
       endpoint: endpointOf(c), endpoint_name: endpointNameOf(c),
-      endpoint_editable: !hasUsageAPI(c),
+      endpoint_editable: !hasUsageAPI(c) && providerOf(c) !== "openrouter",
       models: c.models || [],
       request_count: [8200, 5400, 1200, 3600, 40, 970][i], last_request_at: c.status === "disabled" ? null : now - 60 * (i + 1),
       expires_at: now + 3600 * (5 - i), created_at: now - 86400 * (30 - i * 4),
       ...loginDeadlines(c, i),
     })),
   "/credentials/endpoints": () => MOCK_ENDPOINTS,
+  "/openrouter/models": () => OPENROUTER_MODELS,
   "/codex/accounts": () => ({ configured: true, accounts: CODEX_ACCOUNTS }),
   "/codex/oauth/status": () => ({ status: ++sidecarOAuthPolls.codex > 2 ? "ok" : "wait" }),
   "/gemini/accounts": () => ({ configured: true, accounts: GEMINI_ACCOUNTS }),
@@ -818,6 +876,7 @@ window.fetch = async (input, init = {}) => {
       { id: "gemini/gemini-3.8-flash-high", object: "model", owned_by: "gemini", context_length: 1048576 },
       { id: "privatemode/glm-5.3", object: "model", owned_by: "privatemode", context_length: 1048576 },
       { id: "privatemode/gpt-oss-120b", object: "model", owned_by: "privatemode", context_length: 131072 },
+      { id: "openrouter/moonshotai/kimi-k2", object: "model", owned_by: "openrouter", context_length: 262144 },
     ] });
   }
   if (!url.includes(API_BASE)) return realFetch(input, init);
@@ -987,6 +1046,12 @@ window.fetch = async (input, init = {}) => {
       const c = CREDS.find((x) => x.id === decodeURIComponent(mdl[1]));
       if (!c) return json({ error: "not found" }, 404);
       const p = providerOf(c);
+      if (p === "openrouter") {
+        const r = resolveOpenRouter((b.models || []).map((m) => m.id), c.models || []);
+        if (r.error) return json({ error: r.error }, 400);
+        c.models = r.models;
+        return json({ ok: true, id: c.id, models: r.models });
+      }
       if (p !== "custom" && p !== "custom_openai") return json({ error: "model list is only editable on custom hosts" }, 400);
       if (!Array.isArray(b.models) || !b.models.length) return json({ error: "at least one model is required" }, 400);
       const prefix = p === "custom_openai" ? "claude-openai-" : "claude-";
@@ -1045,6 +1110,19 @@ window.fetch = async (input, init = {}) => {
     if (path === "/credentials/keys" && method === "POST") {
       const b = JSON.parse(init.body || "{}");
       if (!b.api_key) return json({ error: "API key is empty" }, 400);
+      if (b.provider === "openrouter") {
+        if (b.endpoint) return json({ error: "OpenRouter has a fixed endpoint" }, 400);
+        const r = resolveOpenRouter(b.models);
+        if (r.error) return json({ error: r.error }, 400);
+        const c = { id: "cred_" + Math.random().toString(36).slice(2, 6), label: b.label || "openrouter",
+          type: "", weight: b.weight || 1, status: "active", provider: "openrouter",
+          endpoint: "https://openrouter.ai/api", models: r.models };
+        CREDS.push(c);
+        // A key named like "…empty…" stands in for one with no credit left.
+        const warning = /empty/i.test(b.api_key) ? "the OpenRouter key has no credit left; its requests fail until it is topped up" : undefined;
+        return json({ ok: true, id: c.id, label: c.label, provider: c.provider, weight: c.weight, models: c.models, warning });
+      }
+      if ((b.models || []).length) return json({ error: "models are only accepted for OpenRouter keys" }, 400);
       if (!b.endpoint) return json({ error: "endpoint is required" }, 400);
       const c = {
         id: "cred_" + Math.random().toString(36).slice(2, 6),
diff --git a/internal/webui/static/js/pages/credentials.js b/internal/webui/static/js/pages/credentials.js
index 92e1e0e..761c4b4 100644
--- a/internal/webui/static/js/pages/credentials.js
+++ b/internal/webui/static/js/pages/credentials.js
@@ -151,8 +151,8 @@ async function loadEndpoints() {
 }
 
 const PROVIDER_LABELS = {
-  anthropic: "Anthropic", glm: "GLM", mimo: "MiMo", privatemode: "Privatemode", custom: "Custom Anthropic",
-  custom_openai: "Custom OpenAI", codex: "OpenAI Codex", gemini: "Google Gemini",
+  anthropic: "Anthropic", glm: "GLM", mimo: "MiMo", privatemode: "Privatemode", openrouter: "OpenRouter",
+  custom: "Custom Anthropic", custom_openai: "Custom OpenAI", codex: "OpenAI Codex", gemini: "Google Gemini",
 };
 function providerLabel(id) {
   return PROVIDER_LABELS[id] || id || "Anthropic";
@@ -239,6 +239,10 @@ function credCard(c, root) {
       label: "Edit models",
       onClick: () => editModelsModal(c, root),
     }] : []),
+    ...(c.provider === "openrouter" ? [{
+      label: "Edit models",
+      onClick: () => openRouterModelsModal(c, root),
+    }] : []),
     ...(!isKey ? [
       {
         label: "Refresh token",
@@ -572,6 +576,12 @@ const KINDS = {
     endpointHelp: "The privatemode-proxy sidecar, not api.privatemode.ai — only the sidecar attests the deployment and encrypts prompts.",
     plan: true,
   },
+  openrouter: {
+    label: "OpenRouter",
+    blurb: "An OpenRouter API key, billed per token from its credit. Only the models ticked below are offered and served; non-Anthropic models depend on OpenRouter's translation for Claude Code.",
+    keyHelp: "From openrouter.ai → Keys. Checked against OpenRouter's key endpoint, which spends nothing, before it is stored.",
+    openRouter: true,
+  },
   custom: {
     label: "Custom Anthropic API Host",
     blurb: "Any endpoint speaking the Anthropic Messages API — a self-hosted model, a gateway, another vendor.",
@@ -714,6 +724,12 @@ function addCredentialModal(root) {
   const modelsRow = field("Models", models,
     "Left blank, the host is asked what it serves. Append [ctx] or [ctx/max_output] per model to declare context sizes the host doesn't publish itself — accepts 262000, 262k, 1M, etc. Claude Code uses these for its context management.");
   const planRow = field("Plan", plan, "Display only — it does not affect routing.");
+  // The OpenRouter picker loads OpenRouter's catalogue, so it is built only
+  // when that type is chosen.
+  const orSlot = el("div", { class: "or-picker-slot" });
+  const orRow = field("Models", orSlot,
+    "Tick the models this key serves. They appear in Claude Code's /model picker as claude-or-<id> and on the OpenAI API as openrouter/<id>.");
+  let orPicker = null;
 
   const advanced = el("details", { class: "form-adv" }, [
     el("summary", { text: "Advanced" }),
@@ -744,7 +760,7 @@ function addCredentialModal(root) {
   };
 
   const body = el("div", { class: "form" }, [
-    kindRow, method.root, claudeFlow.root, endpointRow, keyRow, jsonRow, modelsRow, advanced, probe.root,
+    kindRow, method.root, claudeFlow.root, endpointRow, keyRow, jsonRow, modelsRow, orRow, advanced, probe.root,
     ...Object.values(flows).map((f) => f.root), err,
   ]);
 
@@ -798,6 +814,18 @@ function addCredentialModal(root) {
           models: models.value.split(",").map(parseModelSpec).filter(Boolean),
           weight: Number(weight.value) || 0,
         });
+      } else if (k === "openrouter") {
+        if (!key.value.trim()) throw new Error("Enter the API key.");
+        const ids = orPicker ? orPicker.ids() : [];
+        if (!ids.length) throw new Error("Tick at least one model.");
+        const out = await api.addKey({
+          provider: k,
+          api_key: key.value.trim(),
+          label: label.value.trim(),
+          weight: Number(weight.value) || 0,
+          models: ids,
+        });
+        if (out && out.warning) toast(out.warning, "warning", 8000);
       } else {
         if (!key.value.trim()) throw new Error("Enter the API key.");
         await api.addKey({
@@ -827,11 +855,17 @@ function addCredentialModal(root) {
     err.textContent = "";
     if (methodOnly) return;
     setHelp(kindRow, cfg.blurb);
-    endpointRow.hidden = !!cfg.needsJSON || !!cfg.managedOAuth;
+    // OpenRouter's endpoint is fixed: no endpoint field, nothing to test.
+    endpointRow.hidden = !!cfg.needsJSON || !!cfg.managedOAuth || !!cfg.openRouter;
     keyRow.hidden = !!cfg.needsJSON || !!cfg.managedOAuth;
     modelsRow.hidden = !cfg.models;
     planRow.hidden = !cfg.plan;
-    testBtn.hidden = !!cfg.needsJSON || !!cfg.managedOAuth;
+    testBtn.hidden = !!cfg.needsJSON || !!cfg.managedOAuth || !!cfg.openRouter;
+    orRow.hidden = !cfg.openRouter;
+    if (cfg.openRouter && !orPicker) {
+      orPicker = openRouterPicker();
+      orSlot.append(orPicker.root);
+    }
     advanced.hidden = !!cfg.managedOAuth;
     for (const [ch, flow] of Object.entries(flows)) {
       flow.root.hidden = cfg.managedOAuth !== ch;
@@ -1276,6 +1310,128 @@ function editModelsModal(c, root) {
   return m;
 }
 
+// ---------------------------------------------------------------------------
+// OpenRouter model picker — search OpenRouter's tool-capable catalogue and tick
+// the models a key serves. Ticked rows stay listed above the search results.
+// ---------------------------------------------------------------------------
+
+// Below this many tokens Claude Code's own context management struggles; the
+// row stays selectable but says so.
+const SMALL_CONTEXT = 200_000;
+
+// openRouterPicker renders the picker. stored is the credential's current
+// models ({id, display_name, context_window}), pre-ticked; those OpenRouter
+// no longer offers are listed apart and drop out when unticked.
+function openRouterPicker(stored = []) {
+  const selected = new Map(stored.map((m) => [m.id.toLowerCase(), m.id]));
+  let catalogue = [];
+  let offered = new Set();
+  const search = el("input", {
+    class: "input", type: "search", spellcheck: "false", autocomplete: "off",
+    placeholder: "Search by ID or name", "aria-label": "Search OpenRouter models",
+  });
+  const count = el("span", { class: "or-picker__count", "aria-live": "polite" });
+  const status = el("p", { class: "field-help", text: "Loading OpenRouter's models…" });
+  const list = el("div", { class: "or-picker__list", role: "group", "aria-label": "OpenRouter models" });
+  const root = el("div", { class: "or-picker" }, [el("div", { class: "or-picker__bar" }, [search, count]), status, list]);
+  const price = (n) => (Number(n) > 0 ? "$" + Number(n).toFixed(Number(n) < 1 ? 3 : 2) : "—");
+  const showCount = () => { count.textContent = `${selected.size} selected`; };
+
+  function row(m, gone) {
+    const key = m.id.toLowerCase();
+    const box = el("input", { type: "checkbox", "aria-label": `Serve ${m.id}` });
+    box.checked = selected.has(key);
+    box.addEventListener("change", () => {
+      if (box.checked) selected.set(key, m.id);
+      else selected.delete(key);
+      showCount();
+    });
+    const ctx = Number(m.context_length ?? m.context_window ?? 0);
+    return el("label", { class: "or-picker__row" + (gone ? " or-picker__row--gone" : "") }, [
+      box,
+      el("span", { class: "or-picker__name", text: m.name || m.display_name || m.id }),
+      el("span", { class: "or-picker__id", text: m.id }),
+      el("span", { class: "or-picker__ctx", text: ctx > 0 ? `${compactNum(ctx)} ctx` : "ctx unknown" }),
+      el("span", { class: "or-picker__price", text: gone ? "" :
+        `${price(m.prompt_usd_per_mtok)} in · ${price(m.completion_usd_per_mtok)} out /Mtok` }),
+      ctx > 0 && ctx < SMALL_CONTEXT ? el("span", { class: "or-picker__note", text: "small context for Claude Code" }) : null,
+    ]);
+  }
+
+  function draw() {
+    clear(list);
+    const q = search.value.trim().toLowerCase();
+    const picked = catalogue.filter((m) => selected.has(m.id.toLowerCase()));
+    const gone = stored.filter((m) => !offered.has(m.id.toLowerCase()));
+    const rest = catalogue.filter((m) => !selected.has(m.id.toLowerCase()) &&
+      (!q || m.id.toLowerCase().includes(q) || (m.name || "").toLowerCase().includes(q)));
+    if (picked.length) {
+      list.append(el("div", { class: "or-picker__group", text: "Selected" }), ...picked.map((m) => row(m, false)));
+    }
+    if (gone.length) {
+      list.append(el("div", { class: "or-picker__group", text: "No longer offered by OpenRouter" }),
+        ...gone.map((m) => row(m, true)));
+    }
+    list.append(el("div", { class: "or-picker__group", text: q ? `${rest.length} matching` : `All models (${rest.length})` }),
+      ...rest.map((m) => row(m, false)));
+    showCount();
+  }
+
+  search.addEventListener("input", draw);
+  showCount();
+  api.openRouterModels().then((rows) => {
+    catalogue = rows || [];
+    offered = new Set(catalogue.map((m) => m.id.toLowerCase()));
+    status.hidden = true;
+    draw();
+  }).catch((e) => {
+    status.textContent = `OpenRouter's model list could not be loaded: ${e.message}`;
+    status.classList.add("form-err");
+  });
+  // Selection order is insertion order, which the server keeps.
+  return { root, ids: () => [...selected.values()] };
+}
+
+function openRouterModelsModal(c, root) {
+  const id = c.id || c.credential_id;
+  const picker = openRouterPicker(c.models || []);
+  const err = el("p", { class: "form-err", role: "alert" });
+  const m = modal({
+    title: "Edit models",
+    subtitle: `Models served through ${c.label || id}.`,
+    wide: true,
+    body: el("div", { class: "form" }, [
+      picker.root,
+      el("p", { class: "field-help", text: "Unticking a model stops serving it; sessions using it must pick another model." }),
+      err,
+    ]),
+    actions: [
+      button("Cancel", { onClick: () => m.close() }),
+      button("Save models", {
+        kind: "primary",
+        onClick: async (ev) => {
+          const btn = ev.currentTarget;
+          const ids = picker.ids();
+          err.textContent = "";
+          if (!ids.length) { err.textContent = "Tick at least one model."; return; }
+          btn.disabled = true;
+          try {
+            await api.updateCredModels(id, ids.map((x) => ({ id: x })));
+            m.close();
+            toast("Models updated", "good");
+            render(root);
+          } catch (e) {
+            err.textContent = e.message || "Could not update models.";
+          } finally {
+            btn.disabled = false;
+          }
+        },
+      }),
+    ],
+  });
+  return m;
+}
+
 // ---------------------------------------------------------------------------
 // Update tokens modal — replace tokens from a fresh login
 // ---------------------------------------------------------------------------
diff --git a/internal/webui/static/js/pages/usage.js b/internal/webui/static/js/pages/usage.js
index cbdf480..d9a3f0c 100644
--- a/internal/webui/static/js/pages/usage.js
+++ b/internal/webui/static/js/pages/usage.js
@@ -104,9 +104,37 @@ function renderCharts(wrap, scopedLabel) {
   selectionChart(grid, win);
 }
 
+// usd formats dollars: whole amounts bare ("$100"), others to the cent.
+function usd(v) {
+  const n = Number(v) || 0;
+  return "$" + (Number.isInteger(n) ? String(n) : n.toFixed(2));
+}
+
+// creditRow shows an OpenRouter key's spend. A key with a limit gets a meter
+// filled to spend / limit; one without gets the same row with no bar, since
+// there is nothing to fill against.
+function creditRow(c) {
+  const expires = c.expires_at
+    ? "expires " + new Date(c.expires_at).toLocaleDateString(undefined, { year: "numeric", month: "short", day: "numeric" })
+    : null;
+  if (c.limit_usd != null && c.limit_usd > 0) {
+    const used = (Number(c.usage_usd) || 0) / c.limit_usd * 100;
+    const detail = `${usd(c.usage_usd)} of ${usd(c.limit_usd)}` + (c.limit_reset ? ` · resets ${c.limit_reset}` : "");
+    return meter({ label: "Credit", value: used, resets: [detail, expires].filter(Boolean).join(" · ") });
+  }
+  return el("div", { class: "metered" }, [
+    el("div", { class: "meter__top" }, [
+      el("span", { class: "meter__label", text: "Credit" }),
+      el("span", { class: "meter__pct", text: `${usd(c.usage_usd)} spent · ${usd(c.usage_weekly_usd)} this week` }),
+    ]),
+    expires ? el("div", { class: "metered__break", text: expires }) : null,
+  ]);
+}
+
 // meteredRows renders observed token usage in the same slot the utilization
-// meters occupy, so the card reads consistently across providers.
-function meteredRows(m) {
+// meters occupy, so the card reads consistently across providers. An
+// OpenRouter key's credit, when read, comes first.
+function meteredRows(m, credit) {
   const w = (label, d) => {
     d = d || {};
     const total = (d.input_tokens || 0) + (d.output_tokens || 0) +
@@ -122,6 +150,7 @@ function meteredRows(m) {
     ]);
   };
   return el("div", { class: "sub-card__meters" }, [
+    credit ? creditRow(credit) : null,
     w("5-hour window", m?.five_hour),
     w("7-day window", m?.seven_day),
   ]);
@@ -163,12 +192,14 @@ function subCard(r) {
     // observed, and there is no bar — there is no published allowance to fill
     // against, and inventing one would read as authoritative when it is not.
     noUsageAPI
-      ? meteredRows(r.metered)
+      ? meteredRows(r.metered, r.credit)
       : el("div", { class: "sub-card__meters" }, quotaMeters(r, five, seven, scoped)),
     sel ? selectionRow(sel) : null,
-    el("div", { class: "sub-card__foot", text: noUsageAPI
-      ? "metered by this proxy — no quota API upstream"
-      : (r.captured_at ? `snapshot ${relTime(tsOf(r.captured_at))}` : "no snapshot yet") }),
+    el("div", { class: "sub-card__foot", text: r.credit
+      ? `credit read from OpenRouter ${relTime(tsOf(r.credit.checked_at))} · tokens metered by this proxy`
+      : noUsageAPI
+        ? "metered by this proxy — no quota API upstream"
+        : (r.captured_at ? `snapshot ${relTime(tsOf(r.captured_at))}` : "no snapshot yet") }),
   ]);
 }
 
diff --git a/internal/webui/static/js/providers.js b/internal/webui/static/js/providers.js
index 75c5656..9d1fccb 100644
--- a/internal/webui/static/js/providers.js
+++ b/internal/webui/static/js/providers.js
@@ -8,8 +8,9 @@ const PROVIDERS = {
   codex: { name: "OpenAI Codex", mark: "O", color: "#10a37f", order: 3, description: "Codex subscriptions · account quota windows" },
   gemini: { name: "Google Gemini", mark: "✦", color: "#5286ee", order: 4, description: "Gemini subscriptions · shared model quota" },
   privatemode: { name: "Privatemode", mark: "PM", color: "#3a9d7a", order: 5, description: "Confidential inference · attested, end-to-end encrypted · proxy-metered usage" },
-  custom: { name: "Custom Anthropic", mark: "</>", color: "#9a79c7", order: 6, description: "Anthropic-compatible hosts · proxy-metered usage" },
-  custom_openai: { name: "Custom OpenAI", mark: "</>", color: "#699cae", order: 7, description: "OpenAI-compatible hosts · proxy-metered usage" },
+  openrouter: { name: "OpenRouter", mark: "OR", color: "#6d6ff2", order: 6, description: "OpenRouter keys · credit and proxy-metered usage" },
+  custom: { name: "Custom Anthropic", mark: "</>", color: "#9a79c7", order: 7, description: "Anthropic-compatible hosts · proxy-metered usage" },
+  custom_openai: { name: "Custom OpenAI", mark: "</>", color: "#699cae", order: 8, description: "OpenAI-compatible hosts · proxy-metered usage" },
 };
 
 export function providerInfo(id = "anthropic") {
```

Run: `for f in internal/webui/static/js/providers.js internal/webui/static/js/api.js internal/webui/static/js/mock.js internal/webui/static/js/pages/credentials.js internal/webui/static/js/pages/usage.js; do node --check "$f" || exit 1; done && go build ./... && go test -count=1 ./internal/webui/`
Expected: no `node --check` output, `ok  github.com/p4u/claude-proxy/internal/webui` (the files are embedded with `go:embed`).

Then check in a browser at `http://127.0.0.1:8765/index.html?mock=1` (or `go run ./cmd/claude-proxy serve` with a UI
password and `?mock=1`), with the devtools console open; every item must hold and the console must show no error:
1. Subscriptions (`#/usage`): an "OpenRouter" section after Privatemode, description "OpenRouter keys · credit and
   proxy-metered usage". `openrouter-main` shows a "Credit" meter at 25.5% labelled
   "$25.50 of $100 · resets monthly · expires <date>"; `openrouter-team` shows a no-bar row "Credit  $3.07 spent ·
   $2.10 this week"; both show the 5-hour and 7-day metered rows below and the foot "credit read from OpenRouter … ·
   tokens metered by this proxy".
2. Credentials (`#/credentials`): an OpenRouter group with the two keys; their actions menu has *Edit models* and no
   *Change endpoint* or *Refresh token*.
3. *Edit models* on `openrouter-main`: the picker lists "Selected" (Kimi K2), "No longer offered by OpenRouter"
   (`retired/old-model`, ticked, "small context for Claude Code") and "All models (7)" with name, ID, context and
   "$x in · $y out /Mtok"; rows under 200K show "small context for Claude Code"; "2 selected" updates on tick.
   Searching "qwen" keeps the Selected and No-longer-offered groups on top and shows "1 matching". Unticking the
   retired model and saving shows "Models updated" and the card then reports "1 model(s)".
4. *Add credential* → type "OpenRouter": no Endpoint, Plan, Models-text or *Test connection*; the picker loads.
   *Add* with no tick shows "Tick at least one model."; with key `sk-or-v1-empty-test` and one tick it shows the toast
   "the OpenRouter key has no credit left…" and "Credential added", and the new key appears.
5. Every other type still shows its old fields (GLM: Endpoint + Plan; custom: Endpoint + Models text + Test connection).

Step 3: commit
`git commit -m "feat(webui): pick openrouter models and show key credit" -- internal/webui/static/js/providers.js internal/webui/static/js/api.js internal/webui/static/js/mock.js internal/webui/static/js/pages/credentials.js internal/webui/static/js/pages/usage.js internal/webui/static/css/credentials.css`

Interfaces this task provides to later tasks: `api.openRouterModels()`; `PROVIDERS.openrouter` (order 6; custom 7, custom_openai 8); mock routes `GET /openrouter/models`, OpenRouter branches of `POST /credentials/keys` and `POST /credentials/{id}/models`, and `credit` on `/usage/current` rows for `cred_or01`/`cred_or02`.

### Task 10: CLI add-key --model, creds openrouter-models, TUI k flow

Model: sonnet   Repo: /home/p4u/claude-proxy   Files: cmd/claude-proxy/main.go, cmd/claude-proxy/openrouter_test.go (new), internal/tui/tui.go, internal/tui/update.go, internal/tui/openrouter_test.go (new)

Goal: add OpenRouter keys from the CLI (`--provider openrouter --model …`, key on stdin) and the TUI (`sk-or-` inference, model prompt instead of endpoint), and list the catalogue with `creds openrouter-models [--search]` (AC8, AC13).

`credsAddKey` keeps its behaviour for other providers; the refactor only injects streams and returns exit codes (2 for flag misuse, 1 for a failed add). The model prompt raises the text input's `CharLimit` to 4096 for the comma-separated list and `resetInput` restores 256.

Step 1: write the failing test

Create `cmd/claude-proxy/openrouter_test.go`:

```go
package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/openrouter"
	"github.com/p4u/claude-proxy/internal/provider"
)

const cliORCatalogue = `{"data":[
 {"id":"moonshotai/kimi-k2","name":"MoonshotAI: Kimi K2","context_length":262144,"top_provider":{"max_completion_tokens":65536},
  "pricing":{"prompt":"0.0000006","completion":"0.0000025"},"supported_parameters":["tools"]},
 {"id":"x/small","name":"Small","context_length":32768,"supported_parameters":["tools"]}]}`

// cliORFake serves a test OpenRouter; keyBody answers GET /key. down makes
// every request fail; url is the base the package points at.
func cliORFake(t *testing.T, keyBody string) (down *atomic.Bool, url string) {
	t.Helper()
	down = new(atomic.Bool)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/models" && !down.Load():
			fmt.Fprint(w, cliORCatalogue)
		case r.URL.Path == "/api/v1/key" && r.Header.Get("Authorization") == "Bearer sk-or-v1-test":
			fmt.Fprint(w, keyBody)
		default:
			http.Error(w, "no", http.StatusServiceUnavailable)
		}
	}))
	url = srv.URL + "/api"
	restore := openrouter.SetBaseURLForTest(url)
	t.Cleanup(func() { restore(); srv.Close() })
	return down, url
}

// AC8: creds add-key --provider openrouter --model … stores the selection.
func TestCredsAddKeyOpenRouter(t *testing.T) {
	_, _ = cliORFake(t, `{"data":{"limit":10,"limit_remaining":0}}`)
	path, db := cliDB(t)
	var stdout, stderr bytes.Buffer
	code := addKey(context.Background(),
		[]string{"--provider", "openrouter", "--model", "moonshotai/kimi-k2", "--model", "X/Small", "--label", "or", "--db", path},
		strings.NewReader("sk-or-v1-test\n"), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "provider=openrouter") || !strings.Contains(stdout.String(), "models=2") ||
		!strings.Contains(stdout.String(), "endpoint=https://openrouter.ai/api") {
		t.Fatalf("stdout = %q", stdout.String())
	}
	if !strings.Contains(stderr.String(), "warning: the OpenRouter key has no credit left") {
		t.Fatalf("stderr = %q", stderr.String())
	}
	list, err := creds.List(context.Background(), db)
	if err != nil || len(list) != 1 || list[0].Provider != provider.OpenRouter || len(list[0].Models) != 2 || list[0].Models[1].ID != "x/small" {
		t.Fatalf("stored %+v (%v)", list, err)
	}
}

// AC8: the flags that do not apply are refused before anything is checked.
func TestCredsAddKeyOpenRouterRefusals(t *testing.T) {
	_, _ = cliORFake(t, `{"data":{}}`)
	path, _ := cliDB(t)
	for _, tc := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"--provider", "openrouter", "--endpoint", "https://evil.example", "--model", "x/small"}, 2, "OpenRouter has a fixed endpoint"},
		{[]string{"--provider", "openrouter"}, 1, "select at least one OpenRouter model"},
		{[]string{"--provider", "glm", "--model", "glm-4.7"}, 2, "--model is only for --provider openrouter"},
	} {
		var stdout, stderr bytes.Buffer
		code := addKey(context.Background(), append(tc.args, "--db", path), strings.NewReader("sk-or-v1-test"), &stdout, &stderr)
		if code != tc.code || !strings.Contains(stderr.String(), tc.want) {
			t.Errorf("%v: exit %d, stderr %q", tc.args, code, stderr.String())
		}
	}
}

// AC8: creds openrouter-models lists the filtered catalogue, searchable.
func TestCredsOpenRouterModels(t *testing.T) {
	down, url := cliORFake(t, `{"data":{}}`)
	var stdout, stderr bytes.Buffer
	if code := openRouterModels(context.Background(), []string{"--search", "KIMI"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "ID") || !strings.Contains(lines[1], "moonshotai/kimi-k2") ||
		!strings.Contains(lines[1], "262144") || !strings.Contains(lines[1], "65536") || !strings.Contains(lines[1], "0.60") || !strings.Contains(lines[1], "2.50") {
		t.Fatalf("output:\n%s", stdout.String())
	}
	stdout.Reset()
	if code := openRouterModels(context.Background(), nil, &stdout, &stderr); code != 0 || strings.Count(stdout.String(), "\n") != 3 {
		t.Fatalf("all models: exit %d\n%s", code, stdout.String())
	}

	openrouter.SetBaseURLForTest(url) // drops the cached list
	down.Store(true)
	stderr.Reset()
	if code := openRouterModels(context.Background(), nil, &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "HTTP 503") {
		t.Fatalf("catalogue down: exit %d, stderr %q", code, stderr.String())
	}
}
```

Create `internal/tui/openrouter_test.go`:

```go
package tui

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/openrouter"
	"github.com/p4u/claude-proxy/internal/provider"
	"github.com/p4u/claude-proxy/internal/store"
)

func enter(m *model, value string) tea.Cmd {
	m.input.SetValue(value)
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	return cmd
}

// AC13: an sk-or- key infers OpenRouter; the flow asks for model IDs instead
// of an endpoint and refuses an empty answer.
func TestAddOpenRouterKeyFlow(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/key":
			fmt.Fprint(w, `{"data":{"usage":0}}`)
		case "/api/v1/models":
			fmt.Fprint(w, `{"data":[{"id":"moonshotai/kimi-k2","name":"Kimi K2","context_length":262144,"supported_parameters":["tools"]},
			 {"id":"x/small","name":"Small","context_length":32768,"supported_parameters":["tools"]}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	defer openrouter.SetBaseURLForTest(srv.URL + "/api")()
	db, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	m := &model{db: db, refresher: creds.NewRefresher(db)}
	m.initTables()
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("k")})
	if !strings.Contains(m.input.Prompt, "openrouter") {
		t.Fatalf("provider prompt = %q", m.input.Prompt)
	}
	enter(m, "")
	enter(m, "sk-or-v1-test")
	if m.inputKind != inputAPIKeyModels || m.pendingProvider != provider.OpenRouter {
		t.Fatalf("after the key: kind %v provider %q", m.inputKind, m.pendingProvider)
	}
	enter(m, " , ")
	if m.inputKind != inputAPIKeyModels || !m.isErr {
		t.Fatalf("an empty model answer was accepted: kind %v status %q", m.inputKind, m.status)
	}
	long := strings.Repeat("y", 300)
	m.input.SetValue("moonshotai/kimi-k2, x/small," + long)
	if got := m.input.Value(); !strings.HasSuffix(got, long) {
		t.Fatalf("the model prompt truncated a long list to %d chars", len(got))
	}
	enter(m, "moonshotai/kimi-k2, x/small")
	if m.inputKind != inputAPIKeyLabel {
		t.Fatalf("after the models: kind %v", m.inputKind)
	}
	cmd := enter(m, "or")
	if cmd == nil {
		t.Fatal("the label step returned no command")
	}
	if done, ok := cmd().(actionDoneMsg); !ok || done.err != nil || !strings.Contains(done.msg, "2 models") {
		t.Fatalf("add: %+v", done)
	}
	list, err := creds.List(context.Background(), db)
	if err != nil || len(list) != 1 || list[0].Provider != provider.OpenRouter || list[0].Label != "or" || len(list[0].Models) != 2 {
		t.Fatalf("stored %+v (%v)", list, err)
	}
	if m.input.CharLimit != 256 {
		t.Fatalf("char limit left at %d", m.input.CharLimit)
	}

	// Other sk- keys still infer MiMo and get the endpoint prompt.
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("k")})
	enter(m, "")
	enter(m, "sk-mimo-key")
	if m.inputKind != inputAPIKeyEndpoint || m.pendingProvider != provider.MiMo {
		t.Fatalf("sk- key: kind %v provider %q", m.inputKind, m.pendingProvider)
	}
}
```

Run: `go test -count=1 ./cmd/claude-proxy/ ./internal/tui/`

Expected: build failures `internal/tui/openrouter_test.go:56:20: undefined: inputAPIKeyModels` and `cmd/claude-proxy/openrouter_test.go:49:10: undefined: addKey` … `undefined: openRouterModels`

Step 2: implement

Apply this diff:

```diff
diff --git a/cmd/claude-proxy/main.go b/cmd/claude-proxy/main.go
index f6792c6..1115e80 100644
--- a/cmd/claude-proxy/main.go
+++ b/cmd/claude-proxy/main.go
@@ -22,6 +22,7 @@ import (
 	"github.com/p4u/claude-proxy/internal/codexgateway"
 	"github.com/p4u/claude-proxy/internal/creds"
 	"github.com/p4u/claude-proxy/internal/ingest"
+	"github.com/p4u/claude-proxy/internal/openrouter"
 	"github.com/p4u/claude-proxy/internal/plugins"
 	"github.com/p4u/claude-proxy/internal/pool"
 	"github.com/p4u/claude-proxy/internal/prettylog"
@@ -56,6 +57,10 @@ Usage:
   claude-proxy creds add-key       --provider glm|mimo|privatemode [--endpoint sgp|https://…]
                                    [--key KEY] [--label NAME] [--plan TIER] [--weight N]
                                                  # omit --key to read it from stdin
+  claude-proxy creds add-key       --provider openrouter --model ID [--model ID]...
+                                   [--key KEY] [--label NAME] [--weight N]
+                                                 # fixed endpoint; models from openrouter-models
+  claude-proxy creds openrouter-models [--search TEXT]   # OpenRouter models with tool calling
   claude-proxy creds update <id>   --from FILE   # replace tokens from a fresh login
   claude-proxy creds export        [--db PATH]   # JSONL to stdout
   claude-proxy creds import-bulk   [--db PATH]   # JSONL from stdin
@@ -420,7 +425,7 @@ func runTUI(args []string) {
 
 func runCreds(args []string) {
 	if len(args) == 0 {
-		fmt.Fprintln(os.Stderr, "creds: missing subcommand (import|add-key|add-custom|set-endpoint|update|export|import-bulk|list|usage|usage-history|disable|rm|refresh|set-weight)")
+		fmt.Fprintln(os.Stderr, "creds: missing subcommand (import|add-key|openrouter-models|add-custom|set-endpoint|update|export|import-bulk|list|usage|usage-history|disable|rm|refresh|set-weight)")
 		os.Exit(2)
 	}
 	ctx := context.Background()
@@ -429,6 +434,8 @@ func runCreds(args []string) {
 		credsImport(ctx, args[1:])
 	case "add-key":
 		credsAddKey(ctx, args[1:])
+	case "openrouter-models":
+		credsOpenRouterModels(ctx, args[1:])
 	case "set-endpoint":
 		credsSetEndpoint(ctx, args[1:])
 	case "add-custom":
@@ -506,43 +513,114 @@ func credsUpdate(ctx context.Context, args []string) {
 		c.ID, c.Label, c.SubscriptionType, string(c.Status), c.ExpiresAt.Format(time.RFC3339))
 }
 
-// credsAddKey adds a static API-key credential (currently GLM). OAuth
-// subscriptions keep using `creds import` with a .credentials.json.
+// credsAddKey adds a static API-key credential (GLM, MiMo, Privatemode or
+// OpenRouter). OAuth subscriptions keep using `creds import`.
 func credsAddKey(ctx context.Context, args []string) {
-	fs := flag.NewFlagSet("creds add-key", flag.ExitOnError)
+	if code := addKey(ctx, args, os.Stdin, os.Stdout, os.Stderr); code != 0 {
+		os.Exit(code)
+	}
+}
+
+// addKey is credsAddKey with its streams injected; it returns the exit code.
+func addKey(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
+	fs := flag.NewFlagSet("creds add-key", flag.ContinueOnError)
+	fs.SetOutput(stderr)
 	dbPath := fs.String("db", "./proxy.db", "sqlite database path")
-	prov := fs.String("provider", string(provider.GLM), "provider id (glm, mimo or privatemode)")
+	prov := fs.String("provider", string(provider.GLM), "provider id (glm, mimo, privatemode or openrouter)")
 	key := fs.String("key", "", "API key (omit to read from stdin)")
 	label := fs.String("label", "", "display label (defaults to the provider id)")
 	plan := fs.String("plan", "", "plan tier label, e.g. lite|pro|max (display only)")
 	endpoint := fs.String("endpoint", "", "endpoint name (e.g. sgp|ams|cn) or full https:// URL; empty = provider default")
 	weight := fs.Int("weight", 0, "selection weight (0 = provider default)")
-	_ = fs.Parse(args)
+	var models multiFlag
+	fs.Var(&models, "model", "OpenRouter model ID to serve (repeatable; --provider openrouter only)")
+	if err := fs.Parse(args); err != nil {
+		return 2
+	}
+	p := provider.ID(*prov)
+	if p == provider.OpenRouter && strings.TrimSpace(*endpoint) != "" {
+		fmt.Fprintf(stderr, "add-key: %s has a fixed endpoint\n", provider.Get(p).Name)
+		return 2
+	}
+	if p != provider.OpenRouter && len(models) > 0 {
+		fmt.Fprintln(stderr, "add-key: --model is only for --provider openrouter")
+		return 2
+	}
 
 	apiKey := strings.TrimSpace(*key)
 	if apiKey == "" {
 		// Reading from stdin keeps the key out of the shell history and out of
 		// the process list, where a --key flag would be visible to any local
 		// user via `ps`.
-		raw, err := io.ReadAll(os.Stdin)
+		raw, err := io.ReadAll(stdin)
 		if err != nil {
-			fmt.Fprintf(os.Stderr, "add-key: read stdin: %v\n", err)
-			os.Exit(1)
+			fmt.Fprintf(stderr, "add-key: read stdin: %v\n", err)
+			return 1
 		}
 		apiKey = strings.TrimSpace(string(raw))
 	}
 
-	db := openDB(*dbPath)
+	db, err := store.Open(*dbPath)
+	if err != nil {
+		fmt.Fprintf(stderr, "open db %s: %v\n", *dbPath, err)
+		return 1
+	}
 	defer db.Close()
 
-	fmt.Fprintf(os.Stderr, "verifying key with %s...\n", provider.Get(provider.ID(*prov)).Name)
-	c, err := ingest.ImportKey(ctx, db, provider.ID(*prov), *label, *plan, apiKey, *endpoint, *weight)
+	fmt.Fprintf(stderr, "verifying key with %s...\n", provider.Get(p).Name)
+	if p == provider.OpenRouter {
+		c, warning, err := ingest.ImportOpenRouterKey(ctx, db, *label, apiKey, models, *weight)
+		if err != nil {
+			fmt.Fprintf(stderr, "add-key: %v\n", err)
+			return 1
+		}
+		if warning != "" {
+			fmt.Fprintf(stderr, "warning: %s\n", warning)
+		}
+		fmt.Fprintf(stdout, "added %s  provider=%s  label=%s  endpoint=%s  weight=%d  models=%d\n",
+			c.ID, c.Provider, c.Label, provider.ResolveBaseURL(c.Provider, c.BaseURL), c.Weight, len(c.Models))
+		return 0
+	}
+	c, err := ingest.ImportKey(ctx, db, p, *label, *plan, apiKey, *endpoint, *weight)
 	if err != nil {
-		fmt.Fprintf(os.Stderr, "add-key: %v\n", err)
-		os.Exit(1)
+		fmt.Fprintf(stderr, "add-key: %v\n", err)
+		return 1
 	}
-	fmt.Printf("added %s  provider=%s  label=%s  endpoint=%s  weight=%d\n",
+	fmt.Fprintf(stdout, "added %s  provider=%s  label=%s  endpoint=%s  weight=%d\n",
 		c.ID, c.Provider, c.Label, provider.ResolveBaseURL(c.Provider, c.BaseURL), c.Weight)
+	return 0
+}
+
+// credsOpenRouterModels lists OpenRouter's tool-capable models, the IDs that
+// creds add-key --provider openrouter --model accepts.
+func credsOpenRouterModels(ctx context.Context, args []string) {
+	if code := openRouterModels(ctx, args, os.Stdout, os.Stderr); code != 0 {
+		os.Exit(code)
+	}
+}
+
+// openRouterModels is credsOpenRouterModels with its streams injected.
+func openRouterModels(ctx context.Context, args []string, stdout, stderr io.Writer) int {
+	fs := flag.NewFlagSet("creds openrouter-models", flag.ContinueOnError)
+	fs.SetOutput(stderr)
+	search := fs.String("search", "", "show only models whose ID or name contains TEXT")
+	if err := fs.Parse(args); err != nil {
+		return 2
+	}
+	list, err := openrouter.Catalogue(ctx)
+	if err != nil {
+		fmt.Fprintf(stderr, "openrouter-models: %v\n", err)
+		return 1
+	}
+	needle := strings.ToLower(strings.TrimSpace(*search))
+	fmt.Fprintf(stdout, "%-56s  %9s  %8s  %10s  %10s\n", "ID", "CONTEXT", "OUTPUT", "$IN/MTOK", "$OUT/MTOK")
+	for _, m := range list {
+		if needle != "" && !strings.Contains(strings.ToLower(m.ID), needle) && !strings.Contains(strings.ToLower(m.Name), needle) {
+			continue
+		}
+		fmt.Fprintf(stdout, "%-56s  %9d  %8d  %10.2f  %10.2f\n", m.ID, m.ContextLength, m.MaxOutput, m.PromptPrice, m.CompletionPrice)
+	}
+	return 0
 }
 
 // credsAddCustom probes an arbitrary Anthropic-compatible host and adds it.
diff --git a/internal/tui/tui.go b/internal/tui/tui.go
index 5a3f38f..59c94bd 100644
--- a/internal/tui/tui.go
+++ b/internal/tui/tui.go
@@ -54,6 +54,8 @@ const (
 	inputAPIKeyEndpoint
 	inputAPIKeyLabel
 	inputEditEndpoint
+	// OpenRouter asks for model IDs instead of an endpoint.
+	inputAPIKeyModels
 )
 
 var (
@@ -86,6 +88,8 @@ type model struct {
 	pendingJSON  string
 	// pendingProvider carries the inferred provider across the API-key steps.
 	pendingProvider provider.ID
+	// pendingModels carries an OpenRouter key's model IDs to the label step.
+	pendingModels []string
 
 	confirm     bool
 	confirmText string
diff --git a/internal/tui/update.go b/internal/tui/update.go
index 9ac25b0..15dcafe 100644
--- a/internal/tui/update.go
+++ b/internal/tui/update.go
@@ -174,9 +174,9 @@ func (m *model) handleCredKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
 	case "p": // import a new credential by pasting JSON
 		m.startPaste()
 		return m, nil
-	case "k": // add a static API-key credential (GLM / MiMo / Privatemode)
+	case "k": // add a static API-key credential (GLM / MiMo / Privatemode / OpenRouter)
 		m.pendingProvider = ""
-		m.startInput(inputAPIKeyProvider, "Provider [glm|mimo|privatemode] (blank = detect from key): ", "")
+		m.startInput(inputAPIKeyProvider, "Provider [glm|mimo|privatemode|openrouter] (blank = detect from key): ", "")
 		return m, nil
 	}
 
@@ -281,6 +281,8 @@ func (m *model) resetInput() {
 	m.paste.Reset()
 	m.pendingID, m.pendingFile, m.pendingLabel, m.pendingJSON = "", "", "", ""
 	m.pendingProvider = ""
+	m.pendingModels = nil
+	m.input.CharLimit = 256
 }
 
 func (m *model) submitInput() (tea.Model, tea.Cmd) {
@@ -333,11 +335,11 @@ func (m *model) submitInput() (tea.Model, tea.Cmd) {
 		return m, m.importCred(file, label)
 	case inputAPIKeyProvider:
 		switch p := provider.ID(strings.ToLower(val)); p {
-		case "", provider.GLM, provider.MiMo, provider.Privatemode:
+		case "", provider.GLM, provider.MiMo, provider.Privatemode, provider.OpenRouter:
 			m.pendingProvider = p
 		default:
 			m.resetInput()
-			m.status, m.isErr = "unknown provider "+val+" — use glm, mimo or privatemode", true
+			m.status, m.isErr = "unknown provider "+val+" — use glm, mimo, privatemode or openrouter", true
 			return m, nil
 		}
 		m.startInput(inputAPIKey, "API key: ", "")
@@ -350,27 +352,56 @@ func (m *model) submitInput() (tea.Model, tea.Cmd) {
 		m.pendingJSON = val // reused as the pending secret between steps
 		p := m.pendingProvider
 		if p == "" {
-			// Inferred from the key's own prefix: MiMo Token Plan keys start
-			// with "tp-", Z.AI keys do not. Privatemode keys carry no marker,
-			// so they must be named in the previous step.
-			p = provider.GLM
-			if strings.HasPrefix(val, "tp-") || strings.HasPrefix(val, "sk-") {
+			// Inferred from the key's own prefix: OpenRouter keys start with
+			// "sk-or-", MiMo Token Plan keys with "tp-" or "sk-", Z.AI keys
+			// with neither. Privatemode keys carry no marker, so they must be
+			// named in the previous step.
+			switch {
+			case strings.HasPrefix(val, "sk-or-"):
+				p = provider.OpenRouter
+			case strings.HasPrefix(val, "tp-") || strings.HasPrefix(val, "sk-"):
 				p = provider.MiMo
+			default:
+				p = provider.GLM
 			}
 		}
 		m.pendingProvider = p
+		if p == provider.OpenRouter {
+			// The endpoint is fixed; the models are what the operator picks.
+			m.startInput(inputAPIKeyModels, "OpenRouter model IDs, comma-separated (see creds openrouter-models): ", "")
+			m.input.CharLimit = 4096
+			return m, nil
+		}
 		m.startInput(inputAPIKeyEndpoint, endpointPrompt(p), "")
 		return m, nil
+	case inputAPIKeyModels:
+		var ids []string
+		for _, id := range strings.Split(val, ",") {
+			if id = strings.TrimSpace(id); id != "" {
+				ids = append(ids, id)
+			}
+		}
+		if len(ids) == 0 {
+			m.status, m.isErr = "at least one model ID is required", true
+			return m, nil
+		}
+		m.pendingModels = ids
+		m.input.CharLimit = 256
+		m.startInput(inputAPIKeyLabel, "Label (blank = provider name): ", "")
+		return m, nil
 	case inputAPIKeyEndpoint:
 		m.pendingLabel = val // endpoint choice, carried to the next step
 		m.startInput(inputAPIKeyLabel, "Label (blank = provider name): ", "")
 		return m, nil
 	case inputAPIKeyLabel:
 		key, endpoint, label := m.pendingJSON, m.pendingLabel, val
-		p := m.pendingProvider
+		p, models := m.pendingProvider, m.pendingModels
 		m.resetInput()
 		m.busy = true
 		m.status = "verifying API key…"
+		if p == provider.OpenRouter {
+			return m, m.addOpenRouterKey(key, label, models)
+		}
 		return m, m.addKeyCred(p, key, label, endpoint)
 	case inputEditEndpoint:
 		id := m.pendingID
@@ -482,6 +513,23 @@ func (m *model) addKeyCred(p provider.ID, apiKey, label, endpoint string) tea.Cm
 	}
 }
 
+// addOpenRouterKey verifies an OpenRouter key at /key and stores it with
+// its models, resolved against OpenRouter's catalogue.
+func (m *model) addOpenRouterKey(apiKey, label string, models []string) tea.Cmd {
+	db := m.db
+	return func() tea.Msg {
+		c, warning, err := ingest.ImportOpenRouterKey(context.Background(), db, label, apiKey, models, 0)
+		if err != nil {
+			return actionDoneMsg{err: fmt.Errorf("add key: %w", err)}
+		}
+		msg := fmt.Sprintf("added %s (%s, %s, %d models)", c.ID, c.Label, c.Provider, len(c.Models))
+		if warning != "" {
+			msg += " — warning: " + warning
+		}
+		return actionDoneMsg{msg: msg}
+	}
+}
+
 // setEndpoint re-points a key credential; the key is re-verified against the
 // new endpoint before anything is written, so a wrong pick cannot break a
 // working credential.
```

Run: `go build ./... && go vet ./... && go test -race -count=1 ./cmd/claude-proxy/ ./internal/tui/`

Expected: `ok  github.com/p4u/claude-proxy/cmd/claude-proxy` and `ok  github.com/p4u/claude-proxy/internal/tui`.

Step 3: commit

`git commit -m "feat(cli): add openrouter keys and list its models from the cli and tui" -- cmd/claude-proxy/main.go cmd/claude-proxy/openrouter_test.go internal/tui/tui.go internal/tui/update.go internal/tui/openrouter_test.go`

Interfaces this task provides to later tasks: `func addKey(ctx, args []string, stdin io.Reader, stdout, stderr io.Writer) int` and `func openRouterModels(ctx, args []string, stdout, stderr io.Writer) int` (package main; `credsAddKey`/`credsOpenRouterModels` wrap them with `os.Exit`); `creds openrouter-models` subcommand; TUI `inputAPIKeyModels` and `model.pendingModels`. CLI usage text documents `--provider openrouter --model ID`.

### Task 11: docs: CLAUDE.md, README.md, docs/WEBUI.md
Model: haiku   Repo: /home/p4u/claude-proxy   Files: CLAUDE.md, README.md, docs/WEBUI.md
Goal: document the provider, the API additions, the `credit` field and the rollback rule exactly as below (AC16).

Step 1: write the failing test
Run: `grep -c "claude-or-" CLAUDE.md README.md docs/WEBUI.md; grep -c "/api/openrouter/models" docs/WEBUI.md`
Expected: `CLAUDE.md:0`, `README.md:0`, `docs/WEBUI.md:0` and `0`.

Step 2: implement
Apply this diff (text transcribed; do not reword):

````diff
diff --git a/CLAUDE.md b/CLAUDE.md
index c4567de..9948689 100644
--- a/CLAUDE.md
+++ b/CLAUDE.md
@@ -8,7 +8,7 @@ This file provides guidance to Claude Code (claude.ai/code) when working with co
 
 It serves `/v1/*` as a transparent pass-through for Anthropic-compatible upstreams, swapping in a managed credential's `Authorization` header. Custom OpenAI-compatible hosts are translated at the boundary while clients still speak the Anthropic Messages API. This is what Claude Code clients connect to.
 
-Eight provider modes are supported (`internal/provider`): **Anthropic** OAuth subscriptions, **Z.AI GLM** coding plans, **Xiaomi MiMo** token plans, **OpenAI Codex** and **Google Gemini** subscriptions through a private CLIProxyAPI sidecar, **Privatemode** confidential inference through Edgeless Systems' attesting privatemode-proxy sidecar, and dynamic **custom Anthropic** or **custom OpenAI-compatible** hosts. The provider that serves a request is decided by the model the client asked for, so a user picks a GLM, GPT, Gemini, or custom-host model in Claude Code's `/model` picker and it just works. See [Providers](#providers-multi-upstream).
+Nine provider modes are supported (`internal/provider`): **Anthropic** OAuth subscriptions, **Z.AI GLM** coding plans, **Xiaomi MiMo** token plans, **OpenAI Codex** and **Google Gemini** subscriptions through a private CLIProxyAPI sidecar, **Privatemode** confidential inference through Edgeless Systems' attesting privatemode-proxy sidecar, **OpenRouter** API keys with an operator-chosen model selection, and dynamic **custom Anthropic** or **custom OpenAI-compatible** hosts. The provider that serves a request is decided by the model the client asked for, so a user picks a GLM, GPT, Gemini, or custom-host model in Claude Code's `/model` picker and it just works. See [Providers](#providers-multi-upstream).
 
 ## Build & Test Commands
 
@@ -125,6 +125,7 @@ The provider registry also contains these non-default modes:
 |---|---|---|---|
 | OpenAI Codex | private CLIProxyAPI sidecar; accounts live there | sidecar translates the Anthropic request to OpenAI | `gpt-*` → `claude-gpt-*` |
 | Google Gemini | same sidecar, Antigravity OAuth accounts | sidecar translates the Anthropic request to Gemini | `gemini-*` → `claude-gemini-*` (+ `[1m]`) |
+| OpenRouter | fixed `https://openrouter.ai/api`; models = the selection stored on each key | pass-through on both surfaces; only selected models are served | `<id>` → `claude-or-<id>` (+ `[1m]` at ≥1M) |
 | Custom Anthropic | per-credential URL and model catalogue | Anthropic Messages pass-through | native ID → `claude-<id>` |
 | Custom OpenAI | per-credential URL and model catalogue | `internal/proxy/openai.go` translates Chat Completions | native ID → `claude-openai-<id>` |
 
@@ -595,6 +596,68 @@ the attested worker, but claude-proxy itself reads them to route.
   Watchtower only updates `claude-proxy`. `data/privatemode/` holds the
   sidecar's manifest transparency log.
 
+### OpenRouter (`provider.OpenRouter`, `internal/openrouter`, `proxy/openrouter.go`)
+
+An OpenRouter API key serves any model of OpenRouter's catalogue, billed per
+token from the key's credit. The operator adds a key and ticks the models it
+may serve; nothing else is asked.
+
+- **Fixed endpoint** (`Provider.FixedEndpoint`, true only here):
+  `ResolveBaseURL` ignores a stored `base_url`, `ResolveEndpoint` refuses any
+  non-empty choice, `ImportKey` refuses `openrouter` ("use the OpenRouter
+  flow"), and `UpdateKeyEndpoint` / `POST /api/credentials/{id}/endpoint`
+  answer 400 "OpenRouter has a fixed endpoint". The key only ever goes to
+  `https://openrouter.ai/api` (`provider.OpenRouterBaseURL`, shared with the
+  package). The metadata clients refuse redirects.
+- **Adding a key costs nothing** (`ingest.ImportOpenRouterKey`): `GET
+  /api/v1/key` verifies it (401/403 → "OpenRouter rejected the API key";
+  provisioning/management and expired keys are refused); the selected IDs are
+  resolved case-insensitively against `openrouter.Catalogue` (tool-capable,
+  no `:batch`, text output; cached 1 h, one fetch in flight) and stored as
+  `creds.Model` with OpenRouter's name, window and max output. A catalogue
+  outage fails the add rather than storing bare IDs (a 1M model would read as
+  200K). A key with no credit left is stored with a warning. Duplicates stay
+  provider-blind; a custom-host copy of the key is named in the error.
+- **Picker and routing**: `claude-or-<id>` (alias-only; `WireModel` also
+  strips `[1m]`, which OpenRouter rejects). `serveModels` merges the union of
+  the selections on active/limited keys through `customModels` → `augment1M`
+  → `advertise`. On `/openai/v1` the models are `openrouter/<id>`;
+  `openAIRoute` takes `<provider>/<model>` only when a registry provider ID
+  precedes the first `/`, otherwise it falls through to the custom and alias
+  lookups (OpenRouter IDs contain `/`). Sticky keys are `openrouter:<conv>`,
+  not model-scoped: any key serves any model.
+- **Only selected models are served** (`openRouterSelected`,
+  `refuseUnselected`): any other `claude-or-*` / `openrouter/*` model gets a
+  local 404 (`not_found_error`, or `model_not_found` on `/openai/v1`) with
+  `X-Router-Reason: model-not-selected`, before the user limit and any
+  binding, logged to `request_log` with no credential and no tokens. Per-user
+  limits count output tokens only, so an open route would let any user spend
+  the key on any model.
+- **402 = out of credit**: on `POST /v1/messages` or `/openai/v1/chat/completions`
+  an OpenRouter 402 marks the key `limited` for 10 minutes
+  (`openRouterCreditCooldown`), is relayed unchanged without a synthesized
+  `Retry-After`, drops the key's cached credit (`openrouter.Forget`) and logs
+  WARN "upstream 402; marked credential limited". A pin on a limited
+  OpenRouter key moves to an active OpenRouter key on its next request
+  (`bindLocked`, the limited-child path); with none active it stays. Other
+  providers keep relaying 402 untouched.
+- **Credit**: `/api/usage/current` adds `credit` per OpenRouter key from
+  `openrouter.Credit` (`/key`, cached 60 s per credential and key hash,
+  failures remembered 60 s, 256 entries). The handler waits at most 2 s; slower
+  fetches finish on a detached 10 s context and fill the cache for the next
+  poll. Credit is displayed only, never scored.
+- Haiku is not observe-only on OpenRouter (the haiku shortcut is Anthropic's
+  background model); claudio's family defaults consider Anthropic rows only.
+- **Rollback**: a binary without this provider resolves `openrouter` to
+  Anthropic, and its usage poller and `creds usage` would send the OpenRouter
+  key to `api.anthropic.com/api/oauth/usage`. Before deploying an older image,
+  note each OpenRouter key's label and models and `creds rm` every OpenRouter
+  credential (disabling is not enough); re-add them after rolling forward. If
+  an old binary ran against an active OpenRouter row, rotate that key.
+- OpenRouter's caveat: Claude Code is "only guaranteed to work with the
+  Anthropic first-party provider"; other models depend on OpenRouter's
+  translation. Prompt capture applies as for other non-Privatemode providers.
+
 ### OpenAI-compatible API (`proxy/openaiapi.go`, base `/openai/v1`)
 
 Non-Claude-Code agents (Pi, opencode, any OpenAI SDK) connect to
@@ -610,10 +673,12 @@ to the UI's cookie auth).
   per-user `cache_salt`), Codex and Gemini (CLIProxyAPI's `/v1/chat/completions`,
   verified on production 2026-10-15 with an unknown-model probe), and custom
   OpenAI hosts (`base_url` already ends in its version, so `/chat/completions` is
-  appended). Anthropic, GLM and MiMo would need a reverse translator and are
-  not listed; they stay on the Anthropic surface.
+  appended), and OpenRouter. Anthropic, GLM and MiMo would need a reverse
+  translator and are not listed; they stay on the Anthropic surface.
 - **Model IDs are `<provider>/<native id>`** (`privatemode/glm-5.3`,
-  `codex/gpt-5.5`, `custom_openai/<declared>`); the claude-* aliases also route.
+  `codex/gpt-5.5`, `custom_openai/<declared>`, `openrouter/moonshotai/kimi-k2`);
+  the claude-* aliases also route. A prefix that is not a provider ID falls
+  through to the custom and alias lookups, since model IDs may contain `/`.
   The list is derived from the shared catalogue (`GetCatalogue`), minus
   `[1m]`/`-gw` picker rows, with `context_length` where known.
 - **Same request path otherwise:** `enforceUserLimit`, sticky binding
@@ -661,6 +726,7 @@ shorten(agentID)`; see [Subagents on their own subscriptions](#subagents-on-thei
 | `internal/tui/` | Interactive Bubble Tea management UI (credentials + users tabs) for `claude-proxy tui` |
 | `internal/webui/` | Embedded browser dashboard (`go:embed`), served at `/` when `CLAUDE_PROXY_UI_PASSWORD` or single sign-on (`CLAUDE_PROXY_OAUTH_*`, replaces the password) is set (old `/ui` 308-redirects); cookie-authenticated JSON API under `/api` (contract: `docs/WEBUI.md`) |
 | `internal/provider/` | Per-upstream behaviour table (base URL, model prefixes, refreshability, usage API, `[1m]` support) |
+| `internal/openrouter/` | OpenRouter metadata: filtered, sanitised catalogue (`Catalogue`), free key check (`CheckKey`) and cached credit (`Credit`, `Cached`, `Forget`); `SetBaseURLForTest` for other packages' tests |
 | `internal/codexgateway/` | Private CLIProxyAPI client, sanitized Codex OAuth/account management, and synthetic gateway-credential reconciliation |
 | `internal/proxy/` | Proxy-mode HTTP handler + `AuthMiddleware` (two-tier auth, request logging); `routing.go` maps model → provider |
 | `internal/pool/` | Usage-aware weighted-random selection + sticky conversation→credential binding |
@@ -812,7 +878,7 @@ without storing raw upstream error text.
 ### Storage Schema (SQLite)
 
 Tables (`internal/store/schema.go`), among them `plugins` and `plugin_env` (claudio plugins, env values are secrets), `routing_event` (hashed routing audit, see Selection Algorithm), `codex_account_weight` (operator base weights for sidecar accounts), `app_secret` (secrets generated once and kept across restarts, e.g. UI session signing; never exposed) and `user_tokens.email` (unique when set, partial index added in the ALTER list): `credentials` (incl. `provider`:
-`anthropic` | `glm` | `mimo` | `codex` | `gemini` | `privatemode` | `custom` | `custom_openai`, added via
+`anthropic` | `glm` | `mimo` | `codex` | `gemini` | `privatemode` | `openrouter` | `custom` | `custom_openai`, added via
 the swallow-duplicate `ALTER TABLE` mechanism — its `DEFAULT 'anthropic'` is
 what migrates existing rows, no backfill needed),
 `conversations` (whose `id` is the provider-qualified sticky key), `rr_cursor` (legacy round-robin state), `user_tokens` (named bearer tokens, plus the per-user usage cap `limit_output_tokens` / `limit_window_seconds`, `0` = unlimited, `block_suggestions` = suppress Claude Code's prompt-suggestion requests, and `spread_subagents` = give each Claude Code subagent its own binding, default `1`), `request_log` (one row per forwarded request, for per-user stats), `usage_history` (utilization snapshots driving selection), `prompt_log` (last user prompt per `POST /v1/messages`, `user_token_id` FK `ON DELETE SET NULL`; never stores responses, gated + retained by `CLAUDE_PROXY_PROMPT_RETENTION_DAYS`, captured in `internal/proxy/promptcapture.go` and pruned by its hourly janitor), `conversation_message` (opt-in whole-conversation capture: `UNIQUE(conv_id, seq)` where `seq` is the message's index in the request's `messages` array, so re-sent history is idempotent; same retention window and janitor as `prompt_log`). Deleting a credential cascades to `usage_history` (`ON DELETE CASCADE`); `conversations` bindings are cleared inside `creds.Delete`'s transaction, since older DBs created that FK without a cascade clause. `request_log` additionally carries per-request token usage columns (`model`, `input_tokens`, `output_tokens`, `cache_creation_tokens`, `cache_read_tokens`), added via the existing swallow-duplicate `ALTER TABLE` migration mechanism and populated by `internal/proxy/usagecapture.go` from the tee'd response stream (SSE and non-streaming JSON) — this feeds the web UI's token stats and never affects what the client receives. Core dependency: `modernc.org/sqlite` (pure Go, no CGO required); `guptarohit/asciigraph` for usage charts and `charmbracelet/bubbletea`+`lipgloss`+`bubbles` for the management TUI.
@@ -906,7 +972,9 @@ TUI keys — Credentials tab: `r` refresh token, `u` update token from a fresh l
 `.credentials.json` directly (multi-line; `ctrl+s` to import). Users tab: `c` create,
 `R` rotate token, `d` disable/enable, `x` delete. `tab` switches tabs, `q` quits.
 
-TUI keys also include `k` — add a static API key (GLM or MiMo).
+TUI keys also include `k` — add a static API key (GLM, MiMo, Privatemode or
+OpenRouter; an `sk-or-` key is detected as OpenRouter and asks for model IDs
+instead of an endpoint).
 
 ### Adding a GLM (Z.AI) or MiMo API key
 
@@ -916,6 +984,8 @@ TUI keys also include `k` — add a static API key (GLM or MiMo).
 echo "$ZAI_KEY" | claude-proxy creds add-key --provider glm --label zai-main --plan pro
 make add-key PROVIDER=glm LABEL=zai-main            # prompts for the key
 make add-key PROVIDER=mimo LABEL=mimo-main ENDPOINT=sgp  # regional Token Plan key
+claude-proxy creds openrouter-models --search kimi        # OpenRouter IDs with tool calling
+echo "$OR_KEY" | claude-proxy creds add-key --provider openrouter --model moonshotai/kimi-k2
 ```
 
 The key is verified with a live `POST /v1/messages` using `max_tokens:1` before
@@ -1017,7 +1087,7 @@ cat f.jsonl | make import-credentials  # Restore from backup
 
 Weights default: `max/team/enterprise=5`, `pro=1` (derived from subscription tier in the credential file).
 
-CLI equivalents live under `claude-proxy creds <import|add-key|set-endpoint|add-custom|update|export|import-bulk|list|usage|usage-history|disable|rm|refresh|set-weight>`.
+CLI equivalents live under `claude-proxy creds <import|add-key|openrouter-models|set-endpoint|add-custom|update|export|import-bulk|list|usage|usage-history|disable|rm|refresh|set-weight>`.
 
 ## User Token Management (multi-user auth)
 
diff --git a/README.md b/README.md
index 90f2e57..0cf8abc 100644
--- a/README.md
+++ b/README.md
@@ -70,8 +70,9 @@ to keep them alive.
 - **Multiple providers** — Anthropic subscriptions, OpenAI-compatible custom
   hosts, [Z.AI GLM](https://docs.z.ai/devpack/tool/claude) coding plans, and
   [Xiaomi MiMo](https://mimo.mi.com/docs/en-US/tokenplan/integration/claudecode)
-  token plans in one pool. Their models appear in Claude Code's `/model` picker
-  and are selectable transparently.
+  token plans, Privatemode and [OpenRouter](https://openrouter.ai) keys in one
+  pool. Their models appear in Claude Code's `/model` picker and are
+  selectable transparently.
 - **Sticky binding** — each Claude Code conversation pins to a single credential (the binding is persisted across restarts); a long-lived pin may move to a substantially better-provisioned Anthropic subscription after an API header notice; `REBALANCE_SESSIONS=0` disables it.
 - **Usage-aware weighted selection** for new conversations: each credential's score combines its configured weight with its live 7-day usage headroom and how close that window is to resetting, and a credential that has hit either the 5h or the 7d limit is excluded entirely. Default weights: `max`/`team`/`enterprise` = 5, `pro` = 1.
 - **Automatic refresh** — proactive (every 60 s if `expires_at < now+5min`) and reactive (on `401` retry once with a fresh token).
@@ -488,6 +489,42 @@ Models appear in `/model` as `claude-pm-glm-5.3`, `claude-pm-glm-5.3[1m]`,
 this proxy, whatever the prompt-retention or full-capture settings; token counts
 are still recorded for the stats. Each user gets their own prompt cache.
 
+## OpenRouter
+
+An OpenRouter key serves the models you tick for it, billed per token from the
+key's credit. The endpoint is fixed (`https://openrouter.ai/api`); you supply
+the key and the models.
+
+```bash
+claude-proxy creds openrouter-models --search kimi     # IDs with tool calling, context, prices
+echo "$OR_KEY" | claude-proxy creds add-key --provider openrouter \
+  --model moonshotai/kimi-k2 --model anthropic/claude-opus-4.5 --label openrouter-main
+```
+
+The web UI's *Add credential → OpenRouter* offers a searchable picker, and
+*Edit models* on the key's card changes the selection later. The TUI's `k`
+accepts `openrouter` (an `sk-or-` key is detected) and asks for comma-separated
+model IDs. The key is checked with OpenRouter's free `GET /key`, so adding it
+spends nothing.
+
+- Claude Code sees `claude-or-<id>` (with a `[1m]` row for 1M-token models);
+  OpenAI clients see `openrouter/<id>` on `/openai/v1`.
+- Only ticked models are served. Any other OpenRouter model is refused locally
+  with `404` and `X-Router-Reason: model-not-selected`.
+- A key that runs out of credit (`402`) rests for 10 minutes; its
+  conversations move to another active OpenRouter key.
+- The Subscriptions page shows each key's credit (spent / limit) next to the
+  token counts metered by the proxy.
+- OpenRouter says Claude Code "is only guaranteed to work with the Anthropic
+  first-party provider"; other models depend on OpenRouter's translation.
+
+**Rollback:** an older image does not know `openrouter` and would treat the
+key as an Anthropic subscription, sending it to Anthropic's usage API. Before
+deploying an older image, note each OpenRouter key's label and models and
+delete the credentials (`creds rm <id>`; disabling is not enough), then add
+them again after rolling forward. If an old image ran with an active
+OpenRouter key, rotate the key at OpenRouter.
+
 ## OpenAI-compatible API
 
 Agents that speak OpenAI Chat Completions (Pi, opencode, the OpenAI SDKs)
diff --git a/docs/WEBUI.md b/docs/WEBUI.md
index 6f37ba4..e62c171 100644
--- a/docs/WEBUI.md
+++ b/docs/WEBUI.md
@@ -172,7 +172,8 @@ value claims.
 - `GET /api/usage/current` → per credential, latest snapshot + live counters:
   `[{credential_id,label,subscription_type,provider,has_usage_api,status,weight,
      five_hour:{pct,resets_at},seven_day:{pct,resets_at},
-     seven_day_scoped?:{pct,resets_at,label},captured_at,selection:{...}}]`
+     seven_day_scoped?:{pct,resets_at,label},captured_at,selection:{...},
+     metered?:{...},credit?:{...}}]`
   (from `usage_history` latest row per cred; include resets_at).
   `seven_day_scoped` is the model-scoped weekly cap Anthropic publishes as a
   `weekly_scoped` entry in the usage API's `limits[]` — `label` names the model
@@ -191,7 +192,13 @@ value claims.
   rolling window. The UI renders these where the meters would go, with no bar:
   there is no published allowance, so there is deliberately no percentage, and
   the figure counts only traffic through this proxy. Credentials with a real
-  usage API omit `metered`. Codex rows (`provider: "codex"`) carry OpenAI's
+  usage API omit `metered`. OpenRouter rows add `credit` when a reading
+  exists: `{usage_usd, limit_usd?, remaining_usd?, limit_reset, usage_daily_usd,
+  usage_weekly_usd, usage_monthly_usd, is_free_tier, expires_at?, checked_at}`
+  (USD; `limit_usd`/`remaining_usd` absent for a key without a limit,
+  `expires_at` for one without expiry). Read from OpenRouter's `GET /key`,
+  cached 60 s; the handler waits at most 2 s and a slower fetch fills the cache
+  for the next poll, so a card shows the last reading or none. Codex rows (`provider: "codex"`) carry OpenAI's
   plan name in `subscription_type` (`team`, `prolite`, …) and only the windows
   OpenAI enforces: `seven_day_scoped` is never present, and a plan without a
   5-hour limit (`prolite`) sets `five_hour.absent: true`, which the UI reads
@@ -229,9 +236,13 @@ value claims.
   `organization.rate_limit_tier`. Same-plan reconnects retain known metadata
   when a tier is missing; a changed plan clears an obsolete tier unless the
   new login supplies a replacement. JSONL backups preserve the tier.
-- `POST /api/credentials/keys` `{provider, api_key, endpoint?, label?, plan?, weight?}`
+- `POST /api/credentials/keys` `{provider, api_key, endpoint?, label?, plan?, weight?, models?}`
   → add a static API key (`ingest.ImportKey`). `provider` is `glm`, `mimo` or
-  `privatemode` (verified through the privatemode-proxy sidecar).
+  `privatemode` (verified through the privatemode-proxy sidecar), or
+  `openrouter` with `models: ["<openrouter id>", …]` (`ingest.ImportOpenRouterKey`:
+  verified free at OpenRouter's `GET /key`, IDs resolved against its
+  catalogue, response may carry `warning` for a key with no credit left).
+  `models` for another provider, or an `endpoint` for OpenRouter, is `400`.
   `endpoint` is a short name from the provider's endpoint list (`sgp`, `ams`,
   `cn`, `payg`, `global`) or a full `https://` URL; empty selects the provider
   default. Verified before storing with a live `max_tokens:1 POST /v1/messages`
@@ -265,15 +276,25 @@ value claims.
   URL or key may have changed since. `models` overrides discovery; omitted, the
   discovered catalogue is used. `400` if the host is unusable or no model could
   be determined.
+- `GET /api/openrouter/models` → OpenRouter's tool-capable catalogue for the
+  model picker, fetched by the server (cached 1 h):
+  `[{id, name, context_length, max_output, prompt_usd_per_mtok,
+  completion_usd_per_mtok}]`. `502` with the error when it cannot be fetched.
 - `POST /api/credentials/{id}/models` `{models:[{id,display_name?,context_window?,max_output?}]}`
-  → replace a custom host's declared model list after creation
+  → for an OpenRouter key: only each `id` is read; IDs are resolved against
+  the catalogue as at add time, a stored ID OpenRouter no longer offers is
+  kept with its stored metadata, at least one is required. Otherwise:
+  replace a custom host's declared model list after creation
   (`creds.SetModels`): rename an id, set a context window the probe could not
   discover, or add/remove entries. Ids are trimmed and must be non-empty and
   unique within the credential (case-insensitive); `context_window`/`max_output`
   must not be negative (0 = unknown, omitted from `/v1/models`); an id carrying
   the advertise prefix (`claude-`, `claude-openai-`) or a trailing `[1m]` is
   rejected — the former would be advertised as if it were a native
-  Anthropic/Codex model, the latter can never match a request. The same id on
+  Anthropic/Codex model, the latter can never match a request. So is an id
+  whose advertised name would start with an alias-only prefix (`or-x` →
+  `claude-or-x`, `pm-x` → `claude-pm-x`): that name routes to OpenRouter or
+  Privatemode, not to the host. The same id on
   several hosts stays allowed: that is pooling.
   Renaming or removing an id changes what `/v1/models` advertises; sessions
   addressed to the old id stop resolving until they switch models. `400` for
````

Run: `grep -c "claude-or-" CLAUDE.md README.md docs/WEBUI.md; grep -c "/api/openrouter/models" docs/WEBUI.md; grep -c "creds rm" README.md`
Expected: every count ≥ 1.

Step 3: commit
`git commit -m "docs(openrouter): document the openrouter provider" -- CLAUDE.md README.md docs/WEBUI.md`

Interfaces this task provides to later tasks: none.

### Task 12: per-user cap on /openai/v1
Model: sonnet   Repo: /home/p4u/claude-proxy   Files: internal/proxy/userlimit.go, internal/proxy/userlimit_test.go
Goal: a user over their output-token cap is refused on `POST /openai/v1/chat/completions` as on `POST /v1/messages`
(owner decision 2026-12-02, preflight F3). Runs after Task 6 and before Task 11; it shares no file with Tasks 1-10.

Step 1: write the failing test. In `internal/proxy/userlimit_test.go`, add `TestUserLimitBlocksOpenAIChat`, built like
`TestUserLimitBlocksOverCap` (same `mkUser` / `addUsageRow` / `identityFor` helpers and handler setup) but sending
`POST /openai/v1/chat/completions` with body `{"model":"privatemode/glm-5.3","messages":[{"role":"user","content":"hi"}]}`
through the handler (reuse the OpenAI-surface setup of `TestOpenAIChatThroughPrivatemode` in openaiapi_test.go for a
routable provider). Assert: status 429; `Retry-After` set and positive; `X-Router-Reason: user-quota`; `Content-Type:
application/json`; body decodes as `{"error":{"type":"rate_limit_error","code":"rate_limit_exceeded","message":<non-empty>}}`
(OpenAI shape, no top-level `"type":"error"`); the fake upstream received no request; one `request_log` row with
status 429, empty `credential_id` and `conv_id`, path `/openai/v1/chat/completions`. Add a second case: the same user
under their cap is served (200) on that path. Keep every existing test unchanged; `TestUserLimitBlocksOverCap` must
still see the Anthropic-shaped body on `/v1/messages`.
Run: `go test -count=1 -run 'TestUserLimit' ./internal/proxy/`
Expected: `--- FAIL: TestUserLimitBlocksOpenAIChat` (status 200, not 429).

Step 2: implement in `internal/proxy/userlimit.go`:
- Replace the path guard with
  ```go
  	openAI := r.URL.Path == OpenAIBasePath+"/chat/completions"
  	if r.Method != http.MethodPost || (r.URL.Path != "/v1/messages" && !openAI) {
  		return false
  	}
  ```
  and update the doc comment ("Only POST /v1/messages and POST /openai/v1/chat/completions are metered …").
- Keep the header lines (`Retry-After`, `X-Router-Reason: user-quota`) before the body is written. For `openAI`, write the
  body with `openAIError(w, http.StatusTooManyRequests, "rate_limit_error", "rate_limit_exceeded", msg)` (it sets
  `Content-Type` and the status); otherwise keep the existing Anthropic-shaped body exactly as today.
- The `h.logRequest(...)` call is unchanged (it already uses `r.URL.Path`).
Run: `go test -race -count=1 ./internal/proxy/`
Expected: `ok  	github.com/p4u/claude-proxy/internal/proxy`

Step 3: commit
`git commit -m "fix(proxy): enforce per-user caps on the openai surface" -- internal/proxy/userlimit.go internal/proxy/userlimit_test.go`

Interfaces this task provides to later tasks: none (Task 11 documents the behaviour).

## Merge and release
<!-- Not copied into briefs; the controller executes this after the gate audit. -->
1. Full suites on feat/openrouter-provider, from the repo root after the `export` line in Global Constraints:
   `go build ./... && go vet ./... && test -z "$(gofmt -l .)" && ~/.cache/claude-proxy/bin126/golangci-lint run --timeout=5m ./... && go test -race -count=1 ./...`
   → `0 issues.` and 19 packages `ok` (18 at base plus internal/openrouter), no `FAIL`. Plus the Task 9 browser check
   in `?mock=1` (AC7) re-run once on the final tree.
2. Live check (AC15) — owner action with the owner's key, on feat/openrouter-provider, before any merge or push. Nothing in it is
   committed; all state lives under ~/.cache/claude-proxy/openrouter-live/:
   (The scratch DB has no Anthropic credential; the haiku override keeps Claude Code's background calls on OpenRouter.)
   ```sh
   export GOTOOLCHAIN=go1.26.2
   D=$HOME/.cache/claude-proxy/openrouter-live; mkdir -p "$D"
   go build -o "$D/claude-proxy" ./cmd/claude-proxy
   "$D/claude-proxy" creds openrouter-models --search kimi           # pick a Kimi K2 ID that is listed
   # Spec text names moonshotai/kimi-k2; the 2026-12-02 catalogue lists e.g. moonshotai/kimi-k2-0905 instead.
   read -rs OR_KEY; printf '%s' "$OR_KEY" | "$D/claude-proxy" creds add-key --db "$D/proxy.db" \
     --provider openrouter --model <kimi id from above> --model anthropic/claude-opus-4.5 --label owner
   "$D/claude-proxy" users create --name live --db "$D/proxy.db"     # prints the user token
   CLAUDE_PROXY_UI_PASSWORD=live "$D/claude-proxy" serve --addr 127.0.0.1:8788 --db "$D/proxy.db" &
   curl -s -H "Authorization: Bearer <user token>" http://127.0.0.1:8788/v1/models | grep -o '"claude-or-[^"]*"'
   ANTHROPIC_BASE_URL=http://127.0.0.1:8788 ANTHROPIC_AUTH_TOKEN=<user token> CLAUDE_CODE_USE_GATEWAY=1 \
     CLAUDE_CODE_ENABLE_GATEWAY_MODEL_DISCOVERY=1 ANTHROPIC_DEFAULT_HAIKU_MODEL='claude-or-<kimi id>' \
     claude -p --model 'claude-or-<kimi id>' --output-format stream-json --verbose \
     'List the files in this directory with a tool, then say how many there are.' | grep -c '"type":"tool_use"'
   curl -s http://127.0.0.1:8788/openai/v1/chat/completions -H "Authorization: Bearer <user token>" \
     -H 'Content-Type: application/json' -d '{"model":"openrouter/<kimi id>","messages":[{"role":"user","content":"Say ok"}]}'
   curl -si http://127.0.0.1:8788/openai/v1/chat/completions -H "Authorization: Bearer <user token>" \
     -H 'Content-Type: application/json' -d '{"model":"openrouter/openai/gpt-4o","messages":[{"role":"user","content":"x"}]}' | grep -i 'x-router-reason'
   ```
   Pass: the `/v1/models` list shows the two `claude-or-` IDs (and `claude-or-anthropic/claude-opus-4.5[1m]`); the
   `claude -p` turn completes and the `grep -c` prints 1 or more; `grep -o 'claude-or-[^"]*' ~/.claude.json | sort -u`
   lists both selected models (if the Anthropic one is missing, report it: the client's picker filter dropped it); the chat call answers 200; the unselected model answers
   `404` with `X-Router-Reason: model-not-selected` (no OpenRouter charge); the web UI at `http://127.0.0.1:8788/`
   (password `live`) shows the OpenRouter card with its credit and the Credentials page shows the key with
   *Edit models*. Then stop the server (`kill %1; unset OR_KEY`), `creds rm` the key in the scratch DB and delete `$D` (the key stays in the
   owner's hands only).
3. **Owner OK required** (after the AC15 result is reported), then merge. One repo:
   `git checkout main && git merge --no-ff feat/openrouter-provider -m "feat(proxy): openrouter provider"`
   (feature branches land as merge commits, as for 70f7cde). Re-run step 1 on main.
4. **Owner OK required**, then release: `git push origin main` — push = production deploy
   (`main` → CI → `ghcr.io/p4u/claude-proxy:latest` → Watchtower). No version bump or tag.
5. Post-release checks (allow ~6 min CI + up to 6 min Watchtower):
   - CI green on the merge commit (`gh run list --branch main --limit 1`).
   - On `ssh vocdoni@claude.vocdoni.net` (see the prod-access memory for the ssh flags): `docker inspect claude-proxy`
     shows an image `Created` after the CI build, a new `StartedAt`, health `healthy`, `RestartCount` 0.
   - `docker logs --since 10m claude-proxy 2>&1 | sed 's/\x1b\[[0-9;]*m//g' | grep -c ' ERR '` → 0; `/health` answers.
   - `docker exec claude-proxy claude-proxy creds list --db /data/proxy.db` still lists every credential, and existing
     providers' `/v1/models` entries are unchanged (no OpenRouter key exists until the owner adds one).
   - Rollback rule: before deploying any image older than this merge, note each OpenRouter credential's label and
     models, `creds rm <id>` every OpenRouter credential (disabling is not enough: an old binary treats the row as an
     Anthropic subscription and its usage poller / `creds usage` send the key to api.anthropic.com), then deploy the
     old image; re-add the keys after rolling forward. If an old image ran with an active OpenRouter row, rotate
     that key at OpenRouter. A revert of this merge pushed to `main` is such a deploy (CI → `:latest` →
     Watchtower, automatic): remove the OpenRouter credentials first, then push the revert.
