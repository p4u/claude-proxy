package webui

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/p4u/claude-proxy/internal/boundless"
	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/provider"
)

// handleBoundlessModels serves a key's zero-retention catalogue for the model
// picker (POST /api/boundless/models). Boundless's catalogue is per key, so
// the add flow sends the key in the body (never in a URL) and the edit flow
// names a Boundless credential, whose stored key never reaches the browser.
func (s *Server) handleBoundlessModels(w http.ResponseWriter, r *http.Request) {
	var body struct {
		APIKey       string `json:"api_key"`
		CredentialID string `json:"credential_id"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	key, id := strings.TrimSpace(body.APIKey), strings.TrimSpace(body.CredentialID)
	if (key == "") == (id == "") {
		writeErr(w, http.StatusBadRequest, "send exactly one of api_key and credential_id")
		return
	}
	if id != "" {
		c, err := creds.Get(r.Context(), s.db, id)
		switch {
		case errors.Is(err, creds.ErrNotFound):
			writeErr(w, http.StatusNotFound, err.Error())
			return
		case err != nil:
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		// Checked before any outbound call: no other provider's token may
		// be sent to Boundless.
		if provider.Get(c.Provider).ID != provider.Boundless {
			writeErr(w, http.StatusBadRequest, "not a Boundless credential")
			return
		}
		key = c.AccessToken
	}
	list, err := boundless.Catalogue(r.Context(), key)
	switch {
	case errors.Is(err, boundless.ErrKeyRejected):
		writeErr(w, http.StatusBadRequest, "Boundless rejected the API key")
	case err != nil:
		writeErr(w, http.StatusBadGateway, err.Error())
	default:
		writeJSON(w, list)
	}
}

// boundlessCreditView is a Boundless key's plan and credit on the
// Subscriptions page, in USD. KeyLimitUSD is absent for a key without a
// budget, Plan without a plan allowance, PeriodEnd when unknown.
type boundlessCreditView struct {
	BalanceUSD  float64            `json:"balance_usd"`
	KeyLimitUSD *float64           `json:"key_limit_usd,omitempty"`
	KeySpentUSD float64            `json:"key_spent_usd"`
	Plan        *boundlessPlanView `json:"plan,omitempty"`
	CheckedAt   string             `json:"checked_at"`
}

type boundlessPlanView struct {
	Name         string  `json:"name"`
	AllowanceUSD float64 `json:"allowance_usd"`
	UsedUSD      float64 `json:"used_usd"`
	LeftUSD      float64 `json:"left_usd"`
	Percent      float64 `json:"percent"`
	PeriodEnd    string  `json:"period_end,omitempty"`
	Status       string  `json:"status"`
}

func newBoundlessCreditView(c boundless.Credits, checked time.Time) *boundlessCreditView {
	v := &boundlessCreditView{
		BalanceUSD: c.Balance, KeyLimitUSD: c.KeyLimit, KeySpentUSD: c.KeySpent,
		CheckedAt: checked.UTC().Format(time.RFC3339),
	}
	if p := c.Plan; p != nil {
		v.Plan = &boundlessPlanView{
			Name: p.Name, AllowanceUSD: p.Allowance, UsedUSD: p.Used, LeftUSD: p.Left,
			Percent: p.Percent, Status: p.Status,
		}
		if !p.PeriodEnd.IsZero() {
			v.Plan.PeriodEnd = p.PeriodEnd.UTC().Format(time.RFC3339)
		}
	}
	return v
}
