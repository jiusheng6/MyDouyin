package app

import (
	"context"
	"strings"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

// plugin_reader.go wires the generic text reader (text_reader.go) into plugin
// modes whose manifest declares the "reader" capability: opening a book there
// reads instead of playing.

// pluginReader is one book's reading session inside a plugin mode page.
type pluginReader struct {
	rd *textReader
}

// pluginReaderOf answers the plugin instance as a textChapterSource when the
// plugin both declares the reader capability and implements the contract.
func pluginReaderOf(p *pluginApp) textChapterSource {
	if p == nil || p.inst == nil || !p.hasCap(plugin.CapReader) {
		return nil
	}
	return chapterReaderOf(p.inst)
}

// pluginOpenReaderWork opens card as a book in the generic reader, pushing a
// reader page on the plugin's stack. epID preselects the chapter.
func (a *app) pluginOpenReaderWork(p *pluginApp, card plugin.CatalogCard, epID string) {
	if p == nil {
		return
	}
	card.ID = strings.TrimSpace(card.ID)
	if card.ID == "" {
		return
	}
	src := pluginReaderOf(p)
	if src == nil {
		return
	}
	if top := p.top(); top != nil && top.kind == pluginPagePlayer && a.pluginPlayingFor(p) {
		a.pluginCheckpointFor(p, true)
		a.pluginStopPlayerFor(p)
	}
	pr := &pluginReader{rd: newTextReader(a.trFontSize, a.trLineHeightPc)}
	pg := &pluginPage{
		kind:   pluginPageReader,
		title:  pluginFirstNonEmpty(card.Title, card.ID),
		reader: pr,
	}
	if top := p.top(); top != nil && top.kind == pluginPageReader {
		// Reopening the same surface from inside it (another book) replaces it,
		// flushing the outgoing chapter's progress first.
		a.pluginCheckpointReader(p, top)
		p.stack[len(p.stack)-1] = pg
	} else {
		p.push(pg)
	}
	a.trOpenBook(pr.rd, src, card, strings.TrimSpace(epID))
	a.pluginLoadReaderTOC(p, pg, false)
}

// pluginCheckpointReader flushes the page's reading progress.
func (a *app) pluginCheckpointReader(p *pluginApp, pg *pluginPage) {
	if p == nil || pg == nil || pg.reader == nil {
		return
	}
	if src := pluginReaderOf(p); src != nil {
		a.trCheckpoint(pg.reader.rd, src)
	}
}

// pluginLoadReaderTOC fills the reader's table of contents from the plugin's
// episode list (the book's chapters, as the detail endpoints describe them).
func (a *app) pluginLoadReaderTOC(p *pluginApp, pg *pluginPage, force bool) {
	if p == nil || p.inst == nil || pg == nil || pg.reader == nil {
		return
	}
	rd := pg.reader.rd
	if rd == nil || rd.bookID == "" {
		return
	}
	if rd.tocLoading || (!force && len(rd.toc) > 0) {
		return
	}
	rd.tocLoading = true
	rd.tocErr = ""
	rd.tocGen++
	gen := rd.tocGen
	bookID := rd.bookID
	inst := p.inst
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), pluginRequestTimeout)
		eps, err := inst.AllEpisodes(ctx, bookID)
		cancel()
		a.post(func() {
			if !a.pluginAlive(p) || pg.reader == nil || pg.reader.rd != rd || rd.tocGen != gen {
				return
			}
			rd.tocLoading = false
			if err != nil {
				rd.tocErr = err.Error()
				return
			}
			rd.tocErr = ""
			out := make([]trTOCEntry, 0, len(eps))
			for i, ep := range eps {
				id := strings.TrimSpace(ep.ID)
				if id == "" {
					id = strings.TrimSpace(ep.Token)
				}
				if id == "" {
					continue
				}
				out = append(out, trTOCEntry{ID: id, Title: pluginEpisodeLabel(ep, i), Index: i})
			}
			rd.toc = out
		})
	}()
}

// pluginReaderEnsureTOC keeps the TOC drawer filled while it is open, retrying
// after the drawer's 重试 reset the error state.
func (a *app) pluginReaderEnsureTOC(p *pluginApp, pg *pluginPage) {
	if p == nil || pg == nil || pg.reader == nil {
		return
	}
	rd := pg.reader.rd
	if rd == nil {
		return
	}
	if len(rd.toc) == 0 && !rd.tocLoading && rd.tocErr == "" {
		a.pluginLoadReaderTOC(p, pg, false)
	}
}

// pluginReaderOpenAuth surfaces the mode's sign-in surface for the login
// guidance on a failed chapter.
func (a *app) pluginReaderOpenAuth(p *pluginApp) {
	if p == nil {
		return
	}
	if p.hasCap(plugin.CapWebLogin) {
		a.pluginShowLogin(p)
		return
	}
	if p.hasCap(plugin.CapCookieAuth) {
		p.authOpen = true
		p.authErr = ""
		a.pluginRefreshAuthFor(p)
		return
	}
	a.toast = "请在浏览器登录 " + p.displayLabel() + " 后重试"
}

// pluginReaderView renders the reader page inside the plugin mode.
func (a *app) pluginReaderView(c *ui.Context, p *pluginApp, pg *pluginPage) {
	if p == nil || pg == nil || pg.reader == nil {
		return
	}
	src := pluginReaderOf(p)
	if src == nil {
		ui.Box(c.Key("pl-"+p.id+"-tr-nosrc")).Grow(1).Center().Children(func() {
			ui.Text(c, tl("这个插件不提供章节阅读")).FontSize(13).TextColor(pal.muted)
		})
		return
	}
	a.pluginReaderEnsureTOC(p, pg)
	a.trView(c, pg.reader.rd, src, "pl-"+p.id, nil, func() { a.pluginReaderOpenAuth(p) })
}
