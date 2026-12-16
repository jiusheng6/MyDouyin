package tiktok

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"douyin/internal/dy"
)

func TestServerFollowingAccountPagination(t *testing.T) {
	const id = "MS4w_sample"
	c, queries := ttReadQueries(t, "/api/user/list/",
		`{"hasMore":true,"maxCursor":0,"minCursor":"123","userList":[{"user":{"id":"6","uniqueId":"bob","secUid":"MS4w_bob"}}]}`,
		`{"has_more":1,"max_cursor":10,"min_cursor":"99","user_list":[{"user_info":{"sec_uid":"MS4w_alice","uid":"7","nickname":"Alice","unique_id":"alice","follower_count":"55"}}]}`,
		`{"has_more":false,"user_list":[]}`,
	)
	next := c.FollowingForSelf(id)
	for i, want := range []string{"MS4w_bob", "MS4w_alice", ""} {
		us, err := next()
		if err != nil || want != "" && (len(us) != 1 || us[0].ID != want) || want == "" && len(us) != 0 {
			t.Fatalf("page %d: %+v, %v", i, us, err)
		}
		if i == 1 && (us[0].UID != "7" || us[0].Followers != 55 || us[0].Handle != "alice") {
			t.Fatal(us)
		}
	}
	for i, q := range queries {
		if q.Get("scene") != "21" || q.Get("count") != "30" || q.Get("secUid") != id || q.Get("from_page") != "user" ||
			q.Get("minCursor") != []string{"0", "123", "99"}[i] || q.Get("maxCursor") != []string{"0", "0", "10"}[i] {
			t.Fatal(q)
		}
	}
}

func TestServerFollowingNoFalseEmptyOrRetry(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		code       int
		want       error
	}{
		{"empty array", `{"statusCode":0,"userList":[]}`, 200, nil},
		{"empty alternate array", `{"status_code":0,"user_list":[]}`, 200, nil},
		{"no list", `{"statusCode":0}`, 200, errUserListFormat},
		{"null list", `{"statusCode":0,"userList":null}`, 200, errUserListFormat},
		{"unknown rows", `{"userList":[{"user":{"id":"99","nickname":"not an ID"}}]}`, 200, errUserListFormat},
		{"login", `{"status_code":8}`, 200, ErrNeedLogin},
		{"verify", `{"statusCode":10000}`, 200, ErrVerify},
		{"limit", "", 429, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &Client{webStore: &WebCookieStore{}}
			calls := 0
			c.SetWeb(&stubWeb{reply: func(js string) ([]byte, error) {
				calls++
				return json.Marshal(map[string]any{"status": tc.code, "text": tc.text})
			}})
			us, err := c.FollowingForSelf("MS4w_account")()
			var reply *BrowserReplyError
			if calls != 1 || len(us) != 0 || (tc.code == 429 && (!errors.As(err, &reply) || reply.Status != 429)) || (tc.code == 200 && !errors.Is(err, tc.want)) {
				t.Fatalf("users %v, err %v, calls %d", us, err, calls)
			}
		})
	}
}

type ttSelfTransport struct {
	code  int
	body  string
	calls int
}

func (s *ttSelfTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	s.calls++
	return &http.Response{StatusCode: s.code, Body: io.NopCloser(strings.NewReader(s.body)), Request: r}, nil
}

func TestServerTikTokAccountDoesNotRepeatDeniedCheck(t *testing.T) {
	for _, tc := range []struct {
		code int
		body string
	}{
		{429, ""}, {403, ""}, {200, `{"statusCode":10000}`}, {200, `{"status_code":8}`},
	} {
		s := &ttSelfTransport{code: tc.code, body: tc.body}
		c := &Client{webStore: &WebCookieStore{}, baseURL: BaseURL, http: &http.Client{Transport: s}}
		cs := loginFromCookies([]dy.Cookie{{Name: "sessionid", Value: "synthetic"}})
		c.login.Store(&cs)
		calls := 0
		c.SetWeb(&stubWeb{reply: func(js string) ([]byte, error) {
			calls++
			return json.Marshal(map[string]any{"status": tc.code, "text": tc.body})
		}})
		if _, err := c.Self(); err == nil || calls != 0 || s.calls != 1 {
			t.Fatalf("passport check %v, web calls %d", err, calls)
		}
		s.code, s.body = 200, ""
		if _, err := c.RestoreSelf(); err == nil || calls != 0 || s.calls != 2 {
			t.Fatalf("repeated automatic check %v, web calls %d", err, calls)
		}
		if _, err := c.Profile("reader"); err == nil || calls != 1 {
			t.Fatalf("profile check %v, web calls %d", err, calls)
		}
	}
}

