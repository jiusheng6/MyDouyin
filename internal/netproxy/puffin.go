package netproxy

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"
)

// Puffin's own release files are served directly from GitHub Releases
// (jiusheng6/MyDouyin) without an upstream fallback.
// Legacy /mydouyin/<own-asset> URLs are rewritten directly in a
// single request to jiusheng6/MyDouyin GitHub Releases.
//
// Third-party TVBox engine packages (tvbox-engine*) keep their existing
// mydouyin.pages.dev primary + margbug01/xiugou-tv GitHub fallback. Other
// third-party resources (plugins/index.json, hg-playback.json) pass through
// unchanged.
const (
	githubHost           = "github.com"
	PuffinGitHubRepo     = "jiusheng6/MyDouyin"
	PuffinHome           = "https://github.com/" + PuffinGitHubRepo
	PuffinReleases       = PuffinHome + "/releases/"
	MobileReleaseBase    = PuffinReleases + "download/mobile-latest/"
	CompanionReleaseBase = PuffinReleases + "download/companion-latest/"
	puffinReleasesPrefix = "/" + PuffinGitHubRepo + "/releases/"
	primaryHeaderTimeout = 5 * time.Second
	primaryCooldown      = time.Minute
)

type releaseRule struct {
	prefix, repo, tag string
	exact             bool
}

// ownReleaseRewrites maps legacy /mydouyin/<name> Puffin assets
// directly to jiusheng6/MyDouyin GitHub Releases in a single request. Specific
// mobile and companion prefixes must appear before the generic "mydouyin-"
// desktop prefix so rolling tags (--latest=false) never collide with desktop's
// releases/latest.
var ownReleaseRewrites = []releaseRule{
	{"mobile-latest.json", PuffinGitHubRepo, "mobile-latest", true},
	{"sidestore-source.json", PuffinGitHubRepo, "mobile-latest", true},
	{"mydouyin-tv-", PuffinGitHubRepo, "mobile-latest", false},
	{"mydouyin-ios-", PuffinGitHubRepo, "mobile-latest", false},
	{"companion-latest.json", PuffinGitHubRepo, "companion-latest", true},
	{"mydouyin-companion-", PuffinGitHubRepo, "companion-latest", false},
	{"install.sh", PuffinGitHubRepo, "", true},
	{"install.ps1", PuffinGitHubRepo, "", true},
	{"update-", PuffinGitHubRepo, "", false},
	{"mydouyin_", PuffinGitHubRepo, "", false},
	{"mydouyin-", PuffinGitHubRepo, "", false},
	{"SHA256SUMS", PuffinGitHubRepo, "", false},
}

// thirdPartyMirrors keeps primary + GitHub fallback for third-party resources
// such as the TVBox JVM engine.
var thirdPartyMirrors = []releaseRule{
	{"tvbox-engine", "margbug01/xiugou-tv", "", false},
}

// WithReleaseMirror wraps rt so Puffin's own release requests hit
// jiusheng6/MyDouyin GitHub Releases directly (with cache-bypass headers on
// mutable manifests and no upstream fallback), while third-party tvbox-engine*
// assets retain mydouyin.pages.dev primary + GitHub fallback.
func WithReleaseMirror(rt http.RoundTripper) http.RoundTripper {
	plugins := newReleaseMirror(rt)
	plugins.index = &sharedIndex
	return &puffinTransport{rt: rt, plugins: plugins}
}

type puffinTransport struct {
	rt               http.RoundTripper
	skipPrimaryUntil atomic.Int64
	plugins          *releaseMirror
}

