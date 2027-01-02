package pandalive

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"douyin/internal/live"
)

func TestBookmarkGuardAndReadback(t *testing.T) {
	guestLogin := false
	info := `{"result":true,"bjInfo":{"id":"other","idx":99},"isBookmark":false}`
	writes := 0
	p := NewProvider(&http.Client{Transport: transport(func(r *http.Request) *http.Response {
		if r.Method != "POST" || r.Header.Get("Cookie") != "sessKey=sample" {
			t.Fatal("missing signed in session")
		}
		switch r.URL.String() {
		case apiBase + loginEndpoint:
			if guestLogin {
				return reply(guest)
			}
			return reply(signedIn)
		case apiBase + "member/bj":
			if r.Referer() != origin+"/channel/host/home/member" || r.FormValue("userId") != "host" {
				t.Fatal("incorrect profile")
			}
			return reply(info)
		case apiBase + "bookmark/add":
			writes++
			if r.FormValue("userIdx") != "99" || len(r.Form) != 1 {
				t.Fatal("wrong bookmark write")
			}
			return reply(`{"result":true}`)
		}
		t.Fatalf("unexpected request %s", r.URL)
		return nil
	})})
	ctx := t.Context()
	if _, err := p.Bookmark(ctx, "host", BookmarkAdd); !errors.Is(err, errNotSignedIn) {
		t.Fatal(err)
	}
	if _, err := p.SignIn(ctx, testCookies()); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{info, `{"result":true,"bjInfo":{"id":"host","idx":99}}`, `{"result":true,"bjInfo":{"id":"host"},"isBookmark":false}`} {
		info = bad
		if _, err := p.Bookmark(ctx, "host", BookmarkAdd); err == nil || writes != 0 {
			t.Fatal("changed unknown target")
		}
	}
	info = `{"result":true,"bjInfo":{"id":"host","idx":"99"},"isBookmark":false}`
	if ok, err := p.Bookmark(ctx, "host", BookmarkAdd); ok || !errors.Is(err, ErrBookmarkUnconfirmed) || writes != 1 {
		t.Fatal("false success or duplicate write")
	}
	guestLogin = true
	if _, err := p.Bookmark(ctx, "host", BookmarkAdd); !errors.Is(err, errExpired) || writes != 1 {
		t.Fatal("write after login expired")
	}
}

type bookmarkRelay struct {
	RemoteTransport
	t    *testing.T
	body string
}

func (b *bookmarkRelay) JSON(_ context.Context, method, path string, body, out any) error {
	v := body.(map[string]string)
	if method != "POST" || path != "/api/v1/play/interact" || len(v) != 3 || v["source"] != "live" || v["id"] != "pandalive:host" || v["action"] != BookmarkAdd {
		b.t.Fatal("incorrect remote bookmark request")
	}
	return json.Unmarshal([]byte(b.body), out)
}

func TestRemoteBookmark(t *testing.T) {
	b := &bookmarkRelay{t: t, body: `{"canFollow":true,"followed":true}`}
	r := NewRemote(b)
	defer r.Close()
	if on, err := r.Bookmark(t.Context(), "host", BookmarkAdd); !on || err != nil {
		t.Fatal(err)
	}
	for _, resp := range []string{`{}`, `{"canFollow":true}`, `{"canFollow":true,"followed":false}`} {
		b.body = resp
		if on, err := r.Bookmark(t.Context(), "host", BookmarkAdd); on || err == nil {
			t.Fatal("accepted malformed gateway reply")
		}
	}
	if _, err := r.Bookmark(t.Context(), "host", "follow"); err == nil {
		t.Fatal("accepted local action")
	}
}

