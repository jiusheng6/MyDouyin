package app

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

// text_reader.go is the generic long-form text chapter reader shared by every
// mode that serves chapters: plugin modes declaring the "reader" capability
// (plugin.ChapterReader) and the built-in MyWXRead mode. It is deliberately
// leaner than fq_reader.go: open, read, turn chapters, keep progress.

const (
	trProgressDebounce = 4 * time.Second
	trPreloadKeyPrev   = -1
	trPreloadKeyNext   = 1
)

// textChapterSource is one mode's way into its chapters, the desktop mirror of
// core's chapterServer: wereadMode.Chapter/SaveProgress or the plugin
// runtime's plugin.ChapterReader.
type textChapterSource interface {
	ReadChapter(ctx context.Context, bookID, itemID string) (plugin.ChapterContent, error)
	SaveChapterProgress(ctx context.Context, p plugin.ChapterProgress) error
}

// pluginChapterSource adapts a plugin runtime implementing plugin.ChapterReader.
type pluginChapterSource struct {
	inner plugin.ChapterReader
}

func (s pluginChapterSource) ReadChapter(ctx context.Context, bookID, itemID string) (plugin.ChapterContent, error) {
	return s.inner.ReadChapter(ctx, bookID, itemID)
}

func (s pluginChapterSource) SaveChapterProgress(ctx context.Context, p plugin.ChapterProgress) error {
	return s.inner.SaveChapterProgress(ctx, p)
}

// chapterReaderOf answers inst as a textChapterSource when it implements the
// plugin.ChapterReader contract.
func chapterReaderOf(inst plugin.Instance) textChapterSource {
	if inst == nil {
		return nil
	}
	if r, ok := inst.(plugin.ChapterReader); ok {
		return pluginChapterSource{inner: r}
	}
	return nil
}

// trTOCEntry is one chapter row in the reader's table of contents.
type trTOCEntry struct {
	ID    string
	Title string
	Index int
	Paid  bool
}

// textReader is the per-book reading session of one owner (a plugin mode page
// or the MyWXRead mode). All fields mutate on the UI thread.
type textReader struct {
	bookID string
	card   plugin.CatalogCard // what the user opened, for the header & TOC reloads

	itemID  string // currently loading or loaded chapter id
	chapter *plugin.ChapterContent
	loading bool
	err     string
	gen     int

	// resume paragraph from the chapter payload, applied after first layout
	pendingPara   int
	restoredY     bool
	scroll        ui.ScrollState
	lastY         float32
	lastMoveAt    time.Time
	dirtyProgress bool
	lastSavedPara int

	// one-shot next chapter prefetch
	prefetchID    string
	prefetch      *plugin.ChapterContent
	prefetchErr   error
	prefetching   bool
	prefetchFor   int // reader gen the prefetch belongs to
	prefetchTimer *time.Timer

	// table of contents drawer
	tocOpen    bool
	toc        []trTOCEntry
	tocLoading bool
	tocErr     string
	tocGen     int
	tocScroll  ui.ScrollState

	// typography (per-session; seeded from the shared settings)
	fontSize     int
	lineHeightPc int

	// in-memory last positions per book, survive a close within the session
	posBookID string
	posMap    map[string]trPosition
}

// trPosition is where one book was left, keyed bookID.
type trPosition struct {
	ItemID    string
	Paragraph int
	At        time.Time
}

func newTextReader(fontSize, lineHeightPc int) *textReader {
	return &textReader{
		pendingPara:  -1,
		fontSize:     clampTRFontSize(fontSize),
		lineHeightPc: clampTRLineHeightPct(lineHeightPc),
		posMap:       map[string]trPosition{},
	}
}

func (rd *textReader) active() bool { return rd != nil && (rd.itemID != "" || rd.loading) }

// trScrollRatio is how far the scroll position is through the chapter, 0..1.
func trScrollRatio(y, maxY float32) float64 {
	if maxY <= 0.5 {
		return 0
	}
	r := float64(y) / float64(maxY)
	return max(0, min(1, r))
}

