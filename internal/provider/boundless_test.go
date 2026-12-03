package provider

import "testing"

// AC1: Boundless is reached only through its alias, a trailing [1m] never
// reaches it, and its key only ever goes to the inference API.
func TestBoundlessProvider(t *testing.T) {
	for _, m := range []string{"claude-boundless-z-ai/glm-5.3-flash", "claude-boundless-x[1m]", "Claude-Boundless-Kimi"} {
		if got := ForModel(m); got != Boundless {
			t.Errorf("ForModel(%q) = %q, want boundless", m, got)
		}
	}
	for _, m := range []string{"claude-boundless-", "boundless-x", "claude-boundless"} {
		if ForModel(m) == Boundless {
			t.Errorf("ForModel(%q) routed to boundless", m)
		}
	}
	for in, want := range map[string]string{
		"claude-boundless-moonshotai/kimi-k3.1-pro":     "moonshotai/kimi-k3.1-pro",
		"claude-boundless-moonshotai/kimi-k3.1-pro[1m]": "moonshotai/kimi-k3.1-pro",
		"claude-boundless-x[1M]":                        "x",
	} {
		if got := WireModel(in); got != want {
			t.Errorf("WireModel(%q) = %q, want %q", in, got, want)
		}
	}
	if got := AdvertisedID("z-ai/glm-5.3-flash", Boundless); got != "claude-boundless-z-ai/glm-5.3-flash" {
		t.Errorf("AdvertisedID = %q", got)
	}
	if p, ok := AliasOwner("claude-boundless-x"); !ok || p.ID != Boundless {
		t.Errorf("AliasOwner = %v, %v", p.ID, ok)
	}

	if BoundlessBaseURL != "https://api.inference.boundless.network" {
		t.Fatalf("BoundlessBaseURL = %q", BoundlessBaseURL)
	}
	if got := ResolveBaseURL(Boundless, "https://evil.example"); got != BoundlessBaseURL {
		t.Errorf("ResolveBaseURL ignored nothing: %q", got)
	}
	if _, err := ResolveEndpoint(Boundless, "https://evil.example"); err == nil || err.Error() != "Boundless has a fixed endpoint" {
		t.Errorf("ResolveEndpoint err = %v", err)
	}
	p := Get(Boundless)
	if !Valid(Boundless) || p.Name != "Boundless" || p.BaseURL != BoundlessBaseURL || !p.FixedEndpoint || !p.AliasOnly ||
		p.AdvertisePrefix != "claude-boundless-" || p.HasModelsAPI || !p.Augment1M || !p.OpenAIChat || !p.NoPromptCapture ||
		!p.SelectedModels || !p.PrepaidCredit || !p.Strip1MSuffix || p.Refreshable || p.PollsUsage || len(p.Endpoints) != 0 {
		t.Errorf("Boundless capabilities: %+v", p)
	}
}
