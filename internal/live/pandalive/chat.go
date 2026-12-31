package pandalive

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"douyin/internal/live"
)

// The Korean web player uses Centrifugo's numeric JSON protocol. The
// destination is fixed, never taken from a room or a server message.
const (
	chatSocket    = "wss://chat-ws.neolive.kr/connection/websocket"
	chatConnect   = 0
	chatSubscribe = 1
	chatPing      = 7
	chatRefresh   = 10
	chatTimeout   = 10 * time.Second
)

var (
	errChatUnavailable = errors.New("PandaLive 当前直播间未开放弹幕")
	errChatInterrupted = errors.New("PandaLive 弹幕连接中断")
	errChatDenied      = errors.New("PandaLive 弹幕验证失败")
)

// ConnectDanmaku receives public comments only. Bind all retries to the
// original account, including the guest session before a sign-in.
func (p *Provider) ConnectDanmaku(ctx context.Context, roomID string, onMsg func(live.DanmakuMsg)) error {
	if !live.ValidPandaLiveID(strings.TrimSpace(roomID)) {
		return errors.New("PandaLive 主播 ID 无效")
	}
	p.mu.RLock()
	s, lifetime := p.current, p.chatCtx
	p.mu.RUnlock()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(lifetime, cancel)
	defer stop()
	for delay := time.Second; ; delay = min(30*time.Second, delay*2) {
		start := time.Now()
		err := p.chatSession(ctx, s, roomID, onMsg)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if lifetime.Err() != nil {
			return context.Canceled
		}
		live.NotifyDanmakuStatus(ctx, false, err)
		if !errors.Is(err, errChatInterrupted) {
			return err
		}
		if time.Since(start) > time.Minute {
			delay = time.Second
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
	}
}

// Never forward an API message, WebSocket close reason or response body
// to the status callback. Clients may log the error.
func chatError(err error) error {
	switch err {
	case errUnverified, errExpired, errRestricted, errCastEnd:
		return err
	}
	var network *url.Error
	if err == errUnconfirmed || errors.Is(err, context.DeadlineExceeded) || errors.As(err, &network) {
		return errChatInterrupted
	}
	return errChatDenied
}

type chatCommand struct {
	ID     int               `json:"id"`
	Method int               `json:"method,omitempty"`
	Params map[string]string `json:"params,omitempty"`
}

type chatReply struct {
	ID     int
	Error  *struct{ Code int }
	Result struct {
		Client  string
		Expires bool
		TTL     int
		Type    int
		Channel string
		Data    json.RawMessage
	}
}

func (p *Provider) chatSession(ctx context.Context, s *session, roomID string, onMsg func(live.DanmakuMsg)) error {
	var plan live.StreamPlan
	var room *response
	if g := chatGrant(ctx); g != nil {
		if !g.Matches(roomID) || s != g.s {
			return errChatDenied
		}
		plan.RoomID, plan.RealRoomID, plan.Referer = g.roomID, g.realID, g.referer
		copy := g.watch // refreshes mutate only this socket's token
		room = &copy
	} else {
		var err error
		plan, room, err = p.watch(ctx, s, roomID)
		if err != nil {
			return chatError(err)
		}
	}
	if room == nil {
		return errCastEnd
	}
	if room.PlayMode != "play" || room.ChatMode != "chat" || room.Token == "" || room.Channel != plan.RealRoomID {
		return errChatUnavailable
	}

	// Reuse the configured proxy transport but never send website cookies
	// or follow redirects to another host. The watch token is sent in-band.
	dialCtx, stop := context.WithTimeout(ctx, chatTimeout)
	conn, resp, err := websocket.Dial(dialCtx, chatSocket, &websocket.DialOptions{
		HTTPClient: p.guest.client,
		HTTPHeader: http.Header{"User-Agent": {live.DesktopUA}, "Origin": {origin}},
	})
	stop()
	if err != nil {
		if resp != nil && resp.StatusCode < 500 {
			return errChatDenied
		}
		return errChatInterrupted
	}
	defer conn.CloseNow()
	conn.SetReadLimit(1 << 20)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	// Reads stay active during idle periods and token refresh. The main
	// loop owns writes, deadlines and callbacks in wire order.
	packets := make(chan []byte)
	closed := make(chan error, 1)
	go func() {
		for {
			kind, data, err := conn.Read(ctx)
			if err != nil {
				code := websocket.CloseStatus(err)
				if code == websocket.StatusPolicyViolation || code >= 3500 {
					closed <- errChatDenied
				} else {
					closed <- errChatInterrupted
				}
				return
			}
			if kind != websocket.MessageText {
				continue
			}
			select {
			case packets <- data:
			case <-ctx.Done():
				return
			}
		}
	}()

	var seq, pending int
	var online bool
	var writer *chatWriter
	var writable bool
	var permissions <-chan struct{}
	var review <-chan time.Time
	checkPermission := func() {
		allowed, expiry := p.chatPermission(writer)
		review = nil
		if !allowed && expiry > 0 {
			review = time.After(time.Until(time.UnixMilli(expiry)))
		}
		if writable != allowed && ctx.Err() == nil {
			writable = allowed
			live.NotifyDanmakuStatus(ctx, true, nil)
		}
	}
	var refresh time.Time
	timer := time.NewTimer(chatTimeout)
	defer timer.Stop()
	send := func(method int, params map[string]string) error {
		seq++
		pending = method
		wctx, stop := context.WithTimeout(ctx, chatTimeout)
		defer stop()
		if wsjson.Write(wctx, conn, chatCommand{ID: seq, Method: method, Params: params}) != nil {
			return errChatInterrupted
		}
		timer.Reset(chatTimeout)
		return nil
	}
	if err := send(chatConnect, map[string]string{"token": room.Token, "name": "js"}); err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-closed:
			return err
		case <-permissions:
			checkPermission()
		case <-review:
			checkPermission()
		case <-timer.C:
			if pending >= 0 {
				return errChatInterrupted
			}
			if !refresh.IsZero() && !time.Now().Before(refresh) {
				var next response
				form := url.Values{"token": {room.Token}, "channel": {room.Channel}}
				rctx, stop := context.WithTimeout(ctx, chatTimeout)
				err := p.postCurrent(rctx, s, "chat/refresh_token", plan.Referer, form, &next)
				stop()
				if err != nil {
					return chatError(err)
				}
				if next.Token == "" {
					return errChatDenied
				}
				room.Token = next.Token
				if err := send(chatRefresh, map[string]string{"token": room.Token}); err != nil {
					return err
				}
			} else if err := send(chatPing, nil); err != nil {
				return err
			}
		case data := <-packets:
			// Centrifugo batches replies with newlines in one frame.
			for line := range bytes.SplitSeq(data, []byte{'\n'}) {
				var reply chatReply
				if len(line) == 0 || json.Unmarshal(line, &reply) != nil {
					continue
				}
				if ctx.Err() != nil || p.session() != s {
					return context.Canceled
				}
				r := reply.Result
				if reply.ID == 0 {
					if !online || r.Channel != room.Channel {
						continue
					}
					if r.Type == 3 { // server unsubscribe
						return errChatDenied
					}
					if r.Type == 0 {
						p.updateChatAccess(writer, r.Data)
						if err := s.chatPublication(r.Data, onMsg); err != nil {
							return err
						}
					}
					continue
				}
				if reply.ID != seq || pending < 0 {
					continue
				}
				if reply.Error != nil {
					if reply.Error.Code == 109 { // expired token, recheck watch permissions
						return errChatInterrupted
					}
					return errChatDenied
				}
				if pending == chatConnect || pending == chatRefresh {
					refresh = time.Time{}
					if r.Expires && r.TTL > 0 {
						refresh = time.Now().Add(time.Duration(min(r.TTL, 86400)) * time.Second * 9 / 10)
					}
				}
				switch pending {
				case chatConnect:
					if r.Client == "" {
						return errChatDenied
					}
					if err := send(chatSubscribe, map[string]string{"channel": room.Channel}); err != nil {
						return err
					}
					continue
				case chatSubscribe:
					online = true
					writer = p.registerWriter(ctx, s, plan, room)
					defer p.removeWriter(writer)
					if writer != nil {
						writable, _ = p.chatPermission(writer)
						permissions = writer.changed
					}
					live.NotifyDanmakuStatus(ctx, true, nil)
				case chatRefresh:
					if writer != nil {
						p.mu.Lock()
						writer.token = room.Token
						p.mu.Unlock()
					}
				}
				pending = -1
				wait := 25 * time.Second
				if !refresh.IsZero() {
					wait = min(wait, time.Until(refresh))
				}
				timer.Reset(wait)
			}
		}
	}
}

