package ingest

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/p4u/claude-proxy/internal/boundless"
	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/provider"
)

const blCatalogue = `{"data":[
 {"model_name":"z-ai/glm-5.3-flash","model_info":{"data_retention":"zdr","supports_function_calling":true,"max_input_tokens":202752}},
 {"model_name":"glm-5.3-flash","model_info":{"data_retention":"zdr","supports_function_calling":true,"max_input_tokens":202752}},
 {"model_name":"moonshotai/Kimi-K3.1-Pro","model_info":{"data_retention":"zdr","supports_function_calling":true,"max_input_tokens":1048576}},
 {"model_name":"a/twin","model_info":{"data_retention":"zdr","supports_function_calling":true}},
 {"model_name":"b/twin","model_info":{"data_retention":"zdr","supports_function_calling":true}},
 {"model_name":"twin","model_info":{"data_retention":"zdr","supports_function_calling":true}},
 {"model_name":"claude-fable-5.2","model_info":{"data_retention":"non-zdr","supports_function_calling":true,"max_input_tokens":1000000}}]}`

const blCreditsOK = `{"balance":0,"key":{"limit":null,"spent":3},"plan":{"name":"Pro","allowance":100,"used":40,"left":60,"percent":40,"status":"active"}}`

// blFake is a test Boundless: credits answers GET /v1/credits (status,
// body), catStatus GET /v1/model/info. It records every request.
type blFake struct {
	mu        sync.Mutex
	paths     []string
	auth      []string
	status    int
	credits   string
	catStatus int
}

func newBLFake(t *testing.T) *blFake {
	t.Helper()
	f := &blFake{status: http.StatusOK, credits: blCreditsOK, catStatus: http.StatusOK}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.paths = append(f.paths, r.Method+" "+r.URL.Path)
		f.auth = append(f.auth, r.Header.Get("Authorization"))
		switch r.URL.Path {
		case "/v1/credits":
			w.WriteHeader(f.status)
			fmt.Fprint(w, f.credits)
		case "/v1/model/info":
			w.WriteHeader(f.catStatus)
			fmt.Fprint(w, blCatalogue)
		default:
			t.Errorf("unexpected Boundless request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusTeapot)
		}
	}))
	restore := boundless.SetBaseURLForTest(srv.URL)
	t.Cleanup(func() { restore(); srv.Close() })
	// Verifying a Boundless key must never spend allowance on a completion.
	stubVerify(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("key verified through %s, which costs money", r.URL.Path)
		w.WriteHeader(http.StatusTeapot)
	})
	return f
}

func (f *blFake) set(status int, credits string) {
	f.mu.Lock()
	f.status, f.credits = status, credits
	f.mu.Unlock()
}

func (f *blFake) seen() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.paths...)
}

