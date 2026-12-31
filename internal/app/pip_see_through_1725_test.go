package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

// #1725: 小窗 has a 透明度 of its own, from its pin button's menu, its keys
// and the settings, which leaves the main window as it is and is there again
// at the next launch.
func TestPipSeeThrough1725(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")
	a := withRoots(&app{pages: []*page{stub("推荐", 2)}})
	a.loadSettings(file)
	ready(t, a.feed.list[0])
	a.setPip(true)
	pt := newPipTester(a, 480, 270)
	pt.Move(240, 200)
	pt.Frame()
	if err := pt.RightClick("取消置顶"); err != nil {
		t.Fatal(err)
	}
	pt.Frame()
	if err := pt.ChooseMenuItem("透明度 40%"); err != nil {
		t.Fatal(err)
	}
	pt.Frame()
	pt.Frame()
	if a.pipSeeThrough != 0.4 || a.seeThrough != 0 || !a.pipPinned() || !pt.HasText("透明度 40%") {
		t.Fatalf("menu: 小窗 %v, main %v, pinned %v, shown %q", a.pipSeeThrough, a.seeThrough, a.pipPinned(), pt.Texts())
	}
	shot(t, pt, "pip-see-through.png")
	pt.Key(ui.Cmd|ui.Shift, ui.KeyBracketRight)
	if a.pipSeeThrough != 0.5 || a.seeThrough != 0 {
		t.Fatalf("key in 小窗: 小窗 %v, main %v", a.pipSeeThrough, a.seeThrough)
	}
	a.setPip(false)

	tt := newTester(a)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyBracketRight)
	tt.Frame()
	if a.pipSeeThrough != 0.5 || a.seeThrough != 0.1 {
		t.Fatalf("key in the main window: 小窗 %v, main %v", a.pipSeeThrough, a.seeThrough)
	}
	a.openSettings(settingsLook)
	tt.Frame()
	tvClickScrolled(t, a, tt, "小窗透明度滑块")
	shot(t, tt, "pip-see-through-settings.png")
	tt.Key(0, ui.KeyEnd)
	tt.Frame()
	if a.pipSeeThrough != maxSeeThrough || a.seeThrough != 0.1 {
		t.Fatalf("slider at its end: 小窗 %v, main %v", a.pipSeeThrough, a.seeThrough)
	}
	tt.Key(0, ui.KeyHome)
	tt.Frame()
	flushTestSettings(t, a)
	next := &app{}
	next.loadSettings(file)
	if next.pipSeeThrough != 0 || next.seeThrough != 0.1 {
		t.Fatalf("read back: 小窗 %v, main %v, want an opaque 小窗 over a see-through window", next.pipSeeThrough, next.seeThrough)
	}
}

// Settings from before #1725 keep 小窗 as see-through as it was.
func TestPipSeeThrough1725FromOneValue(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(file, []byte(`{"seeThrough":0.4}`), 0o600); err != nil {
		t.Fatal(err)
	}
	a := &app{}
	a.loadSettings(file)
	if a.pipSeeThrough != 0.4 || a.seeThrough != 0.4 {
		t.Fatalf("小窗 %v, main %v", a.pipSeeThrough, a.seeThrough)
	}
}
