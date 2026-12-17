package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
	"douyin/internal/weread"
)

// wr_state.go is MyWXRead's desktop state: shelf/search/detail plus the shared
// generic text reader, over the pure-Go weread client (the same chain
// internal/core's wereadMode serves to TV/mobile).

const (
	wrRequestTimeout = 20 * time.Second
	wrImageMaxBytes  = 8 << 20
	wrSearchPageSize = 20
)

type wrRootKind uint8

const (
	wrRootShelf wrRootKind = iota
	wrRootSearch
)

type wrPageKind uint8

const (
	wrPageDetail wrPageKind = iota
	wrPageReader
)

type wrPage struct {
	kind   wrPageKind
	title  string
	bookID string
	detail *wrDetail
	reader *textReader
}

// wrDetail is one book's info and table of contents.
type wrDetail struct {
	info     *weread.BookInfo
	chapters []weread.ChapterInfo
	loading  bool
	loaded   bool
	err      string
	gen      int
	scroll   ui.ScrollState
}

// wrSearchState is one query's result list.
type wrSearchState struct {
	query   string
	items   []weread.SearchBook
	loaded  bool
	loading bool
	err     string
	gen     int
	offset  int
	hasMore bool
	scroll  ui.ScrollState
}

type wrShelfState struct {
	items   []weread.ShelfBook
	loaded  bool
	loading bool
	err     string
	gen     int
	scroll  ui.ScrollState
}

type wrApp struct {
	client *weread.Client
	err    string
	img    *images

	root  wrRootKind
	stack []*wrPage

	shelf  wrShelfState
	search wrSearchState

	searchQuery string
	searchBox   ui.Handle

	authOpen    bool
	cookieInput string
	cookieBox   ui.Handle
	authBusy    bool
	authErr     string
	authGen     int

	user     *weread.WebUser
	userAt   time.Time
	userGen  int
	userBusy bool

	reader *textReader // the shared session: detail keeps the position when the reader closes
}

func (x *wrApp) top() *wrPage {
	if x == nil || len(x.stack) == 0 {
		return nil
	}
	return x.stack[len(x.stack)-1]
}

func (x *wrApp) push(pg *wrPage) {
	if x == nil || pg == nil {
		return
	}
	x.stack = append(x.stack, pg)
}

func (x *wrApp) inputFocused(c *ui.Context) bool {
	if x == nil {
		return false
	}
	return c.Focused(x.searchBox) || (x.authOpen && c.Focused(x.cookieBox))
}

func (a *app) wrDir() string {
	if a.settingsFile == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(a.settingsFile), "weread")
}

// ensureWR lazily creates the MyWXRead state and pure-Go weread client on
// first entry into MyWXRead mode.
func (a *app) ensureWR() *wrApp {
	if a.wr != nil {
		return a.wr
	}
	x := &wrApp{}
	profilePath := ""
	if dir := a.wrDir(); dir != "" {
		profilePath = filepath.Join(dir, "weread-session.json")
	}
	newClient := a.newWRClient
	if newClient == nil {
		newClient = func(opts weread.Options) (*weread.Client, error) {
			return weread.NewClient(opts)
		}
	}
	cl, err := newClient(weread.Options{ProfilePath: profilePath})
	if err != nil {
		x.err = err.Error()
	} else {
		x.client = cl
		x.initImages(a)
	}
	a.wr = x
	return x
}

func (x *wrApp) initImages(a *app) {
	if x == nil {
		return
	}
	hc := &http.Client{Timeout: 15 * time.Second}
	im := newImages(func(rawURL string) ([]byte, error) {
		u, err := url.Parse(strings.TrimSpace(wrCoverURL(rawURL)))
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			return nil, errors.New("weread: invalid cover url")
		}
		if testing.Testing() {
			host := u.Hostname()
			if host != "127.0.0.1" && host != "localhost" && host != "::1" {
				return nil, fmt.Errorf("weread: external image disabled in unit test")
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", pluginWebUserAgent)
		req.Header.Set("Referer", "https://weread.qq.com/")
		resp, err := hc.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("weread image http %d", resp.StatusCode)
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, wrImageMaxBytes+1))
		if err != nil {
			return nil, err
		}
		if len(data) > wrImageMaxBytes {
			return nil, errors.New("weread: image too large")
		}
		return data, nil
	}, a.post)
	if a.cacheDir != "" {
		im.cacheDir = filepath.Join(a.cacheDir, "weread-covers")
	}
	im.releasePixels = a.win != nil
	x.img = im
}

