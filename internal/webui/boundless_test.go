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
