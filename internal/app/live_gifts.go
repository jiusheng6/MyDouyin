package app

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"douyin/internal/dy"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type liveGiftPanel struct {
	open, loading, sending, unconfirmed bool
	items                               []dy.LiveGift
	balance                             *float64 // nil when Douyin did not report a balance
	category                            string
	page                                int
	selected                            dy.LiveGift
	receipt, message                    string
	load                                func() (dy.LiveGiftPanel, error)
	send                                func(dy.LiveGift) error
}

func (a *app) openLiveGifts(chat *liveRoomView) {
	a.keepLiveRoom()
	a.joinLiveRoom(chat, 0)
	panel := &chat.gifts
	panel.open = true
	if panel.loading || panel.sending || panel.unconfirmed {
		return
	}
	panel.category, panel.page = "", 0
	panel.receipt = ""
	a.reloadLiveGifts(chat)
}

func (a *app) reloadLiveGifts(chat *liveRoomView) {
	panel := &chat.gifts
	if panel.loading || panel.sending {
		return
	}
	panel.items, panel.balance, panel.selected = nil, nil, dy.LiveGift{}
	if !panel.unconfirmed {
		panel.message = ""
	}
	if panel.load == nil {
		panel.message = "直播间还没准备好"
		return
	}
	panel.loading = true
	load := panel.load
	go func() {
		data, err := load()
		a.post(func() {
			if a.liveChat != chat {
				return
			}
			panel.loading = false
			panel.balance = data.Balance
			// A balance read can't resolve an unknown transaction. Keep the
			// original warning and never re-enable gifting on this panel.
			if panel.unconfirmed {
				return
			}
			if err != nil {
				panel.message = err.Error()
				return
			}
			panel.items = data.Gifts
		})
	}()
}

func (p *liveGiftPanel) insufficientBalance() bool {
	return p.balance != nil && *p.balance < float64(p.selected.Price)
}

func (a *app) confirmLiveGift(chat *liveRoomView) {
	panel := &chat.gifts
	if a.liveChat != chat || !a.signedIn || !chat.signedIn || !panel.open || panel.loading || panel.sending || panel.unconfirmed || panel.send == nil || panel.selected.ID == 0 || panel.selected.OfficialOnly {
		return
	}
	gift := panel.selected
	if !availableGift(panel.items, gift) {
		panel.message = "礼物或价格已变化，请刷新后重新选择"
		panel.selected, panel.items = dy.LiveGift{}, nil
		return
	}
	if panel.insufficientBalance() {
		return
	}
	panel.sending, panel.message, panel.balance = true, "", nil
	send := panel.send
	go func() {
		err := send(gift)
		a.post(func() {
			panel.sending, panel.selected = false, dy.LiveGift{}
			if err != nil {
				panel.unconfirmed = errors.Is(err, dy.ErrLiveGiftUnconfirmed)
				panel.items = nil
				panel.message = err.Error()
				if a.liveChat != chat || !panel.open {
					a.toast = panel.message
				}
				return
			}
			panel.receipt = fmt.Sprintf("已送出 %s ×1", gift.Name)
			if a.liveChat != chat || !panel.open {
				a.toast = panel.receipt
			} else if panel.load != nil {
				// A receipt confirms one gift, not the new wallet balance.
				// Keep the receipt visible even if this read fails.
				a.reloadLiveGifts(chat)
			}
		})
	}()
}

func availableGift(items []dy.LiveGift, gift dy.LiveGift) bool {
	if !gift.CanSend() {
		return false
	}
	// The same ID can appear in the bar and several categories with
	// different eligibility. Never let another entry authorize this one.
	found := false
	for _, item := range items {
		if item.ID != gift.ID || item.Catalog != gift.Catalog || item.Category != gift.Category {
			continue
		}
		if item.OfficialOnly || item.Name != gift.Name || item.Price != gift.Price {
			return false
		}
		found = true
	}
	return found
}

