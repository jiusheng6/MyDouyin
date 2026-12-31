package plugin

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func acfunFixtureServer(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/rest/pc-direct/rank/channel":
			if got := r.URL.Query().Get("pCursor"); got != "1" {
				t.Errorf("rank pCursor = %q, want 1", got)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"result": 0, "rankList": []any{
				map[string]any{
					"contentId": "ac12345678", "contentTitle": "测试推荐视频", "videoCover": "https://img.acfun.cn/cover.jpg",
					"viewCount": 1234, "channelName": "动画", "durationMillis": 90000, "userName": "测试UP主", "userId": 42,
				},
			}})
		case "/rest/pc-direct/search/video":
			if r.URL.Query().Get("keyword") != "猫" {
				t.Errorf("search keyword = %q", r.URL.Query().Get("keyword"))
			}
			if r.URL.Query().Get("pCursor") == "2" {
				_ = json.NewEncoder(w).Encode(map[string]any{"result": 0, "pageNum": 20, "pageSize": 1, "totalNum": 2, "videoList": []any{
					map[string]any{"contentId": 12345679, "title": "猫咪第二页", "coverUrl": "https://img.acfun.cn/cat-2.jpg", "viewCount": 77},
				}})
				return
			}
			// Real AcFun search returns pageNum = total pages (20), never current page.
			_ = json.NewEncoder(w).Encode(map[string]any{"result": 0, "pageNum": 20, "pageSize": 1, "totalNum": 2, "videoList": []any{
				map[string]any{"contentId": 12345678, "title": "猫咪测试结果", "coverUrl": "https://img.acfun.cn/cat.jpg", "viewCount": 88, "playDuration": "01:20", "userName": "猫咪UP", "userId": 71},
			}})
		case "/rest/pc-direct/channel/resource/query/match":
			body, _ := io.ReadAll(r.Body)
			values, _ := url.ParseQuery(string(body))
			cid, _ := strconv.Atoi(values.Get("channelId"))
			pageNum, _ := strconv.Atoi(values.Get("page"))
			if cid <= 0 || pageNum <= 0 || r.Method != http.MethodPost {
				_ = json.NewEncoder(w).Encode(map[string]any{"result": 21, "error_msg": "bad form"})
				return
			}
			sortField := values.Get("sortField")
			sortOff := 0
			if sortField == "createTime" {
				sortOff = 500000
			}
			items := make([]any, 0, 2)
			for j := 0; j < 2; j++ {
				dougaID := cid*1000000 + sortOff + pageNum*100 + j + 1
				items = append(items, map[string]any{
					"dougaId": strconv.Itoa(dougaID), "title": fmt.Sprintf("频道%d-%s-第%d页-%d", cid, sortField, pageNum, j+1),
					"coverUrl": "https://img.acfun.cn/feed.jpg", "viewCount": 321, "durationMillis": 65000, "danmakuCount": 12,
					"user":    map[string]any{"id": "88", "name": "分区UP" + values.Get("channelId"), "headUrl": "https://img.acfun.cn/up.jpg"},
					"channel": map[string]any{"name": "动画", "parentName": "动画"},
				})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"result": 0, "total": 10000, "feed": items})
		case "/rest/pc-direct/new-danmaku/list":
			body, _ := io.ReadAll(r.Body)
			values, _ := url.ParseQuery(string(body))
			if values.Get("resourceId") != "555666" || values.Get("resourceType") != "9" {
				t.Errorf("danmaku form = %s", body)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"result": 0, "totalCount": 2, "danmakus": []any{
				map[string]any{"body": "第一条", "position": 12, "color": 16777215, "mode": 1},
				map[string]any{"body": "第二条", "position": 34, "color": 16711680, "mode": 5},
			}})
		case "/rest/pc-direct/comment/list":
			if r.URL.Query().Get("page") == "2" {
				_ = json.NewEncoder(w).Encode(map[string]any{"result": 0, "curPage": 2, "totalPage": 2, "pcursor": "no_more", "rootComments": []any{}})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"result": 0, "curPage": 1, "totalPage": 2, "pcursor": "no_more", "rootComments": []any{
				map[string]any{
					"commentId": 901, "userName": "测试用户", "userId": 71, "content": "这是一条评论", "likeCount": 7,
					"subCommentCount": 1, "isLiked": true, "headUrl": []any{map[string]any{"cdn": "img", "url": "https://img.acfun.cn/avatar-real.jpg"}},
				},
			}})
		case "/rest/pc-direct/emotion/getUserEmotion":
			_ = json.NewEncoder(w).Encode(map[string]any{"result": 0, "emotionPackageList": []any{
				map[string]any{"id": 89, "name": "摸摸狗精灵娘", "emotions": []any{
					map[string]any{"id": 2789, "name": "大赞", "smallImageInfo": map[string]any{
						"thumbnailImageCdnUrl": "http://tx-free-imgs2.acfun.cn/e2789.gif",
						"thumbnailImage":       map[string]any{"cdnUrls": []any{map[string]any{"url": "http://tx-free-imgs2.acfun.cn/e2789.gif"}}},
					}},
					map[string]any{"id": 1656, "name": "迷你AC", "smallImageInfo": map[string]any{
						"thumbnailImage": map[string]any{"cdnUrls": []any{map[string]any{"url": "https://img.acfun.cn/e1656.png"}}},
					}},
				}},
			}})
		case "/rest/pc-direct/user/userInfo":
			_ = json.NewEncoder(w).Encode(map[string]any{"result": 0, "profile": map[string]any{
				"userId": 6062788, "name": "在下淘子", "headUrl": "https://img.acfun.cn/up-head.jpg",
				"signature": "签名内容", "ipLocation": "天津", "likeCount": 1234, "contentCount": "279", "following": "69", "isFollowing": false,
			}})
		case "/rest/pc-direct/relation/getCounts":
			_ = json.NewEncoder(w).Encode(map[string]any{"result": 0, "fanCount": 30293, "followingCount": 69})
		case "/u/6062788":
			if r.URL.Query().Get("quickViewId") != "ac-space-video-list" || r.URL.Query().Get("ajaxpipe") != "1" {
				t.Errorf("user works query = %s", r.URL.RawQuery)
			}
			pgNum, _ := strconv.Atoi(r.URL.Query().Get("page"))
			if pgNum <= 0 {
				pgNum = 1
			}
			orderOff := 0
			if r.URL.Query().Get("order") == "hotest" {
				orderOff = 500000
			}
			var b strings.Builder
			b.WriteString(`<div id="ac-space-video-list">`)
			for j := 0; j < 20; j++ {
				id := pgNum*100000 + orderOff + j + 1
				fmt.Fprintf(&b, `<a href="/v/ac%d" target="_blank" class="ac-space-video weblog-item"><figure class="video"><img src="https://img.acfun.cn/u-%d.jpg?imageView2/1/w/384/h/240"/><figcaption><p class="title line" title="作品%d &amp; 测试">x</p><p class="play-info">观看%d • 弹幕7 </p><p class="date">2026/12/28</p></figcaption></figure></a>`, id, id, id, 1000+j)
			}
			b.WriteString(`</div>`)
			_ = json.NewEncoder(w).Encode(map[string]any{"html": b.String()})
			_, _ = w.Write([]byte(`/*<!-- fetch-stream -->*/`))
		case "/rest/pc-direct/comment/sublist":
			_ = json.NewEncoder(w).Encode(map[string]any{"result": 0, "curPage": 1, "totalPage": 1, "pcursor": "no_more", "subComments": []any{
				map[string]any{"commentId": 902, "userName": "回复用户", "content": "这是一条回复", "likeCount": 1, "headUrl": []any{"https://img.acfun.cn/reply.jpg"}},
			}})
		case "/api/channel/list":
			if r.URL.Query().Get("pcursor") == "1" {
				_ = json.NewEncoder(w).Encode(map[string]any{"channelListData": map[string]any{"pcursor": "no_more", "liveList": []any{
					map[string]any{"authorId": "173621", "liveId": "live-2", "title": "第二直播间", "onlineCount": 88, "formatOnlineCount": "88", "coverUrls": []string{"https://img.acfun.cn/live-2.jpg"}, "user": map[string]any{"id": "u2", "name": "主播二", "headUrl": "https://img.acfun.cn/u2.jpg"}, "type": map[string]any{"name": "音乐"}},
				}}})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"channelListData": map[string]any{"pcursor": "1", "liveList": []any{
				map[string]any{"authorId": "173620", "liveId": "live-1", "title": "测试直播间", "onlineCount": 1234, "formatOnlineCount": "1.2万", "coverUrls": []string{"https://img.acfun.cn/live-small.jpg?imageView2/1/w/198/h/111", "https://img.acfun.cn/live-original.jpg"}, "user": map[string]any{"id": "u1", "name": "主播一", "headUrl": "https://img.acfun.cn/u1.jpg"}, "type": map[string]any{"name": "游戏"}},
			}}})
		case "/api/live/info":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"result": 0, "authorId": r.URL.Query().Get("authorId"), "liveId": "live-1", "title": "测试直播间",
				"onlineCount": 1234, "formatOnlineCount": "1.2万",
				"coverUrls": []string{"https://img.acfun.cn/live-small.jpg?imageView2/1/w/198/h/111", "https://img.acfun.cn/live-original.jpg"},
				"user":      map[string]any{"id": "u1", "name": "主播一", "headUrl": "https://img.acfun.cn/u1.jpg"},
				"type":      map[string]any{"name": "游戏"},
			})
		case "/rest/app/visitor/login":
			_ = json.NewEncoder(w).Encode(map[string]any{"result": 0, "userId": "visitor-1", "acfun.api.visitor_st": "visitor-st-1"})
		case "/rest/zt/live/web/startPlay":
			body, _ := io.ReadAll(r.Body)
			values, _ := url.ParseQuery(string(body))
			if values.Get("authorId") != "173620" || values.Get("pullStreamType") != "FLV" {
				t.Errorf("startPlay form = %s", body)
			}
			playRes, _ := json.Marshal(map[string]any{"liveAdaptiveManifest": []any{map[string]any{"adaptationSet": []any{map[string]any{"representation": []any{
				map[string]any{"id": "low", "level": "1", "name": "高清", "bitrate": 1000, "url": "http://" + r.Host + "/media/live-low.flv"},
				map[string]any{"id": "high", "level": "2", "name": "蓝光 4M", "bitrate": 4000, "url": "http://" + r.Host + "/media/live-high.flv"},
			}}}}}})
			_ = json.NewEncoder(w).Encode(map[string]any{"result": 1, "data": map[string]any{"videoPlayRes": string(playRes)}})
		case "/media/live-low.flv", "/media/live-high.flv":
			w.Header().Set("Content-Type", "video/x-flv")
			_, _ = w.Write([]byte("FLV\x01\x05fixture"))
		case "/media/720.m3u8", "/media/540.m3u8":
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			_, _ = w.Write([]byte("#EXTM3U\n#EXT-X-TARGETDURATION:6\n#EXTINF:6,\nsegment.ts\n"))
		case "/v/ac12345678":
			w.Header().Set("Content-Type", "text/html")
			ksPlayJSON, _ := json.Marshal(map[string]any{"adaptationSet": []any{map[string]any{"representation": []any{
				map[string]any{"id": 1, "url": "http://" + r.Host + "/media/720.m3u8", "backupUrl": []string{"http://backup.acfun.cn/720.m3u8"}, "qualityType": "720p", "qualityLabel": "720P", "width": 720, "height": 1280},
				map[string]any{"id": 2, "url": "http://" + r.Host + "/media/540.m3u8", "qualityType": "540p", "qualityLabel": "540P", "width": 540, "height": 960},
			}}}})
			videoInfo := map[string]any{
				"dougaId": "12345678", "currentVideoId": 555666, "title": "测试视频详情", "description": "详情描述", "coverUrl": "https://img.acfun.cn/detail.jpg",
				"danmakuCount": 2, "commentCountRealValue": 1, "channel": map[string]any{"name": "动画"}, "user": map[string]any{"name": "UP主", "headUrl": "https://img.acfun.cn/avatar.jpg"},
				"currentVideoInfo": map[string]any{"id": "555666", "durationMillis": 90000, "ksPlayJson": string(ksPlayJSON)},
			}
			encoded, _ := json.Marshal(videoInfo)
			_, _ = fmt.Fprintf(w, `<html><script>window.videoInfo = %s;</script></html>`, encoded)
		default:
			http.NotFound(w, r)
		}
	}))
}

