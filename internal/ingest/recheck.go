package ingest

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/p4u/claude-proxy/internal/boundless"
	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/provider"
	"github.com/p4u/claude-proxy/internal/store"
)

// RecheckInterval is how often revoked API keys are re-verified. A check is
// free for OpenRouter and Boundless and one small authenticated generation
// (max_tokens:1) elsewhere.
const RecheckInterval = 15 * time.Minute

// RecheckRevokedLoop re-verifies revoked API keys every interval until ctx ends.
func RecheckRevokedLoop(ctx context.Context, db *store.DB, logger *slog.Logger, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			RecheckRevoked(ctx, db, logger)
		}
	}
}

// RecheckRevoked verifies each revoked API-key credential at its stored
// endpoint and puts the ones that authenticate again back in the pool. A 401
// can be temporary (an account paused or out of credit), and a revoked key
// otherwise stays out until an operator acts. OAuth logins have the refresher
// and sidecar gateways never revoke, so both are skipped. Returns how many
// credentials were reactivated.
func RecheckRevoked(ctx context.Context, db *store.DB, logger *slog.Logger) int {
	list, err := creds.List(ctx, db)
	if err != nil {
		logger.Warn("revoked-key recheck: list credentials", "err", err)
		return 0
	}
	healed := 0
	for _, c := range list {
		pr := provider.Get(c.Provider)
		if c.Status != creds.StatusRevoked || pr.Refreshable || pr.DelegatedAuth {
			continue
		}
		vctx, cancel := context.WithTimeout(ctx, time.Minute)
		err := recheckKey(vctx, c)
		cancel()
		if err != nil {
			// The error is not logged: it can carry upstream response text.
			logger.Debug("revoked key still rejected", "credential", c.ID, "provider", pr.ID)
			continue
		}
		ok, err := creds.Reactivate(ctx, db, c.ID)
		if err != nil {
			logger.Warn("revoked-key recheck: reactivate", "credential", c.ID, "err", err)
			continue
		}
		if ok {
			healed++
			logger.Info("revoked key works again; reactivated", "credential", c.ID, "label", c.Label, "provider", pr.ID)
		}
	}
	return healed
}

// recheckKey verifies the key at its stored endpoint, as the add flow does.
func recheckKey(ctx context.Context, c *creds.Credential) error {
	switch c.Provider {
	case provider.Custom, provider.CustomOpenAI:
		// Only the authenticated generation of the add-time probe: its
		// discovery calls (one of them without the key) add nothing here.
		send := probeMessages
		if c.Provider == provider.CustomOpenAI {
			send = probeOpenAIChat
		}
		model := firstModel(c.Models)
		if model == "" {
			model = "default"
		}
		base := strings.TrimSuffix(provider.ResolveBaseURL(c.Provider, c.BaseURL), "/")
		_, err := send(ctx, base, c.AccessToken, model)
		return err
	case provider.OpenRouter:
		return checkOpenRouterKey(ctx, c.AccessToken)
	case provider.Boundless:
		_, err := boundless.CheckKey(ctx, c.AccessToken)
		return err
	default:
		return VerifyKey(ctx, c.Provider, c.AccessToken, c.BaseURL)
	}
}
