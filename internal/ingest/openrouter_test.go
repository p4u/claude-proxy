package ingest

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/openrouter"
	"github.com/p4u/claude-proxy/internal/provider"
)

const orCatalogue = `{"data":[
 {"id":"moonshotai/Kimi-K2","name":"MoonshotAI: Kimi K2","context_length":262144,
  "top_provider":{"max_completion_tokens":65536},"supported_parameters":["tools"]},
 {"id":"anthropic/claude-opus-4.5","name":"Anthropic: Claude Opus 4.5","context_length":1000000,
  "top_provider":{"max_completion_tokens":64000},"supported_parameters":["tools"]},
 {"id":"x/no-tools","name":"No tools","context_length":8192,"supported_parameters":[]}]}`

// orFake is a test OpenRouter: key answers GET /api/v1/key (status, body),
// catalogue answers GET /api/v1/models. It records every path it serves.
type orFake struct {
	mu        sync.Mutex
	paths     []string
	auth      []string
	keyStatus int
	keyBody   string
	catStatus int
}

func newORFake(t *testing.T) *orFake {
	t.Helper()
	f := &orFake{keyStatus: http.StatusOK, keyBody: `{"data":{"usage":1.5,"limit":null}}`, catStatus: http.StatusOK}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.paths = append(f.paths, r.Method+" "+r.URL.Path)
		f.auth = append(f.auth, r.Header.Get("Authorization"))
		switch r.URL.Path {
		case "/api/v1/key":
			w.WriteHeader(f.keyStatus)
			fmt.Fprint(w, f.keyBody)
		case "/api/v1/models":
			w.WriteHeader(f.catStatus)
			fmt.Fprint(w, orCatalogue)
		default:
			t.Errorf("unexpected OpenRouter request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusTeapot)
		}
	}))
	restore := openrouter.SetBaseURLForTest(srv.URL + "/api")
	t.Cleanup(func() { restore(); srv.Close() })
	// Nothing in the OpenRouter flow may fall back to a /v1/messages probe.
	stubVerify(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("key verified through %s, which costs money", r.URL.Path)
		w.WriteHeader(http.StatusTeapot)
	})
	return f
}

func (f *orFake) set(keyStatus int, keyBody string) {
	f.mu.Lock()
	f.keyStatus, f.keyBody = keyStatus, keyBody
	f.mu.Unlock()
}

func (f *orFake) seen() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.paths...)
}

