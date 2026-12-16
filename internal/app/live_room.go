package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
)

const liveMessageLimit = 150

type liveRoomView struct {
	liveWebPage
	room      *dy.Live
	cancel    context.CancelFunc
	started   time.Time
	signedIn  bool
	status    string
	hidden    bool
	list      ui.ListState
	messages  []dy.LiveMessage
	base      uint64           // sequence number of messages[0], including messages without server IDs
	listBase  uint64           // sequence number of the first row in the displayed list
	history   []dy.LiveMessage // bounded snapshot while reading rows evicted from messages
	seen      map[uint64]bool
	seenOrder []uint64
	lottery   dy.LiveLottery

	draft        string
	pasted       bool
	input        ui.Handle
	warm         func()
	warming      bool
	sending      bool
	focused      bool
	submission   *liveCommentSubmission
	refreshChat  chan struct{}
	commentRoute liveCommentRoute
	editor       liveOfficialEditor
	send         func(string, bool, liveCommentRoute) (dy.LiveMessage, error)
	watchEcho    func(*liveCommentSubmission)
	gifts        liveGiftPanel
}

// refreshFollowLive reads one snapshot for the visible Follow page.
func (a *app) refreshFollowLive() {
	g := &a.followLiveSync
	if !g.start() {
		return
	}
	c, started := a.c, g.at
	go func() {
		rooms, _ := c.FollowLive()
		a.post(func() {
			if g.at == started { // logout may have reset it while the request was in flight
				g.busy = false
				a.followLive = rooms
			}
		})
	}()
}

func (a *app) openAccountLive(v dy.Video) {
	live := *v.Live // opening updates the slot's room, not its preview
	v.Live = &live
	a.open(&page{title: v.Author + "的直播", done: true, list: []*slot{{v: v}}})
}

func (a *app) syncLiveRoom(p *page) {
	if a.isTikTok() {
		a.closeLiveRoom()
		return
	}
	var room *dy.Live
	if !a.loginOpen && p.plays() && p.idx < len(p.list) {
		room = p.list[p.idx].v.Live
	}
	if a.liveChat != nil && a.liveChat.room == room && a.liveChat.signedIn == a.signedIn && (room == nil || a.liveChat.roomID == "" || a.liveChat.roomID == room.RoomID) {
		return
	}
	a.closeLiveRoom()
	if room == nil || !liveRoomCode.MatchString(room.WebRID) || a.win == nil || !liveRoomCode.MatchString(room.RoomID) {
		return
	}
	p.list[p.idx].clearDanmaku()
	ctx, cancel := context.WithCancel(context.Background())
	chat := &liveRoomView{room: room, cancel: cancel, started: time.Now(), signedIn: a.signedIn, status: "正在连接直播消息…"}
	chat.liveWebPage = liveWebPage{webRID: room.WebRID, roomID: room.RoomID, alive: func() bool { return a.liveChat == chat && chat.signedIn == a.signedIn }}
	a.liveChat = chat
	if chat.signedIn {
		chat.refreshChat = make(chan struct{}, 1)
		chat.warm = func() {
			// Start navigation while the user types. No message text or
			// evaluation is needed until they explicitly submit the draft.
			if _, done, err := a.acquireLiveWritePage(ctx, &chat.liveWebPage); err == nil {
				done()
			}
		}
		chat.watchEcho = func(last *liveCommentSubmission) {
			if chat.view == nil || last.id == 0 {
				return
			}
			watch, stop := context.WithTimeout(ctx, 12*time.Second)
			last.stop = stop
			go a.watchLiveComment(watch, stop, chat, last, chat.view.Page().EvalContext)
		}
		target := dy.Live{RoomID: room.RoomID, WebRID: room.WebRID}
		chat.send = func(text string, pasted bool, route liveCommentRoute) (dy.LiveMessage, error) {
			return a.postRoomComment(ctx, &chat.liveWebPage, target, text, pasted, route, "room")
		}
		chat.gifts.load = func() (dy.LiveGiftPanel, error) {
			eval, done, err := a.liveWritePage(ctx, &chat.liveWebPage, liveReadGiftList)
			if err != nil {
				return dy.LiveGiftPanel{}, err
			}
			defer done()
			return dy.ReadLiveGiftPanel(ctx, eval, *room)
		}
		chat.gifts.send = func(gift dy.LiveGift) error {
			action := livePostGift
			if gift.Catalog {
				action = livePostCatalogGift
			}
			eval, done, err := a.liveWritePage(ctx, &chat.liveWebPage, action)
			if err != nil {
				return err
			}
			defer done()
			return dy.SendLiveGift(ctx, eval, *room, gift)
		}
	}
	if a.c != nil {
		go func() {
			call, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			lottery, err := a.c.LiveLottery(call, *room)
			if err == nil && lottery.ID != 0 {
				a.post(func() {
					if a.liveChat == chat && chat.lottery.ID == 0 {
						chat.lottery = lottery
					}
				})
			}
		}()
	}
	if !chat.signedIn {
		go a.readGuestLiveRoom(ctx, chat)
	} else if a.c != nil {
		go a.readLiveRoom(ctx, chat, a.c.LivePoll(*room))
	}
}

