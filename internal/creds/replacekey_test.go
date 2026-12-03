package creds

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/p4u/claude-proxy/internal/provider"
	"github.com/p4u/claude-proxy/internal/store"
)

// AC3: ReplaceKey writes the key and returns the credential to service in one
// transaction, keeping everything else; a key stored on another credential
// changes nothing.
func TestReplaceKey(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(filepath.Join(t.TempDir(), "rk.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	models := []Model{{ID: "z-ai/glm-5.3-flash", DisplayName: "z-ai/glm-5.3-flash", ContextWindow: 202752}}
	c, err := InsertKeyWithModels(ctx, db, provider.Boundless, "team", "bl-old", models, 3)
	if err != nil {
		t.Fatal(err)
	}
	other, err := InsertKey(ctx, db, provider.GLM, "zai", "", "taken-key", "", 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := MarkRequest(ctx, db, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO conversations (id,credential_id,created_at,last_seen_at,bound_at) VALUES ('boundless:conv',?,1,1,1)`, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE credentials SET status='suspended', retry_after=?, status_reason='r', status_since=5,
		error_streak=4, error_streak_kind='401:authentication_error', error_streak_since=9 WHERE id=?`, time.Now().Add(time.Hour).Unix(), c.ID); err != nil {
		t.Fatal(err)
	}

	if err := ReplaceKey(ctx, db, c.ID, "taken-key"); !errors.Is(err, ErrDuplicateKey) {
		t.Fatalf("duplicate: %v", err)
	}
	if got, _ := Get(ctx, db, c.ID); got.AccessToken != "bl-old" || got.Status != StatusSuspended {
		t.Fatalf("a refused replace changed the row: %+v", got)
	}
	if err := ReplaceKey(ctx, db, "cred_missing", "bl-new"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}

	if err := ReplaceKey(ctx, db, c.ID, "bl-new"); err != nil {
		t.Fatal(err)
	}
	got, err := Get(ctx, db, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.AccessToken != "bl-new" || got.Status != StatusActive || got.RetryAfter != nil || got.StatusReason != "" ||
		!got.StatusSince.IsZero() || got.Label != "team" || got.Weight != 3 || got.RequestCount != 1 ||
		got.Provider != provider.Boundless || !reflect.DeepEqual(got.Models, models) {
		t.Fatalf("after replace: %+v", got)
	}
	var streak int
	var kind string
	var since int64
	if err := db.QueryRowContext(ctx, `SELECT error_streak, error_streak_kind, error_streak_since FROM credentials WHERE id=?`, c.ID).
		Scan(&streak, &kind, &since); err != nil || streak != 0 || kind != "" || since != 0 {
		t.Fatalf("streak = %d %q %d (%v)", streak, kind, since, err)
	}
	var bound string
	if err := db.QueryRowContext(ctx, `SELECT credential_id FROM conversations WHERE id='boundless:conv'`).Scan(&bound); err != nil || bound != c.ID {
		t.Fatalf("binding = %q (%v)", bound, err)
	}
	// The same key again is not a duplicate of itself.
	if err := ReplaceKey(ctx, db, c.ID, "bl-new"); err != nil {
		t.Fatalf("same key: %v", err)
	}
	if o, _ := Get(ctx, db, other.ID); o.AccessToken != "taken-key" {
		t.Fatalf("the other credential changed: %+v", o)
	}
}
