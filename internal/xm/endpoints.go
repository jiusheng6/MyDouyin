package xm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"
)

// unmarshalDataOrRoot decodes env.Full first and then overlays env.Data when
// env.Data is a JSON object, handling Ximalaya endpoints that place fields
// either at the envelope root or under "data".
func unmarshalDataOrRoot(env rawEnvelope, dst any) error {
	var err error
	if len(env.Full) > 0 {
		err = json.Unmarshal(env.Full, dst)
	}
	data := bytes.TrimSpace(env.Data)
	if len(data) > 0 && data[0] == '{' {
		if derr := json.Unmarshal(data, dst); derr == nil {
			return nil
		}
	}
	return err
}

type rawAlbum struct {
	AlbumID          flexString      `json:"albumId"`
	ID               flexString      `json:"id"`
	BusinessID       flexString      `json:"businessId"`
	URL              string          `json:"url"`
	AlbumTitle       string          `json:"albumTitle"`
	Title            string          `json:"title"`
	Name             string          `json:"name"`
	AlbumUserNick    string          `json:"albumUserNickName"`
	AnchorName       string          `json:"anchorName"`
	Nickname         string          `json:"nickname"`
	Author           string          `json:"author"`
	AnchorID         flexString      `json:"anchorId"`
	UID              flexString      `json:"uid"`
	AnchorUID        flexString      `json:"anchorUid"`
	AlbumCoverPath   string          `json:"albumCoverPath"`
	CoverOrigin      string          `json:"coverOrigin"`
	CoverLarge       string          `json:"coverLarge"`
	CoverMiddle      string          `json:"coverMiddle"`
	CoverSmall       string          `json:"coverSmall"`
	CoverPath        string          `json:"coverPath"`
	CoverPathSnake   string          `json:"cover_path"`
	CoverURL         string          `json:"coverUrl"`
	Cover            string          `json:"cover"`
	Pic              string          `json:"pic"`
	Intro            string          `json:"intro"`
	RichIntro        string          `json:"richIntro"`
	ShortIntro       string          `json:"shortIntro"`
	CustomTitle      string          `json:"customTitle"`
	CustomTitleSnake string          `json:"custom_title"`
	Subtitle         string          `json:"subtitle"`
	CategoryTitle    string          `json:"categoryTitle"`
	CategoryName     string          `json:"categoryName"`
	Category         string          `json:"category"`
	AlbumTrackCount  flexInt64       `json:"albumTrackCount"`
	TracksCount      flexInt64       `json:"tracksCount"`
	TrackCount       flexInt64       `json:"trackCount"`
	Tracks           flexInt64       `json:"tracks"`
	AlbumPlayCount   flexInt64       `json:"albumPlayCount"`
	PlayCount        flexInt64       `json:"playCount"`
	PlayTimes        flexInt64       `json:"playTimes"`
	PlaysCounts      flexInt64       `json:"playsCounts"`
	Play             flexInt64       `json:"play"`
	AlbumScore       flexFloat64     `json:"albumScore"`
	Score            flexFloat64     `json:"score"`
	IsFinished       json.RawMessage `json:"isFinished"`
	IsFinishedSnake  json.RawMessage `json:"is_finished"`
	IsPaid           flexBool        `json:"isPaid"`
	IsPaidSnake      flexBool        `json:"is_paid"`
	PriceTypeEnum    flexInt64       `json:"priceTypeEnum"`
	IsVIPFree        flexBool        `json:"isVipFree"`
	IsVIP            flexBool        `json:"isVip"`
	IsVIPSnake       flexBool        `json:"is_vip"`
	VIPFreeType      flexInt64       `json:"vipFreeType"`
	VIPType          flexInt64       `json:"vipType"`
	IsRecordDesc     *flexBool       `json:"isRecordDesc"`
	LastUptrackTitle string          `json:"lastUptrackTitle"`
	LastUptrackAt    flexString      `json:"lastUptrackAt"`
	UpdatedAt        flexString      `json:"updatedAt"`

	AlbumNested *rawAlbum `json:"album"`
	AlbumInfo   *rawAlbum `json:"albumInfo"`
	DataNested  *rawAlbum `json:"data"`
}

func (r rawAlbum) toAlbum() Album {
	src := r
	for _, nested := range []*rawAlbum{r.AlbumInfo, r.AlbumNested, r.DataNested} {
		if nested != nil && (nested.AlbumID != "" || nested.ID != "" || nested.Title != "" || nested.AlbumTitle != "") {
			src = mergeRawAlbum(src, *nested)
		}
	}
	id := firstNonEmpty(src.AlbumID.String(), src.ID.String(), src.BusinessID.String())
	if id == "" && src.URL != "" {
		if m := reAlbumURLID.FindStringSubmatch(src.URL); len(m) == 2 {
			id = m[1]
		}
	}
	title := stripHighlight(firstNonEmpty(src.AlbumTitle, src.Title, src.Name))
	author := stripHighlight(firstNonEmpty(src.AlbumUserNick, src.AnchorName, src.Nickname, src.Author))
	authorUID := firstNonEmpty(src.AnchorID.String(), src.UID.String(), src.AnchorUID.String())
	cover := NormalizeImageURL(firstNonEmpty(
		src.AlbumCoverPath, src.CoverOrigin, src.CoverLarge, src.CoverMiddle,
		src.CoverPath, src.CoverPathSnake, src.CoverURL, src.Pic, src.CoverSmall, src.Cover,
	))
	intro := cleanHTMLText(stripHighlight(firstNonEmpty(
		src.Intro, src.RichIntro, src.ShortIntro, src.CustomTitle, src.CustomTitleSnake, src.Subtitle,
	)))
	cat := firstNonEmpty(src.CategoryTitle, src.CategoryName, src.Category)
	tracks := int(firstPositive(src.AlbumTrackCount, src.TracksCount, src.TrackCount, src.Tracks))
	plays := firstPositive(src.AlbumPlayCount, src.PlayCount, src.PlayTimes, src.PlaysCounts, src.Play)
	score := float64(src.AlbumScore)
	if score == 0 {
		score = float64(src.Score)
	}
	finRaw := src.IsFinished
	if len(bytes.TrimSpace(finRaw)) == 0 {
		finRaw = src.IsFinishedSnake
	}
	var isRecDesc, hasRecDesc bool
	if src.IsRecordDesc != nil {
		isRecDesc = bool(*src.IsRecordDesc)
		hasRecDesc = true
	}
	updated := formatFlexDate(firstNonEmpty(src.LastUptrackAt.String(), src.UpdatedAt.String()))
	return Album{
		ID:               id,
		Title:            title,
		Author:           author,
		AuthorUID:        authorUID,
		CoverURL:         cover,
		Intro:            intro,
		Category:         cat,
		TrackCount:       tracks,
		PlayCount:        plays,
		Score:            score,
		IsFinished:       parseIsFinished(finRaw),
		IsPaid:           bool(src.IsPaid) || bool(src.IsPaidSnake) || src.PriceTypeEnum > 0,
		IsVIP:            bool(src.IsVIPFree) || bool(src.IsVIP) || bool(src.IsVIPSnake) || src.VIPFreeType > 0 || src.VIPType > 0,
		IsRecordDesc:     isRecDesc,
		HasRecordDesc:    hasRecDesc,
		LastUptrackTitle: strings.TrimSpace(src.LastUptrackTitle),
		UpdatedAt:        updated,
	}
}

