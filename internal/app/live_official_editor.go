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
	last      *liveCommentSubmission
}

func (e *liveOfficialEditor) close() {
	if e.cancel != nil {
		e.cancel()
	}
	if e.view != nil {
		e.view.Destroy()
	}
	*e = liveOfficialEditor{}
}

func (a *app) renderLiveEditor(c *ui.Context, e *liveOfficialEditor, win *mygo.Window, webRID, roomID string) {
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
		page := e.view.Page()
		page.SetAudioMuted(true)
	}
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Text(c, tl("在抖音输入框中按回车发送")).Grow(1).FontSize(11).TextColor(pal.muted)
		if ui.Link(c.Key("reload-editor"), tl("重新加载"), "").FontSize(11).TextColor(pal.accent).Clicked() {
			e.close()
		}
	})
	if e.view != nil {
		ui.WebView(c.Key("official-room-input"), e.view).FillWidth().Height(84)
		if e.last != nil {
			e.last.status(c, nil, nil, a.clockNow())
		}
		// A hidden tab or closed drawer must not keep polling the page.
		now := time.Now()
		if !now.Before(e.nextCheck) {
			e.nextCheck = now.Add(time.Second)
			if e.cancel != nil {
				e.cancel()
			}
			ctx, cancel := context.WithTimeout(context.Background(), 900*time.Millisecond)
			e.cancel = cancel
			go a.observeEditorReceipt(ctx, e, e.view, e.view.Page().EvalContext)
		}
		c.After(e.nextCheck.Sub(now))
	}
}

// Correlate only the numeric receipt, never the draft. Identifiers are
// confined to this editor's lifetime and are not included in log output.
func (a *app) observeEditorReceipt(ctx context.Context, e *liveOfficialEditor, view *mygo.WebView, eval func(context.Context, string) (any, error)) {
	v, err := eval(ctx, "return window.myDouyinEditorResult?.() || ''")
	s, ok := v.(string)
	if err != nil || ctx.Err() != nil || !ok || len(s) > 80 || s == "" {
		return
	}
	if s == "ready" {
		log.Printf("douyin: live comment ready via=editor")
		return
	}
	a.post(func() {
		if e.view != view {
			return
		}
		e.last = editorCommentReceipt(s, a.me.UID, a.clockNow())
	})
}

func editorCommentReceipt(s, account string, now time.Time) *liveCommentSubmission {
	last := &liveCommentSubmission{started: now, finished: now}
	parts := strings.Split(s, "|")
	switch {
	case s == "rejected":
		last.err = errors.New("抖音未接受这条发言，请在浏览器查看提示")
		log.Printf("douyin: live comment rejected via=editor")
	case len(parts) == 4 && parts[0] == "accepted":
		last.id, _ = strconv.ParseUint(parts[1], 10, 64)
		last.uid, _ = strconv.ParseUint(parts[2], 10, 64)
		me, _ := strconv.ParseUint(account, 10, 64)
		if last.id == 0 {
			last.err = errors.New("未能确认这条官网发言，请勿重复发送")
			return last
		}
		mismatch := me != 0 && last.uid != 0 && me != last.uid
		if mismatch {
			last.id, last.uid = 0, 0
		}
		last.visibilityUnknown = mismatch || parts[3] == "restricted"
		log.Printf("douyin: live comment accepted via=editor accountKnown=%t mismatch=%t visibilityUnknown=%t", me != 0 && last.uid != 0, mismatch, last.visibilityUnknown)
	default:
		last.err = errors.New("未能确认这条官网发言，请勿重复发送")
		log.Printf("douyin: live comment unconfirmed via=editor")
	}
	return last
}

func liveEditorScript(webRID, roomID string) string {
	return `(() => {
  const path = ` + strconv.Quote("/"+webRID) + `, id = ` + strconv.Quote(roomID) + `;
  const here = () => location.origin === 'https://live.douyin.com' && location.pathname === path;
  if (!here() || window.top !== window) return;
  const style = document.createElement('style');
  style.textContent = ` + strconv.Quote(liveEditorCSS) + `;
  const install = () => (document.head || document.documentElement).appendChild(style);
  if (document.documentElement) install();
  else document.addEventListener('DOMContentLoaded',install,{once:true});
  let active, outcome = '';
  const hide = () => document.documentElement?.removeAttribute('data-md-room');
  window.WebSocket = new Proxy(window.WebSocket, {
    construct(target,args,nt) {
      const s = Reflect.construct(target,args,nt), u = new URL(s.url);
      if (u.protocol === 'wss:' && u.hostname.endsWith('.douyin.com') && u.pathname === '/webcast/im/push/v2/') {
        active = s;
        hide();
        s.addEventListener('open',() => {
          if (active === s && here() && u.searchParams.get('room_id') === id)
            document.documentElement.setAttribute('data-md-room','ready');
        });
        s.addEventListener('close',() => {if (active === s) hide()});
      }
      return s;
    }
  });
  window.addEventListener('pagehide',hide);
  let reported = false;
  window.myDouyinEditorResult = () => {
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
        this.addEventListener('loadend',() => {
          outcome = 'unconfirmed';
          try {
            const r = this.responseType === 'json' ? this.response : JSON.parse(this.responseText);
            const numeric = x => (typeof x === 'string' || Number.isSafeInteger(x)) && /^[1-9][0-9]{0,19}$/.test(x) ? String(x) : '';
            const mid = numeric(r?.data?.msg_id_str) || numeric(r?.data?.msg_id);
            const uid = numeric(r?.data?.user?.id_str) || numeric(r?.data?.user?.id);
            if (this.status === 200 && r?.status_code === 0 && mid) {
              outcome = ['accepted',mid,uid,r.data.content_self_see_status ? 'restricted':'unknown'].join('|');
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

const liveEditorCSS = `html,body { min-width:0!important; width:100%!important; overflow:hidden!important; background:#1a1b23!important; } body > #root { visibility:hidden!important; } body:before {content:'正在连接抖音直播间…';position:fixed;left:12px;top:12px;font-size:13px;color:#ddd} html[data-md-room=ready] body:has(#chatInput):before {display:none} html[data-md-room=ready] #root #chatInput { position:fixed!important; z-index:9999!important; inset:0 0 auto!important; width:100vw!important; box-sizing:border-box!important; visibility:visible!important; margin:0!important; } #chatInput > [data-e2e="live-chatting"] { box-sizing:border-box!important; width:100%!important; min-width:0!important; }`
