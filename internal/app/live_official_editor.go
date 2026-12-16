package app

import (
	"context"
	"log"
	"strconv"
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
		// A hidden tab or closed drawer must not keep polling the page.
		now := time.Now()
		if !now.Before(e.nextCheck) {
			e.nextCheck = now.Add(time.Second)
			if e.cancel != nil {
				e.cancel()
			}
			ctx, cancel := context.WithTimeout(context.Background(), 900*time.Millisecond)
			e.cancel = cancel
			go observeEditorReceipt(ctx, e.view.Page().EvalContext)
		}
		c.After(e.nextCheck.Sub(now))
	}
}

// The editor reports only a coarse outcome, never a URL, body or identifier.
// The public list is still populated exclusively by live room messages.
func observeEditorReceipt(ctx context.Context, eval func(context.Context, string) (any, error)) {
	v, err := eval(ctx, "return window.myDouyinEditorResult?.() || ''")
	if err == nil && ctx.Err() == nil {
		switch v {
		case "ready", "accepted", "rejected", "unconfirmed":
			log.Printf("douyin: live comment %s via=editor", v)
		}
	}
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
            if (this.status === 200 && r?.status_code === 0 && (r.data?.msg_id_str || r.data?.msg_id)) outcome = 'accepted';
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
