package core

import (
	"context"
	"maps"
	"net/http"
	"net/url"
	"sync"
	"time"

	"douyin/internal/dy"
	"douyin/internal/media"
)

// LiveGuest is someone on mic in a live room besides its host (GET
// /live/guests).
type LiveGuest struct {
	ID       string    `json:"id,omitempty"` // the live card of their own room, "" when they are not on air
	Name     string    `json:"name"`
	AuthorID string    `json:"authorId,omitempty"`
	Avatar   string    `json:"avatar,omitempty"`
	Seat     *LiveSeat `json:"seat,omitempty"` // where the picture shows them, nil where the stream does not tell
}

// LiveSeat is a part of a live picture, in parts of its width and height.
type LiveSeat struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

// liveGuester lists who is on mic in the live room id, seats being what its
// stream's picture tells of them.
type liveGuester interface {
	LiveGuests(ctx context.Context, id string, seats []media.LiveSeat) ([]LiveGuest, error)
}

func liveGuestsEndpoint(source Mode, session, id string) string {
	return "/api/v1/live/guests?" + url.Values{"source": {string(source)}, "session": {session}, "id": {id}}.Encode()
}

// liveGuests answers a PlaySession's LiveGuestsEndpoint, for as long as the
// session lives.
func (c *Core) liveGuests(r *http.Request) (any, error) {
	q := r.URL.Query()
	m, ok := c.parseMode(q.Get("source"))
	if !ok {
		return nil, errBadRequest("缺少 source")
	}
	a, err := c.modeLocked(m)
	if err != nil {
		return nil, err
	}
	lg, ok := a.(liveGuester)
	if !ok {
		return nil, ErrUnsupported("这个平台没有连麦信息")
	}
	stream := ""
	c.mu.Lock()
	for _, s := range c.sessions {
		if s.id == q.Get("session") {
			stream = s.playURL
		}
	}
	c.mu.Unlock()
	if stream == "" {
		return nil, errNotFound("播放会话已结束")
	}
	guests, err := lg.LiveGuests(r.Context(), q.Get("id"), media.LiveSeats(stream))
	if err != nil {
		return nil, err
	}
	if guests == nil {
		guests = []LiveGuest{}
	}
	return map[string]any{"guests": guests}, nil
}

// A room's list of guests is asked for again once the people its picture
// shows are others, dyGuestsGap apart at least, and every dyGuestsFresh.
const (
	dyGuestsFresh = time.Minute
	dyGuestsGap   = 3 * time.Second
)

// dyGuests is the list last read, for the room last watched.
type dyGuests struct {
	mu     sync.Mutex
	room   string
	at     time.Time
	shown  map[string]bool // the seats' IDs at the time
	guests []dy.LiveGuest
}

func (m *dyMode) LiveGuests(ctx context.Context, id string, seats []media.LiveSeat) ([]LiveGuest, error) {
	v, ok := m.videos.get(id)
	if !ok || v.Live == nil {
		return nil, errNotFound("直播间已失效")
	}
	shown := map[string]bool{}
	bySeat := map[string]media.LiveSeat{}
	for _, s := range seats {
		shown[s.ID], bySeat[s.ID] = true, s
	}
	g := &m.guests
	g.mu.Lock()
	defer g.mu.Unlock()
	age := m.now().Sub(g.at)
	if g.room != v.Live.RoomID || age >= dyGuestsFresh || age >= dyGuestsGap && !maps.Equal(shown, g.shown) {
		if g.room != v.Live.RoomID {
			g.guests = nil
		}
		g.room, g.at, g.shown = v.Live.RoomID, m.now(), shown
		guests, err := m.api().LiveGuests(ctx, *v.Live)
		if err != nil {
			if ctx.Err() != nil {
				g.at = time.Time{} // the client left, not Douyin: ask at the next call
			}
			return nil, dyErr(err)
		}
		g.guests = guests
	}
	var out []LiveGuest
	for _, p := range g.guests {
		if p.SecUID != "" && p.SecUID == v.AuthorID {
			continue
		}
		one := LiveGuest{Name: p.Nickname, AuthorID: p.SecUID, Avatar: m.e.ImageURL(ModeDouyin, p.Avatar)}
		if s, ok := bySeat[p.MicID]; ok {
			one.Seat = &LiveSeat{X: s.X, Y: s.Y, W: s.W, H: s.H}
		} else if len(seats) > 0 {
			continue // the picture tells who it shows: they are not among them
		}
		if p.RoomID != "" {
			one.ID = "live:" + p.RoomID
			if _, ok := m.videos.get(one.ID); !ok {
				// Enough to open the room by: Play asks for its streams.
				m.videos.put(one.ID, dy.Video{ID: one.ID, Author: p.Nickname, AuthorID: p.SecUID, Avatar: p.Avatar, Live: &dy.Live{RoomID: p.RoomID}})
			}
		}
		out = append(out, one)
	}
	return out, nil
}
