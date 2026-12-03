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
		`{"provider":"glm","api_key":"k","models":["glm-4.7"]}`:                                                       "models are only accepted for OpenRouter and Boundless keys",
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
	if took > 2900*time.Millisecond {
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
