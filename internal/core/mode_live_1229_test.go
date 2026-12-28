package core

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"douyin/internal/bili"
	"douyin/internal/dy"
	"douyin/internal/live"
	"douyin/internal/netproxy"
)

type fakePagedLiveBili struct {
	fakeLiveBili
	pages map[int][]bili.LiveRoom
}

func (f *fakePagedLiveBili) SearchLive(_ context.Context, _ string, page int) ([]bili.LiveRoom, bool, error) {
	_, hasNext := f.pages[page+1]
	return f.pages[page], hasNext, nil
}

func newTestDouyinClient(t *testing.T, profileDir string, signedIn bool, handler http.HandlerFunc) *dy.Client {
	t.Helper()
	if signedIn {
		if err := os.MkdirAll(profileDir, 0o700); err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal([]dy.Cookie{{Name: "sessionid", Value: "test-session", Domain: ".douyin.com", Path: "/"}})
		if err := os.WriteFile(filepath.Join(profileDir, "cookies.json"), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	srv := httptest.NewTLSServer(handler)
	t.Cleanup(srv.Close)

	tr := &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
		},
	}
	t.Cleanup(tr.CloseIdleConnections)

	cli, err := dy.NewAt(profileDir, tr)
	if err != nil {
		t.Fatal(err)
	}
	return cli
}

func attachTestDouyinClient(t *testing.T, c *Core, cli *dy.Client) {
	t.Helper()
	a, err := c.mode(ModeDouyin)
	if err != nil {
		t.Fatal(err)
	}
	a.(*dyMode).c = cli
}

