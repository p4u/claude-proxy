# OpenRouter provider: design

Status: approved (2026-12-02)   Class: architectural
Owner decisions so far (all 2026-12-02):
- OpenRouter becomes its own provider type. The endpoint is fixed; the operator supplies only
  an API key and picks the models to serve from OpenRouter's live catalogue.
- Picker IDs are `claude-or-<openrouter id>`.
- Models are served to Claude Code (`/v1/messages`) and to OpenAI clients (`/openai/v1`).
- The selection list offers only tool-capable models.
- The Subscriptions page shows each key's credit (spent / limit) read from OpenRouter.
- Delivered through the agentic-dev delivery path.

Spec audit (`.delivery/2026-12-02-openrouter-provider/audit-spec.md`): 0 Critical, 6
Important, 12 Minor, all accepted and folded in below. Two change the first draft's behaviour
and are flagged for the owner: only selected models are served (F2), and conversations on a
key that ran out of credit move to another OpenRouter key (F4).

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
4. Only selected models are served. A request for any other OpenRouter model is refused
   locally and spends nothing.
5. The operator can change a key's selection later from its card (*Edit models*), with the
   same picker.
6. Each OpenRouter key's card shows its credit: spent and limit in USD, with a bar when the
   key has a limit, plus the proxy-metered token rows other key providers already show.
7. A key verified at add time costs nothing (`GET /api/v1/key`). An invalid, expired or
   provisioning key is refused before it is stored.
8. A key that runs out of credit stops receiving new conversations for a while, and the
   conversations already on it move to another OpenRouter key when one is active.

## Non-goals

- No OpenRouter routing preferences (provider ordering, `provider.only`, data-collection
  flags, fallbacks). Requests go to OpenRouter as the client sent them, minus the alias.
- No attribution headers (`HTTP-Referer`, `X-Title`).
- No use of credit in selection scoring. Credit is displayed; the only routing effects are the
  `402` rule and the limited-pin move in goal 8.
- No OpenRouter OAuth (PKCE key provisioning) and no management/provisioning keys.
- No change to existing custom hosts: an OpenRouter row added as `custom` keeps working and is
  not migrated.
- No `:batch` models and no models without tool calling in the picker.

## Current state

- **Registry.** `internal/provider/provider.go:236` (`var registry`) is the only list of
  providers; `All`, `Get` (unknown IDs fall back to Anthropic), `Valid` (`:492`), `ForModel`
  (`:512`) and `WireModel` (`:565`) derive from it. Privatemode (`:347-381`) is the template
  for a fixed-endpoint, alias-only provider: `AliasOnly: true`, `AdvertisePrefix:
  "claude-pm-"`, `OpenAIChat: true`, `Augment1M: true`. `ForModel` matches an alias-only
  prefix before native prefixes, so a `claude-or-` alias cannot fall to Anthropic's `claude-`
  catch-all. `WireModel` slices the original string, so `claude-pm-x[1m]` → `x[1m]`
  (`:571-572`). `ResolveEndpoint` accepts any `http(s)://` URL for a provider with no presets
  (`:478-480`), and `forward()` sends to `ResolveBaseURL(up.ID, cred.BaseURL)`
  (`internal/proxy/proxy.go:451`).
- **Key import.** `ingest.ImportKey` (`internal/ingest/apikey.go:85`) rejects custom (`:97`)
  and sidecar (`:101`) providers, checks duplicates by access token, provider-blind
  (`creds.HasAccessToken`, `creds.go:427`), resolves the endpoint and calls `VerifyKey`
  (`:29`), which POSTs a `max_tokens:1` message to `<base>/v1/messages`. `creds.InsertKey`
  stores no models; `ImportCustomHost` (`:521`) and `creds.InsertCustomKey` do.
- **Per-credential models.** `creds.Model{ID, DisplayName, ContextWindow, MaxOutput}` lives in
  the `models` column. `customModels(list, prov)` (`internal/proxy/custom.go:91`) builds
  catalogue entries from active/limited credentials of one provider; `serveModels` uses it
  only for `custom`/`custom_openai` (`internal/proxy/models1m.go:724`) and never runs
  `augment1M` on them. A provider with `HasModelsAPI=false` and no explicit branch falls into
  the `StaticModels` branch and advertises nothing. `catalogueFingerprint` already hashes
  every active/limited credential's models.
