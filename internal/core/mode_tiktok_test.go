package core

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket/wsjson"

	"douyin/internal/dy"
	"douyin/internal/media"
)

// TikTok signs every call in a page; with no companion and no WebView the
// For You feed asks for one instead of reaching TikTok unsigned.
func TestTikTokFeedWithoutSignerAsksForCompanion(t *testing.T) {
	c := startCore(t, Config{})
	req, _ := http.NewRequest(http.MethodGet, c.Info().APIBaseURL+"/api/v1/modes/tiktok/feed?channel=foryou", nil)
	req.Header.Set("Authorization", "Bearer "+c.Info().Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var env errorEnvelope
	_ = json.NewDecoder(resp.Body).Decode(&env)
	if resp.StatusCode != http.StatusServiceUnavailable || env.Error.Action != ActionCompanion {
		t.Fatalf("got %d %+v", resp.StatusCode, env)
	}
}

// A TikTok LIVE room may come with FLV only: the TV plays it, through the
// proxy that serves FLV as HLS.
func TestPlayLiveFLVOnlyRoom(t *testing.T) {
	t.Parallel()
	flv, err := os.ReadFile(filepath.Join("..", "..", "testdata", "flv", "avc_aac.flv"))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "video/x-flv")
		_, _ = w.Write(flv)
	}))
	defer srv.Close()
	v := dy.Video{ID: "live:1", Live: &dy.Live{RoomID: "1", Streams: []dy.LiveStream{{Name: "原画", FLV: srv.URL + "/s_or4.flv"}}}}
	scope := newScope(&env{})
	defer scope.release()
	var s PlaySession
	if err := playLive(context.Background(), scope, &s, v, "原画", media.StreamOptions{}); err != nil {
		t.Fatalf("playLive: %v", err)
	}
	if s.StreamURL == "" || len(s.Qualities) != 1 || !s.Qualities[0].Active {
		t.Fatalf("stream %q, qualities %+v", s.StreamURL, s.Qualities)
	}
}

// tiktokPage is the phone's own TikTok page: answer gets each script run in it.
func tiktokPage(t *testing.T, c *Core, answer func(js string) map[string]any) {
	t.Helper()
	conn := dialWS(t, c, "/api/v1/native/bridge")
	go func() {
		for {
			var req struct {
				ID     string
				Params struct{ JS string }
			}
			if wsjson.Read(context.Background(), conn, &req) != nil {
				return
			}
			value, _ := json.Marshal(answer(req.Params.JS))
			if wsjson.Write(context.Background(), conn, map[string]any{"id": req.ID, "result": map[string]any{"value": string(value), "cookies": []string{}}}) != nil {
				return
			}
		}
	}()
	for deadline := time.Now().Add(3 * time.Second); !c.env.bridge.Connected() && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
	}
}

// A phone reads TikTok's comments through its own page. One TikTok asks a
// verification for is passed there; one it answers with nothing has none to
// pass, and neither sends the user to a computer (#1616).
func TestTikTokCommentsOnAPhoneAlone(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("APPDATA", t.TempDir())
	c := startCore(t, Config{ConfigDir: t.TempDir()})
	var text, verify atomic.Value
	text.Store("")
	verify.Store(false)
	tiktokPage(t, c, func(js string) map[string]any {
		if !strings.Contains(js, "/api/comment/list/") {
			return nil
		}
		if strings.Contains(js, "device_platform=") { // what TikTok answers an Android WebView with nothing for
			return map[string]any{"status": 200, "text": ""}
		}
		return map[string]any{"status": 200, "text": text.Load(), "challenge": verify.Load()}
	})
	const path = "/api/v1/modes/tiktok/comments?id=7106594312292453675"

	var empty struct{ Error Error }
	if call(t, c, "GET", path, nil, &empty); empty.Error.Code != "upstream" || empty.Error.Action != ActionRetry {
		t.Fatalf("answered with nothing: %+v, want a retry", empty.Error)
	}

	verify.Store(true)
	var held struct{ Error Error }
	call(t, c, "GET", path, nil, &held)
	v := held.Error.Verify
	if held.Error.Code != "need_verify" || v == nil || v.PageURL != webHome["tiktok"] ||
		!strings.HasPrefix(v.ProbeURL, "https://www.tiktok.com/api/comment/list/?") || !strings.Contains(v.ProbeURL, "aweme_id=7106594312292453675") {
		t.Fatalf("held back: %+v, want need_verify probing the read", held.Error)
	}

	verify.Store(false)
	text.Store(`{"status_code":0,"comments":[{"cid":"1","text":"hello"}],"cursor":1,"has_more":0}`)
	if st := call(t, c, "POST", "/api/v1/auth/tiktok/verified", nil, nil); st != http.StatusOK {
		t.Fatalf("verified: HTTP %d", st)
	}
	var page CommentPage
	if st := call(t, c, "GET", path, nil, &page); st != http.StatusOK || len(page.Items) != 1 || page.Items[0].Text != "hello" {
		t.Fatalf("after verification: HTTP %d %+v", st, page)
	}
}

