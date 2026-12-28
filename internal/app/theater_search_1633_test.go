package app

import (
	"testing"

	"douyin/internal/dy"
	"github.com/egoist/mygo/ui"
)

const promptWord = "猫猫跳舞"

// commentedVideo is 推荐 playing a video whose comments suggest promptWord,
// in 1280 by 820.
func commentedVideo(t *testing.T) (*app, *ui.Tester) {
	t.Helper()
	p := stub("推荐", 1)
	ready(t, p.list[0])
	p.list[0].v = dy.Video{ID: "v0", Author: "作者", AuthorID: "sec-a", Desc: "视频文案", Comments: 1,
		CommentSearch: dy.SearchPrompt{Word: promptWord}}
	a := withRoots(&app{pages: []*page{p}, posted: make(chan func(), 64), c: guessClient(t, &guessWeb{})})
	tt := newTester(a)
	tt.SetSize(1280, 820)
	return a, tt
}

func clickFrame(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatalf("%s: %v in %q", label, err, tt.Texts())
	}
	tt.Frame()
}

// #1633: a search opened from the comments of a video in 网页全屏 or 全屏
// shows its results in the page, and every way back from it finds the video
// as large as it was, the comments still beside it.
func TestSearchFromTheaterComments1633(t *testing.T) {
	t.Parallel()
	for _, size := range []struct {
		name  string
		enter func(*app)
		full  bool
	}{
		{"网页全屏", (*app).toggleTheater, false},
		{"全屏", (*app).toggleFullScreen, true},
	} {
		for _, way := range []struct {
			name string
			back func(*testing.T, *app, *ui.Tester)
		}{
			{"返回按钮", func(t *testing.T, _ *app, tt *ui.Tester) { clickFrame(t, tt, "返回") }},
			{"Esc", func(_ *testing.T, _ *app, tt *ui.Tester) { tt.Key(0, ui.KeyEscape) }},
			{"退出搜索", func(t *testing.T, _ *app, tt *ui.Tester) { clickFrame(t, tt, "返回首页 / 退出搜索") }},
			{"标签页后退", func(t *testing.T, a *app, tt *ui.Tester) {
				a.setBrowserMode(true)
				tt.Frame()
				tt.Key(0, ui.KeyBack)
			}},
			{"搜出的视频播过", func(_ *testing.T, a *app, tt *ui.Tester) {
				s := a.cur()
				s.list, s.done = []*slot{{v: dy.Video{ID: "found"}}}, true
				ready(t, s.list[0])
				a.play(s, 0)
				tt.Frame()
				tt.Key(0, ui.KeyBack)
				tt.Frame()
				tt.Key(0, ui.KeyBack)
			}},
		} {
			t.Run(size.name+"/"+way.name, func(t *testing.T) {
				t.Parallel()
				a, tt := commentedVideo(t)
				size.enter(a)
				a.comments(a.shownVideo())
				tt.Frame()
				clickFrame(t, tt, "大家都在搜："+promptWord)
				if a.cur().query != promptWord || a.theater || a.fullScreen() {
					t.Fatalf("searching: page %q, theater %v, full screen %v", a.cur().title, a.theater, a.fullScreen())
				}
				way.back(t, a, tt)
				tt.Frame()
				if a.cur() != a.feed || !a.theater || a.fullScreen() != size.full {
					t.Fatalf("back: page %q, theater %v, full screen %v", a.cur().title, a.theater, a.fullScreen())
				}
				if !tt.HasText(promptWord) {
					t.Fatalf("the comments closed: %q", tt.Texts())
				}
				size.enter(a)
				if a.theater || a.fullScreen() {
					t.Fatalf("left again: theater %v, full screen %v", a.theater, a.fullScreen())
				}
			})
		}
	}
}

// #1633: a search from the regular layout comes back to it, its comments open
// or closed as they were, and going forward to the results again leaves
// 网页全屏 as opening them did.
func TestSearchBackKeepsRegularLayout1633(t *testing.T) {
	t.Parallel()
	a, tt := commentedVideo(t)
	tt.Frame()
	for _, open := range []bool{true, false} {
		a.sheet = nil
		if open {
			a.comments(a.shownVideo())
		}
		a.search("猫猫")
		tt.Frame()
		tt.Key(0, ui.KeyBack)
		tt.Frame()
		if a.cur() != a.feed || a.theater || tt.HasText(promptWord) != open {
			t.Fatalf("back: page %q, theater %v, comments %v, want %v", a.cur().title, a.theater, a.sheet != nil, open)
		}
	}
	a.toggleTheater()
	tt.Frame()
	tt.Key(0, ui.KeyForward)
	tt.Frame()
	if a.cur().query != "猫猫" || a.theater {
		t.Fatalf("forward: page %q, theater %v", a.cur().title, a.theater)
	}
	tt.Key(0, ui.KeyBack)
	tt.Frame()
	if a.cur() != a.feed || !a.theater {
		t.Fatalf("back again: page %q, theater %v", a.cur().title, a.theater)
	}
}
