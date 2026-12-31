package dy

import (
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"douyin/internal/sign"
)

// A visitor reads a music as its page's visitor, page after page, and takes a
// new one once the gateway refuses it.
func TestMusicVideosAsVisitor1886(t *testing.T) {
	var asked []string
	refuse, visitors := false, 0
	c := &Client{signer: sign.New(ua)}
	c.login.Store(&login{cookie: "ttwid=own"})
	c.http = &http.Client{Transport: funcRT(func(r *http.Request) (*http.Response, error) {
		answer := func(code int, body string) (*http.Response, error) {
			return &http.Response{StatusCode: code, Status: http.StatusText(code), Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
		}
		q := r.URL.Query()
		switch r.URL.Path {
		case "/music/9":
			visitors++
			resp, err := answer(200, "<html>")
			resp.Header.Add("Set-Cookie", "ttwid=page")
			resp.Header.Add("Set-Cookie", "UIFID_TEMP=visitor")
			return resp, err
		case "/aweme/v1/web/music/aweme/":
			if refuse || r.Header.Get("uifid") != "visitor" || !strings.Contains(r.Header.Get("Cookie"), "ttwid=page") {
				return answer(403, "Uifid Not Found")
			}
			asked = append(asked, q.Get("music_id")+"@"+q.Get("cursor"))
			if q.Get("cursor") == "0" {
				return answer(200, `{"status_code":0,"cursor":12,"has_more":1,"aweme_list":[{"aweme_id":"1","music":{"id_str":"9"},"video":{"play_addr":{"url_list":["https://a.example/aweme/v1/play/?1"]}}}]}`)
			}
			return answer(200, `{"status_code":0,"cursor":24,"has_more":0,"aweme_list":[{"aweme_id":"2","video":{"play_addr":{"url_list":["https://a.example/aweme/v1/play/?2"]}}}]}`)
		case "/aweme/v1/web/music/detail/":
			return answer(200, `{"status_code":0,"music_info":{"id_str":"9","title":"偶像万万岁","author":"孔舒航","status":1,"user_count":240316}}`)
		}
		return answer(404, "")
	})}
	next := c.MusicVideos("9")
	for _, want := range []string{"1", "2"} {
		if vs, err := next(); err != nil || len(vs) != 1 || vs[0].ID != want {
			t.Fatalf("want %s: %+v, %v", want, vs, err)
		}
	}
	if vs, err := next(); err != nil || len(vs) != 0 || !slices.Equal(asked, []string{"9@0", "9@12"}) {
		t.Fatalf("end: %+v, %v; asked %v", vs, err, asked)
	}
	if m, users, err := c.MusicInfo("9"); err != nil || m.Title != "偶像万万岁" || m.Author != "孔舒航" || users != 240316 {
		t.Fatalf("music %+v, %d, %v", m, users, err)
	}
	if visitors != 1 {
		t.Fatalf("read the page %d times for one visitor", visitors)
	}
	refuse = true
	if _, err := c.MusicVideos("9")(); err == nil {
		t.Fatal("a refusal passed for an empty list")
	}
	refuse = false
	if vs, err := c.MusicVideos("9")(); err != nil || len(vs) != 1 || visitors != 2 {
		t.Fatalf("after a refusal: %+v, %v, %d visitors", vs, err, visitors)
	}
}
