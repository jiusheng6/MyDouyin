package core

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"douyin/internal/live"
)

// 虎牙 and 斗鱼 sign in by QR code on the device itself, each keeping its own login.
func TestLiveQRLoginPerSite(t *testing.T) {
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/qrLgn/getQrId":
			_, _ = w.Write([]byte(`{"returnCode":0,"data":{"qrId":"q1"}}`))
		case "/qrLgn/getQrImg":
			_, _ = w.Write([]byte("\x89PNG\r\n"))
		case "/qrLgn/tryQrLogin":
			if asked.Add(1) == 1 {
				_, _ = w.Write([]byte(`{"returnCode":0,"data":{"stage":1}}`))
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "udb_biztoken", Value: "hy"})
			_, _ = w.Write([]byte(`{"returnCode":0,"data":{"stage":2,"domainUrlList":[]}}`))
		case "/scan/generateCode":
			_, _ = w.Write([]byte(`{"error":0,"data":{"code":"c1","url":"https://m.douyu.com/scan?scan_code=c1","expire":300}}`))
		case "/japi/scan/auth":
			http.SetCookie(w, &http.Cookie{Name: "acf_did", Value: "visitor"}) // confirmed, but no login came
			_, _ = w.Write([]byte(`{"error":0,"data":{"url":""}}`))
		}
	}))
	defer srv.Close()
	c := startCore(t, Config{})
	a, err := c.mode(ModeLive)
	if err != nil {
		t.Fatal(err)
	}
	m := a.(*liveMode)
	m.huyaLoginBase, m.douyuLoginBase = srv.URL, srv.URL

	start := func(site string) (st QRStart) {
		if code := call(t, c, "POST", "/api/v1/auth/live/qr/start", map[string]string{"site": site}, &st); code != 200 {
			t.Fatalf("%s: %d", site, code)
		}
		return st
	}
	poll := func(id string) (p QRPoll) {
		call(t, c, "GET", "/api/v1/auth/live/qr/poll?sessionId="+id, nil, &p)
		return p
	}
	hy := start("huya")
	if !strings.HasPrefix(hy.QRURL, "data:image/png;base64,") {
		t.Fatalf("huya code: %+v", hy)
	}
	if p := poll(hy.SessionID); p.Status != QRScanned {
		t.Fatalf("scanned: %+v", p)
	}
	if p := poll(hy.SessionID); p.Status != QRConfirmed || p.Account != "虎牙" {
		t.Fatalf("confirmed: %+v", p)
	}
	if got := liveCredential(c.env.profileDir, live.PlatformHuya); !strings.Contains(got, "udb_biztoken=hy") {
		t.Fatalf("saved %q", got)
	}
	dy := start("douyu")
	if p := poll(hy.SessionID); p.Status != QRExpired {
		t.Fatalf("the code before: %+v", p)
	}
	if p := poll(dy.SessionID); p.Status != QRFailed || liveCredential(c.env.profileDir, live.PlatformDouyu) != "" {
		t.Fatalf("a visitor's cookies are no login: %+v", p)
	}
	if code := call(t, c, "POST", "/api/v1/auth/live/qr/start", map[string]string{"site": "kick"}, nil); code != 400 {
		t.Fatalf("kick: %d", code)
	}
}
