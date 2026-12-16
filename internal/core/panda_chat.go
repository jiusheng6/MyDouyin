package core

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"sync"
	"time"

	"douyin/internal/live"
	"douyin/internal/live/pandalive"
)

// A domain-separated HMAC of the web session, set only by the private
// gateway after its same-origin checks. Never return this value to callers.
const pandaChatHeader = "X-MyDouyin-Chat-Session"

type pandaChatRegistry struct {
	mu     sync.Mutex
	active map[string]pandaChatLease
	recent map[[32]byte]time.Time
}

type pandaChatLease struct {
	room, owner     string
	socket, account context.Context
}

type pandaChatSubscription struct {
	mode         *liveMode
	room, owner  string
	ctx, account context.Context
	id           string
	cancel       context.CancelFunc
}

type pandaChatStatus struct {
	Type    string `json:"type"`
	Online  bool   `json:"online"`
	CanSend bool   `json:"canSend"`
	ChatID  string `json:"chatId,omitempty"`
}

// Each successful upstream subscription gets a fresh capability. The
// callback and cleanup run serially on the provider's receive loop.
func (s *pandaChatSubscription) clear() {
	if s.cancel == nil {
		return
	}
	s.cancel()
	reg := &s.mode.pandaChats
	reg.mu.Lock()
	delete(reg.active, s.id)
	reg.mu.Unlock()
	s.cancel, s.id = nil, ""
}

func (s *pandaChatSubscription) status(online bool) pandaChatStatus {
	s.clear()
	out := pandaChatStatus{Type: "pandaStatus", Online: online}
	if !online || s.owner == "" || s.mode.pandaLogin.file == "" || s.ctx.Err() != nil ||
		s.account == nil || s.account.Err() != nil || !s.mode.hub.CanSendDanmaku(live.PlatformPandaLive) ||
		!s.mode.hub.CanSendDanmakuTo(live.PlatformPandaLive, s.room) {
		return out
	}
	var nonce [16]byte
	rand.Read(nonce[:])
	s.id = hex.EncodeToString(nonce[:])
	ctx, cancel := context.WithCancel(s.ctx)
	s.cancel = cancel
	reg := &s.mode.pandaChats
	reg.mu.Lock()
	if reg.active == nil {
		reg.active = make(map[string]pandaChatLease)
	}
	reg.active[s.id] = pandaChatLease{room: s.room, owner: s.owner, socket: ctx, account: s.account}
	reg.mu.Unlock()
	out.CanSend, out.ChatID = true, s.id
	return out
}

type pandaChatRequest struct {
	RoomID string `json:"roomId"`
	ChatID string `json:"chatId"`
	Text   string `json:"text"`
}

func pandaChatDenied() *Error {
	return &Error{Status: http.StatusForbidden, Code: "chat_unavailable", Message: "请确认 PandaLive 账号已授权，并重新连接本直播间弹幕", Action: ActionNone}
}

func (c *Core) sendPandaChat(r *http.Request) (any, error) {
	owner := r.Header.Get(pandaChatHeader)
	if owner == "" || r.URL.RawQuery != "" {
		return nil, pandaChatDenied()
	}
	var req pandaChatRequest
	ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	b, err := io.ReadAll(io.LimitReader(r.Body, 4097))
	if ct != "application/json" || err != nil || len(b) > 4096 ||
		json.Unmarshal(b, &req, json.RejectUnknownMembers(true)) != nil ||
		!live.ValidPandaLiveID(req.RoomID) || len(req.ChatID) != 32 || pandalive.ValidateChatText(req.Text) != nil {
		return nil, errBadRequest("请提交有效的直播间、连接标识和单行纯文本弹幕")
	}
	req.Text = strings.TrimSpace(req.Text)
	a, err := c.modeLocked(ModeLive)
	m, ok := a.(*liveMode)
	if err != nil || !ok || m.pandaLogin.file == "" {
		return nil, pandaChatDenied()
	}
	lease, err := m.pandaChats.claim(owner, req)
	if err != nil {
		return nil, err
	}
	defer m.pandaChats.finish(req)
	// The account was restored when the socket subscribed. Do not load a
	// new account here or let a sign-in race a post from the previous one.
	m.pandaLogin.mu.Lock()
	defer m.pandaLogin.mu.Unlock()
	if !m.pandaLogin.loaded || m.hub.PandaLiveAccount() == "" || !m.hub.CanSendDanmaku(live.PlatformPandaLive) ||
		!m.hub.CanSendDanmakuTo(live.PlatformPandaLive, req.RoomID) {
		return nil, pandaChatDenied()
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	stop := context.AfterFunc(lease.socket, cancel)
	defer stop()
	if ctx.Err() != nil || lease.account.Err() != nil || lease.socket.Err() != nil {
		return nil, pandaChatDenied()
	}
	_, err = m.hub.SendDanmaku(ctx, live.PlatformPandaLive, req.RoomID, req.Text)
	if err != nil {
		if errors.Is(err, live.ErrChatSignedOut) || errors.Is(err, live.ErrChatLoginExpired) || pandalive.IsLoginExpired(err) {
			return nil, pandaChatDenied()
		}
		// A lost reply may still mean the post succeeded. Never ask a client
		// to automatically retry and never forward a provider error body.
		return nil, &Error{Status: http.StatusBadGateway, Code: "chat_send_failed", Message: "未能确认发送结果，请先查看直播消息", Action: ActionNone}
	}
	return map[string]bool{"ok": true}, nil
}

// The account sends at most once for the same room/text in five seconds,
// including duplicates from another tab or after a reconnect. Retain no text.
func (reg *pandaChatRegistry) claim(owner string, req pandaChatRequest) (pandaChatLease, error) {
	reg.mu.Lock()
	defer reg.mu.Unlock()
	s, ok := reg.active[req.ChatID]
	if !ok || s.owner != owner || s.room != req.RoomID || s.socket.Err() != nil || s.account.Err() != nil {
		return pandaChatLease{}, pandaChatDenied()
	}
	now := time.Now()
	key := req.digest()
	for k, until := range reg.recent {
		if until.IsZero() && k != key {
			return pandaChatLease{}, &Error{Status: http.StatusTooManyRequests, Code: "chat_pending", Message: "请等待上一条弹幕发送完成", Action: ActionNone}
		}
		if !until.IsZero() && !now.Before(until) {
			delete(reg.recent, k)
		}
	}
	if _, exists := reg.recent[key]; exists {
		return pandaChatLease{}, &Error{Status: http.StatusTooManyRequests, Code: "chat_duplicate", Message: "刚刚已提交相同弹幕，请勿重复发送", Action: ActionNone}
	}
	if reg.recent == nil {
		reg.recent = make(map[[32]byte]time.Time)
	}
	reg.recent[key] = time.Time{} // in flight, including while waiting for a login change
	return s, nil
}

func (req pandaChatRequest) digest() [32]byte {
	return sha256.Sum256([]byte(strings.ToLower(req.RoomID) + "\x00" + req.Text))
}

func (reg *pandaChatRegistry) finish(req pandaChatRequest) {
	reg.mu.Lock()
	defer reg.mu.Unlock()
	reg.recent[req.digest()] = time.Now().Add(5 * time.Second)
}