func TestFollowingIncludesOfflineAndAccessibleLiveRooms(t *testing.T) {
	login := signedIn
	p := NewProvider(&http.Client{Transport: transport(func(r *http.Request) *http.Response {
		if r.Method != http.MethodPost || r.Header.Get("Cookie") != "sessKey=sample" {
			t.Fatal("expected the current PandaLive session")
		}
		switch r.URL.String() {
		case apiBase + loginEndpoint:
			return reply(login)
		case apiBase + "live/bookmark":
			if r.Referer() != origin+"/pick/bookmark" || r.FormValue("limit") != "20" ||
				r.FormValue("hideOnly") != "N" || !r.Form.Has("isLive") || r.FormValue("isLive") != "" {
				t.Fatalf("unexpected bookmark query %v", r.Form)
			}
			switch r.FormValue("offset") {
			case "0":
				return reply(`{"result":true,"page":{"total":21},"list":[
					{"userId":"away","userNick":"별","userImg":"https://cdn.pandalive.co.kr/avatar","media":null},
					{"userId":"host","thumbUrl":"https://cdn.pandalive.co.kr/live","media":` + liveMedia + `},
					{"userId":"blocked","blockService":true},
					{"userId":"../bad"},
					{"userId":"locked","media":{"isLive":true,"type":"free","isPw":true}},
					{"userId":"paid","media":{"isLive":true,"type":"fan"}},
					{"userId":"wrong","media":` + liveMedia + `}
				]}`)
			case "20":
				return reply(`{"result":true,"page":{"total":21},"list":[
					{"userId":"host","userNick":"샘플","userImg":"https://invalid.example.org/1","media":` + strings.Replace(ratedMedia, "{", `{"startTime":"2027-01-02 20:30:00",`, 1) + `}
				]}`)
			}
		}
		t.Fatalf("unexpected request %s %v", r.URL, r.Form)
		return nil
	})})
	ctx := t.Context()
	if _, _, err := p.Following(ctx, 1); !errors.Is(err, errNotSignedIn) {
		t.Fatalf("guest access: %v", err)
	}
	if _, err := p.SignIn(ctx, testCookies()); err != nil {
		t.Fatal(err)
	}
	rooms, more, err := p.Following(ctx, 1)
	if err != nil || !more || len(rooms) != 4 || !rooms[2].PasswordRequired || rooms[3].PandaRoomType != live.PandaFan {
		t.Fatalf("first page=%v more=%v err=%v", rooms, more, err)
	}
	if r := rooms[0]; r.Platform != live.PlatformPandaLive || r.State != live.StateOffline || r.RoomID != "away" ||
		r.Anchor != "별" || r.Avatar != "https://cdn.pandalive.co.kr/avatar" || r.Cover != r.Avatar {
		t.Fatalf("offline profile=%+v", r)
	}
	if r := rooms[1]; r.State != live.StateLive || r.Title != "음악" || r.Anchor != "별" || r.Online != 87 ||
		r.Cover != "https://cdn.pandalive.co.kr/live" {
		t.Fatalf("live profile=%+v", r)
	}
	if rooms, more, err = p.Following(ctx, 2); err != nil || more || len(rooms) != 0 {
		t.Fatalf("unverified last page=%v more=%v err=%v", rooms, more, err)
	}
	login = verifiedLogin
	if _, err = p.SignIn(ctx, testCookies()); err != nil {
		t.Fatal(err)
	}
	rooms, more, err = p.Following(ctx, 2)
	if err != nil || more || len(rooms) != 1 || !rooms[0].IsAdult || rooms[0].Avatar != "https://cdn.pandalive.co.kr/avatar" ||
		rooms[0].Cover != "https://cdn.pandalive.co.kr/cover" {
		t.Fatalf("verified last page=%v more=%v err=%v", rooms, more, err)
	}
	if want := time.Date(2027, 1, 2, 11, 30, 0, 0, time.UTC); !rooms[0].StartedAt.Equal(want) {
		t.Fatalf("on air since %v, want %v", rooms[0].StartedAt, want)
	}
	login = guest
	if rooms, _, err = p.Following(ctx, 1); !errors.Is(err, errExpired) || len(rooms) != 0 {
		t.Fatalf("expired session: %v err=%v", rooms, err)
	}
}

func TestFollowingDiscardsPreviousAccount(t *testing.T) {
	var p *Provider
	p = NewProvider(&http.Client{Transport: transport(func(r *http.Request) *http.Response {
		if r.URL.String() == apiBase+loginEndpoint {
			return reply(signedIn)
		}
		p.SignOut()
		return reply(profiles)
	})})
	if _, err := p.SignIn(t.Context(), testCookies()); err != nil {
		t.Fatal(err)
	}
	if rooms, _, err := p.Following(t.Context(), 1); !errors.Is(err, context.Canceled) || len(rooms) != 0 {
		t.Fatalf("previous account response=%v err=%v", rooms, err)
	}
}
