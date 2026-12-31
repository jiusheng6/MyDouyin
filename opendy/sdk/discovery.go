package sdk

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/margbug01/opendy/sdk/model"
)

const (
	hotSearchPath  = "/aweme/v1/hot/search/list/"
	searchSugPath  = "/aweme/v1/search/sug/"
	danmakuGetPath = "/aweme/v1/danmaku/get_v2/"
)

// HotSearch returns Douyin's App hot-search board (GET /aweme/v1/hot/search/list/).
// Measured to work anonymously without CAPTCHA on aid=1128.
func (c *Client) HotSearch(ctx context.Context) (*model.HotSearchPage, error) {
	query := [][2]string{{"detail_list", "1"}}
	body, err := c.signedRequest(ctx, http.MethodGet, c.apiOrigin, hotSearchPath, query, "", nil)
	if err != nil {
		return nil, err
	}
	if err := checkJSONStatus(body, hotSearchPath); err != nil {
		return nil, err
	}
	return model.DecodeHotSearchJSON(body)
}

// SearchSuggest returns search autocomplete suggestions for keyword
// (GET /aweme/v1/search/sug/). This is separate from full search, which asks
// the App API for login (status 2483).
func (c *Client) SearchSuggest(ctx context.Context, keyword string) ([]model.SearchSuggestItem, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil, fmt.Errorf("%w: keyword is required", ErrInvalidOptions)
	}
	query := [][2]string{{"keyword", keyword}, {"source", "aweme_video"}}
	body, err := c.signedRequest(ctx, http.MethodGet, c.apiOrigin, searchSugPath, query, "", nil)
	if err != nil {
		return nil, err
	}
	if err := checkJSONStatus(body, searchSugPath); err != nil {
		return nil, err
	}
	return model.DecodeSearchSuggestJSON(body)
}

// Danmaku fetches danmaku in [startTime, endTime] milliseconds for itemID via
// GET /aweme/v1/danmaku/get_v2/. When endTime <= startTime it defaults to a
// 32000 ms window.
func (c *Client) Danmaku(ctx context.Context, itemID string, startTime, endTime int64) (*model.DanmakuPage, error) {
	if itemID == "" {
		return nil, fmt.Errorf("%w: item_id is required", ErrInvalidOptions)
	}
	if startTime < 0 {
		startTime = 0
	}
	if endTime <= startTime {
		endTime = startTime + 32000
	}
	query := [][2]string{
		{"item_id", itemID},
		{"start_time", strconv.FormatInt(startTime, 10)},
		{"end_time", strconv.FormatInt(endTime, 10)},
	}
	body, err := c.signedRequest(ctx, http.MethodGet, c.apiOrigin, danmakuGetPath, query, "", nil)
	if err != nil {
		return nil, err
	}
	if err := checkJSONStatus(body, danmakuGetPath); err != nil {
		return nil, err
	}
	return model.DecodeDanmakuJSON(body)
}
