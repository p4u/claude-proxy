package ingest

import (
	"context"
	"errors"
	"strings"

	"github.com/p4u/claude-proxy/internal/boundless"
	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/openrouter"
	"github.com/p4u/claude-proxy/internal/provider"
	"github.com/p4u/claude-proxy/internal/store"
)

// ErrKeyNotReplaceable refuses Replace key for a credential whose provider
// does not store a model selection with its key.
var ErrKeyNotReplaceable = errors.New("replace key is only for OpenRouter and Boundless credentials")

// ReplaceKey gives an OpenRouter or Boundless credential a new API key, for
// a key that expired or was rotated. The key is checked for free first; the
// credential keeps its models, label, weight, counters and conversation pins,
// and returns to active. A failed check changes nothing.
func ReplaceKey(ctx context.Context, db *store.DB, id, apiKey string) (*creds.Credential, error) {
	c, err := creds.Get(ctx, db, id)
	if err != nil {
		return nil, err
	}
	p := provider.Get(c.Provider)
	if !p.SelectedModels {
		return nil, ErrKeyNotReplaceable
	}
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		return nil, errors.New("API key is empty")
	}
	// The same key again is not a duplicate of itself; creds.ReplaceKey
	// still refuses one stored on another credential.
	if apiKey != c.AccessToken {
		if err := checkDuplicateKey(ctx, db, apiKey, p.ID); err != nil {
			return nil, err
		}
	}
	switch p.ID {
	case provider.OpenRouter:
		if err := checkOpenRouterKey(ctx, apiKey); err != nil {
			return nil, err
		}
	case provider.Boundless:
		if _, err := boundless.CheckKey(ctx, apiKey); err != nil {
			return nil, err
		}
	default:
		return nil, ErrKeyNotReplaceable
	}
	if err := creds.ReplaceKey(ctx, db, id, apiKey); err != nil {
		if errors.Is(err, creds.ErrDuplicateKey) {
			return nil, errors.New("that API key is already in the pool")
		}
		return nil, err
	}
	openrouter.Forget(id)
	boundless.Forget(id)
	return creds.Get(ctx, db, id)
}
