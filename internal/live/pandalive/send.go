package pandalive

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"douyin/internal/live"
)

// MaxChatRunes is the app's limit for plain PandaLive comments.
const MaxChatRunes = 100

var (
	errChatText         = errors.New("PandaLive 仅支持单行普通文字弹幕")
	errChatLength       = errors.New("PandaLive 弹幕最多 100 个字")
	errChatNotConnected = errors.New("PandaLive 当前直播间尚未连接弹幕")
	errChatMuted        = errors.New("PandaLive 当前禁止发言")
	errChatTooFast      = errors.New("PandaLive 发言过于频繁，请稍后再试")
	errChatFiltered     = errors.New("PandaLive 弹幕未通过内容检查")
	errChatRules        = errors.New("暂时无法获取 PandaLive 发言规则，请稍后再试")
	errChatRejected     = errors.New("PandaLive 未接受这条弹幕")
)

func ValidateChatText(text string) error {
	if !utf8.ValidString(text) || strings.IndexFunc(text, unicode.IsControl) >= 0 || strings.ContainsAny(text, "\u2028\u2029") {
		return errChatText
	}
	text = strings.TrimSpace(text)
	if text == "" || strings.HasPrefix(text, "/") || strings.HasPrefix(text, "／") {
		return errChatText
	}
	if utf8.RuneCountInString(text) > MaxChatRunes {
		return errChatLength
	}
	return nil
}

// The web player's chat.send gate accepts verified members and signed-in
// members in global site mode. Room-specific access is checked separately.
func (r *response) canChat() bool {
	if r.LoginInfo == nil {
		return false
	}
	u := r.LoginInfo.UserInfo
	return *u.IsLogin && (u.IsAdult || u.AuthYN == "Y" || r.LoginInfo.SiteMode.Mode == "g")
}

// Never export these short-lived fields to the UI or a relay client.
// Each writer belongs to one confirmed subscription and its login session.
type chatWriter struct {
	ctx     context.Context
	s       *session
	changed chan struct{}
	role    struct {
		IsRoomMaster, IsManager bool
		Level, Rank             int64
	}
	id, referer, channel, code, stamp, chatToken string
	// Mutable fields are protected by Provider.mu.
	token                 string
	frozen                bool
	mutedUntil, slowUntil int64
	adWords               []string
}

func (w *chatWriter) frozenForRole(fans, manager string) bool {
	if w.role.IsRoomMaster || (w.role.IsManager && manager == "Y") {
		return false
	}
	if fans == "N" {
		return true
	}
	level, err := strconv.ParseInt(fans, 10, 64)
	return !(w.role.Rank >= 1 && w.role.Rank <= 10 || err == nil && level <= w.role.Level)
}

func chatScalar(raw json.RawMessage) string {
	var v string
	if json.Unmarshal(raw, &v) == nil {
		return strings.TrimSpace(v)
	}
	if _, err := strconv.ParseUint(string(raw), 10, 64); err == nil {
		return string(raw)
	}
	return ""
}

func (p *Provider) registerWriter(ctx context.Context, s *session, plan live.StreamPlan, room *response) *chatWriter {
	if !s.canChat || room.Media == nil || room.Media.UserIdx <= 0 || room.Channel != strconv.FormatInt(room.Media.UserIdx, 10) {
		return nil
	}
	var server struct {
		T     json.RawMessage
		Token string
	}
	if json.Unmarshal(room.ChatServer, &server) != nil {
		return nil
	}
	w := &chatWriter{ctx: ctx, s: s, changed: make(chan struct{}, 1), id: plan.RoomID, referer: plan.Referer, channel: room.Channel,
		code: chatScalar(room.Media.Code), stamp: chatScalar(server.T), chatToken: server.Token, token: room.Token}
	if w.code == "" || w.stamp == "" || w.chatToken == "" || w.token == "" {
		return nil
	}
	if len(room.Fan) > 0 && json.Unmarshal(room.Fan, &w.role) != nil {
		return nil
	}
	var freeze struct {
		Enable                 bool
		FanExcpt, ManagerExcpt string
	}
	if len(room.RoomFreezeInfo) > 0 {
		if json.Unmarshal(room.RoomFreezeInfo, &freeze) != nil {
			return nil
		}
		w.frozen = freeze.Enable && w.frozenForRole(freeze.FanExcpt, freeze.ManagerExcpt)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if ctx.Err() != nil || p.current != s {
		return nil
	}
	p.writers = append(p.writers, w)
	return w
}

func (p *Provider) removeWriter(w *chatWriter) {
	if w == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if i := slices.Index(p.writers, w); i >= 0 {
		p.writers = slices.Delete(p.writers, i, i+1)
	}
}

func (p *Provider) CanSendChat() bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	for _, w := range p.writers {
		if w.ctx.Err() == nil && w.restriction() == nil {
			return true
		}
	}
	return false
}

func (p *Provider) CanSendChatTo(roomID string) bool {
	roomID = strings.TrimSpace(roomID)
	if !live.ValidPandaLiveID(roomID) {
		return false
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	_, err := p.writerLocked(roomID)
	return err == nil
}

func (p *Provider) writerLocked(id string) (*chatWriter, error) {
	if p.current == &p.guest {
		return nil, live.ErrChatSignedOut
	}
	if !p.current.canChat {
		return nil, errChatDenied
	}
	for i := len(p.writers) - 1; i >= 0; i-- {
		w := p.writers[i]
		if w.s != p.current || !strings.EqualFold(id, w.id) || w.ctx.Err() != nil {
			continue
		}
		return w, w.restriction()
	}
	return nil, errChatNotConnected
}

func (w *chatWriter) restriction() error {
	now := time.Now().UnixMilli()
	if w.frozen || w.mutedUntil > now {
		return errChatMuted
	}
	if w.slowUntil > now {
		return errChatTooFast
	}
	return nil
}

// Send errors can arrive on another goroutine. Only the subscription
// loop calls the status callback, in order with the socket's other events.
func (w *chatWriter) signal() {
	select {
	case w.changed <- struct{}{}:
	default:
	}
}

func (p *Provider) chatPermission(w *chatWriter) (bool, int64) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if w.frozen {
		return false, 0
	}
	return w.restriction() == nil, max(w.mutedUntil, w.slowUntil)
}

