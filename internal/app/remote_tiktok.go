package app

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"douyin/internal/core"
	"douyin/internal/dy"
	"douyin/internal/media"
	"douyin/internal/tiktok"
)

// The two TikTok clients never share a cookie jar. Keep this interface
// explicit so adding a client operation cannot silently route it locally.
type desktopTikTok interface {
	ForYou() dy.Pager[dy.Video]
	FollowFeed() dy.Pager[dy.Video]
	LiveRooms() dy.Pager[dy.Video]
	LiveRoom(context.Context, string) (dy.Video, error)
	Search(string) dy.Pager[dy.Video]
	SearchUsers(string) ([]dy.User, error)
	Profile(string) (dy.User, error)
	ProfileWithHandle(string, string) (dy.User, error)
	Posts(string) dy.Pager[dy.Video]
	Liked(string) dy.Pager[dy.Video]
	Collected() dy.Pager[dy.Video]
	Following() dy.Pager[dy.User]
	Followers() dy.Pager[dy.User]
	Comments(string) dy.Pager[dy.Comment]
	Replies(string, string) dy.Pager[dy.Comment]
	Video(string) (dy.Video, error)
	Self() (dy.User, error)
	SetLiked(string, bool) error
	SetSaved(string, string, bool) error
	SetFollowed(string, string, bool) (int, error)
	SetCommentLiked(string, string, bool, bool) error
	PublishComment(dy.PublishCommentReq) (dy.Comment, error)
	SetProxy(string) error
	SetRegion(string, string)
	MediaClient() *http.Client
	MediaHeaders(dy.Video) map[string]string
	Image(string) ([]byte, error)
	FetchSubtitle(string) ([]tiktok.SubtitleCue, error)
	TranslateCues([]tiktok.SubtitleCue, string) ([]tiktok.SubtitleCue, error)
	TranslateSubtitle(string, string, []tiktok.SubtitleCue, string) ([]tiktok.SubtitleCue, error)
	TranslateDescription(string, string, string) (string, error)
	TranslateText(string, string) (string, error)
	DownloadContext(context.Context, string, string, func(int64, int64)) error
	HasSession() bool
	SaveCookies([]dy.Cookie) error
	Logout() error
	SyncCookies()
}
type serverTT struct{ serverVideoClient }

var _ desktopTikTok = (*tiktok.Client)(nil)
var _ desktopTikTok = (*serverTT)(nil)

func serverTTCard(c core.MediaCard) dy.Video {
	v := dy.Video{ID: c.ID, Desc: c.Title, Author: c.Author, AuthorID: c.AuthorID, Cover: c.Cover, Poster: c.Cover, Avatar: serverText(c, "authorAvatar"), Duration: time.Duration(c.DurationSec) * time.Second, Likes: serverCount(c, "likes"), Comments: serverCount(c, "comments"), Collects: serverCount(c, "collects"), Shares: serverCount(c, "shares")}
	if c.IsLive || strings.HasPrefix(c.ID, "live:") {
		id := strings.TrimPrefix(c.ID, "live:")
		v.Live = &dy.Live{RoomID: id, WebRID: id, Viewers: serverText(c, "viewCount")}
	}
	return v
}

func serverTTPager[T any](load func(context.Context, string) ([]T, string, error)) dy.Pager[T] {
	var cursor string
	var done bool
	return func() ([]T, error) {
		if done {
			return nil, nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), 75*time.Second)
		defer cancel()
		items, next, err := load(ctx, cursor)
		if err == nil {
			done = next == "" || next == cursor
			cursor = next
		}
		return items, err
	}
}
func (s *serverTT) videos(channel, q string) dy.Pager[dy.Video] {
	return s.videosWithProfile(channel, q, nil)
}

