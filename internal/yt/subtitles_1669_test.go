package yt

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPickSubtitleTrackFollowsTheLanguageSpoken(t *testing.T) {
	auto := func(lang string) SubtitleTrack { return SubtitleTrack{Lang: lang, Auto: true} }
	human := func(lang string) SubtitleTrack { return SubtitleTrack{Lang: lang} }
	audio := func(id string, original bool) Format {
		return Format{Itag: 140, IsAudio: true, MimeType: "audio/mp4", Codecs: "mp4a.40.2", AudioTrackID: id, AudioIsOriginal: original, AudioIsAutoDubbed: !original}
	}
	dubbed := []Format{audio("de.3", false), audio("en-US.4", true)}
	for name, tc := range map[string]struct {
		tracks  []SubtitleTrack
		formats []Format
		want    int
	}{
		"auto-dubbed":                     {[]SubtitleTrack{auto("de"), auto("en")}, dubbed, 1},
		"one audio, foreign human":        {[]SubtitleTrack{human("de"), auto("en")}, nil, 1},
		"human beats auto when spoken":    {[]SubtitleTrack{auto("ja"), human("ko"), human("ja")}, nil, 2},
		"human Chinese before the spoken": {[]SubtitleTrack{auto("en"), human("en"), human("zh-Hant")}, dubbed, 2},
		"none":                            {nil, dubbed, -1},
	} {
		if got := PickSubtitleTrack(tc.tracks, tc.formats); got != tc.want {
			t.Errorf("%s: picked %d, want %d", name, got, tc.want)
		}
	}
}

// An English track YouTube answers empty never comes back as another
// language's captions.
func TestFetchSubtitlesNeverSwapsTheLanguage(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/youtubei/v1/player":
			fmt.Fprintf(w, `{"captions":{"playerCaptionsTracklistRenderer":{"captionTracks":[{"baseUrl":"%s/de","languageCode":"de","kind":"asr"}]}}}`, srv.URL)
		case "/de":
			fmt.Fprint(w, `{"events":[{"tStartMs":0,"dDurationMs":1000,"segs":[{"utf8":"Hallo"}]}]}`)
		}
	}))
	defer srv.Close()
	c := New(Config{ProfileDir: t.TempDir(), HTTPClient: srv.Client(), BaseURL: srv.URL})
	cues, err := c.FetchSubtitles(t.Context(), SubtitleTrack{Lang: "en", Auto: true, BaseURL: srv.URL + "/empty?v=j6WMiSaSuv0"})
	if err == nil || len(cues) != 0 {
		t.Fatalf("English captions = %+v, %v; want none rather than German", cues, err)
	}
}
