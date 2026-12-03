package tui

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/p4u/claude-proxy/internal/boundless"
	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/openrouter"
	"github.com/p4u/claude-proxy/internal/provider"
	"github.com/p4u/claude-proxy/internal/store"
)

func tuiModel(t *testing.T) *model {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	m := &model{db: db, refresher: creds.NewRefresher(db)}
	m.initTables()
	return m
}

// AC8: a bare sk- key could be MiMo or Boundless, so with the provider left
// blank it is refused before anything is sent anywhere; tp- still infers
// MiMo and no prefix infers GLM.
func TestTUIKeyDetection(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusTeapot)
	}))
	defer srv.Close()
	defer openrouter.SetBaseURLForTest(srv.URL + "/api")()
	defer boundless.SetBaseURLForTest(srv.URL)()
	m := tuiModel(t)

	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("k")})
	if m.input.Prompt != "Provider [glm|mimo|privatemode|openrouter|boundless] (blank = detect from key): " {
		t.Fatalf("provider prompt = %q", m.input.Prompt)
	}
	enter(m, "")
	if cmd := enter(m, "sk-test"); cmd != nil {
		t.Fatal("a bare sk- key started a command")
	}
	if m.status != "this key could be MiMo or Boundless; name the provider" || !m.isErr ||
		m.inputKind != inputNone || m.pendingJSON != "" || m.pendingProvider != "" {
		t.Fatalf("after sk-test: status %q kind %v provider %q", m.status, m.inputKind, m.pendingProvider)
	}

	for key, want := range map[string]provider.ID{"tp-test": provider.MiMo, "zai.key": provider.GLM} {
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("k")})
		enter(m, "")
		enter(m, key)
		if m.inputKind != inputAPIKeyEndpoint || m.pendingProvider != want {
			t.Fatalf("%s: kind %v provider %q", key, m.inputKind, m.pendingProvider)
		}
		m.resetInput()
	}
	// Naming the provider still lets an sk- key through to its own flow.
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("k")})
	enter(m, "mimo")
	enter(m, "sk-mimo-key")
	if m.inputKind != inputAPIKeyEndpoint || m.pendingProvider != provider.MiMo {
		t.Fatalf("named mimo: kind %v provider %q", m.inputKind, m.pendingProvider)
	}
	if hits.Load() != 0 {
		t.Fatalf("%d requests left the TUI", hits.Load())
	}
}

// AC8: k with the provider named boundless asks for model IDs, not an
// endpoint, and stores the key with its selection.
func TestAddBoundlessKeyFlow(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/credits":
			fmt.Fprint(w, `{"balance":0,"plan":{"name":"Pro","allowance":100,"left":0}}`)
		case "/v1/model/info":
			fmt.Fprint(w, `{"data":[{"model_name":"z-ai/glm-5.3-flash","model_info":{"data_retention":"zdr","supports_function_calling":true,"max_input_tokens":202752}}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	defer boundless.SetBaseURLForTest(srv.URL)()
	m := tuiModel(t)

	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("k")})
	enter(m, "Boundless")
	enter(m, "sk-bl-test")
	if m.inputKind != inputAPIKeyModels || m.pendingProvider != provider.Boundless ||
		m.input.Prompt != "Boundless model IDs, comma-separated (see creds boundless-models): " {
		t.Fatalf("after the key: kind %v provider %q prompt %q", m.inputKind, m.pendingProvider, m.input.Prompt)
	}
	enter(m, "glm-5.3-flash")
	cmd := enter(m, "")
	if cmd == nil {
		t.Fatal("the label step returned no command")
	}
	done, ok := cmd().(actionDoneMsg)
	if !ok || done.err != nil || !strings.Contains(done.msg, "1 models") || !strings.Contains(done.msg, "warning: the Boundless key has no allowance") {
		t.Fatalf("add: %+v", done)
	}
	list, err := creds.List(context.Background(), m.db)
	if err != nil || len(list) != 1 || list[0].Provider != provider.Boundless || list[0].Label != "boundless" ||
		list[0].Models[0].ID != "z-ai/glm-5.3-flash" {
		t.Fatalf("stored %+v (%v)", list, err)
	}
}
