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

	"github.com/egoist/mygo"
)

type pairTestStore struct {
	t               *testing.T
	ck              mygo.Cookie
	writes, deletes int
}

func (s *pairTestStore) List(filter mygo.CookieFilter) ([]mygo.Cookie, error) {
	if filter.URL != pairTestOrigin+"/session" || filter.Domain != "server.example" || filter.Name != remoteGatewayCookie || filter.Path != "/" {
		s.t.Fatal("overly broad cookie lookup")
	}
	if s.ck.Name == "" {
		return nil, nil
	}
	return []mygo.Cookie{s.ck}, nil
}
func (s *pairTestStore) Set(ck mygo.Cookie) error {
	s.writes++
	s.ck = ck
	return nil
}
func (s *pairTestStore) Delete(ck mygo.Cookie) error {
	if ck.Domain != "server.example" || ck.Name != remoteGatewayCookie || ck.Path != "/" || ck.Value != "" {
		s.t.Fatal("wrong deletion scope")
	}
	s.deletes++
	s.ck = mygo.Cookie{}
	return nil
}

const (
	pairTestOrigin = "https://server.example:8443"
	pairTestHeader = "mydouyin_web=opaque; Max-Age=31536000; Secure; HttpOnly; SameSite=Lax; Path=/"
)

func TestRemotePairLifecycle(t *testing.T) {
	store := &pairTestStore{t: t}
	requests := 0
	rt := remoteTransportFunc(func(req *http.Request) (*http.Response, error) {
		requests++
		if req.Method != "POST" || req.Host != "server.example:8443" || req.Header.Get("Origin") != pairTestOrigin || req.Header.Get("Authorization") != "" {
			t.Fatal("wrong server, method or origin")
		}
		res := &http.Response{StatusCode: 204, Header: make(http.Header), Body: http.NoBody}
		switch req.URL.String() {
		case pairTestOrigin + "/pair":
			payload, _ := io.ReadAll(req.Body)
			if string(payload) != `{"code":"ABCD2345EFGH67JK"}` || req.Header.Get("Content-Type") != "application/json" || req.Header.Get("Cookie") != "" {
				t.Fatal("unexpected pairing request")
			}
			res.Header.Set("Set-Cookie", pairTestHeader)
		case pairTestOrigin + "/logout":
			if req.Header.Get("Cookie") != "mydouyin_web=opaque" {
				t.Fatal("unexpected logout cookie")
			}
		default:
			t.Fatal("unexpected request")
		}
		return res, nil
	})
	if got := remotePair(t.Context(), rt, store, pairTestOrigin, "abcd - 2345\neFgh-67jk"); got != pairRemembered {
		t.Fatal(got)
	}
	ck := store.ck
	if store.writes != 1 || ck.SameSite != mygo.CookieSameSiteLax || ck.Value != "opaque" || !ck.Secure || !ck.HTTPOnly ||
		ck.Domain != "server.example" || ck.Path != "/" || time.Until(ck.Expires) < 365*24*time.Hour-time.Minute {
		t.Fatal("missing exact persistent host-only session")
	}
	if got := remoteUnpair(t.Context(), rt, store, pairTestOrigin); got != pairRemoved || requests != 2 || store.deletes != 1 {
		t.Fatal("could not remove device")
	}
}

func TestRemotePairRejectsInvalidInput(t *testing.T) {
	rt := remoteTransportFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("invalid input reached network")
		return nil, context.Canceled
	})
	for _, raw := range []string{"", "ABCD", "ABCDEFGHIJKLMNOPQ", "1234-5678-9012-3456", "ABCD2345EFGH67J０", "ABCD2345EFGH67J?"} {
		if remotePair(t.Context(), rt, nil, pairTestOrigin, raw) != pairInvalid {
			t.Fatal("accepted bad code")
		}
	}
	for _, origin := range []string{"", "http://server.example", "https://other@server.example", pairTestOrigin + "/path", pairTestOrigin + "?secret"} {
		if remotePair(t.Context(), rt, nil, origin, "ABCDEFGHIJKLMNOP") != pairFailed || remoteUnpair(t.Context(), rt, nil, origin) != pairRemoveFailed {
			t.Fatal("accepted unsafe origin")
		}
	}
}

