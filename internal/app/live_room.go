package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
	"douyin/internal/hub"
	livepkg "douyin/internal/live"
)

const liveMessageLimit = 150

type liveRoomView struct {
	liveWebPage
	room      *dy.Live
	ctx       context.Context
	cancel    context.CancelFunc
	started   time.Time
	signedIn  bool
	private   bool // 无痕模式: the signed-in account stays out, and a guest reads the room (#1622)
	status    string
	hidden    bool
	list      ui.ListState
	scroll    ui.ScrollState
	messages  []dy.LiveMessage
	base      uint64           // sequence number of messages[0], including messages without server IDs
	listBase  uint64           // sequence number of the first row in the displayed list
	listRows  []int            // displayed row to source index when gifts are hidden
	history   []dy.LiveMessage // bounded snapshot while reading rows evicted from messages
	seen      map[uint64]bool
	seenOrder []uint64
	lottery   dy.LiveLottery

	draft     string
	input     ui.Handle
	sending   bool
	sendError string
	send      func(string) (dy.LiveMessage, error)
	gifts     liveGiftPanel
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
				for _, v := range rooms {
					a.noteAuthorLive(dy.User{ID: v.AuthorID, OnAir: v.Live != nil && !v.Live.Ended})
				}
			}
		})
	}()
}

// liveStripWait is the least time between two rooms of a strip gone through
// with the wheel or keys: each asks Douyin for the room and joins its chat, and
// Douyin turns away those who ask too often (#758).
const liveStripWait = time.Second

func (a *app) openAccountLive(v dy.Video) {
	a.openLiveRooms([]dy.Video{v}, 0)
}

// openLiveRooms plays rooms[at], with the wheel and ↑/↓ going on to the
// others in their order.
func (a *app) openLiveRooms(rooms []dy.Video, at int) {
	p := &page{title: rooms[at].Author + "的直播", done: true, liveStrip: true, idx: at}
	if len(rooms) > 1 {
		p.title = "直播中"
	}
	for _, v := range rooms {
		live := *v.Live // opening updates the slot's room, not its preview
		v.Live = &live
		p.list = append(p.list, &slot{v: v})
	}
	a.open(p)
}

func (a *app) setLiveChatHidden(hidden bool) {
	a.liveChatHidden = hidden
	if chat := a.liveChat; chat != nil {
		chat.hidden = hidden
	}
}

func (a *app) toggleLiveChat() {
	if a.liveChat == nil || a.theater {
		return
	}
	a.keepLiveRoom()
	a.setLiveChatHidden(!a.liveChat.hidden && !a.clear)
	if !a.liveChat.hidden {
		a.setClear(false)
		a.notes, a.dms, a.sheet = nil, nil, nil
	}
}

func (a *app) toggleLiveFullscreenCompose(c *ui.Context) {
	if a.liveChat == nil {
		return
	}
	if a.liveFullscreenCompose {
		a.closeLiveFullscreenCompose()
		dropFocus(c)
		return
	}
	a.liveFullscreenCompose = true
	if a.liveChat.signedIn {
		a.liveChat.input.RequestFocus(c)
	}
}

func (a *app) closeLiveFullscreenCompose() {
	a.liveFullscreenCompose = false
	if a.liveChat != nil {
		a.liveChat.input.CancelFocus()
	}
}

