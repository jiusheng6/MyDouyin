package core

import (
	"slices"
	"testing"

	"douyin/internal/companion"
	"douyin/internal/hg"
	"douyin/internal/hub"
)

// #1679: a drama deleted from 最近观看 on the computer goes from the phone at
// the next 客厅伴侣 sync instead of coming back from it, one deleted on the
// phone goes from the computer, and one watched since the deletion stays.
func TestDeletedDramasStayDeletedOverACompanionSync(t *testing.T) {
	swap(t, &newHGService, func(hg.Config) (hg.Service, error) { return &fakeHGMultiSeasonService{}, nil })
	desk, err := hub.OpenLog("")
	if err != nil {
		t.Fatal(err)
	}
	srv := companion.NewServer(companion.ServerConfig{Port: companionPort(t), StateDir: t.TempDir(), Name: "PC"}, companion.Handlers{History: desk})
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	c := startCore(t, Config{DeviceID: "phone", DeviceName: "手机"})
	code, _ := srv.NewCode()
	if _, err := c.comp.client.Pair(t.Context(), "127.0.0.1", srv.Port(), code); err != nil {
		t.Fatal(err)
	}
	watch := func(id string, sec int) {
		card := MediaCard{Source: ModeHongguo, ID: id, Title: id}
		call(t, c, "POST", "/api/v1/play/progress", ProgressReport{Card: card, SessionID: "s", EpisodeID: id + "-1", PositionSec: sec, DurationSec: 90}, nil)
	}
	syncs := func(when string, want ...string) {
		t.Helper()
		for range 2 { // and the deleted ones stay gone
			if _, err := c.comp.syncHistory(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		var onDesk, recent []string
		for _, it := range desk.Recent(0) {
			onDesk = append(onDesk, it.ID)
		}
		var page FeedPage
		call(t, c, "GET", "/api/v1/modes/hongguo/feed?channel=track&filter=track%3Drecent", nil, &page)
		for _, card := range page.Items {
			recent = append(recent, card.ID)
		}
		slices.Sort(onDesk)
		slices.Sort(recent)
		if !slices.Equal(onDesk, want) || !slices.Equal(recent, want) {
			t.Fatalf("%s: computer has %q, the phone's 最近观看 %q, want %q", when, onDesk, recent, want)
		}
	}
	watch("a", 20)
	watch("b", 20)
	watch("c", 20)
	syncs("watched on the phone", "a", "b", "c")
	desk.Forget(hub.Hongguo, "a")
	syncs("a deleted on the computer", "b", "c")
	call(t, c, "DELETE", "/api/v1/hub/history?source=hongguo&id=b", nil, nil)
	syncs("b deleted on the phone", "c")
	desk.Forget(hub.Hongguo, "c")
	watch("c", 40)
	syncs("c watched again on the phone", "c")
}
