# Boundless provider: design

Status: draft   Class: architectural
Owner decisions so far (all 2026-12-03):
- Boundless (boundless.network, inference API at `https://api.inference.boundless.network`)
  becomes its own provider type with a fixed endpoint; the operator supplies an API key and
  picks the models to serve, as for OpenRouter.
- Picker IDs are `claude-boundless-<boundless id>`.
- The picker offers only zero-data-retention (open) models.
- The Subscriptions card shows the key's plan allowance and credit balance; a `402` rests the
  key for 10 minutes.
- Boundless requests are never captured (`prompt_log`, conversation capture), like Privatemode.
- Served on both surfaces (`/v1/messages` and `/openai/v1`), like OpenRouter.
- Delivered through the agentic-dev delivery path.

## Problem

Boundless works today as a custom Anthropic host (verified 2026-12-03 on a scratch database:
`moonshotai/kimi-k3.1-pro` and `z-ai/glm-5.3-flash` each completed a tool-using Claude Code
turn through the proxy), but:

- `ProbeCustomHost` reads `max_input_tokens` from `/v1/models`; Boundless publishes only
  `context_length`, so every model is stored with an unknown window. Custom hosts also get no
  `[1m]` row (`internal/proxy/models1m.go:725-733` skips `augment1M` unless the provider sets
  `Augment1M`). Claude Code therefore runs its 1M models at 200K.
- `ImportCustomHost` probes with an empty model hint (`internal/ingest/apikey.go`
  `ProbeCustomHost(ctx, baseURL, apiKey, "")`), so the add-time completion goes to the first
  listed model: `claude-fable-5.2`, pay-per-use and non-ZDR. It cost $0.00012 and succeeded
  only because the team held $0.01 of credit; with none, Boundless answers
  `403 closed_model_pay_per_use` and the add fails although the selected models are in plan.
- The key's plan allowance (`/v1/credits`) is not shown.
- Custom hosts are captured in `prompt_log` for 7 days, against Boundless's zero retention.
- The list has 33 entries, including pay-per-use non-ZDR Claude/GPT models, a non-chat model
  (`convaiinnovations/laya`, 8K window) and bare aliases of namespaced IDs
  (`glm-5.3-flash` = `z-ai/glm-5.3-flash`).

OpenRouter (shipped 2026-12-02, `bb8d8f7`) already solved the same problems, but its rules are
keyed to `provider.OpenRouter` by name in about eight places, so a second provider would mean
copying them.

## Goals

1. Add Boundless by pasting a key and ticking models (web UI), `creds add-key --provider
   boundless --model ID…` (CLI), or the TUI `k` flow with the provider named. Nothing else.
2. Selected models appear as `claude-boundless-<id>` with Boundless's context window, plus a
   `[1m]` row at ≥1M; on `/openai/v1` as `boundless/<id>`.
3. Only selected models are served (local 404 otherwise, as for OpenRouter).
4. *Edit models* on a Boundless card uses the same picker.
5. The card shows the plan allowance (used of allowance, resetting on the period end) and the
   credit balance, plus the proxy-metered token rows.
6. Verifying a key spends nothing.
7. A `402` rests the key for 10 minutes and pins move to another active Boundless key; `402`
   and `403` never start a suspension streak.
8. Boundless requests are never written to `prompt_log` or conversation capture.
9. OpenRouter's behaviour is unchanged.

## Non-goals

- Pay-per-use non-ZDR models (Claude, GPT) in the picker. A client naming one directly gets the
  local 404 (not selected).
