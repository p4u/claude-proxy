package provider

import "testing"

// AC1: OpenRouter is reached only through its alias. IDs keep their case and
// their ~ : / characters, and a trailing [1m] never reaches the upstream.
func TestOpenRouterRouting(t *testing.T) {
	for _, m := range []string{
		"claude-or-moonshotai/kimi-k2",
		"claude-or-x[1m]",
		"claude-or-~google/gemini-neon-latest",
		"claude-or-x:free",
	} {
		if got := ForModel(m); got != OpenRouter {
			t.Errorf("ForModel(%q) = %q, want openrouter", m, got)
		}
	}
	for in, want := range map[string]string{
		"claude-or-moonshotai/kimi-k2":         "moonshotai/kimi-k2",
		"claude-or-~google/Gemini-Neon-Latest": "~google/Gemini-Neon-Latest",
		"claude-or-x:free":                     "x:free",
		"claude-or-x[1m]":                      "x",
		"claude-or-x[1M]":                      "x",
		// Privatemode keeps its suffix: only OpenRouter rejects it.
		"claude-pm-glm-5.3[1m]": "glm-5.3[1m]",
	} {
		if got := WireModel(in); got != want {
			t.Errorf("WireModel(%q) = %q, want %q", in, got, want)
		}
	}
	for _, m := range []string{"claude-or-", "or-x", "claude-openai-x"} {
		if ForModel(m) == OpenRouter {
			t.Errorf("ForModel(%q) routed to openrouter", m)
		}
	}
	if !Valid(OpenRouter) {
		t.Fatal("openrouter is not a valid provider")
	}
	if got := AdvertisedID("moonshotai/kimi-k2", OpenRouter); got != "claude-or-moonshotai/kimi-k2" {
		t.Errorf("AdvertisedID = %q", got)
	}
}

// AC1: the key is only ever sent to openrouter.ai, whatever a row stores.
func TestOpenRouterFixedEndpoint(t *testing.T) {
	if got := ResolveBaseURL(OpenRouter, "https://evil.example"); got != "https://openrouter.ai/api" {
		t.Fatalf("ResolveBaseURL ignored nothing: %q", got)
	}
	if got := ResolveBaseURL(OpenRouter, ""); got != OpenRouterBaseURL {
		t.Fatalf("ResolveBaseURL default = %q", got)
	}
	for _, choice := range []string{"x", "https://evil.example", OpenRouterBaseURL} {
		if _, err := ResolveEndpoint(OpenRouter, choice); err == nil || err.Error() != "OpenRouter has a fixed endpoint" {
			t.Errorf("ResolveEndpoint(%q) err = %v", choice, err)
		}
	}
	if got, err := ResolveEndpoint(OpenRouter, ""); err != nil || got != OpenRouterBaseURL {
		t.Errorf("ResolveEndpoint(\"\") = %q, %v", got, err)
	}
	for _, p := range All() {
		if p.FixedEndpoint != (p.ID == OpenRouter || p.ID == Boundless) {
			t.Errorf("%s: FixedEndpoint = %v", p.ID, p.FixedEndpoint)
		}
	}
	p := Get(OpenRouter)
	if p.Name != "OpenRouter" || p.Refreshable || p.PollsUsage || p.HasModelsAPI || !p.AliasOnly ||
		p.AdvertisePrefix != "claude-or-" || !p.Augment1M || !p.OpenAIChat || len(p.Endpoints) != 0 {
		t.Errorf("OpenRouter capabilities: %+v", p)
	}
	// Other providers keep their stored overrides.
	if got := ResolveBaseURL(MiMo, "https://token-plan-ams.xiaomimimo.com/anthropic"); got != "https://token-plan-ams.xiaomimimo.com/anthropic" {
		t.Errorf("MiMo override lost: %q", got)
	}
}

// A custom host model advertised under an alias-only prefix would route to
// that provider instead of the host that declared it.
func TestAliasOwner(t *testing.T) {
	for id, want := range map[string]ID{"claude-or-foo": OpenRouter, "Claude-PM-foo": Privatemode} {
		if p, ok := AliasOwner(id); !ok || p.ID != want {
			t.Errorf("AliasOwner(%q) = %v, %v; want %s", id, p.ID, ok, want)
		}
	}
	for _, id := range []string{"claude-foo", "claude-glm-4.7", "claude-or-", "claude-openai-or-x"} {
		if p, ok := AliasOwner(id); ok {
			t.Errorf("AliasOwner(%q) = %s", id, p.ID)
		}
	}
}
