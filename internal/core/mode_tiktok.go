package core

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"douyin/internal/dy"
	"douyin/internal/media"
	"douyin/internal/tiktok"
	"douyin/internal/yt"
)

func init() { constructors[ModeTikTok] = newTTMode }

// ttMode is MyTikTok: tiktok's client, every API call signed in the
// broker's page (companion, else the TV's WebView, else ErrNeedCompanion),
// through the overseas proxy.
type ttMode struct {
	base
	e       *env
	c       *tiktok.Client
	testAPI ttAPI
	pages   *cursorPages[dy.Video]
	notes   *cursorPages[dy.Comment]
	people  *cursorPages[dy.User]
	videos  *videoCache

	// Keep writes on the same account while another device imports or logs out.
	authMu         sync.RWMutex
	restoreAccount bool // authMu: a sealed server session was loaded without its in-memory profile
	mu             sync.Mutex
	region         string
	account        AuthState                         // verified profile only, never browser credentials
	fetchVideo     func(id string) (dy.Video, error) // optional override for tests; defaults to m.c.Video
}

// ttAPI is what a creator page and posting ask of tiktok.Client; tests swap
// in a fake.
type ttAPI interface {
	Self() (dy.User, error)
	Profile(secUID string) (dy.User, error)
	Posts(secUID string) dy.Pager[dy.Video]
	SetFollowed(uid, secUID string, on bool) (int, error)
	PublishComment(req dy.PublishCommentReq) (dy.Comment, error)
	SetCommentLiked(videoID, commentID string, reply, on bool) error
}

func (m *ttMode) api() ttAPI {
	if m.testAPI != nil {
		return m.testAPI
	}
	return m.c
}

func newTTMode(e *env) (adapter, error) {
	c, err := tiktok.NewWithWebStore(e.tiktokStore)
	if err != nil {
		return nil, ErrUpstream(fmt.Errorf("TikTok 初始化失败：%w", err))
	}
	c.SetWeb(e.Web("tiktok"))
	if p := strings.TrimSpace(e.settings.Get().ProxyURL); p != "" {
		if err := c.SetProxy(p); err != nil {
			return nil, errBadRequest(err.Error())
		}
	}
	m := &ttMode{e: e, c: c, pages: newCursorPages[dy.Video](), notes: newCursorPages[dy.Comment](), people: newCursorPages[dy.User](), videos: newVideoCache()}
	m.restoreAccount = e.tiktokStore != nil && c.HasSession()
	m.syncRegion()
	return m, nil
}

// syncRegion applies the settings' TikTok region, which may have changed
// since the last call (the settings tell the modes only of the proxy).
func (m *ttMode) syncRegion() {
	r := strings.ToUpper(strings.TrimSpace(m.e.settings.Get().TikTokRegion))
	if r == "" {
		r = "US"
	}
	m.mu.Lock()
	changed := r != m.region
	m.region = r
	m.mu.Unlock()
	if changed {
		m.c.SetRegion(r, ttRegionLang(r))
	}
}

// ttRegionLang is a region's language, as the desktop sets it.
func ttRegionLang(region string) string {
	switch region {
	case "JP":
		return "ja-JP"
	case "KR":
		return "ko-KR"
	case "TW", "HK":
		return "zh-Hant"
	case "SG":
		return "zh-Hans"
	}
	return "en"
}

func (m *ttMode) Info(context.Context) ModeInfo {
	return ModeInfo{Ready: true, SignedIn: m.c.HasSession(), NeedsProxy: noOverseasProxy(m.e)}
}

func (m *ttMode) err(err error) error {
	var ce *Error
	var reply *tiktok.BrowserReplyError
	switch {
	case err == nil || errors.As(err, &ce):
		return err
	case errors.Is(err, tiktok.ErrVerificationBusy):
		return &Error{Status: http.StatusConflict, Code: "tiktok_verifying", Action: ActionNone, Message: tiktok.ErrVerificationBusy.Error()}
	case errors.As(err, &reply) && m.e.bridge.localBrowser("tiktok"):
		return ttBrowserError(reply)
	case errors.Is(err, tiktok.ErrNeedLogin):
		if m.e.bridge.localBrowser("tiktok") {
			return ErrNeedLogin("此内容需要 TikTok 登录")
		}
		return ErrNeedLogin("TikTok 需要登录：请导入 Cookie，或用电脑端「客厅伴侣」同步登录")
	case errors.Is(err, tiktok.ErrEmptyResponse):
		return ErrUpstream(errors.New("TikTok 没有返回内容，请稍后重试。一直这样的话，换一个海外节点或登录 TikTok 再试"))
	case errors.Is(err, tiktok.ErrVerify):
		if m.e.bridge.localBrowser("tiktok") {
			return &Error{Status: http.StatusForbidden, Code: "tiktok_verification", Action: ActionNone,
				Message: "TikTok 要求验证服务器会话，请在本站打开「服务器人工验证」。"}
		}
		return ErrNeedCompanion("TikTok 要求人机验证：请在配对的电脑上打开 MyDouyin 刷一下 TikTok，过了验证再试")
	}
	return overseasErr(m.e, "TikTok", err)
}

