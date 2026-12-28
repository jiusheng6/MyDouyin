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
	"strings"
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
					"viewCount": 1234, "channelName": "动画", "durationMillis": 90000,
				},
			}})
		case "/rest/pc-direct/search/video":
			if r.URL.Query().Get("keyword") != "猫" {
				t.Errorf("search keyword = %q", r.URL.Query().Get("keyword"))
			}
			if r.URL.Query().Get("pCursor") == "2" {
				_ = json.NewEncoder(w).Encode(map[string]any{"result": 0, "pageNum": 2, "pageSize": 1, "totalNum": 2, "videoList": []any{
					map[string]any{"contentId": 12345679, "title": "猫咪第二页", "coverUrl": "https://img.acfun.cn/cat-2.jpg", "viewCount": 77},
				}})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"result": 0, "pageNum": 1, "pageSize": 1, "totalNum": 2, "videoList": []any{
				map[string]any{"contentId": 12345678, "title": "猫咪测试结果", "coverUrl": "https://img.acfun.cn/cat.jpg", "viewCount": 88, "playDuration": "01:20"},
			}})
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
				"user": map[string]any{"id": "u1", "name": "主播一", "headUrl": "https://img.acfun.cn/u1.jpg"},
				"type": map[string]any{"name": "游戏"},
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
	if err != nil || len(category.Cards) != 1 || category.Cards[0].DurationSec != 90 {
		t.Fatalf("BrowseCatalog category = %+v, err %v", category, err)
	}
	rankPage2, err := inst.BrowseCatalog(ctx, BrowseQuery{Kind: "anime", Page: 2, Limit: 1})
	if err != nil || len(rankPage2.Cards) != 0 || rankPage2.HasMore {
		t.Fatalf("BrowseCatalog rank page 2 = %+v, err %v", rankPage2, err)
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
	t.Logf("真实 AcFun 探针 video=%s danmaku=%d comments=%d comment_cursor=%q live=%s qualities=%d flv_status=%d", videoID, len(dm), len(comments.Comments), comments.Cursor, liveID, len(liveStream.Lines), liveResponse.StatusCode)
}
