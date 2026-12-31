package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/egoist/mygo"
)

// 荔枝网 (gdtv.cn) live TV and radio streams. API requests are signed by the
// site's own WebAssembly signer, and TV playUrl tokens (t_token) only play when
// resolved through the channel detail page's official flow. A hidden WebView on
// www.gdtv.cn handles both: m48 API calls for channel lists, EPG and radio
// streams, plus channel-page navigation and resource-timing extraction for TV
// HLS URLs. .ts segment downloads and <video> media loads are blocked in the
// hidden page so it never decodes video itself.
const gdtvLiveIdle = 60 * time.Second

const gdtvLiveHomeURL = "https://www.gdtv.cn/tvChannelDetail/43"

var gdtvLivePageRules = sync.OnceValues(func() (*mygo.ContentRules, error) {
	return mygo.CompileContentRules("mydouyin-gdtv-live", `[
		{"trigger":{"url-filter":".*","resource-type":["media"]},"action":{"type":"block"}},
		{"trigger":{"url-filter":"\\.ts$"},"action":{"type":"block"}},
		{"trigger":{"url-filter":"\\.ts[?#]"},"action":{"type":"block"}}
	]`)
})

const gdtvLiveInstall = `(() => {
  if (window.__gdtvLiveApi && typeof window.__gdtvLiveApi.list === 'function') return 'ok';
  if (!window.__gdtvReq) {
    if (!Array.isArray(window.webpackJsonp)) throw new Error('gdtv webpack not ready');
    window.webpackJsonp.push([[2], { __mydouyinGdtvProbe: function (m, e, r) { window.__gdtvReq = r; } }, [['__mydouyinGdtvProbe', 2]]]);
  }
  const req = window.__gdtvReq;
  if (!req || !req.m || !req.m[48]) throw new Error('gdtv module 48 missing');
  const m48 = req(48);
  if (!m48 || typeof m48.getTvChannelList !== 'function') throw new Error('gdtv api module missing');

  const beijingHHMM = (ms) => {
    const d = new Date(Number(ms) + 8 * 3600 * 1000);
    return String(d.getUTCHours()).padStart(2, '0') + ':' + String(d.getUTCMinutes()).padStart(2, '0');
  };

  window.__gdtvLiveApi = {
    list: async function (category) {
      const r = await m48.getTvChannelList({ category: Number(category) });
      return JSON.stringify(Array.isArray(r) ? r : []);
    },
    epgBatch: async function (pks, begin, end) {
      const out = {};
      const queue = (pks || []).slice();
      async function worker() {
        while (queue.length > 0) {
          const pk = queue.shift();
          try {
            const r = await m48.getTvMenuList({ tvChannelPk: pk, beginAt: begin, endAt: end });
            const list = [];
            const days = (r && r.resultList) || [];
            for (const d of days) {
              const items = d.tvMenus || [];
              for (const m of items) {
                const st = Math.floor(Number(m.beginAt) / 1000);
                const et = Math.floor(Number(m.endAt) / 1000);
                if (!m.name || !(st > 0) || !(et > st)) continue;
                list.push({ title: m.name, startTime: st, endTime: et, showTime: beijingHHMM(m.beginAt) });
              }
            }
            list.sort((a, b) => a.startTime - b.startTime);
            out[String(pk)] = list;
          } catch (e) {
            out[String(pk)] = [];
          }
        }
      }
      const workers = [];
      for (let i = 0; i < 4; i++) workers.push(worker());
      await Promise.all(workers);
      return JSON.stringify(out);
    },
    radioUrl: async function (pk) {
      let nodeB64 = '';
      try {
        const c = window.__gdtvNodeCache;
        if (c && Date.now() - c.at < 180000) nodeB64 = c.val;
        else {
          const n = await m48.getTcdnNode({});
          if (n && n.node) {
            nodeB64 = btoa(n.node);
            window.__gdtvNodeCache = { val: nodeB64, at: Date.now() };
          }
        }
      } catch (e) {}
      const d = await m48.getTvChannelDetail({ tvChannelPk: Number(pk), node: nodeB64 });
      let url = '';
      try {
        const p = JSON.parse(d.playUrl);
        if (p && typeof p.hd === 'string') url = p.hd;
        else if (p) {
          for (const k of Object.keys(p)) {
            if (typeof p[k] === 'string' && p[k].indexOf('http') === 0) { url = p[k]; break; }
          }
        }
      } catch (e) {}
      return JSON.stringify({ url, name: (d && d.name) || '' });
    }
  };
  return 'ok';
})()`

