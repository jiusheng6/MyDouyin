package tvbox

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"douyin/internal/media"
)

// staleNetdisk answers as a netdisk does for a link gone stale: a range of a
// 1.53 GB film named, and not a byte of it (#1127, #2003).
func staleNetdisk(t *testing.T, code int, sized bool) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "video/x-matroska")
		w.Header().Set("Content-Range", "bytes 0-1638455238/1638455239")
		if sized {
			w.Header().Set("Content-Length", "0")
		}
		w.WriteHeader(code)
		w.(http.Flusher).Flush()
	}))
	t.Cleanup(srv.Close)
	return srv
}

// handOut is a paired engine whose spider gives play as its address.
func handOut(t *testing.T, play string) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/health" {
			io.WriteString(w, `{"status":"ok"}`)
			return
		}
		io.WriteString(w, `{"code":0,"data":{"parse":0,"url":"`+play+`"}}`)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// A stale netdisk link never opens as an empty film, from this device or
// through the paired desktop: it is an error, so that the title is resolved
// again (#2003: "Inconsistent headers [0] [bytes 0-1638455238/1638455239]").
func TestStaleNetdiskLinkIsAnError2003(t *testing.T) {
	for _, relayed := range []bool{false, true} {
		for _, code := range []int{http.StatusOK, http.StatusPartialContent} {
			for _, sized := range []bool{true, false} {
				t.Run(fmt.Sprintf("relayed=%v/%d/sized=%v", relayed, code, sized), func(t *testing.T) {
					film := staleNetdisk(t, code, sized).URL + "/film.mkv"
					c := New(Config{})
					if relayed {
						c, _ = pairedTV(t, handOut(t, film).URL)
						if _, err := c.spiderCall(t.Context(), spiderSite, "playerContent", nil); err != nil {
							t.Fatal(err)
						}
					}
					u, release, err := media.ExposeCoreProxy(t.Context(), film, media.StreamOptions{Client: c.MediaClient()}, true)
					if err != nil {
						return
					}
					defer release()
					resp, err := http.Get(u)
					if err != nil {
						t.Fatal(err)
					}
					resp.Body.Close()
					if resp.StatusCode != http.StatusBadGateway {
						t.Fatalf("the player got HTTP %d, Content-Length %q, Content-Range %q; want 502",
							resp.StatusCode, resp.Header.Get("Content-Length"), resp.Header.Get("Content-Range"))
					}
				})
			}
		}
	}
}

// The film's first byte read to check the answer still reaches the player.
func TestFilmOfUnsaidLengthPlaysWhole2003(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Range", "bytes 0-3/4")
		w.WriteHeader(http.StatusPartialContent)
		w.(http.Flusher).Flush()
		io.WriteString(w, "film")
	}))
	defer srv.Close()
	resp, err := New(Config{}).MediaClient().Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if b, err := io.ReadAll(resp.Body); err != nil || string(b) != "film" {
		t.Fatalf("read %q, %v", b, err)
	}
}

// With the desktop back in the middle of a film, a film the TV's own engine
// opened goes on playing from it, and its JAR's own port is on the TV; one
// the desktop opened plays from the desktop, the same port and all (#2003).
func TestOneEngineOpensAndPlaysAFilm2003(t *testing.T) {
	const play = "http://127.0.0.1:6677/proxy/play/film.mkv"
	var desktopPlays atomic.Int32
	desktop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			io.WriteString(w, `{"status":"ok"}`)
			return
		}
		var p map[string]string
		_ = json.NewDecoder(r.Body).Decode(&p)
		if p["method"] == "playerContent" {
			desktopPlays.Add(1)
		}
		io.WriteString(w, `{"code":0,"data":{"list":[{"vod_id":"1","vod_name":"片","vod_play_from":"夸父原","vod_play_url":"1$a"}],"parse":0,"url":"`+play+`"}}`)
	}))
	defer desktop.Close()
	c := newCompanionClient(t, Config{})
	c.ConfigureCompanion("", "", strings.Replace(desktop.URL, "127.0.0.1", "desk.lan", 1))
	rewrite := func(r *http.Request) (*url.URL, error) { return url.Parse(desktop.URL) }
	c.companion().httpClient.Transport.(*http.Transport).Proxy = rewrite
	online := false
	c.SetAndroidSpider(func(_ context.Context, _ string, params any) (json.RawMessage, error) {
		return json.RawMessage(`{"code":0,"data":{"list":[{"vod_id":"1","vod_name":"片","vod_play_from":"夸父原","vod_play_url":"1$a"}],"parse":0,"url":"` + play + `"}}`), nil
	}, func() bool { return online })

	film, _ := url.Parse(play)
	open := func(onDevice bool) {
		t.Helper()
		if _, err := c.Detail(t.Context(), spiderSite, "1"); err != nil {
			t.Fatal(err)
		}
		online = true
		res, err := c.Play(t.Context(), spiderSite, "夸父原", "a")
		if err != nil || res.OnDevice != onDevice {
			t.Fatalf("play = %+v, %v; want on the device: %v", res, err, onDevice)
		}
		if relayed := c.companion().relayURL(film) != nil; relayed == onDevice {
			t.Fatalf("opened on the device: %v, sent to the desktop: %v", onDevice, relayed)
		}
	}
	open(true)
	if n := desktopPlays.Load(); n != 0 {
		t.Fatalf("the desktop was asked for %d plays of the device's film", n)
	}
	open(false)
}
