package pandalive

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"douyin/internal/live"
)

const (
	verifiedLogin = `{"result":true,"loginInfo":{"userInfo":{"isLogin":true,"isAdult":true,"id":"test","nick":"샘플"}}}`
	ratedMedia    = `{"userId":"host","userIdx":42,"type":"free","isLive":true,"isAdult":true,"title":"music",
		"ivsThumbnail":"https://cdn.pandalive.co.kr/cover","userImg":"https://cdn.pandalive.co.kr/avatar"}`
	mixedList = `{"result":true,"page":{"total":49},"list":[` + ratedMedia + `,
		{"userId":"normal","type":"free","isLive":true,"isAdult":false,"title":"19+"},
		{"userId":"locked","type":"free","isLive":true,"isAdult":true,"isPw":true},
		{"userId":"paid","type":"ticket","isLive":true,"isAdult":true},
		{"userId":"blocked","type":"free","isLive":true,"isAdult":true,"blockService":true}]}`
)

func TestAdultRoomsVerifyBeforeFetching(t *testing.T) {
	login := signedIn
	p := NewProvider(&http.Client{Transport: transport(func(r *http.Request) *http.Response {
		if r.URL.String() != apiBase+loginEndpoint {
			t.Fatal("sent a list request without verification")
		}
		return reply(login)
	})})
	checkDenied := func(want error) {
		t.Helper()
		rooms, more, err := p.AdultRooms(t.Context(), "", 1)
		if !errors.Is(err, want) || len(rooms) != 0 || more || p.Verified() {
			t.Fatalf("unexpected permission state: rooms=%v more=%v verified=%v err=%v", rooms, more, p.Verified(), err)
		}
	}
	checkDenied(errUnverified)
	if _, err := p.SignIn(t.Context(), testCookies()); err != nil {
		t.Fatal(err)
	}
	checkDenied(errUnverified)
	for _, tc := range []struct {
		updated string
		want    error
	}{
		{signedIn, errUnverified},
		{guest, errExpired},
		{strings.Replace(verifiedLogin, `"test"`, `"other"`, 1), errExpired},
		{`{"result":true}`, errExpired},
	} {
		login = verifiedLogin
		if _, err := p.SignIn(t.Context(), testCookies()); err != nil || !p.Verified() {
			t.Fatalf("verified login failed: %v", err)
		}
		login = tc.updated
		checkDenied(tc.want)
		if (p.Account() == "") != (tc.want == errExpired) {
			t.Fatalf("unexpected account after %v", tc.want)
		}
	}
}

func TestAdultRoomsFilterAndPagination(t *testing.T) {
	var p *Provider
	var signOut, adultOnly bool
	p = NewProvider(&http.Client{Transport: transport(func(r *http.Request) *http.Response {
		switch r.URL.String() {
		case apiBase + loginEndpoint:
			return reply(verifiedLogin)
		case apiBase + "live/bj_list":
			return reply(`{"result":true}`)
		case apiBase + "live/index":
			if adultOnly {
				if r.FormValue("adultType") != "Y" || r.FormValue("searchVal") != "음악 & +" ||
					r.FormValue("limit") != "24" || r.FormValue("offset") != "24" {
					t.Fatalf("incorrect filtered page: %v", r.Form)
				}
			} else if r.FormValue("adultType") != "" {
				t.Fatal("unexpected rating filter")
			}
			if signOut {
				p.SignOut()
			}
			return reply(mixedList)
		default:
			t.Fatalf("unexpected endpoint %q", r.URL.Path)
			return nil
		}
	})})
	rooms, _, err := p.Rooms(t.Context(), 1)
	if err != nil || len(rooms) != 1 || rooms[0].RoomID != "normal" || rooms[0].IsAdult {
		t.Fatalf("guest list=%v err=%v", rooms, err)
	}
	if _, err := p.SignIn(t.Context(), testCookies()); err != nil {
		t.Fatal(err)
	}
	rooms, _, err = p.Rooms(t.Context(), 1)
	if err != nil || len(rooms) != 3 || !rooms[0].IsAdult || rooms[1].IsAdult || !rooms[2].PasswordRequired {
		t.Fatalf("verified list=%v err=%v", rooms, err)
	}
	found, err := p.SearchRooms(t.Context(), "music", 10)
	if err != nil || len(found) != 3 || found[0] != rooms[0] {
		t.Fatalf("verified search=%v err=%v", found, err)
	}
	adultOnly = true
	filtered, more, err := p.AdultRooms(t.Context(), " 음악 & + ", 2)
	if err != nil || !more || len(filtered) != 2 || !filtered[1].PasswordRequired || filtered[0] != rooms[0] ||
		filtered[0].Cover != "https://cdn.pandalive.co.kr/cover" || filtered[0].Avatar != "https://cdn.pandalive.co.kr/avatar" {
		t.Fatalf("filtered=%v more=%v err=%v", filtered, more, err)
	}
	signOut = true
	if got, _, err := p.AdultRooms(t.Context(), "음악 & +", 2); !errors.Is(err, context.Canceled) || len(got) != 0 || p.Verified() {
		t.Fatalf("stale response=%v err=%v", got, err)
	}
}

func TestPandaLiveRatingAtStatusAndPlayback(t *testing.T) {
	status := `{"result":true,"list":[{"userId":"host","userIdx":42,"media":` + ratedMedia + `}]}`
	p := NewProvider(&http.Client{Transport: transport(func(r *http.Request) *http.Response {
		switch r.URL.String() {
		case apiBase + loginEndpoint:
			return reply(verifiedLogin)
		case apiBase + "live/bj_list":
			return reply(status)
		case apiBase + "live/play":
			return reply(strings.Replace(playing, liveMedia, ratedMedia, 1))
		case stream:
			if r.Method != http.MethodGet || r.Header.Get("Cookie") != "" {
				t.Fatal("unexpected media credentials or method")
			}
			return reply("#EXTM3U\n")
		default:
			t.Fatalf("unexpected endpoint %q", r.URL.Path)
			return nil
		}
	})})
	if _, err := p.CheckStatus(t.Context(), "host"); !errors.Is(err, errUnverified) {
		t.Fatalf("guest status: %v", err)
	}
	if _, err := p.SignIn(t.Context(), testCookies()); err != nil {
		t.Fatal(err)
	}
	st, err := p.CheckStatus(t.Context(), "host")
	if err != nil || !st.IsAdult || st.Cover == "" || st.Avatar == "" {
		t.Fatalf("status=%v err=%v", st, err)
	}
	req := live.StreamRequest{RoomID: "host"}
	plan, err := p.ResolveStream(t.Context(), req)
	if err != nil || !plan.IsAdult || plan.HlsURL != stream {
		t.Fatalf("playback rating=%v err=%v", plan.IsAdult, err)
	}
	p.SignOut()
	status = profiles // The broadcaster changed the rating between lookup and playback.
	if plan, err := p.ResolveStream(t.Context(), req); !errors.Is(err, errUnverified) || plan.HlsURL != "" {
		t.Fatalf("unexpected playback after rating change: %v", err)
	}
}