// Self-contained probe that survives page navigations: returns the latest live
// m3u8 resource URL only after the new document for pk has replaced the
// previous page (window.__gdtvPrevDoc is cleared on full navigation).
func gdtvPeekStreamExpr(pk int) string {
	return fmt.Sprintf(`(() => {
  if (window.__gdtvPrevDoc) return JSON.stringify({ url: '' });
  const want = '/tvChannelDetail/%d';
  const p = String(location.pathname || '');
  if (p !== want && !p.startsWith(want + '/')) return JSON.stringify({ url: '' });
  const urls = performance.getEntriesByType('resource').map((e) => e.name).filter((n) => {
    try {
      const u = new URL(n);
      const h = u.hostname;
      return (h === 'tcdn.itouchtv.cn' || h.endsWith('.itouchtv.cn') || h.endsWith('.gdtv.cn')) &&
        u.pathname.indexOf('/live/') >= 0 && u.pathname.indexOf('.m3u8') >= 0;
    } catch (e) { return false; }
  });
  return JSON.stringify({ url: urls.length ? urls[urls.length - 1] : '' });
})()`, pk)
}

type gdtvLiveState struct {
	initMu sync.Mutex
	opMu   sync.Mutex

	mu       sync.Mutex
	a        *app
	v        cctvH5EView
	ready    bool
	busy     int
	idle     *time.Timer
	gen      int
	closed   bool
	idleDur  time.Duration
	openView func(*app) (cctvH5EView, error)
}

var cctvGDTv gdtvLiveState

func (s *gdtvLiveState) bindApp(a *app) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.a = a
	s.closed = false
}

func openGDTvLiveView(a *app) (cctvH5EView, error) {
	return openGDTvLiveViewAt(a, gdtvLiveHomeURL)
}

func openGDTvLiveViewAt(a *app, initialURL string) (cctvH5EView, error) {
	if a == nil || a.win == nil {
		return nil, errors.New("gdtv live: window not ready")
	}
	if initialURL == "" {
		initialURL = gdtvLiveHomeURL
	}
	opts := mygo.PageOptions{
		Untrusted: true,
		Session:   mygo.NewEphemeralSession(),
	}
	if rules, err := gdtvLivePageRules(); err == nil && rules != nil {
		opts.ContentRules = []*mygo.ContentRules{rules}
	}
	v, err := newWebView(a.win, mygo.WebViewOptions{
		URL:  initialURL,
		Page: opts,
	})
	if err != nil {
		return nil, fmt.Errorf("gdtv live: %w", err)
	}
	v.Page().SetAudioMuted(true)
	return mygoCCTVH5EView{v: v}, nil
}

func (s *gdtvLiveState) touchLocked() {
	s.gen++
	if s.idle != nil {
		s.idle.Stop()
		s.idle = nil
	}
	if s.v == nil || s.closed {
		return
	}
	dur := s.idleDur
	if dur <= 0 {
		dur = gdtvLiveIdle
	}
	gen := s.gen
	s.idle = time.AfterFunc(dur, func() { s.expire(gen) })
}

