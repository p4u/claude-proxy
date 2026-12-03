package ingest

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/openrouter"
	"github.com/p4u/claude-proxy/internal/provider"
	"github.com/p4u/claude-proxy/internal/store"
)

var errNoOpenRouterModels = errors.New("select at least one OpenRouter model")

// ImportOpenRouterKey verifies an OpenRouter key with GET /v1/key, which
// spends nothing, resolves the selected models against OpenRouter's catalogue
// and stores both. warning is set for a key stored with no credit left.
func ImportOpenRouterKey(ctx context.Context, db *store.DB, label, apiKey string, modelIDs []string, weight int) (*creds.Credential, string, error) {
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		return nil, "", errors.New("API key is empty")
	}
	if !hasNonBlank(modelIDs) {
		return nil, "", errNoOpenRouterModels
	}
	if err := checkDuplicateKey(ctx, db, apiKey, provider.OpenRouter); err != nil {
		return nil, "", err
	}
	info, err := openrouter.CheckKey(ctx, apiKey)
	if err == nil {
		err = usableOpenRouterKey(info)
	}
	if err != nil {
		return nil, "", err
	}
	// Without the catalogue's windows a 1M model would be advertised as 200K,
	// so the add fails rather than storing bare IDs.
	models, err := ResolveOpenRouterModels(ctx, modelIDs, nil)
	if err != nil {
		return nil, "", err
	}
	if label == "" {
		label = string(provider.OpenRouter)
	}
	c, err := creds.InsertKeyWithModels(ctx, db, provider.OpenRouter, label, apiKey, models, weight)
	if err != nil {
		return nil, "", err
	}
	var warning string
	if info.LimitRemaining != nil && *info.LimitRemaining <= 0 {
		warning = "the OpenRouter key has no credit left; its requests fail until it is topped up"
	}
	return c, warning, nil
}

// usableOpenRouterKey refuses keys that can never run inference.
func usableOpenRouterKey(info openrouter.KeyInfo) error {
	switch {
	case info.Provisioning:
		return errors.New("OpenRouter provisioning keys cannot run inference")
	case !info.ExpiresAt.IsZero() && !info.ExpiresAt.After(time.Now()):
		return errors.New("the OpenRouter key has expired")
	}
	return nil
}

// checkOpenRouterKey verifies a key at /key, for free, as at add time.
func checkOpenRouterKey(ctx context.Context, apiKey string) error {
	info, err := openrouter.CheckKey(ctx, apiKey)
	if err != nil {
		return err
	}
	return usableOpenRouterKey(info)
}

// ResolveOpenRouterModels maps selected IDs onto OpenRouter's tool-capable
// catalogue, case-insensitively, in selection order and in the catalogue's
// casing. An ID in stored (the credential's current models) that has left the
// catalogue keeps its stored metadata; any other unknown ID is refused.
func ResolveOpenRouterModels(ctx context.Context, ids []string, stored []creds.Model) ([]creds.Model, error) {
	catalogue, err := openrouter.Catalogue(ctx)
	if err != nil {
		return nil, err
	}
	offered := make(map[string]openrouter.Model, len(catalogue))
	for _, m := range catalogue {
		offered[strings.ToLower(m.ID)] = m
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
		if id == "" || seen[low] {
			continue
		}
		seen[low] = true
		if m, ok := offered[low]; ok {
			out = append(out, creds.Model{ID: m.ID, DisplayName: m.Name, ContextWindow: m.ContextLength, MaxOutput: m.MaxOutput})
			continue
		}
		if m, ok := kept[low]; ok {
			out = append(out, m)
			continue
		}
		return nil, fmt.Errorf("not an OpenRouter model with tool calling: %s", id)
	}
	if len(out) == 0 {
		return nil, errNoOpenRouterModels
	}
	return out, nil
}

// CheckCustomModelAliases refuses custom-host model IDs whose advertised name
// starts with an alias-only prefix (claude-or-, claude-boundless-,
// claude-pm-): ForModel would send that name to that provider, not the host.
func CheckCustomModelAliases(p provider.ID, models []creds.Model) error {
	for _, m := range models {
		id := strings.TrimSpace(m.ID)
		if owner, ok := provider.AliasOwner(provider.AdvertisedID(id, p)); ok {
			return fmt.Errorf("model id %s collides with the %s alias", id, owner.Name)
		}
	}
	return nil
}

// checkDuplicateKey is provider-blind, but names a custom-host copy of the key
// so an operator moving it to provider p knows what to delete.
func checkDuplicateKey(ctx context.Context, db *store.DB, apiKey string, p provider.ID) error {
	list, err := creds.List(ctx, db)
	if err != nil {
		return fmt.Errorf("duplicate check: %w", err)
	}
	for _, c := range list {
		if c.AccessToken != apiKey {
			continue
		}
		if c.Provider == provider.Custom || c.Provider == provider.CustomOpenAI {
			return fmt.Errorf("that API key is already stored as custom host %s (%s); delete it first to add the key as %s",
				c.Label, c.ID, provider.Get(p).Name)
		}
		return errors.New("that API key is already in the pool")
	}
	return nil
}

func hasNonBlank(ids []string) bool {
	for _, id := range ids {
		if strings.TrimSpace(id) != "" {
			return true
		}
	}
	return false
}