- **OpenAI surface.** `openAIRoute` (`internal/proxy/openaiapi.go:44`) cuts the model at the
  first `/` and returns not-routable when the left part is not an `OpenAIChat` provider
  (`:46-49`), before the custom and alias branches (`:60-70`). `serveOpenAIModels` keeps only
  catalogue IDs `openAIRoute` accepts (`:113-116`). `forward()` prefixes `/v1` to the OpenAI
  path for every provider except `custom_openai` (`proxy.go:421-424`).
- **Custom lookup.** `matchCustomModel` runs only when `ForModel` returns the default
  provider (`proxy.go:141`), so an alias-only prefix captures a custom model whose advertised
  name starts with it.
- **Web UI.** `POST /api/credentials/keys` → `addKeyCred` (`internal/webui/creds.go:387`).
  `POST /api/credentials/{id}/models` → `setCustomModels` (`:216`), body
  `{"models":[creds.Model]}` (`:218-220`), gated to the two custom providers at `:234`,
  validated by `validateCustomModels` (`:266`). The add modal's types are the `KINDS` table in
  `static/js/pages/credentials.js`; provider names also live in `PROVIDERS`
  (`static/js/providers.js:4-13`, unknown IDs render as "◇ … order 99") and the label map at
  `credentials.js:154`. *Edit models* is shown only for custom rows and is a flat editable
  list. The dashboard sets no Content-Security-Policy (only `claudiologin.go:69` does).
- **Usage card.** `handleUsageCurrent` (`internal/webui/usage.go`) adds a `metered` block for
  every provider without `PollsUsage`.
- **Status handling.** `forward()` marks a non-refreshable key `revoked` on `401`
  (`proxy.go:561-584`), marks it `limited` on `429` with the upstream or a fallback
  `Retry-After` (`:621-631`), and only counts an error for any other `>= 400`, `402` included
  (`:646-647`). New conversations skip limited keys while an active one exists
  (`internal/pool/pool.go:385-387`). An existing pin on a limited key is kept unless it is
  saturated or a subagent child (`pool.go:242-250`, `pickActiveOnly`). The janitor returns
  `limited` to `active` once `retry_after` passes (`pool.go:672-675`).
- **claudio.** `/v1/claudio/config` takes the first `[1m]` catalogue entry per family by
  substring (`internal/claudioapi/claudioapi.go:303-320`, `:337-344`), with no provider test.
- **Observe-only.** `ObserveOnly` is `count_tokens` or a model containing `haiku`
  (`proxy.go:194`).
- **CLI/TUI.** `creds add-key` takes `--provider` (default `glm`) and has no `--model`. The
  TUI `k` flow accepts `glm|mimo|privatemode` and infers MiMo from an `sk-` key prefix
  (`internal/tui/update.go:357`), which an OpenRouter key (`sk-or-v1-…`) would match.
- **Old binaries.** A binary without the registry entry resolves `openrouter` to Anthropic:
  it never routes to the row (`pool.go:386`, `routing.go:126`), but its usage poller
  (`internal/usage/usage.go:434-440`, skips only `disabled`/`revoked`) and `creds usage`
  (`cmd/claude-proxy/main.go:964-968`, no status filter) send the row's access token to
  Anthropic's `/api/oauth/usage`.

OpenRouter facts (checked live on 2026-12-02, no key needed except where noted):

