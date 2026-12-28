package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func readSavedFeedView(t *testing.T, file string) (string, string) {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("read %s: %v", file, err)
	}
	var got struct {
		FeedView      string `json:"feedView"`
		FeedCardRatio string `json:"feedCardRatio"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("unmarshal %s: %v", file, err)
	}
	return got.FeedView, got.FeedCardRatio
}

// #1256: restarting and restoring a multi-tab session must keep Douyin's
// 推荐多视频网格 view and card ratio, and must not overwrite feedView in
// settings.json regardless of whether Douyin is the active or sleeping tab.
func TestFeedGridPreservedOnBrowserSessionRestore1256(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		activate  appMode
		wantRatio string
		wantShape coverShape
	}{
		{name: "active Douyin tab", activate: modeDouyin, wantRatio: "16:9", wantShape: liveCovers},
		{name: "sleeping Douyin tab behind Bili", activate: modeBili, wantRatio: "16:9", wantShape: liveCovers},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			file := filepath.Join(t.TempDir(), "settings.json")

			first, _, _ := newTestBrowserApp()
			first.loadSettings(file)
			first.setBrowserMode(true)
			first.launchPage = "feed"
			first.setFeedCardRatio(tc.wantRatio)
			first.setFeedGrid(true)
			dyTab := first.browser.tabs[0]
			biliTab := first.openModeBrowserTab(modeBili, false)
			if tc.activate == modeDouyin {
				first.activateBrowserTab(dyTab.id)
			} else {
				first.activateBrowserTab(biliTab.id)
			}
			flushTestSettings(t, first)

			if view, ratio := readSavedFeedView(t, file); view != "grid" || ratio != tc.wantRatio {
				t.Fatalf("saved before restart: feedView=%q ratio=%q, want grid / %q", view, ratio, tc.wantRatio)
			}

			// Cold restart: loadSettings stashes pendingRestore, then WhenReady restores tabs.
			second, _, _ := newTestBrowserApp()
			second.loadSettings(file)
			second.browserMaybeRestoreOnReady()

			if !second.feedGrid() {
				t.Fatal("feedGrid() reset to false after browser session restore")
			}
			if tc.activate == modeDouyin {
				if second.feed == nil || !second.feed.grid || second.feed.covers != tc.wantShape {
					t.Fatalf("restored active Douyin feed: feed=%v grid=%v covers=%v, want grid=true covers=%v",
						second.feed != nil, second.feed != nil && second.feed.grid, second.feed.covers, tc.wantShape)
				}
			}

			// A subsequent settings save must not wipe feedView on disk.
			flushTestSettings(t, second)
			if view, ratio := readSavedFeedView(t, file); view != "grid" || ratio != tc.wantRatio {
				t.Fatalf("saved after restore: feedView=%q ratio=%q, want grid / %q", view, ratio, tc.wantRatio)
			}

			// If Douyin was sleeping in the background, waking it must mount feed in grid mode.
			if tc.activate != modeDouyin {
				var restoredDy *browserTab
				for _, tab := range second.browser.tabs {
					if tab != nil && tab.mode == modeDouyin {
						restoredDy = tab
						break
					}
				}
				if restoredDy == nil {
					t.Fatal("missing restored background Douyin tab")
				}
				second.activateBrowserTab(restoredDy.id)
				if !second.feedGrid() || second.feed == nil || !second.feed.grid || second.feed.covers != tc.wantShape {
					t.Fatalf("woken Douyin feed: feedGrid=%v grid=%v covers=%v, want true / true / %v",
						second.feedGrid(), second.feed != nil && second.feed.grid, second.feed.covers, tc.wantShape)
				}
				flushTestSettings(t, second)
				if view, ratio := readSavedFeedView(t, file); view != "grid" || ratio != tc.wantRatio {
					t.Fatalf("saved after waking Douyin tab: feedView=%q ratio=%q, want grid / %q", view, ratio, tc.wantRatio)
				}
			}
		})
	}
}

// #1256: opening a new Douyin tab or duplicating a Douyin tab in multi-tab mode
// must inherit the saved 推荐多视频网格 view and card ratio instead of resetting
// to single-video stream and clobbering settings.json.
func TestFeedGridAppliedToNewAndDuplicatedDouyinTabs1256(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")

	a, _, _ := newTestBrowserApp()
	a.loadSettings(file)
	a.setBrowserMode(true)
	a.setFeedCardRatio("4:3")
	a.setFeedGrid(true)
	flushTestSettings(t, a)

	newDy := a.openModeBrowserTab(modeDouyin, false)
	if newDy == nil || newDy.short == nil || newDy.short.feed == nil {
		t.Fatal("new Douyin tab missing shortTabSession feed")
	}
	if !a.feedGrid() || !a.feed.grid || a.feed.covers != landscapeCovers {
		t.Fatalf("new Douyin tab: feedGrid=%v grid=%v covers=%v, want true / true / %v",
			a.feedGrid(), a.feed.grid, a.feed.covers, landscapeCovers)
	}
	flushTestSettings(t, a)
	if view, ratio := readSavedFeedView(t, file); view != "grid" || ratio != "4:3" {
		t.Fatalf("saved after opening new Douyin tab: feedView=%q ratio=%q, want grid / 4:3", view, ratio)
	}

	dup := a.duplicateBrowserTab(newDy.id)
	if dup == nil || dup.short == nil || dup.short.feed == nil {
		t.Fatal("duplicated Douyin tab missing shortTabSession feed")
	}
	if !a.feedGrid() || !dup.short.feed.grid || dup.short.feed.covers != landscapeCovers {
		t.Fatalf("duplicated Douyin tab: feedGrid=%v grid=%v covers=%v, want true / true / %v",
			a.feedGrid(), dup.short.feed.grid, dup.short.feed.covers, landscapeCovers)
	}
}

// #1256: toggling 推荐页视图 or 推荐网格卡片比例 at runtime must propagate to all
// open Douyin tabs (active and background) so switching tabs never reverts the view.
func TestFeedGridAndRatioSyncAcrossOpenDouyinTabs1256(t *testing.T) {
	t.Parallel()
	a, _, _ := newTestBrowserApp()
	a.setBrowserMode(true)
	dy1 := a.browser.tabs[0]
	dy2 := a.openModeBrowserTab(modeDouyin, false)
	biliTab := a.openModeBrowserTab(modeBili, false)

	// Toggle on while a non-Douyin tab is active (as when changing Douyin settings from another tab).
	a.activateBrowserTab(biliTab.id)
	a.setFeedCardRatio("16:9")
	a.setFeedGrid(true)
	if !a.feedGrid() {
		t.Fatal("feedGrid() should be true while on Bilibili tab")
	}
	for i, tab := range []*browserTab{dy1, dy2} {
		if tab.short == nil || tab.short.feed == nil || !tab.short.feed.grid || tab.short.feed.covers != liveCovers {
			t.Fatalf("background Douyin tab %d not synced on enable: feed=%v", i, tab.short)
		}
	}

	// Switching between Douyin tabs keeps grid enabled; changing ratio updates all open Douyin tabs.
	a.activateBrowserTab(dy1.id)
	a.setFeedCardRatio("4:3")
	if dy1.short.feed.covers != landscapeCovers || dy2.short.feed.covers != landscapeCovers {
		t.Fatalf("ratio not synced across Douyin tabs: dy1=%v dy2=%v, want %v",
			dy1.short.feed.covers, dy2.short.feed.covers, landscapeCovers)
	}

	// Toggling off disables grid on all open Douyin tabs and on newly opened ones.
	a.setFeedGrid(false)
	if a.feedGrid() || dy1.short.feed.grid || dy2.short.feed.grid {
		t.Fatalf("after disabling grid: feedGrid=%v dy1=%v dy2=%v", a.feedGrid(), dy1.short.feed.grid, dy2.short.feed.grid)
	}
	dy3 := a.openModeBrowserTab(modeDouyin, false)
	if dy3.short.feed.grid {
		t.Fatal("newly opened Douyin tab after disabling grid should start in stream view")
	}
}