// Only disclose fixed observations about this response. Account verification
// uses a separate endpoint and is not evidence that a content read succeeded.
func ttBrowserError(reply *tiktok.BrowserReplyError) *Error {
	out := &Error{Status: http.StatusBadGateway, Code: "tiktok_browser", Action: ActionNone}
	switch {
	case errors.Is(reply, tiktok.ErrVerify):
		out.Status, out.Code = http.StatusForbidden, "tiktok_verification"
		out.Message = "TikTok 要求验证服务器会话，请在本站打开「服务器人工验证」。"
	case reply.Status == http.StatusTooManyRequests:
		out.Code = "tiktok_rate_limited"
		out.Message = "TikTok 暂时限制了请求频率，请稍后再试。"
	case errors.Is(reply, tiktok.ErrEmptyResponse):
		out.Code = "tiktok_empty_response"
		out.Message = "TikTok 返回空响应，未明确要求验证。请稍后重试。"
	case errors.Is(reply, tiktok.ErrHTMLResponse):
		out.Code = "tiktok_html_response"
		out.Message = "TikTok 返回了网页，未收到接口数据。请稍后重试。"
	case errors.Is(reply, tiktok.ErrRegionUnavailable):
		out.Message = tiktok.ErrRegionUnavailable.Error() + "。"
		return out
	case reply.Status == 0:
		out.Message = "服务器浏览器未收到 TikTok 的 HTTP 响应，请检查服务器网络。"
		return out
	default:
		out.Message = "TikTok 请求未成功。"
	}
	observations := []string{fmt.Sprintf("HTTP %d", reply.Status)}
	if reply.PageReady != nil {
		if *reply.PageReady {
			observations = append(observations, "页面已就绪")
		} else {
			observations = append(observations, "页面就绪未确认")
		}
	}
	if reply.SignatureSeen {
		observations = append(observations, "已观察到签名参数")
	} else {
		observations = append(observations, "未观察到签名参数")
	}
	out.Message += "（" + strings.Join(observations, "，") + "）"
	return out
}

// readErr is err, except that a verification asked of this device's own page
// is passed here, as Douyin's is (dyMode.readErr, #1616).
func (m *ttMode) readErr(err error) error {
	if ve, ok := errors.AsType[*tiktok.VerifyError](err); ok && m.e.bridge.Connected() && m.e.companion() == nil {
		return &Error{
			Status:  http.StatusServiceUnavailable,
			Code:    "need_verify",
			Message: "TikTok 要求先完成验证：在本机打开 TikTok 页面完成验证后会自动重试",
			Action:  ActionRetry,
			Verify:  &VerifyChallenge{PageURL: webHome["tiktok"], ProbeURL: ve.URL},
		}
	}
	return m.err(err)
}

var ttChannels = []ChannelTab{
	{ID: "foryou", Title: "For You", Kind: "short_feed"},
	{ID: "following", Title: "关注作品", Kind: "grid"},
	{ID: "following_users", Title: "关注列表", Kind: "grid"},
	{ID: "live", Title: "直播", Kind: "live"},
}

func (m *ttMode) Channels(context.Context) ([]ChannelTab, error) { return ttChannels, nil }

