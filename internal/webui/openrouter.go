package webui

import (
	"context"
	"net/http"
	"time"

	"github.com/p4u/claude-proxy/internal/boundless"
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
	// creditBudget bounds how long /api/usage/current waits for OpenRouter
	// and Boundless together.
	creditBudget = 2 * time.Second
	// creditFetchTimeout bounds a fetch that outlives the page request.
	creditFetchTimeout = 10 * time.Second
)

// creditReading is one prepaid key's reading: or for OpenRouter, bl for
// Boundless, both nil when none exists yet.
type creditReading struct {
	id string
	or *creditView
	bl *boundlessCreditView
}

// readCredit reads one prepaid key's credit; cached serves only the last good
// reading, without fetching or waiting.
func readCredit(ctx context.Context, c *creds.Credential, cached bool) creditReading {
	r := creditReading{id: c.ID}
	switch provider.Get(c.Provider).ID {
	case provider.OpenRouter:
		info, at, ok := openrouter.Cached(c.ID, c.AccessToken)
		if !cached {
			info, at, ok = openrouter.Credit(ctx, c.ID, c.AccessToken)
		}
		if ok {
			r.or = newCreditView(info, at)
		}
	case provider.Boundless:
		info, at, ok := boundless.Cached(c.ID, c.AccessToken)
		if !cached {
			info, at, ok = boundless.Credit(ctx, c.ID, c.AccessToken)
		}
		if ok {
			r.bl = newBoundlessCreditView(info, at)
		}
	}
	return r
}

// prepaidCredits reads the credit of every active or limited OpenRouter and
// Boundless key concurrently, under one creditBudget. Fetches run on a context
// detached from the request, so one still running after the budget finishes
// in the background and fills the cache for the next poll; meanwhile its card
// shows the last good reading, or none.
func prepaidCredits(ctx context.Context, list []*creds.Credential) (map[string]*creditView, map[string]*boundlessCreditView) {
	var keys []*creds.Credential
	for _, c := range list {
		if provider.Get(c.Provider).PrepaidCredit && (c.Status == creds.StatusActive || c.Status == creds.StatusLimited) {
			keys = append(keys, c)
		}
	}
	orOut := make(map[string]*creditView)
	blOut := make(map[string]*boundlessCreditView)
	keep := func(r creditReading) {
		if r.or != nil {
			orOut[r.id] = r.or
		}
		if r.bl != nil {
			blOut[r.id] = r.bl
		}
	}
	if len(keys) == 0 {
		return orOut, blOut
	}
	results := make(chan creditReading, len(keys)) // buffered: late fetches never block
	for _, c := range keys {
		go func() {
			fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), creditFetchTimeout)
			defer cancel()
			results <- readCredit(fctx, c, false)
		}()
	}
	done := make(map[string]bool, len(keys))
	timer := time.NewTimer(creditBudget)
	defer timer.Stop()
	for len(done) < len(keys) {
		select {
		case r := <-results:
			done[r.id] = true
			keep(r)
		case <-timer.C:
			for _, c := range keys {
				if !done[c.ID] {
					keep(readCredit(ctx, c, true))
				}
			}
			return orOut, blOut
		case <-ctx.Done():
			return orOut, blOut
		}
	}
	return orOut, blOut
}
