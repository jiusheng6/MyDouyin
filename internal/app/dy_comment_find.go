package app

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
)

// Each hit is one rendered comment or expanded reply, in list order.
type commentFind struct {
	box                ui.Handle
	query, indexed     string
	rows               []findRow
	hits               []int
	current            int
	jump, shortcutDown bool
	pageStart          int // first new top-level index requested by the find bar, or -1
}

type findRow struct{ id, author, text string }

func (a *app) commentFindKeys(c *ui.Context, textFocused bool) {
	s := a.shownVideo()
	if s == nil || s.v.Live != nil || isLocalVideo(s.v) || !a.tabShows(sheetTabComments, s.v) {
		return
	}
	for _, k := range a.bound(actCommentFind).combos {
		if textFocused && k.mods&(ui.Ctrl|ui.Alt|ui.Super) == 0 {
			continue
		}
		c.OnShortcut(k.mods, k.key, func() {
			if c.ShortcutRepeated() {
				return
			}
			if a.sheet == nil || a.sheet.tab != sheetTabComments || a.sheet.fading {
				a.comments(s)
			}
			a.sheet.openCommentFind(c)
		})
	}
}

func (sh *sheet) openCommentFind(c *ui.Context) {
	if sh.findBar == nil {
		sh.focus = nil
		sh.findBar = &commentFind{pageStart: -1}
	}
	sh.findBar.box.SelectAll(c)
}

func (f *commentFind) move(delta int) {
	if n := len(f.hits); n > 0 {
		f.current = (f.current + n + delta) % n
		f.jump = true
		f.pageStart = -1
	}
}

// Compare the visible row data before folding text. Video frames usually
// have the same comments, but expanding a thread can move every later hit.
func (f *commentFind) update(sh *sheet) {
	changed := f.query != f.indexed
	if changed {
		f.indexed, f.pageStart = f.query, -1
	}
	if f.query == "" {
		f.rows, f.hits, f.current = nil, nil, 0
		return
	}
	oldRow, oldID := -1, ""
	if !changed && len(f.hits) > 0 {
		oldRow = f.hits[f.current]
		oldID = f.rows[oldRow].id
	}
	dirty := changed || len(f.rows) != len(sh.rows)
	f.rows = slices.Grow(f.rows[:0], len(sh.rows))[:len(sh.rows)]
	for i, r := range sh.rows {
		var row findRow
		if r.kind == rowComment || r.kind == rowReply {
			cm := &sh.items[r.ci]
			if r.kind == rowReply {
				cm = &sh.threads[cm.ID].items[r.ri]
			}
			row = findRow{cm.ID, cm.Author, cm.Text}
		}
		if f.rows[i] != row {
			f.rows[i], dirty = row, true
		}
	}
	if dirty {
		q := strings.ToLower(f.query)
		f.hits, f.current = f.hits[:0], 0
		for i, row := range f.rows {
			if strings.Contains(strings.ToLower(row.text), q) || strings.Contains(strings.ToLower(row.author), q) {
				if oldID != "" && row.id == oldID {
					f.current = len(f.hits)
				}
				f.hits = append(f.hits, i)
			}
		}
	}
	if f.pageStart >= 0 && !sh.fetching && !sh.verifying {
		for j, i := range f.hits {
			if sh.rows[i].ci >= f.pageStart {
				f.current, f.jump = j, true
				break
			}
		}
		f.pageStart = -1
	}
	if len(f.hits) > 0 && (f.jump || f.hits[f.current] != oldRow) {
		sh.list.ScrollTo(f.hits[f.current], ui.Center)
	}
	f.jump = false
}

func (sh *sheet) commentRowColor(i int, id string) ui.Color {
	if f := sh.findBar; f != nil {
		if j, ok := slices.BinarySearch(f.hits, i); ok {
			return pal.accent.Alpha(onOff[float32](j == f.current, 0.32, 0.11))
		}
	}
	return sh.commentHighlight(id)
}

func (a *app) commentFindBar(c *ui.Context, sh *sheet, f *commentFind) {
	closeBar := func() { sh.findBar = nil }
	ui.Row(c.Key("comment-find")).Padding(4, 8).AlignItems(ui.Center).Gap(4).Children(func() {
		query := f.query
		ui.TextInput(c.Key("query"), &query).Bind(&f.box).Grow(1).MinWidth(0).Height(30).
			Label(tl("评论区查找")).Placeholder(tl("查找评论或用户名")).
			OnShortcut(0, ui.KeyEscape, closeBar).
			// macOS reserves Option+letter for text entry ahead of window shortcuts.
			ObserveInput(func(ev ui.InputEvent) {
				switch ev.Kind {
				case ui.InputKeyDown:
					f.shortcutDown = ev.Mods&ui.Alt != 0 && slices.Contains(a.bound(actCommentFind).combos, keyCombo{ev.Mods, ev.Key})
				case ui.InputKeyUp:
					if f.shortcutDown {
						f.box.SelectAll()
					}
					f.shortcutDown = false
				}
			}).
			OnChange(func() {
				if !f.shortcutDown {
					f.query = query
				}
			}).
			OnTextKey(func(k ui.TextKey) bool {
				if k.Key != ui.KeyEnter || k.Mods != 0 && k.Mods != ui.Shift {
					return false
				}
				f.move(onOff(k.Mods == ui.Shift, -1, 1))
				return true
			})
		f.update(sh)
		if f.query != "" {
			ui.Text(c, fmt.Sprintf("%d/%d", min(f.current+1, len(f.hits)), len(f.hits))).FontSize(12).TextColor(pal.muted)
		}
		if iconButton(c.Key("prev"), iconChevronUp, 14, pal.muted, "上一个匹配").Clicked() {
			f.move(-1)
			f.box.Focus(c)
		}
		if iconButton(c.Key("next"), iconChevronDown, 14, pal.muted, "下一个匹配").Clicked() {
			f.move(1)
			f.box.Focus(c)
		}
		if iconButton(c.Key("close"), iconClose, 14, pal.muted, "关闭评论查找").Clicked() {
			closeBar()
		}
	})
	if f.query != "" && f.current+1 >= len(f.hits) && sh.next != nil && !sh.done && !sh.fetching && !sh.verifying {
		if ui.Button(c.Key("find-more"), tl("加载更多评论继续查找")).Height(26).Clicked() {
			f.pageStart = len(sh.items)
			a.moreComments(sh)
			f.box.Focus(c)
		}
	}
}
