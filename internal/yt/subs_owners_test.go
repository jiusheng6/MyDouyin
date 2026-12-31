package yt

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 订阅's cards as YouTube sent them on 2026-12-30: a 联合创作 names its channels
// in the list its avatars open, the uploader's first, and a Short names none.
func TestSubscriptionCardsGetTheirChannel(t *testing.T) {
	const own, guest = "UC7py2S6eqa0tOsYow-ttUHw", "UCWmObOnxJWSPSML-ClZ-ziI"
	channel := func(id, name string) string {
		return `{"listItemViewModel":{"title":{"content":"` + name + `"},"leadingAccessory":{"avatarViewModel":{"image":{"sources":[{"url":"https://yt3/` + name + `"}]}}},
			"rendererContext":{"commandContext":{"onTap":{"innertubeCommand":{"browseEndpoint":{"browseId":"` + id + `"}}}}}}}`
	}
	var doc any
	if err := json.Unmarshal([]byte(`[{"lockupViewModel":{"contentType":"LOCKUP_CONTENT_TYPE_VIDEO","contentId":"collab00001","metadata":{"lockupMetadataViewModel":{"title":{"content":"Together"},
		"image":{"avatarStackViewModel":{"rendererContext":{"commandContext":{"onTap":{"innertubeCommand":{"showDialogCommand":{"listItems":[`+channel(own, "Tradeify TV")+`,`+channel(guest, "Tanja Trades")+`]}}}}}}},
		"metadata":{"contentMetadataViewModel":{"metadataRows":[{"metadataParts":[{"text":{"content":"Tradeify TV和Tanja Trades"}}]},{"metadataParts":[{"text":{"content":"3.6万次观看"}},{"text":{"content":"2周前"}}]}]}}}}}},
		{"shortsLockupViewModel":{"onTap":{"innertubeCommand":{"reelWatchEndpoint":{"videoId":"short000001"}}},"overlayMetadata":{"primaryText":{"content":"A Loss Is a Loss"}}}}]`), &doc); err != nil {
		t.Fatal(err)
	}
	items, _ := collectVideosAndContinuation(doc)
	if len(items) != 2 {
		t.Fatalf("items: %+v", items)
	}
	if v := items[0]; v.ChannelID != own || v.Author != "Tradeify TV" || v.AuthorAvatar != "https://yt3/Tradeify TV" || v.ViewText != "3.6万次观看" || v.PublishText != "2周前" {
		t.Errorf("联合创作: %+v", v)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/oembed" || !strings.HasSuffix(r.URL.Query().Get("url"), "/shorts/short000001") {
			t.Errorf("asked for %s", r.URL)
		}
		_, _ = w.Write([]byte(`{"author_name":"Tradeify TV"}`))
	}))
	defer srv.Close()
	c := New(Config{ProfileDir: t.TempDir(), PureWeb: true, BaseURL: srv.URL})
	c.knownOwners(items, nil)
	c.FillOwners(t.Context(), items)
	if v := items[1]; v.ChannelID != own || v.Author != "Tradeify TV" || v.AuthorAvatar == "" {
		t.Errorf("Short: %+v", v)
	}
}
