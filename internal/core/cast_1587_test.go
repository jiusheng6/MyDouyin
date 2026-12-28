package core

import (
	"context"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"douyin/internal/media"
	"douyin/internal/tvbox"
)

// A television gets an address it can open without the site's headers, and
// loses it once the cast stops (#1587).
func TestCastSendsThePlaySessionsStream(t *testing.T) {
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Referer") != "https://site.example/" {
			http.Error(w, "missing referer", http.StatusForbidden)
			return
		}
		io.WriteString(w, "#EXTM3U\n#EXT-X-TARGETDURATION:4\n#EXTINF:4,\nseg1.ts\n#EXT-X-ENDLIST\n")
	}))
	defer site.Close()
	actions := make(chan string, 4)
	var sent string
	tv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_, action, _ := strings.Cut(strings.Trim(r.Header.Get("SOAPACTION"), `"`), "#")
		if m := regexp.MustCompile(`<CurrentURI>(.*?)</CurrentURI>`).FindSubmatch(body); m != nil {
			sent = html.UnescapeString(string(m[1]))
		}
		actions <- action
	}))
	defer tv.Close()

	c := startCore(t, Config{})
	c.cast.discover = func(context.Context) ([]tvbox.CastDevice, error) {
		return []tvbox.CastDevice{{ID: "uuid:tv", Name: "客厅电视", ControlURL: tv.URL, Host: "127.0.0.1"}}, nil
	}
	c.modes[ModeDouyin] = &lazyMode{a: &stubLiveAdapter{
		playFn: func(ctx context.Context, scope *PlayScope, req PlayRequest) (PlaySession, error) {
			u, err := scope.Stream(ctx, site.URL+"/v.m3u8", media.StreamOptions{Headers: map[string]string{"Referer": "https://site.example/"}}, true)
			return PlaySession{StreamURL: u}, err
		},
	}}
	var sess PlaySession
	if code := call(t, c, "POST", "/api/v1/play", PlayRequest{Source: ModeDouyin, ID: "v"}, &sess); code != http.StatusOK {
		t.Fatalf("play: HTTP %d", code)
	}
	req := castRequest{SessionID: sess.SessionID, DeviceID: "uuid:tv", Title: "片名"}
	if code := call(t, c, "POST", "/api/v1/cast", req, nil); code != http.StatusNotFound {
		t.Fatalf("a device no scan found: HTTP %d", code)
	}
	var st castStatus
	call(t, c, "GET", "/api/v1/cast/devices", nil, &st)
	if fmt.Sprint(st.Devices) != "[{uuid:tv 客厅电视}]" || st.Casting != nil {
		t.Fatalf("devices = %+v", st)
	}
	if code := call(t, c, "POST", "/api/v1/cast", req, nil); code != http.StatusOK {
		t.Fatalf("cast: HTTP %d", code)
	}
	if a, b := <-actions, <-actions; a != "SetAVTransportURI" || b != "Play" {
		t.Fatalf("the television was told %s, %s", a, b)
	}
	c.closeSession(sess.SessionID) // leaving the player keeps the television playing
	if body := mustGet200(t, sent); !strings.Contains(string(body), "#EXTM3U") {
		t.Fatalf("the television got %q", body)
	}
	call(t, c, "GET", "/api/v1/cast/devices", nil, &st)
	if st.Casting == nil || st.Casting.Title != "片名" {
		t.Fatalf("casting = %+v", st.Casting)
	}
	call(t, c, "DELETE", "/api/v1/cast", nil, nil)
	if a := <-actions; a != "Stop" {
		t.Fatalf("the television was told %s, want Stop", a)
	}
	resp, err := http.Get(sent)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("the stream is still served after the cast stopped: HTTP %d", resp.StatusCode)
	}
}
