package app

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"douyin/internal/dy"
	"github.com/egoist/mygo/ui"
)

// Keep the complete badge label for accessibility. Compact the on-screen
// version so that badges don't push the author onto a separate line.
func liveBadgeSpan(b dy.LiveBadge) ui.Span {
	s := ui.Span{Text: b.Label, Size: 11, Weight: 700, Color: ui.Hex("#ffffff"),
		Background: ui.Hex("#535b70"), Radius: 4, PaddingX: 4, PaddingY: 1}
	if b.Kind != 1 && b.Kind != 7 {
		switch b.Label {
		case "房管", "管理员":
			s.Background = ui.Hex("#007569")
		case "主播":
			s.Background = ui.Hex("#bf2555")
		}
		return s
	}
	i := strings.LastIndexByte(b.Label, ' ')
	if i < 1 {
		return s
	}
	name, number := b.Label[:i], b.Label[i+1:]
	level, err := strconv.Atoi(number)
	if err != nil || level < 1 || level > 999 {
		return s
	}
	if b.Kind == 7 {
		s.Text = "♥" + number
		if name != "粉丝团" {
			s.Text += " " + name
		}
		if name != "粉丝团" || level >= 5 {
			s.Background, s.Color = ui.Hex("#ffda83"), ui.Hex("#622f10")
		}
		return s
	}
	s.Text = "◆" + number
	switch {
	case level <= 15:
		s.Background = ui.Hex("#2466b1")
	case level <= 20:
		s.Background, s.Color = ui.Hex("#304bbc"), ui.Hex("#b7f5ff")
	case level < 30:
		s.Background = ui.Hex("#7739b7")
	case level < 40:
		s.Background, s.Color = ui.Hex("#602493"), ui.Hex("#ffe591")
	default:
		s.Background, s.Color = ui.Hex("#9f2350"), ui.Hex("#fff0b6")
	}
	return s
}

func liveMessageColors(dark bool) (author, gift ui.Color) {
	if dark {
		return ui.Hex("#86d6fa"), ui.Hex("#ffda79")
	}
	return ui.Hex("#16618e"), ui.Hex("#8e5107")
}

// Only visible rows ask for images. Use the bounded background lane so a
// burst of new senders can't monopolize cover/emoji fetch slots.
func chatBitmap(im *images, raw string) *ui.Bitmap {
	if im == nil || raw == "" {
		return nil
	}
	return im.show(im.picture("@live-chat:"+raw, raw, 96, false, false, imageLaneSoft))
}

func liveChatPortrait(c *ui.Context, im *images, avatar, name string, ink ui.Color) {
	if bmp := chatBitmap(im, avatar); bmp != nil {
		ui.Box(c).Size(21, 21).Shrink(0).Radius(10.5).Clip().Children(func() {
			ui.Image(c, bmp).Size(21, 21).Fit(ui.Cover)
		})
		return
	}
	liveChatInitial(c, name, ink)
}

type chatIcon struct {
	at  int
	bmp *ui.Bitmap
}

// Inline object offsets are rune indices, shared with the message's emoji.
func chatBadgePrefix(im *images, badges []dy.LiveBadge, label *strings.Builder) (spans []ui.Span, icons []chatIcon, offset int) {
	for _, b := range badges {
		span := liveBadgeSpan(b)
		if bmp := chatBitmap(im, b.Icon); bmp != nil {
			w, h := bmp.Size()
			width := min(float32(54), max(float32(15), 15*float32(w)/float32(max(h, 1))))
			icons = append(icons, chatIcon{offset, bmp})
			span = ui.Span{Text: "\uFFFC", ObjectWidth: width, ObjectHeight: 15, ObjectDescent: 3}
			// A wide medal normally includes its level. Square icons need a caption.
			if b.Label != "" && (width < 24 || b.Kind == 7 && !strings.HasPrefix(b.Label, "粉丝团 ")) {
				spans = append(spans, span)
				offset++
				span = ui.Span{Text: strings.TrimPrefix(strings.TrimPrefix(b.Label, "荣誉 "), "粉丝团 "), Size: 11, Weight: 600, Color: pal.muted}
			}
		}
		if span.Text == "" {
			continue
		}
		spans = append(spans, span, ui.Span{Text: " "})
		if b.Label != "" {
			label.WriteString(b.Label)
			label.WriteByte(' ')
		}
		offset += utf8.RuneCountInString(span.Text) + 1
	}
	return
}

func drawChatIcon(p *ui.Painter, icons []chatIcon, at int, r ui.Rect) bool {
	for _, ic := range icons {
		if ic.at == at {
			p.Image(ic.bmp, r, ui.Contain)
			return true
		}
	}
	return false
}