// trParagraphForRatio maps a scroll ratio back onto a paragraph index.
func trParagraphForRatio(ratio float64, paras int) int {
	if paras <= 0 {
		return 0
	}
	idx := int(math.Round(max(0, min(1, ratio)) * float64(paras-1)))
	return max(0, min(paras-1, idx))
}

// currentParagraphIndex is the paragraph the scroll position reads as.
func (rd *textReader) currentParagraphIndex() int {
	if rd == nil || rd.chapter == nil || len(rd.chapter.Paragraphs) == 0 {
		return 0
	}
	return trParagraphForRatio(trScrollRatio(rd.scroll.Y, rd.scroll.MaxY), len(rd.chapter.Paragraphs))
}

// progressLabel is "12 / 340" for the chapter counter, "" without a chapter.
func (rd *textReader) progressLabel() string {
	if rd == nil || rd.chapter == nil {
		return ""
	}
	total := rd.chapter.Total
	if total <= 0 {
		total = len(rd.toc)
	}
	if total <= 0 {
		return ""
	}
	idx := rd.chapter.Index + 1
	if idx <= 0 && len(rd.toc) > 0 {
		for i, e := range rd.toc {
			if e.ID == rd.chapter.ItemID {
				idx = i + 1
				break
			}
		}
	}
	if idx <= 0 {
		idx = 1
	}
	return tl(fmt.Sprintf("第 %d / %d 章", idx, total))
}

// neighbors answers the adjacent chapter ids: the payload's own when it
// carries them, else the loaded table of contents.
func (rd *textReader) neighbors() (prevID, nextID string) {
	if rd == nil || rd.chapter == nil {
		return "", ""
	}
	prevID = strings.TrimSpace(rd.chapter.PrevID)
	nextID = strings.TrimSpace(rd.chapter.NextID)
	if (prevID == "" || nextID == "") && len(rd.toc) > 0 {
		for i, e := range rd.toc {
			if e.ID != rd.chapter.ItemID {
				continue
			}
			if prevID == "" && i > 0 {
				prevID = rd.toc[i-1].ID
			}
			if nextID == "" && i+1 < len(rd.toc) {
				nextID = rd.toc[i+1].ID
			}
			break
		}
	}
	return prevID, nextID
}

// --- chapter loading ---

// trOpenBook resets rd for bookID and starts at itemID ("" = first chapter,
// or the in-session position when no explicit chapter was asked).
func (a *app) trOpenBook(rd *textReader, src textChapterSource, card plugin.CatalogCard, itemID string) {
	if rd == nil {
		return
	}
	rd.bookID = strings.TrimSpace(card.ID)
	rd.card = card
	if rd.posMap == nil {
		rd.posMap = map[string]trPosition{}
	}
	if itemID == "" {
		if pos, ok := rd.posMap[rd.bookID]; ok {
			itemID = pos.ItemID
		}
	}
	rd.toc, rd.tocErr, rd.tocLoading = nil, "", false
	rd.tocGen++
	rd.tocOpen = false
	a.trOpenChapter(rd, src, itemID, -1)
}

