package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"douyin/internal/hub"
	"douyin/internal/media"
	"douyin/internal/netproxy"
	"douyin/internal/yt"
)

func init() { constructors[ModeYouTube] = newYTMode }

// newYTService builds the YouTube client; tests swap in a fake.
var newYTService = func(cfg yt.Config) yt.Service { return yt.New(cfg) }

// ytAccounts and ytWatchLater are what MyYouTube uses of *yt.Client beyond
// yt.Service, whose other implementations (the desktop's fakes) lack them.
type ytAccounts interface {
	Accounts() []yt.SavedAccount
	SwitchAccount(id string) error
	RemoveAccount(id string) error
}

type ytWatchLater interface {
	RemoveFromWatchLater(ctx context.Context, videoID string) error
}

const ytTimeout = 25 * time.Second

// ytMode is MyYouTube: yt's InnerTube client, signing through ytSigner.
type ytMode struct {
	base
	e    *env
	svc  yt.Service
	sign *ytSigner

	allowAV1, preferH264 bool

	mu       sync.Mutex
	devCodes map[string]string // QR session → device code
	comments map[string]string // video → its comments' first token
	replies  map[string]string // comment ID → its replies' first token
}

func newYTMode(e *env) (adapter, error) {
	av1 := media.SupportsAV1Hardware()
	cfg := yt.Config{
		ProfileDir: e.profileDir, // where a companion's youtube-session.json lands
		ProxyURL:   strings.TrimSpace(e.settings.Get().ProxyURL),
		AllowAV1:   av1,
		PreferH264: !av1,
	}
	svc := newYTService(cfg)
	return &ytMode{
		e: e, svc: svc, sign: newYTSigner(e, svc),
		allowAV1: av1, preferH264: !av1,
		devCodes: map[string]string{}, comments: map[string]string{}, replies: map[string]string{},
	}, nil
}

func (m *ytMode) Info(context.Context) ModeInfo {
	return ModeInfo{Ready: true, SignedIn: m.svc.HasSession(), NeedsProxy: noOverseasProxy(m.e)}
}

// noOverseasProxy tells whether neither the settings nor the system give a
// proxy, which YouTube and TikTok need from China.
func noOverseasProxy(e *env) bool {
	if e.bridge.localBrowser("youtube") {
		// The self-hosted Web build uses the server's own Internet connection.
		return false
	}
	return strings.TrimSpace(e.settings.Get().ProxyURL) == "" && netproxy.System("https") == nil
}

// overseasErr is err as the TV should hear it: a site out of reach with no
// proxy set asks for one.
func overseasErr(e *env, site string, err error) error {
	if err == nil {
		return nil
	}
	var ce *Error
	if errors.As(err, &ce) {
		return err
	}
	if e.bridge.localBrowser("youtube") && isNetFailure(err) {
		return ErrUpstream(fmt.Errorf("%s 暂时无法连接，请检查服务器网络后重试", site))
	}
	if isNetFailure(err) && noOverseasProxy(e) {
		return ErrNeedProxy(site + " 连不上：请在设置里填写海外代理，或在电视系统里打开代理")
	}
	return err
}

// isNetFailure tells a connection that failed (refused, reset, DNS, timed
// out) from a site that answered.
func isNetFailure(err error) bool {
	if errors.Is(err, context.Canceled) {
		return false
	}
	var op *net.OpError
	var dns *net.DNSError
	var ne net.Error
	return errors.As(err, &op) || errors.As(err, &dns) || errors.Is(err, io.ErrUnexpectedEOF) ||
		(errors.As(err, &ne) && ne.Timeout())
}

func (m *ytMode) err(err error) error {
	if errors.Is(err, media.ErrSABRRejected) {
		return &Error{Status: http.StatusForbidden, Code: "youtube_verification", Action: ActionNone,
			Message: "YouTube 拒绝了本次播放请求，请在官网确认账号和视频的可用性。"}
	}
	if errors.Is(err, yt.ErrNeedLogin) {
		return ErrNeedLogin("请先登录 YouTube 账号")
	}
	return overseasErr(m.e, "YouTube", err)
}

var ytChannels = []ChannelTab{
	{ID: "home", Title: "首页", Kind: "grid"},
	{ID: "subs", Title: "订阅", Kind: "grid"},
	{ID: "music", Title: "音乐", Kind: "grid"},
	{ID: "news", Title: "新闻", Kind: "grid"},
	{ID: "courses", Title: "课程", Kind: "grid"},
	{ID: "sports", Title: "体育", Kind: "grid"},
	{ID: "live", Title: "直播", Kind: "live"},
	{ID: "library", Title: "媒体库", Kind: "mine"},
}

