package app

import (
	"image"
	"strings"
	"testing"

	"douyin/internal/dy"
	"github.com/egoist/mygo/ui"
)

func TestLiveBadgeTiersAndCaptions(t *testing.T) {
	var previous ui.Color
	for _, level := range []string{"15", "16", "21", "30", "40"} {
		s := liveBadgeSpan(dy.LiveBadge{Kind: 1, Label: "荣誉 " + level})
		if s.Text != "◆"+level || s.Background == previous || s.Color == s.Background {
			t.Errorf("honor %s → %+v", level, s)
		}
		previous = s.Background
	}
	fan := liveBadgeSpan(dy.LiveBadge{Kind: 7, Label: "Des 8"})
	compact := liveBadgeSpan(dy.LiveBadge{Kind: 7, Label: "粉丝团 1"})
	admin := liveBadgeSpan(dy.LiveBadge{Kind: 27, Label: "房管"})
	if fan.Text != "♥8 Des" || compact.Text != "♥1" || admin.Text != "房管" || fan.Background == compact.Background || fan.Background == admin.Background {
		t.Fatalf("badges = %+v, %+v, %+v", fan, compact, admin)
	}
	for _, dark := range []bool{false, true} {
		author, gift := liveMessageColors(dark)
		if author == gift {
			t.Errorf("dark=%v, same color for author and gift", dark)
		}
	}
}

func TestLiveBadgeNativeImagesAndFallback(t *testing.T) {
	badges := []dy.LiveBadge{{Kind: 1, Label: "荣誉 22", Icon: "https://p.douyinpic.com/level"}, {Kind: 7, Label: "粉丝团 9", Icon: "https://p.douyinpic.com/fan"}}
	var label strings.Builder
	spans, icons, offset := chatBadgePrefix(nil, badges, &label)
	if len(icons) != 0 || spans[0].Text != "◆22" || spans[2].Text != "♥9" || offset != 7 {
		t.Fatalf("fallback spans=%+v offset=%d", spans, offset)
	}
	im := &images{m: map[string]*picture{}}
	for i, b := range badges {
		im.m["@live-chat:"+b.Icon] = &picture{bmp: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 48-32*i, 16)))}
	}
	label.Reset()
	spans, icons, offset = chatBadgePrefix(im, badges, &label)
	if len(icons) != 2 || icons[0].at != 0 || icons[1].at != 2 || spans[0].ObjectWidth != 45 || spans[2].ObjectWidth != 15 || spans[3].Text != "9" || offset != 5 || label.String() != "荣誉 22 粉丝团 9 " {
		t.Fatalf("badges disrupted inline object offsets or accessibility: %+v %+v %d %q", spans, icons, offset, label.String())
	}
}