// trOpenChapter loads itemID of rd.bookID (empty itemID means the book's
// first chapter), flushing progress of the outgoing chapter first. targetPara
// >= 0 overrides the payload's resume position.
func (a *app) trOpenChapter(rd *textReader, src textChapterSource, itemID string, targetPara int) {
	if rd == nil || src == nil {
		return
	}
	sameChapter := rd.chapter != nil && rd.itemID == itemID && itemID != ""
	if rd.chapter != nil && rd.itemID != "" && !sameChapter {
		a.trCheckpoint(rd, src)
	}
	rd.gen++
	gen := rd.gen
	itemID = strings.TrimSpace(itemID)
	rd.itemID = itemID
	rd.chapter = nil
	rd.loading = true
	rd.err = ""
	rd.pendingPara = targetPara // -1 keeps the payload's resume position
	rd.restoredY = false
	rd.scroll = ui.ScrollState{}
	rd.lastY = 0
	rd.lastMoveAt = time.Time{}
	rd.dirtyProgress = false
	rd.lastSavedPara = -1
	// A completed prefetch answering this very chapter short-circuits the
	// network read; anything else is dropped as the generation turns.
	var warm *plugin.ChapterContent
	if rd.prefetch != nil && rd.prefetchID == itemID {
		warm = rd.prefetch
	}
	rd.prefetch, rd.prefetchErr, rd.prefetchID, rd.prefetching = nil, nil, "", false
	rd.prefetchFor = gen
	if rd.prefetchTimer != nil {
		rd.prefetchTimer.Stop()
		rd.prefetchTimer = nil
	}
	if warm != nil {
		cp := *warm
		rd.loading = false
		rd.chapter = &cp
		rd.itemID = cp.ItemID
		if rd.pendingPara < 0 {
			rd.pendingPara = cp.Paragraph
		}
		a.trPrefetchNext(rd, src)
		return
	}
	bookID := rd.bookID
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), pluginRequestTimeout)
		ch, err := src.ReadChapter(ctx, bookID, itemID)
		cancel()
		a.post(func() {
			if rd.gen != gen {
				return
			}
			rd.loading = false
			if err != nil {
				rd.err = err.Error()
				return
			}
			cp := ch
			rd.chapter = &cp
			rd.itemID = cp.ItemID
			rd.err = ""
			if rd.pendingPara < 0 {
				rd.pendingPara = cp.Paragraph
			}
			rd.dirtyProgress = false
			a.trPrefetchNext(rd, src)
		})
	}()
}

// trStep turns to the previous or next chapter.
func (a *app) trStep(rd *textReader, src textChapterSource, delta int) {
	if rd == nil || rd.chapter == nil {
		return
	}
	prevID, nextID := rd.neighbors()
	switch {
	case delta < 0 && prevID != "":
		a.trOpenChapter(rd, src, prevID, 0)
	case delta > 0 && nextID != "":
		a.trOpenChapter(rd, src, nextID, 0)
	}
}

// trPrefetchNext warms the next chapter in the background; trOpenChapter
// cannot reuse it across a gen change, but a completed prefetch answering the
// very id being opened short-circuits the network.
func (a *app) trPrefetchNext(rd *textReader, src textChapterSource) {
	if rd == nil || src == nil || rd.chapter == nil {
		return
	}
	_, nextID := rd.neighbors()
	nextID = strings.TrimSpace(nextID)
	if nextID == "" || nextID == rd.prefetchID {
		return
	}
	rd.prefetchID = nextID
	rd.prefetching = true
	rd.prefetch = nil
	rd.prefetchErr = nil
	gen := rd.gen
	bookID := rd.bookID
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), pluginRequestTimeout)
		ch, err := src.ReadChapter(ctx, bookID, nextID)
		cancel()
		a.post(func() {
			if rd.gen != gen || rd.prefetchID != nextID {
				return
			}
			rd.prefetching = false
			if err != nil {
				rd.prefetchErr = err
				return
			}
			cp := ch
			rd.prefetch = &cp
		})
	}()
}

// --- progress persistence ---