func TestRemotePairRejectsUnsafeResponse(t *testing.T) {
	for _, tc := range []struct {
		status       int
		header, want string
	}{
		{307, pairTestHeader, pairFailed},
		{403, pairTestHeader, pairForbidden},
		{401, pairTestHeader, pairRejected},
		{204, "", pairFailed},
		{204, pairTestHeader + "; Domain=server.example", pairFailed},
		{204, strings.Replace(pairTestHeader, "Secure; ", "", 1), pairFailed},
		{204, strings.Replace(pairTestHeader, "HttpOnly; ", "", 1), pairFailed},
		{204, strings.Replace(pairTestHeader, "Lax", "None", 1), pairFailed},
		{204, strings.Replace(pairTestHeader, "31536000", "-1", 1), pairFailed},
		{204, strings.Replace(pairTestHeader, "Path=/", "Path=/media", 1), pairFailed},
		{204, strings.Replace(pairTestHeader, "mydouyin_web", "other", 1), pairFailed},
	} {
		store := &pairTestStore{t: t}
		requests := 0
		rt := remoteTransportFunc(func(*http.Request) (*http.Response, error) {
			requests++
			h := make(http.Header)
			h.Set("Set-Cookie", tc.header)
			h.Set("Location", "https://other.example/")
			return &http.Response{StatusCode: tc.status, Header: h, Body: io.NopCloser(strings.NewReader("sensitive response"))}, nil
		})
		if msg := remotePair(t.Context(), rt, store, pairTestOrigin, "ABCDEFGHIJKLMNOP"); msg != tc.want || requests != 1 || store.writes != 0 || store.deletes != 0 {
			t.Errorf("unsafe response accepted, %d %v", tc.status, msg)
		}
	}
}

func TestRemotePairOfflineLogout(t *testing.T) {
	store := &pairTestStore{t: t, ck: mygo.Cookie{Name: remoteGatewayCookie, Domain: "server.example", Path: "/", Value: "opaque", Secure: true, HTTPOnly: true, Expires: time.Now().Add(time.Hour)}}
	rt := remoteTransportFunc(func(*http.Request) (*http.Response, error) { return nil, context.DeadlineExceeded })
	if msg := remoteUnpair(t.Context(), rt, store, pairTestOrigin); msg != pairLocalOnly || store.deletes != 1 {
		t.Fatal("could not remove local session offline")
	}
}

func TestRemotePairSettings(t *testing.T) {
	testServerOrigin(t, "https://dy.example.com")
	if runtime.GOOS != "windows" {
		t.Skip("Windows settings")
	}
	a, tt := allModesApp(t)
	a.remote.configure(remoteOptions{})
	tt.SetSize(1100, 800)
	a.openSettings(settingsNetwork)
	tt.Frame()
	a.remote.pair.code = "ABCD2345EFGH67JK"
	tt.Frame()
	settings, err := json.Marshal(a.current())
	if err != nil || strings.Contains(string(settings), a.remote.pair.code) || tt.HasText(a.remote.pair.code) {
		t.Fatal("raw code exposed")
	}
	a.changeRemotePair(true)
	if a.remote.busy {
		t.Fatal("unpaired without review")
	}
	a.remote.pair.status = pairRemembered
	tt.Frame()
	if _, ok := tt.Find("本机授权码"); ok {
		t.Fatal("a paired device shouldn't display an empty code field")
	}
	if err := tt.Click("解除绑定"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.remote.pair.review || a.remote.busy || a.remote.pair.code != "" || !tt.HasText("确认解除") {
		t.Fatal("missing explicit review")
	}
	a.settingsOpen = false
	tt.Frame()
	if a.remote.pair.review {
		t.Fatal("stale confirmation after closing settings")
	}
	a.openSettings(settingsNetwork)
	tt.Frame()
	if err := tt.Click("重新绑定"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	a.remote.pair.code = "short"
	if err := tt.Click("绑定本机"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.remote.busy || a.remote.pair.code != "" || a.remote.pair.status != pairInvalid {
		t.Fatal("invalid code handling")
	}
	a.remote.pair.code = "ABCD2345EFGH67JK"
	a.remote.configure(remoteOptions{Origin: pairTestOrigin})
	if a.remote.pair != (remotePairState{}) {
		t.Fatal("previous origin pairing state retained")
	}
}
