// Package kick connects MyLive to Kick's public web endpoints.
package kick

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coder/websocket"

	"douyin/internal/live"
)

const (
	defaultBaseURL   = "https://kick.com"
	defaultWebURL    = "https://web.kick.com"
	defaultSearchURL = "https://search.kick.com"
	maxBodyBytes     = 4 << 20
)

var ErrChannelNotFound = errors.New("kick: channel not found")

type socket interface {
	Write(context.Context, websocket.MessageType, []byte) error
	Read(context.Context) (websocket.MessageType, []byte, error)
	CloseNow() error
	SetReadLimit(int64)
}

type dialFunc func(context.Context, string, *websocket.DialOptions) (socket, *http.Response, error)

type Client struct {
	hc *http.Client

	BaseURL   string
	WebURL    string
	SearchURL string
	Dial      dialFunc
}

var _ live.Provider = (*Client)(nil)

func NewClient(hc *http.Client) *Client {
	if hc == nil {
		hc = &http.Client{Timeout: 10 * time.Second}
	}
	return &Client{
		hc:        hc,
		BaseURL:   defaultBaseURL,
		WebURL:    defaultWebURL,
		SearchURL: defaultSearchURL,
		Dial: func(ctx context.Context, rawURL string, opts *websocket.DialOptions) (socket, *http.Response, error) {
			return websocket.Dial(ctx, rawURL, opts)
		},
	}
}

func (c *Client) Platform() live.Platform { return live.PlatformKick }

func NormalizeSlug(raw string) (string, bool) {
	s := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "@")))
	if s == "" || len(s) > 100 {
		return "", false
	}
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '_' && r != '-' {
			return "", false
		}
	}
	return s, true
}

type channel struct {
	Slug        string `json:"slug"`
	PlaybackURL string `json:"playback_url"`
	User        struct {
		Username   string `json:"username"`
		ProfilePic string `json:"profile_pic"`
	} `json:"user"`
	Livestream *struct {
		SessionTitle string `json:"session_title"`
		IsLive       bool   `json:"is_live"`
		StartTime    string `json:"start_time"` // UTC
		ViewerCount  int64  `json:"viewer_count"`
		Thumbnail    struct {
			URL string `json:"url"`
		} `json:"thumbnail"`
		Categories []struct {
			Name string `json:"name"`
		} `json:"categories"`
	} `json:"livestream"`
	Chatroom *struct {
		ID int64 `json:"id"`
	} `json:"chatroom"`
}

func (ch channel) roomStatus(roomID string) live.RoomStatus {
	state := live.StateOffline
	var title, category, cover string
	var started time.Time
	if ch.Livestream != nil && ch.Livestream.IsLive {
		state = live.StateLive
		title = ch.Livestream.SessionTitle
		started = live.StartClock(ch.Livestream.StartTime, 0)
		cover = ch.Livestream.Thumbnail.URL
		if len(ch.Livestream.Categories) > 0 {
			category = ch.Livestream.Categories[0].Name
		}
	}
	return live.RoomStatus{
		Platform:   live.PlatformKick,
		RoomID:     roomID,
		RealRoomID: roomID,
		Title:      title,
		Anchor:     firstNonEmpty(ch.User.Username, ch.Slug),
		Category:   category,
		Cover:      cover,
		Avatar:     ch.User.ProfilePic,
		State:      state,
		StartedAt:  started,
		CheckedAt:  time.Now(),
	}
}

func (c *Client) getJSON(ctx context.Context, rawURL string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	c.setHeaders(req)
	resp, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return err
	}
	if resp.StatusCode == http.StatusNotFound {
		return ErrChannelNotFound
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("kick: GET %s: status %d", req.URL.Path, resp.StatusCode)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("kick: decode %s: %w", req.URL.Path, err)
	}
	return nil
}

func (c *Client) postJSON(ctx context.Context, rawURL string, payload, out any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, strings.NewReader(string(body)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	c.setHeaders(req)
	resp, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("kick: POST %s: status %d", req.URL.Path, resp.StatusCode)
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBodyBytes)).Decode(out); err != nil {
		return fmt.Errorf("kick: decode %s: %w", req.URL.Path, err)
	}
	return nil
}