func (a *app) syncLiveRoom(p *page) {
	if a.isTikTok() {
		a.closeLiveRoom()
		return
	}
	var room *dy.Live
	if !a.loginOpen && p.plays() && p.idx < len(p.list) {
		if s := p.list[p.idx]; !a.livePreviews(p, s) {
			room = s.v.Live
		}
	}
	private := a.signedIn && a.hub.Pause().For(hub.Douyin)
	if a.liveChat != nil && a.liveChat.room == room && a.liveChat.signedIn == a.signedIn && a.liveChat.private == private {
		if chat := a.liveChat; chat != nil && chat.presence == liveOut && (p.isLiveOnly() || p.liveStrip || a.enteredLiveRoom(p) != nil) {
			a.joinLiveRoom(chat, liveJoinDelay)
		}
		return
	}
	a.closeLiveRoom()
	if room == nil || !liveRoomCode.MatchString(room.WebRID) || a.win == nil || !liveRoomCode.MatchString(room.RoomID) {
		return
	}
	p.list[p.idx].clearDanmaku()
	ctx, cancel := context.WithCancel(context.Background())
	chat := &liveRoomView{room: room, ctx: ctx, cancel: cancel, started: time.Now(), signedIn: a.signedIn, private: private, hidden: a.liveChatHidden, status: "正在连接直播消息…"}
	chat.liveWebPage = liveWebPage{webRID: room.WebRID, alive: func() bool { return a.liveChat == chat && chat.signedIn == a.signedIn }}
	a.liveChat = chat
	if chat.signedIn {
		chat.send = func(text string) (dy.LiveMessage, error) {
			eval, done, err := a.liveWritePage(ctx, &chat.liveWebPage, livePostComment)
			if err != nil {
				return dy.LiveMessage{}, err
			}
			defer done()
			return dy.SendLiveComment(ctx, eval, *room, text)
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
	if a.c != nil && !private { // it asks with the login
		c := a.c
		go func() {
			call, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			lottery, err := c.LiveLottery(call, *room)
			if err == nil && lottery.ID != 0 {
				a.post(func() {
					if a.liveChat == chat && chat.lottery.ID == 0 {
						chat.lottery = lottery
					}
				})
			}
		}()
	}
	if !chat.signedIn || private {
		go a.readGuestLiveRoom(ctx, chat)
	} else if a.c != nil {
		go a.readLiveRoom(ctx, chat, a.c.LivePoll(*room))
	}
	switch {
	case p.isLiveOnly() || p.liveStrip:
		a.joinLiveRoom(chat, liveJoinDelay)
	case a.enteredLiveRoom(p) != nil:
		a.joinLiveRoom(chat, 0)
	}
}

// joinLiveRoom has the signed-in account enter chat's room. A room met in a
// feed is only previewed until the viewer asks, by going into it
// (enterLiveRoom), by 进入直播间 or by writing in it; 直播 tabs and 直播中 strips ask for their rooms (#1622).
func (a *app) joinLiveRoom(chat *liveRoomView, delay time.Duration) {
	if a.win != nil && chat.signedIn && !chat.private {
		a.joinLivePage(chat.ctx, &chat.liveWebPage, delay)
	}
}

// livePresenceRow tells whether the account is in the room, and offers to
// enter it.
func (a *app) livePresenceRow(c *ui.Context, chat *liveRoomView) {
	if !chat.signedIn {
		return
	}
	text, button := "预览中，主播看不到你", "进入直播间"
	switch {
	case chat.private:
		text, button = "无痕模式，主播看不到你", ""
	case chat.presence == liveJoining:
		text, button = "正在进入直播间…", ""
	case chat.presence == liveJoined:
		text, button = "已进入直播间", ""
	case chat.presence == liveJoinFailed:
		text, button = chat.joinError, "重试"
	}
	ui.Row(c.Key("presence")).Padding(0, 14, 8, 14).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, tl(text)).FontSize(12).TextColor(pal.muted).Grow(1).Shrink(1).MinWidth(0)
		if button != "" && ui.Link(c.Key("join"), tl(button), "").FontSize(12).TextColor(commentLinkColor).Clicked() {
			a.keepLiveRoom()
			a.joinLiveRoom(chat, 0)
		}
	})
}

