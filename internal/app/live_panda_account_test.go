package app

import (
	"context"
	"errors"
	"slices"
	"testing"

	livepkg "douyin/internal/live"
)

func TestLivePandaAccountFollows(t *testing.T) {
	const p = livepkg.PlatformPandaLive
	backend := newStubLiveBackend()
	// A remote account can be signed in without any saved desktop login.
	var pages []int
	backend.pandaFollows = func(_ context.Context, page int) ([]livepkg.SearchRoom, bool, error) {
		pages = append(pages, page)
		switch page {
		case 1:
			return []livepkg.SearchRoom{
				{Platform: p, RoomID: "off", State: livepkg.StateOffline},
				{Platform: p, RoomID: "hidden", State: livepkg.StateLive, Locked: true},
				{Platform: p, RoomID: "again", State: livepkg.StateReplay},
				{Platform: p, RoomID: "../bad", State: livepkg.StateLive},
				{Platform: livepkg.PlatformDouyu, RoomID: "123", State: livepkg.StateLive},
				{Platform: p, RoomID: "Studio_A", State: livepkg.StateLive, Anchor: "Host", Title: "Title", Category: "talk", Avatar: "avatar", Cover: "cover"},
			}, true, nil
		case 2:
			return nil, true, nil
		case 3:
			return []livepkg.SearchRoom{
				{Platform: p, RoomID: "studio_a", State: livepkg.StateLive},
				{Platform: p, RoomID: "adult", State: livepkg.StateLive, IsAdult: true},
			}, false, nil
		default:
			t.Fatalf("unexpected page %d", page)
			return nil, false, nil
		}
	}
	for _, verified := range []bool{false, true} {
		pages = nil
		ids := map[string]bool{}
		got := livePandaAccountFollows(t.Context(), backend, verified, ids)
		if !ids["off"] || !ids["studio_a"] || ids["adult"] != verified || ids["hidden"] {
			t.Fatalf("incorrect bookmark state: %v", ids)
		}
		want := 1
		if verified {
			want++
		}
		if got.Platform != p || got.Sync != livepkg.FollowSynced || got.Err != nil || len(got.Rooms) != want || !slices.Equal(pages, []int{1, 2, 3}) {
			t.Fatalf("verified=%v pages=%v got %+v", verified, pages, got)
		}
		st := got.Rooms[0]
		if st.RoomID != "Studio_A" || st.Platform != p || st.State != livepkg.StateLive || st.CheckedAt.IsZero() ||
			st.Anchor != "Host" || st.Title != "Title" || st.Category != "talk" || st.Cover != "cover" || st.Avatar != "avatar" {
			t.Fatalf("missing status or metadata: %+v", st)
		}
		if verified && (got.Rooms[1].RoomID != "adult" || !got.Rooms[1].IsAdult) {
			t.Fatalf("missing verified room: %+v", got.Rooms)
		}
	}
}

func TestLivePandaAccountFollowsBoundsAndFailure(t *testing.T) {
	const p = livepkg.PlatformPandaLive
	backend := newStubLiveBackend()
	calls := 0
	backend.pandaFollows = func(_ context.Context, page int) ([]livepkg.SearchRoom, bool, error) {
		calls++
		if calls > livePandaAccountPages {
			t.Fatal("unbounded bookmark pagination")
		}
		return nil, true, nil
	}
	got := livePandaAccountFollows(t.Context(), backend, false, nil)
	if calls != livePandaAccountPages || len(got.Rooms) != 0 || got.Sync != livepkg.FollowSynced || got.Err != nil {
		t.Fatalf("empty pages: calls=%d got=%+v", calls, got)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	got = livePandaAccountFollows(ctx, backend, false, nil)
	if calls != livePandaAccountPages || got.Sync != livepkg.FollowFailed || got.Err == nil {
		t.Fatalf("canceled poll still ran: calls=%d got=%+v", calls, got)
	}
	backend.pandaFollows = func(_ context.Context, page int) ([]livepkg.SearchRoom, bool, error) {
		if page == 1 {
			return []livepkg.SearchRoom{{Platform: p, RoomID: "old", State: livepkg.StateLive}}, true, nil
		}
		return nil, false, errors.New("private upstream details")
	}
	got = livePandaAccountFollows(t.Context(), backend, true, nil)
	if got.Platform != p || got.Sync != livepkg.FollowFailed || got.Err == nil || got.Err.Error() != "官网关注加载失败，请重试" || len(got.Rooms) != 0 {
		t.Fatalf("partial or unsanitized failure: %+v", got)
	}
}
