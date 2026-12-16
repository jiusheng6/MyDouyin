package app

import (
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
