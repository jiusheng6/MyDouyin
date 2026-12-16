package app

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"douyin/internal/dy"
	"douyin/internal/media"
)

func TestSettingsMPVPreference(t *testing.T) {
	defer media.SetMPVEnabled(true)
	file := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(file, []byte(`{"extPlayer":"mpv"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	a := &app{}
	media.SetMPVEnabled(false)
	a.loadSettings(file)
	if a.mpvDisabled || a.current().MPVDisabled || media.MPVEnabled() != media.MPVAvailable() {
		t.Fatal("an older settings file should prefer built-in libmpv")
	}
	a.setMPVDisabled(true)
	if a.current().equal(a.saved) {
		t.Fatal("a change to the playback engine alone must be saved")
	}
	flushTestSettings(t, a)

	next := &app{}
	media.SetMPVEnabled(true)
	next.loadSettings(file)
	if !next.mpvDisabled || !next.current().MPVDisabled || media.MPVEnabled() || next.ext.id != "mpv" {
		t.Fatal("the system engine preference must load independently of the external player")
	}
	next.setMPVDisabled(false)
	flushTestSettings(t, next)
	raw, err := os.ReadFile(file)
	if err != nil || bytes.Contains(raw, []byte(`"mpvDisabled"`)) {
		t.Fatalf("returning to the default should remove the override: %v", err)
	}
}

func TestSettingsMPVControls(t *testing.T) {
	defer media.SetMPVEnabled(true)
	defer setUILang(langChinese)
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, c: &dy.Client{}})
	a.ext.scanned = true
	a.openSettings(settingsWatch)
	tt := newTesterSized(a, minWinW, minWinH)
	if runtime.GOOS != "windows" || runtime.GOARCH != "amd64" {
		if tt.HasText("视频播放内核") {
			t.Fatal("the libmpv choice should only appear on Windows amd64")
		}
		return
	}
	for _, lang := range []string{langChinese, langEnglish} {
		setUILang(lang)
		tt.Frame()
		shot(t, tt, "settings-mpv-"+lang+".png")
		mpv, ok := tt.Access(tl("内置 libmpv"))
		system, found := tt.Access(tl("系统默认"))
		if !ok || !found || !mpv.Checked || system.Checked || mpv.Bounds.W == 0 || system.Bounds.W == 0 {
			t.Fatalf("%s playback engine controls missing or clipped: %v %v", lang, mpv.Bounds, system.Bounds)
		}
		if !media.MPVAvailable() && !tt.HasText(tl("libmpv 运行库不可用，新打开的音视频将自动使用系统默认内核")) {
			t.Fatal("the system fallback should be visible without changing the saved preference")
		}
		if err := tt.Click(tl("系统默认")); err != nil || !a.mpvDisabled || media.MPVEnabled() {
			t.Fatalf("choose system default: %v", err)
		}
		tt.Frame()
		if err := tt.Click(tl("内置 libmpv")); err != nil || a.mpvDisabled || media.MPVEnabled() != media.MPVAvailable() {
			t.Fatalf("choose built-in libmpv: %v", err)
		}
	}
	a.settingsQuery = "libmpv"
	tt.Frame()
	if !tt.HasText(tl("视频播放内核")) {
		t.Fatal("searching for libmpv did not find the playback engine")
	}
}
