package proxy

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/p4u/claude-proxy/internal/creds"
	"github.com/p4u/claude-proxy/internal/pool"
	"github.com/p4u/claude-proxy/internal/provider"
	"github.com/p4u/claude-proxy/internal/sessionbind"
	"github.com/p4u/claude-proxy/internal/store"
)

// orUpstream is a fake openrouter.ai. The handler's transport sends every
// request for https://openrouter.ai to it, so a passing test also proves the
// proxy addressed the fixed endpoint.
type orUpstream struct {
	mu   sync.Mutex
	reqs []orRequest
}

type orRequest struct {
	URL, Auth, Model string
	Body             map[string]any
}

func (u *orUpstream) requests() []orRequest {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]orRequest(nil), u.reqs...)
}

type orTransport struct {
	target *url.URL
	up     *orUpstream
}

func (t *orTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Host != "openrouter.ai" || req.URL.Scheme != "https" {
		return nil, fmt.Errorf("request left openrouter.ai: %s", req.URL)
	}
	var body map[string]any
	if req.Body != nil {
		raw, _ := io.ReadAll(req.Body)
		_ = json.Unmarshal(raw, &body)
		req.Body = io.NopCloser(strings.NewReader(string(raw)))
	}
	model, _ := body["model"].(string)
	t.up.mu.Lock()
	t.up.reqs = append(t.up.reqs, orRequest{URL: req.URL.String(), Auth: req.Header.Get("Authorization"), Model: model, Body: body})
	t.up.mu.Unlock()
	out := req.Clone(req.Context())
	out.URL.Scheme, out.URL.Host, out.Host = t.target.Scheme, t.target.Host, t.target.Host
	return http.DefaultTransport.RoundTrip(out)
}