func (m *ttMode) Feed(ctx context.Context, q FeedQuery) (FeedPage, error) {
	m.syncRegion()
	if secUID, ok := strings.CutPrefix(q.Channel, "author:"); ok {
		return m.authorFeed(ctx, strings.TrimSpace(secUID), q.Cursor)
	}
	if tab, ok := strings.CutPrefix(q.Channel, "me:"); ok {
		return m.myFeed(ctx, tab, q.Cursor)
	}
	var start func() dy.Pager[dy.Video]
	switch q.Channel {
	case "", "foryou":
		start = func() dy.Pager[dy.Video] { return m.c.Feed }
	case "following":
		if q.Cursor != "" && !strings.HasPrefix(q.Cursor, "following#") {
			return FeedPage{}, errBadRequest("关注作品分页不匹配，请刷新")
		}
		if err := m.lockFollowing(ctx, q.Cursor); err != nil {
			return FeedPage{}, err
		}
		defer m.authMu.RUnlock()
		start = m.c.FollowFeed
	case "following_users":
		return m.followingUsers(ctx, q.Cursor)
	case "live":
		start = m.c.LiveRooms
	default:
		return FeedPage{}, errNotFound("TikTok 没有这个频道：" + q.Channel)
	}
	vs, next, err := m.pages.page(ctx, q.Channel, q.Cursor, start)
	if err != nil {
		return FeedPage{}, m.readErr(err)
	}
	// Explore may show links while the API has no recommendations. Keep
	// these first-page previews out of videoCache so play resolves Video(id).
	if len(vs) == 0 && q.Cursor == "" && (q.Channel == "" || q.Channel == "foryou") && m.e.bridge.localBrowser("tiktok") {
		previews, err := m.c.PagePreviews(ctx)
		if err != nil {
			return FeedPage{}, m.err(err)
		}
		cards := make([]MediaCard, 0, len(previews))
		for _, preview := range previews {
			cards = append(cards, shortCard(m.e, ModeTikTok, preview))
		}
		return FeedPage{Items: cards}, nil
	}
	skipLive := q.Channel != "live" && m.e.settings.Get().SkipLive
	return FeedPage{Items: shortCards(m.e, ModeTikTok, m.videos, vs, skipLive, false), NextCursor: next, HasMore: next != ""}, nil
}

// lockFollowing keeps both following feeds on the same session. The caller
// releases authMu's read lock on success.
func (m *ttMode) lockFollowing(ctx context.Context, cursor string) error {
	m.authMu.RLock()
	if cursor == "" && m.restoreAccount {
		// A concurrent import, explicit verification or first page may already
		// have checked this session by the time we obtain the write lock.
		m.authMu.RUnlock()
		m.authMu.Lock()
		var err error
		if m.restoreAccount {
			err = m.refreshAccount(ctx, true)
		}
		m.authMu.Unlock()
		if err != nil {
			return err
		}
		m.authMu.RLock()
	}
	if !m.c.HasSession() {
		m.authMu.RUnlock()
		return ErrNeedLogin("登录 TikTok 后查看关注")
	}
	return nil
}

var ttSelfSecUID = regexp.MustCompile(`^MS4w[a-zA-Z0-9_-]{1,252}$`)

func (m *ttMode) followingUsers(ctx context.Context, cursor string) (FeedPage, error) {
	if cursor != "" && !strings.HasPrefix(cursor, "following_users#") {
		return FeedPage{}, errBadRequest("关注列表分页不匹配，请刷新")
	}
	if err := m.lockFollowing(ctx, cursor); err != nil {
		return FeedPage{}, err
	}
	defer m.authMu.RUnlock()
	// Only a verified self profile can select a target. Leave older clients
	// and accounts without a stable secUid on the original self-list route.
	start := m.c.Following
	if m.e.tiktokStore != nil {
		st := m.Auth(ctx)
		if st.Account != "" && ttSelfSecUID.MatchString(st.AuthorID) && !strings.EqualFold(st.AuthorID, st.Handle) {
			start = func() dy.Pager[dy.User] { return m.c.FollowingForSelf(st.AuthorID) }
		}
	}
	users, next, err := m.people.page(ctx, "following_users", cursor, start)
	notice := ""
	if err != nil && cursor == "" {
		users, notice, err = m.followingFromPage(ctx, err)
	}
	if err != nil {
		return FeedPage{}, m.err(err)
	}
	out := FeedPage{Notice: notice, Items: make([]MediaCard, 0, len(users)), NextCursor: next, HasMore: next != ""}
	for _, u := range users {
		if u.ID == "" {
			continue
		}
		extra := creatorExtra(true, u.UID != "" && !strings.HasPrefix(u.ID, "@"), u.Signature, u.Followers, int64(u.Liked), int64(u.Works))
		extra["handle"], extra["uid"] = u.Handle, u.UID
		subtitle := dyUserSummary(u)
		if u.Handle != "" {
			subtitle = "@" + u.Handle
		}
		out.Items = append(out.Items, *authorHero(m.e, ModeTikTok, u.ID, firstNonEmptyString(u.Name, u.Handle), u.Avatar, subtitle, extra))
	}
	return out, nil
}

