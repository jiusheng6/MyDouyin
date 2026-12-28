package core

import (
	"net/http"
	"testing"

	"douyin/internal/hg"
)

// #1273: Hongguo PlaySession includes 智能 first in Qualities, showing the
// actual chosen resolution ("智能 · 1080P") when 智能 is active, and supports
// switching between manual definitions and 智能 while respecting saved settings.
func TestHongguoPlayIncludesSmartQualityWithActiveResolution1273(t *testing.T) {
	cdn := fakeCDN(t)
	svc := &fakeHGMultiSeasonService{
		cdn:          cdn.URL,
		episodesByID: map[string][]hg.Episode{"777": {{ID: "ep1", Index: 1}}},
		streams: []hg.Stream{
			{Definition: "1080p", Codec: "avc1", URL: cdn.URL + "/ok/1080.mp4", Width: 1080, Height: 1920},
			{Definition: "720p", Codec: "avc1", URL: cdn.URL + "/ok/720.mp4", Width: 720, Height: 1280},
			{Definition: "540p", Codec: "avc1", URL: cdn.URL + "/ok/540.mp4", Width: 540, Height: 960},
		},
	}
	swap(t, &newHGService, func(hg.Config) (hg.Service, error) { return svc, nil })
	c := startCore(t, Config{})

	// 1. Default (HongguoResolution=0, req.Quality=""): 智能 is active and shows actual 1080P.
	req := PlayRequest{Source: ModeHongguo, ID: "777", EpisodeIndex: 0}
	s, body := playAndFetch(t, c, req)
	if body != "FAKE-VIDEO:/ok/1080.mp4" {
		t.Fatalf("smart default body = %q, want 1080.mp4", body)
	}
	if len(s.Qualities) != 4 {
		t.Fatalf("qualities len = %d, want 4 (%+v)", len(s.Qualities), s.Qualities)
	}
	if s.Qualities[0] != (Quality{ID: "智能", Label: "智能 · 1080P", Active: true}) {
		t.Fatalf("smart option = %+v, want {ID:智能 Label:智能 · 1080P Active:true}", s.Qualities[0])
	}
	for _, q := range s.Qualities[1:] {
		if q.Active {
			t.Fatalf("manual option %+v should not be active in smart mode", q)
		}
	}

	// 2. Manual selection (720p): 720p is active, 智能 stays available as plain "智能".
	req.Quality = "720p"
	s, body = playAndFetch(t, c, req)
	if body != "FAKE-VIDEO:/ok/720.mp4" {
		t.Fatalf("manual 720p body = %q, want 720.mp4", body)
	}
	if s.Qualities[0] != (Quality{ID: "智能", Label: "智能", Active: false}) {
		t.Fatalf("unselected smart option = %+v, want {ID:智能 Label:智能 Active:false}", s.Qualities[0])
	}
	if !s.Qualities[2].Active || s.Qualities[2].ID != "720p" {
		t.Fatalf("expected 720p active, got %+v", s.Qualities)
	}

	// 3. Saved preference HongguoResolution=720 makes default req.Quality="" play 720p,
	//    while explicit req.Quality="智能" overrides back to smart (1080P).
	if code := call(t, c, "PUT", "/api/v1/settings", map[string]any{"hongguoResolution": 720}, nil); code != http.StatusOK {
		t.Fatalf("PUT settings: HTTP %d", code)
	}
	req.Quality = ""
	s, body = playAndFetch(t, c, req)
	if body != "FAKE-VIDEO:/ok/720.mp4" || s.Qualities[0].Active || !s.Qualities[2].Active {
		t.Fatalf("saved 720p preference: body=%q qualities=%+v", body, s.Qualities)
	}

	req.Quality = "智能"
	s, body = playAndFetch(t, c, req)
	if body != "FAKE-VIDEO:/ok/1080.mp4" {
		t.Fatalf("explicit 智能 body = %q, want 1080.mp4", body)
	}
	if s.Qualities[0] != (Quality{ID: "智能", Label: "智能 · 1080P", Active: true}) {
		t.Fatalf("explicit smart option = %+v, want {ID:智能 Label:智能 · 1080P Active:true}", s.Qualities[0])
	}

	// 4. Mobile data cap (MaxHeight=720) sees 1080 from "智能 · 1080P" and caps down to 720p.
	if code := call(t, c, "PUT", "/api/v1/settings", map[string]any{"hongguoResolution": 0}, nil); code != http.StatusOK {
		t.Fatalf("reset settings: HTTP %d", code)
	}
	req = PlayRequest{Source: ModeHongguo, ID: "777", EpisodeIndex: 0, MaxHeight: 720}
	s, body = playAndFetch(t, c, req)
	if body != "FAKE-VIDEO:/ok/720.mp4" {
		t.Fatalf("capped smart body = %q, want 720.mp4", body)
	}
}
