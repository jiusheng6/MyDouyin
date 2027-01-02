package soop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"douyin/internal/live"
)

const (
	defaultAPIURL     = "https://api-live.sooplive.com/api/v1/live"
	defaultSearchURL  = "https://sch.sooplive.com/api.php"
	defaultManagerURL = "https://livestream-manager.sooplive.com/broad_stream_assign.html"
	defaultFollowsURL = "https://myapi.sooplive.com/api/favorite"
	originURL         = "https://play.sooplive.com"
	maxBodyBytes      = 2 << 20
)

var (
	ErrRoomNotFound = errors.New("soop: room not found")
	errLoginExpired = errors.New("SOOP 登录已过期，请重新登录")
)

const gradeAdult = 19 // a broadcast's grade, 0 for everyone

type Client struct {
	hc          *http.Client
	Cookies     func() string
	APIURL      string
	SearchURL   string
	ManagerURL  string
	FollowsURL  string
	ChatURL     string
	backoffBase time.Duration
}

var _ live.Provider = (*Client)(nil)

func NewClient(hc *http.Client) *Client {
	if hc == nil {
		hc = &http.Client{Timeout: 10 * time.Second}
	}
	return &Client{
		hc:          hc,
		APIURL:      defaultAPIURL,
		SearchURL:   defaultSearchURL,
		ManagerURL:  defaultManagerURL,
		FollowsURL:  defaultFollowsURL,
		ChatURL:     "wss://%s:%d/Websocket/%s",
		backoffBase: 3 * time.Second,
	}
}

func (c *Client) Platform() live.Platform { return live.PlatformSOOP }

func normalizeID(raw string) string {
	return strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "@")))
}

func validID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, r := range id {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' || r == '.' {
			continue
		}
		return false
	}
	return true
}

type viewPreset struct {
	Label      string `json:"label"`
	Name       string `json:"name"`
	Bitrate    int    `json:"bps"`
	VCodec     string `json:"vcodec"`
	Resolution string `json:"labelResolution"`
}

type playerData struct {
	IsBroadcasting bool         `json:"isBroadcasting"`
	BroadNo        int64        `json:"broadNo"`
	BJID           string       `json:"bjId"`
	BJNick         string       `json:"bjNick"`
	Title          string       `json:"title"`
	CategoryTags   []string     `json:"categoryTags"`
	ChannelDomain  string       `json:"channelDomain"`
	ChannelPort    int          `json:"channelPort"`
	ChatNo         int64        `json:"chatNo"`
	CDN            string       `json:"cdn"`
	ResourceDomain string       `json:"resourceManagerDomain"`
	ViewPresets    []viewPreset `json:"viewPresets"`
	AID            string       `json:"aid"`
	UpperAID       string       `json:"AID"`
}

type apiEnvelope struct {
	Code    int        `json:"code"`
	Message string     `json:"message"`
	Data    playerData `json:"data"`
}

func (c *Client) playerView(ctx context.Context, roomID string, broadNo int64, typ string) (playerData, error) {
	id := normalizeID(roomID)
	if !validID(id) {
		return playerData{}, ErrRoomNotFound
	}
	q := url.Values{
		"streamerId": {id},
		"broadNo":    {strconv.FormatInt(broadNo, 10)},
		"type":       {typ},
		"playerType": {"html5"},
		"streamType": {"common"},
		"quality":    {"original"},
		"mode":       {"landing"},
		"fromApi":    {"false"},
		"isRevive":   {"false"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(c.APIURL, "/")+"/player-view?"+q.Encode(), nil)
	if err != nil {
		return playerData{}, err
	}
	c.setWebHeaders(req)
	resp, err := c.hc.Do(req)
	if err != nil {
		return playerData{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return playerData{}, fmt.Errorf("soop: player-view status %d", resp.StatusCode)
	}
	var env apiEnvelope
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBodyBytes)).Decode(&env); err != nil {
		return playerData{}, fmt.Errorf("soop: player-view: %w", err)
	}
	if env.Code != 0 {
		return playerData{}, fmt.Errorf("soop: player-view: %s", env.Message)
	}
	if env.Data.AID == "" {
		env.Data.AID = env.Data.UpperAID
	}
	return env.Data, nil
}

