package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	livepkg "douyin/internal/live"
	"douyin/internal/live/pandalive"
)

// liveChatFeed is one broadcast's chat as it comes in: the lines of the side
// panel and the same lines flying over the picture. A MyLive cell has one, and
// so has a broadcast playing in MyYouTube.
type liveChatFeed struct {
	startedAt   time.Time // what the bullets' times count from
	dm          dmField
	bullets     []dmBullet
	sc          livepkg.SuperChatStore
	msgSeq      uint64
	messages    []liveChatItem
	chatList    ui.ListState
	wsCancel    context.CancelFunc
	wsGen       int
	wsOnline    bool
	wsStatusTxt string
}

func (f *liveChatFeed) stopDanmaku() {
	f.wsGen++
	if f.wsCancel != nil {
		f.wsCancel()
		f.wsCancel = nil
	}
	f.wsOnline = false
	f.wsStatusTxt = ""
}

func (f *liveChatFeed) clearBullets() {
	f.dm = dmField{}
	f.bullets = nil
}

// connectLiveChat has f follow the chat of rid on plat through connect until
// it is stopped or connected again. deliver runs on the UI thread.
func (a *app) connectLiveChat(f *liveChatFeed, plat livepkg.Platform, rid string,
	connect func(context.Context, func(livepkg.DanmakuMsg)) error, deliver func(livepkg.DanmakuMsg)) {
	f.stopDanmaku()
	ctx, cancel := context.WithCancel(context.Background())
	f.wsCancel = cancel
	gen := f.wsGen
	f.wsStatusTxt = "连接中…"
	post := func(fn func()) {
		a.post(func() {
			if f.wsGen == gen {
				fn()
			}
		})
	}
	panda := plat == livepkg.PlatformPandaLive
	statusCtx := livepkg.WithDanmakuStatus(ctx, func(online bool, err error) {
		awaiting := panda && errors.Is(err, pandalive.ErrAwaitingChat)
		if err != nil && !awaiting && ctx.Err() == nil && plat != livepkg.PlatformYouTube {
			log.Printf("live: danmaku %s:%s disconnected: %v", plat, rid, err)
		}
		post(func() {
			switch {
			case awaiting:
				f.wsStatusTxt = pandaAwaitingChatStatus
			case online && panda:
				if !f.wsOnline {
					f.wsStatusTxt = "弹幕已订阅"
				}
			case online:
				f.wsStatusTxt = "弹幕已连接"
			case plat == livepkg.PlatformYouTube && errors.Is(err, livepkg.ErrChatUnavailable):
				f.wsStatusTxt = "此直播未开放聊天"
			case err != nil:
				f.wsStatusTxt = "弹幕重连中…"
			case panda:
				f.wsStatusTxt = "弹幕未连接"
			}
			f.wsOnline = online && !awaiting
		})
	})
	go func() {
		err := connect(statusCtx, func(msg livepkg.DanmakuMsg) {
			if !msg.SuperChatDelete && strings.TrimSpace(msg.Text) == "" {
				return
			}
			post(func() {
				if panda {
					f.wsStatusTxt = "已收到弹幕"
				} else if !f.wsOnline {
					f.wsStatusTxt = "弹幕已连接"
				}
				f.wsOnline = true
				deliver(msg)
			})
		})
		if err != nil && ctx.Err() == nil && plat != livepkg.PlatformYouTube {
			log.Printf("live: danmaku %s:%s failed: %v", plat, rid, err)
		}
		post(func() {
			f.wsOnline = false
			if plat == livepkg.PlatformYouTube {
				f.wsStatusTxt = "YouTube 聊天暂不可用"
				if errors.Is(err, livepkg.ErrChatUnavailable) {
					f.wsStatusTxt = "此直播未开放聊天"
				}
			} else if err != nil || panda {
				f.wsStatusTxt = "弹幕未连接"
			} else {
				f.wsStatusTxt = ""
			}
		})
	}()
}