// wrCoverURL normalizes the CDN cover path the API returns.
func wrCoverURL(cover string) string {
	cover = strings.TrimSpace(cover)
	if strings.HasPrefix(cover, "//") {
		return "https:" + cover
	}
	return cover
}

// wrChapterSource adapts the weread client to the generic reader, mirroring
// wereadMode.Chapter/SaveProgress in internal/core.
type wrChapterSource struct {
	client *weread.Client
}

func (s wrChapterSource) chapterAt(ctx context.Context, bookID, itemID string) (weread.ChapterInfo, int, []weread.ChapterInfo, error) {
	chapters, err := s.client.ChapterInfosWeb(ctx, bookID)
	if err != nil {
		return weread.ChapterInfo{}, -1, nil, err
	}
	if len(chapters) == 0 {
		return weread.ChapterInfo{}, -1, nil, errors.New("目录为空")
	}
	idx := 0
	if itemID != "" {
		idx = -1
		for i, ch := range chapters {
			if strconv.Itoa(ch.ChapterUID) == itemID {
				idx = i
				break
			}
		}
		if idx < 0 {
			return weread.ChapterInfo{}, -1, nil, errors.New("目录里没有这一章")
		}
	}
	return chapters[idx], idx, chapters, nil
}

func (s wrChapterSource) ReadChapter(ctx context.Context, bookID, itemID string) (plugin.ChapterContent, error) {
	if strings.TrimSpace(bookID) == "" {
		return plugin.ChapterContent{}, errors.New("缺少 book")
	}
	meta, idx, chapters, err := s.chapterAt(ctx, bookID, strings.TrimSpace(itemID))
	if err != nil {
		return plugin.ChapterContent{}, err
	}
	out := plugin.ChapterContent{
		BookID: bookID, ItemID: strconv.Itoa(meta.ChapterUID), Title: meta.Title,
		Index: idx, Total: len(chapters),
	}
	if idx > 0 {
		out.PrevID = strconv.Itoa(chapters[idx-1].ChapterUID)
	}
	if idx+1 < len(chapters) {
		out.NextID = strconv.Itoa(chapters[idx+1].ChapterUID)
	}
	paras, err := s.client.ChapterTextWeb(ctx, bookID, meta.ChapterUID)
	if err != nil {
		return plugin.ChapterContent{}, err
	}
	if len(paras) == 0 {
		out.Locked = true
		out.Notice = "这一章需要在微信读书里购买或开通会员后才能读"
	} else {
		out.Paragraphs = paras
	}
	return out, nil
}

func (s wrChapterSource) SaveChapterProgress(ctx context.Context, p plugin.ChapterProgress) error {
	if p.BookID == "" || p.ItemID == "" {
		return errors.New("缺少 bookId 或 itemId")
	}
	uid, err := strconv.Atoi(p.ItemID)
	if err != nil {
		return errors.New("itemId 不是章节号")
	}
	return s.client.ReadProgressUpload(ctx, p.BookID, uid, 0, 0, p.Paragraph)
}

func (x *wrApp) chapterSource() textChapterSource {
	if x == nil || x.client == nil {
		return nil
	}
	return wrChapterSource{client: x.client}
}

// --- loading ---

func (a *app) wrEnsureActiveLoaded() {
	x := a.ensureWR()
	if x == nil || x.client == nil {
		return
	}
	if top := x.top(); top != nil {
		if top.kind == wrPageDetail && top.detail != nil && !top.detail.loaded && !top.detail.loading && top.detail.err == "" {
			a.wrLoadDetail(x, top, false)
		}
		return
	}
	if x.root == wrRootShelf && !x.shelf.loaded && !x.shelf.loading && x.shelf.err == "" {
		a.wrLoadShelf(x, false)
	}
	if _, web := x.client.AuthState(); web && x.user == nil && !x.userBusy {
		a.wrRefreshUser(x)
	}
}

