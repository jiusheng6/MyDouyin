package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"runtime"
	"strings"
	"testing"
	"time"

	livepkg "douyin/internal/live"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func testServerOrigin(t *testing.T, origin string) {
	t.Helper()
	previous := remoteJapan
	remoteJapan = origin
	t.Cleanup(func() { remoteJapan = previous })
}

func TestRemoteServerHealthy(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   bool
	}{
		{"legacy", 200, "ok\n", true},
		{"json", 200, `{"ok":true,"version":"dev"}`, true},
		{"long version", 200, `{"version":"1.0.0-preview.20261217.1234","ok":true}` + "\n", true},
		{"unhealthy", 200, `{"ok":false,"version":"2.0"}`, false},
		{"wrong type", 200, `{"ok":"true"}`, false},
		{"missing status", 200, `{"version":"dev"}`, false},
		{"truncated", 200, `{"ok":true,`, false},
		{"trailing data", 200, `{"ok":true}{"ok":false}`, false},
		{"oversized", 200, `{"ok":true}` + strings.Repeat(" ", 4096), false},
		{"login page", 200, "<html>ok</html>", false},
		{"redirect", 302, "ok", false},
		{"error", 503, `{"ok":true}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body))}
			if got := remoteServerHealthy(resp); got != tc.want {
				t.Fatalf("remoteServerHealthy = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestRemoteDesktopUnconfigured(t *testing.T) {
	testServerOrigin(t, "")
	var a app
	a.remote.configure(remoteOptions{})
	if a.remote.options.InvalidOrigin || a.remote.options.origin() != "" || a.remote.status != "" {
		t.Fatal("an unconfigured server should not be treated as an invalid address")
	}
	if !a.remote.options.unconfigured() || a.remote.options != (remoteOptions{}) {
		t.Fatal("empty settings should stay empty on disk")
	}
	a.remote.confirm = remotePanda
	a.authorizeRemote(remotePanda, true)
	if a.remote.confirm != "" || a.remote.busy {
		t.Fatal("authorization needs an applied origin")
	}
}

func TestRemoteDesktopRoutes(t *testing.T) {
	testServerOrigin(t, "https://dy.example.com")
	var opts remoteOptions
	if opts.origin() != remoteJapan {
		t.Fatal("wrong default server")
	}
	for _, target := range remoteTargets {
		if *opts.local(target) {
			t.Fatal("wrong default route", target)
		}
	}
	if !remoteNavigationAllowed(remoteJapan, remoteJapan+"/#accounts") {
		t.Fatal("blocked server account management")
	}
	if remoteOrigin(" HTTPS://DY.EXAMPLE.COM:443/ ") != remoteJapan || remoteOrigin("https://video.example:8443/") != "https://video.example:8443" {
		t.Fatal("origin normalization")
	}
	for _, u := range []string{"http://dy.example.com", "https://user@dy.example.com", remoteJapan + "?key=secret", remoteJapan + "/foo", remoteJapan + "/#foo", remoteJapan + ":", remoteJapan + ":65536", remoteJapan + ":0", remoteJapan + "%2f"} {
		if remoteOrigin(u) != "" {
			t.Error("accepted invalid origin", u)
		}
	}
	for _, u := range []string{"javascript:alert(1)", "data:text/plain,hello", "http://dy.example.com", "https://user@dy.example.com", remoteJapan + ":444", remoteJapan + ".example/", "https://other.example"} {
		if remoteNavigationAllowed(remoteJapan, u) {
			t.Error("allowed cross-origin navigation", u)
		}
	}
	if remoteSession(remoteJapan) == mygo.DefaultSession() || remoteSession(remoteJapan) != remoteSession(remoteJapan) || remoteSession(remoteJapan) == remoteSession("https://video.example") {
		t.Fatal("remote session not isolated or persistent")
	}
}

func TestRemoteDesktopSettings(t *testing.T) {
	testServerOrigin(t, "https://dy.example.com")
	if runtime.GOOS != "windows" {
		t.Skip("Windows settings")
	}
	a, tt := allModesApp(t)
	a.remote.configure(remoteOptions{})
	tt.SetSize(1100, 800)
	tt.Frame()
	if err := tt.Click("切换模式"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// YouTube and TikTok reuse their native tiles. PandaLive opens a MyLive filter.
	for _, target := range []string{"PandaLive", "MyYouTube", "MyTikTok"} {
		if _, ok := tt.Find("切换到 " + target); !ok {
			t.Error("missing shortcut", target)
		}
	}
	if err := tt.Click("远程服务器"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.settingsOpen || a.settingsPage != settingsNetwork || a.remote.confirm != "" || a.remote.busy {
		t.Fatal("unexpected server settings state")
	}
	if !tt.HasText("TikTok 授权") || !tt.HasText("管理授权") {
		t.Fatal("missing server TikTok authorization")
	}
	a.remote.draft = "https://pending.example"
	tt.Frame()
	if tt.HasText("管理授权") {
		t.Fatal("authorization offered for an unapplied address")
	}
	a.remote.draft = remoteJapan
	tt.Frame()
	if err := tt.Click("PandaLive 同步本机登录"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.remote.confirm != remotePanda || a.remote.busy || !tt.HasText("确认授权") {
		t.Fatal("missing explicit authorization review")
	}
	a.remote.configure(remoteOptions{Origin: "https://video.example", LocalPanda: true})
	tt.Frame()
	if a.remote.confirm != "" || !tt.HasText("同步本机登录") || tt.HasText("确认授权") {
		t.Fatal("off-site authorization")
	}
	a.remote.confirm = remotePanda
	a.authorizeRemote(remotePanda, true)
	if a.remote.busy || a.remote.confirm != "" {
		t.Fatal("accepted stale consent")
	}
	settings := a.current()
	if !settings.Remote.LocalPanda || settings.Remote.LocalYouTube || settings.Remote.LocalTikTok || settings.Remote.origin() != "https://video.example" {
		t.Fatal("settings not saved independently")
	}
	a.remote.configure(remoteOptions{Origin: remoteJapan + "?token=private"})
	if a.remote.options.Origin != "" || a.remote.options.origin() != "" || a.remote.options.LocalPanda {
		t.Fatal("malformed server URL persisted or rerouted")
	}
}

func TestRemoteDesktopFieldLayout(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows settings")
	}
	testServerOrigin(t, "https://media.relay.example.com:8443")
	a, tt := allModesApp(t)
	a.remote.configure(remoteOptions{})
	a.openSettings(settingsNetwork)
	for _, width := range []int{1100, 680} {
		tt.SetSize(width, 740)
		tt.Frame()
		tt.Frame()
		for _, label := range []string{"服务器地址", "本机授权码", "海外网络代理"} {
			// Search and the settings page use the same field rendering path.
			a.settingsQuery = label
			tt.Frame()
			tt.Frame()
			field := label
			if field != "本机授权码" {
				field += "输入框"
			}
			r, ok := tt.Find(field)
			if !ok || r.W < 245 || r.H < 32 {
				t.Errorf("window %d, %s field too small: %+v", width, label, r)
			}
			a.settingsQuery = ""
			tt.Frame()
		}
	}
}

func TestRemoteDesktopPandaNative(t *testing.T) {
	env := newMyLiveTestEnv(t)
	a, b := env.a, env.backend
	b.pandaNick = "local"
	a.openPlatform(remotePanda)
	env.settle()
	if a.mode != modeLive || a.ml == nil || a.ml.platformFilter != livepkg.PlatformPandaLive || a.remote.win != nil {
		t.Fatal("shortcut did not enter native MyLive")
	}
	l := a.ml
	l.pandaRemote = remotePandaAccount{enabled: true}
	if a.livePlatformLoggedIn(l, livepkg.PlatformPandaLive) || l.pandaVerified() {
		t.Fatal("remote mode trusted local account")
	}
	l.pandaRemote.name, l.pandaRemote.verified = "server", true
	if l.pandaAccount() != "server" || !l.pandaVerified() {
		t.Fatal("missing verified server identity")
	}
	released := 0
	nextPlan := func(id string) {
		b.mu.Lock()
		defer b.mu.Unlock()
		p := pandaQualityPlan(id)
		p.HlsURL = "http://127.0.0.1:1/test/" + id + ".m3u8"
		p.Release = func() { released++ }
		b.plans["pandalive:stage"] = p
	}
	nextPlan("1080")
	a.liveApplyDrop(liveDropSlot0, liveChanDrag{Platform: livepkg.PlatformPandaLive, RoomID: "stage"})
	env.settle()
	cell := l.cells[0]
	if cell.qualityShown() != "1080p" || released != 0 || a.remote.win != nil || env.lastPlayer() == nil {
		t.Fatal("missing native server playback")
	}
	nextPlan("720")
	a.livePickQualityForCell(cell, livepkg.Quality{ID: "720"})
	env.settle()
	if cell.qualityShown() != "720p" || released != 1 || b.lastRequest.QualityID != "720" {
		t.Fatal("quality change did not replace the remote session")
	}
	cell.suspendForOcclusion()
	if released != 2 || cell.hasPlan || cell.plan.HlsURL != "" {
		t.Fatal("remote session survived suspension")
	}
	cell.clearRoom()
	if released != 2 {
		t.Fatal("remote session closed twice")
	}
	l.pandaRemote.enabled = false
	if l.pandaAccount() != "local" {
		t.Fatal("local session overwritten")
	}
}

type remoteTransportFunc func(*http.Request) (*http.Response, error)

func (f remoteTransportFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestRemotePandaAuthorizationControls(t *testing.T) {
	testServerOrigin(t, "https://dy.example.com")
	a := &app{}
	a.remote.configure(remoteOptions{})
	tt := ui.NewTester(func(c *ui.Context) {
		a.remotePandaRow(&settingsUI{c: c})
	}, 500, 260)
	tt.Frame()
	for _, step := range []string{"PandaLive 同步本机登录", "取消", "PandaLive 同步本机登录", "确认授权"} {
		if err := tt.Click(step); err != nil {
			t.Fatalf("click %s: %v", step, err)
		}
		tt.Frame()
		if step == "PandaLive 同步本机登录" && (a.remote.confirm != remotePanda || !tt.HasText("确认授权") || a.remote.busy) {
			t.Fatal("missing explicit review")
		}
		if step == "取消" && (a.remote.confirm != "" || a.remote.pandaStatus != "") {
			t.Fatal("cancel left a pending authorization")
		}
	}
	if !tt.HasText(remotePandaLocal) || a.toast != remotePandaLocal || a.remote.busy || a.remote.confirm != "" {
		t.Fatalf("no feedback on missing local login: %q", tt.Texts())
	}
}

func TestRemoteDesktopPandaConsent(t *testing.T) {
	testServerOrigin(t, "https://dy.example.com")
	remotePandaAPI := remoteJapan + "/api/v1/auth/live/pandalive"
	now := time.Now()
	gateway := mygo.Cookie{Name: "mydouyin_web", Domain: "dy.example.com", Path: "/", Value: "sample", Expires: now.Add(time.Hour), Secure: true, HTTPOnly: true}
	for _, tc := range []struct {
		name            string
		code            int
		session, config string
		posts           int
		want            string
	}{
		{"success", 200, `{"protected":true}`, `{"configured":true}`, 1, remotePandaDone},
		{"expired", 401, `{}`, `{}`, 0, remoteSignInFirst},
		{"unprotected", 200, `{"protected":false}`, `{}`, 0, remoteSignInFirst},
		{"unconfigured", 200, `{"protected":true}`, `{"configured":false}`, 0, remotePandaConfig},
		{"not saved", 200, `{"protected":true}`, `{"configured":true,"signedIn":true,"account":"old"}`, 1, remotePandaCheck},
		{"account changed", 200, `{"protected":true}`, `{"configured":true}`, 1, remotePandaCheck},
		{"response lost", 0, `{"protected":true}`, `{"configured":true}`, 1, remotePandaCheck},
		{"truncated", 200, `{"protected":true}`, `{"configured":true}`, 1, remotePandaCheck},
		{"incomplete", 200, `{"protected":true}`, `{"configured":true}`, 1, remotePandaCheck},
		{"gateway timeout", 504, `{"protected":true}`, `{"configured":true}`, 1, remotePandaCheck},
		{"rejected", 403, `{"protected":true}`, `{"configured":true}`, 1, remotePandaFailed},
		{"not signed in", 200, `{"protected":true}`, `{"configured":true}`, 1, remotePandaFailed},
		{"redirect", 307, `{"protected":true}`, `{"configured":true}`, 1, remotePandaFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reads, posts, checks := 0, 0, 0
			client := remoteTransportFunc(func(req *http.Request) (*http.Response, error) {
				if req.Header.Get("Cookie") != "mydouyin_web=sample" || req.Header.Get("Origin") != remoteJapan {
					t.Fatal("unexpected gateway cookie or Origin")
				}
				response := &http.Response{StatusCode: 200, Header: make(http.Header)}
				body := ""
				switch req.Method + " " + req.URL.String() {
				case "GET " + remoteJapan + "/session":
					body = tc.session
					if tc.code == 401 {
						response.StatusCode = 401
					}
				case "GET " + remotePandaAPI:
					body = tc.config
					if posts > 0 {
						checks++
						body = `{"configured":true,"signedIn":true,"account":"reader"}`
						if tc.name == "not saved" {
							body = `{"configured":true}`
						}
						if tc.name == "account changed" {
							body = `{"configured":true,"signedIn":true,"account":"other"}`
						}
					}
				case "POST " + remotePandaAPI:
					posts++
					b, _ := io.ReadAll(req.Body)
					var sent struct {
						Cookies []struct {
							Name, Domain   string
							ExpirationDate int64
						}
					}
					if req.Header.Get("Content-Type") != "application/json" || json.Unmarshal(b, &sent) != nil || len(sent.Cookies) != 1 || sent.Cookies[0].Name != "sessKey" || sent.Cookies[0].Domain != ".pandalive.co.kr" || sent.Cookies[0].ExpirationDate != now.Add(time.Hour).Unix() {
						t.Fatal("unexpected scope or format")
					}
					response.StatusCode = tc.code
					response.Header.Set("Location", "https://other.example/")
					body = `{"signedIn":true,"account":"reader"}`
					switch tc.name {
					case "response lost":
						return nil, io.ErrUnexpectedEOF
					case "truncated":
						body = `{"signedIn":true,`
					case "incomplete":
						body = `{}`
					case "not signed in":
						body = `{"signedIn":false}`
					}
				default:
					t.Fatal("unexpected redirect or URL")
				}
				response.Body = io.NopCloser(strings.NewReader(body))
				return response, nil
			})
			msg := (&remoteGrant{origin: remoteJapan, target: remotePanda}).pandaTransfer(t.Context(), client, []mygo.Cookie{gateway}, func() ([]*http.Cookie, error) {
				reads++
				return []*http.Cookie{
					{Name: "sessKey", Value: "mock", Domain: ".pandalive.co.kr", Path: "/", Expires: now.Add(time.Hour)},
					{Name: "analytics", Value: "mock", Domain: ".pandalive.co.kr"},
					{Name: "sessKey", Value: "mock", Domain: "other.example"},
					{Name: "sessKey", Value: "mock", Domain: "api.pandalive.co.kr", Expires: now.Add(-time.Minute)},
				}, nil
			})
			if reads != tc.posts || posts != tc.posts || msg != tc.want {
				t.Errorf("reads=%d posts=%d result=%q", reads, posts, msg)
			}
			if (tc.want == remotePandaDone || tc.want == remotePandaCheck) && checks != 1 {
				t.Errorf("got %d server state checks after POST, want 1", checks)
			}
		})
	}
	for _, invalidate := range []func(*mygo.Cookie){
		func(g *mygo.Cookie) { g.HTTPOnly = false },
		func(g *mygo.Cookie) { g.Secure = false },
		func(g *mygo.Cookie) { g.Domain = ".example.com" },
		func(g *mygo.Cookie) { g.Expires = now.Add(-time.Hour) },
	} {
		g := gateway
		invalidate(&g)
		never := remoteTransportFunc(func(*http.Request) (*http.Response, error) {
			t.Fatal("invalid session reached transport")
			return nil, context.Canceled
		})
		if (&remoteGrant{origin: remoteJapan, target: remotePanda}).pandaTransfer(t.Context(), never, []mygo.Cookie{g}, nil) != remoteSignInFirst {
			t.Fatal("accepted invalid server session")
		}
	}
}

// A build default selects a route. Only explicit, site-specific consent
// allows either public or preconfigured builds to transfer a local login.
func TestRemoteJapanPublicVsPinnedSiteBoundary(t *testing.T) {
	const site = "https://media.example.com"
	const other = "https://other.example.com:8443"
	for _, preset := range []string{"", site} {
		t.Run("default="+preset, func(t *testing.T) {
			testServerOrigin(t, preset)
			var a app
			r := &a.remote
			r.configure(remoteOptions{})
			if r.options.unconfigured() != (preset == "") || r.appliedOrigin() != preset {
				t.Fatal("unexpected default route")
			}
			if preset != "" {
				r.configure(remoteOptions{HanimeOrigin: preset})
				if r.options.hanimeServer() != "" {
					t.Fatal("HAnime must reject shared origin")
				}
			}
			for _, origin := range []string{site, other} {
				r.configure(remoteOptions{Origin: origin})
				if r.appliedOrigin() != origin || r.options.TrustedOrigin != "" {
					t.Fatal("route must not grant trust")
				}
				if !remoteNavigationAllowed(origin, origin+"/#accounts") || remoteNavigationAllowed(origin, "https://invalid.example/#accounts") {
					t.Fatal("cross-origin navigation")
				}
				if runtime.GOOS != "windows" {
					for _, target := range remoteTargets {
						if a.remoteEnabled(target) {
							t.Fatal("unexpected route", target)
						}
					}
				}
				for _, target := range []remoteTarget{remotePanda, remoteTikTok} {
					if grant, ok := r.grantClick(target, false); ok || grant.origin != "" || r.confirm != target || r.confirmOrigin != origin {
						t.Fatal("missing review", target)
					}
					if _, ok := r.grantClick(onOff(target == remotePanda, remoteTikTok, remotePanda), true); ok {
						t.Fatal("cross-platform approval")
					}
					r.grantClick(target, false)
					r.draft = "https://pending.example"
					if _, ok := r.grantClick(target, true); ok {
						t.Fatal("draft silently approved")
					}
					r.draft = origin
					if _, ok := r.grantClick(target, true); ok {
						t.Fatal("expired confirmation reused")
					}
					r.grantClick(target, false)
					if g, ok := r.grantClick(target, true); !ok || g.origin != origin || g.target != target || g.verified {
						t.Fatal("wrong grant", g)
					}
				}
			}
			r.configure(remoteOptions{Origin: "http://invalid.example", TrustedOrigin: other})
			if !r.options.InvalidOrigin || r.appliedOrigin() != "" || r.options.TrustedOrigin != "" {
				t.Fatal("invalid route fell back to default")
			}
		})
	}
}

func TestBrowserLiveTabsSharePandaRouteButNotRoomAccess(t *testing.T) {
	l := newLiveApp(true)
	a := &app{ml: l, mode: modeLive}
	l.pandaRemote = remotePandaAccount{enabled: true, name: "viewer", verified: true}
	mediaClient := &http.Client{}
	l.pandaMedia.Store(mediaClient)
	l.cells[0].pandaKey = "first-room"
	other := a.browserNewLiveInstance()
	if other.pandaAccount() != "viewer" || !other.pandaVerified() || other.streamClient(livepkg.PlatformPandaLive) != mediaClient {
		t.Fatal("new tab lost the remote account or media transport")
	}
	if other.cells[0].pandaKey != "" {
		t.Fatal("new tab inherited the first room's password")
	}
	other.cells[0].platform, other.cells[0].roomID = livepkg.PlatformPandaLive, "stage"
	other.cells[0].pandaKey = "second-room"
	other.cells[1].platform, other.cells[1].roomID = livepkg.PlatformBili, "123"
	a.browser.tabs = []*browserTab{{mode: modeLive, ml: other}}
	l.pandaRemote.name = ""
	l.pandaMedia.Store(nil)
	a.liveRefreshPandaRooms()
	if other.pandaAccount() != "" || other.streamClient(livepkg.PlatformPandaLive) == mediaClient || other.cells[0].pandaKey != "" {
		t.Fatal("background tab retained access after account change")
	}
	if other.cells[1].roomID != "123" {
		t.Fatal("PandaLive account change affected another platform")
	}
}
