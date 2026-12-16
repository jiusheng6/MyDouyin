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
	livepkg "douyin/internal/live"
	"github.com/egoist/mygo"
)

// The official live page owns the push connection and its acknowledgements.
const liveBridge = `(() => {
  const watchOnly = false;
` + liveBridgeBody

const liveWriteBridge = `(() => {
  const watchOnly = true;
` + liveBridgeBody

const liveBridgeBody = `
if (location.origin === 'https://live.douyin.com') {
  const frames = [];
  let opened = false, last = 0, until = 0, seq = 0, generation = 0, dropped = 0, room = '';
  let current = null;
  if (watchOnly) {
    window.myDouyinChatReady = () => opened && /^[0-9]+$/.test(room);
    window.myDouyinSameRoom = id => window.myDouyinChatReady() && room === id;
  }
  if (watchOnly) window.myDouyinWatchComment = () => {
    generation++;
    dropped = 0;
    frames.length = 0;
    until = Date.now() + 21000;
  };
  // A cancelled WebView evaluation may still run. It must never drain
  // the next sender's queue. Each watcher tracks its own read cursor.
  window.myDouyinLive = (cursor = 0) => ({opened, last, seq, dropped,
    frames: watchOnly ? frames.slice(Math.max(0, frames.length - (seq - cursor))) : frames.splice(0)});
  window.WebSocket = new Proxy(window.WebSocket, {
    construct(target, args, newTarget) {
      const socket = Reflect.construct(target, args, newTarget);
      const url = new URL(socket.url);
      if (url.protocol !== 'wss:' || !url.hostname.endsWith('.douyin.com') || url.pathname !== '/webcast/im/push/v2/') return socket;
      current = socket;
      opened = false;
      room = '';
      if (watchOnly) window.myDouyinEditorRoom?.('');
      socket.addEventListener('open', () => {
        if (current !== socket) return;
        opened = true;
        last = Date.now();
        room = url.searchParams.get('room_id') || '';
        if (watchOnly) window.myDouyinEditorRoom?.(room);
      });
      socket.addEventListener('close', () => {
        if (current !== socket) return;
        opened = false;
        room = '';
        if (watchOnly) window.myDouyinEditorRoom?.('');
      });
      socket.addEventListener('message', event => {
        if (current !== socket) return;
        last = Date.now();
        if (watchOnly && last > until) return;
        const data = event.data;
        if (typeof data === 'string' || (data.size ?? data.byteLength) > 256 * 1024) { dropped++; return; }
        const gen = generation;
        Promise.resolve(data instanceof Blob ? data.arrayBuffer() : data).then(data => {
          if (gen !== generation || current !== socket) return;
          const bytes = new Uint8Array(data);
          let bin = '';
          for (let i = 0; i < bytes.length; i += 8192) bin += String.fromCharCode(...bytes.subarray(i, i + 8192));
          frames.push(btoa(bin));
          seq++;
          if (frames.length > 24) frames.shift();
        }).catch(() => { dropped++; });
      });
      return socket;
    }
  });
}
})();`

var liveRoomCode = regexp.MustCompile(`^[0-9]+$`)

var livePageRules = sync.OnceValues(func() (*mygo.ContentRules, error) {
	// The native player owns all media playback.
	return mygo.CompileContentRules("mydouyin-live-chat", `[
		{"trigger":{"url-filter":".*","resource-type":["media"]},"action":{"type":"block"}},
		{"trigger":{"url-filter":"^https?://pull-"},"action":{"type":"block"}}
	]`)
})

// liveWebPage is a hidden live.douyin.com/<webRID> page. The guest reader keeps
// it open; a write opens it signed in and closes it webIdle after its last use.
// alive reports whether its owner still holds it.
type liveWebPage struct {
	roomID      string
	webRID      string
	alive       func() bool
	view        *mygo.WebView
	webIdle     *time.Timer
	webGen      int
	webBusy     int
	keepWarm    bool // reuse the signed-in page between chat messages
	watchCancel context.CancelFunc
	posting     bool
}

