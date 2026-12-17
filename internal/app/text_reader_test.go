package app

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"douyin/internal/plugin"
)

// fakeChapterSource is an in-memory textChapterSource: books of numbered
// chapters, recording every progress upload.
type fakeChapterSource struct {
	mu        sync.Mutex
	chapters  map[string][]plugin.ChapterContent // bookID -> ordered chapters
	saved     []plugin.ChapterProgress
	failBooks map[string]error
	loads     int
}

func newFakeChapterSource() *fakeChapterSource {
	return &fakeChapterSource{chapters: map[string][]plugin.ChapterContent{}, failBooks: map[string]error{}}
}

// addBook registers count chapters "第N章" of bookID, with chain PrevID/NextID,
// Index/Total set. resumePara becomes the first chapter's payload position.
func (f *fakeChapterSource) addBook(bookID string, count int, resumePara int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]plugin.ChapterContent, count)
	for i := range count {
		ch := plugin.ChapterContent{
			BookID:     bookID,
			ItemID:     fmt.Sprintf("%s-ch%d", bookID, i+1),
			Title:      fmt.Sprintf("第%d章", i+1),
			Index:      i,
			Total:      count,
			Paragraphs: []string{"第一段正文。", "第二段正文。", "第三段正文。", "第四段正文。"},
		}
		if i > 0 {
			ch.PrevID = fmt.Sprintf("%s-ch%d", bookID, i)
		}
		if i+1 < count {
			ch.NextID = fmt.Sprintf("%s-ch%d", bookID, i+2)
		}
		if i == 0 {
			ch.Paragraph = resumePara
		}
		out[i] = ch
	}
	f.chapters[bookID] = out
}

func (f *fakeChapterSource) ReadChapter(_ context.Context, bookID, itemID string) (plugin.ChapterContent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.loads++
	if err := f.failBooks[bookID]; err != nil {
		return plugin.ChapterContent{}, err
	}
	chs := f.chapters[bookID]
	if len(chs) == 0 {
		return plugin.ChapterContent{}, fmt.Errorf("目录为空")
	}
	idx := 0
	if itemID != "" {
		idx = -1
		for i, ch := range chs {
			if ch.ItemID == itemID {
				idx = i
				break
			}
		}
		if idx < 0 {
			return plugin.ChapterContent{}, fmt.Errorf("目录里没有这一章")
		}
	}
	return chs[idx], nil
}

func (f *fakeChapterSource) SaveChapterProgress(_ context.Context, p plugin.ChapterProgress) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saved = append(f.saved, p)
	return nil
}

func (f *fakeChapterSource) savedCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.saved)
}

func (f *fakeChapterSource) lastSaved() (plugin.ChapterProgress, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.saved) == 0 {
		return plugin.ChapterProgress{}, false
	}
	return f.saved[len(f.saved)-1], true
}

// waitSaved blocks until a progress upload matching pred lands or the timeout hits.
func (f *fakeChapterSource) waitSaved(pred func(plugin.ChapterProgress) bool) (plugin.ChapterProgress, bool) {
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		f.mu.Lock()
		for _, sp := range f.saved {
			if pred(sp) {
				f.mu.Unlock()
				return sp, true
			}
		}
		f.mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}
	return plugin.ChapterProgress{}, false
}

// pumpTR drains a's posted queue until the reader finishes loading or the
// timeout hits.
func pumpTR(t *testing.T, a *app, rd *textReader) {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if !rd.loading {
			// Give a queued prefetch-post one more drain pass.
			select {
			case fn := <-a.posted:
				fn()
			default:
			}
			if !rd.loading {
				return
			}
		}
		select {
		case fn := <-a.posted:
			fn()
		case <-time.After(20 * time.Millisecond):
		}
	}
	t.Fatalf("reader still loading after pump")
}

func newTRTestApp() *app {
	return &app{posted: make(chan func(), 128)}
}

