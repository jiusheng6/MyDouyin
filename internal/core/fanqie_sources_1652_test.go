package core

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// A custom source added on the phone is searched with 番茄, its book opens and
// reads, and turned off or deleted it is searched no more (#1652).
func TestFanqieCustomSources(t *testing.T) {
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search":
			_, _ = w.Write([]byte(`{"items":[{"id":"b7","title":"雪中","author":"烽火"}]}`))
		case "/book/b7":
			_, _ = w.Write([]byte(`{"title":"雪中","author":"烽火"}`))
		case "/book/b7/toc":
			_, _ = w.Write([]byte(`{"items":[{"id":"c1","title":"第一章"},{"id":"c2","title":"第二章"}]}`))
		case "/chapter/c1":
			_, _ = w.Write([]byte(`{"title":"第一章","content":"小二，上酒。"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer site.Close()
	fakeFanqie(t, "", nil, nil)
	c := startCore(t, Config{})
	source := fmt.Sprintf(`{"id":"demo","name":"演示书源","base_url":%q,"enabled":true,"allow_local":true,
		"search_url":"/search?q={query}","search_mode":"json","search":{"list":"items","book_id":"id","title":"title","author":"author"},
		"detail":{"url":"/book/{book_id}","mode":"json","title":"title","author":"author"},
		"directory":{"url":"/book/{book_id}/toc","mode":"json","list":"items","item_id":"id","title":"title"},
		"chapter":{"url":"/chapter/{item_id}","mode":"json","title":"title","content":"content"}}`, site.URL)
	const path = "/api/v1/fanqie/sources"

	if code := call(t, c, "POST", path, map[string]string{"text": `{"bookSourceUrl":"https://x","bookSourceName":"阅读"}`}, nil); code != http.StatusBadRequest {
		t.Fatalf("a Legado source HTTP %d", code)
	}
	var list FanqieSources
	if code := call(t, c, "POST", path, map[string]string{"text": source}, &list); code != http.StatusOK || list.Added != 1 || len(list.Sources) != 1 || !list.Sources[0].Readable {
		t.Fatalf("import HTTP %d %+v", code, list)
	}

	search := func() []MediaCard {
		var res struct{ Sections []SearchSection }
		call(t, c, "GET", "/api/v1/search?mode=fanqie&q="+url.QueryEscape("雪中"), nil, &res)
		if len(res.Sections) == 0 {
			return nil
		}
		return res.Sections[0].Items
	}
	found := search()
	if len(found) != 1 || found[0].ID != "src:demo:b7" || found[0].Badge != "演示书源" {
		t.Fatalf("search = %+v", found)
	}
	var chapter ReadChapter
	if code := call(t, c, "GET", "/api/v1/fanqie/chapter?book="+url.QueryEscape(found[0].ID), nil, &chapter); code != http.StatusOK ||
		strings.Join(chapter.Paragraphs, "") != "小二，上酒。" || chapter.NextID != "c2" {
		t.Fatalf("chapter HTTP %d %+v", code, chapter)
	}

	if code := call(t, c, "PUT", path+"/demo", map[string]bool{"enabled": false}, &list); code != http.StatusOK || list.Sources[0].Enabled {
		t.Fatalf("turn off HTTP %d %+v", code, list)
	}
	if found := search(); len(found) != 0 {
		t.Fatalf("a source turned off found %+v", found)
	}
	list = FanqieSources{}
	if code := call(t, c, "DELETE", path+"/demo", nil, &list); code != http.StatusOK || len(list.Sources) != 0 {
		t.Fatalf("delete HTTP %d %+v", code, list)
	}
}
