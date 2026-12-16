package app

import (
	"strconv"
	"strings"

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
