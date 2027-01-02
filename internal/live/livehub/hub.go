package livehub

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"douyin/internal/bili"
	"douyin/internal/dy"
	"douyin/internal/live"
	"douyin/internal/live/douyu"
	"douyin/internal/live/huya"
	"douyin/internal/live/kick"
	"douyin/internal/live/pandalive"
	"douyin/internal/live/soop"
	"douyin/internal/live/twitch"
)

type BiliBatchChecker interface {
	LiveRoomStatusesBatch(ctx context.Context, roomIDs []int64) (map[int64]bili.LiveRoomBaseInfo, error)
	LiveFaces(ctx context.Context, uids []int64) (map[int64]string, error)
}

type BiliSuperChatFetcher interface {
	LiveSuperChats(ctx context.Context, roomID int64) ([]bili.LiveEvent, error)
}

type DouyinWSSigner func(ctx context.Context, realRoomID, userUniqueID, stub string) (string, error)

// DouyinChatSender posts text to the Douyin room webRID as the signed-in user.
// Douyin signs the request inside its own room page, so the app supplies it.
type DouyinChatSender func(ctx context.Context, webRID, text string) (dy.LiveMessage, error)

type Config struct {
	// Desktop injects its YouTube client so TV and IPTV never inherit desktop sessions.
	DesktopProviders []live.Provider
	HTTPClient       *http.Client
	// OverseasHTTPClient reaches the overseas platforms (live.Overseas)
	// through the overseas proxy; nil uses HTTPClient.
	OverseasHTTPClient    *http.Client
	FollowsPath           string
	HuyaCookies           func() string
	DouyuCookies          func() string
	TwitchToken           func() string
	SOOPCookies           func() string
	DouyuCookiesUpdated   func([]*http.Cookie)
	DouyuCookiesUpdatedAt func() time.Time
	Bili                  bili.Service
	Douyin                *dy.Client
	DouyinWSSign          DouyinWSSigner
	DouyinGuest           func() bool // 无痕模式: read the chat as a guest though signed in (#1622)
	DouyinChat            DouyinChatSender
}

type Hub struct {
	httpClient   *http.Client
	follows      *live.FollowStore
	huya         *huya.Provider
	douyu        *douyu.Client
	twitch       *twitch.Client
	pandaLive    *pandalive.Provider
	pandaRemote  atomic.Pointer[pandalive.Remote]
	kick         *kick.Client
	soop         *soop.Client
	bili         bili.Service
	dy           *dy.Client
	douyinWSSign DouyinWSSigner
	douyinGuest  func() bool
	douyinChat   DouyinChatSender

	providers map[live.Platform]live.Provider

	biliFaceMu sync.Mutex
	biliFaces  map[int64]string // the avatars seen, by UID

	reachMu   sync.Mutex
	downUntil map[live.Platform]time.Time // lists of every platform leave these out until then (hot.go)
}

func New(cfg Config) (*Hub, error) {
	hc := cfg.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: 10 * time.Second}
	}
	var follows *live.FollowStore
	if strings.TrimSpace(cfg.FollowsPath) != "" {
		var err error
		follows, err = live.NewFollowStore(cfg.FollowsPath)
		if err != nil {
			return nil, err
		}
	}
	overseas := cfg.OverseasHTTPClient
	if overseas == nil {
		overseas = hc
	}
	hyProv := huya.NewProvider(hc, cfg.HuyaCookies)
	dyuCli := douyu.NewClient(hc, cfg.DouyuCookies)
	dyuCli.OnCookiesUpdated = cfg.DouyuCookiesUpdated
	dyuCli.CookieUpdatedAt = cfg.DouyuCookiesUpdatedAt

	h := &Hub{
		httpClient:   hc,
		follows:      follows,
		huya:         hyProv,
		douyu:        dyuCli,
		twitch:       twitch.NewClient(overseas),
		pandaLive:    pandalive.NewProvider(overseas),
		kick:         kick.NewClient(overseas),
		soop:         soop.NewClient(overseas),
		bili:         cfg.Bili,
		dy:           cfg.Douyin,
		douyinWSSign: cfg.DouyinWSSign,
		douyinGuest:  cfg.DouyinGuest,
		douyinChat:   cfg.DouyinChat,
		biliFaces:    map[int64]string{},
		downUntil:    map[live.Platform]time.Time{},
	}
	h.twitch.AuthToken = cfg.TwitchToken
	h.soop.Cookies = cfg.SOOPCookies
	h.providers = map[live.Platform]live.Provider{
		live.PlatformHuya:      hyProv,
		live.PlatformDouyu:     &douyuProvider{c: dyuCli},
		live.PlatformBili:      &biliProvider{h: h},
		live.PlatformDouyin:    &douyinProvider{h: h},
		live.PlatformTwitch:    h.twitch,
		live.PlatformPandaLive: h.pandaLive,
		live.PlatformKick:      h.kick,
		live.PlatformSOOP:      h.soop,
	}
	for _, p := range cfg.DesktopProviders {
		if p != nil && live.IsDesktopOnly(p.Platform()) {
			h.providers[p.Platform()] = p
		}
	}
	return h, nil
}

func (h *Hub) Follows() *live.FollowStore {
	return h.follows
}

func (h *Hub) Huya() *huya.Provider {
	return h.huya
}

func (h *Hub) Douyu() *douyu.Client {
	return h.douyu
}

func (h *Hub) Twitch() *twitch.Client {
	return h.twitch
}

func (h *Hub) SignInPandaLive(ctx context.Context, cookies []*http.Cookie) (string, error) {
	return h.pandaLive.SignIn(ctx, cookies)
}

func (h *Hub) PandaLiveAccount() string { return h.pandaLive.Account() }

func (h *Hub) PandaLiveVerified() bool { return h.pandaLive != nil && h.pandaLive.Verified() }

