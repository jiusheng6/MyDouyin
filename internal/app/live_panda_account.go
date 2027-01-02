package app

import (
	"context"
	"errors"
	"strings"
	"time"

	livepkg "douyin/internal/live"
)

// Match the other paged account polls. PandaLive returns 20 bookmarks per
// page, including offline and restricted channels. The website tab can still
// browse beyond this limit without changing the aggregate list.
const livePandaAccountPages = 10

// livePandaAccountFollows uses the active local or remote route. The caller
// snapshots sign-in and verification for that route before starting the poll.
func livePandaAccountFollows(ctx context.Context, svc liveService, verified bool, bookmarks map[string]bool) livepkg.AccountFollows {
	const platform = livepkg.PlatformPandaLive
	res := livepkg.AccountFollows{Platform: platform, Sync: livepkg.FollowSynced}
	seen := make(map[string]bool)
	now := time.Now()
	for page := 1; page <= livePandaAccountPages; page++ {
		if err := ctx.Err(); err != nil {
			return livepkg.AccountFollows{Platform: platform, Sync: livepkg.FollowFailed, Err: err}
		}
		rows, more, err := svc.PandaLiveFollowing(ctx, page)
		if err != nil || ctx.Err() != nil {
			// Never log or display raw gateway errors, and discard earlier
			// pages if the session changed during pagination.
			return livepkg.AccountFollows{Platform: platform, Sync: livepkg.FollowFailed, Err: errors.New("官网关注加载失败，请重试")}
		}
		for _, row := range rows {
			if row.Platform != platform || row.Locked || row.IsAdult && !verified ||
				!livepkg.ValidPandaLiveID(row.RoomID) {
				continue
			}
			// An offline creator is still followed, but doesn't belong in the live-only rail.
			if bookmarks != nil {
				bookmarks[strings.ToLower(row.RoomID)] = true
			}
			if row.State != livepkg.StateLive {
				continue
			}
			key := livepkg.ChannelDedupKey(livepkg.Channel{Platform: platform, RoomID: row.RoomID})
			if seen[key] {
				continue
			}
			seen[key] = true
			res.Rooms = append(res.Rooms, livepkg.RoomStatus{
				PandaRoomType: row.PandaRoomType, PasswordRequired: row.PasswordRequired,
				Platform: platform, RoomID: row.RoomID, State: row.State, CheckedAt: now,
				Title: row.Title, Anchor: row.Anchor, Category: row.Category,
				Cover: row.Cover, Avatar: row.Avatar, IsAdult: row.IsAdult, StartedAt: row.StartedAt,
			})
		}
		// Access checks can remove a whole page even when more remain.
		if !more {
			break
		}
	}
	return res
}
