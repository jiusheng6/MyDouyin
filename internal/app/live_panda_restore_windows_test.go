//go:build windows

package app

import (
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo"

	livepkg "douyin/internal/live"
	"douyin/internal/live/livehub"
)

// Use real DPAPI and the real provider against fixture responses. No personal
// browser storage or external requests are needed to test an update.
type pandaRestoreTransport struct {
	down, expired, adult atomic.Bool
}

func (p *pandaRestoreTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if p.down.Load() {
		return nil, errors.New("test offline")
	}
	if r.URL.Host != "api.pandalive.co.kr" || r.Header.Get("Cookie") != "sessKey=simulated" {
		return nil, errors.New("unexpected authentication scope")
	}
	var body string
	switch r.URL.Path {
	case "/v1/member/login_info":
		body = `{"result":true,"loginInfo":{"userInfo":{"isLogin":true,"id":"viewer","nick":"Sample"}}}`
		if p.expired.Load() {
			body = `{"result":true,"loginInfo":{"userInfo":{"isLogin":false}}}`
		} else if p.adult.Load() {
			body = `{"result":true,"loginInfo":{"userInfo":{"isLogin":true,"isAdult":true,"nick":"Sample","id":"viewer"}}}`
		}
	case "/v1/live/bookmark":
		body = `{"result":true,"page":{"total":2},"list":[{"userId":"away","userNick":"Offline test"},{"userId":"now","userNick":"Online test","media":{"type":"free","isLive":true,"title":"On air","user":123}}]}`
	case "/v1/live/index":
		body = `{"result":true,"page":{"total":0},"list":[]}`
	default:
		return nil, errors.New("unexpected API request")
	}
	return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
}

func newPandaRestoreEnv(t *testing.T, tr *pandaRestoreTransport, settings string) *myLiveTestEnv {
	t.Helper()
	e := newMyLiveTestEnv(t)
	if settings != "" {
		e.a.settingsFile = settings
	}
	e.a.newLiveService = nil
	e.a.newLiveHub = func(c livehub.Config) (*livehub.Hub, error) {
		c.OverseasHTTPClient = &http.Client{Transport: tr}
		return livehub.New(c)
	}
	e.a.switchMode(modeLive)
	e.settle()
	return e
}

func verifyPandaSample(e *myLiveTestEnv, remember bool) {
	a, l := e.a, e.a.ml
	a.liveOpenAuthDialog(livepkg.PlatformPandaLive)
	l.pandaLogin.remember = remember
	l.auth.pandaSession = mygo.NewEphemeralSession()
	a.liveVerifyPandaLogin(l, func(mygo.CookieFilter) ([]mygo.Cookie, error) {
		return []mygo.Cookie{{Name: "sessKey", Value: "simulated", Secure: true, HTTPOnly: true, Path: "/", Domain: ".pandalive.co.kr", Expires: time.Now().Add(time.Hour)}}, nil
	})
	e.settle()
}

func TestMyLivePandaLiveRestoreAndFollowing(t *testing.T) {
	tr := &pandaRestoreTransport{}
	tr.adult.Store(true)
	first := newPandaRestoreEnv(t, tr, "")
	settings := first.a.settingsFile
	if !first.a.ml.pandaLogin.remember {
		t.Fatal("remember login should be enabled on Windows by default")
	}
	verifyPandaSample(first, true)
	path := first.a.ml.pandaLogin.path
	if !first.a.ml.pandaLogin.saved || !first.a.ml.pandaSessionVerified {
		t.Fatal("did not save verified login")
	}
	first.a.liveClose()
	if _, err := os.Stat(path); err != nil {
		t.Fatal("explicit app close should preserve sign-in")
	}
	// A fresh app process has only this profile's saved credentials. Never
	// reuse the previous verification bit without consulting PandaLive.
	tr.adult.Store(false)
	next := newPandaRestoreEnv(t, tr, settings)
	a, l := next.a, next.a.ml
	if !l.pandaSignedIn || !l.pandaLogin.saved || l.pandaSessionVerified || l.pandaLogin.restoring {
		t.Fatal("session not validated after restart")
	}
	a.liveFilterPlatform(livepkg.PlatformPandaLive)
	next.settle()
	if err := next.tt.Click("我的关注"); err != nil {
		t.Fatal(err)
	}
	next.settle()
	if !l.pandaFollowing || len(l.discoverResults) != 2 || !next.tt.HasText("Offline test") || !next.tt.HasText("Online test") || !next.tt.HasText("未开播") || len(l.follows.List()) != 0 {
		t.Fatalf("remote following not shown separately: %v", next.tt.Texts())
	}
	if _, found := next.tt.Find("Online test · On air"); !found {
		t.Fatal("missing follow gallery")
	}
	a.liveLogoutPlatform(livepkg.PlatformPandaLive)
	next.settle()
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) || l.pandaFollowing || next.tt.HasText("Offline test") {
		t.Fatal("logout retained a session or website list")
	}
	verifyPandaSample(next, false)
	if !l.pandaSignedIn || l.pandaLogin.saved {
		t.Fatal("session-only mode")
	}
	a.liveClose()
	last := newPandaRestoreEnv(t, tr, settings)
	if last.a.ml.pandaSignedIn || last.a.ml.pandaLogin.retry {
		t.Fatal("opt-out should not restore")
	}
}

func TestMyLivePandaLiveRestoreOutageAndExpiry(t *testing.T) {
	tr := &pandaRestoreTransport{}
	first := newPandaRestoreEnv(t, tr, "")
	verifyPandaSample(first, true)
	path := first.a.ml.pandaLogin.path
	first.a.liveClose()
	tr.down.Store(true)
	offline := newPandaRestoreEnv(t, tr, first.a.settingsFile)
	l := offline.a.ml
	if !l.pandaLogin.retry || l.pandaSignedIn {
		t.Fatal("an outage must not count as a login")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("network outage erased login")
	}
	offline.a.liveOpenAuthDialog(livepkg.PlatformPandaLive)
	offline.settle()
	tr.down.Store(false)
	if err := offline.tt.Click("重试"); err != nil {
		t.Fatal(err)
	}
	offline.settle()
	if !l.pandaSignedIn || !l.pandaLogin.saved || l.pandaLogin.retry {
		t.Fatal("retry failed")
	}
	offline.a.liveClose()
	tr.expired.Store(true)
	expired := newPandaRestoreEnv(t, tr, first.a.settingsFile)
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) || expired.a.ml.pandaSignedIn || expired.a.ml.pandaLogin.retry {
		t.Fatal("confirmed expiry should clear login")
	}
}
