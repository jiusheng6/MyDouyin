package app

import (
	"path/filepath"
	"testing"
	"time"

	"douyin/internal/dy"
)

// #1804: 更多's 音乐标签 hides the music on the caption at once, and it stays
// hidden the next launch, 沉浸播放 on or off.
func TestMusicTagToggle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	newApp := func() *app {
		p := stub("推荐", 1)
		p.list[0].v.Music = dy.Music{ID: "m", Title: "晚风"}
		p.list[0].v.Desc = "看海的一天"
		ready(t, p.list[0])
		a := withRoots(&app{pages: []*page{p}})
		a.loadSettings(path)
		return a
	}
	a := newApp()
	tt := newTester(a)
	tt.Move(500, 300)
	tt.Frame()
	if !tt.HasText("听配乐") {
		t.Fatalf("no music on the caption by default: %q", tt.Texts())
	}
	shot(t, tt, "music-shown.png")
	openBarMore(t, tt)
	shot(t, tt, "music-menu.png")
	click(t, tt, "音乐标签")
	tt.Frame()
	if tt.HasText("听配乐") || !tt.HasText("看海的一天") {
		t.Fatalf("music not hidden alone: %q", tt.Texts())
	}
	a.barMoreOpen = false
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	shot(t, tt, "music-hidden.png")

	flushTestSettings(t, a)
	next := newApp()
	for _, keep := range []bool{false, true} {
		next.keepOverlay = keep
		tt = newTester(next)
		tt.Move(500, 300)
		tt.Frame()
		if tt.HasText("听配乐") || !tt.HasText("看海的一天") {
			t.Fatalf("沉浸播放 off=%v after a restart: %q", keep, tt.Texts())
		}
	}
	openBarMore(t, tt)
	click(t, tt, "音乐标签")
	tt.Frame()
	if !tt.HasText("听配乐") {
		t.Fatal("音乐标签 did not bring the music back")
	}
}
