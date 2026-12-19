package pandalive

import (
	"cmp"
	"context"
	"net/url"
	"strconv"
	"strings"

	"douyin/internal/live"
)

// Following reads the signed-in account's /pick/bookmark page. The site's
// empty isLive filter includes broadcasters who are currently offline.
func (p *Provider) Following(ctx context.Context, page int) ([]live.SearchRoom, bool, error) {
	s := p.session()
	if s.name == "" {
		return nil, false, errNotSignedIn
	}
	// Avoid treating an expired cookie or a different account as an empty list.
	if err := p.postCurrent(ctx, s, loginEndpoint, origin+"/", nil, &response{}); err != nil {
		return nil, false, err
	}
	const limit = 20
	offset := (max(1, page) - 1) * limit
	form := url.Values{
		"limit": {strconv.Itoa(limit)}, "offset": {strconv.Itoa(offset)},
		"isLive": {""}, "hideOnly": {"N"},
	}
	var res response
	if err := p.postCurrent(ctx, s, "live/bookmark", origin+"/pick/bookmark", form, &res); err != nil {
		return nil, false, err
	}
	rooms := make([]live.SearchRoom, 0, len(res.List))
	for _, row := range res.List {
		room, ok := s.profileRoom(row)
		if !ok {
			continue
		}
		rooms = append(rooms, room)
	}
	// The server counts all bookmarks, including rows omitted by access checks.
	return rooms, offset+limit < res.Page.Total, nil
}

func (s *session) profileRoom(row listing) (live.SearchRoom, bool) {
	if row.BlockService || !live.ValidPandaLiveID(row.UserID) {
		return live.SearchRoom{}, false
	}
	room := live.SearchRoom{
		Platform: live.PlatformPandaLive, RoomID: row.UserID, State: live.StateOffline,
		Anchor: row.UserNick, Avatar: mediaURL(row.UserImg), Cover: mediaURL(row.ThumbURL),
	}
	if b := row.Media; b != nil && b.IsLive {
		if s.listAccess(*b) != nil || (b.UserID != "" && !strings.EqualFold(b.UserID, row.UserID)) {
			return live.SearchRoom{}, false
		}
		room.State, room.Title, room.Category = live.StateLive, b.Title, b.Category
		room.PasswordRequired = b.IsPw
		room.IsAdult, room.Online = b.IsAdult, b.User
		room.Anchor = cmp.Or(room.Anchor, b.UserNick)
		room.Avatar = cmp.Or(room.Avatar, mediaURL(b.UserImg))
		room.Cover = cmp.Or(room.Cover, b.cover())
	}
	room.Anchor = cmp.Or(room.Anchor, room.RoomID)
	room.Cover = cmp.Or(room.Cover, room.Avatar)
	return room, true
}
