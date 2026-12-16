package app

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"douyin/internal/dy"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type liveGiftPanel struct {
	open, loading, sending, unconfirmed bool
	items                               []dy.LiveGift
	selected                            dy.LiveGift
	message                             string
	load                                func() ([]dy.LiveGift, error)
	send                                func(dy.LiveGift) error
}

func (a *app) openLiveGifts(chat *liveRoomView) {
	panel := &chat.gifts
	panel.open = true
	if panel.loading || panel.sending || panel.unconfirmed {
		return
	}
	panel.items, panel.selected = nil, dy.LiveGift{}
	panel.message = ""
	if panel.load == nil {
		panel.message = "直播间还没准备好"
		return
	}
	panel.loading = true
	load := panel.load
	go func() {
		gifts, err := load()
		a.post(func() {
			if a.liveChat != chat {
				return
			}
			panel.loading = false
			if err != nil {
				panel.message = err.Error()
				return
			}
			panel.items = gifts
		})
	}()
}

func (a *app) confirmLiveGift(chat *liveRoomView) {
	panel := &chat.gifts
	if a.liveChat != chat || !a.signedIn || !chat.signedIn || !panel.open || panel.sending || panel.unconfirmed || panel.send == nil || panel.selected.ID == 0 {
		return
	}
	gift := panel.selected
	if !availableGift(panel.items, gift) {
		panel.message = "礼物或价格已变化，请刷新后重新选择"
		panel.selected, panel.items = dy.LiveGift{}, nil
		return
	}
	panel.sending, panel.message = true, ""
	send := panel.send
	go func() {
		err := send(gift)
		a.post(func() {
			panel.sending, panel.selected = false, dy.LiveGift{}
			if err != nil {
				panel.unconfirmed = errors.Is(err, dy.ErrLiveGiftUnconfirmed)
				panel.items = nil
				panel.message = err.Error()
			} else {
				panel.message = fmt.Sprintf("已送出 %s ×1", gift.Name)
			}
			if a.liveChat != chat || !panel.open {
				a.toast = panel.message
			}
		})
	}()
}

func availableGift(items []dy.LiveGift, gift dy.LiveGift) bool {
	if gift.ID <= 0 || gift.Price <= 0 || strings.TrimSpace(gift.Name) == "" {
		return false
	}
	for _, item := range items {
		if item.ID == gift.ID {
			return item.Name == gift.Name && item.Price == gift.Price
		}
	}
	return false
}

var liveGiftGlyph = strokeIcon(`<rect x="3" y="8" width="18" height="4" rx="1.2"/><path d="M5 12v9h14v-9M12 8v13M12 8C11 3 6 1 6 5q0 3 6 3C13 3 18 1 18 5q0 3-6 3"/>`)

func (a *app) liveGiftIcon(c *ui.Context, gift dy.LiveGift, size float32) {
	if a.img != nil && gift.Icon != "" {
		if bmp := a.img.getSized(gift.Icon, 128); bmp != nil {
			ui.Image(c, bmp).Size(size, size).Fit(ui.Contain)
			return
		}
	}
	ui.Box(c).Size(size, size).Center().Children(func() {
		ui.Icon(c, liveGiftGlyph).Size(size*.72, size*.72).TextColor(pal.accent)
	})
}

func (a *app) liveGiftOfficial(c *ui.Context, chat *liveRoomView) {
	if chat.room == nil {
		return
	}
	id := chat.room.WebRID
	if n, err := strconv.ParseUint(id, 10, 64); err != nil || n == 0 {
		return
	}
	if ui.Link(c.Key("gift-official"), tl("在抖音官网查看直播间"), "").FontSize(12).TextColor(commentLinkInk()).Clicked() {
		if err := mygo.Shell.OpenExternal(liveRoomURL(id)); err != nil {
			a.toast = "打不开浏览器：" + err.Error()
		}
	}
}

