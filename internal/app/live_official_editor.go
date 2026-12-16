package app

import (
	"context"
	"errors"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Each on-screen official editor belongs to its own window and broadcast.
// Only the user types and submits. It never reads the native draft or
// transfers it to a different room.
type liveOfficialEditor struct {
	view      *mygo.WebView
	win       *mygo.Window
	roomID    string
	webRID    string
	cancel    context.CancelFunc
	nextCheck time.Time
	started   time.Time
	ready     bool
	last      *liveCommentSubmission
}

func (e *liveOfficialEditor) close() {
	if e.last != nil && e.last.stop != nil {
		e.last.stop()
	}
	if e.cancel != nil {
		e.cancel()
	}
	if e.view != nil {
		e.view.Destroy()
	}
	*e = liveOfficialEditor{}
}

func (a *app) renderLiveEditor(c *ui.Context, e *liveOfficialEditor, win *mygo.Window, webRID, roomID string, hub bool) {
	if e.win != win || e.roomID != roomID || e.webRID != webRID || a.acctBusy || a.loginOpen {
		e.close()
	}
	if win == nil || a.acctBusy || a.loginOpen || !liveRoomCode.MatchString(webRID) || !liveRoomCode.MatchString(roomID) || roomID == "0" {
		ui.Text(c, tl("请等待直播间连接完成")).FontSize(12).TextColor(pal.muted)
		return
	}
	if e.view == nil {
		rules, err := livePageRules()
		if err == nil {
			e.view, err = win.NewWebView(mygo.WebViewOptions{URL: liveRoomURL(webRID), Page: mygo.PageOptions{
				Untrusted: true, UserAgentSuffix: safariUA, Session: a.web.session.Load(), ContentRules: []*mygo.ContentRules{rules},
				PreloadScript: liveEditorScript(webRID, roomID),
			}})
		}
		if err != nil || e.view == nil {
			ui.Text(c, tl("官网输入框加载失败")).FontSize(12).TextColor(commentLinkInk())
			return
		}
		e.roomID, e.webRID, e.win = roomID, webRID, win
		e.started = time.Now()
		page := e.view.Page()
		page.SetAudioMuted(true)
	}
	ui.WebView(c.Key("official-room-input"), e.view).FillWidth().Height(onOff(hub, float32(34), float32(32)))
	if e.last != nil {
		e.last.status(c, nil, nil, a.clockNow())
	}
	now := time.Now()
	if !e.ready && now.Sub(e.started) > 15*time.Second {
		if ui.Link(c.Key("reload-editor"), tl("重新连接直播评论"), "").FontSize(11).TextColor(pal.accent).Clicked() {
			e.close()
			return
		}
	}
	// Read just the receipt while visible. Switching themes never recreates
	// the page or touches the draft.
	if !now.Before(e.nextCheck) {
		e.nextCheck = now.Add(200 * time.Millisecond)
		// Do not cancel a slow evaluation after it has consumed a receipt.
		if e.cancel == nil {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			e.cancel = cancel
			theme := strconv.FormatBool(pal.dark) + "," + strconv.FormatBool(hub)
			go a.observeEditorReceipt(ctx, e, e.view, theme, e.view.Page().EvalContext)
		}
	}
	c.After(e.nextCheck.Sub(now))
}

// Correlate only the numeric receipt, never the draft. Identifiers are
// confined to this editor's lifetime and are not included in log output.
func (a *app) observeEditorReceipt(ctx context.Context, e *liveOfficialEditor, view *mygo.WebView, theme string, eval func(context.Context, string) (any, error)) {
	v, err := eval(ctx, "return window.myDouyinEditorResult?.("+theme+") || ''")
	s, ok := v.(string)
	a.post(func() {
		if e.view != view {
			return
		}
		if e.cancel != nil {
			e.cancel()
			e.cancel = nil
		}
		if err != nil || !ok || len(s) > 80 || s == "" {
			return
		}
		if s == "ready" {
			e.ready = true
			log.Printf("douyin: live comment ready via=editor elapsed=%dms", time.Since(e.started).Milliseconds())
			return
		}
		if e.last != nil && e.last.stop != nil {
			e.last.stop()
		}
		last := editorCommentReceipt(s, a.me.UID, a.clockNow())
		e.last = last
		if last.id == 0 {
			return
		}
		if chat := a.liveChat; chat != nil && &chat.editor == e {
			select {
			case chat.refreshChat <- struct{}{}:
			default:
			}
		}
		if last.uid == 0 {
			return
		}
		// The room socket can echo before the regular chat poll sees the
		// row. Confirm the exact IDs without inserting an optimistic copy.
		watch, stop := context.WithTimeout(context.Background(), 12*time.Second)
		last.stop = stop
		go func() {
			defer stop()
			if msg, ok := waitLiveComment(watch, last, eval); ok {
				a.post(func() {
					if e.view == view && e.last == last && !last.exact {
						log.Printf("douyin: live comment matched page push via=editor")
						last.observe(msg, a.clockNow())
					}
				})
			}
		}()
	})
}

func editorCommentReceipt(s, account string, now time.Time) *liveCommentSubmission {
	last := &liveCommentSubmission{started: now, finished: now}
	parts := strings.Split(s, "|")
	switch {
	case s == "rejected":
		last.err = errors.New("抖音未接受这条发言，请在浏览器查看提示")
		log.Printf("douyin: live comment rejected via=editor")
	case (len(parts) == 4 || len(parts) == 5) && parts[0] == "accepted":
		last.id, _ = strconv.ParseUint(parts[1], 10, 64)
		last.uid, _ = strconv.ParseUint(parts[2], 10, 64)
		me, _ := strconv.ParseUint(account, 10, 64)
		if last.id == 0 {
			last.err = errors.New("未能确认这条官网发言，请勿重复发送")
			return last
		}
		known := me != 0 && last.uid != 0
		mismatch := known && me != last.uid
		if mismatch {
			last.id, last.uid = 0, 0
		}
		last.visibilityUnknown = mismatch || parts[3] == "restricted"
		var ms uint64
		if len(parts) == 5 {
			ms, _ = strconv.ParseUint(parts[4], 10, 32)
			if ms <= 60000 {
				last.started = now.Add(-time.Duration(ms) * time.Millisecond)
			}
		}
		log.Printf("douyin: live comment accepted via=editor request=%dms accountKnown=%t mismatch=%t visibilityUnknown=%t", ms, known, mismatch, last.visibilityUnknown)
	default:
		last.err = errors.New("未能确认这条官网发言，请勿重复发送")
		log.Printf("douyin: live comment unconfirmed via=editor")
	}
	return last
}

func liveEditorScript(webRID, roomID string) string {
	return liveWriteBridge + `(() => {
  const path = ` + strconv.Quote("/"+webRID) + `, id = ` + strconv.Quote(roomID) + `;
  const here = () => location.origin === 'https://live.douyin.com' && location.pathname === path;
  if (!here() || window.top !== window) return;
  const style = document.createElement('style');
  style.textContent = ` + strconv.Quote(liveEditorCSS) + `;
  const install = () => (document.head || document.documentElement).appendChild(style);
  if (document.documentElement) install();
  else document.addEventListener('DOMContentLoaded',install,{once:true});
  let outcome = '';
  const hide = () => document.documentElement?.removeAttribute('data-md-room');
  window.myDouyinEditorRoom = room => {
    if (here() && room === id) document.documentElement.setAttribute('data-md-room','ready');
    else hide();
  };
  window.addEventListener('pagehide',hide);
  let reported = false;
  window.myDouyinEditorResult = (dark,hub) => {
    const root = document.documentElement;
    root.toggleAttribute('data-md-dark', !!dark);
    root.toggleAttribute('data-md-hub', !!hub);
    if (!reported && !outcome && document.documentElement.hasAttribute('data-md-room') &&
        document.querySelector('#chatInput [contenteditable=true]')) {
      reported = true;
      return 'ready';
    }
    const state = outcome;
    outcome = '';
    return state;
  };
  const open = XMLHttpRequest.prototype.open;
  XMLHttpRequest.prototype.open = function(method,href) {
    const v = Reflect.apply(open,this,arguments);
    try {
      const u = new URL(href,location.href);
      if (here() && u.origin === location.origin && u.pathname === '/webcast/room/chat/' && u.searchParams.get('room_id') === id) {
        const started = Date.now();
        window.myDouyinWatchComment();
        this.addEventListener('loadend',() => {
          outcome = 'unconfirmed';
          try {
            const r = this.responseType === 'json' ? this.response : JSON.parse(this.responseText);
            const numeric = x => (typeof x === 'string' || Number.isSafeInteger(x)) && /^[1-9][0-9]{0,19}$/.test(x) ? String(x) : '';
            const mid = numeric(r?.data?.msg_id_str) || numeric(r?.data?.msg_id);
            const uid = numeric(r?.data?.user?.id_str) || numeric(r?.data?.user?.id);
            if (this.status === 200 && r?.status_code === 0 && mid) {
              outcome = ['accepted',mid,uid,Number(r.data.content_self_see_status) ? 'restricted':'unknown',Date.now()-started].join('|');
            }
            else if (r?.status_code) outcome = 'rejected';
          } catch {}
        },{once:true});
      }
    } catch {}
    return v;
  };
})();`
}

// Keep the site's own input, send target, keyboard behavior and disabled state.
const liveEditorCSS = `html {--md-prompt:"说点什么…";--md-bg:#fff;--md-input:#f3f3f5;--md-border:#e7e8eb;--md-accent:#fe2c55;--md-muted:#858893;--md-text:#161823;--md-btn:#fafafa;--md-ink:#161823}
html[data-md-dark] {--md-bg:#15161b;--md-input:#25262b;--md-border:#383940;--md-muted:#a0a1aa;--md-text:#f5f5f6;--md-btn:#28292e;--md-ink:#f5f5f6}
html[data-md-hub] {--md-prompt:"发一条直播弹幕…";--md-accent:#0abb86;--md-btn:#0abb86;--md-ink:#fff;--md-input:var(--md-bg)}
html, body {
  margin:0!important; padding:0!important; width:100%!important; min-width:0!important;
  height:100%!important; overflow:hidden!important; background:var(--md-bg)!important;
}
body > * { visibility:hidden!important }
body:before {
  position:fixed; inset:0; display:flex; align-items:center; padding-left:10px;
  content:'正在连接直播间…'; font:13px "Microsoft YaHei UI",sans-serif; color:var(--md-muted);
}
html[data-md-room=ready] body:has(#chatInput [data-slate-editor]):before {display:none}
html[data-md-room=ready] #root #chatInput:has([data-slate-editor]) {
  position:fixed!important; z-index:9999!important; inset:0!important; display:flex!important;
  width:100vw!important; min-width:0!important; height:100vh!important; min-height:0!important;
  padding:0!important; margin:0!important; border:none!important; visibility:visible!important;
  box-sizing:border-box!important; align-items:center!important; background:var(--md-bg)!important;
}
#chatInput > :not([data-e2e="live-chatting"]):not(.webcast-chatroom___send-btn),
#chatInput input[role=switch], #chatInput .semi-switch, #chatInput .webcast-chatroom___send-btn path {display:none!important}
#chatInput > [data-e2e="live-chatting"] {
  flex-direction:row!important;position:absolute!important; inset:0 64px 0 0!important; width:auto!important; min-width:0!important;
  padding:0 9px!important; margin:0!important; height:100%!important; min-height:0!important;
  display:flex!important; align-items:center!important; box-sizing:border-box!important;
  border:1px solid var(--md-border)!important; border-radius:6px!important; background:var(--md-input)!important;
}
#chatInput > [data-e2e="live-chatting"]:focus-within {border-color:var(--md-accent)!important}
#chatInput [data-e2e="live-chatting"] > div:has([data-slate-editor]), #chatInput [data-slate-editor] {
  flex:1!important; width:100%!important; max-width:100%!important; min-width:0!important; padding:0!important; margin:0!important;
  height:22px!important; min-height:0!important; overflow:auto!important; scrollbar-width:none!important;
}
#chatInput [data-slate-editor], #chatInput [data-slate-editor] * {
  font:13px/22px "Microsoft YaHei UI",sans-serif!important; color:var(--md-text)!important; caret-color:var(--md-accent)!important;
}
#chatInput [data-slate-editor]::before {display:none!important}
#chatInput [data-e2e="live-chatting"]:not(:has([data-leaf]:not([data-enter])))::before {
  position:absolute!important; left:9px; content:var(--md-prompt)!important; pointer-events:none!important;
  color:var(--md-muted)!important; font:13px/22px "Microsoft YaHei UI",sans-serif!important;
}
#chatInput .webcast-chatroom___send-btn, #chatInput::after {
  position:absolute!important; inset:0 0 0 auto!important; width:56px!important; height:100%!important;
  display:flex!important; margin:0!important; padding:0!important; box-sizing:border-box!important;
  background:var(--md-btn)!important; border-radius:6px!important; border:1px solid var(--md-border)!important;
}
#chatInput .webcast-chatroom___send-btn {pointer-events:all!important; cursor:pointer!important; opacity:1!important}
#chatInput .webcast-chatroom___send-btn.disable {cursor:default!important;opacity:.5!important}
#chatInput::after {
  content:'发送'; background:none!important; border:none!important; color:var(--md-ink)!important;
  z-index:1!important; font:600 13px "Microsoft YaHei UI",sans-serif; pointer-events:none!important; align-items:center; justify-content:center;
}
#chatInput:has(.webcast-chatroom___send-btn.disable)::after {opacity:.55}
#chatInput .webcast-chatroom___send-btn:not(.disable):hover {filter:brightness(.92)}
`