func installAcFunPlugin(t *testing.T) *Registry {
	t.Helper()
	reg, err := NewRegistry(RegistryOptions{
		PluginsDir: filepath.Join(t.TempDir(), "plugins"),
		ProfileDir: filepath.Join(t.TempDir(), "profile"),
	})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	bundle, ok := BuiltinBundle("acfun")
	if !ok {
		reg.Close()
		t.Fatal("BuiltinBundle(acfun) returned false")
	}
	if _, err := reg.Install(bundle); err != nil {
		reg.Close()
		t.Fatalf("Install(acfun): %v", err)
	}
	return reg
}

func TestAcFunPluginBehavior(t *testing.T) {
	srv := acfunFixtureServer(t)
	defer srv.Close()
	reg := installAcFunPlugin(t)
	defer reg.Close()

	seed := SeedMarketItems()
	var found *MarketItem
	for _, item := range seed {
		if item.ID == "acfun" {
			copy := item
			found = &copy
			break
		}
	}
	if found == nil || found.Group != GroupVideoCommunity || !found.Official || len(found.IconPNG) == 0 || !strings.Contains(found.Description, "直播") {
		t.Fatalf("AcFun market seed missing or malformed: %+v", found)
	}

	manifest, ok := reg.Manifest("acfun")
	if !ok {
		t.Fatal("AcFun manifest missing after install")
	}
	for input, wantID := range map[string]string{
		"ac12345678":                        "ac12345678",
		"https://www.acfun.cn/v/ac12345678": "ac12345678",
		"https://live.acfun.cn/live/173620": "/live/173620",
	} {
		itemID, _, _, matched := manifest.MatchOpen(input)
		if !matched || itemID != wantID {
			t.Fatalf("MatchOpen(%q) = %q, matched=%v, want %q", input, itemID, matched, wantID)
		}
	}
	for _, input := range []string{"12345", "2026 搞笑"} {
		if _, _, _, matched := manifest.MatchOpen(input); matched {
			t.Fatalf("MatchOpen(%q) unexpectedly matched", input)
		}
	}

	inst, err := reg.NewInstance("acfun", RuntimeConfig{BaseURL: srv.URL, Direct: true})
	if err != nil {
		t.Fatalf("NewInstance: %v", err)
	}
	defer inst.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	home, err := inst.HomeFeed(ctx, "")
	if err != nil || len(home.Sections) < 2 {
		t.Fatalf("HomeFeed = sections %d, err %v", len(home.Sections), err)
	}
	var liveShelf *FeedSection
	for i := range home.Sections {
		if home.Sections[i].ID == "live" {
			liveShelf = &home.Sections[i]
		}
	}
	if liveShelf == nil || len(liveShelf.Cards) != 1 || liveShelf.Cards[0].ID != "live:173620" || liveShelf.Cards[0].PosterURL != "https://img.acfun.cn/live-original.jpg" {
		t.Fatalf("HomeFeed live shelf = %+v", liveShelf)
	}

	search, err := inst.BrowseCatalog(ctx, BrowseQuery{Query: "猫", Page: 1, Limit: 1})
	if err != nil || len(search.Cards) != 1 || search.Cards[0].Title != "猫咪测试结果" || !search.HasMore {
		t.Fatalf("BrowseCatalog search page 1 = %+v, err %v", search, err)
	}
	search2, err := inst.BrowseCatalog(ctx, BrowseQuery{Query: "猫", Page: 2, Limit: 1})
	if err != nil || len(search2.Cards) != 1 || search2.Cards[0].Title != "猫咪第二页" || search2.HasMore {
		t.Fatalf("BrowseCatalog search page 2 = %+v, err %v", search2, err)
	}
	category, err := inst.BrowseCatalog(ctx, BrowseQuery{Kind: "anime", Page: 1, Limit: 1})
	if err != nil || len(category.Cards) != 2 || category.Cards[0].DurationSec != 65 || !category.HasMore {
		t.Fatalf("BrowseCatalog category page 1 = %+v, err %v", category, err)
	}
	categoryPage2, err := inst.BrowseCatalog(ctx, BrowseQuery{Kind: "anime", Page: 2, Limit: 1})
	if err != nil || len(categoryPage2.Cards) != 2 || !categoryPage2.HasMore || categoryPage2.Cards[0].ID == category.Cards[0].ID {
		t.Fatalf("BrowseCatalog category page 2 = %+v, err %v", categoryPage2, err)
	}
	livePage2, err := inst.BrowseCatalog(ctx, BrowseQuery{Kind: "live", Page: 2, Limit: 1})
	if err != nil || len(livePage2.Cards) != 1 || livePage2.Cards[0].ID != "live:173621" || livePage2.HasMore {
		t.Fatalf("BrowseCatalog live page 2 = %+v, err %v", livePage2, err)
	}
	suggestions, err := inst.Suggest(ctx, "猫")
	if err != nil || len(suggestions) != 1 || !suggestions[0].Playable {
		t.Fatalf("Suggest = %+v, err %v", suggestions, err)
	}
	emptySuggestions, err := inst.Suggest(ctx, "")
	if err != nil || len(emptySuggestions) == 0 {
		t.Fatalf("Suggest empty = %+v, err %v", emptySuggestions, err)
	}
	for _, s := range emptySuggestions {
		if strings.Contains(s.Subtitle, "__live") {
			t.Fatalf("Suggest exposed internal channelId: %+v", s)
		}
	}

	detail, err := inst.Detail(ctx, "ac12345678")
	if err != nil || detail.Card.Title != "测试视频详情" || !detail.Card.Playable {
		t.Fatalf("Detail = %+v, err %v", detail, err)
	}
	resolved, err := inst.ResolveEpisode(ctx, "ac12345678")
	if err != nil || len(resolved.Lines) != 2 || resolved.Lines[0].URLKind != "hls" || resolved.Lines[0].ProviderID == resolved.Lines[1].ProviderID || len(resolved.Lines[0].BackupURLs) != 1 {
		t.Fatalf("ResolveEpisode = %+v, err %v", resolved, err)
	}
	stream, err := inst.ResolvePlayable(ctx, "ac12345678", "540p")
	if err != nil || !strings.HasSuffix(stream.StreamURL, "/media/540.m3u8") || stream.ProviderID != "540p" || stream.Headers["Referer"] == "" {
		t.Fatalf("ResolvePlayable = %+v, err %v", stream, err)
	}
	mediaResponse, err := inst.MediaClient().Get(stream.StreamURL)
	if err != nil {
		t.Fatalf("stream GET: %v", err)
	}
	mediaResponse.Body.Close()
	if mediaResponse.StatusCode != http.StatusOK {
		t.Fatalf("stream status = %d", mediaResponse.StatusCode)
	}

	danmaku, err := inst.Danmaku(ctx, DanmakuRequest{EpisodeID: "ac12345678"})
	if err != nil || len(danmaku) != 2 || danmaku[0].TimeMs != 12 {
		t.Fatalf("Danmaku = %+v, err %v", danmaku, err)
	}
	commenter, ok := inst.(Commenter)
	if !ok {
		t.Fatal("AcFun instance does not implement Commenter")
	}
	comments, err := commenter.Comments(ctx, "ac12345678", "", "", "")
	if err != nil || len(comments.Comments) != 1 || comments.Comments[0].Text != "这是一条评论" || comments.Comments[0].Avatar != "https://img.acfun.cn/avatar-real.jpg" || comments.Cursor != "2" || !comments.HasMore {
		t.Fatalf("Comments = %+v, err %v", comments, err)
	}
	replies, err := commenter.Comments(ctx, "ac12345678", "", comments.Comments[0].ID, "")
	if err != nil || len(replies.Replies) != 1 || replies.Replies[0].Text != "这是一条回复" || replies.Replies[0].Avatar != "https://img.acfun.cn/reply.jpg" || replies.ReplyHasMore {
		t.Fatalf("Replies = %+v, err %v", replies, err)
	}

	liveDetail, err := inst.Detail(ctx, "live:173620")
	if err != nil || liveDetail.Card.ContentKind != "live" || liveDetail.Card.ID != "live:173620" {
		t.Fatalf("Live detail = %+v, err %v", liveDetail, err)
	}
	liveEpisodes, err := inst.Episodes(ctx, "/live/173620", 0, 1)
	if err != nil || len(liveEpisodes.Episodes) != 1 || liveEpisodes.Episodes[0].Token != "live:173620" {
		t.Fatalf("Live episodes = %+v, err %v", liveEpisodes, err)
	}
	liveResolved, err := inst.ResolveEpisode(ctx, "live:173620")
	if err != nil || len(liveResolved.Lines) != 2 || !liveResolved.Lines[0].IsLiveStream() {
		t.Fatalf("Live ResolveEpisode = %+v, err %v", liveResolved, err)
	}
	liveStream, err := inst.ResolvePlayable(ctx, "/live/173620", "live_1")
	if err != nil || !liveStream.IsLiveStream() || liveStream.URLKind != "live" || liveStream.ProviderID != "live_1" || !strings.HasSuffix(liveStream.StreamURL, "live-low.flv") {
		t.Fatalf("Live ResolvePlayable = %+v, err %v", liveStream, err)
	}
	liveResponse, err := inst.MediaClient().Get(liveStream.StreamURL)
	if err != nil {
		t.Fatalf("live stream GET: %v", err)
	}
	liveBytes, _ := io.ReadAll(io.LimitReader(liveResponse.Body, 16))
	liveResponse.Body.Close()
	if liveResponse.StatusCode != http.StatusOK || !strings.HasPrefix(string(liveBytes), "FLV") {
		t.Fatalf("live stream status=%d prefix=%q", liveResponse.StatusCode, liveBytes)
	}
	liveComments, err := commenter.Comments(ctx, "live:173620", "", "", "")
	if err != nil || len(liveComments.Comments) != 0 || liveComments.HasMore {
		t.Fatalf("Live comments = %+v, err %v", liveComments, err)
	}
	liveDanmaku, err := inst.Danmaku(ctx, DanmakuRequest{EpisodeID: "live:173620"})
	if err != nil || len(liveDanmaku) != 0 {
		t.Fatalf("Live danmaku = %+v, err %v", liveDanmaku, err)
	}
}