// ytTopics maps a topic channel to its YouTube channel (yt.ExploreChannels).
var ytTopics = map[string]string{
	"music": yt.ExploreChannels[0].ID, "news": yt.ExploreChannels[1].ID,
	"courses": yt.ExploreChannels[2].ID, "sports": yt.ExploreChannels[3].ID,
	"live": yt.LiveChannelID,
}

// ytLibrary is 媒体库's shelves, each a library feed.
var ytLibrary = []struct{ id, title string }{
	{yt.BrowseHistory, "观看记录"}, {yt.BrowseWatchLater, "稍后观看"}, {yt.BrowseLiked, "赞过的视频"},
}

func (m *ytMode) Channels(context.Context) ([]ChannelTab, error) { return ytChannels, nil }

func (m *ytMode) Feed(ctx context.Context, q FeedQuery) (FeedPage, error) {
	ctx, cancel := context.WithTimeout(ctx, ytTimeout)
	defer cancel()
	var fetch func(context.Context, string) (yt.FeedPage, error)
	switch ch := q.Channel; ch {
	case "", "home":
		fetch = m.svc.Home
	case "subs":
		if !m.svc.HasSession() {
			return FeedPage{}, ErrNeedLogin("登录 YouTube 后查看订阅")
		}
		fetch = m.svc.Subscriptions
	case "library":
		return m.library(ctx, q.Cursor)
	default:
		if id, ok := strings.CutPrefix(ch, "author:"); ok {
			return m.authorFeed(ctx, strings.TrimSpace(id), q.Cursor)
		}
		id, ok := ytTopics[ch]
		if !ok {
			return FeedPage{}, errNotFound("YouTube 没有这个频道：" + ch)
		}
		fetch = func(ctx context.Context, cont string) (yt.FeedPage, error) { return m.svc.TopicFeed(ctx, id, cont) }
	}
	p, err := fetch(ctx, q.Cursor)
	if err != nil {
		return FeedPage{}, m.err(err)
	}
	return FeedPage{Items: m.cards(p.Items), NextCursor: p.Continuation, HasMore: p.Continuation != ""}, nil
}

// authorFeed is a channel's videos, with the channel as the first page's hero.
func (m *ytMode) authorFeed(ctx context.Context, channelID, cursor string) (FeedPage, error) {
	if channelID == "" {
		return FeedPage{}, errBadRequest("缺少作者 ID")
	}
	ch, err := m.svc.Channel(ctx, channelID, cursor)
	if err != nil {
		return FeedPage{}, m.err(err)
	}
	out := FeedPage{Items: m.cards(ch.Videos), NextCursor: ch.Continuation, HasMore: ch.Continuation != ""}
	if cursor == "" {
		id := firstNonEmptyString(ch.ID, channelID)
		extra := creatorExtra(ch.Subscribed, m.svc.HasSession(), ch.Description, ch.SubCountText, 0, 0)
		extra["handle"] = ch.Handle
		out.Hero = authorHero(m.e, ModeYouTube, id, ch.Name, ch.Avatar, joinNonEmpty(" · ", ch.Handle, ch.SubCountText), extra)
	}
	return out, nil
}

// library is 媒体库: its three shelves, or with a shelf's cursor
// ("<browseID>|<continuation>") the next page of that shelf.
func (m *ytMode) library(ctx context.Context, cursor string) (FeedPage, error) {
	if !m.svc.HasSession() {
		return FeedPage{}, ErrNeedLogin("登录 YouTube 后查看媒体库")
	}
	if bid, cont, ok := strings.Cut(cursor, "|"); ok {
		p, err := m.svc.LibraryFeed(ctx, bid, cont)
		if err != nil {
			return FeedPage{}, m.err(err)
		}
		next := ""
		if p.Continuation != "" {
			next = bid + "|" + p.Continuation
		}
		return FeedPage{Items: m.cards(p.Items), NextCursor: next, HasMore: next != ""}, nil
	}
	shelves := make([]Shelf, len(ytLibrary))
	errs := make([]error, len(ytLibrary))
	var wg sync.WaitGroup
	for i, l := range ytLibrary {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p, err := m.svc.LibraryFeed(ctx, l.id, "")
			errs[i] = err
			sh := Shelf{ID: l.id, Title: l.title, Aspect: Aspect16x9, Items: m.cards(p.Items)}
			if p.Continuation != "" {
				sh.HasMore, sh.Cursor = true, l.id+"|"+p.Continuation
			}
			shelves[i] = sh
		}()
	}
	wg.Wait()
	out := FeedPage{Items: []MediaCard{}}
	for i, sh := range shelves {
		if errs[i] == nil {
			out.Shelves = append(out.Shelves, sh)
		}
	}
	if len(out.Shelves) == 0 {
		return FeedPage{}, m.err(errs[0])
	}
	return out, nil
}

