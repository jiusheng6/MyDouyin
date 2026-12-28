package app

import (
	"testing"
	"time"

	"douyin/internal/dy"
	"github.com/egoist/mygo/ui"
)

// theaterSearch is commentedVideo as enter leaves it, its controls gone.
func theaterSearch(t *testing.T, enter func(*app)) (*app, *ui.Tester) {
	t.Helper()
	a, tt := commentedVideo(t)
	a.hot = []dy.Hot{{Word: "热搜词"}}
	enter(a)
	for range 10 {
		tt.Frame()
		tt.Advance(time.Second)
	}
	tt.Frame()
	if box, ok := tt.Access("搜索"); ok {
		t.Fatalf("the search field shows over the picture with the controls gone: %+v", box)
	}
	return a, tt
}

// #1636: 网页全屏 and 全屏 have a search field at the top, which comes and
// goes with the controls, stays while it is typed in, and searches as the top
// bar's does; back from the results the video is as large as it was.
func TestTheaterSearchField1636(t *testing.T) {
	t.Parallel()
	for name, enter := range map[string]func(*app){"网页全屏": (*app).toggleTheater, "全屏": (*app).toggleFullScreen} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a, tt := theaterSearch(t, enter)
			full := a.fullScreen()
			tt.Move(400, 300)
			tt.Move(410, 300)
			tt.Advance(300 * time.Millisecond)
			tt.Frame()
			shot(t, tt, "1636-"+name+".png")
			clickFrame(t, tt, "搜索")
			box, _ := tt.Access("搜索")
			hot, ok := tt.Find("抖音热搜")
			if !ok || hot.Y < box.Bounds.Y+box.Bounds.H || hot.Y > box.Bounds.Y+box.Bounds.H+60 || hot.X > box.Bounds.X+box.Bounds.W || hot.X+hot.W < box.Bounds.X {
				t.Fatalf("the dropdown %+v is not under the field %+v", hot, box.Bounds)
			}
			shot(t, tt, "1636-"+name+"-hot.png")
			tt.Type("猫猫")
			for range 5 {
				tt.Advance(time.Second)
				tt.Frame()
			}
			if a.query != "猫猫" || !tt.Focused("搜索") || !a.theater {
				t.Fatalf("typing: query %q, focused %v, theater %v", a.query, tt.Focused("搜索"), a.theater)
			}
			tt.Key(0, ui.KeyEnter)
			tt.Frame()
			if a.cur().query != "猫猫" || a.theater || a.fullScreen() {
				t.Fatalf("Enter: page %q, theater %v, full screen %v", a.cur().title, a.theater, a.fullScreen())
			}
			clickFrame(t, tt, "返回")
			if a.cur() != a.feed || !a.theater || a.fullScreen() != full {
				t.Fatalf("back: page %q, theater %v, full screen %v", a.cur().title, a.theater, a.fullScreen())
			}
		})
	}
}

// #1636: the search shortcut focuses that field with the controls gone. Esc
// leaves the field first and the video's size next.
func TestTheaterSearchShortcut1636(t *testing.T) {
	t.Parallel()
	a, tt := theaterSearch(t, (*app).toggleFullScreen)
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	tt.Type("猫猫")
	tt.Frame()
	if a.query != "猫猫" || !a.theater || !a.fullScreen() {
		t.Fatalf("the shortcut: query %q, theater %v, full screen %v", a.query, a.theater, a.fullScreen())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if tt.Focused("搜索") || !a.theater || !a.fullScreen() {
		t.Fatalf("Esc in the field: focused %v, theater %v, full screen %v", tt.Focused("搜索"), a.theater, a.fullScreen())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.theater || a.fullScreen() {
		t.Fatalf("Esc out of the field: theater %v, full screen %v", a.theater, a.fullScreen())
	}
}

// 清屏 leaves the picture alone, so there the shortcut goes to the top bar's
// field, out of 网页全屏, as it did before #1636.
func TestTheaterSearchShortcutClear1636(t *testing.T) {
	t.Parallel()
	a, tt := theaterSearch(t, (*app).toggleTheater)
	a.setClear(true)
	tt.Move(400, 300)
	tt.Move(410, 300)
	tt.Frame()
	if _, ok := tt.Access("搜索"); ok {
		t.Fatal("清屏 shows the search field")
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	tt.Type("猫猫")
	tt.Frame()
	if a.query != "猫猫" || a.theater {
		t.Fatalf("query %q, theater %v", a.query, a.theater)
	}
}

// #1636: the field keeps clear of the back button and of Windows' caption
// buttons, in windows narrow and wide, with the comments beside the video too.
func TestTheaterSearchFieldPlace1636(t *testing.T) {
	t.Parallel()
	for _, w := range []int{480, 800, 1280, 2560} {
		for _, comments := range []bool{false, true} {
			a, tt := commentedVideo(t)
			a.toggleTheater()
			tt.SetSize(w, 820)
			tt.SetTitleBar(ui.TitleBar{Height: topBarHeight, Right: 138, Bottom: topBarHeight})
			if comments {
				a.comments(a.shownVideo())
			}
			for range 4 {
				tt.Advance(300 * time.Millisecond)
				tt.Frame()
			}
			if w == 1280 && comments {
				shot(t, tt, "1636-comments.png")
			}
			field, ok := tt.Access("搜索")
			if !ok {
				if w >= 1280 || w == 480 && !comments {
					t.Fatalf("%d wide, comments %v: no search field", w, comments)
				}
				continue
			}
			button, _ := tt.Access("搜索按钮")
			back, _ := tt.Access(onOff(comments, "返回", "退出网页全屏"))
			stage := a.pictureBounds
			right := button.Bounds.X + button.Bounds.W
			if field.Bounds.X < back.Bounds.X+back.Bounds.W || right > float32(w-138) || right > stage.X+stage.W {
				t.Fatalf("%d wide, comments %v: field %+v to %v, back %+v, stage %+v", w, comments, field.Bounds, right, back.Bounds, stage)
			}
		}
	}
}