- Feeding the plan allowance into selection scoring (display only).
- Boundless's `/v1/responses`, System One (`/v1/systemone`), MPP payments, team/admin APIs.
- Migrating an existing custom-host row that points at Boundless.
- Detecting Boundless keys by prefix in the TUI (the key's prefix is not documented as stable).
- Fixing the custom-host probe issues above for custom hosts in general (separate change).

## Current state

- **OpenRouter-by-name checks** (on `main` @ `bb8d8f7`):
  `internal/provider/provider.go` `WireModel` strips `[1m]` only for `OpenRouter`;
  `internal/proxy/proxy.go:135` selection check, `:767` 402 branch, `:828` suspension-streak
  exemption; `internal/proxy/openaiapi.go:159` selection check;
  `internal/proxy/openrouter.go:25` `openRouterSelected`; `internal/proxy/models1m.go:725`
  catalogue branch; `internal/pool/pool.go:250` limited-pin move;
  `internal/webui/openrouter.go:66` credit; `internal/webui/creds.go:241,424,448` models edit,
  key add, endpoint refusal; `internal/ingest/openrouter.go`, `internal/ingest/apikey.go:104`;
  `cmd/claude-proxy/main.go:547-577`; `internal/tui/update.go:338-402`.
- **Provider flags that already generalise**: `FixedEndpoint`, `AliasOnly`, `AdvertisePrefix`,
  `Augment1M`, `OpenAIChat`, `NoPromptCapture`, `HasModelsAPI`.
- **OpenRouter metadata**: `internal/openrouter` (catalogue cache with single flight and
  last-good fallback, `CheckKey`, credit cache with failure memo and key hash, sanitising
  `validID`/`cleanText` including Unicode Cf).
- **Web UI picker**: `openRouterPicker` / `openRouterModelsModal` in
  `static/js/pages/credentials.js`, loading `GET /api/openrouter/models` (public catalogue, no
  key needed).

Boundless facts (checked live 2026-12-03 with the owner's key and without one):

| Fact | Evidence |
|---|---|
| Base `https://api.inference.boundless.network`; serves `POST /v1/messages` (stream, tools), `POST /v1/messages/count_tokens`, `POST /v1/chat/completions`, `GET /v1/models`, `GET /v1/model/info`, `GET /v1/credits` | docs `api-compatibility`; live 200s |
| Every route needs a key; a bad key → `401` (`authentication_error`/`auth_error`), Bearer or `x-api-key` | live, fake key |
| `/v1/models` entry: `id, object, created, owned_by, context_length, data_retention ("zdr"/"non-zdr"/absent), pricing`; no display name, no `max_input_tokens`; same with `anthropic-version` | live, 33 entries |
| `/v1/model/info` entry: `{model_name, model_info{data_retention, max_input_tokens, supported_openai_params, supports_function_calling, supports_reasoning, supports_vision, input_cost_per_token, output_cost_per_token, cache_read_input_token_cost}}` | live |
| `/v1/credits`: `{balance, currency, key{limit, spent}, plan{name, allowance, used, left, percent, period_end, price, status, overage, tier, team_credits}, total_credits, total_spent}` (USD) | live, Pro plan $100 allowance |
| `402` type `budget_exceeded`, codes `credits_exhausted`, `member_credits_exhausted`, `key_budget_exhausted`, `development_credits_exhausted`; no `Retry-After` | docs `errors`, `billing` |
| `403` codes `model_not_allowed`, `model_access_required`, `closed_model_pay_per_use`, `model_unavailable_in_region` | docs `errors` |
| `429` rate limits carry `Retry-After`, not charged; `429 service_quota_exceeded` = daily quota | docs `rate-limits`, `errors` |
| Keys expire after 1/7/30/90 days, no expiry field is exposed; an expired key → `401` | docs `quickstart` |
| ZDR: open models `zdr`; Claude/GPT `non-zdr`, pay-per-use, outside plans | docs `zdr-privacy` |

## Design

### Shared rules become provider flags

New `Provider` fields, each replacing an OpenRouter-by-name check; OpenRouter sets all of them,
so its behaviour is unchanged:

| Field | Replaces | Meaning |
|---|---|---|
| `SelectedModels bool` | `models1m.go:725`, `proxy.go:135`, `openaiapi.go:159`, `openRouterSelected` | catalogue = union of models stored on active/limited keys of the provider (`customModels` → `augment1M` if `Augment1M` → `advertise`); only those are served, else the local 404 with `X-Router-Reason: model-not-selected` |
| `PrepaidCredit bool` | `proxy.go:767`, `:828`, `pool.go:250` | an upstream `402` on a generation request marks the key `limited` for 10 minutes and drops its cached credit reading; a `402` or `403` never starts a suspension streak; a pin on a limited key moves to an active key of the same provider |
| `Strip1MSuffix bool` | `WireModel`'s OpenRouter check | `WireModel` strips a trailing `[1m]` |

`openRouterSelected` becomes `selectedModel(list, prov, wire)`; the 402 log line names the
provider. The credit-cache drop on a 402 calls the provider's metadata package through a small
registry (`func(credID string)` per provider), not an import of every package from `proxy`.

### Provider

`provider.Boundless ID = "boundless"`, `BoundlessBaseURL = "https://api.inference.boundless.network"`:
`Name "Boundless"`, `BaseURL`, `FixedEndpoint`, `AliasOnly`, `AdvertisePrefix
"claude-boundless-"`, `HasModelsAPI false`, `Augment1M`, `OpenAIChat`, `NoPromptCapture`,
`SelectedModels`, `PrepaidCredit`, `Strip1MSuffix`; `Refreshable`, `PollsUsage` false.

### Metadata package `internal/boundless`

Mirrors `internal/openrouter`, sharing its sanitising (move `validID`/`cleanText` to a small
shared package, e.g. `internal/modelmeta`, used by both). All requests carry the key (every
Boundless route needs one), refuse redirects, cap bodies (8 MiB catalogue, 64 KiB credits),
and go only to `provider.BoundlessBaseURL` (`SetBaseURLForTest` panics outside tests).

- `Catalogue(ctx, key) ([]Model, error)`: `GET /v1/model/info` (and `GET /v1/models` only if
  needed for fields `model/info` lacks). Keeps entries with `data_retention == "zdr"` and
  `supports_function_calling == true`; drops a bare ID when another kept ID ends with `/` +
  that ID. `Model{ID, Name (= ID), ContextLength (max_input_tokens, else context_length),
  MaxOutput (0, not published), PromptPrice, CompletionPrice (USD per Mtok)}`, sorted by ID.
  Cached 1 hour per SHA-256 of the key, single flight per key, last good list on failure, an
  empty result is an error; at most 64 cached keys.
- `CheckKey(ctx, key) (Credit, error)`: `GET /v1/credits`; `401`/`403` → `ErrKeyRejected`.
- `Credit(ctx, credID, key)`, `Cached`, `Forget`: as OpenRouter's (60 s, failure memo, key hash,
  256 entries). `Credit{Balance, KeyLimit *float64, KeySpent, Plan *Plan{Name, Allowance, Used,
  Left, Percent, PeriodEnd time.Time, Status}}`.

### Adding and editing

- `ingest.ImportBoundlessKey(ctx, db, label, key, modelIDs, weight) (*creds.Credential, string,
  error)`: blank key, empty selection, duplicate (naming a custom-host copy) refused;
  `CheckKey`; IDs resolved against `Catalogue(ctx, key)` (unknown → "not a Boundless
  zero-retention model with tool calling: x"); stored with `InsertKeyWithModels`. Warning when
  the plan allowance and balance are both spent. `ImportKey` refuses `boundless`; endpoint
  refused. Share the OpenRouter importer's resolution/duplicate code where it is identical.
- Web API: `POST /api/boundless/models` with `{"api_key": "…"}` (add flow) or
  `{"credential_id": "…"}` (edit flow, uses the stored key server-side) returns the filtered
  catalogue; the key is never echoed or logged. `POST /api/credentials/keys` and
  `/{id}/models` accept Boundless like OpenRouter (IDs only; stored entries no longer offered
  are kept).
- Web UI: the picker becomes provider-generic (`modelPicker(provider, …)`); for Boundless it
  loads after the key is entered ("Load models"). Card: plan meter "Pro: $X of $100 · resets
  <date>" (bar = used/allowance), "credit balance $Y", then metered rows. `providers.js` and the
  label map get `boundless`.
- CLI: `creds add-key --provider boundless --model ID…` (key on stdin); `creds boundless-models
  [--search TEXT] [--id CRED]` (key on stdin, or a stored credential's key with `--id`).
- TUI `k`: provider `boundless` accepted (must be named; no prefix inference), model IDs
  prompt, no endpoint prompt.

### Routing

`claude-boundless-<id>` → provider `boundless` (alias-only), wire `<id>` (`[1m]` stripped);
`boundless/<id>` on `/openai/v1`. Sticky keys `boundless:<conv>`. `count_tokens` forwarded.
Haiku is not observe-only (already Anthropic-only). claudio defaults stay Anthropic-only.

### Alternatives considered

| Option | Why not |
|---|---|
| Keep using a custom host and fix the probe | still captured, no plan meter, no selection enforcement or 402 handling |
| Copy OpenRouter's by-name checks for Boundless | ~8 duplicated rules that will drift; flags make a third such provider cheap |
| Offer non-ZDR models with a label | owner decision: ZDR only |
| Score on plan percent | owner decision: display only |

## Compatibility and rollout

- New `credentials.provider` value `boundless`; no schema change. Same rollback hazard as
  OpenRouter: an older binary resolves `boundless` to Anthropic and its usage poller /
  `creds usage` would send the Boundless key to Anthropic. Rollback: `creds rm` every Boundless
  (and OpenRouter) credential before deploying an older image; a pushed revert is such a deploy.
- OpenRouter: refactor only; every existing OpenRouter test must pass unchanged.
- Web API additions: `POST /api/boundless/models`, `credit`-like block for Boundless rows
  (`boundless_credit`, own shape). Additive.

## Failure modes and security

- The key goes only to `BoundlessBaseURL` (fixed endpoint, redirects refused, test hook guarded)
  and is never returned to the browser or logged; the add-flow catalogue call takes the key in
  a POST body, never a URL.
- Catalogue and credits JSON are untrusted: bounded, type-checked, IDs and names sanitised
  (shared rules), malformed entries skipped.
- A key-keyed catalogue cache must not leak one key's catalogue to a request made with another
  key (cache keyed by key hash; bounded).
- Outage: adding/editing fails clearly; serving unaffected. Credits down: last reading or none.
- Expired keys: `401` → `revoked`, as for every key provider; documented (no expiry field).
- Prompt privacy: `NoPromptCapture`; `request_log` metadata only.

## Acceptance criteria

- [ ] AC1: provider tests: routing, `WireModel` `[1m]` strip, fixed endpoint, flags set for
  Boundless and OpenRouter.
- [ ] AC2: `internal/boundless` tests (httptest): ZDR+tools filter, bare-alias dedupe, window
  fallback, prices, sanitising, per-key cache isolation, single flight, last-good, empty list
  error, credits parse (plan present/absent), `CheckKey` 200/401/403/500.
- [ ] AC3: ingest tests: Boundless import (metadata from catalogue, refusals, warning, no
  `/v1/messages` call); `ImportKey` refuses `boundless`.
- [ ] AC4: proxy tests: catalogue `claude-boundless-<id>` (+`[1m]`), `/openai/v1/models`
  `boundless/<id>`, forwarding to `/v1/messages` and `/v1/chat/completions` with Bearer, the
  unselected 404 on both surfaces, no `prompt_log` row for Boundless.
- [ ] AC5: proxy/pool tests: Boundless `402` → limited 10 min, relayed unchanged, pin moves,
  no suspension streak on `402`/`403`; GLM unchanged.
- [ ] AC6: webui tests: `POST /api/boundless/models` (key and credential forms, key never in the
  response), key add, models edit, endpoint refused, card block with and without a plan.
- [ ] AC7: mock.js + browser check in `?mock=1` (add flow with "Load models", edit, card).
- [ ] AC8: CLI and TUI tests.
- [ ] AC9: every pre-existing OpenRouter test passes unmodified (proves the refactor).
- [ ] AC10: full suite with `-race`, `gofmt`, `go vet`, `golangci-lint` clean.
- [ ] AC11 (live, owner's key, before merge): add the key with two ZDR models; a tool-using
  `claude -p` turn on each; `/openai/v1` chat 200; unselected model 404; card shows plan and
  balance; no `prompt_log` rows; key never in logs.
- [ ] AC12: docs (CLAUDE.md, README.md, docs/WEBUI.md), including the rollback rule.

## Constraints

- Go 1.26.2; no new dependencies; build-free web UI.
- Tests never call Boundless, OpenRouter, Anthropic or any real upstream.
- Secrets never in code, logs, fixtures or commits.
- Conventional commits, no AI attribution, no `Co-Authored-By` trailers.
- OpenRouter behaviour unchanged; other providers unchanged.
- Every new `/api` endpoint gets a `mock.js` counterpart.

## Open questions

None.