func (m *ytMode) cards(vs []yt.Video) []MediaCard {
	out := make([]MediaCard, 0, len(vs))
	for _, v := range vs {
		if v.ID != "" {
			out = append(out, m.card(v))
		}
	}
	return out
}

func (m *ytMode) imageURL(raw string) string {
	if raw == "" || m.e == nil {
		return raw
	}
	return m.e.ImageURL(ModeYouTube, raw)
}

func (m *ytMode) card(v yt.Video) MediaCard {
	extra := map[string]any{}
	if v.AuthorAvatar != "" {
		extra["authorAvatar"] = m.imageURL(v.AuthorAvatar)
	}
	if v.ViewText != "" {
		extra["viewCount"] = v.ViewText
	}
	if v.PublishText != "" {
		extra["pubTime"] = v.PublishText
	}
	c := MediaCard{
		Source: ModeYouTube, ID: v.ID, Title: v.Title, Author: v.Author, AuthorID: v.ChannelID,
		Subtitle: joinNonEmpty(" · ", v.ViewText, v.PublishText),
		Cover:    m.imageURL(v.Cover), CoverFormat: "auto", Aspect: Aspect16x9,
		Badge: v.DurationText, DurationSec: v.DurationSec, IsLive: v.IsLive, IsVertical: v.IsShort,
		Extra: extra,
	}
	if v.IsLive {
		c.Badge = "直播"
	}
	if v.IsShort {
		c.Aspect = Aspect9x16
	}
	return c
}

func joinNonEmpty(sep string, parts ...string) string {
	var out []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, sep)
}

func (m *ytMode) Detail(ctx context.Context, q DetailQuery) (Detail, error) {
	ctx, cancel := context.WithTimeout(ctx, ytTimeout)
	defer cancel()
	chID, _ := q.Extra["channelId"].(string)
	d, err := m.svc.WatchDetail(ctx, q.ID, chID, true)
	if err != nil {
		return Detail{}, m.err(err)
	}
	if d.ID == "" {
		d.ID = q.ID
	}
	m.noteComments(d.ID, d.CommentsToken)
	card := m.card(d.Video)
	if d.SubCountText != "" {
		card.Extra["authorFans"] = d.SubCountText
	}
	if likes := parseCountText(d.LikesText); likes > 0 {
		card.Extra["likeCount"] = likes
	}
	signed := m.svc.HasSession()
	var tags []string
	for _, ch := range d.Chapters {
		tags = append(tags, ch.Title)
	}
	routes := []Route{{ID: "route-0", Name: "YouTube", Episodes: []Episode{{
		ID: d.ID, Title: d.Title, DurationSec: d.DurationSec, Extra: map[string]any{},
	}}}}
	if len(d.Playlist.Items) > 1 {
		plEps := make([]Episode, 0, len(d.Playlist.Items))
		for i, item := range d.Playlist.Items {
			plEps = append(plEps, Episode{
				Index: i, ID: item.ID, Title: adaptFirst(item.Title, fmt.Sprintf("第%d集", i+1)),
				DurationSec: item.DurationSec, Extra: map[string]any{},
			})
		}
		plTitle := adaptFirst(d.Playlist.Title, "播放列表")
		card.Extra["seasonTitle"] = plTitle
		routes = append(routes, Route{ID: "season", Name: "合集·" + plTitle, Episodes: plEps})
	}
	return Detail{
		Card: card, Description: d.FullDescription, Tags: tags, Year: d.PublishText,
		Routes:     routes,
		Related:    m.cards(d.Related),
		CanCollect: signed, CanFollow: signed && d.ChannelID != "", Followed: d.Subscribed,
	}, nil
}

func (m *ytMode) noteComments(id, token string) {
	if token == "" {
		return
	}
	m.mu.Lock()
	if m.comments == nil {
		m.comments = map[string]string{}
	}
	if len(m.comments) > 200 {
		clear(m.comments)
	}
	m.comments[id] = token
	m.mu.Unlock()
}

func (m *ytMode) noteReplyToken(commentID, token string) {
	if commentID == "" || token == "" {
		return
	}
	m.mu.Lock()
	if m.replies == nil {
		m.replies = map[string]string{}
	}
	if len(m.replies) > 500 {
		clear(m.replies)
	}
	m.replies[commentID] = token
	m.mu.Unlock()
}

