package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"runtime"
	"strings"
	"testing"
	"time"

	"douyin/internal/dy"
	"douyin/internal/tiktok"
	"github.com/egoist/mygo"
)

func TestTikTokGrantBody(t *testing.T) {
	expiry := time.Now().Add(time.Hour).Unix()
	login := dy.Cookie{Name: "sessionid", Value: "mock", Domain: ".tiktok.com", Path: "/", Expires: expiry, HTTPOnly: true, LocalWeb: true}
	token := dy.Cookie{Name: "tt_csrf_token", Value: "token", Domain: "www.tiktok.com", Path: "/"}
	encode := func(cs ...dy.Cookie) []byte {
		t.Helper()
		raw, err := json.Marshal(cs)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	ignored := []dy.Cookie{
		{Name: "sessionid", Value: "expired", Domain: "tiktok.com", Path: "/", Expires: time.Now().Add(-time.Hour).Unix()},
		{Name: "sessionid", Value: "spoof", Domain: ".tiktok.com.example", Path: "/"},
		{Name: "sid_tt", Value: "other", Domain: ".douyin.com", Path: "/"},
		{Name: "sessionid_ss", Value: "path", Domain: ".tiktok.com", Path: "/other"},
		{Name: "sessionid", Value: "bad\nvalue", Domain: "tiktok.com", Path: "/"},
		{Name: "sessionid", Domain: "tiktok.com", Path: "/"},
		{Name: "analytics", Value: "private", Domain: "tiktok.com", Path: "/"},
	}
	body := tiktokGrantBody(encode(append([]dy.Cookie{login, token}, ignored...)...))
	login.Secure, login.LocalWeb, token.Secure = true, false, true
	var sent []dy.Cookie
	if json.Unmarshal(body, &sent) != nil || len(sent) != 2 || sent[0] != login || sent[1] != token {
		t.Fatal("login scope, expiration, flags or cookie allowlist changed")
	}
	if parsed, err := tiktok.ParseImportedCookies(string(body)); err != nil || len(parsed) != 2 || !tiktok.LoggedIn(parsed) {
		t.Fatal("server cannot recognize the desktop login format")
	}
	large := login
	large.Value = strings.Repeat("x", 64<<10)
	for _, raw := range [][]byte{
		[]byte("invalid"), encode(append(ignored, token)...), encode(large),
		append(encode(login), bytes.Repeat([]byte(" "), 256<<10)...),
	} {
		if len(tiktokGrantBody(raw)) != 0 {
			t.Fatal("malformed, oversized or anonymous grant body accepted")
		}
	}
}

func TestRemoteTikTokTransfer(t *testing.T) {
	testServerOrigin(t, "https://dy.example.com")
	gateway := mygo.Cookie{Name: remoteGatewayCookie, Domain: "dy.example.com", Path: "/", Value: "mock",
		Expires: time.Now().Add(time.Hour), Secure: true, HTTPOnly: true}
	never := remoteTransportFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("invalid gateway reached transport")
		return nil, context.Canceled
	})
	wrong := gateway
	wrong.Domain = "other.example"
	expired := gateway
	expired.Expires = time.Now().Add(-time.Hour)
	for _, cookies := range [][]mygo.Cookie{nil, {wrong}, {expired}, {gateway, gateway}} {
		if (&remoteGrant{origin: remoteJapan, target: remoteTikTok}).tiktokTransfer(t.Context(), never, cookies, nil) != remoteSignInFirst {
			t.Fatal("accepted invalid session")
		}
	}

	const (
		protected = `{"protected":true}`
		enabled   = `{"tikTokSealed":true,"modes":{"tiktok":{"canImport":true}}}`
		verified  = `{"signedIn":true,"account":"Mock"}`
	)
	for _, tc := range []struct {
		name, session, status, result string
		code                          int
		want                          string
	}{
		{"unauthorized", protected, "", "", 401, remoteSignInFirst},
		{"public", `{"protected":false}`, "", "", 200, remoteSignInFirst},
		{"old server", protected, `{"modes":{"tiktok":{"canImport":true}}}`, "", 200, ttGrantUnavailable},
		{"unsealed", protected, `{"tikTokSealed":false,"modes":{"tiktok":{"canImport":true}}}`, "", 200, ttGrantUnavailable},
		{"other mode", protected, `{"tikTokSealed":true,"modes":{"douyin":{"canImport":true}}}`, "", 200, ttGrantUnavailable},
		{"disabled", protected, `{"tikTokSealed":true,"modes":{"tiktok":{"canImport":false}}}`, "", 200, ttGrantUnavailable},
		{"load failure", protected, enabled, "", 200, ttLocalLoginNeeded},
		{"anonymous", protected, enabled, "", 200, ttLocalLoginNeeded},
		{"cancel", protected, enabled, "", 200, ttGrantUnconfirmed},
		{"redirect", protected, enabled, verified, 307, ttGrantUnconfirmed},
		{"timeout", protected, enabled, verified, 0, ttGrantUnconfirmed},
		{"malformed", protected, enabled, "invalid", 200, ttGrantUnconfirmed},
		{"rejected", protected, enabled, `{"signedIn":false,"account":"Mock"}`, 200, ttGrantRejected},
		{"pending", protected, enabled, `{"signedIn":true,"account":"  "}`, 200, ttGrantPending},
		{"changed", protected, enabled, verified, 200, ttGrantUnconfirmed},
		{"verified", protected, enabled, verified, 200, ttGrantDone},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var raw []byte
			var replay func() (io.ReadCloser, error)
			var calls []string
			rt := remoteTransportFunc(func(req *http.Request) (*http.Response, error) {
				if req.Header.Get("Cookie") != "mydouyin_web=mock" || req.Header.Get("Origin") != remoteJapan {
					t.Fatal("unexpected gateway or origin")
				}
				res := &http.Response{StatusCode: 200, Header: make(http.Header)}
				var text string
				switch req.Method + " " + req.URL.String() {
				case "GET " + remoteJapan + "/session":
					calls = append(calls, "session")
					text = tc.session
					if tc.code == 401 {
						res.StatusCode = tc.code
					}
				case "GET " + remoteJapan + "/api/v1/auth/status":
					calls = append(calls, "status")
					text = tc.status
					if len(calls) > 2 {
						readback := tc.result
						if tc.name == "changed" {
							readback = `{"signedIn":true,"account":"Another"}`
						}
						text = `{"tikTokSealed":true,"modes":{"tiktok":` + readback + `}}`
					}
				case "POST " + remoteJapan + "/api/v1/auth/tiktok/import":
					calls = append(calls, "post")
					replay = req.GetBody
					var sent []dy.Cookie
					if req.Header.Get("Content-Type") != "application/json" || json.NewDecoder(req.Body).Decode(&sent) != nil ||
						len(sent) != 1 || sent[0].Name != "sessionid" || !sent[0].Secure {
						t.Fatal("wrong import payload")
					}
					req.Body.Close()
					if tc.code == 0 {
						return nil, context.DeadlineExceeded
					}
					res.StatusCode, text = tc.code, tc.result
					res.Header.Set("Location", "https://other.example/")
				default:
					t.Fatal("unexpected destination or redirect")
				}
				res.Body = io.NopCloser(strings.NewReader(text))
				return res, nil
			})
			msg := (&remoteGrant{origin: remoteJapan, target: remoteTikTok}).tiktokTransfer(ctx, rt, []mygo.Cookie{gateway}, func() ([]byte, error) {
				calls = append(calls, "load")
				raw = []byte(`[{"name":"sessionid","value":"mock","domain":"tiktok.com","path":"/"},{"name":"other","value":"ignore","domain":"tiktok.com","path":"/"}]`)
				switch tc.name {
				case "load failure":
					return raw, errors.New("private detail")
				case "anonymous":
					raw = []byte("[]")
				case "cancel":
					cancel()
				}
				return raw, nil
			})
			wantCalls := "session"
			if tc.status != "" {
				wantCalls += " status"
			}
			if tc.status == enabled {
				wantCalls += " load"
			}
			if tc.result != "" {
				wantCalls += " post"
				if tc.name != "rejected" && tc.name != "redirect" {
					wantCalls += " status"
				}
			}
			if strings.Join(calls, " ") != wantCalls || msg != tc.want {
				t.Fatalf("calls=%v result=%q, want %s and %q", calls, msg, wantCalls, tc.want)
			}
			if len(bytes.Trim(raw, "\x00")) != 0 {
				t.Fatal("local export not cleared")
			}
			if replay != nil {
				t.Fatal("grant must not be replayable")
			}
		})
	}
}

