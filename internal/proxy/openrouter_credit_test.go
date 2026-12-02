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

// An OpenRouter 402 rests the key and heals itself, so it is booked once and
// never starts a suspension streak, even when the body names a billing_error
// (the Anthropic-shaped surface) and the threshold is reached.
func TestOpenRouterOutOfCreditNeverSuspends(t *testing.T) {
	billing := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusPaymentRequired)
		fmt.Fprint(w, `{"type":"error","error":{"type":"billing_error","message":"Insufficient credits"}}`)
	}
	h, db, _ := orSetup(t, billing)
	h.Suspend = creds.SuspendPolicy{After: 2}
	a := orKey(t, db, "sk-or-v1-a", orX)
	msg := `{"model":"claude-or-x","max_tokens":8,"messages":[{"role":"user","content":"hi"}]}`
	for i := range 4 {
		if w := orPost(h, "/v1/messages", msg, map[string]string{"X-Router-Conversation-ID": "conv-s"}); w.Code != http.StatusPaymentRequired {
			t.Fatalf("request %d: status %d, want the upstream 402", i+1, w.Code)
		}
	}
	c, err := creds.Get(context.Background(), db, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if c.Status != creds.StatusLimited || c.ErrorCount != 4 {
		t.Fatalf("after four 402s: status %q, errors %d; want limited with 4 errors", c.Status, c.ErrorCount)
	}
}

// An OpenRouter 403 (moderation, key limit) is booked once and never suspends.
func TestOpenRouter403NeverSuspends(t *testing.T) {
	denied := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprint(w, `{"type":"error","error":{"type":"permission_error","message":"Key limit exceeded"}}`)
	}
	h, db, _ := orSetup(t, denied)
	h.Suspend = creds.SuspendPolicy{After: 2}
	a := orKey(t, db, "sk-or-v1-a", orX)
	msg := `{"model":"claude-or-x","max_tokens":8,"messages":[{"role":"user","content":"hi"}]}`
	for i := range 4 {
		if w := orPost(h, "/v1/messages", msg, map[string]string{"X-Router-Conversation-ID": "conv-f"}); w.Code != http.StatusForbidden {
			t.Fatalf("request %d: status %d, want the upstream 403", i+1, w.Code)
		}
	}
	c, err := creds.Get(context.Background(), db, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if c.Status != creds.StatusActive || c.ErrorCount != 4 {
		t.Fatalf("after four 403s: status %q, errors %d; want active with 4 errors", c.Status, c.ErrorCount)
	}
}
