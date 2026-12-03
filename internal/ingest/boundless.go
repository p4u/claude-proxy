package ingest

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/p4u/claude-proxy/internal/boundless"
	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/provider"
	"github.com/p4u/claude-proxy/internal/store"
)

var errNoBoundlessModels = errors.New("select at least one Boundless model")

// ImportBoundlessKey verifies a Boundless key with GET /v1/credits, which
// spends nothing, resolves the selected models against the key's
// zero-retention catalogue and stores both. warning is set for a key stored
// with no allowance or credit left.
func ImportBoundlessKey(ctx context.Context, db *store.DB, label, apiKey string, modelIDs []string, weight int) (*creds.Credential, string, error) {
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		return nil, "", errors.New("API key is empty")
	}
	if !hasNonBlank(modelIDs) {
		return nil, "", errNoBoundlessModels
	}
	if err := checkDuplicateKey(ctx, db, apiKey, provider.Boundless); err != nil {
		return nil, "", err
	}
	credits, err := boundless.CheckKey(ctx, apiKey)
	if err != nil {
		return nil, "", err
	}
	models, err := ResolveBoundlessModels(ctx, apiKey, modelIDs, nil)
	if err != nil {
		return nil, "", err
	}
	if label == "" {
		label = string(provider.Boundless)
	}
	c, err := creds.InsertKeyWithModels(ctx, db, provider.Boundless, label, apiKey, models, weight)
	if err != nil {
		return nil, "", err
	}
	return c, boundlessWarning(credits), nil
}

// boundlessWarning reports a key that can spend nothing: no plan allowance
// left and no credit, or a key budget used up.
func boundlessWarning(c boundless.Credits) string {
	noAllowance := c.Plan == nil || c.Plan.Left <= 0
	if (noAllowance && c.Balance <= 0) || (c.KeyLimit != nil && c.KeySpent >= *c.KeyLimit) {
		return "the Boundless key has no allowance or credit left; its requests fail until the plan renews or it is topped up"
	}
	return ""
}

// ResolveBoundlessModels maps selected IDs onto the key's zero-retention
// catalogue, case-insensitively, in selection order and in the catalogue's
// casing. A bare alias the catalogue dropped (glm-5.3-flash) resolves to the
// one kept ID ending in "/" + the alias. An ID in stored (the credential's
// current models) that the catalogue no longer offers keeps its stored
// metadata; any other unknown ID is refused.
func ResolveBoundlessModels(ctx context.Context, apiKey string, ids []string, stored []creds.Model) ([]creds.Model, error) {
	catalogue, err := boundless.Catalogue(ctx, apiKey)
	if err != nil {
		return nil, err
	}
	offered := make(map[string]boundless.Model, len(catalogue))
	twins := make(map[string][]boundless.Model, len(catalogue))
	for _, m := range catalogue {
		offered[strings.ToLower(m.ID)] = m
		if i := strings.LastIndexByte(m.ID, '/'); i >= 0 {
			tail := strings.ToLower(m.ID[i+1:])
			twins[tail] = append(twins[tail], m)
		}
	}
	kept := make(map[string]creds.Model, len(stored))
	for _, m := range stored {
		kept[strings.ToLower(m.ID)] = m
	}
	var out []creds.Model
	seen := map[string]bool{}
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		low := strings.ToLower(id)
		if id == "" {
			continue
		}
		m, ok := offered[low]
		if !ok && !strings.Contains(id, "/") && len(twins[low]) == 1 {
			m, ok = twins[low][0], true
		}
		switch {
		case ok:
			if !seen[strings.ToLower(m.ID)] {
				seen[strings.ToLower(m.ID)] = true
				out = append(out, creds.Model{ID: m.ID, DisplayName: m.Name, ContextWindow: m.ContextLength, MaxOutput: m.MaxOutput})
			}
		case kept[low].ID != "":
			if !seen[low] {
				seen[low] = true
				out = append(out, kept[low])
			}
		default:
			return nil, fmt.Errorf("not a Boundless zero-retention model with tool calling: %s", id)
		}
	}
	if len(out) == 0 {
		return nil, errNoBoundlessModels
	}
	return out, nil
}