func (h *Hub) SignOutPandaLive() { h.pandaLive.SignOut() }

// SetRemotePanda changes only the data and playback route. The desktop login
// and its cookie jar remain local. A failed remote request never falls back
// to them. Passing nil explicitly returns to the local route.
func (h *Hub) SetRemotePanda(t pandalive.RemoteTransport) {
	var next *pandalive.Remote
	if t != nil {
		next = pandalive.NewRemote(t)
	}
	if prev := h.pandaRemote.Swap(next); prev != nil {
		prev.Close()
	}
}

// PandaLiveRooms returns a page of accessible broadcasts and whether more are available.
func (h *Hub) PandaLiveRooms(ctx context.Context, page int) ([]live.SearchRoom, bool, error) {
	if remote := h.pandaRemote.Load(); remote != nil {
		return remote.Rooms(ctx, page)
	}
	if h.pandaLive == nil {
		return nil, false, errors.New("livehub: PandaLive provider not configured")
	}
	return h.pandaLive.Rooms(ctx, page)
}

// PandaLiveCatalog pages the combined live-title and creator search.
func (h *Hub) PandaLiveCatalog(ctx context.Context, keyword string, page int) ([]live.SearchRoom, bool, error) {
	if remote := h.pandaRemote.Load(); remote != nil {
		return remote.Catalog(ctx, keyword, page)
	}
	if h.pandaLive == nil {
		return nil, false, errors.New("livehub: PandaLive provider not configured")
	}
	return h.pandaLive.Catalog(ctx, keyword, page)
}

// PandaLiveAdultRooms lists officially rated 19+ broadcasts for a verified account.
func (h *Hub) PandaLiveAdultRooms(ctx context.Context, keyword string, page int) ([]live.SearchRoom, bool, error) {
	if remote := h.pandaRemote.Load(); remote != nil {
		return remote.AdultRooms(ctx, keyword, page)
	}
	if h.pandaLive == nil {
		return nil, false, errors.New("livehub: PandaLive provider not configured")
	}
	return h.pandaLive.AdultRooms(ctx, keyword, page)
}

func (h *Hub) PandaLiveBalance(ctx context.Context, account string) (int64, error) {
	if remote := h.pandaRemote.Load(); remote != nil {
		return remote.Balance(ctx, account)
	}
	if h.pandaLive == nil || h.pandaLive.Account() != account {
		return 0, pandalive.ErrBalanceUnavailable
	}
	return h.pandaLive.Balance(ctx)
}

func (h *Hub) PandaLiveProfile(ctx context.Context, id string) (pandalive.Profile, error) {
	if remote := h.pandaRemote.Load(); remote != nil {
		return remote.Profile(ctx, id)
	}
	if h.pandaLive == nil {
		return pandalive.Profile{}, errors.New("livehub: PandaLive provider not configured")
	}
	return h.pandaLive.Profile(ctx, id)
}

func (h *Hub) PandaLiveBookmark(ctx context.Context, id, action string) (bool, error) {
	if remote := h.pandaRemote.Load(); remote != nil {
		return remote.Bookmark(ctx, id, action)
	}
	if h.pandaLive == nil {
		return false, pandalive.ErrBookmarkUnconfirmed
	}
	return h.pandaLive.Bookmark(ctx, id, action)
}

// PandaLiveFollowing reads website bookmarks independently of local subscriptions.
func (h *Hub) PandaLiveFollowing(ctx context.Context, page int) ([]live.SearchRoom, bool, error) {
	if remote := h.pandaRemote.Load(); remote != nil {
		return remote.Following(ctx, page)
	}
	if h.pandaLive == nil {
		return nil, false, errors.New("livehub: PandaLive provider not configured")
	}
	return h.pandaLive.Following(ctx, page)
}

func (h *Hub) Kick() *kick.Client {
	return h.kick
}

func (h *Hub) SOOP() *soop.Client {
	return h.soop
}

func (h *Hub) Provider(p live.Platform) (live.Provider, bool) {
	if p == live.PlatformPandaLive {
		if remote := h.pandaRemote.Load(); remote != nil {
			return remote, true
		}
	}
	pr, ok := h.providers[p]
	return pr, ok
}

func (h *Hub) ResolveInput(ctx context.Context, raw string, fallback live.Platform) (live.ParsedInput, error) {
	parsed, err := live.ResolveInput(ctx, h.httpClient, raw, fallback)
	if err != nil || !live.IsDesktopOnly(parsed.Platform) {
		return parsed, err
	}
	p := h.providers[parsed.Platform]
	if p == nil {
		return live.ParsedInput{}, live.ErrInvalidInput
	}
	if resolver, ok := p.(interface {
		ResolveInput(context.Context, live.ParsedInput) (live.ParsedInput, error)
	}); ok {
		return resolver.ResolveInput(ctx, parsed)
	}
	return parsed, nil
}

func (h *Hub) CheckStatus(ctx context.Context, platform live.Platform, roomID string) (live.RoomStatus, error) {
	pr, ok := h.Provider(platform)
	if !ok {
		return live.RoomStatus{}, fmt.Errorf("livehub: unsupported platform %q", platform)
	}
	return pr.CheckStatus(ctx, roomID)
}

