package app

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
)

func biliPersonalApp(t *testing.T, signedIn bool) (*app, *ui.Tester) {
	t.Helper()
	pic := samplePNG(t, 64, 64)
	titles := []string{"雨夜里的老街小馆", "三分钟看懂潮汐", "骑行川西第五天", "手工修一台旧相机", "深海里的发光生物", "一个人的年夜饭", "城市天际线延时", "从零做一把木椅"}
	videos := func(from string, mid int64) []bili.Video {
		var out []bili.Video
		for i, s := range titles {
			out = append(out, bili.Video{AID: int64(i + 1), BVID: fmt.Sprintf("BV%s%d", from, i), CID: 1, Title: from + " " + s, Cover: "https://example.invalid/c.png",
				Duration: 3 * time.Minute, Owner: bili.Author{MID: mid, Name: "海边的木匠"}, Stat: bili.Stat{View: 12000, Danmaku: 88}})
		}
		return out
	}
	svc := &stubBiliService{
		recommendFn:  func(context.Context, int) ([]bili.Video, error) { return videos("推荐", 7), nil },
		fetchImageFn: func(string) ([]byte, error) { return pic, nil },
		dynamicFn: func(context.Context, bili.DynamicQuery) (bili.DynamicPage, error) {
			return bili.DynamicPage{Items: videos("新动态", 7)}, nil
		},
		historyFn: func(context.Context, bili.HistoryCursor) (bili.HistoryPage, error) {
			return bili.HistoryPage{Items: []bili.HistoryItem{{Video: videos("看过", 7)[0], ViewAt: time.Now()}}}, nil
		},
		favFoldersFn: func(context.Context, int64) ([]bili.FavFolder, error) {
			return []bili.FavFolder{{ID: 5, Title: "默认收藏夹", Count: 8}}, nil
		},
		favResourcesFn: func(context.Context, int64, int) ([]bili.Video, bool, error) { return videos("藏着", 7), false, nil },
		spaceProfileFn: func(_ context.Context, mid int64) (bili.SpaceProfile, error) {
			return bili.SpaceProfile{MID: mid, Name: fmt.Sprintf("主页%d", mid), Level: 5, Fans: 321}, nil
		},
		spaceVideosFn: func(_ context.Context, mid int64, _ int, _, _ string) ([]bili.Video, bool, bool, error) {
			return videos("投稿", mid), false, false, nil
		},
	}
	if signedIn {
		svc.loggedIn, svc.account = true, bili.Account{MID: 42, Name: "海边的木匠"}
	}
	a, tt, _ := newBiliTestApp(t, svc)
	tt.SetSize(1440, 900)
	a.switchMode(modeBili)
	tt.Frame()
	waitUntil(t, a, tt, "home", func() bool { return tt.HasText("推荐 " + titles[0]) })
	return a, tt
}

// #2010: signed in, the top bar opens the user's 动态, 收藏, 历史, and 个人空间,
// each entry in sight where the window is wide and in one menu where it is not.
func TestBiliPersonalNavOpensOwnPages2010(t *testing.T) {
	t.Parallel()
	const menu = "动态、收藏、历史和个人空间"
	for _, w := range []int{1440, minWinW} {
		t.Run(fmt.Sprint(w), func(t *testing.T) {
			a, tt := biliPersonalApp(t, true)
			tt.SetSize(w, 900)
			tt.Frame()
			tt.Frame()
			_, folded := tt.Find(menu)
			if folded != (w == minWinW) {
				t.Fatalf("folded into a menu: %v; texts %q", folded, tt.Texts())
			}
			for _, e := range []struct{ name, shows string }{
				{"关注动态", "新动态 雨夜里的老街小馆"}, {"我的收藏夹", "藏着 雨夜里的老街小馆"},
				{"历史记录", "看过 雨夜里的老街小馆"}, {"个人空间", "主页42"},
			} {
				if folded {
					click(t, tt, menu)
				}
				click(t, tt, e.name)
				waitUntil(t, a, tt, e.name, func() bool { return tt.HasText(e.shows) })
			}
			if tt.HasText("+ 关注") {
				t.Error("the user's own space offers to follow them")
			}
			if folded {
				click(t, tt, menu)
			}
			click(t, tt, "个人空间") // again loads it anew, over no second copy
			if n := len(a.bili.stack); n != 1 {
				t.Errorf("%d pages over the root, want the one space", n)
			}
			a.biliOpenSpace(7, "别人", "")
			waitUntil(t, a, tt, "another's space", func() bool { return tt.HasText("主页7") })
			if !tt.HasText("+ 关注") {
				t.Error("another's space lost 关注")
			}
		})
	}
}

func TestBiliPersonalNavNeedsSignIn2010(t *testing.T) {
	t.Parallel()
	_, tt := biliPersonalApp(t, false)
	for _, w := range []int{1440, minWinW} {
		tt.SetSize(w, 900)
		tt.Frame()
		tt.Frame()
		for _, s := range []string{"关注动态", "我的收藏夹", "个人空间", "动态、收藏、历史和个人空间"} {
			if _, ok := tt.Find(s); ok {
				t.Errorf("%d wide, signed out: %s shows", w, s)
			}
		}
	}
}

// At every width, in both languages, the search field keeps its room and the
// entries stay clear of it.
func TestBiliPersonalNavLeavesSearchRoom2010(t *testing.T) {
	old := uiEnglish.Load()
	t.Cleanup(func() { uiEnglish.Store(old) })
	for _, en := range []bool{false, true} {
		uiEnglish.Store(en)
		a, tt := biliPersonalApp(t, true)
		seen := map[bool]bool{}
		for w := minWinW; w <= 1920; w += 20 {
			tt.SetSize(w, 900)
			for range 4 {
				tt.Frame()
			}
			mid := (float32(w) + a.pageLeft()) / 2
			left, width := fitSearchField(a.topLeftEnd+topGap, a.topRightX-topGap, mid) // as searchField
			button, _ := tt.Find(tl("搜索按钮"))
			entry, folded := tt.Find(tl("动态、收藏、历史和个人空间"))
			if !folded {
				entry, _ = tt.Find(tl("关注动态"))
			}
			seen[folded] = true
			if width < searchMinW || entry.W == 0 || button.X+button.W > entry.X {
				t.Errorf("english %v, %d wide: field %v wide, its button %v, entries %v", en, w, width, button, entry)
			}
			if off := left + width/2 - mid; !folded && (off < -1 || off > 1) {
				t.Errorf("english %v, %d wide: the entries push the field %v off centre", en, w, off)
			}
		}
		if !seen[true] || !seen[false] {
			t.Errorf("english %v: forms seen %v", en, seen)
		}
	}
}
