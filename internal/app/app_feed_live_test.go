package app

import (
	"encoding/binary"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"douyin/internal/dy"

	"github.com/egoist/mygo"
)

type appLiveServer func(*http.Request) string

func (f appLiveServer) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Status: "200 OK", Header: http.Header{}, Body: io.NopCloser(strings.NewReader(f(r))), Request: r}, nil
}

// A room the App gives without web_rid has in App 推荐 the 弹幕 and 互动 it
// has in 推荐.
func TestAppFeedLiveHasDanmakuAndLiveChat(t *testing.T) {
	t.Parallel()
	field := func(num int, s string) string {
		b := binary.AppendUvarint(binary.AppendUvarint(nil, uint64(num)<<3|2), uint64(len(s)))
		return string(b) + s
	}
	polled, windowless := make(chan string, 1), make(chan struct{})
	tr := &http.Transport{}
	tr.RegisterProtocol("https", appLiveServer(func(r *http.Request) string {
		switch {
		case strings.HasSuffix(r.URL.Path, "/room/reflow/info/"):
			return `{"data":{"room":{"id_str":"456","status":2,"owner":{"web_rid":"123"}}}}`
		case strings.HasSuffix(r.URL.Path, "/webcast/im/fetch/"):
			select {
			case polled <- r.URL.Query().Get("room_id") + " " + r.Header.Get("Referer"):
			default:
			}
			<-windowless
		case strings.HasSuffix(r.URL.Path, "/feed/"):
			room := `{"id":456,"id_str":"456","status":2,"title":"随便聊聊","stats":{"user_count_str":"1万+"},"owner":{"nickname":"老马","sec_uid":"sec"},"stream_url":{"hls_pull_url":"https://example.com/live.m3u8"}}`
			return field(5, field(1, "7")+field(126, field(8, room)))
		}
		return `{"device_id_str":"1","install_id_str":"2"}`
	}))
	c, err := dy.NewAt(t.TempDir(), tr)
	if err != nil {
		t.Fatal(err)
	}
	p := appFeedPage(c)
	vs, err := p.next()
	if err != nil || len(vs) != 1 {
		t.Fatalf("page: %+v, %v", vs, err)
	}
	p.list, p.done = []*slot{{v: vs[0], loading: true, liveEntry: livePicked}}, true
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 64), signedIn: true, c: c})
	a.appFeed, a.pages = p, []*page{p}
	t.Cleanup(a.closeLiveRoom)
	a.win = &mygo.Window{}
	a.syncLiveRoom(p)
	a.win = nil
	close(windowless)
	if a.liveChat == nil {
		t.Fatalf("no chat for the room %+v", p.list[0].v.Live)
	}
	select {
	case got := <-polled:
		if got != "456 https://live.douyin.com/123" {
			t.Errorf("messages asked of %q", got)
		}
	case <-time.After(giveUp):
		t.Fatal("the room's messages were never asked for")
	}
	s := p.list[0]
	a.addLiveMessages(a.liveChat, s, []dy.LiveMessage{{ID: 1, User: "阿文", Text: "晚上好"}}, time.Now())
	tt := newTester(a)
	if !tt.HasText("阿文：晚上好") || len(s.danmaku) != 1 {
		t.Fatalf("%d 弹幕, 互动 panel %q", len(s.danmaku), tt.Texts())
	}
	if err := tt.Click("互动"); err != nil || !a.liveChat.hidden {
		t.Fatalf("互动 does not close the panel: %v", err)
	}
	if err := tt.Click("弹幕"); err != nil || !a.dmHidden(modeDouyin) {
		t.Fatalf("弹幕 does not turn it off: %v", err)
	}
}
