package core

import (
	"context"
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"douyin/internal/hg"
)

// slowHGAccount answers every request after a second: 12 pages of history.
type slowHGAccount struct{ *fakeHGSyncAccount }

func (a slowHGAccount) CloudFavorites(ctx context.Context) ([]hg.CloudFavorite, error) {
	time.Sleep(time.Second)
	return a.fakeHGSyncAccount.CloudFavorites(ctx)
}

func (a slowHGAccount) CloudHistory(ctx context.Context, bookType, offset, _ int) (hg.CloudHistoryPage, error) {
	select {
	case <-time.After(time.Second):
	case <-ctx.Done():
		return hg.CloudHistoryPage{}, ctx.Err()
	}
	if bookType != hg.BookTypeSeries {
		return hg.CloudHistoryPage{}, nil
	}
	id := strconv.Itoa(7500000 + offset)
	return hg.CloudHistoryPage{
		Items:      []hg.CloudProgress{{Series: hg.Series{ID: id, Title: id}, EpisodeIndex: 1, UpdatedAt: time.Now()}},
		NextOffset: offset + 1, HasMore: offset < 9,
	}, nil
}

// #1790: 追剧 and 最近观看 show what is there within the budget while a long
// account history is still being read, and the read goes on to its end.
func TestHongguoTrackDoesNotWaitForWholeHistory1790(t *testing.T) {
	acct := slowHGAccount{&fakeHGSyncAccount{cloudFavs: []hg.CloudFavorite{{Series: hg.Series{ID: "7300001", Title: "长夜"}}}}}
	acct.signedIn.Store(true)
	swap(t, &newHGService, func(hg.Config) (hg.Service, error) { return &fakeHG{}, nil })
	swap(t, &newHGAccount, func(hg.Service, string) hgAccount { return acct })
	a, err := startCore(t, Config{}).mode(ModeHongguo)
	if err != nil {
		t.Fatal(err)
	}
	h := a.(*hongguoMode)
	if _, err := h.hist.ToggleFavorite(hg.Series{ID: "7300002", Title: "本机"}); err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		cards, _, err := h.trackFavorites(t.Context(), true, "")
		took := time.Since(start)
		t.Logf("我的追剧 took %v", took)
		if err != nil || len(cards) != 2 || took > time.Second+hgCloudHydrateBudget {
			t.Errorf("我的追剧: %d cards in %v, %v", len(cards), took, err)
		}
		time.Sleep(30 * time.Second)
		if got := len(h.hist.Recent()); got != 10 {
			t.Errorf("history read in the background = %d dramas, want 10", got)
		}
		start = time.Now()
		recent, err := h.trackRecent(t.Context(), true, false)
		took = time.Since(start)
		t.Logf("最近观看 took %v", took)
		if err != nil || len(recent) != 10 || took > hgCloudHydrateBudget {
			t.Errorf("最近观看: %d cards in %v, %v", len(recent), took, err)
		}
		time.Sleep(30 * time.Second)
	})
}

// #1819: as the app starts, 最近观看 lists this device's history without
// waiting for the account's, which is there once the read behind it ends.
func TestHongguoRecentAtStartDoesNotWait1819(t *testing.T) {
	acct := slowHGAccount{&fakeHGSyncAccount{}}
	acct.signedIn.Store(true)
	swap(t, &newHGService, func(hg.Config) (hg.Service, error) { return &fakeHG{}, nil })
	swap(t, &newHGAccount, func(hg.Service, string) hgAccount { return acct })
	a, err := startCore(t, Config{}).mode(ModeHongguo)
	if err != nil {
		t.Fatal(err)
	}
	h := a.(*hongguoMode)
	if err := h.hist.RecordProgress(hg.Series{ID: "7300002", Title: "本机"}, hg.Episode{ID: "e1", Index: 1}, time.Second); err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		cards, err := h.trackRecent(t.Context(), true, false)
		if took := time.Since(start); err != nil || len(cards) != 1 || took != 0 {
			t.Errorf("at start: %d cards in %v, %v", len(cards), took, err)
		}
		time.Sleep(30 * time.Second)
		if cards, err = h.trackRecent(t.Context(), true, false); err != nil || len(cards) != 11 {
			t.Errorf("once read: %d cards, %v", len(cards), err)
		}
		time.Sleep(30 * time.Second)
	})
}
