package proxy

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/p4u/claude-proxy/internal/boundless"
	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/openrouter"
	"github.com/p4u/claude-proxy/internal/provider"
)

// prepaidCreditCooldown is how long a prepaid key that answered 402 stays
// limited. The janitor then reactivates it, so about one new conversation per
// cooldown probes whether it was topped up.
const prepaidCreditCooldown = 10 * time.Minute

// selectedModel reports whether wire is, case-insensitively, one of the models
// selected on an active or limited key of provider p (a SelectedModels
// provider). Only those are served: per-user limits count output tokens
// alone, so an open route would let any user spend the key on any model.
func selectedModel(list []*creds.Credential, p provider.ID, wire string) bool {
	wire = strings.TrimSpace(wire)
	for _, c := range list {
		if credProvider(c) != p || (c.Status != creds.StatusActive && c.Status != creds.StatusLimited) {
			continue
		}
		for _, m := range c.Models {
			if strings.EqualFold(strings.TrimSpace(m.ID), wire) {
				return true
			}
		}
	}
	return false
}

// forgetCredit drops a prepaid key's cached credit reading, so the card shows
// the balance after a 402 instead of the one before it.
func forgetCredit(p provider.ID, credID string) {
	switch p {
	case provider.OpenRouter:
		openrouter.Forget(credID)
	case provider.Boundless:
		boundless.Forget(credID)
	}
}

// refuseUnselected answers a request for a model no key of provider p
// selected, locally: nothing is bound or sent upstream, and the attempt is
// logged like a user-quota block, with no credential and no tokens.
func (h *Handler) refuseUnselected(w http.ResponseWriter, r *http.Request, start time.Time, p provider.ID, requested string, txBytes int64) {
	// The model is a free client string on a path that costs nothing, so it
	// is bounded before it is logged, stored or echoed.
	if len(requested) > 256 {
		requested = strings.ToValidUTF8(requested[:256], "")
	}
	msg := "proxy: model " + requested + " is not selected on any " + provider.Get(p).Name + " key"
	w.Header().Set("X-Router-Reason", "model-not-selected")
	if IsOpenAIPath(r.URL.Path) {
		openAIError(w, http.StatusNotFound, "invalid_request_error", "model_not_found", msg)
	} else {
		body, _ := json.Marshal(map[string]any{
			"type":  "error",
			"error": map[string]any{"type": "not_found_error", "message": msg},
		})
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write(body)
	}
	h.log.Warn("model not selected; refused", "provider", string(p), "model", requested, "path", r.URL.Path)
	h.logRequest(r.Context(), r.URL.Path, "", "", http.StatusNotFound, txBytes, 0, time.Since(start), tokenUsage{Model: requested})
}