// trProgressNow uploads the current position once. Locked chapters and
// chapters that never restored still save: locking is per-edition and the
// position matters to the user regardless.
func (a *app) trProgressNow(rd *textReader, src textChapterSource) {
	if rd == nil || src == nil || rd.chapter == nil {
		return
	}
	para := rd.currentParagraphIndex()
	p := plugin.ChapterProgress{
		BookID:    rd.chapter.BookID,
		ItemID:    rd.chapter.ItemID,
		Paragraph: para,
		Offset:    int(math.Round(trScrollRatio(rd.scroll.Y, rd.scroll.MaxY) * 1000)),
	}
	if p.BookID == "" {
		p.BookID = rd.bookID
	}
	if p.ItemID == "" {
		return
	}
	if rd.posMap == nil {
		rd.posMap = map[string]trPosition{}
	}
	rd.posMap[rd.bookID] = trPosition{ItemID: p.ItemID, Paragraph: para, At: time.Now()}
	rd.dirtyProgress = false
	rd.lastSavedPara = para
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		_ = src.SaveChapterProgress(ctx, p)
		cancel()
	}()
}

// trCheckpoint flushes pending progress: chapter switch, reader exit, suspend.
func (a *app) trCheckpoint(rd *textReader, src textChapterSource) {
	if rd == nil || rd.chapter == nil {
		return
	}
	if !rd.dirtyProgress && rd.lastSavedPara == rd.currentParagraphIndex() {
		return
	}
	a.trProgressNow(rd, src)
}

// trTrackScroll marks the position dirty as the user scrolls and schedules
// the debounced upload. Called every frame the reader is drawn.
func (a *app) trTrackScroll(c *ui.Context, rd *textReader, src textChapterSource) {
	if rd == nil || rd.chapter == nil || rd.loading {
		return
	}
	y := rd.scroll.Y
	if math.Abs(float64(y-rd.lastY)) > 1 {
		rd.lastY = y
		rd.lastMoveAt = c.Now()
		rd.dirtyProgress = true
	}
	if !rd.dirtyProgress || rd.lastMoveAt.IsZero() {
		return
	}
	left := trProgressDebounce - c.Now().Sub(rd.lastMoveAt)
	if left > 0 {
		c.After(left)
		return
	}
	a.trProgressNow(rd, src)
}

// --- view ---

func (a *app) trModalBlocked() bool {
	return a.settingsOpen || a.upd.dialogOpen || a.picViewer.open || a.quitConfirmOpen || a.hubUI.open || a.dl.open
}

// trFonts is the generic reader's typography, seeded from the same clamps the
// Fanqie reader uses so both surfaces feel alike.
func clampTRFontSize(v int) int { return clampFQFontSize(v) }

func clampTRLineHeightPct(v int) int { return clampFQLineHeightPct(v) }

func trLineHeightFloat(pct int) float32 {
	return float32(clampTRLineHeightPct(pct)) / 100
}