// authorFeed is a creator's page: their posts, and on the first page their
// profile as the hero (kept when the profile fails but the posts come).
func (m *ttMode) authorFeed(ctx context.Context, secUID, cursor string) (FeedPage, error) {
	if strings.HasPrefix(secUID, "@") && m.e.tiktokStore != nil {
		return m.pageCreatorFeed(ctx, secUID, cursor)
	}
	if secUID == "" {
		return FeedPage{}, errBadRequest("缺少作者 ID")
	}
	var (
		prof    dy.User
		profErr error
		got     = make(chan struct{})
	)
	if cursor == "" {
		m.pages.pending.Go(func() { // Profile takes no context
			prof, profErr = m.api().Profile(secUID)
			close(got)
		})
	}
	vs, next, err := m.pages.page(ctx, "author:"+secUID, cursor, func() dy.Pager[dy.Video] { return m.api().Posts(secUID) })
	out := FeedPage{Items: shortCards(m.e, ModeTikTok, m.videos, vs, false, false), NextCursor: next, HasMore: next != ""}
	if cursor != "" {
		return out, m.readErr(err)
	}
	select {
	case <-got:
	case <-ctx.Done():
		return FeedPage{}, ctx.Err()
	}
	signed := m.c.HasSession()
	switch {
	case profErr == nil && prof.ID != "":
		extra := creatorExtra(prof.FollowStatus > 0, signed, prof.Signature, prof.Followers, int64(prof.Liked), int64(prof.Works))
		extra["uid"], extra["handle"] = prof.UID, prof.Handle
		out.Hero = authorHero(m.e, ModeTikTok, secUID, prof.Name, prof.Avatar, dyUserSummary(prof), extra)
	case err == nil && len(vs) > 0:
		v := vs[0]
		out.Hero = authorHero(m.e, ModeTikTok, secUID, v.Author, v.Avatar, "", creatorExtra(v.AuthorFollow > 0, signed, "", 0, 0, 0))
	case err == nil:
		err = profErr
	}
	if err != nil && out.Hero == nil {
		return FeedPage{}, m.readErr(err)
	}
	if err != nil {
		out.ItemsError = asError(m.readErr(err))
	}
	return out, nil
}

func (m *ttMode) Search(ctx context.Context, q, cursor string) (SearchSection, error) {
	m.syncRegion()
	vs, next, err := m.pages.page(ctx, "search:"+q, cursor, func() dy.Pager[dy.Video] { return m.c.Search(q) })
	if err != nil {
		return SearchSection{}, m.readErr(err)
	}
	return SearchSection{Items: shortCards(m.e, ModeTikTok, m.videos, vs, false, false), NextCursor: next}, nil
}

func (m *ttMode) canFetchVideo() bool {
	return m.fetchVideo != nil || m.c != nil
}

func (m *ttMode) fetchVideoByID(id string) (dy.Video, error) {
	if m.fetchVideo != nil {
		return m.fetchVideo(id)
	}
	return m.c.Video(id)
}

func (m *ttMode) hasSession() bool {
	return m.c != nil && m.c.HasSession()
}

func (m *ttMode) mediaClient() *http.Client {
	if m.c == nil {
		return nil
	}
	return m.c.MediaClient()
}

func (m *ttMode) mediaHeaders(v dy.Video) map[string]string {
	if m.c == nil {
		return nil
	}
	return m.c.MediaHeaders(v)
}

func (m *ttMode) lookupVideo(ctx context.Context, id string) (dy.Video, time.Time, bool, error) {
	if v, cachedAt, ok := m.videos.getWithTime(id); ok {
		return v, cachedAt, false, nil
	}
	if rid, ok := strings.CutPrefix(id, "live:"); ok {
		v, err := m.c.LiveRoom(ctx, rid)
		return v, time.Time{}, true, err
	}
	v, err := m.fetchVideoByID(id)
	if err == nil {
		m.videos.put(cardID(v), v)
	}
	return v, time.Time{}, true, err
}

func (m *ttMode) video(ctx context.Context, id string) (dy.Video, error) {
	v, _, _, err := m.lookupVideo(ctx, id)
	return v, err
}

