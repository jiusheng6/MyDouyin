package pandalive

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"douyin/internal/live"
)

// RemoteTransport is authenticated to one MyDouyin Web instance. The transport
// owns the gateway session and must not follow redirects to other origins.
// All path arguments are origin-relative. WebSocket calls onMessage(nil) after
// its handshake and stops reading when ctx is canceled. Only transient
// transport errors should implement Retryable() bool and return true.
type RemoteTransport interface {
	JSON(ctx context.Context, method, path string, body, out any) error
	LocalURL(path string) (string, error)
	WebSocket(ctx context.Context, path string, onMessage func([]byte)) error
}

// Remote owns the requests, chat connections and media leases for a single
// selection of the server. It has no reference to the local provider or jar.
type Remote struct {
	t        RemoteTransport
	lifetime context.Context
	cancel   context.CancelFunc
	chatMu   sync.Mutex
	chats    map[*remoteSubscription]struct{}
}

var _ live.Provider = (*Remote)(nil)

func NewRemote(t RemoteTransport) *Remote {
	ctx, cancel := context.WithCancel(context.Background())
	return &Remote{t: t, lifetime: ctx, cancel: cancel}
}

func (*Remote) Platform() live.Platform { return live.PlatformPandaLive }
func (p *Remote) Close()                { p.cancel() }

var (
	ErrAwaitingChat      = errors.New("已连接服务器，等待 PandaLive 弹幕")
	errRemoteInvalid     = errors.New("PandaLive 服务器返回的直播信息无效")
	errRemoteUnavailable = errors.New("PandaLive 远程服务未就绪，请检查服务器设置")
	remoteSessionID      = regexp.MustCompile(`^sess-[A-Za-z0-9_-]{1,64}$`)
)

func (p *Remote) bind(parent context.Context) (context.Context, func()) {
	ctx, cancel := context.WithCancel(parent)
	stop := context.AfterFunc(p.lifetime, cancel)
	if p.lifetime.Err() != nil {
		cancel()
	}
	return ctx, func() { stop(); cancel() }
}

func (p *Remote) request(ctx context.Context, method, path string, body, out any) error {
	if p.t == nil {
		return errRemoteUnavailable
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := p.t.JSON(ctx, method, path, body, out); err != nil {
		return err
	}
	if err := p.lifetime.Err(); err != nil {
		return err
	}
	return ctx.Err()
}

// RemoteAccount queries server-confirmed identity and age status without
// changing the saved desktop login or sending any PandaLive credentials.
func RemoteAccount(ctx context.Context, t RemoteTransport) (string, bool, error) {
	if t == nil {
		return "", false, errRemoteUnavailable
	}
	var a struct {
		SignedIn, Verified bool
		Account            string
	}
	if err := t.JSON(ctx, http.MethodGet, "/api/v1/auth/live/pandalive", nil, &a); err != nil {
		return "", false, err
	}
	name := strings.TrimSpace(a.Account)
	if !a.SignedIn || name == "" {
		return "", false, nil
	}
	return name, a.Verified, nil
}

func (p *Remote) Balance(ctx context.Context, account string) (int64, error) {
	ctx, done := p.bind(ctx)
	defer done()
	var result struct {
		SignedIn bool
		Account  string
		Balance  *int64
	}
	if err := p.request(ctx, http.MethodGet, "/api/v1/auth/live/pandalive?balance=1", nil, &result); err != nil {
		return 0, err
	}
	if !result.SignedIn {
		return 0, errNotSignedIn
	}
	// Another device may have replaced the gateway's login while this pane was open.
	if account == "" || strings.TrimSpace(result.Account) != account || result.Balance == nil || *result.Balance < 0 {
		return 0, ErrBalanceUnavailable
	}
	return *result.Balance, nil
}

// Only use same-origin paths returned by the gateway. In particular never use
// extra.rawCover, direct CDN URLs or upstream headers in the native player.
func (p *Remote) localURL(raw string, image bool) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.IsAbs() || u.Host != "" || u.User != nil || u.Fragment != "" || !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") {
		return "", errRemoteInvalid
	}
	if image {
		if u.Path != "/api/v1/image" || u.Query().Get("source") != "live" {
			return "", errRemoteInvalid
		}
	} else if !strings.HasPrefix(u.Path, "/media/") || strings.Contains(u.Path, "/../") || strings.Contains(u.Path, "\\") {
		return "", errRemoteInvalid
	}
	local, err := p.t.LocalURL(raw)
	if err != nil {
		return "", err
	}
	v, err := url.Parse(local)
	if err != nil || (v.Scheme != "http" && v.Scheme != "https") || v.User != nil || v.Port() == "" {
		return "", errRemoteInvalid
	}
	ip, err := netip.ParseAddr(v.Hostname())
	if err != nil || !ip.IsLoopback() {
		return "", errRemoteInvalid
	}
	return local, nil
}