// The author feed already includes its profile on the first page. Reading it
// here keeps opening the native grid to one request, even for an empty grid.
func (s *serverTT) videosWithProfile(channel, q string, profile func(dy.User)) dy.Pager[dy.Video] {
	return serverTTPager(func(ctx context.Context, cursor string) ([]dy.Video, string, error) {
		var p core.FeedPage
		var err error
		if q != "" {
			p, err = s.search(ctx, q, cursor)
		} else {
			p, err = s.feed(ctx, channel, cursor)
		}
		if err != nil {
			return nil, "", err
		}
		vs := make([]dy.Video, 0, len(p.Items))
		for _, c := range p.Items {
			if c.ID != "" {
				vs = append(vs, serverTTCard(c))
			}
		}
		if id, author := strings.CutPrefix(channel, "author:"); author && id != "" && cursor == "" && profile != nil {
			if h := p.Hero; h != nil && (h.ID == "" || h.ID == channel) && (h.AuthorID == "" || h.AuthorID == id) {
				profile(serverTTUser(*h, id))
			} else if len(vs) != 0 && vs[0].AuthorID == id {
				profile(dy.User{ID: id, Name: vs[0].Author, Avatar: vs[0].Avatar})
			}
		}
		return vs, p.NextCursor, nil
	})
}
func (s *serverTT) ForYou() dy.Pager[dy.Video]         { return s.videos("foryou", "") }
func (s *serverTT) FollowFeed() dy.Pager[dy.Video]     { return s.videos("following", "") }
func (s *serverTT) LiveRooms() dy.Pager[dy.Video]      { return s.videos("live", "") }
func (s *serverTT) Posts(id string) dy.Pager[dy.Video] { return s.videos("author:"+id, "") }
func (s *serverTT) Search(q string) dy.Pager[dy.Video] {
	if id := serverTTID(q); id != "" {
		return serverTTPager(func(ctx context.Context, _ string) ([]dy.Video, string, error) {
			d, err := s.detail(ctx, id)
			if err != nil {
				return nil, "", err
			}
			return []dy.Video{serverTTCard(d.Card)}, "", nil
		})
	}
	return s.videos("", q)
}
func serverTTID(raw string) string {
	if u, err := url.Parse(raw); err == nil && u.Scheme != "" {
		if u.Scheme != "https" || u.User != nil || (u.Host != "www.tiktok.com" && u.Host != "tiktok.com" && u.Host != "m.tiktok.com") {
			return ""
		}
		_, raw, _ = strings.Cut(strings.TrimSuffix(u.Path, "/"), "/video/")
	}
	if len(raw) < 15 || len(raw) > 20 || strings.Trim(raw, "0123456789") != "" {
		return ""
	}
	return raw
}
func (s *serverTT) Video(id string) (dy.Video, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	d, err := s.detail(ctx, id)
	return serverTTCard(d.Card), err
}
func (s *serverTT) LiveRoom(ctx context.Context, id string) (dy.Video, error) {
	d, err := s.detail(ctx, "live:"+strings.TrimPrefix(id, "live:"))
	return serverTTCard(d.Card), err
}
func (s *serverTT) Profile(id string) (dy.User, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	p, err := s.feed(ctx, "author:"+id, "")
	if err != nil {
		return dy.User{}, err
	}
	if p.Hero == nil {
		return dy.User{}, errVideoServerOnly
	}
	return serverTTUser(*p.Hero, id), nil
}

