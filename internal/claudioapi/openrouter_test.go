package claudioapi_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func getJSON(t *testing.T, h http.Handler, path string, v any) {
	t.Helper()
	rw := httptest.NewRecorder()
	h.ServeHTTP(rw, httptest.NewRequest(http.MethodGet, path, nil))
	if rw.Code != http.StatusOK {
		t.Fatalf("%s = %d %s", path, rw.Code, rw.Body.String())
	}
	if err := json.NewDecoder(rw.Body).Decode(v); err != nil {
		t.Fatal(err)
	}
}

// AC9: an OpenRouter (or any aliased) [1m] row never becomes a family default,
// even when it is the only one or comes first; it is labelled openrouter.
func TestOpenRouterNeverAFamilyDefault(t *testing.T) {
	onlyOR := []map[string]any{
		{"id": "claude-or-anthropic/claude-opus-4.5[1m]", "display_name": "Opus 4.5 (1M context) (OpenRouter)", "max_input_tokens": float64(1_000_000)},
		{"id": "claude-or-anthropic/claude-opus-4.5", "display_name": "Opus 4.5 (OpenRouter)", "max_input_tokens": float64(1_000_000)},
	}
	mux, _ := setupHandler(t, &fakeCatalogue{ok: true, entries: onlyOR, refreshedAt: time.Now()})
	var cfg struct {
		Env map[string]string `json:"env"`
	}
	getJSON(t, mux, "/v1/claudio/config", &cfg)
	if v, ok := cfg.Env["ANTHROPIC_DEFAULT_OPUS_MODEL"]; ok {
		t.Fatalf("ANTHROPIC_DEFAULT_OPUS_MODEL = %q from an OpenRouter row", v)
	}
	var models struct {
		Data []struct {
			ID                 string `json:"id"`
			Provider           string `json:"provider"`
			RecommendedDefault bool   `json:"recommended_default"`
		} `json:"data"`
	}
	getJSON(t, mux, "/v1/claudio/models", &models)
	if len(models.Data) != 2 || models.Data[0].Provider != "openrouter" || models.Data[0].RecommendedDefault {
		t.Fatalf("models = %+v", models.Data)
	}

	mixed := append(onlyOR, map[string]any{"id": "claude-opus-5-5[1m]", "display_name": "Opus 5.5 (1M context)", "max_input_tokens": float64(1_000_000)})
	mux, _ = setupHandler(t, &fakeCatalogue{ok: true, entries: mixed, refreshedAt: time.Now()})
	getJSON(t, mux, "/v1/claudio/config", &cfg)
	if got := cfg.Env["ANTHROPIC_DEFAULT_OPUS_MODEL"]; got != "claude-opus-5-5[1m]" {
		t.Fatalf("ANTHROPIC_DEFAULT_OPUS_MODEL = %q", got)
	}
}

// AC9: pool health has an openrouter row.
func TestPoolHealthListsOpenRouter(t *testing.T) {
	mux, _ := setupHandler(t, &fakeCatalogue{})
	var health struct {
		Providers []struct {
			Name   string `json:"name"`
			Status string `json:"status"`
		} `json:"providers"`
	}
	getJSON(t, mux, "/v1/claudio/pool/health", &health)
	for _, p := range health.Providers {
		if p.Name == "openrouter" {
			if p.Status != "unavailable" {
				t.Fatalf("openrouter with no key = %q", p.Status)
			}
			return
		}
	}
	t.Fatalf("providers = %+v", health.Providers)
}
