package netproxy

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ReleaseIndexName is the signed index of the release files, one of the site's
// files (siteFileURLs).
const ReleaseIndexName = "release-index.json"

// ReleasePublicKey checks everything MyDouyin signs: the desktop's updates
// (updates.publicKey in mygo.json), the release index and Hongguo's playback
// config.
const ReleasePublicKey = "B7L0fiMl3NgA3GUVbRP8BQpLcQ2dQRgQYgwPjEd2164="

const (
	releaseIndexKind       = "mydouyin-release-index" // the key signs other documents too
	releaseIndexMaxBytes   = 64 << 10
	releaseIndexTTL        = 10 * time.Minute
	releaseIndexRetry      = time.Minute            // after none could be read
	releaseIndexBudget     = 5 * time.Second        // for all its sources together
	releaseIndexOwnStagger = 600 * time.Millisecond // before CDN and relayed mirrors join
	releaseIndexGrace      = 500 * time.Millisecond // for a newer one, once there is one
)

// ReleaseIndex tells the installed apps where the release files are and what
// the manifests among them hold, so that a mirror can be replaced without a
// release and one that is not ours cannot alter what it passes on.
type ReleaseIndex struct {
	Kind    string            `json:"kind"`
	Serial  int64             `json:"serial"`          // when it was signed, in Unix seconds; the highest is the newest
	Mirrors []string          `json:"mirrors"`         // prefixes put before a GitHub URL
	Bases   []string          `json:"bases,omitempty"` // URLs with the release files right under them, as releaseHost has
	Files   map[string]string `json:"files"`           // SHA-256 of each manifest, by releaseFile.name
}

type signedDocument struct {
	Payload   []byte `json:"payload"`
	Signature []byte `json:"signature"`
}

// Sign returns the index as OpenReleaseIndex reads it.
func (x ReleaseIndex) Sign(key ed25519.PrivateKey) ([]byte, error) {
	x.Kind = releaseIndexKind
	if err := x.validate(); err != nil {
		return nil, err
	}
	payload, err := json.Marshal(x)
	if err != nil {
		return nil, err
	}
	out, err := json.MarshalIndent(signedDocument{payload, ed25519.Sign(key, payload)}, "", "  ")
	return append(out, '\n'), err
}

// OpenReleaseIndex reads a signed index and refuses one not signed with the
// key of pub, ReleasePublicKey outside tests.
func OpenReleaseIndex(raw []byte, pub string) (ReleaseIndex, error) {
	key, err := base64.StdEncoding.DecodeString(pub)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return ReleaseIndex{}, errors.New("release index: invalid public key")
	}
	var doc signedDocument
	if err := json.Unmarshal(raw, &doc); err != nil {
		return ReleaseIndex{}, fmt.Errorf("release index: %w", err)
	}
	if !ed25519.Verify(key, doc.Payload, doc.Signature) {
		return ReleaseIndex{}, errors.New("release index: invalid signature")
	}
	var x ReleaseIndex
	if err := json.Unmarshal(doc.Payload, &x); err != nil {
		return ReleaseIndex{}, fmt.Errorf("release index: %w", err)
	}
	return x, x.validate()
}

func (x ReleaseIndex) validate() error {
	if x.Kind != releaseIndexKind {
		return fmt.Errorf("release index: is a %q", x.Kind)
	}
	if x.Serial <= 0 {
		return errors.New("release index: no serial")
	}
	for _, m := range append(append([]string{}, x.Mirrors...), x.Bases...) {
		if u, err := url.Parse(m); err != nil || u.Scheme != "https" || u.Host == "" || !strings.HasSuffix(m, "/") {
			return fmt.Errorf("release index: bad mirror %q", m)
		}
	}
	for name, sum := range x.Files {
		if b, err := hex.DecodeString(sum); err != nil || len(b) != sha256.Size {
			return fmt.Errorf("release index: bad SHA-256 of %s", name)
		}
	}
	return nil
}

