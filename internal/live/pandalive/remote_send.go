package pandalive

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"douyin/internal/live"
)

// The server issues a fresh handle on each authenticated subscription. It
// stays in memory and is scoped to the corresponding WebSocket and room.
type remoteSubscription struct {
	ctx        context.Context
	cancel     context.CancelFunc
	roomID, id string
}

var chatHandle = regexp.MustCompile("^[0-9a-f]{32}$")

func (p *Remote) addChat(ctx context.Context, roomID, id string) *remoteSubscription {
	if !chatHandle.MatchString(id) || ctx.Err() != nil {
		return nil
	}
	ctx, cancel := context.WithCancel(ctx)
	s := &remoteSubscription{ctx: ctx, cancel: cancel, roomID: roomID, id: id}
	p.chatMu.Lock()
	defer p.chatMu.Unlock()
	if p.chats == nil {
		p.chats = make(map[*remoteSubscription]struct{})
	}
	p.chats[s] = struct{}{}
	return s
}

func (p *Remote) removeChat(s *remoteSubscription) {
	if s == nil {
		return
	}
	p.chatMu.Lock()
	delete(p.chats, s)
	p.chatMu.Unlock()
	s.cancel()
}

func (p *Remote) chatFor(room string) *remoteSubscription {
	p.chatMu.Lock()
	defer p.chatMu.Unlock()
	if p.lifetime.Err() == nil {
		for s := range p.chats {
			if s.ctx.Err() == nil && (room == "" || s.roomID == room) {
				return s
			}
		}
	}
	return nil
}

func (p *Remote) CanSendChat() bool { return p.chatFor("") != nil }
func (p *Remote) CanSendChatTo(roomID string) bool {
	return live.ValidPandaLiveID(roomID) && p.chatFor(roomID) != nil
}

func (p *Remote) SendChat(ctx context.Context, roomID, text string) (live.DanmakuMsg, error) {
	var empty live.DanmakuMsg
	text = strings.TrimSpace(text)
	if !live.ValidPandaLiveID(roomID) {
		return empty, errRemoteInvalid
	}
	if err := ValidateChatText(text); err != nil {
		return empty, err
	}
	s := p.chatFor(roomID)
	if s == nil {
		return empty, errors.New("此房间暂不可发言，请检查服务器版本和 PandaLive 授权")
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	stop := context.AfterFunc(s.ctx, cancel)
	defer stop()
	if s.ctx.Err() != nil {
		return empty, context.Canceled
	}
	var reply struct{ OK bool }
	// Never retry a POST, including on a timeout. Only the actual push
	// displays a sent message, just like a message from another viewer.
	err := p.request(ctx, http.MethodPost, "/api/v1/pandalive/chat/send", map[string]string{
		"roomId": roomID, "chatId": s.id, "text": text,
	}, &reply)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return empty, errors.New("发送超时，请先检查弹幕是否已送达")
		}
		return empty, err
	}
	if !reply.OK {
		return empty, errors.New("服务器未确认弹幕发送，请先检查弹幕是否已送达")
	}
	return empty, nil
}