// OverseasLogin keeps only the site's login cookies and returns the credential
// its API accepts. A device ID or a saved username alone is a guest session.
func OverseasLogin(p live.Platform, cookies []dy.Cookie) ([]dy.Cookie, string) {
	now := time.Now().Unix()
	var tickets []dy.Cookie
	var pairs []string
	var authenticated bool
	for _, ck := range cookies {
		domain := strings.TrimPrefix(strings.ToLower(ck.Domain), ".")
		if ck.Value == "" || ck.Expires > 0 && ck.Expires <= now || strings.ContainsAny(ck.Value, ";\r\n") {
			continue
		}
		switch p {
		case live.PlatformTwitch:
			if ck.Name == "auth-token" && (domain == "" || domain == "twitch.tv" || domain == "www.twitch.tv") {
				return []dy.Cookie{ck}, ck.Value
			}
		case live.PlatformSOOP:
			if domain != "" && domain != "sooplive.com" && domain != "api-live.sooplive.com" {
				continue
			}
			switch ck.Name {
			case "AuthTicket":
				authenticated = true
			case "UserTicket", "BbsTicket":
			default:
				continue
			}
			tickets = append(tickets, ck)
			pairs = append(pairs, ck.Name+"="+ck.Value)
		}
	}
	if !authenticated {
		return nil, ""
	}
	return tickets, strings.Join(pairs, "; ")
}

// MergeDYCookies merges valid Set-Cookie updates into a persisted []dy.Cookie
// list without clobbering unrelated cookies or overwriting valid values with
// empty/expired ones.
func MergeDYCookies(existing []dy.Cookie, incoming []*http.Cookie, defaultDomain string, now time.Time) ([]dy.Cookie, bool) {
	out := slices.Clone(existing)
	idxByName := make(map[string]int, len(out))
	for i, ck := range out {
		if name := strings.TrimSpace(ck.Name); name != "" {
			if _, exists := idxByName[name]; !exists {
				idxByName[name] = i
			}
		}
	}
	changed := false
	for _, ck := range incoming {
		if ck == nil {
			continue
		}
		name := strings.TrimSpace(ck.Name)
		val := strings.Trim(strings.TrimSpace(ck.Value), `"`)
		if name == "" || val == "" || strings.EqualFold(val, "deleted") || ck.MaxAge < 0 {
			continue
		}
		if !ck.Expires.IsZero() && !ck.Expires.After(now) {
			continue
		}
		var expUnix int64
		if !ck.Expires.IsZero() {
			expUnix = ck.Expires.Unix()
		} else if ck.MaxAge > 0 {
			expUnix = now.Add(time.Duration(ck.MaxAge) * time.Second).Unix()
		}
		dom := strings.TrimSpace(ck.Domain)
		if dom == "" {
			dom = defaultDomain
		}
		cpath := strings.TrimSpace(ck.Path)
		if cpath == "" {
			cpath = "/"
		}
		if idx, exists := idxByName[name]; exists {
			prev := out[idx]
			if prev.Value != val || (expUnix > 0 && expUnix > prev.Expires) {
				prev.Value = val
				if strings.TrimSpace(ck.Domain) != "" {
					prev.Domain = dom
				}
				if strings.TrimSpace(ck.Path) != "" {
					prev.Path = cpath
				}
				if expUnix > 0 {
					prev.Expires = expUnix
				}
				prev.Secure = prev.Secure || ck.Secure
				prev.HTTPOnly = prev.HTTPOnly || ck.HttpOnly
				out[idx] = prev
				changed = true
			}
			continue
		}
		idxByName[name] = len(out)
		out = append(out, dy.Cookie{
			Name: name, Value: val, Domain: dom, Path: cpath,
			Expires: expUnix, Secure: ck.Secure, HTTPOnly: ck.HttpOnly,
		})
		changed = true
	}
	return out, changed
}

func (h *Hub) ResolveStream(ctx context.Context, req live.StreamRequest) (live.StreamPlan, error) {
	pr, ok := h.Provider(req.Platform)
	if !ok {
		return live.StreamPlan{}, fmt.Errorf("livehub: unsupported platform %q", req.Platform)
	}
	return pr.ResolveStream(ctx, req)
}

func (h *Hub) ConnectDanmaku(ctx context.Context, platform live.Platform, roomID string, onMsg func(live.DanmakuMsg)) error {
	pr, ok := h.Provider(platform)
	if !ok {
		return fmt.Errorf("livehub: unsupported platform %q", platform)
	}
	return pr.ConnectDanmaku(ctx, roomID, onMsg)
}

// CanSendDanmaku reports whether SendDanmaku can post to platform's rooms now:
// PandaLive also checks per-room permission in CanSendDanmakuTo. Twitch, Kick
// and SOOP only receive.
func (h *Hub) CanSendDanmaku(platform live.Platform) bool {
	switch platform {
	case live.PlatformPandaLive:
		if remote := h.pandaRemote.Load(); remote != nil {
			return remote.CanSendChat()
		}
		return h.pandaLive != nil && h.pandaLive.CanSendChat()
	case live.PlatformBili:
		return h.bili != nil && h.bili.LoggedIn()
	case live.PlatformDouyin:
		return h.douyinChat != nil && h.dy.SignedIn()
	case live.PlatformHuya:
		return h.huya.CanChat()
	case live.PlatformDouyu:
		return h.douyu.CanChat()
	}
	return false
}

func (h *Hub) CanSendDanmakuTo(platform live.Platform, roomID string) bool {
	if platform != live.PlatformPandaLive {
		return h.CanSendDanmaku(platform)
	}
	if remote := h.pandaRemote.Load(); remote != nil {
		return remote.CanSendChatTo(roomID)
	}
	return h.pandaLive != nil && h.pandaLive.CanSendChatTo(roomID)
}

