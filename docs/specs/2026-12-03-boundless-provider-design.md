# Boundless provider: design

Status: approved (2026-12-03)   Class: architectural
Owner decisions so far (all 2026-12-03):
- Boundless (boundless.network, inference API at `https://api.inference.boundless.network`)
  becomes its own provider type with a fixed endpoint; the operator supplies an API key and
  picks the models to serve, as for OpenRouter.
- Picker IDs are `claude-boundless-<boundless id>`.
- The picker offers only zero-data-retention (open) models.
- The Subscriptions card shows the key's plan allowance and credit balance (display only); a
  `402` rests the key for 10 minutes.
- Boundless requests are never captured (`prompt_log`, conversation capture), like Privatemode.
- Served on both surfaces (`/v1/messages` and `/openai/v1`), like OpenRouter.
- A **Replace key** action keeps a credential (models, label, weight, pins) when its key is
  swapped; it serves OpenRouter and Boundless.
- TUI key detection stops guessing MiMo for a bare `sk-` key (security fix: a Boundless key
  would otherwise be sent to Xiaomi).
- As for OpenRouter, the selection is provider-wide: any Boundless key serves any selected model.
- Delivered through the agentic-dev delivery path.

Spec audit (`.delivery/2026-12-03-boundless-provider/audit-spec.md`): 0 Critical, 9 Important,
8 Minor, all accepted and folded in. Production check for F13: the only custom host
(`davinci.ac.upc.edu`, model `qwen38-27b`) declares no `boundless-…`/`boundless/…` model.

## Problem

Boundless works today as a custom Anthropic host (verified 2026-12-03 on a scratch database:
`moonshotai/kimi-k3.1-pro` and `z-ai/glm-5.3-flash` each completed a tool-using Claude Code
turn through the proxy), but:

- `ProbeCustomHost` reads `max_input_tokens` from `/v1/models`; Boundless publishes only
  `context_length` there, so every model is stored with an unknown window, and custom hosts get
  no `[1m]` row (`internal/proxy/models1m.go:725-733`). Claude Code runs its 1M models at 200K.
- `ImportCustomHost` probes with an empty model hint, so the add-time completion goes to the
  first listed model, `claude-fable-5.2` (pay-per-use, non-ZDR); with no team credit Boundless
  answers `403 closed_model_pay_per_use` and the add fails.
- The plan allowance (`/v1/credits`) is not shown; custom hosts are captured in `prompt_log`.
- The list has 33 entries incl. non-ZDR Claude/GPT, a non-chat model (`convaiinnovations/laya`)
  and bare aliases of namespaced IDs (`glm-5.3-flash` = `z-ai/glm-5.3-flash`).
- Boundless keys expire after 1-90 days; a key credential can only be deleted and re-added.

OpenRouter (`bb8d8f7`) solved the same problems, with its rules keyed to `provider.OpenRouter`
by name in about 17 places.

## Goals

1. Add Boundless by pasting a key and ticking models (web UI), `creds add-key --provider
   boundless --model ID…` (CLI), or the TUI `k` flow with the provider named.
2. Selected models appear as `claude-boundless-<id>` with Boundless's context window, plus a
   `[1m]` row at ≥1M; on `/openai/v1` as `boundless/<id>`.
3. Only selected models are served (local 404 otherwise).
4. *Edit models* on a Boundless card uses the same picker.
5. The card shows the plan allowance and the credit balance, plus the proxy-metered rows.
6. Verifying a key spends nothing.
7. A `402` rests the key for 10 minutes; pins move to another active Boundless key; `402` and
   `403` never start a suspension streak.
8. Boundless requests are never written to `prompt_log` or conversation capture.
9. Replace key: an OpenRouter or Boundless credential gets a new key without losing its
   models, label, weight, counters or conversation pins.
10. The TUI never sends a key to a provider the operator did not name or a prefix does not
    unambiguously identify.
11. OpenRouter's behaviour is unchanged apart from the strings listed in AC9.

## Non-goals

- Pay-per-use non-ZDR models (Claude, GPT) in the picker. A client naming one gets the local 404.
- Feeding the plan allowance into selection scoring.
- Boundless's `/v1/responses`, System One, MPP payments, team/admin APIs.
- Migrating an existing custom-host row that points at Boundless.
- Per-key model allowlists: keys of one team/plan are interchangeable; keys on different plans
  in one pool are not supported (a key whose plan lacks a selected model answers 403 for it,
  relayed and counted as one error).
