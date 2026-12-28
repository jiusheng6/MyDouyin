package app

import (
	"testing"

	livepkg "douyin/internal/live"
)

func TestPlatformVolumeMemory1670(t *testing.T) {
	a := &app{mode: modeDouyin, volume: 1, platformVolumeMemory: true}
	a.setVolumeManually(0.32, false)
	if got := a.platformVolumes["douyin"]; got != 0.32 {
		t.Fatalf("Douyin memory = %v, want 0.32", got)
	}
	a.setVolume(0.8, true)
	if got := a.platformVolumes["douyin"]; got != 0.32 {
		t.Fatalf("temporary mute overwrote Douyin memory with %v", got)
	}
	a.mode = modeTikTok
	a.setVolumeManually(0.67, false)
	a.mode = modeDouyin
	a.restorePlatformVolume(modeDouyin)
	if got := a.volume; got != 0.32 {
		t.Fatalf("restored Douyin volume = %v, want 0.32", got)
	}
	a.mode = modeTikTok
	a.restorePlatformVolume(modeTikTok)
	if got := a.volume; got != 0.67 {
		t.Fatalf("restored TikTok volume = %v, want 0.67", got)
	}
}

func TestPlatformVolumeMemory1670StartupPriorityAndLivePlatforms(t *testing.T) {
	a := &app{
		mode:                 modeDouyin,
		volume:               1,
		startupVolPct:        50,
		platformVolumeMemory: true,
		platformVolumes:      map[string]float64{"douyin": 0.2, string(livepkg.PlatformHuya): 0.73},
		liveVolumes:          map[int]float64{0: 0.91},
	}
	if got := a.initialPlatformVolume(modeDouyin, 1); got != 0.5 {
		t.Fatalf("fixed startup volume = %v, want 0.5", got)
	}
	if got := a.liveInitialVolumeForPlatform(0, livepkg.PlatformHuya); got != 0.5 {
		t.Fatalf("fixed live startup volume = %v, want 0.5", got)
	}
	a.startupVolPct = 0
	if got := a.liveInitialVolumeForPlatform(0, livepkg.PlatformHuya); got != 0.73 {
		t.Fatalf("Huya platform volume = %v, want 0.73", got)
	}
	cell := newLiveCell(0)
	cell.platform = livepkg.PlatformHuya
	a.ml = newLiveApp(true)
	a.liveSetVolumeForCell(cell, 0)
	if got := a.platformVolumes[string(livepkg.PlatformHuya)]; got != 0 {
		t.Fatalf("zero live volume memory = %v, want 0", got)
	}
}
