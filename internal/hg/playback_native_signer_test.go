package hg

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/hg/hgsign"
	"github.com/beilunyang/openhongguo/sdk"
)

func TestNativePlaybackSignerFeatureHashRequestAndResponse(t *testing.T) {
	const token = "native-tok-123"
	type captured struct {
		url      string
		bodyHex  string
		rawHasAm bool
		stubOK   bool
		tokenOK  bool
	}
	var got []captured
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/feature-hash" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		rawBody, _ := io.ReadAll(r.Body)
		var in struct {
			URL     string `json:"url"`
			BodyHex string `json:"body_hex"`
		}
		_ = json.Unmarshal(rawBody, &in)
		got = append(got, captured{
			url:      in.URL,
			bodyHex:  in.BodyHex,
			rawHasAm: bytes.Contains(rawBody, []byte(`&`)) && !bytes.Contains(rawBody, []byte(`\u0026`)),
			tokenOK:  r.Header.Get("X-Signer-Token") == token && r.Header.Get("Authorization") == "Bearer "+token,
		})
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"headers":{"X-Medusa":"med","X-Perseus":"per","x-gorgon":"gor"}}`)
	}))
	defer srv.Close()

	c, err := New(Config{SignerURL: srv.URL, SignerToken: token, Direct: true, PlaybackConfigURL: "-"})
	if err != nil {
		t.Fatal(err)
	}
	signer := newNativePlaybackSigner(c, srv.URL+"/", token)

	// Exact URL with ordered query and encoded & must be preserved verbatim.
	rawURL := "https://novel.snssdk.com/novel/player/multi_video_model/player/v1?aid=8662&b=hello%20world&a=1&_rticket=123"
	gzBody, err := gzipBytes([]byte(`{"a":1,"b":"two"}`))
	if err != nil {
		t.Fatal(err)
	}
	headers, err := signer.sign(t.Context(), rawURL, gzBody)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	if headerValueFold(headers, "x-medusa") != "med" || headerValueFold(headers, "X-Perseus") != "per" {
		t.Fatalf("unexpected native headers: %+v", headers)
	}
	if len(got) != 1 || got[0].url != rawURL || got[0].bodyHex != hex.EncodeToString(gzBody) || !got[0].tokenOK || !got[0].rawHasAm {
		t.Fatalf("signer request mismatch: %+v", got)
	}

	// Empty/nil body must send body_hex as "".
	if _, err := signer.sign(t.Context(), "https://example.test/reading/bookapi/video_tab/video_model/v1/?aid=8662", nil); err != nil {
		t.Fatal(err)
	}
	if got[1].bodyHex != "" {
		t.Fatalf("nil body body_hex = %q, want empty string", got[1].bodyHex)
	}

	// Endpoint normalization: trailing slash and explicit /feature-hash.
	for inURL, want := range map[string]string{
		"http://x.test":               "http://x.test/feature-hash",
		"http://x.test/":              "http://x.test/feature-hash",
		"http://x.test/prefix":        "http://x.test/prefix/feature-hash",
		"http://x.test/feature-hash/": "http://x.test/feature-hash",
	} {
		if got := nativeFeatureHashEndpoint(inURL); got != want {
			t.Fatalf("nativeFeatureHashEndpoint(%q) = %q, want %q", inURL, got, want)
		}
	}
}

func TestNativePlaybackSignerRejectsMissingMedusaAndHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("X-Mode") {
		case "http500":
			http.Error(w, `{"error":"boom"}`, http.StatusInternalServerError)
		case "nomedusa":
			_, _ = io.WriteString(w, `{"headers":{"x-perseus":"only-perseus"}}`)
		default:
			_, _ = io.WriteString(w, `{"headers":{"X-MEDUSA":"case-insensitive-medusa"}}`)
		}
	}))
	defer srv.Close()
	c, err := New(Config{SignerURL: srv.URL, Direct: true, PlaybackConfigURL: "-"})
	if err != nil {
		t.Fatal(err)
	}
	signer := newNativePlaybackSigner(c, srv.URL, "")

	signer.client = srv.Client()
	for _, mode := range []string{"http500", "nomedusa"} {
		ctx := t.Context()
		// Set X-Mode via custom transport wrapper.
		origTr := signer.client.Transport
		signer.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			r.Header.Set("X-Mode", mode)
			return origTr.RoundTrip(r)
		})
		if _, err := signer.sign(ctx, "https://example.test/novel/player/v1?a=1&b=2", nil); err == nil {
			t.Fatalf("expected sign error for mode %s", mode)
		}
		signer.client.Transport = origTr
	}
	headers, err := signer.sign(t.Context(), "https://example.test/novel/player/v1?a=1", nil)
	if err != nil || headerValueFold(headers, "x-medusa") != "case-insensitive-medusa" {
		t.Fatalf("case-insensitive X-Medusa check failed: headers=%v err=%v", headers, err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// attachNativeTestRemoteSDK points c.remoteSDK at a local API origin so tests
// never touch production when exercising remoteSDK fallback.
func attachNativeTestRemoteSDK(t *testing.T, c *Client, signerURL, token, remoteOrigin string) {
	t.Helper()
	tr := newSDKTransport(true)
	remoteSC, err := sdk.NewClient(sdk.Options{
		Transport:      tr,
		ProfileStore:   newProfileStore(filepath.Join(t.TempDir(), remoteProfileFile)),
		APIOrigin:      remoteOrigin,
		RegisterOrigin: remoteOrigin,
		SignerURL:      signerURL,
		SignerToken:    token,
		DeviceResets:   sdk.Int(0),
		RetryAttempts:  1,
	})
	if err != nil {
		t.Fatalf("remote sdk.NewClient: %v", err)
	}
	c.mu.Lock()
	c.remoteSDK = remoteSC
	c.mu.Unlock()
}

func remotePlaybackModelEnvelope(streamURL string) string {
	model := fmt.Sprintf(`{"status":10,"video_id":"v-native","media_type":"video","video_duration":60,"url_expire":1999999999,"video_list":[{"main_url":%q,"video_meta":{"definition":"720p","codec_type":"h264","vwidth":720,"vheight":1280,"bitrate":1000000,"size":1000000}}]}`, streamURL)
	return fmt.Sprintf(`{"code":0,"message":"ok","data":{"video_model":%q}}`, model)
}

func TestNativePlaybackSignerLocalRoutesCarryPerseusAndExactBody(t *testing.T) {
	for _, tc := range []struct {
		name       string
		route      PlaybackRoute
		path       string
		wantMethod string
		nativeStub bool
	}{
		{"v5_player_gzip", RouteV5Player, defaultV5PlayerPath, http.MethodPost, true},
		{"v5_player_no_native_stub_fallback_md5", RouteV5Player, defaultV5PlayerPath, http.MethodPost, false},
		{"legacy_plain_json", RouteLegacy, defaultLegacyPath, http.MethodPost, true},
		{"video_tab_get", RouteVideoTab, defaultVideoTabPath, http.MethodGet, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const epID = "7100000000000721"
			const token = "native-local-token"
			nativeStream := "https://cdn.example/native-local.mp4"
			nativeMedusa := "native-medusa-full-value"

			var (
				mu        sync.Mutex
				signedURL []string
				signedHex []string
				nativeAPI int
			)
			remoteAPIHits := atomic.Int32{}

			signerSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/feature-hash" {
					http.NotFound(w, r)
					return
				}
				if r.Header.Get("X-Signer-Token") != token {
					http.Error(w, "bad token", http.StatusUnauthorized)
					return
				}
				var in struct {
					URL     string `json:"url"`
					BodyHex string `json:"body_hex"`
				}
				_ = json.NewDecoder(r.Body).Decode(&in)
				mu.Lock()
				signedURL = append(signedURL, in.URL)
				signedHex = append(signedHex, in.BodyHex)
				mu.Unlock()

				out := map[string]string{
					"X-Perseus": "perseus-native-0123456789",
					"x-medusa":  nativeMedusa,
					"X-Gorgon":  "gorgon-native",
					"x-helios":  "helios-native",
					"X-Khronos": "1798580000",
					"X-Argus":   "argus4",
					"X-Ladon":   "ladon4",
					// Native Content-Type must NOT override our request's Content-Type.
					"Content-Type": "text/plain-from-native",
					// Attempt to override User-Agent must be ignored.
					"User-Agent": "native-spoofed-ua",
				}
				if tc.nativeStub && in.BodyHex != "" {
					b, _ := hex.DecodeString(in.BodyHex)
					out["x-ss-stub"] = fmt.Sprintf("%X", md5.Sum(b))
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{"headers": out})
			}))
			defer signerSrv.Close()

			remoteAPISrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				remoteAPIHits.Add(1)
				if strings.Contains(r.URL.Path, "device_register") {
					_, _ = io.WriteString(w, `{"device_id":7100000000000009,"install_id":7200000000000009,"device_id_str":"7100000000000009","install_id_str":"7200000000000009"}`)
					return
				}
				if strings.Contains(r.URL.Path, "video_model") {
					_, _ = io.WriteString(w, remotePlaybackModelEnvelope("https://cdn.example/should-not-use-remote.mp4"))
					return
				}
				_, _ = io.WriteString(w, `{"code":0,"data":{}}`)
			}))
			defer remoteAPISrv.Close()

			apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case strings.Contains(r.URL.Path, "device_register"):
					_, _ = io.WriteString(w, `{"device_id":7100000000000001,"install_id":7200000000000001,"device_id_str":"7100000000000001","install_id_str":"7200000000000001"}`)
					return
				case r.URL.Path != tc.path:
					// Non-target local routes (and extra video_tab_single) fail empty 200.
					w.WriteHeader(http.StatusOK)
					return
				}
				if r.Header.Get("X-Perseus") != "perseus-native-0123456789" {
					// Pure-Go local attempt -> force fallback to native pass.
					w.WriteHeader(http.StatusOK)
					return
				}
				mu.Lock()
				nativeAPI++
				mu.Unlock()

				wireBody, _ := io.ReadAll(r.Body)
				// Verify exact URL (ordered query unchanged) and body bytes signed by native.
				fullReqURL := "http://" + r.Host + r.URL.RequestURI()
				mu.Lock()
				foundIdx := -1
				for i, u := range signedURL {
					if u == fullReqURL {
						foundIdx = i
					}
				}
				mu.Unlock()
				if foundIdx < 0 {
					t.Errorf("request URL was not the exact signed URL: %s", fullReqURL)
				} else if hex.EncodeToString(wireBody) != signedHex[foundIdx] {
					t.Errorf("wire body differs from signed body_hex for %s", fullReqURL)
				}
				if r.Header.Get("X-Medusa") != nativeMedusa {
					t.Errorf("X-Medusa not replaced by native: %q", r.Header.Get("X-Medusa"))
				}
				if r.Header.Get("X-Argus") != "argus4" || r.Header.Get("X-Ladon") != "ladon4" || r.Header.Get("X-Gorgon") != "gorgon-native" {
					t.Errorf("native signature headers not all forwarded: %v", r.Header)
				}
				if r.Header.Get("User-Agent") == "native-spoofed-ua" || !strings.Contains(r.Header.Get("User-Agent"), appPackage+"/") {
					t.Errorf("User-Agent not preserved: %q", r.Header.Get("User-Agent"))
				}
				if r.Header.Get("Content-Type") == "text/plain-from-native" {
					t.Errorf("native Content-Type overrode ours: %q", r.Header.Get("Content-Type"))
				}
				if tc.wantMethod == http.MethodPost {
					wantStub := fmt.Sprintf("%X", md5.Sum(wireBody))
					if r.Header.Get("X-Ss-Stub") != wantStub {
						t.Errorf("x-ss-stub = %q, want %q", r.Header.Get("X-Ss-Stub"), wantStub)
					}
				}
				switch tc.route {
				case RouteV5Player:
					if r.Header.Get("Content-Encoding") != "gzip" || r.Header.Get("Content-Type") != "application/json; charset=utf-8" {
						t.Errorf("v5 encoding/content-type wrong: enc=%q ct=%q", r.Header.Get("Content-Encoding"), r.Header.Get("Content-Type"))
					}
					gz, zerr := gzip.NewReader(bytes.NewReader(wireBody))
					if zerr != nil {
						t.Errorf("native body not gzip: %v", zerr)
					} else {
						plain, _ := io.ReadAll(gz)
						_ = gz.Close()
						if !bytes.Contains(plain, []byte(epID)) {
							t.Errorf("v5 body missing episode: %s", plain)
						}
					}
				case RouteLegacy:
					if r.Header.Get("Content-Encoding") != "" || !bytes.Contains(wireBody, []byte(epID)) {
						t.Errorf("legacy body/encoding wrong: enc=%q body=%s", r.Header.Get("Content-Encoding"), wireBody)
					}
				case RouteVideoTab:
					if r.Header.Get("Content-Type") != "" || r.Header.Get("Content-Encoding") != "" {
						t.Errorf("GET sent Content-Type/Content-Encoding: %v", r.Header)
					}
				}

				// Return model in the route's native response envelope.
				switch tc.route {
				case RouteLegacy:
					_, _ = io.WriteString(w, fmt.Sprintf(`{"code":0,"data":{"video_model":%s}}`, simpleVideoModelJSON(t, nativeStream)))
				case RouteVideoTab:
					_, _ = io.WriteString(w, fmt.Sprintf(`{"code":0,"data":{"video_model_data":{%q:{"video_model":%s}}}}`, epID, simpleVideoModelJSON(t, nativeStream)))
				default:
					_, _ = io.WriteString(w, fmt.Sprintf(`{"code":0,"data":{"1004":{%q:{"video_model":%s}}}}`, epID, simpleVideoModelJSON(t, nativeStream)))
				}
			}))
			defer apiSrv.Close()

			c := newHermeticPlaybackClient(t, Config{
				ProfileDir:        t.TempDir(),
				SignerURL:         signerSrv.URL,
				SignerToken:       token,
				Direct:            true,
				PlaybackConfigURL: "-",
			}, apiSrv.URL)
			attachNativeTestRemoteSDK(t, c, signerSrv.URL, token, remoteAPISrv.URL)
			// Pin config Routes to the route under test so native tries it first.
			cfgStore := c.playbackConfigStore()
			cfgStore.mu.Lock()
			customCfg := cfgStore.current
			customCfg.Routes = []PlaybackRoute{tc.route}
			cfgStore.current = customCfg
			cfgStore.mu.Unlock()

			pb, err := c.ResolvePlayback(t.Context(), epID)
			if err != nil {
				t.Fatalf("ResolvePlayback: %v", err)
			}
			if len(pb.Streams) != 1 || pb.Streams[0].URL != nativeStream {
				t.Fatalf("streams = %+v, want %s", pb.Streams, nativeStream)
			}
			if remoteAPIHits.Load() != 0 {
				t.Fatalf("remoteSDK API was hit %d times; native local should have resolved first", remoteAPIHits.Load())
			}
			mu.Lock()
			defer mu.Unlock()
			if nativeAPI == 0 || len(signedURL) == 0 {
				t.Fatalf("native path not exercised: nativeAPI=%d signerCalls=%d", nativeAPI, len(signedURL))
			}
			if tc.route == RouteVideoTab {
				// GET with nil body signs body_hex == "".
				for _, bh := range signedHex {
					if bh != "" {
						t.Fatalf("GET body_hex = %q, want empty", bh)
					}
				}
			}
		})
	}
}

func TestNativePlaybackSignerFailuresPreserveFallbackChain(t *testing.T) {
	const epID = "7100000000000722"
	const token = "tok-fail"
	validV5Model := simpleVideoModelJSON(t, "https://cdn.example/pure-go.mp4")

	t.Run("pure-Go healthy never calls native signer", func(t *testing.T) {
		var signerHits atomic.Int32
		signerSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			signerHits.Add(1)
			http.Error(w, "should not be called", http.StatusInternalServerError)
		}))
		defer signerSrv.Close()

		apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if strings.Contains(r.URL.Path, "device_register") {
				_, _ = io.WriteString(w, `{"device_id_str":"7100000000000001","install_id_str":"7200000000000001"}`)
				return
			}
			if r.URL.Path == defaultV5PlayerPath {
				_, _ = io.WriteString(w, fmt.Sprintf(`{"code":0,"data":{"1004":{%q:{"video_model":%s}}}}`, epID, validV5Model))
				return
			}
			w.WriteHeader(http.StatusOK)
		}))
		defer apiSrv.Close()

		c := newHermeticPlaybackClient(t, Config{
			ProfileDir: t.TempDir(), SignerURL: signerSrv.URL, SignerToken: token, Direct: true, PlaybackConfigURL: "-",
		}, apiSrv.URL)
		pb, err := c.ResolvePlayback(t.Context(), epID)
		if err != nil || len(pb.Streams) != 1 || pb.Streams[0].URL != "https://cdn.example/pure-go.mp4" {
			t.Fatalf("pure-Go playback failed: %+v %v", pb.Streams, err)
		}
		if signerHits.Load() != 0 {
			t.Fatalf("signer called %d times despite pure-Go success", signerHits.Load())
		}
	})

	for _, mode := range []string{"signer_500", "signer_missing_medusa", "signer_basic_only"} {
		t.Run(mode+"_falls_back_to_remoteSDK", func(t *testing.T) {
			var localNativePerseusHits atomic.Int32
			localHost := ""
			remoteAPISrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if strings.Contains(r.URL.Path, "device_register") {
					_, _ = io.WriteString(w, `{"device_id":7100000000000009,"install_id":7200000000000009,"device_id_str":"7100000000000009","install_id_str":"7200000000000009"}`)
					return
				}
				if strings.Contains(r.URL.Path, "video_model") {
					_, _ = io.WriteString(w, remotePlaybackModelEnvelope("https://cdn.example/remote-fallback.mp4"))
					return
				}
				_, _ = io.WriteString(w, `{"code":0,"data":{}}`)
			}))
			defer remoteAPISrv.Close()

			signerSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/feature-hash" {
					http.NotFound(w, r)
					return
				}
				var in struct {
					URL string `json:"url"`
				}
				_ = json.NewDecoder(r.Body).Decode(&in)
				u, _ := url.Parse(in.URL)
				isLocal := u != nil && localHost != "" && u.Host == localHost
				w.Header().Set("Content-Type", "application/json")
				if isLocal {
					switch mode {
					case "signer_500":
						http.Error(w, `{"error":"native down"}`, http.StatusInternalServerError)
						return
					case "signer_missing_medusa":
						_, _ = io.WriteString(w, `{"headers":{"x-perseus":"p","x-gorgon":"g"}}`)
						return
					case "signer_basic_only":
						_, _ = io.WriteString(w, `{"headers":{"x-medusa":"basic-m","x-gorgon":"g","x-helios":"h","x-khronos":"1"}}`)
						return
					}
				}
				// remoteSDK's own remoteSigner request: return healthy x-medusa.
				_, _ = io.WriteString(w, `{"headers":{"x-medusa":"remote-sdk-medusa","x-gorgon":"g","x-helios":"h","x-khronos":"1"}}`)
			}))
			defer signerSrv.Close()

			apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if strings.Contains(r.URL.Path, "device_register") {
					_, _ = io.WriteString(w, `{"device_id_str":"7100000000000001","install_id_str":"7200000000000001"}`)
					return
				}
				if r.Header.Get("X-Perseus") != "" {
					localNativePerseusHits.Add(1)
				}
				if r.URL.Path == defaultV5PlayerPath {
					// Non-empty non-gateway response to avoid device reset, still unparseable -> gateway/lastErr path.
					// Keep all local routes returning empty 200 except legacy returning 502 so allEmpty=false.
					w.WriteHeader(http.StatusOK)
					return
				}
				if r.URL.Path == defaultLegacyPath {
					w.WriteHeader(http.StatusBadGateway)
					return
				}
				w.WriteHeader(http.StatusOK)
			}))
			defer apiSrv.Close()
			u, _ := url.Parse(apiSrv.URL)
			localHost = u.Host

			c := newHermeticPlaybackClient(t, Config{
				ProfileDir: t.TempDir(), SignerURL: signerSrv.URL, SignerToken: token, Direct: true, PlaybackConfigURL: "-",
			}, apiSrv.URL)
			attachNativeTestRemoteSDK(t, c, signerSrv.URL, token, remoteAPISrv.URL)

			pb, err := c.ResolvePlayback(t.Context(), epID)
			if err != nil || len(pb.Streams) != 1 || pb.Streams[0].URL != "https://cdn.example/remote-fallback.mp4" {
				t.Fatalf("expected remoteSDK fallback stream, got %+v err=%v", pb.Streams, err)
			}
			// For 500 and missing medusa, no native-signed local request reaches API.
			if mode != "signer_basic_only" && localNativePerseusHits.Load() != 0 {
				t.Fatalf("native local API requests reached API despite invalid signature: %d", localNativePerseusHits.Load())
			}
		})
	}
}

func TestNativePlaybackSignerRespectsCanceledContext(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		select {
		case <-r.Context().Done():
			return
		case <-time.After(250 * time.Millisecond):
		}
		_, _ = io.WriteString(w, `{"headers":{"x-medusa":"late"}}`)
	}))
	defer srv.Close()
	c, err := New(Config{SignerURL: srv.URL, Direct: true, PlaybackConfigURL: "-"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := newNativePlaybackSigner(c, srv.URL, "").sign(ctx, "https://example.test/novel/player/v1?a=1", nil); err == nil {
		t.Fatal("expected context deadline error")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("signer timeout took too long: %v", elapsed)
	}
}

func TestPlaybackConfigDRSceneOptionalField(t *testing.T) {
	def := DefaultPlaybackConfig()
	if def.DRScene != "" || def.DRSceneValue() != "player" {
		t.Fatalf("default DRScene = %q / %q", def.DRScene, def.DRSceneValue())
	}
	rawDefault, err := json.Marshal(def)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(rawDefault, []byte("dr_scene")) {
		t.Fatalf("default config JSON should omit dr_scene: %s", rawDefault)
	}

	pub, priv, _ := generateTestEd25519Keypair(t)

	// Old signed payload without dr_scene still verifies and resolves to player.
	legacyPayload := `{"schema_version":1,"revision":2,"routes":["v5_player","v5","video_tab","legacy"]}`
	verified, err := VerifyPlaybackConfig(signRawPayloadForTest(t, priv, legacyPayload), pub)
	if err != nil || verified.DRSceneValue() != "player" {
		t.Fatalf("legacy payload verify: %+v err=%v", verified, err)
	}

	// Explicit valid values round-trip through Sign/Verify and affect equality.
	for _, scene := range []string{"player", "preload", "mixed_detail", "default"} {
		cfg := clonePlaybackConfig(def)
		cfg.DRScene = scene
		signed, err := SignPlaybackConfig(cfg, priv)
		if err != nil {
			t.Fatalf("SignPlaybackConfig(%q): %v", scene, err)
		}
		got, err := VerifyPlaybackConfig(signed, pub)
		if err != nil || got.DRSceneValue() != scene || got.DRScene != scene {
			t.Fatalf("round-trip DRScene(%q) = %+v err=%v", scene, got, err)
		}
		if scene != "player" && got.Equal(def) {
			t.Fatalf("Equal should be false when effective DRScene differs (%q)", scene)
		}
	}

	// Invalid values are rejected by both sign and verify paths.
	bad := clonePlaybackConfig(def)
	bad.DRScene = "bogus_scene"
	if _, err := SignPlaybackConfig(bad, priv); err == nil {
		t.Fatal("SignPlaybackConfig accepted invalid dr_scene")
	}
	badPayload := `{"schema_version":1,"revision":2,"routes":["v5_player"],"dr_scene":"evil"}`
	if _, err := VerifyPlaybackConfig(signRawPayloadForTest(t, priv, badPayload), pub); err == nil {
		t.Fatal("VerifyPlaybackConfig accepted invalid dr_scene")
	}

	// buildPlaybackRouteSpec serializes configured dr_scene into V5 body.
	cfgPreload := clonePlaybackConfig(def)
	cfgPreload.DRScene = "preload"
	spec, err := buildPlaybackRouteSpec(deviceIdentity{}, RouteV5Player, "7100000000000799", "1004", 0, cfgPreload, hgsign.DefaultPlaybackProfile(), playbackRouteOpts{})
	if err != nil {
		t.Fatalf("buildPlaybackRouteSpec: %v", err)
	}
	gz, err := gzip.NewReader(bytes.NewReader(spec.bodyBytes))
	if err != nil {
		t.Fatal(err)
	}
	plainBody, _ := io.ReadAll(gz)
	_ = gz.Close()
	var v5Body struct {
		DRScene string `json:"dr_scene"`
	}
	if err := json.Unmarshal(plainBody, &v5Body); err != nil || v5Body.DRScene != "preload" {
		t.Fatalf("V5 body dr_scene = %q (err=%v), want preload", v5Body.DRScene, err)
	}
}
