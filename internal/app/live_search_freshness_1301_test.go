package app

import (
	"context"
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestDouyinSearchRefreshRefetchesStaleOfflineStreamer(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const stream = "https://stream.example.invalid/fresh-live.m3u8"
	var streamerLive atomic.Bool
	var discoverCalls, profileCalls atomic.Int32

	c, _ := fakeDouyin(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/aweme/v1/web/general/search/single/", "/aweme/v1/web/search/item/":
			fmt.Fprint(w, `{"status_code":0,"has_more":0,"cursor":0,"data":[]}`)
		case "/aweme/v1/web/live/search/":
			// Live search index still lags behind and returns no rooms.
			fmt.Fprint(w, `{"status_code":0,"has_more":0,"cursor":0,"data":[]}`)
		case "/aweme/v1/web/discover/search/":
			discoverCalls.Add(1)
			// User search index still reports stale live_status=0 even after live start.
			fmt.Fprint(w, `{"status_code":0,"has_more":0,"user_list":[{"user_info":{"sec_uid":"sec-new","uid":"301","nickname":"新开播主播","live_status":0}}]}`)
		case "/aweme/v1/web/user/profile/other/":
			profileCalls.Add(1)
			if streamerLive.Load() {
				fmt.Fprint(w, `{"status_code":0,"user":{"sec_uid":"sec-new","uid":"301","nickname":"新开播主播","live_status":1,"room_id_str":"901","room_data":"{\"id_str\":\"901\",\"status\":2,\"title\":\"刚开播\",\"owner\":{\"id_str\":\"301\",\"nickname\":\"新开播主播\",\"sec_uid\":\"sec-new\",\"web_rid\":\"w901\"}}"}}`)
				return
			}
			fmt.Fprint(w, `{"status_code":0,"user":{"sec_uid":"sec-new","uid":"301","nickname":"新开播主播","live_status":0}}`)
		case "/webcast/room/web/enter/":
			fmt.Fprint(w, `{"status_code":0,"data":{"room_status":0,"data":[{"id_str":"901","status":2,"title":"刚开播","owner":{"id_str":"301","nickname":"新开播主播","sec_uid":"sec-new","web_rid":"w901"},"stream_url":{"hls_pull_url":"`+stream+`"}}]}}`)
		default:
			http.NotFound(w, r)
		}
	})

	a := withRoots(&app{
		c:        c,
		pages:    []*page{stub("推荐", 1)},
		signedIn: true,
		posted:   make(chan func(), 64),
		openLive: func(_ context.Context, _ string, _ bool) (players, error) {
			vp, err := ui.NewVideoPlayer(still{})
			return players{vp: vp}, err
		},
	})
	tt := newTester(a)

	// 1. Initial search while streamer is offline.
	a.search("新开播主播")
	p := a.cur()
	drain(t, a, func() bool { return len(p.users) == 1 && p.done })
	tt.Frame()
	if tt.HasText("直播中") {
		t.Fatalf("offline streamer unexpectedly marked live: texts=%q", tt.Texts())
	}

	// 2. Streamer goes live, search index still reports stale offline, user refreshes search page.
	streamerLive.Store(true)
	a.refreshKey()
	drain(t, a, func() bool {
		return discoverCalls.Load() >= 2 && profileCalls.Load() >= 2 &&
			len(p.users) == 1 && p.users[0].Live != nil && p.done
	})
	tt.Frame()
	if !tt.HasText("直播中") || !tt.HasText("新开播主播") {
		t.Fatalf("refreshed search did not show live badge: texts=%q", tt.Texts())
	}
	if err := tt.Click("观看新开播主播的直播"); err != nil {
		t.Fatalf("click live streamer after refresh: %v; texts=%q", err, tt.Texts())
	}
	tt.Frame()
	if a.cur() == p || len(a.cur().list) != 1 || a.cur().list[0].v.Live == nil || a.cur().list[0].v.Live.WebRID != "w901" {
		t.Fatalf("clicking live streamer did not open room w901: cur=%+v", a.cur().list)
	}
}

