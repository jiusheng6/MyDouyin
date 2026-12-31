package app

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
)

func pipCommentsApp(t *testing.T) *app {
	t.Helper()
	p := stub("推荐", 3)
	for i, s := range p.list {
		s.v.ID, s.v.AuthorID, s.v.Comments = fmt.Sprint("v", i), "au", 30
		ready(t, s)
		sh := &sheet{total: 30, v: s.v, done: true}
		for j := range 30 {
			sh.items = append(sh.items, dy.Comment{ID: fmt.Sprintf("%d-%d", i, j), Author: "网友", Text: fmt.Sprintf("视频%d的第%d条评论", i, j), Time: time.Now()})
		}
		s.comments = sh
	}
	a := withRoots(&app{pages: []*page{p}, posted: make(chan func(), 64)})
	a.setPip(true)
	return a
}

// #1813: 小窗's 评论 button shows the video's comments beside it, which follow
// it to the next video and scroll without stepping it, and hides them again.
func TestPipComments(t *testing.T) {
	a := pipCommentsApp(t)
	p := a.feed
	pt := newPipTester(a, 480, 270)
	pt.Move(100, 200)
	pt.Frame()
	if pt.HasText("视频0的第0条评论") {
		t.Fatal("comments shown before they are asked for")
	}
	click(t, pt, "显示评论")
	pt.SetSize(480+pipCommentsW, 270) // as widenPip has it
	settle := func() {
		for range 3 {
			pt.Advance(300 * time.Millisecond)
			pt.Frame()
		}
	}
	settle()
	shot(t, pt, "pip-comments.png")
	first, ok := pt.Find("视频0的第0条评论")
	if !ok || first.X < 480 || first.X+first.W > 480+pipCommentsW {
		t.Fatalf("comments not beside the video: %+v %q", first, pt.Texts())
	}
	if r, ok := pt.Find("关闭小窗"); !ok || r.X+r.W > 480 {
		t.Fatalf("the video's bar runs under the comments: %+v", r)
	}

	pt.Move(600, 150)
	pt.Scroll(600, 150, 0, 200)
	settle()
	if after, ok := pt.Find("视频0的第0条评论"); p.idx != 0 || ok && after.Y >= first.Y {
		t.Fatalf("wheel over the comments: video %d, first comment at %+v, was %+v", p.idx, after, first)
	}
	pt.Scroll(100, 80, 0, 100)
	settle()
	if p.idx != 1 || !pt.HasText("视频1的第0条评论") || pt.HasText("视频0的") {
		t.Fatalf("next video: index %d, %q", p.idx, pt.Texts())
	}

	// A live room has none; the video after it has them again.
	p.list[1].v.Live = &dy.Live{}
	settle()
	if a.pipComments.wide || pt.HasText("条评论") {
		t.Fatal("comments beside a live room")
	}
	p.list[1].v.Live = nil
	settle()
	if !a.pipComments.wide || !pt.HasText("视频1的第0条评论") {
		t.Fatal("comments gone after a live room")
	}

	click(t, pt, "关闭评论")
	settle()
	if a.pipComments.on || a.pipComments.wide || a.sheet != nil || pt.HasText("条评论") || !a.pipOn {
		t.Fatalf("closed: %+v, sheet %v, 小窗 %v", a.pipComments, a.sheet, a.pipOn)
	}
}

// The main window leaves the panel to 小窗 and has it back as it was; typing a
// comment leaves the player's keys alone; an author opens in the main window.
func TestPipCommentsAndMainWindow(t *testing.T) {
	for _, open := range []bool{false, true} {
		a := pipCommentsApp(t)
		a.signedIn = true
		if open {
			a.comments(a.feed.list[0])
		}
		a.setPipComments(true)
		pt, main := newPipTester(a, 480+pipCommentsW, 480), newTester(a)
		pt.Frame()
		main.Frame()
		if !pt.HasText("视频0的第0条评论") || main.HasText("视频0的第0条评论") {
			t.Fatal("the comments should show in 小窗 alone")
		}
		click(t, pt, "评论内容")
		pt.Frame()
		pt.Key(0, ui.KeySpace)
		pt.Key(0, ui.KeyDown)
		pt.Frame()
		if a.paused || a.feed.idx != 0 {
			t.Fatalf("typing paused (%v) or stepped to %d", a.paused, a.feed.idx)
		}
		a.setPip(false)
		main.Frame()
		if a.pipComments != (pipComments{mainOpen: open}) || main.HasText("视频0的第0条评论") != open {
			t.Fatalf("after 小窗, open before %v: %+v", open, a.pipComments)
		}
	}

	a := pipCommentsApp(t)
	a.setPipComments(true)
	a.openAuthorFn = func(*page, string, string) { a.pages = append(a.pages, &page{title: "作者", grid: true}) }
	a.feed.list[0].comments.items[0].AuthorID = "someone"
	pt := newPipTester(a, 480+pipCommentsW, 480)
	pt.Frame()
	click(t, pt, "查看 网友 主页")
	pt.Frame()
	if a.pipOn || a.pipComments.on {
		t.Fatal("an author's page should bring the main window back")
	}
}

// Comments not asked for yet load as 小窗 shows them, whichever tab the main
// window's panel was on.
func TestPipCommentsLoad(t *testing.T) {
	a := pipCommentsApp(t)
	sl := a.feed.list[0]
	sl.comments = &sheet{v: sl.v, tab: sheetTabAuthor, author: &sheetFeed{done: true}, next: func() ([]dy.Comment, error) {
		return []dy.Comment{{ID: "n", Author: "网友", Text: "刚载入的评论"}}, nil
	}}
	a.sheet = sl.comments
	pt := newPipTester(a, 480+pipCommentsW, 270)
	a.setPipComments(true)
	pt.Frame()
	drain(t, a, func() bool { return len(sl.comments.items) > 0 })
	pt.Frame()
	if !pt.HasText("刚载入的评论") {
		t.Fatalf("comments not loaded: %q", pt.Texts())
	}
}

func TestPipCommentsBounds(t *testing.T) {
	work := mygo.Rectangle{X: 0, Y: 25, Width: 1440, Height: 875}
	for _, tc := range []struct{ from, want mygo.Rectangle }{
		{mygo.Rectangle{X: 100, Y: 100, Width: 480, Height: 270}, mygo.Rectangle{X: 100, Y: 100, Width: 800, Height: 270}},
		{mygo.Rectangle{X: 940, Y: 600, Width: 480, Height: 270}, mygo.Rectangle{X: 640, Y: 600, Width: 800, Height: 270}}, // at the right edge
		{mygo.Rectangle{X: 100, Y: 760, Width: 240, Height: 135}, mygo.Rectangle{X: 100, Y: 630, Width: 800, Height: 270}}, // too low for comments
		{mygo.Rectangle{X: 100, Y: 100, Width: 270, Height: 480}, mygo.Rectangle{X: 100, Y: 100, Width: 590, Height: 480}},
	} {
		got := tc.from
		got.Width, got.Height = pipWithComments(got.Width, got.Height)
		if got = insideWork(got, work); got != tc.want {
			t.Errorf("%+v widens to %+v, want %+v", tc.from, got, tc.want)
		}
	}
}
