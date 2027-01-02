// Package pandalive resolves broadcasts using PandaLive's web player API.
package pandalive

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
	"sync"
	"time"

	"douyin/internal/live"
)

const (
	origin   = "https://www.pandalive.co.kr"
	apiBase  = "https://api.pandalive.co.kr/v1/"
	pageSize = 24
)

type Provider struct {
	bookmarkMu sync.Mutex // serialize profile read / change / verification
	guest      session
	mu         sync.RWMutex
	current    *session
	tickets    map[string]admissionTicket
	pending    map[string]time.Time
	generation uint64
	chatCtx    context.Context
	stopChat   context.CancelFunc
	writers    []*chatWriter // one entry per subscribed socket, protected by mu
}

var _ live.Provider = (*Provider)(nil)

func NewProvider(client *http.Client) *Provider {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	// Do not share the caller's jar with the API or follow redirects off-site.
	c := *client
	c.Jar = nil
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	p := &Provider{guest: session{client: &c}}
	p.replaceSession(&p.guest)
	return p
}

func (*Provider) Platform() live.Platform { return live.PlatformPandaLive }

type broadcast struct {
	Code         json.RawMessage
	FanLevel     json.RawMessage
	UserID       string
	UserIdx      int64
	UserNick     string
	Title        string
	Category     string
	ThumbURL     string
	IVSThumbnail string
	StartTime    string // Korea's clock
	UserImg      string
	User         int64
	Type         string
	OnAirType    string
	LiveType     string
	IsLive       bool
	IsAdult      bool
	IsPw         bool
}

func (b broadcast) replay() bool {
	return strings.EqualFold(b.OnAirType, "rec") || strings.EqualFold(b.LiveType, "rec")
}

func (s *session) access(b broadcast) error {
	if b.IsAdult && !s.verified {
		return errUnverified
	}
	if b.Type != "free" || b.IsPw {
		return errRestricted
	}
	return nil
}

func (b broadcast) cover() string {
	if cover := mediaURL(b.ThumbURL); cover != "" {
		return cover
	}
	return mediaURL(b.IVSThumbnail)
}

// index lists broadcasts directly. bj_list returns profiles with an optional
// current broadcast, so checking followed rooms needn't start a viewing session.
type listing struct {
	broadcast
	BlockService bool
	Media        *broadcast
}

type response struct {
	FanGrade   json.RawMessage
	IsBookmark *bool
	BJInfo     struct {
		ID                                        string
		Idx                                       json.RawMessage
		Nick, ThumbURL, ChannelTitle, ChannelDesc string
		ScoreBookmark, FanCnt                     *int64
		BlockService                              bool
	}
	Result         bool
	Message        string
	Token          string
	Channel        string
	ChatMode       string
	PlayMode       string
	ChatServer     json.RawMessage
	RoomFreezeInfo json.RawMessage
	Fan            json.RawMessage
	AdWords        []string
	ErrorData      struct {
		Info                        json.RawMessage
		Code                        string
		MuteTime, PaperingBlockTime json.RawMessage
	}
	List      []listing
	Page      struct{ Total int }
	Media     *broadcast
	PlayList  struct{ HLS, HLS2, HLS3 []playlistEntry }
	LoginInfo *struct {
		UserInfo account
		SiteMode struct{ Mode string }
	}
}

var errCastEnd = errors.New("PandaLive 直播已结束")

func (s *session) post(ctx context.Context, endpoint, referer string, form url.Values, result *response) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiBase+endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", live.DesktopUA)
	req.Header.Set("Origin", origin)
	req.Header.Set("Referer", referer)
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	// Business errors such as castEnd arrive as HTTP 400 with a JSON body.
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusBadRequest {
		return fmt.Errorf("PandaLive %s: HTTP %d", endpoint, resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(result); err != nil {
		return fmt.Errorf("PandaLive %s: %w", endpoint, err)
	}
	// An answer that does not say is neither a login nor a guest.
	if result.LoginInfo != nil && result.LoginInfo.UserInfo.IsLogin == nil {
		result.LoginInfo = nil
	}
	if !result.Result || resp.StatusCode != http.StatusOK {
		if result.ErrorData.Code == "castEnd" {
			return errCastEnd
		}
		if endpoint == "live/play" {
			switch result.ErrorData.Code {
			case "needFan", "needCoin", "needCoinPurchase":
				return errNeedsAdmission
			case "needPw":
				return ErrPasswordRequired
			case "wrongPw":
				return ErrPasswordRejected
			case "needLogin":
				return errNotSignedIn
			}
		}
		if form.Has("password") {
			return ErrPasswordRejected
		}
		if msg := strings.TrimSpace(result.Message); msg != "" {
			return fmt.Errorf("PandaLive: %s", msg)
		}
		return fmt.Errorf("PandaLive %s 请求失败 (HTTP %d)", endpoint, resp.StatusCode)
	}
	return nil
}

// Accept only HTTPS media from PandaLive and its IVS delivery network.
func mediaURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if strings.HasSuffix(host, ".pandalive.co.kr") || strings.HasSuffix(host, ".live-video.net") {
		return raw
	}
	return ""
}

