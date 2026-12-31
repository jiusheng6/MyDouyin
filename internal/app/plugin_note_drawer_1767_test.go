package app

import (
	"encoding/json"
	"testing"

	"douyin/internal/plugin"
)

// #1767: 收起栏 under a video note takes its text away and gives the video the
// width, 展开栏 brings it back, beside the video or under it (#1750).
func TestVideoNoteDrawerToggle1767(t *testing.T) {
	t.Parallel()
	env := newPluginTestEnv(t)
	a, tt := env.a, env.tt
	b, _ := plugin.BuiltinBundle("xhs")
	var m plugin.Manifest
	if err := json.Unmarshal(b.ManifestJSON, &m); err != nil {
		t.Fatal(err)
	}
	m.ID, m.Name = "mynotes1767", "MyNotes" // a plugin of the user's own
	fake := &fakeVideoNotesPlugin{}
	a.ensurePluginRegistry().RegisterCustom(m, func(man plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
		fake.BaseInstance = plugin.BaseInstance{M: man, Hist: hist}
		return fake, nil
	})
	internPluginManifest(m)
	a.switchMode(pluginMode(m.ID))
	p := a.activePlugin()
	env.wait(t, "notes", func() bool { return tt.HasText("home笔记0") })

	for _, at := range []struct {
		name    string
		w       int
		split   bool
		stacked bool
	}{{"wide", 1600, false, false}, {"under the drawer's default width", 960, false, false}, {"split", 1380, true, true}} {
		tt.SetSize(at.w, 900)
		a.split.on, a.split.side, a.split.percent = at.split, modeHongguo, 50
		for range 3 {
			tt.Frame()
		}
		if err := tt.Click("home笔记0"); err != nil {
			t.Fatalf("%s: %v", at.name, err)
		}
		env.wait(t, at.name+": the note with its text", func() bool { return p.player != nil && tt.HasText("作者小红") })
		press := func(chip string) {
			t.Helper()
			p.player.paused = true // keeps the bar up
			tt.Frame()
			if !tt.HasText(chip) {
				t.Fatalf("%s: no %s in %q", at.name, chip, tt.Texts())
			}
			if err := tt.Click("切换侧栏"); err != nil {
				t.Fatalf("%s: %v", at.name, err)
			}
			for range 3 {
				tt.Frame()
			}
		}
		bar := func() (w, y float32) {
			r, ok := tt.Find("进度")
			if !ok {
				t.Fatalf("%s: no seek bar", at.name)
			}
			return r.W, r.Y
		}
		w0, y0 := bar()
		press("收起栏")
		w1, y1 := bar()
		if tt.HasText("作者小红") {
			t.Fatalf("%s: 收起栏 left the text: %q", at.name, tt.Texts())
		}
		if at.stacked && y1 < y0+100 || !at.stacked && w1 < w0+200 {
			t.Errorf("%s: the video did not take the room: bar %v wide at %v, then %v at %v", at.name, w0, y0, w1, y1)
		}
		press("展开栏")
		if w2, y2 := bar(); !tt.HasText("作者小红") || w2 != w0 || y2 != y0 {
			t.Errorf("%s: 展开栏 did not put the note back: bar %v at %v, was %v at %v", at.name, w2, y2, w0, y0)
		}
		if at.stacked { // closed, then too narrow for the bar to have 展开栏
			press("收起栏")
			tt.SetSize(960, 900)
			for range 3 {
				tt.Frame()
			}
			if err := tt.Click("展开侧栏"); err != nil {
				t.Fatalf("%s: %v in %q", at.name, err, tt.Texts())
			}
			tt.Frame()
			if !tt.HasText("作者小红") {
				t.Errorf("%s: 展开侧栏 did not put the note back", at.name)
			}
		}
		a.pluginPopFor(p)
		tt.Frame()
	}
}