| Fact | Evidence |
|---|---|
| `GET https://openrouter.ai/api/v1/models` is public; 465 models; ~900 KB | live request |
| Entry fields include `id`, `name`, `context_length` (always set), `top_provider.max_completion_tokens` (null for 7), `supported_parameters`, `architecture.output_modalities`, `pricing.prompt`/`completion` (USD per token, strings) | live request |
| 407 entries list `tools` in `supported_parameters`; 90 IDs end in `:batch`, 10 in `:free`; IDs use `/ . : ~ -` (e.g. `~google/gemini-neon-latest`), longest 56 chars | live request |
| `POST /api/v1/messages` speaks Anthropic Messages; accepts `Authorization: Bearer` and `x-api-key`; invalid key → `401` with an Anthropic-shaped `authentication_error` | live request, fake key |
| `POST /api/v1/messages/count_tokens` → `404` | live request |
| `GET /api/v1/key` with an invalid key → `401 {"error":{"message":"User not found.","code":401}}` | live request, fake key |
| `GET /api/v1/key` 200 body: `data.{label, limit, limit_remaining, limit_reset, usage, usage_daily, usage_weekly, usage_monthly, is_free_tier, is_provisioning_key, is_management_key, expires_at, …}`; amounts in USD; `limit` null = unlimited | OpenRouter API reference |
| Errors: `401` invalid key, `402` insufficient credits (also for one request costing more than the remaining credit), `429` rate limited (honour `Retry-After`), `403` moderation | OpenRouter errors page |
| "Claude Code with OpenRouter is only guaranteed to work with the Anthropic first-party provider." | OpenRouter Claude Code page |

## Design

### Provider

`provider.OpenRouter ID = "openrouter"`, appended to `registry`:

| Field | Value | Why |
|---|---|---|
| `Name` | `OpenRouter` | display |
| `BaseURL` | `https://openrouter.ai/api` | `forward()` appends `/v1/messages` or `/v1/chat/completions` |
| `Endpoints` | none | the endpoint is not a choice |
| `FixedEndpoint` (new field) | `true` | see below |
| `AliasOnly`, `AdvertisePrefix` | `true`, `claude-or-` | owner decision |
| `HasModelsAPI` | `false` | the catalogue is the operator's selection, not upstream `/v1/models` |
| `Augment1M` | `true` | `[1m]` rows for ≥1M windows |
| `OpenAIChat` | `true` | served on `/openai/v1` |
| `Refreshable`, `PollsUsage` | `false`, `false` | static key; no 5h/7d utilisation |

The endpoint is fixed in the registry, not by convention: `Provider.FixedEndpoint` (true only
for OpenRouter) makes `ResolveBaseURL` ignore a stored `base_url`, makes `ResolveEndpoint`
refuse any non-empty choice ("OpenRouter has a fixed endpoint"), and is what
`credView.endpoint_editable` (`!Refreshable && !FixedEndpoint`), `creds list` and the card
read. `UpdateKeyEndpoint` and `POST /api/credentials/{id}/endpoint` answer `400` with the same
message. An OpenRouter credential's stored `base_url` is always empty.

`WireModel` strips a trailing `[1m]` for OpenRouter (`claude-or-x[1m]` → `x`), since
OpenRouter rejects the suffixed name; other providers are unchanged. IDs keep their case and
their `~`, `:` and `/` characters.

### Catalogue package: `internal/openrouter`

A small package owns everything OpenRouter-specific that is not routing. The base URL is a
package constant shared with the registry entry; tests swap it through an unexported
variable, never by configuration. Tests never reach openrouter.ai. All clients refuse
redirects.

- `Catalogue(ctx) ([]Model, error)`: `GET https://openrouter.ai/api/v1/models`, no key, 20 s
  timeout, 8 MiB body cap. Keeps entries whose `supported_parameters` contains `tools`, whose
  ID does not end in `:batch`, and whose `architecture.output_modalities`, when present,
  contains `text` (an entry without the field is kept). Each `Model` carries `ID`, `Name`,
  `ContextLength`, `MaxOutput` (0 when null), `PromptPrice`, `CompletionPrice` (USD per
  million tokens, parsed from the per-token strings; 0 when unparseable). Sorted by ID.
  Cached in memory for 1 hour; one fetch in flight at a time (concurrent callers wait for
  it); a failed refresh serves the last good list, and with none the error is returned.
