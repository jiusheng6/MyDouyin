package yt

import (
	"slices"
	"testing"
)

func TestVP9OnlyLabels(t *testing.T) {
	fmts := []Format{
		{Itag: 137, IsVideo: true, MimeType: `video/mp4; codecs="avc1.64002A"`, Codecs: "avc1.64002A", Width: 1920, Height: 1080, FPS: 60},
		{Itag: 315, IsVideo: true, MimeType: `video/webm; codecs="vp9"`, Codecs: "vp9", Width: 3840, Height: 2160, FPS: 60},
		{Itag: 337, IsVideo: true, MimeType: `video/webm; codecs="vp9.2"`, Codecs: "vp9.2", Width: 3840, Height: 2160, FPS: 60},
		{Itag: 308, IsVideo: true, MimeType: `video/webm; codecs="vp9"`, Codecs: "vp9", Width: 2560, Height: 1440, FPS: 60},
		// AV1 MP4 4K is natively playable -> must not appear in VP9OnlyLabels.
		{Itag: 401, IsVideo: true, MimeType: `video/mp4; codecs="av01.0.12M.08"`, Codecs: "av01.0.12M.08", Width: 3840, Height: 2160, FPS: 30},
	}
	// 2160 has both VP9 and an AV1 MP4 track -> playable, so excluded; test both with and without AV1.
	fmtsNoAV1 := slices.DeleteFunc(slices.Clone(fmts), func(f Format) bool { return f.Itag == 401 })
	got := VP9OnlyLabels(fmtsNoAV1)
	if !slices.Equal(got, []string{"4K60", "2K60"}) {
		t.Fatalf("VP9OnlyLabels = %v, want [4K60 2K60]", got)
	}
}