func TestAcFunVideoLayoutContract(t *testing.T) {
	srv := acfunFixtureServer(t)
	defer srv.Close()
	reg := installAcFunPlugin(t)
	defer reg.Close()

	manifest, ok := reg.Manifest("acfun")
	if !ok {
		t.Fatal("AcFun manifest missing after install")
	}
	if manifest.Layout != LayoutVideo || manifest.CardAspect != "16:9" || manifest.Version != "0.1.5" {
		t.Fatalf("AcFun video layout manifest = layout %q cardAspect %q version %q", manifest.Layout, manifest.CardAspect, manifest.Version)
	}
	for _, ch := range manifest.Channels {
		if ch.Icon == "" || len(manifest.Icons[ch.Icon]) == 0 {
			t.Fatalf("channel %s missing bundled icon %q", ch.ID, ch.Icon)
		}
	}

	inst, err := reg.NewInstance("acfun", RuntimeConfig{BaseURL: srv.URL, Direct: true})
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	home, err := inst.HomeFeed(ctx, "")
	if err != nil || len(home.Sections) == 0 || home.Sections[0].CardAspect != "16:9" {
		t.Fatalf("HomeFeed card_aspect = %+v, err %v", home.Sections, err)
	}
	hot, err := inst.BrowseCatalog(ctx, BrowseQuery{Kind: "anime", Page: 1, Sort: "rankScore"})
	if err != nil || len(hot.Cards) != 2 || !hot.HasMore || hot.CardAspect != "16:9" {
		t.Fatalf("hot page 1 = %+v, err %v", hot, err)
	}
	c := hot.Cards[0]
	if len(c.Actors) == 0 || c.Actors[0] != "分区UP1" || c.AuthorID != "88" || c.DurationSec != 65 || c.HeatValue != 321 {
		t.Fatalf("video card metadata = %+v, want nested user/author_id/duration/heat", c)
	}
	page2, err := inst.BrowseCatalog(ctx, BrowseQuery{Kind: "anime", Page: 2, Sort: "rankScore"})
	if err != nil || len(page2.Cards) != 2 || !page2.HasMore || page2.Cards[0].ID == hot.Cards[0].ID {
		t.Fatalf("anime page 2 should paginate with fresh items: %+v, err %v", page2, err)
	}
	latest, err := inst.BrowseCatalog(ctx, BrowseQuery{Kind: "anime", Page: 1, Sort: "createTime"})
	if err != nil || len(latest.Cards) == 0 || !strings.Contains(latest.Cards[0].Title, "createTime") {
		t.Fatalf("createTime sort not forwarded: %+v, err %v", latest, err)
	}
	rec1, err := inst.BrowseCatalog(ctx, BrowseQuery{Kind: "home", Page: 1, Sort: "rankScore"})
	if err != nil || len(rec1.Cards) == 0 || !rec1.HasMore {
		t.Fatalf("recommend page 1 = %+v, err %v", rec1, err)
	}
	rec2, err := inst.BrowseCatalog(ctx, BrowseQuery{Kind: "home", Page: 2, Sort: "rankScore"})
	if err != nil || len(rec2.Cards) == 0 || !rec2.HasMore {
		t.Fatalf("recommend page 2 = %+v, err %v", rec2, err)
	}
	seenRec := map[string]bool{}
	for _, card := range rec1.Cards {
		seenRec[card.ID] = true
	}
	for _, card := range rec2.Cards {
		if seenRec[card.ID] {
			t.Fatalf("recommend page 2 repeated card from page 1: %s", card.ID)
		}
	}
	// After all 9 channels rotated (5 batches of 2), upstream pages advance instead of repeating.
	rec5, err := inst.BrowseCatalog(ctx, BrowseQuery{Kind: "home", Page: 5, Sort: "rankScore"})
	if err != nil || len(rec5.Cards) == 0 {
		t.Fatalf("recommend page 5 = %+v, err %v", rec5, err)
	}
	for _, card := range rec5.Cards {
		if seenRec[card.ID] {
			t.Fatalf("recommend wrap page 5 repeated page 1 card: %s", card.ID)
		}
	}
	search, err := inst.BrowseCatalog(ctx, BrowseQuery{Query: "猫", Page: 1, Limit: 1})
	if err != nil || len(search.Cards) != 1 {
		t.Fatalf("search = %+v, err %v", search, err)
	}
	sc := search.Cards[0]
	if sc.DurationSec != 80 || len(sc.Actors) == 0 || sc.Actors[0] != "猫咪UP" || sc.AuthorID != "71" || search.CardAspect != "16:9" {
		t.Fatalf("search card metadata = %+v, want duration 80 and UP主", sc)
	}
}

