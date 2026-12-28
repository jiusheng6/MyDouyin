package core

import (
	"slices"
	"testing"
)

// 按平台单独设置 (#1645): a platform set on its own stops and hides only its
// record, holds whichever way the main switch is, and follows it again once
// left out of the settings.
func TestIncognitoPerPlatform(t *testing.T) {
	c, err := Start(t.TempDir(), t.TempDir(), Config{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Stop()
	watch := func(id string) {
		for _, m := range []Mode{ModeBili, ModeYouTube} {
			call(t, c, "POST", "/api/v1/play/progress", ProgressReport{Card: MediaCard{Source: m, ID: string(m) + id, Title: id}, PositionSec: 50, DurationSec: 600}, nil)
		}
	}
	set := func(patch map[string]any, want ...string) {
		t.Helper()
		call(t, c, "PUT", "/api/v1/settings", patch, nil)
		var got []string
		for _, it := range c.localHistory() {
			got = append(got, it.ID)
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Fatalf("after %v: 观看记录 = %q, want %q", patch, got, want)
		}
	}
	watch("1")
	set(map[string]any{"incognitoSources": map[string]bool{"bili": true}}, "youtube1")
	watch("2")
	set(map[string]any{"incognito": true, "incognitoSources": map[string]bool{"youtube": false}}, "youtube1", "youtube2")
	watch("3")
	set(map[string]any{"incognitoSources": map[string]bool{}})
	set(map[string]any{"incognito": false}, "bili1", "youtube1", "youtube2", "youtube3")
}
