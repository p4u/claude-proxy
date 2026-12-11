package ingest

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/provider"
	"github.com/p4u/claude-proxy/internal/store"
)

// Revoked keys that authenticate again (GLM, custom OpenAI host) are
// reactivated with one request each; one still rejected,
// a disabled key and a revoked OAuth login are left alone.
func TestRecheckRevoked(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") == "Bearer bad-SENTINEL" {
			// Error text echoed back must not reach the log.
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, "upstream says bad-SENTINEL")
			return
		}
		if r.URL.Path == "/v1/chat/completions" && r.Header.Get("Authorization") == "Bearer good-openai" {
			_, _ = io.WriteString(w, `{"id":"c","model":"m","choices":[{"message":{"content":"ok"},"finish_reason":"stop"}]}`)
			return
		}
		if r.URL.Path != "/v1/messages" || r.Header.Get("Authorization") != "Bearer good" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = io.WriteString(w, `{"type":"message","content":[]}`)
	}))
	t.Cleanup(upstream.Close)

	db, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ctx := context.Background()
	add := func(key string, status creds.Status) string {
		c, err := creds.InsertKey(ctx, db, provider.GLM, key, "", key, upstream.URL, 1)
		if err != nil {
			t.Fatal(err)
		}
		if err := creds.SetStatus(ctx, db, c.ID, status); err != nil {
			t.Fatal(err)
		}
		return c.ID
	}
	healed := add("good", creds.StatusRevoked)
	stillBad := add("bad-SENTINEL", creds.StatusRevoked)
	// A 429 cooldown left from before the 401 must not outlive reactivation.
	if _, err := db.Exec(`UPDATE credentials SET retry_after=? WHERE id=?`, time.Now().Add(time.Hour).Unix(), healed); err != nil {
		t.Fatal(err)
	}
	disabled := add("good-but-disabled", creds.StatusDisabled)
	openai, err := creds.InsertKey(ctx, db, provider.CustomOpenAI, "openai", "", "good-openai", upstream.URL+"/v1", 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := creds.SetStatus(ctx, db, openai.ID, creds.StatusRevoked); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO credentials (id,label,access_token,refresh_token,expires_at,status,weight,created_at)
		VALUES ('cred_oauth','oauth','tok','ref',0,'revoked',1,0)`); err != nil {
		t.Fatal(err)
	}

	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	if n := RecheckRevoked(ctx, db, logger); n != 2 {
		t.Fatalf("reactivated %d, want 2", n)
	}
	if strings.Contains(logs.String(), "SENTINEL") {
		t.Errorf("log carries upstream text or the key: %s", logs.String())
	}
	if c, _ := creds.Get(ctx, db, healed); c.RetryAfter != nil {
		t.Errorf("retry_after kept after reactivation: %v", c.RetryAfter)
	}
	if n := calls.Load(); n != 3 {
		t.Errorf("upstream calls = %d, want 3 (one per revoked key)", n)
	}
	for id, want := range map[string]creds.Status{
		healed: creds.StatusActive, openai.ID: creds.StatusActive, stillBad: creds.StatusRevoked,
		disabled: creds.StatusDisabled, "cred_oauth": creds.StatusRevoked,
	} {
		c, err := creds.Get(ctx, db, id)
		if err != nil {
			t.Fatal(err)
		}
		if c.Status != want {
			t.Errorf("%s status = %s, want %s", c.Label, c.Status, want)
		}
	}
}