func mergeRawAlbum(base, over rawAlbum) rawAlbum {
	if base.AlbumID == "" {
		base.AlbumID = over.AlbumID
	}
	if base.ID == "" {
		base.ID = over.ID
	}
	if base.AlbumTitle == "" {
		base.AlbumTitle = over.AlbumTitle
	}
	if base.Title == "" {
		base.Title = over.Title
	}
	if base.AlbumUserNick == "" {
		base.AlbumUserNick = over.AlbumUserNick
	}
	if base.AnchorName == "" {
		base.AnchorName = over.AnchorName
	}
	if base.Nickname == "" {
		base.Nickname = over.Nickname
	}
	if base.AnchorID == "" {
		base.AnchorID = over.AnchorID
	}
	if base.UID == "" {
		base.UID = over.UID
	}
	if base.AlbumCoverPath == "" {
		base.AlbumCoverPath = over.AlbumCoverPath
	}
	if base.CoverLarge == "" {
		base.CoverLarge = over.CoverLarge
	}
	if base.CoverPath == "" {
		base.CoverPath = over.CoverPath
	}
	if base.Cover == "" {
		base.Cover = over.Cover
	}
	if base.CoverURL == "" {
		base.CoverURL = over.CoverURL
	}
	if base.Intro == "" {
		base.Intro = over.Intro
	}
	if base.CategoryTitle == "" {
		base.CategoryTitle = over.CategoryTitle
	}
	if base.CategoryName == "" {
		base.CategoryName = over.CategoryName
	}
	if base.AlbumTrackCount == 0 {
		base.AlbumTrackCount = over.AlbumTrackCount
	}
	if base.TracksCount == 0 {
		base.TracksCount = over.TracksCount
	}
	if base.Tracks == 0 {
		base.Tracks = over.Tracks
	}
	if base.AlbumPlayCount == 0 {
		base.AlbumPlayCount = over.AlbumPlayCount
	}
	if base.PlayCount == 0 {
		base.PlayCount = over.PlayCount
	}
	if base.PlayTimes == 0 {
		base.PlayTimes = over.PlayTimes
	}
	if base.Score == 0 {
		base.Score = over.Score
	}
	if len(base.IsFinished) == 0 {
		base.IsFinished = over.IsFinished
	}
	if !base.IsPaid {
		base.IsPaid = over.IsPaid
	}
	if !base.IsVIPFree {
		base.IsVIPFree = over.IsVIPFree
	}
	if base.VIPFreeType == 0 {
		base.VIPFreeType = over.VIPFreeType
	}
	if base.IsRecordDesc == nil {
		base.IsRecordDesc = over.IsRecordDesc
	}
	if base.LastUptrackTitle == "" {
		base.LastUptrackTitle = over.LastUptrackTitle
	}
	if base.UpdatedAt == "" {
		base.UpdatedAt = over.UpdatedAt
	}
	return base
}

func mergeAlbum(a, b Album) Album {
	if a.ID == "" {
		a.ID = b.ID
	}
	if b.Title != "" {
		a.Title = b.Title
	}
	if b.Author != "" {
		a.Author = b.Author
	}
	if b.AuthorUID != "" {
		a.AuthorUID = b.AuthorUID
	}
	if b.CoverURL != "" {
		a.CoverURL = b.CoverURL
	}
	if len(b.Intro) > len(a.Intro) {
		a.Intro = b.Intro
	}
	if b.Category != "" {
		a.Category = b.Category
	}
	if b.TrackCount > 0 {
		a.TrackCount = b.TrackCount
	}
	if b.PlayCount > a.PlayCount {
		a.PlayCount = b.PlayCount
	}
	if b.Score > 0 {
		a.Score = b.Score
	}
	a.IsFinished = a.IsFinished || b.IsFinished
	a.IsPaid = a.IsPaid || b.IsPaid
	a.IsVIP = a.IsVIP || b.IsVIP
	if b.HasRecordDesc {
		a.IsRecordDesc = b.IsRecordDesc
		a.HasRecordDesc = true
	}
	if b.LastUptrackTitle != "" {
		a.LastUptrackTitle = b.LastUptrackTitle
	}
	if b.UpdatedAt != "" {
		a.UpdatedAt = b.UpdatedAt
	}
	return a
}

func sanitizeAlbums(in []Album) []Album {
	seen := make(map[string]bool, len(in))
	out := make([]Album, 0, len(in))
	for _, a := range in {
		a.ID = strings.TrimSpace(a.ID)
		if a.ID == "" || seen[a.ID] {
			continue
		}
		a.CoverURL = NormalizeImageURL(a.CoverURL)
		seen[a.ID] = true
		out = append(out, a)
	}
	return out
}

func firstPositive(vals ...flexInt64) int64 {
	for _, v := range vals {
		if v > 0 {
			return int64(v)
		}
	}
	return 0
}

