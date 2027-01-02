package app

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// An app set to light in 设置 → 外观与窗口 is light and has its own accent
// whenever it shows, the others keep the global theme, and the top bar's
// button turns its own look around; all of it is kept and backed up (#2011).
func TestModeTheme2011(t *testing.T) {
	origSource, origCSS := applyNativeThemeSource, applyNativeGTKCSS
	t.Cleanup(func() { applyNativeThemeSource, applyNativeGTKCSS = origSource, origCSS })
	var native mygo.ThemeSource
	applyNativeThemeSource = func(src mygo.ThemeSource) { native = src }
	applyNativeGTKCSS = func(string) error { return nil }

	a, _ := newFQTestApp(t, nil)
	a.loadSettings(t.TempDir() + "/settings.json")
	t.Cleanup(func() { stopSettingsSave(a) })
	a.orbit.theme = "dark"
	tt := newTesterSized(a, 1280, 820)
	shows := func(mode appMode, dark bool, accent ui.Color) {
		t.Helper()
		if a.mode != mode {
			a.switchMode(mode)
		}
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		if pal.dark != dark || pal.accent != accent {
			t.Fatalf("%s: dark %v, accent %v; want %v, %v", mode, pal.dark, pal.accent, dark, accent)
		}
		a.win = &mygo.Window{} // the menus and the caption buttons follow
		a.syncThemeSource()
		a.win = nil
		if want := onOff(dark, mygo.ThemeDark, mygo.ThemeLight); native != want {
			t.Fatalf("%s: native theme %v, want %v", mode, native, want)
		}
		if a.orbit.theme != "dark" {
			t.Fatalf("%s: the global theme became %q", mode, a.orbit.theme)
		}
	}
	for _, m := range []appMode{modeDouyin, modeFanqie} {
		shows(m, true, paletteFor(true, m).accent)
	}
	a.switchMode(modeDouyin)

	a.openSettings(settingsLook)
	tt.Frame()
	tvClickScrolled(t, a, tt, "按应用设置主题")
	tt.Frame()
	// press clicks what is called name, in the control called in if given,
	// scrolling the list from its top to where it shows.
	press := func(in, name string) {
		t.Helper()
		tt.Scroll(700, 500, 0, -4000)
		for range 40 {
			tt.Advance(100 * time.Millisecond)
			tt.Frame()
			g := ui.Rect{W: 1280, H: 820}
			if in != "" {
				g, _ = tt.Find(in)
			}
			for _, n := range tt.AccessAll() {
				x, y := n.Bounds.X+n.Bounds.W/2, n.Bounds.Y+n.Bounds.H/2
				if n.Name == name && x > g.X && x < g.X+g.W && y > g.Y && y < g.Y+g.H && y > 200 && y < 680 {
					tt.ClickAt(x, y)
					tt.Frame()
					return
				}
			}
			tt.Scroll(700, 500, 0, 60)
		}
		t.Fatalf("no %s in %q", name, in)
	}
	press("番茄主题选择", "浅色")
	press("红果主题选择", "浅色")
	press("", "番茄主题色：绿色")
	press("", "抖音主题色：蓝色")
	tt.Frame()
	if !tt.HasText("3 个单独设置") {
		t.Fatalf("no count of the apps set apart: %q", tt.Texts())
	}
	if !pal.dark || pal.accent != ui.Hex("#3b82f6") {
		t.Fatalf("抖音 under 设置: dark %v, accent %v", pal.dark, pal.accent)
	}
	shotTo(t, tt, "2011-settings-dark")
	press("抖音主题选择", "浅色") // the app in use changes at once
	if pal.dark {
		t.Fatal("抖音 stays dark")
	}
	shotTo(t, tt, "2011-settings-light")
	press("抖音主题选择", "跟随全局")
	a.settingsOpen = false

	shows(modeDouyin, true, ui.Hex("#3b82f6"))
	shotTo(t, tt, "2011-douyin-dark")
	shows(modeFanqie, false, ui.Hex("#059669"))
	shotTo(t, tt, "2011-fanqie-light")
	shows(modeTikTok, true, douyinAccent)

	a.switchMode(modeFanqie)
	a.toggleEffectiveTheme()
	shows(modeFanqie, true, ui.Hex("#059669"))
	a.toggleEffectiveTheme()
	shows(modeFanqie, false, ui.Hex("#059669"))

	flushTestSettings(t, a)
	raw, err := os.ReadFile(a.settingsFile)
	if err != nil || !strings.Contains(string(raw), `"fanqie": "light"`) || strings.Contains(string(raw), `"douyin": "light"`) {
		t.Fatalf("settings.json: %v\n%s", err, raw)
	}
	again := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	again.loadSettings(a.settingsFile)
	data, err := a.settingsBackupJSON(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	restored := settingsApp(t, `{}`)
	if _, err := restored.restoreSettings(data); err != nil {
		t.Fatal(err)
	}
	for name, b := range map[string]*app{"next launch": again, "backup": restored} {
		if b.isDarkFor(modeFanqie) || b.isDarkFor(modeHongguo) || !b.isDarkFor(modeDouyin) || b.paletteFor(true, modeDouyin).accent != ui.Hex("#3b82f6") {
			t.Fatalf("%s: looks %v, accents %v", name, b.modeThemes, b.modeAccents)
		}
	}

	// A damaged file changes nothing.
	bad := settingsApp(t, `{"theme":"dark","modeThemes":{"bili":"sepia","nope":"light"},"modeAccents":{"bili":"url(x)","youtube":"#ffffff"}}`)
	if s := bad.current(); len(s.ModeThemes)+len(s.ModeAccents) != 0 || !bad.isDarkFor(modeBili) {
		t.Fatalf("kept %v, %v", s.ModeThemes, s.ModeAccents)
	}
}

// Each window takes an app's look set in another, and B站's own window has
// B站's look rather than the global one (#2011).
func TestModeThemeWindows2011(t *testing.T) {
	a, tab, _ := newWindowsApp(t)
	a.orbit.theme = "dark"
	a.saveSettings()
	a.tearOffTab(tab.id, a.nextFrame())
	w := a.windows[0]
	tt := drawWindow(t, w)
	a.setModeTheme(modeYouTube, "light")
	a.setModeAccent(modeYouTube, "#8b5cf6")
	a.saveSettings()
	tt.Frame()
	if w.isDarkFor(modeYouTube) || w.paletteFor(false, w.mode).accent != ui.Hex("#8b5cf6") || !a.isDarkFor(a.mode) {
		t.Fatalf("second window: looks %v, accents %v", w.modeThemes, w.modeAccents)
	}
	w.setModeTheme(modeYouTube, "")
	w.saveSettings()
	if a.ownTheme(modeYouTube) != "" {
		t.Fatalf("first window keeps %v", a.modeThemes)
	}

	a.setModeTheme(modeBili, "light")
	a.ensureBili()
	bw := &biliWindow{app: a, speed: 1}
	lum := func() int {
		bt := ui.NewTester(bw.view, 900, 600)
		bt.Frame()
		c := bt.Image().RGBAAt(450, 590)
		return int(c.R) + int(c.G) + int(c.B)
	}
	light := lum()
	a.setModeTheme(modeBili, "")
	if dark := lum(); light < 600 || dark > 150 {
		t.Fatalf("B站's window: ground %d when light, %d when dark", light, dark)
	}
}

func TestModeThemeEnglish2011(t *testing.T) {
	defer setUILang("")
	a := settingsApp(t, `{"lang":"en","modeThemes":{"fanqie":"light"}}`)
	a.settingsModeLookOpen = true
	a.openSettings(settingsLook)
	tt := newTesterSized(a, 1280, 820)
	tt.Frame()
	tt.Frame()
	for _, want := range []string{"Theme by app", "1 set apart", "Follow Global"} {
		if !tt.HasText(want) {
			t.Errorf("no %q in %q", want, tt.Texts())
		}
	}
	shotTo(t, tt, "2011-settings-english")
}