func (m *ytMode) Comments(ctx context.Context, id, cursor string) (CommentPage, error) {
	ctx, cancel := context.WithTimeout(ctx, ytTimeout)
	defer cancel()
	token := cursor
	if token == "" {
		m.mu.Lock()
		token = m.comments[id]
		m.mu.Unlock()
		if token == "" {
			d, err := m.svc.WatchDetail(ctx, id, "", true)
			if err != nil {
				return CommentPage{}, m.err(err)
			}
			token = d.CommentsToken
			m.noteComments(id, token)
		}
		if token == "" {
			return CommentPage{Items: []Comment{}}, nil
		}
	}
	p, err := m.svc.Comments(ctx, token)
	if err != nil {
		return CommentPage{}, m.err(err)
	}
	out := CommentPage{
		Items:      make([]Comment, 0, len(p.Items)),
		Total:      parseCountText(p.TotalText),
		NextCursor: p.Continuation,
		HasMore:    p.Continuation != "",
	}
	for _, c := range p.Items {
		m.noteReplyToken(c.ID, c.ReplyToken)
		out.Items = append(out.Items, Comment{
			ID: c.ID, Author: c.Author, Avatar: m.imageURL(c.Avatar), Text: c.Text,
			TimeText: c.TimeText, LikeCount: parseCountText(c.Likes), ReplyCount: int64(c.ReplyCount),
			Pinned: c.Pinned,
		})
	}
	return out, nil
}

func (m *ytMode) CommentReplies(ctx context.Context, _, replyID, cursor string) (CommentPage, error) {
	replyID = strings.TrimSpace(replyID)
	if replyID == "" {
		return CommentPage{}, errBadRequest("缺少 replyId")
	}
	token := strings.TrimSpace(cursor)
	if token == "" {
		m.mu.Lock()
		token = m.replies[replyID]
		m.mu.Unlock()
		if token == "" {
			return CommentPage{Items: []Comment{}}, nil
		}
	}
	ctx, cancel := context.WithTimeout(ctx, ytTimeout)
	defer cancel()
	p, err := m.svc.Comments(ctx, token)
	if err != nil {
		return CommentPage{}, m.err(err)
	}
	out := CommentPage{
		Items:      make([]Comment, 0, len(p.Items)),
		NextCursor: p.Continuation,
		HasMore:    p.Continuation != "",
	}
	for _, c := range p.Items {
		out.Items = append(out.Items, Comment{
			ID: c.ID, Author: c.Author, Avatar: m.imageURL(c.Avatar), Text: c.Text,
			TimeText: c.TimeText, LikeCount: parseCountText(c.Likes), ReplyCount: int64(c.ReplyCount),
		})
	}
	return out, nil
}

// parseCountText reads a count as sites print it: 1234, 1.2K, 3.4M, 1.2万.
func parseCountText(s string) int64 {
	s = strings.ReplaceAll(strings.TrimSpace(s), ",", "")
	mult := 1.0
	for suf, f := range map[string]float64{"K": 1e3, "k": 1e3, "M": 1e6, "B": 1e9, "万": 1e4, "亿": 1e8} {
		if strings.HasSuffix(s, suf) {
			s, mult = strings.TrimSuffix(s, suf), f
			break
		}
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0
	}
	return int64(f * mult)
}

func (m *ytMode) Search(ctx context.Context, q, cursor string) (SearchSection, error) {
	ctx, cancel := context.WithTimeout(ctx, ytTimeout)
	defer cancel()
	var lead []MediaCard
	// A pasted link opens its video first.
	if id := yt.ExtractVideoID(q); id != "" && cursor == "" && strings.Contains(q, "youtu") {
		if d, err := m.svc.WatchDetail(ctx, id, "", true); err == nil {
			if d.ID == "" {
				d.ID = id
			}
			lead = append(lead, m.card(d.Video))
		}
	}
	p, err := m.svc.Search(ctx, q, cursor)
	if err != nil {
		if len(lead) > 0 {
			return SearchSection{Items: lead}, nil
		}
		return SearchSection{}, m.err(err)
	}
	return SearchSection{Items: append(lead, m.cards(p.Items)...), NextCursor: p.Continuation}, nil
}

func (m *ytMode) Suggest(ctx context.Context, q string) ([]string, error) {
	return m.svc.Suggest(ctx, q)
}

func (m *ytMode) Image(ctx context.Context, raw string) ([]byte, string, bool, error) {
	b, err := m.svc.Image(ctx, raw)
	if err != nil {
		return nil, "", false, m.err(err)
	}
	return b, "", true, nil
}

