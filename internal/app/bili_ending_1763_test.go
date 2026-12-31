package app

import (
	"testing"
	"time"
)

// The end of BV1yFUzzxEmU, 9.195 s long: the last 300 ms were cut off while
// the picture still moved (#1763). A decoder that stands still there and never
// reports its end finishes the video after hgEndStallTimeout, and the time it
// stood paused does not count.
func TestBiliPlaysToTheVeryEnd1763(t *testing.T) {
	t.Parallel()
	const dur = 9195 * time.Millisecond
	vp := &fakeHGVideoPlayer{playing: true, dur: dur}
	bp := &biliPlayer{pl: players{vp: vp}}
	now := time.Now()
	ended := func(at time.Duration) bool {
		vp.setPos(at)
		return bp.endedAt(at, dur, now)
	}
	at := 8600 * time.Millisecond
	for ; at < dur; at += 40 * time.Millisecond {
		if ended(at) {
			t.Fatalf("over at %v of %v, still playing", at, dur)
		}
		now = now.Add(40 * time.Millisecond)
	}
	if !ended(dur) {
		t.Fatal("not over at its end")
	}

	at = dur - 100*time.Millisecond
	if ended(at) {
		t.Fatal("over as soon as the picture stands")
	}
	now = now.Add(time.Minute)
	bp.playMedia(1, false) // after a pause
	if ended(at) {
		t.Fatal("the pause counted as a stall")
	}
	now = now.Add(hgEndStallTimeout)
	if !ended(at) {
		t.Fatal("a picture standing at the end never finishes the video")
	}
}
