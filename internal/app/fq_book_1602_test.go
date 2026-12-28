// Copyright 2026 MyDouyin Authors
// SPDX-License-Identifier: Apache-2.0

package app

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"douyin/internal/fq"
)

// 书页质感, turned on in 排版, lays 双页's text on two sheets of paper on a
// desk, and is kept in the settings.
func TestFQBookPaper1602(t *testing.T) {
	a, tt, rd := openFlow1534(t, flowServer1534(t, nil, 40, 30), fqPageModeDouble, 1)
	at := func(x, y int) uint32 {
		r, g, b, _ := tt.Image().At(x, y).RGBA()
		return r + g + b
	}
	edge, mid := 6, 380
	plain := at(edge, mid)
	click(t, tt, "排版")
	click(t, tt, "开关书页质感")
	click(t, tt, "关闭排版")
	tt.Frame()
	if desk := at(edge, mid); desk >= plain {
		t.Fatalf("beside the book it is as light, %#x, as the page was, %#x", desk, plain)
	}
	left, ok := tt.Find(para1534("甲", 1))
	if x := rd.bookLayout.outerPadX; !ok || left.X < x-1 || x < fqBookMargin {
		t.Fatalf("text at %v, page's margin %v", left, x)
	}
	if !a.current().FQBookPaper {
		t.Fatal("not kept in the settings")
	}
	shot1534(t, tt, "book")
}

// A chapter's pictures are fetched as they come near, not all with it.
func TestFQPicturesLoadAsNeeded1602(t *testing.T) {
	paras := makeFQParagraphs(60, "图")
	paras[1] += `</p><img src="https://p6-novel-sign.byteimg.com/near.heic" img-width="800" img-height="400"/><p>`
	paras[58] += `</p><img src="https://p6-novel-sign.byteimg.com/far.heic" img-width="800" img-height="400"/><p>`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/reader/"+flowItem1534(1) {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, fqReaderHTMLChapter(flowBook1534, flowItem1534(1), "长夜行", "墨客", "第一章", "", "", paras, map[string]any{"order": 1}))
	}))
	t.Cleanup(srv.Close)
	a, tt := newFQTestApp(t, srv)
	tt.SetSize(1280, 760)
	a.fqPageMode = fqPageModeScroll
	a.switchMode(modeFanqie)
	var mu sync.Mutex
	asked := map[string]bool{}
	a.fq.img = newImages(func(u string) ([]byte, error) {
		mu.Lock()
		defer mu.Unlock()
		asked[u] = true
		return nil, errors.New("offline")
	}, a.post)
	got := func(name string) bool {
		mu.Lock()
		defer mu.Unlock()
		return asked["https://p6-novel-sign.byteimg.com/"+name+".heic"]
	}
	a.fqOpenChapter(fq.BuiltinSourceID, flowBook1534, flowItem1534(1), 1)
	rd := &a.fq.reader
	waitFQ(t, a, tt, func() bool { return rd.chapter != nil }, "the chapter")
	tt.Frame()
	waitFQ(t, a, tt, func() bool { return got("near") }, "the picture in view")
	if got("far") {
		t.Fatal("the picture at the chapter's end was fetched with it")
	}
	rd.scroll.Y = rd.scroll.MaxY
	tt.Frame()
	tt.Frame()
	waitFQ(t, a, tt, func() bool { return got("far") }, "the picture scrolled to")
}