func (m *ytMode) Play(ctx context.Context, scope *PlayScope, req PlayRequest) (PlaySession, error) {
	id := yt.ExtractVideoID(req.ID)
	if id == "" {
		id = req.ID
	}
	wctx, cancel := context.WithTimeout(ctx, ytTimeout)
	ws, err := m.svc.Watch(wctx, id)
	cancel()
	if err != nil {
		return PlaySession{}, m.err(err)
	}
	if ws.VideoID == "" {
		ws.VideoID = id
	}
	if ws.PlayabilityErr != "" {
		if ws.NeedSignIn {
			reason := strings.ToLower(ws.PlayabilityErr)
			if strings.Contains(reason, "bot") || strings.Contains(reason, "机器人") || strings.Contains(reason, "機器人") {
				if m.e.bridge.localBrowser("youtube") {
					return PlaySession{}, &Error{Status: http.StatusForbidden, Code: "youtube_verification", Action: ActionNone,
						Message: "YouTube 要求验证服务器的网络，暂时无法播放。请在官网确认账号状态。"}
				}
				return PlaySession{}, &Error{Status: http.StatusForbidden, Code: "youtube_verification", Action: ActionProxy,
					Message: "YouTube 要求验证当前网络。请换一个代理节点后重试，重复扫码登录无法完成此验证。"}
			}
			if m.svc.HasSession() {
				return PlaySession{}, ErrUnsupported("YouTube 网页播放器限制了此视频：" + ws.PlayabilityErr)
			}
			return PlaySession{}, ErrNeedLogin("YouTube 提示：" + ws.PlayabilityErr)
		}
		return PlaySession{}, ErrUnsupported("YouTube 提示：" + ws.PlayabilityErr)
	}
	d := ws.Detail
	m.noteComments(id, d.CommentsToken)
	signed := m.svc.HasSession()
	s := PlaySession{
		ID: id, Title: d.Title, Author: d.Author, AuthorID: d.ChannelID,
		AuthorAvatar: m.imageURL(d.AuthorAvatar), Cover: m.imageURL(d.Cover),
		IsLive: ws.IsLive, IsVertical: d.IsShort, AspectRatio: 16.0 / 9, DurationSec: d.DurationSec,
		Subtitle: joinNonEmpty(" · ", d.ViewText, d.PublishText),
		Actions: PlayActions{
			CanLike: signed, Liked: d.Liked, CanCollect: signed, CanFollow: signed && d.ChannelID != "",
			Followed: d.Subscribed, LikeCount: parseCountText(d.LikesText),
		},
		Qualities: []Quality{}, Routes: []RouteRef{}, Episodes: []Episode{}, Subtitles: []Subtitle{},
	}
	if !ws.IsLive {
		for i, ch := range d.Chapters {
			end := d.DurationSec
			if i+1 < len(d.Chapters) {
				end = d.Chapters[i+1].StartSec
			}
			s.Chapters = append(s.Chapters, Chapter{Title: ch.Title, StartSec: ch.StartSec, EndSec: end})
		}
	}
	s.setVolumeGain(ws.Loudness)
	opts := media.StreamOptions{Headers: m.svc.MediaHeaders(), Client: m.svc.MediaClient(), Loudness: ws.Loudness}
	if ws.IsLive && ws.HLSManifestURL != "" {
		u, err := scope.Stream(ctx, ws.HLSManifestURL, opts, false)
		if err != nil {
			return PlaySession{}, m.err(err)
		}
		s.StreamURL, s.StreamType = u, "hls"
		return s, nil
	}
	if ws.ServerABRURL == "" || len(ws.UstreamerConfig) == 0 {
		return PlaySession{}, ErrUnsupported("没拿到 YouTube 的播放流（可能是受 DRM 保护或受限的视频）")
	}
	vf, af, choices := m.playbackFormats(ws.Formats, req, m.e.settings.Get().YouTubeQuality)
	if vf == nil {
		return PlaySession{}, ErrUnsupported("这个视频没有电视能硬解的画质")
	}
	solved, po, err := m.sign.prepare(ctx, ws)
	if err != nil {
		return PlaySession{}, m.err(err)
	}
	opts.SABR = m.sabrSource(ws, vf, af, solved, po)
	u, err := scope.Stream(ctx, "", opts, !ws.IsLive)
	if err != nil {
		return PlaySession{}, m.err(err)
	}
	s.StreamURL, s.StreamType = u, "hls"
	if vf.Width > 0 && vf.Height > 0 {
		s.AspectRatio = float64(vf.Width) / float64(vf.Height)
		s.IsVertical = vf.Height > vf.Width
	}
	s.Qualities = choices
	s.AudioTracks = ytAudioTracks(ws.Formats, af)
	s.Subtitles = m.subtitles(scope, ws.Subtitles)
	return s, nil
}

// playbackFormats keeps the menu independent of the selected track. The web
// player can offer high-resolution AV1 while a browser starts in AVC. Only
// an explicit selection above 1080p opts that client into AV1 decoding.
func (m *ytMode) playbackFormats(formats []yt.Format, req PlayRequest, preferred int) (*yt.Format, *yt.Format, []Quality) {
	wantH := ytWantHeight(req.Quality, preferred)
	allowAV1 := m.allowAV1 && wantH > 1080
	if ytWebAV1 {
		allowAV1 = ytWantHeight(req.Quality, 0) > 1080
		// Avoid offering AV1-only low resolutions the client cannot select.
		formats = slices.DeleteFunc(slices.Clone(formats), func(f yt.Format) bool {
			return f.IsVideo && f.Res() <= 1080 && strings.Contains(strings.ToLower(f.Codecs+" "+f.MimeType), "av01")
		})
	}
	vf, af := yt.PickFormatsWithAudio(formats, wantH, req.AudioTrack, m.preferH264, allowAV1)
	if vf == nil {
		return nil, nil, nil
	}
	var choices []Quality
	for _, h := range yt.AvailableHeights(formats, m.allowAV1 || ytWebAV1) {
		choices = append(choices, Quality{ID: strconv.Itoa(h), Label: yt.QualityLabel(h, 0), Active: h == vf.Res()})
	}
	return vf, af, choices
}

