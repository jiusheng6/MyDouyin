package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	livepkg "douyin/internal/live"
)

// #1950: resting on a streamer on air tells the day the broadcast began, not
// only its hour, on a line of its own.
func TestLiveStartDate1950(t *testing.T) {
	env := newMyLiveTestEnv(t)
	t.Cleanup(func() { uiEnglish.Store(false) })
	a := env.a
	l := a.ensureLive()
	start := env.clock.Add(-30 * time.Hour)
	if _, _, err := l.follows.Add(livepkg.Channel{Platform: livepkg.PlatformHuya, RoomID: "1", Name: "允夏要吃饱饱吖", Group: "LOL", RemarkLocked: true, GroupLocked: true}); err != nil {
		t.Fatal(err)
	}
	env.backend.statuses["huya:1"] = livepkg.RoomStatus{Platform: livepkg.PlatformHuya, RoomID: "1", Anchor: "允夏要吃饱饱吖", Title: "【上海】陪我一起跨年", State: livepkg.StateLive, StartedAt: start}
	a.switchMode(modeLive)
	env.settle()
	for _, english := range []bool{false, true} {
		uiEnglish.Store(english)
		env.tt.Move(700, 500)
		env.advance(time.Second)
		row, ok := env.tt.Find("【上海】陪我一起跨年")
		if !ok {
			t.Fatalf("no row: %q", env.tt.Texts())
		}
		env.tt.Move(row.X+5, row.Y+5)
		env.advance(2 * time.Second)
		date := start.Local().Format("2006-01-02 15:04")
		tip := ""
		for _, s := range env.tt.Texts() {
			if strings.Contains(s, date) {
				tip = s
			}
		}
		if first, rest, _ := strings.Cut(tip, "\n"); first != tl(date+" 开播") || rest != tl("点击切换，或拖动到右侧画面自动分屏") {
			t.Fatalf("English %v: the tip is %q", english, tip)
		}
		saveLiveShot(t, env.tt, fmt.Sprintf("1950-start-en=%v", english))
	}
}

// #1950: a pane's header is as small as the bar of a room in its own window,
// and its buttons stay inside it at every width, in either language.
func TestLiveGridHeader1950(t *testing.T) {
	env := liveGridWithLines(t, liveLayout2x2)
	t.Cleanup(func() { uiEnglish.Store(false) })
	a, l := env.a, env.a.ml
	for _, cell := range l.cells[:3] {
		cell.plan.Qualities = []livepkg.Quality{{ID: "0", Label: "蓝光 10M", Active: true}}
	}
	heads := func(name string) (found []struct{ x, right, h float32 }) {
		for _, info := range env.tt.AccessAll() {
			if b := info.Bounds; info.Name == tl(name) && b.Y < 110 && b.W > 0 {
				found = append(found, struct{ x, right, h float32 }{b.X, b.X + b.W, b.H})
			}
		}
		return found
	}
	for _, english := range []bool{false, true} {
		uiEnglish.Store(english)
		for _, ly := range []liveGridLayout{liveLayout2x2, liveLayout3x3} {
			a.liveSetLayout(ly)
			for w := 1000; w <= 2400; w += 50 {
				env.tt.SetSize(w, 1000)
				for range 3 {
					env.tt.Frame()
				}
				cols := float32(ly.cols())
				pane := (float32(w) - 289 - 12) / cols
				closes := heads("关闭画面")
				if len(closes) != min(ly.cols(), 3) {
					t.Fatalf("%s at %d (English %v): %d 关闭 in the top row", ly, w, english, len(closes))
				}
				for i, b := range closes {
					if right := 295 + pane*float32(i+1); b.right > right-4 || b.h > 24 {
						t.Fatalf("%s at %d (English %v): 关闭 %d at %+v, its pane ends at %v", ly, w, english, i+1, b, right)
					}
				}
				title, ok := env.tt.Find(l.cells[0].displayTitle())
				if !ok || title.W < 40 || title.H > 16 {
					t.Fatalf("%s at %d (English %v): title %+v", ly, w, english, title)
				}
			}
			// The reporter's window: 2441 px at 150%.
			env.tt.SetSize(1627, 1229)
			env.advance(time.Second)
			if n := len(heads("独立窗口播放")); n != ly.cols() {
				t.Errorf("%s (English %v): %d 独立窗口播放 in the top row", ly, english, n)
			}
			saveLiveShot(t, env.tt, fmt.Sprintf("1950-grid-%s-en=%v", ly, english))
		}
	}
	uiEnglish.Store(false)
	a.liveSetLayout(liveLayout2x2)
	env.tt.SetSize(1000, 700)
	env.advance(time.Second)
	if n := len(heads("刷新画面")); n != 2 {
		t.Errorf("a narrow 2x2 shows %d 刷新画面 in the top row", n)
	}
	saveLiveShot(t, env.tt, "1950-grid-narrow")
}
