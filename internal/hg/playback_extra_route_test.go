package hg

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func TestPlaybackExtraVideoTabSingleRouteNotInDefaultRoutes(t *testing.T) {
	def := DefaultPlaybackConfig()
	want := []PlaybackRoute{RouteV5Player, RouteV5, RouteVideoTab, RouteLegacy}
	if !slices.Equal(def.Routes, want) {
		t.Fatalf("DefaultPlaybackConfig().Routes = %v, want %v", def.Routes, want)
	}
	if def.PathFor(routeVideoTabSingle) != "" {
		t.Fatalf("PathFor(%q) should stay empty (internal-only route)", routeVideoTabSingle)
	}
	if playbackAttemptPath(def, routeVideoTabSingle) != defaultVideoTabSinglePath {
		t.Fatalf("playbackAttemptPath(videoTabSingle) = %q", playbackAttemptPath(def, routeVideoTabSingle))
	}
	if err := validatePlaybackConfig(PlaybackConfig{SchemaVersion: 1, Revision: 1, Routes: []PlaybackRoute{routeVideoTabSingle}}); err == nil {
		t.Fatal("validatePlaybackConfig accepted internal-only route in R2 Routes")
	}
}

func TestPlaybackExtraVideoTabSingleRouteFallbackOnEmpty200(t *testing.T) {
	const epID = "7100000000000711"
	wantURL := "https://cdn.example/video-tab-single-720.mp4"
	for _, shape := range []string{"flat", "video_model_data", "keyed", "ct_group"} {
		t.Run(shape, func(t *testing.T) {
			var (
				mu    sync.Mutex
				paths []string
			)
			var singleQuery string
			var singleHeaders http.Header
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.Contains(r.URL.Path, "device_register") {
					w.Header().Set("Content-Type", "application/json")
					_, _ = io.WriteString(w, `{"device_id_str":"7100000000000001","install_id_str":"7200000000000001"}`)
					return
				}
				switch r.URL.Path {
				case defaultV5PlayerPath, defaultV5Path, defaultVideoTabPath, defaultLegacyPath, defaultVideoTabSinglePath:
					mu.Lock()
					paths = append(paths, r.URL.Path)
					mu.Unlock()
				}
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case defaultV5PlayerPath, defaultV5Path, defaultVideoTabPath, defaultLegacyPath:
					w.WriteHeader(http.StatusOK)
				case defaultVideoTabSinglePath:
					mu.Lock()
					singleQuery = r.URL.RawQuery
					singleHeaders = r.Header.Clone()
					mu.Unlock()
					model := simpleVideoModelJSON(t, wantURL)
					var data map[string]any
					switch shape {
					case "flat":
						data = map[string]any{"video_model": model}
					case "video_model_data":
						data = map[string]any{"video_model_data": map[string]any{epID: map[string]any{"video_model": model}}}
					case "keyed":
						data = map[string]any{epID: map[string]any{"video_model": model}}
					default:
						data = map[string]any{"1004": map[string]any{epID: map[string]any{"video_model": model}}}
					}
					_, _ = io.WriteString(w, mustJSON(t, map[string]any{"code": 0, "data": data}))
				default:
					_, _ = io.WriteString(w, `{"code":0,"data":{}}`)
				}
			}))
			defer srv.Close()

			c := newHermeticPlaybackClient(t, Config{ProfileDir: t.TempDir(), Direct: true, PlaybackConfigURL: "-"}, srv.URL)
			pb, err := c.ResolvePlayback(t.Context(), epID)
			if err != nil {
				t.Fatalf("ResolvePlayback: %v", err)
			}
			if len(pb.Streams) != 1 || pb.Streams[0].URL != wantURL || !HasDecodableStream(pb) {
				t.Fatalf("playback streams = %+v", pb.Streams)
			}

			mu.Lock()
			defer mu.Unlock()
			wantPaths := []string{defaultV5PlayerPath, defaultV5Path, defaultVideoTabPath, defaultLegacyPath, defaultVideoTabSinglePath}
			if !slices.Equal(paths, wantPaths) {
				t.Fatalf("paths hit = %v, want %v", paths, wantPaths)
			}
			if !strings.HasPrefix(singleQuery, "aid=8662&app_name=novelread&version_code=74332") ||
				!strings.Contains(singleQuery, "video_id="+epID+"&video_id_type=0&") {
				t.Fatalf("unexpected single route query: %s", singleQuery)
			}
			if singleHeaders.Get("X-Medusa") == "" || singleHeaders.Get("X-Helios") == "" {
				t.Fatalf("single route missing SignPlaybackV5 headers: %v", singleHeaders)
			}
			for _, h := range []string{"Content-Type", "Content-Encoding", "X-Ss-Stub", "Cookie", "Authorization"} {
				if singleHeaders.Get(h) != "" {
					t.Fatalf("single GET sent %s=%q", h, singleHeaders.Get(h))
				}
			}
		})
	}
}

