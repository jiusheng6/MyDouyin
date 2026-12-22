package netproxy

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type recordedReq struct {
	url    string
	cc     string
	pragma string
}

type fakeRT struct {
	got []recordedReq
}

func (f *fakeRT) RoundTrip(req *http.Request) (*http.Response, error) {
	f.got = append(f.got, recordedReq{
		url:    req.URL.String(),
		cc:     req.Header.Get("Cache-Control"),
		pragma: req.Header.Get("Pragma"),
	})
	if isReleaseHost(req.URL.Host) {
		return nil, errors.New("connection reset by peer")
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("ok")), Request: req}, nil
}

type funcRT func(*http.Request) (*http.Response, error)

func (f funcRT) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestReleaseMirrorRewritesOwnAssetsDirectlyToPuffinAndKeepsThirdPartyRules(t *testing.T) {
	for _, tc := range []struct {
		url         string
		want        string
		wantNoCache bool
		thirdParty  bool
	}{
		{
			url:         "https://github.com/margbug01/MyDouyin/releases/latest/download/update-darwin-arm64.json",
			want:        "https://github.com/jiusheng6/MyDouyin/releases/latest/download/update-darwin-arm64.json",
			wantNoCache: true,
		},
		{
			url:         "https://github.com/margbug01/MyDouyin/releases/download/mobile-latest/mobile-latest.json",
			want:        "https://github.com/jiusheng6/MyDouyin/releases/download/mobile-latest/mobile-latest.json",
			wantNoCache: true,
		},
		{
			url:  "https://github.com/margbug01/MyDouyin/releases/download/v0.3.26/mydouyin-0.3.26-windows-amd64.tar.gz",
			want: "https://github.com/jiusheng6/MyDouyin/releases/download/v0.3.26/mydouyin-0.3.26-windows-amd64.tar.gz",
		},
		{
			url:  "https://dl.imclawd.tech/mydouyin/install.ps1",
			want: "https://github.com/jiusheng6/MyDouyin/releases/latest/download/install.ps1",
		},
		{
			url:  "https://dl.imclawd.tech/mydouyin/install.sh",
			want: "https://github.com/jiusheng6/MyDouyin/releases/latest/download/install.sh",
		},
		{
			url:         "https://mydouyin.pages.dev/mydouyin/update-windows-amd64.json",
			want:        "https://github.com/jiusheng6/MyDouyin/releases/latest/download/update-windows-amd64.json",
			wantNoCache: true,
		},
		{
			url:         "https://dl.imclawd.tech/mydouyin/update-windows-amd64.json",
			want:        "https://github.com/jiusheng6/MyDouyin/releases/latest/download/update-windows-amd64.json",
			wantNoCache: true,
		},
		{
			url:  "https://dl.imclawd.tech/mydouyin/mydouyin-0.2.76-to-0.2.77-windows-amd64.delta",
			want: "https://github.com/jiusheng6/MyDouyin/releases/latest/download/mydouyin-0.2.76-to-0.2.77-windows-amd64.delta",
		},
		{
			url:  "https://dl.imclawd.tech/mydouyin/mydouyin-0.3.25-windows-amd64.tar.gz",
			want: "https://github.com/jiusheng6/MyDouyin/releases/latest/download/mydouyin-0.3.25-windows-amd64.tar.gz",
		},
		{
			url:         "https://dl.imclawd.tech/mydouyin/SHA256SUMS",
			want:        "https://github.com/jiusheng6/MyDouyin/releases/latest/download/SHA256SUMS",
			wantNoCache: true,
		},
		{
			url:         "https://dl.imclawd.tech/mydouyin/mobile-latest.json",
			want:        "https://github.com/jiusheng6/MyDouyin/releases/download/mobile-latest/mobile-latest.json",
			wantNoCache: true,
		},
		{
			url:  "https://dl.imclawd.tech/mydouyin/mydouyin-tv-0.4.5-arm64-v8a.apk",
			want: "https://github.com/jiusheng6/MyDouyin/releases/download/mobile-latest/mydouyin-tv-0.4.5-arm64-v8a.apk",
		},
		{
			url:  "https://dl.imclawd.tech/mydouyin/mydouyin-tv-api22-0.4.5-armeabi-v7a.apk",
			want: "https://github.com/jiusheng6/MyDouyin/releases/download/mobile-latest/mydouyin-tv-api22-0.4.5-armeabi-v7a.apk",
		},
		{
			url:  "https://dl.imclawd.tech/mydouyin/mydouyin-ios-0.4.5-unsigned.ipa",
			want: "https://github.com/jiusheng6/MyDouyin/releases/download/mobile-latest/mydouyin-ios-0.4.5-unsigned.ipa",
		},
		{
			url:         "https://dl.imclawd.tech/mydouyin/companion-latest.json",
			want:        "https://github.com/jiusheng6/MyDouyin/releases/download/companion-latest/companion-latest.json",
			wantNoCache: true,
		},
		{
			url:  "https://dl.imclawd.tech/mydouyin/mydouyin-companion-0.3.25-linux-amd64.tar.gz",
			want: "https://github.com/jiusheng6/MyDouyin/releases/download/companion-latest/mydouyin-companion-0.3.25-linux-amd64.tar.gz",
		},
		{
			url:        "https://dl.imclawd.tech/mydouyin/tvbox-engine.json",
			want:       "https://github.com/margbug01/xiugou-tv/releases/latest/download/tvbox-engine.json",
			thirdParty: true,
		},
		{
			url: "https://dl.imclawd.tech/mydouyin/hg-playback.json",
		},
		{
			url: "https://dl.imclawd.tech/mydouyin/plugins/index.json",
		},
	} {
		f := &fakeRT{}
		req, _ := http.NewRequest(http.MethodGet, tc.url, nil)
		resp, err := WithReleaseMirror(f).RoundTrip(req)
		switch {
		case tc.want == "":
			if err == nil || len(f.got) != 1 || f.got[0].url != tc.url {
				t.Errorf("%s: want original error and no rewrite/retry, got err=%v requests=%+v", tc.url, err, f.got)
			}
		case tc.thirdParty:
			if err != nil || resp.StatusCode != 200 || len(f.got) != 2 || f.got[0].url != tc.url || f.got[1].url != tc.want {
				t.Errorf("%s: err=%v requests=%+v, want primary then fallback to %s", tc.url, err, f.got, tc.want)
			}
		default:
			if err != nil || resp.StatusCode != 200 || len(f.got) != 1 || f.got[0].url != tc.want {
				t.Errorf("%s: err=%v requests=%+v, want single direct request to %s", tc.url, err, f.got, tc.want)
				continue
			}
			wantCC, wantPragma := "", ""
			if tc.wantNoCache {
				wantCC, wantPragma = "no-cache", "no-cache"
			}
			if f.got[0].cc != wantCC || f.got[0].pragma != wantPragma {
				t.Errorf("%s: headers cc=%q pragma=%q, want cc=%q pragma=%q", tc.url, f.got[0].cc, f.got[0].pragma, wantCC, wantPragma)
			}
		}
	}
}