func chatMemberIndex(raw json.RawMessage) int64 {
	id, _ := strconv.ParseInt(strings.Trim(string(raw), `"`), 10, 64)
	return id
}

// Decorations are optional and may be sent as flags or objects. Decode
// them separately so an unexpected type cannot discard the publication.
func chatString(raw json.RawMessage) string {
	var value string
	if len(raw) > 0 && raw[0] == '"' {
		_ = json.Unmarshal(raw, &value)
	}
	return value
}

func (s *session) chatPublication(raw []byte, onMsg func(live.DanmakuMsg)) error {
	var pub struct {
		Offset uint64
		Data   struct {
			Type, NK                  string
			UserImg, Avatar, ThumbURL json.RawMessage
			BadgeIcon, LevelIcon      json.RawMessage
			Lev, Message              json.RawMessage
		}
	}
	if json.Unmarshal(raw, &pub) != nil {
		return nil
	}
	switch pub.Data.Type {
	case "RoomEnd":
		return errCastEnd
	case "ServiceCastBlock":
		return errChatDenied
	case "personal":
		var notice struct{ Name string }
		if json.Unmarshal(pub.Data.Message, &notice) == nil && (notice.Name == "UserStop" || notice.Name == "OverLapLogin") {
			return errChatDenied
		}
		return nil
	case "MemberKickOut", "ModifyRoom":
		// These are broadcast to everyone, including title changes and
		// moderation of other viewers. Stop only if our access is affected.
		raw := pub.Data.Message
		var encoded string
		if json.Unmarshal(raw, &encoded) == nil {
			raw = []byte(encoded)
		}
		if pub.Data.Type == "ModifyRoom" {
			room := broadcast{Type: "free"}
			if json.Unmarshal(raw, &room) != nil {
				return errChatDenied
			}
			return s.access(room)
		}
		var target struct{ Idx json.RawMessage }
		if json.Unmarshal(raw, &target) != nil {
			return errChatDenied
		}
		if id := chatMemberIndex(target.Idx); id <= 0 || id == s.idx || (s.name != "" && s.idx <= 0) {
			return errChatDenied
		}
		return nil
	case "chatter", "manager", "bj", "support":
	default:
		return nil
	}
	var body string
	if json.Unmarshal(pub.Data.Message, &body) != nil || strings.TrimSpace(body) == "" || onMsg == nil {
		return nil
	}
	msg := live.DanmakuMsg{Platform: live.PlatformPandaLive, User: strings.TrimSpace(pub.Data.NK), Text: strings.TrimSpace(body), At: time.Now()}
	d := pub.Data
	var avatar string
	for _, field := range []json.RawMessage{d.UserImg, d.Avatar, d.ThumbURL} {
		if avatar = chatString(field); avatar != "" {
			break
		}
	}
	role := live.ChatBadge{Icon: chatString(d.BadgeIcon)}
	switch d.Type {
	case "manager":
		role.Label = "房管"
	case "bj":
		role.Label = "主播"
	case "support":
		role.Label = "支持者"
	}
	level := live.ChatBadge{Icon: chatString(d.LevelIcon)}
	if n := chatMemberIndex(d.Lev); n > 0 && n <= 999 {
		level.Label = "Lv." + strconv.FormatInt(n, 10)
	}
	msg.Author = live.NewChatAuthor(live.PlatformPandaLive, avatar, role, level)
	if pub.Offset > 0 {
		msg.ID = strconv.FormatUint(pub.Offset, 10)
	}
	onMsg(msg)
	return nil
}
