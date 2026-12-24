package yt

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSubscriptionsHydratesAvatarsFromSubChannelsAndPersistsCache(t *testing.T) {
	// TVHTML5 subscriptions page: tab strip carries Tradeify TV & Brooks Trading Course
	// avatars while tileRenderer video cards have no avatar field of their own.
	page := `{"contents":{"tvBrowseRenderer":{"content":{"tvSecondaryNavRenderer":{"sections":[{"tvSecondaryNavSectionRenderer":{"tabs":[
		{"tabRenderer":{"title":"全部","endpoint":{"browseEndpoint":{"browseId":"FEsubscriptions"}},"content":{"tvSurfaceContentRenderer":{"content":{"sectionListRenderer":{"contents":[
			{"shelfRenderer":{"content":{"horizontalListRenderer":{"items":[
				{"tileRenderer":{"contentType":"TILE_CONTENT_TYPE_VIDEO","contentId":"vidtrade001","onSelectCommand":{"watchEndpoint":{"videoId":"vidtrade001"}},"metadata":{"tileMetadataRenderer":{"title":{"simpleText":"NEW YORK SESSION LIVE"},"lines":[{"lineRenderer":{"items":[{"lineItemRenderer":{"text":{"simpleText":"Tradeify TV"}}}]}}]}}}},
				{"tileRenderer":{"contentType":"TILE_CONTENT_TYPE_VIDEO","contentId":"vidbrook002","onSelectCommand":{"watchEndpoint":{"videoId":"vidbrook002"}},"metadata":{"tileMetadataRenderer":{"title":{"simpleText":"Bitcoin Bear Climax"},"lines":[{"lineRenderer":{"items":[{"lineItemRenderer":{"text":{"simpleText":"brooks trading course"}}}]}}]}}}}
			]}}}}
		]}}}}}},
		{"tabRenderer":{"title":"Tradeify TV","endpoint":{"browseEndpoint":{"browseId":"FEsubscriptions","params":"igMaChhVQ05zMGFWNWk3VFJ3UXpPeVVzZVNfd3c%3D"}},"thumbnail":{"thumbnails":[{"url":"//yt3.googleusercontent.com/tradeify=s88","width":88}]}}},
		{"tabRenderer":{"title":"Brooks Trading Course","endpoint":{"browseEndpoint":{"browseId":"FEsubscriptions","params":"igMaChhVQ1hYWFhYWFhYWFhYWFhYWFhYWFhYWFg%3D"}},"thumbnail":{"thumbnails":[{"url":"https://yt3.googleusercontent.com/brooks=s88","width":88}]}}}
	]}}]}}}}}`

	var nextCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/youtubei/v1/browse":
			_, _ = io.WriteString(w, page)
		case "/youtubei/v1/next":
			nextCalls.Add(1)
			_, _ = io.WriteString(w, `{}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	c := New(Config{ProfileDir: dir, HTTPClient: srv.Client(), BaseURL: srv.URL})
	c.session.OAuth = &oauthToken{AccessToken: "test", ExpiresAt: time.Now().Add(time.Hour)}

	got, err := c.Subscriptions(context.Background(), "")
	if err != nil {
		t.Fatalf("Subscriptions: %v", err)
	}
	if len(got.Items) != 2 {
		t.Fatalf("len(items) = %d, want 2", len(got.Items))
	}
	if got.Items[0].AuthorAvatar != "https://yt3.googleusercontent.com/tradeify=s88" {
		t.Fatalf("item[0] avatar = %q, want tradeify avatar", got.Items[0].AuthorAvatar)
	}
	if got.Items[0].ChannelID != "UCNs0aV5i7TRwQzOyUseS_ww" {
		t.Fatalf("item[0] channelID = %q, want UCNs0aV5i7TRwQzOyUseS_ww", got.Items[0].ChannelID)
	}
	if got.Items[1].AuthorAvatar != "https://yt3.googleusercontent.com/brooks=s88" {
		t.Fatalf("item[1] case-insensitive avatar = %q, want brooks avatar", got.Items[1].AuthorAvatar)
	}
	if nextCalls.Load() != 0 {
		t.Fatalf("expected 0 extra /next calls when sub channels supply all avatars, got %d", nextCalls.Load())
	}

	// Reload on a fresh Client pointing at the same ProfileDir: persisted avatars must survive restarts.
	c2 := New(Config{ProfileDir: dir, HTTPClient: srv.Client(), BaseURL: srv.URL})
	if o, ok := c2.lookupAvatar("", "TRADEIFY TV"); !ok || o.avatar != "https://yt3.googleusercontent.com/tradeify=s88" {
		t.Fatalf("persisted avatar cache miss after restart: ok=%v owner=%+v", ok, o)
	}
}

func TestHomeHydratesUncachedAvatarsConcurrentlyAndDeduplicatesByAuthor(t *testing.T) {
	homeDoc := `{"contents":{"tvBrowseRenderer":{"content":{"tvSurfaceContentRenderer":{"content":{"sectionListRenderer":{"contents":[{"shelfRenderer":{"content":{"horizontalListRenderer":{"items":[
		{"tileRenderer":{"contentType":"TILE_CONTENT_TYPE_VIDEO","contentId":"aaaaaaaaaa1","onSelectCommand":{"watchEndpoint":{"videoId":"aaaaaaaaaa1"}},"metadata":{"tileMetadataRenderer":{"title":{"simpleText":"Vid 1"},"lines":[{"lineRenderer":{"items":[{"lineItemRenderer":{"text":{"simpleText":"Alpha Channel"}}}]}}]}}}},
		{"tileRenderer":{"contentType":"TILE_CONTENT_TYPE_VIDEO","contentId":"aaaaaaaaaa2","onSelectCommand":{"watchEndpoint":{"videoId":"aaaaaaaaaa2"}},"metadata":{"tileMetadataRenderer":{"title":{"simpleText":"Vid 2"},"lines":[{"lineRenderer":{"items":[{"lineItemRenderer":{"text":{"simpleText":"Alpha Channel"}}}]}}]}}}},
		{"tileRenderer":{"contentType":"TILE_CONTENT_TYPE_VIDEO","contentId":"bbbbbbbbbb3","onSelectCommand":{"watchEndpoint":{"videoId":"bbbbbbbbbb3"}},"metadata":{"tileMetadataRenderer":{"title":{"simpleText":"Vid 3"},"lines":[{"lineRenderer":{"items":[{"lineItemRenderer":{"text":{"simpleText":"Beta Channel"}}}]}}]}}}},
		{"tileRenderer":{"contentType":"TILE_CONTENT_TYPE_VIDEO","contentId":"aaaaaaaaaa4","onSelectCommand":{"watchEndpoint":{"videoId":"aaaaaaaaaa4"}},"metadata":{"tileMetadataRenderer":{"title":{"simpleText":"Vid 4"},"lines":[{"lineRenderer":{"items":[{"lineItemRenderer":{"text":{"simpleText":"Alpha Channel"}}}]}}]}}}},
		{"tileRenderer":{"contentType":"TILE_CONTENT_TYPE_VIDEO","contentId":"bbbbbbbbbb5","onSelectCommand":{"watchEndpoint":{"videoId":"bbbbbbbbbb5"}},"metadata":{"tileMetadataRenderer":{"title":{"simpleText":"Vid 5"},"lines":[{"lineRenderer":{"items":[{"lineItemRenderer":{"text":{"simpleText":"Beta Channel"}}}]}}]}}}},
		{"tileRenderer":{"contentType":"TILE_CONTENT_TYPE_VIDEO","contentId":"aaaaaaaaaa6","onSelectCommand":{"watchEndpoint":{"videoId":"aaaaaaaaaa6"}},"metadata":{"tileMetadataRenderer":{"title":{"simpleText":"Vid 6"},"lines":[{"lineRenderer":{"items":[{"lineItemRenderer":{"text":{"simpleText":"Alpha Channel"}}}]}}]}}}}
	]}}}}],"continuations":[{"nextContinuationData":{"continuation":"page2"}}]}}}}}}}`

	var browseCalls atomic.Int32
	var nextCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/youtubei/v1/browse":
			browseCalls.Add(1)
			_, _ = io.WriteString(w, homeDoc)
		case "/youtubei/v1/next":
			nextCalls.Add(1)
			var body struct {
				VideoID string `json:"videoId"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if strings.HasPrefix(body.VideoID, "a") {
				_, _ = io.WriteString(w, `{"contents":{"twoColumnWatchNextResults":{"results":{"results":{"contents":[{"videoSecondaryInfoRenderer":{"owner":{"videoOwnerRenderer":{"title":{"simpleText":"Alpha Channel"},"thumbnail":{"thumbnails":[{"url":"https://yt3.ggpht.com/alpha=s88","width":88}]},"navigationEndpoint":{"browseEndpoint":{"browseId":"UCalpha0000000000000001"}}}}}}]}}}}}`)
			} else {
				_, _ = io.WriteString(w, `{"contents":{"twoColumnWatchNextResults":{"results":{"results":{"contents":[{"videoSecondaryInfoRenderer":{"owner":{"videoOwnerRenderer":{"title":{"simpleText":"Beta Channel"},"thumbnail":{"thumbnails":[{"url":"https://yt3.ggpht.com/beta=s88","width":88}]},"navigationEndpoint":{"browseEndpoint":{"browseId":"UCbeta00000000000000002"}}}}}}]}}}}}`)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := New(Config{ProfileDir: t.TempDir(), HTTPClient: srv.Client(), BaseURL: srv.URL})
	c.session.OAuth = &oauthToken{AccessToken: "test", ExpiresAt: time.Now().Add(time.Hour)}

	page, err := c.Home(context.Background(), "")
	if err != nil {
		t.Fatalf("Home: %v", err)
	}
	// Initial load with >= 6 cards must return after 1 browse call without chaining serial pages.
	if browseCalls.Load() != 1 {
		t.Fatalf("browseCalls = %d, want 1 on initial Home with 6 items", browseCalls.Load())
	}
	// 6 videos across 2 unique authors -> only 2 deduplicated /next avatar lookups!
	if nextCalls.Load() != 2 {
		t.Fatalf("nextCalls = %d, want 2 deduplicated owner lookups", nextCalls.Load())
	}
	for i, v := range page.Items {
		if v.AuthorAvatar == "" {
			t.Fatalf("item[%d] (%s) missing AuthorAvatar", i, v.Title)
		}
		if v.Author == "Alpha Channel" && v.AuthorAvatar != "https://yt3.ggpht.com/alpha=s88" {
			t.Fatalf("item[%d] avatar = %q, want alpha", i, v.AuthorAvatar)
		}
		if v.Author == "Beta Channel" && v.AuthorAvatar != "https://yt3.ggpht.com/beta=s88" {
			t.Fatalf("item[%d] avatar = %q, want beta", i, v.AuthorAvatar)
		}
	}
}

func TestTileRendererExtractsInlineAvatarWhenPresent(t *testing.T) {
	raw := map[string]any{
		"contentType": "TILE_CONTENT_TYPE_VIDEO",
		"contentId":   "M7lc1UVf-VE",
		"onSelectCommand": map[string]any{
			"watchEndpoint": map[string]any{"videoId": "M7lc1UVf-VE"},
		},
		"header": map[string]any{
			"tileHeaderRenderer": map[string]any{
				"thumbnail": map[string]any{
					"thumbnails": []any{map[string]any{"url": "https://i.ytimg.com/vi/M7lc1UVf-VE/hqdefault.jpg", "width": 480}},
				},
				"channelThumbnail": map[string]any{
					"thumbnails": []any{map[string]any{"url": "https://yt3.ggpht.com/inline=s88", "width": 88}},
				},
			},
		},
		"metadata": map[string]any{
			"tileMetadataRenderer": map[string]any{
				"title": map[string]any{"simpleText": "Inline Avatar Video"},
			},
		},
	}
	v, ok := parseTileRenderer(raw)
	if !ok {
		t.Fatal("parseTileRenderer returned false")
	}
	if v.AuthorAvatar != "https://yt3.ggpht.com/inline=s88" {
		t.Fatalf("AuthorAvatar = %q, want inline avatar", v.AuthorAvatar)
	}
}

func TestYouTubeClientTransportConnectionPoolTuned(t *testing.T) {
	c := New(Config{ProfileDir: t.TempDir()})
	tr, ok := c.http.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("transport type = %T, want *http.Transport", c.http.Transport)
	}
	if tr.MaxIdleConns < 128 || tr.MaxIdleConnsPerHost < 32 || tr.IdleConnTimeout < 90*time.Second {
		t.Fatalf("transport pool under-provisioned: MaxIdleConns=%d MaxIdleConnsPerHost=%d IdleConnTimeout=%v",
			tr.MaxIdleConns, tr.MaxIdleConnsPerHost, tr.IdleConnTimeout)
	}
}
