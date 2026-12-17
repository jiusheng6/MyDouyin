package app

import (
	"net/url"
	"testing"

	"douyin/internal/core"
	"douyin/internal/plugin"
)

func TestHanimeCommentsRemote(t *testing.T) {
	const avatar = "/api/v1/image?source=hanime_remote&url=avatar"
	h := &hanimeServerPlugin{api: &mockVideoGateway{request: func(method string, u *url.URL, body any) (any, error) {
		if method != "GET" || body != nil {
			t.Fatal("comments must be read-only")
		}
		if u.Path == "/api/v1/plugins" {
			return map[string]any{"plugins": []core.PluginInfo{{ID: plugin.HanimeRemoteID}}}, nil
		}
		q := u.Query()
		if u.Path != "/api/v1/modes/hanime_remote/comments" || q.Get("id") != "77" {
			t.Fatal(u)
		}
		if q.Get("replyId") == "12" && q.Get("cursor") == "next+reply" {
			return core.CommentPage{Items: []core.Comment{{ID: "13", Text: "谢谢", ReplyTo: "A", Avatar: "https://example.org/a.jpg"}}}, nil
		}
		if q.Get("replyId") != "" || q.Get("cursor") != "page+2" {
			t.Fatal(u)
		}
		return core.CommentPage{Items: []core.Comment{{ID: "12", Author: "A", ReplyCount: 1, Avatar: avatar}}, HasMore: true, NextCursor: "3"}, nil
	}}}
	p := &pluginApp{id: plugin.HanimeID, manifest: plugin.Manifest{Capabilities: []string{plugin.CapComments}}, inst: h}
	if !p.commentsDrawer() {
		t.Fatal("missing player comments")
	}
	if _, ok := p.commentsPoster(); ok {
		t.Fatal("unexpected posting capability")
	}
	page, err := h.Comments(t.Context(), "77", "page+2", "", "")
	if err != nil || !page.HasMore || page.Cursor != "3" || len(page.Comments) != 1 || page.Comments[0].Avatar != avatar || page.Comments[0].ReplyCount != 1 {
		t.Fatal(page, err)
	}
	replies, err := h.Comments(t.Context(), "77", "", "12", "next+reply")
	if err != nil || replies.RootID != "12" || replies.ReplyHasMore || len(replies.Replies) != 1 || replies.Replies[0].Avatar != "" || replies.Replies[0].ReplyTo != "A" {
		t.Fatal(replies, err)
	}
}
