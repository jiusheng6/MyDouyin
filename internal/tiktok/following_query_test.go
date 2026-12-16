package tiktok

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"douyin/internal/dy"
)

// Capture only the API URL handed to the page, independent of parameter order.
func ttReadQueries(t *testing.T, path string, pages ...string) (*Client, []url.Values) {
	t.Helper()
	c := &Client{webStore: &WebCookieStore{}}
	queries := make([]url.Values, len(pages))
	n := 0
	c.SetWeb(&stubWeb{reply: func(js string) ([]byte, error) {
		_, raw, _ := strings.Cut(js, "= ")
		var args []string
		if json.NewDecoder(strings.NewReader(raw)).Decode(&args) != nil || len(args) < 2 || args[0] != "GET" {
			t.Fatal("expected a browser GET")
		}
		u, err := url.Parse(args[1])
		if err != nil || u.Path != path || n >= len(pages) {
			t.Fatalf("unexpected request for %s, page %d", path, n+1)
		}
		queries[n] = u.Query()
		n++
		return json.Marshal(map[string]any{"status": 200, "text": pages[n-1]})
	}})
	t.Cleanup(func() {
		if n != len(pages) {
			t.Errorf("%s: got %d requests, want %d", path, n, len(pages))
		}
	})
	return c, queries
}

func TestFollowingProfileQueries(t *testing.T) {
	const empty = `{"userList":[]}`
	c, queries := ttReadQueries(t, "/api/user/list/", empty, empty, empty)
	for i, tc := range []struct {
		next                dy.Pager[dy.User]
		scene, from, secUID string
	}{
		{c.Following(), "21", "user", ""},
		{c.FollowingForSelf("MS4w_self"), "21", "user", "MS4w_self"},
		{c.Followers(), "67", "", ""},
	} {
		if _, err := tc.next(); err != nil {
			t.Fatal(err)
		}
		q := queries[i]
		if q.Get("scene") != tc.scene || q.Get("count") != "30" ||
			q.Get("from_page") != tc.from || q.Has("from_page") != (tc.from != "") ||
			q.Get("secUid") != tc.secUID || q.Has("secUid") != (tc.secUID != "") {
			t.Errorf("unexpected scene %s query: %v", tc.scene, q)
		}
	}
}

func TestFollowFeedPageQueries(t *testing.T) {
	c, queries := ttReadQueries(t, "/api/following/item_list/",
		`{"itemList":[],"hasMore":true,"cursor":"37","level":3}`, `{"itemList":[],"hasMore":false}`)
	if _, err := c.FollowFeed()(); err != nil {
		t.Fatal(err)
	}
	for i, q := range queries {
		if q.Get("count") != "9" || q.Get("from_page") != "following" || q.Has("secUid") ||
			q.Get("isResetCounterUsed") != "true" || q.Get("cursor") != []string{"0", "37"}[i] ||
			q.Get("level") != []string{"1", "3"}[i] || q.Get("pullType") != []string{"1", "2"}[i] {
			t.Errorf("following page %d: %v", i+1, q)
		}
	}
}

func TestCommentsFollowServerCursor(t *testing.T) {
	// A page of 18 visible comments can advance the upstream cursor by 20.
	rows := make([]string, 18)
	for i := range rows {
		rows[i] = fmt.Sprintf(`{"cid":"%d"}`, i+1)
	}
	c, queries := ttReadQueries(t, "/api/comment/list/",
		`{"comments":[`+strings.Join(rows, ",")+`],"cursor":20,"has_more":1}`,
		`{"comments":[],"cursor":20,"has_more":0}`)
	next := c.Comments("123")
	for i, want := range []int{18, 0} {
		if got, err := next(); err != nil || len(got) != want {
			t.Fatalf("page %d: got %d comments, want %d, err=%v", i+1, len(got), want, err)
		}
		q := queries[i]
		if q.Get("aweme_id") != "123" || q.Get("count") != "20" || q.Get("cursor") != []string{"0", "20"}[i] ||
			q.Get("enter_from") != "tiktok_web" || q.Get("from_page") != "video" || q.Has("current_region") {
			t.Errorf("comment page %d: %v", i+1, q)
		}
	}
}