- Re-checking stored models for zero retention on each request (checked at selection time).
- Fixing the custom-host probe (model hint, `context_length`, `[1m]`) for custom hosts in
  general (separate change).
- Replace key in the TUI (web UI and CLI only).

## Current state

- **OpenRouter-by-name checks** (`main` @ `bb8d8f7`): `provider.go` `WireModel` (`[1m]` strip);
  `proxy/proxy.go:135` selection, `:767` 402 branch, `:828` streak exemption;
  `proxy/openaiapi.go:159`; `proxy/openrouter.go:25` `openRouterSelected`, `:46,:59`
  `refuseUnselected` strings; `proxy/models1m.go:725`; `pool/pool.go:250` limited-pin move;
  `webui/openrouter.go:66`; `webui/creds.go:241,424,429,448`; `ingest/apikey.go:104`;
  `ingest/openrouter.go`; `cmd/claude-proxy/main.go:547,551,577`;
  `tui/update.go:338,361,369,402`.
- **Generalising flags already present**: `FixedEndpoint`, `AliasOnly`, `AdvertisePrefix`,
  `Augment1M`, `OpenAIChat`, `NoPromptCapture` (gates both `prompt_log` and conversation
  capture, `proxy.go:291`), `HasModelsAPI`.
- **TUI detection** (`tui/update.go:355-365`): blank provider → `sk-or-` OpenRouter, `tp-`/`sk-`
  MiMo, else GLM; MiMo verification is a live `POST /v1/messages` to Xiaomi.
- **No key-replace path** for API-key credentials (`UpdateKeyEndpoint` only, refused for fixed
  endpoints); `ingest.UpdateFromJSON` is OAuth-only.
- **Web UI authorization**: every `/api` caller is an administrator; non-GET requests are
  same-origin checked under SSO; the password cookie is `SameSite=Strict`.

