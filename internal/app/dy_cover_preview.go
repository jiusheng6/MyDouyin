package app

import (
	"cmp"
	"fmt"
	"time"

	"douyin/internal/dy"
	"github.com/egoist/mygo/ui"
)

const dyPreviewMaxZoom float32 = 5

// dyCoverPreview is a Douyin card's cover opened large by a right click (#917),
// with wheel zoom/pan and optional right/middle-click fill/fullscreen (#1183).
type dyCoverPreview struct {
	open, off, mouseZoom, menu, dragging, winFill, sysFS, prevFS bool
	page                                                         *page
	slot                                                         *slot
	orientation
	turned                         time.Time
	zoom, panX, panY, dragX, dragY float32
}

func (d *dyCoverPreview) zoomLevel() float32 { return max(float32(1), min(d.zoom, dyPreviewMaxZoom)) }
func (d *dyCoverPreview) resetZoom()         { d.zoom, d.panX, d.panY, d.dragging = 1, 0, 0, false }

func (d *dyCoverPreview) setZoom(z float32) {
	if z = max(float32(1), min(dyPreviewMaxZoom, z)); z <= 1.01 {
		d.resetZoom()
	} else {
		d.zoom = z
	}
}

func (d *dyCoverPreview) clampPan(drawW, drawH, boxW, boxH float32) {
	lx, ly := max(float32(0), (drawW-boxW)/2), max(float32(0), (drawH-boxH)/2)
	d.panX, d.panY = max(-lx, min(d.panX, lx)), max(-ly, min(d.panY, ly))
}

func (d *dyCoverPreview) zoomAt(next, px, py, w, h, baseW, baseH float32) {
	old := d.zoomLevel()
	d.setZoom(next)
	r := d.zoomLevel() / old
	d.panX, d.panY = r*d.panX+(1-r)*(px-w/2), r*d.panY+(1-r)*(py-h/2)
	d.clampPan(baseW*d.zoomLevel(), baseH*d.zoomLevel(), w, h)
}

// dyPreviewable reports whether a right click on v's card opens the preview.
func (a *app) dyPreviewable(v dy.Video) bool {
	return !a.dyPreview.off && v.Live == nil && dyPlayerCover(v) != ""
}

func (a *app) openDyPreview(p *page, s *slot) {
	a.dyPreview = dyCoverPreview{open: true, off: a.dyPreview.off, mouseZoom: a.dyPreview.mouseZoom, page: p, slot: s, zoom: 1}
}

func (a *app) setDyPreviewSysFS(on bool) {
	d := &a.dyPreview
	setFS := func(v bool) {
		if a.win != nil {
			a.win.SetFullScreenMaximized(a.fullScreenMaximized)
			a.win.SetFullScreen(v)
		} else {
			a.winFS = v
		}
	}
	if on {
		if !d.sysFS {
			d.prevFS, d.sysFS, d.winFill = a.fullScreen(), true, true
			if !a.fullScreen() {
				setFS(true)
			}
		}
		return
	}
	if d.sysFS {
		d.sysFS = false
		if !d.prevFS && a.fullScreen() {
			setFS(false)
		}
	}
	d.winFill = false
}

// dyPreviewKeys turn, mirror, zoom, and reset the cover preview.
func (a *app) dyPreviewKeys(c *ui.Context, panel ui.Element) {
	d := &a.dyPreview
	if (d.winFill || d.sysFS) && panel.OverlayShortcut(0, ui.KeyEscape) {
		a.setDyPreviewSysFS(false)
	}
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
			d.resetZoom()
		}
	}
	for _, zk := range [...]struct {
		key ui.Key
		fn  func()
	}{{ui.Key0, d.resetZoom}, {ui.KeyEqual, func() { d.setZoom(d.zoomLevel() + 0.25) }}, {ui.KeyMinus, func() { d.setZoom(d.zoomLevel() - 0.25) }}} {
		if panel.OverlayShortcut(0, zk.key) {
			zk.fn()
		}
	}
	for i, act := range [2]keyActionID{actMirrorH, actMirrorV} {
		for _, k := range a.bound(act).combos {
			if panel.OverlayShortcut(k.mods, k.key) {
				d.mirror(i == 0)
			}
		}
	}
}