// #1229: MyLive search includes Huya and Douyu alongside Bilibili and Douyin on
// page 1 (live rooms before offline) and pages Bilibili/Douyin on page 2 without
// re-querying or duplicating Huya/Douyu.
func TestLiveSearchIncludesHuyaAndDouyuWithoutPaginationDuplicates(t *testing.T) {
	var huyaCalls, douyuCalls atomic.Int32

	fb := &fakePagedLiveBili{
		pages: map[int][]bili.LiveRoom{
			1: {{RoomID: 101, Title: "B站赛事一", UName: "B站主播1", AreaName: "英雄联盟", Cover: "//i0.hdslb.com/101.jpg", LiveStatus: 1, Online: 52000}},
			2: {{RoomID: 102, Title: "B站赛事二", UName: "B站主播2", AreaName: "英雄联盟", Cover: "//i0.hdslb.com/102.jpg", LiveStatus: 1, Online: 18000}},
		},
	}
	swap(t, &newBiliService, func(bili.Config) tvBiliService { return fb })
	swap(t, &newLiveHTTPClient, func(*netproxy.Resolver) *http.Client {
		return &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				u := req.URL.String()
				switch {
				case strings.Contains(u, "search.cdn.huya.com"):
					huyaCalls.Add(1)
					return jsonHTTPResp(map[string]any{
						"response": map[string]any{"1": map[string]any{"docs": []map[string]any{
							{"room_id": 485503, "game_nick": "<em>Doinb</em>", "live_intro": "解说杯训练赛", "game_name": "英雄联盟", "game_screenshot": "https://huyaimg.msstatic.com/485503.jpg", "gameLiveOn": true, "game_activityCount": 230000},
							{"room_id": 999111, "game_nick": "休息虎牙", "live_intro": "明日再战", "game_name": "综合", "gameLiveOn": false},
						}}},
					}), nil
				case strings.Contains(u, "/japi/search/api/searchShow"):
					douyuCalls.Add(1)
					return jsonHTTPResp(map[string]any{
						"error": 0,
						"data": map[string]any{"relateShow": []map[string]any{
							{"rid": 5526219, "nickName": `<em class="keyword">南波儿</em>`, "roomName": "冲王者", "cateName": "英雄联盟", "roomSrc": "https://rpic.douyucdn.cn/5526219.jpg", "hot": "336.8万", "isLive": 1},
						}},
					}), nil
				default:
					return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader(""))}, nil
				}
			}),
		}
	})

	c := startCore(t, Config{})
	dyCli := newTestDouyinClient(t, c.env.profileDir, true, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/aweme/v1/web/live/search/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if offset := r.URL.Query().Get("offset"); offset == "" || offset == "0" {
			_, _ = w.Write([]byte(`{"status_code":0,"has_more":1,"cursor":20,"extra":{"logid":"log-1"},"data":[{"type":1,"lives":{"rawdata":"{\"id_str\":\"7001\",\"status\":2,\"title\":\"抖音峡谷第一页\",\"cover\":{\"url_list\":[\"https://p3.douyinpic.com/dy1.jpg\"]},\"owner\":{\"id_str\":\"u1\",\"nickname\":\"抖音主播1\",\"sec_uid\":\"sec1\",\"web_rid\":\"w201\"},\"stream_url\":{\"hls_pull_url\":\"https://pull.douyin.test/live1.m3u8\"}}"}}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"status_code":0,"has_more":0,"cursor":40,"extra":{"logid":"log-2"},"data":[{"type":1,"lives":{"rawdata":"{\"id_str\":\"7002\",\"status\":2,\"title\":\"抖音峡谷第二页\",\"cover\":{\"url_list\":[\"https://p3.douyinpic.com/dy2.jpg\"]},\"owner\":{\"id_str\":\"u2\",\"nickname\":\"抖音主播2\",\"sec_uid\":\"sec2\",\"web_rid\":\"w202\"},\"stream_url\":{\"hls_pull_url\":\"https://pull.douyin.test/live2.m3u8\"}}"}}]}`))
	})
	attachTestDouyinClient(t, c, dyCli)

	var page1 searchPage
	if code := call(t, c, "GET", "/api/v1/search?mode=live&q="+url.QueryEscape("LOL"), nil, &page1); code != http.StatusOK {
		t.Fatalf("search page 1 HTTP %d", code)
	}
	if len(page1.Sections) != 1 {
		t.Fatalf("page 1 sections = %+v", page1.Sections)
	}
	sec1 := page1.Sections[0]
	ids1 := make([]string, 0, len(sec1.Items))
	byID := map[string]MediaCard{}
	for _, it := range sec1.Items {
		if _, dup := byID[it.ID]; dup {
			t.Fatalf("duplicate item on page 1: %q in %+v", it.ID, sec1.Items)
		}
		ids1 = append(ids1, it.ID)
		byID[it.ID] = it
	}
	for _, want := range []string{"bilibili:101", "douyin:w201", "huya:485503", "huya:999111", "douyu:5526219"} {
		if !slices.Contains(ids1, want) {
			t.Fatalf("page 1 ids = %v, missing %q", ids1, want)
		}
	}
	if ids1[len(ids1)-1] != "huya:999111" {
		t.Fatalf("expected offline huya:999111 last, got order %v", ids1)
	}
	if hy := byID["huya:485503"]; hy.Author != "Doinb" || hy.Badge != "[虎牙] 直播中" || !strings.Contains(hy.Cover, "/api/v1/image?") {
		t.Fatalf("unexpected Huya card: %+v", hy)
	}
	if dyu := byID["douyu:5526219"]; dyu.Author != "南波儿" || dyu.Badge != "[斗鱼] 直播中" || !strings.Contains(dyu.Subtitle, "336.8万人气") {
		t.Fatalf("unexpected Douyu card: %+v", dyu)
	}
	if sec1.NextCursor == "" {
		t.Fatalf("expected non-empty NextCursor for page 2, got %+v", sec1)
	}

	var page2 searchPage
	q2 := "/api/v1/search?mode=live&q=" + url.QueryEscape("LOL") + "&cursor=" + url.QueryEscape(sec1.NextCursor)
	if code := call(t, c, "GET", q2, nil, &page2); code != http.StatusOK {
		t.Fatalf("search page 2 HTTP %d", code)
	}
	if len(page2.Sections) != 1 {
		t.Fatalf("page 2 sections = %+v", page2.Sections)
	}
	ids2 := make([]string, 0, len(page2.Sections[0].Items))
	for _, it := range page2.Sections[0].Items {
		if _, dup := byID[it.ID]; dup {
			t.Fatalf("page 2 repeated page 1 item %q: %+v", it.ID, page2.Sections[0].Items)
		}
		if strings.HasPrefix(it.ID, "huya:") || strings.HasPrefix(it.ID, "douyu:") {
			t.Fatalf("page 2 unexpectedly contained Huya/Douyu item: %+v", it)
		}
		ids2 = append(ids2, it.ID)
	}
	for _, want := range []string{"bilibili:102", "douyin:w202"} {
		if !slices.Contains(ids2, want) {
			t.Fatalf("page 2 ids = %v, missing %q", ids2, want)
		}
	}
	if huyaCalls.Load() != 1 || douyuCalls.Load() != 1 {
		t.Fatalf("expected Huya and Douyu to be queried only on page 1, got huya=%d douyu=%d", huyaCalls.Load(), douyuCalls.Load())
	}
}

