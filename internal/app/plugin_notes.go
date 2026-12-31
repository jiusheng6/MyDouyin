package app

import (
	"context"
	"strings"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

// readerNotes are the account's highlights and thoughts on the chapter open
// in the reader, kept by the book's plugin (微信读书) and listed in the 书签 drawer.
type readerNotes struct {
	bookID, itemID string // the chapter they are of
	list           []plugin.ChapterNote
	busy           bool
	err            string
}

func (a *app) readerNoter(rd *fqReaderState) plugin.ChapterNoter {
	p := a.pluginOfSource(rd.sourceID)
	if p == nil || !p.hasCap(plugin.CapChapterNotes) {
		return nil
	}
	n, _ := p.inst.(plugin.ChapterNoter)
	return n
}

// readerNotesDo runs change, if any, for the chapter open and lists its notes
// again; done runs once change went through.
func (a *app) readerNotesDo(noter plugin.ChapterNoter, change func(ctx context.Context, bookID, itemID string) error, done func()) {
	rd := &a.fq.reader
	bookID, itemID := rd.bookID, rd.itemID
	if rd.notes.bookID != bookID || rd.notes.itemID != itemID {
		rd.notes = readerNotes{bookID: bookID, itemID: itemID}
	}
	rd.notes.busy, rd.notes.err = true, ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), pluginRequestTimeout)
		defer cancel()
		var err error
		if change != nil {
			err = change(ctx, bookID, itemID)
		}
		changed := change != nil && err == nil
		var list []plugin.ChapterNote
		if err == nil {
			list, err = noter.ChapterNotes(ctx, bookID, itemID)
		}
		a.post(func() {
			if changed {
				done()
			}
			n := &rd.notes
			if n.bookID != bookID || n.itemID != itemID {
				return
			}
			n.busy = false
			if err != nil {
				n.err = err.Error()
				return
			}
			n.list = list
		})
	}()
}

// readerNotesSection is the 书签 drawer's part for a plugin's highlights:
// para is the paragraph being read, which 划线 and 写想法 are for.
func (a *app) readerNotesSection(c *ui.Context, rd *fqReaderState, rp fqReaderPalette, noter plugin.ChapterNoter, para int) {
	n := &rd.notes
	if n.bookID != rd.bookID || n.itemID != rd.itemID {
		a.readerNotesDo(noter, nil, nil)
	}
	ui.Column(c.Key("reader-notes")).Gap(8).Children(func() {
		ui.Text(c, tl("本章的划线与想法")).FontSize(12.5).FontWeight(boldWeight(600)).TextColor(rp.strong)
		ui.Row(c).Gap(8).Children(func() {
			add := func(note, toast string) {
				a.readerNotesDo(noter, func(ctx context.Context, bookID, itemID string) error {
					return noter.AddChapterNote(ctx, bookID, itemID, para, note)
				}, func() {
					a.toast = toast
					if note != "" {
						rd.bmNote = ""
					}
				})
			}
			if fqReaderSmallBtn(c.Key("mark"), rp, "划线这一段", false).Clicked() && !n.busy {
				add("", "已划线")
			}
			if fqReaderSmallBtn(c.Key("think"), rp, "写想法（仅自己可见）", false).Clicked() && !n.busy {
				if note := strings.TrimSpace(rd.bmNote); note != "" {
					add(note, "想法已保存")
				} else {
					a.toast = "先在上面的备注里写下想法"
				}
			}
		})
		switch {
		case n.err != "":
			ui.Text(c, tl(n.err)).FontSize(11.5).LineHeight(1.4).TextColor(rp.muted)
			if fqReaderSmallBtn(c.Key("retry"), rp, "重试", false).Clicked() {
				a.readerNotesDo(noter, nil, nil)
			}
		case n.busy:
			ui.Text(c, tl("正在同步…")).FontSize(11.5).TextColor(rp.faint)
		case len(n.list) == 0:
			ui.Text(c, tl("这一章还没有划线或想法")).FontSize(11.5).TextColor(rp.faint)
		}
		for _, note := range n.list {
			ui.Row(c.Key(note.ID)).Padding(10, 10, 10, 12).Gap(8).Radius(10).AlignItems(ui.Start).
				Background(rp.chrome).Border(1, rp.hairline).Children(func() {
				jump := ui.ButtonBase(c.Key("j")).Column().AlignItems(ui.Stretch).Gap(4).Grow(1).Shrink(1).MinWidth(0).
					FocusRing(false).Label(rawStr(note.Text))
				jump.Children(func() {
					rawText(c, note.Text).FontSize(12).LineHeight(1.42).TextColor(rp.text).MaxLines(3)
					if note.Thought {
						rawText(c, note.Note).FontSize(11.5).LineHeight(1.38).TextColor(rp.accent).MaxLines(4)
					}
				})
				if jump.Clicked() {
					rd.bookmarksOpen = false
					rd.bmNoteBox.CancelFocus()
					rd.jumpToParagraph(note.Paragraph, false, a.fqIsPagedMode())
				}
				label := onOff(note.Thought, "删除想法", "删除划线")
				if fqReaderIconBtn(c.Key("d"), rp, iconTrash, 12.5, false, label).Clicked() && !n.busy {
					a.readerNotesDo(noter, func(ctx context.Context, _, _ string) error {
						return noter.RemoveChapterNote(ctx, note)
					}, func() { a.toast = "已删除" })
				}
			})
		}
	})
}
