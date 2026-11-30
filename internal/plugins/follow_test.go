package plugins

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// fakeGitHub serves the commits API and raw files of one repo whose branch
// head and file contents the test changes.
type fakeGitHub struct {
	mu      sync.Mutex
	head    string
	files   map[string]string // commit -> manifest
	failAPI bool
	onRaw   func() // run once, unlocked, before serving a raw file
}

func (g *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	hook := g.onRaw
	if hook != nil && strings.HasPrefix(r.URL.Path, "/vocdoni/skills/") {
		g.onRaw = nil
		g.mu.Unlock()
		hook()
		g.mu.Lock()
	}
	defer g.mu.Unlock()
	switch {
	case r.URL.Path == "/repos/vocdoni/skills/commits/main":
		if g.failAPI || r.Header.Get("Accept") != "application/vnd.github.sha" {
			http.Error(w, "nope", http.StatusForbidden)
			return
		}
		io.WriteString(w, g.head)
	case strings.HasPrefix(r.URL.Path, "/vocdoni/skills/"):
		rest := strings.TrimPrefix(r.URL.Path, "/vocdoni/skills/")
		commit, path, _ := strings.Cut(rest, "/")
		body, ok := g.files[commit]
		if !ok || path != "manifests/team.toml" {
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, body)
	default:
		http.NotFound(w, r)
	}
}

func (g *fakeGitHub) push(commit, body string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.head = commit
	g.files[commit] = body
}

func shaOf(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

const followURL = "https://github.com/vocdoni/skills/blob/main/manifests/team.toml"

func TestFollowRepinsOnChange(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	gh := &fakeGitHub{files: map[string]string{}}
	srv := httptest.NewTLSServer(gh)
	defer srv.Close()
	r := &Resolver{Client: srv.Client(), APIBase: srv.URL, RawBase: srv.URL}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	c1, c2 := strings.Repeat("a", 40), strings.Repeat("b", 40)
	gh.push(c1, "version = 1\n")
	m, err := Follow(ctx, db, r, "team", followURL, "")
	if err != nil {
		t.Fatal(err)
	}
	if m.Version != c1[:12] || m.BundleSHA256 != shaOf("version = 1\n") ||
		m.BundleURL != srv.URL+"/vocdoni/skills/"+c1+"/manifests/team.toml" {
		t.Fatalf("first pin = %+v", m)
	}

	// Unchanged head: nothing moves.
	Refresh(ctx, db, r, log)
	if p, _ := Get(ctx, db, "team"); p.BundleSHA256 != m.BundleSHA256 || p.Follow != followURL {
		t.Fatalf("unchanged refresh moved the pin: %+v", p)
	}

	// A push re-pins to the new commit.
	gh.push(c2, "version = 2\n")
	Refresh(ctx, db, r, log)
	p, _ := Get(ctx, db, "team")
	if p.Version != c2[:12] || p.BundleSHA256 != shaOf("version = 2\n") || !strings.Contains(p.BundleURL, c2) {
		t.Fatalf("after push = %+v", p.Meta)
	}

	// GitHub failing keeps the last pin.
	gh.mu.Lock()
	gh.failAPI = true
	gh.mu.Unlock()
	gh.push(strings.Repeat("c", 40), "version = 3\n")
	Refresh(ctx, db, r, log)
	if q, _ := Get(ctx, db, "team"); q.BundleSHA256 != p.BundleSHA256 {
		t.Fatalf("a failed resolve changed the pin: %+v", q.Meta)
	}
	gh.mu.Lock()
	gh.failAPI = false
	gh.mu.Unlock()

	// A manual pin stops following, and the follower leaves it alone.
	manual := goodMeta()
	if err := Set(ctx, db, "team", manual); err != nil {
		t.Fatal(err)
	}
	Refresh(ctx, db, r, log)
	if q, _ := Get(ctx, db, "team"); q.Follow != "" || q.BundleSHA256 != manual.BundleSHA256 {
		t.Fatalf("manual pin overridden: %+v", q.Meta)
	}
}

func TestFollowValidation(t *testing.T) {
	for _, bad := range []string{
		"http://github.com/vocdoni/skills/blob/main/a.toml",
		"https://github.com/vocdoni/skills/tree/main/a.toml",
		"https://github.com/vocdoni/skills/blob/main/../a.toml",
		"https://github.com/vocdoni/skills/blob/main/a.toml?x=1",
		"https://gitlab.com/vocdoni/skills/blob/main/a.toml",
		"https://github.com/vocdoni/skills/blob/main/",
	} {
		m := goodMeta()
		m.Follow = bad
		if err := m.Validate(); err == nil {
			t.Errorf("follow %q accepted", bad)
		}
	}
	m := goodMeta()
	m.Follow = followURL
	if err := m.Validate(); err != nil {
		t.Errorf("good follow refused: %v", err)
	}
}

// A re-follow that lands while a refresh is fetching wins over that refresh.
func TestRefreshLosesToConcurrentFollow(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	gh := &fakeGitHub{files: map[string]string{}}
	srv := httptest.NewTLSServer(gh)
	defer srv.Close()
	r := &Resolver{Client: srv.Client(), APIBase: srv.URL, RawBase: srv.URL}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	c0, c1, c2 := strings.Repeat("a", 40), strings.Repeat("b", 40), strings.Repeat("c", 40)
	gh.push(c0, "v0\n")
	if _, err := Follow(ctx, db, r, "team", followURL, ""); err != nil {
		t.Fatal(err)
	}
	gh.push(c1, "v1\n")
	gh.mu.Lock()
	gh.onRaw = func() { // the refresh has resolved c1; the branch moves on and an admin re-follows
		gh.push(c2, "v2\n")
		if _, err := Follow(ctx, db, r, "team", followURL, ""); err != nil {
			t.Error(err)
		}
	}
	gh.mu.Unlock()
	Refresh(ctx, db, r, log)
	if p, _ := Get(ctx, db, "team"); p.BundleSHA256 != shaOf("v2\n") {
		t.Fatalf("refresh overwrote the newer pin: %+v", p.Meta)
	}
}
