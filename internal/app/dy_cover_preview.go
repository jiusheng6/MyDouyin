package app

import (
	"cmp"
	"time"

	"douyin/internal/dy"
	"github.com/egoist/mygo/ui"
)

// dyCoverPreview is a Douyin card's cover opened large by a right click
// (#917): its whole caption, the cover turned and mirrored as the stage
// turns a video, and the card's actions beside it.
type dyCoverPreview struct {
	open bool
	off  bool // 设置: a right click opens the card's menu instead
	page *page
	slot *slot
	// The cover shows mirrored by flipH and flipV, then turned turns
	// quarters clockwise.
	turns        int
	flipH, flipV bool
	menu         bool      // 镜像与旋转's menu is open
	turned       time.Time // when a held rotate key last turned it
}

// dyPreviewable reports whether a right click on v's card opens the preview.
func (a *app) dyPreviewable(v dy.Video) bool {
	return !a.dyPreview.off && v.Live == nil && dyPlayerCover(v) != ""
}

func (a *app) openDyPreview(p *page, s *slot) {
	a.dyPreview = dyCoverPreview{open: true, off: a.dyPreview.off, page: p, slot: s}
}

// turn turns the cover q quarters clockwise, counterclockwise for q < 0.
func (d *dyCoverPreview) turn(q int) { d.turns = ((d.turns+q)%4 + 4) % 4 }

// mirror flips the cover as it shows, side to side (horizontal) or top to
// bottom. Turned a quarter, the cover's own axes have swapped on screen.
func (d *dyCoverPreview) mirror(horizontal bool) {
	if horizontal == (d.turns%2 == 0) {
		d.flipH = !d.flipH
	} else {
		d.flipV = !d.flipV
	}
}

func (d *dyCoverPreview) reset() { d.turns, d.flipH, d.flipV = 0, false, false }

// dyPreviewKeys turn the cover by the keys that turn the stage's video:
// a press a quarter, a held key a quarter each rotationHoldDelay, and the
// reset key back upright and unmirrored.
func (a *app) dyPreviewKeys(c *ui.Context, panel ui.Element) {
	d := &a.dyPreview
	for _, k := range a.bound(actRotateVideo).combos {
		if panel.OverlayShortcut(k.mods, k.key) {
			if now := c.Now(); !c.ShortcutRepeated() || now.Sub(d.turned) >= rotationHoldDelay {
				d.turn(1)
				d.turned = now
			}
		}
	}
	for _, k := range a.bound(actResetRotation).combos {
		if panel.OverlayShortcut(k.mods, k.key) {
			d.reset()
		}
	}
}

// dyPreviewDialog is the open preview: about half the window, the cover
// over its caption on the left, the actions on the right.
func (a *app) dyPreviewDialog(c *ui.Context) {
	d := &a.dyPreview
	if d.open && (d.slot == nil || !a.isShortVideo()) {
		d.open = false
	}
	if !d.open {
		d.menu = false
		return
	}
	p, s := d.page, d.slot
	v := s.v
	winW, winH := c.Size()
	w := min(max(winW*0.7, 560), winW-32)
	h := min(max(winH*0.7, 420), winH-32)
	const pad, gap, sideW, barH, captionH, buttonH = 16, 10, 140, 28, 84, 30
	stageW := w - 2*pad - 16 - sideW
	stageH := h - 2*pad - barH - captionH - buttonH - 3*gap

	ui.DialogBase(c.Key("dy-cover-preview"), &d.open, func(back, panel ui.Element) {
		a.dyPreviewKeys(c, panel)
		back.Background(ui.RGBA(0, 0, 0, 0.7))
		panel.Size(w, h).Padding(pad).Gap(gap).Radius(14).Background(ui.RGBA(18, 20, 28, 0.96)).Label(tl("视频快捷预览"))
		ui.Row(c.Key("bar")).Height(barH).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl("视频快捷预览")).FontSize(13).FontWeight(600).TextColor(vid.text).Grow(1)
			if iconButton(c.Key("close"), iconClose, 14, vid.text, "关闭快捷预览").Clicked() {
				d.open = false
			}
		})
		ui.Row(c.Key("body")).Grow(1).MinHeight(0).Gap(16).AlignItems(ui.Start).Children(func() {
			ui.Column(c.Key("main")).Width(stageW).Gap(gap).Children(func() {
				a.dyPreviewStage(c, v, stageW, stageH)
				ui.Scroll(c.Key("caption")).Height(captionH).Children(func() {
					ui.Text(c, tl(cmp.Or(v.Desc, "无标题"))).FontSize(13.5).TextColor(vid.text).Selectable()
				})
				a.dyPreviewOrientMenu(c, buttonH)
			})
			ui.Column(c.Key("actions")).Width(sideW).Gap(8).Children(func() {
				action := func(key string, icon *ui.SVG, label string) bool {
					b := ui.ButtonBase(c.Key(key)).Height(34).PaddingX(12).Radius(8).Gap(8).Row().AlignItems(ui.Center).
						FocusRing(false).Label(tl(label)).Cursor(ui.CursorPointer)
					b.Background(onOff(b.Hovered(), ui.RGBA(255, 255, 255, 0.16), ui.RGBA(255, 255, 255, 0.08))).Children(func() {
						ui.Icon(c, icon).Size(14, 14).TextColor(vid.text)
						ui.Text(c, tl(label)).FontSize(13).TextColor(vid.text).SingleLine()
					})
					return b.Clicked()
				}
				if action("copy-link", iconCopy, "复制链接") {
					a.copyLink(v)
				}
				if action("download-cover", iconDownload, "下载封面") {
					a.downloadDyCover(v, dyPlayerCover(v))
				}
				if a.canDislikeCard(p, s) && action("dislike", iconClose, "不感兴趣") {
					d.open = false
					a.dislikeCard(p, s)
				}
			})
		})
	})
}

