package companion

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

// The relay turns a netdisk's empty answer for a range into an error for TVs
// of any version, where it used to send it on as Content-Length: 0 (#2003).
func TestLoopbackRelayRefusesAnEmptyRange2003(t *testing.T) {
	film := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/x-matroska")
		w.Header().Set("Content-Range", "bytes 0-3/4")
		w.WriteHeader(http.StatusPartialContent)
		w.(http.Flusher).Flush()
		if r.URL.Path == "/fresh" {
			io.WriteString(w, "film")
		}
	}))
	defer film.Close()
	engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"url":"`+film.URL+`/stale"}`)
	}))
	defer engine.Close()
	_, c := startPair(t, Handlers{EngineURL: func(context.Context) (string, error) { return engine.URL, nil }})
	get := func(method, rest string) (int, string) {
		req, _ := http.NewRequest(method, c.EngineURL()+rest, nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	get(http.MethodGet, "/spider/call")
	u, _ := url.Parse(film.URL)
	relay := "/" + LoopbackSegment + "/" + u.Port()
	if code, _ := get(http.MethodGet, relay+"/stale"); code != http.StatusBadGateway {
		t.Errorf("empty range = HTTP %d, want 502", code)
	}
	if code, body := get(http.MethodGet, relay+"/fresh"); code != http.StatusPartialContent || body != "film" {
		t.Errorf("film = HTTP %d %q", code, body)
	}
	if code, _ := get(http.MethodHead, relay+"/stale"); code != http.StatusPartialContent {
		t.Errorf("HEAD = HTTP %d, want 206", code)
	}
}
