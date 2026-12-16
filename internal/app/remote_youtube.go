package app

import (
	"context"
	"net/url"
	"strconv"
	"strings"

	"douyin/internal/core"
	"douyin/internal/yt"
)

// serverYT implements the desktop service without a local Google session,
// browser, player signing or direct access to YouTube.
type serverYT struct{ serverVideoClient }

var _ yt.Service = (*serverYT)(nil)

func serverYTVideo(c core.MediaCard) yt.Video {
	return yt.Video{ID: c.ID, Title: c.Title, Author: c.Author, AuthorAvatar: serverText(c, "authorAvatar"), ChannelID: c.AuthorID, Cover: c.Cover, DurationText: c.Badge, DurationSec: c.DurationSec, ViewText: serverText(c, "viewCount"), PublishText: serverText(c, "pubTime"), IsLive: c.IsLive, IsShort: c.IsVertical}
}
func serverYTItems(cards []core.MediaCard) []yt.Video {
	items := make([]yt.Video, 0, len(cards))
	for _, card := range cards {
		if card.ID != "" && !strings.HasPrefix(card.ID, "author:") {
			items = append(items, serverYTVideo(card))
		}
	}
	return items
}
func ytServerFeed(page core.FeedPage, err error) (yt.FeedPage, error) {
	return yt.FeedPage{Items: serverYTItems(page.Items), Continuation: page.NextCursor, HasMore: page.NextCursor != ""}, err
}
func (s *serverYT) Home(ctx context.Context, cursor string) (yt.FeedPage, error) {
	return ytServerFeed(s.feed(ctx, "home", cursor))
}
func (s *serverYT) TopicFeed(ctx context.Context, id, cursor string) (yt.FeedPage, error) {
	if id == yt.LiveChannelID {
		return ytServerFeed(s.feed(ctx, "live", cursor))
	}
	for i, key := range []string{"music", "news", "courses", "sports"} {
		if id == yt.ExploreChannels[i].ID {
			return ytServerFeed(s.feed(ctx, key, cursor))
		}
	}
	return ytServerFeed(s.feed(ctx, "author:"+id, cursor))
}
func (s *serverYT) Subscriptions(ctx context.Context, cursor string) (yt.FeedPage, error) {
	return ytServerFeed(s.feed(ctx, "subs", cursor))
}
func (s *serverYT) LibraryFeed(ctx context.Context, id, cursor string) (yt.FeedPage, error) {
	if cursor == "" {
		cursor = id + "|"
	}
	return ytServerFeed(s.feed(ctx, "library", cursor))
}
func (s *serverYT) Search(ctx context.Context, q, cursor string) (yt.FeedPage, error) {
	return ytServerFeed(s.search(ctx, q, cursor))
}
func (s *serverYT) Suggest(ctx context.Context, q string) ([]string, error) {
	var out struct{ Suggestions []string }
	err := s.api.JSON(ctx, "GET", "/api/v1/search/suggest?mode=youtube&q="+url.QueryEscape(q), nil, &out)
	return out.Suggestions, err
}
func (s *serverYT) Channel(ctx context.Context, id, cursor string) (yt.ChannelInfo, error) {
	p, err := s.feed(ctx, "author:"+id, cursor)
	ch := yt.ChannelInfo{ID: id, Videos: serverYTItems(p.Items), Continuation: p.NextCursor}
	if c := p.Hero; c != nil {
		ch.Name, ch.Avatar = c.Title, c.Cover
		ch.Handle, ch.Description, ch.SubCountText = serverText(*c, "handle"), serverText(*c, "signature"), serverText(*c, "followers")
		ch.Subscribed, _ = c.Extra["followed"].(bool)
	}
	return ch, err
}
func (s *serverYT) WatchDetail(ctx context.Context, id, channel string, needPage bool) (yt.VideoDetail, error) {
	d, err := s.detail(ctx, id)
	if err != nil {
		return yt.VideoDetail{}, err
	}
	out := yt.VideoDetail{Video: serverYTVideo(d.Card), FullDescription: d.Description, SubCountText: serverText(d.Card, "authorFans"), Related: serverYTItems(d.Related), Subscribed: d.Followed, CommentsToken: serverYTCommentToken(id, "", "")}
	if n := serverCount(d.Card, "likeCount"); n > 0 {
		out.LikesText = strconv.Itoa(n)
	}
	for _, r := range d.Routes {
		if r.ID != "season" {
			continue
		}
		out.Playlist.Title = r.Name
		for _, ep := range r.Episodes {
			out.Playlist.Items = append(out.Playlist.Items, yt.Video{ID: ep.ID, Title: ep.Title, DurationSec: ep.DurationSec})
		}
	}
	return out, nil
}
func serverYTCommentToken(id, reply, cursor string) string {
	return url.Values{"id": {id}, "replyId": {reply}, "cursor": {cursor}}.Encode()
}
func (s *serverYT) Comments(ctx context.Context, tok string) (yt.CommentPage, error) {
	q, err := url.ParseQuery(tok)
	if err != nil || q.Get("id") == "" {
		return yt.CommentPage{}, errVideoServerURL
	}
	id, reply := q.Get("id"), q.Get("replyId")
	p, err := s.comments(ctx, id, reply, q.Get("cursor"))
	if err != nil {
		return yt.CommentPage{}, err
	}
	var out yt.CommentPage
	if p.NextCursor != "" {
		out.HasMore = true
		out.Continuation = serverYTCommentToken(id, reply, p.NextCursor)
	}
	if p.Total > 0 {
		out.TotalText = strconv.FormatInt(p.Total, 10)
	}
	for _, v := range p.Items {
		cm := yt.Comment{ID: v.ID, Author: v.Author, Avatar: v.Avatar, Text: v.Text, TimeText: v.TimeText, ReplyCount: int(v.ReplyCount), Pinned: v.Pinned}
		if v.LikeCount > 0 {
			cm.Likes = strconv.FormatInt(v.LikeCount, 10)
		}
		if v.ReplyCount > 0 && reply == "" {
			cm.ReplyToken = serverYTCommentToken(id, v.ID, "")
		}
		out.Items = append(out.Items, cm)
	}
	return out, nil
}
func (s *serverYT) FetchSubtitles(ctx context.Context, tr yt.SubtitleTrack) ([]yt.SubtitleCue, error) {
	cs, err := s.captions(ctx, tr.BaseURL)
	if err != nil {
		return nil, err
	}
	cues := make([]yt.SubtitleCue, len(cs))
	for i, c := range cs {
		cues[i] = yt.SubtitleCue{Start: c.Start, End: c.End, Text: c.Text}
	}
	return cues, nil
}
func (s *serverYT) SetLiked(ctx context.Context, id string, on bool) error {
	return s.interact(ctx, id, "", "like", on)
}
func (s *serverYT) SetSubscribed(ctx context.Context, id string, on bool) error {
	return s.interact(ctx, id, id, "follow", on)
}
func (s *serverYT) AddToWatchLater(ctx context.Context, id string) error {
	return s.interact(ctx, id, "", "collect", true)
}
func (s *serverYT) CurrentAccount() yt.Account { return yt.Account{Name: s.account().Account} }
func (s *serverYT) Account(ctx context.Context) (yt.Account, error) {
	a, err := s.status(ctx)
	if err != nil {
		return yt.Account{}, err
	}
	if !a.SignedIn {
		return yt.Account{}, yt.ErrNeedLogin
	}
	return yt.Account{Name: firstNonEmptyStr(a.Account, "YouTube")}, nil
}
func (s *serverYT) Image(ctx context.Context, raw string) ([]byte, error) { return s.image(ctx, raw) }
func (s *serverYT) MediaHeaders() map[string]string                       { return nil }
func (s *serverYT) FillOwners(context.Context, []yt.Video)                {}
func (s *serverYT) SetSigning(string, int)                                {}
func (s *serverYT) FastWatchReady() bool                                  { return false }

