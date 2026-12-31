package hg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/beilunyang/openhongguo/sdk"
	"github.com/beilunyang/openhongguo/sdk/model"

	"douyin/internal/hg/hgsign"
)

// video_recommend_book is 红果's official related-recommendation read. Its
// data.title is "同类小说" and each data.book_info entry describes a related
// book whose book_id also resolves as a series through multi_video_detail /
// video_detail (verified live 2026-12-29: code=0, 10 items per page, and
// GetSeriesBatch / ListEpisodes return real series titles, HEIC covers and
// episodes for the book_ids). Each entry also carries related_bookids.
const (
	videoRecommendBookPath     = "/reading/bookapi/video_tab/video_recommend_book/v1/"
	maxRecommendCandidates     = 20
	recommendHydrateBatchSize  = 10
	recommendHydrateTimeout    = 8 * time.Second
	officialDefaultHTTPTimeout = 20 * time.Second
)

type officialAPIError struct {
	Code    int64
	Message string
	Path    string
}

func (e *officialAPIError) Error() string {
	return fmt.Sprintf("hg: official GET %s failed (code=%d, message=%s)", e.Path, e.Code, e.Message)
}

// officialGetData signs and sends a read-only GET to one of 红果's official
// endpoints with hgsign and the anonymous device profile, returning data on
// code=0. The signed query string is appended verbatim: query parameter
// order is part of the signature.
func (c *Client) officialGetData(ctx context.Context, path string, extra [][2]string) (json.RawMessage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dev, err := c.officialDeviceProfile(ctx)
	if err != nil {
		return nil, err
	}
	id := deviceIdentity{
		DeviceID: dev.DeviceID, InstallID: dev.InstallID,
		CDID: dev.CDID, OpenUDID: dev.OpenUDID,
	}
	d := model.DefaultDevice
	if dev.Device != nil {
		d = dev.Device.OrDefault()
	}
	id.Device = d
	pairs := append(deviceQueryPairs(id), extra...)
	now := time.Now().UnixMilli()
	query, headers := hgsign.SignGET(pairs, now, dev.DeviceID, appVersionName, nil)

	c.mu.RLock()
	base := strings.TrimSpace(c.officialBaseURL)
	hc := c.officialHTTP
	fallback := c.fallbackClient
	direct := c.cfg.Direct
	c.mu.RUnlock()
	if base == "" {
		base = accountAPIBase
	}
	if hc == nil {
		hc = fallback
	}
	if hc == nil {
		hc = &http.Client{Timeout: officialDefaultHTTPTimeout, Transport: newHTTPTransport(direct)}
	}

	u := strings.TrimRight(base, "/") + path + "?" + query
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	req.Header.Set("User-Agent", fmt.Sprintf("%s/%s (Linux; U; Android %s; zh_CN; %s; Build/%s; Cronet/TTNetVersion:8d40f833 2026-03-03 QuicVersion:21ac1950 2025-11-18)",
		appPackage, appVersionCode, d.OSVersion, d.Model, d.Build))
	req.Header.Set("x-ss-dp", appAID)
	req.Header.Set("lc", "101")
	req.Header.Set("x-reading-request", strconv.FormatInt(now, 10)+"-"+strconv.FormatInt(now%2147483647, 10))
	if dev.TTReq != "" || dev.InstallID != "" {
		req.Header.Set("Cookie", "passport_csrf_token=; passport_csrf_token_default=; store-region="+dev.StoreRegion+
			"; store-region-src="+dev.StoreRegionSrc+"; install_id="+dev.InstallID+"; ttreq="+dev.TTReq)
	}

	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("hg: official GET %s HTTP %d", path, resp.StatusCode)
	}
	if len(body) > maxResponseBytes {
		return nil, fmt.Errorf("hg: official GET %s response too large", path)
	}
	var env struct {
		Code    json.RawMessage `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, fmt.Errorf("hg: official GET %s decode: %w", path, err)
	}
	codeStr := parseRawID(env.Code)
	codeNum, _ := strconv.ParseInt(codeStr, 10, 64)
	if codeStr != "0" {
		return nil, &officialAPIError{Code: codeNum, Message: env.Message, Path: path}
	}
	return env.Data, nil
}

// officialDeviceProfile loads the SDK guest profile, registering an anonymous
// guest through the SDK first when none is stored yet. It never touches a
// profile outside c.profiles / c.profilePath.
func (c *Client) officialDeviceProfile(ctx context.Context) (*sdk.DeviceProfile, error) {
	c.mu.RLock()
	store := c.profiles
	profilePath := c.profilePath
	c.mu.RUnlock()

	ready := func(p *sdk.DeviceProfile) bool {
		return p != nil && p.DeviceID != "" && p.InstallID != "" && p.DeviceID != "0" && p.InstallID != "0"
	}
	if store != nil {
		if p, err := store.Load(ctx); err == nil && ready(p) {
			return p, nil
		}
	}
	if sc := c.sdkClient(); sc != nil {
		// Any anonymous read registers and saves a guest device with ttreq.
		_, _ = sc.SearchCues(ctx)
	}
	if store != nil {
		if p, err := store.Load(ctx); err == nil && ready(p) {
			return p, nil
		}
	}
	if profilePath != "" {
		if raw, err := os.ReadFile(profilePath); err == nil {
			var p sdk.DeviceProfile
			if json.Unmarshal(raw, &p) == nil && ready(&p) {
				return &p, nil
			}
		}
	}
	return nil, errors.New("hg: anonymous device profile is not registered")
}

type recommendBookInfo struct {
	BookID      json.RawMessage `json:"book_id"`
	SeriesID    json.RawMessage `json:"series_id"`
	SeriesIDStr string          `json:"series_id_str"`
	BookName    string          `json:"book_name"`
	Title       string          `json:"title"`
	SeriesTitle string          `json:"series_title"`
	ThumbURL    string          `json:"thumb_url"`
	Cover       string          `json:"cover"`
	SeriesCover string          `json:"series_cover"`
	Abstract    string          `json:"abstract"`
	Category    string          `json:"category"`
	Tags        string          `json:"tags"`
	ContentType int             `json:"content_type"`
}

func (b recommendBookInfo) card() Series {
	id := firstNonEmpty(parseRawID(b.SeriesID), strings.TrimSpace(b.SeriesIDStr), parseRawID(b.BookID))
	title := strings.TrimSpace(firstNonEmpty(b.BookName, b.SeriesTitle, b.Title))
	cover := strings.TrimSpace(firstNonEmpty(b.ThumbURL, b.SeriesCover, b.Cover))
	cat := strings.TrimSpace(b.Category)
	tags := splitList(b.Tags)
	if cat != "" && !containsString(tags, cat) {
		tags = append([]string{cat}, tags...)
	}
	return Series{
		ID:          id,
		Title:       title,
		CoverURL:    cover,
		Abstract:    strings.TrimSpace(b.Abstract),
		Category:    cat,
		Tags:        compactStrings(tags),
		ContentType: b.ContentType,
	}
}

// RecommendSeries queries the official video_recommend_book endpoint and maps
// data.book_info entries to series cards, hydrating them in small batches via
// GetSeriesBatch for real content types, episode counts, scores and covers.
// Hydration is best-effort: book_info already carries id, title and cover.
func (c *Client) RecommendSeries(ctx context.Context, seriesID string, vsIDType int) ([]Series, error) {
	seriesID = strings.TrimSpace(seriesID)
	if seriesID == "" {
		return nil, errors.New("hg: empty series ID for RecommendSeries")
	}
	if vsIDType <= 0 {
		vsIDType = 1
	}
	data, err := c.officialGetData(ctx, videoRecommendBookPath, [][2]string{
		{"video_series_id", seriesID},
		{"vs_id_type", strconv.Itoa(vsIDType)},
	})
	if err != nil {
		return nil, err
	}
	var payload struct {
		BookInfo []recommendBookInfo `json:"book_info"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, fmt.Errorf("hg: video_recommend_book data: %w", err)
	}

	seen := make(map[string]bool, len(payload.BookInfo))
	out := make([]Series, 0, min(len(payload.BookInfo), maxRecommendCandidates))
	for _, b := range payload.BookInfo {
		item := b.card()
		if item.ID == "" || item.ID == "0" || item.ID == seriesID || seen[item.ID] {
			continue
		}
		seen[item.ID] = true
		out = append(out, item)
		if len(out) >= maxRecommendCandidates {
			break
		}
	}
	if len(out) == 0 {
		return nil, nil
	}

	ids := make([]string, len(out))
	for i, s := range out {
		ids[i] = s.ID
	}
	byID := c.hydrateSeriesCards(ctx, ids, recommendHydrateBatchSize)
	for i, base := range out {
		if det, ok := byID[base.ID]; ok {
			m := mergeSeriesMetaMissing(base, det)
			if m.Abstract == "" {
				m.Abstract = det.Abstract
			}
			if m.Producer == "" {
				m.Producer = det.Producer
			}
			out[i] = m
		}
		if out[i].ContentType != 0 {
			c.noteContentType(out[i].ID, out[i].ContentType)
		}
	}
	return out, nil
}