// SendDanmaku posts text to roomID and returns the message as the room will
// show it. A non-empty ID is the one the room's own push carries for it;
// without one, only the push can show the message once.
func (h *Hub) SendDanmaku(ctx context.Context, platform live.Platform, roomID, text string) (live.DanmakuMsg, error) {
	roomID, text = strings.TrimSpace(roomID), strings.TrimSpace(text)
	switch platform {
	case live.PlatformPandaLive:
		if remote := h.pandaRemote.Load(); remote != nil {
			return remote.SendChat(ctx, roomID, text)
		}
		if h.pandaLive == nil {
			return live.DanmakuMsg{}, live.ErrChatSignedOut
		}
		return h.pandaLive.SendChat(ctx, roomID, text)
	case live.PlatformHuya:
		return h.huya.SendChat(ctx, roomID, text)
	case live.PlatformDouyu:
		sent, err := h.douyu.SendChat(ctx, roomID, text)
		if err != nil {
			return live.DanmakuMsg{}, err
		}
		return live.DanmakuMsg{Platform: platform, User: sent.User, Text: sent.Text, At: sent.At}, nil
	case live.PlatformBili:
		if h.bili == nil {
			break
		}
		if !h.bili.LoggedIn() {
			return live.DanmakuMsg{}, live.ErrChatSignedOut
		}
		rid, err := strconv.ParseInt(roomID, 10, 64)
		if err != nil || rid <= 0 {
			return live.DanmakuMsg{}, errors.New("livehub: invalid Bilibili room ID")
		}
		info, err := h.bili.LiveRoomInfo(ctx, rid)
		if err == nil && info.RoomID > 0 {
			rid = info.RoomID
		}
		if err := h.bili.SendLiveDanmaku(ctx, rid, text); err != nil {
			return live.DanmakuMsg{}, err
		}
		return live.DanmakuMsg{Platform: platform, Text: text, At: time.Now()}, nil
	case live.PlatformDouyin:
		if h.douyinChat == nil {
			break
		}
		if !h.dy.SignedIn() {
			return live.DanmakuMsg{}, live.ErrChatSignedOut
		}
		if roomID == "" {
			return live.DanmakuMsg{}, errors.New("livehub: missing Douyin room ID")
		}
		sent, err := h.douyinChat(ctx, roomID, text)
		if err != nil {
			return live.DanmakuMsg{}, err
		}
		msg := live.DanmakuMsg{Platform: platform, User: sent.User, Text: firstNonEmpty(sent.Text, text), At: time.Now()}
		if sent.ID != 0 {
			msg.ID = strconv.FormatUint(sent.ID, 10)
		}
		return msg, nil
	}
	return live.DanmakuMsg{}, fmt.Errorf("livehub: sending danmaku is not supported on %s", platform)
}

// CheckStatuses polls live status for channels in parallel: Bilibili numeric rooms
// batch through LiveRoomStatusesBatch (30 rooms/request), while remaining rooms run
// across a 6-worker concurrent pool. Returned map is keyed by Channel.ID (or
// "platform:roomId" when Channel.ID is empty).
func (h *Hub) CheckStatuses(ctx context.Context, channels []live.Channel) map[string]live.RoomStatus {
	out := make(map[string]live.RoomStatus, len(channels))
	if len(channels) == 0 {
		return out
	}

	var mu sync.Mutex
	keyOf := func(ch live.Channel) string {
		if ch.ID != "" {
			return ch.ID
		}
		return string(ch.Platform) + ":" + strings.TrimSpace(ch.RoomID)
	}

	var remaining []live.Channel
	var biliChans []live.Channel
	var biliIDs []int64
	for _, ch := range channels {
		if h.providers[ch.Platform] == nil {
			continue
		}
		if ch.Platform == live.PlatformBili && h.bili != nil {
			if rid, err := strconv.ParseInt(strings.TrimSpace(ch.RoomID), 10, 64); err == nil && rid > 0 {
				biliChans = append(biliChans, ch)
				biliIDs = append(biliIDs, rid)
				continue
			}
		}
		remaining = append(remaining, ch)
	}

	var wg sync.WaitGroup
	if len(biliIDs) > 0 {
		if batcher, ok := h.bili.(BiliBatchChecker); ok {
			wg.Add(1)
			go func() {
				defer wg.Done()
				batch, err := batcher.LiveRoomStatusesBatch(ctx, biliIDs)
				faces := h.facesOf(ctx, batcher, batch)
				var missed []live.Channel
				now := time.Now()
				mu.Lock()
				for _, ch := range biliChans {
					rid, _ := strconv.ParseInt(strings.TrimSpace(ch.RoomID), 10, 64)
					if err == nil {
						if info, hit := batch[rid]; hit {
							area := info.AreaName
							if area == "" {
								area = info.ParentAreaName
							}
							out[keyOf(ch)] = live.RoomStatus{
								Platform:   live.PlatformBili,
								RoomID:     ch.RoomID,
								RealRoomID: strconv.FormatInt(info.RoomID, 10),
								Title:      info.Title,
								Anchor:     info.UName,
								Category:   area,
								Cover:      info.Cover,
								Avatar:     faces[info.UID],
								State:      mapBiliLiveState(info.LiveStatus),
								StartedAt:  live.StartClock(info.LiveTime, 8),
								CheckedAt:  now,
							}
							continue
						}
					}
					missed = append(missed, ch)
				}
				mu.Unlock()
				for _, ch := range missed {
					st, err := h.CheckStatus(ctx, ch.Platform, ch.RoomID)
					if err == nil {
						mu.Lock()
						out[keyOf(ch)] = st
						mu.Unlock()
					}
				}
			}()
		} else {
			remaining = append(remaining, biliChans...)
		}
	}

	if len(remaining) > 0 {
		const workers = 6
		jobs := make(chan live.Channel, len(remaining))
		for _, ch := range remaining {
			jobs <- ch
		}
		close(jobs)
		n := min(workers, len(remaining))
		for range n {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for ch := range jobs {
					if ctx.Err() != nil {
						return
					}
					st, err := h.CheckStatus(ctx, ch.Platform, ch.RoomID)
					if err != nil {
						st = live.RoomStatus{
							Platform:  ch.Platform,
							RoomID:    ch.RoomID,
							State:     live.StateUnknown,
							CheckedAt: time.Now(),
						}
					}
					mu.Lock()
					out[keyOf(ch)] = st
					mu.Unlock()
				}
			}()
		}
	}

	wg.Wait()
	return out
}

