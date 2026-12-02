package tui

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/openrouter"
	"github.com/p4u/claude-proxy/internal/provider"
	"github.com/p4u/claude-proxy/internal/store"
)

func enter(m *model, value string) tea.Cmd {
	m.input.SetValue(value)
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	return cmd
}

// AC13: an sk-or- key infers OpenRouter; the flow asks for model IDs instead
// of an endpoint and refuses an empty answer.
func TestAddOpenRouterKeyFlow(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/key":
			fmt.Fprint(w, `{"data":{"usage":0}}`)
		case "/api/v1/models":
			fmt.Fprint(w, `{"data":[{"id":"moonshotai/kimi-k2","name":"Kimi K2","context_length":262144,"supported_parameters":["tools"]},
			 {"id":"x/small","name":"Small","context_length":32768,"supported_parameters":["tools"]}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	defer openrouter.SetBaseURLForTest(srv.URL + "/api")()
	db, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	m := &model{db: db, refresher: creds.NewRefresher(db)}
	m.initTables()
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("k")})
	if !strings.Contains(m.input.Prompt, "openrouter") {
		t.Fatalf("provider prompt = %q", m.input.Prompt)
	}
	enter(m, "")
	enter(m, "sk-or-v1-test")
	if m.inputKind != inputAPIKeyModels || m.pendingProvider != provider.OpenRouter {
		t.Fatalf("after the key: kind %v provider %q", m.inputKind, m.pendingProvider)
	}
	enter(m, " , ")
	if m.inputKind != inputAPIKeyModels || !m.isErr {
		t.Fatalf("an empty model answer was accepted: kind %v status %q", m.inputKind, m.status)
	}
	long := strings.Repeat("y", 300)
	m.input.SetValue("moonshotai/kimi-k2, x/small," + long)
	if got := m.input.Value(); !strings.HasSuffix(got, long) {
		t.Fatalf("the model prompt truncated a long list to %d chars", len(got))
	}
	enter(m, "moonshotai/kimi-k2, x/small")
	if m.inputKind != inputAPIKeyLabel {
		t.Fatalf("after the models: kind %v", m.inputKind)
	}
	cmd := enter(m, "or")
	if cmd == nil {
		t.Fatal("the label step returned no command")
	}
	if done, ok := cmd().(actionDoneMsg); !ok || done.err != nil || !strings.Contains(done.msg, "2 models") {
		t.Fatalf("add: %+v", done)
	}
	list, err := creds.List(context.Background(), db)
	if err != nil || len(list) != 1 || list[0].Provider != provider.OpenRouter || list[0].Label != "or" || len(list[0].Models) != 2 {
		t.Fatalf("stored %+v (%v)", list, err)
	}
	if m.input.CharLimit != 256 {
		t.Fatalf("char limit left at %d", m.input.CharLimit)
	}

	// Other sk- keys still infer MiMo and get the endpoint prompt.
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("k")})
	enter(m, "")
	enter(m, "sk-mimo-key")
	if m.inputKind != inputAPIKeyEndpoint || m.pendingProvider != provider.MiMo {
		t.Fatalf("sk- key: kind %v provider %q", m.inputKind, m.pendingProvider)
	}
}
