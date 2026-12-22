package app

import (
	"context"
	"testing"
	"time"

	"douyin/internal/hg"
)

// #1273: Desktop Hongguo player displays the actual playing resolution when 智能
// is active ("智能 · 1080P"), shows the manual definition when explicitly picked,
// and translates both cleanly into English.
func TestHGSmartQualityDisplaysActiveResolution1273(t *testing.T) {
	t.Parallel()

	svc := &playerStubHGService{
		resolveFn: func(_ context.Context, epID string) (hg.Playback, error) {
			return hg.Playback{
				EpisodeID: epID,
				Duration:  time.Minute,
				ExpiresAt: time.Now().Add(10 * time.Minute),
				Streams: []hg.Stream{
					{Definition: "1080p", Codec: "h264", URL: "https://cdn.example/" + epID + "-1080p.mp4", Width: 1080, Height: 1920},
					{Definition: "720p", Codec: "h264", URL: "https://cdn.example/" + epID + "-720p.mp4", Width: 720, Height: 1280},
					{Definition: "540p", Codec: "h264", URL: "https://cdn.example/" + epID + "-540p.mp4", Width: 540, Height: 960},
				},
			}, nil
		},
	}
	a, tt, _, _ := newHGPlayerTestEnv(t, svc, time.Minute)
	a.switchMode(modeHongguo)
	tt.Frame()

	series := hg.Series{ID: "q-1273", Title: "画质测试剧", EpisodeCount: 2}
	eps := []hg.Episode{
		{ID: "ep1", Index: 1, Duration: time.Minute},
		{ID: "ep2", Index: 2, Duration: time.Minute},
	}
	a.hgOpenPlayer(series, eps, 0)
	waitUntil(t, a, tt, "ep1 opened", func() bool {
		return a.hg.player != nil && a.hg.player.pl.vp != nil && !a.hg.player.loading
	})

	hp := a.hg.player
	if got := hp.qualityShown(); got != "智能" {
		t.Fatalf("qualityShown = %q, want 智能", got)
	}
	if got := hp.activeResolution(); got != "1080P" {
		t.Fatalf("activeResolution = %q, want 1080P", got)
	}
	if got := hp.qualityDisplayLabel(); got != "智能 · 1080P" {
		t.Fatalf("qualityDisplayLabel = %q, want 智能 · 1080P", got)
	}

	// Player bar renders the smart + active resolution chip (close drawer so wide bar shows quality chip).
	hp.drawerOpen = false
	tt.Frame()
	if !tt.HasText("智能 · 1080P") {
		t.Fatalf("player bar missing '智能 · 1080P': %q", tt.Texts())
	}

	// Clicking the quality chip opens the menu with "智能 · 1080P" active alongside manual definitions.
	if err := tt.Click("清晰度：智能 · 1080P"); err != nil {
		t.Fatalf("click quality chip: %v", err)
	}
	tt.Frame()
	if !tt.HasText("720p") || !tt.HasText("540p") {
		t.Fatalf("quality menu missing manual options: %q", tt.Texts())
	}

	// Side pane quality menu also shows "智能 · 1080P" as the active 智能 option.
	if sp, ok := a.playback(modeHongguo); !ok || sp.qualities == nil {
		t.Fatalf("playback(modeHongguo) missing qualities: ok=%v", ok)
	} else if opts := sp.qualities(); len(opts) == 0 || opts[0].label != "智能 · 1080P" || !opts[0].on {
		t.Fatalf("side qualities[0] = %+v, want {label:智能 · 1080P on:true}", opts)
	}

	// Switching to manual 720p displays "720p" (not "智能 · 720P").
	a.hgSetQuality("720p")
	waitUntil(t, a, tt, "switched to 720p", func() bool {
		return hp.pl.vp != nil && !hp.loading && hp.activeQuality == "720P"
	})
	if got := hp.qualityDisplayLabel(); got != "720p" {
		t.Fatalf("manual qualityDisplayLabel = %q, want 720p", got)
	}

	// Switching back to 智能 restores "智能 · 1080P".
	a.hgSetQuality("智能")
	waitUntil(t, a, tt, "switched back to smart", func() bool {
		return hp.pl.vp != nil && !hp.loading && hp.activeQuality == "1080P"
	})
	if got := hp.qualityDisplayLabel(); got != "智能 · 1080P" {
		t.Fatalf("smart restored qualityDisplayLabel = %q, want 智能 · 1080P", got)
	}

	// English translations for smart + resolution labels.
	if got := english("智能 · 1080P"); got != "Auto · 1080P" {
		t.Fatalf("english(智能 · 1080P) = %q, want Auto · 1080P", got)
	}
	if got := english("清晰度：智能 · 1080P"); got != "Quality: Auto · 1080P" {
		t.Fatalf("english(清晰度：智能 · 1080P) = %q, want Quality: Auto · 1080P", got)
	}
}

func TestHGFormatResolutionFallbacks1273(t *testing.T) {
	t.Parallel()
	cases := []struct {
		st   hg.Stream
		want string
	}{
		{hg.Stream{Definition: "1080p"}, "1080P"},
		{hg.Stream{Definition: "720p"}, "720P"},
		{hg.Stream{Quality: "540p"}, "540P"},
		{hg.Stream{Definition: "4K"}, "4K"},
		{hg.Stream{Width: 720, Height: 1280}, "720P"},
		{hg.Stream{Width: 1920, Height: 1080}, "1080P"},
		{hg.Stream{Height: 540}, "540P"},
		{hg.Stream{}, ""},
	}
	for _, tc := range cases {
		if got := hg.FormatResolution(tc.st); got != tc.want {
			t.Errorf("FormatResolution(%+v) = %q, want %q", tc.st, got, tc.want)
		}
	}
}
