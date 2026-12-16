package core

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"douyin/internal/dy"
	"douyin/internal/media"
	"douyin/internal/tiktok"
)

type stubServerBrowser struct {
	page, script string
	blank        bool
}

func TestServerBrowserPlaybackFailures(t *testing.T) {
	e := &env{bridge: &bridge{browser: &stubServerBrowser{}}}
	if noOverseasProxy(e) {
		t.Fatal("independent server requested a local proxy")
	}
	tt := &ttMode{e: e}
	yt := &ytMode{e: e}
	for code, err := range map[string]error{
		"tiktok_verification":  tt.err(tiktok.ErrVerify),
		"youtube_verification": yt.err(media.ErrSABRRejected),
		"need_login":           tt.err(tiktok.ErrNeedLogin),
		"upstream":             overseasErr(e, "YouTube", context.DeadlineExceeded),
	} {
		if got := asError(err); got.Code != code || strings.Contains(got.Message, "伴侣") {
			t.Errorf("expected %s, got %+v", code, got)
		}
	}
}

func TestServerBrowserTikTokDiagnostics(t *testing.T) {
	m := &ttMode{e: &env{bridge: &bridge{browser: &stubServerBrowser{}}}}
	ready := true
	reply := &tiktok.BrowserReplyError{Cause: tiktok.ErrEmptyResponse, PageReady: &ready, Status: 200}
	got := asError(m.err(reply))
	if got.Code != "tiktok_empty_response" || got.Status != 502 || !strings.Contains(got.Message, "HTTP 200，页面已就绪，未观察到签名参数") {
		t.Fatalf("unexpected blank response: %+v", got)
	}
	if uncertain := asError(m.writeErr(reply)); uncertain.Code != "tiktok_unconfirmed" || strings.Contains(uncertain.Message, "重试") {
		t.Fatalf("unconfirmed write prompted replay: %+v", uncertain)
	}
	ready = false
	reply.SignatureSeen, reply.Cause = true, tiktok.ErrVerify
	got = asError(m.err(reply))
	if got.Code != "tiktok_verification" || got.Status != 403 || !strings.Contains(got.Message, "页面就绪未确认，已观察到签名参数") {
		t.Fatalf("unexpected challenge: %+v", got)
	}
	reply.Status, reply.Cause = 429, tiktok.ErrHTMLResponse
	if got := asError(m.err(reply)); got.Code != "tiktok_rate_limited" {
		t.Fatalf("lost rate limit: %+v", got)
	}
}

func (s *stubServerBrowser) Eval(_ context.Context, page, script string, blank bool, _ []dy.Cookie) (json.RawMessage, []dy.Cookie, error) {
	s.page, s.script, s.blank = page, script, blank
	return json.RawMessage("42"), nil, nil
}

func TestServerBrowserIsScoped(t *testing.T) {
	browser := &stubServerBrowser{}
	b := &bridge{browser: browser}
	if b.Connected() || b.canEval("douyin") || b.canEval("tvbox") || !b.canEval("youtube") || !b.canEval("tiktok") {
		t.Fatal("Server browser advertised the wrong capabilities")
	}
	e := &env{bridge: b, offload: &fakeCompanionOffloader{}}
	if e.browserCompanion("youtube") != nil || e.browserCompanion("tiktok") != nil || e.browserCompanion("douyin") == nil {
		t.Fatal("desktop and server browser priority")
	}
	for _, url := range []string{ytSignPage, webHome["tiktok"]} {
		blank := url == ytSignPage
		r, err := bridgeEval(t.Context(), b, url, "return 42", blank)
		if err != nil || string(r.Value) != "42" || browser.page != url || browser.blank != blank || !strings.Contains(browser.script, "return 42") {
			t.Fatalf("browser did not handle %s: %v", url, err)
		}
	}
	if _, err := bridgeEval(t.Context(), b, webHome["douyin"], "return 42", false); err != errNoBridge {
		t.Fatalf("unexpected forwarding to server browser: %v", err)
	}
}