// deliverLiveChat adds msg to f's lines and gives fly, unless it is nil, the
// bullet to send over the picture and the words in it to translate.
func (a *app) deliverLiveChat(f *liveChatFeed, plat livepkg.Platform, msg livepkg.DanmakuMsg, fly func(b dmBullet, source string)) {
	if msg.SuperChatDelete {
		f.sc.Delete(msg.ID)
		return
	}
	txt := strings.TrimSpace(msg.Text)
	if txt == "" {
		return
	}
	if msg.SuperChat {
		added := f.sc.Upsert(msg, a.clockNow())
		if msg.SuperChatBackfill || !added {
			return
		}
	}
	// PandaLive may replay publications on reconnect. Check at delivery so
	// duplicates in the delay queue are also folded into the first message.
	var key any = f.msgSeq + 1
	if plat == livepkg.PlatformPandaLive && msg.ID != "" {
		for i := len(f.messages) - 1; i >= 0; i-- {
			if f.messages[i].Key == msg.ID {
				return
			}
		}
		key = msg.ID
	}
	f.msgSeq++
	kind := liveChatMessage
	var badge string
	priceCNY := livepkg.NormalizeSuperChatPrice(msg.PriceCNY)
	if priceCNY <= 0 && msg.Price > 0 {
		priceCNY = float64(msg.Price)
	}
	if msg.SuperChat {
		kind = liveChatSuperChat
		badge = "[SC]"
		if priceCNY > 0 {
			badge = fmt.Sprintf("[SC %s]", livepkg.FormatSuperChatPrice(priceCNY))
		}
		// The Douyu and Bilibili adapters already prepend this tag.
		txt = strings.TrimSpace(strings.TrimPrefix(txt, badge))
		txt = strings.TrimSpace(strings.TrimPrefix(txt, "[SC]"))
	}
	f.messages = append(f.messages, liveChatItem{
		Key:      key,
		Author:   msg.Author,
		Kind:     kind,
		User:     msg.User,
		Badge:    badge,
		Text:     txt,
		Verbatim: plat == livepkg.PlatformPandaLive,
		Color:    msg.Color,
		Price:    priceCNY,
	})
	if len(f.messages) > liveMaxCellMessages {
		f.messages = f.messages[len(f.messages)-liveMaxCellMessages:]
	}
	if fly == nil {
		return
	}
	if f.startedAt.IsZero() {
		f.startedAt = a.clockNow()
	}
	at := max(0, a.clockNow().Sub(f.startedAt))
	mode := msg.Mode
	if mode == 0 {
		mode = dmModeScroll
	}

	b := dmBullet{
		At:    at,
		Text:  txt,
		Color: msg.Color,
		Mode:  mode,
		Seq:   f.msgSeq,
	}
	if msg.SuperChat {
		if user := strings.TrimSpace(msg.User); user != "" {
			b.Text = user + "：" + b.Text
		}
		b.Text = badge + " " + b.Text
		if normalizeDanmakuColor(b.Color) == 0 {
			b.Color = 0xffd43b
		}
	}
	fly(b, txt)
}

func (a *app) liveAppendBullet(f *liveChatFeed, b dmBullet) {
	if strings.ContainsAny(b.Text, "\t\r\n\v\f\u0085\u2028\u2029") {
		b.Text = strings.Join(strings.Fields(b.Text), " ")
	}
	f.bullets = append(f.bullets, b)
	if drop := len(f.bullets) - liveMaxCellMessages; drop > 0 {
		for _, old := range f.bullets[:drop] {
			f.dm.drop(a.liveBulletForWidth(old, f.dm.live.width))
		}
		f.bullets = slices.Delete(f.bullets, 0, drop)
		flightDur := f.dm.flight
		if flightDur <= 0 {
			flightDur = a.dmRealFlight()
		}
		f.dm.prune(b.At, flightDur)
	}
}

func (a *app) liveChatFly(f *liveChatFeed, w, h float32, late time.Duration, pt dmPointer) ([]dmFlying, time.Duration) {
	if f.startedAt.IsZero() {
		return nil, -1
	}
	t := max(0, a.clockNow().Sub(f.startedAt)-late)
	grid := liveDMGrid{width: w, rows: max(1, int(h-2*dmTop)/a.dmLaneHeight()), weight: a.danmakuStyle().Weight}
	if f.dm.live != grid {
		// Opening the drawer can narrow the picture without changing its
		// height. The old speed and separation no longer fit the same lane.
		f.dm.resetLayout()
		f.dm.live = grid
	}
	return flyDanmakuBulletsByRate(a, &f.dm, f.bullets, func(b dmBullet) dmBullet {
		return a.liveBulletForWidth(b, w)
	}, t, w, h, a.dmRealFlight(), 1, pt)
}
