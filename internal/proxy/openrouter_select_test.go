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
	susp := orKey(t, db, "sk-or-v1-susp", creds.Model{ID: "only/suspended"})
	if err := creds.SetStatus(ctx, db, susp.ID, creds.StatusSuspended); err != nil {
		t.Fatal(err)
	}
	// An exhausted user still gets the 404: the selection check runs first.
	user := mkUser(t, db, "alice", 10, 3600)
	addUsageRow(t, db, user.ID, time.Now().Add(-time.Minute), 0, 100)

	for _, tc := range []struct{ path, model, kind string }{
		{"/v1/messages", "claude-or-unselected/model", "not_found_error"},
		{"/v1/messages", "claude-or-only/disabled", "not_found_error"},
		{"/v1/messages", "claude-or-only/suspended", "not_found_error"},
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
	if refused != 6 || bindings != 0 {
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
