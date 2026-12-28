package hub

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func TestBookmarksToggleEnrichAndPersist(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "hub.json")
	l, err := OpenLog(path)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	now := base
	l.now = func() time.Time { return now }

	// Seed watch history with cover/title/progress so bookmarking a minimal item enriches it.
	l.Record(Item{
		Source:      Source("radio"),
		ID:          "bbc-world",
		Title:       "BBC World Service",
		Author:      "UK · News",
		Cover:       "https://img.example/bbc.png",
		ContentKind: "radio",
		Live:        true,
	})
	l.Record(Item{
		Source:   TVBox,
		ID:       "site1::vod42",
		Episode:  3,
		Title:    "三体",
		Author:   "主站 · 第3集",
		Cover:    "https://img.example/3body.jpg",
		Duration: 45 * time.Minute,
		Progress: 12 * time.Minute,
	})

	now = base.Add(time.Minute)
	if !l.ToggleBookmark(Item{Source: Source("radio"), ID: "bbc-world"}) {
		t.Fatal("expected ToggleBookmark(radio) to add bookmark")
	}
	now = base.Add(2 * time.Minute)
	if !l.ToggleBookmark(Item{Source: TVBox, ID: "site1::vod42"}) {
		t.Fatal("expected ToggleBookmark(tvbox) to add bookmark")
	}

	if !l.IsBookmarked(Source("radio"), "bbc-world") || !l.IsBookmarked(TVBox, "site1::vod42") {
		t.Fatal("expected both items to be bookmarked")
	}
	if l.BookmarkCount() != 2 {
		t.Fatalf("BookmarkCount = %d, want 2", l.BookmarkCount())
	}

	got := l.Bookmarks()
	if len(got) != 2 {
		t.Fatalf("Bookmarks len = %d, want 2", len(got))
	}
	// Newest SavedAt first.
	if got[0].Source != TVBox || got[0].ID != "site1::vod42" || got[0].Title != "三体" || got[0].Cover != "https://img.example/3body.jpg" || got[0].Progress != 12*time.Minute {
		t.Fatalf("newest bookmark = %+v, want enriched TVBox item", got[0])
	}
	if got[1].Source != Source("radio") || got[1].ID != "bbc-world" || got[1].Title != "BBC World Service" || !got[1].Live || got[1].ContentKind != "radio" {
		t.Fatalf("older bookmark = %+v, want enriched radio live item", got[1])
	}

	if err := l.Flush(); err != nil {
		t.Fatal(err)
	}

	reloaded, err := OpenLog(path)
	if err != nil {
		t.Fatal(err)
	}
	reGot := reloaded.Bookmarks()
	if len(reGot) != 2 || reGot[0].ID != "site1::vod42" || reGot[1].ID != "bbc-world" || !reGot[1].Live {
		t.Fatalf("reloaded bookmarks = %+v", reGot)
	}

	// Toggle again removes the bookmark and persists.
	if reloaded.ToggleBookmark(Item{Source: Source("radio"), ID: "bbc-world"}) {
		t.Fatal("second ToggleBookmark should remove bookmark")
	}
	if reloaded.IsBookmarked(Source("radio"), "bbc-world") || reloaded.BookmarkCount() != 1 {
		t.Fatalf("radio bookmark not removed: count=%d", reloaded.BookmarkCount())
	}
	if err := reloaded.Flush(); err != nil {
		t.Fatal(err)
	}

	reloaded2, err := OpenLog(path)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded2.IsBookmarked(Source("radio"), "bbc-world") || !reloaded2.IsBookmarked(TVBox, "site1::vod42") || reloaded2.BookmarkCount() != 1 {
		t.Fatalf("after removal reload: %+v", reloaded2.Bookmarks())
	}
}

func TestBookmarksImmuneToClearEvictionAndIncognito(t *testing.T) {
	t.Parallel()
	l, err := OpenLog("")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	l.now = func() time.Time { return now }

	// Bookmark one item before flooding watch history past maxWatched.
	radio := Item{Source: Source("radio"), ID: "nhk-fm", Title: "NHK FM", Live: true}
	l.SaveBookmark(radio)
	l.Record(radio)

	for i := range maxWatched + 50 {
		now = now.Add(time.Second)
		l.Record(Item{Source: Douyin, ID: fmt.Sprintf("v-%d", i), Title: fmt.Sprintf("Video %d", i)})
	}
	if _, inHist := l.Get(Source("radio"), "nhk-fm"); inHist {
		t.Fatal("expected watch history entry to be evicted after exceeding maxWatched")
	}
	if !l.IsBookmarked(Source("radio"), "nhk-fm") {
		t.Fatal("bookmark must survive watch-history eviction")
	}

	// Clearing one source or all watch history must not delete bookmarks.
	l.Clear(Source("radio"))
	l.Clear("")
	l.Forget(Source("radio"), "nhk-fm")
	if !l.IsBookmarked(Source("radio"), "nhk-fm") || l.BookmarkCount() != 1 {
		t.Fatalf("bookmark deleted by watch-history clear/forget: %+v", l.Bookmarks())
	}

	// Incognito mode (SetPaused) hides watch history, but must not block or hide bookmarks.
	l.SetPaused(true)
	if len(l.Recent(0)) != 0 {
		t.Fatal("expected watch history to hide during incognito")
	}
	if len(l.Bookmarks()) != 1 {
		t.Fatalf("expected existing bookmark visible during incognito, got %d", len(l.Bookmarks()))
	}
	now = now.Add(time.Minute)
	if !l.ToggleBookmark(Item{Source: Source("xhs"), ID: "note-99", Title: "离线收藏测试", ContentKind: "gallery"}) {
		t.Fatal("expected ToggleBookmark to succeed during incognito")
	}
	if !l.IsBookmarked(Source("xhs"), "note-99") || l.BookmarkCount() != 2 {
		t.Fatalf("incognito bookmark not saved: %+v", l.Bookmarks())
	}
	if !l.RemoveBookmark(Source("xhs"), "note-99") || l.BookmarkCount() != 1 {
		t.Fatalf("incognito RemoveBookmark failed: %+v", l.Bookmarks())
	}
}
