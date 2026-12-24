package app

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestRemoteGrantTLSAndTrust(t *testing.T) {
	testServerOrigin(t, "")
	var posts atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || r.Header.Get("Origin") != "https://"+r.Host || r.Header.Get("Cookie") != "mydouyin_web=mock" {
			t.Error("unexpected destination or gateway")
			w.WriteHeader(http.StatusForbidden)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /session":
			io.WriteString(w, `{"protected":true}`)
		case "GET " + remotePandaAPI:
			if posts.Load() == 0 {
				io.WriteString(w, `{"configured":true,"signedIn":false}`)
				return
			}
			io.WriteString(w, `{"configured":true,"signedIn":true,"account":"Panda"}`)
		case "GET " + remoteStatusAPI:
			io.WriteString(w, `{"tikTokSealed":true,"modes":{"tiktok":{"canImport":true,"signedIn":true,"account":"Video"}}}`)
		case "POST " + remotePandaAPI:
			posts.Add(1)
			io.WriteString(w, `{"signedIn":true,"account":"Panda"}`)
		case "POST /api/v1/auth/tiktok/import":
			posts.Add(1)
			io.WriteString(w, `{"signedIn":true,"account":"Video"}`)
		default:
			t.Error("unexpected API call", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	transport := srv.Client().Transport
	g := mygo.Cookie{Name: remoteGatewayCookie, Value: "mock", Domain: "127.0.0.1", Path: "/", Secure: true, HTTPOnly: true, Expires: time.Now().Add(time.Hour)}
	a := settingsApp(t, "{}")
	r := &a.remote
	r.configure(remoteOptions{Origin: srv.URL, LocalPanda: true, LocalTikTok: true})
	panda, tt := readRemoteStatus(t.Context(), transport, srv.URL, g)
	if !panda.known || panda.signedIn || !tt.signedIn || tt.summary != "V•••" || posts.Load() != 0 || r.options.TrustedOrigin != "" {
		t.Fatal("read-only status mixed with grant")
	}
	if _, ok := r.grantClick(remotePanda, false); ok {
		t.Fatal("first click skipped review")
	}
	grant, ok := r.grantClick(remotePanda, true)
	if !ok {
		t.Fatal("confirmation rejected")
	}
	msg := grant.pandaTransfer(t.Context(), transport, []mygo.Cookie{g}, func() ([]*http.Cookie, error) {
		return []*http.Cookie{{Name: "sessKey", Value: "mock", Domain: ".pandalive.co.kr", Path: "/"}}, nil
	})
	if msg != remotePandaDone || !grant.verified || posts.Load() != 1 {
		t.Fatal("PandaLive", msg)
	}
	a.finishRemoteGrant(r.generation, grant, msg)
	if err := a.flushSettings(); err != nil {
		t.Fatal(err)
	}
	again := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	again.loadSettings(a.settingsFile)
	r = &again.remote
	if r.options.TrustedOrigin != srv.URL || !r.options.LocalPanda || !r.options.LocalTikTok || r.confirm != "" || posts.Load() != 1 {
		t.Fatal("trust or route lost after restart")
	}
	grant, ok = r.grantClick(remoteTikTok, false)
	if !ok {
		t.Fatal("same site prompted twice")
	}
	msg = grant.tiktokTransfer(t.Context(), transport, []mygo.Cookie{g}, func() ([]byte, error) {
		return []byte(`[{"name":"sessionid","domain":"tiktok.com","path":"/","value":"mock"}]`), nil
	})
	if msg != ttGrantDone || !grant.verified || posts.Load() != 2 {
		t.Fatal("TikTok", msg)
	}
	again.finishRemoteGrant(r.generation, grant, msg)
	panda, tt = readRemoteStatus(t.Context(), transport, srv.URL, g)
	if panda.summary != "P•••" || tt.summary != "V•••" || posts.Load() != 2 {
		t.Fatal("status readback")
	}
	r.pair = remotePairState{checked: true, saved: true, status: pairRemembered}
	card := ui.NewTester(func(c *ui.Context) { again.remoteServerCard(&settingsUI{c: c}) }, 596, 640)
	card.Frame()
	if err := card.Click("撤回同步信任"); err != nil {
		t.Fatal(err)
	}
	card.Frame()
	if r.options.TrustedOrigin != "" || !r.pair.saved || posts.Load() != 2 {
		t.Fatal("revoking trust changed pairing or server state")
	}
	if _, ok := r.grantClick(remoteTikTok, false); ok {
		t.Fatal("review not restored")
	}
	if err := again.flushSettings(); err != nil {
		t.Fatal(err)
	}
	again.loadSettings(a.settingsFile)
	if r.options.TrustedOrigin != "" {
		t.Fatal("revocation not saved")
	}
}

func TestRemoteGrantOriginAndUnpair(t *testing.T) {
	testServerOrigin(t, "")
	const site = "https://media.example"
	var a app
	r := &a.remote
	trusted := remoteOptions{Origin: "HTTPS://MEDIA.EXAMPLE:443/", TrustedOrigin: site}
	r.configure(trusted)
	if _, ok := r.grantClick(remotePanda, false); !ok {
		t.Fatal("equivalent HTTPS origin")
	}
	for _, origin := range []string{site + ":9443", "https://other.example", "https://localhost:9090", "https://127.0.0.1:9090"} {
		r.configure(remoteOptions{Origin: origin, TrustedOrigin: site})
		if _, ok := r.grantClick(remoteTikTok, false); ok || r.options.TrustedOrigin != "" || r.confirmOrigin != origin {
			t.Fatal("trust crossed origin", origin)
		}
		r.configure(trusted)
		if _, ok := r.grantClick(remoteTikTok, true); ok {
			t.Fatal("stale approval accepted")
		}
	}
	r.busy = true
	if _, ok := r.grantClick(remotePanda, false); ok {
		t.Fatal("overlapping grant")
	}
	r.busy = false
	r.win = &mygo.Window{}
	if _, ok := r.grantClick(remotePanda, false); ok {
		t.Fatal("open sign-in window")
	}
	r.win = nil
	if _, ok := a.beginRemotePair(true); ok || r.options.TrustedOrigin != site {
		t.Fatal("unpair without review")
	}
	r.pair.review = true
	if _, ok := a.beginRemotePair(true); !ok || r.options.TrustedOrigin != "" {
		t.Fatal("unpair retained trust")
	}
	if _, ok := r.grantClick(remotePanda, false); ok {
		t.Fatal("no review after unpair")
	}
}

func TestRemoteGrantReviewAndHTTP(t *testing.T) {
	testServerOrigin(t, "")
	const site = "https://media.example:8443"
	var a app
	r := &a.remote
	r.configure(remoteOptions{Origin: "https://MEDIA.example:8443/"})
	r.pair = remotePairState{checked: true, saved: true, status: pairRemembered}
	card := ui.NewTester(func(c *ui.Context) { a.remoteServerCard(&settingsUI{c: c}) }, 570, 720)
	for _, target := range []string{"PandaLive", "TikTok"} {
		card.Frame()
		if err := card.Click(target + " 同步本机登录"); err != nil {
			t.Fatal(err)
		}
		card.Frame()
		if !card.HasText("将本机 "+target+" 登录同步") || !card.HasText(site) || !card.HasText("替换服务器") || !card.HasText("任一平台") || r.busy || r.options.TrustedOrigin != "" {
			t.Fatal("review did not show origin and scope", card.Texts())
		}
		if err := card.Click("取消"); err != nil {
			t.Fatal(err)
		}
		card.Frame()
		if r.confirm != "" || r.confirmOrigin != "" || r.busy || r.options.TrustedOrigin != "" {
			t.Fatal("cancel retained trust")
		}
	}
	for _, draft := range []string{"http://media.example", "http://127.0.0.1:9000", "HTTP://localhost:8000"} {
		r.draft = draft
		card.Frame()
		if !card.HasText("当前为非加密 HTTP 连接，请改用 HTTPS 地址后再同步本机登录") || card.HasText("管理授权") {
			t.Fatal("missing HTTP warning", card.Texts())
		}
		if _, ok := r.grantClick(remotePanda, false); ok || r.confirm != "" {
			t.Fatal("HTTP allowed")
		}
	}
}

func TestRemoteGrantStopsBeforeLoad(t *testing.T) {
	const site = "https://media.example"
	g := mygo.Cookie{Name: remoteGatewayCookie, Value: "mock", Domain: "media.example", Path: "/", Secure: true, HTTPOnly: true, Expires: time.Now().Add(time.Hour)}
	for _, platform := range []remoteTarget{remotePanda, remoteTikTok} {
		for _, bad := range []string{"redirect", "oversized", "trailing", "public", "unsealed"} {
			t.Run(string(platform)+"/"+bad, func(t *testing.T) {
				var a app
				r := &a.remote
				r.configure(remoteOptions{Origin: site})
				r.grantClick(platform, false)
				grant, ok := r.grantClick(platform, true)
				if !ok {
					t.Fatal("missing grant")
				}
				calls := 0
				rt := remoteTransportFunc(func(req *http.Request) (*http.Response, error) {
					calls++
					if req.Method != "GET" || calls > 2 || req.URL.Host != "media.example" {
						t.Fatal("unexpected request")
					}
					res := &http.Response{StatusCode: 200, Header: make(http.Header)}
					body := `{"protected":true}`
					if bad == "public" {
						body = `{"protected":false}`
					}
					if req.URL.Path != "/session" {
						body = `{"configured":true,"tikTokSealed":true,"modes":{"tiktok":{"canImport":true}}}`
						switch bad {
						case "redirect":
							res.StatusCode = 307
							res.Header.Set("Location", site+"/elsewhere")
						case "oversized":
							body += strings.Repeat(" ", 64<<10)
						case "trailing":
							body += "{}"
						case "unsealed":
							body = "{}"
						default:
							t.Fatal("unprotected gateway passed")
						}
					}
					res.Body = io.NopCloser(strings.NewReader(body))
					return res, nil
				})
				var msg string
				if platform == remotePanda {
					msg = grant.pandaTransfer(t.Context(), rt, []mygo.Cookie{g}, func() ([]*http.Cookie, error) { t.Fatal("loaded PandaLive"); return nil, nil })
				} else {
					msg = grant.tiktokTransfer(t.Context(), rt, []mygo.Cookie{g}, func() ([]byte, error) { t.Fatal("loaded TikTok"); return nil, nil })
				}
				a.finishRemoteGrant(r.generation, grant, msg)
				if grant.verified || r.options.TrustedOrigin != "" || calls != onOff(bad == "public", 1, 2) {
					t.Fatal("unsafe preflight")
				}
			})
		}
	}
}

func TestBackupCannotInjectSyncTrust(t *testing.T) {
	testServerOrigin(t, "")
	for _, trusted := range []string{"", "https://local.example"} {
		a := settingsApp(t, "{}")
		local := remoteOptions{Origin: "https://local.example", TrustedOrigin: trusted}
		a.remote.configure(local)
		data, err := a.settingsBackupJSON(time.Now())
		if err != nil || strings.Contains(string(data), "remoteServer") {
			t.Fatal("backup carries machine-local trust", err)
		}
		var bk backupFile
		if err := json.Unmarshal(data, &bk); err != nil {
			t.Fatal(err)
		}
		bk.Settings = json.RawMessage(`{"REMOTESERVER":{"origin":"https://other.example","trustedOrigin":"https://other.example"}}`)
		injected, err := json.Marshal(bk)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := a.restoreSettings(injected); err != nil {
			t.Fatal(err)
		}
		if a.remote.options != local {
			t.Fatal("external trust accepted")
		}
	}
}

func TestRemoteReadbackIncompleteProfile(t *testing.T) {
	const site = "https://media.example"
	g := mygo.Cookie{Name: remoteGatewayCookie, Value: "mock", Domain: "media.example", Path: "/", Secure: true, HTTPOnly: true, Expires: time.Now().Add(time.Hour)}
	rt := remoteTransportFunc(func(r *http.Request) (*http.Response, error) {
		reply, ok := map[string]string{
			"/session":      `{"protected":true}`,
			remotePandaAPI:  `{"configured":true,"account":"Panda"}`,
			remoteStatusAPI: `{"modes":{"tiktok":{"signedIn":null,"account":"Video"}}}`,
		}[r.URL.Path]
		if !ok || r.Method != http.MethodGet {
			t.Fatal("unexpected request during readback")
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(reply))}, nil
	})
	panda, tt := readRemoteStatus(t.Context(), rt, site, g)
	if panda != (remoteAccount{}) || tt != (remoteAccount{}) {
		t.Fatal("incomplete profile presented as a known account")
	}
	var a app
	a.remote.configure(remoteOptions{Origin: site})
	a.remote.accounts = &remoteAccounts{panda: panda, tt: tt}
	card := ui.NewTester(func(c *ui.Context) {
		a.remotePlatformRow(&settingsUI{c: c}, remoteTikTok, true)
	}, 580, 160)
	card.Frame()
	if !card.HasText("待核实") || card.HasText("服务器已授权") || card.HasText("未授权") {
		t.Fatal("stale player session overrode unknown status", card.Texts())
	}
}
