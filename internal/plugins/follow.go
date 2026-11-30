package plugins

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/p4u/claude-proxy/internal/store"
)

// FollowInterval is how often the follower checks every followed branch.
// ponytail: unauthenticated GitHub API (60 req/h per IP) is one call per
// plugin per tick; add a token if many plugins follow.
const FollowInterval = 5 * time.Minute

// maxManifestBytes matches claudio's manifest cap (plugins::manifest::MAX_BYTES).
const maxManifestBytes = 256 << 10

// A GitHub file URL: https://github.com/OWNER/REPO/blob/REF/PATH. REF has no
// slash, so a branch like feat/x cannot be followed.
var followRE = regexp.MustCompile(`^https://github\.com/([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+)/blob/([A-Za-z0-9_.-]+)/([A-Za-z0-9_./-]+)$`)

var commitRE = regexp.MustCompile(`^[0-9a-f]{40}$`)

type followSrc struct{ owner, repo, ref, path string }

func parseFollow(s string) (followSrc, error) {
	m := followRE.FindStringSubmatch(s)
	if len(s) > maxURLLen || m == nil || strings.Contains(m[4], "..") || strings.Contains(m[4], "//") {
		return followSrc{}, invalid("follow must be https://github.com/OWNER/REPO/blob/BRANCH/PATH (branch without '/')")
	}
	return followSrc{m[1], m[2], m[3], m[4]}, nil
}

// Resolver turns a followed GitHub file into a pin. The bases are fields so
// tests can point them at a local server.
type Resolver struct {
	Client  *http.Client
	APIBase string // https://api.github.com
	RawBase string // https://raw.githubusercontent.com
}

// NewResolver returns a Resolver for the real GitHub.
func NewResolver() *Resolver {
	return &Resolver{
		Client:  &http.Client{Timeout: 30 * time.Second},
		APIBase: "https://api.github.com",
		RawBase: "https://raw.githubusercontent.com",
	}
}

// Resolve returns the pin of the branch's head: the file's raw URL at that
// commit (immutable, so claudio's download always matches the hash) and its
// SHA-256. The version is the commit's first 12 hex digits.
func (r *Resolver) Resolve(ctx context.Context, follow string) (Meta, error) {
	src, err := parseFollow(follow)
	if err != nil {
		return Meta{}, err
	}
	body, err := r.get(ctx, fmt.Sprintf("%s/repos/%s/%s/commits/%s", r.APIBase, src.owner, src.repo, src.ref),
		"application/vnd.github.sha", 128)
	if err != nil {
		return Meta{}, fmt.Errorf("resolve %s: %w", src.ref, err)
	}
	commit := strings.TrimSpace(string(body))
	if !commitRE.MatchString(commit) {
		return Meta{}, fmt.Errorf("resolve %s: unexpected commit %q", src.ref, commit)
	}
	url := fmt.Sprintf("%s/%s/%s/%s/%s", r.RawBase, src.owner, src.repo, commit, src.path)
	manifest, err := r.get(ctx, url, "", maxManifestBytes)
	if err != nil {
		return Meta{}, fmt.Errorf("fetch %s: %w", src.path, err)
	}
	sum := sha256.Sum256(manifest)
	return Meta{Version: commit[:12], BundleURL: url, BundleSHA256: hex.EncodeToString(sum[:]), Follow: follow}, nil
}

func (r *Resolver) get(ctx context.Context, url, accept string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	resp, err := r.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %d", url, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > limit {
		return nil, fmt.Errorf("%s: over %d bytes", url, limit)
	}
	return body, nil
}

// Follow resolves a GitHub file now and stores the plugin as following it,
// keeping its installed id when installedID is "".
func Follow(ctx context.Context, db *store.DB, r *Resolver, name, follow, installedID string) (Meta, error) {
	if err := ValidateName(name); err != nil {
		return Meta{}, err
	}
	m, err := r.Resolve(ctx, follow)
	if err != nil {
		return Meta{}, err
	}
	m.InstalledID = installedID
	if installedID == "" {
		if p, err := Get(ctx, db, name); err == nil {
			m.InstalledID = p.InstalledID
		}
	}
	return m, Set(ctx, db, name, m)
}

// Refresh re-pins every following plugin whose file changed. A plugin whose
// branch cannot be resolved keeps its last pin; the error is only logged.
func Refresh(ctx context.Context, db *store.DB, r *Resolver, log *slog.Logger) {
	all, err := List(ctx, db)
	if err != nil {
		log.Warn("plugin follow: list failed", "err", err)
		return
	}
	for _, p := range all {
		if p.Follow == "" {
			continue
		}
		m, err := r.Resolve(ctx, p.Follow)
		if err != nil {
			log.Warn("plugin follow: resolve failed, keeping the last pin", "plugin", p.Name, "err", err)
			continue
		}
		if m.BundleSHA256 == p.BundleSHA256 {
			continue
		}
		// Only over the pin this refresh started from: an admin's manual pin or
		// re-follow in between wins.
		res, err := db.ExecContext(ctx, `
			UPDATE plugins SET version=?, bundle_url=?, bundle_sha256=?, updated_at=?
			WHERE name=? AND follow=? AND bundle_sha256=?`,
			m.Version, m.BundleURL, m.BundleSHA256, time.Now().Unix(), p.Name, p.Follow, p.BundleSHA256)
		if err := affected(res, err); err != nil {
			log.Warn("plugin follow: update skipped", "plugin", p.Name, "err", err)
			continue
		}
		log.Info("plugin follow: re-pinned", "plugin", p.Name, "version", m.Version, "sha256", m.BundleSHA256[:12])
	}
}

// FollowLoop runs Refresh now and every FollowInterval until ctx ends.
func FollowLoop(ctx context.Context, db *store.DB, r *Resolver, log *slog.Logger) {
	t := time.NewTicker(FollowInterval)
	defer t.Stop()
	for {
		Refresh(ctx, db, r, log)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
