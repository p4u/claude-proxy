package webui

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

// A credential hidden from stats drops out of the dashboard queries, and a
// settings save that omits hide_stats keeps the flag.
func TestHideStatsExcludesCredential(t *testing.T) {
	db, h := newTestServer(t)
	ctx := context.Background()
	insertValueCredential(t, db, "cred_sub", "max", 5)
	insertValueCredential(t, db, "cred_local", "", 1)
	now := time.Now().Unix()
	for _, cid := range []string{"cred_sub", "cred_local", "cred_local"} {
		if _, err := db.ExecContext(ctx, `INSERT INTO request_log
			(credential_id, conv_id, ts, path, status_code, bytes_sent, bytes_received, latency_ms,
			 model, input_tokens, output_tokens, cache_creation_tokens, cache_read_tokens)
			VALUES (?, 'c', ?, '/v1/messages', 200, 0, 0, 5, 'm', 10, 5, 0, 0)`, cid, now-10); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, `INSERT OR IGNORE INTO conversations
			(id, credential_id, created_at, last_seen_at, request_count, status)
			VALUES (?, ?, ?, ?, 1, 'active')`, "conv_"+cid, cid, now-10, now-10); err != nil {
			t.Fatal(err)
		}
	}
	cookie := loginCookie(t, h)
	// requests and active conversations on the overview tiles
	requests := func() [2]int64 {
		var o struct {
			Requests int64 `json:"requests"`
			Active   int64 `json:"active_conversations"`
		}
		w := do(t, h, http.MethodGet, "/api/overview?period=1h", "", cookie)
		if err := json.Unmarshal(w.Body.Bytes(), &o); err != nil {
			t.Fatalf("overview: %v %s", err, w.Body.String())
		}
		return [2]int64{o.Requests, o.Active}
	}
	if got := requests(); got != [2]int64{3, 2} {
		t.Fatalf("before hiding: requests, active=%v, want [3 2]", got)
	}

	w := do(t, h, http.MethodPost, "/api/credentials/cred_local/settings", `{"label":"local","weight":1,"hide_stats":true}`, cookie)
	if w.Code != http.StatusOK {
		t.Fatalf("settings = %d %s", w.Code, w.Body.String())
	}
	if got := requests(); got != [2]int64{1, 1} {
		t.Fatalf("after hiding: requests, active=%v, want [1 1]", got)
	}
	for _, path := range []string{"/api/stats/tokens?period=1h&group_by=credential", "/api/stats/selection?period=1h", "/api/stats/subscriptions"} {
		if body := do(t, h, http.MethodGet, path, "", cookie).Body.String(); strings.Contains(body, "cred_local") || !strings.Contains(body, "cred_sub") {
			t.Errorf("%s should list cred_sub only: %s", path, body)
		}
	}

	// Omitting hide_stats leaves it set; the list reports it.
	do(t, h, http.MethodPost, "/api/credentials/cred_local/settings", `{"label":"local","weight":2}`, cookie)
	var list []credView
	if err := json.Unmarshal(do(t, h, http.MethodGet, "/api/credentials", "", cookie).Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	for _, c := range list {
		if c.HideStats != (c.ID == "cred_local") {
			t.Errorf("%s hide_stats=%v", c.ID, c.HideStats)
		}
	}

	do(t, h, http.MethodPost, "/api/credentials/cred_local/settings", `{"label":"local","weight":2,"hide_stats":false}`, cookie)
	if got := requests(); got != [2]int64{3, 2} {
		t.Fatalf("after unhiding: requests, active=%v, want [3 2]", got)
	}
}