- `CheckKey(ctx, key) (KeyInfo, error)`: `GET https://openrouter.ai/api/v1/key` with
  `Authorization: Bearer`, 64 KiB body cap. `401`/`403` → `ErrKeyRejected`; other non-200 → a
  transient error naming the status; a 200 whose body has no `data` object → error. `KeyInfo`
  holds `Usage`, `UsageDaily`, `UsageWeekly`, `UsageMonthly` (float64 USD), `Limit` and
  `LimitRemaining` (`*float64`, nil when null = unlimited), `LimitReset` (string, "" when
  null), `IsFreeTier`, `ExpiresAt` (`time.Time`, zero when null) and `Provisioning` (true when
  `is_provisioning_key` or `is_management_key` is true). Missing or wrong-typed fields read as
  absent.
- `Credit(ctx, credID, key) (KeyInfo, time.Time, bool)`: `CheckKey` cached per credential
  for 60 s, keyed by credential ID plus a SHA-256 of the key; a failed fetch is also
  remembered for 60 s (the last good reading, if any, is served with its time, and no new
  request is made); `false` when there has never been a good one. At most 256 entries, oldest
  dropped. `Forget(credID)` drops an entry. A `401`/`403` from `/key` does not change
  credential status; only traffic does.

### Untrusted catalogue

