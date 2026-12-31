package app

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo"

	livepkg "douyin/internal/live"
	"douyin/internal/live/livehub"
)

// Use real sealing and the real provider against fixture responses. No personal
// browser storage or external requests are needed to test an update.
type pandaRestoreTransport struct {
	down, expired, adult, silent atomic.Bool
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
		if p.silent.Load() {
			body = `{"result":true}`
		} else if p.expired.Load() {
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
	sealPandaLogins(t)
	tr := &pandaRestoreTransport{}
	tr.adult.Store(true)
	first := newPandaRestoreEnv(t, tr, "")
	settings := first.a.settingsFile
	if !first.a.ml.pandaLogin.remember {
		t.Fatal("remember login should be enabled by default")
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

// savedPandaLogin signs in and closes the app, which leaves the login on disk.
func savedPandaLogin(t *testing.T, tr *pandaRestoreTransport) (settings string, kept func(string)) {
	t.Helper()
	sealPandaLogins(t)
	first := newPandaRestoreEnv(t, tr, "")
	verifyPandaSample(first, true)
	path := first.a.ml.pandaLogin.path
	first.a.liveClose()
	stored, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return first.a.settingsFile, func(when string) {
		t.Helper()
		if now, err := loadPandaLogin(path); err != nil || len(now) != 1 || now[0].Value != "simulated" {
			t.Fatalf("%s: the saved login is gone: %v", when, err)
		}
		if now, err := os.ReadFile(path); err != nil || !bytes.Equal(now, stored) {
			t.Fatalf("%s: the saved login was rewritten: %v", when, err)
		}
	}
}

func TestMyLivePandaLiveRestoreOutage(t *testing.T) {
	for name, broken := range map[string]func(*pandaRestoreTransport) *atomic.Bool{
		"offline":        func(tr *pandaRestoreTransport) *atomic.Bool { return &tr.down },
		"no login state": func(tr *pandaRestoreTransport) *atomic.Bool { return &tr.silent },
	} {
		t.Run(name, func(t *testing.T) {
			tr := &pandaRestoreTransport{}
			settings, kept := savedPandaLogin(t, tr)
			broken(tr).Store(true)
			env := newPandaRestoreEnv(t, tr, settings)
			l := env.a.ml
			if !l.pandaLogin.retry || l.pandaLogin.expired || l.pandaSignedIn {
				t.Fatal("an outage counted as a login or as its end")
			}
			kept("outage")
			env.a.liveOpenAuthDialog(livepkg.PlatformPandaLive)
			env.settle()
			broken(tr).Store(false)
			if err := env.tt.Click("重试"); err != nil {
				t.Fatal(err)
			}
			env.settle()
			if !l.pandaSignedIn || !l.pandaLogin.saved || l.pandaLogin.retry {
				t.Fatal("retry failed")
			}
			kept("retry")
		})
	}
}

func TestMyLivePandaLiveExpiredLoginIsKept(t *testing.T) {
	tr := &pandaRestoreTransport{}
	settings, kept := savedPandaLogin(t, tr)
	tr.expired.Store(true)
	env := newPandaRestoreEnv(t, tr, settings)
	a, l := env.a, env.a.ml
	if l.pandaSignedIn || !l.pandaLogin.retry || !l.pandaLogin.expired || !env.tt.HasText("PandaLive 登录已过期，请重新登录") {
		t.Fatalf("missing the prompt to sign in again: %+v %q", l.pandaLogin, a.toast)
	}
	kept("expired at start")
	a.liveOpenAuthDialog(livepkg.PlatformPandaLive)
	env.settle()
	if !env.tt.HasText("PandaLive 登录已过期，请重新登录") || !env.tt.HasText("清除登录记录") {
		t.Fatalf("the dialog does not say so: %v", env.tt.Texts())
	}
	tr.expired.Store(false)
	if err := env.tt.Click("重试"); err != nil {
		t.Fatal(err)
	}
	env.settle()
	if !l.pandaSignedIn || l.pandaLogin.expired || l.pandaLogin.retry {
		t.Fatal("the saved login could not be used again")
	}

	// The site turns the login down while the app runs.
	a.liveCloseAuthDialog()
	tr.expired.Store(true)
	if _, err := l.service().PandaLiveBalance(t.Context(), l.pandaAccount()); err == nil {
		t.Fatal("the site's answer was ignored")
	}
	env.settle()
	if l.pandaSignedIn || !l.pandaLogin.retry || !l.pandaLogin.expired {
		t.Fatalf("missing the prompt to sign in again: %+v", l.pandaLogin)
	}
	kept("expired while running")

	// Only the user's own click removes it.
	a.liveOpenAuthDialog(livepkg.PlatformPandaLive)
	env.settle()
	if err := env.tt.Click("清除登录记录"); err != nil {
		t.Fatal(err)
	}
	env.settle()
	if _, err := os.Stat(l.pandaLogin.path); !errors.Is(err, os.ErrNotExist) || l.pandaLogin.retry || l.pandaLogin.expired {
		t.Fatalf("clear kept the login: %v", err)
	}
}

func TestMyLivePandaLiveAnonymousKeepsLogin(t *testing.T) {
	tr := &pandaRestoreTransport{}
	settings, kept := savedPandaLogin(t, tr)
	env := newPandaRestoreEnv(t, tr, settings)
	a := env.a
	if !a.ml.pandaSignedIn {
		t.Fatal("not restored")
	}
	a.setLiveAnonymous(true)
	env.settle()
	if a.ml.pandaSignedIn || a.ml.service().PandaLiveAccount() != "" {
		t.Fatal("anonymous mode kept the account")
	}
	kept("anonymous mode")
	a.setLiveAnonymous(false)
	env.settle()
	if !a.ml.pandaSignedIn || !a.ml.pandaLogin.saved {
		t.Fatal("leaving anonymous mode lost the login")
	}
	kept("back from anonymous mode")
}

// Settings from before this option have no word of it, which means on.
func TestMyLivePandaLiveRememberDefaultsOn(t *testing.T) {
	sealPandaLogins(t)
	env := newMyLiveTestEnv(t)
	if err := os.WriteFile(env.a.settingsFile, []byte(`{"volume":0.5}`), 0o600); err != nil {
		t.Fatal(err)
	}
	env.a.loadSettings(env.a.settingsFile)
	env.a.switchMode(modeLive)
	env.settle()
	l := env.a.ml
	if !l.pandaLogin.remember || l.pandaLogin.path != filepath.Join(filepath.Dir(env.a.settingsFile), pandaLoginFile) {
		t.Fatalf("saving the login is off by default: %+v", l.pandaLogin)
	}
}

func TestMyLivePandaLiveFailedSaveKeepsLogin(t *testing.T) {
	tr := &pandaRestoreTransport{}
	settings, kept := savedPandaLogin(t, tr)
	env := newPandaRestoreEnv(t, tr, settings)
	env.a.liveRememberPandaLogin(env.a.ml, nil) // nothing to save
	if env.a.ml.pandaLogin.saved || env.a.toast != "已登录，但未能加密保存，下次需要重新登录" {
		t.Fatalf("a failed save went unnoticed: %q", env.a.toast)
	}
	kept("failed save")
}

func TestMyLivePandaLiveOutdatedCookiesAreKept(t *testing.T) {
	tr := &pandaRestoreTransport{}
	settings, _ := savedPandaLogin(t, tr)
	path := filepath.Join(filepath.Dir(settings), pandaLoginFile)
	if err := writePandaLoginFile(path, []byte(`[{"Name":"sessKey","Value":"simulated","Domain":".pandalive.co.kr","Expires":"2020-01-01T00:00:00Z"}]`)); err != nil {
		t.Fatal(err)
	}
	env := newPandaRestoreEnv(t, tr, settings)
	if l := env.a.ml; l.pandaSignedIn || !l.pandaLogin.expired || !l.pandaLogin.retry {
		t.Fatalf("missing the prompt to sign in again: %+v", l.pandaLogin)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("the saved login is gone: %v", err)
	}
}
