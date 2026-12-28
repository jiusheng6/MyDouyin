package core

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"douyin/internal/bili"
)

// A post's thread only for those who paid reads as any other, but takes no
// comment; the box stays for a guest, whom posting asks to sign in.
func TestBiliPaidThreadTakesNoComment1719(t *testing.T) {
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/x/web-interface/nav":
			w.Write([]byte(`{"code":0,"data":{"wbi_img":{"img_url":"https://i0.hdslb.com/bfs/wbi/7cd084941338484aae1ad9425b84077c.png","sub_url":"https://i0.hdslb.com/bfs/wbi/4932caff0ff746eab6f01bf08b70ac45.png"}}}`))
		case "/x/v2/reply/wbi/main":
			if r.FormValue("type") != "11" {
				t.Errorf("type = %q, want 11", r.FormValue("type"))
			}
			barred := "false"
			if r.FormValue("oid") == "91" {
				barred = "true"
			}
			w.Write([]byte(`{"code":0,"data":{"control":{"input_disable":` + barred + `,"root_input_text":"解锁包月充电后再发评论哦"},"replies":[{"rpid":5,"content":{"message":"评论"}}]}}`))
		default:
			w.Write([]byte(`{"code":0,"data":{}}`))
		}
	}))
	defer site.Close()
	for _, tc := range []struct {
		name, thread string
		session      bili.Session
		canPost      bool
	}{
		{"paid thread", "comment:11:91", bili.Session{SESSDATA: "s", BiliJCT: "j", DedeUserID: "77"}, false},
		{"open thread", "comment:11:92", bili.Session{SESSDATA: "s", BiliJCT: "j", DedeUserID: "77"}, true},
		{"paid thread, guest", "comment:11:91", bili.Session{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			swap(t, &newBiliService, func(bili.Config) tvBiliService {
				c := bili.New(bili.Config{BaseURL: site.URL, HTTPClient: site.Client()})
				c.SetSession(tc.session)
				return c
			})
			var page CommentPage
			if code := call(t, startCore(t, Config{}), "GET", "/api/v1/modes/bili/comments?id="+tc.thread, nil, &page); code != http.StatusOK {
				t.Fatalf("HTTP %d", code)
			}
			if len(page.Items) != 1 || page.CanPost != tc.canPost {
				t.Fatalf("page = %+v, want canPost %v", page, tc.canPost)
			}
		})
	}
}
