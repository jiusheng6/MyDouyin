package pandalive

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"douyin/internal/live"
)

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
					{"userId":"host","userNick":"샘플","userImg":"https://invalid.example.org/1","media":` + ratedMedia + `}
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
	if err != nil || !more || len(rooms) != 3 || !rooms[2].PasswordRequired {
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
