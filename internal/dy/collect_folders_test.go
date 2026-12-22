package dy

import (
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

type collectFolderRT func(*http.Request) (*http.Response, error)

func (f collectFolderRT) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCollectFoldersTotalAndVideos(t *testing.T) {
	t.Parallel()
	var reqs []string
	rt := collectFolderRT(func(r *http.Request) (*http.Response, error) {
		q := r.URL.Query()
		reqs = append(reqs, r.Method+" "+r.URL.Path+"?collects_id="+q.Get("collects_id")+"&cursor="+q.Get("cursor"))
		var body string
		switch r.URL.Path {
		case "/aweme/v1/web/collects/list/":
			body = `{"status_code":0,"collects_list":[{"collects_id_str":"101","collects_name":"旅行","total_number":12},{"collects_id_str":"102","collects_name":"美食","total_number":0}],"has_more":false}`
		case "/aweme/v1/web/collects/video/list/":
			if q.Get("collects_id") != "101" {
				return nil, fmt.Errorf("unexpected collects_id: %q", q.Get("collects_id"))
			}
			if q.Get("cursor") == "0" {
				body = `{"status_code":0,"aweme_list":[{"aweme_id":"v1","desc":"云南vlog","author":{"nickname":"阿木"},"video":{"play_addr":{"url_list":["https://cdn.example/aweme/v1/play/?v1"]}}}],"cursor":20,"has_more":1}`
			} else {
				body = `{"status_code":0,"aweme_list":[{"aweme_id":"v2","desc":"川西自驾","author":{"nickname":"小舟"},"video":{"play_addr":{"url_list":["https://cdn.example/aweme/v1/play/?v2"]}}}],"cursor":40,"has_more":0}`
			}
		case "/aweme/v1/web/aweme/listcollection/":
			body = `{"status_code":0,"aweme_list":[{"aweme_id":"all1","desc":"全部里的视频","author":{"nickname":"作者"},"video":{"play_addr":{"url_list":["https://cdn.example/aweme/v1/play/?all1"]}}}],"cursor":10,"has_more":0}`
		default:
			return nil, fmt.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	tr := &http.Transport{}
	tr.RegisterProtocol("https", rt)
	c, err := NewAt(t.TempDir(), tr)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SaveCookies(nil); err != nil {
		t.Fatal(err)
	}

	folders, err := c.CollectFolders()
	if err != nil {
		t.Fatalf("CollectFolders: %v", err)
	}
	if len(folders) != 2 || folders[0].ID != "101" || folders[0].Name != "旅行" || folders[0].Total != 12 || folders[1].Total != 0 {
		t.Fatalf("folders = %+v", folders)
	}

	next := c.CollectFolderVideos("101")
	p1, err := next()
	if err != nil || len(p1) != 1 || p1[0].ID != "v1" || p1[0].Desc != "云南vlog" {
		t.Fatalf("page 1 = %+v, err=%v", p1, err)
	}
	p2, err := next()
	if err != nil || len(p2) != 1 || p2[0].ID != "v2" {
		t.Fatalf("page 2 = %+v, err=%v", p2, err)
	}
	p3, err := next()
	if err != nil || len(p3) != 0 {
		t.Fatalf("page 3 = %+v, err=%v", p3, err)
	}

	// Empty folderID falls back to Collected.
	allNext := c.CollectFolderVideos("")
	allPage, err := allNext()
	if err != nil || len(allPage) != 1 || allPage[0].ID != "all1" {
		t.Fatalf("fallback all = %+v, err=%v", allPage, err)
	}

	wantReqs := []string{
		"GET /aweme/v1/web/collects/list/?collects_id=&cursor=0",
		"GET /aweme/v1/web/collects/video/list/?collects_id=101&cursor=0",
		"GET /aweme/v1/web/collects/video/list/?collects_id=101&cursor=20",
		"POST /aweme/v1/web/aweme/listcollection/?collects_id=&cursor=",
	}
	if !slices.Equal(reqs, wantReqs) {
		t.Fatalf("reqs = %q, want %q", reqs, wantReqs)
	}
}