// hydrateSeriesCards loads series details in bounded chunks with a child
// timeout and never fails the caller's cards: misses are simply omitted.
func (c *Client) hydrateSeriesCards(ctx context.Context, ids []string, chunkSize int) map[string]Series {
	byID := make(map[string]Series, len(ids))
	if len(ids) == 0 || chunkSize <= 0 || c.sdkClient() == nil || ctx.Err() != nil {
		return byID
	}
	hctx, cancel := context.WithTimeout(ctx, recommendHydrateTimeout)
	defer cancel()
	for start := 0; start < len(ids); start += chunkSize {
		if hctx.Err() != nil {
			break
		}
		end := min(start+chunkSize, len(ids))
		details, err := c.GetSeriesBatch(hctx, ids[start:end])
		if err != nil {
			continue
		}
		for _, d := range details {
			if d.ID != "" {
				byID[d.ID] = d
			}
		}
	}
	return byID
}

func excludeCurrentSeries(items []Series, seriesID string) []Series {
	seriesID = strings.TrimSpace(seriesID)
	seen := make(map[string]bool, len(items))
	out := make([]Series, 0, len(items))
	for _, s := range items {
		if s.ID == "" || s.ID == seriesID || seen[s.ID] {
			continue
		}
		seen[s.ID] = true
		out = append(out, s)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func containsString(items []string, want string) bool {
	for _, s := range items {
		if s == want {
			return true
		}
	}
	return false
}