func TestAcFunEmojisMapping(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rest/pc-direct/emotion/getUserEmotion" {
			http.NotFound(w, r)
			return
		}
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"result": 0, "emotionPackageList": []any{
			map[string]any{"id": 89, "name": "摸摸狗精灵娘", "emotions": []any{
				map[string]any{"id": 2789, "name": "大赞", "smallImageInfo": map[string]any{
					"thumbnailImageCdnUrl": "http://tx-free-imgs2.acfun.cn/e2789.gif",
				}},
				map[string]any{"id": 1656, "name": "迷你AC", "smallImageInfo": map[string]any{
					"thumbnailImage": map[string]any{"cdnUrls": []any{map[string]any{"url": "https://img.acfun.cn/e1656.png"}}},
				}},
			}},
		}})
	}))
	defer srv.Close()
	reg := installAcFunPlugin(t)
	defer reg.Close()
	inst, err := reg.NewInstance("acfun", RuntimeConfig{BaseURL: srv.URL, Direct: true})
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()
	em, ok := inst.(Emojier)
	if !ok {
		t.Fatal("AcFun instance does not implement Emojier")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	m, err := em.Emojis(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if m["[emot=acfun,2789/]"] != "https://tx-free-imgs2.acfun.cn/e2789.gif" {
		t.Fatalf("modern 2789 url = %q", m["[emot=acfun,2789/]"])
	}
	if m["[emot=acfun,1656/]"] != "https://img.acfun.cn/e1656.png" {
		t.Fatalf("modern 1656 url = %q", m["[emot=acfun,1656/]"])
	}
	for _, tok := range []string{"[emot=blizzard,07/]", "[emot=ac,01/]", "[emot=td,14/]", "[emot=ais,39/]"} {
		if m[tok] == "" {
			t.Fatalf("missing classic token %s", tok)
		}
	}
	m2, err := em.Emojis(ctx)
	if err != nil || len(m2) != len(m) || calls.Load() != 1 {
		t.Fatalf("KV cache miss: len1=%d len2=%d calls=%d err=%v", len(m), len(m2), calls.Load(), err)
	}
}

func TestAcFunUserProfileAndWorks(t *testing.T) {
	srv := acfunFixtureServer(t)
	defer srv.Close()
	reg := installAcFunPlugin(t)
	defer reg.Close()
	inst, err := reg.NewInstance("acfun", RuntimeConfig{BaseURL: srv.URL, Direct: true})
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	pr, ok := inst.(Profiler)
	if !ok {
		t.Fatal("AcFun instance does not implement Profiler")
	}
	prof, err := pr.UserProfile(ctx, "6062788")
	if err != nil || prof.Name != "在下淘子" || prof.Fans != 30293 || prof.Follows != 69 || prof.Posts != 279 || prof.Liked != 1234 || prof.Avatar == "" {
		t.Fatalf("UserProfile = %+v, err %v", prof, err)
	}
	list := UserList(NoteUser{ID: "6062788"})
	p1, err := inst.BrowseCatalog(ctx, BrowseQuery{Page: 1, Filters: map[string]string{"list": list}})
	if err != nil || len(p1.Cards) != 20 || !p1.HasMore {
		t.Fatalf("user works page 1 cards=%d more=%v err=%v", len(p1.Cards), p1.HasMore, err)
	}
	c := p1.Cards[0]
	if strings.Contains(c.Title, "&amp;") || !strings.Contains(c.Title, "&") || strings.Contains(c.PosterURL, "?imageView2") || c.HeatValue != 1000 || c.TimeText != "2026/12/28" {
		t.Fatalf("user work card parse = %+v", c)
	}
	if len(c.Actors) == 0 || c.Actors[0] != "在下淘子" || c.AuthorID != "6062788" {
		t.Fatalf("user work card author missing: %+v", c)
	}
	p2, err := inst.BrowseCatalog(ctx, BrowseQuery{Page: 2, Filters: map[string]string{"list": list}})
	if err != nil || len(p2.Cards) != 20 || !p2.HasMore || p2.Cards[0].ID == p1.Cards[0].ID {
		t.Fatalf("user works page 2 = %+v, err %v", p2, err)
	}
}

func TestAcFunLiveProbe(t *testing.T) {
	if testing.Short() || strings.TrimSpace(os.Getenv("ACFUN_LIVE")) != "1" {
		t.Skip("设置 ACFUN_LIVE=1 后运行 AcFun 真实直连探针")
	}
	reg := installAcFunPlugin(t)
	defer reg.Close()
	inst, err := reg.NewInstance("acfun", RuntimeConfig{Direct: true})
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	const videoID = "ac49116464"
	resolved, err := inst.ResolveEpisode(ctx, videoID)
	if err != nil || len(resolved.Lines) == 0 || len(resolved.Lines[0].BackupURLs) == 0 {
		t.Fatalf("真实视频线路或备线缺失: %+v, err=%v", resolved, err)
	}
	dm, err := inst.Danmaku(ctx, DanmakuRequest{EpisodeID: videoID})
	if err != nil {
		t.Fatal(err)
	}
	if len(dm) > 0 && !(dm[0].TimeMs > 0 && dm[0].TimeMs < 600000) {
		t.Fatalf("真实弹幕时间戳异常: %+v", dm[0])
	}
	commenter := inst.(Commenter)
	comments, err := commenter.Comments(ctx, videoID, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(comments.Comments) == 0 || comments.Comments[0].Avatar == "" {
		t.Fatalf("真实评论头像为空: %+v", comments)
	}
	if comments.HasMore != (comments.Cursor != "") {
		t.Fatalf("真实评论翻页状态不一致: cursor=%q has_more=%v", comments.Cursor, comments.HasMore)
	}

	livePage, err := inst.BrowseCatalog(ctx, BrowseQuery{Kind: "live", Page: 1, Limit: 1})
	if err != nil || len(livePage.Cards) == 0 {
		t.Fatalf("真实直播列表失败: cards=%d err=%v", len(livePage.Cards), err)
	}
	if strings.Contains(livePage.Cards[0].PosterURL, "imageView2/1/w/198") {
		t.Fatalf("真实直播封面仍命中 198 缩略图: %q", livePage.Cards[0].PosterURL)
	}
	liveID := livePage.Cards[0].ID
	liveDetail, err := inst.Detail(ctx, liveID)
	if err != nil || liveDetail.Card.ContentKind != "live" || liveDetail.Card.Title == "" {
		t.Fatalf("真实直播详情失败 room=%s: %+v err=%v", liveID, liveDetail, err)
	}
	liveStream, err := inst.ResolvePlayable(ctx, liveID, "")
	if err != nil {
		t.Fatalf("真实直播取流失败 room=%s: %v", liveID, err)
	}
	liveResponse, err := inst.MediaClient().Get(liveStream.StreamURL)
	if err != nil {
		t.Fatalf("真实 FLV 请求失败: %v", err)
	}
	liveBytes, readErr := io.ReadAll(io.LimitReader(liveResponse.Body, 16))
	liveResponse.Body.Close()
	if readErr != nil || liveResponse.StatusCode != http.StatusOK || !strings.HasPrefix(string(liveBytes), "FLV") {
		t.Fatalf("真实 FLV status=%d read=%v prefix=%q", liveResponse.StatusCode, readErr, liveBytes)
	}
	feed1, err := inst.BrowseCatalog(ctx, BrowseQuery{Kind: "anime", Page: 1, Sort: "rankScore"})
	if err != nil || len(feed1.Cards) == 0 || !feed1.HasMore {
		t.Fatalf("真实分区流第 1 页失败: cards=%d err=%v", len(feed1.Cards), err)
	}
	if len(feed1.Cards[0].Actors) == 0 || feed1.Cards[0].DurationSec <= 0 {
		t.Fatalf("真实分区流卡片缺少 UP 主或时长: %+v", feed1.Cards[0])
	}
	feed2, err := inst.BrowseCatalog(ctx, BrowseQuery{Kind: "anime", Page: 2, Sort: "rankScore"})
	if err != nil || len(feed2.Cards) == 0 || !feed2.HasMore {
		t.Fatalf("真实分区流第 2 页失败: cards=%d err=%v", len(feed2.Cards), err)
	}
	feedIDs := map[string]bool{}
	for _, c := range feed1.Cards {
		feedIDs[c.ID] = true
	}
	overlap := 0
	for _, c := range feed2.Cards {
		if feedIDs[c.ID] {
			overlap++
		}
	}
	if overlap > 0 {
		t.Fatalf("真实分区流第 1/2 页重复卡片数 = %d", overlap)
	}
	rec1, err := inst.BrowseCatalog(ctx, BrowseQuery{Kind: "home", Page: 1})
	if err != nil || len(rec1.Cards) == 0 || !rec1.HasMore {
		t.Fatalf("真实推荐混合流第 1 页失败: cards=%d err=%v", len(rec1.Cards), err)
	}
	rec2, err := inst.BrowseCatalog(ctx, BrowseQuery{Kind: "home", Page: 2})
	if err != nil || len(rec2.Cards) == 0 || !rec2.HasMore {
		t.Fatalf("真实推荐混合流第 2 页失败: cards=%d err=%v", len(rec2.Cards), err)
	}
	s1, err := inst.BrowseCatalog(ctx, BrowseQuery{Query: "猫", Page: 1, Limit: 30})
	if err != nil || len(s1.Cards) == 0 || !s1.HasMore {
		t.Fatalf("真实搜索第 1 页 has_more 异常: cards=%d more=%v err=%v", len(s1.Cards), s1.HasMore, err)
	}
	s2, err := inst.BrowseCatalog(ctx, BrowseQuery{Query: "猫", Page: 2, Limit: 30})
	if err != nil || len(s2.Cards) == 0 || s2.Cards[0].ID == s1.Cards[0].ID {
		t.Fatalf("真实搜索第 2 页未推进: cards=%d err=%v", len(s2.Cards), err)
	}
	emMap, err := inst.(Emojier).Emojis(ctx)
	if err != nil || len(emMap) < 1000 || emMap["[emot=acfun,2789/]"] == "" || emMap["[emot=blizzard,07/]"] == "" {
		t.Fatalf("真实表情映射异常: len=%d err=%v", len(emMap), err)
	}
	upProf, err := inst.(Profiler).UserProfile(ctx, "6062788")
	if err != nil || upProf.Name == "" || upProf.Avatar == "" || upProf.Fans == 0 {
		t.Fatalf("真实用户资料失败: %+v err=%v", upProf, err)
	}
	uw1, err := inst.BrowseCatalog(ctx, BrowseQuery{Page: 1, Filters: map[string]string{"list": UserList(NoteUser{ID: "6062788"})}})
	if err != nil || len(uw1.Cards) == 0 || !uw1.HasMore {
		t.Fatalf("真实用户投稿第 1 页失败: cards=%d err=%v", len(uw1.Cards), err)
	}
	uw2, err := inst.BrowseCatalog(ctx, BrowseQuery{Page: 2, Filters: map[string]string{"list": UserList(NoteUser{ID: "6062788"})}})
	if err != nil || len(uw2.Cards) == 0 || uw2.Cards[0].ID == uw1.Cards[0].ID {
		t.Fatalf("真实用户投稿第 2 页失败: cards=%d err=%v", len(uw2.Cards), err)
	}
	t.Logf("真实 AcFun 探针 up=%s fans=%d uworks=%d/%d emojis=%d video=%s danmaku=%d comments=%d live=%s flv_status=%d anime=%d/%d rec=%d/%d search=%d/%d", upProf.Name, upProf.Fans, len(uw1.Cards), len(uw2.Cards), len(emMap), videoID, len(dm), len(comments.Comments), liveID, liveResponse.StatusCode, len(feed1.Cards), len(feed2.Cards), len(rec1.Cards), len(rec2.Cards), len(s1.Cards), len(s2.Cards))
}
