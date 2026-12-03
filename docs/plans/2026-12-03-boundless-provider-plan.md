# Boundless provider: implementation plan

Spec: docs/specs/2026-12-03-boundless-provider-design.md
Class: architectural
Repos and branches: /home/p4u/claude-proxy → feat/boundless-provider (product code = main @ bb8d8f7; spec commits 39a201e, 2575f06, 5adb598 on top; tasks start at 5adb598)

Verification (2026-12-03, by the plan drafter): every Go and JS block below was applied in task order to a clone at
~/.cache/claude-proxy/scratch/boundless-plan/repo (never /tmp, never the working tree). After each task `go build ./...`,
`go vet ./...` and that task's tests ran and gave the failure and pass lines quoted below (failure lines were taken with
only the task's Step 1 applied). Every block was then re-applied with `git apply` (and the file creations/deletions as
written) to a fresh clone of 5adb598 in plan order, and after each task the tree was compared with the scratch tree:
identical after every task, and identical at the end. Final state: `go test -race -count=1 ./...` → 21 packages `ok`
(baseline 19 plus internal/modelmeta and internal/boundless), 2 without tests, 0 failures; `gofmt -l .` empty;
`go vet ./...` clean; `GOTOOLCHAIN=go1.26.2 ~/.cache/claude-proxy/bin126/golangci-lint run --timeout=5m ./...` →
`0 issues.`; `node --check` passed on the five changed .js files; the Task 9 UI was exercised in a headless browser
against `?mock=1` (Credentials: Boundless Edit models with the stale model unticked, save drops it, OpenRouter's stale
model still ticked; Replace key with a rejected and an accepted key; Add credential → Boundless with "Load models"
before and after entering a key, add with the no-allowance warning; OpenRouter add still loads its picker; Subscriptions
cards with plan, without plan and with no reading), 0 console errors or warnings.
`git diff 5adb598 -- '*openrouter*_test.go'` on the final tree shows exactly the three edits listed under "Spec
conflicts" below.

Spec conflicts found while drafting (not resolved silently; the plan does the minimum and flags them):
- AC9 lists the only permitted edits to existing OpenRouter tests, but two more are unavoidable. (1)
  `internal/provider/openrouter_test.go:61` asserts `FixedEndpoint` is set on OpenRouter alone; the spec gives Boundless
  `FixedEndpoint`, so Task 3 changes that condition to `(p.ID == OpenRouter || p.ID == Boundless)`. (2)
  `internal/tui/openrouter_test.go:86-93` asserts a bare `sk-mimo-key` infers MiMo; the spec's sanctioned TUI detection
  change refuses it, so Task 7 changes the key to `tp-mimo-key` (still MiMo) and its comment. Conversely the CLI string
  AC9 expects to change needs no test edit: the old pinned text `--model is only for --provider openrouter` is a
  substring of the new one, so `cmd/claude-proxy/openrouter_test.go` stays untouched.
- The spec names both a type `Credit{…}` and a function `Credit(ctx, credID, key)` in `internal/boundless`; one Go
  package cannot declare both. The type is `boundless.Credits` (after `/v1/credits`); the function keeps its name.

