package core

import (
	"context"
	"testing"

	"douyin/internal/yt"
)

// uncountedYT is a fakeYT whose comments say no total, only the video's page.
type uncountedYT struct{ fakeYT }

func (f *uncountedYT) WatchDetail(context.Context, string, string, bool) (yt.VideoDetail, error) {
	return yt.VideoDetail{Video: yt.Video{ID: "M7lc1UVf-VE"}, CommentsToken: "tok", CommentsText: "1.2万"}, nil
}

func (f *uncountedYT) Comments(context.Context, string) (yt.CommentPage, error) {
	return yt.CommentPage{Items: []yt.Comment{{ID: "c1", Text: "hi"}}, Continuation: "tok2", HasMore: true}, nil
}

// A first page of comments without a total has the one of the video's page (#1863).
func TestYouTubeCommentTotalFromTheVideosPage1863(t *testing.T) {
	m := &ytMode{e: startCore(t, Config{}).env, svc: &uncountedYT{}}
	p, err := m.Comments(t.Context(), "M7lc1UVf-VE", "")
	if err != nil || p.Total != 12000 {
		t.Fatalf("total %d, %v", p.Total, err)
	}
}

// A phone has no page for YouTube's content language and region: a sync brings
// the desktop's, 自动 included, and one not offered here fails nothing (#1863).
func TestYouTubeLocaleComesWithTheDesktops1863(t *testing.T) {
	c := startCore(t, Config{})
	for _, tc := range []struct{ file, lang, region string }{
		{`{"youtubeLanguage":"ja","youtubeRegion":"JP"}`, "ja", "JP"},
		{`{"youtubeLanguage":"xx","youtubeRegion":"US"}`, "ja", "US"},
		{`{}`, "", ""},
	} {
		ds, err := parseDesktopSettings([]byte(tc.file))
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := c.applyDesktopSettings(ds, false, false); err != nil {
			t.Fatal(err)
		}
		if s := c.env.settings.Get(); s.YouTubeLanguage != tc.lang || s.YouTubeRegion != tc.region {
			t.Fatalf("%s gave %q %q", tc.file, s.YouTubeLanguage, s.YouTubeRegion)
		}
	}
}