func TestDouyinSearchLiveTabFallsBackWhenLiveIndexLags(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	c, _ := fakeDouyin(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/aweme/v1/web/live/search/":
			// Live search index lags behind live start and returns empty.
			fmt.Fprint(w, `{"status_code":0,"has_more":0,"cursor":0,"data":[]}`)
		case "/aweme/v1/web/discover/search/":
			// User search index also reports stale offline.
			fmt.Fprint(w, `{"status_code":0,"has_more":0,"user_list":[{"user_info":{"sec_uid":"sec-lag","uid":"401","nickname":"延迟主播","live_status":0}}]}`)
		case "/aweme/v1/web/user/profile/other/":
			// Real-time profile already shows live.
			fmt.Fprint(w, `{"status_code":0,"user":{"sec_uid":"sec-lag","uid":"401","nickname":"延迟主播","live_status":1,"room_id_str":"4010","room_data":"{\"id_str\":\"4010\",\"status\":2,\"title\":\"实时开播中\",\"owner\":{\"id_str\":\"401\",\"nickname\":\"延迟主播\",\"sec_uid\":\"sec-lag\",\"web_rid\":\"w4010\"}}"}}`)
		default:
			http.NotFound(w, r)
		}
	})

	liveRoot := stub("直播", 1)
	liveRoot.grid, liveRoot.liveOnly = true, true
	a := withRoots(&app{
		c:        c,
		pages:    []*page{stub("推荐", 1), liveRoot},
		signedIn: true,
		posted:   make(chan func(), 64),
	})
	tt := newTester(a)

	a.search("延迟主播")
	p := a.cur()
	drain(t, a, func() bool { return len(p.list) == 1 && len(p.users) == 1 && !p.fetching })
	tt.Frame()

	if !p.isLiveOnly() {
		t.Fatalf("expected liveOnly search page")
	}
	if len(p.list) != 1 || p.list[0].v.Live == nil || p.list[0].v.Live.WebRID != "w4010" {
		t.Fatalf("直播 tab fallback grid = %+v, want room w4010", p.list)
	}
	if !tt.HasText("直播中") || !tt.HasText("延迟主播") {
		t.Fatalf("直播 search header did not surface live streamer: texts=%q", tt.Texts())
	}
}

func TestDouyinSearchRefreshClearsStaleSearchLiveRooms(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	var liveActive atomic.Bool
	liveActive.Store(true)
	var liveSearchCalls atomic.Int32

	c, _ := fakeDouyin(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/aweme/v1/web/general/search/single/", "/aweme/v1/web/search/item/":
			fmt.Fprint(w, `{"status_code":0,"has_more":0,"cursor":0,"data":[]}`)
		case "/aweme/v1/web/discover/search/":
			fmt.Fprint(w, `{"status_code":0,"has_more":0,"user_list":[]}`)
		case "/aweme/v1/web/live/search/":
			liveSearchCalls.Add(1)
			if liveActive.Load() {
				fmt.Fprint(w, `{"status_code":0,"has_more":0,"cursor":0,"data":[{"type":1,"lives":{"rawdata":"{\"id_str\":\"808\",\"status\":2,\"title\":\"旧直播\",\"owner\":{\"id_str\":\"88\",\"nickname\":\"旧主播\",\"sec_uid\":\"sec-old\",\"web_rid\":\"w808\"},\"stream_url\":{\"hls_pull_url\":\"https://stream.example.invalid/808.m3u8\"}}"}}]}`)
				return
			}
			fmt.Fprint(w, `{"status_code":0,"has_more":0,"cursor":0,"data":[]}`)
		default:
			http.NotFound(w, r)
		}
	})

	a := withRoots(&app{
		c:        c,
		pages:    []*page{stub("推荐", 1)},
		signedIn: true,
		posted:   make(chan func(), 64),
	})
	tt := newTester(a)

	a.search("旧主播")
	p := a.cur()
	drain(t, a, func() bool { return len(p.searchLive) == 1 && p.done })
	tt.Frame()
	if !tt.HasText("直播中") || !tt.HasText("观看旧主播的直播") {
		t.Fatalf("expected 旧主播 in initial search live strip: %q", tt.Texts())
	}

	liveActive.Store(false)
	a.refreshKey()
	drain(t, a, func() bool { return liveSearchCalls.Load() >= 2 && len(p.searchLive) == 0 && p.done })
	tt.Frame()
	if tt.HasText("直播中") || tt.HasText("观看旧主播的直播") {
		t.Fatalf("stale searchLive room remained after refresh: %q", tt.Texts())
	}
}
