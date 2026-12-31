package core

import (
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/bili"
)

// #1140: B站空降助手 on the TV and phone. With it on, Play gives the playing
// part's segments from the server set in the settings; off, it asks nothing,
// and a dead or slow server leaves the video playing without segments.
func TestBiliSponsorSegmentsFollowTheSettings(t *testing.T) {
	cdn := fakeCDN(t)
	swap(t, &newBiliService, func(bili.Config) tvBiliService { return &fakeBili{cdn: cdn.URL} })
	swap(t, &biliSegmentsWait, 300*time.Millisecond)

	var asked atomic.Int32
	var mode atomic.Value
	mode.Store("ok")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		if r.URL.Path != "/api/skipSegments/"+bili.SponsorPrefix(fakeBV) {
			http.NotFound(w, r)
			return
		}
		switch mode.Load() {
		case "dead": // bsbsb.top since 2026-12-04 (#1108)
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("<html>Service unavailable</html>"))
			return
		case "slow":
			time.Sleep(time.Second)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"videoID":"` + fakeBV + `","segments":[
			{"UUID":"intro-11","cid":11,"category":"intro","actionType":"skip","segment":[0,5]},
			{"UUID":"sponsor-12","cid":"12","category":"sponsor","actionType":"skip","segment":[30.5,60]},
			{"UUID":"whole","category":"selfpromo","actionType":"skip","segment":[100,110]}
		]}]`))
	}))
	defer srv.Close()

	c := startCore(t, Config{})
	play := func() []SkipSegment {
		s, _ := playAndFetch(t, c, PlayRequest{Source: ModeBili, ID: fakeBV, EpisodeIndex: 1})
		return s.SkipSegments
	}

	if got := play(); len(got) != 0 || asked.Load() != 0 {
		t.Fatalf("off by default: segments %+v, server asked %d times", got, asked.Load())
	}

	var saved Settings
	if code := call(t, c, "PUT", "/api/v1/settings", map[string]any{"biliSponsor": true, "biliSponsorServer": " " + srv.URL + "/api/ "}, &saved); code != http.StatusOK {
		t.Fatalf("save settings: %d", code)
	}
	if !saved.BiliSponsor || saved.BiliSponsorServer != srv.URL+"/api/" {
		t.Fatalf("saved = %v %q", saved.BiliSponsor, saved.BiliSponsorServer)
	}
	got := play()
	want := SkipSegment{ID: "sponsor-12", Category: "sponsor", Action: "skip", StartSec: 30.5, EndSec: 60}
	if len(got) != 1 || got[0] != want {
		t.Fatalf("part 2 of 2 gets only its own segment: %+v", got)
	}

	// A server gone or slow costs the video nothing but its segments.
	for _, m := range []string{"dead", "slow"} {
		mode.Store(m)
		c.modes[ModeBili].a.(*biliMode).sponsor = &bili.SponsorClient{}
		start := time.Now()
		if got := play(); len(got) != 0 {
			t.Fatalf("%s server: segments %+v", m, got)
		}
		if took := time.Since(start); took > 900*time.Millisecond {
			t.Fatalf("%s server held Play up %v", m, took)
		}
	}

	var bad struct{ Error Error }
	if code := call(t, c, "PUT", "/api/v1/settings", map[string]any{"biliSponsorServer": "bsbsb.top"}, &bad); code != http.StatusBadRequest || !strings.Contains(bad.Error.Message, "http") {
		t.Fatalf("an address without a scheme: %d %+v", code, bad)
	}

	// #1716: a type's action joins those picked before; an unknown one is refused.
	for _, pick := range []map[string]string{{"intro": "manual"}, {"sponsor": "off"}} {
		if code := call(t, c, "PUT", "/api/v1/settings", map[string]any{"biliSponsorPolicy": pick}, &saved); code != http.StatusOK {
			t.Fatalf("policy %v: %d", pick, code)
		}
	}
	if want := map[string]string{"intro": "manual", "sponsor": "off"}; !maps.Equal(saved.BiliSponsorPolicy, want) {
		t.Fatalf("policy = %v, want %v", saved.BiliSponsorPolicy, want)
	}
	if code := call(t, c, "PUT", "/api/v1/settings", map[string]any{"biliSponsorPolicy": map[string]string{"intro": "skip"}}, &bad); code != http.StatusBadRequest {
		t.Fatalf("an unknown action = %d", code)
	}

	if code := call(t, c, "PUT", "/api/v1/settings", map[string]any{"biliSponsor": false}, &saved); code != http.StatusOK {
		t.Fatalf("switch off: %d", code)
	}
	mode.Store("ok")
	before := asked.Load()
	if got := play(); len(got) != 0 || asked.Load() != before {
		t.Fatalf("switched off: segments %+v, server asked %d more times", got, asked.Load()-before)
	}
}