// facesOf are the avatars of rooms' hosts by UID. Each is asked for once: the
// statuses are checked again every 90 seconds.
func (h *Hub) facesOf(ctx context.Context, b BiliBatchChecker, rooms map[int64]bili.LiveRoomBaseInfo) map[int64]string {
	h.biliFaceMu.Lock()
	defer h.biliFaceMu.Unlock()
	var missing []int64
	for _, r := range rooms {
		if h.biliFaces[r.UID] == "" && r.UID > 0 && !slices.Contains(missing, r.UID) {
			missing = append(missing, r.UID)
		}
	}
	if len(missing) > 0 {
		faces, err := b.LiveFaces(ctx, missing)
		if err != nil {
			log.Printf("livehub: Bilibili avatars: %v", err)
		}
		maps.Copy(h.biliFaces, faces)
	}
	return maps.Clone(h.biliFaces)
}

type douyuProvider struct {
	c *douyu.Client
}

func (p *douyuProvider) Platform() live.Platform { return live.PlatformDouyu }

func (p *douyuProvider) CheckStatus(ctx context.Context, roomID string) (live.RoomStatus, error) {
	st, err := p.c.CheckStatus(ctx, roomID)
	if err != nil {
		return live.RoomStatus{}, err
	}
	return live.RoomStatus{
		Platform:   live.PlatformDouyu,
		RoomID:     st.RoomID,
		RealRoomID: st.RealRoomID,
		Title:      st.Title,
		Anchor:     st.Anchor,
		Category:   st.Category,
		Cover:      st.Cover,
		Avatar:     st.Avatar,
		State:      mapStateString(st.State),
		StartedAt:  st.StartedAt,
		CheckedAt:  st.CheckedAt,
	}, nil
}

func (p *douyuProvider) ResolveStream(ctx context.Context, req live.StreamRequest) (live.StreamPlan, error) {
	res, err := p.c.ResolveStream(ctx, douyu.StreamOptions{
		RoomID:      req.RoomID,
		QualityID:   req.QualityID,
		LineID:      req.LineID,
		AutoHighest: req.AutoHighest,
	})
	if err != nil {
		if errors.Is(err, douyu.ErrRoomOffline) {
			return live.StreamPlan{
				Platform:   live.PlatformDouyu,
				RoomID:     req.RoomID,
				RealRoomID: res.RealRoomID,
				Title:      res.Title,
				Anchor:     res.Anchor,
				Category:   res.Category,
				State:      live.StateOffline,
			}, nil
		}
		return live.StreamPlan{}, err
	}
	qs := make([]live.Quality, 0, len(res.Qualities))
	for _, q := range res.Qualities {
		qs = append(qs, live.Quality{
			ID:      q.ID,
			Label:   q.Label,
			Bitrate: q.Rate,
			Active:  q.Active,
		})
	}
	ls := make([]live.Line, 0, len(res.Lines))
	for _, l := range res.Lines {
		u := l.URL
		if u == "" && l.Active {
			u = res.FlvURL
		}
		ls = append(ls, live.Line{
			ID:       l.ID,
			Label:    l.Label,
			URL:      u,
			Protocol: "flv",
			Codec:    "h264",
			Headers:  res.Headers,
			Active:   l.Active,
		})
	}
	return live.StreamPlan{
		Platform:   live.PlatformDouyu,
		RoomID:     req.RoomID,
		RealRoomID: res.RealRoomID,
		Title:      res.Title,
		Anchor:     res.Anchor,
		Category:   res.Category,
		State:      mapStateString(res.State),
		FlvURL:     res.FlvURL,
		Referer:    res.Referer,
		Headers:    res.Headers,
		Qualities:  qs,
		Lines:      ls,
	}, nil
}

func (p *douyuProvider) ConnectDanmaku(ctx context.Context, roomID string, onMsg func(live.DanmakuMsg)) error {
	return p.c.ConnectDanmaku(ctx, roomID, func(m douyu.DanmakuMsg) {
		onMsg(live.DanmakuMsg{
			ID:       m.ID,
			Platform: live.PlatformDouyu, Author: m.Author,
			User:        m.User,
			Text:        m.Text,
			Color:       m.Color,
			SuperChat:   m.SuperChat,
			Price:       int(m.PriceCNY),
			PriceCNY:    m.PriceCNY,
			DurationSec: m.DurationSec,
			ExpiresAt:   m.ExpiresAt,
			At:          m.At,
		})
	})
}

type biliProvider struct {
	h *Hub
}

func (p *biliProvider) Platform() live.Platform { return live.PlatformBili }

func (p *biliProvider) CheckStatus(ctx context.Context, roomID string) (live.RoomStatus, error) {
	if p.h.bili == nil {
		return live.RoomStatus{}, errors.New("livehub: Bilibili service not configured")
	}
	rid, err := strconv.ParseInt(strings.TrimSpace(roomID), 10, 64)
	if err != nil || rid <= 0 {
		return live.RoomStatus{}, errors.New("livehub: invalid Bilibili room ID")
	}
	rm, err := p.h.bili.LiveRoomInfo(ctx, rid)
	if err != nil {
		return live.RoomStatus{}, err
	}
	area := rm.AreaName
	if area == "" {
		area = rm.ParentAreaName
	}
	return live.RoomStatus{
		Platform:   live.PlatformBili,
		RoomID:     roomID,
		RealRoomID: strconv.FormatInt(rm.RoomID, 10),
		Title:      rm.Title,
		Anchor:     rm.UName,
		Category:   area,
		Cover:      rm.Cover,
		Avatar:     rm.Face,
		State:      mapBiliLiveState(rm.LiveStatus),
		StartedAt:  live.StartClock(rm.LiveTime, 8),
		CheckedAt:  time.Now(),
	}, nil
}