Boundless facts (checked live 2026-12-03 with the owner's key and without one):

| Fact | Evidence |
|---|---|
| Base `https://api.inference.boundless.network`; `POST /v1/messages` (stream, tools), `POST /v1/messages/count_tokens`, `POST /v1/chat/completions`, `GET /v1/models`, `GET /v1/model/info`, `GET /v1/credits` | docs; live 200s |
| Every route needs a key; bad key → `401`, Bearer or `x-api-key` | live, fake key |
| `/v1/models` entries: `id, object, created, owned_by, context_length, data_retention, pricing`; no name, no `max_input_tokens` | live, 33 entries |
| `/v1/model/info`: `{"data":[{model_name, model_info{data_retention, max_input_tokens, supported_openai_params, supports_function_calling, supports_reasoning, supports_vision, input_cost_per_token, output_cost_per_token, cache_read_input_token_cost}}]}`; `model_name` is the `/v1/models` id | live |
| `/v1/credits`: `{balance, currency, key{limit, spent}, plan{name, allowance, used, left, percent, period_end, price, status, overage, tier, team_credits}, total_credits, total_spent}` (USD) | live (Pro, $100 allowance) |
| `402 budget_exceeded`: `credits_exhausted`, `member_credits_exhausted`, `key_budget_exhausted`, `development_credits_exhausted`; no `Retry-After` | docs |
| `403`: `model_not_allowed`, `model_access_required`, `closed_model_pay_per_use`, `model_unavailable_in_region` | docs |
| `429` with `Retry-After`, not charged; `429 service_quota_exceeded` = daily quota | docs |
| Keys expire after 1/7/30/90 days; no expiry field; expired → `401` | docs |
| Open models `zdr`; Claude/GPT `non-zdr`, pay-per-use, outside plans | docs |

## Design

### Shared rules become provider flags

New `Provider` fields; OpenRouter sets all three, so its behaviour is unchanged:

| Field | Replaces | Meaning |
|---|---|---|
| `SelectedModels bool` | `models1m.go:725`, `proxy.go:135`, `openaiapi.go:159`, `openRouterSelected` | catalogue = union of models stored on active/limited keys of the provider (`customModels` → `augment1M` if `Augment1M` → `advertise`); only those are served, else the local 404 with `X-Router-Reason: model-not-selected` |
| `PrepaidCredit bool` | `proxy.go:767`, `:828`, `pool.go:250` | a `402` on `POST /v1/messages` or `POST /openai/v1/chat/completions` marks the key `limited` for 10 minutes and drops its cached credit reading; a `402` or `403` never starts a suspension streak; a pin on a limited key moves to an active key of the same provider |
| `Strip1MSuffix bool` | `WireModel`'s OpenRouter check | `WireModel` strips a trailing `[1m]` |

`openRouterSelected` becomes `selectedModel(list, prov, wire)`. `refuseUnselected` takes the
provider: body "proxy: model <m> is not selected on any <Name> key" (byte-identical for
OpenRouter); log line "model not selected; refused" with `provider`, `model`, `path` (changed
text for OpenRouter, sanctioned). The 402 line stays "upstream 402; marked credential limited"
and gains `provider`. The credit-cache drop is a two-case switch in `proxy`
(`openrouter.Forget`, `boundless.Forget`); `proxy` imports both metadata packages.

For Boundless: any 402 on those two paths rests the key 10 minutes whatever its `code` (body not
parsed); the cooldown does not read `plan.period_end`, so an exhausted key is probed by about
one new conversation per 10 minutes until the plan renews. A 402 on any other path is relayed
and booked as one error. A 429, including the daily `service_quota_exceeded`, is the ordinary
429 path (limited until `Retry-After`, or 30 s without one; the pin moves meanwhile).

Outside `provider`, `proxy` and `pool` the by-name checks become:

| Site | Rule after the change |
|---|---|
| `ingest.ImportKey` refusal (`apikey.go:104`) | `SelectedModels` → "<Name> keys are added with their model selection — use the <Name> flow" (OpenRouter text unchanged) |
| endpoint refusal (`webui/creds.go:448`, `main.go:547`) | `FixedEndpoint` |
| "models only accepted for…" (`webui/creds.go:429`, `main.go:551`), TUI models prompt instead of endpoint prompt (`update.go:369`) | `SelectedModels` |
| which importer / resolver / catalogue / credit reader runs (`webui/creds.go:241,424`, `main.go:577`, `update.go:402`, `/api/usage/current`) | one `switch p { case provider.OpenRouter: … case provider.Boundless: … }` per surface (catalogue keyless vs key-scoped, credit shapes differ) |

### Provider

`provider.Boundless ID = "boundless"`, `BoundlessBaseURL = "https://api.inference.boundless.network"`:
`Name "Boundless"`, `BaseURL`, `FixedEndpoint`, `AliasOnly`, `AdvertisePrefix
"claude-boundless-"`, `HasModelsAPI false`, `Augment1M`, `OpenAIChat`, `NoPromptCapture`,
`SelectedModels`, `PrepaidCredit`, `Strip1MSuffix`; `Refreshable`, `PollsUsage` false.

### Metadata package `internal/boundless`

Shares sanitising with `internal/openrouter` (move `validID`/`cleanText` to `internal/modelmeta`).
Every request carries the key, refuses redirects, caps bodies (1 MiB catalogue, 64 KiB credits)
and goes only to `provider.BoundlessBaseURL` (`SetBaseURLForTest` panics outside tests).

- `Catalogue(ctx, key) ([]Model, error)`: one call, `GET /v1/model/info`, envelope `{"data":[…]}`,
  ID = `model_name`. Kept when `model_info.data_retention` is the string "zdr",
  `supports_function_calling` is JSON `true`, the ID passes `validID`, does not end in "[1m]"
  (any case) and does not start with "claude-boundless-". A bare ID (no `/`) is dropped when
  another kept ID ends in "/" + that ID. `ContextLength` = `max_input_tokens` when a positive
  number, else 0 (no window, no `[1m]` row; never guessed). `Name` = ID; `MaxOutput` 0. Prices:
  `input_cost_per_token` / `output_cost_per_token` (JSON numbers) × 1e6, 0 when absent, negative
  or not a number. At most 1,000 entries kept; an empty filtered result is an error. `/v1/models`
  is not called.
- Cache: 10 minutes per SHA-256 of the key, at most 16 keys (oldest fetch evicted), one fetch in
  flight per key. A 401/403 deletes that key's entry and returns `ErrKeyRejected`; any other
  failure serves that key's last good list if under 1 hour old, else the error; an empty result
  replaces nothing.
- `CheckKey(ctx, key) (Credit, error)`: `GET /v1/credits`; `401`/`403` → `ErrKeyRejected`; other
  non-200 → transient error.
- `Credit(ctx, credID, key)`, `Cached`, `Forget`: as OpenRouter's (60 s, failure memo, key hash,
  256 entries). `Credit{Balance, KeyLimit *float64, KeySpent, Plan *Plan{Name, Allowance, Used,
  Left, Percent, PeriodEnd time.Time, Status}}`; `Plan` nil when absent or `allowance` is not a
  positive number; missing or non-number fields read as 0 (`KeyLimit` as nil).

