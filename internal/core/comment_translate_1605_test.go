package core

import (
	"context"
	"net/http"
	"slices"
	"testing"

	"douyin/internal/dy"
	"douyin/internal/yt"
)

func (f *fakeYT) TranslateSubtitles(_ context.Context, cues []yt.SubtitleCue, _ string) ([]yt.SubtitleCue, error) {
	out := append([]yt.SubtitleCue(nil), cues...)
	for i := range out {
		if out[i].Text == "Great breakdown!" {
			out[i].Translated = "讲得真透彻！"
		}
	}
	return out, nil
}

func TestTranslateComment(t *testing.T) {
	c := startYTCore(t)
	a, err := c.mode(ModeYouTube)
	if err != nil {
		t.Fatal(err)
	}
	a.(*ytMode).svc.(*fakeYT).ws = nil // its own video has no comments
	var page CommentPage
	if code := call(t, c, "GET", "/api/v1/modes/youtube/comments?id=dQw4w9WgXcQ", nil, &page); code != http.StatusOK || !page.Items[0].Translatable {
		t.Fatalf("comments HTTP %d %+v, want a translatable one", code, page)
	}
	if code := call(t, c, "GET", "/api/v1/modes/youtube/comments?id=dQw4w9WgXcQ&replyId=yt-c1", nil, &page); code != http.StatusOK || !page.Items[0].Translatable {
		t.Fatalf("replies HTTP %d %+v, want a translatable one", code, page)
	}
	const path = "/api/v1/modes/youtube/comments/translate"
	var got CommentTranslation
	asked := []string{"好看", "Great breakdown!", "no provider answers"}
	if code := call(t, c, "POST", path, CommentTranslation{Texts: asked}, &got); code != http.StatusOK || !slices.Equal(got.Texts, []string{"", "讲得真透彻！", ""}) {
		t.Fatalf("translate HTTP %d %+v", code, got)
	}
	if code := call(t, c, "POST", path, CommentTranslation{Texts: asked[2:]}, nil); code != http.StatusBadGateway {
		t.Fatalf("empty translation HTTP %d, want 502", code)
	}
}

func TestCommentTranslatable(t *testing.T) {
	for text, want := range map[string]bool{
		"So good": true, "かわいい": true, "진짜": true, "lol 哈": true,
		"好": false, "这个 AI 太强了": false, "😂😂 666": false, "": false,
	} {
		if got := shortComment(&env{}, ModeTikTok, dy.Comment{Text: text}).Translatable; got != want {
			t.Errorf("TikTok %q translatable = %v, want %v", text, got, want)
		}
	}
	if shortComment(&env{}, ModeDouyin, dy.Comment{Text: "So good"}).Translatable {
		t.Error("抖音 has no comment translation")
	}
}
