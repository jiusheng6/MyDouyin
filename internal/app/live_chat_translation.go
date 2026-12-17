package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/aisub"
)

func init() {
	enText["本地翻译直播评论"] = "Translate live chat locally"
	enText["用本机 Hy-MT3 将评论翻译成简体中文"] = "Translate comments into Simplified Chinese with local Hy-MT3"
	enText["请在 AI 字幕设置中选择 Hy-MT3 翻译目录"] = "Select a Hy-MT3 folder in AI captions settings"
	enText["正在加载本地翻译模型…"] = "Loading local translation model…"
	enText["本地翻译不可用，请检查 Hy-MT3"] = "Local translation unavailable. Check Hy-MT3"
	enText["译"] = "ZH"
}

func (a *app) liveChatTranslationToggle(c *ui.Context, key string) {
	if !aisub.LocalSupported() {
		return
	}
	on := a.liveChatTranslate
	t := ui.ButtonBase(c.Key(key + "-translate")).Height(25).PaddingX(8).Center().Radius(7).Shrink(0).
		Role(ui.RoleSwitch).Checked(on).Label(tl("本地翻译直播评论")).Tooltip(tl("用本机 Hy-MT3 将评论翻译成简体中文"))
	t.Background(onOff(on, pal.accent.Alpha(0.16), pal.pillBg)).
		Border(1, onOff(on, pal.accent.Alpha(0.6), pal.pillBorder)).Children(func() {
		ui.Text(c, tl("翻译")).FontSize(11.5).FontWeight(600).TextColor(onOff(on, liveChatTranslationInk(), pal.text)).SingleLine()
	})
	if t.Clicked() {
		a.liveChatTranslate = !on
		a.stopHiddenChatTranslations()
		a.saveSettings()
		a.redraw()
	}
}

func liveChatTranslationInk() ui.Color {
	return onOff(pal.dark, ui.Hex("#73e2c7"), ui.Hex("#006953"))
}

func liveChatTranslationLine(c *ui.Context, user, text string) {
	if text == "" {
		return
	}
	ink := liveChatTranslationInk()
	ui.Row(c).Gap(5).PaddingTop(2).AlignItems(ui.Start).Children(func() {
		ui.Box(c).PaddingX(3).Height(17).Center().Radius(4).Shrink(0).Background(ink.Alpha(0.10)).Children(func() {
			ui.Text(c, tl("译")).FontSize(10.5).FontWeight(600).TextColor(ink).SingleLine()
		})
		rawText(c, text).Grow(1).MinWidth(0).FontSize(13).LineHeight(1.42).TextColor(ink).
			MaxLines(5).Selectable().ContextMenu(commentCopyMenu(c, user, text))
	})
}

// A drawer owns a single worker. The UI picks the next visible message only
// after the previous one completes, so scrolling or a burst cannot build up
// a backlog. Neither the original items nor the video overlay are mutated.
type liveChatTranslation struct {
	cell                  *liveCell
	dir                   string
	cancel                context.CancelFunc
	jobs                  chan string
	loading, busy, failed bool
	results               map[string]string
	order                 []string
}

func (cell *liveCell) stopChatTranslation() {
	if cell != nil && cell.chatTranslation != nil {
		cell.chatTranslation.Close()
	}
}

func (a *app) chatWindowVisible(owner *liveWindow) bool {
	if !a.liveChatTranslate || a.screenLocked {
		return false
	}
	if owner != nil {
		return !owner.awayMin && !owner.closed
	}
	return !a.inTray && !a.awayMainMin && !a.pipOn
}

// Minimized windows can stop drawing before ui.Local sees an unmount.
func (a *app) stopHiddenChatTranslations() {
	if a.ml == nil {
		return
	}
	if !a.chatWindowVisible(nil) {
		for _, cell := range a.ml.cells {
			cell.stopChatTranslation()
		}
	}
	for _, w := range a.ml.windows {
		if !a.chatWindowVisible(w) {
			w.cell.stopChatTranslation()
		}
	}
}

// ui.Local calls Close when the drawer is hidden or the window closes.
func (m *liveChatTranslation) Close() error {
	if m.cell != nil && m.cell.chatTranslation == m {
		m.cell.chatTranslation = nil
	}
	if m.cancel != nil {
		m.cancel()
	}
	*m = liveChatTranslation{}
	return nil
}

