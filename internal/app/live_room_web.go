package app

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"douyin/internal/dy"
	"douyin/internal/hub"
	livepkg "douyin/internal/live"
	"github.com/egoist/mygo"
)

// The official live page owns the push connection and its acknowledgements.
const liveBridge = `
if (location.origin === 'https://live.douyin.com') {
  const frames = [];
  let opened = false, last = 0;
  window.myDouyinLive = () => ({opened, last, frames: frames.splice(0)});
  window.WebSocket = new Proxy(window.WebSocket, {
    construct(target, args, newTarget) {
      const socket = Reflect.construct(target, args, newTarget);
      const url = new URL(socket.url);
      if (url.protocol !== 'wss:' || !url.hostname.endsWith('.douyin.com') || url.pathname !== '/webcast/im/push/v2/') return socket;
      socket.addEventListener('open', () => { opened = true; last = Date.now(); });
      socket.addEventListener('close', () => { opened = false; });
      socket.addEventListener('message', event => {
        last = Date.now();
        const data = event.data;
        if (typeof data === 'string' || (data.size ?? data.byteLength) > 256 * 1024) return;
        Promise.resolve(data instanceof Blob ? data.arrayBuffer() : data).then(data => {
          const bytes = new Uint8Array(data);
          let bin = '';
          for (let i = 0; i < bytes.length; i += 8192) bin += String.fromCharCode(...bytes.subarray(i, i + 8192));
          frames.push(btoa(bin));
          if (frames.length > 12) frames.shift();
        }).catch(() => {});
      });
      return socket;
    }
  });
}`

var liveRoomCode = regexp.MustCompile(`^[0-9]+$`)

var livePageRules = sync.OnceValues(func() (*mygo.ContentRules, error) {
	// The native player owns all media playback.
	return mygo.CompileContentRules("mydouyin-live-chat", `[
		{"trigger":{"url-filter":".*","resource-type":["media"]},"action":{"type":"block"}},
		{"trigger":{"url-filter":"^https?://pull-"},"action":{"type":"block"}}
	]`)
})

// liveWebPage is a hidden live.douyin.com/<webRID> page. The guest reader keeps
// it open; a write opens it signed in and closes it webIdle after its last use,
// and joinLivePage holds it open signed in. alive reports whether its owner
// still holds it.
type liveWebPage struct {
	webRID  string
	alive   func() bool
	view    *mygo.WebView
	webIdle *time.Timer
	webGen  int
	webBusy int

	presence  livePresence
	joinError string // why, once presence is liveJoinFailed
	leave     context.CancelFunc
	held      bool // one of webBusy is joinLivePage's
}

// livePresence is whether the signed-in account is among a room's viewers.
type livePresence uint8

const (
	liveOut livePresence = iota
	liveJoining
	liveJoined
	liveJoinFailed
)

// sending reports whether a write is using the page.
func (wp *liveWebPage) sending() bool { return wp.webBusy > onOff(wp.held, 1, 0) }

func (wp *liveWebPage) closeWeb() {
	if wp.leave != nil {
		wp.leave()
		wp.leave = nil
	}
	if wp.presence != liveJoinFailed { // a failed join waits for the viewer
		wp.presence = liveOut
	}
	wp.webGen++
	if wp.webIdle != nil {
		wp.webIdle.Stop()
		wp.webIdle = nil
	}
	if wp.view != nil {
		wp.view.Destroy()
		wp.view = nil
	}
}

type guestLiveSigner struct {
	mu     sync.Mutex
	wv     *mygo.WebView
	idle   *time.Timer
	gen    int
	busy   int
	closed bool
}

func (a *app) touchGuestLiveSignerLocked() {
	if a.guestSigner.idle != nil {
		a.guestSigner.idle.Stop()
	}
	a.guestSigner.gen++
	gen := a.guestSigner.gen
	a.guestSigner.idle = time.AfterFunc(45*time.Second, func() {
		a.post(func() {
			if a.guestSigner.gen != gen || a.guestSigner.wv == nil {
				return
			}
			if a.guestSigner.busy > 0 {
				a.touchGuestLiveSignerLocked()
				return
			}
			a.guestSigner.wv.Destroy()
			a.guestSigner.wv = nil
		})
	})
}

func (a *app) destroyGuestLiveSigner() {
	if a.guestSigner.idle != nil {
		a.guestSigner.idle.Stop()
		a.guestSigner.idle = nil
	}
	a.guestSigner.gen++
	if a.guestSigner.wv != nil {
		a.guestSigner.wv.Destroy()
		a.guestSigner.wv = nil
	}
}

