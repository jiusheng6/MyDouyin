package core

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"douyin/internal/dy"
)

// #1959: one quality is lit at a time, the one asked for, even where two of a
// room's streams share an address.
func TestPlayLiveLightsOneQuality(t *testing.T) {
	oldPrefer := livePreferH264
	livePreferH264 = func() bool { return false }
	t.Cleanup(func() { livePreferH264 = oldPrefer })
	flv, err := os.ReadFile(filepath.Join("..", "..", "testdata", "flv", "avc_aac.flv"))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "video/x-flv")
		_, _ = w.Write(flv)
	}))
	t.Cleanup(srv.Close)

	m := newTestDYMode(t, &fakeDYAPI{}, true)
	room := dy.Video{ID: "live:r1959", Author: "主播", Live: &dy.Live{
		RoomID: "r1959", WebRID: "r1959", HLS: srv.URL + "/hd.m3u8", FetchedAt: time.Now(),
		Streams: []dy.LiveStream{
			{Name: "原画", SDKKey: "origin", URL: srv.URL + "/origin.m3u8", FLV: srv.URL + "/shared.flv", Level: 5},
			{Name: "超清", SDKKey: "hd", URL: srv.URL + "/hd.m3u8", FLV: srv.URL + "/shared.flv", Level: 3},
			{Name: "标清", SDKKey: "ld", URL: srv.URL + "/ld.m3u8", FLV: srv.URL + "/ld.flv", Level: 1},
		},
	}}
	m.videos.put(cardID(room), room)
	for _, c := range []struct{ asked, want string }{{"", "原画"}, {"原画", "原画"}, {"超清", "超清"}, {"标清", "标清"}} {
		scope := newScope(m.e)
		t.Cleanup(scope.release)
		s, err := m.Play(t.Context(), scope, PlayRequest{Source: ModeDouyin, ID: room.ID, Quality: c.asked})
		if err != nil {
			t.Fatalf("%q: %v", c.asked, err)
		}
		var lit []string
		for _, q := range s.Qualities {
			if q.Active {
				lit = append(lit, q.ID)
			}
		}
		if len(lit) != 1 || lit[0] != c.want {
			t.Errorf("asked for %q: %v lit, want only %s", c.asked, lit, c.want)
		}
	}
}
