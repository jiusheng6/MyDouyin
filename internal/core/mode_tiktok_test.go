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

// A phone reads TikTok's comments through its own page. One TikTok asks a
// verification for is passed there; one it answers with nothing has none to
// pass, and neither sends the user to a computer (#1616).
func TestTikTokCommentsOnAPhoneAlone(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("APPDATA", t.TempDir())
	c := startCore(t, Config{ConfigDir: t.TempDir()})
	conn := dialWS(t, c, "/api/v1/native/bridge")
	var text, verify atomic.Value
	text.Store("")
	verify.Store(false)
	go func() {
		for {
			var req struct {
				ID     string
				Params struct{ JS string }
			}
			if wsjson.Read(context.Background(), conn, &req) != nil {
				return
			}
			value := "null"
			if strings.Contains(req.Params.JS, "/api/comment/list/") {
				reply := map[string]any{"status": 200, "contentType": "application/json", "text": text.Load(), "challenge": verify.Load()}
				if strings.Contains(req.Params.JS, "device_platform=") { // what TikTok answers an Android WebView with nothing for
					reply["text"], reply["challenge"] = "", false
				}
				b, _ := json.Marshal(reply)
				value = string(b)
			}
			if wsjson.Write(context.Background(), conn, map[string]any{"id": req.ID, "result": map[string]any{"value": value, "cookies": []string{}}}) != nil {
				return
			}
		}
	}()
	for deadline := time.Now().Add(3 * time.Second); !c.env.bridge.Connected() && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
	}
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
