package proxy

import (
	"testing"

	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/provider"
)

// The selection is per provider: a model declared on another provider's
// credential never opens a route, and only active or limited keys count.
func TestSelectedModelScopedToProvider(t *testing.T) {
	list := []*creds.Credential{
		{ID: "g", Provider: provider.GLM, Status: creds.StatusActive, Models: []creds.Model{{ID: "glm/x"}}},
		{ID: "o", Provider: provider.OpenRouter, Status: creds.StatusLimited, Models: []creds.Model{{ID: " Vendor/Y "}}},
		{ID: "d", Provider: provider.OpenRouter, Status: creds.StatusDisabled, Models: []creds.Model{{ID: "off/z"}}},
	}
	for _, tc := range []struct {
		p    provider.ID
		wire string
		want bool
	}{
		{provider.OpenRouter, "vendor/y", true},
		{provider.OpenRouter, "glm/x", false},
		{provider.OpenRouter, "off/z", false},
		{provider.GLM, "vendor/y", false},
	} {
		if got := selectedModel(list, tc.p, tc.wire); got != tc.want {
			t.Errorf("selectedModel(%s, %q) = %v, want %v", tc.p, tc.wire, got, tc.want)
		}
	}
}
