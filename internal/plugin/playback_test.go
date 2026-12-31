package plugin

import (
	"testing"

	"douyin/internal/media"
)

func TestStepPlayableEpisodeIndexSkipsLocked(t *testing.T) {
	eps := []EpisodeItem{{}, {Locked: true}, {Locked: true}, {}, {Locked: true}}
	for _, c := range []struct{ from, delta, want int }{
		{0, 1, 3},
		{3, -1, 0},
		{3, 1, -1},
		{0, -1, -1},
		{-1, 1, 0}, // none playing yet
		{0, 0, -1},
	} {
		if got := StepPlayableEpisodeIndex(eps, c.from, c.delta); got != c.want {
			t.Errorf("from %d by %d = %d, want %d", c.from, c.delta, got, c.want)
		}
	}
	if got := StepPlayableEpisodeIndex(nil, 0, 1); got != -1 {
		t.Errorf("no episodes = %d, want -1", got)
	}
}

func TestEpisodeLabel(t *testing.T) {
	if got := EpisodeLabel(EpisodeItem{Title: " 大结局 "}, 12); got != "大结局" {
		t.Errorf("titled = %q", got)
	}
	if got := EpisodeLabel(EpisodeItem{Title: " "}, 12); got != "第12集" {
		t.Errorf("untitled = %q", got)
	}
}

func TestMatchesLineTellsSharedProviderApartByLabel(t *testing.T) {
	line := LineOption{ProviderID: "Cloudflare", Label: "海外 4K"}
	for _, c := range []struct {
		provider, label string
		want            bool
	}{
		{"cloudflare", " 海外 4k ", true},
		{" cloudflare ", "", true},
		{"cloudflare", "海外 1080P", false},
		{"other", "海外 4K", false},
	} {
		if got := MatchesLine(line, c.provider, c.label); got != c.want {
			t.Errorf("%q %q = %v, want %v", c.provider, c.label, got, c.want)
		}
	}
	if !MatchesLine(LineOption{ProviderID: "a"}, "a", "任意") {
		t.Error("a line without a label should match by its provider")
	}
}

func TestResolvedLineKeepsWhatWasAsked(t *testing.T) {
	transform := &media.ResponseTransform{}
	asked := LineOption{ProviderID: "p", Label: "线路 A", URL: " resolve://tk ", Transcoded: true, MediaTransform: transform}
	if got := LineTicket(asked); got != "tk" {
		t.Errorf("ticket = %q", got)
	}
	got := FillResolvedLine(LineOption{URL: "https://x/v.m3u8"}, asked)
	if got.URL != "https://x/v.m3u8" || got.ProviderID != "p" || got.Label != "线路 A" || !got.Transcoded || got.MediaTransform != transform {
		t.Errorf("filled = %+v", got)
	}
	if got := FillResolvedLine(LineOption{ProviderID: "q", Label: "线路 B"}, asked); got.ProviderID != "q" || got.Label != "线路 B" {
		t.Errorf("its own provider and label were replaced: %+v", got)
	}
}

func TestMediaHosts(t *testing.T) {
	for raw, want := range map[string]bool{
		"http://lhttp.qtfm.cn/live/1/64k.mp3":     true,
		"https://A.v.MyAliCDN.com/audio/1.m3u8":   true,
		"https://notalicdn.com/1.m3u8":            false,
		"https://stream.live.vc.bbcmedia.co.uk/x": false,
		"http://127.0.0.1:8080/live.mp3":          false,
		"http://localhost/live.mp3":               false,
		"":                                        false,
	} {
		if got := IsDomesticMediaURL(raw); got != want {
			t.Errorf("IsDomesticMediaURL(%q) = %v, want %v", raw, got, want)
		}
	}
	for host, want := range map[string]bool{"localhost": true, "127.0.0.1": true, "::1": true, "192.168.1.2": false, "example.com": false, "": false} {
		if got := IsLoopbackHost(host); got != want {
			t.Errorf("IsLoopbackHost(%q) = %v, want %v", host, got, want)
		}
	}
}