func (c *Client) setHeaders(req *http.Request) {
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Origin", "https://kick.com")
	req.Header.Set("Referer", "https://kick.com/")
	req.Header.Set("User-Agent", live.DesktopUA)
}

func (c *Client) channel(ctx context.Context, roomID string) (channel, error) {
	slug, ok := NormalizeSlug(roomID)
	if !ok {
		return channel{}, ErrChannelNotFound
	}
	var ch channel
	u := strings.TrimRight(c.BaseURL, "/") + "/api/v2/channels/" + url.PathEscape(slug)
	if err := c.getJSON(ctx, u, &ch); err != nil {
		return channel{}, err
	}
	if ch.Slug == "" {
		ch.Slug = slug
	}
	return ch, nil
}

func (c *Client) CheckStatus(ctx context.Context, roomID string) (live.RoomStatus, error) {
	ch, err := c.channel(ctx, roomID)
	if err != nil {
		return live.RoomStatus{}, err
	}
	return ch.roomStatus(strings.ToLower(ch.Slug)), nil
}

func (c *Client) ResolveStream(ctx context.Context, req live.StreamRequest) (live.StreamPlan, error) {
	ch, err := c.channel(ctx, req.RoomID)
	if err != nil {
		return live.StreamPlan{}, err
	}
	st := ch.roomStatus(strings.ToLower(ch.Slug))
	plan := live.StreamPlan{
		Platform:   st.Platform,
		RoomID:     st.RoomID,
		RealRoomID: st.RealRoomID,
		Title:      st.Title,
		Anchor:     st.Anchor,
		Category:   st.Category,
		State:      st.State,
		Headers:    map[string]string{"Origin": "https://kick.com", "Referer": "https://kick.com/", "User-Agent": live.DesktopUA},
	}
	if st.State != live.StateLive {
		return plan, nil
	}
	if ch.PlaybackURL == "" {
		return live.StreamPlan{}, errors.New("kick: live channel has no playback URL")
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, ch.PlaybackURL, nil)
	if err != nil {
		return live.StreamPlan{}, err
	}
	c.setHeaders(r)
	resp, err := c.hc.Do(r)
	if err != nil {
		return live.StreamPlan{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return live.StreamPlan{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return live.StreamPlan{}, fmt.Errorf("kick: playback playlist status %d", resp.StatusCode)
	}
	base, _ := url.Parse(ch.PlaybackURL)
	plan.HlsURL, plan.Qualities = live.PickHLSVariant(string(body), base, req)
	if plan.HlsURL == "" {
		return live.StreamPlan{}, errors.New("kick: playback playlist listed no video variants")
	}
	return plan, nil
}

type searchEnvelope struct {
	Data struct {
		Channels []struct {
			Slug           string `json:"slug"`
			Username       string `json:"username"`
			ProfilePicture string `json:"profile_picture"`
			IsLive         bool   `json:"is_live"`
		} `json:"channels"`
		Livestreams []struct {
			Slug      string `json:"slug"`
			Title     string `json:"title"`
			Thumbnail struct {
				Src string `json:"src"`
			} `json:"thumbnail"`
		} `json:"livestreams"`
	} `json:"data"`
}

func (c *Client) Search(ctx context.Context, keyword string, limit int) ([]live.SearchRoom, error) {
	q := strings.TrimSpace(keyword)
	if q == "" {
		return nil, nil
	}
	var env searchEnvelope
	u := strings.TrimRight(c.SearchURL, "/") + "/api/v1/search?query=" + url.QueryEscape(q)
	if err := c.getJSON(ctx, u, &env); err != nil {
		return nil, err
	}
	var out []live.SearchRoom
	seen := make(map[string]bool)
	appendRoom := func(r live.SearchRoom) {
		if r.RoomID == "" || seen[r.RoomID] || (limit > 0 && len(out) >= limit) {
			return
		}
		seen[r.RoomID] = true
		out = append(out, r)
	}
	for _, r := range env.Data.Livestreams {
		appendRoom(live.SearchRoom{Platform: live.PlatformKick, RoomID: strings.ToLower(r.Slug), Title: r.Title, Anchor: r.Slug, Cover: r.Thumbnail.Src, State: live.StateLive})
	}
	for _, r := range env.Data.Channels {
		appendRoom(live.SearchRoom{Platform: live.PlatformKick, RoomID: strings.ToLower(r.Slug), Title: firstNonEmpty(r.Username, r.Slug), Anchor: firstNonEmpty(r.Username, r.Slug), Avatar: r.ProfilePicture, State: onAir(r.IsLive)})
	}
	return out, nil
}

type hotEnvelope struct {
	Data []struct {
		Slug       string `json:"slug"`
		Username   string `json:"username"`
		ProfilePic string `json:"profile_pic"`
		IsLive     bool   `json:"is_live"`
	} `json:"data"`
}

func (c *Client) HotRooms(ctx context.Context, page int) ([]live.SearchRoom, bool, error) {
	if page > 1 {
		return nil, false, nil
	}
	var env hotEnvelope
	u := strings.TrimRight(c.WebURL, "/") + "/api/v1/top-channels?limit=30"
	if err := c.getJSON(ctx, u, &env); err != nil {
		return nil, false, err
	}
	rooms := make([]live.SearchRoom, 0, len(env.Data))
	for _, r := range env.Data {
		if !r.IsLive {
			continue
		}
		rooms = append(rooms, live.SearchRoom{
			Platform: live.PlatformKick,
			RoomID:   strings.ToLower(r.Slug),
			Title:    firstNonEmpty(r.Username, r.Slug),
			Anchor:   firstNonEmpty(r.Username, r.Slug),
			Avatar:   r.ProfilePic,
			State:    live.StateLive,
		})
	}
	return rooms, false, nil
}

func (c *Client) Areas(ctx context.Context) ([]live.Area, error) {
	var reply struct{ Data []struct{ Slug, Name string } }
	if err := c.getJSON(ctx, strings.TrimRight(c.BaseURL, "/")+"/api/v1/subcategories?limit=50", &reply); err != nil {
		return nil, err
	}
	var areas []live.Area
	for _, item := range reply.Data {
		if item.Slug != "" && item.Name != "" {
			areas = append(areas, live.Area{ID: item.Slug, Name: item.Name})
		}
	}
	return areas, nil
}

func (c *Client) AreaRooms(ctx context.Context, area string, page int) ([]live.SearchRoom, bool, error) {
	var reply struct {
		Next string `json:"next_page_url"`
		Data []struct {
			Title     string `json:"session_title"`
			Live      bool   `json:"is_live"`
			Viewers   int64  `json:"viewer_count"`
			Thumbnail struct{ Src string }
			Channel   struct {
				Slug string
				User struct{ Username, ProfilePic string }
			}
			Categories []struct{ Slug, Name string }
		}
	}
	u := fmt.Sprintf("%s/stream/livestreams/en?page=%d&limit=30&subcategory=%s", strings.TrimRight(c.BaseURL, "/"), page, url.QueryEscape(area))
	if err := c.getJSON(ctx, u, &reply); err != nil {
		return nil, false, err
	}
	var rooms []live.SearchRoom
	for _, r := range reply.Data {
		if !r.Live || r.Channel.Slug == "" {
			continue
		}
		// An unknown subcategory can return the unfiltered directory.
		for _, category := range r.Categories {
			if category.Slug != area {
				continue
			}
			rooms = append(rooms, live.SearchRoom{Platform: live.PlatformKick, RoomID: strings.ToLower(r.Channel.Slug),
				Anchor: firstNonEmpty(r.Channel.User.Username, r.Channel.Slug), Title: r.Title, Category: category.Name,
				Cover: r.Thumbnail.Src, Avatar: r.Channel.User.ProfilePic, Online: r.Viewers, State: live.StateLive})
			break
		}
	}
	return rooms, reply.Next != "", nil
}

func onAir(on bool) live.LiveState {
	if on {
		return live.StateLive
	}
	return live.StateOffline
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
