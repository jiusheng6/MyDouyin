package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
)

// #2036: U opens 小窗 and, in 小窗 or the main window, goes back to the main
// window playing on, as on Douyin's web player.
func TestPipKeyTogglesMiniPlayer2036(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		mode  appMode
		video dy.Video
	}{
		{"douyin", modeDouyin, dy.Video{ID: "clip"}},
		{"tiktok", modeTikTok, dy.Video{ID: "clip"}},
		{"local", modeDouyin, dy.Video{ID: localIDPrefix + "clip"}},
		{"album", modeDouyin, dy.Video{ID: "clip", Album: &dy.PhotoAlbum{Photos: []dy.Photo{{}, {}}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _, s := newPlayingShortVideo(t)
			a.mode, s.v = tc.mode, tc.video
			tt := ui.NewTester(func(c *ui.Context) { a.playerKeys(c, false, a.pipOn) }, 800, 450)
			tt.Frame()
			tt.Key(0, ui.KeyU)
			tt.Frame()
			if !a.pipOn {
				t.Fatal("U did not open 小窗")
			}
			tt.Key(0, ui.KeyU)
			tt.Frame()
			if a.pipOn || a.paused {
				t.Fatalf("U in 小窗: still open %v, paused %v", a.pipOn, a.paused)
			}
		})
	}
}

func TestPipKeyInMiniPlayerWindow2036(t *testing.T) {
	t.Parallel()
	a, _, _ := newPlayingShortVideo(t)
	a.setPip(true)
	pt := newPipTester(a, 480, 270)
	pt.Frame()
	pt.Key(0, ui.KeyU)
	pt.Frame()
	if a.pipOn || a.paused {
		t.Fatalf("U in 小窗's own window: still open %v, paused %v", a.pipOn, a.paused)
	}
}

func TestPipKeyLeavesTypingAlone2036(t *testing.T) {
	a, tt := newCommentPicTestApp(t, samplePNG(t, 8, 8), "https://cdn.example.test/u.png")
	if err := tt.Click("评论内容"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(0, ui.KeyU)
	tt.Frame()
	if a.pipOn {
		t.Fatal("U typed in a comment opened 小窗")
	}
}

// A key the user already gave something else stays theirs, and 小窗's can be
// bound to another one.
func TestPipKeyCustomBindings2036(t *testing.T) {
	t.Parallel()
	b := resolveKeys(map[string]string{"clear": "U"})
	if len(b[actPip].combos) != 0 || b[actClear].name != "U" {
		t.Fatalf("清屏 on U: 小窗 %q, 清屏 %q", b[actPip].name, b[actClear].name)
	}
	a, _, _ := newPlayingShortVideo(t)
	a.bindKey(actPip, 0, keyCombo{0, ui.KeyI})
	tt := ui.NewTester(func(c *ui.Context) { a.playerKeys(c, false, a.pipOn) }, 800, 450)
	tt.Frame()
	tt.Key(0, ui.KeyU)
	tt.Frame()
	if a.pipOn {
		t.Fatal("the old key still opens 小窗")
	}
	tt.Key(0, ui.KeyI)
	tt.Frame()
	if !a.pipOn {
		t.Fatal("the new key does not open 小窗")
	}
}

func TestPipKeyListedInShortcutSettings2036(t *testing.T) {
	t.Parallel()
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	tt := newTester(a)
	a.openSettings(settingsKeys)
	tt.Frame()
	tvClickScrolled(t, a, tt, "修改打开小窗 / 回到主窗口的快捷键")
	tt.Frame()
	if a.keyRec == nil || a.keyRec.id != actPip {
		t.Fatalf("recording %+v, want 小窗's key", a.keyRec)
	}
}