func formatFlexDate(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || s == "0" {
		return ""
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil && n > 0 {
		var t time.Time
		if n >= 1e12 {
			t = time.UnixMilli(n)
		} else {
			t = time.Unix(n, 0)
		}
		return t.Local().Format("2006-01-02")
	}
	return s
}

type rawTrack struct {
	TrackID        flexString `json:"trackId"`
	ID             flexString `json:"id"`
	AlbumID        flexString `json:"albumId"`
	AlbumIDSnake   flexString `json:"album_id"`
	AlbumTitle     string     `json:"albumTitle"`
	AlbumTitleSnk  string     `json:"album_title"`
	Title          string     `json:"title"`
	TrackTitle     string     `json:"trackTitle"`
	Nickname       string     `json:"nickname"`
	Author         string     `json:"author"`
	CoverLarge     string     `json:"coverLarge"`
	CoverMiddle    string     `json:"coverMiddle"`
	CoverSmall     string     `json:"coverSmall"`
	CoverPath      string     `json:"coverPath"`
	CoverPathSnake string     `json:"cover_path"`
	CoverURL       string     `json:"coverUrl"`
	Intro          string     `json:"intro"`
	OrderNo        flexInt64  `json:"orderNo"`
	OrderNum       flexInt64  `json:"orderNum"`
	Index          flexInt64  `json:"index"`
	Duration       flexInt64  `json:"duration"`
	PlayTimes      flexInt64  `json:"playtimes"`
	PlayTimesCamel flexInt64  `json:"playTimes"`
	PlayCount      flexInt64  `json:"playCount"`
	PlayCountSnake flexInt64  `json:"play_count"`
	Play           flexInt64  `json:"play"`
	Likes          flexInt64  `json:"likes"`
	CountLike      flexInt64  `json:"count_like"`
	CreatedAt      flexInt64  `json:"createdAt"`
	CreatedAtSnake flexInt64  `json:"created_at"`
	IsPaid         flexBool   `json:"isPaid"`
	IsPaidSnake    flexBool   `json:"is_paid"`
	IsAuthorized   *flexBool  `json:"isAuthorized"`
	IsFree         *flexBool  `json:"isFree"`
	PlayPathHq     string     `json:"playPathHq"`
	PlayPathAac64  string     `json:"playPathAacv164"`
	PlayPathAac24  string     `json:"playPathAacv224"`
	PlayURL64      string     `json:"playUrl64"`
	PlayPath64Snk  string     `json:"play_path_64"`
	PlayURL32      string     `json:"playUrl32"`
	PlayPath32Snk  string     `json:"play_path_32"`
}

func (r rawTrack) toTrack() Track {
	id := firstNonEmpty(r.TrackID.String(), r.ID.String())
	albumID := firstNonEmpty(r.AlbumID.String(), r.AlbumIDSnake.String())
	title := stripHighlight(firstNonEmpty(r.Title, r.TrackTitle))
	cover := NormalizeImageURL(firstNonEmpty(
		r.CoverLarge, r.CoverMiddle, r.CoverPath, r.CoverPathSnake, r.CoverURL, r.CoverSmall,
	))
	isPaid := bool(r.IsPaid) || bool(r.IsPaidSnake)
	isFree := !isPaid
	if r.IsFree != nil {
		isFree = bool(*r.IsFree)
	}
	isAuth := !isPaid || isFree
	if r.IsAuthorized != nil {
		isAuth = bool(*r.IsAuthorized)
	}
	created := firstPositive(r.CreatedAt, r.CreatedAtSnake)
	if created >= 1e12 {
		created /= 1000
	}
	return Track{
		ID:           id,
		AlbumID:      albumID,
		AlbumTitle:   stripHighlight(firstNonEmpty(r.AlbumTitle, r.AlbumTitleSnk)),
		Title:        title,
		Author:       stripHighlight(firstNonEmpty(r.Nickname, r.Author)),
		CoverURL:     cover,
		Intro:        cleanHTMLText(r.Intro),
		OrderNo:      int(firstPositive(r.OrderNo, r.OrderNum, r.Index)),
		DurationSec:  int(r.Duration),
		PlayCount:    firstPositive(r.PlayTimes, r.PlayTimesCamel, r.PlayCount, r.PlayCountSnake, r.Play),
		Likes:        firstPositive(r.Likes, r.CountLike),
		CreatedAt:    created,
		IsPaid:       isPaid,
		IsAuthorized: isAuth,
		IsFree:       isFree,
		PlayURL64:    upgradeCDNHTTPS(firstNonEmpty(r.PlayPathHq, r.PlayPathAac64, r.PlayURL64, r.PlayPath64Snk)),
		PlayURL32:    upgradeCDNHTTPS(firstNonEmpty(r.PlayPathAac24, r.PlayURL32, r.PlayPath32Snk)),
	}
}

func (c *Client) HomeChannels(ctx context.Context) ([]HomeChannel, error) {
	ts := strconv.FormatInt(c.now().UnixMilli(), 10)
	env, _, err := c.doJSON(ctx, requestSpec{
		Host: HostMobile,
		Path: "/lite-mobile/index/v1/subPages/" + ts,
		Query: url.Values{
			"latestTheaterViewTimestamp": {"0"},
			"theaterDefaultMark":         {"0"},
		},
	})
	if err != nil {
		return nil, err
	}
	var payload struct {
		SubPages []struct {
			PageID     flexInt64 `json:"pageId"`
			Title      string    `json:"title"`
			Name       string    `json:"name"`
			CategoryID flexInt64 `json:"categoryId"`
		} `json:"subPages"`
	}
	if err := unmarshalDataOrRoot(env, &payload); err != nil {
		return nil, err
	}
	out := make([]HomeChannel, 0, len(payload.SubPages))
	c.mu.Lock()
	for _, sp := range payload.SubPages {
		title := firstNonEmpty(sp.Title, sp.Name)
		pid := int(sp.PageID)
		cid := int(sp.CategoryID)
		if pid <= 0 || title == "" {
			continue
		}
		c.pageCatID[pid] = cid
		out = append(out, HomeChannel{PageID: pid, Title: title, CategoryID: cid})
	}
	c.mu.Unlock()
	return out, nil
}

func (c *Client) HomeFeed(ctx context.Context, pageID, tabID int) (HomeFeed, error) {
	if pageID < 0 {
		pageID = 0
	}
	feed, err := c.homeFeedModules(ctx, pageID, tabID)
	if err != nil {
		return HomeFeed{}, err
	}

	// Channels such as 小说 answer a tabless request with only a pageTab module.
	if tabID <= 0 && len(feed.Tabs) > 0 && len(feed.Shelves) == 0 && len(feed.Items) == 0 {
		tabs := feed.Tabs
		tabID = tabs[0].TabID
		next, nerr := c.homeFeedModules(ctx, pageID, tabID)
		if nerr != nil {
			return HomeFeed{}, nerr
		}
		if len(next.Tabs) == 0 {
			next.Tabs = tabs
		}
		feed = next
	}
	feed.TabID = tabID

	// Responses fetched with tabId omit the pageTab module; keep tabs cached per page.
	c.mu.Lock()
	if c.pageTabs == nil {
		c.pageTabs = map[int][]HomeTab{}
	}
	if len(feed.Tabs) > 0 {
		c.pageTabs[pageID] = append([]HomeTab(nil), feed.Tabs...)
	} else if cached := c.pageTabs[pageID]; len(cached) > 0 {
		feed.Tabs = cached
	}
	c.mu.Unlock()

	// Fallback fills Items only: Shelves and Items must never hold the same list.
	if len(feed.Shelves) == 0 && len(feed.Items) == 0 {
		c.mu.RLock()
		catID := c.pageCatID[pageID]
		c.mu.RUnlock()
		pg, ferr := c.CategoryAlbums(ctx, catID, 1, 1, 30)
		if ferr != nil {
			return HomeFeed{}, ferr
		}
		feed.Items = pg.Items
	}
	return feed, nil
}

func (c *Client) homeFeedModules(ctx context.Context, pageID, tabID int) (HomeFeed, error) {
	ts := strconv.FormatInt(c.now().UnixMilli(), 10)
	q := url.Values{"pageId": {strconv.Itoa(pageID)}}
	if tabID > 0 {
		q.Set("tabId", strconv.Itoa(tabID))
	}
	env, _, err := c.doJSON(ctx, requestSpec{
		Host:  HostMobile,
		Path:  "/lite-mobile/index/v1/modules/" + ts,
		Query: q,
	})
	if err != nil {
		return HomeFeed{}, err
	}
	return parseHomeModules(env.Data)
}

func parseHomeModules(raw json.RawMessage) (HomeFeed, error) {
	var wrapper struct {
		Modules json.RawMessage `json:"modules"`
		List    json.RawMessage `json:"list"`
	}
	if err := json.Unmarshal(raw, &wrapper); err != nil {
		return HomeFeed{}, fmt.Errorf("xm: decode home modules wrapper: %w", err)
	}

	modRaw := unwrapJSON(wrapper.Modules)
	var listRaw json.RawMessage
	if len(modRaw) > 0 && modRaw[0] == '[' {
		listRaw = modRaw
	} else if len(modRaw) > 0 && modRaw[0] == '{' {
		var inner struct {
			List json.RawMessage `json:"list"`
		}
		if json.Unmarshal(modRaw, &inner) == nil {
			listRaw = unwrapJSON(inner.List)
		}
	}
	if len(listRaw) == 0 {
		listRaw = unwrapJSON(wrapper.List)
	}
	if len(listRaw) == 0 {
		return HomeFeed{}, nil
	}

	type rawTab struct {
		TabID flexInt64 `json:"tabId"`
		ID    flexInt64 `json:"id"`
		Title string    `json:"title"`
		Name  string    `json:"name"`
	}
	type rawRankGroup struct {
		ID              flexString `json:"id"`
		RankingListID   flexString `json:"rankingListId"`
		Title           string     `json:"title"`
		Name            string     `json:"name"`
		RankingListName string     `json:"rankingListName"`
		Albums          []rawAlbum `json:"albums"`
		Items           []rawAlbum `json:"items"`
		List            []rawAlbum `json:"list"`
	}
	type rawFeedEntry struct {
		ItemType string          `json:"itemType"`
		Data     json.RawMessage `json:"data"`
		Item     json.RawMessage `json:"item"`
		rawAlbum
	}
	type rawModule struct {
		ModuleType   flexString        `json:"moduleType"`
		ModuleCode   string            `json:"moduleCode"`
		ModuleID     flexString        `json:"moduleId"`
		ID           flexString        `json:"id"`
		Title        string            `json:"title"`
		Name         string            `json:"name"`
		Tabs         []rawTab          `json:"tabs"`
		TabList      []rawTab          `json:"tabList"`
		RankingLists []rawRankGroup    `json:"rankingLists"`
		Albums       []rawAlbum        `json:"albums"`
		Items        []json.RawMessage `json:"items"`
		List         []json.RawMessage `json:"list"`
		Data         json.RawMessage   `json:"data"`
	}

	var modules []rawModule
	if err := json.Unmarshal(listRaw, &modules); err != nil {
		return HomeFeed{}, fmt.Errorf("xm: decode home module list: %w", err)
	}

	var out HomeFeed
	extractFeedAlbums := func(entries []json.RawMessage, filterAlbumType bool) []Album {
		var albums []Album
		for _, rawEntry := range entries {
			var e rawFeedEntry
			if json.Unmarshal(rawEntry, &e) != nil {
				continue
			}
			if filterAlbumType && e.ItemType != "" && !strings.EqualFold(e.ItemType, "ALBUM") {
				continue
			}
			a := e.rawAlbum.toAlbum()
			nested := unwrapJSON(firstNonEmptyRaw(e.Item, e.Data))
			if len(nested) > 0 && nested[0] == '{' {
				var inner rawAlbum
				if json.Unmarshal(nested, &inner) == nil {
					a = mergeAlbum(a, inner.toAlbum())
				}
			}
			if a.ID != "" && a.Title != "" {
				albums = append(albums, a)
			}
		}
		return sanitizeAlbums(albums)
	}

	for idx, m := range modules {
		if d := unwrapJSON(m.Data); len(d) > 0 && d[0] == '{' {
			var sub rawModule
			if json.Unmarshal(d, &sub) == nil {
				if len(m.Tabs) == 0 {
					m.Tabs = firstSlice(sub.Tabs, sub.TabList)
				}
				if len(m.RankingLists) == 0 {
					m.RankingLists = sub.RankingLists
				}
				if len(m.Albums) == 0 {
					m.Albums = sub.Albums
				}
				if len(m.List) == 0 {
					m.List = firstSlice(sub.List, sub.Items)
				}
				if m.ModuleCode == "" {
					m.ModuleCode = sub.ModuleCode
				}
				if m.Title == "" {
					m.Title = firstNonEmpty(sub.Title, sub.Name)
				}
			}
		}

		code := strings.ToLower(strings.TrimSpace(m.ModuleCode))
		if code == "" {
			code = strings.ToLower(strings.TrimSpace(m.ModuleType.String()))
		}

		tabs := firstSlice(m.Tabs, m.TabList)
		for _, tb := range tabs {
			tid := int(firstPositive(tb.TabID, tb.ID))
			title := firstNonEmpty(tb.Title, tb.Name)
			if tid > 0 && title != "" {
				out.Tabs = append(out.Tabs, HomeTab{TabID: tid, Title: title})
			}
		}
		if len(tabs) == 0 {
			for _, rawEntry := range firstSlice(m.List, m.Items) {
				var tb struct {
					TabID flexInt64 `json:"tabId"`
					Title string    `json:"title"`
					Name  string    `json:"name"`
				}
				if json.Unmarshal(rawEntry, &tb) == nil && tb.TabID > 0 {
					if title := firstNonEmpty(tb.Title, tb.Name); title != "" {
						out.Tabs = append(out.Tabs, HomeTab{TabID: int(tb.TabID), Title: title})
					}
				}
			}
		}

		switch code {
		case "pagetab":
			continue
		case "rankinglists":
			groups := m.RankingLists
			if len(groups) == 0 {
				for _, rawEntry := range firstSlice(m.List, m.Items) {
					var rg rawRankGroup
					if json.Unmarshal(rawEntry, &rg) == nil {
						groups = append(groups, rg)
					}
				}
			}
			for rIdx, rg := range groups {
				rawList := firstSlice(rg.Albums, rg.Items, rg.List)
				var items []Album
				for _, ra := range rawList {
					if a := ra.toAlbum(); a.ID != "" && a.Title != "" {
						items = append(items, a)
					}
				}
				items = sanitizeAlbums(items)
				if len(items) > 0 {
					sid := firstNonEmpty(rg.ID.String(), rg.RankingListID.String(), fmt.Sprintf("rank-%d-%d", idx, rIdx))
					stitle := firstNonEmpty(rg.Title, rg.Name, rg.RankingListName, m.Title, "排行榜")
					out.Shelves = append(out.Shelves, Shelf{ID: sid, Title: stitle, Items: items})
				}
			}
		case "feedstream":
			items := extractFeedAlbums(firstSlice(m.List, m.Items), true)
			out.Items = sanitizeAlbums(append(out.Items, items...))
		case "cloudlabel", "channelstream", "square", "listenradio":
			// Non-album modules (labels, channels, banners, radio links).
			continue
		default:
			var items []Album
			for _, ra := range m.Albums {
				if a := ra.toAlbum(); a.ID != "" && a.Title != "" {
					items = append(items, a)
				}
			}
			if len(items) == 0 {
				items = extractFeedAlbums(firstSlice(m.List, m.Items), true)
			}
			items = sanitizeAlbums(items)
			if len(items) > 0 {
				sid := firstNonEmpty(m.ModuleID.String(), m.ID.String(), fmt.Sprintf("shelf-%d", idx))
				stitle := firstNonEmpty(m.Title, m.Name, "精选推荐")
				out.Shelves = append(out.Shelves, Shelf{ID: sid, Title: stitle, Items: items})
			}
		}
	}
	return out, nil
}

func firstNonEmptyRaw(vals ...json.RawMessage) json.RawMessage {
	for _, v := range vals {
		if len(unwrapJSON(v)) > 0 {
			return v
		}
	}
	return nil
}

func firstSlice[T any](slices ...[]T) []T {
	for _, s := range slices {
		if len(s) > 0 {
			return s
		}
	}
	return nil
}

func (c *Client) Categories(ctx context.Context) ([]Category, error) {
	env, _, err := c.doJSON(ctx, requestSpec{
		Host: HostWWW,
		Path: "/revision/category/v2/allCategory",
	})
	if err != nil {
		return nil, err
	}
	type rawCat struct {
		ID            flexInt64 `json:"id"`
		CategoryID    flexInt64 `json:"categoryId"`
		Name          string    `json:"name"`
		Pinyin        string    `json:"pinyin"`
		Title         string    `json:"title"`
		DisplayName   string    `json:"displayName"`
		ParentID      flexInt64 `json:"parentId"`
		IsDisplay     *flexBool `json:"isDisplay"`
		SubCategories []rawCat  `json:"subCategories"`
	}
	var payload struct {
		Categories []rawCat `json:"categories"`
		List       []rawCat `json:"categoryList"`
	}
	if err := unmarshalDataOrRoot(env, &payload); err != nil {
		return nil, err
	}
	list := firstSlice(payload.Categories, payload.List)
	out := make([]Category, 0, len(list))
	seen := map[int]bool{}
	collect := func(rc rawCat) {
		if rc.IsDisplay != nil && !bool(*rc.IsDisplay) {
			return
		}
		if rc.ParentID != 0 {
			return
		}
		id := int(firstPositive(rc.ID, rc.CategoryID))
		title := firstNonEmpty(rc.Title, rc.DisplayName, rc.Name)
		if id <= 0 || title == "" || seen[id] {
			return
		}
		seen[id] = true
		out = append(out, Category{
			ID:    id,
			Name:  firstNonEmpty(rc.Name, rc.Pinyin, title),
			Title: title,
		})
	}
	for _, rc := range list {
		collect(rc)
		for _, sub := range rc.SubCategories {
			collect(sub)
		}
	}
	return out, nil
}

func (c *Client) CategoryAlbums(ctx context.Context, categoryID, sort, page, pageSize int) (AlbumPage, error) {
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 30
	}
	if sort < 1 || sort > 3 {
		sort = 1
	}
	q := url.Values{
		"pageNum":  {strconv.Itoa(page)},
		"pageSize": {strconv.Itoa(pageSize)},
		"sort":     {strconv.Itoa(sort)},
	}
	if categoryID > 0 {
		q.Set("categoryId", strconv.Itoa(categoryID))
	}
	env, _, err := c.doJSON(ctx, requestSpec{
		Host:  HostWWW,
		Path:  "/revision/category/v2/albums",
		Query: q,
	})
	if err != nil {
		return AlbumPage{}, err
	}
	var payload struct {
		Albums     []rawAlbum `json:"albums"`
		Total      flexInt64  `json:"total"`
		TotalCount flexInt64  `json:"totalCount"`
	}
	if err := unmarshalDataOrRoot(env, &payload); err != nil {
		return AlbumPage{}, err
	}
	items := make([]Album, 0, len(payload.Albums))
	for _, ra := range payload.Albums {
		if a := ra.toAlbum(); a.ID != "" {
			items = append(items, a)
		}
	}
	items = sanitizeAlbums(items)
	total := int(firstPositive(payload.Total, payload.TotalCount))
	hasMore := (total > 0 && page*pageSize < total) || (total == 0 && len(payload.Albums) >= pageSize)
	return AlbumPage{
		Items:   items,
		Page:    page,
		Total:   total,
		HasMore: hasMore,
	}, nil
}