func (a *app) closeLiveRoom() {
	if chat := a.liveChat; chat != nil {
		a.liveChat = nil
		if chat.cancel != nil {
			chat.cancel()
		}
		chat.closeWeb()
		chat.editor.close()
	}
}

func (a *app) readLiveRoom(ctx context.Context, chat *liveRoomView, poll func(context.Context) ([]dy.LiveMessage, time.Duration, error)) {
	previous := "正在连接直播消息…"
	for {
		call, cancel := context.WithTimeout(ctx, 8*time.Second)
		messages, wait, err := poll(call)
		cancel()
		if ctx.Err() != nil {
			return
		}
		now := time.Now()
		status := ""
		if err != nil {
			status = "正在连接直播消息…"
			if now.Sub(chat.started) > 10*time.Second {
				status = "正在等待直播消息恢复…"
			}
			if wait <= 0 {
				wait = 3 * time.Second
			}
		}
		if len(messages) != 0 || status != previous {
			previous = status
			a.post(func() {
				if a.liveChat != chat {
					return
				}
				chat.status = status
				p := a.cur()
				if p.plays() && p.idx < len(p.list) && p.list[p.idx].v.Live == chat.room {
					a.addLiveMessages(chat, p.list[p.idx], messages, now)
				}
			})
		}
		if !waitLivePoll(ctx, chat.refreshChat, wait, err == nil) {
			return
		}
	}
}

// After a write, bring forward just the next read on the same cursor. Never
// overlap polls, shorten error backoff or go below LivePoll's 800ms floor.
func waitLivePoll(ctx context.Context, refresh <-chan struct{}, wait time.Duration, healthy bool) bool {
	if !healthy {
		refresh = nil
	}
	start := time.Now()
	select {
	case <-ctx.Done():
		return false
	case <-time.After(wait):
		return true
	case <-refresh:
		select {
		case <-ctx.Done():
			return false
		case <-time.After(min(wait, 800*time.Millisecond) - time.Since(start)):
			return true
		}
	}
}

func (a *app) addLiveMessages(chat *liveRoomView, s *slot, messages []dy.LiveMessage, now time.Time) {
	if chat.seen == nil {
		chat.seen = make(map[uint64]bool)
	}
	at := now.Sub(chat.started)
	s.pruneDanmaku(at, a.dmRealFlight())
	for _, msg := range messages {
		// An early polling result may already have left the visible list
		// before the receipt arrives. Still acknowledge an exact later push.
		if last := chat.submission; last != nil && !chat.sending && (msg.ID == last.id && last.id != 0 || !chat.seen[msg.ID]) {
			last.observe(msg, now)
		}
		if msg.ID != 0 {
			if chat.seen[msg.ID] {
				// Later batches may fill in a missing badge.
				if len(msg.Badges) != 0 {
					for i := range chat.messages {
						if previous := &chat.messages[i]; previous.ID == msg.ID {
							previous.Badges = msg.Badges
							break
						}
					}
				}
				continue
			}
			chat.seen[msg.ID] = true
			chat.seenOrder = append(chat.seenOrder, msg.ID)
		}
		if lottery := msg.Lottery; lottery.ID != 0 {
			switch {
			case lottery.DrawAt.After(now):
				if lottery.ID == chat.lottery.ID && lottery.Prize == "" {
					lottery.Prize = chat.lottery.Prize
				}
				chat.lottery = lottery
			case lottery.ID == chat.lottery.ID || chat.lottery.ID == 0:
				chat.lottery = dy.LiveLottery{ID: lottery.ID}
			}
			continue
		}
		chat.messages = append(chat.messages, msg)
		if msg.GiftCount == 0 && !a.paused && !a.dmHidden(a.shortMode()) && !a.clear && len(s.danmaku) < 64 {
			d := dy.Danmaku{At: at, Text: msg.Text}
			if n := len(s.danmaku); n != 0 && s.danmaku[n-1].At >= d.At {
				d.At = s.danmaku[n-1].At + time.Millisecond
			}
			s.danmaku = append(s.danmaku, d)
		}
	}
	chat.trimMessages()
	if len(chat.seenOrder) > 400 {
		cut := len(chat.seenOrder) - 400
		for _, id := range chat.seenOrder[:cut] {
			delete(chat.seen, id)
		}
		chat.seenOrder = chat.seenOrder[:copy(chat.seenOrder, chat.seenOrder[cut:])]
	}
}

