package app

import (
	"cmp"
	"fmt"
	"strings"

	"douyin/internal/dy"
	"github.com/egoist/mygo/ui"
)

func init() {
	enText["仅清除本机红点，不会在抖音标为已读"] = "Reading here only clears local badges. Douyin read status is unchanged."
	enText["正在发送，可继续输入下一条"] = "Sending. You can type the next message."
	enText["正在等抖音确认，请勿重复发送"] = "Waiting for Douyin. Avoid sending twice."
	enText["恢复原文"] = "Restore draft"
	enText["上条发送失败"] = "Previous message failed"
	enText["分享的视频"] = "Shared video"
	enText["分享的图文"] = "Shared photo post"
}

// dmUnreadPill is grey for a 免打扰 chat, which the total leaves out.
func dmUnreadPill(c *ui.Context, n int, muted bool) {
	if n <= 0 {
		return
	}
	text := fmt.Sprint(n)
	if n > 99 {
		text = "99+"
	}
	ui.Box(c).MinWidth(17).Height(17).PaddingX(5).Radius(9).Background(onOff(muted, pal.press, pal.accent)).Center().Children(func() {
		ui.Text(c, tl(text)).FontSize(10.5).FontWeight(boldWeight(700)).TextColor(onOff(muted, pal.muted, white))
	})
}

// Collapse repeated system events for display only. Keep the full inbox
// records for unread accounting, timestamps and media lookup.
func dmGroupRows(msgs []dy.Message) []dy.Message {
	var out []dy.Message
	for i := 0; i < len(msgs); {
		m := msgs[i]
		j := i + 1
		if m.Tip || m.Unavailable {
			for j < len(msgs) && msgs[j].Tip == m.Tip && msgs[j].Unavailable == m.Unavailable && msgs[j].Text == m.Text {
				j++
			}
		}
		if j > i+1 {
			if out == nil {
				out = append(make([]dy.Message, 0, len(msgs)), msgs[:i]...)
			}
			m.Tip = true
			m.Text = fmt.Sprintf("%s  × %d", tl(m.Text), j-i)
		}
		if out != nil {
			out = append(out, m)
		}
		i = j
	}
	if out != nil {
		return out
	}
	return msgs
}

func (d *dms) restoreFailedDM(id, draft string, viewing bool) {
	if viewing && d.draft == "" {
		d.draft = draft
		return
	}
	if !viewing && d.drafts[id] == "" {
		if d.drafts == nil {
			d.drafts = make(map[string]string)
		}
		d.drafts[id] = draft
		return
	}
	if d.failedDrafts == nil {
		d.failedDrafts = make(map[string][]string)
	}
	d.failedDrafts[id] = append(d.failedDrafts[id], draft)
}

func (a *app) dmFailedDraft(c *ui.Context, d *dms, id string) {
	drafts := d.failedDrafts[id]
	if len(drafts) == 0 {
		return
	}
	ui.Row(c).AlignItems(ui.Center).Gap(8).Padding(6, 8).Radius(8).Background(pal.hover).Children(func() {
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			ui.Text(c, tl("上条发送失败")).FontSize(11).TextColor(pal.accent)
			a.chatText(c, drafts[0], 12, pal.text).SingleLine().Selectable()
		})
		if ui.Button(c.Key("restore-failed"), tl("恢复原文")).Disabled(d.draft != "" || d.sending).Clicked() {
			d.draft = drafts[0]
			d.failedDrafts[id] = drafts[1:]
		}
	})
}

func (a *app) dmWorkCard(c *ui.Context, b ui.Element, s dy.Share, w dy.Video) {
	album := s.Album || w.IsAlbum()
	cover := cmp.Or(w.Poster, w.Cover, s.Cover)
	title := cmp.Or(strings.TrimSpace(s.Title), strings.TrimSpace(w.Desc))
	if title == "" {
		title = onOff(album, "分享的图文", "分享的视频")
	}
	h := float32(124)
	if cover == "" {
		h = 76
	} else if w.H > w.W {
		h = 188
	}
	ui.Box(c).Height(h).Clip().Children(func() {
		a.shareCover(c, b, cover, 196, h, 30)
		ui.Text(c, tl(onOff(album, "图文", "视频"))).FontSize(11).FontWeight(boldWeight(600)).TextColor(white).Background(ui.RGBA(0, 0, 0, .58)).Padding(2, 6).Radius(5).Absolute().Top(7).Left(7)
	})
	ui.Column(c).Gap(6).Padding(8, 10, 10, 10).Children(func() {
		a.chatText(c, title, 13, pal.text).MaxLines(2)
		if w.Author != "" {
			ui.Row(c).AlignItems(ui.Center).Gap(5).Children(func() {
				a.avatar(c, pal, w.Avatar, w.Author, 18)
				ui.Text(c, tl(w.Author)).FontSize(11.5).TextColor(pal.muted).SingleLine().Shrink(1).MinWidth(0)
			})
		}
	})
}