// trView renders the reader full-width inside the owner's content region.
// chrome is drawn by the owner (its own top bar); the view adds the chapter
// bar, body, bottom nav and the TOC drawer. back pops the reader.
func (a *app) trView(c *ui.Context, rd *textReader, src textChapterSource, keyPrefix string, back func(), openAuth func()) {
	if rd == nil {
		return
	}
	winW, winH := a.roomSize(c)
	fontSize := float32(clampTRFontSize(rd.fontSize))
	lineH := trLineHeightFloat(rd.lineHeightPc)
	pageW := min(float32(760), max(280, winW-a.pageLeft()-96))
	sidePad := max(20, (winW-a.pageLeft()-pageW)/2)

	// First-layout restore of the resume position.
	if rd.chapter != nil && !rd.restoredY {
		if sb := rd.scroll.Bounds(c); sb.H > 40 && rd.scroll.MaxY > 0.5 {
			if rd.pendingPara > 0 && len(rd.chapter.Paragraphs) > 1 {
				frac := float32(rd.pendingPara) / float32(len(rd.chapter.Paragraphs)-1)
				rd.scroll.Y = max(0, min(rd.scroll.MaxY, frac*rd.scroll.MaxY))
			} else {
				rd.scroll.Y = 0
			}
			rd.lastY = rd.scroll.Y
			rd.restoredY = true
			rd.dirtyProgress = false
			rd.lastSavedPara = rd.currentParagraphIndex()
		} else if rd.scroll.MaxY <= 0.5 {
			c.AnimationFrame()
		}
	}
	a.trTrackScroll(c, rd, src)

	// Keyboard: ←/→ turn chapters, PgUp/PgDn scroll, Space scrolls down.
	inputActive := c.FocusTakesText()
	if !inputActive && !a.trModalBlocked() && rd.chapter != nil {
		prevID, nextID := rd.neighbors()
		if prevID != "" && c.Shortcut(0, ui.KeyLeft) {
			a.trOpenChapter(rd, src, prevID, 0)
		}
		if nextID != "" && c.Shortcut(0, ui.KeyRight) {
			a.trOpenChapter(rd, src, nextID, 0)
		}
		step := max(float32(120), winH-220)
		if c.Shortcut(0, ui.KeyPageUp) {
			rd.scroll.Y = max(0, rd.scroll.Y-step)
		}
		if c.Shortcut(0, ui.KeyPageDown) || c.Shortcut(0, ui.KeySpace) {
			rd.scroll.Y = min(rd.scroll.MaxY, rd.scroll.Y+step)
		}
	}

	prevID, nextID := rd.neighbors()

	body := ui.Column(c.Key(keyPrefix + "-tr-body")).Grow(1).MinHeight(0)
	body.Children(func() {
		a.trChapterBar(c, rd, src, keyPrefix, back)
		switch {
		case rd.loading && rd.chapter == nil:
			ui.Box(c.Key(keyPrefix + "-tr-loading")).Grow(1).Center().Children(func() {
				ui.Text(c, tl("正在加载章节…")).FontSize(13).TextColor(pal.muted)
			})
		case rd.err != "" && rd.chapter == nil:
			a.trErrorCard(c, rd, src, keyPrefix, openAuth)
		case rd.chapter != nil:
			a.trChapterBody(c, rd, keyPrefix, fontSize, lineH, sidePad)
			a.trBottomBar(c, rd, src, keyPrefix, prevID, nextID)
		default:
			ui.Box(c.Key(keyPrefix + "-tr-empty")).Grow(1).Center().Children(func() {
				ui.Text(c, tl("选择一章开始阅读")).FontSize(13).TextColor(pal.muted)
			})
		}
	})
	if rd.tocOpen {
		a.trTOCDrawer(c, rd, src, keyPrefix, winW, winH)
	}
}

// trChapterBar is the strip above the text: back, TOC toggle, title, counter.
func (a *app) trChapterBar(c *ui.Context, rd *textReader, src textChapterSource, keyPrefix string, back func()) {
	ui.Row(c.Key(keyPrefix+"-tr-bar")).Height(44).PaddingX(12).Gap(8).AlignItems(ui.Center).
		Background(pal.raised).BorderWidth(0, 0, 1, 0).BorderColor(pal.hairline).Children(func() {
		if back != nil {
			if iconButton(c.Key(keyPrefix+"-tr-back"), iconBack, 17, pal.muted, "返回").Clicked() {
				a.trCheckpoint(rd, src)
				back()
			}
		}
		tb := ui.ButtonBase(c.Key(keyPrefix+"-tr-toc")).Row().Height(30).PaddingX(10).Gap(6).Radius(8).
			AlignItems(ui.Center).FocusRing(false).Label(tl("目录")).
			Background(onOff(rd.tocOpen, pal.press, pal.pillBg)).Border(1, pal.pillBorder)
		tb.Children(func() {
			ui.Icon(c, iconGrid).Size(13, 13).TextColor(onOff(rd.tocOpen, pal.accent, pal.text))
			ui.Text(c, tl("目录")).FontSize(12).FontWeight(600).TextColor(onOff(rd.tocOpen, pal.accent, pal.text)).SingleLine()
		})
		if tb.Clicked() {
			rd.tocOpen = !rd.tocOpen
		}

		title := ""
		if rd.chapter != nil {
			title = rd.chapter.Title
		}
		if title == "" {
			title = rd.card.Title
		}
		ui.Box(c).Grow(1).Shrink(1).MinWidth(0).Center().Children(func() {
			rawText(c, title).FontSize(14).FontWeight(600).TextColor(pal.strong).SingleLine().MaxWidth(520)
		})
		if label := rd.progressLabel(); label != "" {
			rawText(c, label).FontSize(11.5).TextColor(pal.muted).SingleLine().Shrink(0)
		}
		if rd.prefetching {
			ui.Text(c, tl("预载中")).FontSize(10.5).TextColor(pal.faint).SingleLine().Shrink(0)
		}
		a.trTypoControls(c, rd, keyPrefix)
	})
}

