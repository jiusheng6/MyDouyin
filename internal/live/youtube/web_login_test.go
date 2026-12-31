package youtube

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"douyin/internal/live"
	"douyin/internal/yt"
)

// A web sign-in alone lists the followed channels on air and plays one the
// visitor may not watch; signing out drops it.
func TestWebSignInFollowsAndPlays(t *testing.T) {
	const card = `{"richItemRenderer":{"content":{"lockupViewModel":{"contentId":"live0000001","contentType":"LOCKUP_CONTENT_TYPE_VIDEO","contentImage":{"thumbnailViewModel":{"overlays":[{"thumbnailBadgeViewModel":{"text":"直播","badgeStyle":"THUMBNAIL_OVERLAY_BADGE_STYLE_LIVE"}}]}},"metadata":{"lockupMetadataViewModel":{"title":{"content":"Show"},"image":{"decoratedAvatarViewModel":{"rendererContext":{"commandContext":{"onTap":{"innertubeCommand":{"browseEndpoint":{"browseId":"` + channel + `"}}}}}}},"metadata":{"contentMetadataViewModel":{"metadataRows":[{"metadataParts":[{"text":{"content":"Music"}}]}]}}}}}}}}`
	answers := map[string]string{
		"/youtubei/v1/account/accounts_list": `{"accountItem":{"accountName":{"simpleText":"Alice"},"isSelected":true}}`,
		"/youtubei/v1/browse":                `{"contents":{"twoColumnBrowseResultsRenderer":{"tabs":[{"tabRenderer":{"selected":true,"content":{"richGridRenderer":{"contents":[` + card + `]}}}}]}}}`,
		"/youtubei/v1/player":                `{"playabilityStatus":{"status":"OK"},"videoDetails":{"videoId":"live0000001","title":"Show","author":"Music","channelId":"` + channel + `","isLive":true},"streamingData":{"hlsManifestUrl":"https://manifest.googlevideo.com/live/index.m3u8"}}`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/watch" {
			_, _ = io.WriteString(w, `<script>var ytInitialPlayerResponse = {"playabilityStatus":{"status":"LOGIN_REQUIRED"}};</script>`)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/youtubei/") && !strings.Contains(r.Header.Get("Cookie"), "SAPISID=abc") {
			t.Errorf("%s was not asked as the web sign-in", r.URL.Path)
		}
		_, _ = io.WriteString(w, answers[r.URL.Path])
	}))
	defer srv.Close()
	client := yt.New(yt.Config{PureWeb: true, ProfileDir: t.TempDir(), BaseURL: srv.URL, HTTPClient: srv.Client()})
	if _, err := client.SetWebCookie(t.Context(), "SAPISID=abc"); err != nil {
		t.Fatal(err)
	}
	p := New(client)
	got := p.AccountFollows(t.Context())
	if got.Sync != live.FollowSynced || got.Err != nil || len(got.Rooms) != 1 || got.Rooms[0].RoomID != channel || got.Rooms[0].RealRoomID != "live0000001" || got.Rooms[0].Anchor != "Music" {
		t.Fatalf("follows=%+v", got)
	}
	plan, err := p.ResolveStream(t.Context(), live.StreamRequest{RoomID: channel, VideoID: "live0000001"})
	if err != nil || plan.State != live.StateLive || plan.HlsURL == "" {
		t.Fatalf("plan=%+v err=%v", plan, err)
	}
	if err := client.Logout(); err != nil {
		t.Fatal(err)
	}
	if got := p.AccountFollows(t.Context()); got.Sync != live.FollowSignedOut || len(got.Rooms) != 0 {
		t.Fatalf("after signing out=%+v", got)
	}
}