func (p *liveGiftPanel) visibleGifts(c *ui.Context, cols int) []dy.LiveGift {
	categories := make([]string, 0, 6)
	category := func(gift dy.LiveGift) string {
		if gift.Category == "" {
			return "推荐"
		}
		return gift.Category
	}
	for _, gift := range p.items {
		if name := category(gift); !slices.Contains(categories, name) {
			categories = append(categories, name)
		}
	}
	if !slices.Contains(categories, p.category) {
		p.category, p.page = categories[0], 0
	}
	if len(categories) > 1 {
		ui.Row(c.Key("categories")).Gap(5).Wrap().Children(func() {
			for _, name := range categories {
				liveFilterChip(c, "gift-"+name, "", name, name == p.category, pal.accent, func() {
					p.category, p.page = name, 0
				})
			}
		})
	}
	// Only request images for the current page, even on a large discovery tab.
	size := cols * 3
	count := 0
	for _, gift := range p.items {
		if category(gift) == p.category {
			count++
		}
	}
	pages := (count + size - 1) / size
	p.page = max(0, min(p.page, pages-1))
	ui.Row(c.Key("pages")).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Text(c, tl(fmt.Sprintf("共 %d 件", count))).FontSize(12).TextColor(pal.muted).Grow(1)
		if pages > 1 {
			if iconButton(c.Key("prev"), iconBack, 13, pal.text, "上一页").Disabled(p.page == 0).Clicked() {
				p.page--
			}
			ui.Text(c, fmt.Sprintf("%d / %d", p.page+1, pages)).FontSize(12).TextColor(pal.text)
			if iconButton(c.Key("next"), iconNext, 13, pal.text, "下一页").Disabled(p.page+1 >= pages).Clicked() {
				p.page++
			}
		}
	})
	items := make([]dy.LiveGift, 0, size)
	skip := p.page * size
	for _, gift := range p.items {
		if category(gift) != p.category {
			continue
		}
		if skip > 0 {
			skip--
			continue
		}
		items = append(items, gift)
		if len(items) == size {
			break
		}
	}
	return items
}