func (m *ttMode) Detail(ctx context.Context, q DetailQuery) (Detail, error) {
	v, err := m.video(ctx, q.ID)
	if err != nil {
		return Detail{}, m.err(err)
	}
	detail := shortDetail(m.e, ModeTikTok, v, m.c.HasSession())
	if v.AuthorHandle != "" {
		detail.Card.Extra["handle"] = v.AuthorHandle
	}
	return detail, nil
}

func (m *ttMode) Comments(ctx context.Context, id, cursor string) (CommentPage, error) {
	return m.commentPage(ctx, "comments:"+id, cursor, func() dy.Pager[dy.Comment] { return m.c.Comments(id) })
}

func (m *ttMode) CommentReplies(ctx context.Context, id, replyID, cursor string) (CommentPage, error) {
	return m.commentPage(ctx, "replies:"+id+":"+replyID, cursor, func() dy.Pager[dy.Comment] { return m.c.Replies(id, replyID) })
}

func (m *ttMode) commentPage(ctx context.Context, key, cursor string, start func() dy.Pager[dy.Comment]) (CommentPage, error) {
	m.authMu.RLock()
	defer m.authMu.RUnlock()
	if cursor != "" && !strings.HasPrefix(cursor, key+"#") {
		return CommentPage{}, errBadRequest("评论分页与当前作品或回复不匹配")
	}
	m.syncRegion()
	cs, next, err := m.notes.page(ctx, key, cursor, start)
	if err != nil {
		return CommentPage{}, m.readErr(err)
	}
	out := shortComments(m.e, ModeTikTok, cs, next)
	for i := range cs {
		out.Items[i].Liked = cs[i].Liked
	}
	out.CanPost = m.c.HasSession()
	out.CanLike = out.CanPost
	return out, nil
}

func (m *ttMode) LikeComment(ctx context.Context, req CommentLikeRequest) error {
	m.authMu.RLock()
	defer m.authMu.RUnlock()
	if !m.c.HasSession() {
		return ErrNeedLogin("登录 TikTok 后才能给评论点赞")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return m.writeErr(m.api().SetCommentLiked(req.ID, req.CommentID, req.Reply, req.Like))
}

// A timed-out POST may have reached TikTok. Do not expose the request URL
// (which can contain the comment) or tell a client to replay it.
func (m *ttMode) writeErr(err error) error {
	if err == nil || errors.Is(err, tiktok.ErrVerify) || errors.Is(err, tiktok.ErrNeedLogin) {
		return m.err(err)
	}
	return &Error{Status: http.StatusBadGateway, Code: "tiktok_unconfirmed", Action: ActionNone, Message: "TikTok 未确认本次操作，请先到官网查看结果"}
}

// TranslateTexts asks for the one-line texts at once, and for a text with
// line breaks, which that would lose, by itself, as the desktop's
// ttBatchTranslator.
func (m *ttMode) TranslateTexts(_ context.Context, texts []string) ([]string, error) {
	target := m.translateTarget()
	out := make([]string, len(texts))
	var at []int
	var lines []tiktok.SubtitleCue
	for i, text := range texts {
		if !strings.ContainsAny(text, "\r\n") {
			at, lines = append(at, i), append(lines, tiktok.SubtitleCue{Text: text})
		}
	}
	translated, firstErr := m.c.TranslateCues(lines, target)
	for i, cue := range translated {
		if cue.Text != lines[i].Text {
			out[at[i]] = cue.Text
		}
	}
	for i, text := range texts {
		if out[i] != "" || !strings.ContainsAny(text, "\r\n") {
			continue
		}
		one, err := m.c.TranslateText(text, target)
		if err != nil {
			firstErr = cmp.Or(firstErr, err)
			continue
		}
		out[i] = one
	}
	if strings.Join(out, "") == "" {
		return nil, m.err(firstErr)
	}
	return out, nil
}

// translateTarget is the Chinese the region reads.
func (m *ttMode) translateTarget() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.region == "TW" || m.region == "HK" {
		return "zh-TW"
	}
	return "zh-CN"
}