func (p *Provider) Rooms(ctx context.Context, page int) ([]live.SearchRoom, bool, error) {
	return p.list(ctx, "", page, pageSize, false, false)
}

// Catalog includes placeholders for 19+ rooms returned in the ordinary public
// listing. Do not request the age-filtered endpoint or expose any preview to
// an unverified viewer. Room gates are independent of viewing permissions.
func (p *Provider) Catalog(ctx context.Context, keyword string, page int) ([]live.SearchRoom, bool, error) {
	return p.list(ctx, strings.TrimSpace(keyword), page, pageSize, false, true)
}

// AdultRooms filters on the API's official 19+ rating for both discovery and search.
func (p *Provider) AdultRooms(ctx context.Context, keyword string, page int) ([]live.SearchRoom, bool, error) {
	return p.list(ctx, strings.TrimSpace(keyword), page, pageSize, true, false)
}

func (p *Provider) SearchRooms(ctx context.Context, keyword string, limit int) ([]live.SearchRoom, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" || limit <= 0 {
		return nil, nil
	}
	rooms, _, err := p.list(ctx, keyword, 1, min(limit, 60), false, false)
	return rooms[:min(limit, len(rooms))], err
}

func (p *Provider) list(ctx context.Context, keyword string, page, limit int, adultOnly, placeholders bool) ([]live.SearchRoom, bool, error) {
	offset := (max(1, page) - 1) * limit
	form := url.Values{"orderBy": {"user"}, "offset": {strconv.Itoa(offset)}, "limit": {strconv.Itoa(limit)}}
	if keyword != "" {
		form.Set("searchVal", keyword)
	}
	s := p.session()
	if adultOnly {
		if !s.verified {
			return nil, false, errUnverified
		}
		// live/index can silently fall back to a guest list after cookie expiry.
		if err := p.postCurrent(ctx, s, loginEndpoint, origin+"/", nil, &response{}); err != nil {
			return nil, false, err
		}
		form.Set("adultType", "Y")
	}
	// The live index also searches titles. The directory includes offline creators.
	var res, directory response
	var directoryErr error
	search := keyword != "" && !adultOnly
	var wg sync.WaitGroup
	if search {
		wg.Add(1)
		go func() {
			defer wg.Done()
			q := url.Values{"searchVal": {keyword}, "offset": {strconv.Itoa(offset)}, "limit": {strconv.Itoa(limit)}}
			directoryErr = p.postCurrent(ctx, s, "live/bj_list", origin+"/", q, &directory)
		}()
	}
	indexErr := p.postCurrent(ctx, s, "live/index", origin+"/", form, &res)
	wg.Wait()
	if ctx.Err() != nil {
		return nil, false, ctx.Err()
	}
	if s != p.session() {
		for _, err := range []error{indexErr, directoryErr} {
			if errors.Is(err, errExpired) || errors.Is(err, errUnverified) {
				return nil, false, err
			}
		}
		return nil, false, context.Canceled
	}
	if indexErr != nil {
		if !search || directoryErr != nil {
			return nil, false, indexErr
		}
		res = response{}
	}
	if directoryErr != nil {
		directory = response{}
	}
	rooms := make([]live.SearchRoom, 0, len(res.List))
	for _, b := range res.List {
		if !b.IsLive || b.BlockService || (adultOnly && !b.IsAdult) || !live.ValidPandaLiveID(b.UserID) {
			continue
		}
		kind, err := s.listingType(b.broadcast)
		if err != nil {
			if placeholders && err == errUnverified && !b.IsPw && b.Type == "free" {
				rooms = append(rooms, live.SearchRoom{Platform: live.PlatformPandaLive, RoomID: b.UserID,
					State: live.StateLive, IsAdult: true, Locked: true})
			}
			continue
		}
		rooms = append(rooms, live.SearchRoom{
			PandaReplay:   b.replay(),
			PandaRoomType: kind,
			Platform:      live.PlatformPandaLive, RoomID: b.UserID, Title: b.Title,
			Anchor: b.UserNick, Category: b.Category, Online: b.User,
			Cover: b.cover(), Avatar: mediaURL(b.UserImg), State: live.StateLive, IsAdult: b.IsAdult, PasswordRequired: b.IsPw,
		})
	}
	if search {
		seen := make(map[string]bool, len(rooms))
		for _, r := range rooms {
			seen[strings.ToLower(r.RoomID)] = true
		}
		for _, row := range directory.List {
			key := strings.ToLower(row.UserID)
			if seen[key] {
				continue
			}
			if r, ok := s.profileRoom(row); ok {
				seen[key] = true
				rooms = append(rooms, r)
			}
		}
		if len(rooms) == 0 {
			if directoryErr != nil {
				return nil, false, directoryErr
			}
			if indexErr != nil {
				return nil, false, indexErr
			}
		}
		for i, r := range rooms {
			if strings.EqualFold(r.RoomID, keyword) {
				copy(rooms[1:i+1], rooms[:i])
				rooms[0] = r
				break
			}
		}
	}
	return rooms, offset+limit < max(res.Page.Total, directory.Page.Total), nil
}