func (p *biliProvider) ResolveStream(ctx context.Context, req live.StreamRequest) (live.StreamPlan, error) {
	if p.h.bili == nil {
		return live.StreamPlan{}, errors.New("livehub: Bilibili service not configured")
	}
	rid, err := strconv.ParseInt(strings.TrimSpace(req.RoomID), 10, 64)
	if err != nil || rid <= 0 {
		return live.StreamPlan{}, errors.New("livehub: invalid Bilibili room ID")
	}
	qn := 0
	if req.QualityID != "" {
		if parsed, perr := strconv.Atoi(req.QualityID); perr == nil && parsed > 0 {
			qn = parsed
		}
	} else if !req.AutoHighest {
		qn = 400
	}
	pb, err := bili.PlayLiveRoom(ctx, p.h.bili, rid, qn)
	if err != nil {
		return live.StreamPlan{}, err
	}
	var anchorID string
	if pb.UID > 0 {
		anchorID = strconv.FormatInt(pb.UID, 10)
	}
	state := mapBiliLiveState(pb.LiveStatus)
	realStr := strconv.FormatInt(pb.RoomID, 10)
	referer := "https://live.bilibili.com/" + realStr
	headers := map[string]string{"Referer": referer, "User-Agent": live.DesktopUA}
	for k, v := range pb.MediaHeaders {
		headers[k] = v
	}
	if state != live.StateLive || len(pb.URLs) == 0 {
		return live.StreamPlan{
			Platform:   live.PlatformBili,
			RoomID:     req.RoomID,
			RealRoomID: realStr,
			Title:      pb.Title,
			Anchor:     pb.UName,
			AnchorID:   anchorID,
			Avatar:     pb.Face,
			Category:   pb.AreaName,
			State:      state,
			Referer:    referer,
			Headers:    headers,
		}, nil
	}

	qs := make([]live.Quality, 0, len(pb.AcceptQualities))
	for _, aq := range pb.AcceptQualities {
		qs = append(qs, live.Quality{
			ID:     strconv.Itoa(aq.QN),
			Label:  aq.Label,
			Active: aq.QN == pb.Quality,
		})
	}

	lines := make([]live.Line, 0, len(pb.URLs))
	activeIdx := 0
	for i, u := range pb.URLs {
		id := fmt.Sprintf("line-%d", i+1)
		if req.LineID == id {
			activeIdx = i
		}
		f := pb.Formats[u]
		proto, name := "hls", "HLS"
		switch f.Format {
		case "flv":
			proto, name = "flv", "FLV"
		case "fmp4":
			name = "HLS-fMP4"
		case "ts":
			name = "HLS-TS"
		case "":
			if path, _, _ := strings.Cut(u, "?"); strings.HasSuffix(strings.ToLower(path), ".flv") {
				proto, name = "flv", "FLV"
			}
		}
		if f.Codec != "" {
			name += " " + strings.ToUpper(f.Codec)
		}
		lines = append(lines, live.Line{
			ID:       id,
			Label:    fmt.Sprintf("%d · %s", i+1, name),
			URL:      u,
			Protocol: proto,
			Headers:  headers,
		})
	}
	lines[activeIdx].Active = true
	var flvURL, hlsURL string
	for _, line := range lines {
		if line.Protocol == "flv" && (flvURL == "" || line.Active) {
			flvURL = line.URL
		}
		if line.Protocol == "hls" && (hlsURL == "" || line.Active) {
			hlsURL = line.URL
		}
	}
	return live.StreamPlan{
		Platform:   live.PlatformBili,
		RoomID:     req.RoomID,
		RealRoomID: realStr,
		Title:      pb.Title,
		Anchor:     pb.UName,
		AnchorID:   anchorID,
		Avatar:     pb.Face,
		Category:   pb.AreaName,
		State:      live.StateLive,
		FlvURL:     flvURL,
		HlsURL:     hlsURL,
		Referer:    referer,
		Headers:    headers,
		Qualities:  qs,
		Lines:      lines,
	}, nil
}

func (p *biliProvider) ConnectDanmaku(ctx context.Context, roomID string, onMsg func(live.DanmakuMsg)) error {
	if p.h.bili == nil {
		return errors.New("livehub: Bilibili service not configured")
	}
	rid, err := strconv.ParseInt(strings.TrimSpace(roomID), 10, 64)
	if err != nil || rid <= 0 {
		return errors.New("livehub: invalid Bilibili room ID")
	}
	if info, err := p.h.bili.LiveRoomInfo(ctx, rid); err == nil && info.RoomID > 0 {
		rid = info.RoomID
	}
	var emitMu sync.Mutex
	emit := func(m live.DanmakuMsg) {
		if onMsg == nil {
			return
		}
		emitMu.Lock()
		defer emitMu.Unlock()
		if ctx.Err() != nil {
			return
		}
		onMsg(m)
	}
	emitBiliSC := func(ev bili.LiveEvent, backfill bool) {
		priceCNY := live.NormalizeSuperChatPrice(ev.PriceCNY)
		priceInt := int(priceCNY)
		txt := ev.Text
		if priceCNY > 0 {
			txt = fmt.Sprintf("[SC %s] %s", live.FormatSuperChatPrice(priceCNY), txt)
		} else {
			txt = "[SC] " + txt
		}
		at := ev.StartAt
		if at.IsZero() {
			at = time.Now()
		}
		emit(live.DanmakuMsg{
			ID:                ev.ID,
			Platform:          live.PlatformBili,
			User:              ev.User,
			Author:            ev.Author,
			Text:              txt,
			Color:             0xfbbf24,
			SuperChat:         true,
			SuperChatBackfill: backfill,
			Price:             priceInt,
			PriceCNY:          priceCNY,
			DurationSec:       ev.DurationSec,
			ExpiresAt:         ev.ExpiresAt,
			HeaderColor:       ev.HeaderColor,
			At:                at,
		})
	}
	stop, err := p.h.bili.LiveConnect(ctx, rid, func(ev bili.LiveEvent) {
		switch ev.Kind {
		case bili.LiveEventDanmaku:
			if strings.TrimSpace(ev.Text) == "" {
				return
			}
			emit(live.DanmakuMsg{
				Platform: live.PlatformBili,
				User:     ev.User,
				Author:   ev.Author,
				Text:     ev.Text,
				Color:    ev.Color,
				At:       time.Now(),
			})
		case bili.LiveEventSuperChat:
			emitBiliSC(ev, false)
		case bili.LiveEventSuperChatDelete:
			for _, delID := range ev.DeletedIDs {
				if strings.TrimSpace(delID) == "" {
					continue
				}
				emit(live.DanmakuMsg{
					ID:              delID,
					Platform:        live.PlatformBili,
					SuperChat:       true,
					SuperChatDelete: true,
					At:              time.Now(),
				})
			}
		}
	})
	if err != nil {
		live.NotifyDanmakuStatus(ctx, false, err)
		return err
	}
	live.NotifyDanmakuStatus(ctx, true, nil)
	var backfillWG sync.WaitGroup
	if fetcher, ok := p.h.bili.(BiliSuperChatFetcher); ok && onMsg != nil {
		backfillWG.Add(1)
		go func() {
			defer backfillWG.Done()
			fctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			items, ferr := fetcher.LiveSuperChats(fctx, rid)
			if ferr != nil || ctx.Err() != nil {
				return
			}
			for _, ev := range items {
				if ctx.Err() != nil {
					return
				}
				emitBiliSC(ev, true)
			}
		}()
	}
	<-ctx.Done()
	if stop != nil {
		stop()
	}
	backfillWG.Wait()
	return ctx.Err()
}

