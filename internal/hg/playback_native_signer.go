package hg

import (
	"bytes"
	"cmp"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"douyin/internal/hg/hgsign"
)

const (
	// Per-request signer timeout and overall budget for the native-signed local
	// pass. With client.go's 10s localCtx budget, contextWithNativeReserve leaves
	// roughly the last 4s for these native-signed attempts before client.go's
	// own remoteSDK fallback.
	nativeSignerRequestTimeout   = 3 * time.Second
	nativeLocalPassTimeout       = 8 * time.Second
	nativeLocalReserve           = 4 * time.Second
	nativeSignerResponseMaxBytes = 1 << 20
)

var localPlaybackSignatureHeaders = map[string]bool{
	"x-gorgon": true, "x-medusa": true, "x-helios": true, "x-khronos": true,
	"x-argus": true, "x-ladon": true, "x-perseus": true,
}

type nativePlaybackSigner struct {
	endpoint string
	token    string
	client   *http.Client
}

func nativeFeatureHashEndpoint(signerURL string) string {
	base := strings.TrimRight(strings.TrimSpace(signerURL), "/")
	if strings.HasSuffix(base, "/feature-hash") {
		return base
	}
	return base + "/feature-hash"
}

func (c *Client) nativeSignerEnabled() bool {
	c.mu.RLock()
	enabled := strings.TrimSpace(c.cfg.SignerURL) != ""
	c.mu.RUnlock()
	return enabled
}

// contextWithNativeReserve shortens the pure-Go local pass budget when the
// caller's context has enough room left, reserving nativeLocalReserve for
// native-signed local routes. Short or background contexts are left unchanged.
func contextWithNativeReserve(ctx context.Context) (context.Context, context.CancelFunc) {
	deadline, ok := ctx.Deadline()
	if !ok {
		return ctx, func() {}
	}
	remaining := time.Until(deadline)
	if remaining > 2*nativeLocalReserve {
		return context.WithTimeout(ctx, remaining-nativeLocalReserve)
	}
	return ctx, func() {}
}

func newNativePlaybackSigner(c *Client, signerURL, token string) *nativePlaybackSigner {
	c.mu.RLock()
	baseClient := c.fallbackClient
	direct := c.cfg.Direct
	c.mu.RUnlock()
	if baseClient == nil {
		baseClient = newFallbackHTTPClient(direct)
	}
	hc := *baseClient
	hc.Timeout = nativeSignerRequestTimeout
	return &nativePlaybackSigner{
		endpoint: nativeFeatureHashEndpoint(signerURL),
		token:    strings.TrimSpace(token),
		client:   &hc,
	}
}