func (chat *liveRoomView) trimMessages() {
	cut := len(chat.messages) - liveMessageLimit
	if cut <= 0 {
		return
	}
	// A burst can evict the row the reader is looking at. Keep one window
	// for them until they return to the end. Multiple batches may arrive
	// between layouts, so compare sequence numbers, not slice indices.
	nextBase := chat.base + uint64(cut)
	first, last := chat.list.Visible()
	if chat.history == nil && last >= first && !chat.list.AtEnd() && nextBase > chat.listBase+uint64(first) {
		chat.history = slices.Clone(chat.messages[:liveMessageLimit])
		chat.listBase = chat.base
	}
	chat.base = nextBase
	chat.messages = slices.Delete(chat.messages, 0, cut)
}

func (a *app) liveLotteryBadge(c *ui.Context, lottery dy.LiveLottery) {
	left := lottery.DrawAt.Sub(a.clockNow())
	if left <= 0 {
		return
	}
	c.After(min(time.Second, left))
	ui.Column(c.Key("live-lottery")).Absolute().Top(44).Right(16).MaxWidth(200).Padding(6, 10).Gap(3).
		Radius(8).Background(ui.RGBA(0, 0, 0, 0.72)).PassThrough().Children(func() {
		ui.Text(c, tl("福袋 · "+clock(left.Round(time.Second)))).FontSize(12).FontWeight(700).TextColor(white)
		if lottery.Prize != "" {
			ui.Text(c, tl(lottery.Prize)).FontSize(11).TextColor(white).SingleLine()
		}
	})
}

func (a *app) liveMessagePanel(c *ui.Context, chat *liveRoomView) {
	_, last := chat.list.Visible()
	reading := last >= 0 && !chat.list.AtEnd()
	if !reading {
		chat.history = nil
	}
	a.panelWidth(ui.Column(c.Key("live-messages:"+chat.room.WebRID)), 316).Radius(12).Clip().Background(pal.raised).Children(func() {
		ui.Row(c).Padding(12, 14).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl("直播互动")).FontSize(14).FontWeight(700).Grow(1)
			if reading {
				if ui.Link(c.Key("latest"), tl("↓ 回到最新"), "").FontSize(12).TextColor(pal.accent).Clicked() {
					chat.history = nil
					chat.list.ScrollToEnd()
				}
				ui.Box(c).Width(4)
			} else if !chat.signedIn {
				ui.Text(c, tl("登录后可发言和看礼物")).FontSize(11).TextColor(pal.muted)
			} else if len(chat.messages) > 0 {
				ui.Text(c, tl("右键复制评论")).FontSize(11).TextColor(pal.muted).SingleLine().Shrink(1).MinWidth(0)
			}
			if ui.Link(c.Key("gift"), tl("送礼"), "").FontSize(12).FontWeight(600).TextColor(commentLinkInk()).Clicked() {
				if chat.signedIn {
					a.openLiveGifts(chat)
				} else {
					a.openLogin()
				}
			}
			if iconButton(c.Key("close"), iconClose, 15, pal.muted, "关闭直播互动").Clicked() {
				chat.hidden = true
			}
		})
		if chat.status != "" || len(chat.messages) == 0 {
			ui.Text(c, tl(onOff(chat.status != "", chat.status, "等待直播消息…"))).Padding(4, 14, 8, 14).FontSize(12).TextColor(pal.muted)
		}
		ui.Column(c).Grow(1).MinHeight(0).Children(func() { // the list, above the field to write in
			listFoot(c)
			rows := chat.history
			if rows == nil {
				rows, chat.listBase = chat.messages, chat.base
			}
			// Let the list handle wheel motion and anchor the first visible
			// message as older rows leave, including variable-height rows.
			chat.list.FollowEnd = true
			chat.list.Key = func(i int) any { return chat.listBase + uint64(i) }
			ui.List(c.Key("messages"), &chat.list, len(rows), func(i int) {
				msg := rows[i]
				body := msg.Text
				if msg.GiftCount > 0 {
					body = fmt.Sprintf(tl("送出 %s ×%d"), msg.Text, msg.GiftCount)
				}
				a.liveMessageLine(c, msg).Selectable().ContextMenu(commentCopyMenu(c, msg.User, body))
			}).Grow(1).MinHeight(0).Padding(0, 14, listFade, 14)
		})
		a.liveCommentInput(c, chat)
	})
}

