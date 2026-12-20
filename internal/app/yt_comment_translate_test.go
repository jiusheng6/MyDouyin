package app

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"douyin/internal/media"
	"douyin/internal/yt"
)

// #1125: a foreign comment, or reply, offers 翻译; a failure says so on its
// button and tries again from it; 原文 and 翻译 then switch without asking
// again. A Chinese comment offers nothing in the Chinese window.
func TestYTCommentTranslation(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var asked []string
	fail := true
	svc := &stubYTService{
		watchFn: func(_ context.Context, videoID string) (*yt.WatchSession, error) {
			return &yt.WatchSession{
				VideoID:      videoID,
				ServerABRURL: "https://rr1.googlevideo.com/videoplayback", UstreamerConfig: []byte("cfg"),
				Formats: []yt.Format{{Itag: 137, MimeType: "video/mp4", Codecs: "avc1.640028", Height: 1080, Width: 1920, FPS: 30, IsVideo: true}},
				Detail:  yt.VideoDetail{Video: yt.Video{ID: videoID, Title: "Comments", DurationSec: 120}, CommentsToken: "cm"},
			}, nil
		},
		commentsFn: func(_ context.Context, tok string) (yt.CommentPage, error) {
			if tok == "rep" {
				return yt.CommentPage{Items: []yt.Comment{{ID: "r1", Author: "Bob", Text: "Great video"}}}, nil
			}
			return yt.CommentPage{Items: []yt.Comment{
				{ID: "c1", Author: "Ken", Text: "この動画最高です", ReplyToken: "rep", ReplyCount: 1},
				{ID: "c2", Author: "小明", Text: "这是一条中文评论"},
			}}, nil
		},
		transSubFn: func(_ context.Context, cues []yt.SubtitleCue, target string) ([]yt.SubtitleCue, error) {
			mu.Lock()
			defer mu.Unlock()
			asked = append(asked, target+":"+cues[0].Text)
			if fail {
				fail = false
				return cues, errors.New("yt: translate HTTP 503")
			}
			out := slices.Clone(cues)
			out[0].Translated = map[string]string{"この動画最高です": "这个视频太棒了", "Great video": "好视频"}[cues[0].Text]
			return out, nil
		},
	}
	a := withRoots(&app{
		pages:        []*page{stub("推荐", 1)},
		posted:       make(chan func(), 128),
		settingsFile: filepath.Join(t.TempDir(), "settings.json"),
		volume:       1,
		newYTService: func(yt.Config) yt.Service { return svc },
		prepareYTSABR: func(_ context.Context, _ yt.Service, ws *yt.WatchSession) (string, []byte, error) {
			return ws.ServerABRURL, nil, nil
		},
		openYTStream: func(context.Context, string, media.StreamOptions, bool) (players, error) {
			return players{vp: &fakeHGVideoPlayer{dur: 120e9, volume: 1, speed: 1}}, nil
		},
	})
	tt := newTester(a)
	t.Cleanup(func() { a.ytClose() })
	a.switchMode(modeYouTube)
	a.ytOpenVideo(yt.Video{ID: "M7lc1UVf-VE"})
	waitYTPost(t, a, tt, func() bool { return a.yt.player != nil && len(a.yt.player.comments.items) == 2 })
	a.yt.player.drawerTab = ytDrawerTabComments
	tt.Frame()
	if n := countText(tt, "翻译"); n != 2 { // one button: its label and its text
		t.Fatalf("%d 翻译 texts, want one button, for the Japanese comment alone: %q", n, tt.Texts())
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("翻译")
	waitYTPost(t, a, tt, func() bool { return tt.HasText("翻译失败，重试") })
	if !tt.HasText("この動画最高です") {
		t.Fatal("a failed translation hid the comment")
	}
	click("翻译失败，重试")
	waitYTPost(t, a, tt, func() bool { return tt.HasText("这个视频太棒了") })
	if tt.HasText("この動画最高です") || !tt.HasText("原文") {
		t.Fatal("the translation should replace the comment and offer 原文")
	}
	click("原文")
	tt.Frame()
	click("翻译")
	tt.Frame()
	if !tt.HasText("这个视频太棒了") {
		t.Fatal("switching back did not show the translation")
	}

	click("共 1 条回复 ›")
	waitYTPost(t, a, tt, func() bool { return tt.HasText("Great video") })
	click("翻译")
	waitYTPost(t, a, tt, func() bool { return tt.HasText("好视频") })
	mu.Lock()
	defer mu.Unlock()
	want := []string{"zh-CN:この動画最高です", "zh-CN:この動画最高です", "zh-CN:Great video"}
	if !slices.Equal(asked, want) {
		t.Fatalf("asked %q, want %q: 原文 and 翻译 must not ask again", asked, want)
	}
}

// In the English window, Chinese comments are the foreign ones.
func TestYTCommentNeedsTranslation(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		text, target string
		want         bool
	}{
		{"这是一条中文评论", "zh-CN", false},
		{"Great video", "zh-CN", true},
		{"这是一条中文评论", "en", true},
		{"Great video", "en", false},
		{"C'est très bien", "en", true},
		{"  ", "zh-CN", false},
	} {
		if got := ytCommentNeedsTranslation(tc.text, tc.target); got != tc.want {
			t.Errorf("%q into %s: %v", tc.text, tc.target, got)
		}
	}
}
