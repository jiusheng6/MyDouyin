package core

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"douyin/internal/hg"
)

// hgHalfReservations answers 已上线 and, until upcomingErr is cleared, not 待上线.
type hgHalfReservations struct {
	fakeHGSyncAccount
	upcomingErr error
}

func (a *hgHalfReservations) CloudReservations(ctx context.Context, online bool) ([]hg.CloudReservation, error) {
	if !online && a.upcomingErr != nil {
		return nil, a.upcomingErr
	}
	return a.fakeHGSyncAccount.CloudReservations(ctx, online)
}

// The TV drops the reservations missing from the list (#1942), so half a list
// is an error there, while 我的预约 still shows the half it has.
func TestHongguoReservationListIsWholeOrAnError(t *testing.T) {
	acct := &hgHalfReservations{upcomingErr: errors.New("网络超时")}
	acct.resvOnline = []hg.CloudReservation{{ItemID: "9001", Series: hg.Series{ID: "7001", Title: "霜华记 第二季", ReleaseStatus: hg.ReleaseReleased}, Playable: true, Online: true}}
	acct.resvUpcoming = []hg.CloudReservation{{ItemID: "9002", Series: hg.Series{ID: "reservation:9002", Title: "待播剧", ReleaseStatus: hg.ReleaseUpcoming}, PublishText: "预计1月8日上线"}}
	swap(t, &newHGService, func(hg.Config) (hg.Service, error) { return &fakeHG{}, nil })
	swap(t, &newHGAccount, func(hg.Service, string) hgAccount { return acct })
	c := startCore(t, Config{})
	const path = "/api/v1/hongguo/reservations"

	if code := call(t, c, "GET", path, nil, nil); code != http.StatusUnauthorized {
		t.Fatalf("signed out = HTTP %d", code)
	}
	acct.signedIn.Store(true)
	if code := call(t, c, "GET", path, nil, nil); code < 400 {
		t.Fatalf("half a list = HTTP %d, want an error", code)
	}
	var tab FeedPage
	if code := call(t, c, "GET", "/api/v1/modes/hongguo/feed?channel=track&filter=track%3Dreservations", nil, &tab); code != http.StatusOK || len(tab.Items) != 1 {
		t.Fatalf("我的预约 = HTTP %d, %+v", code, tab.Items)
	}
	acct.upcomingErr = nil
	var page FeedPage
	if code := call(t, c, "GET", path, nil, &page); code != http.StatusOK || len(page.Items) != 2 {
		t.Fatalf("list = HTTP %d, %+v", code, page.Items)
	}
	if out, next := page.Items[0], page.Items[1]; out.ID != "7001" || out.Extra["reservationOnline"] != true || next.Subtitle != "预计1月8日上线" || next.Extra["subscribeItemId"] != "9002" {
		t.Fatalf("list = %+v", page.Items)
	}
}
