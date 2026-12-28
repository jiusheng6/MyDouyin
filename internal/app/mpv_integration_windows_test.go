//go:build windows

package app

import (
	"hash/crc32"
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"

	"douyin/internal/media"
	"github.com/egoist/mygo/ui"
)

// Run with libmpv/libmpv-2.dll beside the test executable and the local
// 720p test.mp4 (eight colour bars above a moving counter) in the fixture dir.
func TestMPVIntegrationWindows(t *testing.T) {
	dir := os.Getenv("MYDOUYIN_MPV_FIXTURES")
	if dir == "" {
		t.Skip("set MYDOUYIN_MPV_FIXTURES to run the local libmpv UI test")
	}
	path, err := filepath.Abs(filepath.Join(dir, "test.mp4"))
	if err != nil || len(filepath.VolumeName(path)) != 2 {
		t.Fatalf("expected a local fixture path, got %q (%v)", path, err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	if !media.MPVEnabled() {
		t.Fatal("libmpv unavailable or disabled for this test executable")
	}

	open := func() (*streamPlayer, *media.MPVPlayer) {
		t.Helper()
		live, err := media.OpenVideoWithOptions(t.Context(), path, media.StreamOptions{})
		if err != nil {
			t.Fatal(err)
		}
		live.SetMuted(true)
		mpv := live.MPVPlayer()
		if mpv == nil {
			live.Close()
			t.Fatal("local video fell back to the system player")
		}
		sp, err := newStreamPlayer(live, true)
		if err != nil {
			live.Close()
			t.Fatal(err)
		}
		t.Cleanup(sp.Close)
		if sp.engine != mpv {
			t.Fatalf("stream player selected %T instead of libmpv", sp.engine)
		}
		return sp, mpv
	}
	left, a := open()
	right, b := open()
	if a == b {
		t.Fatal("separate streams share a libmpv player")
	}
	controls := players{vp: left, live: left.live}
	controls.play(1, false)
	players{vp: right, live: right.live}.play(1, false)
	const w, h = 320, 180
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Row(c).Fill().Children(func() {
			video(c.Key("left"), left).Size(w, h)
			video(c.Key("right"), right).Size(w, h)
		})
	}, 2*w, h)
	tt.Frame()
	wait := func(phase string, ready func() bool) {
		t.Helper()
		for until := time.Now().Add(6 * time.Second); time.Now().Before(until); {
			time.Sleep(16 * time.Millisecond)
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
			if left.Err() != nil || right.Err() != nil {
				t.Fatalf("%s: left=%v right=%v", phase, left.Err(), right.Err())
			}
			if !a.Muted() || !b.Muted() {
				t.Fatalf("%s: a test stream was unmuted", phase)
			}
			if ready() {
				return
			}
		}
		t.Fatalf("%s timed out: left=%v/%d frames, right=%v/%d frames", phase,
			a.Position(), a.PictureCount(), b.Position(), b.PictureCount())
	}
	wait("first pictures", func() bool {
		return a.CurrentImage() != nil && b.CurrentImage() != nil && a.PictureCount() >= 3 && b.PictureCount() >= 3
	})
	// Verify the decoded pixels and both UI panes, catching an empty drawing
	// surface or a swapped red/blue channel even when the clock advances.
	checkBars := func(img *image.RGBA, r image.Rectangle) {
		t.Helper()
		y := r.Min.Y + r.Dy()/4
		red := img.RGBAAt(r.Min.X+11*r.Dx()/16, y)
		blue := img.RGBAAt(r.Min.X+13*r.Dx()/16, y)
		if red.R < 140 || red.B > 90 || blue.B < 140 || blue.R > 90 {
			t.Fatalf("missing colour bars in %v: red=%v blue=%v", r, red, blue)
		}
	}
	for i, p := range []*media.MPVPlayer{a, b} {
		if width, height := p.Size(); width != 1280 || height != 720 {
			t.Fatalf("stream %d: unexpected video size %dx%d", i, width, height)
		}
		frame := p.CurrentImage()
		checkBars(frame, frame.Bounds())
		checkBars(tt.Image(), image.Rect(i*w, 0, (i+1)*w, h))
	}

	// Fingerprint the counter in the rendered pane, not a borrowed frame
	// buffer that the decoder may subsequently reuse.
	counter := func(x int) uint32 {
		img := tt.Image()
		sum := crc32.NewIEEE()
		for y := h / 2; y < h; y++ {
			start := img.PixOffset(x, y)
			sum.Write(img.Pix[start : start+4*w])
		}
		return sum.Sum32()
	}
	controls.pause()
	// Let a final in-flight frame settle before measuring the paused pane.
	frozen, stable := counter(0), time.Now()
	wait("pause left", func() bool {
		if v := counter(0); v != frozen {
			frozen, stable = v, time.Now()
		}
		return !a.Playing() && time.Since(stable) >= 150*time.Millisecond
	})
	before, rightFrames := counter(w), b.PictureCount()
	wait("right moves independently", func() bool {
		if counter(0) != frozen || a.Playing() || !b.Playing() {
			t.Fatal("pausing the left stream did not isolate its playback")
		}
		return b.PictureCount() >= rightFrames+6 && counter(w) != before
	})
	shot(t, tt, "mpv-split-paused.png")
	leftFrames := a.PictureCount()
	controls.play(1, false)
	wait("resume left", func() bool {
		return a.Playing() && b.Playing() && a.PictureCount() > leftFrames && counter(0) != frozen
	})
}
