package app

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"douyin/internal/dy"
	livepkg "douyin/internal/live"
)

// #1564: a look the page never answers doesn't use up the wait, and a page
// that never gets there says what it lacked.
func TestAwaitLivePage1564(t *testing.T) {
	timeout, look, poll := livePageTimeout, livePageEvalTimeout, livePagePoll
	livePageTimeout, livePageEvalTimeout, livePagePoll = 400*time.Millisecond, 20*time.Millisecond, time.Millisecond
	t.Cleanup(func() { livePageTimeout, livePageEvalTimeout, livePagePoll = timeout, look, poll })

	looks := 0
	err := awaitLivePage(t.Context(), func(ctx context.Context, js string) (any, error) {
		if looks++; looks == 1 {
			<-ctx.Done() // navigating: the old document never answers
			return nil, ctx.Err()
		}
		if js != dy.LivePageCheck("123") {
			t.Errorf("asked %q", js)
		}
		return "ready", nil
	}, "123", livePostComment)
	if err != nil || looks != 2 {
		t.Fatalf("err = %v after %d looks, want ready on the second", err, looks)
	}

	for answer, want := range map[string]error{
		"state=complete bdms=undefined host=live.douyin.com pathMatch=true": errLivePageSigner,
		"state=loading bdms=undefined host=live.douyin.com pathMatch=true":  errLivePageLoad,
		"state=complete bdms=undefined host= pathMatch=false":               errLivePageLoad,
	} {
		if err := awaitLivePage(t.Context(), func(context.Context, string) (any, error) { return answer, nil }, "123", livePostComment); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", answer, err, want)
		}
	}
	gifts := func(_ context.Context, js string) (any, error) {
		if strings.Contains(js, "gifts-container") {
			return "gifts missing", nil
		}
		return "ready", nil
	}
	if err := awaitLivePage(t.Context(), gifts, "123", livePostGift); !errors.Is(err, errLivePageGifts) {
		t.Errorf("no gift bar: %v", err)
	}
}

// #1835: a send goes through the room page of the tab it is from. The tabs share
// one livehub, whose sender looked at the page of a MyLive no tab shows.
func TestMyLiveTabSendsThroughItsOwnRoomPage1835(t *testing.T) {
	t.Parallel()
	env := newMyLiveTestEnv(t)
	a := env.a
	tr := &http.Transport{}
	tr.RegisterProtocol("https", embedTransport(func(r *http.Request) (*http.Response, error) {
		body := `{"status_code":0,"data":{"room_status":0,"data":[{"id_str":"99","status":2,"title":"t","owner":{"nickname":"n"},"stream_url":{"flv_pull_url":{"HD1":"http://live.test/a.flv"},"hls_pull_url_map":{"HD1":"http://live.test/a.m3u8"}}}]}}`
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	}))
	c, err := dy.NewAt(t.TempDir(), tr)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SaveCookies([]dy.Cookie{{Name: "sessionid", Value: "s", Domain: ".douyin.com", Path: "/"}}); err != nil {
		t.Fatal(err)
	}
	a.c = c
	a.newLiveService = nil // the real hub, which every tab shares
	a.ml = a.browserNewLiveInstance()
	if a.ml == a.browser.sharedML {
		t.Fatal("the tab is the shared MyLive itself")
	}
	cell := a.ml.cells[0]
	cell.platform, cell.roomID, cell.chatDraft = livepkg.PlatformDouyin, "123", "你好"
	a.liveSendDanmakuForCell(cell)
	// The page itself takes a window; the send asking this tab for it is enough.
	for cell.chatSending && a.ml.dyChat == nil {
		(<-a.posted)()
	}
	if a.ml.dyChat == nil || a.ml.dyChat.webRID != "123" {
		t.Fatalf("the tab has no room page; toast %q", a.toast)
	}
}

// #1564: a 虎牙 message carries the cookies www.huya.com's page would send,
// not another Huya host's of the same name nor an expired one, whether the
// login was just saved or read back at the next start.
func TestHuyaChatSendsTheRoomPagesCookies1564(t *testing.T) {
	t.Parallel()
	env := newMyLiveTestEnv(t)
	a := env.a
	a.switchMode(modeLive)
	past, later := time.Now().Add(-time.Hour).Unix(), time.Now().Add(time.Hour).Unix()
	if err := a.liveSaveCookies(livepkg.PlatformHuya, []dy.Cookie{
		{Name: "udb_biztoken", Value: "other", Domain: "udblgn.huya.com"},
		{Name: "udb_biztoken", Value: "mine", Domain: ".huya.com", Expires: later},
		{Name: "yyuid", Value: "123", Domain: ".huya.com"},
		{Name: "udb_n", Value: "stale", Domain: ".huya.com", Expires: past},
		{Name: "guid", Value: "g", Domain: "www.huya.com"},
	}); err != nil {
		t.Fatal(err)
	}
	const want = "udb_biztoken=mine; yyuid=123; guid=g"
	if got := a.ml.huyaCookies(); got != want {
		t.Errorf("saved: %q, want %q", got, want)
	}
	a.ml.reloadDiskCookies(a)
	if got := a.ml.huyaCookies(); got != want {
		t.Errorf("read back: %q, want %q", got, want)
	}

	// A Cookie header saved as text, which names no hosts, is kept whole.
	if err := os.WriteFile(a.liveCookiePath(livepkg.PlatformHuya), []byte("yyuid=9; udb_n=x"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.ml.reloadDiskCookies(a)
	if got := a.ml.huyaCookies(); got != "yyuid=9; udb_n=x" {
		t.Errorf("text: %q", got)
	}
}