func (a *app) liveMessageLine(c *ui.Context, msg dy.LiveMessage) ui.Element {
	name := onOff(msg.User != "", msg.User, "观众")
	author, gift := liveMessageColors(pal.dark)
	color, byline, body := pal.text, name+"：", msg.Text
	prefix := make([]ui.Span, 0, 2*len(msg.Badges)+4)
	var label strings.Builder
	offset := 0
	for _, badge := range msg.Badges {
		span := liveBadgeSpan(badge)
		prefix = append(prefix, span, ui.Span{Text: " "})
		label.WriteString(badge.Label)
		label.WriteByte(' ')
		offset += utf8.RuneCountInString(span.Text) + 1
	}
	if msg.GiftCount > 0 {
		color, byline, body = gift, name+" ", fmt.Sprintf("%s ×%d", msg.Text, msg.GiftCount)
	}
	prefix = append(prefix, ui.Span{Text: byline, Color: author, Weight: 500})
	label.WriteString(byline)
	offset += utf8.RuneCountInString(byline)
	giftAt := -1
	var icon *ui.Bitmap
	if msg.GiftCount > 0 {
		verb := tl("送出") + " "
		prefix = append(prefix, ui.Span{Text: verb}, ui.Span{Text: "\uFFFC", ObjectWidth: 18, ObjectHeight: 16, ObjectDescent: 3})
		label.WriteString(verb)
		giftAt = offset + utf8.RuneCountInString(verb)
		offset = giftAt + 1
		if msg.GiftIcon != "" && a.img != nil {
			icon = a.img.getSized(msg.GiftIcon, 64)
		}
	}
	label.WriteString(body)
	spans, pics := a.emojiSpans(body, 13, 0)
	return ui.RichText(c, append(prefix, spans...)...).FontSize(13).TextColor(color).Label(tl(label.String())).Padding(4, 0).
		DrawObjects(func(p *ui.Painter, at int, r ui.Rect) {
			switch {
			case at != giftAt:
				pics.draw(p, at-offset, r)
			case icon != nil:
				p.Image(icon, r, ui.Contain)
			default:
				p.Icon(liveGiftGlyph, r, gift)
			}
		})
}

func (a *app) liveCommentInput(c *ui.Context, chat *liveRoomView) {
	ui.Column(c.Key("compose")).Padding(8, 14, 12, 14).Gap(6).Children(func() {
		if !chat.signedIn {
			if ui.Button(c.Key("login"), tl("登录后发评论")).Clicked() {
				a.openLogin()
			}
			return
		}
		a.liveCommentRoutePicker(c, &chat.commentRoute, chat.sending, chat.room.WebRID)
		if chat.commentRoute == liveCommentOfficial {
			if last := chat.editor.last; last != nil && !last.exact && last.id != 0 {
				for _, row := range chat.messages {
					if row.ID == last.id {
						last.observe(row, a.clockNow())
						break
					}
				}
			}
			a.renderLiveEditor(c, &chat.editor, a.win, chat.room.WebRID, chat.room.RoomID)
			return
		}
		chat.editor.close()
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			in := ui.TextInputBase(c.Key("input"), &chat.draft).Bind(&chat.input).Grow(1).Shrink(1).MinWidth(0).
				OnPaste(func(value string) bool {
					if value != "" {
						chat.pasted = true
					}
					return false
				}).
				Height(32).PaddingX(9).Radius(7).Background(pal.hover).FontSize(13).Placeholder(tl("说点什么…")).Label(tl("直播评论内容"))
			n := utf8.RuneCountInString(strings.TrimSpace(chat.draft))
			button := ui.Button(c.Key("send"), tl(onOff(chat.sending, "发送中…", "发送"))).Label(tl("发送直播评论")).
				Disabled(chat.send == nil || chat.sending || n == 0 || n > dy.LiveCommentLimit)
			focused, changed := in.Focused(), in.Changed()
			if changed && n == 0 {
				chat.pasted = false
			}
			if (focused && !chat.focused) || (changed && !in.Composing() && n > 0 && n <= dy.LiveCommentLimit) {
				a.warmLiveComment(chat)
			}
			chat.focused = focused
			if (in.Submitted() && !in.Composing()) || button.Clicked() {
				a.sendLiveComment(chat)
			}
		})
		if n := utf8.RuneCountInString(strings.TrimSpace(chat.draft)); n > dy.LiveCommentLimit {
			ui.Text(c, tl(fmt.Sprintf("最多 %d 个字，已输入 %d 个", dy.LiveCommentLimit, n))).FontSize(11).TextColor(commentLinkInk())
		} else if last := chat.submission; last != nil && !chat.sending {
			last.status(c, &chat.draft, &chat.pasted, a.clockNow())
		}
	})
}