// dyPreviewDialog fits the turned cover in the window, reserving room for
// up to four lines below it. The footer takes only the height it needs.
func (a *app) dyPreviewDialog(c *ui.Context) {
	d := &a.dyPreview
	if d.open && (d.slot == nil || !a.isShortVideo()) {
		d.open = false
	}
	if !d.open {
		if d.sysFS || d.winFill {
			a.setDyPreviewSysFS(false)
		}
		d.menu = false
		return
	}
	p, s := d.page, d.slot
	v := s.v
	winW, winH := c.Size()
	url := dyPlayerCover(v)
	// The grid may already have decoded the same URL at thumbnail size.
	// Show its copy while the larger one loads or if that request fails.
	bmp := a.img.getKeyed("@full:"+douyinCoverKey(url), url, wideCoverEdge)
	if bmp == nil {
		bmp = a.img.getSized(v.Cover, coverEdge)
	}
	iw, ih := v.W, v.H
	if bmp != nil {
		iw, ih = bmp.Size()
	}
	if iw <= 0 || ih <= 0 {
		iw, ih = 4, 3
	}

	ui.DialogBase(c.Key("dy-cover-preview"), &d.open, func(back, panel ui.Element) {
		a.dyPreviewKeys(c, panel)
		filled := d.winFill || d.sysFS
		back.Background(ui.RGBA(0, 0, 0, onOff[float32](filled, 0.94, 0.7)))
		const fontSize, lineH = 13.5, 18
		captionH := onOff[float32](winH < 480, 3*lineH, 4*lineH)
		maxW, maxH := min(winW*0.9, 1120), max(1, winH*0.92-captionH-16)
		tw, th := rotatedVideoSize(float32(iw), float32(ih), d.turns)
		fit := min(maxW/tw, maxH/th)
		// Leave room for the caption and four buttons in short windows.
		w, h := max(tw*fit, min(maxW, 144)), th*fit
		if filled {
			w, h = max(1, winW), max(1, winH)
			fit = min(w/tw, h/th)
		}
		panel.Width(w).Radius(onOff[float32](filled, 0, 14)).Clip().
			Background(onOff(filled, ui.RGB(12, 13, 18), ui.RGB(24, 26, 34))).Label(tl("视频快捷预览"))
		z := d.zoomLevel()
		d.clampPan(tw*fit*z, th*fit*z, w, h)
		stage := ui.Box(c.Key("stage")).Size(w, h).Clip().Label(tl("快捷预览封面"))
		if z > 1 {
			stage.Cursor(onOff(d.dragging, ui.CursorGrabbing, ui.CursorGrab))
		}
		stage.HandleInput(func(ev ui.InputEvent) bool {
			switch ev.Kind {
			case ui.InputScroll:
				if ev.DY == 0 || ev.Momentum {
					return true
				}
				next := onOff(ev.Precise, d.zoomLevel()-ev.DY/160, d.zoomLevel()+onOff(ev.DY < 0, float32(0.25), -0.25))
				d.zoomAt(next, ev.X, ev.Y, w, h, tw*fit, th*fit)
				return true
			case ui.InputZoom:
				d.zoomAt(d.zoomLevel()*ev.Scale, ev.X, ev.Y, w, h, tw*fit, th*fit)
				return true
			case ui.InputPointerDown:
				if ev.Button == 0 && ev.Clicks == 2 {
					d.resetZoom()
					return true
				}
				if ev.Button == 0 && d.zoomLevel() > 1 {
					d.dragging, d.dragX, d.dragY = true, ev.X, ev.Y
					return true
				}
				return d.mouseZoom && (ev.Button == 1 || ev.Button == 2)
			case ui.InputPointerMove:
				if d.dragging {
					d.panX, d.panY, d.dragX, d.dragY = d.panX+ev.X-d.dragX, d.panY+ev.Y-d.dragY, ev.X, ev.Y
					d.clampPan(tw*fit*d.zoomLevel(), th*fit*d.zoomLevel(), w, h)
					return true
				}
			case ui.InputPointerUp:
				if ev.Button == 0 && d.dragging {
					d.dragging = false
					return true
				}
				if d.mouseZoom && !ev.Canceled && (ev.Button == 1 || ev.Button == 2) {
					if ev.Button == 2 {
						a.setDyPreviewSysFS(!d.sysFS)
					} else {
						wasFS, wasFill := d.sysFS, d.winFill
						a.setDyPreviewSysFS(false)
						d.winFill = wasFS || !wasFill
					}
					return true
				}
			}
			return false
		})
		stage.Children(func() {
			if bmp == nil {
				ui.Text(c, tl("载入中…")).FontSize(13).TextColor(vid.muted).Absolute().Top(h/2 - 9).Left(0).Right(0).TextAlign(ui.Center)
			} else {
				bw, bh := float32(iw)*fit*z, float32(ih)*fit*z
				d.orient(ui.Image(c, bmp).Absolute().Left((w-bw)/2+d.panX).Top((h-bh)/2+d.panY).Size(bw, bh).Fit(ui.Contain).PassThrough())
			}
			if z > 1.01 {
				zr := ui.ButtonBase(c.Key("zoom-reset")).Absolute().Top(8).Left(8).Height(24).PaddingX(8).Radius(12).Center().
					FocusRing(false).Label(tl("重置缩放")).Tooltip(tl("重置缩放")).Cursor(ui.CursorPointer)
				zr.Background(ui.RGBA(0, 0, 0, onOff[float32](zr.Hovered(), 0.72, 0.45))).Children(func() {
					ui.Text(c, fmt.Sprintf("%d%%", int(z*100+0.5))).FontSize(11.5).TextColor(white)
				})
				if zr.Clicked() {
					d.resetZoom()
				}
			}
			close := ui.ButtonBase(c.Key("close")).Absolute().Top(8).Right(8).Size(28, 28).Radius(14).Center().
				Label(tl("关闭快捷预览")).Tooltip(tl("关闭快捷预览")).Cursor(ui.CursorPointer)
			close.Background(ui.RGBA(0, 0, 0, onOff[float32](close.Hovered(), 0.72, 0.4))).Children(func() {
				ui.Icon(c, iconClose).Size(14, 14).TextColor(white)
			})
			if close.Clicked() {
				d.open = false
				a.setDyPreviewSysFS(false)
			}
		})
		if filled {
			return
		}
		size := min(float32(32), w/7)
		gap := onOff[float32](w < 224, 2, 4)
		ui.Row(c.Key("footer")).Width(w).Padding(8).Gap(gap).AlignItems(ui.Center).Children(func() {
			ui.Scroll(c.Key("caption")).Grow(1).MinWidth(0).MaxHeight(captionH).Children(func() {
				ui.Text(c, tl(cmp.Or(v.Desc, "无标题"))).FontSize(fontSize).LineHeight(lineH / fontSize).TextColor(vid.text).Shrink(0).Selectable()
			})
			action := func(key string, icon *ui.SVG, label string) ui.Element {
				b := ui.ButtonBase(c.Key(key)).Size(size, size).Radius(8).Center().
					Label(tl(label)).Tooltip(tl(label)).Cursor(ui.CursorPointer)
				return b.Background(onOff(b.Hovered() || key == "orient" && d.menu, vid.press, ui.Color{})).Children(func() {
					ui.Icon(c, icon).Size(16, 16).TextColor(vid.text)
				})
			}
			a.dyPreviewOrientMenu(c, action("orient", iconRotateVideo, "镜像与旋转"))
			if a.canDislikeCard(p, s) && action("dislike", iconEyeOff, "不感兴趣").Clicked() {
				d.open = false
				a.dislikeCard(p, s)
			}
			if action("copy-link", iconCopy, "复制链接").Clicked() {
				a.copyLink(v)
			}
			if action("download-cover", iconDownload, "下载封面").Clicked() {
				a.downloadDyCover(v, url)
			}
		})
	})
	if !d.open && (d.sysFS || d.winFill) {
		a.setDyPreviewSysFS(false)
	}
}

func (a *app) dyPreviewOrientMenu(c *ui.Context, btn ui.Element) {
	d := &a.dyPreview
	if btn.Clicked() {
		d.menu = !d.menu
	}
	ui.PopoverBase(c.Key("orient-menu"), btn, &d.menu, func(panel ui.Element) {
		panel.Padding(4).Radius(8).Background(ui.RGB(34, 37, 48)).Width(160)
		for _, o := range orientChoices {
			item := ui.ButtonBase(c.Key(o.label)).Height(28).PaddingX(10).Radius(6).Row().AlignItems(ui.Center).Justify(ui.Start).
				FocusRing(false).Label(tl(o.label))
			item.Background(onOff(item.Hovered(), ui.RGBA(255, 255, 255, 0.12), ui.Color{})).Children(func() {
				ui.Text(c, tl(o.label)).FontSize(12.5).TextColor(vid.text)
			})
			if item.Clicked() {
				o.do(&d.orientation)
				d.menu = false
			}
		}
	})
}