func (c *Client) RankBoards(ctx context.Context) ([]RankBoard, error) {
	env, _, err := c.doJSON(ctx, requestSpec{
		Host: HostWWW,
		Path: "/revision/rank/v3/cluster",
	})
	if err != nil {
		return nil, err
	}
	type rawBoardNode struct {
		ID              flexInt64      `json:"id"`
		TypeID          flexInt64      `json:"typeId"`
		ClusterID       flexInt64      `json:"clusterId"`
		RankType        flexInt64      `json:"rankType"`
		RankClusterType flexInt64      `json:"rankClusterTypeId"`
		RankClusterID   flexInt64      `json:"rankClusterId"`
		TypeTitle       string         `json:"rankClusterTypeTitle"`
		ClusterTitle    string         `json:"rankClusterTitle"`
		Title           string         `json:"title"`
		Name            string         `json:"name"`
		DisplayName     string         `json:"displayName"`
		Clusters        []rawBoardNode `json:"clusters"`
		Elements        []rawBoardNode `json:"elements"`
		SubClusters     []rawBoardNode `json:"subClusters"`
		Categories      []rawBoardNode `json:"rankClusterCategories"`
		RankClusterList []rawBoardNode `json:"rankClusterList"`
		Boards          []rawBoardNode `json:"boards"`
	}
	var payload struct {
		ClusterType []rawBoardNode `json:"clusterType"`
		Clusters    []rawBoardNode `json:"clusters"`
		ClusterList []rawBoardNode `json:"clusterList"`
		List        []rawBoardNode `json:"list"`
	}
	if err := unmarshalDataOrRoot(env, &payload); err != nil {
		return nil, err
	}
	roots := firstSlice(payload.Clusters, payload.ClusterList, payload.List, payload.ClusterType)
	var out []RankBoard
	seen := map[string]bool{}
	addBoard := func(typeID, clusterID int, prefix, title string) {
		if typeID <= 0 && clusterID <= 0 {
			return
		}
		if title == "" {
			return
		}
		fullTitle := title
		if prefix != "" && prefix != title && !strings.HasPrefix(title, prefix) {
			fullTitle = prefix + " · " + title
		}
		id := fmt.Sprintf("%d:%d", typeID, clusterID)
		if seen[id] {
			return
		}
		seen[id] = true
		out = append(out, RankBoard{
			ID:        id,
			TypeID:    typeID,
			ClusterID: clusterID,
			Title:     fullTitle,
		})
	}
	for _, root := range roots {
		if root.RankType == 3 { // Anchor rankings return anchors instead of albums.
			continue
		}
		rTitle := firstNonEmpty(root.Title, root.DisplayName, root.Name, root.TypeTitle)
		rType := int(firstPositive(root.TypeID, root.RankClusterType, root.ID))
		children := firstSlice(root.Clusters, root.Elements, root.SubClusters, root.RankClusterList, root.Boards, root.Categories)
		if len(children) == 0 {
			rCluster := int(firstPositive(root.ClusterID, root.RankClusterID, root.ID))
			addBoard(rType, rCluster, "", rTitle)
			continue
		}
		for _, ch := range children {
			cType := int(firstPositive(ch.TypeID, ch.RankClusterType))
			if cType <= 0 {
				cType = rType
			}
			cCluster := int(firstPositive(ch.ClusterID, ch.RankClusterID, ch.ID))
			cTitle := firstNonEmpty(ch.Title, ch.DisplayName, ch.Name, ch.ClusterTitle)
			addBoard(cType, cCluster, rTitle, cTitle)
		}
	}
	return out, nil
}