func (p *Remote) image(raw string) string {
	if raw == "" {
		return ""
	}
	s, _ := p.localURL(raw, true)
	return s
}

// Chat WebSockets are transparent. Accept either a CDN URL or a gateway
// image path, but only use its source URL, never an arbitrary relay path.
func chatImageSource(raw string) string {
	query, relative := strings.CutPrefix(raw, "/api/v1/image?")
	if !relative {
		return raw
	}
	q, err := url.ParseQuery(query)
	if err != nil || strings.Contains(query, "#") || len(q["source"]) != 1 || q.Get("source") != "live" || len(q["url"]) != 1 {
		return ""
	}
	return q.Get("url")
}

func (p *Remote) chatAuthor(avatar, label, icon string) *live.ChatAuthor {
	// Validate the platform origin before converting to trusted loopback URLs.
	a := live.NewChatAuthor(live.PlatformPandaLive, chatImageSource(avatar),
		live.ChatBadge{Label: label, Icon: chatImageSource(icon)})
	if a == nil {
		return nil
	}
	relay := func(raw string) string {
		if raw == "" {
			return ""
		}
		return p.image("/api/v1/image?source=live&url=" + url.QueryEscape(raw))
	}
	a.Avatar = relay(a.Avatar)
	for i := range a.Badges {
		a.Badges[i].Icon = relay(a.Badges[i].Icon)
	}
	return a
}

type remoteCard struct {
	Source, ID, Title, Author, Subtitle, Cover string
	Extra                                      struct {
		Platform                          live.Platform
		RoomID, Avatar                    string
		State                             live.LiveState
		Online                            int64
		IsAdult, Locked, PasswordRequired bool
		PandaRoomType                     live.PandaRoomType
		PandaReplay                       bool
		StartedAt                         time.Time
	}
}

func (p *Remote) room(c remoteCard) (live.SearchRoom, bool) {
	x := c.Extra
	if c.Source != "live" || x.Platform != live.PlatformPandaLive || !live.ValidPandaLiveID(x.RoomID) || c.ID != "pandalive:"+x.RoomID {
		return live.SearchRoom{}, false
	}
	r := live.SearchRoom{Platform: x.Platform, RoomID: x.RoomID, State: x.State, IsAdult: x.IsAdult, Locked: x.Locked, PasswordRequired: x.PasswordRequired, Title: c.Title, Anchor: c.Author}
	switch x.PandaRoomType {
	case "", live.PandaCharge, live.PandaFan:
		r.PandaRoomType = x.PandaRoomType
	default:
		return live.SearchRoom{}, false
	}
	if !r.Locked {
		r.PandaReplay = x.PandaReplay
		r.Avatar = p.image(x.Avatar)
		r.Cover = p.image(c.Cover)
		r.Category = c.Subtitle
		r.Online = x.Online
		r.StartedAt = x.StartedAt
	}
	return r, true
}