func (m *puffinTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method != http.MethodGet || req.Context().Err() != nil {
		return m.rt.RoundTrip(req)
	}

	// Older feeds and cached manifests can still name the original repository.
	// Only migrate release downloads, never unrelated repositories or GitHub pages.
	const legacy = "/margbug01/MyDouyin/releases/"
	if u := req.URL; u.Scheme == "https" && u.Host == githubHost && u.User == nil {
		if path, ok := strings.CutPrefix(u.Path, legacy); ok &&
			(strings.HasPrefix(path, "latest/download/") || strings.HasPrefix(path, "download/")) {
			target := *u
			target.Path, target.RawPath = puffinReleasesPrefix+path, ""
			return m.roundTripTarget(req, &target, isDirectPuffinMutableManifest(&target))
		}
	}

	// Direct requests to Puffin's GitHub Releases: attach no-cache headers on
	// mutable manifests and return 404/timeout/errors directly without fallback.
	if isDirectPuffinRelease(req.URL) {
		if isDirectPuffinMutableManifest(req.URL) {
			r := req.Clone(req.Context())
			setNoCacheHeaders(r)
			return m.rt.RoundTrip(r)
		}
		return m.rt.RoundTrip(req)
	}

	// Legacy /mydouyin/ URLs for Puffin's own assets rewrite in
	// a single request straight to jiusheng6/MyDouyin (never contacting
	// dl.imclawd.tech and never falling back on error).
	if target := matchReleaseRule(req.URL, ownReleaseRewrites); target != nil {
		return m.roundTripTarget(req, target, isDirectPuffinMutableManifest(target))
	}

	// The upstream index is for third-party plugins only. Its signing
	// key and mirror preferences never select a Puffin update.
	if req.URL.Scheme == "https" && req.URL.Host == pluginsHost && strings.HasPrefix(req.URL.Path, pluginsPath) {
		return m.plugins.RoundTrip(req)
	}

	// Third-party mirrored assets (tvbox-engine*) keep primary + fallback.
	alt := matchReleaseRule(req.URL, thirdPartyMirrors)
	if alt == nil {
		return m.rt.RoundTrip(req)
	}
	if time.Now().UnixNano() < m.skipPrimaryUntil.Load() {
		return m.roundTripTarget(req, alt, false)
	}
	timeout := primaryHeaderTimeout
	if deadline, ok := req.Context().Deadline(); ok {
		if half := time.Until(deadline) / 2; half > 0 && half < timeout {
			timeout = half
		}
	}
	primaryCtx, cancelPrimary := context.WithCancel(req.Context())
	timer := time.AfterFunc(timeout, cancelPrimary)
	primaryReq := req.Clone(primaryCtx)
	resp, err := m.rt.RoundTrip(primaryReq)
	timer.Stop()
	if err == nil && primaryCtx.Err() == nil && resp.StatusCode < http.StatusBadRequest {
		resp.Body = &cancelOnCloseBody{ReadCloser: resp.Body, cancel: cancelPrimary}
		return resp, nil
	}
	cancelPrimary()
	if req.Context().Err() != nil {
		return resp, err
	}
	if err != nil || resp.StatusCode >= http.StatusInternalServerError {
		m.skipPrimaryUntil.Store(time.Now().Add(primaryCooldown).UnixNano())
	}
	if resp != nil && resp.Body != nil {
		resp.Body.Close()
	}
	return m.roundTripTarget(req, alt, false)
}

func (m *puffinTransport) roundTripTarget(req *http.Request, target *url.URL, noCache bool) (*http.Response, error) {
	r := req.Clone(req.Context())
	r.URL, r.Host = target, ""
	if noCache {
		setNoCacheHeaders(r)
	}
	return m.rt.RoundTrip(r)
}

func isDirectPuffinRelease(u *url.URL) bool {
	return u.Scheme == "https" && u.Host == githubHost && strings.HasPrefix(u.Path, puffinReleasesPrefix)
}

func isDirectPuffinMutableManifest(u *url.URL) bool {
	if !isDirectPuffinRelease(u) {
		return false
	}
	rest := strings.TrimPrefix(u.Path, puffinReleasesPrefix)
	if name, ok := strings.CutPrefix(rest, "latest/download/"); ok {
		if name == "" || strings.Contains(name, "/") {
			return false
		}
		return name == "SHA256SUMS" ||
			name == "companion-latest.json" ||
			(strings.HasPrefix(name, "update-") && strings.HasSuffix(name, ".json"))
	}
	for _, rolling := range []string{"download/mobile-latest/", "download/companion-latest/"} {
		if name, ok := strings.CutPrefix(rest, rolling); ok {
			if name == "" || strings.Contains(name, "/") {
				return false
			}
			return name == "SHA256SUMS" || strings.HasSuffix(name, ".json")
		}
	}
	return false
}

func matchReleaseRule(u *url.URL, rules []releaseRule) *url.URL {
	if !isReleaseHost(u.Host) || !strings.HasPrefix(u.Path, releasePath) {
		return nil
	}
	name := strings.TrimPrefix(u.Path, releasePath)
	if name == "" || strings.Contains(name, "/") {
		return nil
	}
	for _, r := range rules {
		if r.exact {
			if name != r.prefix {
				continue
			}
		} else if !strings.HasPrefix(name, r.prefix) {
			continue
		}
		path := "/" + r.repo + "/releases/latest/download/" + name
		if r.tag != "" {
			path = "/" + r.repo + "/releases/download/" + r.tag + "/" + name
		}
		return &url.URL{Scheme: "https", Host: githubHost, Path: path}
	}
	return nil
}
