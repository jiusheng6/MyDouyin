// Copyright 2026 MyDouyin Authors
// SPDX-License-Identifier: Apache-2.0

package fq

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"
)

// #1104: Fanqie app markup keeps pictures in mixed <p> paragraphs, standalone
// <div>/<figure> blocks, single-quoted attributes, data-src, and width/height fallbacks.
func TestAppMarkupMixedAndStandalonePictures1104(t *testing.T) {
	markup := `<html><body>` +
		`<p idx="10">第一步看图：<img src='https://p9-novel-sign.byteimg.com/p1.heic?a=1&amp;b=2' width='800' height='600'/>再看说明。</p>` +
		`<div class="bodyPic"><img data-src="//p3-novel-sign.byteimg.com/p2.heic" data-width="1000" data-height="500"/></div>` +
		`<figure><img src="https://p6-novel-sign.byteimg.com/p3.heic" img-width="1200" img-height="1800"/></figure>` +
		`<p idx="20">尾段文字。</p>` +
		`</body></html>`

	paras, idxs, images := appMarkupToParagraphs(markup)
	wantParas := []string{"第一步看图：", "", "再看说明。", "", "", "尾段文字。"}
	if !slices.Equal(paras, wantParas) {
		t.Fatalf("paragraphs = %q, want %q", paras, wantParas)
	}
	if len(idxs) != len(paras) || idxs[0] != 10 || idxs[1] != 10 || idxs[2] != 10 || idxs[5] != 20 {
		t.Fatalf("indices = %v", idxs)
	}
	if len(images) != 3 {
		t.Fatalf("images = %+v, want 3", images)
	}
	wantImgs := map[int]ChapterImage{
		1: {URL: "https://p9-novel-sign.byteimg.com/p1.heic?a=1&b=2", Ratio: 0.75},
		3: {URL: "https://p3-novel-sign.byteimg.com/p2.heic", Ratio: 0.5},
		4: {URL: "https://p6-novel-sign.byteimg.com/p3.heic", Ratio: 1.5},
	}
	for idx, want := range wantImgs {
		got, ok := images[idx]
		if !ok || got.URL != want.URL || math.Abs(got.Ratio-want.Ratio) > 0.002 {
			t.Errorf("images[%d] = %+v (ok=%v), want %+v", idx, got, ok, want)
		}
	}
}

// Pure comic chapters with no <p> tags at all still preserve every panel image.
func TestAppMarkupPureComicWithoutParagraphTags1104(t *testing.T) {
	markup := `<div class="comic"><img src="https://p9.byteimg.com/panel1.heic" width="1200" height="2400"/></div>` +
		`<div class="comic"><img data-src="https://p9.byteimg.com/panel2.heic" img-width="1200" img-height="3600"/></div>`

	paras, _, images := appMarkupToParagraphs(markup)
	if !slices.Equal(paras, []string{"", ""}) {
		t.Fatalf("paragraphs = %q, want two empty image slots", paras)
	}
	if len(images) != 2 || images[0].URL != "https://p9.byteimg.com/panel1.heic" || images[0].Ratio != 2.0 ||
		images[1].URL != "https://p9.byteimg.com/panel2.heic" || images[1].Ratio != 3.0 {
		t.Fatalf("images = %+v", images)
	}
}

