package ingest

import (
	"context"
	"fmt"

	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/provider"
	"github.com/p4u/claude-proxy/internal/store"
)

// ImportSelectedKey adds a key of a SelectedModels provider with its model
// selection, through that provider's own importer. warning is set for a key
// stored with nothing left to spend.
func ImportSelectedKey(ctx context.Context, db *store.DB, p provider.ID, label, apiKey string, modelIDs []string, weight int) (*creds.Credential, string, error) {
	switch p {
	case provider.OpenRouter:
		return ImportOpenRouterKey(ctx, db, label, apiKey, modelIDs, weight)
	case provider.Boundless:
		return ImportBoundlessKey(ctx, db, label, apiKey, modelIDs, weight)
	}
	return nil, "", fmt.Errorf("%s keys are not added with a model selection", provider.Get(p).Name)
}

// ResolveSelectedModels maps the IDs an operator ticked for credential c onto
// its provider's catalogue; c's stored models supply the metadata of IDs the
// catalogue no longer offers.
func ResolveSelectedModels(ctx context.Context, c *creds.Credential, ids []string) ([]creds.Model, error) {
	switch c.Provider {
	case provider.OpenRouter:
		return ResolveOpenRouterModels(ctx, ids, c.Models)
	case provider.Boundless:
		return ResolveBoundlessModels(ctx, c.AccessToken, ids, c.Models)
	}
	return nil, fmt.Errorf("%s has no model selection", provider.Get(c.Provider).Name)
}