func serverTTUser(c core.MediaCard, id string) dy.User {
	u := dy.User{ID: id, Name: c.Title, Avatar: c.Cover, UID: serverText(c, "uid"), Handle: serverText(c, "handle"), Signature: serverText(c, "signature"), Followers: serverCount(c, "followers"), Works: serverCount(c, "works"), Liked: serverCount(c, "likes")}
	if c.Extra["followed"] == true {
		u.FollowStatus = 1
	}
	return u
}
func (s *serverTT) ProfileWithHandle(id, _ string) (dy.User, error) { return s.Profile(id) }
func (s *serverTT) Self() (dy.User, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	st, err := s.status(ctx)
	if err != nil {
		return dy.User{}, err
	}
	// A server restart restores the encrypted login, but profile fields
	// are held only in memory. Ask the existing account check to refill them.
	if st.SignedIn && st.Account == "" {
		if err := s.api.JSON(ctx, http.MethodPost, "/api/v1/auth/tiktok/verified", nil, nil); err != nil {
			return dy.User{}, err
		}
		st, err = s.status(ctx)
		if err != nil {
			return dy.User{}, err
		}
	}
	if !st.SignedIn {
		return dy.User{}, tiktok.ErrNeedLogin
	}
	me := dy.User{ID: st.AuthorID, Handle: st.Handle, Name: firstNonEmptyStr(st.Account, st.Handle, "TikTok")}
	if u, err := url.Parse(st.Avatar); err == nil && strings.HasPrefix(st.Avatar, "/api/v1/image?") && u.Fragment == "" {
		q, err := url.ParseQuery(u.RawQuery)
		if err == nil && len(q) == 2 && len(q["source"]) == 1 && q.Get("source") == "tiktok" &&
			len(q["url"]) == 1 && tiktok.SafePreviewURL(q.Get("url")) != "" {
			me.Avatar = st.Avatar
		}
	}
	return me, nil
}
func ttServerComment(c core.Comment) dy.Comment {
	at, _ := time.ParseInLocation("2006-01-02 15:04", c.TimeText, time.Local)
	comment := dy.Comment{ID: c.ID, Author: c.Author, AuthorID: c.AuthorID, AuthorHandle: c.AuthorHandle,
		Avatar: c.Avatar, Text: c.Text, Time: at, Place: c.Location, ReplyTo: c.ReplyTo, Likes: int(c.LikeCount), Replies: int(c.ReplyCount), Liked: c.Liked}
	for _, image := range c.Images {
		if strings.HasPrefix(image, "/api/v1/image?") {
			comment.Pics = append(comment.Pics, dy.CommentPic{Thumb: image, Origin: image})
		}
	}
	return comment
}
func (s *serverTT) Comments(id string) dy.Pager[dy.Comment] { return s.Replies(id, "") }
func (s *serverTT) Replies(id, reply string) dy.Pager[dy.Comment] {
	return serverTTPager(func(ctx context.Context, cursor string) ([]dy.Comment, string, error) {
		p, err := s.comments(ctx, id, reply, cursor)
		if err != nil {
			return nil, "", err
		}
		cs := make([]dy.Comment, 0, len(p.Items))
		for _, c := range p.Items {
			cs = append(cs, ttServerComment(c))
		}
		return cs, p.NextCursor, nil
	})
}
func (s *serverTT) interaction(id, author, action string, on bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return s.interact(ctx, id, author, action, on)
}
func (s *serverTT) SetLiked(id string, on bool) error { return s.interaction(id, "", "like", on) }
func (s *serverTT) SetSaved(id, author string, on bool) error {
	return s.interaction(id, author, "collect", on)
}
func (s *serverTT) SetFollowed(_, id string, on bool) (int, error) {
	err := s.interaction(id, id, "follow", on)
	if on && err == nil {
		return 1, nil
	}
	return 0, err
}
func (s *serverTT) SetCommentLiked(id, cm string, _ bool, on bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return s.api.JSON(ctx, "POST", "/api/v1/modes/tiktok/comments/like", core.CommentLikeRequest{ID: id, CommentID: cm, Like: on}, nil)
}
func (s *serverTT) PublishComment(req dy.PublishCommentReq) (dy.Comment, error) {
	if req.Image != nil || req.Sticker != nil || len(req.Mentions) != 0 {
		return dy.Comment{}, errVideoServerOnly
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var c core.Comment
	err := s.api.JSON(ctx, "POST", "/api/v1/modes/tiktok/comments", core.CommentPostRequest{ID: req.VideoID, Text: req.Text, ReplyID: req.ReplyID, ReplyToReplyID: req.ReplyToReplyID}, &c)
	return ttServerComment(c), err
}
func (s *serverTT) Image(raw string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return s.image(ctx, raw)
}
func (s *serverTT) FetchSubtitle(raw string) ([]tiktok.SubtitleCue, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return s.captions(ctx, raw)
}
func (s *serverTT) SetRegion(string, string)                {}
func (s *serverTT) MediaHeaders(dy.Video) map[string]string { return nil }
func (s *serverTT) SyncCookies()                            {}
func (s *serverTT) SaveCookies([]dy.Cookie) error           { return errVideoServerOnly }
func (s *serverTT) SearchUsers(string) ([]dy.User, error)   { return nil, errVideoServerOnly }
func (s *serverTT) Liked(string) dy.Pager[dy.Video] {
	return func() ([]dy.Video, error) { return nil, errVideoServerOnly }
}
func (s *serverTT) Collected() dy.Pager[dy.Video] { return s.Liked("") }
func (s *serverTT) Following() dy.Pager[dy.User] {
	return serverTTPager(func(ctx context.Context, cursor string) ([]dy.User, string, error) {
		p, err := s.feed(ctx, "following_users", cursor)
		if err != nil {
			return nil, "", err
		}
		users := make([]dy.User, 0, len(p.Items))
		for _, card := range p.Items {
			id, ok := strings.CutPrefix(card.ID, "author:")
			if !ok || id == "" || (card.AuthorID != "" && card.AuthorID != id) {
				continue
			}
			u := serverTTUser(card, id)
			u.FollowStatus = 1
			users = append(users, u)
		}
		return users, p.NextCursor, nil
	})
}
func (s *serverTT) Followers() dy.Pager[dy.User] {
	return func() ([]dy.User, error) { return nil, errVideoServerOnly }
}
func (s *serverTT) DownloadContext(context.Context, string, string, func(int64, int64)) error {
	return errVideoServerOnly
}
func (s *serverTT) TranslateCues([]tiktok.SubtitleCue, string) ([]tiktok.SubtitleCue, error) {
	return nil, errVideoServerOnly
}
func (s *serverTT) TranslateSubtitle(string, string, []tiktok.SubtitleCue, string) ([]tiktok.SubtitleCue, error) {
	return nil, errVideoServerOnly
}
func (s *serverTT) TranslateDescription(string, string, string) (string, error) {
	return "", errVideoServerOnly
}
func (s *serverTT) TranslateText(string, string) (string, error) { return "", errVideoServerOnly }

func (session *serverVideoSession) tiktokVideo(v dy.Video) dy.Video {
	v.PlayURL = session.StreamURL
	v.Desc = firstNonEmptyStr(session.Title, v.Desc)
	v.Author = firstNonEmptyStr(session.Author, v.Author)
	v.AuthorID = firstNonEmptyStr(session.AuthorID, v.AuthorID)
	v.Avatar = firstNonEmptyStr(session.AuthorAvatar, v.Avatar)
	v.Cover = firstNonEmptyStr(session.Cover, v.Cover)
	if session.DurationSec > 0 {
		v.Duration = time.Duration(session.DurationSec) * time.Second
	}
	v.Liked, v.Saved = session.Actions.Liked, session.Actions.Collected
	v.AuthorFollow = 0
	if session.Actions.Followed {
		v.AuthorFollow = 1
	}
	v.Likes, v.Collects, v.Comments, v.Shares = int(session.Actions.LikeCount), int(session.Actions.FavoriteCount), int(session.Actions.CommentCount), int(session.Actions.ShareCount)
	v.Qualities = nil
	for _, q := range session.Qualities {
		if q.ID != "" && q.ID != "智能" {
			item := dy.Quality{Name: q.ID}
			if q.Active {
				item.URL = session.StreamURL
			}
			v.Qualities = append(v.Qualities, item)
		}
	}
	v.Subtitles = nil
	for _, tr := range session.Subtitles {
		if strings.HasPrefix(tr.URL, "/api/v1/subtitle?") {
			v.Subtitles = append(v.Subtitles, dy.SubtitleTrack{ID: tr.ID, Lang: tr.Lang, Label: tr.Label, URL: tr.URL, Format: tr.Format})
		}
	}
	if v.Live != nil {
		copy := *v.Live
		v.Live = &copy
		v.Live.HLS = session.StreamURL
	}
	return v
}

// Resolve only the selected slot. The server supplies the actual URL and
// available qualities when a playback session starts, not on list requests.
func (a *app) prepareServerTT(ctx context.Context, cancel context.CancelFunc, s *slot, server *serverTT) {
	gen, v, resume := s.loadGen, s.v, s.resume
	quality := a.quality
	if v.Live != nil {
		quality = a.liveQuality
	}
	native := a.win != nil && media.NativeAvailable
	go func() {
		var pl players
		session, err := server.play(ctx, v.ID, quality, "")
		if err == nil {
			v = session.tiktokVideo(v)
			opts := media.StreamOptions{Client: server.MediaClient(), ResumeAt: resume, LoudnessNorm: loudnessNormNow.Load()}
			if session.IsLive {
				pl, err = openStreamPlayers(ctx, session.StreamURL, opts, native, false)
			} else if stream, e := openVOD(ctx, session.StreamURL, opts, native); e != nil {
				err = e
			} else {
				pl, err = vodPlayers(ctx, stream, native, resume)
			}
			pl.serverSession = session
			err = serverStreamError(err, session.StreamURL)
		}
		a.post(func() {
			defer cancel()
			if gen != s.loadGen || s.gone || ctx.Err() != nil {
				pl.close()
				return
			}
			s.loading, s.cancel, s.err = false, nil, err
			if err != nil {
				pl.close()
				return
			}
			s.players, s.v, s.cached = pl, v, false
			s.lastAt, s.resume = 0, 0
			s.seekTarget, s.seeking = resume, resume > 0 && s.live != nil
			if s.live != nil && s.v.Live == nil {
				s.live.SetSpeed(a.rate())
			}
			a.fill()
		})
	}()
}
