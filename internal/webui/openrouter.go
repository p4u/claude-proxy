package webui

import (
	"context"
	"net/http"
	"time"

	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/openrouter"
	"github.com/p4u/claude-proxy/internal/provider"
)

// handleOpenRouterModels serves OpenRouter's tool-capable catalogue for the
// model picker (GET /api/openrouter/models). The browser never calls
// openrouter.ai itself, and the CLI and TUI read the same filtered list.
func (s *Server) handleOpenRouterModels(w http.ResponseWriter, r *http.Request) {
	list, err := openrouter.Catalogue(r.Context())
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, list)
}

// creditView is an OpenRouter key's credit on the Subscriptions page, in USD.
// LimitUSD and RemainingUSD are absent for a key without a spending limit.
type creditView struct {
	UsageUSD        float64  `json:"usage_usd"`
	LimitUSD        *float64 `json:"limit_usd,omitempty"`
	RemainingUSD    *float64 `json:"remaining_usd,omitempty"`
	LimitReset      string   `json:"limit_reset"`
	UsageDailyUSD   float64  `json:"usage_daily_usd"`
	UsageWeeklyUSD  float64  `json:"usage_weekly_usd"`
	UsageMonthlyUSD float64  `json:"usage_monthly_usd"`
	IsFreeTier      bool     `json:"is_free_tier"`
	ExpiresAt       string   `json:"expires_at,omitempty"`
	CheckedAt       string   `json:"checked_at"`
}

func newCreditView(k openrouter.KeyInfo, checked time.Time) *creditView {
	v := &creditView{
		UsageUSD: k.Usage, LimitUSD: k.Limit, RemainingUSD: k.LimitRemaining, LimitReset: k.LimitReset,
		UsageDailyUSD: k.UsageDaily, UsageWeeklyUSD: k.UsageWeekly, UsageMonthlyUSD: k.UsageMonthly,
		IsFreeTier: k.IsFreeTier, CheckedAt: checked.UTC().Format(time.RFC3339),
	}
	if !k.ExpiresAt.IsZero() {
		v.ExpiresAt = k.ExpiresAt.UTC().Format(time.RFC3339)
	}
	return v
}

const (
	// creditBudget bounds how long /api/usage/current waits for OpenRouter.
	creditBudget = 2 * time.Second
	// creditFetchTimeout bounds a fetch that outlives the page request.
	creditFetchTimeout = 10 * time.Second
)

// openRouterCredits reads every OpenRouter key's credit concurrently. Fetches
// run on a context detached from the request, so one still running after
// creditBudget finishes in the background and fills the cache for the next
// poll; meanwhile its card shows the last good reading, or none.
func openRouterCredits(ctx context.Context, list []*creds.Credential) map[string]*creditView {
	var keys []*creds.Credential
	for _, c := range list {
		if provider.Get(c.Provider).ID == provider.OpenRouter && (c.Status == creds.StatusActive || c.Status == creds.StatusLimited) {
			keys = append(keys, c)
		}
	}
	out := make(map[string]*creditView, len(keys))
	if len(keys) == 0 {
		return out
	}
	type reading struct {
		id   string
		view *creditView
	}
	results := make(chan reading, len(keys)) // buffered: late fetches never block
	for _, c := range keys {
		go func() {
			fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), creditFetchTimeout)
			defer cancel()
			r := reading{id: c.ID}
			if info, at, ok := openrouter.Credit(fctx, c.ID, c.AccessToken); ok {
				r.view = newCreditView(info, at)
			}
			results <- r
		}()
	}
	done := make(map[string]bool, len(keys))
	timer := time.NewTimer(creditBudget)
	defer timer.Stop()
	for len(done) < len(keys) {
		select {
		case r := <-results:
			done[r.id] = true
			if r.view != nil {
				out[r.id] = r.view
			}
		case <-timer.C:
			for _, c := range keys {
				if done[c.ID] {
					continue
				}
				if info, at, ok := openrouter.Cached(c.ID, c.AccessToken); ok {
					out[c.ID] = newCreditView(info, at)
				}
			}
			return out
		case <-ctx.Done():
			return out
		}
	}
	return out
}
