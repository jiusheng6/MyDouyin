package core

import (
	"slices"
	"strconv"
	"testing"

	"douyin/internal/yt"
)

func TestYouTubeWebAV1Quality(t *testing.T) {
	if !ytWebAV1 {
		t.Skip("web server build")
	}
	video := func(h int, codec, mime string) yt.Format {
		f := ytVideo(h)
		f.Codecs, f.MimeType = codec, mime
		return f
	}
	formats := []yt.Format{
		video(4320, "vp09", "video/webm"),
		video(2880, "av01.0.12M.08", "video/webm"),
		video(2160, "av01.0.12M.08", "video/mp4"),
		video(1440, "av01.0.12M.08", "video/mp4"),
		video(1080, "av01.0.08M.08", "video/mp4"),
		video(540, "av01.0.08M.08", "video/mp4"),
		ytVideo(1080), ytVideo(720),
		ytAudio("en.1", "English", true, false), ytAudio("ja.2", "Japanese", false, true),
	}
	before := slices.Clone(formats)
	m := &ytMode{preferH264: true}
	for _, tc := range []struct {
		quality         string
		preferred, want int
	}{
		{"", 0, 1080},
		{"", 2160, 1080},
		{"1080", 2160, 1080},
		{"720", 0, 720},
		{"1440p", 0, 1440},
		{"2160", 1080, 2160},
		{"4320", 0, 2160},
	} {
		t.Run(tc.quality+"/"+strconv.Itoa(tc.preferred), func(t *testing.T) {
			vf, af, choices := m.playbackFormats(formats, PlayRequest{Quality: tc.quality, AudioTrack: "ja.2"}, tc.preferred)
			if vf == nil || vf.Res() != tc.want || vf.MimeType != "video/mp4" || (vf.Codecs == "av01.0.12M.08") != (tc.want > 1080) || af == nil || af.AudioTrackID != "ja.2" {
				t.Fatalf("selection = %+v %+v, want %dp with Japanese audio", vf, af, tc.want)
			}
			want := []string{"2160", "1440", "1080", "720"}
			if len(choices) != len(want) {
				t.Fatalf("quality list %+v", choices)
			}
			for i, q := range choices {
				if q.ID != want[i] || q.Active != (q.ID == strconv.Itoa(tc.want)) {
					t.Fatalf("quality list %+v", choices)
				}
			}
			if !slices.Equal(formats, before) {
				t.Fatal("selection mutated the original watch session")
			}
		})
	}
}

func TestYouTubeNativeAV1Quality(t *testing.T) {
	if ytWebAV1 {
		t.Skip("native build")
	}
	high := ytVideo(2160)
	high.Codecs = "av01.0.12M.08"
	for _, av1 := range []bool{false, true} {
		m := &ytMode{allowAV1: av1, preferH264: !av1}
		vf, _, choices := m.playbackFormats([]yt.Format{high, ytVideo(1080)}, PlayRequest{Quality: "2160"}, 0)
		want, n := 1080, 1
		if av1 {
			want, n = 2160, 2
		}
		if vf == nil || vf.Res() != want || len(choices) != n || !choices[0].Active {
			t.Fatalf("allowAV1=%t selected %+v, choices %+v", av1, vf, choices)
		}
	}
}
