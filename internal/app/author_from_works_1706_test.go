package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
)

// #1706: the author's name on a 合集 video leads to their page wherever the
// video plays: from a feed, 合集 or TA的作品, whose own page is not the
// author's, and over the author's page, which it goes back to.
func TestMixVideoAuthorOpensTheirPage1706(t *testing.T) {
	t.Parallel()
	mk := func(id string) dy.Video {
		return dy.Video{ID: id, Author: "剧场", AuthorID: "sec", Desc: "正片", Mix: dy.Mix{ID: "m", Name: "合集名", Episode: 2, Updated: 9}}
	}
	vs := []dy.Video{mk("1"), mk("2")}
	sheetOn := func(a *app, tab sheetTab) {
		a.sheet = &sheet{v: vs[0], done: true, tab: tab}
		*a.sheet.feed(tab) = sheetFeed{items: vs, done: true}
		a.playSheetVideo(a.sheet, tab, 1)
	}
	for _, tc := range []struct {
		name  string
		start func(a *app)
		back  bool // to the page under the video, rather than another
	}{
		{name: "feed", start: func(*app) {}},
		{name: "合集", start: func(a *app) { sheetOn(a, sheetTabMix) }},
		{name: "TA的作品", start: func(a *app) { sheetOn(a, sheetTabAuthor) }},
		{name: "author's page", back: true, start: func(a *app) {
			p := &page{title: "@剧场", authorID: "sec", grid: true, done: true, list: []*slot{{v: vs[0], loading: true}}}
			a.open(p)
			a.play(p, 0)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := withRoots(&app{pages: []*page{{title: "推荐", done: true, list: []*slot{{v: vs[0], loading: true}}}}})
			opened := ""
			a.openAuthorFn = func(_ *page, name, id string) { opened = name + "/" + id }
			tc.start(a)
			p, s := a.cur(), a.shownVideo()
			tt := ui.NewTester(func(c *ui.Context) {
				ui.Box(c).Size(900, 500).Children(func() { a.caption(c, p, s, 500, 1, true) })
			}, 900, 500)
			tt.Frame()
			tt.Advance(time.Second)
			if err := tt.Click("@剧场"); err != nil {
				t.Fatal(err)
			}
			if tc.back {
				if a.cur() != p || p.plays() || opened != "" {
					t.Fatalf("on page %q, playing %v, opened %q; want their page's grid", a.cur().title, p.plays(), opened)
				}
				return
			}
			if opened != "剧场/sec" {
				t.Fatalf("the name on page %q opened %q", p.title, opened)
			}
		})
	}
}

// #1706: a 合集's own page names its author, who is a press away too.
func TestMixPageAuthorOpensTheirPage1706(t *testing.T) {
	t.Parallel()
	opened := ""
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.openAuthorFn = func(_ *page, name, id string) { opened = name + "/" + id }
	p := &page{title: dramaTitle + "合集名", grid: true, done: true, dramaMeta: &dy.Drama{ID: "m", Title: "合集名", Author: "剧场", AuthorID: "sec", Plays: 50000}}
	a.open(p)
	tt := newTester(a)
	tt.Frame()
	tt.Frame()
	shot(t, tt, "mix-page.png")
	if err := tt.Click("@剧场"); err != nil {
		t.Fatal(err)
	}
	if opened != "剧场/sec" {
		t.Fatalf("opened %q", opened)
	}
}
