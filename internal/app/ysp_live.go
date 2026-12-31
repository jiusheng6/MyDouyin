package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/egoist/mygo"
)

// 央视频 (yangshipin.cn) live channels carry H5E/CMG slice-encrypted H.264
// ("_web.m3u8" on *.ysp.cctv.cn). The official web player decrypts them with its
// CMG WASM module (window.CNTVH5PlayerModule) and resolves play URLs through the
// site's own live-player Vue component (getLiveUrlsByVid, which handles cKey,
// ticket, and SDK signature via the official scripts). One hidden, muted
// WebView on the official TV page provides both. Media/.ts downloads are blocked
// in the page so its player never competes with our module calls.
const yspLiveIdle = 60 * time.Second

const yspLivePageURL = "https://www.yangshipin.cn/tv/home?pid=600001859"

var yspLivePageRules = sync.OnceValues(func() (*mygo.ContentRules, error) {
	return mygo.CompileContentRules("mydouyin-ysp-live", `[
		{"trigger":{"url-filter":".*","resource-type":["media"]},"action":{"type":"block"}},
		{"trigger":{"url-filter":"\\.ts$"},"action":{"type":"block"}},
		{"trigger":{"url-filter":"\\.ts[?#]"},"action":{"type":"block"}}
	]`)
})

type yspResolvedLine struct {
	Defn  string `json:"defn"`
	Label string `json:"label"`
	URL   string `json:"url"`
}