func (m *ttMode) PostComment(ctx context.Context, req CommentPostRequest) (Comment, error) {
	m.authMu.RLock()
	defer m.authMu.RUnlock()
	if !m.c.HasSession() {
		return Comment{}, ErrNeedLogin("登录 TikTok 后才能发表评论")
	}
	if err := ctx.Err(); err != nil {
		return Comment{}, err
	}
	c, err := m.api().PublishComment(dy.PublishCommentReq{VideoID: req.ID, Text: req.Text, ReplyID: req.ReplyID, ReplyToReplyID: req.ReplyToReplyID})
	if err != nil {
		return Comment{}, m.writeErr(err)
	}
	if c.ID == "" {
		return Comment{}, m.writeErr(errors.New("missing comment id"))
	}
	return shortComment(m.e, ModeTikTok, c), nil
}

func (m *ttMode) Image(_ context.Context, raw string) ([]byte, string, bool, error) {
	b, err := m.c.Image(raw)
	if err != nil {
		return nil, "", false, m.err(err)
	}
	return b, "", true, nil
}

// ttLiveHeaders are what the desktop plays a TikTok room with
// (internal/app/platform.go liveOptions), through TikTok's proxy.
var ttLiveHeaders = dyLiveHeaders

func (m *ttMode) Play(ctx context.Context, scope *PlayScope, req PlayRequest) (PlaySession, error) {
	v, cachedAt, refreshed, err := m.lookupVideo(ctx, req.ID)
	if err != nil {
		return PlaySession{}, m.err(err)
	}
	s := shortSession(m.e, ModeTikTok, v, m.hasSession())
	if v.Live != nil {
		err = playLive(ctx, scope, &s, v, req.Quality, media.StreamOptions{Headers: ttLiveHeaders, Client: m.mediaClient()})
	} else {
		pref := m.e.settings.Get().PreferredQuality
		err = playVOD(ctx, scope, &s, v, req.Quality, pref, media.StreamOptions{Headers: m.mediaHeaders(v), Client: m.mediaClient()})
		if err != nil && !refreshed && m.canFetchVideo() && ctx.Err() == nil {
			var cachedAge time.Duration
			if !cachedAt.IsZero() {
				cachedAge = time.Since(cachedAt)
			}
			if errors.Is(err, media.ErrSourceForbidden) || cachedAge > dyVODStaleTTL {
				if fresh, ferr := m.fetchVideoByID(req.ID); ferr == nil {
					m.videos.put(cardID(fresh), fresh)
					if req.ID != "" && req.ID != cardID(fresh) {
						m.videos.put(req.ID, fresh)
					}
					v = fresh
					s = shortSession(m.e, ModeTikTok, v, m.hasSession())
					err = playVOD(ctx, scope, &s, v, req.Quality, pref, media.StreamOptions{Headers: m.mediaHeaders(v), Client: m.mediaClient()})
				}
			}
		}
		if err == nil {
			s.Subtitles = m.subtitles(scope, v)
			resumeShort(m.e, ModeTikTok, &s)
		}
	}
	if err != nil {
		return PlaySession{}, m.err(err)
	}
	return s, nil
}

// subtitles registers v's caption tracks, and before them 中英双语 (the
// track the region prefers, translated) when that track is not Chinese.
func (m *ttMode) subtitles(scope *PlayScope, v dy.Video) []Subtitle {
	out := []Subtitle{}
	if len(v.Subtitles) == 0 {
		return out
	}
	target := m.translateTarget()
	fetch := func(tr dy.SubtitleTrack) ([]tiktok.SubtitleCue, error) { return m.c.FetchSubtitle(tr.URL) }
	best := tiktok.PickSubtitleTrack(v.Subtitles, "zh-Hans")
	if tr := v.Subtitles[best]; !isChineseLang(tr.Lang) {
		out = append(out, Subtitle{
			ID: "zh-bilingual", Label: "中英双语", Lang: "zh-Hans", Format: "vtt", Bilingual: true,
			URL: scope.Subtitle("vtt", func(context.Context) (string, error) {
				cs, err := fetch(tr)
				if err != nil {
					return "", m.err(err)
				}
				ts, err := m.c.TranslateCues(cs, target)
				if err != nil || len(ts) != len(cs) {
					return ttVTT(cs, nil), nil
				}
				return ttVTT(cs, ts), nil
			}),
		})
	}
	for i, tr := range v.Subtitles {
		out = append(out, Subtitle{
			ID: fmt.Sprintf("tt-%d", i), Label: firstNonEmptyString(tr.Label, tr.Lang), Lang: tr.Lang, Format: "vtt",
			URL: scope.Subtitle("vtt", func(context.Context) (string, error) {
				cs, err := fetch(tr)
				if err != nil {
					return "", m.err(err)
				}
				return ttVTT(cs, nil), nil
			}),
		})
	}
	return out
}

