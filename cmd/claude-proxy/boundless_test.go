package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/p4u/claude-proxy/internal/boundless"
	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/provider"
)

const cliBLCatalogue = `{"data":[
 {"model_name":"z-ai/glm-5.3-flash","model_info":{"data_retention":"zdr","supports_function_calling":true,"max_input_tokens":202752,
  "input_cost_per_token":0.0000004,"output_cost_per_token":0.0000016}},
 {"model_name":"glm-5.3-flash","model_info":{"data_retention":"zdr","supports_function_calling":true,"max_input_tokens":202752}},
 {"model_name":"moonshotai/kimi-k3.1-pro","model_info":{"data_retention":"zdr","supports_function_calling":true,"max_input_tokens":1048576}}]}`

// cliBLFake serves a test Boundless for the keys in credits (key → body);
// any other key is rejected. It returns the Authorization headers it saw.
func cliBLFake(t *testing.T, credits map[string]string) func() []string {
	t.Helper()
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		mu.Lock()
		seen = append(seen, key)
		mu.Unlock()
		body, ok := credits[key]
		switch {
		case !ok:
			http.Error(w, `{"error":{"message":"invalid key"}}`, http.StatusUnauthorized)
		case r.URL.Path == "/v1/credits":
			fmt.Fprint(w, body)
		case r.URL.Path == "/v1/model/info":
			fmt.Fprint(w, cliBLCatalogue)
		default:
			http.NotFound(w, r)
		}
	}))
	restore := boundless.SetBaseURLForTest(srv.URL)
	t.Cleanup(func() { restore(); srv.Close() })
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), seen...)
	}
}

// noRead fails the test if anything reads it.
type noRead struct{ t *testing.T }

func (r noRead) Read([]byte) (int, error) {
	r.t.Error("stdin was read")
	return 0, io.EOF
}

// AC8: creds add-key --provider boundless --model … stores the selection.
func TestCredsAddKeyBoundless(t *testing.T) {
	cliBLFake(t, map[string]string{"bl-test-key": `{"balance":0}`})
	path, db := cliDB(t)
	var stdout, stderr bytes.Buffer
	code := addKey(context.Background(),
		[]string{"--provider", "boundless", "--model", "glm-5.3-flash", "--model", "moonshotai/kimi-k3.1-pro", "--db", path},
		strings.NewReader("bl-test-key\n"), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "provider=boundless") || !strings.Contains(stdout.String(), "models=2") ||
		!strings.Contains(stdout.String(), "endpoint=https://api.inference.boundless.network") {
		t.Fatalf("stdout = %q", stdout.String())
	}
	if !strings.Contains(stderr.String(), "warning: the Boundless key has no allowance or credit left") {
		t.Fatalf("stderr = %q", stderr.String())
	}
	list, err := creds.List(context.Background(), db)
	if err != nil || len(list) != 1 || list[0].Provider != provider.Boundless || list[0].Models[0].ID != "z-ai/glm-5.3-flash" {
		t.Fatalf("stored %+v (%v)", list, err)
	}
	for _, tc := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"--provider", "boundless", "--endpoint", "https://evil.example", "--model", "x"}, 2, "Boundless has a fixed endpoint"},
		{[]string{"--provider", "boundless"}, 1, "select at least one Boundless model"},
	} {
		stderr.Reset()
		code := addKey(context.Background(), append(tc.args, "--db", path), strings.NewReader("bl-other-key"), &stdout, &stderr)
		if code != tc.code || !strings.Contains(stderr.String(), tc.want) {
			t.Errorf("%v: exit %d, stderr %q", tc.args, code, stderr.String())
		}
	}
}

