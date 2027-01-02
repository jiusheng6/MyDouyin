package core

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"testing"
	"time"

	"douyin/internal/dy"
)

// 抖音's music:<id> sorts by publish time and searches what it lists, and
// related:<id> has more like a video (#2019).
func TestDouyinMusicSortSearchRelated2019(t *testing.T) {
	c := startCore(t, Config{})
	a, err := c.modeLocked(ModeDouyin)
	if err != nil {
		t.Fatal(err)
	}
	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }
	pages := [][]dy.Video{
		{{ID: "a1", Desc: "海边 Dance 挑战", Author: "林一", Created: day(3)}, {ID: "b2", Desc: "日常", Author: "Momo", AuthorID: "sec-momo", Created: day(9)}},
		{{ID: "b2", Created: day(9)}, {ID: "c3", Desc: "舞蹈教学", Author: "林一", AuthorUID: "70001", Created: day(20)}},
	}
	for i := range 40 {
		pages = append(pages, []dy.Video{{ID: fmt.Sprintf("x%d", i), Desc: "其他", Created: day(1)}})
	}
	pages[14][0].Desc = "很后面的海边"
	api := &fakeDYAPI{
		music: dy.Music{ID: "9", Title: "偶像万万岁"}, musicPages: pages,
		users:        []dy.User{{ID: "sec-other", Handle: "momo_880"}, {ID: "sec-momo", Handle: "Momo_88"}},
		relatedPages: map[string][][]dy.Video{"a1": {{{ID: "a1"}, {ID: "r1", Desc: "另一支舞"}}, {{ID: "r2"}}}},
	}
	a.(*dyMode).testAPI = api
	read := func(channel, filter, cursor string) (page FeedPage) {
		t.Helper()
		if code := call(t, c, "GET", "/api/v1/modes/douyin/feed?channel="+channel+"&filter="+url.QueryEscape(filter)+"&cursor="+url.QueryEscape(cursor), nil, &page); code != http.StatusOK {
			t.Fatalf("%s %s: HTTP %d", channel, filter, code)
		}
		return page
	}
	ids := func(p FeedPage) (out []string) {
		for _, c := range p.Items {
			out = append(out, c.ID)
		}
		return out
	}

	latest := read("music:9", "sort=new", "")
	if got := ids(latest); !slices.Equal(got[:3], []string{"c3", "b2", "a1"}) || len(got) != 13 || latest.HasMore || latest.Hero == nil {
		t.Fatalf("latest %v more %v hero %v", got, latest.HasMore, latest.Hero)
	}
	if api.musicReads != musicPagesPerRead {
		t.Fatalf("read %d pages", api.musicReads)
	}

	for q, want := range map[string][]string{
		"舞蹈": {"c3"}, "DANCE": {"a1"}, "@林一": {"a1", "c3"}, "momo_88": {"b2"}, "70001": {"c3"}, "b2": {"b2"}, "林一 教学": {"c3"}, "没有这个": nil,
	} {
		if got := ids(read("music:9", "q="+url.QueryEscape(q), "")); !slices.Equal(got, want) {
			t.Errorf("search %s: %v, want %v", q, got, want)
		}
	}
	if api.musicReads != musicPagesPerRead {
		t.Fatalf("searching what was read asked again: %d pages", api.musicReads)
	}

	first := read("music:9", "q="+url.QueryEscape("海边"), "")
	second := read("music:9", "q="+url.QueryEscape("海边"), first.NextCursor)
	if !slices.Equal(ids(first), []string{"a1"}) || !first.HasMore || !slices.Equal(ids(second), []string{"x12"}) || second.Hero != nil {
		t.Fatalf("first %v, second %v", ids(first), ids(second))
	}
	if last := read("music:9", "q="+url.QueryEscape("海边"), second.NextCursor); last.HasMore || api.musicReads != musicPagesMax {
		t.Fatalf("no end: more %v after %d pages", last.HasMore, api.musicReads)
	}

	more := read("related:a1", "", "")
	if !slices.Equal(ids(more), []string{"r1"}) || !more.HasMore {
		t.Fatalf("related %v", ids(more))
	}
	if next := read("related:a1", "", more.NextCursor); !slices.Equal(ids(next), []string{"r2"}) {
		t.Fatalf("related, next page %v", ids(next))
	}
}