var liveGiftGlyph = strokeIcon(`<rect x="3" y="8" width="18" height="4" rx="1.2"/><path d="M5 12v9h14v-9M12 8v13M12 8C11 3 6 1 6 5q0 3 6 3C13 3 18 1 18 5q0 3-6 3"/>`)
var liveDiamondGlyph = strokeIcon(`<path d="M6 4h12l4 6-10 11L2 10zM2 10h20M9 4l-1 6 4 11 4-11-1-6"/>`)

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
	if strings.TrimSpace(author) == "" && chat.room != nil {
		if chat.room.OwnerID != "" {
			author = "主播 ID " + chat.room.OwnerID
		} else {
			author = "直播间 " + chat.room.WebRID
		}
	}
	w, h := c.Size()
	width := min(float32(456), w-32)
	ui.DialogBase(c.Key("live-gifts"), &p.open, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.45))
		panel.Width(width).Padding(18, 20).Gap(12).Radius(16).Background(pal.raised).Label(tl("直播送礼"))
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl("送礼给 "+author)).FontSize(16).FontWeight(boldWeight(700)).Grow(1).Shrink(1).MinWidth(0).TextColor(pal.text)
			if iconButton(c.Key("close"), iconClose, 16, pal.muted, "关闭送礼").Clicked() {
				p.open = false
				if !p.sending {
					p.selected = dy.LiveGift{}
				}
			}
		})
		if p.receipt != "" {
			ui.Text(c, tl(p.receipt)).FontSize(13).FontWeight(boldWeight(600)).TextColor(pal.text)
		}
		if p.loading {
			ui.Text(c, tl("正在读取礼物和余额…")).TextColor(pal.muted)
			return
		}
		if !p.sending {
			ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
				balance := "余额未知"
				if p.balance != nil {
					balance = "余额 " + strconv.FormatFloat(*p.balance, 'f', -1, 64) + " 钻"
				}
				ink := ui.Hex("#b76600")
				if pal.dark {
					ink = ui.Hex("#ffc454")
				}
				ui.Row(c).Gap(5).AlignItems(ui.Center).Padding(5, 9).Radius(14).Background(ui.RGBA(248, 164, 24, .12)).Children(func() {
					ui.Icon(c, liveDiamondGlyph).Size(17, 17).TextColor(ink)
					ui.Text(c, tl(balance)).FontSize(14).FontWeight(boldWeight(600)).TextColor(pal.text)
				})
				ui.Box(c).Grow(1)
				refresh := onOff(p.unconfirmed, "刷新余额", "刷新余额和礼物")
				if (len(p.items) > 0 || p.unconfirmed) && p.load != nil &&
					iconButton(c.Key("reload"), iconRefresh, 15, pal.text, refresh).Tooltip(tl(refresh)).Clicked() {
					a.reloadLiveGifts(chat)
				}
			})
			if p.loading {
				return
			}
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
					ui.Text(c, tl(p.selected.Name+" ×1")).FontSize(15).FontWeight(boldWeight(600)).TextColor(pal.text)
					if p.selected.OfficialOnly {
						ui.Text(c, tl(fmt.Sprintf("%d 钻 · 仅官网可送", p.selected.Price))).FontSize(15).FontWeight(boldWeight(600)).TextColor(pal.text)
					} else {
						ui.Text(c, tl(fmt.Sprintf("合计扣除 %d 钻", p.selected.Price))).FontSize(17).FontWeight(boldWeight(700)).TextColor(pal.accent)
					}
				})
			})
			if p.selected.OfficialOnly {
				ui.Text(c, tl("可用条件和实际价格以抖音直播间为准。")).FontSize(12).TextColor(pal.muted)
				ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
					a.liveGiftOfficial(c, chat)
					if ui.Button(c.Key("back"), tl("返回列表")).Clicked() {
						p.selected = dy.LiveGift{}
					}
				})
				return
			}
			if p.insufficientBalance() {
				ui.Text(c, tl("钻石余额不足")).FontSize(13).FontWeight(boldWeight(600)).TextColor(pal.accent)
			} else {
				ui.Text(c, tl("确认后将从当前抖音账号扣除钻石")).FontSize(12).TextColor(pal.muted)
			}
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c.Key("cancel"), tl("取消")).Disabled(p.sending).Clicked() {
					p.selected = dy.LiveGift{}
				}
				if ui.Button(c.Key("confirm"), tl(onOff(p.sending, "发送中…", "确认送出"))).Disabled(p.sending || !canSend || p.insufficientBalance()).Clicked() {
					a.confirmLiveGift(chat)
				}
			})
			return
		}
		if len(p.items) == 0 {
			if p.message == "" {
				ui.Text(c, tl("暂无礼物")).FontSize(13).TextColor(pal.muted)
			}
			a.liveGiftOfficial(c, chat)
			if p.load != nil && ui.Button(c.Key("reload"), tl("刷新礼物")).Clicked() {
				a.openLiveGifts(chat)
			}
			return
		}
		cols := max(2, min(4, int((width-40)/94)))
		tile := (width-52)/float32(cols) - 6
		items := p.visibleGifts(c, cols)
		rows := (len(items) + cols - 1) / cols
		ui.Scroll(c.Key(fmt.Sprintf("list-%s-%d", p.category, p.page))).Height(min(float32(rows)*110, max(110, h-342))).Children(func() {
			for start := 0; start < len(items); start += cols {
				ui.Row(c).Gap(6).Margin(0, 0, 8, 0).Children(func() {
					for i, gift := range items[start:min(start+cols, len(items))] {
						label := fmt.Sprintf("%s · %d 钻", gift.Name, gift.Price)
						if gift.OfficialOnly {
							label = fmt.Sprintf("%s · %d 钻 · 官网", gift.Name, gift.Price)
						}
						valid := availableGift(p.items, gift)
						canOpen := gift.OfficialOnly || (canSend && valid)
						b := ui.ButtonBase(c.Key(fmt.Sprintf("gift-%d-%d", gift.ID, start+i))).Column().Size(tile, 102).Gap(3).Radius(11).AlignItems(ui.Center).Justify(ui.Center).Label(tl(label)).Tooltip(tl(label)).Disabled(!canOpen)
						b.Background(onOff(b.Hovered() && canOpen, pal.press, pal.hover))
						b.Children(func() {
							a.liveGiftIcon(c, gift, 42)
							ui.Text(c, tl(gift.Name)).MaxWidth(tile - 8).SingleLine().FontSize(13).FontWeight(boldWeight(600)).TextColor(pal.text)
							if valid {
								ui.Text(c, tl(fmt.Sprintf("%d 钻", gift.Price))).FontSize(12).FontWeight(boldWeight(600)).TextColor(commentLinkInk())
							} else if gift.OfficialOnly && gift.Price > 0 {
								ui.Text(c, tl(fmt.Sprintf("%d 钻 · 官网", gift.Price))).FontSize(11).SingleLine().TextColor(pal.text)
							} else {
								ui.Text(c, tl("暂不可送")).FontSize(12).TextColor(pal.muted)
							}
						})
						if b.Clicked() && canOpen {
							p.selected, p.receipt, p.message = gift, "", ""
						}
					}
				})
			}
		})
		ui.Text(c, tl(onOff(canSend, "标有「官网」的礼物仅供查看，其他礼物送出前需确认。", "当前暂不可送礼，请在官网查看。"))).FontSize(12).TextColor(pal.muted)
		a.liveGiftOfficial(c, chat)
	})
}
