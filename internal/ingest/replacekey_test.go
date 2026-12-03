package ingest

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/p4u/claude-proxy/internal/boundless"
	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/openrouter"
	"github.com/p4u/claude-proxy/internal/provider"
	"github.com/p4u/claude-proxy/internal/store"
)

// staleCredential stores a key credential of provider p in the state an
// expired key leaves behind: revoked, cooling down, with an error streak, a
// request counter and a conversation pinned to it.
func staleCredential(t *testing.T, db *store.DB, p provider.ID, key string) *creds.Credential {
	t.Helper()
	ctx := context.Background()
	c, err := creds.InsertKeyWithModels(ctx, db, p, "team", key, []creds.Model{{ID: "z-ai/glm-5.3-flash", DisplayName: "z-ai/glm-5.3-flash", ContextWindow: 202752}}, 4)
	if err != nil {
		t.Fatal(err)
	}
	if err := creds.MarkRequest(ctx, db, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO conversations (id,credential_id,created_at,last_seen_at,bound_at) VALUES (?,?,1,1,1)`,
		string(p)+":conv", c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE credentials SET status='revoked', retry_after=?, error_streak=2,
		error_streak_kind='401:authentication_error', error_streak_since=7 WHERE id=?`, time.Now().Add(time.Hour).Unix(), c.ID); err != nil {
		t.Fatal(err)
	}
	c, err = creds.Get(ctx, db, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func assertReplaced(t *testing.T, db *store.DB, before *creds.Credential, key string) {
	t.Helper()
	got, err := creds.Get(context.Background(), db, before.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.AccessToken != key || got.Status != creds.StatusActive || got.RetryAfter != nil || got.Label != before.Label ||
		got.Weight != before.Weight || got.RequestCount != before.RequestCount || !reflect.DeepEqual(got.Models, before.Models) {
		t.Fatalf("after replace: %+v", got)
	}
	var bound string
	if err := db.QueryRow(`SELECT credential_id FROM conversations WHERE id=?`, string(before.Provider)+":conv").Scan(&bound); err != nil || bound != before.ID {
		t.Fatalf("binding = %q (%v)", bound, err)
	}
}

// AC3: a Boundless credential takes a new key, checked for free, and keeps
// its models, label, weight, counters and pins; its credit reading is dropped.
func TestReplaceKeyBoundless(t *testing.T) {
	ctx := context.Background()
	db := keyTestDB(t)
	f := newBLFake(t)
	c := staleCredential(t, db, provider.Boundless, "bl-expired")
	if _, _, ok := boundless.Credit(ctx, c.ID, "bl-expired"); !ok {
		t.Fatal("credit not primed")
	}
	got, err := ReplaceKey(ctx, db, c.ID, "  bl-fresh  ")
	if err != nil {
		t.Fatal(err)
	}
	if got.AccessToken != "bl-fresh" || got.Status != creds.StatusActive {
		t.Fatalf("returned %+v", got)
	}
	assertReplaced(t, db, c, "bl-fresh")
	if paths := f.seen(); !reflect.DeepEqual(paths, []string{"GET /v1/credits", "GET /v1/credits"}) {
		t.Fatalf("Boundless requests = %v", paths)
	}
	if _, _, ok := boundless.Cached(c.ID, "bl-expired"); ok {
		t.Fatal("the old credit reading survived")
	}
	// The same key again succeeds: it is not a duplicate of itself.
	if _, err := ReplaceKey(ctx, db, c.ID, "bl-fresh"); err != nil {
		t.Fatalf("same key: %v", err)
	}
}

// AC3: the same for OpenRouter, whose provisioning and expired keys are
// refused as at add time.
func TestReplaceKeyOpenRouter(t *testing.T) {
	ctx := context.Background()
	db := keyTestDB(t)
	f := newORFake(t)
	c := staleCredential(t, db, provider.OpenRouter, "sk-or-v1-old")
	for body, want := range map[string]string{
		`{"data":{"is_provisioning_key":true}}`:          "OpenRouter provisioning keys cannot run inference",
		`{"data":{"expires_at":"2020-01-01T00:00:00Z"}}`: "the OpenRouter key has expired",
	} {
		f.set(http.StatusOK, body)
		if _, err := ReplaceKey(ctx, db, c.ID, "sk-or-v1-new"); err == nil || err.Error() != want {
			t.Fatalf("%s: %v", body, err)
		}
	}
	if got, _ := creds.Get(ctx, db, c.ID); got.AccessToken != "sk-or-v1-old" || got.Status != creds.StatusRevoked {
		t.Fatalf("a refused key changed the row: %+v", got)
	}
	f.set(http.StatusOK, `{"data":{"usage":1}}`)
	if _, _, ok := openrouter.Credit(ctx, c.ID, "sk-or-v1-old"); !ok {
		t.Fatal("credit not primed")
	}
	if _, err := ReplaceKey(ctx, db, c.ID, "sk-or-v1-new"); err != nil {
		t.Fatal(err)
	}
	assertReplaced(t, db, c, "sk-or-v1-new")
	if _, _, ok := openrouter.Cached(c.ID, "sk-or-v1-old"); ok {
		t.Fatal("the old credit reading survived")
	}
}

// AC3: other providers, blank and duplicate keys, a rejected key and an
// unknown credential are refused before anything changes; the first three
// send nothing anywhere.
func TestReplaceKeyRefusals(t *testing.T) {
	ctx := context.Background()
	db := keyTestDB(t)
	f := newBLFake(t)
	c := staleCredential(t, db, provider.Boundless, "bl-old")
	glm, err := creds.InsertKey(ctx, db, provider.GLM, "zai", "", "glm-key", "", 1)
	if err != nil {
		t.Fatal(err)
	}
	custom, err := creds.InsertCustomKey(ctx, db, "host", "custom-key", "https://host.example", []creds.Model{{ID: "m"}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ReplaceKey(ctx, db, glm.ID, "bl-new"); !errors.Is(err, ErrKeyNotReplaceable) ||
		err.Error() != "replace key is only for OpenRouter and Boundless credentials" {
		t.Fatalf("GLM: %v", err)
	}
	if _, err := ReplaceKey(ctx, db, c.ID, "  "); err == nil || err.Error() != "API key is empty" {
		t.Fatalf("blank: %v", err)
	}
	if _, err := ReplaceKey(ctx, db, c.ID, "glm-key"); err == nil || err.Error() != "that API key is already in the pool" {
		t.Fatalf("duplicate: %v", err)
	}
	want := "that API key is already stored as custom host host (" + custom.ID + "); delete it first to add the key as Boundless"
	if _, err := ReplaceKey(ctx, db, c.ID, "custom-key"); err == nil || err.Error() != want {
		t.Fatalf("custom duplicate: %v", err)
	}
	if _, err := ReplaceKey(ctx, db, "cred_missing", "bl-new"); !errors.Is(err, creds.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	if n := len(f.seen()); n != 0 {
		t.Fatalf("%d requests reached Boundless for refused replacements", n)
	}
	f.set(http.StatusUnauthorized, `{"error":{"message":"expired"}}`)
	if _, err := ReplaceKey(ctx, db, c.ID, "bl-also-expired"); !errors.Is(err, boundless.ErrKeyRejected) {
		t.Fatalf("rejected: %v", err)
	}
	got, _ := creds.Get(ctx, db, c.ID)
	if got.AccessToken != "bl-old" || got.Status != creds.StatusRevoked || !strings.HasPrefix(got.ID, "cred_") {
		t.Fatalf("a refused replacement changed the row: %+v", got)
	}
}
