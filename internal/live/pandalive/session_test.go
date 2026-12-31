package pandalive

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"douyin/internal/live"
)

// loginSite answers as the website does: a guest answer hands out a new guest
// key, which the browser would then send in place of the login's.
type loginSite struct {
	t      *testing.T
	guests int               // how many of the next answers treat the login as a guest
	member string            // the member API's answer to a good key
	calls  map[string]int    // by path
	bodies map[string]string // other answers to a good key
}

func (s *loginSite) RoundTrip(r *http.Request) (*http.Response, error) {
	s.calls[r.URL.Path]++
	if r.URL.Path == "/live.m3u8" {
		return reply("#EXTM3U\n#EXTINF:2,\nsegment.ts\n"), nil
	}
	if s.guests > 0 || r.Header.Get("Cookie") != "sessKey=sample" {
		s.guests--
		res := reply(guest)
		res.Header.Set("Set-Cookie", "sessKey=visitor; path=/; domain=.pandalive.co.kr; secure")
		return res, nil
	}
	if r.URL.Path == "/v1/member/login_info" {
		if s.member == "" {
			return nil, errors.New("offline")
		}
		return reply(s.member), nil
	}
	body, ok := s.bodies[r.URL.Path]
	if !ok {
		s.t.Errorf("unexpected request %s", r.URL.Path)
	}
	return reply(body), nil
}

func signedInSite(t *testing.T) (*loginSite, *Provider) {
	t.Helper()
	s := &loginSite{t: t, member: verifiedLogin, calls: map[string]int{}, bodies: map[string]string{
		"/v1/live/bj_list":  profiles,
		"/v1/live/bookmark": `{"result":true,"list":[]}`,
		"/v1/live/play":     playing,
		"/v1/member/bj":     `{"result":true,"bjInfo":{"id":"host","idx":42},"isBookmark":false}`,
		"/v1/bookmark/add":  `{"result":true}`,
	}}
	p := NewProvider(&http.Client{Transport: s})
	if _, err := p.SignIn(t.Context(), testCookies()); err != nil {
		t.Fatal(err)
	}
	clear(s.calls)
	return s, p
}

func wantLogin(t *testing.T, p *Provider, session context.Context) {
	t.Helper()
	if p.Account() == "" || !p.Verified() || session.Err() != nil {
		t.Fatal("a good login was dropped")
	}
}

func TestGuestAnswerIsRecheckedWithTheSavedLogin(t *testing.T) {
	s, p := signedInSite(t)
	session := p.SessionContext()
	s.guests = 1
	if _, _, err := p.Following(t.Context(), 1); err != nil {
		t.Fatalf("one odd guest answer: %v", err)
	}
	wantLogin(t, p, session)
	if s.calls["/v1/member/login_info"] != 2 {
		t.Fatalf("login checks = %v, want one and its recheck", s.calls)
	}
	// The guest key must be gone from the running session as well.
	if _, _, err := p.Following(t.Context(), 1); err != nil || s.calls["/v1/member/login_info"] != 3 {
		t.Fatalf("the session kept the guest key: %v %v", err, s.calls)
	}

	s.guests = 2
	if _, _, err := p.Following(t.Context(), 1); !IsLoginExpired(err) || p.Account() != "" || session.Err() == nil {
		t.Fatalf("two guest answers in a row must end the session: %v", err)
	}
}

func TestSignInRechecksAGuestAnswer(t *testing.T) {
	s, p := signedInSite(t)
	p.SignOut()
	s.guests = 1
	if name, err := p.SignIn(t.Context(), testCookies()); err != nil || name == "" {
		t.Fatalf("one odd guest answer refused a saved login: %v", err)
	}
	p.SignOut()
	s.guests = 2
	if _, err := p.SignIn(t.Context(), testCookies()); !IsLoginExpired(err) || p.Account() != "" {
		t.Fatalf("guest counted as signed in: %v", err)
	}
}