type douyinProvider struct {
	h *Hub
}

func (p *douyinProvider) Platform() live.Platform { return live.PlatformDouyin }

func (p *douyinProvider) CheckStatus(ctx context.Context, roomID string) (live.RoomStatus, error) {
	if p.h.dy == nil {
		return live.RoomStatus{}, errors.New("livehub: Douyin client not configured")
	}
	v, err := p.h.dy.LiveRoom(ctx, strings.TrimSpace(roomID))
	if errors.Is(err, dy.ErrLiveEnded) {
		return live.RoomStatus{
			Platform:  live.PlatformDouyin,
			RoomID:    roomID,
			Title:     v.Desc,
			Anchor:    v.Author,
			Cover:     v.Cover,
			Avatar:    v.Avatar,
			State:     live.StateOffline,
			CheckedAt: time.Now(),
		}, nil
	}
	if err != nil {
		return live.RoomStatus{}, err
	}
	realID := roomID
	if v.Live != nil && v.Live.RoomID != "" {
		realID = v.Live.RoomID
	}
	return live.RoomStatus{
		Platform:   live.PlatformDouyin,
		RoomID:     roomID,
		RealRoomID: realID,
		Title:      v.Desc,
		Anchor:     v.Author,
		Cover:      v.Cover,
		Avatar:     v.Avatar,
		State:      live.StateLive,
		StartedAt:  douyinStartedAt(realID),
		CheckedAt:  time.Now(),
	}, nil
}

// douyinStartedAt is when a Douyin broadcast began. The web API leaves its
// create_time 0, but each broadcast is a room of its own, whose ID holds the
// second it was made in its upper half: 7 to 73 s before the create_time the
// share page gives, on ten rooms on air (2026-12-31).
func douyinStartedAt(roomID string) time.Time {
	id, _ := strconv.ParseInt(roomID, 10, 64)
	if sec := id >> 32; sec > 1_400_000_000 { // not a web_rid, nor a made-up ID
		return time.Unix(sec, 0)
	}
	return time.Time{}
}