func (p *Remote) feed(ctx context.Context, channel, keyword string, page int) ([]live.SearchRoom, bool, error) {
	ctx, done := p.bind(ctx)
	defer done()
	q := url.Values{"channel": {channel}}
	if page > 1 {
		q.Set("cursor", strconv.Itoa(page))
	}
	if keyword = strings.TrimSpace(keyword); keyword != "" {
		q.Set("filter", url.Values{"q": {keyword}}.Encode())
	}
	var reply struct {
		Items   []remoteCard
		HasMore bool
	}
	if err := p.request(ctx, http.MethodGet, "/api/v1/modes/live/feed?"+q.Encode(), nil, &reply); err != nil {
		return nil, false, err
	}
	rooms := make([]live.SearchRoom, 0, len(reply.Items))
	for _, card := range reply.Items {
		if r, ok := p.room(card); ok && (channel != "adult_pandalive" || r.IsAdult) {
			rooms = append(rooms, r)
		}
	}
	return rooms, reply.HasMore, nil
}

func (p *Remote) Catalog(ctx context.Context, keyword string, page int) ([]live.SearchRoom, bool, error) {
	keyword = strings.TrimSpace(keyword)
	rooms, more, err := p.feed(ctx, "rec_pandalive", keyword, page)
	if err != nil || page != 1 || len(rooms) != 0 || !live.ValidPandaLiveID(keyword) {
		return rooms, more, err
	}
	// Pre-directory gateways can still resolve an offline creator by exact
	// ID. Ask the configured server only, never fall through to a local API.
	if st, e := p.CheckStatus(ctx, keyword); e == nil && st.State == live.StateOffline && strings.EqualFold(st.RoomID, keyword) {
		rooms = append(rooms, live.SearchRoom{Platform: st.Platform, RoomID: st.RoomID, State: st.State, Anchor: st.Anchor, Avatar: st.Avatar, Cover: st.Cover})
	}
	if p.lifetime.Err() != nil {
		return nil, false, context.Canceled
	}
	return rooms, more, ctx.Err()
}

func (p *Remote) Rooms(ctx context.Context, page int) ([]live.SearchRoom, bool, error) {
	return p.feed(ctx, "rec_pandalive", "", page)
}

func (p *Remote) AdultRooms(ctx context.Context, keyword string, page int) ([]live.SearchRoom, bool, error) {
	return p.feed(ctx, "adult_pandalive", keyword, page)
}

func (p *Remote) Following(ctx context.Context, page int) ([]live.SearchRoom, bool, error) {
	return p.feed(ctx, "following_pandalive", "", page)
}

// RemoteSubscriptions lists the server's saved rooms separately from both
// the website's bookmarks and the local desktop FollowStore.
func RemoteSubscriptions(ctx context.Context, t RemoteTransport) ([]live.SearchRoom, error) {
	p := NewRemote(t)
	defer p.Close()
	rooms, _, err := p.feed(ctx, "pandalive", "", 1)
	return rooms, err
}

func (p *Remote) SearchRooms(ctx context.Context, keyword string, limit int) ([]live.SearchRoom, error) {
	if limit <= 0 || strings.TrimSpace(keyword) == "" {
		return nil, nil
	}
	rooms, _, err := p.Catalog(ctx, keyword, 1)
	return rooms[:min(len(rooms), limit)], err
}

