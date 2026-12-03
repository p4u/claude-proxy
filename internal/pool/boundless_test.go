package pool

import (
	"context"
	"testing"
	"time"

	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/provider"
)

// AC5: a pin on a limited Boundless key moves to an active Boundless key,
// never to another provider's credential; with no active key it stays.
func TestLimitedBoundlessPinMoves(t *testing.T) {
	db, _ := setup(t)
	ctx := context.Background()
	var keys []*creds.Credential
	for _, k := range []string{"bl-a", "bl-b"} {
		c, err := creds.InsertKeyWithModels(ctx, db, provider.Boundless, k, k, []creds.Model{{ID: "x"}}, 1)
		if err != nil {
			t.Fatal(err)
		}
		keys = append(keys, c)
	}
	openRouterKeys(t, db, "sk-or-v1-a")
	a, b := keys[0], keys[1]
	p := New(db)
	now := time.Now()
	bindRow(t, db, KeyScoped("moves", provider.Boundless, ""), a.ID, now)
	if err := creds.MarkLimited(ctx, db, a.ID, now.Add(10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	acquire := func(conv string) *Lease {
		l, err := p.AcquireScoped(ctx, conv, provider.Boundless, "", nil, RequestOptions{})
		if err != nil {
			t.Fatal(err)
		}
		l.Release(false)
		return l
	}
	if l := acquire("moves"); l.Credential.ID != b.ID || !l.IsNew || boundTo(t, db, "boundless:moves") != b.ID {
		t.Fatalf("limited pin: %+v", l)
	}
	if err := creds.MarkLimited(ctx, db, b.ID, now.Add(10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		if l := acquire("moves"); l.Credential.ID != b.ID || l.IsNew {
			t.Fatalf("no active Boundless key: moved to %+v", l.Credential)
		}
	}
}