// ttVTT is ytVTT for TikTok's cues: translated, aligned with cues, holds
// each translation in Text.
func ttVTT(cues, translated []tiktok.SubtitleCue) string {
	ys := make([]yt.SubtitleCue, len(cues))
	var ts []yt.SubtitleCue
	if translated != nil {
		ts = make([]yt.SubtitleCue, len(cues))
	}
	for i, c := range cues {
		ys[i] = yt.SubtitleCue{Start: c.Start, End: c.End, Text: c.Text}
		if ts != nil {
			ts[i].Translated = translated[i].Text
		}
	}
	return ytVTT(ys, ts)
}

func (m *ttMode) Interact(ctx context.Context, in Interaction) (PlayActions, error) {
	m.authMu.RLock()
	defer m.authMu.RUnlock()
	if !m.c.HasSession() {
		return PlayActions{}, ErrNeedLogin("登录 TikTok 后才能点赞、收藏、关注")
	}
	v, _ := m.videos.get(in.ID)
	sec := firstNonEmptyString(in.AuthorID, v.AuthorID)
	if err := ctx.Err(); err != nil {
		return PlayActions{}, err
	}
	if in.AuthorID != "" && v.AuthorID != "" && in.AuthorID != v.AuthorID {
		return PlayActions{}, errBadRequest("作品与作者不匹配，请刷新")
	}
	var err error
	switch in.Action {
	case "like":
		if err = m.c.SetLiked(in.ID, in.On); err == nil {
			v.Liked = in.On
		}
	case "collect":
		if err = m.c.SetSaved(in.ID, sec, in.On); err == nil {
			v.Saved = in.On
		}
	case "follow":
		uid := v.AuthorUID
		if uid == "" && sec != "" { // a creator page sends only the secUid
			u, perr := m.api().Profile(sec)
			if perr != nil {
				return PlayActions{}, m.err(perr)
			}
			uid = u.UID
		}
		if uid == "" || sec == "" {
			return PlayActions{}, errBadRequest("缺少 TikTok 作者信息，请刷新")
		}
		if err := ctx.Err(); err != nil {
			return PlayActions{}, err
		}
		var st int
		if st, err = m.api().SetFollowed(uid, sec, in.On); err == nil {
			v.AuthorID = sec
			v.AuthorFollow = st
			if m.people != nil {
				m.people.clear()
			}
		}
	default:
		return PlayActions{}, ErrUnsupported("TikTok 没有这个操作：" + in.Action)
	}
	if err != nil {
		return PlayActions{}, m.writeErr(err)
	}
	if v.ID != "" {
		m.videos.put(cardID(v), v)
	}
	return shortActions(v, true), nil
}

func (m *ttMode) Auth(context.Context) AuthState {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.c.HasSession() {
		return AuthState{CanImport: true}
	}
	st := m.account
	st.SignedIn, st.CanImport = true, true
	return st
}

func (m *ttMode) QRStart(context.Context) (QRStart, error) {
	return QRStart{}, ErrUnsupported("TikTok 登录要在网页里完成，电视上做不到：请在电脑版 MyDouyin 登录后用「客厅伴侣」同步，或在手机遥控页导入 Cookie")
}

// ImportAuth takes TikTok's cookies as a browser exports them (JSON array,
// cookies.txt, a Cookie header or Copy as cURL).
func (m *ttMode) ImportAuth(ctx context.Context, raw []byte) (AuthState, error) {
	cs, err := tiktok.ParseImportedCookies(string(raw))
	if err != nil {
		return AuthState{}, errBadRequest("无法识别有效的 TikTok 登录信息，请检查登录状态和导入格式")
	}
	if !tiktok.LoggedIn(cs) {
		return AuthState{}, errBadRequest("这份 Cookie 里没有 sessionid，不是登录后的 TikTok Cookie")
	}
	m.authMu.Lock()
	defer m.authMu.Unlock()
	// Never pair the incoming session with the previous account's author ID.
	m.mu.Lock()
	m.account = AuthState{}
	m.mu.Unlock()
	if err := m.c.SaveCookies(cs); err != nil {
		return AuthState{}, ErrUpstream(errors.New("无法保存 TikTok 授权"))
	}
	m.forgetBrowser()
	m.Trim()
	// Keep a saved session when a transient failure prevents checking it.
	// An empty Account means the server has not verified the profile yet.
	_ = m.refreshAccount(ctx, false)
	return m.Auth(ctx), nil
}

