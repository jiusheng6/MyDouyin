package app

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"douyin/internal/dy"
	"douyin/internal/media"
)

func TestPlaybackRecoveryGuard(t *testing.T) {
	defer media.SetMPVEnabled(true)
	defer media.SetMPVSoftwareOnly(media.MPVSoftwareOnly())
	dir := t.TempDir()
	confirm := func() bool { t.Fatal("unexpected recovery dialog"); return false }
	marker := filepath.Join(dir, "player-running")
	a := &app{mpvLogOff: true}
	a.beginPlaybackGuard(dir, confirm)
	a.finishPlaybackGuard(false)
	if _, err := os.Stat(marker); err != nil {
		t.Fatal(err)
	}
	next := &app{mpvLogOff: true}
	next.beginPlaybackGuard(dir, func() bool { return true })
	if !next.mpvSafeOnce || !media.MPVSoftwareOnly() || next.current().MPVSoftware {
		t.Fatal("recovery override must be active only for this process")
	}
	next.finishPlaybackGuard(true) // did not drain
	if _, err := os.Stat(marker); err != nil {
		t.Fatal("failed drain lost marker")
	}
	restart := &app{mpvLogOff: true}
	restart.setMPVDisabled(false)
	prompted := false
	restart.beginPlaybackGuard(dir, func() bool { prompted = true; return false })
	if !prompted || restart.mpvSafeOnce || media.MPVSoftwareOnly() {
		t.Fatal("declining recovery should preserve Auto")
	}
	restart.playbackGuard.drained = true
	restart.finishPlaybackGuard(true)
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("marker survived normal exit: %v", err)
	}
	last := &app{mpvLogOff: true}
	last.beginPlaybackGuard(dir, confirm)
	last.finishPlaybackGuard(false)
	for _, mode := range []*app{{mpvDisabled: true, mpvLogOff: true}, {mpvSoftware: true, mpvLogOff: true}} {
		mode.beginPlaybackGuard(dir, confirm)
		mode.finishPlaybackGuard(false)
	}
}

func TestPlaybackDiagnosticsLog(t *testing.T) {
	dir := t.TempDir()
	a := &app{mpvLogOff: true}
	a.beginPlaybackGuard(dir, func() bool { return false })
	defer a.finishPlaybackGuard(false)
	file := filepath.Join(dir, "playback.log")
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("diagnostics written while off")
	}
	a.setPlaybackLog(true)
	w := a.playbackGuard.writer
	if w == nil {
		t.Fatal("missing writer")
	}
	w.record("session=42 hwdec=no drops=3")
	a.setPlaybackLog(false)
	w.record("late write")
	a.setPlaybackLog(true)
	a.playbackGuard.drained = true
	a.finishPlaybackGuard(true)
	b, err := os.ReadFile(file)
	if err != nil || !strings.Contains(string(b), "session=42 hwdec=no drops=3") || strings.Contains(string(b), "late write") || !strings.Contains(string(b), "shutdown clean=true drained=true active=0 closing=0") {
		t.Fatalf("log %q err %v", b, err)
	}
}

func TestSettingsMPVSoftwareMode(t *testing.T) {
	if runtime.GOOS != "windows" || runtime.GOARCH != "amd64" {
		t.Skip("Windows player preference")
	}
	defer media.SetMPVEnabled(true)
	defer media.SetMPVSoftwareOnly(media.MPVSoftwareOnly())
	defer setUILang(langChinese)
	file := filepath.Join(t.TempDir(), "settings.json")
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, c: &dy.Client{}})
	a.loadSettings(file)
	a.ext.scanned = true
	a.openSettings(settingsWatch)
	tt := newTesterSized(a, minWinW, minWinH)
	tt.Frame()
	before := a.current()
	if err := tt.Click(tl("强制软解")); err != nil || !media.MPVSoftwareOnly() || !a.current().MPVSoftware || a.current().equal(before) {
		t.Fatalf("select software: %v policy=%t saved=%t", err, media.MPVSoftwareOnly(), a.current().MPVSoftware)
	}
	a.setPlaybackLog(false)
	flushTestSettings(t, a)
	b := &app{}
	b.loadSettings(file)
	if !b.mpvSoftware || !b.mpvLogOff || !media.MPVSoftwareOnly() {
		t.Fatal("preferences lost")
	}
	b.setMPVDisabled(true)
	if media.MPVSoftwareOnly() {
		t.Fatal("system engine should not claim CPU decoding")
	}
	b.setMPVDisabled(false)
	if !media.MPVSoftwareOnly() {
		t.Fatal("saved engine preference lost")
	}
	tt.Frame()
	if err := tt.Click(tl("自动硬解")); err != nil || media.MPVSoftwareOnly() || a.current().MPVSoftware {
		t.Fatalf("select auto: %v", err)
	}
}
