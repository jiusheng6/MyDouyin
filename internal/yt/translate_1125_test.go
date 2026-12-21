package yt

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// #1125: Japanese, kanji heavy as it is, goes to the translator for Chinese;
// only Chinese comes back as it is.
func TestTranslateSubtitlesSendsJapaneseNotChinese(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		fmt.Fprint(w, `[["这个视频太棒了","ja"]]`)
	}))
	defer server.Close()
	c := New(Config{HTTPClient: &http.Client{Transport: translateTestTransport{server}}})
	out, err := c.TranslateSubtitles(t.Context(), []SubtitleCue{{Text: "この動画最高です"}}, "zh-CN")
	if err != nil || out[0].Translated != "这个视频太棒了" || hits.Load() != 1 {
		t.Fatalf("Japanese: %v, %v, %d requests", out, err, hits.Load())
	}
	out, err = c.TranslateSubtitles(t.Context(), []SubtitleCue{{Text: "这个视频太棒了"}}, "zh-CN")
	if err != nil || out[0].Translated != "这个视频太棒了" || hits.Load() != 1 {
		t.Fatalf("Chinese: %v, %v, %d requests", out, err, hits.Load())
	}
}
