package yt

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"testing"
)

// The synced TV account reads the live follows where the web sign-in is kept
// for playback alone.

func TestLiveSubscriptionsOfTVLogin(t *testing.T) {
	c, tr := newSessionTestClient(t)
	tr.login(t, c, "A")
	browse := func(cursor, response string) FeedPage {
		t.Helper()
		type result struct {
			page FeedPage
			err  error
		}
		done := make(chan result, 1)
		go func() { p, err := c.LiveSubscriptions(t.Context(), cursor); done <- result{p, err} }()
		req := tr.next(t, "/youtubei/v1/browse")
		var body map[string]any
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if req.Header.Get("Authorization") != "Bearer access-A" || getPath(body, "context", "client", "clientName") != "TVHTML5" || cursor == "" && body["browseId"] != BrowseSubs || cursor != "" && (body["continuation"] != cursor || body["browseId"] != nil) {
			t.Fatalf("authenticated subscriptions request = %+v", body)
		}
		req.respond(http.StatusOK, response)
		got := <-done
		if got.err != nil {
			t.Fatal(got.err)
		}
		return got.page
	}
	page := browse("", `{"contents":{"tvBrowseRenderer":{"content":{"tvSecondaryNavRenderer":{"sections":[{"tvSecondaryNavSectionRenderer":{"tabs":[
		{"tabRenderer":{"title":"All","content":{"tvSurfaceContentRenderer":{"content":{"sectionListRenderer":{"contents":[
			{"shelfRenderer":{"headerRenderer":{"shelfHeaderRenderer":{"title":"Live now"}},"content":{"horizontalListRenderer":{"items":`+liveTestCards+`}}}},
			{"continuationItemRenderer":{"continuationEndpoint":{"continuationCommand":{"token":"older"}}}}
		],"recommendations":{"videoRenderer":{"videoId":"outside0001","title":"Not subscribed","badges":[{"metadataBadgeRenderer":{"label":"LIVE"}}]}}}}}}}},
		{"tabRenderer":{"title":"KyleX","endpoint":{"browseEndpoint":{"browseId":"FEsubscriptions","params":"igMaChhVQ05zMGFWNWk3VFJ3UXpPeVVzZVNfd3c%3D"}},"thumbnail":{"thumbnails":[{"url":"//avatar.test/sub"}]},"content":{"sectionListRenderer":{"contents":[{"videoRenderer":{"videoId":"outside0002","title":"Other tab","badges":[{"metadataBadgeRenderer":{"label":"LIVE"}}]}}]}}}}
	]}}]}}}},"frameworkUpdates":{"videoRenderer":{"videoId":"outside0003","title":"Mutation","badges":[{"metadataBadgeRenderer":{"label":"LIVE"}}]}}}`)
	var ids []string
	for _, v := range page.Items {
		ids = append(ids, v.ID)
		if !v.IsLive {
			t.Fatalf("nonlive subscription = %+v", v)
		}
	}
	if !slices.Equal(ids, []string{"live0000001", "live0000002"}) || page.Continuation != "older" || !page.HasMore || len(page.Channels) != 1 || page.Channels[0].ID != "UCNs0aV5i7TRwQzOyUseS_ww" {
		t.Fatalf("live subscriptions = %+v", page)
	}
	page = browse("older", `{"onResponseReceivedActions":[{"appendContinuationItemsAction":{"continuationItems":[{"richItemRenderer":{"content":{"videoRenderer":{"videoId":"live0000003","title":"Final live","badges":[{"metadataBadgeRenderer":{"label":"LIVE"}}]}}}}]}}],"frameworkUpdates":{"nextContinuationData":{"continuation":"wrong"}}}`)
	if len(page.Items) != 1 || page.Items[0].ID != "live0000003" || page.HasMore {
		t.Fatalf("continuation = %+v", page)
	}
}

func TestLiveSubscriptionBatchOfTVLogin(t *testing.T) {
	c, tr := newSessionTestClient(t)
	tr.login(t, c, "A")
	b := NewLiveSubscriptionBatch(c)
	b.remaining = 3
	done := make(chan error, 1)
	go func() { _, err := b.Next(t.Context(), ""); done <- err }()
	tr.next(t, "/youtubei/v1/browse").respond(http.StatusOK, `{"contents":{"sectionListRenderer":{"contents":[`+subscriptionTestShelf(subscriptionTestCard("live0000001", true), "shelf")+`,{"continuationItemRenderer":{"continuationEndpoint":{"continuationCommand":{"token":"next"}}}}]}}}`)
	tr.next(t, "/youtubei/v1/browse").respond(http.StatusOK, `{"continuationContents":{"horizontalListContinuation":{"items":[]}}}`)
	if err := <-done; err != nil || b.remaining != 1 {
		t.Fatalf("feed and shelf must share the budget: %v remaining=%d", err, b.remaining)
	}
	go func() { _, err := b.Next(t.Context(), "next"); done <- err }()
	tr.next(t, "/youtubei/v1/browse").respond(http.StatusOK, `{"contents":{"sectionListRenderer":{"contents":[`+subscriptionTestShelf(subscriptionTestCard("live0000002", true), "shelf2")+`]}}}`)
	if err := <-done; !errors.Is(err, ErrLiveSubscriptionsLimit) {
		t.Fatalf("nested page exceeded shared budget: %v", err)
	}
	tr.login(t, c, "B")
	if _, err := b.Next(t.Context(), "later"); !errors.Is(err, ErrNeedLogin) || b.Current() {
		t.Fatalf("stale batch survived saved-account switch: %v", err)
	}
}