// #1229: Signed-in Douyin followed streamers who are live appear in MyLive's
// live/all/douyin feeds, deduplicated against live-follows.json, and degrade
// gracefully when Douyin fails or signs out.
func TestLiveFeedIncludesSignedInDouyinFollowedLiveAndDeduplicates(t *testing.T) {
	var followTopCalls atomic.Int32
	var followTopFail atomic.Bool

	swap(t, &newBiliService, func(bili.Config) tvBiliService { return &fakeLiveBili{} })
	swap(t, &newLiveHTTPClient, func(*netproxy.Resolver) *http.Client {
		return &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				if strings.HasPrefix(req.URL.String(), "https://www.douyu.com/betard/9999") {
					return douyuBetardJSON(9999, 2, 0, "斗鱼主播", "休息中", "户外", "https://rpic.douyucdn.cn/9999.jpg"), nil
				}
				return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader(""))}, nil
			}),
		}
	})

	c := startCore(t, Config{})
	dyCli := newTestDouyinClient(t, c.env.profileDir, true, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/webcast/feed/follow_top/" {
			http.Error(w, "rate limited", http.StatusTooManyRequests)
			return
		}
		followTopCalls.Add(1)
		if followTopFail.Load() {
			http.Error(w, "upstream unavailable", http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status_code":0,"data":[{"web_rid":"w101","data":{"id_str":"r101","status":2,"title":"峡谷上分","cover":{"url_list":["https://p3.douyinpic.com/w101.jpg"]},"owner":{"id_str":"u101","nickname":"主播甲","sec_uid":"sec101","web_rid":"w101","avatar_thumb":{"url_list":["https://p3.douyinpic.com/a101.jpg"]}}}},{"web_rid":"w102","data":{"id_str":"r102","status":2,"title":"夜间歌会","cover":{"url_list":["https://p3.douyinpic.com/w102.jpg"]},"owner":{"id_str":"u102","nickname":"主播乙","sec_uid":"sec102","web_rid":"w102","avatar_thumb":{"url_list":["https://p3.douyinpic.com/a102.jpg"]}}}}]}`))
	})
	attachTestDouyinClient(t, c, dyCli)

	for _, ch := range []string{"live", "all", "douyin"} {
		var fp FeedPage
		if code := call(t, c, "GET", "/api/v1/modes/live/feed?channel="+ch, nil, &fp); code != http.StatusOK {
			t.Fatalf("feed %s HTTP %d", ch, code)
		}
		if len(fp.Items) != 2 || fp.Items[0].ID != "douyin:w101" || fp.Items[1].ID != "douyin:w102" {
			t.Fatalf("feed %s items = %+v, want [douyin:w101 douyin:w102]", ch, fp.Items)
		}
		if fp.Items[0].Badge != "[抖音] 直播中" || !fp.Items[0].IsLive || fp.Items[0].Author != "主播甲" {
			t.Fatalf("feed %s first card = %+v", ch, fp.Items[0])
		}
	}

	callsBeforeHuya := followTopCalls.Load()
	var huyaFeed FeedPage
	if code := call(t, c, "GET", "/api/v1/modes/live/feed?channel=huya", nil, &huyaFeed); code != http.StatusOK {
		t.Fatalf("feed huya HTTP %d", code)
	}
	if len(huyaFeed.Items) != 0 || followTopCalls.Load() != callsBeforeHuya {
		t.Fatalf("huya feed = %+v, followTopCalls delta = %d", huyaFeed.Items, followTopCalls.Load()-callsBeforeHuya)
	}

	a, err := c.mode(ModeLive)
	if err != nil {
		t.Fatal(err)
	}
	fs := a.(*liveMode).hub.Follows()
	for _, ch := range []live.Channel{
		{Platform: live.PlatformDouyin, RoomID: "w101", Name: "我的置顶备注", Group: "LOL", Pinned: true, RemarkLocked: true},
		{Platform: live.PlatformDouyu, RoomID: "9999", Name: "斗鱼主播", Group: "户外"},
	} {
		if _, _, err := fs.Add(ch); err != nil {
			t.Fatal(err)
		}
	}

	var liveDedup FeedPage
	if code := call(t, c, "GET", "/api/v1/modes/live/feed?channel=live", nil, &liveDedup); code != http.StatusOK {
		t.Fatalf("feed live dedup HTTP %d", code)
	}
	if len(liveDedup.Items) != 2 || liveDedup.Items[0].ID != "douyin:w101" || liveDedup.Items[0].Author != "我的置顶备注" || liveDedup.Items[0].Badge != "[抖音] 直播中" || liveDedup.Items[1].ID != "douyin:w102" {
		t.Fatalf("feed live dedup = %+v", liveDedup.Items)
	}

	var allDedup FeedPage
	if code := call(t, c, "GET", "/api/v1/modes/live/feed?channel=all", nil, &allDedup); code != http.StatusOK {
		t.Fatalf("feed all dedup HTTP %d", code)
	}
	if len(allDedup.Items) != 3 || allDedup.Items[0].ID != "douyin:w101" || allDedup.Items[1].ID != "douyin:w102" || allDedup.Items[2].ID != "douyu:9999" {
		t.Fatalf("feed all dedup = %+v", allDedup.Items)
	}

	followTopFail.Store(true)
	var degraded FeedPage
	if code := call(t, c, "GET", "/api/v1/modes/live/feed?channel=all", nil, &degraded); code != http.StatusOK || len(degraded.Items) != 2 {
		t.Fatalf("degraded feed HTTP %d items=%+v", code, degraded.Items)
	}

	followTopFail.Store(false)
	if err := dyCli.Logout(); err != nil {
		t.Fatal(err)
	}
	callsBeforeLogoutFeed := followTopCalls.Load()
	var signedOut FeedPage
	if code := call(t, c, "GET", "/api/v1/modes/live/feed?channel=all", nil, &signedOut); code != http.StatusOK || len(signedOut.Items) != 2 {
		t.Fatalf("signed-out feed HTTP %d items=%+v", code, signedOut.Items)
	}
	if followTopCalls.Load() != callsBeforeLogoutFeed {
		t.Fatalf("signed-out Douyin unexpectedly called follow_top")
	}
}
