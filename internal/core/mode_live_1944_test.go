package core

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"douyin/internal/bili"
)

type namelessBili struct {
	liveBiliCDN
}

// LiveRoomInfo is the only call that names the room: what plays it does not.
func (f *namelessBili) LiveRoomInfo(_ context.Context, room int64) (bili.LiveRoom, error) {
	return bili.LiveRoom{
		RoomID: room, UID: 376057527, Title: "舰长有日历啦！~", UName: "兔牙Sinar酱",
		Face: "https://i0.hdslb.com/bfs/face/f0f6.jpg", AreaName: "舞见", LiveStatus: 1,
	}, nil
}

// A B站 room opened on its number shows its host and title, not "B站 21678026",
// in MyLive and MyBili alike, and says where it can be shared and comes from (#1944).
func TestBiliLiveSessionNamesItsHost(t *testing.T) {
	fb := &namelessBili{liveBiliCDN{client: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			Request: r, StatusCode: http.StatusOK,
			Header: http.Header{"Content-Type": {"application/vnd.apple.mpegurl"}},
			Body:   io.NopCloser(strings.NewReader("#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXTINF:1,\nsegment.ts\n")),
		}, nil
	})}}}
	swap(t, &newBiliService, func(bili.Config) tvBiliService { return fb })
	c := startCore(t, Config{})
	for _, req := range []PlayRequest{{Source: ModeLive, ID: "bilibili:21678026"}, {Source: ModeBili, ID: "live:21678026"}} {
		var s PlaySession
		if code := call(t, c, "POST", "/api/v1/play", req, &s); code != http.StatusOK {
			t.Fatalf("%s play HTTP %d", req.Source, code)
		}
		if s.Title != "舰长有日历啦！~" || s.Author != "兔牙Sinar酱" || s.AuthorID != "376057527" || s.Subtitle != "舞见" {
			t.Errorf("%s: title %q author %q id %q subtitle %q", req.Source, s.Title, s.Author, s.AuthorID, s.Subtitle)
		}
		if u, _ := url.Parse(s.AuthorAvatar); u == nil || u.Query().Get("url") != "https://i0.hdslb.com/bfs/face/f0f6.jpg" {
			t.Errorf("%s: avatar %q", req.Source, s.AuthorAvatar)
		}
		if s.WebURL != "https://live.bilibili.com/21678026" {
			t.Errorf("%s: web URL %q", req.Source, s.WebURL)
		}
		if s.StreamHost != "slow.example" || s.StreamProtocol != "hls" {
			t.Errorf("%s: stream from %q by %q", req.Source, s.StreamHost, s.StreamProtocol)
		}
	}

	var det Detail
	if code := call(t, c, "GET", "/api/v1/modes/live/detail?id="+url.QueryEscape("bilibili:21678026"), nil, &det); code != http.StatusOK {
		t.Fatalf("detail HTTP %d", code)
	}
	if avatar, _ := det.Card.Extra["authorAvatar"].(string); !strings.Contains(avatar, "f0f6.jpg") {
		t.Errorf("detail card avatar %q", avatar)
	}
}