func (p *Provider) CheckStatus(ctx context.Context, roomID string) (live.RoomStatus, error) {
	return p.status(ctx, p.session(), roomID)
}

func (p *Provider) status(ctx context.Context, s *session, roomID string) (live.RoomStatus, error) {
	id := strings.TrimSpace(roomID)
	if !live.ValidPandaLiveID(id) {
		return live.RoomStatus{}, errors.New("PandaLive 主播 ID 无效")
	}
	var res response
	form := url.Values{"searchVal": {id}, "offset": {"0"}, "limit": {"20"}}
	if err := p.postCurrent(ctx, s, "live/bj_list", origin+"/", form, &res); err != nil {
		return live.RoomStatus{}, err
	}
	for _, row := range res.List {
		// searchVal also matches nicknames and substrings. Never play a near match.
		if !strings.EqualFold(row.UserID, id) || row.UserIdx <= 0 {
			continue
		}
		st := live.RoomStatus{
			Platform: live.PlatformPandaLive, RoomID: row.UserID, RealRoomID: strconv.FormatInt(row.UserIdx, 10),
			Anchor: row.UserNick, Avatar: mediaURL(row.UserImg), State: live.StateOffline, CheckedAt: time.Now(),
		}
		if row.BlockService {
			return live.RoomStatus{}, errors.New("PandaLive 该频道暂不可用")
		}
		if b := row.Media; b != nil && b.IsLive {
			if b.UserID != "" && !strings.EqualFold(b.UserID, id) {
				return live.RoomStatus{}, errRestricted
			}
			kind, err := s.listingType(*b)
			if err != nil {
				return live.RoomStatus{}, err
			}
			st.PandaRoomType = kind
			st.PandaReplay = b.replay()
			st.PandaCast = chatScalar(b.Code)
			st.StartedAt = live.StartClock(b.StartTime, 9)
			st.State, st.Title, st.Category = live.StateLive, b.Title, b.Category
			st.IsAdult, st.Cover, st.PasswordRequired = b.IsAdult, b.cover(), b.IsPw
			if st.Avatar == "" {
				st.Avatar = mediaURL(b.UserImg)
			}
		}
		if st.Avatar == "" {
			st.Avatar = mediaURL(row.ThumbURL)
		}
		return st, nil
	}
	return live.RoomStatus{}, errors.New("PandaLive 未找到该主播，请检查直播间链接或主播 ID")
}

var errRestricted = errors.New("PandaLive 当前无权观看，请在官网确认登录及验证状态。密码房需先登录，付费房暂不支持")

type playlistEntry struct{ URL string }

func (p *Provider) ResolveStream(ctx context.Context, req live.StreamRequest) (live.StreamPlan, error) {
	s := p.session()
	plan, reply, err := p.watch(ctx, s, req.RoomID)
	if err != nil || plan.State != live.StateLive {
		return plan, err
	}
	p.selectQuality(ctx, req, &plan)
	if err := ctx.Err(); err != nil {
		return live.StreamPlan{}, err
	}
	if s != p.session() {
		return live.StreamPlan{}, context.Canceled
	}
	if g := chatGrant(ctx); g != nil && reply != nil && reply.Media != nil && (roomPassword(ctx, plan.RoomID) != "" || reply.Media.Type != "free") {
		// Keep only chat fields. The original password and media URLs are
		// never needed by the remote WebSocket or retained on the server.
		*g = ChatGrant{s: s, roomID: plan.RoomID, realID: plan.RealRoomID, referer: plan.Referer,
			watch: response{Channel: reply.Channel, Token: reply.Token, ChatMode: reply.ChatMode, PlayMode: reply.PlayMode,
				Media: reply.Media, ChatServer: reply.ChatServer, Fan: reply.Fan, RoomFreezeInfo: reply.RoomFreezeInfo}}
	}
	return plan, nil
}