func (s *gdtvLiveState) expire(gen int) {
	s.mu.Lock()
	if gen != s.gen || s.v == nil {
		s.mu.Unlock()
		return
	}
	if s.busy > 0 {
		s.touchLocked()
		s.mu.Unlock()
		return
	}
	v := s.v
	a := s.a
	s.v = nil
	s.ready = false
	s.idle = nil
	s.gen++
	s.mu.Unlock()

	v.Destroy()
	if a != nil {
		a.scheduleHeapTrim()
	}
}

func (s *gdtvLiveState) destroyIfIdle() {
	s.mu.Lock()
	if s.v == nil || s.busy > 0 {
		s.mu.Unlock()
		return
	}
	v := s.v
	s.v = nil
	s.ready = false
	if s.idle != nil {
		s.idle.Stop()
		s.idle = nil
	}
	s.gen++
	s.mu.Unlock()

	v.Destroy()
}

func (s *gdtvLiveState) close() {
	s.mu.Lock()
	s.closed = true
	if s.idle != nil {
		s.idle.Stop()
		s.idle = nil
	}
	s.gen++
	v := s.v
	s.v = nil
	s.ready = false
	s.mu.Unlock()

	if v != nil {
		v.Destroy()
	}
}

func (s *gdtvLiveState) beginCall() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("gdtv live: closed")
	}
	s.busy++
	return nil
}

func (s *gdtvLiveState) endCall() {
	s.mu.Lock()
	s.busy--
	if !s.closed && s.v != nil {
		s.touchLocked()
	}
	s.mu.Unlock()
}

