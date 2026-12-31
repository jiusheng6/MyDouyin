package hg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// Celebrity endpoints (APK 7.5.1.32 com/dragon/read/rpc/rpc/UserApiService.java):
//   - GET /reading/user/celebrity/list/v1/     GetCelebrityListRequest
//   - GET /reading/user/celebrity/homepage/v1/ GetCelebrityHomePageRequest
//   - GET /reading/user/celebrity/works/v1/    GetCelebrityWorksRequest
const (
	celebrityListPath       = "/reading/user/celebrity/list/v1/"
	celebrityHomepagePath   = "/reading/user/celebrity/homepage/v1/"
	celebrityWorksPath      = "/reading/user/celebrity/works/v1/"
	userInfoSearchPath      = "/reading/bookapi/search/user-info/v1/"
	celebrityListMainCrt    = 3 // CelebrityListType.MainCreators (1 All, 2 Hot, 3 MainCreators, 4 VirtualRelatedPeople)
	celebrityCastGroupCount = 50
	celebrityCastMaxPeople  = 100
	celebrityWorksPageSize  = 20
	celebrityWorksMaxHydrat = 10
	maxCelebrityIDCache     = 4096
)

type celebrityCastUser struct {
	UserID      json.RawMessage `json:"user_id"`
	EncryptedID string          `json:"encrypted_celebrity_id"`
	Base        struct {
		UserID  json.RawMessage `json:"user_id"`
		ActorID json.RawMessage `json:"actor_id"`
		Name    string          `json:"user_name"`
		Avatar  string          `json:"user_avatar"`
		Desc    json.RawMessage `json:"description"`
	} `json:"base_info"`
	Stat struct {
		WorksCount int `json:"celebrity_work_cnt"`
	} `json:"user_stat"`
	Relation struct {
		Fans json.RawMessage `json:"fans_num"`
	} `json:"user_relation"`
	Tag struct {
		CreatorType int `json:"creator_type"`
		SubTitles   []struct {
			Text string `json:"text"`
		} `json:"sub_title_list"`
	} `json:"user_tag"`
	Expand struct {
		EncID  string `json:"encrypted_celebrity_id"`
		Schema string `json:"actor_schema"`
	} `json:"user_expand"`
}

func (u celebrityCastUser) person() (Person, string) {
	ugcID := firstNonEmpty(parseRawID(u.UserID), parseRawID(u.Base.UserID))
	actorID := parseRawID(u.Base.ActorID)
	if actorID == "0" {
		actorID = ""
	}
	encID := strings.TrimSpace(firstNonEmpty(u.EncryptedID, u.Expand.EncID))
	p := Person{
		UserID:      firstNonEmpty(ugcID, actorID),
		Name:        strings.TrimSpace(u.Base.Name),
		AvatarURL:   strings.TrimSpace(u.Base.Avatar),
		Intro:       strings.TrimSpace(parseRawID(u.Base.Desc)),
		WorksCount:  u.Stat.WorksCount,
		Followers:   rawInt64(u.Relation.Fans),
		EncryptedID: encID,
	}
	if len(u.Tag.SubTitles) > 0 {
		p.Role = strings.TrimSpace(u.Tag.SubTitles[0].Text)
	}
	uid := schemaQueryParam(u.Expand.Schema, "uid")
	p.HongguoID = uid
	// Cache an endpoint-usable ID for this person so callers passing p.UserID
	// (the UGC user_id) to CelebrityHomepage / CelebrityWorks can resolve it.
	endpointID := firstNonEmpty(encID, actorID)
	return p, endpointID
}

func (c *Client) rememberCelebrityIDs(aliases []string, target string) {
	target = strings.TrimSpace(target)
	if target == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.celebrityIDs == nil || len(c.celebrityIDs) >= maxCelebrityIDCache {
		c.celebrityIDs = make(map[string]string)
	}
	for _, a := range aliases {
		a = strings.TrimSpace(a)
		if a != "" {
			c.celebrityIDs[a] = target
		}
	}
}

func (c *Client) rememberCelebrityName(ids []string, name string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.celebrityNames == nil || len(c.celebrityNames) >= maxCelebrityIDCache {
		c.celebrityNames = make(map[string]string)
	}
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" {
			c.celebrityNames[id] = name
		}
	}
}

