package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"douyin/internal/bili"
)

type barredPostService struct {
	*biliPostService
	reason string
}

func (s *barredPostService) CommentsByType(context.Context, int, int64, string, int) (bili.CommentPage, error) {
	return bili.CommentPage{Items: []bili.Comment{{RPID: 5, Author: "小明", Content: "热门留言"}}, PostBarred: s.reason}, nil
}

// Where the site takes no comment from the account, a post says why in place
// of the comment box, and its comments offer no reply.
func TestBiliBarredThreadSaysWhy1719(t *testing.T) {
	const reason = "解锁「世纪风暴」包月充电后再发评论哦"
	svc := &barredPostService{&biliPostService{stubBiliService: &stubBiliService{loggedIn: true, account: bili.Account{MID: 1, Name: "我"}}}, reason}
	a, tt, _ := newBiliTestApp(t, svc)
	tt.SetSize(1280, 850)
	a.switchMode(modeBili)
	waitUntil(t, a, tt, "signed in", func() bool { return a.bili.signedIn })
	open := func() {
		t.Helper()
		a.biliOpenDynamicPost(bili.Video{Title: "图文", Owner: bili.Author{MID: 23, Name: "镜头日记"}, Dynamic: &bili.DynamicPost{ID: "31", Kind: "draw", CommentType: 11, CommentOID: 91, Text: "动态正文"}})
		comments := a.bili.stack[len(a.bili.stack)-1].post.panel.comments
		waitUntil(t, a, tt, "comments", func() bool { return comments.loaded })
		tt.Frame()
	}
	open()
	if _, box := tt.Access("评论输入框"); box || !tt.HasText(reason) || tt.HasText("回复") {
		t.Fatalf("barred thread: box %v, %q", box, tt.Texts())
	}
	if dir := os.Getenv("DY_HUB_SHOT"); dir != "" {
		shoot(t, tt, filepath.Join(dir, "1719-barred.png"))
	}

	svc.reason = ""
	open()
	if _, box := tt.Access("评论输入框"); !box || tt.HasText(reason) || !tt.HasText("回复") {
		t.Fatalf("open thread: box %v, %q", box, tt.Texts())
	}
}