// AC8: creds boundless-models lists a key's catalogue from stdin, or a stored
// Boundless credential's with --id (stdin unread); --id of another provider
// and a terminal on stdin exit 2.
func TestCredsBoundlessModels(t *testing.T) {
	seen := cliBLFake(t, map[string]string{"bl-test-key": `{}`, "bl-stored-key": `{}`})
	path, db := cliDB(t)
	ctx := context.Background()
	bl, err := creds.InsertKeyWithModels(ctx, db, provider.Boundless, "bl", "bl-stored-key", []creds.Model{{ID: "x"}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	glm, err := creds.InsertKey(ctx, db, provider.GLM, "zai", "", "glm-key", "", 1)
	if err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	if code := boundlessModels(ctx, []string{"--search", "FLASH", "--db", path}, strings.NewReader("bl-test-key\n"), &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "ID") || !strings.Contains(lines[1], "z-ai/glm-5.3-flash") ||
		!strings.Contains(lines[1], "202752") || !strings.Contains(lines[1], " 0 ") || !strings.Contains(lines[1], "0.40") || !strings.Contains(lines[1], "1.60") {
		t.Fatalf("output:\n%s", stdout.String())
	}
	if strings.Contains(stdout.String()+stderr.String(), "bl-test-key") {
		t.Fatal("the key was printed")
	}

	stdout.Reset()
	if code := boundlessModels(ctx, []string{"--id", bl.ID, "--db", path}, noRead{t}, &stdout, &stderr); code != 0 ||
		strings.Count(stdout.String(), "\n") != 3 {
		t.Fatalf("--id: exit %d\n%s%s", code, stdout.String(), stderr.String())
	}
	if s := seen(); s[len(s)-1] != "bl-stored-key" {
		t.Fatalf("--id sent %q", s[len(s)-1])
	}

	tty, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer tty.Close()
	before := len(seen())
	for _, tc := range []struct {
		args  []string
		stdin io.Reader
		code  int
		want  string
	}{
		{[]string{"--id", glm.ID}, noRead{t}, 2, "is not a Boundless credential"},
		{[]string{"--id", "cred_missing"}, noRead{t}, 1, "credential not found"},
		{nil, tty, 2, "pipe the key on stdin or pass --id"},
		{nil, strings.NewReader("  \n"), 2, "pipe the key on stdin or pass --id"},
	} {
		stderr.Reset()
		code := boundlessModels(ctx, append(tc.args, "--db", path), tc.stdin, &stdout, &stderr)
		if code != tc.code || !strings.Contains(stderr.String(), tc.want) {
			t.Errorf("%v: exit %d, stderr %q", tc.args, code, stderr.String())
		}
	}
	if len(seen()) != before {
		t.Fatal("a refused call reached Boundless")
	}
	stderr.Reset()
	if code := boundlessModels(ctx, []string{"--db", path}, strings.NewReader("bl-unknown-key"), &stdout, &stderr); code != 1 ||
		!strings.Contains(stderr.String(), "rejected by Boundless") || strings.Contains(stderr.String(), "bl-unknown-key") {
		t.Fatalf("rejected key: exit %d, stderr %q", code, stderr.String())
	}
}

// AC8: creds replace-key swaps an OpenRouter or Boundless key in place; other
// providers exit 2.
func TestCredsReplaceKey(t *testing.T) {
	cliBLFake(t, map[string]string{"bl-fresh-key": `{"balance":5}`})
	path, db := cliDB(t)
	ctx := context.Background()
	models := []creds.Model{{ID: "z-ai/glm-5.3-flash", DisplayName: "z-ai/glm-5.3-flash", ContextWindow: 202752}}
	bl, err := creds.InsertKeyWithModels(ctx, db, provider.Boundless, "team", "bl-expired-key", models, 3)
	if err != nil {
		t.Fatal(err)
	}
	if err := creds.SetStatus(ctx, db, bl.ID, creds.StatusRevoked); err != nil {
		t.Fatal(err)
	}
	glm, err := creds.InsertKey(ctx, db, provider.GLM, "zai", "", "glm-key", "", 1)
	if err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := replaceKey(ctx, []string{bl.ID, "--db", path}, strings.NewReader("bl-fresh-key\n"), &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "replaced the key of "+bl.ID) || strings.Contains(stdout.String()+stderr.String(), "bl-fresh-key") {
		t.Fatalf("stdout %q stderr %q", stdout.String(), stderr.String())
	}
	got, _ := creds.Get(ctx, db, bl.ID)
	if got.AccessToken != "bl-fresh-key" || got.Status != creds.StatusActive || got.Weight != 3 || len(got.Models) != 1 {
		t.Fatalf("stored %+v", got)
	}
	for _, tc := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{glm.ID, "--key", "bl-fresh-key"}, 2, "replace key is only for OpenRouter and Boundless credentials"},
		{[]string{"cred_missing", "--key", "bl-fresh-key"}, 1, "credential not found"},
		{[]string{bl.ID, "--key", "bl-revoked-key"}, 1, "rejected by Boundless"},
		{nil, 2, "usage: creds replace-key <id>"},
	} {
		stderr.Reset()
		args := tc.args
		if args != nil {
			args = append(args, "--db", path)
		}
		code := replaceKey(ctx, args, strings.NewReader(""), &stdout, &stderr)
		if code != tc.code || !strings.Contains(stderr.String(), tc.want) {
			t.Errorf("%v: exit %d, stderr %q", tc.args, code, stderr.String())
		}
	}
}
