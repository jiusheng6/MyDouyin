package core

import (
	"errors"
	"net/http"
	"net/url"
	"testing"

	"douyin/internal/dy"
)

// 抖音's music:<id> lists the posts of a music under its card, a page at a time.
func TestDouyinMusicFeed1886(t *testing.T) {
	c := startCore(t, Config{})
	a, err := c.modeLocked(ModeDouyin)
	if err != nil {
		t.Fatal(err)
	}
	api := &fakeDYAPI{
		music:      dy.Music{ID: "9", Title: "偶像万万岁", Author: "孔舒航", Cover: "https://img.example/9.jpg"},
		musicPages: [][]dy.Video{{{ID: "a", Desc: "一", Music: dy.Music{ID: "9", Title: "偶像万万岁"}}}, {{ID: "b"}}},
	}
	a.(*dyMode).testAPI = api
	read := func(cursor string) (page FeedPage) {
		t.Helper()
		if code := call(t, c, "GET", "/api/v1/modes/douyin/feed?channel=music:9&cursor="+url.QueryEscape(cursor), nil, &page); code != http.StatusOK {
			t.Fatalf("HTTP %d", code)
		}
		return page
	}
	first := read("")
	if h := first.Hero; h == nil || h.Title != "偶像万万岁" || h.Author != "孔舒航" || h.Cover == "" || h.Extra["users"] != 240316.0 {
		t.Fatalf("hero %+v", first.Hero)
	}
	if len(first.Items) != 1 || first.Items[0].Extra["musicId"] != "9" || first.Items[0].Extra["musicTitle"] != "偶像万万岁" || !first.HasMore {
		t.Fatalf("first page %+v", first)
	}
	if second := read(first.NextCursor); len(second.Items) != 1 || second.Items[0].ID != "b" || second.Hero != nil {
		t.Fatalf("second page %+v", second)
	}
	api.musicErr = errors.New("down")
	if page := read(""); page.Hero != nil || len(page.Items) != 1 {
		t.Fatalf("without the music's card %+v", page)
	}
}
