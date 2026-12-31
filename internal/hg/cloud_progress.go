package hg

import (
	"context"
	"net/http"
	"strconv"
	"strings"
)

// CloudReadProgress reads the server's resumable-progress list through
// GET /reading/bookapi/read_progress/list/v1/ with book_types and optional
// last_min_read_timestamp_ms_list watermarks as comma-separated strings.
// Live 2026-12-29 checks showed this GET answers code=0 with data/video_data
// arrays, whereas POST /read_progress/get with book_types answers 100103
// PARAM_INVALID. Requires a signed-in session like CloudHistory.
func (s *AccountService) CloudReadProgress(ctx context.Context, bookTypes []int, limit int, lastMinReadTimestamps map[int]int64) (CloudHistoryPage, error) {
	cleanTypes := make([]int, 0, len(bookTypes))
	seen := map[int]bool{}
	for _, bt := range bookTypes {
		if bt <= 0 || seen[bt] {
			continue
		}
		seen[bt] = true
		cleanTypes = append(cleanTypes, bt)
	}
	if len(cleanTypes) == 0 {
		cleanTypes = []int{BookTypeSeries, BookTypeAlbum, BookTypeSingle}
	}
	if limit <= 0 {
		limit = 20
	}
	limit = min(max(limit, 1), 200)

	typeStrings := make([]string, len(cleanTypes))
	tsStrings := make([]string, len(cleanTypes))
	hasWatermark := false
	for i, bt := range cleanTypes {
		typeStrings[i] = strconv.Itoa(bt)
		ts := int64(0)
		if lastMinReadTimestamps != nil {
			ts = lastMinReadTimestamps[bt]
			if ts > 0 {
				hasWatermark = true
			}
		}
		tsStrings[i] = strconv.FormatInt(max(ts, 0), 10)
	}

	params := [][2]string{
		{"book_types", strings.Join(typeStrings, ",")},
		{"limit", strconv.Itoa(limit)},
	}
	if hasWatermark {
		params = append(params, [2]string{"last_min_read_timestamp_ms_list", strings.Join(tsStrings, ",")})
	}
	obj, err := s.call(ctx, http.MethodGet, "/reading/bookapi/read_progress/list/v1/", params, nil)
	if err != nil {
		return CloudHistoryPage{}, err
	}
	return parseCloudProgressList(obj, limit), nil
}

func parseCloudProgressList(obj map[string]any, limit int) CloudHistoryPage {
	page := CloudHistoryPage{HasMore: false}
	seen := map[string]bool{}
	appendRow := func(row map[string]any) {
		p, ok := parseCloudProgress(row)
		if !ok {
			return
		}
		key := p.Series.ID + "/" + p.EpisodeID + "/" + strconv.Itoa(p.EpisodeIndex)
		if seen[key] {
			return
		}
		seen[key] = true
		page.Items = append(page.Items, p)
	}

	switch data := obj["data"].(type) {
	case []any:
		for _, r := range data {
			if m, ok := r.(map[string]any); ok {
				appendRow(m)
			}
		}
		page.NextOffset = len(data)
	case map[string]any:
		raw := jsonArr(data, "data_list")
		for _, m := range raw {
			appendRow(m)
		}
		page.NextOffset = len(raw)
		if next := int(jsonInt(data, "next_offset")); next > 0 {
			page.NextOffset = next
		}
		if more, ok := data["has_more"].(bool); ok {
			page.HasMore = more
		}
	}

	for _, m := range jsonArr(obj, "video_data") {
		appendRow(m)
	}
	if len(page.Items) == 0 && limit > 0 {
		// Empty page carries no further pages unless server explicitly said so.
		return page
	}
	if !page.HasMore && page.NextOffset >= limit && limit > 0 {
		page.HasMore = true
	}
	return page
}