func (a *app) wrLoadShelf(x *wrApp, force bool) {
	if x == nil || x.client == nil || x.shelf.loading {
		return
	}
	if force {
		x.shelf.gen++
		x.shelf.items = nil
		x.shelf.loaded = false
	}
	x.shelf.loading = true
	x.shelf.err = ""
	gen := x.shelf.gen
	cl := x.client
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), wrRequestTimeout)
		books, err := cl.Shelf(ctx)
		cancel()
		a.post(func() {
			if a.wr != x || x.shelf.gen != gen {
				return
			}
			x.shelf.loading = false
			if err != nil {
				x.shelf.err = err.Error()
				return
			}
			x.shelf.loaded = true
			x.shelf.err = ""
			x.shelf.items = books
		})
	}()
}

func (a *app) wrLoadSearch(x *wrApp, more bool) {
	if x == nil || x.client == nil || x.search.loading {
		return
	}
	st := &x.search
	offset := 0
	if more {
		if !st.hasMore {
			return
		}
		offset = st.offset
	} else {
		st.gen++
		st.items = nil
		st.offset = 0
		st.hasMore = false
	}
	st.loading = true
	st.err = ""
	gen := st.gen
	q := st.query
	cl := x.client
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), wrRequestTimeout)
		books, err := cl.SearchWeb(ctx, q, wrSearchPageSize, offset)
		cancel()
		a.post(func() {
			if a.wr != x || st.gen != gen {
				return
			}
			st.loading = false
			if err != nil {
				st.err = err.Error()
				return
			}
			st.loaded = true
			st.err = ""
			st.items = append(st.items, books...)
			st.offset = offset + len(books)
			st.hasMore = len(books) >= wrSearchPageSize
		})
	}()
}

func (a *app) wrSearch(x *wrApp, raw string) {
	q := strings.TrimSpace(raw)
	if x == nil || q == "" {
		return
	}
	x.root = wrRootSearch
	x.search.query = q
	for len(x.stack) > 0 {
		a.wrPop()
	}
	a.wrLoadSearch(x, false)
}

func (a *app) wrOpenBook(x *wrApp, bookID, title string) {
	bookID = strings.TrimSpace(bookID)
	if x == nil || bookID == "" {
		return
	}
	if top := x.top(); top != nil && top.kind == wrPageDetail && top.bookID == bookID {
		return
	}
	pg := &wrPage{kind: wrPageDetail, title: title, bookID: bookID, detail: &wrDetail{}}
	x.push(pg)
	a.wrLoadDetail(x, pg, false)
}

func (a *app) wrLoadDetail(x *wrApp, pg *wrPage, force bool) {
	if x == nil || x.client == nil || pg == nil || pg.detail == nil {
		return
	}
	d := pg.detail
	if d.loading {
		return
	}
	if force {
		d.gen++
		d.info = nil
		d.chapters = nil
		d.loaded = false
	}
	d.loading = true
	d.err = ""
	gen := d.gen
	bookID := pg.bookID
	cl := x.client
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), wrRequestTimeout)
		defer cancel()
		info, infoErr := cl.BookInfoWeb(ctx, bookID)
		chapters, chErr := cl.ChapterInfosWeb(ctx, bookID)
		a.post(func() {
			if a.wr != x || pg.detail != d || d.gen != gen {
				return
			}
			d.loading = false
			if infoErr != nil && chErr != nil {
				d.err = infoErr.Error()
				return
			}
			d.loaded = true
			d.err = ""
			if infoErr == nil {
				d.info = info
			}
			if chErr == nil {
				d.chapters = chapters
			} else if len(d.chapters) == 0 {
				d.err = chErr.Error()
			}
		})
	}()
}