func (a *app) warmLiveComment(chat *liveRoomView) {
	if a.liveChat != chat || !a.signedIn || !chat.signedIn || chat.sending || chat.warming || chat.warm == nil || chat.webBusy > 0 {
		return
	}
	chat.keepWarm = true
	if chat.view != nil {
		a.idleLiveWritePage(&chat.liveWebPage)
		return
	}
	chat.warming = true
	go func() {
		chat.warm()
		a.post(func() { chat.warming = false })
	}()
}

func (a *app) sendLiveComment(chat *liveRoomView) {
	if a.liveChat != chat || !a.signedIn || !chat.signedIn || chat.send == nil || chat.sending || chat.commentRoute != liveCommentDirect || a.acctBusy || a.loginOpen || chat.room == nil || chat.room.Ended || (chat.roomID != "" && chat.roomID != chat.room.RoomID) {
		return
	}
	draft := chat.draft
	text := strings.TrimSpace(draft)
	if err := dy.ValidateLiveComment(text); err != nil {
		if text != "" {
			a.toast = err.Error()
		}
		return
	}
	uid, _ := strconv.ParseUint(a.me.UID, 10, 64)
	if previous := chat.submission; previous != nil && previous.stop != nil {
		previous.stop()
	}
	last := &liveCommentSubmission{started: a.clockNow(), text: text, uid: uid, pasted: chat.pasted}
	// The response and the room's copy can arrive in either order. Only a
	// room message belongs in the list or the on-screen danmaku.
	first := chat.base + uint64(len(chat.messages))
	chat.keepWarm = true
	chat.sending, chat.submission, chat.draft, chat.pasted = true, last, "", false
	send, route := chat.send, chat.commentRoute
	go func() {
		msg, err := send(text, last.pasted, route)
		a.post(func() {
			if a.liveChat != chat || chat.submission != last || !a.signedIn {
				return
			}
			chat.sending = false
			if chat.roomID != "" && chat.roomID != chat.room.RoomID {
				chat.submission = nil
				return
			}
			if err == nil && msg.ID == 0 {
				err = dy.ErrLiveCommentUnconfirmed
			}
			last.finished, last.id, last.err = a.clockNow(), msg.ID, err
			last.visibilityUnknown = msg.SelfSeeStatus != 0
			if msg.UserID != 0 && last.uid != 0 && last.uid != msg.UserID {
				last.visibilityUnknown = true
				last.id = 0
				last.uid = 0
				log.Printf("douyin: live comment receipt account mismatch")
				return
			}
			if msg.UserID != 0 {
				last.uid = msg.UserID
			}
			if err != nil && !errors.Is(err, dy.ErrLiveCommentUnconfirmed) {
				if chat.draft == "" {
					chat.draft, chat.pasted = draft, last.pasted
				}
				return
			}
			for _, row := range chat.messages[max(first, chat.base)-chat.base:] {
				last.observe(row, last.finished)
			}
			if last.echoed.IsZero() {
				if chat.watchEcho != nil && err == nil {
					chat.watchEcho(last)
				}
				select {
				case chat.refreshChat <- struct{}{}:
				default:
				}
			}
		})
	}()
}
