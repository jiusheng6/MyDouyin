package pandalive

import (
	"context"
	"errors"
	"strings"

	"douyin/internal/live"
)

var (
	ErrPasswordRequired = errors.New("PandaLive 请输入房间密码")
	ErrPasswordRejected = errors.New("PandaLive 房间验证失败，请检查密码和观看权限")
	ErrChargeRoom       = errors.New("PandaLive 付费房，请在官网查看入场条件")
	ErrFanRoom          = errors.New("PandaLive 粉丝专属房，请在官网查看粉丝等级要求")
)

// Only inspect listing metadata here. This must never authorize playback.
func (s *session) listingType(b broadcast) (live.PandaRoomType, error) {
	if b.IsAdult && !s.verified {
		return "", errUnverified
	}
	switch b.Type {
	case "free":
		return "", nil
	case string(live.PandaCharge), string(live.PandaFan):
		return live.PandaRoomType(b.Type), nil
	default:
		return "", errRestricted
	}
}

// Successful password authorization never waives the free or age checks.
func (s *session) accessWithPassword(b broadcast) error {
	if s.name != "" {
		b.IsPw = false
	}
	return s.access(b)
}

type passwordKey struct{}
type roomSecret struct{ room, password string }

// WithRoomPassword scopes a secret to one room and operation. It never enters
// a stream plan, URL, bookmark, history, or the shared provider.
func WithRoomPassword(ctx context.Context, room, password string) context.Context {
	if password == "" {
		return ctx
	}
	return context.WithValue(ctx, passwordKey{}, roomSecret{strings.TrimSpace(room), password})
}

func roomPassword(ctx context.Context, room string) string {
	s, _ := ctx.Value(passwordKey{}).(roomSecret)
	if strings.EqualFold(s.room, room) {
		return s.password
	}
	return ""
}

// ChatGrant holds a password room's successful watch response only for the
// lifetime of its player. ResolveStream fills it before chat can read it.
type ChatGrant struct {
	roomID, realID, referer, remoteSession string
	s                                      *session
	watch                                  response
}
type grantKey struct{}

func WithChatGrant(ctx context.Context, g *ChatGrant) context.Context {
	if g == nil {
		return ctx
	}
	return context.WithValue(ctx, grantKey{}, g)
}
func chatGrant(ctx context.Context) *ChatGrant {
	g, _ := ctx.Value(grantKey{}).(*ChatGrant)
	return g
}
func (g *ChatGrant) Matches(id string) bool {
	return g != nil && g.roomID != "" && strings.EqualFold(id, g.roomID)
}