func (c *Client) setWebHeaders(req *http.Request) {
	if c.Cookies != nil {
		if cookies := c.Cookies(); cookies != "" {
			req.Header.Set("Cookie", cookies)
		}
	}
	req.Header.Set("User-Agent", live.DesktopUA)
	req.Header.Set("Origin", originURL)
	req.Header.Set("Referer", originURL+"/")
	req.Header.Set("Accept", "application/json, text/plain, */*")
}

func firstCategory(tags []string) string {
	if len(tags) == 0 {
		return ""
	}
	return strings.TrimSpace(tags[0])
}

func (c *Client) status(data playerData) live.RoomStatus {
	state := live.StateOffline
	if data.IsBroadcasting {
		state = live.StateLive
	}
	id := normalizeID(data.BJID)
	return live.RoomStatus{
		Platform:   live.PlatformSOOP,
		RoomID:     id,
		RealRoomID: strconv.FormatInt(data.BroadNo, 10),
		Title:      strings.TrimSpace(data.Title),
		Anchor:     strings.TrimSpace(data.BJNick),
		Category:   firstCategory(data.CategoryTags),
		State:      state,
		CheckedAt:  time.Now(),
	}
}

func (c *Client) CheckStatus(ctx context.Context, roomID string) (live.RoomStatus, error) {
	data, err := c.playerView(ctx, roomID, 0, "live")
	if err != nil {
		return live.RoomStatus{}, err
	}
	data.BJID = normalizeID(firstNonEmpty(data.BJID, roomID))
	return c.status(data), nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func pickQuality(presets []viewPreset, requested string, highest bool) (viewPreset, []live.Quality) {
	var available []viewPreset
	for _, p := range presets {
		if p.Name == "" || p.Name == "auto" {
			continue
		}
		available = append(available, p)
	}
	selected := ""
	if highest {
		selected = "original"
	} else if requested != "" {
		selected = requested
	}
	if selected != "" {
		for _, p := range available {
			if p.Name == selected {
				return p, qualities(available, p.Name)
			}
		}
	}
	for _, p := range available {
		if p.Resolution == "720" {
			return p, qualities(available, p.Name)
		}
	}
	if len(available) == 0 {
		return viewPreset{Name: "original", Label: "原画"}, nil
	}
	return available[len(available)-1], qualities(available, available[len(available)-1].Name)
}

func qualities(presets []viewPreset, active string) []live.Quality {
	out := make([]live.Quality, 0, len(presets))
	for _, p := range presets {
		label := p.Label
		if label == "" {
			label = p.Name
		}
		out = append(out, live.Quality{ID: p.Name, Label: label, Bitrate: p.Bitrate, Active: p.Name == active})
	}
	return out
}

func (c *Client) aid(ctx context.Context, roomID string, broadNo int64) (string, error) {
	data, err := c.playerView(ctx, roomID, broadNo, "aid")
	if err != nil {
		return "", err
	}
	if data.AID == "" {
		return "", errors.New("soop: player-view returned no aid")
	}
	return data.AID, nil
}

type managerResponse struct {
	Result       string `json:"result"`
	ViewURL      string `json:"view_url"`
	StreamStatus string `json:"stream_status"`
}

func (c *Client) playlist(ctx context.Context, broadNo int64, quality, cdn, aid string) (string, error) {
	if cdn == "" {
		cdn = "gcp_cdn"
	}
	q := url.Values{
		"return_type":     {cdn},
		"use_cors":        {"true"},
		"cors_origin_url": {"play.sooplive.com"},
		"broad_key":       {fmt.Sprintf("%d-common-%s-hls", broadNo, quality)},
		"player_mode":     {"landing"},
		"time":            {strconv.FormatInt(time.Now().UnixNano(), 10)},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.ManagerURL+"?"+q.Encode(), nil)
	if err != nil {
		return "", err
	}
	c.setWebHeaders(req)
	resp, err := c.hc.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("soop: stream manager status %d", resp.StatusCode)
	}
	var data managerResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&data); err != nil {
		return "", fmt.Errorf("soop: stream manager: %w", err)
	}
	if data.Result != "1" || data.ViewURL == "" {
		return "", errors.New("soop: stream manager returned no playlist")
	}
	u, err := url.Parse(data.ViewURL)
	if err != nil {
		return "", err
	}
	values := u.Query()
	values.Set("aid", aid)
	u.RawQuery = values.Encode()
	return u.String(), nil
}