### Adding, editing, replacing

- `ingest.ImportBoundlessKey(ctx, db, label, key, modelIDs, weight) (*creds.Credential, string,
  error)`: blank key, empty selection and duplicates refused (duplicate message names the
  provider being added; OpenRouter's text unchanged); `CheckKey`; IDs resolved against
  `Catalogue(ctx, key)` case-insensitively (unknown → "not a Boundless zero-retention model with
  tool calling: x"; a bare alias the dedupe dropped resolves to the kept namespaced ID when
  exactly one kept ID ends in "/" + the alias); stored with `InsertKeyWithModels`; label
  default `boundless`. Warning when (no plan or `left` ≤ 0) and `balance` ≤ 0, or the key has a
  limit and `spent` ≥ `limit`: "the Boundless key has no allowance or credit left; its requests
  fail until the plan renews or it is topped up".
- `POST /api/boundless/models` takes exactly one of `{"api_key": "…"}` (add flow) or
  `{"credential_id": "…"}` (edit flow) and returns the filtered catalogue as a JSON array of
  `Model`. Both or neither → 400. `credential_id`: unknown → 404; not a `boundless` credential →
  400 "not a Boundless credential", checked before any outbound call. Boundless 401/403 → 400
  "Boundless rejected the API key"; other upstream failure → 502. Body via `decodeJSON` (1 MiB);
  the key is trimmed, never echoed, logged or put in an error message.
- `POST /api/credentials/keys` and `/{id}/models` accept Boundless like OpenRouter (IDs only).
  On an edit, a stored ID the filtered catalogue no longer offers is listed under "No longer
  offered as a zero-retention model by Boundless", **unticked by default**, so saving without
  re-ticking removes it; re-ticking keeps its stored metadata. (OpenRouter's picker keeps its
  current ticked-by-default behaviour.)
- **Replace key** — `POST /api/credentials/{id}/key` `{"api_key": "…"}` and `creds replace-key
  <id>` (key on stdin or `--key`), for credentials whose provider has `SelectedModels`: refused
  for other providers (400 / exit 2); blank key and a key already stored on another credential
  refused (same duplicate rules); the provider's `CheckKey`; then in one transaction the access
  token is written, status set `active`, `retry_after`, `status_reason`, `status_since` and the
  error streak cleared; models, label, weight, counters and conversation bindings untouched; the
  credit cache entry is dropped. A provisioning/expired OpenRouter key is refused as at add time.
  The response never contains the key. Web UI: "Replace key" in the card menu for those
  providers.
- Web UI: the picker becomes provider-generic (`modelPicker(provider, …)`); for Boundless it
  loads after the key is entered ("Load models") and in the edit flow by `credential_id`.
  `providers.js` and the label map get `boundless`. The add help text says keys expire (1-90
  days, recommend 90) and to use Replace key when one does.
- Card, in this order: with a plan, a meter "<name>: $<used> of $<allowance> · resets <date>"
  (bar = min(100, used/allowance); "· resets" omitted without `period_end`; plan status appended
  when not "active"); without a plan, no meter. Then "credit balance $<balance>"; then "key
  budget $<spent> of $<limit>" only when the key has a limit; then the metered rows. No reading
  yet: metered rows alone. Footer "plan read from Boundless <rel time> · tokens metered by this
  proxy".
- CLI: `creds add-key --provider boundless --model ID…` (key on stdin or `--key`; `--provider`
  must be given, default stays `glm`). `creds boundless-models [--search TEXT] (--id CRED | key
  on stdin)`: `--id` uses that Boundless credential's stored key and does not read stdin; `--id`
  of another provider exits 2; neither `--id` nor piped stdin (terminal) exits 2 "pipe the key on
  stdin or pass --id". Columns as `openrouter-models` (OUTPUT prints 0).
- TUI `k`: prompt "Provider [glm|mimo|privatemode|openrouter|boundless] (blank = detect from
  key): "; `boundless` asks for model IDs, no endpoint. Detection: `sk-or-` → OpenRouter, `tp-` →
  MiMo, any other `sk-` → refused "this key could be MiMo or Boundless; name the provider" with
  nothing sent, no prefix → GLM. This is a sanctioned change for MiMo (an `sk-` key needs the
  provider named).