func TestFollowingSuggestionsOnlyOnFirstPage(t *testing.T) {
	const path = "/api/following/item_list/"
	const terminal = `{"cursor":"1700000000","level":3,"hasMore":false,"statusCode":0,"status_code":0,"status_msg":""}`
	c, _ := ttReadQueries(t, path, terminal)
	next := c.FollowFeed()
	for range 2 {
		if items, err := next(); err != nil || len(items) != 0 {
			t.Fatalf("expected completed empty feed, got %v, %v", items, err)
		}
	}
	for _, tc := range []struct{ name, old, replacement string }{
		{"missing status", `"status_code":0,`, ""},
		{"missing end flag", `"hasMore":false,`, ""},
		{"more pages", "false", "true"},
		{"contradictory flag", `"hasMore":false`, `"hasMore":false,"has_more":1`},
		{"malformed cursor", "1700000000", "bad"},
		{"unknown level", `"level":3`, `"level":1`},
		{"explicit null", `"level":3`, `"level":3,"itemList":null`},
		{"alternate null", `"level":3`, `"level":3,"item_list":null`},
		{"error message", `"status_msg":""`, `"status_msg":"error"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := ttReadQueries(t, path, strings.Replace(terminal, tc.old, tc.replacement, 1))
			if _, err := c.FollowFeed()(); err == nil {
				t.Fatal("malformed response accepted as an empty feed")
			}
		})
	}
	c, _ = ttReadQueries(t, path, `{"itemList":[],"cursor":37,"level":3,"hasMore":true}`, terminal)
	if _, err := c.FollowFeed()(); err == nil {
		t.Fatal("suggestion response accepted on page two")
	}
}

func TestServerFollowingFeedShapes(t *testing.T) {
	c := &Client{webStore: &WebCookieStore{}}
	for _, tc := range []struct{ name, body, want string }{
		{"empty", `{"item_list":[]}`, ""},
		{"empty camel", `{"itemList":[]}`, ""},
		{"missing", `{"statusCode":0}`, "未返回可识别"},
		{"null", `{"item_list":null}`, "未返回可识别"},
		{"unplayable", `{"itemList":[{"id":"1","video":{}}]}`, "没有可播放"},
		{"unplayable alternate", `{"item_list":[{"id":"1","video":{}}]}`, "没有可播放"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c.SetWeb(&stubWeb{reply: func(js string) ([]byte, error) { return json.Marshal(map[string]any{"status": 200, "text": tc.body}) }})
			vs, err := c.FollowFeed()()
			if len(vs) > 0 || tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("got %v, %v", vs, err)
			}
		})
	}
	calls := 0
	c.SetWeb(&stubWeb{reply: func(js string) ([]byte, error) {
		calls++
		body := `{"item_list":[{"id":"1","video":{"playAddr":"https://v16.tiktokcdn.com/1.mp4"}}],"has_more":1,"level":9,"cursor":"37"}`
		if calls == 2 {
			if !strings.Contains(strings.ReplaceAll(js, `\u0026`, "&"), "cursor=37&pullType=2&level=9") {
				t.Fatal("missing pagination parameters")
			}
			body = `{"item_list":[],"has_more":false}`
		}
		return json.Marshal(map[string]any{"status": 200, "text": body})
	}})
	next := c.FollowFeed()
	if vs, err := next(); err != nil || len(vs) != 1 || vs[0].ID != "1" {
		t.Fatalf("first page %v, %v", vs, err)
	}
	if vs, err := next(); err != nil || len(vs) != 0 || calls != 2 {
		t.Fatalf("second page %v, %v, calls %d", vs, err, calls)
	}
}