Deviations from the spec text, decided here and flagged to the controller:
- The importer/resolver dispatch is one switch in `ingest` (`ImportSelectedKey`, `ResolveSelectedModels`, and
  `ReplaceKey`'s key check), called by the web UI, CLI and TUI, instead of one switch per surface; catalogue and credit
  readers stay per surface (`/api/boundless/models`, `creds boundless-models`, `webui.readCredit`). Same behaviour, one
  place to add a third provider.
- `boundless.ErrKeyRejected` reads "the API key was rejected by Boundless": golangci-lint's ST1005 refuses an error
  string starting "Boundless …" (OpenRouter passes only because of its inner capital). `POST /api/boundless/models`
  still answers the spec's "Boundless rejected the API key".
- `internal/proxy/openrouter.go` becomes `internal/proxy/selected.go` (its content is no longer OpenRouter's);
  `openRouterCreditCooldown` becomes `prepaidCreditCooldown`. Neither name is referenced by a test.
- `creds boundless-models`: an empty piped key exits 2 with the same message as a terminal; `--search` matches IDs only
  (Boundless publishes no names). `creds replace-key`: other provider → exit 2, anything else that fails → exit 1.
- `POST /api/boundless/models`: a blank `api_key` counts as absent ("send exactly one of api_key and credential_id").
- Replace key with the credential's own key skips the pre-check; the transaction's duplicate check excludes the
  credential itself, so AC11's "Replace key with the same key" succeeds.

## Global Constraints
- Commit convention: conventional commits `type(scope): lowercase summary`, no AI attribution, no Co-Authored-By or similar trailers.
- Never push. Never `git add -A` or `git add .`; stage a task's new files by name, then commit with explicit paths.
- Build output and scratch files under ~/.cache/claude-proxy/, never /tmp or the working tree.
- Tests never call Boundless, OpenRouter, Anthropic or any real upstream; use httptest.
- No new Go or JS dependencies; the web UI stays build-free ES modules.
- Secrets never in code, logs, commits or realistic-looking fixtures.
- Never weaken or delete an existing test to get to green; the only permitted edits to existing OpenRouter tests are the three strings listed in AC9.
  (Plan ruling, see "Spec conflicts" above: of AC9's three, only the webui string needs an edit, plus the two edits named
  in Tasks 3 and 7. No other existing test changes.)
- Every new /api endpoint gets a mock.js counterpart.
- Before any go command: `mkdir -p ~/.cache/claude-proxy/tmp ~/.cache/claude-proxy/lintcache && export GOTOOLCHAIN=go1.26.2 GOTMPDIR=$HOME/.cache/claude-proxy/tmp TMPDIR=$HOME/.cache/claude-proxy/tmp GOLANGCI_LINT_CACHE=$HOME/.cache/claude-proxy/lintcache`
  (CI's Go is 1.26.2; the host default is newer). Lint with `~/.cache/claude-proxy/bin126/golangci-lint run --timeout=5m ./...`.
  Under the rtk hook, prefix `go test` with `rtk proxy` to see the raw lines quoted below.
- How to read the code blocks: "Create `path`" is a new file with exactly that content. "Patch `path`" is a `diff` block:
  save it under ~/.cache/claude-proxy/patches/ and run `git apply <file>` from the repo root; hunks are against the tree
  as it stands when the task starts (after the earlier tasks). "Delete `path`" names the command. If a patch does not
  apply, stop and report instead of improvising. Comments inside the blocks are part of them and are kept as written.
- The Boundless key goes only to `provider.BoundlessBaseURL` (`https://api.inference.boundless.network`): forwarding
  through `ResolveBaseURL` (fixed endpoint), metadata through `internal/boundless`, whose base URL moves only through
  `boundless.SetBaseURLForTest`, which panics outside a test binary. Redirects are refused. The key travels between
  browser and proxy only in POST bodies, and is never echoed, logged or put in an error message.
- Behaviour that must stay unchanged: OpenRouter's routing, catalogue, selection 404 (body byte-identical), 402/403
  handling, credit block, picker (stale model ticked), key add/edit flows and messages, except AC9's strings and the
  refusal log line ("model not selected; refused" with `provider`); MiMo except the TUI's bare-`sk-` detection; every
  other provider unchanged.
- Comments are 1-3 lines and say why.

## Review Focus
Line numbers are in the tree after all tasks.
- Flag refactor sites (Task 1): selection check internal/proxy/proxy.go:135 (runs after `blockSuggestion`, before
  `enforceUserLimit`) and internal/proxy/openaiapi.go:159; 402 branch internal/proxy/proxy.go:767 (after the 429 branch,
  before the 200 branch; `forgetCredit`, internal/proxy/selected.go:41); streak exemption internal/proxy/proxy.go:829-831
  (`prepaidRefusal`: 402 or 403 on a `PrepaidCredit` provider); catalogue internal/proxy/models1m.go:726; limited-pin move
  internal/pool/pool.go:250 (still gated by `!saturated`, `limitedNow`, `!accountBound`, `pickActiveOnly`);
  `WireModel` internal/provider/provider.go:670 (`Strip1MSuffix`). `selectedModel` (internal/proxy/selected.go:24)
  filters by the requested provider, so a model stored on a GLM or custom credential never opens a Boundless route.
- By-name sites outside proxy/pool (Task 2): `ImportKey` refusal (internal/ingest/apikey.go `SelectedModels`), the
  endpoint refusal moved into `addKeyCred` before dispatch (`FixedEndpoint`), `checkDuplicateKey` naming the provider,
  `ImportSelectedKey`/`ResolveSelectedModels` (internal/ingest/selected.go), CLI `addKey`, TUI models prompt.
- Replace key: `creds.ReplaceKey` (internal/creds/creds.go:676): one immediate transaction (duplicate check excluding
  itself, then the UPDATE), `store.Retry` for busy only; `ingest.ReplaceKey` (internal/ingest/replacekey.go:23): provider
  check before any outbound call, free key check per provider, both credit caches dropped, response never carries the key.
- `POST /api/boundless/models` authorization (internal/webui/boundless.go:18): exactly one field; the `credential_id`
  provider check at :44 runs before `boundless.Catalogue`, so no other provider's token is ever sent to Boundless;
  existing `/api` auth (administrators only; same-origin for non-GET under SSO) is unchanged.
- Per-key catalogue cache (internal/boundless/boundless.go:115 `Catalogue`, :172 eviction): keyed by SHA-256 of the key
  (no cross-key leakage), 10-minute TTL, 16 keys with oldest-fetch eviction, one flight per key, 401/403 deletes the
  entry, other failures serve last good under 1 h, empty result is an error that replaces nothing.
- TUI detection (internal/tui/update.go:365): a bare `sk-` key with a blank provider is refused with the input reset
  (key cleared) and no command returned; `tp-` → MiMo, no prefix → GLM, named providers unchanged.
- Shared credit budget (internal/webui/openrouter.go:71 `readCredit`, :99 `prepaidCredits`): every active/limited
  `PrepaidCredit` key fetched concurrently on a detached 10 s context, one 2 s timer, `Cached` fallback; disabled keys
  never queried.
- Untrusted parsing (internal/boundless/boundless.go:194 `get` with caps 1 MiB / 64 KiB, :229 `parseCatalogue`, :275
  `parseEntry`, :357 `parseCredits`; internal/modelmeta): JSON type-checked, IDs via `ValidID`, names via `CleanText`.

## Task order and parallelism
| Task | Depends on | Repo/files | May run in parallel with |
|---|---|---|---|
| 1 flags and modelmeta (OpenRouter only) | none | internal/modelmeta/{modelmeta.go,modelmeta_test.go} (new), internal/openrouter/openrouter.go, internal/provider/provider.go, internal/provider/flags_test.go (new), internal/proxy/{proxy.go,openaiapi.go,models1m.go}, internal/proxy/openrouter.go (deleted), internal/proxy/{selected.go,selected_test.go} (new), internal/pool/pool.go | none |
| 2 by-name sites in ingest, web, CLI, TUI | 1 | internal/ingest/{apikey.go,openrouter.go}, internal/ingest/{selected.go,selected_test.go} (new), internal/webui/{creds.go,openrouter_test.go}, cmd/claude-proxy/main.go, cmd/claude-proxy/selected_test.go (new), internal/tui/{tui.go,update.go} | none |
| 3 Boundless registry entry | 2 | internal/provider/provider.go, internal/provider/{flags_test.go,openrouter_test.go}, internal/provider/boundless_test.go (new) | none |
| 4 internal/boundless | 1, 3 | internal/boundless/{boundless.go,credit.go,boundless_test.go} (new) | none |
| 5 Boundless import and Replace key core | 3, 4 | internal/creds/creds.go, internal/creds/replacekey_test.go (new), internal/ingest/{openrouter.go,selected.go}, internal/ingest/{boundless.go,boundless_test.go,replacekey.go,replacekey_test.go} (new) | none |
| 6 proxy: Boundless routing, capture, 402 | 3, 4, 5 | internal/proxy/selected.go, internal/proxy/boundless_test.go (new), internal/pool/boundless_test.go (new) | none |
| 7 TUI detection fix and boundless flow | 5 | internal/tui/update.go, internal/tui/openrouter_test.go, internal/tui/boundless_test.go (new) | none |
| 8 web API | 5 | internal/webui/{webui.go,creds.go,usage.go,openrouter.go}, internal/webui/{boundless.go,boundless_test.go} (new) | none |
| 9 web UI | 8 | internal/webui/static/js/{providers.js,api.js,mock.js,pages/credentials.js,pages/usage.js} | none |
| 10 CLI | 5 | cmd/claude-proxy/main.go, cmd/claude-proxy/boundless_test.go (new) | none |
| 11 docs | 1-10 | CLAUDE.md, README.md, docs/WEBUI.md | none |

Execution order: 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, strictly sequential in the main checkout (preflight F3). Do not
dispatch two tasks at once: every patch is a diff against the tree left by the task before it.

AC map: AC1 → 1, 3; AC2 → 4 (and 1 for the shared sanitising); AC3 → 2, 5; AC4 → 1, 6; AC5 → 1, 6; AC6 → 8; AC7 → 9;
AC8 → 7, 10; AC9 → 1, 2 (refactor with OpenRouter as the only flagged provider; every OpenRouter test green after each
task); AC10 → every task and Merge step 1; AC11 → Merge step 2 (owner's key); AC12 → 11.

## Tasks

### Task 1: provider flags and internal/modelmeta, OpenRouter as the only flagged provider

Model: opus   Repo: /home/p4u/claude-proxy   Files: internal/modelmeta/modelmeta.go (new), internal/modelmeta/modelmeta_test.go (new), internal/openrouter/openrouter.go, internal/provider/provider.go, internal/provider/flags_test.go (new), internal/proxy/proxy.go, internal/proxy/openaiapi.go, internal/proxy/models1m.go, internal/proxy/openrouter.go (deleted), internal/proxy/selected.go (new), internal/proxy/selected_test.go (new), internal/pool/pool.go

Goal: replace every OpenRouter-by-name check in provider, proxy and pool with `SelectedModels`, `PrepaidCredit` and
`Strip1MSuffix`, set on OpenRouter only, and move `validID`/`cleanText` to `internal/modelmeta`, with every existing
OpenRouter test passing unedited (AC1 flags, AC9; groundwork for AC2, AC4, AC5).

Step 1: write the failing test

Create `internal/modelmeta/modelmeta_test.go`:

````go
package modelmeta

import (
	"strings"
	"testing"
)

// IDs reach routing, the database and terminals: control, space and format
// characters are refused, as are over-long and invalid UTF-8 IDs.
func TestValidID(t *testing.T) {
	for _, id := range []string{"moonshotai/kimi-k3", "Mixed/Case-ID:free", "~google/gemini", strings.Repeat("x", MaxIDBytes)} {
		if !ValidID(id) {
			t.Errorf("ValidID(%q) = false", id)
		}
	}
	for _, id := range []string{"", "a b", "a\tb", "h/\u0007bell", "k\u202ebad/x", "z\u200bw", strings.Repeat("x", MaxIDBytes+1), "bad\xffutf8"} {
		if ValidID(id) {
			t.Errorf("ValidID(%q) = true", id)
		}
	}
}

// Names drop control and format characters, collapse whitespace and are cut
// to a rune limit.
func TestCleanText(t *testing.T) {
	for in, want := range map[string]string{
		"  Vendor:\tB  \n Model ": "Vendor: B Model",
		"\u001b[31mRed\u001b[0m":  "[31mRed[0m",
		"ab\u202ecd":              "abcd",
		"bad\xffbyte":             "badbyte",
		"":                        "",
	} {
		if got := CleanText(in, 200); got != want {
			t.Errorf("CleanText(%q) = %q, want %q", in, got, want)
		}
	}
	if got := CleanText(strings.Repeat("é", 300), 200); got != strings.Repeat("é", 200) {
		t.Errorf("long name kept %d runes", len([]rune(got)))
	}
	if got := CleanText("abc   def", 4); got != "abc" {
		t.Errorf("cut at a space = %q", got)
	}
}
````

Create `internal/provider/flags_test.go`:

````go
package provider

import "testing"

// AC1: the shared prepaid-key rules are flags, set only on the providers that
// are configured with a key and a model selection.
func TestSelectionFlags(t *testing.T) {
	flagged := map[ID]bool{OpenRouter: true}
	for _, p := range All() {
		want := flagged[p.ID]
		if p.SelectedModels != want || p.PrepaidCredit != want || p.Strip1MSuffix != want {
			t.Errorf("%s: SelectedModels %v PrepaidCredit %v Strip1MSuffix %v, want %v",
				p.ID, p.SelectedModels, p.PrepaidCredit, p.Strip1MSuffix, want)
		}
	}
	// WireModel strips [1m] by the flag: Privatemode, alias-only but
	// unflagged, keeps it.
	for in, want := range map[string]string{
		"claude-or-x[1m]":       "x",
		"claude-pm-glm-5.3[1m]": "glm-5.3[1m]",
	} {
		if got := WireModel(in); got != want {
			t.Errorf("WireModel(%q) = %q, want %q", in, got, want)
		}
	}
}
````

Create `internal/proxy/selected_test.go`:

````go
package proxy

import (
	"testing"

	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/provider"
)

// The selection is per provider: a model declared on another provider's
// credential never opens a route, and only active or limited keys count.
func TestSelectedModelScopedToProvider(t *testing.T) {
	list := []*creds.Credential{
		{ID: "g", Provider: provider.GLM, Status: creds.StatusActive, Models: []creds.Model{{ID: "glm/x"}}},
		{ID: "o", Provider: provider.OpenRouter, Status: creds.StatusLimited, Models: []creds.Model{{ID: " Vendor/Y "}}},
		{ID: "d", Provider: provider.OpenRouter, Status: creds.StatusDisabled, Models: []creds.Model{{ID: "off/z"}}},
	}
	for _, tc := range []struct {
		p    provider.ID
		wire string
		want bool
	}{
		{provider.OpenRouter, "vendor/y", true},
		{provider.OpenRouter, "glm/x", false},
		{provider.OpenRouter, "off/z", false},
		{provider.GLM, "vendor/y", false},
	} {
		if got := selectedModel(list, tc.p, tc.wire); got != tc.want {
			t.Errorf("selectedModel(%s, %q) = %v, want %v", tc.p, tc.wire, got, tc.want)
		}
	}
}
````

Run: `go test -race -count=1 ./internal/modelmeta/ ./internal/provider/ ./internal/openrouter/ ./internal/proxy/ ./internal/pool/`
Expected: `internal/modelmeta/modelmeta_test.go:12:7: undefined: ValidID` (build failed), and in internal/provider
`flags_test.go:11:8: p.SelectedModels undefined (type Provider has no field or method SelectedModels)`, and in
internal/proxy `selected_test.go:28:13: undefined: selectedModel`

Step 2: implement

Create `internal/modelmeta/modelmeta.go`:

````go
// Package modelmeta holds the sanitising rules shared by the metadata clients
// of the providers whose catalogue an operator picks from (OpenRouter,
// Boundless): their model IDs and names are untrusted and reach routing, the
// database and terminals.
package modelmeta

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxIDBytes bounds a model ID.
const MaxIDBytes = 256

// ValidID keeps IDs that are safe to store, route and print.
func ValidID(id string) bool {
	if id == "" || len(id) > MaxIDBytes || !utf8.ValidString(id) {
		return false
	}
	for _, r := range id {
		if unicode.IsControl(r) || unicode.IsSpace(r) || unicode.Is(unicode.Cf, r) {
			return false
		}
	}
	return true
}

// CleanText drops control and format characters, collapses whitespace runs to
// one space and truncates to limit runes: names reach terminals, not only the
// browser.
func CleanText(s string, limit int) string {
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
````

Patch `internal/openrouter/openrouter.go`:

````diff
diff --git a/internal/openrouter/openrouter.go b/internal/openrouter/openrouter.go
index 4a2a471..64e1ffc 100644
--- a/internal/openrouter/openrouter.go
+++ b/internal/openrouter/openrouter.go
@@ -19,9 +19,8 @@ import (
 	"sync/atomic"
 	"testing"
 	"time"
-	"unicode"
-	"unicode/utf8"
 
+	"github.com/p4u/claude-proxy/internal/modelmeta"
 	"github.com/p4u/claude-proxy/internal/provider"
 )
 
@@ -29,7 +28,6 @@ const (
 	catalogueCap = 8 << 20
 	keyBodyCap   = 64 << 10
 	catalogueTTL = time.Hour
-	maxIDBytes   = 256
 	maxNameRunes = 200
 )
 
@@ -193,7 +191,7 @@ func parseEntry(raw json.RawMessage) (Model, bool) {
 		return Model{}, false
 	}
 	var id string
-	if json.Unmarshal(e["id"], &id) != nil || !validID(id) || strings.HasSuffix(id, ":batch") {
+	if json.Unmarshal(e["id"], &id) != nil || !modelmeta.ValidID(id) || strings.HasSuffix(id, ":batch") {
 		return Model{}, false
 	}
 	var params []string
@@ -215,7 +213,7 @@ func parseEntry(raw json.RawMessage) (Model, bool) {
 	m := Model{ID: id, ContextLength: intField(e["context_length"])}
 	var name string
 	_ = json.Unmarshal(e["name"], &name)
-	if m.Name = cleanText(name, maxNameRunes); m.Name == "" {
+	if m.Name = modelmeta.CleanText(name, maxNameRunes); m.Name == "" {
 		m.Name = id
 	}
 	var top map[string]json.RawMessage
@@ -230,44 +228,6 @@ func parseEntry(raw json.RawMessage) (Model, bool) {
 	return m, true
 }
 
-// validID keeps IDs that are safe to store, route and print.
-func validID(id string) bool {
-	if id == "" || len(id) > maxIDBytes || !utf8.ValidString(id) {
-		return false
-	}
-	for _, r := range id {
-		if unicode.IsControl(r) || unicode.IsSpace(r) || unicode.Is(unicode.Cf, r) {
-			return false
-		}
-	}
-	return true
-}
-
-// cleanText drops control characters, collapses whitespace runs to one space
-// and truncates to limit runes: names reach terminals, not only the browser.
-func cleanText(s string, limit int) string {
-	var b strings.Builder
-	space := false
-	for _, r := range s {
-		switch {
-		case unicode.IsSpace(r):
-			space = b.Len() > 0
-		case unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == utf8.RuneError:
-		default:
-			if space {
-				b.WriteByte(' ')
-				space = false
-			}
-			b.WriteRune(r)
-		}
-	}
-	out := b.String()
-	if utf8.RuneCountInString(out) > limit {
-		out = strings.TrimRight(string([]rune(out)[:limit]), " ")
-	}
-	return out
-}
-
 func intField(raw json.RawMessage) int {
 	var f float64
 	if json.Unmarshal(raw, &f) != nil || f < 0 || f > math.MaxInt32 {
@@ -356,7 +316,7 @@ func parseKeyInfo(body []byte) (KeyInfo, error) {
 	}
 	var reset, expires string
 	if json.Unmarshal(d["limit_reset"], &reset) == nil {
-		k.LimitReset = cleanText(reset, 32)
+		k.LimitReset = modelmeta.CleanText(reset, 32)
 	}
 	if json.Unmarshal(d["expires_at"], &expires) == nil {
 		if t, err := time.Parse(time.RFC3339, expires); err == nil {
````

Patch `internal/pool/pool.go`:

````diff
diff --git a/internal/pool/pool.go b/internal/pool/pool.go
index ce14337..c26a1d5 100644
--- a/internal/pool/pool.go
+++ b/internal/pool/pool.go
@@ -245,9 +245,9 @@ func (p *Pool) bindOnce(ctx context.Context, convID string, prov provider.ID, sc
 			}
 			// A child binding has no user switch, so it leaves a pin cooling
 			// down after a 429 for an active credential, if there is one. So
-			// does an OpenRouter pin: any key serves any model, and a key out
-			// of credit would otherwise answer 402 on every turn.
-			limitedMove := (family != "" || prov == provider.OpenRouter) && !saturated && limitedNow(c, time.Now())
+			// does a prepaid-key pin: any key serves any selected model, and a
+			// key out of credit would otherwise answer 402 on every turn.
+			limitedMove := (family != "" || provider.Get(prov).PrepaidCredit) && !saturated && limitedNow(c, time.Now())
 			if (saturated || limitedMove) && !accountBound {
 				pick := p.pickActiveLocked
 				if limitedMove {
````

Patch `internal/provider/provider.go`:

````diff
diff --git a/internal/provider/provider.go b/internal/provider/provider.go
index 7a26b7d..f4c9238 100644
--- a/internal/provider/provider.go
+++ b/internal/provider/provider.go
@@ -236,6 +236,21 @@ type Provider struct {
 	// ignored and no other endpoint can be chosen, so the key is only ever
 	// sent to its own vendor.
 	FixedEndpoint bool
+
+	// SelectedModels: the catalogue is the union of the models stored on the
+	// provider's active and limited keys, and only those are served; any other
+	// model gets a local 404. Per-user limits count output tokens alone, so an
+	// open route would let any user spend the key on any model.
+	SelectedModels bool
+
+	// PrepaidCredit: a 402 on a generation request rests the key for ten
+	// minutes, a 402 or 403 never starts a suspension streak, and a pin on a
+	// limited key moves to an active key of the same provider.
+	PrepaidCredit bool
+
+	// Strip1MSuffix: the upstream rejects a trailing "[1m]", so WireModel
+	// removes it.
+	Strip1MSuffix bool
 }
 
 // ErrorsDescribeCredential reports whether an upstream error can be blamed on
@@ -409,9 +424,12 @@ var registry = []Provider{
 		AdvertisePrefix: "claude-or-",
 		// The catalogue is the operator's selection stored on each key, not
 		// the upstream's /v1/models (over 400 entries).
-		HasModelsAPI: false,
-		Augment1M:    true,
-		OpenAIChat:   true,
+		HasModelsAPI:   false,
+		Augment1M:      true,
+		OpenAIChat:     true,
+		SelectedModels: true,
+		PrepaidCredit:  true,
+		Strip1MSuffix:  true,
 	},
 }
 
@@ -623,8 +641,7 @@ func WireModel(model string) string {
 		}
 		if p.AliasOnly && len(m) > len(p.AdvertisePrefix) && strings.HasPrefix(m, p.AdvertisePrefix) {
 			wire := model[len(p.AdvertisePrefix):]
-			// OpenRouter rejects the suffixed name; Privatemode accepts it.
-			if p.ID == OpenRouter && len(wire) > 4 && strings.EqualFold(wire[len(wire)-4:], "[1m]") {
+			if p.Strip1MSuffix && len(wire) > 4 && strings.EqualFold(wire[len(wire)-4:], "[1m]") {
 				wire = wire[:len(wire)-4]
 			}
 			return wire
````

Patch `internal/proxy/models1m.go`:

````diff
diff --git a/internal/proxy/models1m.go b/internal/proxy/models1m.go
index 5d469ad..c541aca 100644
--- a/internal/proxy/models1m.go
+++ b/internal/proxy/models1m.go
@@ -721,8 +721,9 @@ func (h *Handler) serveModels(w http.ResponseWriter, r *http.Request, start time
 	for _, p := range provider.All() {
 		// Custom hosts have no single catalogue: each credential declares its
 		// own, so they are merged from the credential list rather than fetched.
-		// OpenRouter's is the operator's selection, stored the same way.
-		if p.ID == provider.Custom || p.ID == provider.CustomOpenAI || p.ID == provider.OpenRouter {
+		// A SelectedModels provider's is the operator's selection, stored the
+		// same way.
+		if p.ID == provider.Custom || p.ID == provider.CustomOpenAI || p.SelectedModels {
 			entries := customModels(list, p.ID)
 			if len(entries) == 0 {
 				continue
````

Patch `internal/proxy/openaiapi.go`:

````diff
diff --git a/internal/proxy/openaiapi.go b/internal/proxy/openaiapi.go
index 29f2b36..f0837ef 100644
--- a/internal/proxy/openaiapi.go
+++ b/internal/proxy/openaiapi.go
@@ -156,8 +156,8 @@ func (h *Handler) serveOpenAIChat(w http.ResponseWriter, r *http.Request, start
 			"proxy: model "+requested+" is not served by the OpenAI-compatible API; see GET "+OpenAIBasePath+"/models")
 		return
 	}
-	if prov == provider.OpenRouter && !openRouterSelected(list, wire) {
-		h.refuseUnselected(w, r, start, requested, int64(len(body)))
+	if provider.Get(prov).SelectedModels && !selectedModel(list, prov, wire) {
+		h.refuseUnselected(w, r, start, prov, requested, int64(len(body)))
 		return
 	}
 	if h.enforceUserLimit(w, r, start, int64(len(body))) {
````

Delete `internal/proxy/openrouter.go`: `git rm -q -- internal/proxy/openrouter.go`

Patch `internal/proxy/proxy.go`:

````diff
diff --git a/internal/proxy/proxy.go b/internal/proxy/proxy.go
index 713810a..56a88bf 100644
--- a/internal/proxy/proxy.go
+++ b/internal/proxy/proxy.go
@@ -16,7 +16,6 @@ import (
 
 	"github.com/p4u/claude-proxy/internal/codexgateway"
 	"github.com/p4u/claude-proxy/internal/creds"
-	"github.com/p4u/claude-proxy/internal/openrouter"
 	"github.com/p4u/claude-proxy/internal/pool"
 	"github.com/p4u/claude-proxy/internal/provider"
 	"github.com/p4u/claude-proxy/internal/router"
@@ -130,16 +129,17 @@ func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
 		return
 	}
 
-	// OpenRouter serves only the models an operator selected; anything else
-	// is refused here, before metering and before any credential is bound.
-	if needsSticky(r) && providerFor(r, body) == provider.OpenRouter {
+	// A SelectedModels provider serves only the models an operator selected;
+	// anything else is refused here, before metering and before any
+	// credential is bound.
+	if sel := providerFor(r, body); needsSticky(r) && provider.Get(sel).SelectedModels {
 		list, lerr := creds.List(r.Context(), h.db)
 		if lerr != nil {
 			http.Error(w, "proxy: "+lerr.Error(), http.StatusBadGateway)
 			return
 		}
-		if !openRouterSelected(list, stripPickerAlias(provider.WireModel(requestedModel))) {
-			h.refuseUnselected(w, r, start, requestedModel, int64(len(body)))
+		if !selectedModel(list, sel, stripPickerAlias(provider.WireModel(requestedModel))) {
+			h.refuseUnselected(w, r, start, sel, requestedModel, int64(len(body)))
 			return
 		}
 	}
@@ -733,8 +733,8 @@ func (h *Handler) forward(w http.ResponseWriter, r *http.Request, body []byte, r
 		}
 	}
 
-	// creditBooked marks an OpenRouter 402 already booked as out of credit: it
-	// rests the key and heals itself, so it must not start a suspension streak.
+	// creditBooked marks a prepaid key's 402 already booked as out of credit:
+	// it rests the key and heals itself, so it must not start a suspension streak.
 	creditBooked := false
 	if resp.StatusCode == http.StatusTooManyRequests {
 		retryAt, retrySource := parseRetryAfter(resp.Header.Get("Retry-After"))
@@ -764,15 +764,16 @@ func (h *Handler) forward(w http.ResponseWriter, r *http.Request, body []byte, r
 				"rl_requests_reset", resp.Header.Get("Anthropic-Ratelimit-Requests-Reset"),
 			)
 		}()
-	} else if resp.StatusCode == http.StatusPaymentRequired && up.ID == provider.OpenRouter && r.Method == http.MethodPost &&
+	} else if resp.StatusCode == http.StatusPaymentRequired && up.PrepaidCredit && r.Method == http.MethodPost &&
 		(r.URL.Path == "/v1/messages" || r.URL.Path == OpenAIBasePath+"/chat/completions") {
-		// Out of credit. OpenRouter also sends 402 for one request costing
-		// more than what is left; the key is nearly empty either way.
-		retryAt := time.Now().Add(openRouterCreditCooldown)
+		// Out of credit or allowance. OpenRouter also sends 402 for one
+		// request costing more than what is left; the key is nearly empty
+		// either way.
+		retryAt := time.Now().Add(prepaidCreditCooldown)
 		_ = creds.MarkLimited(r.Context(), h.db, cred.ID, retryAt)
-		openrouter.Forget(cred.ID)
+		forgetCredit(up.ID, cred.ID)
 		creditBooked = true
-		h.log.Warn("upstream 402; marked credential limited",
+		h.log.Warn("upstream 402; marked credential limited", "provider", string(up.ID),
 			"cred", cred.ID, "label", cred.Label, "retry_after", retryAt.Format(time.RFC3339))
 	} else if resp.StatusCode == http.StatusOK {
 		_ = creds.MarkSuccess(r.Context(), h.db, cred.ID, generation, started)
@@ -823,9 +824,11 @@ func (h *Handler) forward(w http.ResponseWriter, r *http.Request, body []byte, r
 			result.errorType = failure.errorType
 			// A 429 was already booked as a limit above.
 			if resp.StatusCode != http.StatusTooManyRequests {
-				// An OpenRouter 403 describes the prompt (moderation) or the
-				// key's own spending limit, never an account an operator must clear.
-				streak := generation && !creditBooked && (up.ID != provider.OpenRouter || resp.StatusCode != http.StatusForbidden)
+				// A prepaid key's 402 or 403 describes its credit, its plan or
+				// the prompt (moderation), never an account an operator must clear.
+				prepaidRefusal := up.PrepaidCredit &&
+					(resp.StatusCode == http.StatusPaymentRequired || resp.StatusCode == http.StatusForbidden)
+				streak := generation && !creditBooked && !prepaidRefusal
 				h.noteUpstreamError(r.Context(), cred, up, streak, resp.StatusCode, failure)
 			}
 		}
````

Create `internal/proxy/selected.go`:

````go
package proxy

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/openrouter"
	"github.com/p4u/claude-proxy/internal/provider"
)

// prepaidCreditCooldown is how long a prepaid key that answered 402 stays
// limited. The janitor then reactivates it, so about one new conversation per
// cooldown probes whether it was topped up.
const prepaidCreditCooldown = 10 * time.Minute

// selectedModel reports whether wire is, case-insensitively, one of the models
// selected on an active or limited key of provider p (a SelectedModels
// provider). Only those are served: per-user limits count output tokens
// alone, so an open route would let any user spend the key on any model.
func selectedModel(list []*creds.Credential, p provider.ID, wire string) bool {
	wire = strings.TrimSpace(wire)
	for _, c := range list {
		if credProvider(c) != p || (c.Status != creds.StatusActive && c.Status != creds.StatusLimited) {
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

// forgetCredit drops a prepaid key's cached credit reading, so the card shows
// the balance after a 402 instead of the one before it.
func forgetCredit(p provider.ID, credID string) {
	switch p {
	case provider.OpenRouter:
		openrouter.Forget(credID)
	}
}

// refuseUnselected answers a request for a model no key of provider p
// selected, locally: nothing is bound or sent upstream, and the attempt is
// logged like a user-quota block, with no credential and no tokens.
func (h *Handler) refuseUnselected(w http.ResponseWriter, r *http.Request, start time.Time, p provider.ID, requested string, txBytes int64) {
	// The model is a free client string on a path that costs nothing, so it
	// is bounded before it is logged, stored or echoed.
	if len(requested) > 256 {
		requested = strings.ToValidUTF8(requested[:256], "")
	}
	msg := "proxy: model " + requested + " is not selected on any " + provider.Get(p).Name + " key"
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
	h.log.Warn("model not selected; refused", "provider", string(p), "model", requested, "path", r.URL.Path)
	h.logRequest(r.Context(), r.URL.Path, "", "", http.StatusNotFound, txBytes, 0, time.Since(start), tokenUsage{Model: requested})
}
````

Run: `go build ./... && go vet ./... && go test -race -count=1 ./internal/modelmeta/ ./internal/provider/ ./internal/openrouter/ ./internal/proxy/ ./internal/pool/`
Expected: `ok  	github.com/p4u/claude-proxy/internal/modelmeta`, `ok  	…/internal/provider`, `ok  	…/internal/openrouter`,
`ok  	…/internal/proxy`, `ok  	…/internal/pool` (5 ok, every pre-existing OpenRouter test included, none edited)

Step 3: commit
`git add -- internal/modelmeta/modelmeta.go internal/modelmeta/modelmeta_test.go internal/provider/flags_test.go internal/proxy/selected.go internal/proxy/selected_test.go && git commit -m "refactor(provider): selection, prepaid-credit and [1m] rules become provider flags" -- internal/modelmeta/modelmeta.go internal/modelmeta/modelmeta_test.go internal/openrouter/openrouter.go internal/provider/provider.go internal/provider/flags_test.go internal/proxy/proxy.go internal/proxy/openaiapi.go internal/proxy/models1m.go internal/proxy/openrouter.go internal/proxy/selected.go internal/proxy/selected_test.go internal/pool/pool.go`

Interfaces this task provides to later tasks:
- `modelmeta.MaxIDBytes = 256`; `func modelmeta.ValidID(id string) bool`; `func modelmeta.CleanText(s string, limit int) string`
- `provider.Provider` fields `SelectedModels bool`, `PrepaidCredit bool`, `Strip1MSuffix bool` (OpenRouter: all true)
- `func selectedModel(list []*creds.Credential, p provider.ID, wire string) bool` (package proxy)
- `func forgetCredit(p provider.ID, credID string)` (package proxy; a switch, OpenRouter case only)
- `func (h *Handler) refuseUnselected(w http.ResponseWriter, r *http.Request, start time.Time, p provider.ID, requested string, txBytes int64)`
- `const prepaidCreditCooldown = 10 * time.Minute` (package proxy)

### Task 2: by-name sites in ingest, web UI, CLI and TUI follow the flags

Model: sonnet   Repo: /home/p4u/claude-proxy   Files: internal/ingest/apikey.go, internal/ingest/openrouter.go, internal/ingest/selected.go (new), internal/ingest/selected_test.go (new), internal/webui/creds.go, internal/webui/openrouter_test.go, cmd/claude-proxy/main.go, cmd/claude-proxy/selected_test.go (new), internal/tui/tui.go, internal/tui/update.go

Goal: per the spec's site table, `ImportKey` refuses by `SelectedModels`, endpoint refusals use `FixedEndpoint`,
"models only for…" uses `SelectedModels`, the duplicate message names the provider being added, and importer/resolver
dispatch is one switch (`ingest.ImportSelectedKey`, `ingest.ResolveSelectedModels`) with an OpenRouter case only;
AC9's webui string changes in this commit (AC3 groundwork, AC9).

Step 1: write the failing test

Create `cmd/claude-proxy/selected_test.go`:

````go
package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

// --model belongs to the providers whose keys carry a model selection.
func TestAddKeyModelFlagNamesSelectionProviders(t *testing.T) {
	path, _ := cliDB(t)
	var stdout, stderr bytes.Buffer
	code := addKey(context.Background(), []string{"--provider", "glm", "--model", "glm-4.7", "--db", path},
		strings.NewReader("glm-key"), &stdout, &stderr)
	if code != 2 || strings.TrimSpace(stderr.String()) != "add-key: --model is only for --provider openrouter or boundless" {
		t.Fatalf("exit %d, stderr %q", code, stderr.String())
	}
}
````

Create `internal/ingest/selected_test.go`:

````go
package ingest

import (
	"context"
	"reflect"
	"testing"

	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/provider"
)

// The selection flows dispatch on the provider, and refuse the providers
// whose keys carry no model selection.
func TestSelectedKeyDispatch(t *testing.T) {
	ctx := context.Background()
	db := keyTestDB(t)
	newORFake(t)
	c, _, err := ImportSelectedKey(ctx, db, provider.OpenRouter, "or", "sk-or-v1-test", []string{"moonshotai/kimi-k2"}, 0)
	if err != nil || c.Provider != provider.OpenRouter || len(c.Models) != 1 {
		t.Fatalf("OpenRouter import: %+v, %v", c, err)
	}
	got, err := ResolveSelectedModels(ctx, c, []string{"anthropic/claude-opus-4.5"})
	want := []creds.Model{{ID: "anthropic/claude-opus-4.5", DisplayName: "Anthropic: Claude Opus 4.5", ContextWindow: 1000000, MaxOutput: 64000}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("OpenRouter resolve: %+v, %v", got, err)
	}
	if _, _, err := ImportSelectedKey(ctx, db, provider.GLM, "", "glm-key", []string{"glm-4.7"}, 0); err == nil ||
		err.Error() != "Z.AI GLM keys are not added with a model selection" {
		t.Fatalf("GLM import: %v", err)
	}
	glm := &creds.Credential{Provider: provider.GLM}
	if _, err := ResolveSelectedModels(ctx, glm, []string{"glm-4.7"}); err == nil || err.Error() != "Z.AI GLM has no model selection" {
		t.Fatalf("GLM resolve: %v", err)
	}
}

// The duplicate message names the provider the key is being added as.
func TestDuplicateKeyNamesProvider(t *testing.T) {
	ctx := context.Background()
	db := keyTestDB(t)
	custom, err := creds.InsertCustomKey(ctx, db, "host", "dup-key", "https://host.example", []creds.Model{{ID: "m"}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	err = checkDuplicateKey(ctx, db, "dup-key", provider.Privatemode)
	want := "that API key is already stored as custom host host (" + custom.ID + "); delete it first to add the key as Privatemode"
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v", err)
	}
	if err := checkDuplicateKey(ctx, db, "fresh-key", provider.Privatemode); err != nil {
		t.Fatalf("fresh key: %v", err)
	}
	if _, err := ImportKey(ctx, db, provider.OpenRouter, "", "", "k2", "", 0); err == nil ||
		err.Error() != "OpenRouter keys are added with their model selection — use the OpenRouter flow" {
		t.Fatalf("ImportKey: %v", err)
	}
}
````

Patch `internal/webui/openrouter_test.go`:

````diff
diff --git a/internal/webui/openrouter_test.go b/internal/webui/openrouter_test.go
index fba069c..b430e30 100644
--- a/internal/webui/openrouter_test.go
+++ b/internal/webui/openrouter_test.go
@@ -140,7 +140,7 @@ func TestAddOpenRouterKeyCredential(t *testing.T) {
 	hits := f.keyHits.Load()
 	for payload, want := range map[string]string{
 		`{"provider":"openrouter","api_key":"sk-or-v1-other","endpoint":"https://evil.example","models":["x/small"]}`: "OpenRouter has a fixed endpoint",
-		`{"provider":"glm","api_key":"k","models":["glm-4.7"]}`:                                                       "models are only accepted for OpenRouter keys",
+		`{"provider":"glm","api_key":"k","models":["glm-4.7"]}`:                                                       "models are only accepted for OpenRouter and Boundless keys",
 		`{"provider":"openrouter","api_key":"sk-or-v1-other"}`:                                                        "select at least one OpenRouter model",
 	} {
 		if rec := post("/keys", payload); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), want) {
````

Run: `go test -race -count=1 ./internal/ingest/ ./cmd/claude-proxy/ ./internal/webui/ ./internal/tui/`
Expected: `internal/ingest/selected_test.go:18:15: undefined: ImportSelectedKey` (build failed);
`selected_test.go:17: exit 2, stderr "add-key: --model is only for --provider openrouter\n"` (cmd);
`openrouter_test.go:147: {"provider":"glm","api_key":"k","models":["glm-4.7"]} = 400 {"error":"models are only accepted for OpenRouter keys"}` (webui)

Step 2: implement

Patch `cmd/claude-proxy/main.go`:

````diff
diff --git a/cmd/claude-proxy/main.go b/cmd/claude-proxy/main.go
index aaa3042..1c091aa 100644
--- a/cmd/claude-proxy/main.go
+++ b/cmd/claude-proxy/main.go
@@ -544,12 +544,12 @@ func addKey(ctx context.Context, args []string, stdin io.Reader, stdout, stderr
 		return 2
 	}
 	p := provider.ID(*prov)
-	if p == provider.OpenRouter && strings.TrimSpace(*endpoint) != "" {
+	if provider.Get(p).FixedEndpoint && strings.TrimSpace(*endpoint) != "" {
 		fmt.Fprintf(stderr, "add-key: %s has a fixed endpoint\n", provider.Get(p).Name)
 		return 2
 	}
-	if p != provider.OpenRouter && len(models) > 0 {
-		fmt.Fprintln(stderr, "add-key: --model is only for --provider openrouter")
+	if !provider.Get(p).SelectedModels && len(models) > 0 {
+		fmt.Fprintln(stderr, "add-key: --model is only for --provider openrouter or boundless")
 		return 2
 	}
 
@@ -574,8 +574,8 @@ func addKey(ctx context.Context, args []string, stdin io.Reader, stdout, stderr
 	defer db.Close()
 
 	fmt.Fprintf(stderr, "verifying key with %s...\n", provider.Get(p).Name)
-	if p == provider.OpenRouter {
-		c, warning, err := ingest.ImportOpenRouterKey(ctx, db, *label, apiKey, models, *weight)
+	if provider.Get(p).SelectedModels {
+		c, warning, err := ingest.ImportSelectedKey(ctx, db, p, *label, apiKey, models, *weight)
 		if err != nil {
 			fmt.Fprintf(stderr, "add-key: %v\n", err)
 			return 1
````

Patch `internal/ingest/apikey.go`:

````diff
diff --git a/internal/ingest/apikey.go b/internal/ingest/apikey.go
index ab61746..e2f81a1 100644
--- a/internal/ingest/apikey.go
+++ b/internal/ingest/apikey.go
@@ -101,8 +101,8 @@ func ImportKey(ctx context.Context, db *store.DB, p provider.ID, label, plan, ap
 	if p == provider.Codex || p == provider.Gemini {
 		return nil, fmt.Errorf("%s subscriptions are managed through OAuth", provider.Get(p).Name)
 	}
-	if p == provider.OpenRouter {
-		return nil, fmt.Errorf("%s keys are added with their model selection — use the OpenRouter flow", provider.Get(p).Name)
+	if pr := provider.Get(p); pr.SelectedModels {
+		return nil, fmt.Errorf("%s keys are added with their model selection — use the %s flow", pr.Name, pr.Name)
 	}
 
 	dup, err := creds.HasAccessToken(ctx, db, apiKey)
````

Patch `internal/ingest/openrouter.go`:

````diff
diff --git a/internal/ingest/openrouter.go b/internal/ingest/openrouter.go
index 3df1a03..2dcf5a9 100644
--- a/internal/ingest/openrouter.go
+++ b/internal/ingest/openrouter.go
@@ -26,7 +26,7 @@ func ImportOpenRouterKey(ctx context.Context, db *store.DB, label, apiKey string
 	if !hasNonBlank(modelIDs) {
 		return nil, "", errNoOpenRouterModels
 	}
-	if err := checkDuplicateKey(ctx, db, apiKey); err != nil {
+	if err := checkDuplicateKey(ctx, db, apiKey, provider.OpenRouter); err != nil {
 		return nil, "", err
 	}
 	info, err := openrouter.CheckKey(ctx, apiKey)
@@ -114,8 +114,8 @@ func CheckCustomModelAliases(p provider.ID, models []creds.Model) error {
 }
 
 // checkDuplicateKey is provider-blind, but names a custom-host copy of the key
-// so an operator moving it to OpenRouter knows what to delete.
-func checkDuplicateKey(ctx context.Context, db *store.DB, apiKey string) error {
+// so an operator moving it to provider p knows what to delete.
+func checkDuplicateKey(ctx context.Context, db *store.DB, apiKey string, p provider.ID) error {
 	list, err := creds.List(ctx, db)
 	if err != nil {
 		return fmt.Errorf("duplicate check: %w", err)
@@ -125,7 +125,8 @@ func checkDuplicateKey(ctx context.Context, db *store.DB, apiKey string) error {
 			continue
 		}
 		if c.Provider == provider.Custom || c.Provider == provider.CustomOpenAI {
-			return fmt.Errorf("that API key is already stored as custom host %s (%s); delete it first to add the key as OpenRouter", c.Label, c.ID)
+			return fmt.Errorf("that API key is already stored as custom host %s (%s); delete it first to add the key as %s",
+				c.Label, c.ID, provider.Get(p).Name)
 		}
 		return errors.New("that API key is already in the pool")
 	}
````

Create `internal/ingest/selected.go`:

````go
package ingest

import (
	"context"
	"fmt"

	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/provider"
	"github.com/p4u/claude-proxy/internal/store"
)

// ImportSelectedKey adds a key of a SelectedModels provider with its model
// selection, through that provider's own importer. warning is set for a key
// stored with nothing left to spend.
func ImportSelectedKey(ctx context.Context, db *store.DB, p provider.ID, label, apiKey string, modelIDs []string, weight int) (*creds.Credential, string, error) {
	switch p {
	case provider.OpenRouter:
		return ImportOpenRouterKey(ctx, db, label, apiKey, modelIDs, weight)
	}
	return nil, "", fmt.Errorf("%s keys are not added with a model selection", provider.Get(p).Name)
}

// ResolveSelectedModels maps the IDs an operator ticked for credential c onto
// its provider's catalogue; c's stored models supply the metadata of IDs the
// catalogue no longer offers.
func ResolveSelectedModels(ctx context.Context, c *creds.Credential, ids []string) ([]creds.Model, error) {
	switch c.Provider {
	case provider.OpenRouter:
		return ResolveOpenRouterModels(ctx, ids, c.Models)
	}
	return nil, fmt.Errorf("%s has no model selection", provider.Get(c.Provider).Name)
}
````

Patch `internal/tui/tui.go`:

````diff
diff --git a/internal/tui/tui.go b/internal/tui/tui.go
index 59c94bd..cd8b162 100644
--- a/internal/tui/tui.go
+++ b/internal/tui/tui.go
@@ -54,7 +54,7 @@ const (
 	inputAPIKeyEndpoint
 	inputAPIKeyLabel
 	inputEditEndpoint
-	// OpenRouter asks for model IDs instead of an endpoint.
+	// A SelectedModels provider asks for model IDs instead of an endpoint.
 	inputAPIKeyModels
 )
 
@@ -88,7 +88,7 @@ type model struct {
 	pendingJSON  string
 	// pendingProvider carries the inferred provider across the API-key steps.
 	pendingProvider provider.ID
-	// pendingModels carries an OpenRouter key's model IDs to the label step.
+	// pendingModels carries a selection key's model IDs to the label step.
 	pendingModels []string
 
 	confirm     bool
````

Patch `internal/tui/update.go`:

````diff
diff --git a/internal/tui/update.go b/internal/tui/update.go
index c42a06d..deb0b55 100644
--- a/internal/tui/update.go
+++ b/internal/tui/update.go
@@ -366,9 +366,9 @@ func (m *model) submitInput() (tea.Model, tea.Cmd) {
 			}
 		}
 		m.pendingProvider = p
-		if p == provider.OpenRouter {
+		if pr := provider.Get(p); pr.SelectedModels {
 			// The endpoint is fixed; the models are what the operator picks.
-			m.startInput(inputAPIKeyModels, "OpenRouter model IDs, comma-separated (see creds openrouter-models): ", "")
+			m.startInput(inputAPIKeyModels, pr.Name+" model IDs, comma-separated (see creds "+string(p)+"-models): ", "")
 			m.input.CharLimit = 4096
 			return m, nil
 		}
@@ -399,8 +399,8 @@ func (m *model) submitInput() (tea.Model, tea.Cmd) {
 		m.resetInput()
 		m.busy = true
 		m.status = "verifying API key…"
-		if p == provider.OpenRouter {
-			return m, m.addOpenRouterKey(key, label, models)
+		if provider.Get(p).SelectedModels {
+			return m, m.addSelectedKey(p, key, label, models)
 		}
 		return m, m.addKeyCred(p, key, label, endpoint)
 	case inputEditEndpoint:
@@ -513,12 +513,12 @@ func (m *model) addKeyCred(p provider.ID, apiKey, label, endpoint string) tea.Cm
 	}
 }
 
-// addOpenRouterKey verifies an OpenRouter key at /key and stores it with
-// its models, resolved against OpenRouter's catalogue.
-func (m *model) addOpenRouterKey(apiKey, label string, models []string) tea.Cmd {
+// addSelectedKey verifies a key of a SelectedModels provider for free and
+// stores it with its models, resolved against the provider's catalogue.
+func (m *model) addSelectedKey(p provider.ID, apiKey, label string, models []string) tea.Cmd {
 	db := m.db
 	return func() tea.Msg {
-		c, warning, err := ingest.ImportOpenRouterKey(context.Background(), db, label, apiKey, models, 0)
+		c, warning, err := ingest.ImportSelectedKey(context.Background(), db, p, label, apiKey, models, 0)
 		if err != nil {
 			return actionDoneMsg{err: fmt.Errorf("add key: %w", err)}
 		}
````

Patch `internal/webui/creds.go`:

````diff
diff --git a/internal/webui/creds.go b/internal/webui/creds.go
index ecbf283..fe298da 100644
--- a/internal/webui/creds.go
+++ b/internal/webui/creds.go
@@ -235,17 +235,17 @@ func (s *Server) setCustomModels(w http.ResponseWriter, r *http.Request, id stri
 		return
 	}
 	var models []creds.Model
-	switch c.Provider {
-	case provider.Custom, provider.CustomOpenAI:
+	switch {
+	case c.Provider == provider.Custom || c.Provider == provider.CustomOpenAI:
 		models, err = validateCustomModels(c.Provider, body.Models)
-	case provider.OpenRouter:
-		// Only the IDs count: names and windows come from OpenRouter's
+	case provider.Get(c.Provider).SelectedModels:
+		// Only the IDs count: names and windows come from the provider's
 		// catalogue, so the browser cannot misstate a context window.
 		ids := make([]string, 0, len(body.Models))
 		for _, m := range body.Models {
 			ids = append(ids, m.ID)
 		}
-		models, err = ingest.ResolveOpenRouterModels(ctx, ids, c.Models)
+		models, err = ingest.ResolveSelectedModels(ctx, c, ids)
 	default:
 		writeErr(w, http.StatusBadRequest, "provider "+string(c.Provider)+" has no editable model list")
 		return
@@ -421,12 +421,17 @@ func (s *Server) addKeyCred(w http.ResponseWriter, r *http.Request) {
 		writeErr(w, http.StatusBadRequest, err.Error())
 		return
 	}
-	if provider.ID(body.Provider) == provider.OpenRouter {
-		s.addOpenRouterKey(w, r, body.Label, body.APIKey, body.Endpoint, body.Models, body.Weight)
+	p := provider.ID(body.Provider)
+	if pr := provider.Get(p); pr.FixedEndpoint && strings.TrimSpace(body.Endpoint) != "" {
+		writeErr(w, http.StatusBadRequest, pr.Name+" has a fixed endpoint")
+		return
+	}
+	if provider.Get(p).SelectedModels {
+		s.addSelectedKey(w, r, p, body.Label, body.APIKey, body.Models, body.Weight)
 		return
 	}
 	if len(body.Models) > 0 {
-		writeErr(w, http.StatusBadRequest, "models are only accepted for OpenRouter keys")
+		writeErr(w, http.StatusBadRequest, "models are only accepted for OpenRouter and Boundless keys")
 		return
 	}
 	c, err := ingest.ImportKey(r.Context(), s.db,
@@ -441,14 +446,10 @@ func (s *Server) addKeyCred(w http.ResponseWriter, r *http.Request) {
 	})
 }
 
-// addOpenRouterKey adds an OpenRouter key with its model selection. The
-// endpoint is fixed, so a non-empty one is refused rather than ignored.
-func (s *Server) addOpenRouterKey(w http.ResponseWriter, r *http.Request, label, apiKey, endpoint string, models []string, weight int) {
-	if strings.TrimSpace(endpoint) != "" {
-		writeErr(w, http.StatusBadRequest, provider.Get(provider.OpenRouter).Name+" has a fixed endpoint")
-		return
-	}
-	c, warning, err := ingest.ImportOpenRouterKey(r.Context(), s.db, label, apiKey, models, weight)
+// addSelectedKey adds a key of a SelectedModels provider with its model
+// selection.
+func (s *Server) addSelectedKey(w http.ResponseWriter, r *http.Request, p provider.ID, label, apiKey string, models []string, weight int) {
+	c, warning, err := ingest.ImportSelectedKey(r.Context(), s.db, p, label, apiKey, models, weight)
 	if err != nil {
 		writeErr(w, http.StatusBadRequest, err.Error())
 		return
````

Run: `go build ./... && go vet ./... && go test -race -count=1 ./internal/ingest/ ./cmd/claude-proxy/ ./internal/webui/ ./internal/tui/`
Expected: `ok  	…/internal/ingest`, `ok  	…/cmd/claude-proxy`, `ok  	…/internal/webui`, `ok  	…/internal/tui`

Step 3: commit
`git add -- internal/ingest/selected.go internal/ingest/selected_test.go cmd/claude-proxy/selected_test.go && git commit -m "refactor(ingest): selection-key flows dispatch on provider flags" -- internal/ingest/apikey.go internal/ingest/openrouter.go internal/ingest/selected.go internal/ingest/selected_test.go internal/webui/creds.go internal/webui/openrouter_test.go cmd/claude-proxy/main.go cmd/claude-proxy/selected_test.go internal/tui/tui.go internal/tui/update.go`

Interfaces this task provides to later tasks:
- `func ingest.ImportSelectedKey(ctx context.Context, db *store.DB, p provider.ID, label, apiKey string, modelIDs []string, weight int) (*creds.Credential, string, error)`
- `func ingest.ResolveSelectedModels(ctx context.Context, c *creds.Credential, ids []string) ([]creds.Model, error)`
- `func checkDuplicateKey(ctx context.Context, db *store.DB, apiKey string, p provider.ID) error` (package ingest)
- `func (s *Server) addSelectedKey(w http.ResponseWriter, r *http.Request, p provider.ID, label, apiKey string, models []string, weight int)` (webui; replaces `addOpenRouterKey`)
- `func (m *model) addSelectedKey(p provider.ID, apiKey, label string, models []string) tea.Cmd` (tui; replaces `addOpenRouterKey`)

### Task 3: provider.Boundless registry entry

Model: sonnet   Repo: /home/p4u/claude-proxy   Files: internal/provider/provider.go, internal/provider/flags_test.go, internal/provider/openrouter_test.go, internal/provider/boundless_test.go (new)

Goal: register `boundless` with a fixed endpoint, alias-only `claude-boundless-` routing, `NoPromptCapture` and the three
flags (AC1). The `openrouter_test.go` edit is the conflict noted in the header.

Step 1: write the failing test

Create `internal/provider/boundless_test.go`:

````go
package provider

import "testing"

// AC1: Boundless is reached only through its alias, a trailing [1m] never
// reaches it, and its key only ever goes to the inference API.
func TestBoundlessProvider(t *testing.T) {
	for _, m := range []string{"claude-boundless-z-ai/glm-5.3-flash", "claude-boundless-x[1m]", "Claude-Boundless-Kimi"} {
		if got := ForModel(m); got != Boundless {
			t.Errorf("ForModel(%q) = %q, want boundless", m, got)
		}
	}
	for _, m := range []string{"claude-boundless-", "boundless-x", "claude-boundless"} {
		if ForModel(m) == Boundless {
			t.Errorf("ForModel(%q) routed to boundless", m)
		}
	}
	for in, want := range map[string]string{
		"claude-boundless-moonshotai/kimi-k3.1-pro":     "moonshotai/kimi-k3.1-pro",
		"claude-boundless-moonshotai/kimi-k3.1-pro[1m]": "moonshotai/kimi-k3.1-pro",
		"claude-boundless-x[1M]":                        "x",
	} {
		if got := WireModel(in); got != want {
			t.Errorf("WireModel(%q) = %q, want %q", in, got, want)
		}
	}
	if got := AdvertisedID("z-ai/glm-5.3-flash", Boundless); got != "claude-boundless-z-ai/glm-5.3-flash" {
		t.Errorf("AdvertisedID = %q", got)
	}
	if p, ok := AliasOwner("claude-boundless-x"); !ok || p.ID != Boundless {
		t.Errorf("AliasOwner = %v, %v", p.ID, ok)
	}

	if BoundlessBaseURL != "https://api.inference.boundless.network" {
		t.Fatalf("BoundlessBaseURL = %q", BoundlessBaseURL)
	}
	if got := ResolveBaseURL(Boundless, "https://evil.example"); got != BoundlessBaseURL {
		t.Errorf("ResolveBaseURL ignored nothing: %q", got)
	}
	if _, err := ResolveEndpoint(Boundless, "https://evil.example"); err == nil || err.Error() != "Boundless has a fixed endpoint" {
		t.Errorf("ResolveEndpoint err = %v", err)
	}
	p := Get(Boundless)
	if !Valid(Boundless) || p.Name != "Boundless" || p.BaseURL != BoundlessBaseURL || !p.FixedEndpoint || !p.AliasOnly ||
		p.AdvertisePrefix != "claude-boundless-" || p.HasModelsAPI || !p.Augment1M || !p.OpenAIChat || !p.NoPromptCapture ||
		!p.SelectedModels || !p.PrepaidCredit || !p.Strip1MSuffix || p.Refreshable || p.PollsUsage || len(p.Endpoints) != 0 {
		t.Errorf("Boundless capabilities: %+v", p)
	}
}
````

Patch `internal/provider/flags_test.go`:

````diff
diff --git a/internal/provider/flags_test.go b/internal/provider/flags_test.go
index eff589b..7867744 100644
--- a/internal/provider/flags_test.go
+++ b/internal/provider/flags_test.go
@@ -5,7 +5,7 @@ import "testing"
 // AC1: the shared prepaid-key rules are flags, set only on the providers that
 // are configured with a key and a model selection.
 func TestSelectionFlags(t *testing.T) {
-	flagged := map[ID]bool{OpenRouter: true}
+	flagged := map[ID]bool{OpenRouter: true, Boundless: true}
 	for _, p := range All() {
 		want := flagged[p.ID]
 		if p.SelectedModels != want || p.PrepaidCredit != want || p.Strip1MSuffix != want {
````

Patch `internal/provider/openrouter_test.go`:

````diff
diff --git a/internal/provider/openrouter_test.go b/internal/provider/openrouter_test.go
index 2a55db6..7b592a5 100644
--- a/internal/provider/openrouter_test.go
+++ b/internal/provider/openrouter_test.go
@@ -58,7 +58,7 @@ func TestOpenRouterFixedEndpoint(t *testing.T) {
 		t.Errorf("ResolveEndpoint(\"\") = %q, %v", got, err)
 	}
 	for _, p := range All() {
-		if p.FixedEndpoint != (p.ID == OpenRouter) {
+		if p.FixedEndpoint != (p.ID == OpenRouter || p.ID == Boundless) {
 			t.Errorf("%s: FixedEndpoint = %v", p.ID, p.FixedEndpoint)
 		}
 	}
````

Run: `go test -race -count=1 ./internal/provider/`
Expected: `internal/provider/boundless_test.go:9:33: undefined: Boundless` (build failed)

Step 2: implement

Patch `internal/provider/provider.go`:

````diff
diff --git a/internal/provider/provider.go b/internal/provider/provider.go
index f4c9238..d89f1f9 100644
--- a/internal/provider/provider.go
+++ b/internal/provider/provider.go
@@ -54,6 +54,9 @@ const (
 	// OpenRouter is openrouter.ai: one API key serves any model of its
 	// catalogue, billed per token against the key's credit.
 	OpenRouter ID = "openrouter"
+	// Boundless is the Boundless inference API (boundless.network): a key
+	// serves its team's plan, billed against the plan allowance and credit.
+	Boundless ID = "boundless"
 )
 
 // ContextWindow assigns an input window to models whose ID starts with Prefix.
@@ -267,6 +270,10 @@ const PrivatemodeSidecarURL = "http://privatemode-proxy:8080"
 // or /v1/chat/completions; a base ending in /api/v1 would double the version.
 const OpenRouterBaseURL = "https://openrouter.ai/api"
 
+// BoundlessBaseURL is Boundless's inference API root. forward() appends
+// /v1/messages or /v1/chat/completions.
+const BoundlessBaseURL = "https://api.inference.boundless.network"
+
 var registry = []Provider{
 	{
 		ID:            Anthropic,
@@ -431,6 +438,25 @@ var registry = []Provider{
 		PrepaidCredit:  true,
 		Strip1MSuffix:  true,
 	},
+	{
+		ID:            Boundless,
+		Name:          "Boundless",
+		BaseURL:       BoundlessBaseURL,
+		FixedEndpoint: true,
+		// Any Boundless ID after the alias; its native IDs (z-ai/glm-…)
+		// would collide with other routes.
+		AliasOnly:       true,
+		AdvertisePrefix: "claude-boundless-",
+		// The catalogue is the operator's selection of zero-retention
+		// models, stored on each key.
+		HasModelsAPI:    false,
+		Augment1M:       true,
+		OpenAIChat:      true,
+		NoPromptCapture: true,
+		SelectedModels:  true,
+		PrepaidCredit:   true,
+		Strip1MSuffix:   true,
+	},
 }
 
 // GatewayAuthFailure reports whether a 401 body from an attesting gateway
````

Run: `go build ./... && go vet ./... && go test -race -count=1 ./...`
Expected: `ok  	…/internal/provider` and every other package `ok` (19 ok plus `?` for internal/admin and
internal/prettylog): registering the provider changes nothing else yet.

Step 3: commit
`git add -- internal/provider/boundless_test.go && git commit -m "feat(provider): boundless registry entry" -- internal/provider/provider.go internal/provider/flags_test.go internal/provider/openrouter_test.go internal/provider/boundless_test.go`

Interfaces this task provides to later tasks:
- `const provider.Boundless provider.ID = "boundless"`; `const provider.BoundlessBaseURL = "https://api.inference.boundless.network"`
- Registry entry: Name "Boundless", `FixedEndpoint`, `AliasOnly`, `AdvertisePrefix "claude-boundless-"`, `HasModelsAPI` false,
  `Augment1M`, `OpenAIChat`, `NoPromptCapture`, `SelectedModels`, `PrepaidCredit`, `Strip1MSuffix`

### Task 4: internal/boundless metadata package

Model: opus   Repo: /home/p4u/claude-proxy   Files: internal/boundless/boundless.go (new), internal/boundless/credit.go (new), internal/boundless/boundless_test.go (new)

Goal: the per-key zero-retention catalogue (`GET /v1/model/info`), the free key check and the cached credits
(`GET /v1/credits`), all through `SetBaseURLForTest` in tests (AC2).

Step 1: write the failing test

Create `internal/boundless/boundless_test.go`:

````go
package boundless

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

// fake serves a test Boundless: h answers every request, and the package
// points at it (caches cleared) until the test ends.
func fake(t *testing.T, h http.HandlerFunc) {
	t.Helper()
	srv := httptest.NewServer(h)
	restore := SetBaseURLForTest(srv.URL)
	t.Cleanup(func() { restore(); srv.Close() })
}

// clock replaces the package clock with a settable one for the test.
func clock(t *testing.T) *atomic.Int64 {
	t.Helper()
	var at atomic.Int64
	at.Store(time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC).UnixNano())
	prev := now
	now = func() time.Time { return time.Unix(0, at.Load()) }
	t.Cleanup(func() { now = prev })
	return &at
}

func advance(at *atomic.Int64, d time.Duration) { at.Add(int64(d)) }

// entry builds one /v1/model/info entry.
func entry(name, info string) string {
	return `{"model_name":"` + name + `","model_info":{` + info + `}}`
}

const zdrTools = `"data_retention":"zdr","supports_function_calling":true`

var catalogueFixture = `{"data":[` + strings.Join([]string{
	entry("z-ai/glm-5.3-flash", zdrTools+`,"max_input_tokens":202752,"input_cost_per_token":0.0000004,"output_cost_per_token":0.0000016`),
	entry("glm-5.3-flash", zdrTools+`,"max_input_tokens":202752`),
	entry("moonshotai/kimi-k3.1-pro", zdrTools+`,"max_input_tokens":1048576,"input_cost_per_token":-1,"output_cost_per_token":"0.000003"`),
	entry("solo-model", zdrTools),
	entry("Mixed/Case", zdrTools+`,"max_input_tokens":-5`),
	entry("wide/window", zdrTools+`,"max_input_tokens":"1M"`),
	entry("claude-fable-5.2", `"data_retention":"non-zdr","supports_function_calling":true,"max_input_tokens":1000000`),
	entry("convaiinnovations/laya", `"data_retention":"zdr","supports_function_calling":false`),
	entry("x/tools-string", `"data_retention":"zdr","supports_function_calling":"true"`),
	entry("x/no-retention", `"supports_function_calling":true`),
	entry("x/zdr-upper", `"data_retention":"ZDR","supports_function_calling":true`),
	entry("x/suffixed[1M]", zdrTools),
	entry("Claude-Boundless-x", zdrTools),
	entry("bad id", zdrTools),
	entry("k\u202ebad/x", zdrTools),
	entry("z-ai/glm-5.3-flash", zdrTools+`,"max_input_tokens":1`),
	`{"model_name":42,"model_info":{` + zdrTools + `}}`,
	`{"model_name":"x/info-missing"}`,
	`"not an object"`,
}, ",") + `]}`

// AC2: only zero-retention, tool-calling entries survive; a bare alias of a
// kept namespaced ID is dropped; windows are never guessed; prices are per
// million tokens; IDs are sanitised. /v1/models is never asked.
func TestCatalogueFilter(t *testing.T) {
	fake(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/model/info" || r.Header.Get("Authorization") != "Bearer bl-test-key" {
			t.Errorf("unexpected request %s auth=%q", r.URL.Path, r.Header.Get("Authorization"))
		}
		fmt.Fprint(w, catalogueFixture)
	})
	got, err := Catalogue(context.Background(), "bl-test-key")
	if err != nil {
		t.Fatal(err)
	}
	want := []Model{
		{ID: "Mixed/Case", Name: "Mixed/Case"},
		{ID: "moonshotai/kimi-k3.1-pro", Name: "moonshotai/kimi-k3.1-pro", ContextLength: 1048576},
		{ID: "solo-model", Name: "solo-model"},
		{ID: "wide/window", Name: "wide/window"},
		{ID: "z-ai/glm-5.3-flash", Name: "z-ai/glm-5.3-flash", ContextLength: 202752, PromptPrice: 0.4, CompletionPrice: 1.6},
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

// AC2: an empty filtered list is an error that replaces nothing; a failure
// serves the key's last good list for an hour, then the error; the body is
// capped at 1 MiB and entries at 1,000.
func TestCatalogueFailures(t *testing.T) {
	at := clock(t)
	var mode atomic.Int32 // 0 good, 1 empty, 2 down
	fake(t, func(w http.ResponseWriter, _ *http.Request) {
		switch mode.Load() {
		case 1:
			fmt.Fprint(w, `{"data":[`+entry("claude-opus", `"data_retention":"non-zdr","supports_function_calling":true`)+`]}`)
		case 2:
			http.Error(w, "down", http.StatusBadGateway)
		default:
			fmt.Fprint(w, catalogueFixture)
		}
	})
	ctx := context.Background()
	if _, err := Catalogue(ctx, "k"); err != nil {
		t.Fatal(err)
	}
	advance(at, 11*time.Minute)
	mode.Store(1)
	if list, err := Catalogue(ctx, "k"); err != nil || len(list) != 5 {
		t.Fatalf("empty refresh: %d models, %v; want the last good list", len(list), err)
	}
	mode.Store(2)
	advance(at, 40*time.Minute)
	if list, err := Catalogue(ctx, "k"); err != nil || len(list) != 5 {
		t.Fatalf("failed refresh at 51 min: %d models, %v", len(list), err)
	}
	advance(at, 10*time.Minute)
	if _, err := Catalogue(ctx, "k"); err == nil || !strings.Contains(err.Error(), "HTTP 502") {
		t.Fatalf("failed refresh after an hour: %v", err)
	}
	mode.Store(1)
	if _, err := Catalogue(ctx, "other"); err == nil || !strings.Contains(err.Error(), "no zero-retention model with tool calling") {
		t.Fatalf("empty first fetch: %v", err)
	}

	fake(t, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"data":[`+strings.Repeat(" ", 1<<20)+`]}`)
	})
	if _, err := Catalogue(ctx, "k"); err == nil || !strings.Contains(err.Error(), "1 MiB") {
		t.Fatalf("body cap: %v", err)
	}
	many := make([]string, 1200)
	for i := range many {
		many[i] = entry(fmt.Sprintf("v/m%04d", i), zdrTools)
	}
	fake(t, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"data":[`+strings.Join(many, ",")+`]}`)
	})
	if list, err := Catalogue(ctx, "k"); err != nil || len(list) != 1000 {
		t.Fatalf("entry cap: %d models, %v", len(list), err)
	}
	for _, body := range []string{`not json`, `{"foo":1}`, `{"data":{}}`} {
		fake(t, func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, body) })
		if _, err := Catalogue(ctx, "k"); err == nil {
			t.Errorf("body %q: no error", body)
		}
	}
}

// AC2: the cache is per key (SHA-256), ten minutes long and bounded to 16
// keys, oldest fetch first; a rejected key loses its entry.
func TestCataloguePerKeyCache(t *testing.T) {
	at := clock(t)
	var hits atomic.Int32
	var rejectB atomic.Bool
	fake(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if key == "key-b" && rejectB.Load() {
			http.Error(w, `{"error":{"message":"invalid key"}}`, http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, `{"data":[`+entry("only/"+key, zdrTools)+`]}`)
	})
	ctx := context.Background()
	a, err := Catalogue(ctx, "key-a")
	if err != nil || len(a) != 1 || a[0].ID != "only/key-a" {
		t.Fatalf("key-a: %+v, %v", a, err)
	}
	b, err := Catalogue(ctx, "key-b")
	if err != nil || len(b) != 1 || b[0].ID != "only/key-b" {
		t.Fatalf("key-b: %+v, %v; one key's list leaked to another", b, err)
	}
	advance(at, 9*time.Minute)
	if _, err := Catalogue(ctx, "key-a"); err != nil || hits.Load() != 2 {
		t.Fatalf("within ten minutes: hits=%d, %v", hits.Load(), err)
	}
	advance(at, 2*time.Minute)
	if _, err := Catalogue(ctx, "key-a"); err != nil || hits.Load() != 3 {
		t.Fatalf("after ten minutes: hits=%d, %v", hits.Load(), err)
	}

	rejectB.Store(true)
	for _, s := range []int{1, 2} {
		if _, err := Catalogue(ctx, "key-b"); !errors.Is(err, ErrKeyRejected) {
			t.Fatalf("rejected key, call %d: %v; the old list must not be served", s, err)
		}
	}
	if hits.Load() != 5 {
		t.Fatalf("a rejected key was cached: hits=%d", hits.Load())
	}

	resetCaches()
	for i := range maxCatalogueKeys + 1 {
		advance(at, time.Second)
		if _, err := Catalogue(ctx, fmt.Sprintf("k%02d", i)); err != nil {
			t.Fatal(err)
		}
	}
	cat.mu.Lock()
	n := len(cat.m)
	cat.mu.Unlock()
	if n != maxCatalogueKeys {
		t.Fatalf("%d cached keys, want %d", n, maxCatalogueKeys)
	}
	before := hits.Load()
	if _, err := Catalogue(ctx, fmt.Sprintf("k%02d", maxCatalogueKeys)); err != nil || hits.Load() != before {
		t.Fatalf("the newest key was refetched: hits %d → %d", before, hits.Load())
	}
	if _, err := Catalogue(ctx, "k00"); err != nil || hits.Load() != before+1 {
		t.Fatalf("the oldest key survived the bound: hits %d → %d", before, hits.Load())
	}
}

// AC2: concurrent callers with one key share one in-flight fetch.
func TestCatalogueSingleFlight(t *testing.T) {
	var hits atomic.Int32
	release := make(chan struct{})
	fake(t, func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		<-release
		fmt.Fprint(w, catalogueFixture)
	})
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if list, err := Catalogue(context.Background(), "k"); err != nil || len(list) != 5 {
				t.Errorf("%d models, %v", len(list), err)
			}
		})
	}
	for hits.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond) // let the other callers queue on the flight
	close(release)
	wg.Wait()
	if hits.Load() != 1 {
		t.Fatalf("%d fetches for concurrent callers, want 1", hits.Load())
	}
}

const creditsFixture = `{"balance":12.5,"currency":"USD","key":{"limit":50,"spent":7.25},
 "plan":{"name":"Pro","allowance":100,"used":40.5,"left":59.5,"percent":40.5,"period_end":"2027-01-01T00:00:00Z",
 "price":100,"status":"active","overage":false,"tier":"pro","team_credits":0},"total_credits":112.5,"total_spent":47.75}`

// AC2: /v1/credits is type-checked; 401/403 reject the key, anything else is
// transient; a plan without a positive allowance reads as no plan.
func TestCheckKey(t *testing.T) {
	var status atomic.Int32
	var body atomic.Value
	status.Store(http.StatusOK)
	body.Store(creditsFixture)
	fake(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/credits" || r.Header.Get("Authorization") != "Bearer bl-test-key" {
			t.Errorf("unexpected request %s auth=%q", r.URL.Path, r.Header.Get("Authorization"))
		}
		if status.Load() == http.StatusFound {
			http.Redirect(w, r, "/v1/credits-moved", http.StatusFound)
			return
		}
		w.WriteHeader(int(status.Load()))
		fmt.Fprint(w, body.Load().(string))
	})
	ctx := context.Background()
	c, err := CheckKey(ctx, "bl-test-key")
	if err != nil {
		t.Fatal(err)
	}
	if c.Balance != 12.5 || c.KeyLimit == nil || *c.KeyLimit != 50 || c.KeySpent != 7.25 || c.Plan == nil ||
		*c.Plan != (Plan{Name: "Pro", Allowance: 100, Used: 40.5, Left: 59.5, Percent: 40.5,
			PeriodEnd: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), Status: "active"}) {
		t.Fatalf("parsed %+v plan %+v", c, c.Plan)
	}
	for name, tc := range map[string]struct {
		body  string
		check func(Credits) bool
	}{
		"no plan":     {`{"balance":3,"key":{"limit":null,"spent":1}}`, func(c Credits) bool { return c.Plan == nil && c.KeyLimit == nil && c.Balance == 3 && c.KeySpent == 1 }},
		"allowance 0": {`{"balance":0,"plan":{"name":"Free","allowance":0,"used":0}}`, func(c Credits) bool { return c.Plan == nil }},
		"bad period":  {`{"plan":{"name":"Pro","allowance":10,"period_end":"soon","status":"past_due"}}`, func(c Credits) bool { return c.Plan != nil && c.Plan.PeriodEnd.IsZero() && c.Plan.Status == "past_due" }},
		"wrong types": {`{"balance":"12","key":{"limit":"50","spent":"1"},"plan":{"allowance":"100"}}`, func(c Credits) bool { return c.Balance == 0 && c.KeyLimit == nil && c.KeySpent == 0 && c.Plan == nil }},
		"name clean":  {`{"plan":{"name":"Pro\u001b[31m\u202e","allowance":1}}`, func(c Credits) bool { return c.Plan != nil && c.Plan.Name == "Pro[31m" }},
	} {
		body.Store(tc.body)
		if c, err := CheckKey(ctx, "bl-test-key"); err != nil || !tc.check(c) {
			t.Errorf("%s: %+v, %v", name, c, err)
		}
	}
	for _, s := range []int32{http.StatusUnauthorized, http.StatusForbidden} {
		status.Store(s)
		if _, err := CheckKey(ctx, "bl-test-key"); !errors.Is(err, ErrKeyRejected) {
			t.Errorf("HTTP %d: err = %v, want ErrKeyRejected", s, err)
		}
	}
	for _, s := range []int32{http.StatusInternalServerError, http.StatusFound} {
		status.Store(s)
		_, err := CheckKey(ctx, "bl-test-key")
		if err == nil || errors.Is(err, ErrKeyRejected) || !strings.Contains(err.Error(), fmt.Sprintf("HTTP %d", s)) {
			t.Errorf("HTTP %d: err = %v, want a transient error naming the status", s, err)
		}
	}
	status.Store(http.StatusOK)
	for _, b := range []string{`not json`, `null`, `[1]`, `{}` + strings.Repeat(" ", 64<<10)} {
		body.Store(b)
		if _, err := CheckKey(ctx, "bl-test-key"); err == nil {
			t.Errorf("body %.20q: no error", b)
		}
	}
}

// AC2: credits are read at most once a minute per credential and key, a
// failure is remembered for a minute while the last good reading is served,
// and Forget drops the reading.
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
		fmt.Fprintf(w, `{"balance":%d}`, len(r.Header.Get("Authorization")))
	})
	ctx := context.Background()
	if _, _, ok := Cached("cred_a", "bl-key"); ok {
		t.Fatal("a reading before any fetch")
	}
	c, first, ok := Credit(ctx, "cred_a", "bl-key")
	if !ok || c.Balance != float64(len("Bearer bl-key")) || hits.Load() != 1 {
		t.Fatalf("first read: %+v %v hits=%d", c, ok, hits.Load())
	}
	advance(at, 30*time.Second)
	if _, checked, ok := Credit(ctx, "cred_a", "bl-key"); !ok || !checked.Equal(first) || hits.Load() != 1 {
		t.Fatalf("within a minute: refetched (hits=%d)", hits.Load())
	}
	advance(at, 31*time.Second)
	fail.Store(true)
	if _, checked, ok := Credit(ctx, "cred_a", "bl-key"); !ok || !checked.Equal(first) || hits.Load() != 2 {
		t.Fatalf("failed refresh: ok=%v hits=%d", ok, hits.Load())
	}
	advance(at, 30*time.Second)
	if _, _, ok := Credit(ctx, "cred_a", "bl-key"); !ok || hits.Load() != 2 {
		t.Fatalf("failure not remembered: hits=%d", hits.Load())
	}
	fail.Store(false)
	advance(at, 31*time.Second)
	if c, _, ok := Credit(ctx, "cred_a", "bl-rotated"); !ok || c.Balance != float64(len("Bearer bl-rotated")) || hits.Load() != 3 {
		t.Fatalf("new key under the same credential: %+v hits=%d", c, hits.Load())
	}
	if _, _, ok := Cached("cred_a", "bl-key"); ok {
		t.Fatal("the old key's reading is still served")
	}
	Forget("cred_a")
	if _, _, ok := Cached("cred_a", "bl-rotated"); ok {
		t.Fatal("Forget kept the reading")
	}
	resetCaches()
	for i := range creditMax + 1 {
		advance(at, time.Millisecond)
		Credit(ctx, fmt.Sprintf("cred_%03d", i), "bl-key")
	}
	if _, _, ok := Cached("cred_000", "bl-key"); ok {
		t.Fatal("the oldest entry survived past the bound")
	}
}

// The test hook refuses to run outside a test binary; inside one it works.
func TestSetBaseURLForTestRestores(t *testing.T) {
	restore := SetBaseURLForTest("http://127.0.0.1:1")
	if base() != "http://127.0.0.1:1" {
		t.Fatalf("base = %q", base())
	}
	restore()
	if base() != "https://api.inference.boundless.network" {
		t.Fatalf("restored base = %q", base())
	}
}
````

Run: `go test -race -count=1 ./internal/boundless/`
Expected: `internal/boundless/boundless_test.go:21:13: undefined: SetBaseURLForTest` (build failed)

Step 2: implement

Create `internal/boundless/boundless.go`:

````go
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
````

Create `internal/boundless/credit.go`:

````go
package boundless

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
	info     Credits
	infoAt   time.Time
	good     bool
	checked  time.Time // when the last fetch finished, good or failed
	inflight chan struct{}
}

var credit = struct {
	mu sync.Mutex
	m  map[string]*creditEntry
}{m: map[string]*creditEntry{}}

// Credit returns a credential's credits reading and when it was taken.
// /v1/credits is asked at most once a minute per credential and key; a failed
// fetch is also remembered for a minute, serving the last good reading
// meanwhile. ok is false when no fetch ever succeeded. Concurrent callers
// share one fetch.
func Credit(ctx context.Context, credID, key string) (Credits, time.Time, bool) {
	h := sha256.Sum256([]byte(key))
	credit.mu.Lock()
	e := credit.m[credID]
	if e == nil || e.keyHash != h {
		if e == nil && len(credit.m) >= creditMax {
			evictOldestCreditLocked()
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
func Cached(credID, key string) (Credits, time.Time, bool) {
	h := sha256.Sum256([]byte(key))
	credit.mu.Lock()
	defer credit.mu.Unlock()
	e := credit.m[credID]
	if e == nil || e.keyHash != h || !e.good {
		return Credits{}, time.Time{}, false
	}
	return e.info, e.infoAt, true
}

// Forget drops a credential's reading, so the next Credit asks again.
func Forget(credID string) {
	credit.mu.Lock()
	delete(credit.m, credID)
	credit.mu.Unlock()
}

func evictOldestCreditLocked() {
	var oldest string
	var at time.Time
	for id, e := range credit.m {
		if oldest == "" || e.created.Before(at) {
			oldest, at = id, e.created
		}
	}
	delete(credit.m, oldest)
}
````

Run: `go build ./... && go vet ./... && go test -race -count=1 ./internal/boundless/ && ~/.cache/claude-proxy/bin126/golangci-lint run --timeout=5m ./internal/boundless/`
Expected: `ok  	github.com/p4u/claude-proxy/internal/boundless` and `0 issues.`

Step 3: commit
`git add -- internal/boundless/boundless.go internal/boundless/credit.go internal/boundless/boundless_test.go && git commit -m "feat(boundless): zero-retention catalogue and credits client" -- internal/boundless/boundless.go internal/boundless/credit.go internal/boundless/boundless_test.go`

Interfaces this task provides to later tasks:
- `var boundless.ErrKeyRejected` ("the API key was rejected by Boundless")
- `func boundless.SetBaseURLForTest(u string) (restore func())` (panics outside tests; clears both caches)
- `type boundless.Model struct{ ID, Name string; ContextLength, MaxOutput int; PromptPrice, CompletionPrice float64 }` (JSON as `openrouter.Model`)
- `func boundless.Catalogue(ctx context.Context, key string) ([]boundless.Model, error)`
- `type boundless.Plan struct{ Name string; Allowance, Used, Left, Percent float64; PeriodEnd time.Time; Status string }`
- `type boundless.Credits struct{ Balance float64; KeyLimit *float64; KeySpent float64; Plan *boundless.Plan }`
- `func boundless.CheckKey(ctx context.Context, key string) (boundless.Credits, error)`
- `func boundless.Credit(ctx context.Context, credID, key string) (boundless.Credits, time.Time, bool)`;
  `func boundless.Cached(credID, key string) (boundless.Credits, time.Time, bool)`; `func boundless.Forget(credID string)`

### Task 5: Boundless import and the Replace key core

Model: opus   Repo: /home/p4u/claude-proxy   Files: internal/creds/creds.go, internal/creds/replacekey_test.go (new), internal/ingest/openrouter.go, internal/ingest/selected.go, internal/ingest/boundless.go (new), internal/ingest/boundless_test.go (new), internal/ingest/replacekey.go (new), internal/ingest/replacekey_test.go (new)

Goal: `ImportBoundlessKey` and `ResolveBoundlessModels` (verification spends nothing, alias resolution, warning), the
Boundless cases of the ingest dispatchers, and Replace key for both providers in one transaction (AC3).

Step 1: write the failing test

Create `internal/creds/replacekey_test.go`:

````go
package creds

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/p4u/claude-proxy/internal/provider"
	"github.com/p4u/claude-proxy/internal/store"
)

// AC3: ReplaceKey writes the key and returns the credential to service in one
// transaction, keeping everything else; a key stored on another credential
// changes nothing.
func TestReplaceKey(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(filepath.Join(t.TempDir(), "rk.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	models := []Model{{ID: "z-ai/glm-5.3-flash", DisplayName: "z-ai/glm-5.3-flash", ContextWindow: 202752}}
	c, err := InsertKeyWithModels(ctx, db, provider.Boundless, "team", "bl-old", models, 3)
	if err != nil {
		t.Fatal(err)
	}
	other, err := InsertKey(ctx, db, provider.GLM, "zai", "", "taken-key", "", 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := MarkRequest(ctx, db, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO conversations (id,credential_id,created_at,last_seen_at,bound_at) VALUES ('boundless:conv',?,1,1,1)`, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE credentials SET status='suspended', retry_after=?, status_reason='r', status_since=5,
		error_streak=4, error_streak_kind='401:authentication_error', error_streak_since=9 WHERE id=?`, time.Now().Add(time.Hour).Unix(), c.ID); err != nil {
		t.Fatal(err)
	}

	if err := ReplaceKey(ctx, db, c.ID, "taken-key"); !errors.Is(err, ErrDuplicateKey) {
		t.Fatalf("duplicate: %v", err)
	}
	if got, _ := Get(ctx, db, c.ID); got.AccessToken != "bl-old" || got.Status != StatusSuspended {
		t.Fatalf("a refused replace changed the row: %+v", got)
	}
	if err := ReplaceKey(ctx, db, "cred_missing", "bl-new"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}

	if err := ReplaceKey(ctx, db, c.ID, "bl-new"); err != nil {
		t.Fatal(err)
	}
	got, err := Get(ctx, db, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.AccessToken != "bl-new" || got.Status != StatusActive || got.RetryAfter != nil || got.StatusReason != "" ||
		!got.StatusSince.IsZero() || got.Label != "team" || got.Weight != 3 || got.RequestCount != 1 ||
		got.Provider != provider.Boundless || !reflect.DeepEqual(got.Models, models) {
		t.Fatalf("after replace: %+v", got)
	}
	var streak int
	var kind string
	var since int64
	if err := db.QueryRowContext(ctx, `SELECT error_streak, error_streak_kind, error_streak_since FROM credentials WHERE id=?`, c.ID).
		Scan(&streak, &kind, &since); err != nil || streak != 0 || kind != "" || since != 0 {
		t.Fatalf("streak = %d %q %d (%v)", streak, kind, since, err)
	}
	var bound string
	if err := db.QueryRowContext(ctx, `SELECT credential_id FROM conversations WHERE id='boundless:conv'`).Scan(&bound); err != nil || bound != c.ID {
		t.Fatalf("binding = %q (%v)", bound, err)
	}
	// The same key again is not a duplicate of itself.
	if err := ReplaceKey(ctx, db, c.ID, "bl-new"); err != nil {
		t.Fatalf("same key: %v", err)
	}
	if o, _ := Get(ctx, db, other.ID); o.AccessToken != "taken-key" {
		t.Fatalf("the other credential changed: %+v", o)
	}
}
````

Create `internal/ingest/boundless_test.go`:

````go
package ingest

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/p4u/claude-proxy/internal/boundless"
	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/provider"
)

const blCatalogue = `{"data":[
 {"model_name":"z-ai/glm-5.3-flash","model_info":{"data_retention":"zdr","supports_function_calling":true,"max_input_tokens":202752}},
 {"model_name":"glm-5.3-flash","model_info":{"data_retention":"zdr","supports_function_calling":true,"max_input_tokens":202752}},
 {"model_name":"moonshotai/Kimi-K3.1-Pro","model_info":{"data_retention":"zdr","supports_function_calling":true,"max_input_tokens":1048576}},
 {"model_name":"a/twin","model_info":{"data_retention":"zdr","supports_function_calling":true}},
 {"model_name":"b/twin","model_info":{"data_retention":"zdr","supports_function_calling":true}},
 {"model_name":"twin","model_info":{"data_retention":"zdr","supports_function_calling":true}},
 {"model_name":"claude-fable-5.2","model_info":{"data_retention":"non-zdr","supports_function_calling":true,"max_input_tokens":1000000}}]}`

const blCreditsOK = `{"balance":0,"key":{"limit":null,"spent":3},"plan":{"name":"Pro","allowance":100,"used":40,"left":60,"percent":40,"status":"active"}}`

// blFake is a test Boundless: credits answers GET /v1/credits (status,
// body), catStatus GET /v1/model/info. It records every request.
type blFake struct {
	mu        sync.Mutex
	paths     []string
	auth      []string
	status    int
	credits   string
	catStatus int
}

func newBLFake(t *testing.T) *blFake {
	t.Helper()
	f := &blFake{status: http.StatusOK, credits: blCreditsOK, catStatus: http.StatusOK}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.paths = append(f.paths, r.Method+" "+r.URL.Path)
		f.auth = append(f.auth, r.Header.Get("Authorization"))
		switch r.URL.Path {
		case "/v1/credits":
			w.WriteHeader(f.status)
			fmt.Fprint(w, f.credits)
		case "/v1/model/info":
			w.WriteHeader(f.catStatus)
			fmt.Fprint(w, blCatalogue)
		default:
			t.Errorf("unexpected Boundless request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusTeapot)
		}
	}))
	restore := boundless.SetBaseURLForTest(srv.URL)
	t.Cleanup(func() { restore(); srv.Close() })
	// Verifying a Boundless key must never spend allowance on a completion.
	stubVerify(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("key verified through %s, which costs money", r.URL.Path)
		w.WriteHeader(http.StatusTeapot)
	})
	return f
}

func (f *blFake) set(status int, credits string) {
	f.mu.Lock()
	f.status, f.credits = status, credits
	f.mu.Unlock()
}

func (f *blFake) seen() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.paths...)
}

// AC3: the selection is stored with the catalogue's metadata and casing, in
// selection order, de-duplicated; a bare alias resolves to its namespaced
// twin; the key is checked for free at /v1/credits.
func TestImportBoundlessKey(t *testing.T) {
	db := keyTestDB(t)
	f := newBLFake(t)
	c, warning, err := ImportBoundlessKey(context.Background(), db, "", "  bl-test-key  ",
		[]string{"MOONSHOTAI/kimi-k3.1-pro", " glm-5.3-flash ", "z-ai/GLM-5.3-flash", ""}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if warning != "" {
		t.Errorf("warning = %q", warning)
	}
	want := []creds.Model{
		{ID: "moonshotai/Kimi-K3.1-Pro", DisplayName: "moonshotai/Kimi-K3.1-Pro", ContextWindow: 1048576},
		{ID: "z-ai/glm-5.3-flash", DisplayName: "z-ai/glm-5.3-flash", ContextWindow: 202752},
	}
	got, err := creds.Get(context.Background(), db, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Provider != provider.Boundless || got.Label != "boundless" || got.BaseURL != "" || got.Weight != 1 ||
		got.AccessToken != "bl-test-key" || got.RefreshToken != "" || !reflect.DeepEqual(got.Models, want) {
		t.Fatalf("stored %+v", got)
	}
	if paths := f.seen(); !reflect.DeepEqual(paths, []string{"GET /v1/credits", "GET /v1/model/info"}) {
		t.Fatalf("Boundless requests = %v", paths)
	}
	if f.auth[0] != "Bearer bl-test-key" || f.auth[1] != "Bearer bl-test-key" {
		t.Fatalf("auth headers = %q", f.auth)
	}
}

// AC3: nothing is stored for a key or selection that cannot serve.
func TestImportBoundlessKeyRefusals(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name      string
		key       string
		models    []string
		status    int
		catStatus int
		want      string
	}{
		{name: "blank key", key: " ", models: []string{"z-ai/glm-5.3-flash"}, want: "API key is empty"},
		{name: "no models", key: "bl-test-key", models: []string{" "}, want: "select at least one Boundless model"},
		{name: "retaining model", key: "bl-test-key", models: []string{"claude-fable-5.2"},
			want: "not a Boundless zero-retention model with tool calling: claude-fable-5.2"},
		{name: "ambiguous alias", key: "bl-test-key", models: []string{"twin"},
			want: "not a Boundless zero-retention model with tool calling: twin"},
		{name: "rejected key", key: "bl-test-key", models: []string{"z-ai/glm-5.3-flash"}, status: http.StatusUnauthorized,
			want: boundless.ErrKeyRejected.Error()},
		{name: "credits down", key: "bl-test-key", models: []string{"z-ai/glm-5.3-flash"}, status: http.StatusInternalServerError,
			want: "HTTP 500"},
		{name: "catalogue down", key: "bl-test-key", models: []string{"z-ai/glm-5.3-flash"}, catStatus: http.StatusServiceUnavailable,
			want: "HTTP 503"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := keyTestDB(t)
			f := newBLFake(t)
			if tc.status != 0 {
				f.set(tc.status, `{"error":{"message":"no"}}`)
			}
			if tc.catStatus != 0 {
				f.mu.Lock()
				f.catStatus = tc.catStatus
				f.mu.Unlock()
			}
			_, _, err := ImportBoundlessKey(ctx, db, "bl", tc.key, tc.models, 0)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
			if list, _ := creds.List(ctx, db); len(list) != 0 {
				t.Fatalf("stored %d credentials", len(list))
			}
		})
	}
}

// AC3: a key with nothing left to spend is stored, with a warning.
func TestImportBoundlessKeyWarning(t *testing.T) {
	const warn = "the Boundless key has no allowance or credit left; its requests fail until the plan renews or it is topped up"
	for credits, want := range map[string]string{
		`{"balance":0,"plan":{"name":"Pro","allowance":100,"left":0}}`: warn,
		`{"balance":0}`: warn,
		`{"balance":5,"key":{"limit":10,"spent":10}}`:                     warn,
		`{"balance":0,"plan":{"name":"Pro","allowance":100,"left":0.01}}`: "",
		`{"balance":2}`: "",
		`{"balance":0,"key":{"limit":10,"spent":2},"plan":{"allowance":1,"left":1}}`: "",
	} {
		db := keyTestDB(t)
		f := newBLFake(t)
		f.set(http.StatusOK, credits)
		c, warning, err := ImportBoundlessKey(context.Background(), db, "bl", "bl-test-key", []string{"z-ai/glm-5.3-flash"}, 2)
		if err != nil || c.Weight != 2 || warning != want {
			t.Errorf("%s: warning %q, err %v", credits, warning, err)
		}
	}
}

// AC3: duplicates are refused, naming a custom-host copy and the provider.
func TestImportBoundlessKeyDuplicates(t *testing.T) {
	ctx := context.Background()
	db := keyTestDB(t)
	newBLFake(t)
	custom, err := creds.InsertCustomKey(ctx, db, "bl-as-custom", "bl-dup", provider.BoundlessBaseURL, []creds.Model{{ID: "x"}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := creds.InsertKey(ctx, db, provider.GLM, "zai", "", "bl-glm", "", 1); err != nil {
		t.Fatal(err)
	}
	_, _, err = ImportBoundlessKey(ctx, db, "", "bl-dup", []string{"z-ai/glm-5.3-flash"}, 0)
	want := "that API key is already stored as custom host bl-as-custom (" + custom.ID + "); delete it first to add the key as Boundless"
	if err == nil || err.Error() != want {
		t.Fatalf("custom duplicate: %v", err)
	}
	if _, _, err := ImportBoundlessKey(ctx, db, "", "bl-glm", []string{"z-ai/glm-5.3-flash"}, 0); err == nil || err.Error() != "that API key is already in the pool" {
		t.Fatalf("other duplicate: %v", err)
	}
}

// AC3: the generic key importer and the endpoint mover refuse Boundless; the
// dispatchers reach the Boundless flow.
func TestBoundlessGenericFlows(t *testing.T) {
	ctx := context.Background()
	db := keyTestDB(t)
	newBLFake(t)
	if _, err := ImportKey(ctx, db, provider.Boundless, "", "", "bl-test-key", "", 0); err == nil ||
		err.Error() != "Boundless keys are added with their model selection — use the Boundless flow" {
		t.Fatalf("ImportKey: %v", err)
	}
	c, _, err := ImportSelectedKey(ctx, db, provider.Boundless, "", "bl-test-key", []string{"glm-5.3-flash"}, 0)
	if err != nil || c.Provider != provider.Boundless || c.Models[0].ID != "z-ai/glm-5.3-flash" {
		t.Fatalf("ImportSelectedKey: %+v, %v", c, err)
	}
	if _, err := UpdateKeyEndpoint(ctx, db, c.ID, "https://evil.example"); err == nil || err.Error() != "Boundless has a fixed endpoint" {
		t.Fatalf("UpdateKeyEndpoint: %v", err)
	}
	models, err := ResolveSelectedModels(ctx, c, []string{"moonshotai/kimi-k3.1-pro"})
	if err != nil || len(models) != 1 || models[0].ContextWindow != 1048576 {
		t.Fatalf("ResolveSelectedModels: %+v, %v", models, err)
	}
}

// AC3: editing keeps a re-ticked stored model the catalogue no longer offers
// with its stored metadata, drops one left unticked, refuses anything else.
func TestResolveBoundlessModelsKeepsStored(t *testing.T) {
	newBLFake(t)
	stored := []creds.Model{
		{ID: "gone/model", DisplayName: "gone/model", ContextWindow: 32000},
		{ID: "z-ai/glm-5.3-flash", DisplayName: "old", ContextWindow: 1},
	}
	got, err := ResolveBoundlessModels(context.Background(), "bl-test-key", []string{"GONE/model", "z-ai/glm-5.3-flash"}, stored)
	if err != nil {
		t.Fatal(err)
	}
	want := []creds.Model{stored[0], {ID: "z-ai/glm-5.3-flash", DisplayName: "z-ai/glm-5.3-flash", ContextWindow: 202752}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
	got, err = ResolveBoundlessModels(context.Background(), "bl-test-key", []string{"z-ai/glm-5.3-flash"}, stored)
	if err != nil || len(got) != 1 {
		t.Fatalf("unticked stale model kept: %+v, %v", got, err)
	}
	if _, err := ResolveBoundlessModels(context.Background(), "bl-test-key", []string{"other/gone"}, stored); err == nil {
		t.Fatal("an ID neither stored nor offered was accepted")
	}
	if _, err := ResolveBoundlessModels(context.Background(), "bl-test-key", nil, stored); !errors.Is(err, errNoBoundlessModels) {
		t.Fatalf("empty selection: %v", err)
	}
}
````

Create `internal/ingest/replacekey_test.go`:

````go
package ingest

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/p4u/claude-proxy/internal/boundless"
	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/openrouter"
	"github.com/p4u/claude-proxy/internal/provider"
	"github.com/p4u/claude-proxy/internal/store"
)

// staleCredential stores a key credential of provider p in the state an
// expired key leaves behind: revoked, cooling down, with an error streak, a
// request counter and a conversation pinned to it.
func staleCredential(t *testing.T, db *store.DB, p provider.ID, key string) *creds.Credential {
	t.Helper()
	ctx := context.Background()
	c, err := creds.InsertKeyWithModels(ctx, db, p, "team", key, []creds.Model{{ID: "z-ai/glm-5.3-flash", DisplayName: "z-ai/glm-5.3-flash", ContextWindow: 202752}}, 4)
	if err != nil {
		t.Fatal(err)
	}
	if err := creds.MarkRequest(ctx, db, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO conversations (id,credential_id,created_at,last_seen_at,bound_at) VALUES (?,?,1,1,1)`,
		string(p)+":conv", c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE credentials SET status='revoked', retry_after=?, error_streak=2,
		error_streak_kind='401:authentication_error', error_streak_since=7 WHERE id=?`, time.Now().Add(time.Hour).Unix(), c.ID); err != nil {
		t.Fatal(err)
	}
	c, err = creds.Get(ctx, db, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func assertReplaced(t *testing.T, db *store.DB, before *creds.Credential, key string) {
	t.Helper()
	got, err := creds.Get(context.Background(), db, before.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.AccessToken != key || got.Status != creds.StatusActive || got.RetryAfter != nil || got.Label != before.Label ||
		got.Weight != before.Weight || got.RequestCount != before.RequestCount || !reflect.DeepEqual(got.Models, before.Models) {
		t.Fatalf("after replace: %+v", got)
	}
	var bound string
	if err := db.QueryRow(`SELECT credential_id FROM conversations WHERE id=?`, string(before.Provider)+":conv").Scan(&bound); err != nil || bound != before.ID {
		t.Fatalf("binding = %q (%v)", bound, err)
	}
}

// AC3: a Boundless credential takes a new key, checked for free, and keeps
// its models, label, weight, counters and pins; its credit reading is dropped.
func TestReplaceKeyBoundless(t *testing.T) {
	ctx := context.Background()
	db := keyTestDB(t)
	f := newBLFake(t)
	c := staleCredential(t, db, provider.Boundless, "bl-expired")
	if _, _, ok := boundless.Credit(ctx, c.ID, "bl-expired"); !ok {
		t.Fatal("credit not primed")
	}
	got, err := ReplaceKey(ctx, db, c.ID, "  bl-fresh  ")
	if err != nil {
		t.Fatal(err)
	}
	if got.AccessToken != "bl-fresh" || got.Status != creds.StatusActive {
		t.Fatalf("returned %+v", got)
	}
	assertReplaced(t, db, c, "bl-fresh")
	if paths := f.seen(); !reflect.DeepEqual(paths, []string{"GET /v1/credits", "GET /v1/credits"}) {
		t.Fatalf("Boundless requests = %v", paths)
	}
	if _, _, ok := boundless.Cached(c.ID, "bl-expired"); ok {
		t.Fatal("the old credit reading survived")
	}
	// The same key again succeeds: it is not a duplicate of itself.
	if _, err := ReplaceKey(ctx, db, c.ID, "bl-fresh"); err != nil {
		t.Fatalf("same key: %v", err)
	}
}

// AC3: the same for OpenRouter, whose provisioning and expired keys are
// refused as at add time.
func TestReplaceKeyOpenRouter(t *testing.T) {
	ctx := context.Background()
	db := keyTestDB(t)
	f := newORFake(t)
	c := staleCredential(t, db, provider.OpenRouter, "sk-or-v1-old")
	for body, want := range map[string]string{
		`{"data":{"is_provisioning_key":true}}`:          "OpenRouter provisioning keys cannot run inference",
		`{"data":{"expires_at":"2020-01-01T00:00:00Z"}}`: "the OpenRouter key has expired",
	} {
		f.set(http.StatusOK, body)
		if _, err := ReplaceKey(ctx, db, c.ID, "sk-or-v1-new"); err == nil || err.Error() != want {
			t.Fatalf("%s: %v", body, err)
		}
	}
	if got, _ := creds.Get(ctx, db, c.ID); got.AccessToken != "sk-or-v1-old" || got.Status != creds.StatusRevoked {
		t.Fatalf("a refused key changed the row: %+v", got)
	}
	f.set(http.StatusOK, `{"data":{"usage":1}}`)
	if _, _, ok := openrouter.Credit(ctx, c.ID, "sk-or-v1-old"); !ok {
		t.Fatal("credit not primed")
	}
	if _, err := ReplaceKey(ctx, db, c.ID, "sk-or-v1-new"); err != nil {
		t.Fatal(err)
	}
	assertReplaced(t, db, c, "sk-or-v1-new")
	if _, _, ok := openrouter.Cached(c.ID, "sk-or-v1-old"); ok {
		t.Fatal("the old credit reading survived")
	}
}

// AC3: other providers, blank and duplicate keys, a rejected key and an
// unknown credential are refused before anything changes; the first three
// send nothing anywhere.
func TestReplaceKeyRefusals(t *testing.T) {
	ctx := context.Background()
	db := keyTestDB(t)
	f := newBLFake(t)
	c := staleCredential(t, db, provider.Boundless, "bl-old")
	glm, err := creds.InsertKey(ctx, db, provider.GLM, "zai", "", "glm-key", "", 1)
	if err != nil {
		t.Fatal(err)
	}
	custom, err := creds.InsertCustomKey(ctx, db, "host", "custom-key", "https://host.example", []creds.Model{{ID: "m"}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ReplaceKey(ctx, db, glm.ID, "bl-new"); !errors.Is(err, ErrKeyNotReplaceable) ||
		err.Error() != "replace key is only for OpenRouter and Boundless credentials" {
		t.Fatalf("GLM: %v", err)
	}
	if _, err := ReplaceKey(ctx, db, c.ID, "  "); err == nil || err.Error() != "API key is empty" {
		t.Fatalf("blank: %v", err)
	}
	if _, err := ReplaceKey(ctx, db, c.ID, "glm-key"); err == nil || err.Error() != "that API key is already in the pool" {
		t.Fatalf("duplicate: %v", err)
	}
	want := "that API key is already stored as custom host host (" + custom.ID + "); delete it first to add the key as Boundless"
	if _, err := ReplaceKey(ctx, db, c.ID, "custom-key"); err == nil || err.Error() != want {
		t.Fatalf("custom duplicate: %v", err)
	}
	if _, err := ReplaceKey(ctx, db, "cred_missing", "bl-new"); !errors.Is(err, creds.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	if n := len(f.seen()); n != 0 {
		t.Fatalf("%d requests reached Boundless for refused replacements", n)
	}
	f.set(http.StatusUnauthorized, `{"error":{"message":"expired"}}`)
	if _, err := ReplaceKey(ctx, db, c.ID, "bl-also-expired"); !errors.Is(err, boundless.ErrKeyRejected) {
		t.Fatalf("rejected: %v", err)
	}
	got, _ := creds.Get(ctx, db, c.ID)
	if got.AccessToken != "bl-old" || got.Status != creds.StatusRevoked || !strings.HasPrefix(got.ID, "cred_") {
		t.Fatalf("a refused replacement changed the row: %+v", got)
	}
}
````

Run: `go test -race -count=1 ./internal/creds/ ./internal/ingest/`
Expected: `internal/creds/replacekey_test.go:45:12: undefined: ReplaceKey` (build failed) and
`internal/ingest/boundless_test.go:89:21: undefined: ImportBoundlessKey` (build failed)

Step 2: implement

Patch `internal/creds/creds.go`:

````diff
diff --git a/internal/creds/creds.go b/internal/creds/creds.go
index f82e4a6..41e0f56 100644
--- a/internal/creds/creds.go
+++ b/internal/creds/creds.go
@@ -666,6 +666,42 @@ func MarkError(ctx context.Context, db *store.DB, id string) error {
 
 var ErrNotFound = errors.New("credential not found")
 
+// ErrDuplicateKey is ReplaceKey finding the key on another credential.
+var ErrDuplicateKey = errors.New("that API key is already stored on another credential")
+
+// ReplaceKey swaps a key credential's API key and returns it to service, in
+// one transaction: the key must not be stored on another credential, and the
+// status, cooldown, suspension and error streak are cleared. Models, label,
+// weight, counters and conversation bindings are untouched.
+func ReplaceKey(ctx context.Context, db *store.DB, id, accessToken string) error {
+	return store.Retry(ctx, func() error {
+		tx, err := db.BeginTx(ctx, nil)
+		if err != nil {
+			return err
+		}
+		defer func() { _ = tx.Rollback() }()
+		var dup int
+		if err := tx.QueryRowContext(ctx,
+			`SELECT COUNT(*) FROM credentials WHERE access_token=? AND id<>?`, accessToken, id).Scan(&dup); err != nil {
+			return err
+		}
+		if dup > 0 {
+			return ErrDuplicateKey
+		}
+		res, err := tx.ExecContext(ctx, `UPDATE credentials
+			SET access_token=?, status='active', retry_after=NULL, status_reason='', status_since=0,
+			    error_streak=0, error_streak_kind='', error_streak_since=0
+			WHERE id=?`, accessToken, id)
+		if err != nil {
+			return err
+		}
+		if n, _ := res.RowsAffected(); n == 0 {
+			return ErrNotFound
+		}
+		return tx.Commit()
+	})
+}
+
 // HasOATMarker is a sanity check for subscription OAuth tokens.
 func HasOATMarker(token string) bool {
 	return strings.Contains(token, "sk-ant-oat")
````

Create `internal/ingest/boundless.go`:

````go
package ingest

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/p4u/claude-proxy/internal/boundless"
	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/provider"
	"github.com/p4u/claude-proxy/internal/store"
)

var errNoBoundlessModels = errors.New("select at least one Boundless model")

// ImportBoundlessKey verifies a Boundless key with GET /v1/credits, which
// spends nothing, resolves the selected models against the key's
// zero-retention catalogue and stores both. warning is set for a key stored
// with no allowance or credit left.
func ImportBoundlessKey(ctx context.Context, db *store.DB, label, apiKey string, modelIDs []string, weight int) (*creds.Credential, string, error) {
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		return nil, "", errors.New("API key is empty")
	}
	if !hasNonBlank(modelIDs) {
		return nil, "", errNoBoundlessModels
	}
	if err := checkDuplicateKey(ctx, db, apiKey, provider.Boundless); err != nil {
		return nil, "", err
	}
	credits, err := boundless.CheckKey(ctx, apiKey)
	if err != nil {
		return nil, "", err
	}
	models, err := ResolveBoundlessModels(ctx, apiKey, modelIDs, nil)
	if err != nil {
		return nil, "", err
	}
	if label == "" {
		label = string(provider.Boundless)
	}
	c, err := creds.InsertKeyWithModels(ctx, db, provider.Boundless, label, apiKey, models, weight)
	if err != nil {
		return nil, "", err
	}
	return c, boundlessWarning(credits), nil
}

// boundlessWarning reports a key that can spend nothing: no plan allowance
// left and no credit, or a key budget used up.
func boundlessWarning(c boundless.Credits) string {
	noAllowance := c.Plan == nil || c.Plan.Left <= 0
	if (noAllowance && c.Balance <= 0) || (c.KeyLimit != nil && c.KeySpent >= *c.KeyLimit) {
		return "the Boundless key has no allowance or credit left; its requests fail until the plan renews or it is topped up"
	}
	return ""
}

// ResolveBoundlessModels maps selected IDs onto the key's zero-retention
// catalogue, case-insensitively, in selection order and in the catalogue's
// casing. A bare alias the catalogue dropped (glm-5.3-flash) resolves to the
// one kept ID ending in "/" + the alias. An ID in stored (the credential's
// current models) that the catalogue no longer offers keeps its stored
// metadata; any other unknown ID is refused.
func ResolveBoundlessModels(ctx context.Context, apiKey string, ids []string, stored []creds.Model) ([]creds.Model, error) {
	catalogue, err := boundless.Catalogue(ctx, apiKey)
	if err != nil {
		return nil, err
	}
	offered := make(map[string]boundless.Model, len(catalogue))
	twins := make(map[string][]boundless.Model, len(catalogue))
	for _, m := range catalogue {
		offered[strings.ToLower(m.ID)] = m
		if i := strings.LastIndexByte(m.ID, '/'); i >= 0 {
			tail := strings.ToLower(m.ID[i+1:])
			twins[tail] = append(twins[tail], m)
		}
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
		if id == "" {
			continue
		}
		m, ok := offered[low]
		if !ok && !strings.Contains(id, "/") && len(twins[low]) == 1 {
			m, ok = twins[low][0], true
		}
		switch {
		case ok:
			if !seen[strings.ToLower(m.ID)] {
				seen[strings.ToLower(m.ID)] = true
				out = append(out, creds.Model{ID: m.ID, DisplayName: m.Name, ContextWindow: m.ContextLength, MaxOutput: m.MaxOutput})
			}
		case kept[low].ID != "":
			if !seen[low] {
				seen[low] = true
				out = append(out, kept[low])
			}
		default:
			return nil, fmt.Errorf("not a Boundless zero-retention model with tool calling: %s", id)
		}
	}
	if len(out) == 0 {
		return nil, errNoBoundlessModels
	}
	return out, nil
}
````

Patch `internal/ingest/openrouter.go`:

````diff
diff --git a/internal/ingest/openrouter.go b/internal/ingest/openrouter.go
index 2dcf5a9..3603719 100644
--- a/internal/ingest/openrouter.go
+++ b/internal/ingest/openrouter.go
@@ -30,13 +30,11 @@ func ImportOpenRouterKey(ctx context.Context, db *store.DB, label, apiKey string
 		return nil, "", err
 	}
 	info, err := openrouter.CheckKey(ctx, apiKey)
-	switch {
-	case err != nil:
+	if err == nil {
+		err = usableOpenRouterKey(info)
+	}
+	if err != nil {
 		return nil, "", err
-	case info.Provisioning:
-		return nil, "", errors.New("OpenRouter provisioning keys cannot run inference")
-	case !info.ExpiresAt.IsZero() && !info.ExpiresAt.After(time.Now()):
-		return nil, "", errors.New("the OpenRouter key has expired")
 	}
 	// Without the catalogue's windows a 1M model would be advertised as 200K,
 	// so the add fails rather than storing bare IDs.
@@ -58,6 +56,26 @@ func ImportOpenRouterKey(ctx context.Context, db *store.DB, label, apiKey string
 	return c, warning, nil
 }
 
+// usableOpenRouterKey refuses keys that can never run inference.
+func usableOpenRouterKey(info openrouter.KeyInfo) error {
+	switch {
+	case info.Provisioning:
+		return errors.New("OpenRouter provisioning keys cannot run inference")
+	case !info.ExpiresAt.IsZero() && !info.ExpiresAt.After(time.Now()):
+		return errors.New("the OpenRouter key has expired")
+	}
+	return nil
+}
+
+// checkOpenRouterKey verifies a key at /key, for free, as at add time.
+func checkOpenRouterKey(ctx context.Context, apiKey string) error {
+	info, err := openrouter.CheckKey(ctx, apiKey)
+	if err != nil {
+		return err
+	}
+	return usableOpenRouterKey(info)
+}
+
 // ResolveOpenRouterModels maps selected IDs onto OpenRouter's tool-capable
 // catalogue, case-insensitively, in selection order and in the catalogue's
 // casing. An ID in stored (the credential's current models) that has left the
````

Create `internal/ingest/replacekey.go`:

````go
package ingest

import (
	"context"
	"errors"
	"strings"

	"github.com/p4u/claude-proxy/internal/boundless"
	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/openrouter"
	"github.com/p4u/claude-proxy/internal/provider"
	"github.com/p4u/claude-proxy/internal/store"
)

// ErrKeyNotReplaceable refuses Replace key for a credential whose provider
// does not store a model selection with its key.
var ErrKeyNotReplaceable = errors.New("replace key is only for OpenRouter and Boundless credentials")

// ReplaceKey gives an OpenRouter or Boundless credential a new API key, for
// a key that expired or was rotated. The key is checked for free first; the
// credential keeps its models, label, weight, counters and conversation pins,
// and returns to active. A failed check changes nothing.
func ReplaceKey(ctx context.Context, db *store.DB, id, apiKey string) (*creds.Credential, error) {
	c, err := creds.Get(ctx, db, id)
	if err != nil {
		return nil, err
	}
	p := provider.Get(c.Provider)
	if !p.SelectedModels {
		return nil, ErrKeyNotReplaceable
	}
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		return nil, errors.New("API key is empty")
	}
	// The same key again is not a duplicate of itself; creds.ReplaceKey
	// still refuses one stored on another credential.
	if apiKey != c.AccessToken {
		if err := checkDuplicateKey(ctx, db, apiKey, p.ID); err != nil {
			return nil, err
		}
	}
	switch p.ID {
	case provider.OpenRouter:
		if err := checkOpenRouterKey(ctx, apiKey); err != nil {
			return nil, err
		}
	case provider.Boundless:
		if _, err := boundless.CheckKey(ctx, apiKey); err != nil {
			return nil, err
		}
	default:
		return nil, ErrKeyNotReplaceable
	}
	if err := creds.ReplaceKey(ctx, db, id, apiKey); err != nil {
		if errors.Is(err, creds.ErrDuplicateKey) {
			return nil, errors.New("that API key is already in the pool")
		}
		return nil, err
	}
	openrouter.Forget(id)
	boundless.Forget(id)
	return creds.Get(ctx, db, id)
}
````

Patch `internal/ingest/selected.go`:

````diff
diff --git a/internal/ingest/selected.go b/internal/ingest/selected.go
index ebbca9e..9fcc35d 100644
--- a/internal/ingest/selected.go
+++ b/internal/ingest/selected.go
@@ -16,6 +16,8 @@ func ImportSelectedKey(ctx context.Context, db *store.DB, p provider.ID, label,
 	switch p {
 	case provider.OpenRouter:
 		return ImportOpenRouterKey(ctx, db, label, apiKey, modelIDs, weight)
+	case provider.Boundless:
+		return ImportBoundlessKey(ctx, db, label, apiKey, modelIDs, weight)
 	}
 	return nil, "", fmt.Errorf("%s keys are not added with a model selection", provider.Get(p).Name)
 }
@@ -27,6 +29,8 @@ func ResolveSelectedModels(ctx context.Context, c *creds.Credential, ids []strin
 	switch c.Provider {
 	case provider.OpenRouter:
 		return ResolveOpenRouterModels(ctx, ids, c.Models)
+	case provider.Boundless:
+		return ResolveBoundlessModels(ctx, c.AccessToken, ids, c.Models)
 	}
 	return nil, fmt.Errorf("%s has no model selection", provider.Get(c.Provider).Name)
 }
````

Run: `go build ./... && go vet ./... && go test -race -count=1 ./internal/creds/ ./internal/ingest/`
Expected: `ok  	…/internal/creds` and `ok  	…/internal/ingest`

Step 3: commit
`git add -- internal/creds/replacekey_test.go internal/ingest/boundless.go internal/ingest/boundless_test.go internal/ingest/replacekey.go internal/ingest/replacekey_test.go && git commit -m "feat(ingest): boundless key import and replace key" -- internal/creds/creds.go internal/creds/replacekey_test.go internal/ingest/openrouter.go internal/ingest/selected.go internal/ingest/boundless.go internal/ingest/boundless_test.go internal/ingest/replacekey.go internal/ingest/replacekey_test.go`

Interfaces this task provides to later tasks:
- `var creds.ErrDuplicateKey`; `func creds.ReplaceKey(ctx context.Context, db *store.DB, id, accessToken string) error`
- `func ingest.ImportBoundlessKey(ctx context.Context, db *store.DB, label, apiKey string, modelIDs []string, weight int) (*creds.Credential, string, error)`
- `func ingest.ResolveBoundlessModels(ctx context.Context, apiKey string, ids []string, stored []creds.Model) ([]creds.Model, error)`
- `var ingest.ErrKeyNotReplaceable` ("replace key is only for OpenRouter and Boundless credentials")
- `func ingest.ReplaceKey(ctx context.Context, db *store.DB, id, apiKey string) (*creds.Credential, error)`
- `ImportSelectedKey` / `ResolveSelectedModels` now have a Boundless case

### Task 6: proxy: Boundless catalogue, routing, selection, capture, 402

Model: opus   Repo: /home/p4u/claude-proxy   Files: internal/proxy/selected.go, internal/proxy/boundless_test.go (new), internal/pool/boundless_test.go (new)

Goal: prove the flags give Boundless the OpenRouter behaviour on both surfaces, that nothing is captured, and add the
`boundless.Forget` case of the 402 credit drop (AC4, AC5). Every test but the credit drop passes before Step 2.

Step 1: write the failing test

Create `internal/pool/boundless_test.go`:

````go
package pool

import (
	"context"
	"testing"
	"time"

	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/provider"
)

// AC5: a pin on a limited Boundless key moves to an active Boundless key,
// never to another provider's credential; with no active key it stays.
func TestLimitedBoundlessPinMoves(t *testing.T) {
	db, _ := setup(t)
	ctx := context.Background()
	var keys []*creds.Credential
	for _, k := range []string{"bl-a", "bl-b"} {
		c, err := creds.InsertKeyWithModels(ctx, db, provider.Boundless, k, k, []creds.Model{{ID: "x"}}, 1)
		if err != nil {
			t.Fatal(err)
		}
		keys = append(keys, c)
	}
	openRouterKeys(t, db, "sk-or-v1-a")
	a, b := keys[0], keys[1]
	p := New(db)
	now := time.Now()
	bindRow(t, db, KeyScoped("moves", provider.Boundless, ""), a.ID, now)
	if err := creds.MarkLimited(ctx, db, a.ID, now.Add(10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	acquire := func(conv string) *Lease {
		l, err := p.AcquireScoped(ctx, conv, provider.Boundless, "", nil, RequestOptions{})
		if err != nil {
			t.Fatal(err)
		}
		l.Release(false)
		return l
	}
	if l := acquire("moves"); l.Credential.ID != b.ID || !l.IsNew || boundTo(t, db, "boundless:moves") != b.ID {
		t.Fatalf("limited pin: %+v", l)
	}
	if err := creds.MarkLimited(ctx, db, b.ID, now.Add(10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		if l := acquire("moves"); l.Credential.ID != b.ID || l.IsNew {
			t.Fatalf("no active Boundless key: moved to %+v", l.Credential)
		}
	}
}
````

Create `internal/proxy/boundless_test.go`:

````go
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
	"testing"
	"time"

	"github.com/p4u/claude-proxy/internal/boundless"
	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/pool"
	"github.com/p4u/claude-proxy/internal/provider"
	"github.com/p4u/claude-proxy/internal/store"
	"github.com/p4u/claude-proxy/internal/usertoken"
)

// hostTransport sends requests for the listed hosts to a test server and
// records them; any other host fails the request.
type hostTransport struct {
	hosts  map[string]bool
	target *url.URL
	up     *orUpstream
}

func (t *hostTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if !t.hosts[req.URL.Host] || req.URL.Scheme != "https" {
		return nil, fmt.Errorf("request left the test hosts: %s", req.URL)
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

// blSetup builds a handler whose Boundless (and Z.AI) traffic reaches upstream.
func blSetup(t *testing.T, upstream http.HandlerFunc) (*Handler, *store.DB, *orUpstream) {
	t.Helper()
	srv := httptest.NewServer(upstream)
	t.Cleanup(srv.Close)
	db, err := store.Open(filepath.Join(t.TempDir(), "bl.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	h := New(db, pool.New(db), creds.NewRefresher(db), slog.New(slog.NewTextHandler(io.Discard, nil)))
	target, _ := url.Parse(srv.URL)
	up := &orUpstream{}
	h.client = &http.Client{Transport: &hostTransport{
		hosts: map[string]bool{"api.inference.boundless.network": true, "api.z.ai": true}, target: target, up: up}}
	return h, db, up
}

func blKey(t *testing.T, db *store.DB, key string, models ...creds.Model) *creds.Credential {
	t.Helper()
	c, err := creds.InsertKeyWithModels(context.Background(), db, provider.Boundless, key, key, models, 1)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

var (
	blKimi  = creds.Model{ID: "moonshotai/kimi-k3.1-pro", DisplayName: "moonshotai/kimi-k3.1-pro", ContextWindow: 1048576}
	blFlash = creds.Model{ID: "z-ai/glm-5.3-flash", DisplayName: "z-ai/glm-5.3-flash", ContextWindow: 202752}
	blNoCtx = creds.Model{ID: "solo-model", DisplayName: "solo-model"}
)

// serveBL answers Messages, Chat Completions and count_tokens.
func serveBL(w http.ResponseWriter, r *http.Request) {
	switch {
	case strings.HasSuffix(r.URL.Path, "/chat/completions"):
		serveORChat(w, r)
	case strings.HasSuffix(r.URL.Path, "/count_tokens"):
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"input_tokens":7}`)
	default:
		serveORMessage(w, r)
	}
}

// AC4: the selection is advertised as claude-boundless-<id> with its window,
// a [1m] row at ≥1M and none when the window is unknown; on /openai/v1 as
// boundless/<id>. Nothing reaches Boundless.
func TestBoundlessCatalogue(t *testing.T) {
	h, db, up := blSetup(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("catalogue reached upstream: %s", r.URL)
	})
	blKey(t, db, "bl-a", blKimi, blFlash)
	blKey(t, db, "bl-b", blNoCtx)
	got := catalogueRows(t, h)
	want := map[string]catalogueRow{
		"claude-boundless-moonshotai/kimi-k3.1-pro":     {DisplayName: "moonshotai/kimi-k3.1-pro (Boundless)", MaxInputTokens: 1048576},
		"claude-boundless-moonshotai/kimi-k3.1-pro[1m]": {DisplayName: "moonshotai/kimi-k3.1-pro (1M context) (Boundless)", MaxInputTokens: 1048576},
		"claude-boundless-z-ai/glm-5.3-flash":           {DisplayName: "z-ai/glm-5.3-flash (Boundless)", MaxInputTokens: 202752},
		"claude-boundless-solo-model":                   {DisplayName: "solo-model (Boundless)"},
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

	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, OpenAIBasePath+"/models", nil))
	var env struct {
		Data []struct {
			ID      string `json:"id"`
			OwnedBy string `json:"owned_by"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, m := range env.Data {
		if m.OwnedBy != "boundless" {
			t.Errorf("%s owned by %q", m.ID, m.OwnedBy)
		}
		ids = append(ids, m.ID)
	}
	if strings.Join(ids, ",") != "boundless/moonshotai/kimi-k3.1-pro,boundless/solo-model,boundless/z-ai/glm-5.3-flash" {
		t.Fatalf("openai models = %v", ids)
	}
	if n := len(up.requests()); n != 0 {
		t.Fatalf("%d upstream requests", n)
	}
}

// AC4: selected models reach the inference API with the key as a Bearer and
// the native name ([1m] stripped), on Messages, count_tokens and Chat
// Completions; unselected ones get the local 404 on every surface.
func TestBoundlessForwardingAndSelection(t *testing.T) {
	h, db, up := blSetup(t, serveBL)
	blKey(t, db, "bl-a", blKimi, blFlash)

	msg := func(model string) string {
		return `{"model":"` + model + `","max_tokens":8,"messages":[{"role":"user","content":"hi"}]}`
	}
	for _, tc := range []struct{ path, model string }{
		{"/v1/messages", "claude-boundless-moonshotai/kimi-k3.1-pro[1m]"},
		{"/v1/messages/count_tokens", "claude-boundless-z-ai/glm-5.3-flash"},
		{OpenAIBasePath + "/chat/completions", "boundless/z-ai/glm-5.3-flash"},
	} {
		if w := orPost(h, tc.path, msg(tc.model), nil); w.Code != http.StatusOK {
			t.Fatalf("%s %s = %d %s", tc.path, tc.model, w.Code, w.Body.String())
		}
	}
	reqs := up.requests()
	if len(reqs) != 3 {
		t.Fatalf("upstream requests = %+v", reqs)
	}
	for i, want := range []struct{ url, model string }{
		{"https://api.inference.boundless.network/v1/messages", "moonshotai/kimi-k3.1-pro"},
		{"https://api.inference.boundless.network/v1/messages/count_tokens", "z-ai/glm-5.3-flash"},
		{"https://api.inference.boundless.network/v1/chat/completions", "z-ai/glm-5.3-flash"},
	} {
		if reqs[i].URL != want.url || reqs[i].Auth != "Bearer bl-a" || reqs[i].Model != want.model {
			t.Errorf("request %d = %+v, want %s %s", i, reqs[i], want.url, want.model)
		}
	}

	for _, tc := range []struct{ path, model, kind string }{
		{"/v1/messages", "claude-boundless-claude-fable-5.2", "not_found_error"},
		{"/v1/messages/count_tokens", "claude-boundless-other/model", "not_found_error"},
		{OpenAIBasePath + "/chat/completions", "boundless/claude-fable-5.2", "model_not_found"},
		{OpenAIBasePath + "/chat/completions", "claude-boundless-other/model", "model_not_found"},
	} {
		w := orPost(h, tc.path, msg(tc.model), nil)
		var e struct {
			Error struct {
				Type, Code, Message string
			} `json:"error"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &e)
		kind := e.Error.Type
		if strings.HasPrefix(tc.path, OpenAIBasePath) {
			kind = e.Error.Code
		}
		if w.Code != http.StatusNotFound || w.Header().Get("X-Router-Reason") != "model-not-selected" || kind != tc.kind ||
			e.Error.Message != "proxy: model "+tc.model+" is not selected on any Boundless key" {
			t.Errorf("%s %s = %d %s", tc.path, tc.model, w.Code, w.Body.String())
		}
	}
	if n := len(up.requests()); n != 3 {
		t.Fatalf("an unselected model reached Boundless (%d requests)", n)
	}
	var conv string
	if err := db.QueryRow(`SELECT conv_id FROM request_log WHERE path='/v1/messages' AND status_code=200`).Scan(&conv); err != nil ||
		!strings.HasPrefix(conv, "boundless:") {
		t.Fatalf("conv_id = %q (%v)", conv, err)
	}
}

// AC4: a Boundless request is never captured, even for a user opted into
// full capture, while a GLM request in the same test is.
func TestBoundlessNeverCaptured(t *testing.T) {
	h, db, _ := blSetup(t, serveBL)
	h.PromptRetentionDays = 7
	blKey(t, db, "bl-a", blFlash)
	if _, err := creds.InsertKey(context.Background(), db, provider.GLM, "zai", "", "glm-key", "", 1); err != nil {
		t.Fatal(err)
	}
	user := fullCaptureUser(t, db, "alice")
	postAs(t, h, user, `{"model":"claude-boundless-z-ai/glm-5.3-flash","max_tokens":8,"messages":[{"role":"user","content":"boundless secret"}]}`)
	postAs(t, h, user, `{"model":"glm-4.7","max_tokens":8,"messages":[{"role":"user","content":"glm prompt"}]}`)
	for _, table := range []string{"prompt_log", "conversation_message"} {
		var bl, glm int
		if err := db.QueryRow(`SELECT COUNT(*) FROM ` + table + ` WHERE conv_id LIKE 'boundless:%'`).Scan(&bl); err != nil {
			t.Fatal(err)
		}
		if err := db.QueryRow(`SELECT COUNT(*) FROM ` + table + ` WHERE conv_id LIKE 'glm:%'`).Scan(&glm); err != nil {
			t.Fatal(err)
		}
		if bl != 0 || glm == 0 {
			t.Errorf("%s: %d Boundless rows, %d GLM rows; want 0 and some", table, bl, glm)
		}
	}
	var logged int
	if err := db.QueryRow(`SELECT COUNT(*) FROM request_log WHERE conv_id LIKE 'boundless:%' AND output_tokens=2`).Scan(&logged); err != nil || logged != 1 {
		t.Fatalf("request_log Boundless rows = %d (%v); metadata and tokens are still metered", logged, err)
	}
}

const blBudget = `{"error":{"type":"budget_exceeded","code":"credits_exhausted","message":"Credits exhausted"}}`

// AC5: a 402 is relayed unchanged and rests the key for ten minutes, drops
// its credit reading and never suspends it; the pin then moves to another
// active Boundless key.
func TestBoundlessOutOfCredit(t *testing.T) {
	h, db, up := blSetup(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer bl-a" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusPaymentRequired)
			fmt.Fprint(w, blBudget)
			return
		}
		serveBL(w, r)
	})
	h.Suspend = creds.SuspendPolicy{After: 2}
	ctx := context.Background()
	a := blKey(t, db, "bl-a", blFlash)
	creditSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `{"balance":1}`) }))
	t.Cleanup(creditSrv.Close)
	t.Cleanup(boundless.SetBaseURLForTest(creditSrv.URL))
	if _, _, ok := boundless.Credit(ctx, a.ID, "bl-a"); !ok {
		t.Fatal("credit not primed")
	}

	msg := `{"model":"claude-boundless-z-ai/glm-5.3-flash","max_tokens":8,"messages":[{"role":"user","content":"hi"}]}`
	conv := map[string]string{"X-Router-Conversation-ID": "conv-1"}
	for i := range 4 {
		w := orPost(h, "/v1/messages", msg, conv)
		if w.Code != http.StatusPaymentRequired || w.Body.String() != blBudget || w.Header().Get("Retry-After") != "" {
			t.Fatalf("402 relay %d = %d %q Retry-After=%q", i+1, w.Code, w.Body.String(), w.Header().Get("Retry-After"))
		}
	}
	c, err := creds.Get(ctx, db, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if c.Status != creds.StatusLimited || c.RetryAfter == nil || c.ErrorCount != 4 {
		t.Fatalf("after four 402s: %+v", c)
	}
	if left := time.Until(*c.RetryAfter); left < 9*time.Minute || left > 10*time.Minute+5*time.Second {
		t.Fatalf("retry_after in %v, want about 10 minutes", left)
	}
	if _, _, ok := boundless.Cached(a.ID, "bl-a"); ok {
		t.Fatal("the credit reading survived the 402")
	}

	b := blKey(t, db, "bl-b", blFlash)
	if w := orPost(h, "/v1/messages", msg, conv); w.Code != http.StatusOK {
		t.Fatalf("after a second key = %d %s", w.Code, w.Body.String())
	}
	if reqs := up.requests(); reqs[len(reqs)-1].Auth != "Bearer bl-b" {
		t.Fatalf("last request used %q", reqs[len(reqs)-1].Auth)
	}
	var pinned string
	if err := db.QueryRow(`SELECT credential_id FROM conversations WHERE id='boundless:conv-1'`).Scan(&pinned); err != nil || pinned != b.ID {
		t.Fatalf("conv-1 pinned to %q (%v), want %s", pinned, err, b.ID)
	}
}

// AC5: a 403 (model not in the plan, region) is booked once and never
// suspends; a 429-limited pin moves to another active key.
func TestBoundless403And429(t *testing.T) {
	h, db, up := blSetup(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("Authorization") {
		case "Bearer bl-denied":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, `{"type":"error","error":{"type":"permission_error","message":"model_not_allowed"}}`)
		case "Bearer bl-busy":
			w.Header().Set("Retry-After", "30")
			w.WriteHeader(http.StatusTooManyRequests)
			fmt.Fprint(w, `{"error":{"code":"rate_limited"}}`)
		default:
			serveBL(w, r)
		}
	})
	h.Suspend = creds.SuspendPolicy{After: 2}
	ctx := context.Background()
	denied := blKey(t, db, "bl-denied", blFlash)
	msg := `{"model":"claude-boundless-z-ai/glm-5.3-flash","max_tokens":8,"messages":[{"role":"user","content":"hi"}]}`
	for i := range 4 {
		if w := orPost(h, "/v1/messages", msg, map[string]string{"X-Router-Conversation-ID": "conv-d"}); w.Code != http.StatusForbidden {
			t.Fatalf("request %d: %d", i+1, w.Code)
		}
	}
	if c, _ := creds.Get(ctx, db, denied.ID); c.Status != creds.StatusActive || c.ErrorCount != 4 {
		t.Fatalf("after four 403s: status %q, errors %d; want active with 4", c.Status, c.ErrorCount)
	}
	if err := creds.SetStatus(ctx, db, denied.ID, creds.StatusDisabled); err != nil {
		t.Fatal(err)
	}

	busy := blKey(t, db, "bl-busy", blFlash)
	conv := map[string]string{"X-Router-Conversation-ID": "conv-r"}
	if w := orPost(h, "/v1/messages", msg, conv); w.Code != http.StatusTooManyRequests {
		t.Fatalf("429 relay = %d", w.Code)
	}
	if c, _ := creds.Get(ctx, db, busy.ID); c.Status != creds.StatusLimited {
		t.Fatalf("after a 429: %+v", c)
	}
	ok := blKey(t, db, "bl-ok", blFlash)
	if w := orPost(h, "/v1/messages", msg, conv); w.Code != http.StatusOK {
		t.Fatalf("after a 429 = %d %s", w.Code, w.Body.String())
	}
	if reqs := up.requests(); reqs[len(reqs)-1].Auth != "Bearer bl-ok" {
		t.Fatalf("last request used %q", reqs[len(reqs)-1].Auth)
	}
	var pinned string
	if err := db.QueryRow(`SELECT credential_id FROM conversations WHERE id='boundless:conv-r'`).Scan(&pinned); err != nil || pinned != ok.ID {
		t.Fatalf("conv-r pinned to %q (%v), want %s", pinned, err, ok.ID)
	}
}

// A user over their cap still gets the selection 404 first.
func TestBoundlessUnselectedBeforeUserLimit(t *testing.T) {
	h, db, _ := blSetup(t, serveBL)
	blKey(t, db, "bl-a", blFlash)
	user := mkUser(t, db, "bob", 10, 3600)
	addUsageRow(t, db, user.ID, time.Now().Add(-time.Minute), 0, 100)
	req := httptest.NewRequest(http.MethodPost, "/v1/messages",
		strings.NewReader(`{"model":"claude-boundless-nope","max_tokens":8,"messages":[{"role":"user","content":"hi"}]}`))
	req = req.WithContext(usertoken.WithIdentity(req.Context(), identityFor(user)))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("status %d %s", w.Code, w.Body.String())
	}
}
````

Run: `go test -race -count=1 ./internal/proxy/ ./internal/pool/`
Expected: `--- FAIL: TestBoundlessOutOfCredit` with `boundless_test.go:289: the credit reading survived the 402`
(internal/pool `ok`)

Step 2: implement

Patch `internal/proxy/selected.go`:

````diff
diff --git a/internal/proxy/selected.go b/internal/proxy/selected.go
index a4cc4df..4fe252b 100644
--- a/internal/proxy/selected.go
+++ b/internal/proxy/selected.go
@@ -6,6 +6,7 @@ import (
 	"strings"
 	"time"
 
+	"github.com/p4u/claude-proxy/internal/boundless"
 	"github.com/p4u/claude-proxy/internal/creds"
 	"github.com/p4u/claude-proxy/internal/openrouter"
 	"github.com/p4u/claude-proxy/internal/provider"
@@ -41,6 +42,8 @@ func forgetCredit(p provider.ID, credID string) {
 	switch p {
 	case provider.OpenRouter:
 		openrouter.Forget(credID)
+	case provider.Boundless:
+		boundless.Forget(credID)
 	}
 }
 
````

Run: `go build ./... && go vet ./... && go test -race -count=1 ./internal/proxy/ ./internal/pool/`
Expected: `ok  	…/internal/proxy` and `ok  	…/internal/pool`

Step 3: commit
`git add -- internal/proxy/boundless_test.go internal/pool/boundless_test.go && git commit -m "feat(proxy): serve boundless keys" -- internal/proxy/selected.go internal/proxy/boundless_test.go internal/pool/boundless_test.go`

Interfaces this task provides to later tasks: `forgetCredit` has a Boundless case; test helpers `hostTransport`,
`blSetup(t, upstream) (*Handler, *store.DB, *orUpstream)`, `blKey(t, db, key, models...) *creds.Credential`, `serveBL`.

### Task 7: TUI: stop guessing MiMo for a bare sk- key; boundless k flow

Model: sonnet   Repo: /home/p4u/claude-proxy   Files: internal/tui/update.go, internal/tui/openrouter_test.go, internal/tui/boundless_test.go (new)

Goal: with the provider blank, `sk-or-` → OpenRouter, `tp-` → MiMo, other `sk-` refused with nothing sent, no prefix →
GLM; `boundless` accepted and asks for model IDs (AC8 TUI part, Goal 10). The `openrouter_test.go` edit is the conflict
noted in the header.

Step 1: write the failing test

Create `internal/tui/boundless_test.go`:

````go
package tui

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/p4u/claude-proxy/internal/boundless"
	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/openrouter"
	"github.com/p4u/claude-proxy/internal/provider"
	"github.com/p4u/claude-proxy/internal/store"
)

func tuiModel(t *testing.T) *model {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	m := &model{db: db, refresher: creds.NewRefresher(db)}
	m.initTables()
	return m
}

// AC8: a bare sk- key could be MiMo or Boundless, so with the provider left
// blank it is refused before anything is sent anywhere; tp- still infers
// MiMo and no prefix infers GLM.
func TestTUIKeyDetection(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusTeapot)
	}))
	defer srv.Close()
	defer openrouter.SetBaseURLForTest(srv.URL + "/api")()
	defer boundless.SetBaseURLForTest(srv.URL)()
	m := tuiModel(t)

	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("k")})
	if m.input.Prompt != "Provider [glm|mimo|privatemode|openrouter|boundless] (blank = detect from key): " {
		t.Fatalf("provider prompt = %q", m.input.Prompt)
	}
	enter(m, "")
	if cmd := enter(m, "sk-test"); cmd != nil {
		t.Fatal("a bare sk- key started a command")
	}
	if m.status != "this key could be MiMo or Boundless; name the provider" || !m.isErr ||
		m.inputKind != inputNone || m.pendingJSON != "" || m.pendingProvider != "" {
		t.Fatalf("after sk-test: status %q kind %v provider %q", m.status, m.inputKind, m.pendingProvider)
	}

	for key, want := range map[string]provider.ID{"tp-test": provider.MiMo, "zai.key": provider.GLM} {
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("k")})
		enter(m, "")
		enter(m, key)
		if m.inputKind != inputAPIKeyEndpoint || m.pendingProvider != want {
			t.Fatalf("%s: kind %v provider %q", key, m.inputKind, m.pendingProvider)
		}
		m.resetInput()
	}
	// Naming the provider still lets an sk- key through to its own flow.
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("k")})
	enter(m, "mimo")
	enter(m, "sk-mimo-key")
	if m.inputKind != inputAPIKeyEndpoint || m.pendingProvider != provider.MiMo {
		t.Fatalf("named mimo: kind %v provider %q", m.inputKind, m.pendingProvider)
	}
	if hits.Load() != 0 {
		t.Fatalf("%d requests left the TUI", hits.Load())
	}
}

// AC8: k with the provider named boundless asks for model IDs, not an
// endpoint, and stores the key with its selection.
func TestAddBoundlessKeyFlow(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/credits":
			fmt.Fprint(w, `{"balance":0,"plan":{"name":"Pro","allowance":100,"left":0}}`)
		case "/v1/model/info":
			fmt.Fprint(w, `{"data":[{"model_name":"z-ai/glm-5.3-flash","model_info":{"data_retention":"zdr","supports_function_calling":true,"max_input_tokens":202752}}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	defer boundless.SetBaseURLForTest(srv.URL)()
	m := tuiModel(t)

	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("k")})
	enter(m, "Boundless")
	enter(m, "sk-bl-test")
	if m.inputKind != inputAPIKeyModels || m.pendingProvider != provider.Boundless ||
		m.input.Prompt != "Boundless model IDs, comma-separated (see creds boundless-models): " {
		t.Fatalf("after the key: kind %v provider %q prompt %q", m.inputKind, m.pendingProvider, m.input.Prompt)
	}
	enter(m, "glm-5.3-flash")
	cmd := enter(m, "")
	if cmd == nil {
		t.Fatal("the label step returned no command")
	}
	done, ok := cmd().(actionDoneMsg)
	if !ok || done.err != nil || !strings.Contains(done.msg, "1 models") || !strings.Contains(done.msg, "warning: the Boundless key has no allowance") {
		t.Fatalf("add: %+v", done)
	}
	list, err := creds.List(context.Background(), m.db)
	if err != nil || len(list) != 1 || list[0].Provider != provider.Boundless || list[0].Label != "boundless" ||
		list[0].Models[0].ID != "z-ai/glm-5.3-flash" {
		t.Fatalf("stored %+v (%v)", list, err)
	}
}
````

Patch `internal/tui/openrouter_test.go`:

````diff
diff --git a/internal/tui/openrouter_test.go b/internal/tui/openrouter_test.go
index 9df5e72..94ae80d 100644
--- a/internal/tui/openrouter_test.go
+++ b/internal/tui/openrouter_test.go
@@ -84,11 +84,11 @@ func TestAddOpenRouterKeyFlow(t *testing.T) {
 		t.Fatalf("char limit left at %d", m.input.CharLimit)
 	}
 
-	// Other sk- keys still infer MiMo and get the endpoint prompt.
+	// tp- keys still infer MiMo and get the endpoint prompt.
 	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("k")})
 	enter(m, "")
-	enter(m, "sk-mimo-key")
+	enter(m, "tp-mimo-key")
 	if m.inputKind != inputAPIKeyEndpoint || m.pendingProvider != provider.MiMo {
-		t.Fatalf("sk- key: kind %v provider %q", m.inputKind, m.pendingProvider)
+		t.Fatalf("tp- key: kind %v provider %q", m.inputKind, m.pendingProvider)
 	}
 }
````

Run: `go test -race -count=1 ./internal/tui/`
Expected: `boundless_test.go:50: provider prompt = "Provider [glm|mimo|privatemode|openrouter] (blank = detect from key): "`
and `boundless_test.go:104: after the key: kind 0 provider "" …` (`--- FAIL: TestTUIKeyDetection`, `--- FAIL: TestAddBoundlessKeyFlow`)

Step 2: implement

Patch `internal/tui/update.go`:

````diff
diff --git a/internal/tui/update.go b/internal/tui/update.go
index deb0b55..c7d0a48 100644
--- a/internal/tui/update.go
+++ b/internal/tui/update.go
@@ -174,9 +174,9 @@ func (m *model) handleCredKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
 	case "p": // import a new credential by pasting JSON
 		m.startPaste()
 		return m, nil
-	case "k": // add a static API-key credential (GLM / MiMo / Privatemode / OpenRouter)
+	case "k": // add a static API-key credential (GLM / MiMo / Privatemode / OpenRouter / Boundless)
 		m.pendingProvider = ""
-		m.startInput(inputAPIKeyProvider, "Provider [glm|mimo|privatemode|openrouter] (blank = detect from key): ", "")
+		m.startInput(inputAPIKeyProvider, "Provider [glm|mimo|privatemode|openrouter|boundless] (blank = detect from key): ", "")
 		return m, nil
 	}
 
@@ -335,11 +335,11 @@ func (m *model) submitInput() (tea.Model, tea.Cmd) {
 		return m, m.importCred(file, label)
 	case inputAPIKeyProvider:
 		switch p := provider.ID(strings.ToLower(val)); p {
-		case "", provider.GLM, provider.MiMo, provider.Privatemode, provider.OpenRouter:
+		case "", provider.GLM, provider.MiMo, provider.Privatemode, provider.OpenRouter, provider.Boundless:
 			m.pendingProvider = p
 		default:
 			m.resetInput()
-			m.status, m.isErr = "unknown provider "+val+" — use glm, mimo, privatemode or openrouter", true
+			m.status, m.isErr = "unknown provider "+val+" — use glm, mimo, privatemode, openrouter or boundless", true
 			return m, nil
 		}
 		m.startInput(inputAPIKey, "API key: ", "")
@@ -353,14 +353,19 @@ func (m *model) submitInput() (tea.Model, tea.Cmd) {
 		p := m.pendingProvider
 		if p == "" {
 			// Inferred from the key's own prefix: OpenRouter keys start with
-			// "sk-or-", MiMo Token Plan keys with "tp-" or "sk-", Z.AI keys
-			// with neither. Privatemode keys carry no marker, so they must be
-			// named in the previous step.
+			// "sk-or-", MiMo Token Plan keys with "tp-", Z.AI keys with no
+			// prefix. A bare "sk-" key may be MiMo's or Boundless's, and MiMo
+			// verifies a key by sending it to Xiaomi, so it is refused here
+			// rather than guessed. Privatemode keys carry no marker either.
 			switch {
 			case strings.HasPrefix(val, "sk-or-"):
 				p = provider.OpenRouter
-			case strings.HasPrefix(val, "tp-") || strings.HasPrefix(val, "sk-"):
+			case strings.HasPrefix(val, "tp-"):
 				p = provider.MiMo
+			case strings.HasPrefix(val, "sk-"):
+				m.resetInput()
+				m.status, m.isErr = "this key could be MiMo or Boundless; name the provider", true
+				return m, nil
 			default:
 				p = provider.GLM
 			}
````

Run: `go build ./... && go vet ./... && go test -race -count=1 ./internal/tui/`
Expected: `ok  	github.com/p4u/claude-proxy/internal/tui`

Step 3: commit
`git add -- internal/tui/boundless_test.go && git commit -m "fix(tui): refuse to guess the provider of a bare sk- key" -- internal/tui/update.go internal/tui/openrouter_test.go internal/tui/boundless_test.go`

Interfaces this task provides to later tasks: TUI prompt "Provider [glm|mimo|privatemode|openrouter|boundless] (blank =
detect from key): "; refusal text "this key could be MiMo or Boundless; name the provider".

### Task 8: web API: Boundless catalogue route, Replace key, boundless_credit

Model: opus   Repo: /home/p4u/claude-proxy   Files: internal/webui/webui.go, internal/webui/creds.go, internal/webui/usage.go, internal/webui/openrouter.go, internal/webui/boundless.go (new), internal/webui/boundless_test.go (new)

Goal: `POST /api/boundless/models`, `POST /api/credentials/{id}/key`, and `boundless_credit` read concurrently with
OpenRouter's credit under the one 2 s budget; keys and model edits for Boundless already flow through Task 2/5 (AC6).

Step 1: write the failing test

Create `internal/webui/boundless_test.go`:

````go
package webui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/p4u/claude-proxy/internal/boundless"
	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/provider"
)

const webBLCatalogue = `{"data":[
 {"model_name":"z-ai/glm-5.3-flash","model_info":{"data_retention":"zdr","supports_function_calling":true,"max_input_tokens":202752,"input_cost_per_token":0.0000004}},
 {"model_name":"glm-5.3-flash","model_info":{"data_retention":"zdr","supports_function_calling":true,"max_input_tokens":202752}},
 {"model_name":"moonshotai/kimi-k3.1-pro","model_info":{"data_retention":"zdr","supports_function_calling":true,"max_input_tokens":1048576}},
 {"model_name":"claude-fable-5.2","model_info":{"data_retention":"non-zdr","supports_function_calling":true}}]}`

// webBLFake is a test Boundless. credits maps an API key to its /v1/credits
// body (unknown keys get 401); slow keys answer after delay; down makes the
// catalogue fail. hits counts every request.
type webBLFake struct {
	mu      sync.Mutex
	credits map[string]string
	slow    map[string]time.Duration
	auth    []string
	down    atomic.Bool
	hits    atomic.Int32
}

func newWebBLFake(t *testing.T) *webBLFake {
	t.Helper()
	f := &webBLFake{credits: map[string]string{}, slow: map[string]time.Duration{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.hits.Add(1)
		key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		f.mu.Lock()
		f.auth = append(f.auth, key)
		body, known := f.credits[key]
		delay := f.slow[key]
		f.mu.Unlock()
		time.Sleep(delay)
		if !known {
			http.Error(w, `{"error":{"message":"invalid key"}}`, http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/v1/credits":
			fmt.Fprint(w, body)
		case "/v1/model/info":
			if f.down.Load() {
				http.Error(w, "down", http.StatusServiceUnavailable)
				return
			}
			fmt.Fprint(w, webBLCatalogue)
		default:
			t.Errorf("unexpected Boundless request %s", r.URL.Path)
		}
	}))
	restore := boundless.SetBaseURLForTest(srv.URL)
	t.Cleanup(func() { restore(); srv.Close() })
	return f
}

func (f *webBLFake) key(k, credits string) {
	f.mu.Lock()
	f.credits[k] = credits
	f.mu.Unlock()
}

// AC6: POST /api/boundless/models takes exactly one of api_key and
// credential_id; a credential must be Boundless before anything is sent.
func TestBoundlessModelsEndpoint(t *testing.T) {
	f := newWebBLFake(t)
	f.key("bl-test-key", `{"balance":1}`)
	f.key("bl-stored-key", `{"balance":1}`)
	db, h := newTestServer(t)
	cookie := loginCookie(t, h)
	ctx := context.Background()
	bl, err := creds.InsertKeyWithModels(ctx, db, provider.Boundless, "bl", "bl-stored-key", []creds.Model{{ID: "z-ai/glm-5.3-flash"}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	glm, err := creds.InsertKey(ctx, db, provider.GLM, "zai", "", "glm-key", "", 1)
	if err != nil {
		t.Fatal(err)
	}
	or, err := creds.InsertKeyWithModels(ctx, db, provider.OpenRouter, "or", "sk-or-v1-key", []creds.Model{{ID: "x"}}, 1)
	if err != nil {
		t.Fatal(err)
	}

	w := do(t, h, http.MethodPost, "/api/boundless/models", `{"api_key":"  bl-test-key "}`, cookie)
	var got []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK {
		t.Fatalf("key form = %d %s", w.Code, w.Body.String())
	}
	if len(got) != 2 || got[0]["id"] != "moonshotai/kimi-k3.1-pro" || got[0]["context_length"] != float64(1048576) ||
		got[1]["id"] != "z-ai/glm-5.3-flash" || got[1]["name"] != "z-ai/glm-5.3-flash" || got[1]["prompt_usd_per_mtok"] != 0.4 {
		t.Fatalf("models = %s", w.Body.String())
	}
	if strings.Contains(w.Body.String(), "bl-test-key") {
		t.Fatal("the response echoed the key")
	}
	w = do(t, h, http.MethodPost, "/api/boundless/models", `{"credential_id":"`+bl.ID+`"}`, cookie)
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "bl-stored-key") {
		t.Fatalf("credential form = %d %s", w.Code, w.Body.String())
	}
	f.mu.Lock()
	last := f.auth[len(f.auth)-1]
	f.mu.Unlock()
	if last != "bl-stored-key" {
		t.Fatalf("credential form sent %q", last)
	}

	before := f.hits.Load()
	for body, want := range map[string]struct {
		code int
		msg  string
	}{
		`{"credential_id":"` + glm.ID + `"}`:                        {http.StatusBadRequest, "not a Boundless credential"},
		`{"credential_id":"` + or.ID + `"}`:                         {http.StatusBadRequest, "not a Boundless credential"},
		`{"credential_id":"cred_missing"}`:                          {http.StatusNotFound, "credential not found"},
		`{"api_key":"bl-test-key","credential_id":"` + bl.ID + `"}`: {http.StatusBadRequest, "send exactly one of api_key and credential_id"},
		`{}`:                {http.StatusBadRequest, "send exactly one of api_key and credential_id"},
		`{"api_key":"   "}`: {http.StatusBadRequest, "send exactly one of api_key and credential_id"},
	} {
		w := do(t, h, http.MethodPost, "/api/boundless/models", body, cookie)
		if w.Code != want.code || !strings.Contains(w.Body.String(), want.msg) {
			t.Errorf("%s = %d %s", body, w.Code, w.Body.String())
		}
	}
	if f.hits.Load() != before {
		t.Fatalf("%d requests reached Boundless for refused calls", f.hits.Load()-before)
	}

	w = do(t, h, http.MethodPost, "/api/boundless/models", `{"api_key":"bl-unknown-key"}`, cookie)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "Boundless rejected the API key") ||
		strings.Contains(w.Body.String(), "bl-unknown-key") {
		t.Fatalf("rejected key = %d %s", w.Code, w.Body.String())
	}
	f.key("bl-other-key", `{"balance":1}`)
	f.down.Store(true)
	if w := do(t, h, http.MethodPost, "/api/boundless/models", `{"api_key":"bl-other-key"}`, cookie); w.Code != http.StatusBadGateway {
		t.Fatalf("catalogue down = %d %s", w.Code, w.Body.String())
	}
	if w := do(t, h, http.MethodPost, "/api/boundless/models", `{"api_key":"bl-test-key"}`, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated = %d", w.Code)
	}
	if w := do(t, h, http.MethodGet, "/api/boundless/models", "", cookie); w.Code != http.StatusNotFound {
		t.Fatalf("GET = %d", w.Code)
	}
}

// AC6: keys are added with their models; the endpoint is fixed.
func TestAddBoundlessKeyCredential(t *testing.T) {
	f := newWebBLFake(t)
	f.key("bl-test-key", `{"balance":0,"plan":{"name":"Pro","allowance":100,"left":0}}`)
	db := webDB(t)
	s := &Server{db: db}
	post := func(path, payload string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		s.handleCredentials(rec, httptest.NewRequest(http.MethodPost, "/api/credentials"+path, strings.NewReader(payload)), path)
		return rec
	}
	before := f.hits.Load()
	for payload, want := range map[string]string{
		`{"provider":"boundless","api_key":"bl-test-key","endpoint":"https://evil.example","models":["glm-5.3-flash"]}`: "Boundless has a fixed endpoint",
		`{"provider":"boundless","api_key":"bl-test-key"}`:                                                              "select at least one Boundless model",
	} {
		if rec := post("/keys", payload); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("%s = %d %s", payload, rec.Code, rec.Body.String())
		}
	}
	if f.hits.Load() != before {
		t.Fatal("a refused add reached Boundless")
	}

	rec := post("/keys", `{"provider":"boundless","api_key":"bl-test-key","label":"team","weight":2,"models":["glm-5.3-flash"]}`)
	var added struct {
		ID, Provider, Warning string
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &added); err != nil || rec.Code != http.StatusOK || added.Provider != "boundless" ||
		!strings.HasPrefix(added.Warning, "the Boundless key has no allowance or credit left") {
		t.Fatalf("add = %d %s", rec.Code, rec.Body.String())
	}
	c, err := creds.Get(context.Background(), db, added.ID)
	if err != nil {
		t.Fatal(err)
	}
	if c.Weight != 2 || c.Label != "team" || len(c.Models) != 1 ||
		c.Models[0] != (creds.Model{ID: "z-ai/glm-5.3-flash", DisplayName: "z-ai/glm-5.3-flash", ContextWindow: 202752}) {
		t.Fatalf("stored %+v", c)
	}

	listed := httptest.NewRecorder()
	s.listCreds(listed, httptest.NewRequest(http.MethodGet, "/api/credentials", nil))
	var views []credView
	if err := json.Unmarshal(listed.Body.Bytes(), &views); err != nil {
		t.Fatal(err)
	}
	if len(views) != 1 || views[0].Editable || views[0].Endpoint != provider.BoundlessBaseURL || views[0].Provider != "boundless" {
		t.Fatalf("views %+v", views)
	}
	if strings.Contains(listed.Body.String(), "bl-test-key") {
		t.Fatal("the credential list exposed a key")
	}
	rec = httptest.NewRecorder()
	s.credAction(rec, httptest.NewRequest(http.MethodPost, "/api/credentials/"+c.ID+"/endpoint", strings.NewReader(`{"endpoint":"https://evil.example"}`)), c.ID, "endpoint")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "Boundless has a fixed endpoint") {
		t.Fatalf("endpoint change = %d %s", rec.Code, rec.Body.String())
	}
}

// AC6: Edit models resolves IDs against the key's catalogue; a stored model
// it no longer offers is dropped unless re-ticked, and then keeps its stored
// metadata.
func TestBoundlessModelsEdit(t *testing.T) {
	f := newWebBLFake(t)
	f.key("bl-test-key", `{"balance":1}`)
	db := webDB(t)
	s := &Server{db: db}
	gone := creds.Model{ID: "gone/model", DisplayName: "gone/model", ContextWindow: 32000}
	c, err := creds.InsertKeyWithModels(context.Background(), db, provider.Boundless, "bl", "bl-test-key", []creds.Model{gone}, 1)
	if err != nil {
		t.Fatal(err)
	}
	post := func(payload string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		s.credAction(rec, httptest.NewRequest(http.MethodPost, "/api/credentials/"+c.ID+"/models", strings.NewReader(payload)), c.ID, "models")
		return rec
	}
	if rec := post(`{"models":[{"id":"gone/model"},{"id":"GLM-5.3-flash","display_name":"spoofed","context_window":5}]}`); rec.Code != http.StatusOK {
		t.Fatalf("re-tick = %d %s", rec.Code, rec.Body.String())
	}
	want := []creds.Model{gone, {ID: "z-ai/glm-5.3-flash", DisplayName: "z-ai/glm-5.3-flash", ContextWindow: 202752}}
	if got, _ := creds.Get(context.Background(), db, c.ID); !reflect.DeepEqual(got.Models, want) {
		t.Fatalf("stored %+v", got.Models)
	}
	if rec := post(`{"models":[{"id":"z-ai/glm-5.3-flash"}]}`); rec.Code != http.StatusOK {
		t.Fatalf("drop = %d %s", rec.Code, rec.Body.String())
	}
	if got, _ := creds.Get(context.Background(), db, c.ID); !reflect.DeepEqual(got.Models, want[1:]) {
		t.Fatalf("after saving without the stale model: %+v", got.Models)
	}
	if rec := post(`{"models":[{"id":"claude-fable-5.2"}]}`); rec.Code != http.StatusBadRequest ||
		!strings.Contains(rec.Body.String(), "not a Boundless zero-retention model with tool calling: claude-fable-5.2") {
		t.Fatalf("retaining model = %d %s", rec.Code, rec.Body.String())
	}
}

// AC6: POST /api/credentials/{id}/key replaces an OpenRouter or Boundless key
// in place and never returns it; other providers are refused.
func TestReplaceKeyEndpoint(t *testing.T) {
	f := newWebBLFake(t)
	f.key("bl-fresh-key", `{"balance":5}`)
	db, h := newTestServer(t)
	cookie := loginCookie(t, h)
	ctx := context.Background()
	models := []creds.Model{{ID: "z-ai/glm-5.3-flash", DisplayName: "z-ai/glm-5.3-flash", ContextWindow: 202752}}
	c, err := creds.InsertKeyWithModels(ctx, db, provider.Boundless, "team", "bl-expired-key", models, 3)
	if err != nil {
		t.Fatal(err)
	}
	if err := creds.SetStatus(ctx, db, c.ID, creds.StatusRevoked); err != nil {
		t.Fatal(err)
	}
	glm, err := creds.InsertKey(ctx, db, provider.GLM, "zai", "", "glm-key", "", 1)
	if err != nil {
		t.Fatal(err)
	}

	w := do(t, h, http.MethodPost, "/api/credentials/"+c.ID+"/key", `{"api_key":"bl-fresh-key"}`, cookie)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"status":"active"`) || strings.Contains(w.Body.String(), "bl-fresh-key") {
		t.Fatalf("replace = %d %s", w.Code, w.Body.String())
	}
	got, _ := creds.Get(ctx, db, c.ID)
	if got.AccessToken != "bl-fresh-key" || got.Status != creds.StatusActive || got.Weight != 3 || got.Label != "team" || !reflect.DeepEqual(got.Models, models) {
		t.Fatalf("stored %+v", got)
	}
	for _, tc := range []struct {
		id, body, msg string
		code          int
	}{
		{glm.ID, `{"api_key":"bl-fresh-key"}`, "replace key is only for OpenRouter and Boundless credentials", http.StatusBadRequest},
		{"cred_missing", `{"api_key":"bl-fresh-key"}`, "credential not found", http.StatusNotFound},
		{c.ID, `{"api_key":" "}`, "API key is empty", http.StatusBadRequest},
		{c.ID, `{"api_key":"bl-revoked-key"}`, "rejected by Boundless", http.StatusBadRequest},
	} {
		w := do(t, h, http.MethodPost, "/api/credentials/"+tc.id+"/key", tc.body, cookie)
		if w.Code != tc.code || !strings.Contains(w.Body.String(), tc.msg) || strings.Contains(w.Body.String(), "bl-revoked-key") {
			t.Errorf("%s %s = %d %s", tc.id, tc.body, w.Code, w.Body.String())
		}
	}
	if got, _ := creds.Get(ctx, db, c.ID); got.AccessToken != "bl-fresh-key" {
		t.Fatalf("a refused replacement changed the key: %+v", got)
	}
}

type blCreditJSON struct {
	BalanceUSD  float64  `json:"balance_usd"`
	KeyLimitUSD *float64 `json:"key_limit_usd"`
	KeySpentUSD float64  `json:"key_spent_usd"`
	Plan        *struct {
		Name         string  `json:"name"`
		AllowanceUSD float64 `json:"allowance_usd"`
		UsedUSD      float64 `json:"used_usd"`
		LeftUSD      float64 `json:"left_usd"`
		Percent      float64 `json:"percent"`
		PeriodEnd    *string `json:"period_end"`
		Status       string  `json:"status"`
	} `json:"plan"`
	CheckedAt string `json:"checked_at"`
}

// AC6: each active or limited Boundless card carries its plan and credit;
// Boundless and OpenRouter readings share one 2 s budget.
func TestUsageCurrentBoundlessCredit(t *testing.T) {
	bf := newWebBLFake(t)
	bf.key("bl-plan", `{"balance":12.5,"key":{"limit":50,"spent":7.25},"plan":{"name":"Pro","allowance":100,"used":40.5,"left":59.5,
	 "percent":40.5,"period_end":"2027-01-01T00:00:00Z","status":"active"}}`)
	bf.key("bl-noplan", `{"balance":3,"key":{"limit":null,"spent":1},"plan":{"name":"Free","allowance":0}}`)
	bf.key("bl-slow", `{"balance":9}`)
	bf.key("bl-off", `{"balance":4}`)
	bf.slow["bl-slow"] = 3 * time.Second
	of := newWebORFake(t)
	of.keys["sk-or-v1-slow"] = `{"data":{"usage":7}}`
	of.slow["sk-or-v1-slow"] = 3 * time.Second
	db := webDB(t)
	s := &Server{db: db}
	ctx := context.Background()
	ids := map[string]string{}
	for _, k := range []string{"bl-plan", "bl-noplan", "bl-slow", "bl-off"} {
		c, err := creds.InsertKeyWithModels(ctx, db, provider.Boundless, strings.TrimPrefix(k, "bl-"), k, []creds.Model{{ID: "x"}}, 1)
		if err != nil {
			t.Fatal(err)
		}
		ids[k] = c.ID
	}
	if err := creds.SetStatus(ctx, db, ids["bl-off"], creds.StatusDisabled); err != nil {
		t.Fatal(err)
	}
	if _, err := creds.InsertKeyWithModels(ctx, db, provider.OpenRouter, "or", "sk-or-v1-slow", []creds.Model{{ID: "x"}}, 1); err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	start := time.Now()
	s.handleUsageCurrent(rec, httptest.NewRequest(http.MethodGet, "/api/usage/current", nil))
	if took := time.Since(start); took > 2900*time.Millisecond {
		t.Fatalf("handler took %v with slow Boundless and OpenRouter keys; the budget must be shared", took)
	}
	var rows []struct {
		CredentialID string          `json:"credential_id"`
		Credit       *blCreditJSON   `json:"boundless_credit"`
		Metered      json.RawMessage `json:"metered"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &rows); err != nil {
		t.Fatalf("%v: %s", err, rec.Body.String())
	}
	got := map[string]*blCreditJSON{}
	for _, r := range rows {
		got[r.CredentialID] = r.Credit
		if r.CredentialID == ids["bl-plan"] && len(r.Metered) == 0 {
			t.Error("the Boundless card has no metered block")
		}
	}
	p := got[ids["bl-plan"]]
	if p == nil || p.BalanceUSD != 12.5 || p.KeyLimitUSD == nil || *p.KeyLimitUSD != 50 || p.KeySpentUSD != 7.25 || p.Plan == nil ||
		p.Plan.Name != "Pro" || p.Plan.AllowanceUSD != 100 || p.Plan.UsedUSD != 40.5 || p.Plan.LeftUSD != 59.5 || p.Plan.Percent != 40.5 ||
		p.Plan.PeriodEnd == nil || *p.Plan.PeriodEnd != "2027-01-01T00:00:00Z" || p.Plan.Status != "active" || p.CheckedAt == "" {
		t.Fatalf("plan credit = %+v", p)
	}
	n := got[ids["bl-noplan"]]
	if n == nil || n.Plan != nil || n.KeyLimitUSD != nil || n.BalanceUSD != 3 || n.KeySpentUSD != 1 {
		t.Fatalf("no-plan credit = %+v", n)
	}
	if got[ids["bl-slow"]] != nil || got[ids["bl-off"]] != nil {
		t.Fatal("a slow or disabled key had a reading")
	}
	if strings.Contains(rec.Body.String(), "bl-plan") {
		t.Fatalf("body = %s", rec.Body.String())
	}
	bf.mu.Lock()
	for _, k := range bf.auth {
		if k == "bl-off" {
			t.Error("a disabled key was sent to Boundless")
		}
	}
	bf.mu.Unlock()
}
````

Run: `go test -race -count=1 ./internal/webui/`
Expected: `boundless_test.go:104: key form = 404 {"error":"not found"}`, `boundless_test.go:283: replace = 404 {"error":"not found"}`,
`boundless_test.go:380: plan credit = <nil>` (`--- FAIL` for TestBoundlessModelsEndpoint, TestReplaceKeyEndpoint,
TestUsageCurrentBoundlessCredit; TestAddBoundlessKeyCredential and TestBoundlessModelsEdit already pass)

Step 2: implement

Create `internal/webui/boundless.go`:

````go
package webui

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/p4u/claude-proxy/internal/boundless"
	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/provider"
)

// handleBoundlessModels serves a key's zero-retention catalogue for the model
// picker (POST /api/boundless/models). Boundless's catalogue is per key, so
// the add flow sends the key in the body (never in a URL) and the edit flow
// names a Boundless credential, whose stored key never reaches the browser.
func (s *Server) handleBoundlessModels(w http.ResponseWriter, r *http.Request) {
	var body struct {
		APIKey       string `json:"api_key"`
		CredentialID string `json:"credential_id"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	key, id := strings.TrimSpace(body.APIKey), strings.TrimSpace(body.CredentialID)
	if (key == "") == (id == "") {
		writeErr(w, http.StatusBadRequest, "send exactly one of api_key and credential_id")
		return
	}
	if id != "" {
		c, err := creds.Get(r.Context(), s.db, id)
		switch {
		case errors.Is(err, creds.ErrNotFound):
			writeErr(w, http.StatusNotFound, err.Error())
			return
		case err != nil:
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		// Checked before any outbound call: no other provider's token may
		// be sent to Boundless.
		if provider.Get(c.Provider).ID != provider.Boundless {
			writeErr(w, http.StatusBadRequest, "not a Boundless credential")
			return
		}
		key = c.AccessToken
	}
	list, err := boundless.Catalogue(r.Context(), key)
	switch {
	case errors.Is(err, boundless.ErrKeyRejected):
		writeErr(w, http.StatusBadRequest, "Boundless rejected the API key")
	case err != nil:
		writeErr(w, http.StatusBadGateway, err.Error())
	default:
		writeJSON(w, list)
	}
}

// boundlessCreditView is a Boundless key's plan and credit on the
// Subscriptions page, in USD. KeyLimitUSD is absent for a key without a
// budget, Plan without a plan allowance, PeriodEnd when unknown.
type boundlessCreditView struct {
	BalanceUSD  float64            `json:"balance_usd"`
	KeyLimitUSD *float64           `json:"key_limit_usd,omitempty"`
	KeySpentUSD float64            `json:"key_spent_usd"`
	Plan        *boundlessPlanView `json:"plan,omitempty"`
	CheckedAt   string             `json:"checked_at"`
}

type boundlessPlanView struct {
	Name         string  `json:"name"`
	AllowanceUSD float64 `json:"allowance_usd"`
	UsedUSD      float64 `json:"used_usd"`
	LeftUSD      float64 `json:"left_usd"`
	Percent      float64 `json:"percent"`
	PeriodEnd    string  `json:"period_end,omitempty"`
	Status       string  `json:"status"`
}

func newBoundlessCreditView(c boundless.Credits, checked time.Time) *boundlessCreditView {
	v := &boundlessCreditView{
		BalanceUSD: c.Balance, KeyLimitUSD: c.KeyLimit, KeySpentUSD: c.KeySpent,
		CheckedAt: checked.UTC().Format(time.RFC3339),
	}
	if p := c.Plan; p != nil {
		v.Plan = &boundlessPlanView{
			Name: p.Name, AllowanceUSD: p.Allowance, UsedUSD: p.Used, LeftUSD: p.Left,
			Percent: p.Percent, Status: p.Status,
		}
		if !p.PeriodEnd.IsZero() {
			v.Plan.PeriodEnd = p.PeriodEnd.UTC().Format(time.RFC3339)
		}
	}
	return v
}
````

Patch `internal/webui/creds.go`:

````diff
diff --git a/internal/webui/creds.go b/internal/webui/creds.go
index fe298da..7371a2c 100644
--- a/internal/webui/creds.go
+++ b/internal/webui/creds.go
@@ -138,6 +138,25 @@ func (s *Server) credAction(w http.ResponseWriter, r *http.Request, id, action s
 		})
 	case action == "models" && r.Method == http.MethodPost:
 		s.setCustomModels(w, r, id)
+	case action == "key" && r.Method == http.MethodPost:
+		// Replace key: a new key for an OpenRouter or Boundless credential,
+		// which keeps its models, label, weight and pins. Never echoed.
+		var body struct {
+			APIKey string `json:"api_key"`
+		}
+		if err := decodeJSON(w, r, &body); err != nil {
+			writeErr(w, http.StatusBadRequest, err.Error())
+			return
+		}
+		c, err := ingest.ReplaceKey(ctx, s.db, id, body.APIKey)
+		switch {
+		case errors.Is(err, creds.ErrNotFound):
+			writeErr(w, http.StatusNotFound, err.Error())
+		case err != nil:
+			writeErr(w, http.StatusBadRequest, err.Error())
+		default:
+			writeJSON(w, map[string]any{"ok": true, "id": c.ID, "status": string(c.Status)})
+		}
 	case action == "weight" && r.Method == http.MethodPost:
 		var body struct {
 			Weight int `json:"weight"`
````

Patch `internal/webui/openrouter.go`:

````diff
diff --git a/internal/webui/openrouter.go b/internal/webui/openrouter.go
index 413c0e8..8068435 100644
--- a/internal/webui/openrouter.go
+++ b/internal/webui/openrouter.go
@@ -5,6 +5,7 @@ import (
 	"net/http"
 	"time"
 
+	"github.com/p4u/claude-proxy/internal/boundless"
 	"github.com/p4u/claude-proxy/internal/creds"
 	"github.com/p4u/claude-proxy/internal/openrouter"
 	"github.com/p4u/claude-proxy/internal/provider"
@@ -50,41 +51,77 @@ func newCreditView(k openrouter.KeyInfo, checked time.Time) *creditView {
 }
 
 const (
-	// creditBudget bounds how long /api/usage/current waits for OpenRouter.
+	// creditBudget bounds how long /api/usage/current waits for OpenRouter
+	// and Boundless together.
 	creditBudget = 2 * time.Second
 	// creditFetchTimeout bounds a fetch that outlives the page request.
 	creditFetchTimeout = 10 * time.Second
 )
 
-// openRouterCredits reads every OpenRouter key's credit concurrently. Fetches
-// run on a context detached from the request, so one still running after
-// creditBudget finishes in the background and fills the cache for the next
-// poll; meanwhile its card shows the last good reading, or none.
-func openRouterCredits(ctx context.Context, list []*creds.Credential) map[string]*creditView {
+// creditReading is one prepaid key's reading: or for OpenRouter, bl for
+// Boundless, both nil when none exists yet.
+type creditReading struct {
+	id string
+	or *creditView
+	bl *boundlessCreditView
+}
+
+// readCredit reads one prepaid key's credit; cached serves only the last good
+// reading, without fetching or waiting.
+func readCredit(ctx context.Context, c *creds.Credential, cached bool) creditReading {
+	r := creditReading{id: c.ID}
+	switch provider.Get(c.Provider).ID {
+	case provider.OpenRouter:
+		info, at, ok := openrouter.Cached(c.ID, c.AccessToken)
+		if !cached {
+			info, at, ok = openrouter.Credit(ctx, c.ID, c.AccessToken)
+		}
+		if ok {
+			r.or = newCreditView(info, at)
+		}
+	case provider.Boundless:
+		info, at, ok := boundless.Cached(c.ID, c.AccessToken)
+		if !cached {
+			info, at, ok = boundless.Credit(ctx, c.ID, c.AccessToken)
+		}
+		if ok {
+			r.bl = newBoundlessCreditView(info, at)
+		}
+	}
+	return r
+}
+
+// prepaidCredits reads the credit of every active or limited OpenRouter and
+// Boundless key concurrently, under one creditBudget. Fetches run on a context
+// detached from the request, so one still running after the budget finishes
+// in the background and fills the cache for the next poll; meanwhile its card
+// shows the last good reading, or none.
+func prepaidCredits(ctx context.Context, list []*creds.Credential) (map[string]*creditView, map[string]*boundlessCreditView) {
 	var keys []*creds.Credential
 	for _, c := range list {
-		if provider.Get(c.Provider).ID == provider.OpenRouter && (c.Status == creds.StatusActive || c.Status == creds.StatusLimited) {
+		if provider.Get(c.Provider).PrepaidCredit && (c.Status == creds.StatusActive || c.Status == creds.StatusLimited) {
 			keys = append(keys, c)
 		}
 	}
-	out := make(map[string]*creditView, len(keys))
-	if len(keys) == 0 {
-		return out
+	orOut := make(map[string]*creditView)
+	blOut := make(map[string]*boundlessCreditView)
+	keep := func(r creditReading) {
+		if r.or != nil {
+			orOut[r.id] = r.or
+		}
+		if r.bl != nil {
+			blOut[r.id] = r.bl
+		}
 	}
-	type reading struct {
-		id   string
-		view *creditView
+	if len(keys) == 0 {
+		return orOut, blOut
 	}
-	results := make(chan reading, len(keys)) // buffered: late fetches never block
+	results := make(chan creditReading, len(keys)) // buffered: late fetches never block
 	for _, c := range keys {
 		go func() {
 			fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), creditFetchTimeout)
 			defer cancel()
-			r := reading{id: c.ID}
-			if info, at, ok := openrouter.Credit(fctx, c.ID, c.AccessToken); ok {
-				r.view = newCreditView(info, at)
-			}
-			results <- r
+			results <- readCredit(fctx, c, false)
 		}()
 	}
 	done := make(map[string]bool, len(keys))
@@ -94,22 +131,17 @@ func openRouterCredits(ctx context.Context, list []*creds.Credential) map[string
 		select {
 		case r := <-results:
 			done[r.id] = true
-			if r.view != nil {
-				out[r.id] = r.view
-			}
+			keep(r)
 		case <-timer.C:
 			for _, c := range keys {
-				if done[c.ID] {
-					continue
-				}
-				if info, at, ok := openrouter.Cached(c.ID, c.AccessToken); ok {
-					out[c.ID] = newCreditView(info, at)
+				if !done[c.ID] {
+					keep(readCredit(ctx, c, true))
 				}
 			}
-			return out
+			return orOut, blOut
 		case <-ctx.Done():
-			return out
+			return orOut, blOut
 		}
 	}
-	return out
+	return orOut, blOut
 }
````

Patch `internal/webui/usage.go`:

````diff
diff --git a/internal/webui/usage.go b/internal/webui/usage.go
index d3833f5..f85f80c 100644
--- a/internal/webui/usage.go
+++ b/internal/webui/usage.go
@@ -97,6 +97,8 @@ type usageCurrent struct {
 	Metered *meteredUsage `json:"metered,omitempty"`
 	// Credit is an OpenRouter key's spend and limit, when a reading exists.
 	Credit *creditView `json:"credit,omitempty"`
+	// BoundlessCredit is a Boundless key's plan and credit, when read.
+	BoundlessCredit *boundlessCreditView `json:"boundless_credit,omitempty"`
 }
 
 // meteredByCredential sums request_log over a rolling window, per credential.
@@ -152,7 +154,7 @@ func (s *Server) handleUsageCurrent(w http.ResponseWriter, r *http.Request) {
 		}
 	}
 
-	credits := openRouterCredits(ctx, list)
+	credits, blCredits := prepaidCredits(ctx, list)
 
 	now := time.Now()
 	out := make([]usageCurrent, 0, len(list))
@@ -211,6 +213,7 @@ func (s *Server) handleUsageCurrent(w http.ResponseWriter, r *http.Request) {
 			}
 		}
 		uc.Credit = credits[c.ID]
+		uc.BoundlessCredit = blCredits[c.ID]
 		// Selection scoring mirrors the pool exactly, urgency included. With
 		// no snapshot the pcts are 0 and the reset unknown → rooms 1,
 		// urgency 0 → score = weight (the pool's bootstrap headroom). An
````

Patch `internal/webui/webui.go`:

````diff
diff --git a/internal/webui/webui.go b/internal/webui/webui.go
index 84611b1..99eb72c 100644
--- a/internal/webui/webui.go
+++ b/internal/webui/webui.go
@@ -216,6 +216,8 @@ func (s *Server) serveAuthenticatedAPI(w http.ResponseWriter, r *http.Request, r
 		s.handlePlugins(w, r, strings.TrimPrefix(rest, "/plugins"))
 	case rest == "/openrouter/models" && r.Method == http.MethodGet:
 		s.handleOpenRouterModels(w, r)
+	case rest == "/boundless/models" && r.Method == http.MethodPost:
+		s.handleBoundlessModels(w, r)
 	default:
 		writeErr(w, http.StatusNotFound, "not found")
 	}
````

Run: `go build ./... && go vet ./... && go test -race -count=1 ./internal/webui/`
Expected: `ok  	github.com/p4u/claude-proxy/internal/webui` (TestUsageCurrentCredit, the OpenRouter budget test, still passes)

Step 3: commit
`git add -- internal/webui/boundless.go internal/webui/boundless_test.go && git commit -m "feat(webui): boundless model catalogue, replace key and plan credit api" -- internal/webui/webui.go internal/webui/creds.go internal/webui/usage.go internal/webui/openrouter.go internal/webui/boundless.go internal/webui/boundless_test.go`

Interfaces this task provides to later tasks:
- `POST /api/boundless/models` `{api_key}` | `{credential_id}` → `[{id,name,context_length,max_output,prompt_usd_per_mtok,completion_usd_per_mtok}]`
- `POST /api/credentials/{id}/key` `{api_key}` → `{ok,id,status}`
- `/api/usage/current` rows: `boundless_credit: {balance_usd, key_limit_usd?, key_spent_usd, plan?: {name, allowance_usd, used_usd, left_usd, percent, period_end?, status}, checked_at}`
- `func prepaidCredits(ctx context.Context, list []*creds.Credential) (map[string]*creditView, map[string]*boundlessCreditView)` (replaces `openRouterCredits`)

### Task 9: web UI: provider-generic model picker, Boundless add and edit, Replace key, card, mock

Model: sonnet   Repo: /home/p4u/claude-proxy   Files: internal/webui/static/js/providers.js, internal/webui/static/js/api.js, internal/webui/static/js/mock.js, internal/webui/static/js/pages/credentials.js, internal/webui/static/js/pages/usage.js

Goal: `modelPicker(provider, …)` serves both providers (Boundless loads after the key, "Load models"; its stale stored
models start unticked), Replace key in the card menu for OpenRouter and Boundless, the Boundless Subscriptions card, and
mock.js counterparts for both new endpoints (AC7).

Step 1: write the failing test
There is no JS test harness; the check is this browser script, run against a scratch binary (Go build of the tree) with
`CLAUDE_PROXY_UI_PASSWORD=<any> ./claude-proxy serve --addr 127.0.0.1:<port> --db ~/.cache/claude-proxy/<dir>/ui.db` and
`http://127.0.0.1:<port>/?mock=1#/credentials` in a headless browser (Playwright MCP; delete any `.playwright-mcp/` it
creates and stop the server afterwards):
1. *Add credential* → Type *Boundless*: no Endpoint row, no Test button; the key help mentions 1 to 90 days and Replace
   key; *Load models* without a key shows "Boundless's model list could not be loaded: enter the API key first"; with
   key `bl-empty-key` it lists 5 models (one "ctx unknown"); ticking `z-ai/glm-5.3-flash` and *Add* shows "Credential
   added" and the no-allowance warning.
2. Card *boundless-team* → *Edit models*: groups "Selected", "No longer offered as a zero-retention model by Boundless"
   (`retired/zdr-model`, unticked), "All models (3)"; *Save models* → "Models updated", the card shows 2 model(s).
3. Card *openrouter-main* → *Edit models*: "No longer offered by OpenRouter" with `retired/old-model` still ticked.
4. Card *boundless-expired* (Revoked) → *Replace key*: `bad-key` shows "the API key was rejected by Boundless";
   `bl-new-key` → "Key replaced", the card reads Active.
5. *Add credential* → *OpenRouter*: the picker loads OpenRouter's models; the Models row help names `claude-or-<id>`.
6. `#/usage`: *boundless-team* shows a "Pro" meter "$40.50 of $100 · resets <date>", "Credit balance $12.50", "Key budget
   $7.25 of $50", the metered rows and the footer "plan read from Boundless … · tokens metered by this proxy";
   *boundless-credit* shows no meter and "Credit balance $4.80"; a key without a reading shows the metered rows alone.
7. Browser console: 0 errors, 0 warnings.
Expected before Step 2: step 1 fails at once (the Type list has no Boundless entry).

Step 2: implement

Patch `internal/webui/static/js/api.js`:

````diff
diff --git a/internal/webui/static/js/api.js b/internal/webui/static/js/api.js
index ef0f848..9b98b2f 100644
--- a/internal/webui/static/js/api.js
+++ b/internal/webui/static/js/api.js
@@ -121,12 +121,19 @@ export const api = {
   updateCredSettings: (id, { label = "", weight } = {}) =>
     request("POST", `/credentials/${enc(id)}/settings`, { label, weight }),
   // Replace a custom-host credential's declared model list, or an OpenRouter
-  // key's selection (only each entry's id is read for OpenRouter).
+  // or Boundless key's selection (only each entry's id is read for those).
   updateCredModels: (id, models) =>
     request("POST", `/credentials/${enc(id)}/models`, { models }),
+  // Give an OpenRouter or Boundless credential a new API key; it keeps its
+  // models, label, weight and conversations.
+  replaceKey: (id, apiKey) => request("POST", `/credentials/${enc(id)}/key`, { api_key: apiKey }),
   // OpenRouter's tool-capable catalogue, fetched by the server: the dashboard
   // makes no third-party requests.
   openRouterModels: () => request("GET", "/openrouter/models"),
+  // A Boundless key's zero-retention catalogue. The catalogue is per key, so
+  // the body carries either the key being added ({api_key}) or a Boundless
+  // credential's ID ({credential_id}); never a URL parameter.
+  boundlessModels: (body) => request("POST", "/boundless/models", body),
   // Sidecar channels (CLIProxyAPI): "codex" for OpenAI Codex, "gemini" for
   // Google Gemini via Antigravity. Same endpoints under /api/<channel>/.
   sidecar: (ch) => ({
````

Patch `internal/webui/static/js/mock.js`:

````diff
diff --git a/internal/webui/static/js/mock.js b/internal/webui/static/js/mock.js
index 0db34b3..7dd2b1f 100644
--- a/internal/webui/static/js/mock.js
+++ b/internal/webui/static/js/mock.js
@@ -35,6 +35,23 @@ const CREDS = [
   { id: "cred_or02", label: "openrouter-team", type: "", weight: 1, status: "active",
     provider: "openrouter", endpoint: "https://openrouter.ai/api",
     models: [{ id: "anthropic/claude-opus-4.5", display_name: "Anthropic: Claude Opus 4.5", context_window: 1000000, max_output: 64000 }] },
+  // Boundless: the first key has a plan, a key budget and a stored model that
+  // Boundless no longer offers as zero-retention (the picker lists it
+  // unticked); the second has credit but no plan; the third key expired, so
+  // it is revoked and has no reading (Replace key restores it).
+  { id: "cred_bl01", label: "boundless-team", type: "", weight: 1, status: "active",
+    provider: "boundless", endpoint: "https://api.inference.boundless.network",
+    models: [
+      { id: "z-ai/glm-5.3-flash", display_name: "z-ai/glm-5.3-flash", context_window: 202752 },
+      { id: "moonshotai/kimi-k3.1-pro", display_name: "moonshotai/kimi-k3.1-pro", context_window: 1048576 },
+      { id: "retired/zdr-model", display_name: "retired/zdr-model", context_window: 131072 },
+    ] },
+  { id: "cred_bl02", label: "boundless-credit", type: "", weight: 1, status: "active",
+    provider: "boundless", endpoint: "https://api.inference.boundless.network",
+    models: [{ id: "z-ai/glm-5.3", display_name: "z-ai/glm-5.3", context_window: 1048576 }] },
+  { id: "cred_bl03", label: "boundless-expired", type: "", weight: 1, status: "revoked",
+    provider: "boundless", endpoint: "https://api.inference.boundless.network",
+    models: [{ id: "z-ai/glm-5.3-flash", display_name: "z-ai/glm-5.3-flash", context_window: 202752 }] },
 ];
 
 // GET /api/openrouter/models: OpenRouter's tool-capable catalogue, prices in
@@ -73,6 +90,56 @@ function resolveOpenRouter(ids, stored = []) {
   return out.length ? { models: out } : { error: "select at least one OpenRouter model" };
 }
 
+// POST /api/boundless/models: a key's zero-retention catalogue with tool
+// calling. Boundless publishes no names, so the name is the ID; one model
+// publishes no window ("ctx unknown").
+const BOUNDLESS_MODELS = [
+  { id: "deepseek/deepseek-v4", name: "deepseek/deepseek-v4", context_length: 163840, max_output: 0, prompt_usd_per_mtok: 0.3, completion_usd_per_mtok: 1.2 },
+  { id: "moonshotai/kimi-k3.1-pro", name: "moonshotai/kimi-k3.1-pro", context_length: 1048576, max_output: 0, prompt_usd_per_mtok: 0.9, completion_usd_per_mtok: 3.6 },
+  { id: "qwen/qwen3.8-coder", name: "qwen/qwen3.8-coder", context_length: 0, max_output: 0, prompt_usd_per_mtok: 0.25, completion_usd_per_mtok: 1 },
+  { id: "z-ai/glm-5.3", name: "z-ai/glm-5.3", context_length: 1048576, max_output: 0, prompt_usd_per_mtok: 0.6, completion_usd_per_mtok: 2.2 },
+  { id: "z-ai/glm-5.3-flash", name: "z-ai/glm-5.3-flash", context_length: 202752, max_output: 0, prompt_usd_per_mtok: 0.4, completion_usd_per_mtok: 1.6 },
+];
+
+// Mirrors ingest.ResolveBoundlessModels: catalogue metadata wins, a bare alias
+// resolves to its one namespaced twin, a stored model that left the
+// catalogue is kept only when ticked again, anything else is refused.
+function resolveBoundless(ids, stored = []) {
+  const out = [];
+  const seen = new Set();
+  for (const raw of ids || []) {
+    const id = String(raw || "").trim();
+    const low = id.toLowerCase();
+    if (!id) continue;
+    let m = BOUNDLESS_MODELS.find((x) => x.id.toLowerCase() === low);
+    if (!m && !id.includes("/")) {
+      const twins = BOUNDLESS_MODELS.filter((x) => x.id.toLowerCase().endsWith("/" + low));
+      if (twins.length === 1) m = twins[0];
+    }
+    if (m) {
+      if (!seen.has(m.id.toLowerCase())) {
+        seen.add(m.id.toLowerCase());
+        out.push({ id: m.id, display_name: m.name, context_window: m.context_length, max_output: m.max_output });
+      }
+      continue;
+    }
+    const kept = stored.find((x) => x.id.toLowerCase() === low);
+    if (kept) { if (!seen.has(low)) { seen.add(low); out.push(kept); } continue; }
+    return { error: `not a Boundless zero-retention model with tool calling: ${id}` };
+  }
+  return out.length ? { models: out } : { error: "select at least one Boundless model" };
+}
+
+// Plan and credit blocks for Boundless cards, as /api/usage/current sends
+// them in boundless_credit. The revoked key has no reading.
+const BOUNDLESS_CREDIT = {
+  cred_bl01: { balance_usd: 12.5, key_limit_usd: 50, key_spent_usd: 7.25,
+    plan: { name: "Pro", allowance_usd: 100, used_usd: 40.5, left_usd: 59.5, percent: 40.5,
+      period_end: new Date(Date.now() + 18 * 86400e3).toISOString(), status: "active" },
+    checked_at: new Date(Date.now() - 25e3).toISOString() },
+  cred_bl02: { balance_usd: 4.8, key_spent_usd: 1.1, checked_at: new Date(Date.now() - 25e3).toISOString() },
+};
+
 // Credit blocks for the Subscriptions page, as /api/usage/current sends them.
 const OPENROUTER_CREDIT = {
   cred_or01: { usage_usd: 25.5, limit_usd: 100, remaining_usd: 74.5, limit_reset: "monthly",
@@ -633,6 +700,7 @@ const DB = {
         saturated,
       },
       credit: OPENROUTER_CREDIT[c.id],
+      boundless_credit: c.status === "active" || c.status === "limited" ? BOUNDLESS_CREDIT[c.id] : undefined,
     }));
     // Codex accounts appear as siblings of Anthropic subs, with per-account
     // quota lifted from the sidecar's X-Codex-* signals (5h/7d, resets_at,
@@ -727,7 +795,7 @@ const DB = {
       id: c.id, label: c.label, subscription_type: c.type, rate_limit_tier: c.tier || "", status: c.status, weight: c.weight,
       provider: providerOf(c), has_usage_api: hasUsageAPI(c),
       endpoint: endpointOf(c), endpoint_name: endpointNameOf(c),
-      endpoint_editable: !hasUsageAPI(c) && providerOf(c) !== "openrouter",
+      endpoint_editable: !hasUsageAPI(c) && providerOf(c) !== "openrouter" && providerOf(c) !== "boundless",
       models: c.models || [],
       ...(c.status === "suspended" ? { status_reason: c.status_reason, status_since: c.status_since } : {}),
       request_count: [8200, 5400, 1200, 3600, 40, 970, 0, 0, 260][i], last_request_at: c.status === "disabled" ? null : now - 60 * (i + 1),
@@ -1062,8 +1130,9 @@ window.fetch = async (input, init = {}) => {
       const c = CREDS.find((x) => x.id === decodeURIComponent(mdl[1]));
       if (!c) return json({ error: "not found" }, 404);
       const p = providerOf(c);
-      if (p === "openrouter") {
-        const r = resolveOpenRouter((b.models || []).map((m) => m.id), c.models || []);
+      if (p === "openrouter" || p === "boundless") {
+        const ids = (b.models || []).map((m) => m.id);
+        const r = p === "openrouter" ? resolveOpenRouter(ids, c.models || []) : resolveBoundless(ids, c.models || []);
         if (r.error) return json({ error: r.error }, 400);
         c.models = r.models;
         return json({ ok: true, id: c.id, models: r.models });
@@ -1087,6 +1156,41 @@ window.fetch = async (input, init = {}) => {
       c.models = out;
       return json({ ok: true, id: c.id, models: out });
     }
+    // Replace key, mirroring ingest.ReplaceKey: OpenRouter and Boundless only;
+    // a key containing "bad" stands in for one the provider rejects.
+    const rk = path.match(/^\/credentials\/([^/]+)\/key$/);
+    if (rk && method === "POST") {
+      const b = JSON.parse(init.body || "{}");
+      const c = CREDS.find((x) => x.id === decodeURIComponent(rk[1]));
+      if (!c) return json({ error: "credential not found" }, 404);
+      const p = providerOf(c);
+      if (p !== "openrouter" && p !== "boundless") return json({ error: "replace key is only for OpenRouter and Boundless credentials" }, 400);
+      const key = String(b.api_key || "").trim();
+      if (!key) return json({ error: "API key is empty" }, 400);
+      if (/bad/i.test(key)) {
+        return json({ error: p === "boundless" ? "the API key was rejected by Boundless" : "OpenRouter rejected the API key" }, 400);
+      }
+      c.status = "active";
+      delete c.status_reason;
+      delete c.status_since;
+      return json({ ok: true, id: c.id, status: c.status });
+    }
+    // POST /api/boundless/models: exactly one of api_key and credential_id;
+    // a credential must be a Boundless one. A key containing "bad" is rejected.
+    if (path === "/boundless/models" && method === "POST") {
+      const b = JSON.parse(init.body || "{}");
+      const key = String(b.api_key || "").trim();
+      const id = String(b.credential_id || "").trim();
+      if (!key === !id) return json({ error: "send exactly one of api_key and credential_id" }, 400);
+      if (id) {
+        const c = CREDS.find((x) => x.id === id);
+        if (!c) return json({ error: "credential not found" }, 404);
+        if (providerOf(c) !== "boundless") return json({ error: "not a Boundless credential" }, 400);
+      } else if (/bad/i.test(key)) {
+        return json({ error: "Boundless rejected the API key" }, 400);
+      }
+      return json(BOUNDLESS_MODELS);
+    }
     const epm = path.match(/^\/credentials\/([^/]+)\/endpoint$/);
     if (epm && method === "POST") {
       const b = JSON.parse(init.body || "{}");
@@ -1142,7 +1246,20 @@ window.fetch = async (input, init = {}) => {
         const warning = /empty/i.test(b.api_key) ? "the OpenRouter key has no credit left; its requests fail until it is topped up" : undefined;
         return json({ ok: true, id: c.id, label: c.label, provider: c.provider, weight: c.weight, models: c.models, warning });
       }
-      if ((b.models || []).length) return json({ error: "models are only accepted for OpenRouter keys" }, 400);
+      if (b.provider === "boundless") {
+        if (b.endpoint) return json({ error: "Boundless has a fixed endpoint" }, 400);
+        const r = resolveBoundless(b.models);
+        if (r.error) return json({ error: r.error }, 400);
+        const c = { id: "cred_" + Math.random().toString(36).slice(2, 6), label: b.label || "boundless",
+          type: "", weight: b.weight || 1, status: "active", provider: "boundless",
+          endpoint: "https://api.inference.boundless.network", models: r.models };
+        CREDS.push(c);
+        // A key named like "…empty…" stands in for one with nothing left to spend.
+        const warning = /empty/i.test(b.api_key)
+          ? "the Boundless key has no allowance or credit left; its requests fail until the plan renews or it is topped up" : undefined;
+        return json({ ok: true, id: c.id, label: c.label, provider: c.provider, weight: c.weight, models: c.models, warning });
+      }
+      if ((b.models || []).length) return json({ error: "models are only accepted for OpenRouter and Boundless keys" }, 400);
       if (!b.endpoint) return json({ error: "endpoint is required" }, 400);
       const c = {
         id: "cred_" + Math.random().toString(36).slice(2, 6),
````

Patch `internal/webui/static/js/pages/credentials.js`:

````diff
diff --git a/internal/webui/static/js/pages/credentials.js b/internal/webui/static/js/pages/credentials.js
index 36ef607..f125b9c 100644
--- a/internal/webui/static/js/pages/credentials.js
+++ b/internal/webui/static/js/pages/credentials.js
@@ -151,7 +151,7 @@ async function loadEndpoints() {
 }
 
 const PROVIDER_LABELS = {
-  anthropic: "Anthropic", glm: "GLM", mimo: "MiMo", privatemode: "Privatemode", openrouter: "OpenRouter",
+  anthropic: "Anthropic", glm: "GLM", mimo: "MiMo", privatemode: "Privatemode", openrouter: "OpenRouter", boundless: "Boundless",
   custom: "Custom Anthropic", custom_openai: "Custom OpenAI", codex: "OpenAI Codex", gemini: "Google Gemini",
 };
 function providerLabel(id) {
@@ -250,9 +250,12 @@ function credCard(c, root) {
       label: "Edit models",
       onClick: () => editModelsModal(c, root),
     }] : []),
-    ...(c.provider === "openrouter" ? [{
+    ...(Object.hasOwn(PICKERS, c.provider) ? [{
       label: "Edit models",
-      onClick: () => openRouterModelsModal(c, root),
+      onClick: () => selectionModelsModal(c, root),
+    }, {
+      label: "Replace key",
+      onClick: () => replaceKeyModal(c, root),
     }] : []),
     ...(!isKey ? [
       {
@@ -594,7 +597,13 @@ const KINDS = {
     label: "OpenRouter",
     blurb: "An OpenRouter API key, billed per token from its credit. Only the models ticked below are offered and served; non-Anthropic models depend on OpenRouter's translation for Claude Code.",
     keyHelp: "From openrouter.ai → Keys. Checked against OpenRouter's key endpoint, which spends nothing, before it is stored.",
-    openRouter: true,
+    picker: "openrouter",
+  },
+  boundless: {
+    label: "Boundless",
+    blurb: "A Boundless API key, billed against its team's plan allowance and credit. Only zero-retention models with tool calling are offered, and only the ones ticked below are served. Prompts sent through it are never stored by this proxy.",
+    keyHelp: "From boundless.network. Keys expire 1 to 90 days after they are created: create a 90-day key, and use Replace key on its card when it expires. Checked against Boundless's credits endpoint, which spends nothing.",
+    picker: "boundless",
   },
   custom: {
     label: "Custom Anthropic API Host",
@@ -632,7 +641,8 @@ function field(labelText, control, help) {
 }
 
 function setHelp(row, text) {
-  const p = row.querySelector(".field-help");
+  // The row's own help line: a picker inside the row has its own.
+  const p = row.querySelector(":scope > .field-help");
   if (p) p.textContent = text || "";
 }
 
@@ -738,12 +748,20 @@ function addCredentialModal(root) {
   const modelsRow = field("Models", models,
     "Left blank, the host is asked what it serves. Append [ctx] or [ctx/max_output] per model to declare context sizes the host doesn't publish itself — accepts 262000, 262k, 1M, etc. Claude Code uses these for its context management.");
   const planRow = field("Plan", plan, "Display only — it does not affect routing.");
-  // The OpenRouter picker loads OpenRouter's catalogue, so it is built only
-  // when that type is chosen.
-  const orSlot = el("div", { class: "or-picker-slot" });
-  const orRow = field("Models", orSlot,
-    "Tick the models this key serves. They appear in Claude Code's /model picker as claude-or-<id> and on the OpenAI API as openrouter/<id>.");
-  let orPicker = null;
+  // A model picker loads its provider's catalogue, so it is built only when
+  // that type is chosen; Boundless's waits for the key, which scopes it.
+  const pickSlot = el("div", { class: "or-picker-slot" });
+  const pickRow = field("Models", pickSlot, "");
+  const pickers = {};
+  let picker = null;
+  const newPicker = (k) => (k === "boundless"
+    ? modelPicker(k, {
+      onLoad: () => {
+        if (!key.value.trim()) throw new Error("enter the API key first");
+        return api.boundlessModels({ api_key: key.value.trim() });
+      },
+    })
+    : modelPicker(k, { load: api.openRouterModels }));
 
   const advanced = el("details", { class: "form-adv" }, [
     el("summary", { text: "Advanced" }),
@@ -774,7 +792,7 @@ function addCredentialModal(root) {
   };
 
   const body = el("div", { class: "form" }, [
-    kindRow, method.root, claudeFlow.root, endpointRow, keyRow, jsonRow, modelsRow, orRow, advanced, probe.root,
+    kindRow, method.root, claudeFlow.root, endpointRow, keyRow, jsonRow, modelsRow, pickRow, advanced, probe.root,
     ...Object.values(flows).map((f) => f.root), err,
   ]);
 
@@ -828,9 +846,9 @@ function addCredentialModal(root) {
           models: models.value.split(",").map(parseModelSpec).filter(Boolean),
           weight: Number(weight.value) || 0,
         });
-      } else if (k === "openrouter") {
+      } else if (KINDS[k].picker) {
         if (!key.value.trim()) throw new Error("Enter the API key.");
-        const ids = orPicker ? orPicker.ids() : [];
+        const ids = picker ? picker.ids() : [];
         if (!ids.length) throw new Error("Tick at least one model.");
         const out = await api.addKey({
           provider: k,
@@ -869,16 +887,20 @@ function addCredentialModal(root) {
     err.textContent = "";
     if (methodOnly) return;
     setHelp(kindRow, cfg.blurb);
-    // OpenRouter's endpoint is fixed: no endpoint field, nothing to test.
-    endpointRow.hidden = !!cfg.needsJSON || !!cfg.managedOAuth || !!cfg.openRouter;
+    // A picker provider's endpoint is fixed: no endpoint field, nothing to test.
+    endpointRow.hidden = !!cfg.needsJSON || !!cfg.managedOAuth || !!cfg.picker;
     keyRow.hidden = !!cfg.needsJSON || !!cfg.managedOAuth;
     modelsRow.hidden = !cfg.models;
     planRow.hidden = !cfg.plan;
-    testBtn.hidden = !!cfg.needsJSON || !!cfg.managedOAuth || !!cfg.openRouter;
-    orRow.hidden = !cfg.openRouter;
-    if (cfg.openRouter && !orPicker) {
-      orPicker = openRouterPicker();
-      orSlot.append(orPicker.root);
+    testBtn.hidden = !!cfg.needsJSON || !!cfg.managedOAuth || !!cfg.picker;
+    pickRow.hidden = !cfg.picker;
+    clear(pickSlot);
+    picker = null;
+    if (cfg.picker) {
+      pickers[k] ||= newPicker(k);
+      picker = pickers[k];
+      pickSlot.append(picker.root);
+      setHelp(pickRow, PICKERS[k].help);
     }
     advanced.hidden = !!cfg.managedOAuth;
     for (const [ch, flow] of Object.entries(flows)) {
@@ -1325,29 +1347,58 @@ function editModelsModal(c, root) {
 }
 
 // ---------------------------------------------------------------------------
-// OpenRouter model picker — search OpenRouter's tool-capable catalogue and tick
-// the models a key serves. Ticked rows stay listed above the search results.
+// Model picker — search a provider's catalogue (OpenRouter's tool-capable
+// models, a Boundless key's zero-retention ones) and tick the models a key
+// serves. Ticked rows stay listed above the search results.
 // ---------------------------------------------------------------------------
 
 // Below this many tokens Claude Code's own context management struggles; the
 // row stays selectable but says so.
 const SMALL_CONTEXT = 200_000;
 
-// openRouterPicker renders the picker. stored is the credential's current
-// models ({id, display_name, context_window}), pre-ticked; those OpenRouter
-// no longer offers are listed apart and drop out when unticked.
-function openRouterPicker(stored = []) {
+// Per-provider picker wording. keepGone: a stored model the catalogue no
+// longer offers starts ticked (OpenRouter) or unticked (Boundless, where it
+// may have stopped being zero-retention), so saving without re-ticking drops it.
+const PICKERS = {
+  openrouter: {
+    name: "OpenRouter",
+    help: "Tick the models this key serves. They appear in Claude Code's /model picker as claude-or-<id> and on the OpenAI API as openrouter/<id>.",
+    gone: "No longer offered by OpenRouter",
+    keepGone: true,
+  },
+  boundless: {
+    name: "Boundless",
+    help: "Load the key's zero-retention models with tool calling, then tick the ones it serves. They appear in Claude Code's /model picker as claude-boundless-<id> and on the OpenAI API as boundless/<id>. Every key of the team serves every ticked model.",
+    gone: "No longer offered as a zero-retention model by Boundless",
+    keepGone: false,
+  },
+};
+
+// modelPicker renders the picker of a provider in PICKERS. stored is the
+// credential's current models ({id, display_name, context_window}), ticked
+// unless keepGone says otherwise. load fetches the catalogue at once; onLoad
+// instead backs a "Load models" button and returns the fetch (or throws).
+function modelPicker(provider, { stored = [], load = null, onLoad = null } = {}) {
+  const cfg = PICKERS[provider];
   const selected = new Map(stored.map((m) => [m.id.toLowerCase(), m.id]));
   let catalogue = [];
   let offered = new Set();
+  let loaded = false;
   const search = el("input", {
     class: "input", type: "search", spellcheck: "false", autocomplete: "off",
-    placeholder: "Search by ID or name", "aria-label": "Search OpenRouter models",
+    placeholder: "Search by ID or name", "aria-label": `Search ${cfg.name} models`,
   });
   const count = el("span", { class: "or-picker__count", "aria-live": "polite" });
-  const status = el("p", { class: "field-help", text: "Loading OpenRouter's models…" });
-  const list = el("div", { class: "or-picker__list", role: "group", "aria-label": "OpenRouter models" });
-  const root = el("div", { class: "or-picker" }, [el("div", { class: "or-picker__bar" }, [search, count]), status, list]);
+  const status = el("p", { class: "field-help", text: onLoad
+    ? "Enter the API key, then load the models it may serve."
+    : `Loading ${cfg.name}'s models…` });
+  const list = el("div", { class: "or-picker__list", role: "group", "aria-label": `${cfg.name} models` });
+  const loadBtn = onLoad ? button("Load models", { onClick: () => {
+    let p;
+    try { p = onLoad(); } catch (e) { fail(e); return; }
+    fetchFrom(p);
+  } }) : null;
+  const root = el("div", { class: "or-picker" }, [el("div", { class: "or-picker__bar" }, [search, loadBtn, count]), status, list]);
   const price = (n) => (Number(n) > 0 ? "$" + Number(n).toFixed(Number(n) < 1 ? 3 : 2) : "—");
   const showCount = () => { count.textContent = `${selected.size} selected`; };
 
@@ -1374,6 +1425,8 @@ function openRouterPicker(stored = []) {
 
   function draw() {
     clear(list);
+    showCount();
+    if (!loaded) return;
     const q = search.value.trim().toLowerCase();
     const picked = catalogue.filter((m) => selected.has(m.id.toLowerCase()));
     const gone = stored.filter((m) => !offered.has(m.id.toLowerCase()));
@@ -1383,32 +1436,48 @@ function openRouterPicker(stored = []) {
       list.append(el("div", { class: "or-picker__group", text: "Selected" }), ...picked.map((m) => row(m, false)));
     }
     if (gone.length) {
-      list.append(el("div", { class: "or-picker__group", text: "No longer offered by OpenRouter" }),
-        ...gone.map((m) => row(m, true)));
+      list.append(el("div", { class: "or-picker__group", text: cfg.gone }), ...gone.map((m) => row(m, true)));
     }
     list.append(el("div", { class: "or-picker__group", text: q ? `${rest.length} matching` : `All models (${rest.length})` }),
       ...rest.map((m) => row(m, false)));
-    showCount();
+  }
+
+  function fail(e) {
+    status.textContent = `${cfg.name}'s model list could not be loaded: ${e.message}`;
+    status.classList.add("form-err");
+    status.hidden = false;
+  }
+
+  function fetchFrom(p) {
+    status.textContent = `Loading ${cfg.name}'s models…`;
+    status.classList.remove("form-err");
+    status.hidden = false;
+    if (loadBtn) loadBtn.disabled = true;
+    return Promise.resolve(p).then((rows) => {
+      catalogue = rows || [];
+      offered = new Set(catalogue.map((m) => m.id.toLowerCase()));
+      if (!cfg.keepGone) {
+        for (const m of stored) if (!offered.has(m.id.toLowerCase())) selected.delete(m.id.toLowerCase());
+      }
+      loaded = true;
+      status.hidden = true;
+      draw();
+    }).catch(fail).finally(() => { if (loadBtn) loadBtn.disabled = false; });
   }
 
   search.addEventListener("input", draw);
   showCount();
-  api.openRouterModels().then((rows) => {
-    catalogue = rows || [];
-    offered = new Set(catalogue.map((m) => m.id.toLowerCase()));
-    status.hidden = true;
-    draw();
-  }).catch((e) => {
-    status.textContent = `OpenRouter's model list could not be loaded: ${e.message}`;
-    status.classList.add("form-err");
-  });
+  if (load) fetchFrom(load());
   // Selection order is insertion order, which the server keeps.
   return { root, ids: () => [...selected.values()] };
 }
 
-function openRouterModelsModal(c, root) {
+function selectionModelsModal(c, root) {
   const id = c.id || c.credential_id;
-  const picker = openRouterPicker(c.models || []);
+  const picker = modelPicker(c.provider, {
+    stored: c.models || [],
+    load: c.provider === "boundless" ? () => api.boundlessModels({ credential_id: id }) : api.openRouterModels,
+  });
   const err = el("p", { class: "form-err", role: "alert" });
   const m = modal({
     title: "Edit models",
@@ -1416,7 +1485,9 @@ function openRouterModelsModal(c, root) {
     wide: true,
     body: el("div", { class: "form" }, [
       picker.root,
-      el("p", { class: "field-help", text: "Unticking a model stops serving it; sessions using it must pick another model." }),
+      el("p", { class: "field-help", text: PICKERS[c.provider].keepGone
+        ? "Unticking a model stops serving it; sessions using it must pick another model."
+        : "Unticking a model stops serving it; sessions using it must pick another model. A model Boundless no longer offers as zero-retention starts unticked, so saving drops it unless you tick it again." }),
       err,
     ]),
     actions: [
@@ -1446,6 +1517,46 @@ function openRouterModelsModal(c, root) {
   return m;
 }
 
+// replaceKeyModal swaps an OpenRouter or Boundless credential's key in place,
+// for a key that expired or was rotated.
+function replaceKeyModal(c, root) {
+  const id = c.id || c.credential_id;
+  const name = PICKERS[c.provider].name;
+  const input = el("input", { class: "input", type: "password", spellcheck: "false", autocomplete: "off", placeholder: "New API key" });
+  const err = el("p", { class: "form-err", role: "alert" });
+  const m = modal({
+    title: "Replace key",
+    subtitle: `A new ${name} key for ${c.label || id}. Its models, label, weight and conversations are kept.`,
+    body: el("div", { class: "form" }, [
+      field("API key", input, `Checked with ${name} for free before it is stored; the old key is discarded and the credential returns to active.`),
+      err,
+    ]),
+    actions: [
+      button("Cancel", { onClick: () => m.close() }),
+      button("Replace key", {
+        kind: "primary",
+        onClick: async (ev) => {
+          const btn = ev.currentTarget;
+          err.textContent = "";
+          if (!input.value.trim()) { err.textContent = "Enter the new API key."; return; }
+          btn.disabled = true;
+          try {
+            await api.replaceKey(id, input.value.trim());
+            m.close();
+            toast("Key replaced", "good");
+            render(root);
+          } catch (e) {
+            err.textContent = e.message || "Could not replace the key.";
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
````

Patch `internal/webui/static/js/pages/usage.js`:

````diff
diff --git a/internal/webui/static/js/pages/usage.js b/internal/webui/static/js/pages/usage.js
index d38f601..88fde3b 100644
--- a/internal/webui/static/js/pages/usage.js
+++ b/internal/webui/static/js/pages/usage.js
@@ -131,10 +131,42 @@ function creditRow(c) {
   ]);
 }
 
+// plainRow is a metered-style row with no bar, for an amount with nothing to
+// fill against.
+function plainRow(label, value) {
+  return el("div", { class: "metered" }, [
+    el("div", { class: "meter__top" }, [
+      el("span", { class: "meter__label", text: label }),
+      el("span", { class: "meter__pct", text: value }),
+    ]),
+  ]);
+}
+
+// boundlessRows shows a Boundless key's plan allowance as a meter filled to
+// used / allowance, then its credit balance and, when the key has one, its
+// own budget. Display only: none of it feeds selection.
+function boundlessRows(b) {
+  const rows = [];
+  const plan = b.plan;
+  if (plan && Number(plan.allowance_usd) > 0) {
+    const used = Number(plan.used_usd) || 0;
+    const detail = [`${usd(used)} of ${usd(plan.allowance_usd)}`];
+    if (plan.period_end) {
+      detail.push("resets " + new Date(plan.period_end).toLocaleDateString(undefined, { year: "numeric", month: "short", day: "numeric" }));
+    }
+    if (plan.status && plan.status !== "active") detail.push(plan.status);
+    rows.push(meter({ label: plan.name || "Plan", value: Math.min(100, (used / plan.allowance_usd) * 100), resets: detail.join(" · ") }));
+  }
+  rows.push(plainRow("Credit balance", usd(b.balance_usd)));
+  if (b.key_limit_usd != null) rows.push(plainRow("Key budget", `${usd(b.key_spent_usd)} of ${usd(b.key_limit_usd)}`));
+  return rows;
+}
+
 // meteredRows renders observed token usage in the same slot the utilization
 // meters occupy, so the card reads consistently across providers. An
-// OpenRouter key's credit, when read, comes first.
-function meteredRows(m, credit) {
+// OpenRouter key's credit, or a Boundless key's plan and credit, when read,
+// comes first.
+function meteredRows(m, credit, boundlessCredit) {
   const w = (label, d) => {
     d = d || {};
     const total = (d.input_tokens || 0) + (d.output_tokens || 0) +
@@ -151,6 +183,7 @@ function meteredRows(m, credit) {
   };
   return el("div", { class: "sub-card__meters" }, [
     credit ? creditRow(credit) : null,
+    ...(boundlessCredit ? boundlessRows(boundlessCredit) : []),
     w("5-hour window", m?.five_hour),
     w("7-day window", m?.seven_day),
   ]);
@@ -193,14 +226,16 @@ function subCard(r) {
     // observed, and there is no bar — there is no published allowance to fill
     // against, and inventing one would read as authoritative when it is not.
     noUsageAPI
-      ? meteredRows(r.metered, r.credit)
+      ? meteredRows(r.metered, r.credit, r.boundless_credit)
       : el("div", { class: "sub-card__meters" }, quotaMeters(r, five, seven, scoped)),
     sel ? selectionRow(sel) : null,
     el("div", { class: "sub-card__foot", text: r.credit
       ? `credit read from OpenRouter ${relTime(tsOf(r.credit.checked_at))} · tokens metered by this proxy`
-      : noUsageAPI
-        ? "metered by this proxy — no quota API upstream"
-        : (r.captured_at ? `snapshot ${relTime(tsOf(r.captured_at))}` : "no snapshot yet") }),
+      : r.boundless_credit
+        ? `plan read from Boundless ${relTime(tsOf(r.boundless_credit.checked_at))} · tokens metered by this proxy`
+        : noUsageAPI
+          ? "metered by this proxy — no quota API upstream"
+          : (r.captured_at ? `snapshot ${relTime(tsOf(r.captured_at))}` : "no snapshot yet") }),
   ]);
 }
 
````

Patch `internal/webui/static/js/providers.js`:

````diff
diff --git a/internal/webui/static/js/providers.js b/internal/webui/static/js/providers.js
index 9d1fccb..f2608cf 100644
--- a/internal/webui/static/js/providers.js
+++ b/internal/webui/static/js/providers.js
@@ -9,8 +9,9 @@ const PROVIDERS = {
   gemini: { name: "Google Gemini", mark: "✦", color: "#5286ee", order: 4, description: "Gemini subscriptions · shared model quota" },
   privatemode: { name: "Privatemode", mark: "PM", color: "#3a9d7a", order: 5, description: "Confidential inference · attested, end-to-end encrypted · proxy-metered usage" },
   openrouter: { name: "OpenRouter", mark: "OR", color: "#6d6ff2", order: 6, description: "OpenRouter keys · credit and proxy-metered usage" },
-  custom: { name: "Custom Anthropic", mark: "</>", color: "#9a79c7", order: 7, description: "Anthropic-compatible hosts · proxy-metered usage" },
-  custom_openai: { name: "Custom OpenAI", mark: "</>", color: "#699cae", order: 8, description: "OpenAI-compatible hosts · proxy-metered usage" },
+  boundless: { name: "Boundless", mark: "B", color: "#d4884a", order: 7, description: "Boundless keys · zero-retention models · plan allowance and proxy-metered usage" },
+  custom: { name: "Custom Anthropic", mark: "</>", color: "#9a79c7", order: 8, description: "Anthropic-compatible hosts · proxy-metered usage" },
+  custom_openai: { name: "Custom OpenAI", mark: "</>", color: "#699cae", order: 9, description: "OpenAI-compatible hosts · proxy-metered usage" },
 };
 
 export function providerInfo(id = "anthropic") {
````

Run: `for f in providers.js api.js mock.js pages/credentials.js pages/usage.js; do node --check internal/webui/static/js/$f || echo FAIL $f; done && go build ./...`, then the Step 1 script.
Expected: no output from `node --check`, a clean build, and every Step 1 check as stated.

Step 3: commit
`git commit -m "feat(webui): boundless model picker, replace key and plan card" -- internal/webui/static/js/providers.js internal/webui/static/js/api.js internal/webui/static/js/mock.js internal/webui/static/js/pages/credentials.js internal/webui/static/js/pages/usage.js`

Interfaces this task provides to later tasks: `api.boundlessModels(body)`, `api.replaceKey(id, apiKey)`;
`modelPicker(provider, { stored, load, onLoad })`, `selectionModelsModal(c, root)`, `replaceKeyModal(c, root)`,
`PICKERS` (credentials.js); `boundlessRows(b)`, `plainRow(label, value)` (usage.js).

### Task 10: CLI: add-key boundless, boundless-models, replace-key

Model: sonnet   Repo: /home/p4u/claude-proxy   Files: cmd/claude-proxy/main.go, cmd/claude-proxy/boundless_test.go (new)

Goal: `creds add-key --provider boundless --model ID…` (flows through Task 2/5), `creds boundless-models [--search]
(--id CRED | key on stdin)` with the exit-2 cases, and `creds replace-key <id>` (AC8 CLI part).

Step 1: write the failing test

Create `cmd/claude-proxy/boundless_test.go`:

````go
package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/p4u/claude-proxy/internal/boundless"
	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/provider"
)

const cliBLCatalogue = `{"data":[
 {"model_name":"z-ai/glm-5.3-flash","model_info":{"data_retention":"zdr","supports_function_calling":true,"max_input_tokens":202752,
  "input_cost_per_token":0.0000004,"output_cost_per_token":0.0000016}},
 {"model_name":"glm-5.3-flash","model_info":{"data_retention":"zdr","supports_function_calling":true,"max_input_tokens":202752}},
 {"model_name":"moonshotai/kimi-k3.1-pro","model_info":{"data_retention":"zdr","supports_function_calling":true,"max_input_tokens":1048576}}]}`

// cliBLFake serves a test Boundless for the keys in credits (key → body);
// any other key is rejected. It returns the Authorization headers it saw.
func cliBLFake(t *testing.T, credits map[string]string) func() []string {
	t.Helper()
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		mu.Lock()
		seen = append(seen, key)
		mu.Unlock()
		body, ok := credits[key]
		switch {
		case !ok:
			http.Error(w, `{"error":{"message":"invalid key"}}`, http.StatusUnauthorized)
		case r.URL.Path == "/v1/credits":
			fmt.Fprint(w, body)
		case r.URL.Path == "/v1/model/info":
			fmt.Fprint(w, cliBLCatalogue)
		default:
			http.NotFound(w, r)
		}
	}))
	restore := boundless.SetBaseURLForTest(srv.URL)
	t.Cleanup(func() { restore(); srv.Close() })
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), seen...)
	}
}

// noRead fails the test if anything reads it.
type noRead struct{ t *testing.T }

func (r noRead) Read([]byte) (int, error) {
	r.t.Error("stdin was read")
	return 0, io.EOF
}

// AC8: creds add-key --provider boundless --model … stores the selection.
func TestCredsAddKeyBoundless(t *testing.T) {
	cliBLFake(t, map[string]string{"bl-test-key": `{"balance":0}`})
	path, db := cliDB(t)
	var stdout, stderr bytes.Buffer
	code := addKey(context.Background(),
		[]string{"--provider", "boundless", "--model", "glm-5.3-flash", "--model", "moonshotai/kimi-k3.1-pro", "--db", path},
		strings.NewReader("bl-test-key\n"), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "provider=boundless") || !strings.Contains(stdout.String(), "models=2") ||
		!strings.Contains(stdout.String(), "endpoint=https://api.inference.boundless.network") {
		t.Fatalf("stdout = %q", stdout.String())
	}
	if !strings.Contains(stderr.String(), "warning: the Boundless key has no allowance or credit left") {
		t.Fatalf("stderr = %q", stderr.String())
	}
	list, err := creds.List(context.Background(), db)
	if err != nil || len(list) != 1 || list[0].Provider != provider.Boundless || list[0].Models[0].ID != "z-ai/glm-5.3-flash" {
		t.Fatalf("stored %+v (%v)", list, err)
	}
	for _, tc := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"--provider", "boundless", "--endpoint", "https://evil.example", "--model", "x"}, 2, "Boundless has a fixed endpoint"},
		{[]string{"--provider", "boundless"}, 1, "select at least one Boundless model"},
	} {
		stderr.Reset()
		code := addKey(context.Background(), append(tc.args, "--db", path), strings.NewReader("bl-other-key"), &stdout, &stderr)
		if code != tc.code || !strings.Contains(stderr.String(), tc.want) {
			t.Errorf("%v: exit %d, stderr %q", tc.args, code, stderr.String())
		}
	}
}

// AC8: creds boundless-models lists a key's catalogue from stdin, or a stored
// Boundless credential's with --id (stdin unread); --id of another provider
// and a terminal on stdin exit 2.
func TestCredsBoundlessModels(t *testing.T) {
	seen := cliBLFake(t, map[string]string{"bl-test-key": `{}`, "bl-stored-key": `{}`})
	path, db := cliDB(t)
	ctx := context.Background()
	bl, err := creds.InsertKeyWithModels(ctx, db, provider.Boundless, "bl", "bl-stored-key", []creds.Model{{ID: "x"}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	glm, err := creds.InsertKey(ctx, db, provider.GLM, "zai", "", "glm-key", "", 1)
	if err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	if code := boundlessModels(ctx, []string{"--search", "FLASH", "--db", path}, strings.NewReader("bl-test-key\n"), &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "ID") || !strings.Contains(lines[1], "z-ai/glm-5.3-flash") ||
		!strings.Contains(lines[1], "202752") || !strings.Contains(lines[1], " 0 ") || !strings.Contains(lines[1], "0.40") || !strings.Contains(lines[1], "1.60") {
		t.Fatalf("output:\n%s", stdout.String())
	}
	if strings.Contains(stdout.String()+stderr.String(), "bl-test-key") {
		t.Fatal("the key was printed")
	}

	stdout.Reset()
	if code := boundlessModels(ctx, []string{"--id", bl.ID, "--db", path}, noRead{t}, &stdout, &stderr); code != 0 ||
		strings.Count(stdout.String(), "\n") != 3 {
		t.Fatalf("--id: exit %d\n%s%s", code, stdout.String(), stderr.String())
	}
	if s := seen(); s[len(s)-1] != "bl-stored-key" {
		t.Fatalf("--id sent %q", s[len(s)-1])
	}

	tty, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer tty.Close()
	before := len(seen())
	for _, tc := range []struct {
		args  []string
		stdin io.Reader
		code  int
		want  string
	}{
		{[]string{"--id", glm.ID}, noRead{t}, 2, "is not a Boundless credential"},
		{[]string{"--id", "cred_missing"}, noRead{t}, 1, "credential not found"},
		{nil, tty, 2, "pipe the key on stdin or pass --id"},
		{nil, strings.NewReader("  \n"), 2, "pipe the key on stdin or pass --id"},
	} {
		stderr.Reset()
		code := boundlessModels(ctx, append(tc.args, "--db", path), tc.stdin, &stdout, &stderr)
		if code != tc.code || !strings.Contains(stderr.String(), tc.want) {
			t.Errorf("%v: exit %d, stderr %q", tc.args, code, stderr.String())
		}
	}
	if len(seen()) != before {
		t.Fatal("a refused call reached Boundless")
	}
	stderr.Reset()
	if code := boundlessModels(ctx, []string{"--db", path}, strings.NewReader("bl-unknown-key"), &stdout, &stderr); code != 1 ||
		!strings.Contains(stderr.String(), "rejected by Boundless") || strings.Contains(stderr.String(), "bl-unknown-key") {
		t.Fatalf("rejected key: exit %d, stderr %q", code, stderr.String())
	}
}

// AC8: creds replace-key swaps an OpenRouter or Boundless key in place; other
// providers exit 2.
func TestCredsReplaceKey(t *testing.T) {
	cliBLFake(t, map[string]string{"bl-fresh-key": `{"balance":5}`})
	path, db := cliDB(t)
	ctx := context.Background()
	models := []creds.Model{{ID: "z-ai/glm-5.3-flash", DisplayName: "z-ai/glm-5.3-flash", ContextWindow: 202752}}
	bl, err := creds.InsertKeyWithModels(ctx, db, provider.Boundless, "team", "bl-expired-key", models, 3)
	if err != nil {
		t.Fatal(err)
	}
	if err := creds.SetStatus(ctx, db, bl.ID, creds.StatusRevoked); err != nil {
		t.Fatal(err)
	}
	glm, err := creds.InsertKey(ctx, db, provider.GLM, "zai", "", "glm-key", "", 1)
	if err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := replaceKey(ctx, []string{bl.ID, "--db", path}, strings.NewReader("bl-fresh-key\n"), &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "replaced the key of "+bl.ID) || strings.Contains(stdout.String()+stderr.String(), "bl-fresh-key") {
		t.Fatalf("stdout %q stderr %q", stdout.String(), stderr.String())
	}
	got, _ := creds.Get(ctx, db, bl.ID)
	if got.AccessToken != "bl-fresh-key" || got.Status != creds.StatusActive || got.Weight != 3 || len(got.Models) != 1 {
		t.Fatalf("stored %+v", got)
	}
	for _, tc := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{glm.ID, "--key", "bl-fresh-key"}, 2, "replace key is only for OpenRouter and Boundless credentials"},
		{[]string{"cred_missing", "--key", "bl-fresh-key"}, 1, "credential not found"},
		{[]string{bl.ID, "--key", "bl-revoked-key"}, 1, "rejected by Boundless"},
		{nil, 2, "usage: creds replace-key <id>"},
	} {
		stderr.Reset()
		args := tc.args
		if args != nil {
			args = append(args, "--db", path)
		}
		code := replaceKey(ctx, args, strings.NewReader(""), &stdout, &stderr)
		if code != tc.code || !strings.Contains(stderr.String(), tc.want) {
			t.Errorf("%v: exit %d, stderr %q", tc.args, code, stderr.String())
		}
	}
}
````

Run: `go test -race -count=1 ./cmd/claude-proxy/`
Expected: `cmd/claude-proxy/boundless_test.go:121:13: undefined: boundlessModels` (build failed)

Step 2: implement

Patch `cmd/claude-proxy/main.go`:

````diff
diff --git a/cmd/claude-proxy/main.go b/cmd/claude-proxy/main.go
index 1c091aa..9ecfc61 100644
--- a/cmd/claude-proxy/main.go
+++ b/cmd/claude-proxy/main.go
@@ -18,6 +18,7 @@ import (
 	"time"
 
 	"github.com/p4u/claude-proxy/internal/admin"
+	"github.com/p4u/claude-proxy/internal/boundless"
 	"github.com/p4u/claude-proxy/internal/claudioapi"
 	"github.com/p4u/claude-proxy/internal/codexgateway"
 	"github.com/p4u/claude-proxy/internal/creds"
@@ -61,6 +62,12 @@ Usage:
                                    [--key KEY] [--label NAME] [--weight N]
                                                  # fixed endpoint; models from openrouter-models
   claude-proxy creds openrouter-models [--search TEXT]   # OpenRouter models with tool calling
+  claude-proxy creds add-key       --provider boundless --model ID [--model ID]...
+                                   [--key KEY] [--label NAME] [--weight N]
+                                                 # fixed endpoint; models from boundless-models
+  claude-proxy creds boundless-models [--search TEXT] [--id CRED]
+                                                 # a key's zero-retention models; key on stdin
+  claude-proxy creds replace-key <id> [--key KEY]   # new key for an OpenRouter or Boundless credential
   claude-proxy creds update <id>   --from FILE   # replace tokens from a fresh login
   claude-proxy creds export        [--db PATH]   # JSONL to stdout
   claude-proxy creds import-bulk   [--db PATH]   # JSONL from stdin
@@ -426,7 +433,7 @@ func runTUI(args []string) {
 
 func runCreds(args []string) {
 	if len(args) == 0 {
-		fmt.Fprintln(os.Stderr, "creds: missing subcommand (import|add-key|openrouter-models|add-custom|set-endpoint|update|export|import-bulk|list|usage|usage-history|disable|enable|rm|refresh|set-weight)")
+		fmt.Fprintln(os.Stderr, "creds: missing subcommand (import|add-key|openrouter-models|boundless-models|replace-key|add-custom|set-endpoint|update|export|import-bulk|list|usage|usage-history|disable|enable|rm|refresh|set-weight)")
 		os.Exit(2)
 	}
 	ctx := context.Background()
@@ -437,6 +444,10 @@ func runCreds(args []string) {
 		credsAddKey(ctx, args[1:])
 	case "openrouter-models":
 		credsOpenRouterModels(ctx, args[1:])
+	case "boundless-models":
+		credsBoundlessModels(ctx, args[1:])
+	case "replace-key":
+		credsReplaceKey(ctx, args[1:])
 	case "set-endpoint":
 		credsSetEndpoint(ctx, args[1:])
 	case "add-custom":
@@ -529,14 +540,14 @@ func addKey(ctx context.Context, args []string, stdin io.Reader, stdout, stderr
 	fs := flag.NewFlagSet("creds add-key", flag.ContinueOnError)
 	fs.SetOutput(stderr)
 	dbPath := fs.String("db", "./proxy.db", "sqlite database path")
-	prov := fs.String("provider", string(provider.GLM), "provider id (glm, mimo, privatemode or openrouter)")
+	prov := fs.String("provider", string(provider.GLM), "provider id (glm, mimo, privatemode, openrouter or boundless)")
 	key := fs.String("key", "", "API key (omit to read from stdin)")
 	label := fs.String("label", "", "display label (defaults to the provider id)")
 	plan := fs.String("plan", "", "plan tier label, e.g. lite|pro|max (display only)")
 	endpoint := fs.String("endpoint", "", "endpoint name (e.g. sgp|ams|cn) or full https:// URL; empty = provider default")
 	weight := fs.Int("weight", 0, "selection weight (0 = provider default)")
 	var models multiFlag
-	fs.Var(&models, "model", "OpenRouter model ID to serve (repeatable; --provider openrouter only)")
+	fs.Var(&models, "model", "model ID to serve (repeatable; --provider openrouter or boundless only)")
 	if err := fs.Parse(args); err != nil {
 		if errors.Is(err, flag.ErrHelp) {
 			return 0
@@ -632,6 +643,133 @@ func openRouterModels(ctx context.Context, args []string, stdout, stderr io.Writ
 	return 0
 }
 
+// credsBoundlessModels lists the zero-retention models with tool calling a
+// Boundless key may select, the IDs creds add-key --provider boundless
+// --model accepts.
+func credsBoundlessModels(ctx context.Context, args []string) {
+	if code := boundlessModels(ctx, args, os.Stdin, os.Stdout, os.Stderr); code != 0 {
+		os.Exit(code)
+	}
+}
+
+// boundlessModels is credsBoundlessModels with its streams injected. The
+// catalogue is per key: the key comes from stdin, or with --id from a stored
+// Boundless credential, never from another provider's.
+func boundlessModels(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
+	fs := flag.NewFlagSet("creds boundless-models", flag.ContinueOnError)
+	fs.SetOutput(stderr)
+	dbPath := fs.String("db", "./proxy.db", "sqlite database path")
+	id := fs.String("id", "", "use the key of this Boundless credential instead of stdin")
+	search := fs.String("search", "", "show only models whose ID contains TEXT")
+	if err := fs.Parse(args); err != nil {
+		if errors.Is(err, flag.ErrHelp) {
+			return 0
+		}
+		return 2
+	}
+	var key string
+	if *id != "" {
+		db, err := store.Open(*dbPath)
+		if err != nil {
+			fmt.Fprintf(stderr, "open db %s: %v\n", *dbPath, err)
+			return 1
+		}
+		c, err := creds.Get(ctx, db, *id)
+		db.Close()
+		if err != nil {
+			fmt.Fprintf(stderr, "boundless-models: %v\n", err)
+			return 1
+		}
+		if provider.Get(c.Provider).ID != provider.Boundless {
+			fmt.Fprintf(stderr, "boundless-models: %s is not a Boundless credential\n", *id)
+			return 2
+		}
+		key = c.AccessToken
+	} else {
+		// A terminal on stdin would block silently waiting for a key.
+		if f, ok := stdin.(*os.File); ok && isTerminal(f) {
+			fmt.Fprintln(stderr, "boundless-models: pipe the key on stdin or pass --id")
+			return 2
+		}
+		raw, err := io.ReadAll(stdin)
+		if err != nil {
+			fmt.Fprintf(stderr, "boundless-models: read stdin: %v\n", err)
+			return 1
+		}
+		if key = strings.TrimSpace(string(raw)); key == "" {
+			fmt.Fprintln(stderr, "boundless-models: pipe the key on stdin or pass --id")
+			return 2
+		}
+	}
+	list, err := boundless.Catalogue(ctx, key)
+	if err != nil {
+		fmt.Fprintf(stderr, "boundless-models: %v\n", err)
+		return 1
+	}
+	needle := strings.ToLower(strings.TrimSpace(*search))
+	fmt.Fprintf(stdout, "%-56s  %9s  %8s  %10s  %10s\n", "ID", "CONTEXT", "OUTPUT", "$IN/MTOK", "$OUT/MTOK")
+	for _, m := range list {
+		if needle != "" && !strings.Contains(strings.ToLower(m.ID), needle) {
+			continue
+		}
+		fmt.Fprintf(stdout, "%-56s  %9d  %8d  %10.2f  %10.2f\n", m.ID, m.ContextLength, m.MaxOutput, m.PromptPrice, m.CompletionPrice)
+	}
+	return 0
+}
+
+// credsReplaceKey gives an OpenRouter or Boundless credential a new key,
+// keeping its models, label, weight, counters and conversation pins.
+func credsReplaceKey(ctx context.Context, args []string) {
+	if code := replaceKey(ctx, args, os.Stdin, os.Stdout, os.Stderr); code != 0 {
+		os.Exit(code)
+	}
+}
+
+// replaceKey is credsReplaceKey with its streams injected.
+func replaceKey(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
+	// Positional first, flags after, as for set-endpoint.
+	if len(args) < 1 || strings.HasPrefix(args[0], "-") {
+		fmt.Fprintln(stderr, "usage: creds replace-key <id> [--key KEY] [--db PATH]   # key on stdin when --key is omitted")
+		return 2
+	}
+	fs := flag.NewFlagSet("creds replace-key", flag.ContinueOnError)
+	fs.SetOutput(stderr)
+	dbPath := fs.String("db", "./proxy.db", "sqlite database path")
+	key := fs.String("key", "", "new API key (omit to read from stdin)")
+	if err := fs.Parse(args[1:]); err != nil {
+		if errors.Is(err, flag.ErrHelp) {
+			return 0
+		}
+		return 2
+	}
+	apiKey := strings.TrimSpace(*key)
+	if apiKey == "" {
+		raw, err := io.ReadAll(stdin)
+		if err != nil {
+			fmt.Fprintf(stderr, "replace-key: read stdin: %v\n", err)
+			return 1
+		}
+		apiKey = strings.TrimSpace(string(raw))
+	}
+	db, err := store.Open(*dbPath)
+	if err != nil {
+		fmt.Fprintf(stderr, "open db %s: %v\n", *dbPath, err)
+		return 1
+	}
+	defer db.Close()
+	c, err := ingest.ReplaceKey(ctx, db, args[0], apiKey)
+	if err != nil {
+		fmt.Fprintf(stderr, "replace-key: %v\n", err)
+		if errors.Is(err, ingest.ErrKeyNotReplaceable) {
+			return 2
+		}
+		return 1
+	}
+	fmt.Fprintf(stdout, "replaced the key of %s  provider=%s  label=%s  status=%s  models=%d\n",
+		c.ID, c.Provider, c.Label, c.Status, len(c.Models))
+	return 0
+}
+
 // credsAddCustom probes an arbitrary Anthropic-compatible host and adds it.
 // Everything the host will tell us is discovered rather than asked for; --model
 // is only needed when the discovered catalogue is wrong or incomplete.
````

Run: `go build ./... && go vet ./... && go test -race -count=1 ./cmd/claude-proxy/`
Expected: `ok  	github.com/p4u/claude-proxy/cmd/claude-proxy`

Step 3: commit
`git add -- cmd/claude-proxy/boundless_test.go && git commit -m "feat(cli): boundless models and replace key commands" -- cmd/claude-proxy/main.go cmd/claude-proxy/boundless_test.go`

Interfaces this task provides to later tasks:
- `func boundlessModels(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int`
- `func replaceKey(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int`
- subcommands `creds boundless-models`, `creds replace-key`

### Task 11: docs

Model: haiku   Repo: /home/p4u/claude-proxy   Files: CLAUDE.md, README.md, docs/WEBUI.md

Goal: the shared flag rules, the Boundless provider section (catalogue, routing, 402/403/429, zero retention checked at
selection time, key expiry and Replace key, card, TUI detection change, `/v1/claudio/models` label, backups, rollback),
README section and the web API contract (AC12).

Step 1: write the failing test
Run: `grep -c "Boundless" CLAUDE.md README.md docs/WEBUI.md; grep -n "replace-key\|boundless_credit\|/api/boundless/models\|this key could be MiMo or Boundless" CLAUDE.md README.md docs/WEBUI.md`
Expected: `CLAUDE.md:0`, `README.md:0`, `docs/WEBUI.md:0` and no grep matches.

Step 2: implement

Patch `CLAUDE.md`:

````diff
diff --git a/CLAUDE.md b/CLAUDE.md
index 975ab1e..2fefd3f 100644
--- a/CLAUDE.md
+++ b/CLAUDE.md
@@ -8,7 +8,7 @@ This file provides guidance to Claude Code (claude.ai/code) when working with co
 
 It serves `/v1/*` as a transparent pass-through for Anthropic-compatible upstreams, swapping in a managed credential's `Authorization` header. Custom OpenAI-compatible hosts are translated at the boundary while clients still speak the Anthropic Messages API. This is what Claude Code clients connect to.
 
-Nine provider modes are supported (`internal/provider`): **Anthropic** OAuth subscriptions, **Z.AI GLM** coding plans, **Xiaomi MiMo** token plans, **OpenAI Codex** and **Google Gemini** subscriptions through a private CLIProxyAPI sidecar, **Privatemode** confidential inference through Edgeless Systems' attesting privatemode-proxy sidecar, **OpenRouter** API keys with an operator-chosen model selection, and dynamic **custom Anthropic** or **custom OpenAI-compatible** hosts. The provider that serves a request is decided by the model the client asked for, so a user picks a GLM, GPT, Gemini, or custom-host model in Claude Code's `/model` picker and it just works. See [Providers](#providers-multi-upstream).
+Ten provider modes are supported (`internal/provider`): **Anthropic** OAuth subscriptions, **Z.AI GLM** coding plans, **Xiaomi MiMo** token plans, **OpenAI Codex** and **Google Gemini** subscriptions through a private CLIProxyAPI sidecar, **Privatemode** confidential inference through Edgeless Systems' attesting privatemode-proxy sidecar, **OpenRouter** and **Boundless** API keys with an operator-chosen model selection, and dynamic **custom Anthropic** or **custom OpenAI-compatible** hosts. The provider that serves a request is decided by the model the client asked for, so a user picks a GLM, GPT, Gemini, or custom-host model in Claude Code's `/model` picker and it just works. See [Providers](#providers-multi-upstream).
 
 ## Build & Test Commands
 
@@ -140,6 +140,7 @@ The provider registry also contains these non-default modes:
 | OpenAI Codex | private CLIProxyAPI sidecar; accounts live there | sidecar translates the Anthropic request to OpenAI | `gpt-*` → `claude-gpt-*` |
 | Google Gemini | same sidecar, Antigravity OAuth accounts | sidecar translates the Anthropic request to Gemini | `gemini-*` → `claude-gemini-*` (+ `[1m]`) |
 | OpenRouter | fixed `https://openrouter.ai/api`; models = the selection stored on each key | pass-through on both surfaces; only selected models are served | `<id>` → `claude-or-<id>` (+ `[1m]` at ≥1M) |
+| Boundless | fixed `https://api.inference.boundless.network`; models = the zero-retention selection stored on each key | pass-through on both surfaces; only selected models are served; never captured | `<id>` → `claude-boundless-<id>` (+ `[1m]` at ≥1M) |
 | Custom Anthropic | per-credential URL and model catalogue | Anthropic Messages pass-through | native ID → `claude-<id>` |
 | Custom OpenAI | per-credential URL and model catalogue | `internal/proxy/openai.go` translates Chat Completions | native ID → `claude-openai-<id>` |
 
@@ -610,13 +611,38 @@ the attested worker, but claude-proxy itself reads them to route.
   Watchtower only updates `claude-proxy`. `data/privatemode/` holds the
   sidecar's manifest transparency log.
 
-### OpenRouter (`provider.OpenRouter`, `internal/openrouter`, `proxy/openrouter.go`)
+### Selection-key rules (`SelectedModels`, `PrepaidCredit`, `Strip1MSuffix`)
+
+OpenRouter and Boundless share their routing rules through three `Provider`
+flags, so nothing in `proxy` or `pool` tests either by name:
+
+- `SelectedModels`: the catalogue is the union of the models stored on the
+  provider's active and limited keys (`customModels` → `augment1M` →
+  `advertise`); only those are served (`selectedModel`, `proxy/selected.go`),
+  anything else gets the local 404 from `refuseUnselected` ("proxy: model <m>
+  is not selected on any <Name> key", log line "model not selected; refused"
+  with `provider`). Outside `proxy` the flag also picks the model-picker
+  flows: `ImportKey` refuses such a provider, the web UI and CLI accept
+  `models` only for it, and the TUI asks for model IDs instead of an endpoint.
+- `PrepaidCredit`: a 402 on `POST /v1/messages` or `/openai/v1/chat/completions`
+  rests the key for 10 minutes (`prepaidCreditCooldown`) and drops its cached
+  credit (`forgetCredit`, a two-case switch on the provider); a 402 or 403
+  never starts a suspension streak; a pin on a limited key moves to an active
+  key of the same provider (`bindOnce`).
+- `Strip1MSuffix`: `WireModel` removes a trailing `[1m]`.
+
+Which importer, resolver, catalogue and credit reader runs is a switch on the
+provider: `ingest.ImportSelectedKey`, `ingest.ResolveSelectedModels`,
+`ingest.ReplaceKey`, `proxy.forgetCredit` and the web UI's `readCredit`. The
+two metadata packages share the sanitising rules in `internal/modelmeta`.
+
+### OpenRouter (`provider.OpenRouter`, `internal/openrouter`, `proxy/selected.go`)
 
 An OpenRouter API key serves any model of OpenRouter's catalogue, billed per
 token from the key's credit. The operator adds a key and ticks the models it
 may serve; nothing else is asked.
 
-- **Fixed endpoint** (`Provider.FixedEndpoint`, true only here):
+- **Fixed endpoint** (`Provider.FixedEndpoint`, true for OpenRouter and Boundless):
   `ResolveBaseURL` ignores a stored `base_url`, `ResolveEndpoint` refuses any
   non-empty choice, `ImportKey` refuses `openrouter` ("use the OpenRouter
   flow"), and `UpdateKeyEndpoint` / `POST /api/credentials/{id}/endpoint`
@@ -640,7 +666,7 @@ may serve; nothing else is asked.
   precedes the first `/`, otherwise it falls through to the custom and alias
   lookups (OpenRouter IDs contain `/`). Sticky keys are `openrouter:<conv>`,
   not model-scoped: any key serves any model.
-- **Only selected models are served** (`openRouterSelected`,
+- **Only selected models are served** (`selectedModel`,
   `refuseUnselected`): any other `claude-or-*` / `openrouter/*` model gets a
   local 404 (`not_found_error`, or `model_not_found` on `/openai/v1`) with
   `X-Router-Reason: model-not-selected`, before the user limit and any
@@ -651,7 +677,7 @@ may serve; nothing else is asked.
   OpenAI-shaped 429 on the latter.
 - **402 = out of credit**: on `POST /v1/messages` or `/openai/v1/chat/completions`
   an OpenRouter 402 marks the key `limited` for 10 minutes
-  (`openRouterCreditCooldown`), is relayed unchanged without a synthesized
+  (`prepaidCreditCooldown`), is relayed unchanged without a synthesized
   `Retry-After`, drops the key's cached credit (`openrouter.Forget`) and logs
   WARN "upstream 402; marked credential limited". It counts as one error and
   never starts an account-suspension streak (see #27 above): a topped-up key
@@ -683,6 +709,75 @@ may serve; nothing else is asked.
   Anthropic first-party provider"; other models depend on OpenRouter's
   translation. Prompt capture applies as for other non-Privatemode providers.
 
+### Boundless (`provider.Boundless`, `internal/boundless`)
+
+A Boundless API key (`https://api.inference.boundless.network`, Anthropic
+Messages and Chat Completions natively) serves its team's plan, billed against
+the plan allowance and then the team's credit. The operator adds a key and
+ticks models; only **zero-retention** models are offered. Same flags as
+OpenRouter (`SelectedModels`, `PrepaidCredit`, `Strip1MSuffix`), plus
+`NoPromptCapture`: Boundless requests never reach `prompt_log` or
+conversation capture; `request_log` keeps metadata and tokens.
+
+- **Catalogue per key** (`boundless.Catalogue`): one `GET /v1/model/info`
+  with the key (`/v1/models` publishes no input window). Kept: `data_retention`
+  the string `zdr`, `supports_function_calling` true, a valid ID not ending in
+  `[1m]` and not starting `claude-boundless-`; a bare alias whose namespaced
+  twin is kept (`glm-5.3-flash` = `z-ai/glm-5.3-flash`) is dropped.
+  `ContextLength` = `max_input_tokens` when positive, else 0 (no window, no
+  `[1m]` row, never guessed). Names are the IDs. Cached 10 min per SHA-256 of
+  the key, 16 keys (oldest fetch evicted), one fetch in flight per key; a
+  401/403 evicts the key's entry; other failures serve the key's last good
+  list for up to an hour. Bodies capped at 1 MiB / 1,000 entries.
+- **Adding a key costs nothing** (`ingest.ImportBoundlessKey`): `GET
+  /v1/credits` verifies it; IDs resolve case-insensitively against the key's
+  catalogue, a bare alias to its one namespaced twin; unknown IDs are refused
+  ("not a Boundless zero-retention model with tool calling"). A key with no
+  plan allowance left and no credit, or over its own budget, is stored with a
+  warning. Zero retention is checked when a model is selected, not on each
+  request. *Edit models* lists a stored model Boundless no longer offers as
+  zero-retention **unticked**, so saving without re-ticking drops it.
+- **Routing**: `claude-boundless-<id>` (alias-only; `[1m]` stripped) and
+  `boundless/<id>` on `/openai/v1`; sticky keys `boundless:<conv>`, not
+  model-scoped: every key of the pool serves every selected model, so keys of
+  one team and plan are interchangeable and keys on different plans are not
+  supported in one pool (a key whose plan lacks a model answers 403, relayed
+  and booked as one error). `count_tokens` is forwarded for selected models.
+- **402 / 403 / 429**: any 402 on a generation path rests the key 10 minutes
+  whatever its `code` (the cooldown ignores `plan.period_end`, so an
+  exhausted key is probed about once per 10 minutes until the plan renews); a
+  402 or 403 never suspends; a 429 (also the daily `service_quota_exceeded`)
+  is the ordinary 429 path and the pin moves meanwhile.
+- **Key expiry**: Boundless keys expire 1-90 days after creation and nothing
+  reports when; the credential turns `revoked` on its first 401. **Replace
+  key** (`ingest.ReplaceKey`; web UI card menu, `POST
+  /api/credentials/{id}/key`, `creds replace-key <id>`) checks the new key for
+  free, then in one transaction (`creds.ReplaceKey`) writes it, sets `active`
+  and clears `retry_after`, the suspension and the error streak; models,
+  label, weight, counters and pins are kept and the credit reading is dropped.
+  It serves OpenRouter keys too (provisioning/expired keys refused as at add
+  time) and is refused for every other provider.
+- **Card**: `/api/usage/current` adds `boundless_credit` per active or limited
+  key from `boundless.Credit` (`/v1/credits`, 60 s cache like OpenRouter's),
+  fetched concurrently with OpenRouter's readings under the one 2 s budget.
+  The card shows the plan meter (used / allowance, reset date), the credit
+  balance and the key budget, then the metered rows. Display only.
+- **Web catalogue route**: `POST /api/boundless/models` takes exactly one of
+  `{api_key}` (add flow) or `{credential_id}` (edit flow); the credential must
+  be a Boundless one, checked before any outbound call, so no other
+  provider's token can reach Boundless. The key is never echoed or logged.
+- **TUI detection**: with the provider left blank, `sk-or-` is OpenRouter,
+  `tp-` MiMo, no prefix GLM, and any other `sk-` key is refused ("this key
+  could be MiMo or Boundless; name the provider") with nothing sent: MiMo's
+  verification would otherwise send a Boundless key to Xiaomi.
+- `/v1/claudio/models` labels the rows `boundless` (`provider.ForModel`).
+- **Backups** as for OpenRouter: `creds export` writes a Boundless key as an
+  OAuth-shaped line with no provider or models, which `import-bulk` refuses.
+- **Rollback** as for OpenRouter: an older binary resolves `boundless` to
+  Anthropic and would send the key to Anthropic's usage API. Before deploying
+  an older image (a pushed revert is one), `creds rm` every Boundless and
+  OpenRouter credential; re-add them after rolling forward.
+
 ### OpenAI-compatible API (`proxy/openaiapi.go`, base `/openai/v1`)
 
 Non-Claude-Code agents (Pi, opencode, any OpenAI SDK) connect to
@@ -698,10 +793,11 @@ to the UI's cookie auth).
   per-user `cache_salt`), Codex and Gemini (CLIProxyAPI's `/v1/chat/completions`,
   verified on production 2026-10-15 with an unknown-model probe), and custom
   OpenAI hosts (`base_url` already ends in its version, so `/chat/completions` is
-  appended), and OpenRouter. Anthropic, GLM and MiMo would need a reverse
+  appended), OpenRouter and Boundless. Anthropic, GLM and MiMo would need a reverse
   translator and are not listed; they stay on the Anthropic surface.
 - **Model IDs are `<provider>/<native id>`** (`privatemode/glm-5.3`,
-  `codex/gpt-5.5`, `custom_openai/<declared>`, `openrouter/moonshotai/kimi-k2`);
+  `codex/gpt-5.5`, `custom_openai/<declared>`, `openrouter/moonshotai/kimi-k2`,
+  `boundless/z-ai/glm-5.3-flash`);
   the claude-* aliases also route. A prefix that is not a provider ID falls
   through to the custom and alias lookups, since model IDs may contain `/`.
   The list is derived from the shared catalogue (`GetCatalogue`), minus
@@ -752,6 +848,8 @@ shorten(agentID)`; see [Subagents on their own subscriptions](#subagents-on-thei
 | `internal/webui/` | Embedded browser dashboard (`go:embed`), served at `/` when `CLAUDE_PROXY_UI_PASSWORD` or single sign-on (`CLAUDE_PROXY_OAUTH_*`, replaces the password) is set (old `/ui` 308-redirects); cookie-authenticated JSON API under `/api` (contract: `docs/WEBUI.md`) |
 | `internal/provider/` | Per-upstream behaviour table (base URL, model prefixes, refreshability, usage API, `[1m]` support) |
 | `internal/openrouter/` | OpenRouter metadata: filtered, sanitised catalogue (`Catalogue`), free key check (`CheckKey`) and cached credit (`Credit`, `Cached`, `Forget`); `SetBaseURLForTest` for other packages' tests |
+| `internal/boundless/` | Boundless metadata: per-key zero-retention catalogue (`Catalogue`), free key check (`CheckKey`) and cached credits (`Credit`, `Cached`, `Forget`); `SetBaseURLForTest` for other packages' tests |
+| `internal/modelmeta/` | Model ID and name sanitising shared by `internal/openrouter` and `internal/boundless` |
 | `internal/codexgateway/` | Private CLIProxyAPI client, sanitized Codex OAuth/account management, and synthetic gateway-credential reconciliation |
 | `internal/proxy/` | Proxy-mode HTTP handler + `AuthMiddleware` (two-tier auth, request logging); `routing.go` maps model → provider |
 | `internal/pool/` | Usage-aware weighted-random selection + sticky conversation→credential binding |
@@ -903,7 +1001,7 @@ without storing raw upstream error text.
 ### Storage Schema (SQLite)
 
 Tables (`internal/store/schema.go`), among them `plugins` and `plugin_env` (claudio plugins, env values are secrets), `routing_event` (hashed routing audit, see Selection Algorithm), `codex_account_weight` (operator base weights for sidecar accounts), `app_secret` (secrets generated once and kept across restarts, e.g. UI session signing; never exposed) and `user_tokens.email` (unique when set, partial index added in the ALTER list): `credentials` (incl. `provider`:
-`anthropic` | `glm` | `mimo` | `codex` | `gemini` | `privatemode` | `openrouter` | `custom` | `custom_openai`, added via
+`anthropic` | `glm` | `mimo` | `codex` | `gemini` | `privatemode` | `openrouter` | `boundless` | `custom` | `custom_openai`, added via
 the swallow-duplicate `ALTER TABLE` mechanism — its `DEFAULT 'anthropic'` is
 what migrates existing rows, no backfill needed),
 `credentials.status_reason` / `status_since` and the `error_streak*` columns hold account-level suspension state (`suspended` is set only by `creds.RecordError`, and lifted by `SetStatus`, an endpoint change (`ingest.UpdateKeyEndpoint`), a token reconnect (`UpdateTokensWithSubscription`), or a generation success that started after the suspension (`MarkSuccess`)); `conversations` (whose `id` is the provider-qualified sticky key), `rr_cursor` (legacy round-robin state), `user_tokens` (named bearer tokens, plus the per-user usage cap `limit_output_tokens` / `limit_window_seconds`, `0` = unlimited, `block_suggestions` = suppress Claude Code's prompt-suggestion requests, and `spread_subagents` = give each Claude Code subagent its own binding, default `1`), `request_log` (one row per forwarded request, for per-user stats), `usage_history` (utilization snapshots driving selection), `prompt_log` (last user prompt per `POST /v1/messages`, `user_token_id` FK `ON DELETE SET NULL`; never stores responses, gated + retained by `CLAUDE_PROXY_PROMPT_RETENTION_DAYS`, captured in `internal/proxy/promptcapture.go` and pruned by its hourly janitor), `conversation_message` (opt-in whole-conversation capture: `UNIQUE(conv_id, seq)` where `seq` is the message's index in the request's `messages` array, so re-sent history is idempotent; same retention window and janitor as `prompt_log`). Deleting a credential cascades to `usage_history` (`ON DELETE CASCADE`); `conversations` bindings are cleared inside `creds.Delete`'s transaction, since older DBs created that FK without a cascade clause. `request_log` additionally carries per-request token usage columns (`model`, `input_tokens`, `output_tokens`, `cache_creation_tokens`, `cache_read_tokens`), added via the existing swallow-duplicate `ALTER TABLE` migration mechanism and populated by `internal/proxy/usagecapture.go` from the tee'd response stream (SSE and non-streaming JSON) — this feeds the web UI's token stats and never affects what the client receives. Core dependency: `modernc.org/sqlite` (pure Go, no CGO required); `guptarohit/asciigraph` for usage charts and `charmbracelet/bubbletea`+`lipgloss`+`bubbles` for the management TUI.
@@ -997,9 +1095,11 @@ TUI keys — Credentials tab: `r` refresh token, `u` update token from a fresh l
 `.credentials.json` directly (multi-line; `ctrl+s` to import). Users tab: `c` create,
 `R` rotate token, `d` disable/enable, `x` delete. `tab` switches tabs, `q` quits.
 
-TUI keys also include `k` — add a static API key (GLM, MiMo, Privatemode or
-OpenRouter; an `sk-or-` key is detected as OpenRouter and asks for model IDs
-instead of an endpoint).
+TUI keys also include `k` — add a static API key (GLM, MiMo, Privatemode,
+OpenRouter or Boundless). With the provider left blank an `sk-or-` key is
+OpenRouter, `tp-` MiMo and a key with no prefix GLM; any other `sk-` key could
+be MiMo or Boundless and is refused until the provider is named. OpenRouter
+and Boundless ask for model IDs instead of an endpoint.
 
 ### Adding a GLM (Z.AI) or MiMo API key
 
@@ -1011,6 +1111,10 @@ make add-key PROVIDER=glm LABEL=zai-main            # prompts for the key
 make add-key PROVIDER=mimo LABEL=mimo-main ENDPOINT=sgp  # regional Token Plan key
 claude-proxy creds openrouter-models --search kimi        # OpenRouter IDs with tool calling
 echo "$OR_KEY" | claude-proxy creds add-key --provider openrouter --model <id-from-the-list>
+echo "$BL_KEY" | claude-proxy creds boundless-models --search glm   # the key's zero-retention IDs
+echo "$BL_KEY" | claude-proxy creds add-key --provider boundless --model <id-from-the-list>
+claude-proxy creds boundless-models --id cred_xxx                  # a stored key's catalogue
+echo "$NEW_KEY" | claude-proxy creds replace-key cred_xxx          # OpenRouter/Boundless: new key, same credential
 ```
 
 The key is verified with a live `POST /v1/messages` using `max_tokens:1` before
@@ -1113,7 +1217,7 @@ cat f.jsonl | make import-credentials  # Restore from backup
 
 Weights default: `max/team/enterprise=5`, `pro=1` (derived from subscription tier in the credential file).
 
-CLI equivalents live under `claude-proxy creds <import|add-key|openrouter-models|set-endpoint|add-custom|update|export|import-bulk|list|usage|usage-history|disable|enable|rm|refresh|set-weight>`.
+CLI equivalents live under `claude-proxy creds <import|add-key|openrouter-models|boundless-models|replace-key|set-endpoint|add-custom|update|export|import-bulk|list|usage|usage-history|disable|enable|rm|refresh|set-weight>`.
 
 ## User Token Management (multi-user auth)
 
````

Patch `README.md`:

````diff
diff --git a/README.md b/README.md
index a49874e..8ddaaa5 100644
--- a/README.md
+++ b/README.md
@@ -70,8 +70,8 @@ to keep them alive.
 - **Multiple providers** — Anthropic subscriptions, OpenAI-compatible custom
   hosts, [Z.AI GLM](https://docs.z.ai/devpack/tool/claude) coding plans, and
   [Xiaomi MiMo](https://mimo.mi.com/docs/en-US/tokenplan/integration/claudecode)
-  token plans, Privatemode and [OpenRouter](https://openrouter.ai) keys in one
-  pool. Their models appear in Claude Code's `/model` picker and are
+  token plans, Privatemode, [OpenRouter](https://openrouter.ai) and
+  [Boundless](https://boundless.network) keys in one pool. Their models appear in Claude Code's `/model` picker and are
   selectable transparently.
 - **Sticky binding** — each Claude Code conversation pins to a single credential (the binding is persisted across restarts); a long-lived pin may move to a substantially better-provisioned Anthropic subscription after an API header notice; `REBALANCE_SESSIONS=0` disables it.
 - **Usage-aware weighted selection** for new conversations: each credential's score combines its configured weight with its live 7-day usage headroom and how close that window is to resetting, and a credential that has hit either the 5h or the 7d limit is excluded entirely. Default weights: `max`/`team`/`enterprise` = 5, `pro` = 1.
@@ -532,6 +532,46 @@ OpenRouter key, rotate the key at OpenRouter. A revert of this change pushed
 to main is such a deploy (CI, `:latest`, Watchtower, automatic): remove the
 OpenRouter credentials first, then push the revert.
 
+## Boundless
+
+A [Boundless](https://boundless.network) key serves the models you tick for
+it, billed against its team's plan allowance and then its credit. Only
+zero-retention models with tool calling are offered. The endpoint is fixed
+(`https://api.inference.boundless.network`); you supply the key and the models.
+
+```bash
+echo "$BL_KEY" | claude-proxy creds boundless-models --search glm     # the key's models, context, prices
+echo "$BL_KEY" | claude-proxy creds add-key --provider boundless \
+  --model <id-from-the-list> --label boundless-team
+```
+
+The web UI's *Add credential → Boundless* loads the key's models after you
+enter it (*Load models*), and *Edit models* on the key's card changes the
+selection later. The TUI's `k` accepts `boundless` and asks for model IDs; the
+provider must be named, because a bare `sk-` key could be MiMo's or Boundless's
+(the TUI no longer guesses MiMo for it). The key is checked with Boundless's
+free `GET /v1/credits`, so adding it spends nothing.
+
+- Claude Code sees `claude-boundless-<id>` (with a `[1m]` row for 1M-token
+  models); OpenAI clients see `boundless/<id>` on `/openai/v1`.
+- Only ticked models are served; any other model gets a local `404`.
+- Prompts sent through Boundless are **never stored** by this proxy; token
+  counts are still recorded.
+- A key that runs out of allowance and credit (`402`) rests for 10 minutes;
+  its conversations move to another active Boundless key. Every key in the
+  pool serves every ticked model, so use keys of one team and plan.
+- The Subscriptions page shows the plan allowance (used of allowance, reset
+  date), the credit balance and the key budget, next to the metered tokens.
+- **Keys expire** 1 to 90 days after they are created (create 90-day keys).
+  An expired key turns the credential `revoked`; *Replace key* on its card, or
+  `echo "$NEW_KEY" | claude-proxy creds replace-key <id>`, swaps in a new key
+  and keeps the models, label, weight and conversations. Replace key works
+  for OpenRouter keys too.
+
+**Rollback:** as for OpenRouter, an older image does not know `boundless`.
+Before deploying an older image, or pushing a revert, delete every Boundless
+and OpenRouter credential (`creds rm <id>`) and add them again afterwards.
+
 ## OpenAI-compatible API
 
 Agents that speak OpenAI Chat Completions (Pi, opencode, the OpenAI SDKs)
````

Patch `docs/WEBUI.md`:

````diff
diff --git a/docs/WEBUI.md b/docs/WEBUI.md
index 67b2992..6eb1e5a 100644
--- a/docs/WEBUI.md
+++ b/docs/WEBUI.md
@@ -199,7 +199,15 @@ value claims.
   (USD; `limit_usd`/`remaining_usd` absent for a key without a limit,
   `expires_at` for one without expiry). Read from OpenRouter's `GET /key`,
   cached 60 s; the handler waits at most 2 s and a slower fetch fills the cache
-  for the next poll, so a card shows the last reading or none. Codex rows (`provider: "codex"`) carry OpenAI's
+  for the next poll, so a card shows the last reading or none. Boundless rows
+  whose status is active or limited add `boundless_credit` when a reading
+  exists: `{balance_usd, key_limit_usd?, key_spent_usd, plan?: {name,
+  allowance_usd, used_usd, left_usd, percent, period_end?, status},
+  checked_at}` (USD; `key_limit_usd` absent for a key without a budget, `plan`
+  absent when `/v1/credits` reports none or its allowance is not positive,
+  `period_end` (RFC 3339) absent when unknown). Read from Boundless's `GET
+  /v1/credits`, cached 60 s, fetched concurrently with the OpenRouter
+  readings under the same 2 s budget. Display only. Codex rows (`provider: "codex"`) carry OpenAI's
   plan name in `subscription_type` (`team`, `prolite`, …) and only the windows
   OpenAI enforces: `seven_day_scoped` is never present, and a plan without a
   5-hour limit (`prolite`) sets `five_hour.absent: true`, which the UI reads
@@ -216,7 +224,7 @@ value claims.
 ### Credential management (wraps `internal/creds`, `internal/ingest`)
 - `GET /api/credentials` → extended `credView` (reuse fields from `internal/admin`),
   including `provider` (`anthropic` | `glm` | `mimo` | `codex` | `gemini` |
-  `privatemode` | `custom` | `custom_openai`), optional `rate_limit_tier`, and `has_usage_api`. The latter is
+  `privatemode` | `openrouter` | `boundless` | `custom` | `custom_openai`), optional `rate_limit_tier`, and `has_usage_api`. The latter is
   false for providers publishing no utilization endpoint; the UI uses it to hide
   the usage meters, the expiry date and the OAuth-only row actions (Refresh,
   Update tokens) rather than showing 0% and a synthetic far-future date.
@@ -247,8 +255,13 @@ value claims.
   `privatemode` (verified through the privatemode-proxy sidecar), or
   `openrouter` with `models: ["<openrouter id>", …]` (`ingest.ImportOpenRouterKey`:
   verified free at OpenRouter's `GET /key`, IDs resolved against its
-  catalogue, response may carry `warning` for a key with no credit left).
-  `models` for another provider, or an `endpoint` for OpenRouter, is `400`.
+  catalogue, response may carry `warning` for a key with no credit left), or
+  `boundless` with `models` (`ingest.ImportBoundlessKey`: verified free at
+  Boundless's `GET /v1/credits`, IDs resolved against the key's zero-retention
+  catalogue, a bare alias to its namespaced twin; `warning` for a key with no
+  allowance or credit left). `models` for another provider ("models are only
+  accepted for OpenRouter and Boundless keys"), or an `endpoint` for a
+  fixed-endpoint provider, is `400`.
   `endpoint` is a short name from the provider's endpoint list (`sgp`, `ams`,
   `cn`, `payg`, `global`) or a full `https://` URL; empty selects the provider
   default. Verified before storing with a live `max_tokens:1 POST /v1/messages`
@@ -286,10 +299,28 @@ value claims.
   model picker, fetched by the server (cached 1 h):
   `[{id, name, context_length, max_output, prompt_usd_per_mtok,
   completion_usd_per_mtok}]`. `502` with the error when it cannot be fetched.
+- `POST /api/boundless/models` `{api_key}` or `{credential_id}` (exactly one;
+  both or neither → `400`) → the key's zero-retention catalogue with tool
+  calling, in the shape of `/api/openrouter/models` (`name` is the ID,
+  `max_output` 0, `context_length` 0 when unknown). `credential_id`: unknown →
+  `404`; not a Boundless credential → `400 "not a Boundless credential"`,
+  checked before any outbound call. Boundless rejecting the key → `400
+  "Boundless rejected the API key"`; any other upstream failure → `502`. The
+  key travels only in the body, is trimmed, and is never echoed or logged.
+- `POST /api/credentials/{id}/key` `{api_key}` → *Replace key* for an
+  OpenRouter or Boundless credential (`ingest.ReplaceKey`): the key is checked
+  for free, then written in one transaction that sets `active` and clears the
+  cooldown, suspension and error streak; models, label, weight, counters and
+  conversation bindings are kept. `{ok, id, status}`, never the key. `400`
+  for another provider, a blank, duplicate or rejected key (and a
+  provisioning/expired OpenRouter key); `404` unknown id.
 - `POST /api/credentials/{id}/models` `{models:[{id,display_name?,context_window?,max_output?}]}`
-  → for an OpenRouter key: only each `id` is read; IDs are resolved against
-  the catalogue as at add time, a stored ID OpenRouter no longer offers is
-  kept with its stored metadata, at least one is required. Otherwise:
+  → for an OpenRouter or Boundless key: only each `id` is read; IDs are
+  resolved against the catalogue as at add time (Boundless: the key's own), a
+  stored ID the catalogue no longer offers is kept with its stored metadata
+  when sent again, at least one is required. The UI lists such a model ticked
+  for OpenRouter and unticked for Boundless, so saving drops it unless it is
+  ticked again. Otherwise:
   replace a custom host's declared model list after creation
   (`creds.SetModels`): rename an id, set a context window the probe could not
   discover, or add/remove entries. Ids are trimmed and must be non-empty and
````

Run: the Step 1 greps.
Expected: non-zero counts, and matches for `replace-key` (CLAUDE.md, README.md), `boundless_credit` (CLAUDE.md,
docs/WEBUI.md), `/api/boundless/models` (CLAUDE.md, docs/WEBUI.md) and the TUI refusal (CLAUDE.md). Read the three
diffs against the code of Tasks 1-10: every name they cite exists.

Step 3: commit
`git commit -m "docs(proxy): boundless provider, replace key and selection-key flags" -- CLAUDE.md README.md docs/WEBUI.md`

Interfaces this task provides to later tasks: none.

## Merge and release
1. Full suites on the branch head: `go test -race -count=1 ./...` → 21 packages `ok`, 2 `[no test files]`, 0 `FAIL`;
   `gofmt -l .` empty; `go vet ./...` clean; `~/.cache/claude-proxy/bin126/golangci-lint run --timeout=5m ./...` →
   `0 issues.`; `node --check` on the five JS files; `git diff 5adb598 -- '*openrouter*_test.go'` shows only the three
   edits named in the header; `git log 5adb598..HEAD --format=%B` has no `Co-Authored-By` or AI attribution.
2. AC11 live check with the owner's Boundless key, on the branch head, BEFORE merge (controller with the owner; nothing
   leaves the host except calls to Boundless). All paths under `~/.cache/claude-proxy/boundless-live/`:
   ```bash
   L=~/.cache/claude-proxy/boundless-live; mkdir -p $L/claude $L/work && touch $L/work/a.txt $L/work/b.txt && cd $L
   go build -o ./claude-proxy /home/p4u/claude-proxy/cmd/claude-proxy
   # The owner saves the key outside the work dir, mode 600: ~/.cache/claude-proxy/boundless-live/key.txt
   # (the controller fixes the mode if needed; claude -p runs in $L/work, which holds only a.txt and b.txt)
   ./claude-proxy creds boundless-models --db ./live.db < key.txt     # note every kept model's CONTEXT; a 0 means no max_input_tokens: record which
   ./claude-proxy creds add-key --db ./live.db --provider boundless --label live \
     --model z-ai/glm-5.3-flash --model moonshotai/kimi-k3.1-pro < key.txt   # two ZDR IDs from the list above
   ./claude-proxy users create --name live --db ./live.db | sed 's/.*token=//' > tok.txt   # TOK=$(cat $L/tok.txt) in every later command
   CLAUDE_PROXY_UI_PASSWORD=live-check CLAUDE_PROXY_PROMPT_RETENTION_DAYS=7 \
     ./claude-proxy serve --addr 127.0.0.1:18799 --db ./live.db > serve.log 2>&1 & echo $! > srv.pid
   curl -s -H "Authorization: Bearer $TOK" http://127.0.0.1:18799/v1/models | jq -r '.data[].id' | grep boundless
   ```
   Expect `claude-boundless-<id>` for both models, plus `[1m]` for one whose window is ≥1M. Then for each of the two
   models, a tool-using turn through Claude Code with an isolated config:
   ```bash
   cd $L/work && CLAUDE_CONFIG_DIR=$L/claude ANTHROPIC_BASE_URL=http://127.0.0.1:18799 ANTHROPIC_AUTH_TOKEN=$TOK \
   CLAUDE_CODE_USE_GATEWAY=1 CLAUDE_CODE_ENABLE_GATEWAY_MODEL_DISCOVERY=1 \
   ANTHROPIC_DEFAULT_HAIKU_MODEL=claude-boundless-<id> \
     claude -p --model claude-boundless-<id> "Use the Glob tool to list *.txt in this directory, then say how many there are."
   ```
   Expect a correct answer and, in `serve.log`, a `bind … provider=boundless` line and `forwarded … status=200`
   with a tool_use round trip (two requests); the expected answer is 2 files. Then one more turn on the model whose
   window is ≥1M, picked through its 1M row: `claude -p --model 'claude-boundless-<1M id>[1m]' "Use the Glob tool to
   list *.txt in this directory, then say how many there are."` (same environment). Expect a correct answer and
   `forwarded … status=200`. A 4xx from Boundless here blocks the merge: record the status and error type in the ledger
   and return to the controller (preflight F4). Then:
   - `/openai/v1`: `curl -s -H "Authorization: Bearer $TOK" -H 'Content-Type: application/json' http://127.0.0.1:18799/openai/v1/chat/completions -d '{"model":"boundless/<id>","max_tokens":400,"messages":[{"role":"user","content":"say ok"}]}'` → 200 (reasoning models need `max_tokens` ≥ 400).
   - Unselected: the same with `"model":"boundless/claude-fable-5.2"` → 404 `model_not_found`, `X-Router-Reason: model-not-selected`, nothing sent to Boundless.
   - Card: `curl -s -c jar -H 'Content-Type: application/json' -d '{"password":"live-check"}' http://127.0.0.1:18799/api/login` then `curl -s -b jar http://127.0.0.1:18799/api/usage/current | jq '.[] | select(.provider=="boundless") | .boundless_credit'` → plan (name, allowance, used, period_end) and balance. Also record `.key_limit_usd` and whether the add printed a
     warning: for a key without a budget the expected result is no `key_limit_usd` and no warning; `0` or a warning
     with allowance left stops the merge (controller rules a limit ≤ 0 reads as no limit, follow-up task; preflight F7).
   - Replace key with the same key: `./claude-proxy creds replace-key <cred id> --db ./live.db < key.txt` while the server runs → `status=active  models=2`; `creds list` shows the same models.
   - `sqlite3 live.db "SELECT COUNT(*) FROM prompt_log WHERE conv_id LIKE 'boundless:%'; SELECT COUNT(*) FROM conversation_message WHERE conv_id LIKE 'boundless:%'"` → `0` and `0` (or the same through an alpine container, read-only).
   - `grep -c -F -f key.txt serve.log` → `0` (the key never in the log).
   Then stop the server (`kill "$(cat $L/srv.pid)"`), and `rm -rf ~/.cache/claude-proxy/boundless-live` (removes the key file, the
   database and the Claude config). Record the result, every kept model without `max_input_tokens`, and Boundless's
   answer codes seen, in the ledger.
3. **Owner OK required** before merging. Then: `git fetch origin && git checkout main && git merge --ff-only origin/main`,
   `git merge --no-ff feat/boundless-provider -m "feat(proxy): boundless provider"`, and re-run step 1 on main
   (21 ok, `0 issues.`).
4. **Owner OK required** before `git push origin main`, which is the production deploy (CI → `:latest` → Watchtower,
   automatic).
5. Post-release checks: the CI run for the merge commit succeeds (lint, test, both image builds, manifest); Watchtower
   swaps `claude-proxy` within about 5 minutes (image created after the merge); the container is healthy with 0
   restarts; `/health` 200; the first 30 minutes of logs have no new ERR lines and no WRN beyond the usual upstream
   429s; `SELECT id,label,provider,status FROM credentials` is unchanged apart from any Boundless key the owner adds.
   Rollback rule: before deploying any older image, or pushing a revert of this merge (also a deploy), note each
   Boundless and OpenRouter key's label and models and `creds rm` every Boundless and OpenRouter credential (disabling
   is not enough); re-add them after rolling forward. If an old image ran with an active Boundless key, rotate it.