func (p *Remote) CheckStatus(ctx context.Context, id string) (live.RoomStatus, error) {
	id = strings.TrimSpace(id)
	if !live.ValidPandaLiveID(id) {
		return live.RoomStatus{}, errRemoteInvalid
	}
	ctx, done := p.bind(ctx)
	defer done()
	var detail struct{ Card remoteCard }
	path := "/api/v1/modes/live/detail?id=" + url.QueryEscape("pandalive:"+id)
	if err := p.request(ctx, http.MethodGet, path, nil, &detail); err != nil {
		return live.RoomStatus{}, err
	}
	r, ok := p.room(detail.Card)
	if !ok || !strings.EqualFold(id, r.RoomID) {
		return live.RoomStatus{}, errRemoteInvalid
	}
	return live.RoomStatus{Platform: r.Platform, RoomID: r.RoomID, State: r.State, Title: r.Title, PandaRoomType: r.PandaRoomType,
		PandaReplay: r.PandaReplay,
		Category:    r.Category, Anchor: r.Anchor, Avatar: r.Avatar, Cover: r.Cover, IsAdult: r.IsAdult, PasswordRequired: r.PasswordRequired, StartedAt: r.StartedAt, CheckedAt: time.Now()}, nil
}

// The stream outlives the short resolution context. Both the cell and a
// server switch can release it. Never block the UI or use a new transport.
func (p *Remote) lease(id string) func() {
	release := sync.OnceFunc(func() {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = p.t.JSON(ctx, http.MethodDelete, "/api/v1/play/"+id, nil, nil)
		}()
	})
	stop := context.AfterFunc(p.lifetime, release)
	return func() { stop(); release() }
}

func (p *Remote) ResolveStream(ctx context.Context, req live.StreamRequest) (live.StreamPlan, error) {
	id := strings.TrimSpace(req.RoomID)
	if !live.ValidPandaLiveID(id) {
		return live.StreamPlan{}, errRemoteInvalid
	}
	ctx, done := p.bind(ctx)
	defer done()
	body := map[string]any{"source": "live", "id": "pandalive:" + id, "quality": strings.TrimSpace(req.QualityID), "keepLive": true}
	password := roomPassword(ctx, id)
	if password != "" {
		body["pandaPassword"] = password
	}
	if req := admissionFrom(ctx); req.token != "" {
		body["pandaConfirm"] = req.token
	}
	var s struct {
		PandaReplay                                                                                bool
		Danmaku                                                                                    struct{ WSEndpoint string }
		Source, ID, SessionID, Title, Author, AuthorAvatar, Cover, Subtitle, StreamURL, StreamType string
		IsLive                                                                                     bool
		Qualities                                                                                  []live.Quality
	}
	err := p.request(ctx, http.MethodPost, "/api/v1/play", body, &s)
	var quote *Admission
	if errors.As(err, &quote) && !quote.ValidFor(id) {
		return live.StreamPlan{}, errRemoteInvalid
	}
	var apiErr interface{ APIErrorCode() string }
	if errors.As(err, &apiErr) {
		switch apiErr.APIErrorCode() {
		case "panda_password_required":
			err = ErrPasswordRequired
		case "panda_password_rejected":
			err = ErrPasswordRejected
		}
	}
	if !remoteSessionID.MatchString(s.SessionID) {
		if err != nil {
			return live.StreamPlan{}, err
		}
		return live.StreamPlan{}, errRemoteInvalid
	}
	release := p.lease(s.SessionID)
	if err != nil {
		release()
		return live.StreamPlan{}, err
	}
	if s.Source != "live" || !strings.EqualFold(s.ID, "pandalive:"+id) || !s.IsLive || s.StreamType != "hls" {
		release()
		return live.StreamPlan{}, errRemoteInvalid
	}
	stream, err := p.localURL(s.StreamURL, false)
	if err != nil {
		release()
		return live.StreamPlan{}, err
	}
	category, adult := strings.CutPrefix(s.Subtitle, "19+ · ")
	if g := chatGrant(ctx); g != nil && (password != "" || strings.Contains(s.Danmaku.WSEndpoint, "playSession="+s.SessionID)) {
		*g = ChatGrant{roomID: id, remoteSession: s.SessionID}
	}
	return live.StreamPlan{Platform: live.PlatformPandaLive, RoomID: id, State: live.StateLive, Title: s.Title,
		PandaReplay: s.PandaReplay,
		Anchor:      s.Author, Category: category, IsAdult: adult, Avatar: p.image(s.AuthorAvatar), Cover: p.image(s.Cover),
		HlsURL: stream, Qualities: s.Qualities, Release: release}, nil
}