func TestRemoteTikTokConsent(t *testing.T) {
	testServerOrigin(t, "https://dy.example.com")
	const other = "https://other.example"
	var a app
	a.remote.configure(remoteOptions{})
	for _, approval := range []remoteTarget{"", remotePanda} {
		a.remote.confirm = approval
		a.authorizeRemote(remoteTikTok, true)
		if a.remote.confirm != "" || a.remote.busy || a.remote.cancel != nil {
			t.Fatal("missing or cross-platform approval accepted")
		}
	}
	for _, origin := range []string{remoteJapan, other} {
		a.remote.configure(remoteOptions{Origin: origin})
		a.remote.draft, a.remote.confirm = other, remoteTikTok
		a.authorizeRemote(remoteTikTok, true)
		if a.remote.confirm != "" || a.remote.busy || a.remote.cancel != nil {
			t.Fatal("unconfirmed or unsaved address accepted")
		}
	}
}

func TestRemoteTikTokReviewAndCancel(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows settings")
	}
	testServerOrigin(t, "https://dy.example.com")
	a, tt := allModesApp(t)
	a.remote.configure(remoteOptions{})
	a.openSettings(settingsNetwork)
	a.settingsQuery = "TikTok 授权"
	tt.SetSize(1100, 800)
	tt.Frame()
	tt.Frame()
	if err := tt.Click("TikTok 同步本机登录"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.remote.confirm != remoteTikTok || a.remote.busy || !tt.HasText("确认授权") {
		t.Fatal("review should await explicit TikTok consent")
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.remote.confirm != "" || a.remote.busy || a.remote.ttStatus != "" || tt.HasText("确认授权") {
		t.Fatal("cancel did not discard review")
	}
	a.remote.configure(remoteOptions{Origin: "https://custom.example"})
	tt.Frame()
	if !tt.HasText("管理授权") || !tt.HasText("同步本机登录") || !tt.HasText("本机登录") {
		t.Fatal("custom server should expose manual sync and management")
	}
}
