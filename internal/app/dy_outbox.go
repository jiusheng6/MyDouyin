package app

import (
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
)

// dyOutbox sends what the user asked Douyin to deliver (a share to a friend,
// a direct message) in the background, one at a time in the order asked
// (#950). Every send goes through the app's one Douyin page, which takes one
// at a time anyway; a queue keeps them in order instead of racing for it.
// Its goroutine ends when nothing is left to send.
type dyOutbox struct {
	mu      sync.Mutex
	jobs    []func()
	running bool
}

func (o *dyOutbox) add(job func()) {
	o.mu.Lock()
	o.jobs = append(o.jobs, job)
	start := !o.running
	o.running = true
	o.mu.Unlock()
	if start {
		go o.drain()
	}
}

func (o *dyOutbox) drain() {
	for {
		o.mu.Lock()
		if len(o.jobs) == 0 {
			o.running = false
			o.mu.Unlock()
			return
		}
		job := o.jobs[0]
		o.jobs[0] = nil
		o.jobs = o.jobs[1:]
		o.mu.Unlock()
		job()
	}
}

// shareTo sends v to u in a direct message, the panel's button showing how
// it goes; one that fails can be tried again, and says why. It goes in the
// background behind the other sends (#950): the panel can close, the video
// go on. One that may have gone without Douyin confirming it stays
// unconfirmed, not to be sent twice (#993).
func (a *app) shareTo(v dy.Video, u dy.Sharee) {
	if a.sendShare == nil {
		return
	}
	if a.shared == nil {
		a.shared = map[string]string{}
	}
	key := shareKey(v, u)
	a.shared[key] = "sending"
	delete(a.shareFail, key)
	send, post := a.sendShare, a.accountPost()
	a.outbox.add(func() {
		err := send(v, u)
		post(func() {
			if errors.Is(err, dy.ErrShareUnconfirmed) {
				a.shared[key] = "unconfirmed"
				a.toast = "分享给" + u.Name + "：" + err.Error()
				return
			}
			if err != nil {
				delete(a.shared, key)
				a.imSendFailed("share", err, "分享", func(msg string) { a.shareFailed(key, u, msg) })
				return
			}
			a.shared[key] = "done"
		})
	})
}

// shareFailed keeps why u got nothing under their row in the panel, and says
// so in a toast when the panel is not there to show it.
func (a *app) shareFailed(key string, u dy.Sharee, msg string) {
	if a.shareFail == nil {
		a.shareFail = map[string]string{}
	}
	a.shareFail[key] = "没分享给" + u.Name + "：" + msg
	if !a.shareOpen {
		a.toast = a.shareFail[key]
	}
}

// shareLinkTo sends u the link of v as a text message, for a share Douyin's
// panel did not take: messages go another way than its share panel (#1493).
func (a *app) shareLinkTo(v dy.Video, u dy.Sharee) {
	sendDM, chats := a.sendDM, a.fetchDMs
	if a.c != nil {
		if sendDM == nil {
			sendDM = a.c.SendDirectMessage
		}
		if chats == nil {
			chats = a.c.Chats
		}
	}
	if a.shared == nil {
		a.shared = map[string]string{}
	}
	key, text := shareKey(v, u), strings.TrimSpace(v.Desc+"\n"+a.videoURL(v))
	a.shared[key] = "sending"
	delete(a.shareFail, key)
	post := a.accountPost()
	a.outbox.add(func() {
		err := sendNoteTo(chats, sendDM, u, text)
		post(func() {
			if err != nil {
				delete(a.shared, key)
				a.imSendFailed("share", err, "发链接", func(msg string) { a.shareFailed(key, u, msg) })
				return
			}
			a.shared[key] = "done"
			a.toast = "已把链接私信发给" + u.Name
		})
	})
}

// dmOutgoing is a text reply on its way: shown at the end of its chat as
// soon as it is sent, its draft cleared for the next one, until Douyin
// confirms it or turns it down.
type dmOutgoing struct {
	chat     string
	text     string
	queuedAt time.Time
}

// queueDMText sends text to ch in the background: the composer is free at
// once, and the reply shows as sending in the chat. draft is what the box
// held, put back if the send fails.
func (a *app) queueDMText(d *dms, ch dy.Chat, draft, text string, send func(dy.Chat, string) (dy.Message, error)) {
	d.outgoing = append(d.outgoing, &dmOutgoing{chat: ch.ID, text: text, queuedAt: time.Now()})
	d.list.ScrollToEnd()
	if !d.sending {
		d.sending, d.sendChat = true, ch.ID
	}
	d.draft, d.sendError = "", ""
	delete(d.drafts, ch.ID)
	post := a.accountPost()
	a.outbox.add(func() {
		msg, err := send(ch, text)
		post(func() { a.dmTextDone(d, ch, draft, text, msg, err) })
	})
}

// dmTextDone settles the oldest reply on its way, which the outbox sent.
func (a *app) dmTextDone(d *dms, ch dy.Chat, draft, text string, msg dy.Message, err error) {
	if a.dms != d || len(d.outgoing) == 0 {
		return
	}
	d.outgoing[0] = nil
	d.outgoing = d.outgoing[1:]
	d.sending, d.sendChat = len(d.outgoing) > 0, ""
	if d.sending {
		d.sendChat = d.outgoing[0].chat
	}
	if err != nil {
		// Keep the failed text available even if the user has started a new draft.
		d.restoreFailedDM(ch.ID, draft, d.viewing(ch.ID))
		a.dmSendFailed(d, ch, err)
		return
	}
	if msg.Text == "" {
		msg.Text = text
	}
	a.dmAppendSent(d, ch, msg)
}

// dmOutgoingBubble draws one pending row of the virtualized chat.
func (a *app) dmOutgoingBubble(c *ui.Context, o *dmOutgoing) {
	ui.Row(c).Gap(7).Justify(ui.End).AlignItems(ui.Center).Children(func() {
		ui.Spinner(c).Size(14, 14).TextColor(pal.muted)
		ui.Column(c).MaxWidth(250).Padding(8, 12).Radius(12).Background(pal.press).Gap(3).Children(func() {
			a.chatText(c, o.text, 13.5, pal.text).Selectable()
			ui.Text(c, tl("发送中…")).FontSize(10).TextColor(pal.muted)
		})
	})
}