The models list is external JSON. Each entry is type-checked field by field; a malformed entry
is skipped, not fatal. IDs are kept only if non-empty, at most 256 bytes, and free of control
characters and whitespace. Names have control characters removed, whitespace runs collapsed to
one space, are truncated to 200 runes, and are replaced by the ID when empty: names reach
terminals (`creds openrouter-models`, the TUI, Claude Code's picker), not only the browser,
where they are rendered with `textContent`.

### Adding a key

A new `ingest.ImportOpenRouterKey(ctx, db, label, apiKey string, modelIDs []string, weight
int) (*creds.Credential, error)` stores through a new `creds.InsertKeyWithModels`.
`ingest.ImportKey` keeps its signature and refuses `provider.OpenRouter` with "use the
OpenRouter flow", as it does for custom hosts. Steps:

1. Reject a blank key and an empty model list. The duplicate check stays provider-blind; when
   the duplicate is a `custom` row the error names it: "that API key is already stored as
   custom host <label> (<id>); delete it first to add the key as OpenRouter".
2. Verify with `openrouter.CheckKey`, never `/v1/messages`. `ErrKeyRejected` → "OpenRouter
   rejected the API key"; a provisioning/management key → "OpenRouter provisioning keys
   cannot run inference"; an `ExpiresAt` in the past → "the OpenRouter key has expired"; a
   transient error is returned as is. Nothing is stored on any of these. A key with
   `LimitRemaining <= 0` is stored, and the result carries a warning shown by every surface.
3. Resolve every selected ID against `openrouter.Catalogue`, case-insensitively, keeping the
   catalogue's casing: unknown IDs are refused by name ("not an OpenRouter model with tool
   calling: x"). Store `creds.Model{ID, DisplayName: Name, ContextWindow: ContextLength,
   MaxOutput}` for each, in selection order, de-duplicated case-insensitively. If the
   catalogue cannot be fetched the add fails with that error: storing IDs without metadata
   would give 200K windows to 1M models.
4. Store with `subscription_type` empty, `base_url` empty, weight default 1. Label defaults to
   `openrouter`.

`addKeyCred`, `creds add-key` and the TUI call `ImportOpenRouterKey` when the provider is
`openrouter`. A non-empty `endpoint` for OpenRouter, or a non-empty `models` for any other
provider, is refused (`400` on the API).

### Choosing and editing models

- `GET /api/openrouter/models` (web UI cookie auth, new case in the `/api/*` switch): the
  filtered catalogue as `[{id, name, context_length, max_output, prompt_usd_per_mtok,
  completion_usd_per_mtok}]`. `502` with the error when the catalogue is unavailable.
- `POST /api/credentials/keys` accepts `models: ["id", …]` for `provider: "openrouter"`.
- `POST /api/credentials/{id}/models` also accepts OpenRouter credentials, with the endpoint's
  existing body shape `{"models":[{"id":"…"}]}`. For them every field other than `id` is
  ignored, IDs are resolved against the catalogue exactly as at add time, and at least one is
  required. An ID already stored on the credential but no longer in the catalogue is kept
  with its stored metadata instead of being refused.
- Web UI: an `OpenRouter` entry in `KINDS` with only the key, label and weight fields plus a
  model picker: a search box filtering by ID or name, rows with a checkbox, name, ID, context
  window and prompt/completion price, and a "N selected" count. Selected models stay listed
  above the results while searching. Rows with a context window under 200,000 tokens carry a
  "small context for Claude Code" note and remain selectable. *Edit models* on an OpenRouter
  card opens the same picker pre-ticked; stored models no longer in the catalogue are listed
  under "No longer offered by OpenRouter", ticked, and unticking removes them. The picker is
  plain DOM in the existing ES-module style, no dependency. `openrouter` is also added to
  `PROVIDERS` in `static/js/providers.js` (name, mark, colour, order after Privatemode,
  description "OpenRouter keys · credit and proxy-metered usage") and to the label map in
  `pages/credentials.js`. The endpoint field is hidden for OpenRouter.
- CLI: `creds add-key --provider openrouter --model ID [--model ID]…` (key from stdin as
  today); `creds openrouter-models [--search TEXT]` prints ID, context, output and prices.
- TUI `k`: provider `openrouter` accepted; an `sk-or-` key prefix infers OpenRouter before the
  MiMo `sk-` rule; the endpoint prompt is skipped and a prompt asks for comma-separated model
  IDs (an empty answer is refused).
- A custom host model whose advertised ID would start with an alias-only prefix
  (`claude-or-`, `claude-pm-`) is refused by `validateCustomModels` and by the custom import
  paths ("model id or-foo collides with the OpenRouter alias"). Existing rows are not touched.

### Routing and catalogue

- `ForModel("claude-or-x")` → `openrouter`; `WireModel` strips `claude-or-` (and `[1m]`).
- **Only selected models are served.** The selection is the union of models on active or
  limited OpenRouter keys. A request whose wire model is not, case-insensitively, in that
  union is answered locally with `404` (`not_found_error` on `/v1/messages` and
  `count_tokens`, `model_not_found` on `/openai/v1`) and `X-Router-Reason:
  model-not-selected`, before the user limit check and before any binding; it is written to
  `request_log` like a user-quota block (empty credential, zero tokens). Any active
  OpenRouter key is a candidate for any model in the union, because any key can serve any
  model. Sticky keys are provider-scoped (`openrouter:<conv>`), with no model scope.
- `serveModels` gets an explicit OpenRouter branch: `customModels(list, provider.OpenRouter)`,
  then `augment1M`, then `advertise`. Display names get the usual ` (OpenRouter)` suffix.
- `openAIRoute` changes: the `<provider>/<id>` form is taken only when the text before the
  first `/` is a registry provider ID; when it is a provider without `OpenAIChat` the request
  is refused as today; when it is not a provider ID at all the function falls through to the
  custom-host and alias branches instead of returning not-routable. So
  `openrouter/moonshotai/kimi-k2` routes with wire model `moonshotai/kimi-k2`,
  `claude-or-moonshotai/kimi-k2` routes to the same, and `serveOpenAIModels` lists the entry as
  `openrouter/moonshotai/kimi-k2`. A custom OpenAI host model containing `/` gains the same
  fix. `count_tokens` is forwarded and its `404` relayed, as for MiMo.
- claudio: `/v1/claudio/config` defaults and `recommended_default` in `/v1/claudio/models`
  consider only entries whose provider (`provider.ForModel(id)`) is Anthropic, so an
  OpenRouter (or other aliased) model can never become a family default. `/v1/claudio/models`
  labels OpenRouter entries `provider: "openrouter"` through the existing `providerFromID`,
  and `/v1/claudio/pool/health` gains an `openrouter` row through `provider.All()`.
- The haiku half of `ObserveOnly` applies only when the provider is Anthropic; an OpenRouter
  request is observe-only only for `count_tokens`.

### Credit on the Subscriptions page

`handleUsageCurrent` adds, for each OpenRouter credential, a `credit` object when
`openrouter.Credit` has a reading:

```json
"credit": {"usage_usd": 25.5, "limit_usd": 100, "remaining_usd": 74.5,
           "limit_reset": "monthly", "usage_daily_usd": 1.2, "usage_weekly_usd": 8.4,
           "usage_monthly_usd": 25.5, "is_free_tier": false,
           "expires_at": "<RFC3339>", "checked_at": "<RFC3339>"}
```

`limit_usd` and `remaining_usd` are omitted when the key has no limit; `expires_at` when it
has none. Credentials are fetched concurrently; the handler waits at most 2 s in total, and
fetches still running finish in the background and fill the cache for the next poll. A card
whose fetch is slow or failed shows the last good reading or none. The card shows a "Credit"
meter (`usage / limit`, label "$25.50 of $100 · resets monthly") when there is a limit,
otherwise a no-bar row "$25.50 spent · $8.40 this week", above the metered token rows, and
"expires <date>" when set.

### Out of credit and limited pins

For OpenRouter, an upstream `402` on `POST /v1/messages` or `POST
/openai/v1/chat/completions` marks the credential `limited` until now + 10 minutes
(`creds.MarkLimited`, plus `MarkError`), relays the `402` and its body unchanged with no
synthesized `Retry-After`, calls `openrouter.Forget` for the credential, and logs at WARN
"upstream 402; marked credential limited". A `402` is treated as key-wide even when OpenRouter
sent it for a single request costing more than the remaining credit: the key is nearly empty
either way. Other providers keep today's `402` behaviour.

A binding on an OpenRouter credential that is `limited` with `retry_after` in the future (from
a `402` or a `429`) moves to an active OpenRouter key on its next request, through the path a
limited subagent child already uses (`pickActiveOnly`); with no active key it stays. Existing
pool behaviour does the rest: a limited key is not picked for new conversations while an
active OpenRouter key exists; with none active the limited ones are still used; the janitor
returns the key to `active` after the cooldown, so about one new conversation per 10 minutes
probes it; a later `200` heals it at once. A limited key counts as saturated in
`/v1/claudio/pool/health`, as today.

### Alternatives considered

| Option | Why not |
|---|---|
| Keep the custom-host path and only add a picker | the operator still types the URL; no free key check, no `/openai/v1`, no credit |
| Advertise OpenRouter's whole catalogue | 400+ picker rows; the owner wants a choice |
| Serve any model, advertise only the selection | any user could spend the key on any model, including the most expensive; per-user limits count output tokens only |
| One global model selection instead of per key | per key reuses the `models` column, *Edit models* and the fingerprint; the served set is the union, so behaviour is the same with one key |
| Scope bindings to the keys that selected a model (as custom hosts do) | any key serves any model; scoping only adds failure modes |
| Browser fetches openrouter.ai directly | the dashboard makes no third-party requests, and the CLI/TUI need the same filtered list |
| Treat credit as a usage window in `usage_history` | changes selection scoring and the meaning of 5h/7d columns; out of scope |
| Extend `ImportKey` with a models argument | 14 call sites and a new error path for every other provider; the dedicated importer pattern exists |

## Compatibility and rollout

- New `credentials.provider` value `openrouter`; no schema change (`provider` is TEXT,
  `models` exists).
- **Rollback.** A binary that predates this change resolves the unknown provider to
  Anthropic: it never routes to the row or advertises its models, but its usage poller and
  `creds usage` treat it as an Anthropic subscription and send its access token (the
  OpenRouter key) to `api.anthropic.com/api/oauth/usage`. The poller skips `disabled` rows;
  `creds usage` does not, and the old web UI can re-enable the row. Rollback step, with the
  new binary still deployed: note each OpenRouter key's label and selected models, `creds rm
  <id>` for each OpenRouter credential, then deploy the old image. Disabling is not enough.
  After rolling forward again the keys are re-added. If an old binary did run against an
  active OpenRouter row, rotate that key at OpenRouter.
- Existing `custom` rows pointing at openrouter.ai are untouched and keep their `claude-`
  aliases. An operator moving such a row to the new provider deletes it and adds the key
  again; its `claude-<id>` aliases stop resolving and sessions pinned to them must pick the
  `claude-or-<id>` model.
- Web API: new `GET /api/openrouter/models`; `POST /api/credentials/keys` gains an optional
  `models`; `POST /api/credentials/{id}/models` accepts OpenRouter credentials;
  `/api/usage/current` rows gain an optional `credit`. Additive only.
- `creds export` writes OpenRouter keys like other API keys, which `import-bulk` cannot
  restore (pre-existing for GLM/MiMo); unchanged and documented.
- Deploy: push to `main` → CI → `:latest` → Watchtower; needs the owner's OK.

## Failure modes and security

- **The API key** is stored like other keys (`access_token`), never returned to the browser,
  never logged (only the existing `sk-…xxxx` debug shape). It is sent only to
  `https://openrouter.ai/api`, enforced by `FixedEndpoint` in `ResolveBaseURL`,
  `ResolveEndpoint` and `ImportOpenRouterKey`. Clients refuse redirects.
- **Spend.** Only selected models are served; nothing reaches OpenRouter for an unselected
  one. Verification and credit use `/key`, which spends nothing. Per-user output-token limits
  apply as for every provider.
- **Untrusted input**: catalogue and `/key` bodies are bounded and type-checked (see
  *Untrusted catalogue*); model IDs reach upstream only after matching the stored selection.
- **Outage.** Catalogue down: adding or editing fails with a clear error; serving is
  unaffected (the selection is stored). `/key` down: cards show the last reading or none,
  with no extra requests for 60 s; serving is unaffected.
- **Concurrency.** Caches guarded by a mutex; one in-flight catalogue fetch; credit fetches
  that outlive the page request run on a context detached from it with their own 10 s timeout.
- **Privacy.** Prompts go to whichever upstream OpenRouter routes to; prompt capture applies
  as for other non-Privatemode providers. Documented, not changed.
- **Compatibility of non-Anthropic models with Claude Code** is OpenRouter's translation, not
  ours; documented with OpenRouter's own caveat.

## Acceptance criteria

- [ ] AC1: `provider_test.go`: `ForModel` returns `openrouter` for
  `claude-or-moonshotai/kimi-k2`, `claude-or-x[1m]`, `claude-or-~google/gemini-neon-latest` and
  `claude-or-x:free`; `WireModel` returns `moonshotai/kimi-k2`, `~google/gemini-neon-latest`
  and `x:free` unchanged in case, and `x` for `claude-or-x[1m]`; `Valid(openrouter)`;
  `ResolveBaseURL(openrouter, "https://evil.example")` = `https://openrouter.ai/api`;
  `ResolveEndpoint(openrouter, "x")` errors.
- [ ] AC2: `internal/openrouter` tests (httptest): catalogue filter (tools, `:batch`, output
  modalities present/absent), price parsing, malformed entries skipped, ID and name
  sanitising, body cap, cache, single flight and last-good fallback; `CheckKey`
  200/401/403/500/malformed, provisioning and expiry fields; `Credit` cache, failure memo,
  key-hash keying, eviction and `Forget`.
- [ ] AC3: `ingest` tests: `ImportOpenRouterKey` stores metadata from the catalogue in the
  catalogue's casing; refuses an empty selection, an unknown ID, a duplicate key (naming a
  custom duplicate), a `401` key, a provisioning key, an expired key and a non-empty endpoint;
  stores a no-credit key with a warning; never calls `/v1/messages`. `ImportKey` refuses
  `openrouter`; `/api/credentials/keys` refuses `models` for other providers.
- [ ] AC4: proxy tests: `/v1/models` lists `claude-or-<id>` with display name, window, max
  output and `[1m]` rows for ≥1M; union across two keys; a disabled key's models disappear.
  `openAIRoute` cases: `openrouter/moonshotai/kimi-k2`, `claude-or-moonshotai/kimi-k2`,
  `openrouter/openrouter/auto`, `openrouter/x:free` → provider `openrouter` and the expected
  wire model; `anthropic/claude-x` stays not routable. `/openai/v1/models` lists
  `openrouter/<id>`. A `/v1/messages` request for `claude-or-x` reaches the fake upstream at
  `/api/v1/messages` with model `x` and Bearer auth; a chat request reaches
  `/api/v1/chat/completions` with model `moonshotai/kimi-k2`. `/v1/messages` and
  `/openai/v1/chat/completions` requests for an unselected model get the local 404 with
  `X-Router-Reason: model-not-selected` and reach no upstream.
- [ ] AC5: proxy tests: upstream `402` → response `402` unchanged, credential `limited` with
  `retry_after` ≈ now+10 min; after it a new conversation binds to a second, active
  OpenRouter key, and the conversation that received the `402` is served by the second key on
  its next request; with a single key it stays and receives the upstream `402` again; the
  same on `/openai/v1/chat/completions`; a `402` from GLM leaves the status unchanged.
- [ ] AC6: webui tests: `GET /api/openrouter/models` (200 and 502); add via
  `/api/credentials/keys` with models; `/{id}/models` for OpenRouter resolves metadata
  server-side, rejects unknown IDs and keeps stored IDs that left the catalogue; endpoint
  change refused; `/api/usage/current` carries `credit` (limit and no-limit cases) and
  returns within the 2 s budget against a slow fake; `validateCustomModels(custom,
  [{id:"or-x"}])` fails.
- [ ] AC7: `mock.js` serves the new endpoint, an OpenRouter credential and a `credit` block;
  the picker (search, tick, small-context note, no-longer-offered group) and the card render
  in `?mock=1`, checked in a browser.
- [ ] AC8: CLI `creds add-key --provider openrouter --model …` and `creds openrouter-models`
  work against a fake server in tests.
- [ ] AC9: claudioapi test: with a catalogue holding only
  `claude-or-anthropic/claude-opus-4.5[1m]`, `/v1/claudio/config` sets no
  `ANTHROPIC_DEFAULT_OPUS_MODEL`; pool health lists `openrouter`.
- [ ] AC10: proxy test: a streamed `/v1/messages` reply for `claude-or-x` whose upstream
  `message_start` reports model `x`, preceded by an SSE comment line, reaches the client with
  model `claude-or-x` and the comment passed through; `request_log` records model `x`, the
  four token counts and conv ID `openrouter:<id>`. A streamed `/openai/v1/chat/completions`
  request reaches the upstream with `stream_options.include_usage`, and its token counts land
  in `request_log`. An OpenRouter haiku request is not observe-only.
- [ ] AC11: an existing `custom` credential with base URL `https://openrouter.ai/api` and model
  `anthropic/claude-x` still routes `claude-anthropic/claude-x` to itself after an OpenRouter
  key is added.
- [ ] AC12: `/api/stats/subscriptions` groups OpenRouter traffic under OpenRouter.
- [ ] AC13: TUI test: an `sk-or-` key infers `openrouter`; the flow asks for model IDs and no
  endpoint; an empty model answer is refused.
- [ ] AC14: `go test -race ./...`, `gofmt`, `go vet`, `golangci-lint` clean.
- [ ] AC15 (live, needs the owner's key, before merge): add a real key with
  `moonshotai/kimi-k2` and one Anthropic model; a local `claude -p` run with
  `claude-or-moonshotai/kimi-k2` completes a turn that uses a tool; the card shows credit;
  `/openai/v1/chat/completions` answers for `openrouter/moonshotai/kimi-k2`; an unselected
  model is refused locally.
- [ ] AC16: docs: CLAUDE.md provider table and an OpenRouter section, README section,
  docs/WEBUI.md endpoints and the `credit` field, including the rollback rule.

## Constraints

- Go 1.26.2 module; no new dependencies (Go or JS); the web UI stays build-free ES modules.
- Tests never call openrouter.ai, Anthropic or any real upstream.
- Secrets never in code, logs, test fixtures that look real, or commits.
- Conventional commits `type(scope): lowercase summary`, no AI attribution, no
  `Co-Authored-By` trailers.
- Existing provider behaviour is unchanged except where this spec says so (the `openAIRoute`
  fall-through and the custom-model prefix refusal).
- Every new `/api` endpoint gets a `mock.js` counterpart.

## Open questions

None.