func (c *Client) RankAlbums(ctx context.Context, typeID, clusterID int) ([]Album, error) {
	q := url.Values{
		"typeId":    {strconv.Itoa(typeID)},
		"clusterId": {strconv.Itoa(clusterID)},
	}
	env, _, err := c.doJSON(ctx, requestSpec{
		Host:  HostWWW,
		Path:  "/revision/rank/v3/element",
		Query: q,
	})
	if err != nil {
		return nil, err
	}
	type rawRankEntry struct {
		Albums []rawAlbum `json:"albums"`
		Items  []rawAlbum `json:"items"`
		List   []rawAlbum `json:"list"`
		rawAlbum
	}
	var payload struct {
		RankList []rawRankEntry `json:"rankList"`
		Albums   []rawAlbum     `json:"albums"`
	}
	if err := unmarshalDataOrRoot(env, &payload); err != nil {
		return nil, err
	}
	var items []Album
	for _, e := range payload.RankList {
		nested := firstSlice(e.Albums, e.Items, e.List)
		if len(nested) > 0 {
			for _, ra := range nested {
				if a := ra.toAlbum(); a.ID != "" {
					items = append(items, a)
				}
			}
			continue
		}
		if a := e.rawAlbum.toAlbum(); a.ID != "" {
			items = append(items, a)
		}
	}
	for _, ra := range payload.Albums {
		if a := ra.toAlbum(); a.ID != "" {
			items = append(items, a)
		}
	}
	return sanitizeAlbums(items), nil
}

func (c *Client) HotWords(ctx context.Context) ([]string, error) {
	env, _, err := c.doJSON(ctx, requestSpec{
		Host: HostSearch,
		Path: "/hotWordBillboard/list/2.0",
		Query: url.Values{
			"categoryId": {"-1"},
			"size":       {"20"},
		},
	})
	if err != nil {
		return nil, err
	}
	type rawWord struct {
		Word        string `json:"word"`
		DisplayWord string `json:"displayWord"`
		Title       string `json:"title"`
	}
	var payload struct {
		HotWordList []rawWord `json:"hotWordList"`
		List        []rawWord `json:"list"`
	}
	if err := unmarshalDataOrRoot(env, &payload); err != nil {
		return nil, err
	}
	list := firstSlice(payload.HotWordList, payload.List)
	seen := map[string]bool{}
	out := make([]string, 0, len(list))
	for _, w := range list {
		kw := firstNonEmpty(w.Word, w.DisplayWord, w.Title)
		if kw != "" && !seen[kw] {
			seen[kw] = true
			out = append(out, kw)
		}
	}
	return out, nil
}

func (c *Client) SearchAlbums(ctx context.Context, keyword string, page, pageSize int) (AlbumPage, error) {
	kw := strings.TrimSpace(keyword)
	if kw == "" {
		return AlbumPage{Page: 1}, nil
	}
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	env, _, err := c.doJSON(ctx, requestSpec{
		Host: HostWWW,
		Path: "/revision/search",
		Query: url.Values{
			"kw":           {kw},
			"core":         {"album"},
			"page":         {strconv.Itoa(page)},
			"rows":         {strconv.Itoa(pageSize)},
			"device":       {"iPhone"},
			"condition":    {"relation"},
			"spellchecker": {"true"},
		},
	})
	if err != nil {
		return AlbumPage{}, err
	}
	docs, total, totalPages := extractSearchDocs(env.Data)
	items := make([]Album, 0, len(docs))
	for _, doc := range docs {
		var ra rawAlbum
		if json.Unmarshal(doc, &ra) == nil {
			if a := ra.toAlbum(); a.ID != "" {
				items = append(items, a)
			}
		}
	}
	items = sanitizeAlbums(items)
	hasMore := (totalPages > 0 && page < totalPages) || (totalPages == 0 && total > 0 && page*pageSize < total)
	return AlbumPage{
		Items:   items,
		Page:    page,
		Total:   total,
		HasMore: hasMore,
	}, nil
}

func (c *Client) SearchTracks(ctx context.Context, keyword string, page, pageSize int) (TrackPage, error) {
	kw := strings.TrimSpace(keyword)
	if kw == "" {
		return TrackPage{Page: 1, PageSize: pageSize}, nil
	}
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	env, _, err := c.doJSON(ctx, requestSpec{
		Host: HostWWW,
		Path: "/revision/search",
		Query: url.Values{
			"kw":           {kw},
			"core":         {"track"},
			"page":         {strconv.Itoa(page)},
			"rows":         {strconv.Itoa(pageSize)},
			"device":       {"iPhone"},
			"condition":    {"relation"},
			"spellchecker": {"true"},
		},
	})
	if err != nil {
		return TrackPage{}, err
	}
	docs, total, totalPages := extractSearchDocs(env.Data)
	items := make([]Track, 0, len(docs))
	for _, doc := range docs {
		var rt rawTrack
		if json.Unmarshal(doc, &rt) == nil {
			if tr := rt.toTrack(); tr.ID != "" {
				items = append(items, tr)
			}
		}
	}
	maxPage := totalPages
	if maxPage == 0 && total > 0 {
		maxPage = (total + pageSize - 1) / pageSize
	}
	return TrackPage{
		Items:      items,
		Page:       page,
		PageSize:   pageSize,
		TotalCount: total,
		MaxPage:    maxPage,
		HasMore:    maxPage > 0 && page < maxPage,
	}, nil
}

func extractSearchDocs(data json.RawMessage) (docs []json.RawMessage, total, totalPages int) {
	type rawResp struct {
		Docs       []json.RawMessage `json:"docs"`
		NumFound   flexInt64         `json:"numFound"`
		Total      flexInt64         `json:"total"`
		TotalPage  flexInt64         `json:"totalPage"`
		TotalPages flexInt64         `json:"totalPages"`
	}
	var payload struct {
		Result struct {
			Response rawResp `json:"response"`
			rawResp
		} `json:"result"`
		Album struct {
			Docs      []json.RawMessage `json:"docs"`
			Total     flexInt64         `json:"total"`
			TotalPage flexInt64         `json:"totalPage"`
		} `json:"album"`
		Track struct {
			Docs      []json.RawMessage `json:"docs"`
			Total     flexInt64         `json:"total"`
			TotalPage flexInt64         `json:"totalPage"`
		} `json:"track"`
	}
	_ = json.Unmarshal(data, &payload)
	switch {
	case len(payload.Result.Response.Docs) > 0 || payload.Result.Response.NumFound > 0:
		r := payload.Result.Response
		return r.Docs, int(firstPositive(r.NumFound, r.Total)), int(firstPositive(r.TotalPage, r.TotalPages))
	case len(payload.Result.Docs) > 0:
		r := payload.Result.rawResp
		return r.Docs, int(firstPositive(r.NumFound, r.Total)), int(firstPositive(r.TotalPage, r.TotalPages))
	case len(payload.Album.Docs) > 0:
		return payload.Album.Docs, int(payload.Album.Total), int(payload.Album.TotalPage)
	case len(payload.Track.Docs) > 0:
		return payload.Track.Docs, int(payload.Track.Total), int(payload.Track.TotalPage)
	}
	return nil, 0, 0
}

