package proxy

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/provider"
)

// openRouterCreditCooldown is how long a key that answered 402 stays limited.
// The janitor then reactivates it, so about one new conversation per cooldown
// probes whether it was topped up.
const openRouterCreditCooldown = 10 * time.Minute

// openRouterSelected reports whether wire is, case-insensitively, one of the
// models selected on an active or limited OpenRouter key. Only those are
// served: per-user limits count output tokens alone, so an open route would
// let any user spend the key on any model OpenRouter sells.
func openRouterSelected(list []*creds.Credential, wire string) bool {
	wire = strings.TrimSpace(wire)
	for _, c := range list {
		if credProvider(c) != provider.OpenRouter || (c.Status != creds.StatusActive && c.Status != creds.StatusLimited) {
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

// refuseUnselected answers a request for an unselected OpenRouter model
// locally: nothing is bound or sent upstream, and the attempt is logged like
// a user-quota block, with no credential and no tokens.
func (h *Handler) refuseUnselected(w http.ResponseWriter, r *http.Request, start time.Time, requested string, txBytes int64) {
	// The model is a free client string on a path that costs nothing, so it
	// is bounded before it is logged, stored or echoed.
	if len(requested) > 256 {
		requested = strings.ToValidUTF8(requested[:256], "")
	}
	msg := "proxy: model " + requested + " is not selected on any OpenRouter key"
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
	h.log.Warn("openrouter model not selected; refused", "model", requested, "path", r.URL.Path)
	h.logRequest(r.Context(), r.URL.Path, "", "", http.StatusNotFound, txBytes, 0, time.Since(start), tokenUsage{Model: requested})
}
