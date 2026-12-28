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
	"slices"
	"strconv"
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
	if ch.Livestream != nil && ch.Livestream.IsLive {
		state = live.StateLive
		title = ch.Livestream.SessionTitle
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

type masterVariant struct {
	ID        string
	Label     string
	Bandwidth int
	Height    int
	URL       string
}

func parseAttrs(raw string) map[string]string {
	out := make(map[string]string)
	for raw != "" {
		key, rest, ok := strings.Cut(raw, "=")
		if !ok {
			break
		}
		var value string
		if strings.HasPrefix(rest, `"`) {
			end := strings.IndexByte(rest[1:], '"')
			if end < 0 {
				break
			}
			value, rest = rest[1:1+end], rest[2+end:]
		} else if i := strings.IndexByte(rest, ','); i >= 0 {
			value, rest = rest[:i], rest[i:]
		} else {
			value, rest = rest, ""
		}
		out[strings.TrimSpace(key)] = value
		raw = strings.TrimPrefix(rest, ",")
	}
	return out
}

func parseMaster(body string, base *url.URL) []masterVariant {
	labels := make(map[string]string)
	var out []masterVariant
	var pending *masterVariant
	for line := range strings.SplitSeq(body, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "#EXT-X-MEDIA:"):
			attrs := parseAttrs(strings.TrimPrefix(line, "#EXT-X-MEDIA:"))
			if attrs["TYPE"] == "VIDEO" {
				labels[attrs["GROUP-ID"]] = attrs["NAME"]
			}
		case strings.HasPrefix(line, "#EXT-X-STREAM-INF:"):
			attrs := parseAttrs(strings.TrimPrefix(line, "#EXT-X-STREAM-INF:"))
			v := masterVariant{ID: attrs["VIDEO"], Label: attrs["NAME"]}
			v.Bandwidth, _ = strconv.Atoi(attrs["BANDWIDTH"])
			if _, height, ok := strings.Cut(attrs["RESOLUTION"], "x"); ok {
				v.Height, _ = strconv.Atoi(height)
			}
			if v.Label == "" {
				v.Label = labels[v.ID]
			}
			pending = &v
		case line != "" && !strings.HasPrefix(line, "#") && pending != nil:
			v := *pending
			pending = nil
			if v.ID == "" || v.Height == 0 {
				continue
			}
			u, err := url.Parse(line)
			if err != nil {
				continue
			}
			if !u.IsAbs() {
				u = base.ResolveReference(u)
			}
			v.URL = u.String()
			if v.Label == "" {
				v.Label = v.ID
			}
			out = append(out, v)
		}
	}
	slices.SortStableFunc(out, func(a, b masterVariant) int { return b.Bandwidth - a.Bandwidth })
	return out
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
	variants := parseMaster(string(body), base)
	if len(variants) == 0 {
		return live.StreamPlan{}, errors.New("kick: playback playlist listed no video variants")
	}
	selected := 0
	for i, v := range variants {
		if req.QualityID != "" && (v.ID == req.QualityID || v.Label == req.QualityID) {
			selected = i
			break
		}
	}
	if req.QualityID == "" && !req.AutoHighest {
		for i, v := range variants {
			if v.Height <= 720 {
				selected = i
				break
			}
		}
	}
	for i, v := range variants {
		plan.Qualities = append(plan.Qualities, live.Quality{ID: v.ID, Label: v.Label, Bitrate: v.Bandwidth / 1000, Active: i == selected})
	}
	plan.HlsURL = variants[selected].URL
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