// trTypoControls is the font size stepper pair on the chapter bar.
func (a *app) trTypoControls(c *ui.Context, rd *textReader, keyPrefix string) {
	ui.Row(c).Gap(2).AlignItems(ui.Center).Shrink(0).Children(func() {
		step := func(key string, icon *ui.SVG, delta int, label string) {
			b := ui.ButtonBase(c.Key(keyPrefix+key)).Size(26, 26).Radius(7).Center().FocusRing(false).
				Label(tl(label)).Background(onOff(false, pal.hover, pal.pillBg)).Border(1, pal.hairline)
			b.Children(func() {
				ui.Icon(c, icon).Size(13, 13).TextColor(pal.text)
			})
			if b.Clicked() {
				n := clampTRFontSizeLoose(rd.fontSize + delta)
				if n != rd.fontSize {
					rd.fontSize = n
					a.trFontSize = n
					a.saveSettings()
				}
			}
		}
		ui.Text(c, tl("字号")).FontSize(11).TextColor(pal.faint).SingleLine()
		step("-tr-font-dec", iconMinus, -1, "减小字号")
		rawText(c, strconv.Itoa(rd.fontSize)).FontSize(11.5).FontWeight(600).TextColor(pal.text).SingleLine()
		step("-tr-font-inc", iconPlus, 1, "增大字号")
	})
}

func clampTRFontSizeLoose(v int) int { return max(fqMinFontSize, min(fqMaxFontSize, v)) }

// trChapterBody renders the scrollable paragraphs, or the locked notice.
func (a *app) trChapterBody(c *ui.Context, rd *textReader, keyPrefix string, fontSize, lineH, sidePad float32) {
	ch := rd.chapter
	if ch.Locked {
		ui.Box(c.Key(keyPrefix + "-tr-locked")).Grow(1).Center().Padding(40).Children(func() {
			ui.Column(c).Width(420).Gap(12).Padding(24, 28).Radius(14).
				Background(pal.raised).Border(1, pal.cardBorder).Children(func() {
				ui.Text(c, tl("本章未解锁")).FontSize(15).FontWeight(700).TextColor(pal.strong)
				notice := strings.TrimSpace(ch.Notice)
				if notice == "" {
					notice = "这一章需要购买或开通会员后才能阅读"
				}
				rawText(c, notice).FontSize(13).LineHeight(1.55).TextColor(pal.muted)
			})
		})
		return
	}
	sc := ui.Scroll(c.Key(keyPrefix+"-tr-scroll:"+ch.ItemID)).Grow(1).MinHeight(0).
		TrackScroll(&rd.scroll).Padding(0, sidePad, 0, sidePad)
	sc.Children(func() {
		ui.Column(c.Key(keyPrefix+"-tr-hdr")).Padding(32, 0, 20, 0).Gap(8).Children(func() {
			if strings.TrimSpace(ch.Title) != "" {
				rawText(c, ch.Title).FontSize(fontSize + 6).FontWeight(700).TextColor(pal.strong).LineHeight(1.3)
			}
			if rd.card.Title != "" && rd.card.Title != ch.Title {
				rawText(c, rd.card.Title).FontSize(12).TextColor(pal.muted).SingleLine()
			}
			ui.Box(c).Width(40).Height(2).Radius(1).Margin(4, 0, 0, 0).Background(pal.accent.Alpha(0.45))
		})
		paraGap := fontSize * 0.72
		for i, p := range ch.Paragraphs {
			idx := i
			text := strings.TrimSpace(p)
			row := ui.Box(c.Key(idx)).Padding(0, 0, paraGap, 0)
			row.Children(func() {
				if text == "" {
					ui.Box(c).Height(fontSize * 0.5)
					return
				}
				rawText(c, text).FontSize(fontSize).LineHeight(lineH).TextColor(pal.text).
					Selectable().SelectionColor(pal.accent.Alpha(0.28))
			})
		}
		ui.Box(c.Key(keyPrefix + "-tr-tail")).Height(48)
	})
}