func (c *Client) celebrityNameFor(userID string) string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.celebrityNames[userID]
}

func (c *Client) celebrityEndpointParam(userID string) string {
	c.mu.RLock()
	cached := c.celebrityIDs[userID]
	c.mu.RUnlock()
	return firstNonEmpty(cached, userID)
}

// SeriesCast returns who made a series, in the app's order (主演, 配角, 编剧,
// 导演, 参演), from celebrity/list with list_type=3 (MainCreators) and
// series_id. The 出品方 (creator_type 2) is left to Series.Producer. When a
// series lists nobody else (some 漫剧 only list 出品方), it falls back to the
// detail's 主演 names resolved via user-info search. Live 2026-12-29 note: on 漫剧, MainCreators rows can be fictional
// 角色 cards (user_expand.comic_celebrity_id with actor_id null, e.g. "苏尘")
// rather than actors; CelebrityHomepage/CelebrityWorks expect a real celebrity
// and return 100103 for such role cards. On 真人剧 (actor bios) the full chain
// SeriesCast -> CelebrityHomepage -> CelebrityWorks is verified live.
// offset/count slice the resulting people client-side.
func (c *Client) SeriesCast(ctx context.Context, seriesID string, offset, count int) ([]Person, error) {
	seriesID = strings.TrimSpace(seriesID)
	if seriesID == "" {
		return nil, errors.New("hg: empty series ID for SeriesCast")
	}
	if offset < 0 {
		offset = 0
	}
	if count <= 0 {
		count = 20
	}

	var listErr error
	var cast []Person
	data, err := c.officialGetData(ctx, celebrityListPath, [][2]string{
		{"series_id", seriesID},
		{"count", strconv.Itoa(celebrityCastGroupCount)},
		{"offset", "0"},
		{"list_type", strconv.Itoa(celebrityListMainCrt)},
	})
	if err != nil {
		listErr = err
	} else {
		var payload struct {
			Main []struct {
				CreatorType int                 `json:"ugc_creator_type"`
				Users       []celebrityCastUser `json:"ugc_user_infos"`
			} `json:"main_creator_user_list"`
		}
		if uerr := json.Unmarshal(data, &payload); uerr != nil {
			listErr = uerr
		} else {
			seen := map[string]bool{}
			for _, g := range payload.Main {
				if g.CreatorType == creatorProducer {
					continue
				}
				for _, u := range g.Users {
					p, endpointID := u.person()
					if p.UserID == "" || p.Name == "" || seen[p.UserID] || len(cast) >= celebrityCastMaxPeople {
						continue
					}
					seen[p.UserID] = true
					if endpointID != "" {
						c.rememberCelebrityIDs([]string{p.UserID, p.EncryptedID, p.HongguoID}, endpointID)
					}
					c.rememberCelebrityName([]string{p.UserID, p.EncryptedID, endpointID}, p.Name)
					cast = append(cast, p)
				}
			}
		}
	}

	if len(cast) == 0 {
		fallback := c.seriesCastFromDetail(ctx, seriesID)
		if len(fallback) > 0 {
			cast = fallback
		} else if listErr != nil {
			return nil, listErr
		}
	}

	if offset >= len(cast) {
		return nil, nil
	}
	end := min(offset+count, len(cast))
	out := cast[offset:end]
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// seriesCastFromDetail resolves detail.Actors (the 主演 info row) to user
// accounts via /reading/bookapi/search/user-info/v1/ (show_type 519 cells).
func (c *Client) seriesCastFromDetail(ctx context.Context, seriesID string) []Person {
	if c.sdkClient() == nil {
		return nil
	}
	detail, err := c.GetSeries(ctx, seriesID)
	if err != nil || len(detail.Actors) == 0 {
		return nil
	}
	var out []Person
	seen := map[string]bool{}
	for _, name := range detail.Actors {
		name = strings.TrimSpace(name)
		if name == "" || ctx.Err() != nil || len(out) >= 20 {
			continue
		}
		p, ok := c.searchCelebrityUser(ctx, name)
		if !ok || seen[p.UserID] {
			continue
		}
		seen[p.UserID] = true
		out = append(out, p)
	}
	return out
}

func (c *Client) searchCelebrityUser(ctx context.Context, name string) (Person, bool) {
	data, err := c.officialGetData(ctx, userInfoSearchPath, [][2]string{
		{"query", name},
		{"offset", "0"},
		{"count", "10"},
		{"passback", ""},
		{"user_is_login", "0"},
		{"search_source", "search"},
	})
	if err != nil {
		return Person{}, false
	}
	var cells []struct {
		ShowType int                 `json:"show_type"`
		Users    []celebrityCastUser `json:"celebrity_user_list"`
	}
	if json.Unmarshal(data, &cells) != nil {
		return Person{}, false
	}
	var chosen *celebrityCastUser
	for i := range cells {
		for j := range cells[i].Users {
			u := &cells[i].Users[j]
			p, _ := u.person()
			if p.UserID == "" {
				continue
			}
			if chosen == nil {
				chosen = u
			}
			if cells[i].ShowType == showTypeAccount && p.Name == name {
				chosen = u
				goto found
			}
		}
	}
found:
	if chosen == nil {
		return Person{}, false
	}
	p, endpointID := chosen.person()
	if p.Name == "" || p.UserID == "" {
		return Person{}, false
	}
	if endpointID != "" {
		c.rememberCelebrityIDs([]string{p.UserID, p.HongguoID, endpointID}, endpointID)
	}
	c.rememberCelebrityName([]string{p.UserID, p.HongguoID, endpointID}, p.Name)
	return p, true
}

// CelebrityHomepage loads celebrity/homepage by encrypted_celebrity_id
// ("#c8662_...") or numeric celebrity_id (the endpoint accepts both live).
// Person.UserID is filled with the numeric celebrity_id and Person.EncryptedID
// with the returned encrypted_celebrity_id.
func (c *Client) CelebrityHomepage(ctx context.Context, userID string) (Person, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return Person{}, errors.New("hg: empty user ID for CelebrityHomepage")
	}
	param := c.celebrityEndpointParam(userID)
	candidates := []string{param}
	if param != userID {
		candidates = append(candidates, userID)
	}
	data, err := c.tryCelebrityHomepage(ctx, candidates)
	if err != nil {
		// A UGC account id (or numeric id with no celebrity mapping cached) is
		// rejected with code 100103; resolve its display name to a numeric
		// celebrity actor_id via user-info search and retry once.
		if resolved := c.resolveCelebrityEndpointID(ctx, userID); resolved != "" && resolved != param {
			candidates = append([]string{resolved}, candidates...)
			data, err = c.tryCelebrityHomepage(ctx, candidates)
		}
	}
	if err != nil {
		return Person{}, err
	}
	var payload struct {
		Info struct {
			CelebrityID json.RawMessage `json:"celebrity_id"`
			EncID       string          `json:"encrypted_celebrity_id"`
			Nickname    string          `json:"nickname"`
			Name        string          `json:"name"`
			Avatar      string          `json:"avatar"`
			Intro       string          `json:"intro"`
			Schema      string          `json:"schema"`
			WorksCount  int             `json:"works_count"`
			WorkCount   int             `json:"work_count"`
			Followers   json.RawMessage `json:"follower_count"`
			FansNum     json.RawMessage `json:"fans_num"`
			Stat        struct {
				Works int `json:"celebrity_work_cnt"`
			} `json:"user_stat"`
			Relation struct {
				Fans json.RawMessage `json:"fans_num"`
			} `json:"user_relation"`
		} `json:"celebrity_info"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return Person{}, fmt.Errorf("hg: celebrity homepage data: %w", err)
	}
	info := payload.Info
	numID := parseRawID(info.CelebrityID)
	if numID == "0" {
		numID = ""
	}
	encID := strings.TrimSpace(info.EncID)
	uid := schemaQueryParam(info.Schema, "uid")
	works := info.WorksCount
	if works == 0 {
		works = firstNonZero(info.WorkCount, info.Stat.Works)
	}
	followers := firstNonZeroInt64(rawInt64(info.Followers), rawInt64(info.FansNum), rawInt64(info.Relation.Fans))

	p := Person{
		UserID:      firstNonEmpty(numID, numericOnlyID(userID)),
		HongguoID:   firstNonEmpty(uid, numID),
		Name:        strings.TrimSpace(firstNonEmpty(info.Nickname, info.Name)),
		AvatarURL:   strings.TrimSpace(info.Avatar),
		Intro:       strings.TrimSpace(info.Intro),
		WorksCount:  works,
		Followers:   followers,
		EncryptedID: encID,
	}
	if p.Name == "" && p.UserID == "" && encID == "" {
		return Person{}, fmt.Errorf("hg: celebrity homepage returned empty profile for %s", userID)
	}
	target := firstNonEmpty(encID, p.UserID)
	c.rememberCelebrityIDs([]string{userID, p.UserID, encID, uid}, target)
	c.rememberCelebrityName([]string{userID, p.UserID, encID, uid}, p.Name)
	return p, nil
}

func (c *Client) tryCelebrityHomepage(ctx context.Context, candidates []string) (json.RawMessage, error) {
	var lastErr error
	seen := map[string]bool{}
	for _, id := range candidates {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] || ctx.Err() != nil {
			continue
		}
		seen[id] = true
		data, err := c.officialGetData(ctx, celebrityHomepagePath, [][2]string{{"encrypted_celebrity_id", id}})
		if err == nil {
			return data, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = errors.New("hg: no celebrity homepage candidates")
	}
	return nil, lastErr
}

func (c *Client) resolveCelebrityEndpointID(ctx context.Context, userID string) string {
	name := c.celebrityNameFor(userID)
	if name == "" && c.sdkClient() != nil && numericOnlyID(userID) != "" {
		if p, err := c.Person(ctx, userID); err == nil {
			name = p.Name
		}
	}
	if name == "" {
		return ""
	}
	found, ok := c.searchCelebrityUser(ctx, name)
	if !ok {
		return ""
	}
	return c.celebrityEndpointParam(found.UserID)
}

type celebrityWorkVideo struct {
	SeriesID    json.RawMessage `json:"series_id"`
	SeriesIDStr string          `json:"series_id_str"`
	Title       string          `json:"title"`
	Cover       string          `json:"cover"`
	HorizCover  string          `json:"horiz_cover"`
	VideoDesc   string          `json:"video_desc"`
	Score       json.RawMessage `json:"score"`
	RecText     string          `json:"rec_text"`
	SubTitle    string          `json:"sub_title"`
	Copyright   string          `json:"copyright"`
	ContentType int             `json:"content_type"`
	EpisodeCnt  int             `json:"episode_cnt"`
}

// CelebrityWorks loads celebrity/works pages. encrypted_celebrity_ids is a
// String in GetCelebrityWorksRequest.java (comma-joined for multiple IDs; we
// pass one), and req_scene=0 is what the app's starring panel sends.
//
// Live verification (2026-12-29) showed the server ignores the offset query
// value and returns up to count+1 items from index 0, with total_count giving
// the true total. We therefore pass offset and a count covering offset+count,
// slice client-side at offset, and compute NextCursor / HasMore from the slice
// and total_count so pages never repeat or skip works.
type celebrityWorkEntry struct {
	HasMore    bool                 `json:"has_more"`
	TotalCount int                  `json:"total_count"`
	VideoList  []celebrityWorkVideo `json:"video_list"`
}

func (c *Client) CelebrityWorks(ctx context.Context, userID, cursor string) (Page[Series], error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return Page[Series]{}, errors.New("hg: empty user ID for CelebrityWorks")
	}
	offset := 0
	if s := strings.TrimSpace(cursor); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 0 {
			return Page[Series]{}, fmt.Errorf("hg: invalid CelebrityWorks cursor %q", cursor)
		}
		offset = n
	}
	count := celebrityWorksPageSize
	reqCount := offset + count

	fetchWorks := func(idParam string) (json.RawMessage, error) {
		return c.officialGetData(ctx, celebrityWorksPath, [][2]string{
			{"encrypted_celebrity_ids", idParam},
			{"offset", strconv.Itoa(offset)},
			{"count", strconv.Itoa(reqCount)},
			{"req_scene", "0"},
		})
	}
	param := c.celebrityEndpointParam(userID)
	data, err := fetchWorks(param)
	if err != nil && param != userID {
		param = userID
		data, err = fetchWorks(param)
	}
	if err != nil {
		return Page[Series]{}, err
	}
	entry := pickCelebrityWorkEntry(data, param)
	if len(entry.VideoList) == 0 {
		// A UGC account id has no works of its own; resolve its celebrity id
		// through cached or searched actor_id once and retry.
		if resolved := c.resolveCelebrityEndpointID(ctx, userID); resolved != "" && resolved != param {
			if d2, e2 := fetchWorks(resolved); e2 == nil {
				if e2Entry := pickCelebrityWorkEntry(d2, resolved); len(e2Entry.VideoList) > 0 {
					entry = e2Entry
				}
			}
		}
	}

	cards := make([]Series, 0, len(entry.VideoList))
	seen := map[string]bool{}
	for _, v := range entry.VideoList {
		id := firstNonEmpty(parseRawID(v.SeriesID), strings.TrimSpace(v.SeriesIDStr))
		if id == "" || id == "0" || seen[id] {
			continue
		}
		seen[id] = true
		score := strings.TrimSpace(parseRawID(v.Score))
		if score == "" || score == "0" || score == "0.0" {
			score = strings.TrimSpace(v.RecText)
		}
		cat := ""
		if parts := strings.Split(v.SubTitle, "·"); len(parts) > 0 {
			first := strings.TrimSpace(parts[0])
			if first != "" && !strings.HasSuffix(first, "集") {
				cat = first
			}
		}
		cards = append(cards, Series{
			ID:           id,
			Title:        strings.TrimSpace(v.Title),
			CoverURL:     firstNonEmpty(strings.TrimSpace(v.Cover), strings.TrimSpace(v.HorizCover)),
			Abstract:     strings.TrimSpace(v.VideoDesc),
			Score:        score,
			Category:     cat,
			EpisodeCount: v.EpisodeCnt,
			Producer:     strings.TrimSpace(v.Copyright),
			ContentType:  v.ContentType,
		})
	}
	if len(cards) == 0 || offset >= len(cards) {
		return Page[Series]{}, nil
	}
	end := min(offset+count, len(cards))
	items := append([]Series(nil), cards[offset:end]...)

	// Best-effort hydration of up to one batch of cards missing core fields.
	var needIDs []string
	for _, s := range items {
		if s.Title == "" || s.CoverURL == "" || s.EpisodeCount == 0 || s.ContentType == 0 {
			needIDs = append(needIDs, s.ID)
		}
	}
	if len(needIDs) > celebrityWorksMaxHydrat {
		needIDs = needIDs[:celebrityWorksMaxHydrat]
	}
	if len(needIDs) > 0 {
		byID := c.hydrateSeriesCards(ctx, needIDs, celebrityWorksMaxHydrat)
		for i := range items {
			if det, ok := byID[items[i].ID]; ok {
				items[i] = mergeSeriesMetaMissing(items[i], det)
			}
		}
	}

	hasMore := end < len(cards) || (entry.TotalCount > 0 && end < entry.TotalCount) ||
		(entry.TotalCount <= 0 && entry.HasMore && len(items) == count && offset+count == end)
	nextCursor := ""
	if hasMore {
		nextCursor = strconv.Itoa(end)
	}
	for _, s := range items {
		if s.ContentType != 0 {
			c.noteContentType(s.ID, s.ContentType)
		}
	}
	return Page[Series]{Items: items, Cursor: nextCursor, HasMore: hasMore}, nil
}

func pickCelebrityWorkEntry(data json.RawMessage, key string) celebrityWorkEntry {
	var payload struct {
		Works map[string]celebrityWorkEntry `json:"works"`
	}
	if json.Unmarshal(data, &payload) != nil || len(payload.Works) == 0 {
		return celebrityWorkEntry{}
	}
	if entry, ok := payload.Works[key]; ok {
		return entry
	}
	for _, entry := range payload.Works {
		return entry
	}
	return celebrityWorkEntry{}
}

func schemaQueryParam(schema, key string) string {
	schema = strings.TrimSpace(schema)
	if schema == "" {
		return ""
	}
	u, err := url.Parse(schema)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(u.Query().Get(key))
}

func rawInt64(raw json.RawMessage) int64 {
	s := strings.TrimSpace(parseRawID(raw))
	if s == "" || s == "null" {
		return 0
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return n
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return int64(f)
	}
	return 0
}

func firstNonZero(vals ...int) int {
	for _, v := range vals {
		if v != 0 {
			return v
		}
	}
	return 0
}

func firstNonZeroInt64(vals ...int64) int64 {
	for _, v := range vals {
		if v != 0 {
			return v
		}
	}
	return 0
}

func numericOnlyID(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return ""
		}
	}
	return s
}