func (c *Client) fetchAlbumBaseInfo(ctx context.Context, albumID string) (Album, error) {
	env, _, err := c.doJSON(ctx, requestSpec{
		Host: HostMobile,
		Path: "/mobile/v1/album/info",
		Query: url.Values{
			"albumId": {albumID},
			"device":  {"android"},
		},
		SkipCookie: true,
	})
	if err != nil {
		return Album{}, err
	}
	var ra rawAlbum
	if err := unmarshalDataOrRoot(env, &ra); err != nil {
		return Album{}, err
	}
	a := ra.toAlbum()
	if a.ID == "" {
		a.ID = albumID
	}
	if a.HasRecordDesc {
		c.putRecordDesc(albumID, a.IsRecordDesc)
	}
	return a, nil
}

func (c *Client) AlbumDetail(ctx context.Context, albumID string) (Album, error) {
	id := strings.TrimSpace(albumID)
	if id == "" {
		return Album{}, errors.New("xm: empty album id")
	}

	baseAlbum, baseErr := c.fetchAlbumBaseInfo(ctx, id)

	ts := strconv.FormatInt(c.now().UnixMilli(), 10)
	var recAlbum Album
	if env, _, err := c.doJSON(ctx, requestSpec{
		Host: HostMobile,
		Path: "/fmobile-album/album/rec/detail/ts-" + ts,
		Query: url.Values{
			"albumId":     {id},
			"supportWebp": {"true"},
		},
	}); err == nil {
		recAlbum = parseRichAlbumDetail(env)
	}

	if recAlbum.Title == "" && baseAlbum.Title == "" {
		if env, _, err := c.doJSON(ctx, requestSpec{
			Host:  HostWWW,
			Path:  "/revision/album/v1/simple",
			Query: url.Values{"albumId": {id}},
		}); err == nil {
			recAlbum = mergeAlbum(recAlbum, parseRichAlbumDetail(env))
		} else if baseErr != nil {
			return Album{}, baseErr
		}
	}

	merged := mergeAlbum(baseAlbum, recAlbum)
	if merged.ID == "" {
		merged.ID = id
	}
	if merged.Title == "" && baseErr != nil {
		return Album{}, baseErr
	}
	return merged, nil
}

func parseRichAlbumDetail(env rawEnvelope) Album {
	var wrapper struct {
		AlbumInfo  *rawAlbum `json:"albumInfo"`
		Album      *rawAlbum `json:"album"`
		MainInfo   *rawAlbum `json:"mainInfo"`
		AnchorInfo *struct {
			Nickname string     `json:"nickname"`
			AnchorID flexString `json:"anchorId"`
			UID      flexString `json:"uid"`
		} `json:"anchorInfo"`
		StatCountInfo *struct {
			PlayCount  flexInt64 `json:"playCount"`
			TrackCount flexInt64 `json:"trackCount"`
		} `json:"statCountInfo"`
		rawAlbum
	}
	if unmarshalDataOrRoot(env, &wrapper) != nil {
		return Album{}
	}
	out := wrapper.rawAlbum.toAlbum()
	for _, ptr := range []*rawAlbum{wrapper.MainInfo, wrapper.Album, wrapper.AlbumInfo} {
		if ptr != nil {
			out = mergeAlbum(out, ptr.toAlbum())
		}
	}
	if wrapper.AnchorInfo != nil {
		if out.Author == "" {
			out.Author = strings.TrimSpace(wrapper.AnchorInfo.Nickname)
		}
		if out.AuthorUID == "" {
			out.AuthorUID = firstNonEmpty(wrapper.AnchorInfo.AnchorID.String(), wrapper.AnchorInfo.UID.String())
		}
	}
	if wrapper.StatCountInfo != nil {
		if wrapper.StatCountInfo.PlayCount > 0 && out.PlayCount == 0 {
			out.PlayCount = int64(wrapper.StatCountInfo.PlayCount)
		}
		if wrapper.StatCountInfo.TrackCount > 0 && out.TrackCount == 0 {
			out.TrackCount = int(wrapper.StatCountInfo.TrackCount)
		}
	}
	return out
}

func (c *Client) AlbumTracks(ctx context.Context, albumID string, page, pageSize int, ascending bool) (TrackPage, error) {
	id := strings.TrimSpace(albumID)
	if id == "" {
		return TrackPage{}, errors.New("xm: empty album id")
	}
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 50
	}

	isRecordDesc, ok := c.getRecordDesc(id)
	if !ok {
		if a, err := c.fetchAlbumBaseInfo(ctx, id); err == nil {
			isRecordDesc = a.IsRecordDesc
		}
	}
	apiAsc := ascending != isRecordDesc

	spec := requestSpec{
		Host: HostMobile,
		Path: "/mobile/v1/album/track/v2",
		Query: url.Values{
			"albumId":  {id},
			"pageId":   {strconv.Itoa(page)},
			"pageSize": {strconv.Itoa(pageSize)},
			"isAsc":    {strconv.FormatBool(apiAsc)},
			"device":   {"android"},
		},
	}
	env, resp, err := c.doJSON(ctx, spec)
	if err != nil && resp != nil && resp.StatusCode == http.StatusUnauthorized && c.LoggedIn() {
		spec.SkipCookie = true
		env, _, err = c.doJSON(ctx, spec)
	}
	if err != nil {
		return TrackPage{}, err
	}

	var payload struct {
		List       []rawTrack `json:"list"`
		PageID     flexInt64  `json:"pageId"`
		PageSize   flexInt64  `json:"pageSize"`
		TotalCount flexInt64  `json:"totalCount"`
		MaxPageID  flexInt64  `json:"maxPageId"`
	}
	if err := unmarshalDataOrRoot(env, &payload); err != nil {
		return TrackPage{}, err
	}
	items := make([]Track, 0, len(payload.List))
	for _, rt := range payload.List {
		tr := rt.toTrack()
		if tr.ID == "" {
			continue
		}
		if tr.AlbumID == "" {
			tr.AlbumID = id
		}
		items = append(items, tr)
	}
	maxPage := int(payload.MaxPageID)
	total := int(payload.TotalCount)
	if maxPage <= 0 && total > 0 {
		maxPage = (total + pageSize - 1) / pageSize
	}
	return TrackPage{
		Items:      items,
		Page:       page,
		PageSize:   pageSize,
		TotalCount: total,
		MaxPage:    maxPage,
		Ascending:  ascending,
		HasMore:    page < maxPage,
	}, nil
}

func (c *Client) TrackInfo(ctx context.Context, trackID string) (Track, error) {
	id := strings.TrimSpace(trackID)
	if id == "" {
		return Track{}, errors.New("xm: empty track id")
	}
	env, _, err := c.doJSON(ctx, requestSpec{
		Host:  HostMobile,
		Path:  "/mobile/track/" + id,
		Query: url.Values{"device": {"android"}},
	})
	if err != nil {
		return Track{}, err
	}
	var wrapper struct {
		TrackInfo *rawTrack `json:"trackInfo"`
		rawTrack
	}
	if err := unmarshalDataOrRoot(env, &wrapper); err != nil {
		return Track{}, err
	}
	tr := wrapper.rawTrack.toTrack()
	if wrapper.TrackInfo != nil {
		ti := wrapper.TrackInfo.toTrack()
		if ti.ID != "" || ti.Title != "" {
			tr = ti
		}
	}
	if tr.ID == "" {
		tr.ID = id
	}
	return tr, nil
}