// trBottomBar is the chapter navigation strip under the text.
func (a *app) trBottomBar(c *ui.Context, rd *textReader, src textChapterSource, keyPrefix, prevID, nextID string) {
	ui.Row(c.Key(keyPrefix+"-tr-nav")).Height(48).PaddingX(14).Gap(10).AlignItems(ui.Center).
		BorderWidth(0, 0, 1, 0).BorderColor(pal.hairline).Children(func() {
		nav := func(key, id, label string, icon *ui.SVG, delta int) {
			nb := ui.ButtonBase(c.Key(keyPrefix+key)).Row().Height(32).PaddingX(14).Gap(6).Radius(9).
				AlignItems(ui.Center).FocusRing(false).Label(tl(label)).Disabled(id == "")
			if id == "" {
				nb.Opacity(0.38)
			}
			nb.Background(pal.pillBg).Border(1, pal.pillBorder)
			nb.Children(func() {
				if delta < 0 {
					ui.Icon(c, icon).Size(13, 13).TextColor(pal.text)
				}
				ui.Text(c, tl(label)).FontSize(12.5).FontWeight(600).TextColor(pal.text).SingleLine()
				if delta > 0 {
					ui.Icon(c, icon).Size(13, 13).TextColor(pal.text)
				}
			})
			if nb.Clicked() && id != "" {
				a.trOpenChapter(rd, src, id, 0)
			}
		}
		nav("-tr-prev", prevID, "上一章", iconBack, -1)
		ui.Box(c).Grow(1)
		if rd.dirtyProgress {
			ui.Text(c, tl("进度待同步")).FontSize(10.5).TextColor(pal.faint).SingleLine()
		}
		ui.Box(c).Grow(1)
		nav("-tr-next", nextID, "下一章", iconNext, 1)
	})
}

// trErrorCard is the chapter load failure panel, with the login guide when
// the mode can sign in.
func (a *app) trErrorCard(c *ui.Context, rd *textReader, src textChapterSource, keyPrefix string, openAuth func()) {
	ui.Box(c.Key(keyPrefix + "-tr-err")).Grow(1).Center().Padding(40).Children(func() {
		ui.Column(c).Width(min(440, 580)).Gap(12).Padding(24, 28).Radius(14).
			Background(pal.raised).Border(1, pal.cardBorder).Children(func() {
			ui.Text(c, tl("章节加载失败")).FontSize(15).FontWeight(700).TextColor(pal.strong)
			rawText(c, rd.err).FontSize(12.5).LineHeight(1.5).TextColor(pal.muted)
			ui.Text(c, tl("如果是需要登录的内容，请先登录后重试：在浏览器登录对应站点，然后导入 Cookie 或扫码。")).
				FontSize(12).LineHeight(1.5).TextColor(pal.muted)
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				if ui.Button(c.Key(keyPrefix+"-tr-retry"), tl("重试")).Clicked() {
					a.trOpenChapter(rd, src, rd.itemID, -1)
				}
				if openAuth != nil {
					if ui.Button(c.Key(keyPrefix+"-tr-login"), tl("去登录 / 导入 Cookie")).Clicked() {
						openAuth()
					}
				}
			})
		})
	})
}