func (a *app) liveGiftDialog(c *ui.Context, chat *liveRoomView, author string) {
	p := &chat.gifts
	w, h := c.Size()
	width := min(float32(456), w-32)
	ui.DialogBase(c.Key("live-gifts"), &p.open, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.45))
		panel.Width(width).Padding(18, 20).Gap(12).Radius(16).Background(pal.raised).Label(tl("直播送礼"))
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl("送礼给 "+author)).FontSize(16).FontWeight(700).Grow(1).Shrink(1).MinWidth(0).SingleLine().TextColor(pal.text)
			if iconButton(c.Key("close"), iconClose, 16, pal.muted, "关闭送礼").Clicked() {
				p.open = false
				if !p.sending {
					p.selected = dy.LiveGift{}
				}
			}
		})
		if p.loading {
			ui.Text(c, tl("正在读取礼物…")).TextColor(pal.muted)
			return
		}
		if p.message != "" {
			ui.Text(c, tl(p.message)).FontSize(13).TextColor(pal.text)
		}
		if p.unconfirmed {
			a.liveGiftOfficial(c, chat)
			return
		}
		canSend := a.signedIn && chat.signedIn && p.send != nil
		if p.selected.ID != 0 {
			ui.Row(c).Gap(14).Padding(14).Radius(12).Background(pal.hover).AlignItems(ui.Center).Children(func() {
				a.liveGiftIcon(c, p.selected, 56)
				ui.Column(c).Gap(5).Grow(1).Shrink(1).MinWidth(0).Children(func() {
					ui.Text(c, tl(p.selected.Name+" ×1")).FontSize(15).FontWeight(600).TextColor(pal.text)
					ui.Text(c, tl(fmt.Sprintf("扣除 %d 钻", p.selected.Price))).FontSize(17).FontWeight(700).TextColor(pal.accent)
				})
			})
			ui.Text(c, tl("确认后将从当前抖音账号扣除钻石")).FontSize(12).TextColor(pal.muted)
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c.Key("cancel"), tl("取消")).Disabled(p.sending).Clicked() {
					p.selected = dy.LiveGift{}
				}
				if ui.Button(c.Key("confirm"), tl(onOff(p.sending, "发送中…", "确认送出"))).Disabled(p.sending || !canSend).Clicked() {
					a.confirmLiveGift(chat)
				}
			})
			return
		}
		if len(p.items) == 0 {
			if p.message == "" {
				ui.Text(c, tl("暂无可送的普通礼物")).FontSize(13).TextColor(pal.muted)
			}
			a.liveGiftOfficial(c, chat)
			if p.load != nil && ui.Button(c.Key("reload"), tl("刷新礼物")).Clicked() {
				a.openLiveGifts(chat)
			}
			return
		}
		cols := max(2, min(4, int((width-40)/94)))
		tile := (width-52)/float32(cols) - 6
		rows := (len(p.items) + cols - 1) / cols
		ui.Scroll(c.Key("list")).Height(min(float32(min(rows, 3))*110, max(110, h-220))).Children(func() {
			for start := 0; start < len(p.items); start += cols {
				ui.Row(c).Gap(6).Margin(0, 0, 8, 0).Children(func() {
					for _, gift := range p.items[start:min(start+cols, len(p.items))] {
						label := fmt.Sprintf("%s · %d 钻", gift.Name, gift.Price)
						valid := availableGift(p.items, gift)
						b := ui.ButtonBase(c.Key(fmt.Sprint(gift.ID))).Column().Size(tile, 102).Gap(3).Radius(11).AlignItems(ui.Center).Justify(ui.Center).Label(tl(label)).Tooltip(tl(label)).Disabled(!canSend || !valid)
						b.Background(onOff(b.Hovered() && canSend, pal.press, pal.hover))
						b.Children(func() {
							a.liveGiftIcon(c, gift, 42)
							ui.Text(c, tl(gift.Name)).MaxWidth(tile - 8).SingleLine().FontSize(13).FontWeight(600).TextColor(pal.text)
							if valid {
								ui.Text(c, tl(fmt.Sprintf("%d 钻", gift.Price))).FontSize(12).FontWeight(600).TextColor(commentLinkInk())
							} else {
								ui.Text(c, tl("暂不可送")).FontSize(12).TextColor(pal.muted)
							}
						})
						if b.Clicked() && canSend && valid {
							p.selected, p.message = gift, ""
						}
					}
				})
			}
		})
		ui.Text(c, tl(onOff(canSend, "仅显示普通礼物，选择后还需确认。其他礼物请在官网查看。", "当前暂不可送礼，请在官网查看。"))).FontSize(12).TextColor(pal.muted)
		a.liveGiftOfficial(c, chat)
	})
}