func (a *app) liveChatTranslations(c *ui.Context, key string, spec liveChatDrawerSpec) map[string]string {
	cell := spec.TranslateCell
	if !aisub.LocalSupported() || !a.chatWindowVisible(cell.owner) {
		return nil
	}
	panel := ui.Column(c.Key(key + "-local-translation"))
	m := ui.Local(panel, "chat", func() liveChatTranslation { return liveChatTranslation{} })
	dir := strings.TrimSpace(a.aiSub.cfg.HyMTDir)
	if m.cell != cell || m.dir != dir {
		m.Close()
		cell.stopChatTranslation()
		cell.chatTranslation = m
		m.cell, m.dir = cell, dir
		m.results = make(map[string]string)
	}
	if dir != "" && !m.busy && !m.failed {
		first, last := spec.List.Visible()
		if src := m.next(spec.Items, first, last); src != "" {
			if m.jobs == nil {
				m.start(a.post, func(ctx context.Context, dir string) (liveCommentModel, error) {
					return aisub.NewChatTranslator(ctx, dir)
				})
			} else {
				m.busy = true
				m.jobs <- src
			}
		}
	}

	var status string
	switch {
	case dir == "":
		status = "请在 AI 字幕设置中选择 Hy-MT3 翻译目录"
	case m.failed:
		status = "本地翻译不可用，请检查 Hy-MT3"
	case m.loading:
		status = "正在加载本地翻译模型…"
	}
	if status != "" {
		panel.Children(func() {
			ui.Row(c).Padding(5, 12).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tl(status)).FontSize(11.5).TextColor(pal.muted).Grow(1).MinWidth(0)
				if m.failed && ui.Button(c, tl("重试")).Clicked() {
					m.Close()
					a.redraw()
				}
			})
		})
	}
	return m.results
}

func liveChatBody(item liveChatItem) string {
	if item.Kind != liveChatMessage && item.Kind != liveChatSuperChat {
		return ""
	}
	body := item.Text
	if !item.Verbatim && item.Kind == liveChatMessage {
		body = strings.TrimPrefix(body, "[SC]")
	}
	return strings.TrimSpace(body)
}

func (m *liveChatTranslation) next(items []liveChatItem, first, last int) string {
	for i := min(last, len(items)-1); i >= max(first, 0); i-- {
		body := liveChatBody(items[i])
		if body == "" || len(body) > 4*liveChatSourceLimit {
			continue
		}
		if _, seen := m.results[body]; seen {
			continue
		}
		if src := liveChatSource(body); src != "" {
			return src
		}
		m.remember(body, "")
	}
	return ""
}

func (m *liveChatTranslation) remember(source, text string) {
	if len(m.order) >= liveMaxCellMessages {
		delete(m.results, m.order[0])
		m.order = m.order[1:]
	}
	m.results[source] = text
	m.order = append(m.order, source)
}

type liveCommentModel interface {
	Translate(context.Context, string) (string, error)
	Close()
}

func (m *liveChatTranslation) start(post func(func()), open func(context.Context, string) (liveCommentModel, error)) {
	ctx, cancel := context.WithCancel(context.Background())
	jobs := make(chan string, 1)
	m.jobs, m.cancel, m.loading, m.busy = jobs, cancel, true, true
	// Only posted functions access the UI state. An old callback may arrive
	// after the same pane has been reused for a different room.
	go func(dir string) {
		boot, stop := context.WithTimeout(ctx, 90*time.Second)
		model, err := open(boot, dir)
		stop()
		post(func() {
			if ctx.Err() == nil {
				m.loading, m.busy, m.failed = false, false, err != nil
			}
		})
		if err != nil {
			return
		}
		defer model.Close()
		for {
			select {
			case <-ctx.Done():
				return
			case src := <-jobs:
				req, done := context.WithTimeout(ctx, 6*time.Second)
				text, err := model.Translate(req, src)
				done()
				if ctx.Err() != nil {
					return
				}
				// A subtitle batch may preempt a comment. Leave its original
				// visible and move on instead of repeatedly resubmitting it.
				failed := err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded)
				post(func() {
					if ctx.Err() == nil {
						m.busy, m.failed = false, failed
						m.remember(src, liveChatResult(src, text))
					}
				})
				if failed {
					return
				}
			}
		}
	}(m.dir)
}
