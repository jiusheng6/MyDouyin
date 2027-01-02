package livehub

import (
	"context"
	"log"
	"slices"
	"strconv"
	"sync"
	"time"

	"douyin/internal/live"
)

// biliFollowPages bounds the Bilibili list of followed rooms on air, 20 a
// page: 200 rooms.
const biliFollowPages = 10

// AccountFollows asks each platform's signed-in account which rooms it
// follows are on air now (#767). Platforms answer on their own: one failing
// (a proxy refusing the connection, an expired login) keeps the others'.
// The answers come in the order of the platforms asked, skip not among them.
func (h *Hub) AccountFollows(ctx context.Context, skip ...live.Platform) []live.AccountFollows {
	type source struct {
		platform live.Platform
		ask      func(context.Context) live.AccountFollows
	}
	asks := []source{
		{live.PlatformHuya, h.huyaFollows},
		{live.PlatformDouyu, h.douyuFollows},
		{live.PlatformBili, h.biliFollows},
		{live.PlatformDouyin, h.douyinFollows},
	}
	// The other providers opt into account sync by having AccountFollows: the
	// overseas ones, and desktop-only ones when registered.
	var others []live.Platform
	for platform := range h.providers {
		if live.Overseas(platform) || live.IsDesktopOnly(platform) {
			others = append(others, platform)
		}
	}
	slices.Sort(others)
	for _, platform := range others {
		if provider, ok := h.providers[platform].(interface {
			AccountFollows(context.Context) live.AccountFollows
		}); ok {
			asks = append(asks, source{platform, provider.AccountFollows})
		}
	}
	asks = slices.DeleteFunc(asks, func(s source) bool { return slices.Contains(skip, s.platform) })
	out := make([]live.AccountFollows, len(asks))
	var wg sync.WaitGroup
	for i, a := range asks {
		wg.Go(func() {
			res := a.ask(ctx)
			res.Platform = a.platform
			if res.Err != nil {
				res.Sync, res.Rooms = live.FollowFailed, nil
			}
			out[i] = res
		})
	}
	wg.Wait()
	return out
}

func (h *Hub) huyaFollows(ctx context.Context) live.AccountFollows {
	if !h.huya.CanChat() {
		return live.AccountFollows{Sync: live.FollowSignedOut}
	}
	rooms, err := h.huya.FollowedLive(ctx)
	return live.AccountFollows{Sync: live.FollowSynced, Rooms: rooms, Err: err}
}

func (h *Hub) douyuFollows(ctx context.Context) live.AccountFollows {
	if h.douyu == nil || !h.douyu.SignedIn() {
		return live.AccountFollows{Sync: live.FollowSignedOut}
	}
	rooms, err := h.douyu.FollowedLive(ctx)
	return live.AccountFollows{Sync: live.FollowSynced, Rooms: rooms, Err: err}
}

func (h *Hub) biliFollows(ctx context.Context) live.AccountFollows {
	if h.bili == nil || !h.bili.LoggedIn() {
		return live.AccountFollows{Sync: live.FollowSignedOut}
	}
	var rooms []live.RoomStatus
	now := time.Now()
	for page := 1; page <= biliFollowPages; page++ {
		rows, more, err := h.bili.LiveFollowing(ctx, page)
		if err != nil {
			return live.AccountFollows{Err: err}
		}
		for _, r := range rows {
			id := strconv.FormatInt(r.RoomID, 10)
			rooms = append(rooms, live.RoomStatus{
				Platform:   live.PlatformBili,
				RoomID:     id,
				RealRoomID: id,
				Title:      r.Title,
				Anchor:     r.UName,
				Category:   firstNonEmpty(r.AreaName, r.ParentAreaName),
				Cover:      r.Cover,
				Avatar:     r.Face,
				State:      live.StateLive,
				CheckedAt:  now,
			})
		}
		if !more {
			break
		}
	}
	h.biliStarts(ctx, rooms)
	return live.AccountFollows{Sync: live.FollowSynced, Rooms: rooms}
}

// biliStarts fills in when each room went on air, which the follow list leaves
// out: one request for every 30 rooms. Failing, it leaves them unknown.
func (h *Hub) biliStarts(ctx context.Context, rooms []live.RoomStatus) {
	b, ok := h.bili.(BiliBatchChecker)
	if !ok || len(rooms) == 0 {
		return
	}
	ids := make([]int64, len(rooms))
	for i, r := range rooms {
		ids[i], _ = strconv.ParseInt(r.RoomID, 10, 64)
	}
	info, err := b.LiveRoomStatusesBatch(ctx, ids)
	if err != nil {
		log.Printf("livehub: Bilibili start times: %v", err)
		return
	}
	for i, id := range ids {
		rooms[i].StartedAt = live.StartClock(info[id].LiveTime, 8)
	}
}

func (h *Hub) douyinFollows(ctx context.Context) live.AccountFollows {
	if h.dy == nil || !h.dy.SignedIn() {
		return live.AccountFollows{Sync: live.FollowSignedOut}
	}
	videos, err := h.dy.FollowLiveContext(ctx)
	if err != nil {
		return live.AccountFollows{Err: err}
	}
	now := time.Now()
	rooms := make([]live.RoomStatus, 0, len(videos))
	for _, v := range videos {
		rooms = append(rooms, live.RoomStatus{
			Platform:   live.PlatformDouyin,
			RoomID:     v.Live.WebRID,
			RealRoomID: v.Live.RoomID,
			Title:      v.Desc,
			Anchor:     v.Author,
			Cover:      v.Cover,
			Avatar:     v.Avatar,
			State:      live.StateLive,
			StartedAt:  douyinStartedAt(v.Live.RoomID),
			CheckedAt:  now,
		})
	}
	return live.AccountFollows{Sync: live.FollowSynced, Rooms: rooms}
}
