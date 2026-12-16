package app

import (
	"net/url"
	"testing"
	"time"

	"douyin/internal/core"
	"douyin/internal/dy"
	"douyin/internal/remotejp"
)

func TestRemoteTikTokCommentNotice(t *testing.T) {
	const video = "741234567890"
	a, tt := remoteTTAccountFixture(t, dy.User{Name: "测试账号"}, true)
	calls := 0
	g := &mockVideoGateway{request: func(method string, u *url.URL, body any) (any, error) {
		if method != "GET" || u.Path != "/api/v1/modes/tiktok/comments" || u.Query().Get("id") != video || body != nil {
			t.Errorf("unexpected request %s %v", method, u)
		}
		calls++
		if calls == 2 {
			return core.CommentPage{Items: []core.Comment{{ID: "1", Author: "甲", AuthorID: "MS4w_example", AuthorHandle: "example", Text: "一条评论", ReplyCount: 2}}}, nil
		}
		return nil, remotejp.ErrTikTokVerification
	}}
	a.tt = &serverTT{serverVideoClient{api: g, mode: core.ModeTikTok}}
	a.replies = a.tt.Replies
	settle := func() {
		t.Helper()
		select {
		case done := <-a.posted:
			done()
		case <-time.After(2 * time.Second):
			t.Fatal("comment did not settle")
		}
		tt.Frame()
		tt.Frame()
	}
	sh := &sheet{v: dy.Video{ID: video}, total: 72, next: a.tt.Comments(video)}
	a.moreComments(sh)
	settle()
	if a.settingsOpen || a.ttWeb.layout || !sh.remoteVerify || len(tt.OpenedURLs()) > 0 {
		t.Fatal("prefetch should never open a verification or login window")
	}
	a.sheet = sh
	tt.Frame()
	tt.Frame()
	if !tt.HasText("在官网查看") || !tt.HasText("账号授权") || !tt.HasText("重试") {
		t.Fatalf("missing comment recovery actions %v", tt.Texts())
	}
	click(t, tt, "重试")
	settle()
	if sh.remoteVerify || tt.HasText("在官网查看") || !tt.HasText("一条评论") {
		t.Fatalf("notice not removed after successful retry %v", tt.Texts())
	}
	var selectedID string
	a.openAuthorFn = func(_ *page, _, id string) { selectedID = id }
	for _, button := range []string{"甲", "查看 甲 主页"} {
		selectedID = ""
		click(t, tt, button)
		if selectedID != "MS4w_example" || sh.items[0].AuthorHandle != "example" {
			t.Fatal("commenter link should open the verified public creator ID")
		}
	}
	click(t, tt, "展开 2 条回复")
	settle()
	if !tt.HasText("账号授权") || !sh.threads["1"].remoteVerify || calls != 3 {
		t.Fatalf("missing reply recovery actions %v", tt.Texts())
	}
	click(t, tt, "账号授权")
	if !a.settingsOpen || !tt.HasText("管理授权") || a.remote.confirm != "" || a.remote.busy || a.ttWeb.layout || len(tt.OpenedURLs()) > 0 {
		t.Fatal("expected native settings without a transfer or an external window")
	}
}

func TestRemoteTikTokCommentURL(t *testing.T) {
	if got := tikTokCommentURL("741234567890"); got != "https://www.tiktok.com/@/video/741234567890" {
		t.Fatal(got)
	}
	for _, id := range []string{"", "0", "007", "../login", "1?url=bad", "live:123", "//other.invalid"} {
		if got := tikTokCommentURL(id); got != "" {
			t.Fatalf("accepted video ID %q", id)
		}
	}
}