func (a *app) destroyGuestLiveSignerIfIdle() {
	if a.guestSigner.wv != nil && a.guestSigner.busy == 0 {
		a.destroyGuestLiveSigner()
	}
}

// signGuestLiveStub reuses a mounted 2x2 idle-expiring WebView at
// https://live.douyin.com/robots.txt with webmssdk.es5.js to compute
// frontierSign({"X-MS-STUB": stub})["X-Bogus"] without spawning new WebViews
// on reconnects or across multiple panes.
func (a *app) signGuestLiveStub(ctx context.Context, stub string) (string, error) {
	if strings.TrimSpace(stub) == "" {
		return "", errors.New("dy: empty live ws stub")
	}
	a.guestSigner.mu.Lock()
	defer a.guestSigner.mu.Unlock()

	var (
		page   *mygo.Page
		err    error
		pinned bool
	)
	a.call(func() {
		if a.win == nil || a.guestSigner.closed || ctx.Err() != nil {
			return
		}
		if a.guestSigner.wv == nil {
			a.guestSigner.wv, err = newWebView(a.win, mygo.WebViewOptions{
				Page: mygo.PageOptions{
					Untrusted:       true,
					Session:         mygo.NewEphemeralSession(),
					UserAgentSuffix: safariUA,
				},
			})
			if err != nil {
				return
			}
			p := a.guestSigner.wv.Page()
			p.SetAudioMuted(true)
			p.LoadHTML(liveFrontierSignPage, "https://live.douyin.com/robots.txt")
		}
		a.guestSigner.busy++
		pinned = true
		a.touchGuestLiveSignerLocked()
		page = a.guestSigner.wv.Page()
	})
	if pinned {
		defer a.call(func() {
			a.guestSigner.busy--
			if !a.guestSigner.closed && a.guestSigner.wv != nil {
				a.touchGuestLiveSignerLocked()
			}
		})
	}
	if err != nil {
		return "", err
	}
	if page == nil {
		return "", errors.New("dy: guest live signer unavailable")
	}

	sctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	js := `const ac = window.byted_acrawler || window.BDMS;
if (!ac || typeof ac.frontierSign !== "function") return "";
const res = ac.frontierSign({ "X-MS-STUB": ` + strconv.Quote(stub) + ` });
return (res && res["X-Bogus"]) ? String(res["X-Bogus"]) : "";`

	for sctx.Err() == nil {
		if val, eerr := page.EvalContext(sctx, js); eerr == nil {
			if sig, ok := val.(string); ok && strings.TrimSpace(sig) != "" {
				return strings.TrimSpace(sig), nil
			}
		}
		select {
		case <-sctx.Done():
		case <-time.After(180 * time.Millisecond):
		}
	}
	if err := sctx.Err(); err != nil {
		return "", err
	}
	return "", errors.New("dy: frontierSign timed out")
}

// Guest HTTP responses omit the message cursor. Connect in pure Go via
// LiveConnectWS after a one-shot webmssdk frontierSign (destroying the WebView
// immediately), falling back to the isolated room WebView if webmssdk fails.
func (a *app) readGuestLiveRoom(ctx context.Context, chat *liveRoomView) {
	if a.c != nil && chat != nil && chat.room != nil && (chat.room.RoomID != "" || chat.room.WebRID != "") {
		var (
			mu      sync.Mutex
			pending []dy.LiveMessage
			notify  = make(chan struct{}, 1)
		)
		drain := func() []dy.LiveMessage {
			mu.Lock()
			defer mu.Unlock()
			if len(pending) == 0 {
				return nil
			}
			out := pending
			pending = nil
			return out
		}
		stopWS, err := a.c.LiveConnectWS(ctx, dy.LiveWSConfig{
			RoomID: chat.room.RoomID,
			WebRID: chat.room.WebRID,
			Sign: func(sctx context.Context, _, _, stub string) (string, error) {
				return a.signGuestLiveStub(sctx, stub)
			},
		}, func(msgs []dy.LiveMessage) {
			if len(msgs) == 0 {
				return
			}
			mu.Lock()
			if len(pending) < 256 {
				pending = append(pending, msgs...)
			}
			mu.Unlock()
			select {
			case notify <- struct{}{}:
			default:
			}
		})
		if err == nil {
			defer stopWS()
			a.readLiveRoom(ctx, chat, func(call context.Context) ([]dy.LiveMessage, time.Duration, error) {
				if out := drain(); len(out) > 0 {
					return out, 20 * time.Millisecond, nil
				}
				select {
				case <-notify:
					return drain(), 20 * time.Millisecond, nil
				case <-time.After(400 * time.Millisecond):
					return drain(), 20 * time.Millisecond, nil
				case <-call.Done():
					return nil, 20 * time.Millisecond, call.Err()
				}
			})
			return
		}
		if ctx.Err() != nil {
			return
		}
	}
	a.readGuestLiveRoomWebView(ctx, chat)
}

