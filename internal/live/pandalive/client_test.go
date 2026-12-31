package pandalive

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"douyin/internal/live"
)

type transport func(*http.Request) *http.Response

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r), nil }

func reply(body string) *http.Response {
	return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

const (
	liveMedia = `{"userId":"host","userIdx":42,"userNick":"별","title":"음악","type":"free","isLive":true,"user":87}`
	profiles  = `{"result":true,"list":[{"userId":"host2","userIdx":27},{"userId":"host","userIdx":42,"userNick":"별","media":` + liveMedia + `}]}`
	stream    = "https://sample.playback.live-video.net/live.m3u8?token=test"
	playing   = `{"result":true,"media":` + liveMedia + `,"PlayList":{"hls":[{"url":"http://localhost/invalid"}],"hls2":[],"hls3":[{"url":"` + stream + `"}]}}`
)

func TestListAndSearch(t *testing.T) {
	calls := 0
	p := NewProvider(&http.Client{Transport: transport(func(r *http.Request) *http.Response {
		if r.URL.Path == "/v1/live/bj_list" {
			return reply(`{"result":true}`)
		}
		calls++
		if r.URL.String() != apiBase+"live/index" || r.Method != http.MethodPost || r.FormValue("orderBy") != "user" {
			t.Fatalf("unexpected request %v", r.URL)
		}
		if calls == 1 {
			if r.FormValue("limit") != "24" || r.FormValue("offset") != "24" || r.Form.Has("searchVal") {
				t.Fatalf("page: %v", r.Form)
			}
		} else if r.FormValue("searchVal") != "별 & +" || r.FormValue("limit") != "10" || r.FormValue("offset") != "0" {
			t.Fatalf("search: %v", r.Form)
		}
		return reply(`{"result":true,"page":{"total":49},"list":[` + liveMedia + `,
			{"userId":"../invalid","isLive":true,"type":"free"},
			{"userId":"ended","isLive":false,"type":"free"},
			{"userId":"hidden","isLive":true,"type":"free","isAdult":true},
			{"userId":"pw","isLive":true,"type":"free","isPw":true},
			{"userId":"ticket","isLive":true,"type":"ticket"}]}`)
	})})
	rooms, more, err := p.Rooms(t.Context(), 2)
	if err != nil || !more || len(rooms) != 2 || !rooms[1].PasswordRequired || rooms[0].Online != 87 || rooms[0].Anchor != "별" {
		t.Fatalf("rooms=%+v more=%t err=%v", rooms, more, err)
	}
	found, err := p.SearchRooms(t.Context(), "  별 & + ", 10)
	if err != nil || len(found) != 2 || found[0] != rooms[0] || !found[1].PasswordRequired {
		t.Fatalf("search=%+v err=%v", found, err)
	}
}

func TestResolveStream(t *testing.T) {
	for _, tc := range []struct {
		name, lookup, play string
		want               live.LiveState
	}{
		{"live", profiles, playing, live.StateLive},
		{"offline", `{"result":true,"list":[{"userId":"host","userIdx":42}]}`, "", live.StateOffline},
		{"ended", "", `{"result":false,"errorData":{"code":"castEnd"}}`, live.StateOffline},
		{"wrong host", `{"result":true,"list":[{"userId":"host2","userIdx":42}]}`, "", ""},
		{"locked", strings.Replace(profiles, `"type":"free"`, `"type":"free","isPw":true`, 1), "", ""},
		{"switched to ticket", "", strings.Replace(playing, "free", "ticket", 1), ""},
		{"redirected host", "", strings.Replace(playing, `"host"`, `"someone"`, 1), ""},
		{"wrong CDN", "", strings.Replace(playing, "live-video.net", "live-video.net.example.com", 1), ""},
		{"error", "", "bad json", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := NewProvider(&http.Client{Transport: transport(func(r *http.Request) *http.Response {
				if r.Header.Get("Origin") != origin || r.Header.Get("Cookie") != "" {
					t.Fatal("bad guest headers")
				}
				switch r.URL.Path {
				case "/live.m3u8":
					return reply("#EXTM3U\n#EXTINF:2,\nsegment.ts\n")
				case "/v1/live/bj_list":
					if r.FormValue("searchVal") != "host" {
						t.Fatal("wrong lookup")
					}
					if tc.lookup != "" {
						return reply(tc.lookup)
					}
					return reply(profiles)
				case "/v1/live/play":
					if tc.play == "" || r.Referer() != origin+"/play/host" || r.FormValue("action") != "watch" || r.FormValue("userId") != "42" {
						t.Fatal("unexpected watch request")
					}
					res := reply(tc.play)
					if tc.name == "ended" {
						res.StatusCode = http.StatusBadRequest
					}
					return res
				default:
					t.Fatal("unexpected endpoint")
				}
				return nil
			})})
			plan, err := p.ResolveStream(t.Context(), live.StreamRequest{RoomID: "host"})
			if (err != nil) != (tc.want == "") || plan.State != tc.want {
				t.Fatalf("state=%s err=%v", plan.State, err)
			}
			if tc.want == live.StateLive && (plan.HlsURL != stream || plan.Headers["Origin"] != origin || plan.Headers["Referer"] != origin+"/play/host") {
				t.Fatal("incomplete HLS plan")
			}
			if tc.want != live.StateLive && plan.HlsURL != "" {
				t.Fatal("unexpected stream")
			}
		})
	}
}

