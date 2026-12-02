package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/openrouter"
	"github.com/p4u/claude-proxy/internal/provider"
)

const cliORCatalogue = `{"data":[
 {"id":"moonshotai/kimi-k2","name":"MoonshotAI: Kimi K2","context_length":262144,"top_provider":{"max_completion_tokens":65536},
  "pricing":{"prompt":"0.0000006","completion":"0.0000025"},"supported_parameters":["tools"]},
 {"id":"x/small","name":"Small","context_length":32768,"supported_parameters":["tools"]}]}`

// cliORFake serves a test OpenRouter; keyBody answers GET /key. down makes
// every request fail; url is the base the package points at.
func cliORFake(t *testing.T, keyBody string) (down *atomic.Bool, url string) {
	t.Helper()
	down = new(atomic.Bool)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/models" && !down.Load():
			fmt.Fprint(w, cliORCatalogue)
		case r.URL.Path == "/api/v1/key" && r.Header.Get("Authorization") == "Bearer sk-or-v1-test":
			fmt.Fprint(w, keyBody)
		default:
			http.Error(w, "no", http.StatusServiceUnavailable)
		}
	}))
	url = srv.URL + "/api"
	restore := openrouter.SetBaseURLForTest(url)
	t.Cleanup(func() { restore(); srv.Close() })
	return down, url
}

// AC8: creds add-key --provider openrouter --model … stores the selection.
func TestCredsAddKeyOpenRouter(t *testing.T) {
	_, _ = cliORFake(t, `{"data":{"limit":10,"limit_remaining":0}}`)
	path, db := cliDB(t)
	var stdout, stderr bytes.Buffer
	code := addKey(context.Background(),
		[]string{"--provider", "openrouter", "--model", "moonshotai/kimi-k2", "--model", "X/Small", "--label", "or", "--db", path},
		strings.NewReader("sk-or-v1-test\n"), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "provider=openrouter") || !strings.Contains(stdout.String(), "models=2") ||
		!strings.Contains(stdout.String(), "endpoint=https://openrouter.ai/api") {
		t.Fatalf("stdout = %q", stdout.String())
	}
	if !strings.Contains(stderr.String(), "warning: the OpenRouter key has no credit left") {
		t.Fatalf("stderr = %q", stderr.String())
	}
	list, err := creds.List(context.Background(), db)
	if err != nil || len(list) != 1 || list[0].Provider != provider.OpenRouter || len(list[0].Models) != 2 || list[0].Models[1].ID != "x/small" {
		t.Fatalf("stored %+v (%v)", list, err)
	}
}

// AC8: the flags that do not apply are refused before anything is checked.
func TestCredsAddKeyOpenRouterRefusals(t *testing.T) {
	_, _ = cliORFake(t, `{"data":{}}`)
	path, _ := cliDB(t)
	for _, tc := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"--provider", "openrouter", "--endpoint", "https://evil.example", "--model", "x/small"}, 2, "OpenRouter has a fixed endpoint"},
		{[]string{"--provider", "openrouter"}, 1, "select at least one OpenRouter model"},
		{[]string{"--provider", "glm", "--model", "glm-4.7"}, 2, "--model is only for --provider openrouter"},
	} {
		var stdout, stderr bytes.Buffer
		code := addKey(context.Background(), append(tc.args, "--db", path), strings.NewReader("sk-or-v1-test"), &stdout, &stderr)
		if code != tc.code || !strings.Contains(stderr.String(), tc.want) {
			t.Errorf("%v: exit %d, stderr %q", tc.args, code, stderr.String())
		}
	}
}

// AC8: creds openrouter-models lists the filtered catalogue, searchable.
func TestCredsOpenRouterModels(t *testing.T) {
	down, url := cliORFake(t, `{"data":{}}`)
	var stdout, stderr bytes.Buffer
	if code := openRouterModels(context.Background(), []string{"--search", "KIMI"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "ID") || !strings.Contains(lines[1], "moonshotai/kimi-k2") ||
		!strings.Contains(lines[1], "262144") || !strings.Contains(lines[1], "65536") || !strings.Contains(lines[1], "0.60") || !strings.Contains(lines[1], "2.50") {
		t.Fatalf("output:\n%s", stdout.String())
	}
	stdout.Reset()
	if code := openRouterModels(context.Background(), nil, &stdout, &stderr); code != 0 || strings.Count(stdout.String(), "\n") != 3 {
		t.Fatalf("all models: exit %d\n%s", code, stdout.String())
	}

	openrouter.SetBaseURLForTest(url) // drops the cached list
	down.Store(true)
	stderr.Reset()
	if code := openRouterModels(context.Background(), nil, &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "HTTP 503") {
		t.Fatalf("catalogue down: exit %d, stderr %q", code, stderr.String())
	}
}
