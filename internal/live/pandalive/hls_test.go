package pandalive

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"douyin/internal/live"
)

const master = `#EXTM3U
#EXT-X-STREAM-INF:BANDWIDTH=230000,RESOLUTION=284x160
160/index.m3u8
#EXT-X-STREAM-INF:AVERAGE-BANDWIDTH=1100000,BANDWIDTH=3100000,RESOLUTION=1280x720
low.m3u8
#EXT-X-STREAM-INF:RESOLUTION=1280x720,BANDWIDTH=3900000
720/index.m3u8
#EXT-X-STREAM-INF:BANDWIDTH=8400000,RESOLUTION=1920x1080,CODECS="avc1.640029,mp4a.40.2"
https://edge.live-video.net/1080/index.m3u8?sig=%2F+%2b&token=a=b
#EXT-X-STREAM-INF:BANDWIDTH=9300000,RESOLUTION=3840x2160
https://edge.live-video.net.example.org/wrong.m3u8
#EXT-X-STREAM-INF:BANDWIDTH=123456
audio.m3u8
`

func TestPandaLiveHLSSelection(t *testing.T) {
	const high = "https://edge.live-video.net/1080/index.m3u8?sig=%2F+%2b&token=a=b"
	for _, tc := range []struct {
		id, want string
		active   int
	}{
		{"", high, 0},
		{"1080", high, 0},
		{"720", "https://sample.playback.live-video.net/720/index.m3u8", 1},
		{"160", "https://sample.playback.live-video.net/160/index.m3u8", 2},
		{"auto", stream, 3},
		{"removed", high, 0},
	} {
		t.Run("pick"+tc.id, func(t *testing.T) {
			p := NewProvider(&http.Client{Transport: transport(func(r *http.Request) *http.Response {
				switch r.URL.Path {
				case "/v1/member/login_info":
					return reply(signedIn)
				case "/v1/live/bj_list":
					return reply(profiles)
				case "/v1/live/play":
					return reply(playing)
				}
				if r.Method != http.MethodGet || r.URL.String() != stream || r.Referer() != origin+"/play/host" || r.Header.Get("Cookie") != "" {
					t.Fatal("wrong master playlist request")
				}
				return reply(master)
			})})
			if _, err := p.SignIn(t.Context(), testCookies()); err != nil {
				t.Fatal(err)
			}
			plan, err := p.ResolveStream(t.Context(), live.StreamRequest{RoomID: "host", QualityID: tc.id})
			if err != nil || plan.HlsURL != tc.want || len(plan.Qualities) != 4 {
				t.Fatalf("could not select %q: %+v, %v", tc.id, plan, err)
			}
			for i, id := range []string{"1080", "720", "160", "auto"} {
				q := plan.Qualities[i]
				if q.ID != id || q.Active != (i == tc.active) || (i == 1 && q.Bitrate != 3900000) {
					t.Fatalf("quality %d: %+v", i, q)
				}
			}
		})
	}
}

func TestPandaLiveHLSFallback(t *testing.T) {
	u, _ := url.Parse(stream)
	for _, invalid := range []string{"", "not HLS", "#EXTM3U\n#EXTINF:2,\nseg.ts", "#EXTM3U\n#EXT-X-STREAM-INF:RESOLUTION=800x480,AUDIO=\"separate\"\n480.m3u8", "#EXTM3U\n#EXT-X-STREAM-INF:RESOLUTION=800x480\nhttp://localhost/"} {
		if len(variants(strings.NewReader(invalid), u)) != 0 {
			t.Fatalf("unexpected renditions in %q", invalid)
		}
	}
	if vs := variants(strings.NewReader("#EXTM3U\r\n#EXT-X-STREAM-INF:RESOLUTION=720x1280\r\n720.m3u8\r\n"), u); len(vs) != 1 || vs[0].quality.Label != "720p" {
		t.Fatalf("portrait resolution: %+v", vs)
	}
	cancelProbe := false
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	p := NewProvider(&http.Client{Transport: transport(func(r *http.Request) *http.Response {
		switch r.URL.Path {
		case "/v1/live/bj_list":
			return reply(profiles)
		case "/v1/live/play":
			return reply(playing)
		}
		if cancelProbe {
			cancel()
		}
		resp := reply("")
		resp.StatusCode = http.StatusServiceUnavailable
		return resp
	})})
	req := live.StreamRequest{RoomID: "host"}
	if plan, err := p.ResolveStream(ctx, req); err != nil || plan.HlsURL != stream || len(plan.Qualities) > 0 {
		t.Fatalf("failed probe should keep adaptive URL: %+v, %v", plan, err)
	}
	cancelProbe = true
	if _, err := p.ResolveStream(ctx, req); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled probe: %v", err)
	}
}
