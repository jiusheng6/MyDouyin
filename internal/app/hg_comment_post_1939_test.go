package app

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
)

// 红果's comments take one's own (#1939): a comment on the episode, a reply, and
// a review once it has a score. Signed out it asks for the login; refused, it
// says why. Either way the text stays.
func TestHGPostsComments1939(t *testing.T) {
	t.Parallel()
	svc := &stubHGService{
		epCommentsFn: func(_ context.Context, _, ep, _ string) (hg.CommentPage, error) {
			return hg.CommentPage{Total: 1, Items: []hg.Comment{{ID: "cm", Author: "老观众", Text: ep + "的评论", Likes: 12}}}, nil
		},
		epRepliesFn: func(context.Context, string, string, string, string) (hg.CommentPage, error) {
			return hg.CommentPage{Items: []hg.Comment{{ID: "r1", Author: "路人", Text: "已有的回复"}}}, nil
		},
		seriesCommentsFn: func(context.Context, string, string) (hg.CommentPage, error) {
			return hg.CommentPage{Total: 1, Score: "9.2", ScoreCount: 88, Items: []hg.Comment{{ID: "rv", Author: "剧迷", Text: "节奏很快", Score: "8"}}}, nil
		},
	}
	acct := &fakeHGAccount{loggedIn: true}
	hp := &hgPlayer{series: hg.Series{ID: "s"}, episodes: []hg.Episode{{ID: "e1"}, {ID: "e2"}}}
	a := &app{hg: &hgApp{svc: svc, player: hp}, posted: make(chan func(), 8)}
	a.hg.auth.api = acct
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Background(pal.bg).Children(func() { a.hgCommentsDrawerBody(c, a.hg, hp) })
	}, 420, 600)
	settle := func() {
		t.Helper()
		drainPost(t, a)
		tt.Frame()
		tt.Frame()
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("%v; texts %q", err, tt.Texts())
		}
		tt.Frame()
	}
	publish := func(f *hgCommentFeed) {
		t.Helper()
		click("发布")
		waitUntil(t, a, tt, "sent", func() bool { return !f.sending })
	}
	tt.Frame()
	settle()

	hp.epComments.draft = "太好看了"
	tt.Frame()
	click("发布")
	if !a.hg.auth.loginOpen || a.toast != "登录红果账号后才能发表评论" || hp.epComments.draft != "太好看了" || len(acct.posted) != 0 {
		t.Fatalf("signed out: login %v, toast %q, draft %q, posted %q", a.hg.auth.loginOpen, a.toast, hp.epComments.draft, acct.posted)
	}
	a.hgCloseLogin()
	a.hg.auth.signedIn, a.hg.auth.account = true, hg.Account{Name: "追剧达人"}

	// 连播 turning to the next episode keeps what is being written.
	hp.epIdx = 1
	waitUntil(t, a, tt, "next episode", func() bool { return hp.epComments.episodeID == "e2" && hp.epComments.loaded })
	publish(hp.epComments)
	if !tt.HasText("追剧达人") || !tt.HasText("太好看了") || !tt.HasText("本集评论 2") || hp.epComments.draft != "" || a.toast != "评论已发布" {
		t.Fatalf("after posting: draft %q, toast %q, texts %q", hp.epComments.draft, a.toast, tt.Texts())
	}

	hp.epComments.reply = hgReplyTarget{root: "cm", replyID: "r1", name: "路人"}
	hp.epComments.draft = "同感"
	tt.Frame()
	shotTo(t, tt, "hg-comment-reply")
	publish(hp.epComments)
	waitUntil(t, a, tt, "replies", func() bool { return hp.epComments.threads["cm"].loaded })
	if !tt.HasText("追剧达人 ▸ 路人") || !tt.HasText("同感") || !tt.HasText("已有的回复") || hp.epComments.reply.root != "" {
		t.Fatalf("after replying: %q", tt.Texts())
	}
	shotTo(t, tt, "hg-comment-posted")

	acct.postErr = errors.New("评论内容不合规")
	hp.epComments.draft = "发不出去的"
	tt.Frame()
	publish(hp.epComments)
	if a.toast != "评论没发出去：评论内容不合规" || hp.epComments.draft != "发不出去的" || hp.epComments.sending || len(hp.epComments.items) != 2 {
		t.Fatalf("refused: toast %q, feed %+v", a.toast, hp.epComments)
	}
	acct.postErr = nil

	click("剧评")
	settle()
	hp.seriesComments.draft = "全程无尿点"
	tt.Frame()
	_ = tt.Click("发布") // no score yet
	if hp.seriesComments.sending {
		t.Fatal("a review went out without a score")
	}
	click("8 分")
	shotTo(t, tt, "hg-review-compose")
	publish(hp.seriesComments)
	if !tt.HasText("全程无尿点") || !slices.Equal(acct.posted, []string{"s/e2|太好看了", "s/e2/cm/r1|同感", "s/e2|发不出去的", "s 8分|全程无尿点"}) {
		t.Fatalf("posted %q, texts %q", acct.posted, tt.Texts())
	}
	shotTo(t, tt, "hg-review-posted")
}
