package app

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
)

// hgDoneLabel is 已看完 for e, after when the user said so (#1985).
func hgDoneLabel(e hg.WatchEntry) string {
	if at := e.Completed(); !at.IsZero() {
		return fmt.Sprintf("%s 已看完", at.Local().Format(hgDoneLayout))
	}
	return "已看完"
}

const hgDoneLayout = "2006-01-02 15:04"

// hgDoneLines is label in the lines a waterfall card has the width for: the
// time of hgDoneLabel over 已看完; none for a label without one.
func hgDoneLines(label string, e hg.WatchEntry) []string {
	at := e.Completed()
	if at.IsZero() || label != hgDoneLabel(e) {
		return nil
	}
	return []string{at.Local().Format(hgDoneLayout), "已看完"}
}

// hgDoneHint says what 已看完 does, or when it was pressed to the second.
func hgDoneHint(e hg.WatchEntry) string {
	if at := e.Completed(); !at.IsZero() {
		return fmt.Sprintf("看完于 %s，右键可清除", at.Local().Format(time.DateTime))
	}
	return "点击记录看完时间"
}

func (a *app) hgSetCompleted(e hg.WatchEntry, at time.Time) {
	h := a.hg
	if h == nil || h.hist == nil {
		return
	}
	h.hist.SetCompleted(e, at)
	h.trackRev++
	if at.IsZero() {
		a.toast = "已清除看完时间"
		return
	}
	a.toast = fmt.Sprintf("已记录看完时间：%s", at.Local().Format(time.DateTime))
}

// hgDoneMenu gives b, a 已看完 button, its hint and the way to take the time
// back.
func (a *app) hgDoneMenu(b ui.Element, e hg.WatchEntry) {
	b.Tooltip(tl(hgDoneHint(e)))
	if e.Completed().IsZero() {
		return
	}
	b.ContextMenu(func(m *ui.Menu) {
		if m.Item(tl("清除看完时间")).Chosen() {
			a.hgSetCompleted(e, time.Time{})
		}
	})
}

// hgDetailDoneButton is 已看完 on the page of a series watched through, beside
// 已追剧, whose press unfollows it.
func (a *app) hgDetailDoneButton(c *ui.Context, e hg.WatchEntry) {
	if !hgSeriesDone(e) {
		return
	}
	label, kept := hgDoneLabel(e), !e.Completed().IsZero()
	b := ui.ButtonBase(c.Key("hg-detail-done")).Height(38).PaddingX(16).Gap(6).Radius(10).
		AlignItems(ui.Center).FocusRing(false).Label(tl(label))
	tone := pal.text
	if kept {
		tone = pal.accent
		b.Background(pal.accent.Alpha(0.12)).Border(1, pal.accent.Alpha(0.4))
	} else {
		b.Background(onOff(b.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, pal.pillBorder)
	}
	b.Children(func() {
		ui.Icon(c, iconCheck).Size(14, 14).TextColor(tone)
		ui.Text(c, tl(label)).FontSize(13.5).FontWeight(boldWeight(600)).TextColor(tone).SingleLine()
	})
	a.hgDoneMenu(b, e)
	switch {
	case !b.Clicked():
	case kept:
		a.toast = hgDoneHint(e)
	default:
		a.hgSetCompleted(e, a.clockNow())
	}
}