// #1104: Fanqie web fallback extracts chapter illustrations into ChapterContent.Images
// while keeping PUA decoding and ad-block filtering intact, and older disk-cached
// chapters (web Format=0 or app Format=1) refetch cleanly.
func TestWebChapterExtractsPicturesAndRefetchesLegacyCache1104(t *testing.T) {
	const bookID = "7200000000000001104"
	const itemID = "7200000000000011104"

	var webHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/reader/"+itemID {
			http.NotFound(w, r)
			return
		}
		webHits.Add(1)
		content := `<div class="ad-banner"><img src="https://ad.example/banner.jpg"/></div>` +
			`<p>第一章正文。<img src="https://p9-novel-sign.byteimg.com/w1.heic" img-width="800" img-height="400"/></p>` +
			`<div class="bodyPic"><img data-src="//p3-novel-sign.byteimg.com/w2.heic" width="1000" height="1500"/></div>` +
			`<p>结尾段落。</p>`
		fmt.Fprintf(w, `<html><script>window.__INITIAL_STATE__={"reader":{"chapterData":{"bookId":%q,"itemId":%q,"title":"第一章","content":%q}}};</script></html>`,
			bookID, itemID, content)
	}))
	defer srv.Close()

	cfg := DefaultConfig(t.TempDir())
	cfg.DisableOHG = true
	cfg.DisableAppChannel = true
	cfg.QPS, cfg.Burst = 100, 100
	cfg.WebBaseURL = srv.URL
	cfg.HTTPClient = srv.Client()

	svc, err := NewService(cfg)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	// Seed an old Format=0 web-cached chapter (pre-fix, images stripped).
	if err := svc.cache.PutChapter(BuiltinSourceID, bookID, itemID, &ChapterContent{
		BookID:     bookID,
		ItemID:     itemID,
		Title:      "第一章",
		Paragraphs: []string{"旧缓存无图"},
		SourceName: SourceWeb,
		Format:     0,
	}); err != nil {
		t.Fatalf("PutChapter legacy web: %v", err)
	}

	ch, err := svc.Chapter(context.Background(), BuiltinSourceID, bookID, itemID, false)
	if err != nil {
		t.Fatalf("Chapter: %v", err)
	}
	if webHits.Load() != 1 {
		t.Fatalf("expected legacy web cache to refetch, hits=%d", webHits.Load())
	}
	if ch.Format != chapterPicturesFormat {
		t.Fatalf("Format = %d, want %d", ch.Format, chapterPicturesFormat)
	}
	wantParas := []string{"第一章正文。", "", "", "结尾段落。"}
	if !slices.Equal(ch.Paragraphs, wantParas) {
		t.Fatalf("paragraphs = %q, want %q", ch.Paragraphs, wantParas)
	}
	if len(ch.Images) != 2 ||
		ch.Images[1].URL != "https://p9-novel-sign.byteimg.com/w1.heic" || math.Abs(ch.Images[1].Ratio-0.5) > 0.002 ||
		ch.Images[2].URL != "https://p3-novel-sign.byteimg.com/w2.heic" || math.Abs(ch.Images[2].Ratio-1.5) > 0.002 {
		t.Fatalf("images = %+v", ch.Images)
	}

	// Second read hits disk cache without refetching.
	ch2, err := svc.Chapter(context.Background(), BuiltinSourceID, bookID, itemID, false)
	if err != nil {
		t.Fatalf("Chapter cached: %v", err)
	}
	if webHits.Load() != 1 || len(ch2.Images) != 2 {
		t.Fatalf("expected cache hit with 2 images, hits=%d images=%+v", webHits.Load(), ch2.Images)
	}

	// Seed an old Format=1 app-cached chapter (pre-fix mixed-<p> drop) and verify it refetches too.
	if err := svc.cache.PutChapter(BuiltinSourceID, bookID, itemID, &ChapterContent{
		BookID:     bookID,
		ItemID:     itemID,
		Title:      "第一章",
		Paragraphs: []string{"旧 app 缓存"},
		SourceName: SourceApp,
		Format:     chapterFormat,
	}); err != nil {
		t.Fatalf("PutChapter legacy app: %v", err)
	}
	ch3, err := svc.Chapter(context.Background(), BuiltinSourceID, bookID, itemID, false)
	if err != nil {
		t.Fatalf("Chapter after app Format=1: %v", err)
	}
	if webHits.Load() != 2 || len(ch3.Images) != 2 {
		t.Fatalf("expected legacy app Format=1 cache to refetch, hits=%d images=%+v", webHits.Load(), ch3.Images)
	}
}
