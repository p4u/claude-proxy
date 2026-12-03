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