func TestTRParagraphRatioRoundTrip(t *testing.T) {
	if got := trScrollRatio(0, 0); got != 0 {
		t.Fatalf("empty scroll ratio = %v", got)
	}
	if got := trScrollRatio(50, 200); got != 0.25 {
		t.Fatalf("ratio = %v", got)
	}
	if got := trScrollRatio(400, 200); got != 1 {
		t.Fatalf("clamped ratio = %v", got)
	}
	if got := trParagraphForRatio(0.25, 5); got != 1 {
		t.Fatalf("paragraph for 0.25/5 = %d", got)
	}
	if got := trParagraphForRatio(2, 5); got != 4 {
		t.Fatalf("clamped paragraph = %d", got)
	}
	if got := trParagraphForRatio(0.5, 0); got != 0 {
		t.Fatalf("no paragraphs = %d", got)
	}
}

func TestTROpenChapterLoadsAndNavigates(t *testing.T) {
	a := newTRTestApp()
	src := newFakeChapterSource()
	src.addBook("b1", 5, 0)
	rd := newTextReader(0, 0)
	card := plugin.CatalogCard{ID: "b1", Title: "测试书"}

	a.trOpenBook(rd, src, card, "")
	pumpTR(t, a, rd)
	if rd.chapter == nil {
		t.Fatal("no chapter loaded")
	}
	if rd.itemID != "b1-ch1" {
		t.Fatalf("first chapter itemID = %q", rd.itemID)
	}
	if rd.chapter.Index != 0 || rd.chapter.Total != 5 {
		t.Fatalf("index/total = %d/%d", rd.chapter.Index, rd.chapter.Total)
	}

	// Forward chain through the payload's NextID.
	a.trStep(rd, src, 1)
	pumpTR(t, a, rd)
	if rd.itemID != "b1-ch2" {
		t.Fatalf("after step +1 itemID = %q", rd.itemID)
	}
	a.trStep(rd, src, -1)
	pumpTR(t, a, rd)
	if rd.itemID != "b1-ch1" {
		t.Fatalf("after step -1 itemID = %q", rd.itemID)
	}

	// First chapter has no previous: stepping back is a no-op.
	a.trStep(rd, src, -1)
	pumpTR(t, a, rd)
	if rd.itemID != "b1-ch1" {
		t.Fatalf("step -1 at first chapter moved to %q", rd.itemID)
	}
}

func TestTRNavigationFallsBackToTOC(t *testing.T) {
	a := newTRTestApp()
	src := newFakeChapterSource()
	src.addBook("b1", 4, 0)
	// Strip the payload chain: navigation must come from the table of contents.
	src.mu.Lock()
	for i := range src.chapters["b1"] {
		src.chapters["b1"][i].PrevID = ""
		src.chapters["b1"][i].NextID = ""
	}
	src.mu.Unlock()

	rd := newTextReader(0, 0)
	a.trOpenBook(rd, src, plugin.CatalogCard{ID: "b1"}, "")
	pumpTR(t, a, rd)
	rd.toc = []trTOCEntry{
		{ID: "b1-ch1", Title: "第1章", Index: 0},
		{ID: "b1-ch2", Title: "第2章", Index: 1},
		{ID: "b1-ch3", Title: "第3章", Index: 2},
		{ID: "b1-ch4", Title: "第4章", Index: 3},
	}
	prevID, nextID := rd.neighbors()
	if prevID != "" || nextID != "b1-ch2" {
		t.Fatalf("neighbors at ch1 = %q/%q", prevID, nextID)
	}
	a.trStep(rd, src, 1)
	pumpTR(t, a, rd)
	if rd.itemID != "b1-ch2" {
		t.Fatalf("toc step +1 itemID = %q", rd.itemID)
	}
	prevID, nextID = rd.neighbors()
	if prevID != "b1-ch1" || nextID != "b1-ch3" {
		t.Fatalf("neighbors at ch2 = %q/%q", prevID, nextID)
	}
}