func (c *Client) ResolveStream(ctx context.Context, req live.StreamRequest) (live.StreamPlan, error) {
	id := normalizeID(req.RoomID)
	if !validID(id) {
		return live.StreamPlan{}, ErrRoomNotFound
	}
	data, err := c.playerView(ctx, id, 0, "live")
	if err != nil {
		return live.StreamPlan{}, err
	}
	data.BJID = normalizeID(firstNonEmpty(data.BJID, id))
	plan := live.StreamPlan{
		Platform:   live.PlatformSOOP,
		RoomID:     data.BJID,
		RealRoomID: strconv.FormatInt(data.BroadNo, 10),
		Title:      strings.TrimSpace(data.Title),
		Anchor:     strings.TrimSpace(data.BJNick),
		Category:   firstCategory(data.CategoryTags),
		State:      live.StateLive,
	}
	if !data.IsBroadcasting {
		plan.State = live.StateOffline
		return plan, nil
	}
	preset, qs := pickQuality(data.ViewPresets, req.QualityID, req.AutoHighest)
	plan.Qualities = qs
	aid, err := c.aid(ctx, data.BJID, data.BroadNo)
	if err != nil {
		return live.StreamPlan{}, err
	}
	playlist, err := c.playlist(ctx, data.BroadNo, preset.Name, data.CDN, aid)
	if err != nil {
		return live.StreamPlan{}, err
	}
	plan.HlsURL = playlist
	plan.Headers = map[string]string{
		"Origin":     originURL,
		"Referer":    originURL + "/",
		"User-Agent": live.DesktopUA,
	}
	plan.Referer = originURL + "/"
	return plan, nil
}

type hotEnvelope struct {
	Code int `json:"code"`
	Data struct {
		TotalCount int            `json:"totalCount"`
		Count      int            `json:"count"`
		Broadcasts []hotBroadcast `json:"broadcasts"`
	} `json:"data"`
}

type hotBroadcast struct {
	BroadNo        int64  `json:"broadNo"`
	UserID         string `json:"userId"`
	UserNick       string `json:"userNick"`
	BroadTitle     string `json:"broadTitle"`
	BroadThumb     string `json:"broadThumb"`
	CurrentViewCnt int64  `json:"currentViewCnt"`
	CategoryName   string `json:"categoryName"`
	CategoryID     string `json:"broadCateNo"`
	Grade          int    `json:"broadGrade"`
}

func (b hotBroadcast) room() live.SearchRoom {
	return live.SearchRoom{
		Platform: live.PlatformSOOP,
		RoomID:   normalizeID(b.UserID),
		Title:    strings.TrimSpace(b.BroadTitle),
		Anchor:   strings.TrimSpace(b.UserNick),
		Category: strings.TrimSpace(b.CategoryName),
		Cover:    absoluteImageURL(b.BroadThumb),
		Online:   b.CurrentViewCnt,
		State:    live.StateLive,
		IsAdult:  b.Grade == gradeAdult,
	}
}

func absoluteImageURL(raw string) string {
	if strings.HasPrefix(raw, "//") {
		return "https:" + raw
	}
	return raw
}

// Areas lists the adult rooms, then the categories represented on SOOP's
// popular page, in viewer order.
func (c *Client) Areas(ctx context.Context) ([]live.Area, error) {
	list, _, err := c.broadcasts(ctx, "", 1)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	out := []live.Area{live.AdultArea}
	for _, b := range list {
		if b.CategoryID != "" && b.CategoryName != "" && !seen[b.CategoryID] {
			seen[b.CategoryID] = true
			out = append(out, live.Area{ID: b.CategoryID, Name: b.CategoryName})
		}
	}
	return out, nil
}

func (c *Client) HotRooms(ctx context.Context, page int) ([]live.SearchRoom, bool, error) {
	return c.AreaRooms(ctx, "", page)
}

