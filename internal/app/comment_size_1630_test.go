package app

import (
	"math"
	"testing"
	"time"

	"douyin/internal/dy"
	"github.com/egoist/mygo/ui"
)

// inkWidth is how wide the text drawn at the left of r is, in a window
// SetSize made 1280 wide.
func inkWidth(tt *ui.Tester, r ui.Rect) float64 {
	img := tt.Image()
	k := float32(img.Bounds().Dx()) / 1280
	x0, x1 := int(r.X*k), int((r.X+r.W)*k)-2
	first, last := x1, x0
	for y := int(r.Y * k); y < int((r.Y+r.H)*k); y++ {
		bare := img.RGBAAt(x1, y)
		for x := x0; x < x1; x++ {
			if math.Abs(float64(img.RGBAAt(x, y).G)-float64(bare.G)) > 60 {
				first, last = min(first, x), max(last, x)
			}
		}
	}
	return float64(float32(last-first) / k)
}

// #1630: a comment and a reply read at the size of the video's caption: as
// many characters, the outer ones the same, are as wide.
func TestCommentsReadAtCaptionSize1630(t *testing.T) {
	t.Parallel()
	const caption, comment, reply = "国视频文案文字国", "国一级评论文字国", "国二级回复文字国"
	a, tt := commentedVideo(t)
	s := a.shownVideo()
	s.v.Desc = caption
	s.comments = &sheet{v: s.v, done: true, total: 1,
		items:   []dy.Comment{{ID: "c1", Author: "甲", Text: comment, Replies: 1}},
		threads: map[string]*thread{"c1": {open: true, done: true, limit: 1, items: []dy.Comment{{ID: "r1", Author: "乙", Text: reply}}}},
	}
	a.comments(s)
	for range 4 { // the panel slides in
		tt.Frame()
		tt.Advance(300 * time.Millisecond)
	}
	tt.Frame()
	shot(t, tt, "1630.png")
	width := map[string]float64{}
	for _, text := range []string{caption, comment, reply} {
		r, ok := tt.Find(text)
		if !ok {
			t.Fatalf("no %s: %q", text, tt.Texts())
		}
		width[text] = inkWidth(tt, r)
	}
	if want := width[caption]; want < 80 || math.Abs(width[comment]-want) > 2 || math.Abs(width[reply]-want) > 2 {
		t.Fatalf("widths %v, want all as the caption's", width)
	}
}