// trTOCDrawer is the slide-over chapter list.
func (a *app) trTOCDrawer(c *ui.Context, rd *textReader, src textChapterSource, keyPrefix string, winW, winH float32) {
	drawerW := min(360, winW-80)
	ui.Box(c.Key(keyPrefix+"-tr-toc-backdrop")).Absolute().Top(0).Left(0).Right(0).Bottom(0).ZIndex(50).
		HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind == ui.InputPointerDown {
				rd.tocOpen = false
				return true
			}
			return false
		})
	panel := ui.Column(c.Key(keyPrefix+"-tr-toc-panel")).Absolute().Top(0).Bottom(0).Right(0).Width(drawerW).ZIndex(55).
		Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 16, 44, -10, pal.cardShadow)
	panel.Children(func() {
		ui.Row(c.Key(keyPrefix+"-tr-toc-head")).Height(48).PaddingX(14).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl("目录")).FontSize(14).FontWeight(700).TextColor(pal.strong).Grow(1)
			if len(rd.toc) > 0 {
				ui.Text(c, tl(fmt.Sprintf("共 %d 章", len(rd.toc)))).FontSize(11.5).TextColor(pal.muted)
			}
			if iconButton(c.Key(keyPrefix+"-tr-toc-close"), iconClose, 14, pal.muted, "收起目录").Clicked() {
				rd.tocOpen = false
			}
		})
		ui.Box(c).Height(1).Background(pal.hairline)
		switch {
		case rd.tocLoading && len(rd.toc) == 0:
			ui.Box(c.Key(keyPrefix + "-tr-toc-loading")).Grow(1).Center().Children(func() {
				ui.Text(c, tl("正在加载目录…")).FontSize(12.5).TextColor(pal.muted)
			})
		case rd.tocErr != "" && len(rd.toc) == 0:
			ui.Column(c.Key(keyPrefix+"-tr-toc-err")).Grow(1).Center().Gap(10).Padding(20).Children(func() {
				ui.Text(c, tl("目录加载失败")).FontSize(12.5).TextColor(pal.muted)
				if ui.Button(c.Key(keyPrefix+"-tr-toc-retry"), tl("重试")).Clicked() {
					rd.tocErr = ""
					rd.tocLoading = false
					rd.tocGen++ // the owner's ensureTOC reloads next frame
				}
			})
		case len(rd.toc) == 0:
			ui.Box(c.Key(keyPrefix + "-tr-toc-empty")).Grow(1).Center().Children(func() {
				ui.Text(c, tl("暂无目录")).FontSize(12.5).TextColor(pal.muted)
			})
		default:
			ui.Scroll(c.Key(keyPrefix+"-tr-toc-scroll")).Grow(1).PaddingY(6).TrackScroll(&rd.tocScroll).Children(func() {
				for _, e := range rd.toc {
					entry := e
					active := rd.chapter != nil && rd.chapter.ItemID == entry.ID
					row := ui.ButtonBase(c.Key(keyPrefix+"-tr-toc-row:"+entry.ID)).Row().MinHeight(38).Padding(4, 14).Gap(6).
						AlignItems(ui.Center).FocusRing(false).Label(rawStr(entry.Title))
					if active {
						row.Background(pal.press)
					} else if row.Hovered() {
						row.Background(pal.hover)
					}
					row.Children(func() {
						rawText(c, entry.Title).FontSize(12.5).FontWeight(onOff(active, 600, 400)).
							TextColor(onOff(active, pal.accent, pal.text)).LineHeight(1.35).Grow(1).Shrink(1).MinWidth(0)
						if entry.Paid {
							ui.Text(c, "🔒").FontSize(10).SingleLine().Shrink(0)
						}
					})
					if row.Clicked() {
						rd.tocOpen = false
						a.trOpenChapter(rd, src, entry.ID, 0)
					}
				}
			})
		}
	})
}

