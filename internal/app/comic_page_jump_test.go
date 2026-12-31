package app

import (
	"fmt"
	"image"
	"testing"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

// comicVolume is a reader open at the first of n pages whose sizes the source
// does not tell, with none of their pictures in.
func comicVolume(t *testing.T, n int) (*ui.Tester, *app, *pluginApp, *pluginComicReaderState) {
	t.Helper()
	a := &app{}
	p := &pluginApp{id: "comic", img: &images{m: map[string]*picture{}}}
	r := &pluginComicReaderState{jumpToPage: -1, toolbarVisible: true, bookTitle: "长卷"}
	r.chapter.ChapterID = "vol-1"
	for i := range n {
		url := fmt.Sprint("page-", i)
		p.img.m["@read:"+url] = &picture{}
		r.chapter.Pages = append(r.chapter.Pages, plugin.ComicPage{Index: i, URL: url})
	}
	pg := &pluginPage{kind: pluginPageComicReader, comicReader: r}
	tt := ui.NewTester(func(c *ui.Context) { a.pluginComicReaderView(c, p, pg) }, 1200, 800)
	tt.Frame()
	return tt, a, p, r
}

// comicPageTop is how far below the toolbar page idx begins.
func comicPageTop(r *pluginComicReaderState, idx int) float32 {
	y, _ := comicWebtoonPageOffsetY(r.pageHeights, idx, 62)
	return y - r.scroll.Y - 62
}

func TestComicKeepsPageWhenTurnedToStrip(t *testing.T) {
	tt, _, p, r := comicVolume(t, 200)
	for _, from := range []string{"单页", "双页"} {
		if err := tt.Click(from); err != nil {
			t.Fatal(err)
		}
		r.pageIdx = 99
		tt.Frame()
		if err := tt.Click("条漫"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if p.comic.readMode != comicReadWebtoon || r.pageIdx != 99 || comicPageTop(r, 99) != 0 {
			t.Errorf("%s to 条漫 showed page %d, page 100 begins at %g", from, r.pageIdx+1, comicPageTop(r, 99))
		}
	}
}

// A chapter resumed at page 100 stays there while the pictures above come in
// taller than the room kept for them, and as the toolbar and the window change.
func TestComicStripHoldsPageAsLayoutChanges(t *testing.T) {
	tt, _, p, r := comicVolume(t, 200)
	r.jumpToPage = 99
	tt.Frame()
	if r.pageIdx != 99 || comicPageTop(r, 99) != 0 {
		t.Fatalf("resumed at page %d, page 100 begins at %g", r.pageIdx+1, comicPageTop(r, 99))
	}
	for i := range 60 {
		pic := p.img.m[fmt.Sprint("@read:page-", i)]
		pic.bmp = ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 10, 30)))
	}
	tt.Frame()
	if r.pageIdx != 99 || comicPageTop(r, 99) != 0 {
		t.Errorf("pictures above moved the reader to page %d, page 100 begins at %g", r.pageIdx+1, comicPageTop(r, 99))
	}
	r.toolbarVisible = false
	tt.Frame()
	if r.pageIdx != 99 || comicPageTop(r, 99) != 62 { // where it was on the screen
		t.Errorf("hiding the toolbar moved the reader to page %d", r.pageIdx+1)
	}
	r.toolbarVisible = true
	tt.SetSize(700, 900)
	tt.Frame()
	if top := comicPageTop(r, 99); r.pageIdx != 99 || top < -1 || top > 1 {
		t.Errorf("resizing moved the reader to page %d, page 100 begins at %g", r.pageIdx+1, top)
	}
}

func TestComicJumpsToTypedPage(t *testing.T) {
	tt, _, p, r := comicVolume(t, 200)
	jump := func(counter, typed string) {
		t.Helper()
		if err := tt.Click(counter); err != nil {
			t.Fatalf("%v; texts=%q", err, tt.Texts())
		}
		tt.Type(typed)
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
	}
	for _, mode := range []comicReadMode{comicReadWebtoon, comicReadSingle, comicReadDual} {
		p.comic.readMode = mode
		r.pageIdx, r.scroll.Y, r.jumpToPage = 0, 0, -1
		tt.Frame()
		jump("1/200", "100")
		if r.pageIdx != 99 || !tt.HasText("100/200") || r.pageEdit {
			t.Fatalf("mode %d: 100 went to page %d, still typing %v; texts=%q", mode, r.pageIdx+1, r.pageEdit, tt.Texts())
		}
		if mode == comicReadWebtoon && comicPageTop(r, 99) != 0 {
			t.Errorf("page 100 begins %g below the top", comicPageTop(r, 99))
		}
		jump("100/200", "999")
		if r.pageIdx != 199 {
			t.Errorf("mode %d: 999 went to page %d, not the last", mode, r.pageIdx+1)
		}
		jump("200/200", "0")
		if r.pageIdx != 0 {
			t.Errorf("mode %d: 0 went to page %d, not the first", mode, r.pageIdx+1)
		}
	}
}

// Keys typed in the page box move its caret, not the pages, and Escape leaves
// the box alone.
func TestComicPageBoxKeepsItsKeys(t *testing.T) {
	tt, _, p, r := comicVolume(t, 200)
	p.comic.readMode = comicReadSingle
	r.pageIdx = 49
	tt.Frame()
	if err := tt.Click("50/200"); err != nil {
		t.Fatal(err)
	}
	tt.Type("12")
	tt.Key(0, ui.KeyLeft)
	tt.Key(0, ui.KeyRight)
	tt.Key(0, ui.KeyBackspace)
	if r.pageIdx != 49 || !r.pageEdit || r.pageDraft != "1" {
		t.Fatalf("typing turned to page %d (box open %v, holds %q)", r.pageIdx+1, r.pageEdit, r.pageDraft)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if r.pageIdx != 49 || r.pageEdit {
		t.Errorf("Escape left page %d, box open %v", r.pageIdx+1, r.pageEdit)
	}
}
