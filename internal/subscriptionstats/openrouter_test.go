package subscriptionstats

import (
	"testing"
	"time"
)

// AC12: OpenRouter keys form one cohort named after the provider.
func TestOpenRouterTrafficGroupedUnderOpenRouter(t *testing.T) {
	f := newFixture(t)
	for _, c := range []struct{ id, provider string }{{"or-a", "openrouter"}, {"or-b", "openrouter"}, {"glm", "glm"}} {
		f.credential(c.id, c.provider, "", "", 1)
		f.request(c.id, "moonshotai/kimi-k2", testNow.Add(-time.Hour), Tokens{Input: 10, Output: 5})
	}
	r := f.build(testNow.Add(-24*time.Hour), testNow.Add(time.Second), "seven_day")
	a, b := accountByID(t, r, "or-a"), accountByID(t, r, "or-b")
	if a.Provider != "openrouter" || a.Attribution != "credential" || a.GroupKey != b.GroupKey {
		t.Fatalf("accounts = %+v %+v", a, b)
	}
	for _, g := range r.Groups {
		if g.Key != a.GroupKey {
			continue
		}
		if g.ProviderName != "OpenRouter" || g.Label != "OpenRouter / Plan unknown" || g.Credentials != 2 || g.Requests != 2 {
			t.Fatalf("OpenRouter group = %+v", g)
		}
		return
	}
	t.Fatalf("no OpenRouter group in %+v", r.Groups)
}