func (a *app) readGuestLiveRoomWebView(ctx context.Context, chat *liveRoomView) {
	rules, err := livePageRules()
	var page *mygo.Page
	a.call(func() {
		if a.win == nil || a.liveChat != chat || ctx.Err() != nil {
			return
		}
		if err == nil {
			chat.view, err = newWebView(a.win, mygo.WebViewOptions{URL: liveRoomURL(chat.room.WebRID), Page: mygo.PageOptions{
				Untrusted: true, Session: mygo.NewEphemeralSession(), UserAgentSuffix: safariUA,
				ContentRules: []*mygo.ContentRules{rules}, PreloadScript: liveBridge,
			}})
		}
		if err != nil {
			chat.status = "直播消息暂不可用"
			return
		}
		page = chat.view.Page()
		page.SetAudioMuted(true)
	})
	if page == nil {
		return
	}
	a.readLiveRoom(ctx, chat, func(call context.Context) ([]dy.LiveMessage, time.Duration, error) {
		const interval = 500 * time.Millisecond
		value, err := page.EvalContext(call, `return JSON.stringify(window.myDouyinLive?.() ?? null)`)
		var batch struct {
			Opened bool
			Last   int64
			Frames [][]byte
		}
		if text, ok := value.(string); err == nil && ok {
			_ = json.Unmarshal([]byte(text), &batch)
		}
		var messages []dy.LiveMessage
		for _, frame := range batch.Frames {
			decoded, err := dy.LiveMessages(frame)
			if err == nil {
				messages = append(messages, decoded...)
			}
		}
		if !batch.Opened || time.Since(time.UnixMilli(batch.Last)) >= 40*time.Second {
			return messages, interval, errors.New("dy: live push not connected")
		}
		return messages, interval, nil
	})
}

// liveDouyinChat keys, in a send's context, the livehub.DouyinChatSender of the
// tab it is from: the tabs share one livehub, but each holds its own room page.
type liveDouyinChat struct{}

// liveSendDouyinChat posts text to the Douyin room webRID from MyLive through
// the signed-in room page, as the Douyin mode's live room does. MyLive keeps
// one such page: a send to another room replaces it once it is idle.
func (a *app) liveSendDouyinChat(ctx context.Context, l *liveApp, webRID, text string) (dy.LiveMessage, error) {
	v, err := a.c.LiveRoom(ctx, webRID)
	if err != nil {
		return dy.LiveMessage{}, err
	}
	var wp *liveWebPage
	busy := false
	a.call(func() {
		if a.ml != l {
			return
		}
		if old := l.dyChat; old == nil || old.webRID != webRID {
			if busy = old != nil && old.sending(); busy {
				return
			}
			a.setMyLiveDouyinPage(l, webRID)
		}
		wp = l.dyChat
	})
	if busy {
		return dy.LiveMessage{}, errors.New("另一个抖音直播间的弹幕还在发送，请稍后再试")
	}
	if wp == nil {
		return dy.LiveMessage{}, context.Canceled // MyLive closed meanwhile
	}
	eval, done, err := a.liveWritePage(ctx, wp, livePostComment)
	if err != nil {
		return dy.LiveMessage{}, err
	}
	defer done()
	return dy.SendLiveComment(ctx, eval, *v.Live, text)
}

type livePageAction int

const (
	livePostComment livePageAction = iota
	liveReadGiftList
	livePostGift
	livePostCatalogGift
	liveHoldRoom // joinLivePage's
)

// livePageReadyCheck is a script that answers "ready", or what the page lacks
// for action.
func livePageReadyCheck(webRID string, action livePageAction, attempt int) string {
	check := dy.LivePageCheck(webRID)
	if action == liveReadGiftList { // reading signs nothing
		check = `const room = location.pathname.replace(/\/+$/, '') === ` + strconv.Quote("/"+webRID) + `;
return location.origin === 'https://live.douyin.com' && room && document.readyState !== 'loading'
  ? 'ready' : 'state=' + document.readyState + ' host=' + location.hostname + ' pathMatch=' + room;`
	}
	// Give the bar time to mount when reading. Only a shortcut purchase
	// requires the bar; a catalog purchase rechecks its own category.
	if action == livePostGift || (action == liveReadGiftList && attempt < 8) {
		check = "const page = (() => {" + check + "})();\nif (page !== 'ready') return page;\nreturn document.querySelector(" +
			strconv.Quote(dy.LiveGiftSelector) + ") ? 'ready' : 'gifts missing';"
	}
	return check
}