func TestReleaseMirrorDirectPuffinManifestsNoCacheAndNoFallback(t *testing.T) {
	mutableURLs := []string{
		"https://github.com/jiusheng6/MyDouyin/releases/latest/download/update-darwin-arm64.json",
		"https://github.com/jiusheng6/MyDouyin/releases/latest/download/update-windows-amd64.json",
		"https://github.com/jiusheng6/MyDouyin/releases/latest/download/update-linux-amd64.json",
		"https://github.com/jiusheng6/MyDouyin/releases/latest/download/SHA256SUMS",
		"https://github.com/jiusheng6/MyDouyin/releases/latest/download/companion-latest.json",
		"https://github.com/jiusheng6/MyDouyin/releases/download/mobile-latest/mobile-latest.json",
		"https://github.com/jiusheng6/MyDouyin/releases/download/mobile-latest/SHA256SUMS",
		"https://github.com/jiusheng6/MyDouyin/releases/download/companion-latest/companion-latest.json",
		"https://github.com/jiusheng6/MyDouyin/releases/download/companion-latest/SHA256SUMS",
	}
	immutableURLs := []string{
		"https://github.com/jiusheng6/MyDouyin/releases/download/v0.3.25/mydouyin-0.3.25-darwin-arm64.tar.gz",
		"https://github.com/jiusheng6/MyDouyin/releases/download/v0.3.25/mydouyin-0.3.24-to-0.3.25-windows-amd64.delta",
		"https://github.com/jiusheng6/MyDouyin/releases/download/mobile-latest/mydouyin-tv-0.4.5-arm64-v8a.apk",
		"https://github.com/jiusheng6/MyDouyin/releases/download/mobile-latest/mydouyin-ios-0.4.5-unsigned.ipa",
		"https://github.com/jiusheng6/MyDouyin/releases/download/companion-latest/mydouyin-companion-0.3.25-linux-amd64.tar.gz",
	}

	t.Run("mutable manifests get no-cache headers and immutable archives do not", func(t *testing.T) {
		f := &fakeRT{}
		rt := WithReleaseMirror(f)
		for _, u := range mutableURLs {
			req, _ := http.NewRequest(http.MethodGet, u, nil)
			resp, err := rt.RoundTrip(req)
			if err != nil || resp.StatusCode != 200 {
				t.Fatalf("%s: resp=%v err=%v", u, resp, err)
			}
			resp.Body.Close()
			if req.Header.Get("Cache-Control") != "" || req.Header.Get("Pragma") != "" {
				t.Fatalf("%s: RoundTrip mutated caller request headers", u)
			}
		}
		for _, u := range immutableURLs {
			req, _ := http.NewRequest(http.MethodGet, u, nil)
			resp, err := rt.RoundTrip(req)
			if err != nil || resp.StatusCode != 200 {
				t.Fatalf("%s: resp=%v err=%v", u, resp, err)
			}
			resp.Body.Close()
		}
		if len(f.got) != len(mutableURLs)+len(immutableURLs) {
			t.Fatalf("got %d requests, want %d", len(f.got), len(mutableURLs)+len(immutableURLs))
		}
		for i, u := range mutableURLs {
			if f.got[i].url != u || f.got[i].cc != "no-cache" || f.got[i].pragma != "no-cache" {
				t.Fatalf("mutable[%d] = %+v, want url=%s with no-cache headers", i, f.got[i], u)
			}
		}
		for i, u := range immutableURLs {
			got := f.got[len(mutableURLs)+i]
			if got.url != u || got.cc != "" || got.pragma != "" {
				t.Fatalf("immutable[%d] = %+v, want url=%s without no-cache headers", i, got, u)
			}
		}
	})

	t.Run("direct Puffin errors 404 and timeout never fall back to R2 or margbug01", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			rt   funcRT
			code int
		}{
			{
				name: "HTTP 404",
				rt: func(req *http.Request) (*http.Response, error) {
					return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader("not found")), Request: req}, nil
				},
				code: 404,
			},
			{
				name: "timeout error",
				rt: func(req *http.Request) (*http.Response, error) {
					return nil, context.DeadlineExceeded
				},
			},
			{
				name: "network error",
				rt: func(req *http.Request) (*http.Response, error) {
					return nil, errors.New("connection refused")
				},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				for _, target := range []string{
					"https://github.com/jiusheng6/MyDouyin/releases/latest/download/update-darwin-arm64.json",
					"https://github.com/jiusheng6/MyDouyin/releases/download/mobile-latest/mobile-latest.json",
					"https://github.com/jiusheng6/MyDouyin/releases/download/companion-latest/companion-latest.json",
					"https://dl.imclawd.tech/mydouyin/update-darwin-arm64.json",
				} {
					var got []recordedReq
					rt := WithReleaseMirror(funcRT(func(req *http.Request) (*http.Response, error) {
						got = append(got, recordedReq{
							url:    req.URL.String(),
							cc:     req.Header.Get("Cache-Control"),
							pragma: req.Header.Get("Pragma"),
						})
						return tc.rt(req)
					}))
					req, _ := http.NewRequest(http.MethodGet, target, nil)
					resp, err := rt.RoundTrip(req)
					if tc.code != 0 {
						if err != nil || resp == nil || resp.StatusCode != tc.code {
							t.Fatalf("%s: resp=%v err=%v, want status %d", target, resp, err, tc.code)
						}
						resp.Body.Close()
					} else if err == nil {
						t.Fatalf("%s: want error, got resp=%v", target, resp)
					}
					if len(got) != 1 {
						t.Fatalf("%s: want exactly 1 request with no fallback, got %+v", target, got)
					}
					if strings.Contains(got[0].url, "dl.imclawd.tech") || strings.Contains(got[0].url, "margbug01/MyDouyin") {
						t.Fatalf("%s: leaked upstream host/repo: %+v", target, got[0])
					}
					if !strings.HasPrefix(got[0].url, "https://github.com/jiusheng6/MyDouyin/releases/") {
						t.Fatalf("%s: unexpected destination %+v", target, got[0])
					}
					if got[0].cc != "no-cache" || got[0].pragma != "no-cache" {
						t.Fatalf("%s: missing no-cache headers: %+v", target, got[0])
					}
				}
			})
		}
	})
}

