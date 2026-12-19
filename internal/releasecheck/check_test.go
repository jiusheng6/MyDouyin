package releasecheck

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func response(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}
}

func TestReleaseComparison(t *testing.T) {
	for _, tc := range []struct {
		current, latest string
		newer           bool
	}{
		{"0.3.9", "v0.3.10", true}, {"v1.0.0", "1.0.0", false},
		{"1.0.0", "0.9.9", false}, {"1.0.0-rc.1", "1.0.0", true},
		{"dev", "1.0.0", false}, {"1.0.0", "broken", false},
	} {
		client := &http.Client{Transport: transport(func(*http.Request) (*http.Response, error) {
			return response(200, `{"version":"`+tc.latest+`","notes":" 修复播放 "}`), nil
		})}
		got := fetch(client, "https://example.org", tc.current)
		if got.Current != tc.current || got.Newer != tc.newer || (got.Notes == "修复播放") != tc.newer {
			t.Errorf("%+v returned %+v", tc, got)
		}
	}
}

func TestDirectPuffinFeedsCacheAndRefresh(t *testing.T) {
	t.Run("companion reads companion-latest rolling tag without fallback", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			original := http.DefaultTransport
			defer func() { http.DefaultTransport = original }()
			calls := 0
			http.DefaultTransport = transport(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Header.Get("Cache-Control") != "no-cache" || r.Header.Get("Pragma") != "no-cache" {
					t.Errorf("missing cache bypass headers: %v", r.Header)
				}
				const wantURL = "https://github.com/jiusheng6/MyDouyin/releases/download/companion-latest/companion-latest.json"
				if r.URL.String() != wantURL {
					t.Fatalf("unexpected URL %s, want %s", r.URL, wantURL)
				}
				switch calls {
				case 1:
					return response(200, `{"version":"1.2.3","packages":{}}`), nil
				case 2:
					return response(404, ""), nil
				default:
					<-r.Context().Done()
					return nil, r.Context().Err()
				}
			})
			h := New("1.0.0", "companion-latest.json")
			check := func(path, latest string, want int) {
				t.Helper()
				w := httptest.NewRecorder()
				h(w, httptest.NewRequest("GET", path, nil))
				var got result
				if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || calls != want || got.Current != "1.0.0" || got.Latest != latest || got.Newer != (latest != "") {
					t.Fatalf("%s: calls=%d, body=%s", path, calls, w.Body)
				}
			}
			check("/", "1.2.3", 1)
			check("/", "1.2.3", 1)
			// 404 must return immediately with no fallback (calls increments by 1 only).
			check("/?force=1", "", 2)
			check("/", "", 2)
			start := time.Now()
			time.Sleep(16 * time.Minute)
			start = time.Now()
			check("/", "", 3)
			if time.Since(start) > 5*time.Second {
				t.Fatal("offline check exceeded deadline")
			}
		})
	})

	t.Run("web reads desktop latest update-linux-amd64.json directly", func(t *testing.T) {
		original := http.DefaultTransport
		defer func() { http.DefaultTransport = original }()
		calls := 0
		http.DefaultTransport = transport(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.Header.Get("Cache-Control") != "no-cache" || r.Header.Get("Pragma") != "no-cache" {
				t.Errorf("missing cache bypass headers: %v", r.Header)
			}
			const wantURL = "https://github.com/jiusheng6/MyDouyin/releases/latest/download/update-linux-amd64.json"
			if r.URL.String() != wantURL {
				t.Fatalf("unexpected URL %s, want %s", r.URL, wantURL)
			}
			return response(200, `{"version":"0.3.26","notes":"修复 Web 播放"}`), nil
		})
		h := New("0.3.25", "update-linux-amd64.json")
		w := httptest.NewRecorder()
		h(w, httptest.NewRequest("GET", "/", nil))
		var got result
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if calls != 1 || got.Latest != "0.3.26" || !got.Newer || got.Notes != "修复 Web 播放" {
			t.Fatalf("calls=%d got=%+v", calls, got)
		}
	})
}
