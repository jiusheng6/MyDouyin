package app

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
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
	spans, icons, offset := chatBadgePrefix(nil, nil, badges, &label)
	if len(icons) != 0 || spans[0].Text != "◆22" || spans[2].Text != "♥9" || offset != 7 {
		t.Fatalf("fallback spans=%+v offset=%d", spans, offset)
	}
	im := &images{m: map[string]*picture{}}
	defer im.clear()
	for i, b := range badges {
		im.m["@live-chat:"+b.Icon] = &picture{bmp: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 48-32*i, 16)))}
	}
	label.Reset()
	spans, icons, offset = chatBadgePrefix(nil, im, badges, &label)
	if len(icons) != 2 || icons[0].at != 0 || icons[1].at != 2 || spans[0].ObjectWidth != 48 || spans[2].ObjectWidth != 16 || spans[3].ObjectWidth != 4 || icons[1].caption.Text != "" || offset != 4 || label.String() != "荣誉 22 粉丝团 9 " {
		t.Fatalf("badges disrupted inline object offsets or accessibility: %+v %+v %d %q", spans, icons, offset, label.String())
	}
}

func TestChatBadgeNamesAndAspect(t *testing.T) {
	for _, tc := range []struct{ label, want string }{
		{"勋章", ""}, {"粉丝团", ""}, {"粉丝团 9", ""}, {"等级 8", ""}, {"Lv.28", ""}, {"11", ""}, {"Des 8", "Des"}, {"7号 11", "7号"}, {"主播", "主播"},
		{"520 8", "520"}, {"粉丝团 8", ""}, {"8", ""},
	} {
		if got := chatBadgeName(dy.LiveBadge{Label: tc.label}); got != tc.want {
			t.Errorf("%q: got %q, want %q", tc.label, got, tc.want)
		}
	}
	im := &images{m: map[string]*picture{}}
	defer im.clear()
	badges := []dy.LiveBadge{{Kind: 1, Label: "荣誉 14", Icon: "rank"}, {Kind: 7, Label: "Des 8", Icon: "club"}, {Label: "勋章", Icon: "v"}, {Kind: 7, Label: "粉丝团 11", Icon: "heart"}}
	for i, w := range []int{71, 65, 32, 31} {
		im.m["@live-chat:"+badges[i].Icon] = &picture{bmp: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, w, 30)))}
	}
	tt := ui.NewTester(func(c *ui.Context) {
		var label strings.Builder
		spans, icons, offset := chatBadgePrefix(c, im, badges, &label)
		if len(icons) != 4 || len(spans) != 8 || offset != 8 || label.String() != "荣誉 14 Des 8 勋章 粉丝团 11 " {
			t.Fatalf("mixed badges: %+v, %q", spans, label.String())
		}
		for i, w := range []float32{38, 35, 17, 17} {
			ic := icons[i]
			if ic.width != w || ic.at != i*2 || spans[2*i].ObjectHeight+spans[2*i].ObjectDescent != 16 || spans[2*i+1].ObjectWidth != 4 {
				t.Errorf("bad medal geometry at %d: %+v", i, ic)
			}
			if i == 1 {
				if ic.caption.Text != "Des" || ic.visible >= w || spans[2*i].ObjectWidth != ic.visible+ic.textW+8 {
					t.Errorf("club slot: %+v", ic)
				}
			} else if ic.caption.Text != "" || spans[2*i].ObjectWidth != w {
				t.Errorf("extra caption or distorted bitmap: %+v", ic)
			}
		}
		ui.RichText(c, spans...).DrawObjects(func(p *ui.Painter, at int, r ui.Rect) { drawChatIcon(p, icons, at, r) })
	}, 300, 60)
	tt.Frame()
}

func TestLiveChatAvatarFallback(t *testing.T) {
	for _, tc := range []struct {
		name    string
		fill    color.RGBA
		visible bool
	}{
		{"black", color.RGBA{A: 255}, false}, {"empty", color.RGBA{}, false}, {"broken", color.RGBA{}, false}, {"dark photo", color.RGBA{R: 22, G: 19, B: 25, A: 255}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			img := image.NewRGBA(image.Rect(0, 0, 40, 40))
			draw.Draw(img, img.Bounds(), image.NewUniform(tc.fill), image.Point{}, draw.Src)
			if tc.name == "black" {
				draw.Draw(img, image.Rect(0, 0, 5, 5), image.White, image.Point{}, draw.Src)
			}
			var data bytes.Buffer
			if tc.name != "broken" {
				if err := png.Encode(&data, img); err != nil {
					t.Fatal(err)
				}
			}
			im := newImages(func(string) ([]byte, error) { return data.Bytes(), nil }, func(fn func()) { fn() })
			defer im.clear()
			key := chatAvatarKey + tc.name
			pic := &picture{loading: true}
			im.m[key] = pic
			im.soft <- struct{}{}
			im.load(key, tc.name, pic, 96, false, false, imageLaneSoft)
			if (pic.bmp != nil) != tc.visible || pic.failed == tc.visible {
				t.Fatalf("unexpected image state %+v", pic)
			}
			tt := ui.NewTester(func(c *ui.Context) { liveChatPortrait(c, im, tc.name, "小熊软糖", liveChatNameInk("小熊软糖")) }, 60, 60)
			tt.Frame()
			if tt.HasText("小") == tc.visible || pic.loading {
				t.Fatalf("initial or retry state: %v", tt.Texts())
			}
		})
	}
}
