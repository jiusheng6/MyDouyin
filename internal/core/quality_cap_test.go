package core

import (
	"context"
	"net/http"
	"slices"
	"testing"
)

func TestQualityHeight(t *testing.T) {
	t.Parallel()
	for label, want := range map[string]int{
		"1080P 高清": 1080, "720p60": 720, "360P 流畅": 360, "4K": 2160, "超清 4K": 2160,
		"2K": 1440, "8K 超高清": 4320, "原画": 0, "蓝光": 0, "1080P 高码率": 1080,
	} {
		if got := qualityHeight(Quality{Label: label}); got != want {
			t.Errorf("qualityHeight(%q) = %d, want %d", label, got, want)
		}
	}
	if got := qualityHeight(Quality{ID: "720P"}); got != 720 {
		t.Errorf("an ID's height = %d, want 720", got)
	}
}

// #875: on mobile data the phone caps the quality a video starts in.
func TestCappedQuality(t *testing.T) {
	t.Parallel()
	bili := []Quality{
		{ID: "120", Label: "4K 超清"},
		{ID: "80", Label: "1080P 高清", Active: true},
		{ID: "64", Label: "720P 准高清"},
		{ID: "32", Label: "480P 标清"},
	}
	for _, tc := range []struct {
		name string
		qs   []Quality
		max  int
		want string
	}{
		{"no cap", bili, 0, ""},
		{"within the cap", bili, 1080, ""},
		{"the finest within", bili, 720, "64"},
		{"between steps", bili, 600, "32"},
		{"none within: the lowest", bili, 240, "32"},
		{"live names no heights", []Quality{{ID: "origin", Label: "原画", Active: true}, {ID: "hd", Label: "高清"}}, 480, ""},
		{"nothing active", []Quality{{ID: "1080P"}, {ID: "720P"}}, 480, ""},
	} {
		if got := cappedQuality(tc.qs, tc.max); got != tc.want {
			t.Errorf("%s: cappedQuality = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// A capped play asks the mode again for the quality within the cap, and an
// explicit quality is left as asked (#875).
func TestPlayCapsQualityOnMobileData(t *testing.T) {
	c := startCore(t, Config{})
	var asked []string
	c.modes[ModeBili] = &lazyMode{a: &stubLiveAdapter{
		playFn: func(_ context.Context, _ *PlayScope, req PlayRequest) (PlaySession, error) {
			asked = append(asked, req.Quality)
			active := req.Quality
			if active == "" {
				active = "80"
			}
			qs := []Quality{{ID: "80", Label: "1080P 高清"}, {ID: "64", Label: "720P 准高清"}, {ID: "32", Label: "480P 标清"}}
			for i := range qs {
				qs[i].Active = qs[i].ID == active
			}
			return PlaySession{ID: req.ID, StreamURL: "https://example.com/" + active, Qualities: qs}, nil
		},
	}}
	for _, tc := range []struct {
		req       PlayRequest
		wantAsked []string
		wantURL   string
	}{
		{PlayRequest{Source: ModeBili, ID: "BV1"}, []string{""}, "https://example.com/80"},
		{PlayRequest{Source: ModeBili, ID: "BV1", MaxHeight: 720}, []string{"", "64"}, "https://example.com/64"},
		{PlayRequest{Source: ModeBili, ID: "BV1", MaxHeight: 720, Quality: "80"}, []string{"80"}, "https://example.com/80"},
	} {
		asked = nil
		var s PlaySession
		if code := call(t, c, "POST", "/api/v1/play", tc.req, &s); code != http.StatusOK {
			t.Fatalf("%+v: HTTP %d", tc.req, code)
		}
		if !slices.Equal(asked, tc.wantAsked) || s.StreamURL != tc.wantURL {
			t.Fatalf("%+v: asked %q, played %s", tc.req, asked, s.StreamURL)
		}
	}
}

// #1577: 默认清晰度, or a quality picked on another video or in another room,
// finds its match among the ones this one has.
func TestWantedQuality(t *testing.T) {
	t.Parallel()
	hongguo := []Quality{{ID: "智能", Label: "智能 · 1080P", Active: true}, {ID: "1080p", Label: "1080p"}, {ID: "720p", Label: "720p"}, {ID: "540p", Label: "540p"}}
	douyin := []Quality{{ID: "智能", Label: "智能", Active: true}, {ID: "1080P", Label: "1080P"}, {ID: "720P", Label: "720P"}}
	huya := []Quality{{ID: "0", Label: "原画1080P60", Active: true}, {ID: "4000", Label: "蓝光4M"}, {ID: "2000", Label: "超清"}, {ID: "500", Label: "流畅"}}
	for _, tc := range []struct {
		name string
		qs   []Quality
		want string
		id   string
	}{
		{"nothing wanted", hongguo, "", ""},
		{"the same label", hongguo, "720p", "720p"},
		{"智能 already plays", hongguo, "智能", ""},
		{"playing at that height", hongguo, "1080P", ""},
		{"none so fine: the next lower", hongguo, "4K", ""},
		{"none so low: the lowest", hongguo, "480P", "540p"},
		{"raised over the site's own pick", douyin, "1080P", "1080P"},
		{"a live room's names", huya, "1080P", "4000"},
		{"another site's name", huya, "蓝光8M", "4000"},
		{"live, low", huya, "480P", "500"},
		{"原画 is the finest", huya, "原画", ""},
		{"only 原画", []Quality{{ID: "0", Label: "原画", Active: true}}, "720P", ""},
		{"no heights to go by", []Quality{{ID: "0", Label: "线路一", Active: true}, {ID: "1", Label: "线路二"}}, "720P", ""},
	} {
		if got := wantedQuality(tc.qs, tc.want); got != tc.id {
			t.Errorf("%s: wantedQuality(%q) = %q, want %q", tc.name, tc.want, got, tc.id)
		}
	}
}

// A live room starts in the quality wanted too, which MaxHeight leaves alone.
func TestPlayStartsLiveRoomInWantedQuality(t *testing.T) {
	c := startCore(t, Config{})
	c.modes[ModeLive] = &lazyMode{a: &stubLiveAdapter{
		playFn: func(_ context.Context, _ *PlayScope, req PlayRequest) (PlaySession, error) {
			return PlaySession{ID: req.ID, IsLive: true, StreamURL: "https://example.com/" + req.Quality, Qualities: []Quality{
				{ID: "origin", Label: "原画", Active: req.Quality == ""}, {ID: "hd", Label: "超清", Active: req.Quality == "hd"},
			}}, nil
		},
	}}
	var s PlaySession
	if code := call(t, c, "POST", "/api/v1/play", PlayRequest{Source: ModeLive, ID: "r1", WantQuality: "720P"}, &s); code != http.StatusOK || s.StreamURL != "https://example.com/hd" {
		t.Fatalf("HTTP %d, played %s, want the 超清 stream", code, s.StreamURL)
	}
}
