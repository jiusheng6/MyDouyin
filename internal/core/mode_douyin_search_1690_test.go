package core

import (
	"net/http"
	"net/url"
	"slices"
	"testing"

	"douyin/internal/dy"
)

// #1690: a client that takes results in stages has the videos after one
// request, and the accounts and rooms by another. The list loading on
// meanwhile takes its turn: Douyin still sees one search at a time (#459).
func TestDouyinStagedSearchShowsVideosFirst(t *testing.T) {
	api := &tracingDYAPI{
		videoPages: func(string) dy.Pager[dy.Video] {
			return slicePager([][]dy.Video{makeDYVideos("v", 1, 10), makeDYVideos("v", 11, 10)}, nil)
		},
		usersFn: func(string) ([]dy.User, error) { return []dy.User{{ID: "sec-1", UID: "1", Name: "大肥鱼"}}, nil },
		livePages: func(string) dy.Pager[dy.Video] {
			return slicePager([][]dy.Video{{{ID: "live:r", Live: &dy.Live{RoomID: "r", WebRID: "w", HLS: "https://example.com/l.m3u8"}}}}, nil)
		},
	}
	c := startCore(t, Config{})
	a, err := c.modeLocked(ModeDouyin)
	if err != nil {
		t.Fatal(err)
	}
	a.(*dyMode).testAPI = api
	search := func(cursor, staged string) []SearchSection {
		var resp struct{ Sections []SearchSection }
		q := url.Values{"mode": {"douyin"}, "q": {"大肥鱼"}, "cursor": {cursor}, "staged": {staged}}
		if code := call(t, c, "GET", "/api/v1/search?"+q.Encode(), nil, &resp); code != http.StatusOK {
			t.Errorf("search HTTP %d", code)
		}
		return resp.Sections
	}

	first := search("", "1")
	if len(first) != 1 || first[0].Kind != "video" || len(first[0].Items) != 10 || first[0].RestCursor == "" {
		t.Fatalf("first answer = %+v", first)
	}
	if !slices.Equal(api.order, []string{"videos:大肥鱼"}) {
		t.Fatalf("asked %v before the videos show, want one request", api.order)
	}

	more := make(chan []SearchSection)
	go func() { more <- search(first[0].NextCursor, "") }()
	rest := search(first[0].RestCursor, "1")
	if len(rest) != 2 || rest[0].Kind != "user" || rest[1].Kind != "live" {
		t.Fatalf("the rest = %+v", rest)
	}
	if next := <-more; len(next) != 1 || len(next[0].Items) != 10 {
		t.Fatalf("next page = %+v", next)
	}
	if n := api.maxInFlight.Load(); n != 1 {
		t.Fatalf("%d requests at once, want 1", n)
	}

	// A client that does not say so gets everything in one answer.
	if all := search("", ""); len(all) != 3 || all[2].RestCursor != "" {
		t.Fatalf("whole search = %+v", all)
	}
}