func TestTRResumePositionAndDirtyTracking(t *testing.T) {
	a := newTRTestApp()
	src := newFakeChapterSource()
	src.addBook("b1", 3, 2) // server resume: chapter 1 at paragraph 2
	rd := newTextReader(0, 0)
	a.trOpenBook(rd, src, plugin.CatalogCard{ID: "b1"}, "")
	pumpTR(t, a, rd)

	if rd.pendingPara != 2 {
		t.Fatalf("resume paragraph = %d, want 2", rd.pendingPara)
	}
	// Explicit navigation overrides the payload position with the chapter top.
	a.trStep(rd, src, 1)
	pumpTR(t, a, rd)
	if rd.pendingPara != 0 {
		t.Fatalf("navigated chapter pendingPara = %d, want 0 (top)", rd.pendingPara)
	}

	// Simulate a scroll: dirty, and checkpoint uploads the current position.
	rd.restoredY = true
	rd.scroll.MaxY = 400
	rd.scroll.Y = 400 // at the end
	rd.lastY = 0
	para := rd.currentParagraphIndex()
	if para != 3 {
		t.Fatalf("end-of-chapter paragraph = %d, want 3", para)
	}
	rd.dirtyProgress = true
	a.trCheckpoint(rd, src)
	if rd.dirtyProgress {
		t.Fatal("checkpoint did not clear the dirty flag")
	}
	_, ok := src.waitSaved(func(p plugin.ChapterProgress) bool {
		return p.ItemID == "b1-ch2" && p.Paragraph == 3
	})
	if !ok {
		t.Fatalf("no progress uploaded for b1-ch2: %+v", src.saved)
	}
	if pos := rd.posMap["b1"]; pos.ItemID != "b1-ch2" || pos.Paragraph != 3 {
		t.Fatalf("in-session position = %+v", pos)
	}
}

func TestTRChapterSwitchFlushesOutgoingProgress(t *testing.T) {
	a := newTRTestApp()
	src := newFakeChapterSource()
	src.addBook("b1", 3, 0)
	rd := newTextReader(0, 0)
	a.trOpenBook(rd, src, plugin.CatalogCard{ID: "b1"}, "")
	pumpTR(t, a, rd)

	// Read a bit, then turn the chapter: the outgoing position must upload.
	rd.restoredY = true
	rd.scroll.MaxY = 200
	rd.scroll.Y = 100
	rd.lastY = rd.scroll.Y
	rd.dirtyProgress = true
	before := rd.itemID
	a.trStep(rd, src, 1)
	pumpTR(t, a, rd)

	_, ok := src.waitSaved(func(p plugin.ChapterProgress) bool {
		return p.ItemID == before
	})
	if !ok {
		t.Fatalf("chapter switch uploaded nothing for outgoing %q: %+v", before, src.saved)
	}
	if rd.itemID == before {
		t.Fatalf("never navigated, still on %q", rd.itemID)
	}
}

func TestTRLockedChapter(t *testing.T) {
	a := newTRTestApp()
	src := newFakeChapterSource()
	src.addBook("b1", 2, 0)
	src.mu.Lock()
	src.chapters["b1"][1].Locked = true
	src.chapters["b1"][1].Notice = "本章为付费章节"
	src.chapters["b1"][1].Paragraphs = nil
	src.mu.Unlock()

	rd := newTextReader(0, 0)
	a.trOpenBook(rd, src, plugin.CatalogCard{ID: "b1"}, "b1-ch2")
	pumpTR(t, a, rd)
	if rd.chapter == nil || !rd.chapter.Locked {
		t.Fatalf("chapter not marked locked: %+v", rd.chapter)
	}
	if rd.chapter.Notice != "本章为付费章节" {
		t.Fatalf("notice = %q", rd.chapter.Notice)
	}
	// Locked chapters still navigate back through their chain.
	a.trStep(rd, src, -1)
	pumpTR(t, a, rd)
	if rd.itemID != "b1-ch1" {
		t.Fatalf("step back from locked chapter = %q", rd.itemID)
	}
}

func TestTRErrorKeepsStateAndRetries(t *testing.T) {
	a := newTRTestApp()
	src := newFakeChapterSource()
	src.addBook("b1", 2, 0)
	src.failBooks["b1"] = fmt.Errorf("需要登录")

	rd := newTextReader(0, 0)
	a.trOpenBook(rd, src, plugin.CatalogCard{ID: "b1"}, "")
	pumpTR(t, a, rd)
	if rd.chapter != nil {
		t.Fatal("failed load kept a chapter")
	}
	if !strings.Contains(rd.err, "需要登录") {
		t.Fatalf("err = %q", rd.err)
	}

	delete(src.failBooks, "b1")
	a.trOpenChapter(rd, src, rd.itemID, -1)
	pumpTR(t, a, rd)
	if rd.chapter == nil {
		t.Fatalf("retry did not load: err %q", rd.err)
	}
}