### Routing

`claude-boundless-<id>` → `boundless` (alias-only), wire `<id>` (`[1m]` stripped);
`boundless/<id>` on `/openai/v1`. Sticky keys `boundless:<conv>`, not model-scoped (any key
serves any selected model). `count_tokens` forwarded and subject to the selection check. Haiku is
not observe-only (already Anthropic-only); claudio defaults stay Anthropic-only;
`/v1/claudio/models` labels the rows `boundless`.

### Alternatives considered

| Option | Why not |
|---|---|
| Keep using a custom host and fix the probe | still captured, no plan meter, no selection enforcement or 402 handling |
| Copy OpenRouter's by-name checks | ~17 duplicated sites that drift; flags make a third such provider cheap |
| One metadata interface for OpenRouter and Boundless | catalogue keyless vs key-scoped, credit shapes share no field; two small packages plus a per-surface switch is less code |
| `GET /api/boundless/models?key=…` | puts the key in a URL (access logs, history); hence POST with a body |
| Verify with a `max_tokens:1` completion like GLM/MiMo | spends allowance (Goal 6) and needs a model before any is selected |
| A registry of `Forget` callbacks | registration order and test wiring; `proxy` already imports `openrouter`, a two-case switch is simpler |
| Per-key allowlists | owner decision: any key serves any selected model |

## Compatibility and rollout

- New `credentials.provider` value `boundless`; no schema change. Rollback hazard as for
  OpenRouter: an older binary resolves `boundless` to Anthropic and its usage poller /
  `creds usage` would send the key to Anthropic. Rollback: `creds rm` every Boundless (and
  OpenRouter) credential before deploying an older image; a pushed revert is such a deploy.
- `claude-boundless-` and the `/openai/v1` prefix `boundless/` become reserved; production has no
  custom model using them (checked 2026-12-03).
- OpenRouter: refactor only (AC9).
- Web API additions: `POST /api/boundless/models`; `POST /api/credentials/{id}/key`;
  `/api/usage/current` rows of active/limited Boundless keys carry `boundless_credit:
  {balance_usd, key_limit_usd?, key_spent_usd, plan?: {name, allowance_usd, used_usd, left_usd,
  percent, period_end? (RFC 3339), status}, checked_at}` (`plan` omitted as above, `period_end`
  omitted when unparseable). Boundless and OpenRouter readings are fetched concurrently under
  the one existing 2 s budget and 10 s detached timeout. Additive.
- MiMo in the TUI: a bare `sk-` key needs the provider named (sanctioned).

## Failure modes and security

- The key goes only to `BoundlessBaseURL` (fixed endpoint, redirects refused, test hook
  guarded), in POST bodies only between browser and proxy, never echoed or logged.
- `POST /api/boundless/models` with `credential_id` sends only a Boundless credential's own key;
  callers are administrators (existing `/api` auth, same-origin for non-GET under SSO).
- Untrusted JSON bounded and type-checked; IDs and names sanitised with the shared rules.
- Per-key catalogue cache keyed by SHA-256 of the key: no cross-key leakage; bounded; a rejected
  key is evicted.
- Replace key is one transaction; a failed check changes nothing.
- Outage: adding/editing/replacing fails clearly; serving unaffected. Credits down: last reading
  or none.
- Expired keys: `401` → `revoked`; Replace key restores the credential.
- Prompt privacy: `NoPromptCapture`; `request_log` metadata only.

## Acceptance criteria

- [ ] AC1: provider tests: routing, `WireModel` `[1m]` strip, fixed endpoint, the three flags
  set for Boundless and OpenRouter and unset elsewhere.
