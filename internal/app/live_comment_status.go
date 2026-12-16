package app

import (
	"errors"
	"log"
	"strings"
	"time"

	"douyin/internal/dy"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type liveCommentRoute uint8

const (
	liveCommentDirect liveCommentRoute = iota
	liveCommentOfficial
)

func (a *app) liveCommentRoutePicker(c *ui.Context, route *liveCommentRoute, sending bool, webRID string) {
	ui.Row(c.Key("comment-route")).AlignItems(ui.Center).Gap(8).Children(func() {
		// Open only the public room address. The browser owns its own login
		// and draft. Never include a message or retry a write in the URL.
		if liveRoomCode.MatchString(webRID) && webRID != "0" &&
			ui.Link(c.Key("browser-chat"), tl("浏览器发言 ↗"), "").FontSize(11).TextColor(commentLinkInk()).Clicked() {
			if err := mygo.Shell.OpenExternal(liveRoomURL(webRID)); err != nil {
				a.toast = "打不开浏览器：" + err.Error()
			}
		}
		ui.Spacer(c)
		segmented(c, "route", "发送方式", onOff(*route == liveCommentDirect, "接口直发", "官网发送"), []string{"官网发送", "接口直发"}, func(opt string) {
			if !sending {
				*route = onOff(opt == "接口直发", liveCommentDirect, liveCommentOfficial)
			}
		})
	})
}

// Only the most recent submission owns the compose hint. It is never a room
// row: the HTTP endpoint can accept a comment the room does not distribute.
type liveCommentSubmission struct {
	started, finished, echoed time.Time
	id, uid                   uint64
	text                      string
	err                       error
	exact                     bool
	pasted, visibilityUnknown bool
	stop                      func()
}

func (last *liveCommentSubmission) observe(msg dy.LiveMessage, now time.Time) {
	if last.exact || msg.GiftCount != 0 || msg.Lottery.ID != 0 ||
		(last.uid != 0 && msg.UserID != 0 && last.uid != msg.UserID) ||
		(last.err != nil && !errors.Is(last.err, dy.ErrLiveCommentUnconfirmed)) {
		return
	}
	// Some pushes carry a different envelope ID. A recent match on the
	// numeric account and text is useful evidence, never a deduplication key.
	exact := last.id != 0 && msg.ID == last.id
	if !exact && (last.text == "" || !last.echoed.IsZero() || last.uid == 0 || msg.UserID != last.uid ||
		msg.Text != last.text || now.Before(last.started) || now.Sub(last.started) > 30*time.Second) {
		return
	}
	last.echoed, last.exact = now, exact
	if last.stop != nil {
		last.stop()
	}
	log.Printf("douyin: live comment room echo elapsed=%dms exact=%t", now.Sub(last.started).Milliseconds(), exact)
}

func (last *liveCommentSubmission) status(c *ui.Context, draft *string, pasted *bool, now time.Time) {
	const wait = 15 * time.Second
	age := now.Sub(last.finished)
	color := pal.muted
	var hint string
	switch {
	case last.visibilityUnknown && age < time.Minute:
		hint, color = "已提交，抖音未确认其他观众可见，请勿重复发送", commentLinkInk()
		c.After(time.Minute - age)
	case !last.echoed.IsZero():
		left := last.echoed.Add(3 * time.Second).Sub(now)
		if left <= 0 {
			return
		}
		c.After(left)
		hint = "已收到直播间回传"
		if !last.exact {
			hint = "直播间出现了你发的相同内容"
		}
	case last.err != nil:
		hint, color = last.err.Error(), commentLinkInk()
	case age < wait:
		hint = "已提交，等待直播间回传…"
		c.After(wait - age)
	case age < time.Minute:
		hint, color = "已受理，未收到直播间回传。其他人可能看不到，请勿重发", commentLinkInk()
		c.After(time.Minute - age)
	default:
		return
	}
	ui.Text(c, tl(hint)).FontSize(11).TextColor(color)
	if draft != nil && last.text != "" && last.err != nil && last.echoed.IsZero() && strings.TrimSpace(*draft) != last.text {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, last.text).FontSize(12).TextColor(pal.text).Grow(1).MinWidth(0).MaxLines(2).Selectable().
				ContextMenu(commentCopyMenu(c, "", last.text))
			if *draft == "" && ui.Link(c.Key("restore"), tl("取回原文"), "").FontSize(12).TextColor(pal.accent).Clicked() {
				*draft, *pasted = last.text, last.pasted
			}
		})
	}
}

func init() {
	enText["发送方式"] = "Send via"
	enText["浏览器发言 ↗"] = "Browser ↗"
	enText["接口直发"] = "Direct API"
	enText["官网发送"] = "Web editor"
	enText["已提交，抖音未确认其他观众可见，请勿重复发送"] = "Submitted, visibility to others unconfirmed. Please don’t resend."
	enText["取回原文"] = "Restore draft"
	enText["已收到直播间回传"] = "Seen in room chat"
	enText["直播间出现了你发的相同内容"] = "Matching text from your account appeared in chat"
	enText["已提交，等待直播间回传…"] = "Submitted, waiting for room chat…"
	enText["已受理，未收到直播间回传。其他人可能看不到，请勿重发"] = "Accepted but not seen in chat. Others may not see this. Don’t resend."
}
