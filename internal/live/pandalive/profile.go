package pandalive

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"douyin/internal/live"
)

// Profile contains only public channel information. Viewing a profile never
// calls live/play and cannot create a chat grant or an admission ticket.
type Profile struct {
	ID        string             `json:"id"`
	Nick      string             `json:"nick"`
	Avatar    string             `json:"avatar,omitempty"`
	Headline  string             `json:"headline,omitempty"`
	About     string             `json:"about,omitempty"`
	Fans      *int64             `json:"fans,omitempty"`
	Bookmarks *int64             `json:"bookmarks,omitempty"`
	Live      bool               `json:"live"`
	Replay    bool               `json:"replay,omitempty"`
	Hint      string             `json:"hint,omitempty"`
	Title     string             `json:"title,omitempty"`
	Viewers   int64              `json:"viewers,omitempty"`
	Kind      live.PandaRoomType `json:"kind,omitempty"`
	Password  bool               `json:"password,omitempty"`
	FanRule   *FanRule           `json:"fanRule,omitempty"`
}

// FanRule describes the broadcaster's current threshold. It is neither a
// viewer's expiry date nor the amount still needed for admission.
type FanRule struct {
	Level  int64 `json:"level"`
	Hearts int64 `json:"hearts"`
	Days   int64 `json:"days"`
}

func (res *response) fanRule() *FanRule {
	m := res.Media
	if m == nil || !m.IsLive || m.Type != "fan" {
		return nil
	}
	level := chatMemberIndex(m.FanLevel)
	var grades []struct{ Level, Coin, ExpDay json.RawMessage }
	if level <= 0 || level > 100 || json.Unmarshal(res.FanGrade, &grades) != nil {
		return nil
	}
	var match *FanRule
	for _, g := range grades {
		if chatMemberIndex(g.Level) != level {
			continue
		}
		hearts, days := chatMemberIndex(g.Coin), chatMemberIndex(g.ExpDay)
		if match != nil || hearts <= 0 || hearts > 1<<53-1 || days < 1 || days > 3650 {
			return nil
		}
		match = &FanRule{Level: level, Hearts: hearts, Days: days}
	}
	return match
}

func profileText(s string, limit int) string {
	v := []rune(strings.Join(strings.Fields(s), " "))
	if len(v) > limit {
		return string(v[:limit]) + "…"
	}
	return string(v)
}

func (p *Provider) readCreator(ctx context.Context, s *session, id string) (*response, error) {
	if !live.ValidPandaLiveID(id) {
		return nil, errRestricted
	}
	var res response
	if err := p.postCurrent(ctx, s, "member/bj", origin+"/channel/"+id+"/home/member", url.Values{"userId": {id}, "info": {"media fanGrade"}}, &res); err != nil {
		return nil, err
	}
	b := res.BJInfo
	if !strings.EqualFold(b.ID, id) || chatMemberIndex(b.Idx) <= 0 || b.BlockService {
		return nil, errors.New("PandaLive 主播资料暂不可用")
	}
	if m := res.Media; m != nil && m.IsLive && (!strings.EqualFold(m.UserID, id) || (m.UserIdx != 0 && m.UserIdx != chatMemberIndex(b.Idx))) {
		return nil, errRestricted
	}
	return &res, nil
}

func (p *Provider) Profile(ctx context.Context, id string) (Profile, error) {
	s := p.session()
	res, err := p.readCreator(ctx, s, id)
	if err != nil {
		return Profile{}, err
	}
	b := res.BJInfo
	out := Profile{ID: id, Nick: profileText(b.Nick, 64), Avatar: mediaURL(b.ThumbURL), Headline: profileText(b.ChannelTitle, 128), About: profileText(b.ChannelDesc, 640), Fans: b.FanCnt, Bookmarks: b.ScoreBookmark}
	if m := res.Media; m != nil && m.IsLive {
		kind, err := s.listingType(*m)
		if err != nil {
			return Profile{}, err
		}
		out.Live, out.Kind, out.Password, out.Viewers = true, kind, m.IsPw, m.User
		out.FanRule = res.fanRule()
		out.Title, out.Replay = profileText(m.Title, 200), m.replay()
		if !out.Replay {
			out.Hint = ReplayHint(m.Title)
		}
		if out.Avatar == "" {
			out.Avatar = mediaURL(m.UserImg)
		}
	}
	return out, nil
}

func (p *Remote) Profile(ctx context.Context, id string) (Profile, error) {
	if !live.ValidPandaLiveID(id) {
		return Profile{}, errRemoteInvalid
	}
	ctx, done := p.bind(ctx)
	defer done()
	path := "/api/v1/modes/live/detail?" + url.Values{"id": {"pandalive:" + id}, "extra": {`{"pandaProfile":true}`}}.Encode()
	var result struct {
		Card struct {
			ID, Source string
			Extra      struct{ PandaProfile Profile }
		}
	}
	if err := p.request(ctx, http.MethodGet, path, nil, &result); err != nil {
		return Profile{}, err
	}
	q := result.Card.Extra.PandaProfile
	if result.Card.Source != "live" || result.Card.ID != "pandalive:"+id || !strings.EqualFold(q.ID, id) {
		return Profile{}, errRemoteInvalid
	}
	q.Avatar = p.image(q.Avatar)
	return q, nil
}