// siteFileURLs are the places that serve a file of docs/mydouyin: our own, on
// three unrelated hosts, and the GitHub mirrors, which can serve a changed
// one. What is read from them has to be signed.
func siteFileURLs(name string) (own, relayed []string) {
	const repo = "margbug01/MyDouyin"
	own = []string{
		"https://" + releaseHost + releasePath + name,
		"https://margbug01.github.io/MyDouyin" + releasePath + name,
		"https://cdn.jsdelivr.net/gh/" + repo + "@main/docs" + releasePath + name,
	}
	for _, prefix := range defaultGitHubProxyMirrors {
		relayed = append(relayed, prefix+"https://raw.githubusercontent.com/"+repo+"/main/docs"+releasePath+name)
	}
	return own, relayed
}

// Race runs try for 0 to n-1 until one succeeds and returns what it got. The
// next starts when the last one fails or has taken stagger; the others are
// canceled then. The error is of the last to fail.
func Race[T any](ctx context.Context, n int, stagger time.Duration, try func(ctx context.Context, i int) (T, error)) (T, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type result struct {
		v   T
		err error
	}
	results := make(chan result, n)
	var zero T
	err := errors.New("no sources")
	next, running := 0, 0
	start := func() {
		if next < n {
			i := next
			next++
			running++
			go func() {
				v, err := try(ctx, i)
				results <- result{v, err}
			}()
		}
	}
	start()
	for running > 0 {
		timer := time.NewTimer(stagger)
		select {
		case r := <-results:
			timer.Stop()
			if r.err == nil {
				return r.v, nil
			}
			running--
			err = r.err
			start()
		case <-timer.C:
			start()
		case <-ctx.Done():
			timer.Stop()
			return zero, ctx.Err()
		}
	}
	return zero, err
}

// indexCache is the newest index read so far, asked for again after
// releaseIndexTTL. Once there is one, it stays in use while none can be read.
type indexCache struct {
	key   string                       // OpenReleaseIndex's pub
	x     atomic.Pointer[ReleaseIndex] // read without waiting for a fetch
	mu    sync.Mutex                   // held while one is fetched
	until time.Time
}

// sharedIndex serves every client: whichever read an index, its signature
// makes it good for all.
var sharedIndex = indexCache{key: ReleasePublicKey}

// InvalidateReleaseIndex clears the freshness deadline on sharedIndex so the
// next mirror lookup fetches the newest signed index immediately while keeping
// any previously verified index as an offline fallback.
func InvalidateReleaseIndex() {
	sharedIndex.invalidate()
}

func (c *indexCache) invalidate() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.until = time.Time{}
	c.mu.Unlock()
}

// fresh reports whether releaseIndex answers without asking for one.
func (c *indexCache) fresh(now time.Time) bool {
	if c == nil {
		return true
	}
	if !c.mu.TryLock() { // being read
		return false
	}
	defer c.mu.Unlock()
	return now.Before(c.until)
}

// releaseIndex is nil while no index could be read.
func (m *releaseMirror) releaseIndex(ctx context.Context) *ReleaseIndex {
	c := m.index
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := m.now()
	if now.Before(c.until) {
		return c.x.Load()
	}
	budget := releaseIndexBudget
	if deadline, ok := ctx.Deadline(); ok {
		budget = min(budget, time.Until(deadline)/3)
	}
	fetchCtx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	x, err := m.fetchIndex(fetchCtx)
	if err != nil {
		if ctx.Err() == nil {
			c.until = now.Add(releaseIndexRetry)
		}
		return c.x.Load()
	}
	c.until = now.Add(releaseIndexTTL)
	if old := c.x.Load(); old == nil || x.Serial > old.Serial {
		c.x.Store(&x)
	}
	return c.x.Load()
}

