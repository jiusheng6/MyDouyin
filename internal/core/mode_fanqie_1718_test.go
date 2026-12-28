package core

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"douyin/internal/fq"
	"github.com/beilunyang/openhongguo/sdk"
)

// #1718: 推荐 with 已完结 showed no book at all. The books come from the App's
// bookmall, which marks each one finished or not, and a page may hold few.
func TestFanqieStatusFilterFindsFinishedBooks1718(t *testing.T) {
	web := httptest.NewServer(http.NotFoundHandler())
	defer web.Close()
	// Each page has one finished book of its own, one ongoing, and one every page repeats.
	books := func(page string) string {
		return fmt.Sprintf(`{"book_id":"%[1]s01","book_name":"完结%[1]s","creation_status":"0","score":"9.1","genre":"0"},
			{"book_id":"%[1]s02","book_name":"连载%[1]s","creation_status":"1","score":"9.2","genre":"0"},
			{"book_id":"900","book_name":"每页都有","creation_status":"0","score":"8.8","genre":"0"}`, page)
	}
	var landing []string
	transport := stubFQOHGTransport{fn: func(req *sdk.Request) (*sdk.Response, error) {
		u, _ := url.Parse(req.URL)
		ok := func(body string) (*sdk.Response, error) { return &sdk.Response{StatusCode: 200, Body: []byte(body)}, nil }
		switch {
		case strings.HasSuffix(u.Path, "/device_register/"):
			return ok(`{"new_user":1,"device_id_str":"7100000000000001","install_id_str":"7100000000000002"}`)
		case strings.HasSuffix(u.Path, "/bookmall/tab/v"):
			return ok(`{"code":0,"data":{"tab_item":[{"tab_type":2,"session_id":"s","has_more":true,"cell_data":[{"cell_id_str":"1","show_type":3,"cell_data":[{"book_data":[` + books("tab") + `]}]}]}]}}`)
		case strings.HasSuffix(u.Path, "/bookmall/cell/change/v"):
			at := adaptAtoi(u.Query().Get("offset"))
			return ok(fmt.Sprintf(`{"code":0,"data":{"has_more":%v,"next_offset":%d,"session_id":"s","cell_view":{"book_data":[%s]}}}`, at < 2, at+1, books(fmt.Sprint("p", at))))
		case strings.Contains(u.Path, "/new_category/landing/"):
			landing = append(landing, u.Query().Get("book_status"))
			return ok(`{"code":0,"data":{"offset":10,"has_more":false,"category":{"id":7,"name":"玄幻"},"rule":{"book_status":[{"name":"全部","value":"2"},{"name":"完结","value":"0"}]},"book_info":[` + books("7") + `]}}`)
		}
		return &sdk.Response{StatusCode: 404, Body: []byte(`{}`)}, nil
	}}
	old := newFQService
	newFQService = func(cfg fq.Config) (*fq.Service, error) {
		cfg.DisableAppChannel, cfg.OHGTransport = true, transport
		cfg.QPS, cfg.Burst = 100, 100
		cfg.WebBaseURL, cfg.SearchBaseURL, cfg.HTTPClient = web.URL, web.URL, web.Client()
		return fq.NewService(cfg)
	}
	t.Cleanup(func() { newFQService = old })
	c := startCore(t, Config{})

	var picks FeedPage
	if code := call(t, c, "GET", "/api/v1/modes/fanqie/feed?channel=discover&filter=status%3D0", nil, &picks); code != http.StatusOK {
		t.Fatalf("HTTP %d", code)
	}
	var ids []string
	for _, b := range picks.Items {
		ids = append(ids, b.ID)
	}
	// Three books a page show too little of a screen to be scrolled for more, so the feed reads on to the end.
	if got := strings.Join(ids, " "); got != "tab01 900 p001 p101 p201" || picks.HasMore {
		t.Fatalf("推荐 with 已完结: %q, more %v", got, picks.HasMore)
	}

	var page FeedPage
	if code := call(t, c, "GET", "/api/v1/modes/fanqie/feed?channel=discover&filter="+url.QueryEscape("category=7&status=0"), nil, &page); code != http.StatusOK {
		t.Fatalf("HTTP %d", code)
	}
	if len(landing) == 0 || landing[0] != "0" {
		t.Fatalf("番茄 was asked for book_status %q, want the 已完结 chosen", landing)
	}
}
