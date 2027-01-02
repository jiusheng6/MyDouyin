package app

import (
	"strings"
	"testing"
	"time"

	"douyin/internal/dy"
	"github.com/egoist/mygo/ui"
)

// #2015: the comment box grows with a long comment up to four lines, then
// scrolls, and is one line again once cleared or sent. Enter sends,
// Shift+Enter breaks the line, and ↑↓ still choose in the @ picker.
func TestCommentBoxGrows2015(t *testing.T) {
	t.Parallel()
	var sent []string
	a := withRoots(&app{
		pages:    []*page{stub("推荐", 1)},
		signedIn: true,
		posted:   make(chan func(), 16),
		shareFriends: []dy.Sharee{
			{ID: "sec-ming", UID: "101", Name: "小明"},
			{ID: "sec-hong", UID: "102", Name: "小红"},
		},
		publishComment: func(req dy.PublishCommentReq) (dy.Comment, error) {
			sent = append(sent, req.Text)
			return dy.Comment{ID: "c1", Author: "我", Text: req.Text, Time: time.Now()}, nil
		},
	})
	sh := &sheet{v: dy.Video{ID: "v2015"}, done: true}
	sh.draft.reply = &replyTarget{rootID: "c0", author: "甲"}
	a.sheet = sh
	tt := newTester(a)
	tt.Frame()
	box := func() ui.Rect {
		t.Helper()
		r, ok := tt.Find("评论内容")
		if !ok {
			t.Fatal("no comment box")
		}
		return r
	}
	one := box().H
	if err := tt.Click("评论内容"); err != nil {
		t.Fatal(err)
	}
	long := "这条评论写得很长，超过一行要换行 with some English words"
	tt.Type(long)
	tt.Frame()
	grown := box().H
	if grown < one*1.5 {
		t.Fatalf("a long comment shows in %v, one line is %v", grown, one)
	}
	send, _ := tt.Find("发送评论")
	if b := box(); b.X+b.W > send.X || send.Y+send.H > b.Y+b.H+2 {
		t.Fatalf("发送 %+v beside the grown box %+v", send, b)
	}
	shot(t, tt, "2015-multiline.png")

	tt.Type(strings.Repeat(long, 5))
	tt.Frame()
	most := box().H
	tt.Type(long)
	tt.Frame()
	if most <= grown || box().H != most || most > one*4 {
		t.Fatalf("the box goes %v, %v, %v: it should stop at four lines", grown, most, box().H)
	}
	shot(t, tt, "2015-max.png")

	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	if sh.draft.buf.Len() != 0 || box().H != one {
		t.Fatalf("cleared, the box is %v high, want %v", box().H, one)
	}

	tt.Type("第一行")
	tt.Key(ui.Shift, ui.KeyEnter)
	tt.Type("第二行")
	tt.Frame()
	if len(sent) != 0 || sh.draft.buf.String() != "第一行\n第二行" || box().H <= one {
		t.Fatalf("Shift+Enter: sent %q, draft %q, %v high", sent, sh.draft.buf.String(), box().H)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	drainPosted(t, a.posted)
	tt.Frame()
	if len(sent) != 1 || sent[0] != "第一行\n第二行" || sh.draft.buf.Len() != 0 || box().H != one {
		t.Fatalf("Enter: sent %q, draft %q, %v high", sent, sh.draft.buf.String(), box().H)
	}
	shot(t, tt, "2015-sent.png")

	tt.Type("@小")
	tt.Frame()
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := sh.draft.buf.String(); got != "@小红 " || len(sent) != 1 {
		t.Fatalf("↓ and Enter in the @ picker: draft %q, sent %q", got, sent)
	}
}