func (p *douyinProvider) ResolveStream(ctx context.Context, req live.StreamRequest) (live.StreamPlan, error) {
	if p.h.dy == nil {
		return live.StreamPlan{}, errors.New("livehub: Douyin client not configured")
	}
	webRID := strings.TrimSpace(req.RoomID)
	v, err := p.h.dy.LiveRoom(ctx, webRID)
	referer := "https://live.douyin.com/"
	headers := map[string]string{"Referer": referer, "User-Agent": live.DesktopUA}
	// Only Douyin saying the room ended is 未开播: a request it refused or
	// that failed says nothing of the room, and stays an error to retry (#947).
	if err != nil && !errors.Is(err, dy.ErrLiveEnded) {
		return live.StreamPlan{}, err
	}
	if err != nil || v.Live == nil || v.Live.Ended {
		return live.StreamPlan{
			Platform: live.PlatformDouyin,
			RoomID:   webRID,
			Title:    v.Desc,
			Anchor:   v.Author,
			State:    live.StateOffline,
			Referer:  referer,
			Headers:  headers,
		}, nil
	}

	streams := make([]dy.LiveStream, 0, len(v.Live.Streams))
	for _, st := range v.Live.Streams {
		if !req.SupportsHEVC && strings.EqualFold(st.Codec, "hevc") && !st.H264 {
			continue
		}
		streams = append(streams, st)
	}
	if len(streams) == 0 {
		streams = v.Live.Streams
	}
	if len(streams) == 0 {
		return live.StreamPlan{
			Platform:   live.PlatformDouyin,
			RoomID:     webRID,
			RealRoomID: v.Live.RoomID,
			Title:      v.Desc,
			Anchor:     v.Author,
			State:      live.StateLive,
			HlsURL:     v.Live.HLS,
			Referer:    referer,
			Headers:    headers,
		}, nil
	}

	selectedIdx := 0
	if req.QualityID != "" {
		for i, st := range streams {
			id := firstNonEmpty(st.SDKKey, st.Name)
			if strings.EqualFold(id, req.QualityID) || st.Name == req.QualityID {
				selectedIdx = i
				break
			}
		}
	} else if !req.AutoHighest && len(streams) > 1 {
		selectedIdx = min(1, len(streams)-1)
	}

	qs := make([]live.Quality, 0, len(streams))
	for i, st := range streams {
		id := firstNonEmpty(st.SDKKey, st.Name)
		label := firstNonEmpty(st.Name, st.SDKKey)
		qs = append(qs, live.Quality{
			ID:     id,
			Label:  label,
			Active: i == selectedIdx,
		})
	}

	sel := streams[selectedIdx]
	codec := firstNonEmpty(sel.Codec, "h264")
	type cand struct {
		id, label, url, proto string
	}
	var cands []cand
	if sel.FLV != "" {
		cands = append(cands, cand{"flv", "极速 FLV 主线", sel.FLV, "flv"})
	}
	if sel.BackupFLV != "" {
		cands = append(cands, cand{"flv-backup", "极速 FLV 备线", sel.BackupFLV, "flv"})
	}
	if sel.URL != "" {
		cands = append(cands, cand{"hls", "稳定 HLS 主线", sel.URL, "hls"})
	}
	if sel.BackupURL != "" {
		cands = append(cands, cand{"hls-backup", "稳定 HLS 备线", sel.BackupURL, "hls"})
	}

	activeLine := 0
	for i, c := range cands {
		if req.LineID != "" && c.id == req.LineID {
			activeLine = i
			break
		}
	}
	lines := make([]live.Line, 0, len(cands))
	for i, c := range cands {
		lines = append(lines, live.Line{
			ID:       c.id,
			Label:    c.label,
			URL:      c.url,
			Protocol: c.proto,
			Codec:    codec,
			Headers:  headers,
			Active:   i == activeLine,
		})
	}

	flvPrimary := sel.FLV
	flvFallback := sel.BackupFLV
	hlsPrimary := firstNonEmpty(sel.URL, v.Live.HLS)
	if activeLine < len(cands) {
		picked := cands[activeLine]
		if picked.proto == "flv" {
			flvPrimary = picked.url
		} else {
			hlsPrimary = picked.url
			flvPrimary = ""
		}
	}
	if req.SupportsHEVC && req.LineID == "" && sel.OriginalFLV != "" && flvPrimary == sel.FLV {
		// The anchor's own push before Douyin's H.264 re-encode of it (#888).
		flvPrimary, flvFallback = sel.OriginalFLV, sel.FLV
	}

	return live.StreamPlan{
		Platform:       live.PlatformDouyin,
		RoomID:         webRID,
		RealRoomID:     v.Live.RoomID,
		Title:          v.Desc,
		Anchor:         v.Author,
		State:          live.StateLive,
		FlvURL:         flvPrimary,
		FlvFallbackURL: flvFallback,
		HlsURL:         hlsPrimary,
		Referer:        referer,
		Headers:        headers,
		Qualities:      qs,
		Lines:          lines,
	}, nil
}

func (p *douyinProvider) ConnectDanmaku(ctx context.Context, roomID string, onMsg func(live.DanmakuMsg)) error {
	if p.h.dy == nil {
		return errors.New("livehub: Douyin client not configured")
	}
	v, err := p.h.dy.LiveRoom(ctx, strings.TrimSpace(roomID))
	if err != nil {
		return err
	}
	if v.Live == nil || v.Live.RoomID == "" {
		return errors.New("livehub: Douyin room offline")
	}

	emitBatch := func(msgs []dy.LiveMessage) {
		now := time.Now()
		for _, m := range msgs {
			if m.GiftCount > 0 || strings.TrimSpace(m.Text) == "" {
				continue
			}
			onMsg(live.DanmakuMsg{
				ID:       strconv.FormatUint(m.ID, 10),
				Platform: live.PlatformDouyin,
				Author:   live.NewChatAuthor(live.PlatformDouyin, m.Avatar, m.Badges...),
				User:     m.User,
				Text:     m.Text,
				At:       now,
			})
		}
	}

	runSignedInPoll := func() error {
		poll := p.h.dy.LivePoll(*v.Live)
		reportedOnline := false
		for {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			msgs, wait, perr := poll(ctx)
			if perr != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				live.NotifyDanmakuStatus(ctx, false, perr)
				reportedOnline = false
				wait = 3 * time.Second
			} else {
				if !reportedOnline {
					reportedOnline = true
					live.NotifyDanmakuStatus(ctx, true, nil)
				}
				emitBatch(msgs)
			}
			if wait <= 0 {
				wait = 1500 * time.Millisecond
			}
			t := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				t.Stop()
				return ctx.Err()
			case <-t.C:
			}
		}
	}

	// A signed-in session polls over plain HTTP, with no WebView for the signature.
	if p.h.dy.SignedIn() && (p.h.douyinGuest == nil || !p.h.douyinGuest()) {
		return runSignedInPoll()
	}

	if p.h.douyinWSSign != nil {
		stop, err := p.h.dy.LiveConnectWS(ctx, dy.LiveWSConfig{
			RoomID: v.Live.RoomID,
			WebRID: v.Live.WebRID,
			Sign:   p.h.douyinWSSign,
		}, emitBatch)
		if err == nil {
			live.NotifyDanmakuStatus(ctx, true, nil)
			<-ctx.Done()
			stop()
			return ctx.Err()
		}
		live.NotifyDanmakuStatus(ctx, false, err)
		return err
	}

	return runSignedInPoll()
}

func mapBiliLiveState(status int) live.LiveState {
	switch status {
	case 1:
		return live.StateLive
	case 2:
		return live.StateReplay
	default:
		return live.StateOffline
	}
}

func mapStateString(s string) live.LiveState {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "live":
		return live.StateLive
	case "replay":
		return live.StateReplay
	case "offline":
		return live.StateOffline
	default:
		return live.StateUnknown
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