// AC3: the selection is stored with the catalogue's metadata and casing, in
// selection order, de-duplicated; a bare alias resolves to its namespaced
// twin; the key is checked for free at /v1/credits.
func TestImportBoundlessKey(t *testing.T) {
	db := keyTestDB(t)
	f := newBLFake(t)
	c, warning, err := ImportBoundlessKey(context.Background(), db, "", "  bl-test-key  ",
		[]string{"MOONSHOTAI/kimi-k3.1-pro", " glm-5.3-flash ", "z-ai/GLM-5.3-flash", ""}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if warning != "" {
		t.Errorf("warning = %q", warning)
	}
	want := []creds.Model{
		{ID: "moonshotai/Kimi-K3.1-Pro", DisplayName: "moonshotai/Kimi-K3.1-Pro", ContextWindow: 1048576},
		{ID: "z-ai/glm-5.3-flash", DisplayName: "z-ai/glm-5.3-flash", ContextWindow: 202752},
	}
	got, err := creds.Get(context.Background(), db, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Provider != provider.Boundless || got.Label != "boundless" || got.BaseURL != "" || got.Weight != 1 ||
		got.AccessToken != "bl-test-key" || got.RefreshToken != "" || !reflect.DeepEqual(got.Models, want) {
		t.Fatalf("stored %+v", got)
	}
	if paths := f.seen(); !reflect.DeepEqual(paths, []string{"GET /v1/credits", "GET /v1/model/info"}) {
		t.Fatalf("Boundless requests = %v", paths)
	}
	if f.auth[0] != "Bearer bl-test-key" || f.auth[1] != "Bearer bl-test-key" {
		t.Fatalf("auth headers = %q", f.auth)
	}
}

// AC3: nothing is stored for a key or selection that cannot serve.
func TestImportBoundlessKeyRefusals(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name      string
		key       string
		models    []string
		status    int
		catStatus int
		want      string
	}{
		{name: "blank key", key: " ", models: []string{"z-ai/glm-5.3-flash"}, want: "API key is empty"},
		{name: "no models", key: "bl-test-key", models: []string{" "}, want: "select at least one Boundless model"},
		{name: "retaining model", key: "bl-test-key", models: []string{"claude-fable-5.2"},
			want: "not a Boundless zero-retention model with tool calling: claude-fable-5.2"},
		{name: "ambiguous alias", key: "bl-test-key", models: []string{"twin"},
			want: "not a Boundless zero-retention model with tool calling: twin"},
		{name: "rejected key", key: "bl-test-key", models: []string{"z-ai/glm-5.3-flash"}, status: http.StatusUnauthorized,
			want: boundless.ErrKeyRejected.Error()},
		{name: "credits down", key: "bl-test-key", models: []string{"z-ai/glm-5.3-flash"}, status: http.StatusInternalServerError,
			want: "HTTP 500"},
		{name: "catalogue down", key: "bl-test-key", models: []string{"z-ai/glm-5.3-flash"}, catStatus: http.StatusServiceUnavailable,
			want: "HTTP 503"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := keyTestDB(t)
			f := newBLFake(t)
			if tc.status != 0 {
				f.set(tc.status, `{"error":{"message":"no"}}`)
			}
			if tc.catStatus != 0 {
				f.mu.Lock()
				f.catStatus = tc.catStatus
				f.mu.Unlock()
			}
			_, _, err := ImportBoundlessKey(ctx, db, "bl", tc.key, tc.models, 0)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
			if list, _ := creds.List(ctx, db); len(list) != 0 {
				t.Fatalf("stored %d credentials", len(list))
			}
		})
	}
}

// AC3: a key with nothing left to spend is stored, with a warning.
func TestImportBoundlessKeyWarning(t *testing.T) {
	const warn = "the Boundless key has no allowance or credit left; its requests fail until the plan renews or it is topped up"
	for credits, want := range map[string]string{
		`{"balance":0,"plan":{"name":"Pro","allowance":100,"left":0}}`: warn,
		`{"balance":0}`: warn,
		`{"balance":5,"key":{"limit":10,"spent":10}}`:                     warn,
		`{"balance":0,"plan":{"name":"Pro","allowance":100,"left":0.01}}`: "",
		`{"balance":2}`: "",
		`{"balance":0,"key":{"limit":10,"spent":2},"plan":{"allowance":1,"left":1}}`: "",
	} {
		db := keyTestDB(t)
		f := newBLFake(t)
		f.set(http.StatusOK, credits)
		c, warning, err := ImportBoundlessKey(context.Background(), db, "bl", "bl-test-key", []string{"z-ai/glm-5.3-flash"}, 2)
		if err != nil || c.Weight != 2 || warning != want {
			t.Errorf("%s: warning %q, err %v", credits, warning, err)
		}
	}
}