// AC3: the selection is stored with the catalogue's metadata and casing, in
// selection order, de-duplicated; the key is checked for free at /key.
func TestImportOpenRouterKeyStoresCatalogueMetadata(t *testing.T) {
	db := keyTestDB(t)
	f := newORFake(t)
	c, warning, err := ImportOpenRouterKey(context.Background(), db, "", "  sk-or-v1-test  ",
		[]string{"ANTHROPIC/claude-opus-4.5", " moonshotai/kimi-k2 ", "Anthropic/Claude-Opus-4.5", ""}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if warning != "" {
		t.Errorf("warning = %q", warning)
	}
	want := []creds.Model{
		{ID: "anthropic/claude-opus-4.5", DisplayName: "Anthropic: Claude Opus 4.5", ContextWindow: 1000000, MaxOutput: 64000},
		{ID: "moonshotai/Kimi-K2", DisplayName: "MoonshotAI: Kimi K2", ContextWindow: 262144, MaxOutput: 65536},
	}
	got, err := creds.Get(context.Background(), db, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Provider != provider.OpenRouter || got.Label != "openrouter" || got.BaseURL != "" ||
		got.SubscriptionType != "" || got.Weight != 1 || got.AccessToken != "sk-or-v1-test" || got.RefreshToken != "" {
		t.Fatalf("stored %+v", got)
	}
	if !reflect.DeepEqual(got.Models, want) {
		t.Fatalf("models = %+v, want %+v", got.Models, want)
	}
	paths := f.seen()
	if !reflect.DeepEqual(paths, []string{"GET /api/v1/key", "GET /api/v1/models"}) {
		t.Fatalf("OpenRouter requests = %v", paths)
	}
	if f.auth[0] != "Bearer sk-or-v1-test" || f.auth[1] != "" {
		t.Fatalf("auth headers = %q", f.auth)
	}
}

// AC3: nothing is stored for a key or selection that cannot serve.
func TestImportOpenRouterKeyRefusals(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name      string
		key       string
		models    []string
		keyStatus int
		keyBody   string
		catStatus int
		want      string
	}{
		{name: "blank key", key: " ", models: []string{"moonshotai/kimi-k2"}, want: "API key is empty"},
		{name: "no models", key: "sk-or-v1-test", models: []string{" ", ""}, want: "select at least one OpenRouter model"},
		{name: "unknown model", key: "sk-or-v1-test", models: []string{"moonshotai/kimi-k2", "x/no-tools"}, want: "not an OpenRouter model with tool calling: x/no-tools"},
		{name: "rejected key", key: "sk-or-v1-test", models: []string{"moonshotai/kimi-k2"}, keyStatus: http.StatusUnauthorized,
			keyBody: `{"error":{"message":"User not found.","code":401}}`, want: "OpenRouter rejected the API key"},
		{name: "provisioning key", key: "sk-or-v1-test", models: []string{"moonshotai/kimi-k2"},
			keyBody: `{"data":{"is_provisioning_key":true}}`, want: "OpenRouter provisioning keys cannot run inference"},
		{name: "management key", key: "sk-or-v1-test", models: []string{"moonshotai/kimi-k2"},
			keyBody: `{"data":{"is_management_key":true}}`, want: "OpenRouter provisioning keys cannot run inference"},
		{name: "expired key", key: "sk-or-v1-test", models: []string{"moonshotai/kimi-k2"},
			keyBody: `{"data":{"expires_at":"2020-01-01T00:00:00Z"}}`, want: "the OpenRouter key has expired"},
		{name: "transient key check", key: "sk-or-v1-test", models: []string{"moonshotai/kimi-k2"},
			keyStatus: http.StatusInternalServerError, want: "HTTP 500"},
		{name: "catalogue down", key: "sk-or-v1-test", models: []string{"moonshotai/kimi-k2"},
			catStatus: http.StatusServiceUnavailable, want: "HTTP 503"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := keyTestDB(t)
			f := newORFake(t)
			if tc.keyStatus != 0 || tc.keyBody != "" {
				status, body := tc.keyStatus, tc.keyBody
				if status == 0 {
					status = http.StatusOK
				}
				f.set(status, body)
			}
			if tc.catStatus != 0 {
				f.mu.Lock()
				f.catStatus = tc.catStatus
				f.mu.Unlock()
			}
			_, _, err := ImportOpenRouterKey(ctx, db, "or", tc.key, tc.models, 0)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
			if list, _ := creds.List(ctx, db); len(list) != 0 {
				t.Fatalf("stored %d credentials", len(list))
			}
		})
	}
}

// AC3: a key with no credit left is stored, with a warning every surface shows.
func TestImportOpenRouterKeyWithoutCredit(t *testing.T) {
	db := keyTestDB(t)
	f := newORFake(t)
	f.set(http.StatusOK, `{"data":{"limit":10,"limit_remaining":0,"usage":10}}`)
	c, warning, err := ImportOpenRouterKey(context.Background(), db, "empty", "sk-or-v1-test", []string{"moonshotai/kimi-k2"}, 3)
	if err != nil {
		t.Fatal(err)
	}
	if c.Label != "empty" || c.Weight != 3 {
		t.Fatalf("stored %+v", c)
	}
	if !strings.Contains(warning, "no credit left") {
		t.Fatalf("warning = %q", warning)
	}
}