// yspLiveInstall is idempotent on the hidden page. It initializes a private CMG
// tag on CNTVH5PlayerModule and exposes:
//   - window.__yspCMGDec(b64Payload) -> JSON array of base64 decrypted NALs
//   - window.__yspResolveAll(pid, streamId, defns) -> Promise of JSON {lines, error}
const yspLiveInstall = `(() => {
  const M = window.CNTVH5PlayerModule;
  if (!M || typeof M._CMG_InitPlayer !== 'function' || typeof M._CMG_UpdatePlayer !== 'function' ||
      typeof M._CMG_jsdecLive8 !== 'function' || typeof M._jsmalloc !== 'function' || !M.HEAPU8) {
    throw new Error('ysp CMG module not ready');
  }
  if (!window.__cmgBox) {
    try {
      document.querySelectorAll('video, audio').forEach((v) => {
        v.muted = true;
        try { v.pause(); } catch (e) {}
      });
    } catch (e) {}
    const HU8 = M.HEAPU8;
    const tag = String(Date.now());
    const host = 'https://www.yangshipin.cn';
    const tp = M._jsmalloc(64);
    if (!tp) throw new Error('ysp jsmalloc failed');
    HU8.fill(0, tp, tp + 64);
    for (let i = 0; i < tag.length; i++) HU8[tp + i] = tag.charCodeAt(i);
    M._CMG_InitPlayer(tp);
    window.__cmgBox = { M, HU8, tag, tp, host };
  }

  function findLiveVm() {
    let found = null;
    function findIn(root, depth) {
      if (!root || found || depth > 40) return;
      if (typeof root.getLiveUrlsByVid === 'function') { found = root; return; }
      const kids = root.$children || [];
      for (let i = 0; i < kids.length; i++) {
        findIn(kids[i], depth + 1);
        if (found) return;
      }
    }
    function walk(el) {
      if (found || !el) return;
      if (el.__vue__) findIn(el.__vue__, 0);
      if (found) return;
      const kids = el.children || [];
      for (let i = 0; i < kids.length; i++) walk(kids[i]);
    }
    walk(document.body);
    return found;
  }

  window.__yspResolveAll = async function (pid, streamId, defns) {
    const result = { lines: [], error: '' };
    try {
      const vm = findLiveVm();
      if (!vm) { result.error = '未找到央视频播放器组件'; return JSON.stringify(result); }
      const pushLine = (defn, url, meta) => {
        if (!url) return;
        for (const l of result.lines) if (l.url === url) return;
        const d = (meta || []).find((x) => x.fn === defn) || {};
        const pretty = d.cname && d.name ? (d.cname + ' ' + d.name) : (d.name || defn);
        result.lines.push({ defn, label: '央视频 · ' + pretty, url });
      };
      const preferred = (defns && defns.length ? defns : ['fhd', 'shd', 'hd']);
      // First resolve with fhd (or first preferred) so we learn the channel's formats.
      const firstTry = preferred.indexOf('fhd') >= 0 ? 'fhd' : preferred[0];
      vm.videoUrl = '';
      await Promise.race([
        vm.getLiveUrlsByVid(String(pid), String(streamId), firstTry, 1),
        new Promise((_, rej) => setTimeout(() => rej(new Error('取流超时')), 18000))
      ]);
      const meta = (vm.videoInfo && vm.videoInfo.definition) || [];
      const avail = new Set(meta.map((m) => m.fn));
      const order = [];
      for (const d of ['fhd', 'shd', 'hd']) {
        if (preferred.indexOf(d) >= 0 && (avail.size === 0 || avail.has(d))) order.push(d);
      }
      if (vm.currDef && order.indexOf(vm.currDef) < 0) order.unshift(vm.currDef);
      if (order.length === 0) order.push(firstTry);
      const gotDef = (vm.currDef && (avail.size === 0 || avail.has(vm.currDef))) ? vm.currDef : (avail.size === 0 || avail.has(firstTry) ? firstTry : order[0]);
      let curUrl = vm.videoUrl || '';
      pushLine(gotDef, curUrl, meta);
      for (let i = 0; i < order.length; i++) {
        const d = order[i];
        if (d === gotDef || d === firstTry) continue;
        try {
          vm.videoUrl = '';
          await Promise.race([
            vm.getLiveUrlsByVid(String(pid), String(streamId), d, 1),
            new Promise((_, rej) => setTimeout(() => rej(new Error('timeout')), 12000))
          ]);
          pushLine(d, vm.videoUrl, meta);
        } catch (e) {}
      }
      if (result.lines.length === 0) result.error = '该频道暂无可用直播流';
      return JSON.stringify(result);
    } catch (e) {
      result.error = (e && e.errinfo) || (e && e.message) || String(e);
      return JSON.stringify(result);
    }
  };

  window.__yspCMGDec = function (payloadB64) {
    const b = window.__cmgBox;
    if (!b) throw new Error('ysp CMG box missing');
    const M = b.M, HU8 = b.HU8, tp = b.tp, host = b.host;
    const bin = atob(payloadB64);
    const src = new Uint8Array(bin.length);
    for (let i = 0; i < bin.length; i++) src[i] = bin.charCodeAt(i);
    const dv = new DataView(src.buffer);
    const nals = [];
    let off = 0;
    while (off + 4 <= src.length) {
      const n = dv.getUint32(off, true);
      off += 4;
      if (off + n > src.length) throw new Error('ysp CMG bad payload');
      nals.push(src.subarray(off, off + n));
      off += n;
    }
    const tagBytes = new Uint8Array(b.tag.length);
    for (let i = 0; i < b.tag.length; i++) tagBytes[i] = b.tag.charCodeAt(i);
    const outs = [];
    for (const nal of nals) {
      const len = nal.length;
      HU8.fill(0, tp, tp + 64);
      HU8.set(tagBytes, tp);
      const uv = M._CMG_UpdatePlayer(tp) >>> 0;
      const hex = uv.toString(16).padStart(8, '0');
      const d = M._jsmalloc(len + host.length + 64);
      if (!d) throw new Error('ysp jsmalloc failed');
      try {
        HU8.fill(0, d, d + len + host.length + 64);
        HU8.set(nal, d);
        for (let i = 0; i < host.length; i++) HU8[d + len + i] = host.charCodeAt(i);
        for (let i = 0; i < hex.length; i++) {
          if ('0123456'.includes(hex[i])) {
            const fn = M['_CMG_jsdecLive' + (7 - i)];
            if (fn) fn(tp, d, len, host.length);
          }
        }
        let ret = M._CMG_jsdecLive8(tp, d, len, host.length);
        if (ret < 0 || ret > len) ret = len;
        let s = '';
        for (let i = 0; i < ret; i += 0x8000) {
          s += String.fromCharCode.apply(null, HU8.subarray(d + i, Math.min(d + ret, d + i + 0x8000)));
        }
        outs.push(btoa(s));
      } finally {
        M._jsfree(d);
      }
    }
    return JSON.stringify(outs);
  };
  return 'ok';
})()`

type yspLiveState struct {
	initMu    sync.Mutex
	opMu      sync.Mutex // decrypt batch serialization
	resolveMu sync.Mutex // stream resolve serialization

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

var cctvYSP yspLiveState

func (s *yspLiveState) bindApp(a *app) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.a = a
	s.closed = false
}

func openYSPLiveView(a *app) (cctvH5EView, error) {
	if a == nil || a.win == nil {
		return nil, errors.New("ysp live: window not ready")
	}
	opts := mygo.PageOptions{
		Untrusted: true,
		Session:   mygo.NewEphemeralSession(),
	}
	if rules, err := yspLivePageRules(); err == nil && rules != nil {
		opts.ContentRules = []*mygo.ContentRules{rules}
	}
	v, err := newWebView(a.win, mygo.WebViewOptions{
		URL:  yspLivePageURL,
		Page: opts,
	})
	if err != nil {
		return nil, fmt.Errorf("ysp live: %w", err)
	}
	v.Page().SetAudioMuted(true)
	return mygoCCTVH5EView{v: v}, nil
}