func (c *Client) AreaRooms(ctx context.Context, area string, page int) ([]live.SearchRoom, bool, error) {
	list, more, err := c.broadcasts(ctx, area, page)
	if err != nil {
		return nil, false, err
	}
	rooms := make([]live.SearchRoom, 0, len(list))
	for _, b := range list {
		if b.UserID != "" {
			rooms = append(rooms, b.room())
		}
	}
	return rooms, more, nil
}

func (c *Client) broadcasts(ctx context.Context, area string, page int) ([]hotBroadcast, bool, error) {
	if page < 1 {
		page = 1
	}
	q := url.Values{
		"selectType":  {"action"},
		"selectValue": {"all"},
		"orderType":   {"view_cnt"},
		"pageNo":      {strconv.Itoa(page)},
		"lang":        {"ko_KR"},
	}
	switch area {
	case "":
	case live.AdultArea.ID:
		q.Set("actionType", "3") // adults only; the site's default, 2, mixes them in
	default:
		q.Set("selectType", "cate")
		q.Set("selectValue", area)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(c.APIURL, "/")+"/broadcast-main-list?"+q.Encode(), nil)
	if err != nil {
		return nil, false, err
	}
	c.setWebHeaders(req)
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, false, fmt.Errorf("soop: hot status %d", resp.StatusCode)
	}
	var env hotEnvelope
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBodyBytes)).Decode(&env); err != nil {
		return nil, false, fmt.Errorf("soop: hot: %w", err)
	}
	return env.Data.Broadcasts, env.Data.Count > 0 && page*env.Data.Count < env.Data.TotalCount, nil
}

type searchRow struct {
	BroadTitle     string `json:"broad_title"`
	BroadImg       string `json:"broad_img"`
	StationName    string `json:"station_name"`
	BroadCateName  string `json:"broad_cate_name"`
	UserID         string `json:"user_id"`
	CurrentViewCnt string `json:"current_view_cnt"`
	IsPassword     string `json:"is_password"`
	Grade          string `json:"broad_grade"`
}

type searchEnvelope struct {
	Result     string      `json:"RESULT"`
	HasMore    bool        `json:"HAS_MORE_LIST"`
	TotalCount string      `json:"TOTAL_CNT"`
	RealBroad  []searchRow `json:"REAL_BROAD"`
}

func (r searchRow) room() live.SearchRoom {
	online, _ := strconv.ParseInt(r.CurrentViewCnt, 10, 64)
	return live.SearchRoom{
		Platform: live.PlatformSOOP,
		RoomID:   normalizeID(r.UserID),
		Title:    strings.TrimSpace(r.BroadTitle),
		Anchor:   strings.TrimSpace(r.StationName),
		Category: strings.TrimSpace(r.BroadCateName),
		Cover:    absoluteImageURL(r.BroadImg),
		Online:   online,
		State:    live.StateLive,
		IsAdult:  r.Grade == strconv.Itoa(gradeAdult),
	}
}

func (c *Client) Search(ctx context.Context, keyword string, limit int) ([]live.SearchRoom, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil, nil
	}
	q := url.Values{
		"l": {"DF"}, "m": {"liveSearch"}, "c": {"UTF-8"}, "w": {"webk"},
		"isMobile": {"0"}, "onlyParent": {"1"}, "szType": {"json"}, "v": {"2.0"},
		"szOrder": {"view_cnt"}, "szOrderType": {"desc"}, "szKeyword": {keyword},
		"nPageNo": {"1"}, "nListCnt": {strconv.Itoa(max(1, limit))}, "tab": {"LIVE"},
		"location": {"total_search"}, "strmLangType": {"ko_KR"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.SearchURL+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	c.setWebHeaders(req)
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("soop: search status %d", resp.StatusCode)
	}
	var env searchEnvelope
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBodyBytes)).Decode(&env); err != nil {
		return nil, fmt.Errorf("soop: search: %w", err)
	}
	rooms := make([]live.SearchRoom, 0, min(limit, len(env.RealBroad)))
	for _, row := range env.RealBroad {
		if row.UserID == "" {
			continue
		}
		rooms = append(rooms, row.room())
		if limit > 0 && len(rooms) >= limit {
			break
		}
	}
	return rooms, nil
}