// Verified is told the user passed TikTok's verification, in the app's page or
// in the server's own browser, whose account may have changed with it.
func (m *ttMode) Verified(ctx context.Context) error {
	m.c.SyncCookies()
	if !m.c.HasSession() && !m.e.bridge.localBrowser("tiktok") {
		return nil // a guest passed it in the app's page
	}
	m.authMu.Lock()
	defer m.authMu.Unlock()
	return m.refreshAccount(ctx, false)
}

func (m *ttMode) refreshAccount(ctx context.Context, restoring bool) error {
	m.mu.Lock()
	m.account = AuthState{}
	m.mu.Unlock()
	if !m.c.HasSession() {
		return ErrNeedLogin("请先在服务器上授权 TikTok")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	m.restoreAccount = false
	self := m.api().Self
	if once, ok := m.api().(interface{ RestoreSelf() (dy.User, error) }); restoring && ok {
		self = once.RestoreSelf
	}
	u, err := self()
	if errors.Is(err, tiktok.ErrNeedLogin) || !m.c.HasSession() {
		return ErrNeedLogin("TikTok 登录已失效，请重新授权")
	}
	if ttAccountBlocked(err) {
		return m.err(err)
	}
	handle := strings.TrimPrefix(strings.TrimSpace(u.Handle), "@")
	name := firstNonEmptyString(strings.TrimSpace(u.Name), handle)
	if err != nil || name == "" {
		return ErrUpstream(errors.New("暂时无法确认 TikTok 授权，请稍后重新检查"))
	}
	id := ttAccountAuthorID(u)
	avatar := tiktok.SafePreviewURL(u.Avatar)
	if id == "" && u.UID != "" && handle != "" && ctx.Err() == nil {
		// Resolve a missing secUid only if the numeric account also matches.
		profile, err := m.api().Profile(handle)
		if ttAccountBlocked(err) {
			return m.err(err)
		}
		if err == nil && profile.UID == u.UID {
			if resolved := ttAccountAuthorID(profile); !strings.EqualFold(resolved, handle) {
				id = resolved
			}
			if avatar == "" {
				avatar = tiktok.SafePreviewURL(profile.Avatar)
			}
		}
	}
	st := AuthState{Account: name, Handle: handle, AuthorID: id}
	if avatar != "" {
		// The gateway authenticates image requests itself. Keep the core
		// bearer token out of the account response.
		st.Avatar = "/api/v1/image?" + url.Values{"source": {string(ModeTikTok)}, "url": {avatar}}.Encode()
	}
	m.mu.Lock()
	m.account = st
	m.mu.Unlock()
	return nil
}

func ttAccountBlocked(err error) bool {
	var reply *tiktok.BrowserReplyError
	return errors.Is(err, tiktok.ErrNeedLogin) || errors.Is(err, tiktok.ErrVerify) ||
		errors.Is(err, tiktok.ErrVerificationBusy) ||
		(errors.As(err, &reply) && (reply.Status == http.StatusUnauthorized || reply.Status == http.StatusForbidden || reply.Status == http.StatusTooManyRequests))
}

// Both Self and Profile fall back to the username when secUid is absent.
// Posts accepts only secUid, never a handle or a numeric account ID.
func ttAccountAuthorID(u dy.User) string {
	id := strings.TrimSpace(u.ID)
	if id == u.UID || strings.HasPrefix(id, "@") || strings.EqualFold(id, strings.TrimSpace(u.Handle)) {
		return ""
	}
	return id
}

func (m *ttMode) Logout(context.Context) error {
	m.authMu.Lock()
	defer m.authMu.Unlock()
	m.restoreAccount = false
	m.Trim()
	m.mu.Lock()
	m.account = AuthState{}
	m.mu.Unlock()
	err := m.c.Logout()
	m.forgetBrowser()
	return err
}

func (m *ttMode) SetProxy(raw string) error { return m.c.SetProxy(strings.TrimSpace(raw)) }

func (m *ttMode) Trim() {
	m.pages.clear()
	m.notes.clear()
	if m.people != nil {
		m.people.clear()
	}
	m.videos.clear()
}

func (m *ttMode) Close() {
	m.pages.pending.Wait()
	m.notes.pending.Wait()
	if m.people != nil {
		m.people.pending.Wait()
	}
}