// These local-only paths must never fall back to the desktop's Google account.
func (s *serverYT) Watch(context.Context, string) (*yt.WatchSession, error) {
	return nil, errVideoServerOnly
}
func (s *serverYT) HomeSigning(context.Context) (yt.PageSigning, error) {
	return yt.PageSigning{}, errVideoServerOnly
}
func (s *serverYT) TranslateSubtitles(context.Context, []yt.SubtitleCue, string) ([]yt.SubtitleCue, error) {
	return nil, errVideoServerOnly
}
func (s *serverYT) StartDeviceLogin(context.Context) (yt.DeviceAuthCode, error) {
	return yt.DeviceAuthCode{}, errVideoServerOnly
}
func (s *serverYT) PollDeviceLogin(context.Context, string) (yt.DeviceAuthPollResult, error) {
	return yt.DeviceAuthPollResult{}, errVideoServerOnly
}
func (s *serverYT) FetchText(context.Context, string) (string, error) { return "", errVideoServerOnly }
func (s *serverYT) WaaCreate(context.Context) (*yt.BotGuardChallenge, error) {
	return nil, errVideoServerOnly
}
func (s *serverYT) WaaGenerateIT(context.Context, string, string) (string, int, error) {
	return "", 0, errVideoServerOnly
}

func (p *serverVideoSession) youtubeWatch() *yt.WatchSession {
	v := yt.Video{ID: p.ID, Title: p.Title, Author: p.Author, ChannelID: p.AuthorID, AuthorAvatar: p.AuthorAvatar, Cover: p.Cover, DurationSec: p.DurationSec, IsLive: p.IsLive, IsShort: p.IsVertical}
	det := yt.VideoDetail{Video: v, FullDescription: p.Description, Liked: p.Actions.Liked, Subscribed: p.Actions.Followed}
	for _, ch := range p.Chapters {
		det.Chapters = append(det.Chapters, yt.Chapter{Title: ch.Title, StartSec: ch.StartSec})
	}
	ws := &yt.WatchSession{VideoID: p.ID, Detail: det, DetailPending: true, IsLive: p.IsLive, HLSManifestURL: p.StreamURL}
	for _, sub := range p.Subtitles {
		if strings.HasPrefix(sub.URL, "/api/v1/subtitle?") {
			ws.Subtitles = append(ws.Subtitles, yt.SubtitleTrack{Name: sub.Label, Lang: sub.Lang, BaseURL: sub.URL})
		}
	}
	return ws
}
func (p *serverVideoSession) youtubeChoices() (heights []int, tracks []yt.AudioTrack, height int, track string) {
	for _, q := range p.Qualities {
		n, _ := strconv.Atoi(strings.TrimSuffix(q.ID, "p"))
		if n > 0 {
			heights = append(heights, n)
			if q.Active {
				height = n
			}
		}
	}
	for _, q := range p.AudioTracks {
		if q.Active {
			track = q.ID
		}
		tracks = append(tracks, yt.AudioTrack{ID: q.ID, Name: q.Label, IsDefault: q.Active})
	}
	return
}
