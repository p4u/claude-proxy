# OpenRouter provider: design

Status: draft   Class: architectural
Owner decisions so far (all 2026-12-02):
- OpenRouter becomes its own provider type. The endpoint is fixed; the operator supplies only
  an API key and picks the models to serve from OpenRouter's live catalogue.
- Picker IDs are `claude-or-<openrouter id>`.
- Models are served to Claude Code (`/v1/messages`) and to OpenAI clients (`/openai/v1`).
- The selection list offers only tool-capable models.
- The Subscriptions page shows each key's credit (spent / limit) read from OpenRouter.
- Delivered through the agentic-dev delivery path.

## Problem

OpenRouter can be added today only as a *custom Anthropic host*
(`creds add-custom --url https://openrouter.ai/api`). That works, but:

- The operator has to know the base URL, and must not type `/api/v1`, which 404s
  (OpenRouter's Claude Code page warns about the doubled `/v1`).
- `ProbeCustomHost` (`internal/ingest/apikey.go:232`) imports whatever `GET /v1/models`
  returns. On OpenRouter that is the whole catalogue: 465 models on 2026-12-02. The web UI
  then shows a comma-separated text field (`credentials.js` Models field) that the operator
  must trim by hand, or `--model` flags on the CLI.
- The probe sends a real `max_tokens:1` completion to verify the key, which costs money,
  while `GET /api/v1/key` checks a key for free.
- Custom Anthropic hosts are not offered on `/openai/v1`, although OpenRouter speaks Chat
  Completions natively.
- The card shows only proxy-metered tokens, though OpenRouter publishes the key's spend and
  limit.
- An out-of-credit key answers `402`, which the proxy relays without changing the
  credential, so new conversations keep landing on it.

## Goals

1. An operator adds OpenRouter by pasting an API key and ticking models in a searchable list
   (web UI), or with `creds add-key --provider openrouter --model ID…` (CLI), or with the TUI
   `k` flow. Nothing else is asked.
2. Selected models appear in Claude Code's `/model` picker as `claude-or-<id>` with
   OpenRouter's display name, context window and max output. Models with a context window of
   at least 1M also get a `[1m]` row.
3. The same models are listed and served on `/openai/v1` as `openrouter/<id>`, passed through
   untranslated.
4. The operator can change a key's selection later from its card (*Edit models*), with the
   same picker.
5. Each OpenRouter key's card shows its credit: spent and limit in USD, with a bar when the
   key has a limit, plus the proxy-metered token rows other key providers already show.
6. A key verified at add time costs nothing (`GET /api/v1/key`). An invalid key is refused
   before it is stored.
7. A key that runs out of credit stops receiving new conversations for a while instead of
   failing every request routed to it.

## Non-goals

- No OpenRouter routing preferences (provider ordering, `provider.only`, data-collection
  flags, fallbacks, `:nitro`/`:online` variants). Requests go to OpenRouter as the client
  sent them, minus the alias.
- No attribution headers (`HTTP-Referer`, `X-Title`).
- No use of credit in selection scoring. Credit is displayed; the only routing effect is the
  `402` rule in goal 7.
- No OpenRouter OAuth (PKCE key provisioning) and no management/provisioning keys.
- No change to custom hosts: an existing OpenRouter row added as `custom` keeps working and
  is not migrated.
- No `:batch` models and no models without tool calling in the picker. A client that names
  such a model directly (`claude-or-<id>`) is still forwarded; OpenRouter answers it.

## Current state

- **Registry.** `internal/provider/provider.go:236` (`var registry`) is the only list of
  providers; `All`, `Get`, `Valid` (`:492`), `ForModel` (`:512`) and `WireModel` (`:565`)
  derive from it. Privatemode (`:347-381`) is the template for a fixed-endpoint, alias-only
  provider: `AliasOnly: true`, `AdvertisePrefix: "claude-pm-"`, `OpenAIChat: true`,
  `Augment1M: true`. `ForModel` matches an alias-only prefix before native prefixes, so a
  `claude-or-` alias cannot fall to Anthropic's `claude-` catch-all.
- **Key import.** `ingest.ImportKey` (`internal/ingest/apikey.go:85`) rejects custom
  (`:97`) and sidecar (`:101`) providers, checks duplicates by access token, resolves the
  endpoint and calls `VerifyKey` (`:29`), which POSTs a `max_tokens:1` message to
  `<base>/v1/messages`. `creds.InsertKey` stores no models.
- **Per-credential models.** `creds.Model{ID, DisplayName, ContextWindow, MaxOutput}` lives in
  the `models` column (`creds.encodeModels`, `SetModels`). `customModels(list, prov)`
  (`internal/proxy/custom.go:91`) builds catalogue entries from active/limited credentials of
  one provider; `serveModels` uses it only for `custom`/`custom_openai`
  (`internal/proxy/models1m.go:724`) and never runs `augment1M` on them.
  `catalogueFingerprint` already hashes every credential's models.
- **OpenAI surface.** `openAIRoute` (`internal/proxy/openaiapi.go:44`) routes
  `<provider>/<id>` for any `OpenAIChat` registry provider without credential scoping, and
  bare aliases through `ForModel` + `WireModel`. `forward()` prefixes `/v1` to the OpenAI path
  for every provider except `custom_openai`.
- **Web UI.** `POST /api/credentials/keys` → `addKeyCred` (`internal/webui/creds.go:387`).
  `POST /api/credentials/{id}/models` → `setCustomModels` (`:216`), gated to the two custom
  providers at `:234`, validated by `validateCustomModels` (`:266`). The add modal's types are
  the `KINDS` table in `static/js/pages/credentials.js`; *Edit models* is shown only for
  custom rows and is a flat editable list.
- **Usage card.** `handleUsageCurrent` (`internal/webui/usage.go`) adds a `metered` block for
  every provider without `PollsUsage`.
- **Status handling.** `forward()` marks a non-refreshable key `revoked` on `401`
  (`internal/proxy/proxy.go` "upstream 401 on API key"), marks it `limited` on `429` with the
  upstream or a fallback `Retry-After` (`:621`), and only counts an error for any other
  `>= 400`, `402` included.
- **CLI/TUI.** `creds add-key` takes `--provider` (default `glm`) and has no `--model`. The
  TUI `k` flow accepts `glm|mimo|privatemode` and infers MiMo from an `sk-` key prefix
  (`internal/tui/update.go`), which an OpenRouter key (`sk-or-v1-…`) would match.

OpenRouter facts (checked live on 2026-12-02, no key needed except where noted):

| Fact | Evidence |
|---|---|
| `GET https://openrouter.ai/api/v1/models` is public; 465 models; ~900 KB | live request |
| Entry fields include `id`, `name`, `context_length` (always set), `top_provider.max_completion_tokens` (null for 7), `supported_parameters`, `pricing.prompt`/`completion` (USD per token, strings) | live request |
| 407 entries list `tools` in `supported_parameters`; 90 IDs end in `:batch`, 10 in `:free`; IDs use `/ . : ~ -` (e.g. `~google/gemini-neon-latest`), longest 56 chars | live request |
| `POST /api/v1/messages` speaks Anthropic Messages; accepts `Authorization: Bearer` and `x-api-key`; invalid key → `401` with an Anthropic-shaped `authentication_error` | live request, fake key |
| `POST /api/v1/messages/count_tokens` → `404` | live request |
| `GET /api/v1/key` with an invalid key → `401 {"error":{"message":"User not found.","code":401}}` | live request, fake key |
| `GET /api/v1/key` 200 body: `data.{label, limit, limit_remaining, limit_reset, usage, usage_daily, usage_weekly, usage_monthly, is_free_tier, expires_at, …}`; amounts in USD | OpenRouter API reference |
| Errors: `401` invalid key, `402` insufficient credits, `429` rate limited (honour `Retry-After`), `403` moderation | OpenRouter errors page |
| "Claude Code with OpenRouter is only guaranteed to work with the Anthropic first-party provider." | OpenRouter Claude Code page |

## Design

### Provider

`provider.OpenRouter ID = "openrouter"`, appended to `registry`:

| Field | Value | Why |
|---|---|---|
| `Name` | `OpenRouter` | display |
| `BaseURL` | `https://openrouter.ai/api` | `forward()` appends `/v1/messages` or `/v1/chat/completions` |
| `Endpoints` | none | the endpoint is not a choice; the UI hides the endpoint field |
| `AliasOnly`, `AdvertisePrefix` | `true`, `claude-or-` | owner decision; any remainder routes here |
| `HasModelsAPI` | `false` | the catalogue is the operator's selection, not upstream `/v1/models` |
| `Augment1M` | `true` | `[1m]` rows for ≥1M windows |
| `OpenAIChat` | `true` | served on `/openai/v1` |
| `Refreshable`, `PollsUsage` | `false`, `false` | static key; no 5h/7d utilisation |

`creds list`, the endpoint row of a card, and `endpoint_editable` treat the endpoint as fixed:
an OpenRouter credential's stored `base_url` is always empty, and moving it is refused
(`UpdateKeyEndpoint` and `POST /api/credentials/{id}/endpoint` answer an error).

### Catalogue package: `internal/openrouter`

A small package owns everything OpenRouter-specific that is not routing:

- `Catalogue(ctx) ([]Model, error)`: `GET https://openrouter.ai/api/v1/models`, no key,
  through a client that refuses redirects, with a 20 s timeout and an 8 MiB body cap. Keeps
  entries whose `supported_parameters` contains `tools`, whose `architecture.output_modalities`
  contains `text`, and whose ID does not end in `:batch`. Each `Model` carries `ID`, `Name`,
  `ContextLength`, `MaxOutput` (0 when null), `PromptPrice`, `CompletionPrice` (USD per
  million tokens, parsed from the per-token strings; 0 when unparseable). Sorted by ID.
  Cached in memory for 1 hour; a failed refresh serves the last good list, and the first
  failure is returned as an error.
- `CheckKey(ctx, key) (KeyInfo, error)`: `GET https://openrouter.ai/api/v1/key` with
  `Authorization: Bearer`. `401`/`403` → `ErrKeyRejected`; other non-200 → a transient error
  naming the status; a 200 whose body has no `data` object → error. `KeyInfo` holds `Usage`,
  `UsageDaily`, `UsageWeekly`, `UsageMonthly` (float64 USD), `Limit` and `LimitRemaining`
  (`*float64`, nil when OpenRouter sends null = unlimited), `LimitReset` (string, "" when
  null), `IsFreeTier`.
- `Credit(ctx, credID, key) (KeyInfo, time.Time, bool)`: `CheckKey` cached per credential
  for 60 s; a failed fetch serves the last good reading with its time; `false` when there has
  never been one.

The base URL is a package constant shared with the registry entry, so tests swap it through
an unexported variable, never by configuration. Tests never reach openrouter.ai.

### Adding a key

`ingest.ImportKey` gains a models argument used only by OpenRouter (other providers must pass
none, or get an error). For `provider.OpenRouter`:

1. Reject a blank key, a duplicate access token, and an empty model list.
2. Verify with `openrouter.CheckKey` instead of `VerifyKey`. `ErrKeyRejected` → "OpenRouter
   rejected the API key"; a transient error is returned as is and nothing is stored.
3. Resolve every selected ID against `openrouter.Catalogue`: unknown IDs are refused by name
   ("not an OpenRouter model with tool calling: x"). Store `creds.Model{ID, DisplayName:
   Name, ContextWindow: ContextLength, MaxOutput}` for each, in selection order, de-duplicated
   case-insensitively.
4. Store with `subscription_type` empty, `base_url` empty, weight default 1.

If the catalogue cannot be fetched, the add fails with that error: storing IDs without
metadata would give 200K windows to 1M models.

### Choosing and editing models

- `GET /api/openrouter/models` (web UI cookie auth): the filtered catalogue as
  `[{id, name, context_length, max_output, prompt_usd_per_mtok, completion_usd_per_mtok}]`.
  `502` with the error when the catalogue is unavailable.
- `POST /api/credentials/keys` accepts `models: ["id", …]` and passes them to `ImportKey`.
- `POST /api/credentials/{id}/models` also accepts OpenRouter credentials. For them the body's
  model IDs are resolved against the catalogue exactly as at add time (metadata is never taken
  from the client); IDs only, at least one.
- Web UI: an `OpenRouter` entry in `KINDS` with only the key, label and weight fields plus a
  model picker: a search box filtering by ID or name, a list of rows with a checkbox, name,
  ID, context window and prompt/completion price, and a "N selected" count. Selected models
  stay listed above the results while searching. *Edit models* on an OpenRouter card opens the
  same picker pre-ticked. The picker is plain DOM in the existing ES-module style, no
  dependency.
- CLI: `creds add-key --provider openrouter --model ID [--model ID]…` (key from stdin as
  today); `creds openrouter-models [--search TEXT]` prints ID, context, output and prices.
- TUI `k`: provider `openrouter` accepted; an `sk-or-` key prefix infers OpenRouter before the
  MiMo `sk-` rule; an extra prompt asks for comma-separated model IDs.

### Routing and catalogue

- `ForModel("claude-or-x")` → `openrouter`; `WireModel` strips `claude-or-`. Every active
  OpenRouter credential is a candidate for every OpenRouter model: the selection decides what
  is advertised, not which key serves it, because any key can serve any model. No model
  scoping of sticky keys (they are provider-scoped as for every registry provider).
- `serveModels` builds OpenRouter's entries with `customModels(list, provider.OpenRouter)`
  (the union of selected models over active/limited keys), then `augment1M`, then
  `advertise`. Display names get the usual ` (OpenRouter)` suffix.
- `/openai/v1/models` lists them as `openrouter/<id>`; `openAIRoute` already routes that
  form. `count_tokens` is forwarded and its `404` relayed, as for MiMo.

### Credit on the Subscriptions page

`handleUsageCurrent` adds, for each OpenRouter credential, a `credit` object when
`openrouter.Credit` has a reading:

```json
"credit": {"usage_usd": 25.5, "limit_usd": 100, "remaining_usd": 74.5,
           "limit_reset": "monthly", "usage_daily_usd": 1.2, "usage_weekly_usd": 8.4,
           "usage_monthly_usd": 25.5, "is_free_tier": false, "checked_at": "<RFC3339>"}
```

`limit_usd` and `remaining_usd` are omitted when the key has no limit. Credentials are fetched
concurrently with a 5 s budget for the whole page; a slow or failed fetch leaves its card
without `credit` (or with the last good one). The card shows a "Credit" meter
(`usage / limit`, label "$25.50 of $100 · resets monthly") when there is a limit, otherwise a
no-bar row "$25.50 spent · $8.40 this week", above the metered token rows.

### 402: out of credit

For OpenRouter, an upstream `402` marks the credential `limited` until now + 10 minutes,
relays the `402` unchanged, and logs at WARN "upstream 402; marked credential limited". The
existing rules then apply: limited keys are skipped for new conversations while an active one
exists, and a later `200` heals the status. Other providers keep today's behaviour.

### Alternatives considered

| Option | Why not |
|---|---|
| Keep the custom-host path and only add a picker | the operator still types the URL; no free key check, no `/openai/v1`, no credit |
| Advertise OpenRouter's whole catalogue | 400+ picker rows; the owner wants a choice |
| One global model selection instead of per key | per key reuses the `models` column, *Edit models* and the fingerprint; the advertised set is the union, so behaviour is the same with one key |
| Scope bindings to the keys that selected a model (as custom hosts do) | any key serves any model; scoping only adds failure modes |
| Browser fetches openrouter.ai directly | CSP and CORS; and the CLI/TUI need the same filtered list |
| Treat credit as a usage window in `usage_history` | changes selection scoring and the meaning of 5h/7d columns; out of scope |

## Compatibility and rollout

- New `credentials.provider` value `openrouter`; no schema change (`provider` is TEXT,
  `models` exists). Older binaries reading a row with an unknown provider fall back to
  Anthropic in `provider.Get`, so a rollback must first disable or delete OpenRouter rows.
  Rollback step: `creds disable <id>` for each OpenRouter credential, then deploy the old
  image.
- Existing `custom` rows pointing at openrouter.ai are untouched and keep their `claude-`
  aliases.
- Web API: new `GET /api/openrouter/models`; `POST /api/credentials/keys` gains an optional
  `models`; `/api/usage/current` rows gain an optional `credit`. Additive only.
- Deploy: push to `main` → CI → `:latest` → Watchtower; needs the owner's OK.

## Failure modes and security

- **The API key** is stored like other keys (`access_token`), never returned to the browser,
  never logged (only the existing `sk-…xxxx` debug shape). It is sent only to the fixed
  `https://openrouter.ai/api` host; the endpoint cannot be changed, so a key cannot be
  redirected. Clients refuse redirects.
- **Untrusted catalogue.** The models list is external JSON: bounded body, per-field type
  checks, IDs kept only if non-empty, at most 256 chars and free of control characters and
  whitespace; names truncated to 200 chars; rendered with `textContent` in the UI. A
  malformed entry is skipped, not fatal.
- **Untrusted `/key` body.** Bounded (64 KiB); missing or wrong-typed numbers read as absent.
- **Outage.** Catalogue down: adding or editing fails with a clear error; serving is
  unaffected (the selection is stored). `/key` down: cards show the last reading or none;
  serving is unaffected.
- **Cost.** No token is ever spent by the proxy itself: verification and credit use `/key`.
- **Concurrency.** Caches guarded by a mutex; one in-flight catalogue fetch at a time
  (concurrent callers wait for it).
- **Privacy.** Prompts go to whichever upstream OpenRouter routes to; prompt capture applies
  as for other non-Privatemode providers. Documented, not changed.
- **Compatibility of non-Anthropic models with Claude Code** is OpenRouter's translation, not
  ours; documented with OpenRouter's own caveat.

## Acceptance criteria

- [ ] AC1: `provider_test.go`: `ForModel("claude-or-moonshotai/kimi-k2")` = `openrouter`,
  `WireModel` = `moonshotai/kimi-k2`; `[1m]` suffix and `~`/`:` IDs route the same; `Valid`.
- [ ] AC2: `internal/openrouter` tests (httptest): catalogue filter (tools, text output, no
  `:batch`), price parsing, malformed entries skipped, body cap, cache and last-good
  fallback; `CheckKey` 200/401/500/malformed; `Credit` cache and fallback.
- [ ] AC3: `ingest` tests: OpenRouter import stores metadata from the catalogue; rejects an
  empty selection, an unknown ID, a duplicate key and a `401` key; never calls `/v1/messages`;
  other providers reject a non-empty models argument.
- [ ] AC4: proxy tests: `/v1/models` lists `claude-or-<id>` with display name, window, max
  output and `[1m]` rows for ≥1M; union across two keys; a disabled key's models disappear;
  `/openai/v1/models` lists `openrouter/<id>`; a `/v1/messages` request for `claude-or-x`
  reaches the fake upstream at `/api/v1/messages` with model `x` and Bearer auth; a chat
  request reaches `/api/v1/chat/completions`.
- [ ] AC5: proxy test: upstream `402` → response `402` unchanged, credential `limited` with
  `retry_after` ≈ now+10 min; the same `402` from GLM leaves the status unchanged.
- [ ] AC6: webui tests: `GET /api/openrouter/models`; add via `/api/credentials/keys` with
  models; `/{id}/models` for OpenRouter resolves metadata server-side and rejects unknown IDs;
  endpoint change refused; `/api/usage/current` carries `credit` (limit and no-limit cases).
- [ ] AC7: `mock.js` serves the new endpoint, an OpenRouter credential and a `credit` block;
  the picker and card render in `?mock=1` (checked in a browser).
- [ ] AC8: CLI `creds add-key --provider openrouter --model …` and `creds openrouter-models`
  work against a fake server in tests; TUI infers OpenRouter from `sk-or-`.
- [ ] AC9: `go test -race ./...`, `gofmt`, `go vet`, `golangci-lint` clean.
- [ ] AC10 (live, needs the owner's key, before merge): add a real key with
  `moonshotai/kimi-k2` and one Anthropic model; a local `claude -p` run with
  `claude-or-moonshotai/kimi-k2` completes a turn that uses a tool; the card shows credit;
  `/openai/v1/chat/completions` answers for `openrouter/moonshotai/kimi-k2`.
- [ ] AC11: docs: CLAUDE.md provider table and an OpenRouter section, README section,
  docs/WEBUI.md endpoints and `credit` field.

## Constraints

- Go 1.26.2 module; no new dependencies (Go or JS); the web UI stays build-free ES modules.
- Tests never call openrouter.ai, Anthropic or any real upstream.
- Secrets never in code, logs, test fixtures that look real, or commits.
- Conventional commits `type(scope): lowercase summary`, no AI attribution, no
  `Co-Authored-By` trailers.
- Existing provider behaviour is unchanged except where this spec says so.
- Every new `/api` endpoint gets a `mock.js` counterpart.

## Open questions

None.