func testCookies() []*http.Cookie {
	return []*http.Cookie{
		{Name: "sessKey", Value: "sample", Domain: ".pandalive.co.kr", Path: "/", Secure: true, HttpOnly: true},
		{Name: "foreign", Value: "ignored", Domain: ".other.test"},
		{Name: "site", Value: "ignored", Domain: "www.pandalive.co.kr"},
		{Name: "old", Value: "ignored", Domain: "api.pandalive.co.kr", Expires: time.Unix(1, 0)},
	}
}

const signedIn = `{"result":true,"loginInfo":{"userInfo":{"isLogin":true,"nick":"테스트","id":"test"}}}`
const guest = `{"result":true,"loginInfo":{"userInfo":{"isLogin":false}}}`

func TestWebSession(t *testing.T) {
	login, play := guest, playing
	wantCookie := "sessKey=sample"
	p := NewProvider(&http.Client{Transport: transport(func(r *http.Request) *http.Response {
		if r.URL.String() == stream && r.Header.Get("Cookie") == "" {
			return reply("#EXTM3U\n#EXTINF:2,\nsegment.ts\n")
		}
		if r.URL.Host != "api.pandalive.co.kr" || r.Header.Get("Cookie") != wantCookie {
			t.Fatal("unexpected cookie scope")
		}
		switch r.URL.Path {
		case "/v1/member/login_info":
			return reply(login)
		case "/v1/live/bj_list":
			return reply(profiles)
		case "/v1/live/play":
			return reply(play)
		default:
			t.Fatal("unexpected route")
		}
		return nil
	})})
	if _, err := p.SignIn(t.Context(), testCookies()); !errors.Is(err, errNotSignedIn) || p.Account() != "" {
		t.Fatal("guest session counted as logged in")
	}
	login = signedIn
	if name, err := p.SignIn(t.Context(), testCookies()); err != nil || name != "테스트" || p.Account() != name {
		t.Fatalf("login: %q %v", name, err)
	}
	req := live.StreamRequest{RoomID: "host"}
	plan, err := p.ResolveStream(t.Context(), req)
	if err != nil || plan.HlsURL != stream || plan.Headers["Cookie"] != "" {
		t.Fatalf("signed-in playback: %v", err)
	}
	login, play = guest, guest
	if _, err := p.ResolveStream(t.Context(), req); err == nil || p.Account() != "" {
		t.Fatal("expired session retained")
	}
	login = signedIn
	if _, err := p.SignIn(t.Context(), testCookies()); err != nil {
		t.Fatal(err)
	}
	p.SignOut()
	wantCookie = ""
	if _, err := p.CheckStatus(t.Context(), "host"); err != nil || p.Account() != "" {
		t.Fatal("failed to return to guest mode")
	}
}

func TestSignOutCancelsPendingLogin(t *testing.T) {
	var p *Provider
	p = NewProvider(&http.Client{Transport: transport(func(r *http.Request) *http.Response {
		p.SignOut()
		return reply(signedIn)
	})})
	if _, err := p.SignIn(context.Background(), testCookies()); !errors.Is(err, context.Canceled) || p.Account() != "" {
		t.Fatal("signout did not discard late login")
	}
}
