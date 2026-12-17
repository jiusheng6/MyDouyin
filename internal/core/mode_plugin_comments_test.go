package core

import (
	"context"
	"fmt"
	"net/http/httptest"
	"net/url"
	"testing"

	"douyin/internal/plugin"
)

type hanimeCommentReader struct{ plugin.BaseInstance }

func (*hanimeCommentReader) Comments(_ context.Context, work, cursor, root, replyCursor string) (plugin.CommentsPage, error) {
	switch [4]string{work, cursor, root, replyCursor} {
	case [4]string{"77", "page+2", "", ""}:
		return plugin.CommentsPage{Comments: []plugin.CommentItem{{
			ID: "12", Author: "A", Text: "第一行\n第二行", Avatar: "https://hanime1.me/a.jpg",
			TimeText: "昨天", LikeCount: 2, ReplyCount: 3,
		}}, HasMore: true, Cursor: "next"}, nil
	case [4]string{"77", "", "12", "reply+2"}:
		return plugin.CommentsPage{Replies: []plugin.CommentReplyItem{{
			CommentItem: plugin.CommentItem{ID: "13", Text: "收到"}, ReplyTo: "A",
		}}, ReplyHasMore: true, ReplyCursor: "next-reply"}, nil
	default:
		return plugin.CommentsPage{}, fmt.Errorf("unexpected comment call: %q %q %q %q", work, cursor, root, replyCursor)
	}
}

func TestHanimeCommentEndpoints(t *testing.T) {
	for _, mode := range []Mode{plugin.HanimeID, plugin.HanimeRemoteID} {
		reader := &hanimeCommentReader{}
		reader.M.Capabilities = []string{plugin.CapComments}
		p := &pluginMode{mode: mode, inst: reader, e: &env{}}
		c := Core{modes: map[Mode]*lazyMode{mode: {a: p}}}
		load := func(query string) CommentPage {
			t.Helper()
			req := httptest.NewRequest("GET", "/comments?id=77&"+query, nil)
			req.SetPathValue("mode", string(mode))
			result, err := c.comments(req)
			if err != nil {
				t.Fatal(err)
			}
			return result.(CommentPage)
		}
		page := load("cursor=page%2B2")
		if page.CanPost || !page.HasMore || page.NextCursor != "next" || len(page.Items) != 1 || page.Items[0].ReplyCount != 3 || page.Items[0].Text != "第一行\n第二行" {
			t.Fatal(page)
		}
		u, err := url.Parse(page.Items[0].Avatar)
		if err != nil || u.Path != "/api/v1/image" || u.Query().Get("source") != string(mode) || u.Query().Get("url") != "https://hanime1.me/a.jpg" {
			t.Fatal("avatar must use selected route", u, err)
		}
		reply := load("replyId=12&cursor=reply%2B2")
		if reply.CanPost || !reply.HasMore || reply.NextCursor != "next-reply" || len(reply.Items) != 1 || reply.Items[0].ReplyTo != "A" {
			t.Fatal(reply)
		}
		if _, err := p.PostComment(t.Context(), CommentPostRequest{ID: "77", Text: "test"}); err == nil {
			t.Fatal("posting must stay disabled")
		}
		reader.M.Capabilities = nil
		if _, err := p.Comments(t.Context(), "77", "page+2"); err == nil {
			t.Fatal("missing comments capability")
		}
	}
}