// Limit the additional decoding to moderation events. The regular receive
// path already handles room end, service blocks, kicks and account changes.
func (p *Provider) updateChatAccess(w *chatWriter, raw []byte) {
	if w == nil || (!bytes.Contains(raw, []byte("Mute")) && !bytes.Contains(raw, []byte("Freeze"))) {
		return
	}
	var pub struct {
		Data struct {
			Type    string
			Message json.RawMessage
		}
	}
	if json.Unmarshal(raw, &pub) != nil {
		return
	}
	var encoded string
	if json.Unmarshal(pub.Data.Message, &encoded) == nil {
		pub.Data.Message = []byte(encoded)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	switch pub.Data.Type {
	case "FreezeOn", "FreezeOff":
		var msg struct{ FreezeFanExcpt, FreezeManagerExcpt string }
		_ = json.Unmarshal(pub.Data.Message, &msg)
		w.frozen = pub.Data.Type == "FreezeOn" && w.frozenForRole(msg.FreezeFanExcpt, msg.FreezeManagerExcpt)
	case "MuteOn", "MuteOff":
		var msg struct{ Idx, MuteTime json.RawMessage }
		if w.s.idx <= 0 || json.Unmarshal(pub.Data.Message, &msg) != nil || chatMemberIndex(msg.Idx) != w.s.idx {
			return
		}
		w.mutedUntil = 0
		if pub.Data.Type == "MuteOn" {
			w.mutedUntil = chatMemberIndex(msg.MuteTime)
		}
	default:
		return
	}
	w.signal()
}

// The web player compares uppercased Latin/digit/Hangul text after folding
// full-width ASCII. Fetch this public list without any member cookies.
func chatFilterKey(text string) string {
	var key strings.Builder
	for _, ch := range text {
		if ch > 0xff00 && ch < 0xff5f {
			ch -= 0xfee0
		}
		if ch >= 'a' && ch <= 'z' {
			ch -= 'a' - 'A'
		}
		if ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || ch >= '가' && ch <= '힣' || ch >= 'ㄱ' && ch <= 'ㅎ' || ch >= 'ㅏ' && ch <= 'ㅣ' {
			key.WriteRune(ch)
		}
	}
	return key.String()
}

// SendChat submits one plain comment. Only the room's WebSocket publication
// should be displayed. Never retry a POST or manufacture a local echo.
func (p *Provider) SendChat(ctx context.Context, roomID, text string) (live.DanmakuMsg, error) {
	var empty live.DanmakuMsg
	if err := ValidateChatText(text); err != nil {
		return empty, err
	}
	id := strings.TrimSpace(roomID)
	if !live.ValidPandaLiveID(id) {
		return empty, errChatNotConnected
	}
	p.mu.RLock()
	w, err := p.writerLocked(id)
	if err != nil {
		p.mu.RUnlock()
		return empty, err
	}
	words := w.adWords
	p.mu.RUnlock()
	ctx, cancel := context.WithTimeout(ctx, chatTimeout)
	defer cancel()
	stop := context.AfterFunc(w.ctx, cancel)
	defer stop()
	if words == nil {
		var config response
		err := p.guest.post(ctx, "config/block", origin+"/", url.Values{"type": {"ad"}}, &config)
		if err != nil || config.AdWords == nil {
			return empty, errChatRules
		}
		words = config.AdWords
		p.mu.Lock()
		w.adWords = words
		p.mu.Unlock()
	}
	text = strings.TrimSpace(text)
	key := chatFilterKey(text)
	for _, word := range words {
		if word != "" && strings.Contains(key, word) {
			return empty, errChatFiltered
		}
	}
	// A refresh, mute, room switch or sign-out may have raced the filter lookup.
	p.mu.RLock()
	current, err := p.writerLocked(id)
	token := w.token
	p.mu.RUnlock()
	if err != nil {
		return empty, err
	}
	if current != w {
		return empty, errChatNotConnected
	}
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	form := url.Values{"message": {text}, "token": {token}, "roomid": {w.code}, "channel": {w.channel}, "t": {w.stamp}, "chatToken": {w.chatToken}}
	var result response
	err = p.postCurrent(ctx, w.s, "chat/message", w.referer, form, &result)
	if err == nil {
		return empty, nil
	}
	switch err {
	case errExpired:
		return empty, live.ErrChatLoginExpired
	case errUnverified, errCastEnd:
		return empty, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	switch result.ErrorData.Code {
	case "FreezeOn":
		w.frozen = true
		w.signal()
		return empty, errChatMuted
	case "MuteOn":
		w.mutedUntil = chatMemberIndex(result.ErrorData.MuteTime)
		w.signal()
		return empty, errChatMuted
	case "PaperingOn":
		w.slowUntil = chatMemberIndex(result.ErrorData.PaperingBlockTime)
		w.signal()
		return empty, errChatTooFast
	}
	if result.ErrorData.Code != "" || result.Message != "" {
		return empty, errChatRejected
	}
	return empty, live.ErrChatNoReceipt
}