// dyPreviewStage is the cover, whole, as large as stageW×stageH lets it
// show turned.
func (a *app) dyPreviewStage(c *ui.Context, v dy.Video, stageW, stageH float32) {
	d := &a.dyPreview
	ui.Box(c.Key("stage")).Size(stageW, stageH).Radius(10).Clip().Background(ui.RGBA(0, 0, 0, 0.35)).Children(func() {
		bmp := a.img.get(dyPlayerCover(v))
		if bmp == nil {
			ui.Text(c, tl("载入中…")).FontSize(13).TextColor(vid.muted).Absolute().Top(stageH/2 - 9).Left(0).Right(0).TextAlign(ui.Center)
			return
		}
		iw, ih := bmp.Size()
		bw, bh := float32(iw), float32(ih)
		if bw <= 0 || bh <= 0 {
			return
		}
		tw, th := rotatedVideoSize(bw, bh, d.turns)
		fit := min(stageW/tw, stageH/th)
		w, h := bw*fit, bh*fit
		ui.Image(c, bmp).Absolute().Left((stageW-w)/2).Top((stageH-h)/2).Size(w, h).Fit(ui.Contain).
			Scale(onOff[float32](d.flipH, -1, 1), onOff[float32](d.flipV, -1, 1)).Rotate(float32(d.turns * 90))
	})
}

// dyPreviewOrient are 镜像与旋转's choices.
var dyPreviewOrient = []struct {
	label string
	do    func(d *dyCoverPreview)
}{
	{"顺时针旋转 90°", func(d *dyCoverPreview) { d.turn(1) }},
	{"逆时针旋转 90°", func(d *dyCoverPreview) { d.turn(-1) }},
	{"旋转 180°", func(d *dyCoverPreview) { d.turn(2) }},
	{"水平镜像翻转", func(d *dyCoverPreview) { d.mirror(true) }},
	{"垂直镜像翻转", func(d *dyCoverPreview) { d.mirror(false) }},
	{"恢复默认方向", (*dyCoverPreview).reset},
}

// dyPreviewOrientMenu is 镜像与旋转 under the caption and the menu it opens.
func (a *app) dyPreviewOrientMenu(c *ui.Context, height float32) {
	d := &a.dyPreview
	ui.Row(c.Key("orient-row")).Height(height).AlignItems(ui.Center).Children(func() {
		btn := ui.ButtonBase(c.Key("orient")).Height(height).PaddingX(12).Radius(8).Gap(6).Row().AlignItems(ui.Center).
			FocusRing(false).Label(tl("镜像与旋转")).Cursor(ui.CursorPointer)
		btn.Background(onOff(btn.Hovered() || d.menu, ui.RGBA(255, 255, 255, 0.16), ui.RGBA(255, 255, 255, 0.08))).Children(func() {
			ui.Icon(c, iconRotateVideo).Size(14, 14).TextColor(vid.text)
			ui.Text(c, tl("镜像与旋转")).FontSize(13).TextColor(vid.text).SingleLine()
		})
		if btn.Clicked() {
			d.menu = !d.menu
		}
		ui.PopoverBase(c.Key("orient-menu"), btn, &d.menu, func(panel ui.Element) {
			panel.Padding(4).Radius(8).Background(ui.RGB(34, 37, 48)).Width(160)
			for _, o := range dyPreviewOrient {
				item := ui.ButtonBase(c.Key(o.label)).Height(28).PaddingX(10).Radius(6).Row().AlignItems(ui.Center).Justify(ui.Start).
					FocusRing(false).Label(tl(o.label))
				item.Background(onOff(item.Hovered(), ui.RGBA(255, 255, 255, 0.12), ui.Color{})).Children(func() {
					ui.Text(c, tl(o.label)).FontSize(12.5).TextColor(vid.text)
				})
				if item.Clicked() {
					o.do(d)
					d.menu = false
				}
			}
		})
	})
}
