package app

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"douyin/internal/yt"
)

func TestYTHomeSectionDataSeparatesAndMergesLive(t *testing.T) {
	items := []yt.Video{
		{ID: "n1", Title: "normal one"},
		{ID: "s1", Title: "short one", IsShort: true},
		{ID: "l1", Title: "live one", IsLive: true},
		{ID: "sl1", Title: "vertical live", IsShort: true, IsLive: true},
		{ID: "n2", Title: "mix shelf", PlaylistID: "PLx"},
	}
	extraLive := []yt.Video{
		{ID: "l1", Title: "duplicate live", IsLive: true},
		{ID: "l2", Title: "wall live", IsLive: true},
		{ID: "not-live", Title: "recorded clip"},
	}
	normal, shorts, live := ytHomeSectionData(items, extraLive)

	var nIDs, sIDs, lIDs []string
	for _, v := range normal {
		nIDs = append(nIDs, v.ID)
		if v.IsShort || v.IsLive {
			t.Errorf("non-video leaked into normal: %+v", v)
		}
	}
	for _, v := range shorts {
		sIDs = append(sIDs, v.ID)
		if !v.IsShort || v.IsLive {
			t.Errorf("non-short leaked into Shorts: %+v", v)
		}
	}
	for _, v := range live {
		lIDs = append(lIDs, v.ID)
		if !v.IsLive {
			t.Errorf("non-live leaked into live: %+v", v)
		}
	}
	if !slices.Equal(nIDs, []string{"n1", "n2"}) ||
		!slices.Equal(sIDs, []string{"s1"}) ||
		!slices.Equal(lIDs, []string{"l1", "sl1", "l2"}) {
		t.Fatalf("normal=%v shorts=%v live=%v", nIDs, sIDs, lIDs)
	}
}

type homeSectionFake struct {
	yt.Service
	home yt.FeedPage
	live yt.FeedPage
}

func (f *homeSectionFake) Home(context.Context, string) (yt.FeedPage, error) { return f.home, nil }
func (f *homeSectionFake) HomeLiveShelf(context.Context, string) (yt.FeedPage, error) {
	return f.live, nil
}
func (f *homeSectionFake) TopicFeed(context.Context, string, string) (yt.FeedPage, error) {
	return yt.FeedPage{}, nil
}
func (f *homeSectionFake) HasSession() bool           { return true }
func (f *homeSectionFake) CurrentAccount() yt.Account { return yt.Account{Name: "Tester"} }
func (f *homeSectionFake) Account(context.Context) (yt.Account, error) {
	return yt.Account{Name: "Tester"}, nil
}
func (f *homeSectionFake) FillOwners(context.Context, []yt.Video) {}
func (f *homeSectionFake) SetSigning(string, int)                 {}
func (f *homeSectionFake) SetProxy(string) error                  { return nil }

func TestYTHomeViewRendersGroupedSections(t *testing.T) {
	homeItems := []yt.Video{
		{ID: "normal00001", Title: "HomeNormalOne", DurationSec: 600},
		{ID: "short000001", Title: "HomeShortOne", IsShort: true, DurationSec: 25},
		{ID: "honelive001", Title: "HomeLiveOne", IsLive: true},
	}
	for i := 2; i <= 12; i++ {
		homeItems = append(homeItems,
			yt.Video{ID: "normal000" + string(rune('0'+i%10)), Title: "HomeNormal", DurationSec: 300},
		)
	}
	// Give 12 distinct Shorts so the bounded auto-fill stops on page one.
	for i := 2; i <= 12; i++ {
		homeItems = append(homeItems, yt.Video{ID: "short00" + string(rune('0'+i%10)) + string(rune('a'+i%26)), Title: "HomeShort", IsShort: true})
	}
	liveItems := make([]yt.Video, 0, 10)
	for i := 0; i < 10; i++ {
		liveItems = append(liveItems, yt.Video{ID: "walllive00" + string(rune('0'+i)), Title: "LiveWallChannel", IsLive: true})
	}
	fake := &homeSectionFake{
		home: yt.FeedPage{Items: homeItems}, // HasMore false: no extra paging
		live: yt.FeedPage{Items: liveItems},
	}
	dir := t.TempDir()
	a := withRoots(&app{
		pages:        []*page{stub("推荐", 1)},
		posted:       make(chan func(), 64),
		settingsFile: filepath.Join(dir, "settings.json"),
		newYTService: func(yt.Config) yt.Service { return fake },
	})
	t.Cleanup(func() { a.ytClose() })
	tt := newTester(a)
	a.switchMode(modeYouTube)
	tt.Frame()
	waitYTPost(t, a, tt, func() bool {
		return a.yt != nil && a.yt.home.loaded && !a.yt.home.loading &&
			a.yt.homeLive != nil && a.yt.homeLive.loaded && !a.yt.homeLive.loading
	})
	tt.Frame()

	for _, want := range []string{"普通视频", "Shorts", "直播", "HomeNormalOne", "HomeShortOne", "HomeLiveOne", "LiveWallChannel"} {
		if !tt.HasText(want) {
			t.Fatalf("section UI missing %q, texts=%q", want, tt.Texts())
		}
	}
	if tt.HasText("长视频") {
		t.Fatal("old top pill 长视频 still present")
	}

	// 隐藏 Shorts and 隐藏首页直播 take their shelves out, 刷新 loads anew (#1843).
	shotTo(t, tt, "yt-home")
	a.ytSetPrefs(ytPrefs{HideShorts: true, HideLive: true})
	tt.Frame()
	shotTo(t, tt, "yt-home-hidden")
	if tt.HasText("HomeShortOne") || tt.HasText("HomeLiveOne") || !tt.HasText("HomeNormalOne") {
		t.Fatalf("hidden shelves still show: %q", tt.Texts())
	}
	gen := a.yt.home.gen
	if err := tt.Click("刷新"); err != nil {
		t.Fatal(err)
	}
	waitYTPost(t, a, tt, func() bool { return a.yt.home.gen != gen && a.yt.home.loaded && !a.yt.home.loading })

	normal, shorts, live := ytHomeSectionData(a.yt.home.items, a.yt.homeLive.items)
	if len(normal) == 0 || len(shorts) == 0 || len(live) != 11 { // HomeLiveOne + 10 wall live
		t.Fatalf("section counts normal=%d shorts=%d live=%d, want live=11", len(normal), len(shorts), len(live))
	}
	// Top normal section and the bottom normal grid never hold Shorts or live.
	for _, v := range normal {
		if v.IsShort || v.IsLive {
			t.Fatalf("Short/live in normal grid: %+v", v)
		}
	}
}