// setMyLiveDouyinPage makes webRID's room page the one l keeps, "" for none.
func (a *app) setMyLiveDouyinPage(l *liveApp, webRID string) {
	if l.dyChat != nil {
		l.dyChat.closeWeb()
		l.dyChat = nil
	}
	if webRID != "" {
		page := &liveWebPage{webRID: webRID}
		page.alive = func() bool { return a.ml == l && l.dyChat == page }
		l.dyChat = page
	}
}

// syncMyLiveDouyin keeps the signed-in account in the focused room, when that
// is Douyin's: one page for the whole grid, which may show many rooms.
func (a *app) syncMyLiveDouyin(l *liveApp) {
	if a.win == nil {
		return
	}
	webRID := ""
	if cell := l.gridCell(l.focusedPlaySlot()); a.signedIn && !a.liveAnonymous && !a.hub.Pause().For(hub.Live) &&
		cell != nil && cell.hasRoom() && cell.platform == livepkg.PlatformDouyin {
		webRID = cell.roomID
	}
	wp := l.dyChat
	if wp == nil && webRID == "" || wp != nil && wp.webRID != webRID && (wp.sending() || webRID == "" && wp.presence == liveOut) {
		return // nothing to join, or a write still has the page until it idles
	}
	if wp == nil || wp.webRID != webRID {
		a.setMyLiveDouyinPage(l, webRID)
	}
	if wp = l.dyChat; wp != nil && wp.presence == liveOut {
		a.joinLivePage(context.Background(), wp, liveJoinDelay)
	}
}

// liveJoinDelay is how long a room shows before the account joins it unasked:
// rooms gone through at a flick are not entered.
const liveJoinDelay = time.Second

// joinLivePage puts the signed-in account among the room's viewers, by holding
// Douyin's own room page open signed in until closeWeb or ctx ends. The page
// is what makes the account show up in the room: a push connection of the
// app's own under the same login did not (#1622).
func (a *app) joinLivePage(ctx context.Context, wp *liveWebPage, delay time.Duration) {
	if wp.presence == liveJoining || wp.presence == liveJoined {
		return
	}
	if wp.presence == liveJoinFailed && !wp.sending() {
		wp.closeWeb() // drop a signed-out or broken page before retrying
	}
	if wp.leave != nil {
		wp.leave() // the failed try's
	}
	ctx, wp.leave = context.WithCancel(ctx)
	wp.presence, wp.joinError = liveJoining, ""
	go func() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		err := a.holdLivePage(ctx, wp)
		if ctx.Err() != nil {
			return
		}
		log.Printf("live: room %s not joined: %v", wp.webRID, err)
		a.post(func() {
			if ctx.Err() == nil {
				wp.presence, wp.joinError = liveJoinFailed, err.Error()
			}
		})
	}()
}

// holdLivePage returns why the account is not in the room, or no longer.
func (a *app) holdLivePage(ctx context.Context, wp *liveWebPage) error {
	eval, done, err := a.liveWritePage(ctx, wp, liveHoldRoom)
	if err != nil {
		return err
	}
	a.post(func() { wp.held = true })
	defer func() {
		a.post(func() { wp.held = false })
		done()
	}()
	if err := awaitLiveJoined(ctx, eval); err != nil {
		return err
	}
	log.Printf("live: room %s joined", wp.webRID)
	a.post(func() {
		if ctx.Err() == nil {
			wp.presence = liveJoined
		}
	})
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(livePresencePoll):
		}
		// The page connects again by itself: give it the time to.
		if err := awaitLiveJoined(ctx, eval); err != nil {
			return err
		}
	}
}

const livePresencePoll = 15 * time.Second

// livePresenceCheck asks a room page opened with liveBridge whether it has the
// login and its push connection is open.
const livePresenceCheck = `const user = window.__STORE__?.userStore?.odin;
if (!user) return 'loading';
if (!user.user_is_login) return 'signed out';
return window.myDouyinLive?.().opened ? 'joined' : 'not connected';`