func (p *Remote) ConnectDanmaku(ctx context.Context, id string, onMsg func(live.DanmakuMsg)) error {
	id = strings.TrimSpace(id)
	if !live.ValidPandaLiveID(id) {
		return errRemoteInvalid
	}
	if p.t == nil {
		return errRemoteUnavailable
	}
	ctx, done := p.bind(ctx)
	defer done()
	q := url.Values{"source": {"live"}, "roomId": {"pandalive:" + id}, "status": {"1"}}
	if g := chatGrant(ctx); g != nil && strings.EqualFold(g.roomID, id) && g.remoteSession != "" {
		q.Set("playSession", g.remoteSession)
	}
	path := "/api/v1/danmaku/ws?" + q.Encode()
	// A reconnect can itself fail to dial while the network is down. Keep
	// the budget across short-lived connections; a stable one resets it.
	established := false
	for retries := 0; ; retries++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := p.lifetime.Err(); err != nil {
			return err
		}
		opened, err := p.remoteChatAttempt(ctx, id, path, onMsg)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		live.NotifyDanmakuStatus(ctx, false, err)
		if !opened.IsZero() {
			established = true
			if time.Since(opened) >= time.Minute {
				retries = 0
			}
		}
		var transient interface{ Retryable() bool }
		if !established || retries >= 6 || errors.Is(err, context.Canceled) || !errors.As(err, &transient) || !transient.Retryable() {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(min(time.Second<<retries, 30*time.Second)):
		}
	}
}

func (p *Remote) remoteChatAttempt(ctx context.Context, roomID, path string, onMsg func(live.DanmakuMsg)) (time.Time, error) {
	var opened time.Time
	var online, reported bool
	var sub *remoteSubscription
	defer func() { p.removeChat(sub) }()
	err := p.t.WebSocket(ctx, path, func(data []byte) {
		if ctx.Err() != nil {
			return
		}
		if opened.IsZero() {
			opened = time.Now()
			// The initial handshake is only with the gateway. Older
			// servers don't report upstream status, so wait for real text.
			live.NotifyDanmakuStatus(ctx, false, ErrAwaitingChat)
		}
		var item struct {
			Type, ID, ChatID         string
			Online, CanSend          bool
			Text, User, Color        string
			Avatar, Badge, BadgeIcon json.RawMessage
			Mode                     uint8
		}
		if len(data) == 0 || json.Unmarshal(data, &item) != nil {
			return
		}
		if item.Type == "pandaStatus" {
			reported, online = true, item.Online
			p.removeChat(sub)
			sub = nil
			if online {
				if item.CanSend {
					sub = p.addChat(ctx, roomID, item.ChatID)
				}
				live.NotifyDanmakuStatus(ctx, true, nil)
			} else {
				live.NotifyDanmakuStatus(ctx, false, errChatInterrupted)
			}
			return
		}
		if item.Type != "" || strings.TrimSpace(item.Text) == "" || (reported && !online) {
			return
		}
		if !online {
			online = true
			live.NotifyDanmakuStatus(ctx, true, nil)
		}
		if onMsg == nil {
			return
		}
		var color uint64
		if len(item.Color) == 7 && item.Color[0] == '#' {
			color, _ = strconv.ParseUint(item.Color[1:], 16, 24)
		}
		onMsg(live.DanmakuMsg{Platform: live.PlatformPandaLive, ID: item.ID, User: item.User, Text: item.Text,
			Author: p.chatAuthor(chatString(item.Avatar), chatString(item.Badge), chatString(item.BadgeIcon)),
			Mode:   item.Mode, Color: uint32(color), At: time.Now()})
	})
	return opened, err
}