// ytWantHeight is the height to play: the one picked in the player, else
// the default from the settings (0, 自动, for neither).
func ytWantHeight(picked string, preferred int) int {
	if h, err := strconv.Atoi(strings.TrimSuffix(strings.ToLower(picked), "p")); err == nil && h > 0 {
		return h
	}
	return preferred
}

// ytAudioTracks are a dubbed video's languages, the original first and
// named so, with playing the one picked; nil for a video with one.
func ytAudioTracks(formats []yt.Format, playing *yt.Format) []Quality {
	tracks := yt.AvailableAudioTracks(formats)
	if len(tracks) < 2 {
		return nil
	}
	out := make([]Quality, len(tracks))
	for i, tr := range tracks {
		label := tr.Name
		if low := strings.ToLower(label); tr.IsOriginal && !strings.Contains(low, "original") && !strings.Contains(label, "原声") {
			label += "（原声）"
		}
		out[i] = Quality{ID: tr.ID, Label: label, Active: playing != nil && playing.AudioTrackID == tr.ID}
	}
	return out
}

// sabrSource is ws's SABR stream in the formats picked, signed as prepare
// signed it, its later signing (a fresh poToken, a redirect's n, a reload)
// through the same chooser.
func (m *ytMode) sabrSource(ws *yt.WatchSession, vf, af *yt.Format, solved string, po []byte) *media.SABRSource {
	var mu sync.Mutex
	jsURL := ws.PlayerJSURL
	src := &media.SABRSource{
		VideoID: ws.VideoID, StreamingURL: solved, UstreamerConfig: ws.UstreamerConfig, PoToken: po,
		ClientNameID: 1, ClientVersion: ws.ClientVersion, Video: ytSABRTrack(*vf),
		Duration: time.Duration(ws.Detail.DurationSec) * time.Second, Live: ws.IsLive,
		OnMintPo: func(ctx context.Context) ([]byte, error) { return m.sign.mintPo(ctx, ws.VideoID) },
		OnSolveN: func(ctx context.Context, origN string) (string, error) {
			mu.Lock()
			js := jsURL
			mu.Unlock()
			return m.sign.solveN(ctx, js, origN)
		},
		OnReload: func(ctx context.Context, _ string) (media.SABRReloadResult, error) {
			nws, err := m.svc.Watch(ctx, ws.VideoID)
			if err != nil {
				return media.SABRReloadResult{}, err
			}
			if nws.VideoID == "" {
				nws.VideoID = ws.VideoID
			}
			nu, np, err := m.sign.prepare(ctx, nws)
			if err != nil {
				return media.SABRReloadResult{}, err
			}
			if nws.PlayerJSURL != "" {
				mu.Lock()
				jsURL = nws.PlayerJSURL
				mu.Unlock()
			}
			return media.SABRReloadResult{StreamingURL: nu, UstreamerConfig: nws.UstreamerConfig, PoToken: np}, nil
		},
	}
	if af != nil {
		at := ytSABRTrack(*af)
		src.Audio = &at
	}
	return src
}

func ytSABRTrack(f yt.Format) media.SABRTrack {
	return media.SABRTrack{
		Itag: f.Itag, LastModified: f.LastModified, Xtags: f.Xtags, MimeType: f.MimeType, Codecs: f.Codecs,
		Width: f.Width, Height: f.Height, FPS: f.FPS, Bitrate: f.Bitrate, AudioChannels: f.AudioChannels,
		AudioTrackID: f.AudioTrackID, IsHDR: f.IsHDR, IsDRC: f.IsDRC,
	}
}

func isChineseLang(lang string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(lang)), "zh")
}

