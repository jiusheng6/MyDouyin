package core

import (
	"context"
	"strings"
	"testing"
	"time"

	"douyin/internal/yt"
)

// fakeYTCaptions answers a track with cues in its language and translates
// them line by line.
type fakeYTCaptions struct{ yt.Service }

func (fakeYTCaptions) FetchSubtitles(_ context.Context, tr yt.SubtitleTrack) ([]yt.SubtitleCue, error) {
	return []yt.SubtitleCue{{Start: time.Second, End: 3 * time.Second, Text: tr.Lang + " one\n" + tr.Lang + " two"}}, nil
}

func (fakeYTCaptions) TranslateSubtitles(_ context.Context, cues []yt.SubtitleCue, _ string) ([]yt.SubtitleCue, error) {
	out := append([]yt.SubtitleCue(nil), cues...)
	out[0].Translated = "第一行\n第二行"
	return out, nil
}

// #1669: 中英双语 of an English video YouTube dubbed showed German under the
// Chinese. It is the Chinese on one line and the English spoken on the next.
func TestYouTubeBilingualCaptionsKeepTheSpokenLanguage(t *testing.T) {
	m := &ytMode{svc: fakeYTCaptions{}}
	scope := &PlayScope{e: &env{}}
	subs := m.subtitles(scope,
		[]yt.SubtitleTrack{{Lang: "de", Auto: true}, {Lang: "en", Auto: true}},
		[]yt.Format{ytAudio("de.3", "German", false, true), ytAudio("en-US.4", "English (US) original", true, false)})
	if len(subs) != 3 || !subs[0].Bilingual {
		t.Fatalf("tracks = %+v, want 中英双语 first", subs)
	}
	var vtt string
	for id, entry := range scope.e.subtitles {
		if strings.Contains(subs[0].URL, "id="+id) {
			vtt, _ = entry.fetch(t.Context())
		}
	}
	if want := "00:00:01.000 --> 00:00:03.000\n第一行 第二行\nen one en two\n"; !strings.Contains(vtt, want) {
		t.Fatalf("bilingual captions = %q, want %q", vtt, want)
	}
}