// wrOpenReader opens the book's reader at chapterUID ("" = the remembered or
// first chapter).
func (a *app) wrOpenReader(x *wrApp, pg *wrPage, chapterUID string) {
	if x == nil || pg == nil || pg.bookID == "" {
		return
	}
	src := x.chapterSource()
	if src == nil {
		return
	}
	if x.reader == nil {
		x.reader = newTextReader(a.trFontSize, a.trLineHeightPc)
	}
	rd := x.reader
	if cur := x.top(); cur != nil && cur.kind == wrPageReader && cur.reader == rd && rd.bookID == pg.bookID && chapterUID == rd.itemID {
		return
	}
	title := pg.title
	if pg.detail != nil && pg.detail.info != nil && pg.detail.info.Title != "" {
		title = pg.detail.info.Title
	}
	card := wrCardFor(pg.bookID, title, pg.detail)
	rpg := &wrPage{kind: wrPageReader, title: title, bookID: pg.bookID, reader: rd}
	x.push(rpg)
	sameBook := rd.bookID == pg.bookID
	switch {
	case sameBook && chapterUID != "":
		a.trOpenChapter(rd, src, chapterUID, 0)
	case sameBook:
		// Re-entering the same book keeps the open chapter.
		if rd.chapter == nil && !rd.loading {
			a.trOpenChapter(rd, src, chapterUID, -1)
		}
	default:
		a.trOpenBook(rd, src, card, chapterUID)
	}
	a.wrReaderSyncTOC(x, pg, rd)
}

func wrCardFor(bookID, title string, d *wrDetail) (card plugin.CatalogCard) {
	card.ID = bookID
	card.Title = title
	if d != nil && d.info != nil {
		if d.info.Title != "" {
			card.Title = d.info.Title
		}
		card.PosterURL = wrCoverURL(d.info.Cover)
		card.Description = d.info.Intro
	}
	return card
}

// wrReaderSyncTOC copies the detail's chapter list into the reader's drawer.
func (a *app) wrReaderSyncTOC(x *wrApp, pg *wrPage, rd *textReader) {
	if pg == nil || pg.detail == nil || rd == nil {
		return
	}
	chs := pg.detail.chapters
	if len(chs) == 0 {
		return
	}
	out := make([]trTOCEntry, 0, len(chs))
	for i, ch := range chs {
		out = append(out, trTOCEntry{
			ID:    strconv.Itoa(ch.ChapterUID),
			Title: strings.TrimSpace(onOff(ch.Title != "", ch.Title, fmt.Sprintf("第 %d 章", i+1))),
			Index: i,
			Paid:  ch.Paid == 1,
		})
	}
	rd.toc = out
	rd.tocErr = ""
	rd.tocLoading = false
}

func (a *app) wrPop() bool {
	x := a.wr
	if x == nil || len(x.stack) == 0 {
		return false
	}
	top := x.stack[len(x.stack)-1]
	x.stack[len(x.stack)-1] = nil
	x.stack = x.stack[:len(x.stack)-1]
	if top.kind == wrPageReader && x.chapterSource() != nil {
		a.trCheckpoint(top.reader, x.chapterSource())
		// Keep the detail's TOC in sync for re-entry; the reader session stays
		// on x.reader so reopening the same book resumes where it stopped.
	}
	return true
}

func (a *app) wrEscape() {
	x := a.wr
	if x == nil {
		return
	}
	if x.authOpen {
		x.authOpen = false
		return
	}
	if x.reader != nil && x.reader.tocOpen {
		x.reader.tocOpen = false
		return
	}
	a.wrPop()
}

// wrSuspend checkpoints reading progress when leaving MyWXRead mode.
func (a *app) wrSuspend() {
	if a.wr != nil {
		a.wrCloseLogin()
		if src := a.wr.chapterSource(); src != nil {
			a.trCheckpoint(a.wr.reader, src)
		}
		if a.wr.img != nil {
			a.wr.img.clear()
		}
	}
	a.dropPicture(modeWeread)
}

func (a *app) wrClose() {
	a.wrSuspend()
	a.wr = nil
}