// AC3: the duplicate check stays provider-blind and names a custom-host copy.
func TestImportOpenRouterKeyDuplicates(t *testing.T) {
	ctx := context.Background()
	db := keyTestDB(t)
	newORFake(t)
	custom, err := creds.InsertCustomKey(ctx, db, "or-as-custom", "sk-or-v1-dup", "https://openrouter.ai/api", []creds.Model{{ID: "anthropic/claude-x"}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := creds.InsertKey(ctx, db, provider.GLM, "zai", "", "sk-or-v1-glm", "", 1); err != nil {
		t.Fatal(err)
	}
	_, _, err = ImportOpenRouterKey(ctx, db, "", "sk-or-v1-dup", []string{"moonshotai/kimi-k2"}, 0)
	want := "that API key is already stored as custom host or-as-custom (" + custom.ID + "); delete it first to add the key as OpenRouter"
	if err == nil || err.Error() != want {
		t.Fatalf("custom duplicate: %v", err)
	}
	if _, _, err := ImportOpenRouterKey(ctx, db, "", "sk-or-v1-glm", []string{"moonshotai/kimi-k2"}, 0); err == nil || err.Error() != "that API key is already in the pool" {
		t.Fatalf("other duplicate: %v", err)
	}
}

// AC3: the generic key importer and the endpoint mover refuse OpenRouter.
func TestImportKeyAndEndpointRefuseOpenRouter(t *testing.T) {
	ctx := context.Background()
	db := keyTestDB(t)
	newORFake(t)
	for _, ep := range []string{"", "https://evil.example"} {
		if _, err := ImportKey(ctx, db, provider.OpenRouter, "or", "", "sk-or-v1-test", ep, 0); err == nil || !strings.Contains(err.Error(), "use the OpenRouter flow") {
			t.Errorf("ImportKey(endpoint %q): %v", ep, err)
		}
	}
	c, err := creds.InsertKeyWithModels(ctx, db, provider.OpenRouter, "or", "sk-or-v1-test", []creds.Model{{ID: "moonshotai/Kimi-K2"}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, ep := range []string{"", "https://evil.example"} {
		if _, err := UpdateKeyEndpoint(ctx, db, c.ID, ep); err == nil || err.Error() != "OpenRouter has a fixed endpoint" {
			t.Errorf("UpdateKeyEndpoint(%q): %v", ep, err)
		}
	}
	if got, _ := creds.Get(ctx, db, c.ID); got.BaseURL != "" {
		t.Fatalf("base_url = %q", got.BaseURL)
	}
}

// AC6: editing keeps stored models that left the catalogue and refreshes the
// metadata of the others.
func TestResolveOpenRouterModelsKeepsStored(t *testing.T) {
	newORFake(t)
	stored := []creds.Model{
		{ID: "gone/model", DisplayName: "Gone", ContextWindow: 32000, MaxOutput: 4000},
		{ID: "moonshotai/Kimi-K2", DisplayName: "old name", ContextWindow: 1},
	}
	got, err := ResolveOpenRouterModels(context.Background(), []string{"GONE/model", "moonshotai/kimi-k2"}, stored)
	if err != nil {
		t.Fatal(err)
	}
	want := []creds.Model{stored[0], {ID: "moonshotai/Kimi-K2", DisplayName: "MoonshotAI: Kimi K2", ContextWindow: 262144, MaxOutput: 65536}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if _, err := ResolveOpenRouterModels(context.Background(), []string{"other/gone"}, stored); err == nil {
		t.Fatal("an ID neither stored nor offered was accepted")
	}
}

// A custom host model advertised under an alias-only prefix would be routed
// to that provider instead of the host, so it is refused.
func TestCustomModelAliasCollision(t *testing.T) {
	for _, tc := range []struct {
		p    provider.ID
		id   string
		want string
	}{
		{provider.Custom, "or-foo", "model id or-foo collides with the OpenRouter alias"},
		{provider.Custom, "PM-glm", "model id PM-glm collides with the Privatemode alias"},
		{provider.CustomOpenAI, "or-foo", ""},
		{provider.Custom, "orca", ""},
	} {
		err := CheckCustomModelAliases(tc.p, []creds.Model{{ID: "fine"}, {ID: tc.id}})
		if (tc.want == "") != (err == nil) || (err != nil && err.Error() != tc.want) {
			t.Errorf("%s %s: err = %v, want %q", tc.p, tc.id, err, tc.want)
		}
	}

	db := keyTestDB(t)
	stubVerify(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		fmt.Fprint(w, `{"type":"message","model":"or-foo","content":[]}`)
	})
	_, _, err := ImportCustomHost(context.Background(), db, "h", "https://host.example", "k", []creds.Model{{ID: "or-foo"}}, 1)
	if err == nil || err.Error() != "model id or-foo collides with the OpenRouter alias" {
		t.Fatalf("ImportCustomHost: %v", err)
	}
	if list, _ := creds.List(context.Background(), db); len(list) != 0 {
		t.Fatalf("stored %d credentials", len(list))
	}
}