// subtitles registers every caption track, and before them 中英双语: the
// best track (a human Chinese one, else English, else any) with its
// Chinese translation over it, unless it is Chinese already.
func (m *ytMode) subtitles(scope *PlayScope, tracks []yt.SubtitleTrack) []Subtitle {
	out := []Subtitle{}
	if len(tracks) == 0 {
		return out
	}
	cues := make([]func(context.Context) ([]yt.SubtitleCue, error), len(tracks))
	for i, tr := range tracks {
		var mu sync.Mutex
		var got []yt.SubtitleCue // kept once fetched: the plain and the bilingual track share it
		cues[i] = func(ctx context.Context) ([]yt.SubtitleCue, error) {
			mu.Lock()
			defer mu.Unlock()
			if got != nil {
				return got, nil
			}
			cs, err := m.svc.FetchSubtitles(ctx, tr)
			if err == nil {
				got = cs
			}
			return cs, err
		}
	}
	best := ytPickTrack(tracks)
	if tr := tracks[best]; !isChineseLang(tr.Lang) {
		fetch := cues[best]
		bi := Subtitle{ID: "zh-bilingual", Label: "中英双语", Lang: "zh-Hans", Format: "vtt", Bilingual: true}
		bi.URL = scope.Subtitle("vtt", func(ctx context.Context) (string, error) {
			cs, err := fetch(ctx)
			if err != nil {
				return "", m.err(err)
			}
			tcs, err := m.svc.TranslateSubtitles(ctx, cs, "zh-CN")
			if err != nil || len(tcs) != len(cs) {
				return ytVTT(cs, nil), nil // the original rather than nothing
			}
			return ytVTT(cs, tcs), nil
		})
		out = append(out, bi)
	}
	for i, tr := range tracks {
		label := tr.Name
		if label == "" {
			label = tr.Lang
		}
		if tr.Auto && !strings.Contains(label, "自动") {
			label += "（自动生成）"
		}
		fetch := cues[i]
		out = append(out, Subtitle{
			ID: "yt-" + strconv.Itoa(i), Label: label, Lang: tr.Lang, Format: "vtt",
			URL: scope.Subtitle("vtt", func(ctx context.Context) (string, error) {
				cs, err := fetch(ctx)
				if err != nil {
					return "", m.err(err)
				}
				return ytVTT(cs, nil), nil
			}),
		})
	}
	return out
}

// ytPickTrack is the track to translate, as the desktop picks it.
func ytPickTrack(tracks []yt.SubtitleTrack) int {
	for _, want := range []func(yt.SubtitleTrack) bool{
		func(t yt.SubtitleTrack) bool { return !t.Auto && isChineseLang(t.Lang) },
		func(t yt.SubtitleTrack) bool { return !t.Auto && strings.HasPrefix(strings.ToLower(t.Lang), "en") },
		func(t yt.SubtitleTrack) bool { return !t.Auto },
	} {
		for i, t := range tracks {
			if want(t) {
				return i
			}
		}
	}
	return 0
}

// ytVTT writes cues as WebVTT; with translated (aligned with cues) each cue
// shows its translation over the original.
func ytVTT(cues, translated []yt.SubtitleCue) string {
	var b strings.Builder
	b.WriteString("WEBVTT\n\n")
	for i, c := range cues {
		text := strings.TrimSpace(c.Text)
		if translated != nil {
			if t := strings.TrimSpace(translated[i].Translated); t != "" && t != text {
				text = t + "\n" + text
			}
		}
		if text == "" {
			continue
		}
		fmt.Fprintf(&b, "%s --> %s\n%s\n\n", vttStamp(c.Start), vttStamp(c.End), text)
	}
	return b.String()
}