func (c *Client) ResolvePlay(ctx context.Context, trackID string) (PlaySource, error) {
	id := strings.TrimSpace(trackID)
	if id == "" {
		return PlaySource{}, errors.New("xm: empty track id")
	}
	sess := c.CurrentSession()
	var vipErr error

	if sess.LoggedIn() {
		if src, err := c.resolvePlayBaseInfo(ctx, id, sess, nil); err == nil && src.URL != "" {
			return c.completePlaySource(ctx, src)
		} else if errors.Is(err, ErrVIPRequired) {
			// Paid content the account is not entitled to: the lite app trades
			// listen-time for authorization, so top the balance up and retry
			// baseInfo with the quota parameters attached.
			vipErr = err
			quota, qerr := c.ensureQuota(ctx, sess)
			switch {
			case qerr != nil:
				vipErr = qerr
			case !quota.NewDevice && quota.RemainingSeconds <= 0:
				vipErr = ErrInsufficientQuota
			default:
				if src, rerr := c.resolvePlayBaseInfo(ctx, id, sess, &quota); rerr == nil && src.URL != "" {
					src.RequiresQuota = true
					return c.completePlaySource(ctx, src)
				}
			}
		}
		if src, err := c.resolvePlayMpay(ctx, id, sess); err == nil && src.URL != "" {
			return c.completePlaySource(ctx, src)
		} else if errors.Is(err, ErrVIPRequired) && vipErr == nil {
			vipErr = err
		}
	}

	src, err := c.resolvePlayPublic(ctx, id)
	if err != nil {
		if vipErr != nil {
			return PlaySource{}, vipErr
		}
		return PlaySource{}, err
	}
	return c.completePlaySource(ctx, src)
}

func (c *Client) completePlaySource(ctx context.Context, src PlaySource) (PlaySource, error) {
	finalURL, err := c.finalizePlayURL(ctx, src.URL)
	if err != nil {
		return PlaySource{}, err
	}
	src.URL = finalURL
	if src.Format == "" {
		src.Format = inferAudioFormat(src.Quality, finalURL)
	}
	return src, nil
}

func inferAudioFormat(quality, rawURL string) string {
	q := strings.ToLower(quality)
	switch {
	case strings.Contains(q, "m4a"):
		return "m4a"
	case strings.Contains(q, "mp3"):
		return "mp3"
	case strings.Contains(q, "aac"):
		return "aac"
	}
	if u, err := url.Parse(rawURL); err == nil {
		switch strings.ToLower(path.Ext(u.Path)) {
		case ".m4a", ".mp4":
			return "m4a"
		case ".mp3":
			return "mp3"
		case ".aac":
			return "aac"
		}
	}
	return "m4a"
}

func (c *Client) resolvePlayBaseInfo(ctx context.Context, trackID string, sess Session, reward *Quota) (PlaySource, error) {
	encReq, err := encryptBaseInfoRequest(trackID, reward, c.now())
	if err != nil {
		return PlaySource{}, err
	}
	bodyBytes, err := json.Marshal(struct {
		Data string `json:"data"`
	}{Data: encReq})
	if err != nil {
		return PlaySource{}, err
	}
	xtk := buildTACTicket(sess.UID, sess.DeviceID, tacPlayURLAttrs(sess.UID), c.now())

	env, _, err := c.doJSON(ctx, requestSpec{
		Host:        HostMobile,
		Method:      http.MethodPost,
		Path:        "/fmobile-track/fmobile/track/v2/baseInfo",
		Body:        bodyBytes,
		ContentType: "application/json; charset=utf-8",
		Headers:     map[string]string{"x-tk": xtk},
		Session:     &sess,
	})
	if err != nil {
		return PlaySource{}, err
	}

	var plain []byte
	trimmed := bytes.TrimSpace(env.Data)
	if len(trimmed) > 0 && trimmed[0] == '"' {
		var encResp string
		if err := json.Unmarshal(trimmed, &encResp); err != nil {
			return PlaySource{}, err
		}
		plain, err = decryptBaseInfoPayload(encResp)
		if err != nil {
			return PlaySource{}, err
		}
	} else if len(trimmed) > 0 && trimmed[0] == '{' {
		plain = trimmed
	} else {
		return PlaySource{}, ErrNoPlayURL
	}

	var payload struct {
		TrackInfo   json.RawMessage `json:"trackInfo"`
		PlayURLList json.RawMessage `json:"playUrlList"`
	}
	if err := json.Unmarshal(plain, &payload); err != nil {
		return PlaySource{}, fmt.Errorf("xm: decode baseInfo json: %w", err)
	}

	var ti struct {
		TrackID      flexString      `json:"trackId"`
		Duration     flexInt64       `json:"duration"`
		IsPaid       flexBool        `json:"isPaid"`
		IsFree       flexBool        `json:"isFree"`
		IsAuthorized *flexBool       `json:"isAuthorized"`
		IsTrial      flexBool        `json:"isTrial"`
		PlayURLList  json.RawMessage `json:"playUrlList"`
	}
	rawTI := unwrapJSON(payload.TrackInfo)
	if len(rawTI) > 0 {
		_ = json.Unmarshal(rawTI, &ti)
	}
	type playEntry struct {
		Type string `json:"type"`
		URL  string `json:"url"`
	}
	var list []playEntry
	// The live response nests playUrlList inside trackInfo; some shapes put
	// it at the top level instead, so accept both.
	rawList := unwrapJSON(ti.PlayURLList)
	if len(rawList) == 0 {
		rawList = unwrapJSON(payload.PlayURLList)
	}
	if len(rawList) > 0 {
		if err := json.Unmarshal(rawList, &list); err != nil {
			return PlaySource{}, err
		}
	}
	// A trial flag is rejected unconditionally like XMPlus: trial URLs are
	// only the sample stream, never the full track.
	if bool(ti.IsTrial) {
		return PlaySource{}, ErrVIPRequired
	}
	// The server's listen-time grant shows up as real URLs, not as
	// isAuthorized: a quota-requested paid track still reports
	// isAuthorized=false while playUrlList carries the full stream list.
	// Only when nothing playable came back does the paid flag mean the
	// account needs entitlement (verified against the live API).
	if len(list) == 0 {
		authorized := ti.IsAuthorized != nil && bool(*ti.IsAuthorized)
		if bool(ti.IsPaid) && !bool(ti.IsFree) && !authorized {
			return PlaySource{}, ErrVIPRequired
		}
		return PlaySource{}, ErrNoPlayURL
	}

	byType := make(map[string]string, len(list))
	var firstType, firstURL string
	for _, item := range list {
		u, err := decryptPlayURL(item.URL)
		if err != nil || u == "" {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(item.Type))
		byType[key] = u
		if firstURL == "" {
			firstType, firstURL = key, u
		}
	}

	for _, pref := range []string{"m4a_128", "m4a_64", "mp3_64", "mp3_32", "m4a_24"} {
		if u := byType[pref]; u != "" {
			return PlaySource{
				TrackID:     trackID,
				URL:         u,
				Quality:     pref,
				Format:      inferAudioFormat(pref, u),
				DurationSec: int(ti.Duration),
			}, nil
		}
	}
	if firstURL != "" {
		return PlaySource{
			TrackID:     trackID,
			URL:         firstURL,
			Quality:     firstType,
			Format:      inferAudioFormat(firstType, firstURL),
			DurationSec: int(ti.Duration),
		}, nil
	}
	return PlaySource{}, ErrNoPlayURL
}

func (c *Client) resolvePlayMpay(ctx context.Context, trackID string, sess Session) (PlaySource, error) {
	ts := strconv.FormatInt(c.now().UnixMilli(), 10)
	env, _, err := c.doJSON(ctx, requestSpec{
		Host:    HostMpaywsa,
		Path:    fmt.Sprintf("/mobile/track/pay/%s/ts-%s", trackID, ts),
		Query:   url.Values{"device": {"android"}},
		Session: &sess,
	})
	if err != nil {
		return PlaySource{}, err
	}

	var payload struct {
		UID          flexString `json:"uid"`
		Domain       string     `json:"domain"`
		APIVersion   string     `json:"apiVersion"`
		FileID       string     `json:"fileId"`
		EP           string     `json:"ep"`
		Duration     flexInt64  `json:"duration"`
		IsAuthorized *flexBool  `json:"isAuthorized"`
		IsPreview    flexBool   `json:"isPreview"`
		IsTrial      flexBool   `json:"isTrial"`
	}
	if err := unmarshalDataOrRoot(env, &payload); err != nil {
		return PlaySource{}, err
	}
	// XMPlus requires isAuthorized to be explicitly true before trusting the
	// paid metadata; a missing flag is not authorization.
	mpayAuthorized := payload.IsAuthorized != nil && bool(*payload.IsAuthorized)
	if !mpayAuthorized || bool(payload.IsPreview) || bool(payload.IsTrial) {
		return PlaySource{}, ErrVIPRequired
	}
	if strings.TrimSpace(payload.FileID) == "" || strings.TrimSpace(payload.EP) == "" {
		return PlaySource{}, ErrVIPRequired
	}
	u, err := buildMpayDownloadURL(payload.Domain, payload.APIVersion, payload.FileID, payload.EP, sess.UID, int(payload.Duration))
	if err != nil {
		return PlaySource{}, err
	}
	return PlaySource{
		TrackID:     trackID,
		URL:         u,
		Quality:     "m4a_pay",
		Format:      inferAudioFormat("m4a", u),
		DurationSec: int(payload.Duration),
	}, nil
}