func TestTRPrefetchNextChapter(t *testing.T) {
	a := newTRTestApp()
	src := newFakeChapterSource()
	src.addBook("b1", 3, 0)
	rd := newTextReader(0, 0)
	a.trOpenBook(rd, src, plugin.CatalogCard{ID: "b1"}, "")
	pumpTR(t, a, rd)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case fn := <-a.posted:
			fn()
		default:
		}
		if rd.prefetch != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if rd.prefetch == nil {
		t.Fatal("next chapter never prefetched")
	}
	if rd.prefetch.ItemID != "b1-ch2" {
		t.Fatalf("prefetched %q, want b1-ch2", rd.prefetch.ItemID)
	}
	// Opening the prefetched chapter serves it without another network round.
	before := src.loads
	a.trOpenChapter(rd, src, "b1-ch2", 0)
	if rd.loading {
		t.Fatal("prefetched chapter still loading")
	}
	if rd.chapter == nil || rd.chapter.ItemID != "b1-ch2" {
		t.Fatalf("chapter = %+v", rd.chapter)
	}
	if src.loads != before {
		t.Fatalf("prefetched chapter hit the network: loads %d -> %d", before, src.loads)
	}
	// Stepping back re-reads over the network, as the old prefetch is spent.
	a.trOpenChapter(rd, src, "b1-ch1", 0)
	pumpTR(t, a, rd)
	a.trOpenChapter(rd, src, "b1-ch2", 0)
	// The last chapter has no next: nothing new is asked for.
	a.trOpenChapter(rd, src, "b1-ch3", 0)
	pumpTR(t, a, rd)
	time.Sleep(50 * time.Millisecond)
	for {
		select {
		case fn := <-a.posted:
			fn()
		default:
			goto drained
		}
	}
drained:
	if rd.prefetching {
		t.Fatal("still prefetching at the last chapter")
	}
	if rd.prefetchID != "" {
		t.Fatalf("prefetch requested at last chapter: %q", rd.prefetchID)
	}
}

func TestTRProgressLabelAndPositions(t *testing.T) {
	rd := &textReader{}
	if rd.progressLabel() != "" {
		t.Fatalf("empty reader label = %q", rd.progressLabel())
	}
	rd.chapter = &plugin.ChapterContent{ItemID: "x", Index: 4, Total: 12}
	if got := rd.progressLabel(); !strings.Contains(got, "5") || !strings.Contains(got, "12") {
		t.Fatalf("label = %q", got)
	}
	// TOC fallback when the payload has no Total.
	rd.chapter = &plugin.ChapterContent{ItemID: "b-ch2", Index: 1}
	rd.toc = []trTOCEntry{{ID: "b-ch1"}, {ID: "b-ch2"}, {ID: "b-ch3"}}
	if got := rd.progressLabel(); !strings.Contains(got, "2") || !strings.Contains(got, "3") {
		t.Fatalf("toc label = %q", got)
	}
}

func TestTRInSessionPositionRestored(t *testing.T) {
	a := newTRTestApp()
	src := newFakeChapterSource()
	src.addBook("b1", 3, 0)
	rd := newTextReader(0, 0)
	card := plugin.CatalogCard{ID: "b1"}
	a.trOpenBook(rd, src, card, "")
	pumpTR(t, a, rd)

	// Move to chapter 2, scroll, flush — the in-session position remembers it.
	rd.restoredY = true
	rd.scroll.MaxY = 200
	rd.scroll.Y = 200
	rd.dirtyProgress = true
	a.trOpenChapter(rd, src, "b1-ch2", 0)
	pumpTR(t, a, rd)
	rd.restoredY = true
	rd.scroll.MaxY = 200
	rd.scroll.Y = 100
	rd.dirtyProgress = true
	a.trCheckpoint(rd, src)
	src.waitSaved(func(p plugin.ChapterProgress) bool { return p.ItemID == "b1-ch2" })

	// Reopening the book without an explicit chapter resumes the remembered one.
	rd2 := newTextReader(0, 0)
	rd2.posMap = rd.posMap // same session store, as one owner's reader keeps it
	a.trOpenBook(rd2, src, card, "")
	pumpTR(t, a, rd2)
	if rd2.itemID != "b1-ch2" {
		t.Fatalf("reopened at %q, want b1-ch2", rd2.itemID)
	}
}