func awaitLiveJoined(ctx context.Context, eval func(context.Context, string) (any, error)) error {
	ready, cancel := context.WithTimeout(ctx, livePageTimeout)
	defer cancel()
	for {
		look, stop := context.WithTimeout(ready, livePageEvalTimeout)
		value, err := eval(look, livePresenceCheck)
		stop()
		switch {
		case err == nil && value == "joined":
			return nil
		case err == nil && value == "signed out":
			return errLiveSignedOut
		}
		select {
		case <-ready.Done():
			return errLiveNotConnected
		case <-time.After(livePagePoll):
		}
	}
}

// Open the signed-in room page only while a write, a gift lookup or
// joinLivePage needs it.
func (a *app) liveWritePage(ctx context.Context, wp *liveWebPage, action livePageAction) (func(context.Context, string) (any, error), func(), error) {
	rules, err := livePageRules()
	if err != nil {
		log.Printf("live: room page rules: %v", err)
		return nil, nil, errLivePageOpen
	}
	var page *mygo.Page
	a.call(func() {
		if !wp.alive() || a.win == nil || ctx.Err() != nil {
			return
		}
		if wp.view == nil {
			wp.view, err = newWebView(a.win, mygo.WebViewOptions{URL: liveRoomURL(wp.webRID), Page: mygo.PageOptions{
				Untrusted: true, UserAgentSuffix: safariUA, ContentRules: []*mygo.ContentRules{rules},
				Session:       a.clientWeb().session.Load(), // the account in use's login
				PreloadScript: liveBridge,
			}})
			if err != nil {
				return
			}
			wp.view.Page().SetAudioMuted(true)
		}
		wp.webGen++
		if wp.webIdle != nil {
			wp.webIdle.Stop()
			wp.webIdle = nil
		}
		wp.webBusy++
		page = wp.view.Page()
	})
	if page == nil {
		log.Printf("live: room page not opened: %v", err)
		return nil, nil, errLivePageOpen
	}
	done := func() {
		a.post(func() {
			wp.webBusy--
			if !wp.alive() || wp.webBusy != 0 {
				return
			}
			generation := wp.webGen
			wp.webIdle = time.AfterFunc(webIdle, func() {
				a.post(func() {
					if wp.alive() && wp.webGen == generation && wp.webBusy == 0 {
						wp.closeWeb()
					}
				})
			})
		})
	}
	if err := awaitLivePage(ctx, page.EvalContext, wp.webRID, action); err != nil {
		done()
		return nil, nil, err
	}
	return page.EvalContext, done, nil
}

var (
	livePageTimeout     = 20 * time.Second
	livePageEvalTimeout = 3 * time.Second
	livePagePoll        = 300 * time.Millisecond

	errLivePageOpen   = errors.New("内置网页打不开，请重启软件后再试")
	errLivePageLoad   = errors.New("抖音直播间网页没有加载出来，请检查网络后再试")
	errLivePageSigner = errors.New("抖音直播间网页的签名还没就绪，请稍后再试")
	errLivePageGifts  = errors.New("直播间暂时无法载入，请稍后再试")

	errLiveSignedOut    = errors.New("内置网页里的抖音登录已失效，请重新登录")
	errLiveNotConnected = errors.New("直播间网页没有连上直播间，请稍后重试")
)

// awaitLivePage waits until the room page is ready for action. Each look is
// bounded on its own: a script the page leaves behind as it navigates may
// never answer (#1564).
func awaitLivePage(ctx context.Context, eval func(context.Context, string) (any, error), webRID string, action livePageAction) error {
	ready, cancel := context.WithTimeout(ctx, livePageTimeout)
	defer cancel()
	last := "no answer"
	for attempt := 0; ; attempt++ {
		look, stop := context.WithTimeout(ready, livePageEvalTimeout)
		value, err := eval(look, livePageReadyCheck(webRID, action, attempt))
		stop()
		if err == nil && value == "ready" {
			return nil
		}
		if s, ok := value.(string); err == nil && ok {
			last = s
		}
		poll := livePagePoll
		if (action == liveReadGiftList || action == livePostCatalogGift) && attempt < 20 {
			poll = min(poll, 80*time.Millisecond)
		}
		select {
		case <-ready.Done():
			if ctx.Err() != nil {
				return ctx.Err()
			}
			log.Printf("live: room page not ready after %v: %s", livePageTimeout, last)
			switch {
			case last == "gifts missing":
				return errLivePageGifts
			case strings.Contains(last, "pathMatch=true") && !strings.Contains(last, "state=loading"):
				return errLivePageSigner
			}
			return errLivePageLoad
		case <-time.After(poll):
		}
	}
}
