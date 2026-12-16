package tiktok

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"douyin/internal/dy"
)

func TestServerFollowingAccountPagination(t *testing.T) {
	const id = "MS4w_sample"
	c := &Client{webStore: &WebCookieStore{}}
	pages := []string{
		`{"hasMore":true,"maxCursor":0,"minCursor":"123","userList":[{"user":{"id":"6","uniqueId":"bob","secUid":"MS4w_bob"}}]}`,
		`{"has_more":1,"max_cursor":10,"min_cursor":"99","user_list":[{"user_info":{"sec_uid":"MS4w_alice","uid":"7","nickname":"Alice","unique_id":"alice","follower_count":"55"}}]}`,
		`{"has_more":false,"user_list":[]}`,
	}
	var queries []url.Values
	c.SetWeb(&stubWeb{reply: func(js string) ([]byte, error) {
		var args []string
		first := strings.SplitN(js, ";\n", 2)[0]
		if err := json.Unmarshal([]byte(first[strings.Index(first, "= ")+2:]), &args); err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(args[1])
		if err != nil || args[0] != "GET" || u.Path != "/api/user/list/" || len(queries) >= len(pages) {
			t.Fatal("unexpected request", args)
		}
		body := pages[len(queries)]
		queries = append(queries, u.Query())
		return json.Marshal(map[string]any{"status": 200, "text": body})
	}})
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
	if len(queries) != 3 {
		t.Fatal("requests", len(queries))
	}
	for i, q := range queries {
		if q.Get("scene") != "21" || q.Get("count") != "30" || q.Get("secUid") != id ||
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
