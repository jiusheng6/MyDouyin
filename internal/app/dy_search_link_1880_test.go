package app

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"douyin/internal/dy"
	"github.com/egoist/mygo/ui"
)

// A Douyin link entered in the search box opens what it names, as MyBili's
// box does; anything else is searched for (#1880).
func TestSearchBoxOpensDouyinLinks1880(t *testing.T) {
	t.Parallel()
	const id = "7441234567890123456"
	tr := &http.Transport{}
	tr.RegisterProtocol("https", startupTransport(func(r *http.Request) (*http.Response, error) {
		reply := func(code int, body, to string) (*http.Response, error) {
			return &http.Response{StatusCode: code, Header: http.Header{"Location": {to}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
		}
		switch {
		case r.URL.Host == "v.douyin.com" && r.URL.Path == "/work/":
			return reply(302, "", "https://www.iesdouyin.com/share/video/"+id+"/?region=CN")
		case r.URL.Host == "v.douyin.com" && r.URL.Path == "/user/":
			return reply(302, "", "https://www.iesdouyin.com/share/user/MS4wLjABAAAAx")
		case r.URL.Host == "v.douyin.com":
			return reply(302, "", "https://www.douyin.com/")
		case strings.HasSuffix(r.URL.Path, "/aweme/detail/") && r.URL.Query().Get("aweme_id") == id:
			return reply(200, `{"status_code":0,"aweme_detail":{"aweme_id":"`+id+`","desc":"分享的作品","video":{"play_addr":{"url_list":["https://cdn.example/aweme/v1/play/?video_id=v"]}}}}`, "")
		case strings.HasSuffix(r.URL.Path, "/aweme/detail/"):
			return reply(200, `{"status_code":0,"aweme_detail":null}`, "")
		}
		return reply(200, `{"status_code":0,"device_id_str":"1","install_id_str":"2"}`, "")
	}))
	c, err := dy.NewAt(t.TempDir(), tr)
	if err != nil {
		t.Fatal(err)
	}
	enter := func(t *testing.T, orbit bool, text string) (*app, *string, *string) {
		a := withRoots(&app{c: c, pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 64)})
		if orbit {
			a.pages = []*page{a.home}
		}
		var author, said string
		a.openAuthorFn = func(_ *page, _, id string) { author = id }
		tt := newTester(a)
		tt.Frame()
		if err := tt.Click("搜索"); err != nil {
			t.Fatal(err)
		}
		tt.Type(text)
		tt.Frame()
		tt.Key(0, ui.KeyEnter)
		said = strings.Join(tt.Texts(), "\n")
		return a, &author, &said
	}
	for _, orbit := range []bool{false, true} {
		for _, text := range []string{
			"www.douyin.com/video/" + id,
			"douyin.com/video/" + id + "?previous_page=app",
			"https://www.douyin.com/video/" + id,
			"www.douyin.com/note/" + id,
			"www.douyin.com/jingxuan?modal_id=" + id,
			"https://www.douyin.com/user/MS4wLjABAAAAx?from_tab_name=main&modal_id=" + id,
			"https://www.iesdouyin.com/share/video/" + id + "/?region=CN",
			"v.douyin.com/work/",
			"7.48 复制打开抖音，看看【某某的作品】 https://v.douyin.com/work/ 03/11 abC:/",
			"看看https://www.douyin.com/video/" + id + "，很好看",
		} {
			t.Run(fmt.Sprintf("orbit=%v/%s", orbit, strings.ReplaceAll(text, "/", "|")), func(t *testing.T) {
				a, _, said := enter(t, orbit, text)
				if !strings.Contains(*said, "正在打开抖音链接…") {
					t.Errorf("nothing says it is opening: %q", *said)
				}
				waitPosted(t, a, func() bool { return len(a.pages) == 2 })
				if p := a.cur(); p.query != "" || len(p.list) != 1 || p.list[0].v.ID != id {
					t.Fatalf("opened %q, query %q, %d videos", p.title, p.query, len(p.list))
				}
			})
		}
	}
	for _, text := range []string{"www.douyin.com/user/MS4wLjABAAAAx", "https://v.douyin.com/user/"} {
		a, author, _ := enter(t, false, text)
		waitPosted(t, a, func() bool { return *author != "" })
		if *author != "MS4wLjABAAAAx" || len(a.pages) != 1 {
			t.Fatalf("%s opened author %q, %d pages", text, *author, len(a.pages))
		}
	}
	for text, want := range map[string]string{
		"https://v.douyin.com/dead/":               "这个链接里没有能打开的抖音内容",
		"www.douyin.com/video/7000000000000000000": "打不开这个视频",
	} {
		a, _, _ := enter(t, false, text)
		waitPosted(t, a, func() bool { return strings.Contains(a.toast, want) })
		if len(a.pages) != 1 {
			t.Fatalf("%s: %d pages", text, len(a.pages))
		}
	}
	for _, text := range []string{"糖醋里脊", "douyin.com 是什么", "https://example.org/video/" + id} {
		if a, _, _ := enter(t, false, text); a.cur().query != text {
			t.Fatalf("%q was not searched for: %q", text, a.cur().query)
		}
	}
}
