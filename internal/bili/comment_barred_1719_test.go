package bili

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// A picture post's comments are read from the thread the post names, and say
// when the site takes none from this account; its hint in an open thread is
// no such word.
func TestBiliPicturePostBarredThread1719(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/x/polymer/web-dynamic/v1/feed/space":
			w.Write([]byte(`{"code":0,"data":{"items":[
				{"id_str":"1285980240053534758","type":"DYNAMIC_TYPE_DRAW","basic":{"comment_type":11,"comment_id_str":"418184837","rid_str":"418184837"},"modules":{"module_dynamic":{"major":{"type":"MAJOR_TYPE_OPUS","opus":{"summary":{"text":"付费"},"pics":[{"url":"//i0.hdslb.com/1.jpg"}]}}}}},
				{"id_str":"1279617778555289607","type":"DYNAMIC_TYPE_DRAW","basic":{"comment_type":11,"comment_id_str":"417451652","rid_str":"417451652"},"modules":{"module_dynamic":{"major":{"type":"MAJOR_TYPE_OPUS","opus":{"summary":{"text":"公开"},"pics":[{"url":"//i0.hdslb.com/2.jpg"}]}}}}}
			]}}`))
		case "/x/v2/reply/wbi/main":
			switch r.FormValue("type") + ":" + r.FormValue("oid") {
			case "11:418184837":
				w.Write([]byte(`{"code":0,"data":{"control":{"input_disable":true,"root_input_text":"解锁「世纪风暴」包月充电后再发评论哦"}}}`))
			case "11:417451652":
				w.Write([]byte(`{"code":0,"data":{"control":{"input_disable":false,"root_input_text":"宫廷玉液酒，评论走一走"}}}`))
			default:
				w.Write([]byte(`{"code":-404,"message":"啥都木有"}`))
			}
		case "/x/web-interface/nav":
			w.Write([]byte(`{"code":0,"data":{"wbi_img":{"img_url":"https://i0.hdslb.com/bfs/wbi/7cd084941338484aae1ad9425b84077c.png","sub_url":"https://i0.hdslb.com/bfs/wbi/4932caff0ff746eab6f01bf08b70ac45.png"}}}`))
		default:
			w.Write([]byte(`{"code":0,"data":{}}`))
		}
	}))
	defer srv.Close()
	c := New(Config{BaseURL: srv.URL, HTTPClient: srv.Client()})
	page, err := c.DynamicVideos(t.Context(), DynamicQuery{Space: true, MID: 23, All: true, IncludeText: true})
	if err != nil || len(page.Items) != 2 {
		t.Fatalf("posts = %+v, %v", page, err)
	}
	for i, want := range []string{"解锁「世纪风暴」包月充电后再发评论哦", ""} {
		p := page.Items[i].Dynamic
		got, err := c.CommentsByType(t.Context(), p.CommentType, p.CommentOID, "", 3)
		if err != nil || got.PostBarred != want {
			t.Errorf("%s: barred %q, %v; want %q", p.Text, got.PostBarred, err, want)
		}
	}
}