func TestReleaseMirrorThirdPartyTVBoxFallbackPreserved(t *testing.T) {
	const target = "https://dl.imclawd.tech/mydouyin/tvbox-engine.json"
	const mirror = "https://github.com/margbug01/xiugou-tv/releases/latest/download/tvbox-engine.json"

	t.Run("blackholed primary does not starve GitHub mirror under caller deadline", func(t *testing.T) {
		var got []string
		rt := WithReleaseMirror(funcRT(func(req *http.Request) (*http.Response, error) {
			got = append(got, req.URL.String())
			if isReleaseHost(req.URL.Host) {
				<-req.Context().Done()
				return nil, req.Context().Err()
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("engine")), Request: req}, nil
		}))
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		resp, err := rt.RoundTrip(req)
		if err != nil || resp.StatusCode != 200 || len(got) != 2 || got[1] != mirror {
			t.Fatalf("stalled primary: resp=%v err=%v requests=%v, want 200 via %s", resp, err, got, mirror)
		}
		resp.Body.Close()
	})

	t.Run("HTTP 522 from primary falls back to GitHub mirror", func(t *testing.T) {
		var got []string
		rt := WithReleaseMirror(funcRT(func(req *http.Request) (*http.Response, error) {
			got = append(got, req.URL.String())
			if isReleaseHost(req.URL.Host) {
				return &http.Response{StatusCode: 522, Body: io.NopCloser(strings.NewReader("edge timeout")), Request: req}, nil
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("engine")), Request: req}, nil
		}))
		req, _ := http.NewRequest(http.MethodGet, target, nil)
		resp, err := rt.RoundTrip(req)
		if err != nil || resp.StatusCode != 200 || len(got) != 2 || got[1] != mirror {
			t.Fatalf("HTTP 522 primary: resp=%v err=%v requests=%v, want 200 via %s", resp, err, got, mirror)
		}
		resp.Body.Close()
	})

	t.Run("primary header timeout does not cancel streaming response body after 200 OK", func(t *testing.T) {
		const engineZip = "https://dl.imclawd.tech/mydouyin/tvbox-engine-1.3.3-jvm.zip"
		rt := WithReleaseMirror(funcRT(func(req *http.Request) (*http.Response, error) {
			pr, pw := io.Pipe()
			go func() {
				time.Sleep(150 * time.Millisecond)
				if err := req.Context().Err(); err != nil {
					_ = pw.CloseWithError(err)
					return
				}
				_, _ = pw.Write([]byte("engine-zip-bytes"))
				_ = pw.Close()
			}()
			return &http.Response{StatusCode: 200, Body: pr, Request: req}, nil
		}))
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, engineZip, nil)
		resp, err := rt.RoundTrip(req)
		if err != nil {
			t.Fatalf("RoundTrip error: %v", err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil || string(body) != "engine-zip-bytes" {
			t.Fatalf("body read after header timeout: body=%q err=%v, want %q", body, err, "engine-zip-bytes")
		}
	})

	t.Run("subsequent tvbox-engine fetches skip dead primary during cooldown", func(t *testing.T) {
		var got []string
		rt := WithReleaseMirror(funcRT(func(req *http.Request) (*http.Response, error) {
			got = append(got, req.URL.String())
			if isReleaseHost(req.URL.Host) {
				return nil, errors.New("connection timed out")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("ok")), Request: req}, nil
		}))
		for _, u := range []string{
			"https://dl.imclawd.tech/mydouyin/tvbox-engine.json",
			"https://dl.imclawd.tech/mydouyin/tvbox-engine-1.3.3-jvm.zip",
		} {
			req, _ := http.NewRequest(http.MethodGet, u, nil)
			resp, err := rt.RoundTrip(req)
			if err != nil || resp.StatusCode != 200 {
				t.Fatalf("%s: resp=%v err=%v", u, resp, err)
			}
			resp.Body.Close()
		}
		if len(got) != 3 {
			t.Fatalf("expected cooldown to skip dead primary on follow-up fetch, got %d requests: %v", len(got), got)
		}
	})
}
