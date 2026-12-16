package app

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"douyin/internal/yt"
)

func TestYTDefaultWebPlaybackAfterProxyRestart(t *testing.T) {
	jar := testOverseasCookies(t)
	proxy := mygo.NewEphemeralSession()
	cookie := mygo.Cookie{Name: "SAPISID", Value: "approved", Domain: ".youtube.com", Path: "/"}
	jar[overseasCookieKey{mygo.DefaultSession().Cookies, "youtube.com"}] = cookie
	// The named store may still belong to a different account. A playback
	// check must neither use it nor try to clear it before reading the mirror.
	cookie.Value = "stale"
	jar[overseasCookieKey{proxy.Cookies, "youtube.com"}] = cookie
	var reads atomic.Int32
	read := overseasCookies
	overseasCookies = func(s *mygo.Session, site string) ([]mygo.Cookie, error) {
		if site != "youtube.com" || s != mygo.DefaultSession() {
			t.Error("playback accessed another site or the unconfirmed proxy profile")
			return nil, errors.New("unexpected cookie store")
		}
		reads.Add(1)
		return read(s, site)
	}
	setOverseasCookie = func(mygo.CookiesModule, mygo.Cookie) error {
		t.Error("playback attempted to write browser cookies")
		return errors.New("unexpected cookie write")
	}
	deleteOverseasCookie = func(mygo.CookiesModule, mygo.Cookie) error {
		t.Error("playback attempted to delete browser cookies")
		return errors.New("mygo: cookies: the cookie is still there")
	}

	const videoID = "M7lc1UVf-VE"
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.Header.Get("Cookie") != "SAPISID=approved" {
			t.Error("expected a read using the approved website session")
			http.Error(w, "unexpected request", http.StatusForbidden)
			return
		}
		switch r.URL.Path {
		case "/":
			fmt.Fprint(w, `<script>ytcfg.set({"INNERTUBE_CLIENT_VERSION":"test","LOGGED_IN":true,"CHANNEL_ID":"UCviewer"});</script>`)
		case "/watch":
			if r.URL.Query().Get("v") != videoID {
				t.Error("wrong video requested")
			}
			fmt.Fprint(w, `<script>ytcfg.set({"INNERTUBE_CLIENT_VERSION":"test","LOGGED_IN":true,"CHANNEL_ID":"UCviewer"});
var ytInitialPlayerResponse = {"playabilityStatus":{"status":"OK"},"videoDetails":{"videoId":"M7lc1UVf-VE","title":"Fixture","channelId":"UCauthor"},"streamingData":{"serverAbrStreamingUrl":"https://media.invalid/video"}};</script>`)
		default:
			t.Error("unexpected login or playback request")
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	settings := filepath.Join(t.TempDir(), "settings.json")
	start := func(a *app) *yt.Client {
		a.settingsFile = settings
		cfg := a.ytConfig()
		cfg.BaseURL, cfg.HTTPClient = srv.URL, srv.Client()
		c := yt.New(cfg)
		a.yt = &ytApp{cfg: cfg, svc: c}
		return c
	}
	first := start(&app{})
	if first.WebPlaybackEnabled() || reads.Load() != 0 {
		t.Fatal("the browser session was accessed before playback consent")
	}
	if _, err := first.EnableWebPlayback(t.Context()); err != nil {
		t.Fatal("unable to save direct website playback consent")
	}

	// Restart with the proxy enabled before settingsFile becomes available,
	// just as in loadSettings. No named profile has been confirmed.
	a := &app{posted: make(chan func(), 1)}
	a.overseas.session = proxy
	if err := a.applyProxySetting("http://127.0.0.1:7890"); err != nil {
		t.Fatal("could not enable the test proxy")
	}
	c := start(a)
	if !c.WebPlaybackEnabled() || a.ytUsesProxySession() {
		t.Fatal("restart did not retain the default browser choice")
	}
	before := reads.Load()
	a.ytCheckSavedWebSession(a.yt)
	select {
	case apply := <-a.posted:
		apply()
	case <-time.After(5 * time.Second):
		t.Fatal("startup website check timed out")
	}
	web := a.yt.webAuth
	if reads.Load() == before || web.needsLogin || web.identity != yt.PlaybackWeb || web.account.ChannelID != "UCviewer" {
		t.Fatal("startup failed to verify the saved default session")
	}
	before = reads.Load()
	ws, err := c.Watch(t.Context(), videoID)
	if err != nil || ws == nil || reads.Load() == before || ws.Identity != yt.PlaybackWeb || ws.WebChannelID != "UCviewer" ||
		ws.Detail.Title != "Fixture" || ws.Detail.ChannelID != "UCauthor" {
		t.Fatal("watch did not use the saved viewer and load the requested video")
	}
	if _, err := os.Stat(a.ytProxySessionPath()); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a read-only check must not mark the proxy profile as confirmed")
	}
}