func TestPlaybackExtraVideoTabSingleRouteAfterUndecodableNegotiation(t *testing.T) {
	const epID = "7100000000000712"
	wantURL := "https://cdn.example/single-h264.mp4"
	var singleCalls atomic.Int32
	vvcModel := videoModelJSON(t, "https://cdn.example/vvc.mp4", "bytevc2")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(r.URL.Path, "device_register"):
			_, _ = io.WriteString(w, `{"device_id_str":"7100000000000001","install_id_str":"7200000000000001"}`)
		case r.URL.Path == defaultVideoTabSinglePath:
			singleCalls.Add(1)
			_, _ = io.WriteString(w, mustJSON(t, map[string]any{"code": 0, "data": map[string]any{"video_model": simpleVideoModelJSON(t, wantURL)}}))
		case r.URL.Path == defaultLegacyPath:
			_, _ = io.WriteString(w, mustJSON(t, map[string]any{"data": map[string]any{"video_model": vvcModel}}))
		default:
			_, _ = io.WriteString(w, mustJSON(t, map[string]any{"code": 0, "data": map[string]any{"video_model_data": map[string]any{epID: map[string]any{"video_model": vvcModel}}}}))
		}
	}))
	defer srv.Close()

	c := newHermeticPlaybackClient(t, Config{Direct: true, PlaybackConfigURL: "-"}, srv.URL)
	pb, err := c.ResolvePlayback(t.Context(), epID)
	if err != nil || len(pb.Streams) != 1 || pb.Streams[0].URL != wantURL {
		t.Fatalf("ResolvePlayback = %+v, %v; want %s", pb.Streams, err, wantURL)
	}
	if singleCalls.Load() != 1 {
		t.Fatalf("video_tab_single calls = %d, want 1", singleCalls.Load())
	}
}

func TestPlaybackExtraVideoTabSingleRouteMissPreservesGatewayError(t *testing.T) {
	const epID = "7100000000000713"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(r.URL.Path, "device_register"):
			_, _ = io.WriteString(w, `{"device_id_str":"7100000000000001","install_id_str":"7200000000000001"}`)
		case r.URL.Path == defaultVideoTabSinglePath:
			// Non-empty non-model answer must not create a fifth gateway attempt.
			_, _ = io.WriteString(w, `{"code":0,"data":{}}`)
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer srv.Close()

	c := newHermeticPlaybackClient(t, Config{Direct: true, PlaybackConfigURL: "-"}, srv.URL)
	// Call runPlaybackPass directly to avoid client.go's gateway recovery loop.
	dev, err := c.fallbackIdentity(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	cfg := DefaultPlaybackConfig()
	res := c.runPlaybackPass(t.Context(), dev, epID, "1004", 0, cfg, false)
	gw, ok := res.err.(*PlaybackGatewayError)
	if !ok || len(gw.Attempts) != 4 || !gw.allEmpty {
		t.Fatalf("runPlaybackPass err = %#v, want 4-attempt allEmpty gateway error", res.err)
	}
}
