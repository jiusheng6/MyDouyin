package app

import (
	"image"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"douyin/internal/dy"
	livepkg "douyin/internal/live"
	"github.com/egoist/mygo/ui"
)

// liveBadgeSpan is a badge without a picture, or one still loading, in words.
func liveBadgeSpan(b dy.LiveBadge) ui.Span {
	s := ui.Span{Text: b.Label, Size: 11, Weight: boldWeight(700), Color: ui.Hex("#ffffff"),
		Background: ui.Hex("#535b70"), Radius: 4, PaddingX: 4, PaddingY: 1}
	switch {
	case b.Kind == 1: // Douyin's 荣誉 and 粉丝团, in upstream's colors
		s.Color, s.Background = ui.Hex("#bcd5ff"), ui.Hex("#293d60")
	case b.Kind == 7:
		s.Color, s.Background = ui.Hex("#ffcfdf"), ui.Hex("#582f47")
	case b.Label == "房管", b.Label == "管理员":
		s.Background = ui.Hex("#007569")
	case b.Label == "主播":
		s.Background = ui.Hex("#bf2555")
	}
	return s
}

func liveMessageColors(dark bool) (author, gift ui.Color) {
	if dark {
		return ui.Hex("#86d6fa"), ui.Hex("#ffda79")
	}
	return ui.Hex("#16618e"), ui.Hex("#8e5107")
}

const (
	chatAvatarKey   = "@live-avatar:" // drops black pictures
	chatPictureKey  = "@live-chat:"   // as the platform sent it
	chatAvatarSize  = 24
	chatBadgeHeight = 16
	chatBadgeGap    = 4
)

// Only visible rows ask for images. Keep avatars separate from badges so
// a dark placeholder cannot hide a legitimate monochrome icon.
func chatBitmap(im *images, prefix, raw string) *ui.Bitmap {
	if im == nil || raw == "" {
		return nil
	}
	return im.show(im.picture(prefix+raw, raw, 96, false, false, imageLaneSoft))
}

// Check the small, premultiplied avatar on the image worker, before caching.
// Ignore the outer edge (some black placeholders have a thin frame), but
// keep dark photos with visible details.
func chatAvatarVisible(img *image.RGBA) bool {
	r := img.Bounds()
	side := min(r.Dx(), r.Dy())
	if side < 2 {
		return false
	}
	x0, y0 := r.Min.X+(r.Dx()-side)/2, r.Min.Y+(r.Dy()-side)/2
	inset := side / 5
	for y := inset; y < side-inset; y++ {
		for x := inset; x < side-inset; x++ {
			px := img.RGBAAt(x0+x, y0+y)
			if px.A > 24 && max(px.R, px.G, px.B) > 12 {
				return true
			}
		}
	}
	return false
}

// liveChatPortrait is the author's picture. Douyin's is shown as sent, over a
// plain circle until it loads; elsewhere the name's first character stands in
// for a missing or black one.
func liveChatPortrait(c *ui.Context, im *images, platform livepkg.Platform, avatar, name string, ink ui.Color) {
	douyin := platform == livepkg.PlatformDouyin
	if bmp := chatBitmap(im, onOff(douyin, chatPictureKey, chatAvatarKey), avatar); bmp != nil {
		ui.Box(c).Size(chatAvatarSize, chatAvatarSize).Shrink(0).Radius(chatAvatarSize / 2).Clip().Children(func() {
			ui.Image(c, bmp).Fill().Fit(ui.Cover)
		})
		return
	}
	if douyin {
		ui.Box(c).Size(chatAvatarSize, chatAvatarSize).Shrink(0).Radius(chatAvatarSize / 2).Background(pal.press)
		return
	}
	liveChatInitial(c, name, ink)
}

// Native medals carry their own level. Preserve meaningful club and role
// names, leaving the complete platform label available to screen readers.
func chatBadgeName(b dy.LiveBadge) string {
	if b.Kind == 1 {
		return ""
	}
	name := strings.TrimSpace(b.Label)
	if i := strings.LastIndexByte(name, ' '); i >= 0 && chatLevel(name[i+1:]) {
		// Strip the level once. The club name itself can be numeric.
		name = strings.TrimSpace(name[:i])
	} else if chatLevel(name) {
		return ""
	}
	switch name {
	case "", "勋章", "粉丝团", "等级", "荣誉", "粉丝团等级", "徽章", "头衔", "Lv", "Lv.":
		return ""
	}
	return name
}

func chatLevel(text string) bool {
	s := strings.TrimSpace(strings.TrimPrefix(strings.ToLower(text), "lv"))
	s = strings.TrimSuffix(strings.TrimPrefix(s, "."), "级")
	_, err := strconv.ParseUint(s, 10, 16)
	return err == nil
}

type chatIcon struct {
	at             int
	bmp            *ui.Bitmap
	width, visible float32
	caption        ui.Span
	textW, textH   float32
}

// Inline object offsets are rune indices, shared with the message's emoji.
func chatBadgePrefix(c *ui.Context, im *images, badges []dy.LiveBadge, label *strings.Builder) (spans []ui.Span, icons []chatIcon, offset int) {
	for _, b := range badges {
		span := liveBadgeSpan(b)
		if bmp := chatBitmap(im, chatPictureKey, b.Icon); bmp != nil {
			w, h := bmp.Size()
			// An implausibly wide asset would push the author out of the panel.
			// Use its text fallback instead of distorting the bitmap.
			if w > 0 && h > 0 && w <= 6*h {
				width := float32(math.Round(chatBadgeHeight * float64(w) / float64(h)))
				ic := chatIcon{at: offset, bmp: bmp, width: width, visible: width}
				if b.Kind == 7 && width >= 2*chatBadgeHeight {
					// Douyin reserves the right side of this template for the club
					// name. Clip only that slot, keeping the numbered heart at 1:1 scale.
					ic.visible = 22
				}
				total := ic.visible
				if name := chatBadgeName(b); name != "" {
					ic.caption = ui.Span{Text: name, Size: 10.5, Weight: boldWeight(600), Color: white}
					ic.textW, ic.textH = c.MeasureText(0, ic.caption)
					total += ic.textW + 8
				}
				icons = append(icons, ic)
				// MyGo adds the descent to the ascent for the painted object.
				span = ui.Span{Text: "\uFFFC", ObjectWidth: total, ObjectHeight: chatBadgeHeight - 4, ObjectDescent: 4}
			}
		}
		if span.Text == "" {
			continue
		}
		spans = append(spans, span, ui.Span{Text: " ", ObjectWidth: chatBadgeGap})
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
		if ic.at != at {
			continue
		}
		if ic.caption.Text != "" {
			p.Fill(r, ui.Hex("#535b70"), r.H/2)
			p.RichText(r.X+ic.visible+(r.W-ic.visible-ic.textW)/2, r.Y+(r.H-ic.textH)/2, 0, ic.caption)
		}
		r.W = ic.visible
		if ic.visible < ic.width {
			p.Clip(r, r.H/2, func() {
				r.W = ic.width
				p.Image(ic.bmp, r, ui.Contain)
			})
		} else {
			p.Image(ic.bmp, r, ui.Contain)
		}
		return true
	}
	return false
}