// AC3: duplicates are refused, naming a custom-host copy and the provider.
func TestImportBoundlessKeyDuplicates(t *testing.T) {
	ctx := context.Background()
	db := keyTestDB(t)
	newBLFake(t)
	custom, err := creds.InsertCustomKey(ctx, db, "bl-as-custom", "bl-dup", provider.BoundlessBaseURL, []creds.Model{{ID: "x"}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := creds.InsertKey(ctx, db, provider.GLM, "zai", "", "bl-glm", "", 1); err != nil {
		t.Fatal(err)
	}
	_, _, err = ImportBoundlessKey(ctx, db, "", "bl-dup", []string{"z-ai/glm-5.3-flash"}, 0)
	want := "that API key is already stored as custom host bl-as-custom (" + custom.ID + "); delete it first to add the key as Boundless"
	if err == nil || err.Error() != want {
		t.Fatalf("custom duplicate: %v", err)
	}
	if _, _, err := ImportBoundlessKey(ctx, db, "", "bl-glm", []string{"z-ai/glm-5.3-flash"}, 0); err == nil || err.Error() != "that API key is already in the pool" {
		t.Fatalf("other duplicate: %v", err)
	}
}

// AC3: the generic key importer and the endpoint mover refuse Boundless; the
// dispatchers reach the Boundless flow.
func TestBoundlessGenericFlows(t *testing.T) {
	ctx := context.Background()
	db := keyTestDB(t)
	newBLFake(t)
	if _, err := ImportKey(ctx, db, provider.Boundless, "", "", "bl-test-key", "", 0); err == nil ||
		err.Error() != "Boundless keys are added with their model selection — use the Boundless flow" {
		t.Fatalf("ImportKey: %v", err)
	}
	c, _, err := ImportSelectedKey(ctx, db, provider.Boundless, "", "bl-test-key", []string{"glm-5.3-flash"}, 0)
	if err != nil || c.Provider != provider.Boundless || c.Models[0].ID != "z-ai/glm-5.3-flash" {
		t.Fatalf("ImportSelectedKey: %+v, %v", c, err)
	}
	if _, err := UpdateKeyEndpoint(ctx, db, c.ID, "https://evil.example"); err == nil || err.Error() != "Boundless has a fixed endpoint" {
		t.Fatalf("UpdateKeyEndpoint: %v", err)
	}
	models, err := ResolveSelectedModels(ctx, c, []string{"moonshotai/kimi-k3.1-pro"})
	if err != nil || len(models) != 1 || models[0].ContextWindow != 1048576 {
		t.Fatalf("ResolveSelectedModels: %+v, %v", models, err)
	}
}

// AC3: editing keeps a re-ticked stored model the catalogue no longer offers
// with its stored metadata, drops one left unticked, refuses anything else.
func TestResolveBoundlessModelsKeepsStored(t *testing.T) {
	newBLFake(t)
	stored := []creds.Model{
		{ID: "gone/model", DisplayName: "gone/model", ContextWindow: 32000},
		{ID: "z-ai/glm-5.3-flash", DisplayName: "old", ContextWindow: 1},
	}
	got, err := ResolveBoundlessModels(context.Background(), "bl-test-key", []string{"GONE/model", "z-ai/glm-5.3-flash"}, stored)
	if err != nil {
		t.Fatal(err)
	}
	want := []creds.Model{stored[0], {ID: "z-ai/glm-5.3-flash", DisplayName: "z-ai/glm-5.3-flash", ContextWindow: 202752}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
	got, err = ResolveBoundlessModels(context.Background(), "bl-test-key", []string{"z-ai/glm-5.3-flash"}, stored)
	if err != nil || len(got) != 1 {
		t.Fatalf("unticked stale model kept: %+v, %v", got, err)
	}
	if _, err := ResolveBoundlessModels(context.Background(), "bl-test-key", []string{"other/gone"}, stored); err == nil {
		t.Fatal("an ID neither stored nor offered was accepted")
	}
	if _, err := ResolveBoundlessModels(context.Background(), "bl-test-key", nil, stored); !errors.Is(err, errNoBoundlessModels) {
		t.Fatalf("empty selection: %v", err)
	}
}