// orSetup builds a handler whose OpenRouter traffic reaches upstream.
func orSetup(t *testing.T, upstream http.HandlerFunc) (*Handler, *store.DB, *orUpstream) {
	t.Helper()
	srv := httptest.NewServer(upstream)
	t.Cleanup(srv.Close)
	db, err := store.Open(filepath.Join(t.TempDir(), "or.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	h := New(db, pool.New(db), creds.NewRefresher(db), slog.New(slog.NewTextHandler(io.Discard, nil)))
	target, _ := url.Parse(srv.URL)
	up := &orUpstream{}
	h.client = &http.Client{Transport: &orTransport{target: target, up: up}}
	return h, db, up
}

func orKey(t *testing.T, db *store.DB, key string, models ...creds.Model) *creds.Credential {
	t.Helper()
	c, err := creds.InsertKeyWithModels(context.Background(), db, provider.OpenRouter, key, key, models, 1)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

var (
	orKimi = creds.Model{ID: "moonshotai/kimi-k2", DisplayName: "MoonshotAI: Kimi K2", ContextWindow: 262144, MaxOutput: 65536}
	orOpus = creds.Model{ID: "anthropic/claude-opus-4.5", DisplayName: "Anthropic: Claude Opus 4.5", ContextWindow: 1000000, MaxOutput: 64000}
	orX    = creds.Model{ID: "x", DisplayName: "X", ContextWindow: 128000}
)

func serveORMessage(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprint(w, `{"id":"msg_1","type":"message","role":"assistant","model":"x","content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":3,"output_tokens":2}}`)
}

func serveORChat(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprint(w, `{"id":"c1","object":"chat.completion","model":"moonshotai/kimi-k2","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":2}}`)
}

func orPost(h *Handler, path, body string, header map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range header {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

type catalogueRow struct {
	ID             string `json:"id"`
	DisplayName    string `json:"display_name"`
	MaxInputTokens int64  `json:"max_input_tokens"`
	MaxTokens      int64  `json:"max_tokens"`
}

func catalogueRows(t *testing.T, h *Handler) map[string]catalogueRow {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/models", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("models = %d %s", w.Code, w.Body.String())
	}
	var env struct {
		Data []catalogueRow `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	out := map[string]catalogueRow{}
	for _, r := range env.Data {
		out[r.ID] = r
	}
	return out
}

// AC4: the union of the selections on usable keys is advertised as
// claude-or-<id> with OpenRouter's name, window and max output, plus a [1m]
// row for 1M windows; a disabled key's models disappear. No upstream call.
func TestOpenRouterCatalogue(t *testing.T) {
	h, db, up := orSetup(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("catalogue reached upstream: %s", r.URL)
	})
	orKey(t, db, "sk-or-v1-a", orKimi, orOpus)
	orKey(t, db, "sk-or-v1-b", creds.Model{ID: "Moonshotai/Kimi-K2", DisplayName: "dup"}, creds.Model{ID: "x/y:free", DisplayName: "Y", ContextWindow: 128000})
	off := orKey(t, db, "sk-or-v1-c", creds.Model{ID: "only/disabled", DisplayName: "D"})
	if err := creds.SetStatus(context.Background(), db, off.ID, creds.StatusDisabled); err != nil {
		t.Fatal(err)
	}

	got := catalogueRows(t, h)
	want := map[string]catalogueRow{
		"claude-or-moonshotai/kimi-k2":            {DisplayName: "MoonshotAI: Kimi K2 (OpenRouter)", MaxInputTokens: 262144, MaxTokens: 65536},
		"claude-or-anthropic/claude-opus-4.5[1m]": {DisplayName: "Anthropic: Claude Opus 4.5 (1M context) (OpenRouter)", MaxInputTokens: 1000000, MaxTokens: 64000},
		"claude-or-anthropic/claude-opus-4.5":     {DisplayName: "Anthropic: Claude Opus 4.5 (OpenRouter)", MaxInputTokens: 1000000, MaxTokens: 64000},
		"claude-or-x/y:free":                      {DisplayName: "Y (OpenRouter)", MaxInputTokens: 128000},
	}
	if len(got) != len(want) {
		t.Fatalf("advertised %v", got)
	}
	for id, w := range want {
		w.ID = id
		if got[id] != w {
			t.Errorf("%s = %+v, want %+v", id, got[id], w)
		}
	}
	if n := len(up.requests()); n != 0 {
		t.Fatalf("%d upstream requests", n)
	}
}

// AC4: OpenRouter IDs contain "/", so only a registry provider ID before the
// first "/" selects the <provider>/<model> form; anything else falls through
// to the custom-host and alias lookups.
func TestOpenAIRouteOpenRouter(t *testing.T) {
	list := []*creds.Credential{{ID: "c1", Provider: provider.CustomOpenAI, Models: []creds.Model{{ID: "org/Model"}}}}
	for _, tc := range []struct {
		model, wantProv, wantWire string
		ok                        bool
	}{
		{"openrouter/moonshotai/kimi-k2", "openrouter", "moonshotai/kimi-k2", true},
		{"claude-or-moonshotai/kimi-k2", "openrouter", "moonshotai/kimi-k2", true},
		{"openrouter/openrouter/auto", "openrouter", "openrouter/auto", true},
		{"openrouter/x:free", "openrouter", "x:free", true},
		{"OpenRouter/x", "openrouter", "x", true},
		{"claude-openai-org/model", "custom_openai", "org/Model", true},
		{"custom_openai/org/model", "custom_openai", "org/Model", true},
		{"anthropic/claude-x", "", "", false},
		{"glm/glm-4.7", "", "", false},
		{"vendor/model", "", "", false},
		{"openrouter/", "", "", false},
	} {
		p, wire, _, ok := openAIRoute(list, tc.model)
		if ok != tc.ok || string(p) != tc.wantProv || wire != tc.wantWire {
			t.Errorf("openAIRoute(%q) = %q %q %v, want %q %q %v", tc.model, p, wire, ok, tc.wantProv, tc.wantWire, tc.ok)
		}
	}
}

// AC4: /openai/v1/models lists the selection as openrouter/<id>, once each.
func TestOpenRouterOpenAIModels(t *testing.T) {
	h, db, _ := orSetup(t, serveORMessage)
	orKey(t, db, "sk-or-v1-a", orKimi, orOpus)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, OpenAIBasePath+"/models", nil))
	var env struct {
		Data []struct {
			ID            string `json:"id"`
			OwnedBy       string `json:"owned_by"`
			Name          string `json:"name"`
			ContextLength int64  `json:"context_length"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("%v: %s", err, w.Body.String())
	}
	if len(env.Data) != 2 || env.Data[0].ID != "openrouter/anthropic/claude-opus-4.5" || env.Data[1].ID != "openrouter/moonshotai/kimi-k2" ||
		env.Data[1].OwnedBy != "openrouter" || env.Data[1].ContextLength != 262144 || env.Data[1].Name != "MoonshotAI: Kimi K2 (OpenRouter)" {
		t.Fatalf("models = %s", w.Body.String())
	}
}

// AC4: Messages and Chat Completions reach https://openrouter.ai/api with the
// key as a Bearer token and the native model name.
func TestOpenRouterForwarding(t *testing.T) {
	h, db, up := orSetup(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/chat/completions") {
			serveORChat(w, r)
			return
		}
		serveORMessage(w, r)
	})
	orKey(t, db, "sk-or-v1-a", orX, orKimi)

	w := orPost(h, "/v1/messages", `{"model":"claude-or-x","max_tokens":8,"messages":[{"role":"user","content":"hi"}]}`,
		map[string]string{"X-Api-Key": "client-key"})
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"model":"claude-or-x"`) {
		t.Fatalf("messages = %d %s", w.Code, w.Body.String())
	}
	w = orPost(h, OpenAIBasePath+"/chat/completions", `{"model":"openrouter/moonshotai/kimi-k2","messages":[{"role":"user","content":"hi"}]}`, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("chat = %d %s", w.Code, w.Body.String())
	}
	reqs := up.requests()
	if len(reqs) != 2 {
		t.Fatalf("upstream requests = %+v", reqs)
	}
	if reqs[0].URL != "https://openrouter.ai/api/v1/messages" || reqs[0].Auth != "Bearer sk-or-v1-a" || reqs[0].Model != "x" {
		t.Errorf("messages upstream = %+v", reqs[0])
	}
	if reqs[1].URL != "https://openrouter.ai/api/v1/chat/completions" || reqs[1].Auth != "Bearer sk-or-v1-a" || reqs[1].Model != "moonshotai/kimi-k2" {
		t.Errorf("chat upstream = %+v", reqs[1])
	}
}

// AC10: an SSE comment before message_start passes through, the client sees
// its own model name, and request_log keeps the native model, the token
// counts and the provider-scoped conversation ID.
func TestOpenRouterStreamingMessages(t *testing.T) {
	h, db, _ := orSetup(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, ": OPENROUTER PROCESSING\n\n"+
			"event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"m1\",\"type\":\"message\",\"role\":\"assistant\",\"model\":\"x\",\"content\":[],\"usage\":{\"input_tokens\":11,\"output_tokens\":1,\"cache_creation_input_tokens\":5,\"cache_read_input_tokens\":7}}}\n\n"+
			"event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n"+
			"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"hi\"}}\n\n"+
			"event: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\n"+
			"event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":4}}\n\n"+
			"event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
	})
	orKey(t, db, "sk-or-v1-a", orX)
	w := orPost(h, "/v1/messages", `{"model":"claude-or-x","stream":true,"max_tokens":8,"messages":[{"role":"user","content":"hi"}]}`,
		map[string]string{"X-Router-Conversation-ID": "conv-1"})
	body := w.Body.String()
	if w.Code != http.StatusOK || !strings.HasPrefix(body, ": OPENROUTER PROCESSING\n\n") ||
		!strings.Contains(body, `"model":"claude-or-x"`) || strings.Contains(body, `"model":"x"`) {
		t.Fatalf("stream = %d %q", w.Code, body)
	}
	var model, conv string
	var in, out, cc, cr int64
	if err := db.QueryRow(`SELECT model, conv_id, input_tokens, output_tokens, cache_creation_tokens, cache_read_tokens FROM request_log`).
		Scan(&model, &conv, &in, &out, &cc, &cr); err != nil {
		t.Fatal(err)
	}
	if model != "x" || conv != "openrouter:conv-1" || in != 11 || out != 4 || cc != 5 || cr != 7 {
		t.Fatalf("request_log = %s %s %d %d %d %d", model, conv, in, out, cc, cr)
	}
}

// AC10: a streamed Chat Completions request asks for usage and is metered.
func TestOpenRouterStreamingChatMetered(t *testing.T) {
	h, db, up := orSetup(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, ": OPENROUTER PROCESSING\n\n"+
			"data: {\"id\":\"c1\",\"model\":\"moonshotai/kimi-k2\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"hi\"}}]}\n\n"+
			"data: {\"id\":\"c1\",\"model\":\"moonshotai/kimi-k2\",\"choices\":[],\"usage\":{\"prompt_tokens\":9,\"completion_tokens\":3,\"prompt_tokens_details\":{\"cached_tokens\":4}}}\n\n"+
			"data: [DONE]\n\n")
	})
	orKey(t, db, "sk-or-v1-a", orKimi)
	w := orPost(h, OpenAIBasePath+"/chat/completions", `{"model":"openrouter/moonshotai/kimi-k2","stream":true,"messages":[{"role":"user","content":"hi"}]}`, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("chat = %d %s", w.Code, w.Body.String())
	}
	opts, _ := up.requests()[0].Body["stream_options"].(map[string]any)
	if opts["include_usage"] != true {
		t.Fatalf("stream_options = %v", up.requests()[0].Body["stream_options"])
	}
	var in, out, cr int64
	if err := db.QueryRow(`SELECT input_tokens, output_tokens, cache_read_tokens FROM request_log`).Scan(&in, &out, &cr); err != nil {
		t.Fatal(err)
	}
	if in != 5 || out != 3 || cr != 4 {
		t.Fatalf("request_log tokens = %d %d %d", in, out, cr)
	}
}

// AC10: the haiku shortcut belongs to Anthropic. An OpenRouter haiku request
// is a main request, so it records the session binding.
func TestOpenRouterHaikuIsNotObserveOnly(t *testing.T) {
	h, db, _ := orSetup(t, serveORMessage)
	orKey(t, db, "sk-or-v1-a", creds.Model{ID: "anthropic/claude-haiku-4.5", DisplayName: "Haiku"})
	w := orPost(h, "/v1/messages", `{"model":"claude-or-anthropic/claude-haiku-4.5","max_tokens":8,"messages":[{"role":"user","content":"hi"}]}`,
		map[string]string{sessionbind.Header: "session-0001"})
	if w.Code != http.StatusOK {
		t.Fatalf("haiku = %d %s", w.Code, w.Body.String())
	}
	if h.Sessions.Len() != 1 {
		t.Fatal("an OpenRouter haiku request was treated as observe-only")
	}
}

// AC11: a custom host pointing at openrouter.ai keeps its own claude-<id>
// alias and key after an OpenRouter credential is added.
func TestCustomOpenRouterHostStillRoutes(t *testing.T) {
	h, db, up := orSetup(t, serveORMessage)
	if _, err := creds.InsertCustomKey(context.Background(), db, "or-custom", "sk-or-v1-custom", "https://openrouter.ai/api",
		[]creds.Model{{ID: "anthropic/claude-x"}}, 1); err != nil {
		t.Fatal(err)
	}
	orKey(t, db, "sk-or-v1-new", creds.Model{ID: "anthropic/claude-x", DisplayName: "X"})
	for _, model := range []string{"claude-anthropic/claude-x", "claude-or-anthropic/claude-x"} {
		if w := orPost(h, "/v1/messages", `{"model":"`+model+`","max_tokens":8,"messages":[{"role":"user","content":"hi"}]}`, nil); w.Code != http.StatusOK {
			t.Fatalf("%s = %d %s", model, w.Code, w.Body.String())
		}
	}
	reqs := up.requests()
	if len(reqs) != 2 || reqs[0].Auth != "Bearer sk-or-v1-custom" || reqs[0].Model != "anthropic/claude-x" ||
		reqs[1].Auth != "Bearer sk-or-v1-new" || reqs[1].Model != "anthropic/claude-x" {
		t.Fatalf("upstream = %+v", reqs)
	}
}
