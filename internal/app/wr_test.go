package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"douyin/internal/plugin"
	"douyin/internal/weread"
)

// wr_test.go drives the desktop MyWXRead chain against a fake weread.qq.com:
// shelf/search/detail loads, the generic reader opens chapters through the
// client adapter, and reading scroll flushes progress upstream.

type fakeWRServer struct {
	mu       sync.Mutex
	progress []wrReadProgress
	chapters map[string][]weread.ChapterInfo
}

type wrReadProgress struct {
	BookID     string `json:"bookId"`
	ChapterUID int    `json:"chapterUid"`
	Progress   int    `json:"progress"`
}

func newFakeWRServer() *fakeWRServer {
	return &fakeWRServer{
		chapters: map[string][]weread.ChapterInfo{
			"b1": {
				{ChapterUID: 1, ChapterIdx: 1, Title: "第一章 开始"},
				{ChapterUID: 2, ChapterIdx: 2, Title: "第二章 深入", Paid: 1},
				{ChapterUID: 3, ChapterIdx: 3, Title: "第三章 结尾"},
			},
		},
	}
}

func (f *fakeWRServer) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/web/user":
			if !strings.Contains(r.Header.Get("Cookie"), "wr_vid") {
				json.NewEncoder(w).Encode(map[string]interface{}{"errCode": -2012})
				return
			}
			json.NewEncoder(w).Encode(map[string]interface{}{
				"errCode": 0, "userVid": 42, "name": "读者甲",
			})
		case r.URL.Path == "/web/shelf/sync":
			json.NewEncoder(w).Encode(map[string]interface{}{
				"errCode": 0,
				"books": []map[string]interface{}{
					{"bookId": "b1", "title": "测试之书", "author": "作者甲", "cover": "https://c", "finished": 1},
				},
				"bookProgress": []map[string]interface{}{
					{"bookId": "b1", "progress": 30, "chapterUid": 2},
				},
			})
		case r.URL.Path == "/web/search/global":
			json.NewEncoder(w).Encode(map[string]interface{}{
				"books": []map[string]interface{}{
					{"bookId": "b1", "title": "测试之书", "author": "作者甲", "category": "小说"},
				},
			})
		case r.URL.Path == "/web/book/info":
			json.NewEncoder(w).Encode(map[string]interface{}{
				"errCode": 0, "bookId": "b1", "title": "测试之书", "author": "作者甲",
				"intro": "简介文本", "format": "txt", "totalWords": 12345, "category": "小说",
			})
		case r.URL.Path == "/web/book/chapterInfos":
			body, _ := io.ReadAll(r.Body)
			var req struct {
				BookIDs []string `json:"bookIds"`
			}
			json.Unmarshal(body, &req)
			bookID := "b1"
			if len(req.BookIDs) > 0 {
				bookID = req.BookIDs[0]
			}
			updated := []map[string]interface{}{}
			for _, ch := range f.chapters[bookID] {
				updated = append(updated, map[string]interface{}{
					"chapterUid": ch.ChapterUID, "chapterIdx": ch.ChapterIdx,
					"title": ch.Title, "paid": ch.Paid,
				})
			}
			json.NewEncoder(w).Encode(map[string]interface{}{
				"errCode": 0,
				"data": []map[string]interface{}{
					{"bookId": bookID, "updated": updated},
				},
			})
		case strings.HasPrefix(r.URL.Path, "/web/book/chapter/"):
			// Every fragment empty: locked chapters, as the real server answers.
			w.Write([]byte("{}"))
		case r.URL.Path == "/web/book/read":
			body, _ := io.ReadAll(r.Body)
			var rp wrReadProgress
			json.Unmarshal(body, &rp)
			f.mu.Lock()
			f.progress = append(f.progress, rp)
			f.mu.Unlock()
			json.NewEncoder(w).Encode(map[string]interface{}{"errCode": 0})
		default:
			w.Write([]byte("{}"))
		}
	})
}

func (f *fakeWRServer) progressCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.progress)
}

func (f *fakeWRServer) lastProgress() (wrReadProgress, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.progress) == 0 {
		return wrReadProgress{}, false
	}
	return f.progress[len(f.progress)-1], true
}

// wrTestBed is one fake-server-backed app in MyWXRead mode.
type wrTestBed struct {
	a  *app
	fs *fakeWRServer
}

func newWRTestApp(t *testing.T) *wrTestBed {
	t.Helper()
	fs := newFakeWRServer()
	srv := httptest.NewServer(fs.handler())
	t.Cleanup(srv.Close)
	a := withRoots(&app{
		pages:  []*page{stub("推荐", 1)},
		posted: make(chan func(), 256),
	})
	a.mode = modeWeread
	a.newWRClient = func(opts weread.Options) (*weread.Client, error) {
		opts.WebBase = srv.URL
		return weread.NewClient(opts)
	}
	return &wrTestBed{a: a, fs: fs}
}