func (s *yspLiveState) touchLocked() {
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
		dur = yspLiveIdle
	}
	gen := s.gen
	s.idle = time.AfterFunc(dur, func() { s.expire(gen) })
}

func (s *yspLiveState) expire(gen int) {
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

func (s *yspLiveState) destroyIfIdle() {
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

func (s *yspLiveState) close() {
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

func (s *yspLiveState) beginCall() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("ysp live: closed")
	}
	s.busy++
	return nil
}

func (s *yspLiveState) endCall() {
	s.mu.Lock()
	s.busy--
	if !s.closed && s.v != nil {
		s.touchLocked()
	}
	s.mu.Unlock()
}

func (s *yspLiveState) ensurePage(ctx context.Context) (cctvH5EView, error) {
	s.initMu.Lock()
	defer s.initMu.Unlock()

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, errors.New("ysp live: closed")
	}
	v := s.v
	ready := s.ready
	a := s.a
	openFn := s.openView
	s.mu.Unlock()

	if v == nil {
		if openFn == nil {
			openFn = openYSPLiveView
		}
		created, err := openFn(a)
		if err != nil {
			return nil, err
		}
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			created.Destroy()
			return nil, errors.New("ysp live: closed")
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
		_, err := p.EvalContext(ctx, yspLiveInstall)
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
			return nil, errors.New("ysp live: could not install CMG helper")
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func (s *yspLiveState) decrypt(nals [][]byte) ([][]byte, error) {
	if len(nals) == 0 {
		return nil, nil
	}
	if err := s.beginCall(); err != nil {
		return nil, err
	}
	defer s.endCall()
	s.opMu.Lock()
	defer s.opMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	v, err := s.ensurePage(ctx)
	if err != nil {
		return nil, err
	}
	p := v.Page()

	var payload bytes.Buffer
	for _, n := range nals {
		var b [4]byte
		binary.LittleEndian.PutUint32(b[:], uint32(len(n)))
		payload.Write(b[:])
		payload.Write(n)
	}
	enc := base64.StdEncoding.EncodeToString(payload.Bytes())
	expr := fmt.Sprintf("(window.__yspCMGDec(%q))", enc)
	out, err := p.EvalContext(ctx, expr)
	if err != nil {
		s.mu.Lock()
		if s.v == v {
			s.ready = false
		}
		s.mu.Unlock()
		return nil, fmt.Errorf("ysp live decrypt: %w", err)
	}
	str, ok := out.(string)
	if !ok {
		return nil, errors.New("ysp live: unexpected decrypt output")
	}
	var arr []string
	if err := json.Unmarshal([]byte(str), &arr); err != nil {
		return nil, fmt.Errorf("ysp live: %w", err)
	}
	if len(arr) != len(nals) {
		return nil, errors.New("ysp live: wrong NAL count")
	}
	res := make([][]byte, len(arr))
	for i, b := range arr {
		dec, err := base64.StdEncoding.DecodeString(b)
		if err != nil {
			return nil, fmt.Errorf("ysp live: %w", err)
		}
		res[i] = dec
	}
	return res, nil
}

func (s *yspLiveState) resolveLines(ctx context.Context, pid, streamID string, defns []string) ([]yspResolvedLine, error) {
	if err := s.beginCall(); err != nil {
		return nil, err
	}
	defer s.endCall()
	s.resolveMu.Lock()
	defer s.resolveMu.Unlock()

	v, err := s.ensurePage(ctx)
	if err != nil {
		return nil, err
	}
	pidJSON, _ := json.Marshal(pid)
	sidJSON, _ := json.Marshal(streamID)
	defJSON, _ := json.Marshal(defns)
	expr := fmt.Sprintf("window.__yspResolveAll(%s, %s, %s)", string(pidJSON), string(sidJSON), string(defJSON))
	out, err := v.Page().EvalContext(ctx, expr)
	if err != nil {
		s.mu.Lock()
		if s.v == v {
			s.ready = false
		}
		s.mu.Unlock()
		return nil, fmt.Errorf("ysp live resolve: %w", err)
	}
	str, ok := out.(string)
	if !ok {
		return nil, errors.New("ysp live resolve: invalid result")
	}
	var payload struct {
		Lines []yspResolvedLine `json:"lines"`
		Error string            `json:"error"`
	}
	if err := json.Unmarshal([]byte(str), &payload); err != nil {
		return nil, fmt.Errorf("ysp live resolve: %w", err)
	}
	if len(payload.Lines) == 0 {
		if payload.Error != "" {
			return nil, errors.New(payload.Error)
		}
		return nil, errors.New("该频道暂无可用直播流")
	}
	return payload.Lines, nil
}
