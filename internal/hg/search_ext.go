package hg

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/beilunyang/openhongguo/sdk"
)

// SearchWithOptions searches with an optional search tab and 未看过 filter.
//
// tab accepts "" (综合, tab_type=11, identical semantics to Search including
// ErrAnonymousLimited pass-through when unwatched is false), numeric tab_type
// strings ("29" 剧集, "30" 视频, "31" 讨论, "1" 小说, "27" 用户, "2" 听书), or
// their Chinese names ("剧集", "视频", "讨论", "小说", "用户", "听书").
//
// Filters (selected_items) are only accepted by 红果 on the 综合 tab; for other
// tabs filter and unwatched are omitted so the request is not rejected. On
// non-综合 tabs account (tab_type 27) and discussion (tab_type 31) entries are
// filtered out, keeping series cards and the 合集 card insertion logic.
func (c *Client) SearchWithOptions(ctx context.Context, query, cursor string, filter SearchFilter, tab string, unwatched bool) (Page[Series], error) {
	trimmedTab := strings.TrimSpace(tab)
	if trimmedTab == "" && !unwatched {
		return c.Search(ctx, query, cursor, filter)
	}
	optsTab, tabType, err := normalizeSearchTab(trimmedTab)
	if err != nil {
		return Page[Series]{}, err
	}
	opts := sdk.SearchOptions{Cursor: cursor, Tab: optsTab}
	if tabType == 11 {
		// Combine content-type filters with 未看过 (search_range_unread) the
		// same way the app's filter panel joins selected_items with commas.
		var filters []string
		if filter != SearchAll && strings.TrimSpace(string(filter)) != "" {
			filters = append(filters, string(filter))
		}
		if unwatched && !containsString(filters, sdk.SearchFilterUnwatched) {
			filters = append(filters, sdk.SearchFilterUnwatched)
		}
		opts.Filters = filters
	}

	page, _, err := c.searchSDK(ctx, query, opts, tabType)
	if err != nil {
		if errors.Is(err, sdk.ErrAnonymousLimited) {
			return Page[Series]{}, nil
		}
		return Page[Series]{}, err
	}
	return page, nil
}

// normalizeSearchTab returns the openhongguo SearchOptions.Tab name and the
// numeric tab_type. sdk.Client.Search resolves Chinese names; numeric strings
// are mapped here so callers can pass either form.
func normalizeSearchTab(tab string) (string, int, error) {
	switch tab {
	case "", "11", "综合", "短剧":
		return "", 11, nil
	case "29", "剧集":
		return "剧集", 29, nil
	case "30", "视频":
		return "视频", 30, nil
	case "31", "讨论":
		return "讨论", 31, nil
	case "1", "小说":
		return "小说", 1, nil
	case "27", "用户":
		return "用户", 27, nil
	case "2", "听书":
		return "听书", 2, nil
	default:
		return "", 0, fmt.Errorf("hg: unsupported search tab %q", tab)
	}
}

type rawObjectList []json.RawMessage

func (l *rawObjectList) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || bytes.Equal(b, []byte("null")) {
		return nil
	}
	switch b[0] {
	case '[':
		var many []json.RawMessage
		if err := json.Unmarshal(b, &many); err != nil {
			return err
		}
		*l = many
	case '{':
		*l = []json.RawMessage{append(json.RawMessage(nil), b...)}
	default:
		return fmt.Errorf("hg: expected JSON object or array")
	}
	return nil
}

type searchRawRow struct {
	Videos rawObjectList `json:"video_data"`
	Books  rawObjectList `json:"book_data"`
	Users  rawObjectList `json:"celebrity_user_list"`
	Posts  rawObjectList `json:"post_data"`
}

func forEachSearchRow(raw []byte, fn func(searchRawRow)) {
	var env struct {
		Tabs []struct {
			Data []searchRawRow `json:"data"`
		} `json:"search_tabs"`
	}
	if json.Unmarshal(raw, &env) != nil {
		return
	}
	for _, tab := range env.Tabs {
		for _, row := range tab.Data {
			fn(row)
		}
	}
}

// searchContentTypes reads content_type of each series card in a raw search
// answer so ContentType caching also works on search paths.
func searchContentTypes(raw []byte) map[string]int {
	out := map[string]int{}
	forEachSearchRow(raw, func(row searchRawRow) {
		for _, v := range row.Videos {
			var item struct {
				SeriesID    json.RawMessage `json:"series_id"`
				ContentType int             `json:"content_type"`
				VideoDetail struct {
					ContentType int `json:"content_type"`
				} `json:"video_detail"`
			}
			if json.Unmarshal(v, &item) != nil {
				continue
			}
			id := parseRawID(item.SeriesID)
			ct := item.ContentType
			if ct == 0 {
				ct = item.VideoDetail.ContentType
			}
			if id != "" && ct != 0 {
				out[id] = ct
			}
		}
	})
	return out
}

// filterSearchSeriesItems keeps only true series cards (video_data entries
// carrying a series_title or nested video_detail_list cards), excluding
// 用户/讨论 account and post entries and novel-only book_data entries.
func filterSearchSeriesItems(items []Series, raw []byte) []Series {
	seriesIDs := map[string]bool{}
	nonSeries := map[string]bool{}
	forEachSearchRow(raw, func(row searchRawRow) {
		for _, u := range row.Users {
			var user struct {
				UserID json.RawMessage `json:"user_id"`
			}
			if json.Unmarshal(u, &user) == nil {
				if id := parseRawID(user.UserID); id != "" {
					nonSeries[id] = true
				}
			}
		}
		for _, p := range row.Posts {
			var post struct {
				PostID json.RawMessage `json:"post_id"`
			}
			if json.Unmarshal(p, &post) == nil {
				if id := parseRawID(post.PostID); id != "" {
					nonSeries[id] = true
				}
			}
		}
		for _, v := range row.Videos {
			var item struct {
				SeriesID    json.RawMessage `json:"series_id"`
				VideoDetail struct {
					Title string `json:"series_title"`
					Cards []struct {
						SeriesID    json.RawMessage `json:"series_id"`
						SeriesIDStr string          `json:"series_id_str"`
					} `json:"video_detail_list"`
				} `json:"video_detail"`
			}
			if json.Unmarshal(v, &item) != nil {
				continue
			}
			if id := parseRawID(item.SeriesID); id != "" && strings.TrimSpace(item.VideoDetail.Title) != "" {
				seriesIDs[id] = true
			}
			for _, card := range item.VideoDetail.Cards {
				id := firstNonEmpty(card.SeriesIDStr, parseRawID(card.SeriesID))
				if id != "" {
					seriesIDs[id] = true
				}
			}
		}
	})

	out := make([]Series, 0, len(items))
	for _, s := range items {
		if s.ID == "" || nonSeries[s.ID] || !seriesIDs[s.ID] {
			continue
		}
		out = append(out, s)
	}
	return out
}