// wait pumps posted callbacks and frames until pred holds.
func (b *wrTestBed) wait(t *testing.T, what string, pred func() bool) {
	t.Helper()
	for range 200 {
		for {
			select {
			case fn := <-b.a.posted:
				fn()
			default:
				goto drained
			}
		}
	drained:
		if pred() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// Shelf loads through the client; picking a book opens its detail.
func TestWRShelfLoadsAndDetailOpens(t *testing.T) {
	b := newWRTestApp(t)
	x := b.a.ensureWR()
	if x == nil || x.client == nil {
		t.Fatal("no client")
	}
	x.client.ImportCookie("wr_vid=42; wr_skey=abc")
	b.a.wrEnsureActiveLoaded()
	b.wait(t, "shelf", func() bool { return x.shelf.loaded })
	if len(x.shelf.items) != 1 || x.shelf.items[0].Title != "测试之书" || x.shelf.items[0].ReadProgress != 30 {
		t.Fatalf("shelf = %+v", x.shelf.items)
	}
	b.a.wrOpenBook(x, "b1", "测试之书")
	top := x.top()
	if top == nil || top.kind != wrPageDetail {
		t.Fatal("no detail pushed")
	}
	b.wait(t, "detail", func() bool { return top.detail.loaded })
	if len(top.detail.chapters) != 3 {
		t.Fatalf("chapters = %v", top.detail.chapters)
	}
	if top.detail.info == nil || top.detail.info.Title != "测试之书" {
		t.Fatalf("info = %+v", top.detail.info)
	}
}

// Search routes to results through /web/search/global.
func TestWRSearchLoads(t *testing.T) {
	b := newWRTestApp(t)
	x := b.a.ensureWR()
	x.client.ImportCookie("wr_vid=42; wr_skey=abc")
	b.a.wrSearch(x, "测试")
	b.wait(t, "search", func() bool { return x.search.loaded })
	if len(x.search.items) != 1 || x.search.items[0].BookID != "b1" {
		t.Fatalf("search = %+v", x.search.items)
	}
	if x.root != wrRootSearch {
		t.Fatalf("root = %v", x.root)
	}
}

// Opening a chapter runs the full adapter chain; empty fragments mark it
// locked with the purchase notice, and the TOC drawer lists all chapters.
func TestWRReaderOpensLockedChapterWithTOC(t *testing.T) {
	b := newWRTestApp(t)
	x := b.a.ensureWR()
	x.client.ImportCookie("wr_vid=42; wr_skey=abc")
	b.a.wrOpenBook(x, "b1", "测试之书")
	pg := x.top()
	b.wait(t, "detail", func() bool { return pg.detail.loaded })
	b.a.wrOpenReader(x, pg, "1")
	top := x.top()
	if top == nil || top.kind != wrPageReader || top.reader == nil {
		t.Fatal("no reader page")
	}
	rd := top.reader
	b.wait(t, "chapter", func() bool { return rd.chapter != nil && !rd.loading })
	if rd.chapter.Title != "第一章 开始" {
		t.Fatalf("chapter title = %q", rd.chapter.Title)
	}
	if !rd.chapter.Locked || rd.chapter.Notice == "" {
		t.Fatalf("chapter not locked: %+v", rd.chapter)
	}
	if rd.chapter.PrevID != "" || rd.chapter.NextID != "2" {
		t.Fatalf("nav = prev %q next %q", rd.chapter.PrevID, rd.chapter.NextID)
	}
	if len(rd.toc) != 3 || rd.toc[1].Title != "第二章 深入" || !rd.toc[1].Paid {
		t.Fatalf("toc = %+v", rd.toc)
	}
}

// Chapter switching keeps index navigation with prev/next derived from the
// server's chapter list.
func TestWRReaderNavigatesChapters(t *testing.T) {
	b := newWRTestApp(t)
	x := b.a.ensureWR()
	x.client.ImportCookie("wr_vid=42; wr_skey=abc")
	b.a.wrOpenBook(x, "b1", "测试之书")
	pg := x.top()
	b.wait(t, "detail", func() bool { return pg.detail.loaded })
	b.a.wrOpenReader(x, pg, "1")
	rd := x.top().reader
	b.wait(t, "ch1", func() bool { return rd.chapter != nil })
	src := x.chapterSource()
	b.a.trOpenChapter(rd, src, "2", 0)
	b.wait(t, "ch2", func() bool {
		return rd.chapter != nil && rd.chapter.ItemID == "2" && !rd.loading
	})
	if rd.chapter.Title != "第二章 深入" || rd.chapter.PrevID != "1" || rd.chapter.NextID != "3" {
		t.Fatalf("ch2 = %+v", rd.chapter)
	}
}

// Cookie import verifies through /web/user and flips the session chip.
func TestWRCookieImportFlow(t *testing.T) {
	b := newWRTestApp(t)
	x := b.a.ensureWR()
	if wrSignedIn(x.client) {
		t.Fatal("signed in before import")
	}
	x.authOpen = true
	x.cookieInput = "curl 'https://weread.qq.com/' -H 'cookie: wr_vid=42; wr_skey=abc'"
	b.a.wrSubmitCookieImport()
	b.wait(t, "import", func() bool { return !x.authBusy })
	if x.authErr != "" {
		t.Fatalf("authErr = %q", x.authErr)
	}
	if !wrSignedIn(x.client) {
		t.Fatal("not signed in after import")
	}
	if x.user == nil || x.user.VID != 42 {
		t.Fatalf("user = %+v", x.user)
	}
	if x.authOpen {
		t.Fatal("dialog still open")
	}
	b.a.wrLogout()
	if wrSignedIn(x.client) {
		t.Fatal("logout did not clear")
	}
}

// Bad cookies keep the dialog open with the paste hint.
func TestWRCookieImportRejectsBadCookie(t *testing.T) {
	b := newWRTestApp(t)
	x := b.a.ensureWR()
	x.authOpen = true
	x.cookieInput = "wr_skey=abc" // no wr_vid
	b.a.wrSubmitCookieImport()
	if x.authErr == "" {
		t.Fatal("no error for vid-less cookie")
	}
	if wrSignedIn(x.client) {
		t.Fatal("signed in with bad cookie")
	}
}

// Escape closes the auth dialog before popping pages; the reader page's pop
// checkpoints and returns to detail.
func TestWREscapeLayers(t *testing.T) {
	b := newWRTestApp(t)
	x := b.a.ensureWR()
	x.client.ImportCookie("wr_vid=42; wr_skey=abc")
	b.a.wrOpenBook(x, "b1", "测试之书")
	pg := x.top()
	b.wait(t, "detail", func() bool { return pg.detail.loaded })
	b.a.wrOpenReader(x, pg, "1")
	if x.top() == nil || x.top().kind != wrPageReader {
		t.Fatal("no reader")
	}
	rd := x.top().reader
	rd.tocOpen = true
	b.a.wrEscape()
	if rd.tocOpen {
		t.Fatal("escape did not close the drawer")
	}
	b.a.wrEscape()
	if x.top() == nil || x.top().kind != wrPageDetail {
		t.Fatalf("after escape top = %+v", x.top())
	}
	b.a.wrEscape()
	if x.top() != nil {
		t.Fatalf("stack not empty: %+v", x.top())
	}
}

// Suspend checkpoints an open chapter when the mode is left.
func TestWRSuspendCheckpointsProgress(t *testing.T) {
	b := newWRTestApp(t)
	x := b.a.ensureWR()
	x.client.ImportCookie("wr_vid=42; wr_skey=abc")
	b.a.wrOpenBook(x, "b1", "测试之书")
	pg := x.top()
	b.wait(t, "detail", func() bool { return pg.detail.loaded })
	b.a.wrOpenReader(x, pg, "1")
	rd := x.top().reader
	b.wait(t, "chapter", func() bool { return rd.chapter != nil && !rd.loading })
	rd.scroll.MaxY = 400
	rd.scroll.Y = 300 // 75%
	rd.lastMoveAt = time.Now().Add(-10 * time.Second)
	b.a.wrSuspend()
	b.wait(t, "upload", func() bool { return b.fs.progressCount() > 0 })
	p, ok := b.fs.lastProgress()
	if !ok || p.BookID != "b1" || p.ChapterUID != 1 {
		t.Fatalf("progress = %+v", p)
	}
	// Locked chapters have no paragraphs, so the position uploads as 0;
	// the paragraph ratio math itself is covered in text_reader_test.go.
}

// The client adapter turns API chapters into textChapterSource payloads.
func TestWRChapterSourceAdapter(t *testing.T) {
	b := newWRTestApp(t)
	x := b.a.ensureWR()
	x.client.ImportCookie("wr_vid=42; wr_skey=abc")
	src := x.chapterSource()
	if src == nil {
		t.Fatal("no source")
	}
	cc, err := src.ReadChapter(context.Background(), "b1", "2")
	if err != nil {
		t.Fatal(err)
	}
	if cc.Title != "第二章 深入" || cc.Index != 1 || cc.Total != 3 {
		t.Fatalf("cc = %+v", cc)
	}
	if cc.PrevID != "1" || cc.NextID != "3" {
		t.Fatalf("nav prev %q next %q", cc.PrevID, cc.NextID)
	}
	if !cc.Locked {
		t.Fatal("empty fragments should read locked")
	}
	if _, err := src.ReadChapter(context.Background(), "b1", "999"); err == nil {
		t.Fatal("unknown chapter silently read")
	}
	if err := src.SaveChapterProgress(context.Background(), plugin.ChapterProgress{BookID: "b1", ItemID: "1", Paragraph: 4}); err != nil {
		t.Fatalf("save: %v", err)
	}
	p, ok := b.fs.lastProgress()
	if !ok || p.BookID != "b1" || p.ChapterUID != 1 || p.Progress != 4 {
		t.Fatalf("uploaded progress = %+v", p)
	}
}