func (wp *liveWebPage) closeWeb() {
	if wp.watchCancel != nil {
		wp.watchCancel()
		wp.watchCancel = nil
	}
	wp.webGen++
	wp.keepWarm = false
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
			a.guestSigner.wv, err = a.win.NewWebView(mygo.WebViewOptions{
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
			chat.view, err = a.win.NewWebView(mygo.WebViewOptions{URL: liveRoomURL(chat.room.WebRID), Page: mygo.PageOptions{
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
		messages, connected := readLivePush(call, page.EvalContext)
		if !connected {
			return messages, interval, errors.New("dy: live push not connected")
		}
		return messages, interval, nil
	})
}

type livePushStats struct {
	cursor, dropped, frames, invalid, chats, missingUID int
	connected, idSeen, sameText                         bool
}

func readLivePush(ctx context.Context, eval func(context.Context, string) (any, error)) ([]dy.LiveMessage, bool) {
	var stats livePushStats
	return stats.read(ctx, eval)
}

func (s *livePushStats) read(ctx context.Context, eval func(context.Context, string) (any, error)) ([]dy.LiveMessage, bool) {
	value, err := eval(ctx, "return JSON.stringify(window.myDouyinLive?.("+strconv.Itoa(s.cursor)+") ?? null)")
	var batch struct {
		Opened       bool
		Last         int64
		Seq, Dropped int
		Frames       [][]byte
	}
	text, ok := value.(string)
	if err != nil || !ok || json.Unmarshal([]byte(text), &batch) != nil {
		return nil, false
	}
	if s.cursor > 0 {
		s.dropped += max(0, batch.Seq-s.cursor-len(batch.Frames))
	}
	s.cursor = batch.Seq
	s.dropped = max(s.dropped, batch.Dropped)
	s.frames += len(batch.Frames)
	var messages []dy.LiveMessage
	for _, frame := range batch.Frames {
		if decoded, err := dy.LiveMessages(frame); err == nil {
			messages = append(messages, decoded...)
		} else {
			s.invalid++
		}
	}
	return messages, batch.Opened && time.Since(time.UnixMilli(batch.Last)) < 40*time.Second
}

// Match a real room event by both numeric IDs. Diagnostic counters contain
// no room, account, request or message data.
func waitLiveComment(ctx context.Context, last *liveCommentSubmission, eval func(context.Context, string) (any, error)) (dy.LiveMessage, bool) {
	ticker := time.NewTicker(150 * time.Millisecond)
	defer ticker.Stop()
	fast := true
	var stats livePushStats
	for ctx.Err() == nil {
		messages, active := stats.read(ctx, eval)
		if ctx.Err() != nil {
			break
		}
		stats.connected = stats.connected || active
		for _, msg := range messages {
			if msg.GiftCount != 0 || msg.Lottery.ID != 0 {
				continue
			}
			stats.chats++
			if msg.UserID == 0 {
				stats.missingUID++
			}
			sameID := msg.ID != 0 && msg.ID == last.id
			stats.idSeen = stats.idSeen || sameID
			if last.uid == 0 || msg.UserID != last.uid {
				continue
			}
			if sameID {
				return msg, true
			}
			if msg.Text == last.text {
				stats.sameText = true
			}
		}
		select {
		case <-ctx.Done():
		case <-ticker.C:
			if fast && time.Since(last.finished) > 2*time.Second {
				fast = false
				ticker.Reset(400 * time.Millisecond)
			}
		}
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		log.Printf("douyin: live comment no matching page push connected=%t frames=%d invalid=%d dropped=%d chats=%d missingUID=%d idSeen=%t sameText=%t",
			stats.connected, stats.frames, stats.invalid, stats.dropped, stats.chats, stats.missingUID, stats.idSeen, stats.sameText)
	}
	return dy.LiveMessage{}, false
}

func (a *app) watchLiveComment(ctx context.Context, stop context.CancelFunc, chat *liveRoomView, last *liveCommentSubmission, eval func(context.Context, string) (any, error)) {
	defer stop()
	if msg, ok := waitLiveComment(ctx, last, eval); ok {
		a.post(func() {
			if a.liveChat != chat || chat.submission != last || !a.signedIn || !chat.signedIn || !last.echoed.IsZero() {
				return
			}
			p := a.cur()
			if p.plays() && p.idx < len(p.list) && p.list[p.idx].v.Live == chat.room {
				log.Printf("douyin: live comment matched page push")
				a.addLiveMessages(chat, p.list[p.idx], []dy.LiveMessage{msg}, a.clockNow())
			}
		})
	}
}

func (a *app) watchCellComment(l *liveApp, cell *liveCell, last *liveCommentSubmission) {
	wp := l.dyChat
	if wp == nil || wp.view == nil || wp.webRID != cell.roomID || last.id == 0 || last.uid == 0 {
		return
	}
	if wp.watchCancel != nil {
		wp.watchCancel()
	}
	ctx, stop := context.WithTimeout(context.Background(), 12*time.Second)
	last.stop, wp.watchCancel = stop, stop
	eval := wp.view.Page().EvalContext
	go func() {
		defer stop()
		if msg, ok := waitLiveComment(ctx, last, eval); ok {
			a.post(func() {
				if a.ml == l && l.dyChat == wp && cell.submission == last && cell.platform == livepkg.PlatformDouyin && cell.roomID == wp.webRID && last.echoed.IsZero() {
					log.Printf("douyin: live comment matched page push mode=hub")
					a.liveHandleDanmakuForCell(cell, livepkg.DanmakuMsg{ID: strconv.FormatUint(msg.ID, 10), Platform: livepkg.PlatformDouyin, UserID: msg.UserID, User: msg.User, Text: msg.Text, At: a.clockNow()})
				}
			})
		}
	}()
}

type liveCellDraftKey struct{}
type liveCellDraft struct {
	roomID  string
	pasted  bool
	account int
}

func withLiveCellDraft(ctx context.Context, roomID string, pasted bool, account int) context.Context {
	return context.WithValue(ctx, liveCellDraftKey{}, liveCellDraft{roomID, pasted, account})
}

// MyLive shares one authenticated page. A second cell must not write to it
// while another request is still in flight.
func (a *app) liveSendDouyinChat(ctx context.Context, l *liveApp, webRID, text string) (dy.LiveMessage, error) {
	meta, _ := ctx.Value(liveCellDraftKey{}).(liveCellDraft)
	room := dy.Live{WebRID: webRID, RoomID: meta.roomID}
	if !liveRoomCode.MatchString(room.RoomID) || room.RoomID == "0" {
		v, err := a.c.LiveRoom(ctx, webRID)
		if err != nil {
			return dy.LiveMessage{}, err
		}
		if v.Live == nil {
			return dy.LiveMessage{}, dy.ErrLiveEnded
		}
		room = *v.Live
	}
	var wp *liveWebPage
	busy := false
	a.call(func() {
		if a.ml != l || ctx.Err() != nil || meta.account != a.acctGen || a.acctBusy || a.loginOpen {
			return
		}
		old := l.dyChat
		if busy = old != nil && (old.posting || (old.webRID != webRID || old.roomID != room.RoomID) && old.webBusy > 0); busy {
			return
		}
		if old == nil || old.webRID != webRID || old.roomID != room.RoomID {
			if old != nil {
				old.closeWeb()
			}
			page := &liveWebPage{webRID: webRID, roomID: room.RoomID}
			page.alive = func() bool { return a.ml == l && l.dyChat == page }
			l.dyChat = page
		}
		wp = l.dyChat
		wp.keepWarm, wp.posting = true, true
	})
	if busy {
		return dy.LiveMessage{}, errors.New("另一个抖音直播间的弹幕还在发送，请稍后再试")
	}
	if wp == nil {
		return dy.LiveMessage{}, errors.New("直播间暂时无法载入，请稍后再试")
	}
	defer a.post(func() { wp.posting = false })
	return a.postRoomComment(ctx, wp, room, text, meta.pasted, "hub")
}

func (a *app) postRoomComment(ctx context.Context, wp *liveWebPage, room dy.Live, text string, pasted bool, mode string) (dy.LiveMessage, error) {
	start := time.Now()
	eval, done, err := a.liveWritePage(ctx, wp, livePostComment)
	ready := time.Now()
	if err != nil {
		log.Printf("douyin: live comment page unavailable after %dms", ready.Sub(start).Milliseconds())
		return dy.LiveMessage{}, err
	}
	defer done()
	if ctx.Err() != nil {
		return dy.LiveMessage{}, ctx.Err()
	}
	msg, err := dy.SendLiveComment(ctx, eval, room, text, pasted)
	outcome := "accepted"
	switch {
	case errors.Is(err, dy.ErrLiveCommentUnconfirmed):
		outcome = "unconfirmed"
	case err != nil:
		outcome = "rejected"
	}
	log.Printf("douyin: live comment %s ready=%dms request=%dms mode=%s via=api visibilityField=%t selfSee=%d", outcome, ready.Sub(start).Milliseconds(), time.Since(ready).Milliseconds(), mode, msg.HasSelfSeeStatus, msg.SelfSeeStatus)
	return msg, err
}

// Acquire the same signed-in page for composing, posting and gift lookups.
// All owners release it through done, including cancelled and failed writes.
func (a *app) acquireLiveWritePage(ctx context.Context, wp *liveWebPage) (*mygo.Page, func(), error) {
	unavailable := errors.New("直播间暂时无法载入，请稍后再试")
	rules, err := livePageRules()
	if err != nil {
		return nil, nil, unavailable
	}
	var page *mygo.Page
	a.call(func() {
		if !wp.alive() || a.win == nil || ctx.Err() != nil {
			return
		}
		if wp.view == nil {
			wp.view, err = a.win.NewWebView(mygo.WebViewOptions{URL: liveRoomURL(wp.webRID), Page: mygo.PageOptions{
				Untrusted: true, UserAgentSuffix: safariUA, ContentRules: []*mygo.ContentRules{rules},
				PreloadScript: liveWriteBridge,
				Session:       a.web.session.Load(), // the account in use's login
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
		return nil, nil, unavailable
	}
	done := func() {
		a.post(func() {
			wp.webBusy--
			a.idleLiveWritePage(wp)
		})
	}
	return page, done, nil
}

// Called on the UI thread. A timer already posted before the next keystroke
// cannot close the page for the new generation.
func (a *app) idleLiveWritePage(wp *liveWebPage) {
	if !wp.alive() || wp.webBusy != 0 || wp.view == nil {
		return
	}
	if wp.webIdle != nil {
		wp.webIdle.Stop()
	}
	wp.webGen++
	generation := wp.webGen
	idle := webIdle
	if wp.keepWarm {
		idle = 90 * time.Second
	}
	wp.webIdle = time.AfterFunc(idle, func() {
		a.post(func() {
			if wp.alive() && wp.webGen == generation && wp.webBusy == 0 {
				wp.closeWeb()
			}
		})
	})
}

type livePageAction int

const (
	livePostComment livePageAction = iota
	liveReadGiftList
	livePostGift
	livePostCatalogGift
)

func livePageReadyCheck(webRID string, action livePageAction, attempt int) string {
	check := `return location.origin === 'https://live.douyin.com' && location.pathname === ` + strconv.Quote("/"+webRID)
	if action == livePostComment {
		// Slow images and media must not hold up a signed text request.
		check += ` && document.readyState !== 'loading'`
	} else {
		check += ` && document.readyState === 'complete'`
	}
	if action != liveReadGiftList {
		check += ` && typeof window.bdms === 'object' && window.bdms !== null`
	}
	if action == livePostComment {
		check += ` && window.myDouyinChatReady?.() === true`
	}
	// Give the bar time to mount when reading. Only a shortcut purchase
	// requires the bar; a catalog purchase rechecks its own category.
	if action == livePostGift || (action == liveReadGiftList && attempt < 8) {
		check += ` && !!document.querySelector(` + strconv.Quote(dy.LiveGiftSelector) + `)`
	}
	return check
}

func (a *app) liveWritePage(ctx context.Context, wp *liveWebPage, action livePageAction) (func(context.Context, string) (any, error), func(), error) {
	page, done, err := a.acquireLiveWritePage(ctx, wp)
	if err != nil {
		return nil, nil, err
	}
	ready, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	for attempt := 0; ready.Err() == nil; attempt++ {
		check := livePageReadyCheck(wp.webRID, action, attempt)
		if value, err := page.EvalContext(ready, check); err == nil && value == true {
			return page.EvalContext, done, nil
		}
		interval := 300 * time.Millisecond
		if action == livePostComment && attempt < 12 {
			interval = 40 * time.Millisecond
		} else if action != livePostGift && attempt < 20 {
			interval = 80 * time.Millisecond
		}
		select {
		case <-ready.Done():
		case <-time.After(interval):
		}
	}
	done()
	if action == livePostComment {
		return nil, nil, errors.New("直播间连接未就绪，未发送。请检查登录状态或刷新直播间")
	}
	return nil, nil, errors.New("直播间暂时无法载入，请稍后再试")
}