func (s *gdtvLiveState) ensurePage(ctx context.Context) (cctvH5EView, error) {
	s.initMu.Lock()
	defer s.initMu.Unlock()

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, errors.New("gdtv live: closed")
	}
	v := s.v
	ready := s.ready
	a := s.a
	openFn := s.openView
	s.mu.Unlock()

	if v == nil {
		if openFn == nil {
			openFn = openGDTvLiveView
		}
		created, err := openFn(a)
		if err != nil {
			return nil, err
		}
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			created.Destroy()
			return nil, errors.New("gdtv live: closed")
		}
		s.v = created
		s.ready = false
		v = created
		s.mu.Unlock()
	}
	if ready {
		return v, nil
	}

	p := v.Page()
	deadline := time.Now().Add(25 * time.Second)
	for {
		_, err := p.EvalContext(ctx, gdtvLiveInstall)
		if err == nil {
			s.mu.Lock()
			if s.v == v {
				s.ready = true
			}
			s.mu.Unlock()
			return v, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if time.Now().After(deadline) {
			return nil, errors.New("gdtv live: could not install page helper")
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func (s *gdtvLiveState) evalJSONCall(ctx context.Context, expr string) (string, error) {
	for attempt := 0; attempt < 2; attempt++ {
		v, err := s.ensurePage(ctx)
		if err != nil {
			return "", err
		}
		out, err := v.Page().EvalContext(ctx, expr)
		if err == nil {
			if str, ok := out.(string); ok {
				return str, nil
			}
		}
		// A page reload drops window.__gdtvLiveApi; reinstall once and retry.
		s.mu.Lock()
		if s.v == v {
			s.ready = false
		}
		s.mu.Unlock()
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
	}
	return "", errors.New("gdtv live: page call failed")
}

func (s *gdtvLiveState) list(ctx context.Context, category int) (json.RawMessage, error) {
	if err := s.beginCall(); err != nil {
		return nil, err
	}
	defer s.endCall()
	s.opMu.Lock()
	defer s.opMu.Unlock()

	expr := fmt.Sprintf("window.__gdtvLiveApi.list(%d)", category)
	str, err := s.evalJSONCall(ctx, expr)
	if err != nil {
		return nil, err
	}
	if !json.Valid([]byte(str)) {
		return nil, errors.New("gdtv live: invalid list JSON")
	}
	return json.RawMessage(str), nil
}

func (s *gdtvLiveState) epgBatch(ctx context.Context, pks []int, begin, end string) (json.RawMessage, error) {
	if len(pks) == 0 {
		return json.RawMessage(`{}`), nil
	}
	if err := s.beginCall(); err != nil {
		return nil, err
	}
	defer s.endCall()
	s.opMu.Lock()
	defer s.opMu.Unlock()

	pkJSON, _ := json.Marshal(pks)
	expr := fmt.Sprintf("window.__gdtvLiveApi.epgBatch(%s, %s, %s)", string(pkJSON), strconv.Quote(begin), strconv.Quote(end))
	str, err := s.evalJSONCall(ctx, expr)
	if err != nil {
		return nil, err
	}
	if !json.Valid([]byte(str)) {
		return nil, errors.New("gdtv live: invalid epg JSON")
	}
	return json.RawMessage(str), nil
}

func (s *gdtvLiveState) resolveRadio(ctx context.Context, pk int) (string, error) {
	if err := s.beginCall(); err != nil {
		return "", err
	}
	defer s.endCall()
	s.opMu.Lock()
	defer s.opMu.Unlock()

	expr := fmt.Sprintf("window.__gdtvLiveApi.radioUrl(%d)", pk)
	str, err := s.evalJSONCall(ctx, expr)
	if err != nil {
		return "", err
	}
	var payload struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal([]byte(str), &payload); err != nil || payload.URL == "" {
		return "", errors.New("荔枝网广播暂未获取到播放地址")
	}
	return payload.URL, nil
}

type gdtvURLLoader interface {
	LoadURL(string) error
}

func (s *gdtvLiveState) ensureView(initialURL string) (v cctvH5EView, createdNow bool, err error) {
	s.initMu.Lock()
	defer s.initMu.Unlock()

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, false, errors.New("gdtv live: closed")
	}
	v = s.v
	a := s.a
	openFn := s.openView
	s.mu.Unlock()

	if v != nil {
		return v, false, nil
	}
	var created cctvH5EView
	if openFn != nil {
		created, err = openFn(a)
	} else {
		created, err = openGDTvLiveViewAt(a, initialURL)
	}
	if err != nil {
		return nil, false, err
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		created.Destroy()
		return nil, false, errors.New("gdtv live: closed")
	}
	s.v = created
	s.ready = false
	s.mu.Unlock()
	return created, openFn == nil, nil
}

func (s *gdtvLiveState) resolveStream(ctx context.Context, pk int) (string, error) {
	if err := s.beginCall(); err != nil {
		return "", err
	}
	defer s.endCall()
	s.opMu.Lock()
	defer s.opMu.Unlock()

	target := fmt.Sprintf("https://www.gdtv.cn/tvChannelDetail/%d", pk)
	v, openedDirectly, err := s.ensureView(target)
	if err != nil {
		return "", err
	}
	p := v.Page()

	s.mu.Lock()
	s.ready = false // navigation replaces the page's JS world and installed API
	s.mu.Unlock()

	if !openedDirectly {
		_, _ = p.EvalContext(ctx, "window.__gdtvPrevDoc = true; performance.clearResourceTimings(); 'ok'")
		if loader, ok := v.(gdtvURLLoader); ok {
			_ = loader.LoadURL(target)
		} else {
			_, _ = p.EvalContext(ctx, fmt.Sprintf("location.href = %q; 'nav'", target))
		}
	}

	peekExpr := gdtvPeekStreamExpr(pk)
	deadline := time.Now().Add(25 * time.Second)
	for {
		out, err := p.EvalContext(ctx, peekExpr)
		if err == nil {
			if str, ok := out.(string); ok {
				var probe struct {
					URL string `json:"url"`
				}
				if json.Unmarshal([]byte(str), &probe) == nil && probe.URL != "" {
					_, _ = p.EvalContext(ctx, cctvH5EStopPageMedia)
					return probe.URL, nil
				}
			}
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if time.Now().After(deadline) {
			return "", errors.New("荔枝网频道暂未获取到直播地址，请稍后重试")
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
}
