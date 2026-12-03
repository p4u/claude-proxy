package ingest

import (
	"context"
	"reflect"
	"testing"

	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/provider"
)

// The selection flows dispatch on the provider, and refuse the providers
// whose keys carry no model selection.
func TestSelectedKeyDispatch(t *testing.T) {
	ctx := context.Background()
	db := keyTestDB(t)
	newORFake(t)
	c, _, err := ImportSelectedKey(ctx, db, provider.OpenRouter, "or", "sk-or-v1-test", []string{"moonshotai/kimi-k2"}, 0)
	if err != nil || c.Provider != provider.OpenRouter || len(c.Models) != 1 {
		t.Fatalf("OpenRouter import: %+v, %v", c, err)
	}
	got, err := ResolveSelectedModels(ctx, c, []string{"anthropic/claude-opus-4.5"})
	want := []creds.Model{{ID: "anthropic/claude-opus-4.5", DisplayName: "Anthropic: Claude Opus 4.5", ContextWindow: 1000000, MaxOutput: 64000}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("OpenRouter resolve: %+v, %v", got, err)
	}
	if _, _, err := ImportSelectedKey(ctx, db, provider.GLM, "", "glm-key", []string{"glm-4.7"}, 0); err == nil ||
		err.Error() != "Z.AI GLM keys are not added with a model selection" {
		t.Fatalf("GLM import: %v", err)
	}
	glm := &creds.Credential{Provider: provider.GLM}
	if _, err := ResolveSelectedModels(ctx, glm, []string{"glm-4.7"}); err == nil || err.Error() != "Z.AI GLM has no model selection" {
		t.Fatalf("GLM resolve: %v", err)
	}
}

// The duplicate message names the provider the key is being added as.
func TestDuplicateKeyNamesProvider(t *testing.T) {
	ctx := context.Background()
	db := keyTestDB(t)
	custom, err := creds.InsertCustomKey(ctx, db, "host", "dup-key", "https://host.example", []creds.Model{{ID: "m"}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	err = checkDuplicateKey(ctx, db, "dup-key", provider.Privatemode)
	want := "that API key is already stored as custom host host (" + custom.ID + "); delete it first to add the key as Privatemode"
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v", err)
	}
	if err := checkDuplicateKey(ctx, db, "fresh-key", provider.Privatemode); err != nil {
		t.Fatalf("fresh key: %v", err)
	}
	if _, err := ImportKey(ctx, db, provider.OpenRouter, "", "", "k2", "", 0); err == nil ||
		err.Error() != "OpenRouter keys are added with their model selection — use the OpenRouter flow" {
		t.Fatalf("ImportKey: %v", err)
	}
}
