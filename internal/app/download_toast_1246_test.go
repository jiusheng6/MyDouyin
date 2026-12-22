package app

import (
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func countToastPixels(img *image.RGBA, r ui.Rect) (darkPill, brightText int) {
	b := img.Bounds()
	minX := max(b.Min.X, int(r.X)-8)
	maxX := min(b.Max.X, int(r.X+r.W)+8)
	minY := max(b.Min.Y, int(r.Y)-6)
	maxY := min(b.Max.Y, int(r.Y+r.H)+6)
	for y := minY; y < maxY; y++ {
		for x := minX; x < maxX; x++ {
			p := img.RGBAAt(x, y)
			switch {
			case int(p.R)+int(p.G)+int(p.B) < 120:
				darkPill++
			case p.R > 200 && p.G > 200 && p.B > 200:
				brightText++
			}
		}
	}
	return darkPill, brightText
}

// Rapid download progress updates must update the progress pill in place at
// full opacity instead of resetting mygo's toast fade-in animation to 0 on
// every tick (#1246).
func TestSaveProgressToastDoesNotFlickerOnUpdates1246(t *testing.T) {
	t.Parallel()
	a := withRoots(&app{pages: []*page{stub("推荐", 3)}})
	a.orbit.theme = "light" // light window background, dark inverse toast pill (#11141e) with white text
	tt := newTester(a)

	const id = "save:/tmp/demo.mp4"
	ticks := []string{
		"下载中…",
		"下载中 12%（共 4.0 MB）",
		"下载中 37%（共 4.0 MB）",
		"下载中 64%（共 4.0 MB）",
		"下载中 91%（共 4.0 MB）",
	}
	for _, title := range ticks {
		a.saveToasts = append(a.saveToasts, ui.Toast{ID: id, Title: title, Timeout: -1})
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
		r, ok := tt.Find(title)
		if !ok {
			t.Fatalf("missing progress text %q (texts: %q)", title, tt.Texts())
		}
		// Before #1246, c.AddToast reset toast age to 0 on every update, making
		// opacity=0 on the update frame (0 dark pill pixels against the light window).
		darkPill, brightText := countToastPixels(tt.Image(), r)
		if darkPill < 500 || brightText < 40 {
			t.Fatalf("progress toast %q faded/vanished on update frame: darkPill=%d brightText=%d rect=%+v", title, darkPill, brightText, r)
		}
	}

	const done = "已存到 下载/抖音-作者-9.mp4"
	a.saveToasts = append(a.saveToasts, ui.Toast{ID: id, Title: done})
	tt.Frame()
	if !tt.HasText(done) {
		t.Fatalf("missing completion toast %q (texts: %q)", done, tt.Texts())
	}
	if tt.HasText(ticks[len(ticks)-1]) {
		t.Fatalf("progress toast %q stayed beside completion toast", ticks[len(ticks)-1])
	}
	tt.Advance(5 * time.Second)
	tt.Frame()
	if tt.HasText(done) {
		t.Fatalf("completion toast %q did not auto-dismiss after timeout", done)
	}
}

// Active progress pills stack cleanly with timed toasts without overlapping,
// and retrying a failed download with the same toast ID dismisses its old
// error toast (#1246).
func TestSaveProgressCoexistsWithTimedToastsAndRetry1246(t *testing.T) {
	t.Parallel()
	a := withRoots(&app{pages: []*page{stub("推荐", 3)}})
	tt := newTester(a)

	const (
		idA = "save:/tmp/a.mp4"
		idB = "save:/tmp/b.mp4"
	)
	a.toast = "已点赞"
	a.saveToasts = append(a.saveToasts,
		ui.Toast{ID: idA, Title: "下载中 20%（共 4.0 MB）", Timeout: -1},
		ui.Toast{ID: idB, Title: "下载中 40%（共 8.0 MB）", Timeout: -1},
	)
	tt.Frame()

	rects := make([]ui.Rect, 0, 3)
	for _, label := range []string{"已点赞", "下载中 20%（共 4.0 MB）", "下载中 40%（共 8.0 MB）"} {
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %q (texts: %q)", label, tt.Texts())
		}
		rects = append(rects, r)
	}
	for i := 0; i < len(rects); i++ {
		for j := i + 1; j < len(rects); j++ {
			aR, bR := rects[i], rects[j]
			overlapY := aR.Y < bR.Y+bR.H && bR.Y < aR.Y+aR.H
			overlapX := aR.X < bR.X+bR.W && bR.X < aR.X+aR.W
			if overlapX && overlapY {
				t.Fatalf("toasts %d (%+v) and %d (%+v) overlap", i, aR, j, bR)
			}
		}
	}

	// Finish A with an error while B stays active.
	a.saveToasts = append(a.saveToasts, ui.Toast{ID: idA, Title: "下载失败：网络错误"})
	tt.Frame()
	if tt.HasText("下载中 20%（共 4.0 MB）") {
		t.Fatal("finished download A kept its progress pill")
	}
	if !tt.HasText("下载失败：网络错误") || !tt.HasText("下载中 40%（共 8.0 MB）") {
		t.Fatalf("expected error toast for A and progress for B; texts: %q", tt.Texts())
	}

	// Retry A immediately: old failure toast for idA must clear.
	a.saveToasts = append(a.saveToasts, ui.Toast{ID: idA, Title: "下载中…", Timeout: -1})
	tt.Frame()
	if tt.HasText("下载失败：网络错误") {
		t.Fatal("retrying download A left the stale error toast visible")
	}
	if !tt.HasText("下载中…") || !tt.HasText("下载中 40%（共 8.0 MB）") {
		t.Fatalf("expected retried A and active B progress; texts: %q", tt.Texts())
	}

	// Finish both and ensure they auto-dismiss.
	a.saveToasts = append(a.saveToasts,
		ui.Toast{ID: idA, Title: "已存到 下载/a.mp4"},
		ui.Toast{ID: idB, Title: "已存到 下载/b.mp4"},
	)
	tt.Frame()
	if !tt.HasText("已存到 下载/a.mp4") || !tt.HasText("已存到 下载/b.mp4") {
		t.Fatalf("expected completion toasts for A and B; texts: %q", tt.Texts())
	}
	if len(a.saveProgress) != 0 {
		t.Fatalf("saveProgress not empty after all downloads finished: %+v", a.saveProgress)
	}
	tt.Advance(5 * time.Second)
	tt.Frame()
	if tt.HasText("已存到 下载/a.mp4") || tt.HasText("已存到 下载/b.mp4") {
		t.Fatalf("completion toasts did not auto-dismiss; texts: %q", tt.Texts())
	}
}