func TestMissingLoginInfoIsTemporary(t *testing.T) {
	for _, body := range []string{
		`{"result":true}`,
		`{"result":true,"loginInfo":null}`,
		`{"result":true,"loginInfo":{}}`,
		`{"result":true,"loginInfo":{"userInfo":{"isCaptcha":false}}}`,
	} {
		s, p := signedInSite(t)
		session := p.SessionContext()
		s.member = body
		if _, err := p.Balance(t.Context()); err == nil || IsLoginExpired(err) {
			t.Errorf("%s: balance: %v", body, err)
		}
		if _, _, err := p.AdultRooms(t.Context(), "", 1); err == nil || IsLoginExpired(err) || NeedsVerification(err) {
			t.Errorf("%s: adult rooms: %v", body, err)
		}
		wantLogin(t, p, session)
		p.SignOut()
		if _, err := p.SignIn(t.Context(), testCookies()); err == nil || IsLoginExpired(err) || p.Account() != "" {
			t.Errorf("%s: sign in: %v", body, err)
		}
	}
}

func TestFailedRecheckKeepsTheLogin(t *testing.T) {
	for _, body := range []string{"", `{"result":true}`} { // offline, then no login state
		s, p := signedInSite(t)
		session := p.SessionContext()
		s.guests, s.member = 1, body
		if _, _, err := p.Following(t.Context(), 1); err == nil || IsLoginExpired(err) {
			t.Fatalf("%q: %v", body, err)
		}
		wantLogin(t, p, session)
	}
}

func TestGuestAnswerToAWatchIsAskedAgain(t *testing.T) {
	for _, refused := range []string{
		guest,
		`{"result":false,"errorData":{"code":"needLogin"},"loginInfo":{"userInfo":{"isLogin":false}}}`,
		`{"result":false,"errorData":{"code":"needLogin"}}`,
	} {
		s, p := signedInSite(t)
		session := p.SessionContext()
		s.bodies["/v1/live/play"] = refused
		plan, err := p.ResolveStream(t.Context(), live.StreamRequest{RoomID: "host"})
		if err == nil || plan.HlsURL != "" || s.calls["/v1/live/play"] != 2 || s.calls["/v1/member/login_info"] != 1 {
			t.Fatalf("%s: %v %v", refused, err, s.calls)
		}
		wantLogin(t, p, session) // the member API vouches for it
	}
}

func TestGuestAnswerNeverRepeatsAWrite(t *testing.T) {
	s, p := signedInSite(t)
	session := p.SessionContext()
	s.bodies["/v1/bookmark/add"] = guest
	if _, err := p.Bookmark(t.Context(), "host", BookmarkAdd); err == nil || IsLoginExpired(err) {
		t.Fatalf("bookmark: %v", err)
	}
	if s.calls["/v1/bookmark/add"] != 1 {
		t.Fatalf("bookmark sent %d times", s.calls["/v1/bookmark/add"])
	}
	wantLogin(t, p, session)
}

func TestAnotherAccountEndsTheSession(t *testing.T) {
	s, p := signedInSite(t)
	s.member = strings.Replace(verifiedLogin, `"id":"test"`, `"id":"other"`, 1)
	if _, _, err := p.Following(t.Context(), 1); !IsLoginExpired(err) || p.Account() != "" {
		t.Fatalf("another account's list was accepted: %v", err)
	}
}

func TestSignOutDuringRecheckWins(t *testing.T) {
	s, p := signedInSite(t)
	s.guests = 1
	p.current.client.Transport = transport(func(r *http.Request) *http.Response {
		res, _ := s.RoundTrip(r)
		p.SignOut()
		return res
	})
	if _, _, err := p.Following(t.Context(), 1); !errors.Is(err, context.Canceled) || p.Account() != "" {
		t.Fatalf("a late recheck brought the login back: %v", err)
	}
}