// Both media and chat require a successful watch response. Its short-lived
// chat credentials stay inside the provider, never in the playback plan.
func (p *Provider) watch(ctx context.Context, s *session, roomID string) (live.StreamPlan, *response, error) {
	st, err := p.status(ctx, s, roomID)
	if err != nil {
		return live.StreamPlan{}, nil, err
	}
	plan := live.StreamPlan{
		PandaReplay: st.PandaReplay,
		Platform:    st.Platform, RoomID: st.RoomID, RealRoomID: st.RealRoomID, State: st.State,
		Anchor: st.Anchor, Avatar: st.Avatar, Cover: st.Cover, Title: st.Title, Category: st.Category, IsAdult: st.IsAdult,
	}
	if st.State != live.StateLive {
		return plan, nil, nil
	}
	if st.PandaRoomType != "" && s.name == "" {
		return live.StreamPlan{}, nil, errNotSignedIn
	}
	var res response
	// The web link uses the public user ID. The player needs the numeric userIdx.
	plan.Referer = live.CanonicalURL(st.Platform, st.RoomID)
	form := url.Values{"action": {"watch"}, "userId": {st.RealRoomID}}
	if st.PasswordRequired {
		if s.name == "" {
			return live.StreamPlan{}, nil, errNotSignedIn
		}
		password := roomPassword(ctx, st.RoomID)
		if password == "" {
			return live.StreamPlan{}, nil, ErrPasswordRequired
		}
		if len(password) > 128 {
			return live.StreamPlan{}, nil, ErrPasswordRejected
		}
		form.Set("password", password)
	}
	err = p.admit(ctx, s, st, plan.Referer, form, &res)
	if errors.Is(err, errCastEnd) || (err == nil && res.Media != nil && !res.Media.IsLive) {
		plan.State = live.StateOffline
		return plan, nil, nil
	}
	if err != nil {
		return live.StreamPlan{}, nil, err
	}
	if res.Media == nil {
		if form.Has("password") {
			return live.StreamPlan{}, nil, ErrPasswordRejected
		}
		return live.StreamPlan{}, nil, errRestricted
	}
	if st.PandaRoomType != "" {
		// Only accept a full watch grant for the exact current broadcast.
		kind, err := s.listingType(*res.Media)
		if err != nil {
			return live.StreamPlan{}, nil, err
		}
		if kind != st.PandaRoomType || res.PlayMode != "play" || res.Media.IsPw && !form.Has("password") ||
			(st.PandaCast != "" && chatScalar(res.Media.Code) != st.PandaCast) ||
			(res.Media.UserIdx != 0 && strconv.FormatInt(res.Media.UserIdx, 10) != st.RealRoomID) {
			return live.StreamPlan{}, nil, errRestricted
		}
	} else {
		access := s.access
		if form.Has("password") {
			if res.PlayMode != "" && res.PlayMode != "play" {
				return live.StreamPlan{}, nil, ErrPasswordRejected
			}
			access = s.accessWithPassword
		}
		if err := access(*res.Media); err != nil {
			return live.StreamPlan{}, nil, err
		}
	}
	plan.IsAdult = res.Media.IsAdult
	plan.PandaReplay = st.PandaReplay || res.Media.replay()
	if !strings.EqualFold(res.Media.UserID, st.RoomID) {
		return live.StreamPlan{}, nil, errors.New("PandaLive 直播间与请求的主播不匹配")
	}
	// IVS normally returns the same adaptive master playlist in all three lists.
	plan.Headers = map[string]string{"User-Agent": live.DesktopUA, "Origin": origin, "Referer": plan.Referer}
	for _, entries := range [][]playlistEntry{res.PlayList.HLS, res.PlayList.HLS2, res.PlayList.HLS3} {
		for _, entry := range entries {
			if raw := mediaURL(entry.URL); raw != "" {
				plan.HlsURL = raw
				return plan, &res, nil
			}
		}
	}
	return live.StreamPlan{}, nil, errors.New("PandaLive 当前直播没有可用的 HLS 播放地址")
}
