package media

import (
	"math"
	"strings"
	"testing"
)

func TestMPVBoostVolumeAndLeveler(t *testing.T) {
	vp := pausedMusicPlayer()
	m := newMPVMusic(vp, StreamOptions{Loudness: NewLoudnessMeta(-8, 0)}, true, false, 0, 0)
	defer m.Close()
	m.SetVolume(8)
	if vp.want.volume != MaxVolumeBoost {
		t.Fatalf("gain = %v, want %v", vp.want.volume, MaxVolumeBoost)
	}
	m.SetLoudnessNorm(true)
	if want := MaxVolumeBoost * m.leveler.Gain(); math.Abs(vp.want.volume-want) > 1e-6 || want <= 1 {
		t.Fatalf("levelled gain = %v, want %v", vp.want.volume, want)
	}
	m.SetVolume(1)
	if vp.want.volume != m.leveler.Gain() {
		t.Fatalf("boost survived reset: %v", vp.want.volume)
	}
}

func TestMPVLimiterLifetime(t *testing.T) {
	var installed, cleared, updates int
	var reject bool
	session := mpvSession{mpvAPI: &mpvAPI{
		set: func(_ uintptr, key, value string) int32 {
			switch key {
			case "af":
				if value == "" {
					cleared++
				} else if reject {
					return -1
				} else if strings.Contains(value, "alimiter=") {
					installed++
				} else {
					t.Fatalf("missing limiter: %s", value)
				}
			case "volume":
				if value != "100" && value != "50" {
					t.Fatalf("unlimited volume %s", value)
				}
			}
			return 0
		},
		command: func(_ uintptr, tag uint64, _ **byte) int32 {
			if tag != mpvBoostCommand {
				t.Fatalf("command tag %d", tag)
			}
			updates++
			return 0
		},
	}}
	set := func(v float64) { session.apply(mpvControls{volume: v}) }
	set(0.5)
	set(5)
	set(2)
	if err := session.handle(&mpvEvent{id: 18}); err != nil {
		t.Fatal(err)
	}
	if installed != 1 || cleared != 0 || updates != 2 || session.boostBase != 5 {
		t.Fatalf("filter rebuilt or lost gain: installed=%d cleared=%d updates=%d", installed, cleared, updates)
	}
	set(1)
	if cleared != 1 || session.boostBase != 0 {
		t.Fatal("limiter not removed at 100%")
	}
	set(3)
	set(4)
	failed := &mpvEvent{id: 5, tag: mpvBoostCommand, code: -12}
	if err := session.handle(failed); err != nil || session.boostBase != 4 || installed != 3 {
		t.Fatal("failed filter command should seed the new track with the latest gain")
	}
	// Delayed replies and audio reconfigurations must not trigger a loop.
	_ = session.handle(failed)
	_ = session.handle(&mpvEvent{id: 18})
	if installed != 3 || updates != 3 {
		t.Fatal("repeatedly configured the replacement filter")
	}
	reject = true
	set(2)
	_ = session.handle(failed)
	if session.boostBase != 0 || cleared != 2 {
		t.Fatal("unsupported filter should fall back to unity")
	}
}