- [ ] AC2: `internal/boundless` tests (httptest): ZDR+tools filter, bare-alias dedupe, window
  absent → 0, prices, sanitising, per-key cache isolation and eviction, rejected-key eviction,
  single flight, last-good within 1 h, empty list error, credits parse (plan present / absent /
  allowance 0), `CheckKey` 200/401/403/500.
- [ ] AC3: ingest tests: Boundless import (metadata from catalogue, refusals, alias resolution,
  warning, no `/v1/messages` call); `ImportKey` refuses `boundless`; replace-key (both
  providers: success keeps models/weight/bindings and clears status/streak; refusals for other
  providers, blank, duplicate, rejected key; one transaction).
- [ ] AC4: proxy tests: catalogue `claude-boundless-<id>` (+`[1m]`), `/openai/v1/models`
  `boundless/<id>`, forwarding to `/v1/messages` and `/v1/chat/completions` with Bearer, the
  unselected 404 on both surfaces, `count_tokens` forwarded for a selected model and 404 for an
  unselected one, `claude-boundless-<id>[1m]` reaches upstream as `<id>`; with retention on and
  the user's `full_capture` set, a Boundless request writes no `prompt_log` and no
  `conversation_message` row while a GLM request in the same test writes both.
- [ ] AC5: proxy/pool tests: Boundless `402` → limited 10 min, relayed unchanged, pin moves, no
  suspension streak on `402`/`403`; a 429-limited Boundless pin moves too; GLM unchanged.
- [ ] AC6: webui tests: `POST /api/boundless/models` (key form; credential form; GLM and
  OpenRouter `credential_id` → 400 with zero requests to the fake server; both/neither → 400;
  key never in the response), key add, models edit (stale model appears unticked, saving drops
  it, re-ticking keeps metadata), replace key, endpoint refused, `boundless_credit` with and
  without a plan.
- [ ] AC7: mock.js + browser check in `?mock=1` (add with "Load models", edit, replace key, card).
- [ ] AC8: CLI and TUI tests (incl. a blank TUI provider with an `sk-test` key: no HTTP request
  and the refusal; `tp-` still infers MiMo; `creds replace-key`; `creds boundless-models` `--id`
  and stdin forms and the exit-2 cases).
- [ ] AC9: every pre-existing OpenRouter test passes with no edits other than these expected
  strings, changed in the same commit as the code: "models are only accepted for OpenRouter and
  Boundless keys" (webui), "--model is only for --provider openrouter or boundless" (CLI), and
  the duplicate message, which names the provider being added (byte-identical for OpenRouter).
  The names `openRouterModels`, `ingest.ResolveOpenRouterModels`, `ingest.ImportOpenRouterKey`,
  `openrouter.SetBaseURLForTest/Credit/Cached/Forget/Catalogue/CheckKey` keep their
  signatures. `git diff main -- '*openrouter*_test.go'` shows only those lines.
- [ ] AC10: full suite with `-race`, `gofmt`, `go vet`, `golangci-lint` clean.
- [ ] AC11 (live, owner's key, before merge): add the key with two ZDR models (confirm every kept
  model has `max_input_tokens`; if not, note which); a tool-using `claude -p` turn on each;
  `/openai/v1` chat 200; unselected model 404; card shows plan and balance; Replace key with the
  same key succeeds and keeps the models; no `prompt_log` rows; key never in logs.
- [ ] AC12: docs (CLAUDE.md, README.md, docs/WEBUI.md): provider section, Replace key, key
  expiry, TUI detection change, rollback rule; `creds export` writes a Boundless key as an
  OAuth-shaped line that `import-bulk` refuses (as for OpenRouter); `/v1/claudio/models` labels
  rows `boundless`.

## Constraints

- Go 1.26.2; no new dependencies; build-free web UI.
- Tests never call Boundless, OpenRouter, Anthropic or any real upstream.
- Secrets never in code, logs, fixtures or commits.
- Conventional commits, no AI attribution, no `Co-Authored-By` trailers.
- OpenRouter behaviour unchanged except AC9's strings and the refusal log line; MiMo unchanged
  except the TUI detection rule; other providers unchanged.
- Every new `/api` endpoint gets a `mock.js` counterpart.

## Open questions

None.