// A creator's page, the feeds and a search TikTok asks a verification for are
// passed on the phone too, not on a paired computer (#1748).
func TestTikTokListsAreVerifiedOnThePhone(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("APPDATA", t.TempDir())
	c := startCore(t, Config{ConfigDir: t.TempDir()})
	const video = `{"id":"7","desc":"clip","author":{"nickname":"Bob","secUid":"MS4w_bob"},"video":{"playAddr":"https://v16.tiktokcdn.com/a.mp4","duration":10}}`
	answers := map[string]string{
		"/api/user/detail/":         `{"statusCode":0,"userInfo":{"user":{"id":"1","uniqueId":"bob","nickname":"Bob","secUid":"MS4w_bob"}}}`,
		"/api/post/item_list/":      `{"statusCode":0,"itemList":[` + video + `]}`,
		"/api/recommend/item_list/": `{"statusCode":0,"itemList":[` + video + `]}`,
		"/api/search/general/full/": `{"status_code":0,"data":[{"type":1,"item":` + video + `}]}`,
	}
	var held atomic.Value // the paths TikTok asks a verification for
	tiktokPage(t, c, func(js string) map[string]any {
		for path, text := range answers {
			if strings.Contains(js, path) {
				if strings.Contains(held.Load().(string), path) {
					text = `{"statusCode":10000,"statusMsg":"verify"}`
				}
				return map[string]any{"status": 200, "text": text}
			}
		}
		if strings.Contains(js, "/api/explore/item_list/") {
			return map[string]any{"status": 200, "text": `{"statusCode":10000}`}
		}
		return nil
	})
	const (
		author = "/api/v1/modes/tiktok/feed?channel=author:MS4w_bob"
		foryou = "/api/v1/modes/tiktok/feed?channel=foryou"
		search = "/api/v1/search?mode=tiktok&q=cat"
	)
	probes := func(v *VerifyChallenge, path string) {
		t.Helper()
		if v == nil || v.PageURL != webHome["tiktok"] || !strings.HasPrefix(v.ProbeURL, "https://www.tiktok.com"+path+"?") {
			t.Fatalf("challenge %+v, want one probing %s", v, path)
		}
	}

	held.Store("/api/user/detail/ /api/post/item_list/ /api/recommend/item_list/ /api/search/general/full/")
	var failed struct{ Error Error }
	call(t, c, "GET", author, nil, &failed)
	probes(failed.Error.Verify, "/api/post/item_list/")
	failed.Error = Error{}
	call(t, c, "GET", foryou, nil, &failed)
	probes(failed.Error.Verify, "/api/recommend/item_list/")
	var found struct{ Sections []SearchSection }
	call(t, c, "GET", search, nil, &found)
	if len(found.Sections) != 1 || found.Sections[0].ErrorCode != "need_verify" {
		t.Fatalf("search held back: %+v", found.Sections)
	}
	probes(found.Sections[0].Verify, "/api/search/general/full/")

	// The profile came and the posts did not: the page says why it has none.
	held.Store("/api/post/item_list/")
	var page FeedPage
	if call(t, c, "GET", author, nil, &page); page.Hero == nil || page.ItemsError == nil {
		t.Fatalf("posts held back: %+v", page)
	}
	probes(page.ItemsError.Verify, "/api/post/item_list/")

	held.Store("")
	page = FeedPage{}
	if call(t, c, "GET", author, nil, &page); page.Hero == nil || page.ItemsError != nil || len(page.Items) != 1 {
		t.Fatalf("after verification: %+v", page)
	}
}
