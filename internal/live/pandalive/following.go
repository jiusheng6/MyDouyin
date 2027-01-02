package pandalive

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"douyin/internal/live"
)

// Keep the wire actions distinct from "follow", which edits the gateway's
// local subscription store. No missing boolean can turn a read into a removal.
const (
	BookmarkStatus = "panda_bookmark_status"
	BookmarkAdd    = "panda_bookmark_add"
	BookmarkRemove = "panda_bookmark_remove"
)

var ErrBookmarkUnconfirmed = errors.New("未能确认 PandaLive 官网关注状态，请刷新官网关注列表")

// Bookmark uses the signed-in viewer's website bookmarks. Never accept a
// numeric target from the UI, or infer a creator from a fuzzy search result.
func (p *Provider) Bookmark(ctx context.Context, id, action string) (bool, error) {
	if !live.ValidPandaLiveID(id) || (action != BookmarkStatus && action != BookmarkAdd && action != BookmarkRemove) {
		return false, ErrBookmarkUnconfirmed
	}
	s := p.session()
	if s.name == "" {
		return false, errNotSignedIn
	}
	if action != BookmarkStatus {
		p.bookmarkMu.Lock()
		defer p.bookmarkMu.Unlock()
	}
	if err := p.postCurrent(ctx, s, loginEndpoint, origin+"/", nil, &response{}); err != nil {
		return false, err
	}
	ref := origin + "/channel/" + id + "/home/member"
	read := func() (int64, bool, error) {
		var r response
		if err := p.postCurrent(ctx, s, "member/bj", ref, url.Values{"userId": {id}, "info": {"bookmark"}}, &r); err != nil {
			return 0, false, err
		}
		idx := chatMemberIndex(r.BJInfo.Idx)
		if idx <= 0 || !strings.EqualFold(r.BJInfo.ID, id) || r.IsBookmark == nil || idx == s.idx || strings.EqualFold(id, s.id) {
			return 0, false, ErrBookmarkUnconfirmed
		}
		return idx, *r.IsBookmark, nil
	}
	idx, current, err := read()
	want := action == BookmarkAdd
	if err != nil || action == BookmarkStatus || current == want {
		return current, err
	}
	endpoint, key := "bookmark/add", "userIdx"
	if !want {
		endpoint, key = "bookmark/delete", "userIdx[]"
	}
	if err := p.postCurrent(ctx, s, endpoint, ref, url.Values{key: {strconv.FormatInt(idx, 10)}}, &response{}); err != nil {
		return false, err
	}
	// Do not report success on a 200 response alone or replay a write on a timeout.
	actual, state, err := read()
	if err != nil {
		return false, err
	}
	if idx != actual || state != want {
		return false, ErrBookmarkUnconfirmed
	}
	return state, nil
}

func (p *Remote) Bookmark(ctx context.Context, id, action string) (bool, error) {
	if !live.ValidPandaLiveID(id) || (action != BookmarkStatus && action != BookmarkAdd && action != BookmarkRemove) {
		return false, ErrBookmarkUnconfirmed
	}
	ctx, done := p.bind(ctx)
	defer done()
	body := map[string]string{"source": "live", "id": "pandalive:" + id, "action": action}
	var out struct {
		CanFollow bool
		Followed  *bool
	}
	if err := p.request(ctx, http.MethodPost, "/api/v1/play/interact", body, &out); err != nil {
		return false, err
	}
	if !out.CanFollow || out.Followed == nil || (action != BookmarkStatus && *out.Followed != (action == BookmarkAdd)) {
		return false, ErrBookmarkUnconfirmed
	}
	return *out.Followed, nil
}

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
		kind, err := s.listingType(*b)
		if err != nil || (b.UserID != "" && !strings.EqualFold(b.UserID, row.UserID)) {
			return live.SearchRoom{}, false
		}
		room.State, room.Title, room.Category = live.StateLive, b.Title, b.Category
		room.PasswordRequired = b.IsPw
		room.PandaRoomType = kind
		room.PandaReplay = b.replay()
		room.IsAdult, room.Online = b.IsAdult, b.User
		room.StartedAt = live.StartClock(b.StartTime, 9)
		room.Anchor = cmp.Or(room.Anchor, b.UserNick)
		room.Avatar = cmp.Or(room.Avatar, mediaURL(b.UserImg))
		room.Cover = cmp.Or(room.Cover, b.cover())
	}
	room.Anchor = cmp.Or(room.Anchor, room.RoomID)
	room.Cover = cmp.Or(room.Cover, room.Avatar)
	return room, true
}