// sign calls POST <SignerURL>/feature-hash with {"url","body_hex"}. body must be
// the exact wire bytes (for V5 POSTs, already gzip-compressed). The returned
// map contains all native signature headers, including X-Perseus when emitted.
func (s *nativePlaybackSigner) sign(ctx context.Context, rawURL string, body []byte) (map[string]string, error) {
	var payload bytes.Buffer
	enc := json.NewEncoder(&payload)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(struct {
		URL     string `json:"url"`
		BodyHex string `json:"body_hex"`
	}{URL: rawURL, BodyHex: hex.EncodeToString(body)}); err != nil {
		return nil, err
	}

	reqCtx, cancel := context.WithTimeout(ctx, nativeSignerRequestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, s.endpoint, &payload)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	// Match openhongguo's remote_signer: avoid compressed signer responses.
	req.Header.Set("Accept-Encoding", "identity")
	if s.token != "" {
		// openhongguo-signer expects X-Signer-Token; opendy's SignerServer.java
		// expects Authorization: Bearer <token>. Sending both lets the same
		// local playback path talk to either native signer implementation.
		req.Header.Set("X-Signer-Token", s.token)
		req.Header.Set("Authorization", "Bearer "+s.token)
	}

	resp, err := s.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("native signer: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, nativeSignerResponseMaxBytes))
	if err != nil {
		return nil, fmt.Errorf("native signer read: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &e)
		if e.Error != "" {
			return nil, fmt.Errorf("native signer HTTP %d: %s", resp.StatusCode, e.Error)
		}
		return nil, fmt.Errorf("native signer HTTP %d", resp.StatusCode)
	}

	var env struct {
		Headers map[string]string `json:"headers"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("native signer bad JSON: %w", err)
	}
	headers := env.Headers
	if len(headers) == 0 {
		// Some native signer wrappers return the header map directly.
		var flat map[string]string
		if json.Unmarshal(raw, &flat) == nil && len(flat) > 0 {
			headers = flat
		}
	}
	if headerValueFold(headers, "x-medusa") == "" {
		return nil, errors.New("native signer returned no X-Medusa")
	}
	return headers, nil
}

func headerValueFold(headers map[string]string, name string) string {
	for k, v := range headers {
		if strings.EqualFold(k, name) && strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// applyNativePlaybackHeaders replaces local pure-Go signature headers with the
// native signer output while keeping our User-Agent, Content-Type, gzip
// Content-Encoding, and the exact URL/body that were signed.
func applyNativePlaybackHeaders(req *http.Request, signed map[string]string, wireBody []byte) error {
	for k := range req.Header {
		if localPlaybackSignatureHeaders[strings.ToLower(k)] {
			req.Header.Del(k)
		}
	}
	req.Header.Del("X-Ss-Stub")

	for k, v := range signed {
		lk := strings.ToLower(strings.TrimSpace(k))
		if lk == "" || strings.TrimSpace(v) == "" {
			continue
		}
		// Keep our own transport, identity and body-format headers; take every
		// signature-related header native emitted (X-Perseus, X-Medusa, ...).
		switch lk {
		case "host", "content-length", "connection", "keep-alive", "transfer-encoding",
			"accept-encoding", "user-agent", "content-type", "cookie", "set-cookie",
			"authorization", "proxy-authorization":
			continue
		}
		req.Header.Set(k, v)
	}
	if req.Header.Get("X-Medusa") == "" {
		return errors.New("native signer headers missing x-medusa")
	}
	// For POST bodies, guarantee x-ss-stub matches the exact bytes on the wire
	// (gzip bytes for V5) if native did not return one. If native did return it,
	// native computed it over the same body bytes we passed to it.
	if len(wireBody) > 0 && req.Header.Get("X-Ss-Stub") == "" {
		sum := md5.Sum(wireBody)
		req.Header.Set("X-Ss-Stub", strings.ToUpper(hex.EncodeToString(sum[:])))
	}
	return nil
}

// errNativeSignerBasicOnly marks a signer answer that only carries the basic
// medusa/gorgon/helios/khronos family that remoteSDK already provides.
var errNativeSignerBasicOnly = errors.New("native signer returned only basic signature headers")

func hasNativeSignatureExtras(headers map[string]string) bool {
	for _, name := range []string{"x-perseus", "x-argus", "x-ladon", "x-ss-stub"} {
		if headerValueFold(headers, name) != "" {
			return true
		}
	}
	return false
}

func (c *Client) doNativeSignedPlaybackRoute(
	ctx context.Context,
	dev deviceIdentity,
	route PlaybackRoute,
	episodeID, ctKey string,
	idType int,
	cfg PlaybackConfig,
	prof hgsign.SignProfile,
	opts playbackRouteOpts,
	signer *nativePlaybackSigner,
) ([]byte, PlaybackAttempt, error) {
	spec, err := buildPlaybackRouteSpec(dev, route, episodeID, ctKey, idType, cfg, prof, opts)
	if err != nil {
		return nil, PlaybackAttempt{}, err
	}

	c.mu.RLock()
	base, hc := cmp.Or(c.fallbackBase, accountAPIBase), c.fallbackClient
	direct := c.cfg.Direct
	c.mu.RUnlock()
	if hc == nil {
		hc = newFallbackHTTPClient(direct)
	}
	fullURL := spec.fullURL(base)

	// Sign the final URL (ordered query already fixed) and exact wire body.
	nativeHeaders, err := signer.sign(ctx, fullURL, spec.bodyBytes)
	if err != nil {
		return nil, PlaybackAttempt{}, err
	}
	// The point of native-signed local routes is the native metasec header set
	// (X-Perseus, native Argus/Ladon, native x-ss-stub) that OHG's remoteSigner
	// drops or replaces. If the endpoint only returns the basic Medusa family,
	// defer straight to client.go's remoteSDK fallback rather than issuing a
	// duplicate basic-signed local request.
	if !hasNativeSignatureExtras(nativeHeaders) {
		return nil, PlaybackAttempt{}, errNativeSignerBasicOnly
	}
	req, err := newPlaybackRouteHTTPRequest(ctx, fullURL, spec, dev)
	if err != nil {
		return nil, PlaybackAttempt{}, err
	}
	if err := applyNativePlaybackHeaders(req, nativeHeaders, spec.bodyBytes); err != nil {
		return nil, PlaybackAttempt{}, err
	}
	// Never send URL, query or body mutations after native signing.
	return executePlaybackRouteRequest(hc, req, route, spec.path)
}

// resolveNativeLocalPlayback tries the configured local playback routes signed
// by the external native signer (preserving all native signature headers such as
// X-Perseus). It is only called when SignerURL is non-empty and pure-Go local
// routes have failed; failure returns ok=false so the existing fallback chain
// (including client.go's remoteSDK) continues untouched.
func (c *Client) resolveNativeLocalPlayback(
	ctx context.Context,
	dev deviceIdentity,
	episodeID, ctKey string,
	idType int,
	cfg PlaybackConfig,
	isPUGC bool,
) (Playback, bool) {
	c.mu.RLock()
	signerURL := strings.TrimSpace(c.cfg.SignerURL)
	signerToken := c.cfg.SignerToken
	c.mu.RUnlock()
	if signerURL == "" || ctx.Err() != nil {
		return Playback{}, false
	}

	signer := newNativePlaybackSigner(c, signerURL, signerToken)
	nativeCtx, cancel := context.WithTimeout(ctx, nativeLocalPassTimeout)
	defer cancel()

	routes := cfg.resolvedRoutes()
	prof := cfg.SignProfile()
	for _, route := range routes {
		if nativeCtx.Err() != nil {
			break
		}
		var opts playbackRouteOpts
		if (route == RouteV5Player || route == RouteV5) && !isPUGC {
			opts.ids = c.playbackIDs(episodeID, ctKey)
		}
		raw, _, err := c.doNativeSignedPlaybackRoute(nativeCtx, dev, route, episodeID, ctKey, idType, cfg, prof, opts, signer)
		if err != nil {
			if nativeCtx.Err() != nil {
				break
			}
			if errors.Is(err, errNativeSignerBasicOnly) {
				log.Printf("hg: native signer returned basic-only headers; deferring to remoteSDK fallback ep=%s", episodeID)
				break
			}
			log.Printf("hg: native-signed local playback ep=%s route=%s failed: %v", episodeID, route, err)
			if isTerminalPlaybackError(err) {
				break
			}
			continue
		}
		if len(bytes.TrimSpace(raw)) == 0 {
			log.Printf("hg: native-signed local playback ep=%s route=%s empty 200", episodeID, route)
			continue
		}
		parseCT := ctKey
		if route == RouteLegacy {
			parseCT = ""
		}
		models, perr := parsePlaybackModels(raw, parseCT)
		var pb Playback
		if perr == nil {
			pb, _, perr = models.episode(episodeID, len(opts.ids) > 1)
			if perr != nil && len(opts.ids) > 1 {
				pb, _, perr = models.episode(episodeID, false)
			}
		}
		if perr == nil && HasDecodableStream(pb) {
			log.Printf("hg: native-signed local playback resolved ep=%s route=%s streams=%d", episodeID, route, len(pb.Streams))
			return pb, true
		}
	}
	return Playback{}, false
}