func (a *app) closeLiveRoom() {
	if chat := a.liveChat; chat != nil {
		a.closeLiveFullscreenCompose()
		a.liveChat = nil
		if chat.cancel != nil {
			chat.cancel()
		}
		chat.closeWeb()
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
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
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
		if msg.ID != 0 {
			if chat.seen[msg.ID] {
				// The live push can supply badges that were absent from the send receipt.
				if len(msg.Badges) != 0 || msg.Avatar != "" {
					for i := range chat.messages {
						if previous := &chat.messages[i]; previous.ID == msg.ID {
							if msg.Avatar != "" {
								previous.Avatar = msg.Avatar
							}
							if len(msg.Badges) != 0 {
								previous.Badges = msg.Badges
							}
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
		if msg.GiftCount == 0 && !a.paused && a.dmShows(a.shortMode()) && len(s.danmaku) < 64 {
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

func (chat *liveRoomView) messageIndex(row int) int {
	if len(chat.listRows) != 0 {
		return chat.listRows[row]
	}
	return row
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
	if chat.history == nil && last >= first && !chat.list.AtEnd() && nextBase > chat.listBase+uint64(chat.messageIndex(first)) {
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
		ui.Text(c, tl("福袋 · "+clock(left.Round(time.Second)))).FontSize(12).FontWeight(boldWeight(700)).TextColor(white)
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
			ui.Text(c, tl("直播互动")).FontSize(14).FontWeight(boldWeight(700)).Grow(1)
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
			a.liveGiftsToggle(c)
			if ui.Link(c.Key("gift"), tl("送礼"), "").FontSize(12).FontWeight(boldWeight(600)).TextColor(commentLinkInk()).Clicked() {
				if chat.signedIn {
					a.openLiveGifts(chat)
				} else {
					a.openLogin()
				}
			}
			if iconButton(c.Key("close"), iconClose, 15, pal.muted, "关闭直播互动").Clicked() {
				a.setLiveChatHidden(true)
			}
		})
		a.livePresenceRow(c, chat)
		rows := chat.history
		if rows == nil {
			rows, chat.listBase = chat.messages, chat.base
		}
		// Keep the source sequence numbers for scroll anchors and eviction,
		// including while the reader is looking at a held history window.
		chat.listRows = chat.listRows[:0]
		count := len(rows)
		if a.liveHideGifts {
			for i := range rows {
				if rows[i].GiftCount == 0 {
					chat.listRows = append(chat.listRows, i)
				}
			}
			count = len(chat.listRows)
		}
		if chat.status != "" || count == 0 {
			ui.Text(c, tl(onOff(chat.status != "", chat.status, "等待直播消息…"))).Padding(4, 14, 8, 14).FontSize(12).TextColor(pal.muted)
		}
		ui.Column(c).Grow(1).MinHeight(0).Children(func() { // the list, above the field to write in
			listFoot(c)
			// Let the list handle wheel motion and anchor the first visible
			// message as older rows leave, including variable-height rows.
			chat.list.FollowEnd = true
			chat.list.Key = func(i int) any { return chat.listBase + uint64(chat.messageIndex(i)) }
			ui.List(c.Key("messages"), &chat.list, count, func(i int) {
				msg := rows[chat.messageIndex(i)]
				body := msg.Text
				if msg.GiftCount > 0 {
					body = fmt.Sprintf(tl("送出 %s ×%d"), msg.Text, msg.GiftCount)
				}
				ui.Row(c).Gap(8).Padding(3, 0).AlignItems(ui.Start).Children(func() {
					liveChatPortrait(c, a.img, livepkg.PlatformDouyin, msg.Avatar, msg.User, liveChatNameInk(msg.User))
					a.liveMessageLine(c, msg).Grow(1).Shrink(1).MinWidth(0).Selectable().ContextMenu(commentCopyMenu(c, msg.User, body))
				})
			}).TrackScroll(&chat.scroll).Grow(1).MinHeight(0).Padding(0, 14, listFade, 14)
		})
		a.liveCommentInput(c, chat)
	})
}

// liveGiftsToggle is 屏蔽礼物 in a live chat's head, the setting 屏蔽直播礼物消息:
// on, the chat leaves out the gifts that flood it, chat and comments shown
// as before (#1137).
func (a *app) liveGiftsToggle(c *ui.Context) {
	on := a.liveHideGifts
	color := onOff(on, commentLinkInk(), pal.muted)
	b := ui.ButtonBase(c.Key("hide-gifts")).Row().Gap(2).AlignItems(ui.Center).FocusRing(false).
		Role(ui.RoleSwitch).Checked(on).Label(tl("屏蔽礼物")).Tooltip(tl("不显示「送出礼物」消息"))
	b.Children(func() {
		if on {
			ui.Icon(c, iconCheck).Size(12, 12).TextColor(color)
		}
		ui.Text(c, tl("屏蔽礼物")).FontSize(12).TextColor(color).SingleLine()
	})
	if b.Clicked() {
		a.liveHideGifts = !on
	}
}

func (a *app) liveMessageLine(c *ui.Context, msg dy.LiveMessage) ui.Element {
	name := onOff(msg.User != "", msg.User, "观众")
	author, gift := liveMessageColors(pal.dark)
	color, byline, body := pal.text, name+"：", msg.Text
	var label strings.Builder
	prefix, icons, offset := chatBadgePrefix(c, a.img, msg.Badges, &label)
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
	return ui.RichText(c, append(prefix, spans...)...).FontSize(13).LineHeight(1.45).TextColor(color).Label(rawStr(label.String())).Padding(2, 0).
		DrawObjects(func(p *ui.Painter, at int, r ui.Rect) {
			switch {
			case drawChatIcon(p, icons, at, r):
				return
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
	a.liveCommentInputKey(c, chat, "compose")
}

func (a *app) liveFullscreenCommentInput(c *ui.Context, width, barHeight float32) {
	chat := a.liveChat
	if chat == nil || !a.liveFullscreenCompose {
		return
	}
	cardWidth := min(float32(520), max(float32(280), width-32))
	ui.Column(c.Key("live-fullscreen-compose")).Absolute().Left(0).Right(0).Bottom(barHeight + 8).
		AlignItems(ui.Center).ZIndex(20).Children(func() {
		ui.Column(c.Key("live-fullscreen-compose-card")).Width(cardWidth).Radius(12).
			Padding(8, 10, 4, 10).Gap(2).Background(ui.RGBA(0, 0, 0, 0.78)).
			Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, 0.35)).Children(func() {
			ui.Row(c.Key("live-fullscreen-compose-head")).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tl("全屏发送弹幕")).FontSize(12).FontWeight(boldWeight(600)).TextColor(white).Grow(1)
				if iconButton(c.Key("live-fullscreen-compose-close"), iconClose, 14, white.Alpha(0.75), "关闭全屏弹幕输入").Clicked() {
					a.toggleLiveFullscreenCompose(c)
				}
			})
			a.liveCommentInputKey(c, chat, "fullscreen-compose")
		})
	})
}

func (a *app) liveCommentInputKey(c *ui.Context, chat *liveRoomView, key string) {
	ui.Column(c.Key(key)).Padding(8, 14, 12, 14).Gap(6).Children(func() {
		if !chat.signedIn {
			if ui.Button(c.Key("login"), tl("登录后发评论")).Clicked() {
				a.openLogin()
			}
			return
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			in := ui.TextInputBase(c.Key(key+"-input"), &chat.draft).Bind(&chat.input).Grow(1).Shrink(1).MinWidth(0).
				Height(32).PaddingX(9).Radius(7).Background(pal.hover).FontSize(13).Placeholder(tl("说点什么…")).Label(tl("直播评论内容"))
			n := utf8.RuneCountInString(strings.TrimSpace(chat.draft))
			button := ui.Button(c.Key(key+"-send"), tl(onOff(chat.sending, "发送中…", "发送"))).Label(tl("发送直播评论")).
				Disabled(chat.send == nil || chat.sending || n == 0 || n > dy.LiveCommentLimit)
			if in.Changed() {
				chat.sendError = ""
				a.keepLiveRoom()
			}
			if (in.Submitted() && !in.Composing()) || button.Clicked() {
				a.sendLiveComment(chat)
			}
		})
		if n := utf8.RuneCountInString(strings.TrimSpace(chat.draft)); n > dy.LiveCommentLimit {
			ui.Text(c, tl(fmt.Sprintf("最多 %d 个字，已输入 %d 个", dy.LiveCommentLimit, n))).FontSize(11).TextColor(commentLinkInk())
		} else if chat.sendError != "" {
			ui.Text(c, tl(chat.sendError)).FontSize(11).TextColor(commentLinkInk())
		}
	})
}

func (a *app) sendLiveComment(chat *liveRoomView) {
	if !a.signedIn || chat.send == nil || chat.sending {
		return
	}
	draft := chat.draft
	text := strings.TrimSpace(draft)
	if n := utf8.RuneCountInString(text); n == 0 || n > dy.LiveCommentLimit {
		return
	}
	a.joinLiveRoom(chat, 0)
	chat.sending, chat.sendError = true, ""
	send := chat.send
	go func() {
		msg, err := send(text)
		a.post(func() {
			if a.liveChat != chat {
				return
			}
			chat.sending = false
			if err != nil {
				chat.sendError = err.Error()
				return
			}
			if chat.draft == draft {
				chat.draft = ""
			}
			if a.liveFullscreenCompose {
				a.closeLiveFullscreenCompose()
			}
			p := a.cur()
			if msg.ID != 0 && p.plays() && p.idx < len(p.list) && p.list[p.idx].v.Live == chat.room {
				if msg.Text == "" {
					msg.Text = text
				}
				if msg.User == "" {
					msg.User = a.me.Name
				}
				a.addLiveMessages(chat, p.list[p.idx], []dy.LiveMessage{msg}, time.Now())
			}
		})
	}()
}
