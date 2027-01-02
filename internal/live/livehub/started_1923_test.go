package livehub

import (
	"context"
	"testing"
	"time"

	"douyin/internal/bili"
	"douyin/internal/live"
)

// #1923: a room says when it went on air where its platform does, in the
// platform's own clock, and says nothing for a room off air.
func TestRoomsSayWhenTheyWentLive1923(t *testing.T) {
	sb := &stubBiliService{
		loggedIn:  true,
		following: []bili.LiveRoom{{RoomID: 5566, UName: "主播", LiveStatus: 1}},
		batch: map[int64]bili.LiveRoomBaseInfo{
			5566: {RoomID: 5566, LiveStatus: 1, LiveTime: "2026-12-31 11:43:32"},
			6:    {RoomID: 6, LiveTime: "0000-00-00 00:00:00"},
		},
	}
	h, err := New(Config{Bili: sb})
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 12, 31, 3, 43, 32, 0, time.UTC)
	sts := h.CheckStatuses(context.Background(), []live.Channel{
		{ID: "on", Platform: live.PlatformBili, RoomID: "5566"}, {ID: "off", Platform: live.PlatformBili, RoomID: "6"},
	})
	if !sts["on"].StartedAt.Equal(want) || !sts["off"].StartedAt.IsZero() {
		t.Fatalf("subscriptions: on air %v, off air %v", sts["on"].StartedAt, sts["off"].StartedAt)
	}
	if f := byPlatform(h.AccountFollows(context.Background()))[live.PlatformBili]; len(f.Rooms) != 1 || !f.Rooms[0].StartedAt.Equal(want) {
		t.Fatalf("account follows: %+v", f)
	}

	// A room on air on 2026-12-31, whose share page gave create_time 1798707436.
	if got := douyinStartedAt("7725389553573694251"); got.Unix() != 1798707422 {
		t.Fatalf("Douyin room: %v", got)
	}
	for _, id := range []string{"", "129038473260", "abc"} {
		if got := douyinStartedAt(id); !got.IsZero() {
			t.Fatalf("Douyin %q: %v, want none", id, got)
		}
	}
}