func (m *releaseMirror) fetchIndex(ctx context.Context) (ReleaseIndex, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	own, relayed := siteFileURLs(ReleaseIndexName)
	// Direct site origins (Cloudflare Pages, GitHub Pages) update within
	// seconds; jsDelivr and GitHub reverse proxies can lag behind, so ask
	// direct origins first and let CDN/relayed mirrors join after a short
	// stagger, always picking the highest verified Serial within grace.
	var primary, secondary []string
	for _, u := range own {
		if strings.HasPrefix(u, "https://cdn.jsdelivr.net/") {
			secondary = append(secondary, u)
		} else {
			primary = append(primary, u)
		}
	}
	secondary = append(secondary, relayed...)

	type res struct {
		x       ReleaseIndex
		primary bool
		err     error
	}
	results := make(chan res, len(primary)+len(secondary))
	launch := func(urls []string, isPrimary bool) int {
		for _, u := range urls {
			go func() {
				raw, err := m.readIndex(ctx, u)
				if err != nil {
					results <- res{primary: isPrimary, err: err}
					return
				}
				x, err := OpenReleaseIndex(raw, m.index.key)
				results <- res{x: x, primary: isPrimary, err: err}
			}()
		}
		return len(urls)
	}

	pending := launch(primary, true)
	primaryPending := pending
	secondaryStarted := len(secondary) == 0
	startSecondary := func() {
		if secondaryStarted {
			return
		}
		secondaryStarted = true
		pending += launch(secondary, false)
	}

	var (
		newest    ReleaseIndex
		lastErr   error
		grace     <-chan time.Time
		stagger   <-chan time.Time
		staggerTm *time.Timer
		graceTm   *time.Timer
	)
	if !secondaryStarted {
		staggerTm = time.NewTimer(releaseIndexOwnStagger)
		stagger = staggerTm.C
		defer staggerTm.Stop()
	}
	defer func() {
		if graceTm != nil {
			graceTm.Stop()
		}
	}()

	for pending > 0 || !secondaryStarted {
		select {
		case r := <-results:
			pending--
			if r.primary {
				primaryPending--
			}
			if r.err != nil {
				lastErr = r.err
			} else if r.x.Serial > newest.Serial {
				newest = r.x
			}
			if r.err == nil && grace == nil {
				graceTm = time.NewTimer(releaseIndexGrace)
				grace = graceTm.C
			}
			if primaryPending == 0 {
				if newest.Serial > 0 && !secondaryStarted {
					return newest, nil
				}
				if !secondaryStarted {
					if staggerTm != nil {
						staggerTm.Stop()
						stagger = nil
					}
					startSecondary()
				}
			}
		case <-stagger:
			stagger = nil
			startSecondary()
		case <-grace:
			return newest, nil
		case <-ctx.Done():
			if newest.Serial > 0 {
				return newest, nil
			}
			return ReleaseIndex{}, ctx.Err()
		}
	}
	if newest.Serial > 0 {
		return newest, nil
	}
	if lastErr != nil {
		return ReleaseIndex{}, lastErr
	}
	return ReleaseIndex{}, errors.New("release index: no sources")
}

func (m *releaseMirror) readIndex(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	setNoCacheHeaders(req)
	resp, err := (&http.Client{Transport: m.rt}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, releaseIndexMaxBytes))
}

// ReleaseManifests is where GitHub has each file whose SHA-256 belongs in
// ReleaseIndex.Files.
func ReleaseManifests() map[string]string {
	out := map[string]string{"plugins/index.json": "https://" + pluginsHost + pluginsPath + "index.json"}
	for _, name := range []string{
		"update-darwin-arm64.json", "update-darwin-amd64.json", "update-windows-amd64.json", "update-windows-arm64.json",
		"update-linux-amd64.json", "mobile-latest.json", "companion-latest.json", "SHA256SUMS", "tvbox-engine.json",
	} {
		out[name] = githubMirror(&url.URL{Host: releaseHost, Path: releasePath + name}).String()
	}
	return out
}

// ReleaseIndexURLs are the places apps read the index from.
func ReleaseIndexURLs() []string {
	own, relayed := siteFileURLs(ReleaseIndexName)
	return append(own, relayed...)
}

// DefaultMirrors are the mirrors of an app that has read no index.
func DefaultMirrors() []string { return slices.Clone(defaultGitHubProxyMirrors) }
