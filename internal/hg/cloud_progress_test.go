package hg

import (
	"net/http"
	"net/url"
	"testing"
)

func TestCloudReadProgressSendsCommaSeparatedParamsAndParsesArrays(t *testing.T) {
	s, f := signedIn(t)
	f.handle("/reading/bookapi/read_progress/list/v1/", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("book_types") != "2,4" || q.Get("limit") != "30" || q.Get("last_min_read_timestamp_ms_list") != "1764000000000,0" {
			t.Errorf("query = %s", r.URL.RawQuery)
		}
		writeJSON(w, map[string]any{
			"code":    0,
			"message": "SUCCESS",
			"data": []any{
				map[string]any{"book_id": "7300000000000000001", "book_name": "甲剧", "vid": "7400000000000000001", "vid_index": 3, "book_type": 2, "read_timestamp_ms": 1764000000123},
			},
			"video_data": []any{
				map[string]any{"book_id": "7300000000000000001", "book_name": "甲剧", "vid": "7400000000000000001", "vid_index": 3, "book_type": 2, "read_timestamp_ms": 1764000000123},
				map[string]any{"book_id": "7300000000000000002", "book_name": "单视频", "vid": "7400000000000000002", "vid_index": 1, "book_type": 4},
			},
		})
	})
	page, err := s.CloudReadProgress(t.Context(), []int{2, 4}, 30, map[int]int64{2: 1764000000000})
	if err != nil {
		t.Fatal(err)
	}
	// The duplicate row across data and video_data is deduplicated.
	if len(page.Items) != 2 || page.Items[0].Series.ID != "7300000000000000001" || page.Items[1].BookType != 4 {
		t.Fatalf("items = %+v", page.Items)
	}
}

func TestCloudReadProgressDefaultsAndObjectShape(t *testing.T) {
	s, f := signedIn(t)
	f.handle("/reading/bookapi/read_progress/list/v1/", func(w http.ResponseWriter, r *http.Request) {
		q, _ := url.ParseQuery(r.URL.RawQuery)
		if q.Get("book_types") != "2,3,4" || q.Get("limit") != "20" {
			t.Errorf("default query = %s", r.URL.RawQuery)
		}
		if _, ok := q["last_min_read_timestamp_ms_list"]; ok {
			t.Errorf("watermark should be omitted when empty: %s", r.URL.RawQuery)
		}
		writeJSON(w, map[string]any{
			"code": 0,
			"data": map[string]any{
				"data_list":   []any{map[string]any{"book_id": "7300000000000000009", "vid_index": 2}},
				"has_more":    true,
				"next_offset": 40,
			},
		})
	})
	page, err := s.CloudReadProgress(t.Context(), nil, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !page.HasMore || page.NextOffset != 40 || len(page.Items) != 1 {
		t.Fatalf("page = %+v", page)
	}
}