func (c *Client) resolvePlayPublic(ctx context.Context, trackID string) (PlaySource, error) {
	env, _, err := c.doJSON(ctx, requestSpec{
		Host:  HostMobile,
		Path:  "/mobile/track/" + trackID,
		Query: url.Values{"device": {"android"}},
	})
	if err != nil {
		return PlaySource{}, err
	}
	var payload struct {
		Duration      flexInt64 `json:"duration"`
		IsPaid        flexBool  `json:"isPaid"`
		IsFree        *flexBool `json:"isFree"`
		IsAuthorized  *flexBool `json:"isAuthorized"`
		PlayPathHq    string    `json:"playPathHq"`
		PlayPathAac64 string    `json:"playPathAacv164"`
		PlayURL64     string    `json:"playUrl64"`
		PlayPathAac24 string    `json:"playPathAacv224"`
		PlayURL32     string    `json:"playUrl32"`
		TrackInfo     *struct {
			Duration      flexInt64 `json:"duration"`
			IsPaid        flexBool  `json:"isPaid"`
			IsFree        *flexBool `json:"isFree"`
			IsAuthorized  *flexBool `json:"isAuthorized"`
			PlayPathHq    string    `json:"playPathHq"`
			PlayPathAac64 string    `json:"playPathAacv164"`
			PlayURL64     string    `json:"playUrl64"`
			PlayPathAac24 string    `json:"playPathAacv224"`
			PlayURL32     string    `json:"playUrl32"`
		} `json:"trackInfo"`
	}
	if err := unmarshalDataOrRoot(env, &payload); err != nil {
		return PlaySource{}, err
	}
	if ti := payload.TrackInfo; ti != nil {
		if payload.Duration == 0 {
			payload.Duration = ti.Duration
		}
		payload.IsPaid = payload.IsPaid || ti.IsPaid
		if payload.IsFree == nil {
			payload.IsFree = ti.IsFree
		}
		if payload.IsAuthorized == nil {
			payload.IsAuthorized = ti.IsAuthorized
		}
		payload.PlayPathHq = firstNonEmpty(payload.PlayPathHq, ti.PlayPathHq)
		payload.PlayPathAac64 = firstNonEmpty(payload.PlayPathAac64, ti.PlayPathAac64)
		payload.PlayURL64 = firstNonEmpty(payload.PlayURL64, ti.PlayURL64)
		payload.PlayPathAac24 = firstNonEmpty(payload.PlayPathAac24, ti.PlayPathAac24)
		payload.PlayURL32 = firstNonEmpty(payload.PlayURL32, ti.PlayURL32)
	}

	candidates := []struct {
		quality string
		url     string
	}{
		{"m4a_hq", payload.PlayPathHq},
		{"m4a_64", payload.PlayPathAac64},
		{"mp3_64", payload.PlayURL64},
		{"m4a_24", payload.PlayPathAac24},
		{"mp3_32", payload.PlayURL32},
	}
	for _, cand := range candidates {
		if u := strings.TrimSpace(cand.url); u != "" {
			return PlaySource{
				TrackID:     trackID,
				URL:         u,
				Quality:     cand.quality,
				Format:      inferAudioFormat(cand.quality, u),
				DurationSec: int(payload.Duration),
			}, nil
		}
	}
	if bool(payload.IsPaid) && (payload.IsFree == nil || !bool(*payload.IsFree)) {
		return PlaySource{}, ErrVIPRequired
	}
	return PlaySource{}, ErrNoPlayURL
}

func (c *Client) TrackComments(ctx context.Context, trackID string, page int) (CommentPage, error) {
	id := strings.TrimSpace(trackID)
	if id == "" {
		return CommentPage{}, errors.New("xm: empty track id")
	}
	if page < 1 {
		page = 1
	}
	ts := strconv.FormatInt(c.now().UnixMilli(), 10)
	env, _, err := c.doJSON(ctx, requestSpec{
		Host: HostMobile,
		Path: "/comment-mobile/v1/track/comment/" + ts,
		Query: url.Values{
			"trackId":     {id},
			"pageId":      {strconv.Itoa(page)},
			"pageSize":    {"20"},
			"hotPageId":   {"1"},
			"hotPageSize": {"0"},
			"order":       {"0"},
			"showVersion": {"1"},
			"source":      {"2"},
		},
	})
	if err != nil {
		return CommentPage{}, err
	}

	type rawComment struct {
		ID          flexString `json:"id"`
		CommentID   flexString `json:"commentId"`
		Nickname    string     `json:"nickname"`
		SmallHeader string     `json:"smallHeader"`
		Avatar      string     `json:"avatar"`
		Content     string     `json:"content"`
		Likes       flexInt64  `json:"likes"`
		CreatedAt   flexInt64  `json:"createdAt"`
		ReplyCount  flexInt64  `json:"replyCount"`
	}
	type commentBlock struct {
		List       []rawComment `json:"list"`
		PageID     flexInt64    `json:"pageId"`
		MaxPageID  flexInt64    `json:"maxPageId"`
		TotalCount flexInt64    `json:"totalCount"`
	}
	var payload struct {
		Comments json.RawMessage `json:"comments"`
		List     []rawComment    `json:"list"`
		MaxPage  flexInt64       `json:"maxPageId"`
	}
	if err := unmarshalDataOrRoot(env, &payload); err != nil {
		return CommentPage{}, err
	}

	var list []rawComment
	maxPage := int(payload.MaxPage)
	if cRaw := unwrapJSON(payload.Comments); len(cRaw) > 0 {
		switch cRaw[0] {
		case '{':
			var cb commentBlock
			if json.Unmarshal(cRaw, &cb) == nil {
				list = cb.List
				if cb.MaxPageID > 0 {
					maxPage = int(cb.MaxPageID)
				}
			}
		case '[':
			_ = json.Unmarshal(cRaw, &list)
		}
	}
	if len(list) == 0 {
		list = payload.List
	}

	items := make([]Comment, 0, len(list))
	for _, rc := range list {
		cid := firstNonEmpty(rc.ID.String(), rc.CommentID.String())
		text := strings.TrimSpace(rc.Content)
		if text == "" {
			continue
		}
		created := int64(rc.CreatedAt)
		if created >= 1e12 {
			created /= 1000
		}
		items = append(items, Comment{
			ID:         cid,
			User:       strings.TrimSpace(rc.Nickname),
			AvatarURL:  NormalizeImageURL(firstNonEmpty(rc.SmallHeader, rc.Avatar)),
			Content:    text,
			Likes:      int64(rc.Likes),
			CreatedAt:  created,
			ReplyCount: int(rc.ReplyCount),
		})
	}
	hasMore := (maxPage > 0 && page < maxPage) || (maxPage == 0 && len(items) >= 20)
	return CommentPage{
		Items:   items,
		Page:    page,
		HasMore: hasMore,
	}, nil
}

func (c *Client) TrackManuscript(ctx context.Context, trackID string) (string, error) {
	id := strings.TrimSpace(trackID)
	if id == "" {
		return "", errors.New("xm: empty track id")
	}
	env, _, err := c.doJSON(ctx, requestSpec{
		Host:  HostWWW,
		Path:  "/revision/track/simple",
		Query: url.Values{"trackId": {id}},
	})
	if err != nil {
		return "", err
	}
	var payload struct {
		TrackInfo struct {
			Lyric string `json:"lyric"`
			Draft string `json:"draft"`
		} `json:"trackInfo"`
		Lyric string `json:"lyric"`
		Draft string `json:"draft"`
	}
	if err := unmarshalDataOrRoot(env, &payload); err != nil {
		return "", err
	}
	raw := firstNonEmpty(payload.TrackInfo.Lyric, payload.TrackInfo.Draft, payload.Lyric, payload.Draft)
	return cleanHTMLText(raw), nil
}
