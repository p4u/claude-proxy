package pool

import (
	"context"
	"testing"
	"time"

	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/provider"
	"github.com/p4u/claude-proxy/internal/store"
)

func openRouterKeys(t *testing.T, db *store.DB, keys ...string) []*creds.Credential {
	t.Helper()
	var out []*creds.Credential
	for _, k := range keys {
		c, err := creds.InsertKeyWithModels(context.Background(), db, provider.OpenRouter, k, k, []creds.Model{{ID: "x"}}, 1)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, c)
	}
	return out
}

func acquireOpenRouter(t *testing.T, p *Pool, conv string) *Lease {
	t.Helper()
	l, err := p.AcquireScoped(context.Background(), conv, provider.OpenRouter, "", nil, RequestOptions{})
	if err != nil {
		t.Fatal(err)
	}
	l.Release(false)
	return l
}

// AC5: a pin on a limited OpenRouter key moves to an active OpenRouter key on
// its next request; with no active key, or once the cooldown has passed, it
// stays.
func TestLimitedOpenRouterPinMoves(t *testing.T) {
	db, anthropic := setup(t)
	ors := openRouterKeys(t, db, "sk-or-v1-a", "sk-or-v1-b")
	a, b := ors[0], ors[1]
	p := New(db)
	now := time.Now()
	bindRow(t, db, KeyScoped("moves", provider.OpenRouter, ""), a.ID, now)
	bindRow(t, db, KeyScoped("expired", provider.OpenRouter, ""), b.ID, now)
	bindRow(t, db, "main", anthropic[0].ID, now)
	ctx := context.Background()
	if err := creds.MarkLimited(ctx, db, a.ID, now.Add(10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := creds.MarkLimited(ctx, db, anthropic[0].ID, now.Add(10*time.Minute)); err != nil {
		t.Fatal(err)
	}

	if l := acquireOpenRouter(t, p, "moves"); l.Credential.ID != b.ID || !l.IsNew || boundTo(t, db, "openrouter:moves") != b.ID {
		t.Fatalf("limited pin: %+v", l)
	}
	// Anthropic main bindings keep their limited pin, as before.
	if l := acquireAs(t, p, "main", RequestOptions{}); l.Credential.ID != anthropic[0].ID || l.IsNew {
		t.Fatalf("anthropic main binding moved: %+v", l)
	}

	// A cooldown that has passed is not a reason to move.
	if err := creds.MarkLimited(ctx, db, b.ID, now.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if l := acquireOpenRouter(t, p, "expired"); l.Credential.ID != b.ID || l.IsNew {
		t.Fatalf("expired cooldown moved the pin: %+v", l)
	}

	// With every OpenRouter key limited the pin stays for the upstream's answer.
	if err := creds.MarkLimited(ctx, db, b.ID, now.Add(10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	bindRow(t, db, KeyScoped("stuck", provider.OpenRouter, ""), a.ID, now)
	for range 10 {
		if l := acquireOpenRouter(t, p, "stuck"); l.Credential.ID != a.ID || l.IsNew {
			t.Fatalf("no active key: moved to %+v", l)
		}
	}
}