func vttStamp(d time.Duration) string {
	ms := d.Milliseconds()
	return fmt.Sprintf("%02d:%02d:%02d.%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}

func (m *ytMode) Interact(ctx context.Context, in Interaction) (PlayActions, error) {
	if !m.svc.HasSession() {
		return PlayActions{}, ErrNeedLogin("登录 YouTube 后才能点赞、订阅")
	}
	ctx, cancel := context.WithTimeout(ctx, ytTimeout)
	defer cancel()
	act := PlayActions{CanLike: true, CanCollect: true, CanFollow: true}
	var err error
	switch in.Action {
	case "like":
		err = m.svc.SetLiked(ctx, in.ID, in.On)
		act.Liked = in.On
	case "follow":
		ch := in.AuthorID
		if ch == "" {
			d, derr := m.svc.WatchDetail(ctx, in.ID, "", false)
			if derr != nil {
				return PlayActions{}, m.err(derr)
			}
			ch = d.ChannelID
		}
		if ch == "" {
			return PlayActions{}, errBadRequest("缺少频道")
		}
		err = m.svc.SetSubscribed(ctx, ch, in.On)
		act.Followed = in.On
	case "collect": // 稍后观看
		if in.On {
			err = m.svc.AddToWatchLater(ctx, in.ID)
		} else if wl, ok := m.svc.(ytWatchLater); ok {
			err = wl.RemoveFromWatchLater(ctx, in.ID)
		} else {
			return PlayActions{}, ErrUnsupported("YouTube 的稍后观看暂不能移除")
		}
		act.Collected = in.On
	default:
		return PlayActions{}, ErrUnsupported("YouTube 没有这个操作：" + in.Action)
	}
	if err != nil {
		return PlayActions{}, m.err(err)
	}
	return act, nil
}

func (m *ytMode) Auth(context.Context) AuthState {
	_, multi := m.svc.(ytAccounts)
	return AuthState{SignedIn: m.svc.HasSession(), Account: m.svc.CurrentAccount().Name, CanQR: true, MultiAccount: multi}
}

func (m *ytMode) Accounts(context.Context) []SavedAccount {
	acc, ok := m.svc.(ytAccounts)
	if !ok {
		return []SavedAccount{}
	}
	saved := acc.Accounts()
	out := make([]SavedAccount, len(saved))
	for i, a := range saved {
		out[i] = SavedAccount{
			ID: a.ID, Name: adaptFirst(a.Account.Name, a.Account.Handle, "YouTube 账号"), Handle: a.Account.Handle,
			Avatar: m.imageURL(a.Account.Avatar), Active: a.Active,
		}
	}
	return out
}

func (m *ytMode) SwitchAccount(_ context.Context, id string) error {
	return m.changeAccount(id, ytAccounts.SwitchAccount)
}

func (m *ytMode) RemoveAccount(_ context.Context, id string) error {
	return m.changeAccount(id, ytAccounts.RemoveAccount)
}

func (m *ytMode) changeAccount(id string, change func(ytAccounts, string) error) error {
	acc, ok := m.svc.(ytAccounts)
	if !ok {
		return ErrUnsupported("YouTube 暂不支持多账号")
	}
	if !slices.ContainsFunc(acc.Accounts(), func(a yt.SavedAccount) bool { return a.ID == id }) {
		return errNotFound("没有这个已保存的 YouTube 账号")
	}
	return change(acc, id)
}

func (m *ytMode) QRStart(ctx context.Context) (QRStart, error) {
	ctx, cancel := context.WithTimeout(ctx, ytTimeout)
	defer cancel()
	code, err := m.svc.StartDeviceLogin(ctx)
	if err != nil {
		return QRStart{}, m.err(err)
	}
	sid := "yt-" + randHex(8)
	m.mu.Lock()
	m.devCodes = map[string]string{sid: code.DeviceCode} // one login at a time
	m.mu.Unlock()
	return QRStart{
		SessionID: sid, QRURL: code.ActivateURL, UserCode: code.UserCode, VerificationURL: code.VerificationURL,
		ExpiresInSec: code.ExpiresIn, PollIntervalSec: code.Interval,
		Hint: "用手机扫码，或在手机/电脑上打开 " + code.VerificationURL + " 输入代码 " + code.UserCode,
	}, nil
}

func (m *ytMode) QRPoll(ctx context.Context, sid string) (QRPoll, error) {
	m.mu.Lock()
	dc := m.devCodes[sid]
	m.mu.Unlock()
	if dc == "" {
		return QRPoll{Status: QRExpired, Message: "登录已失效，请重新开始"}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, ytTimeout)
	defer cancel()
	r, err := m.svc.PollDeviceLogin(ctx, dc)
	if err != nil {
		return QRPoll{}, m.err(err)
	}
	switch r.Status {
	case yt.DeviceAuthSuccess:
		m.mu.Lock()
		delete(m.devCodes, sid)
		m.mu.Unlock()
		return QRPoll{Status: QRConfirmed, Account: r.Account.Name, Message: r.Message}, nil
	case yt.DeviceAuthSlowDown:
		return QRPoll{Status: QRWaiting, Message: r.Message, SlowDown: true}, nil
	case yt.DeviceAuthExpired:
		return QRPoll{Status: QRExpired, Message: r.Message}, nil
	case yt.DeviceAuthDenied:
		return QRPoll{Status: QRFailed, Message: r.Message}, nil
	}
	return QRPoll{Status: QRWaiting, Message: r.Message}, nil
}

func (m *ytMode) Logout(context.Context) error { return m.svc.Logout() }

func (m *ytMode) Recent(ctx context.Context) ([]hub.Item, error) {
	if !m.svc.HasSession() {
		return nil, nil
	}
	p, err := m.svc.LibraryFeed(ctx, yt.BrowseHistory, "")
	if err != nil {
		return nil, err
	}
	out := make([]hub.Item, 0, len(p.Items))
	for _, v := range p.Items {
		if v.ID != "" {
			out = append(out, hub.Item{
				Source: hubSource(ModeYouTube), ID: v.ID, Title: v.Title, Author: v.Author, Cover: v.Cover,
				Live: v.IsLive, Duration: time.Duration(v.DurationSec) * time.Second,
			})
		}
	}
	return out, nil
}

func (m *ytMode) SetProxy(raw string) error { return m.svc.SetProxy(strings.TrimSpace(raw)) }

func (m *ytMode) Trim() {
	m.mu.Lock()
	clear(m.comments)
	m.mu.Unlock()
}
