package app

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"douyin/internal/media"

	"github.com/egoist/mygo"
)

// The official CCTV live streams (the VDN "cdrm" paths) carry H5E-encrypted
// H.264 slices. The official web player decrypts them in JavaScript with a
// WASM module; the app's system players cannot. Load the official page in an
// off-screen WebView, create one CNTVModule for the page as the official
// player does (each instance holds 16 MB of WASM memory, and its output does
// not depend on which stream fed it before), initialize it with the official
// media tag, and hand it only the NALs the media proxy pulls from each
// segment. The proxy does the TS/PES walk and rebuild
// (internal/media/h5e_live.go); this file only runs the official module's
// InitPlayer/UpdatePlayer/jsdecLive sequence.
const cctvH5EIdle = 45 * time.Second

var cctvPageRules = sync.OnceValues(func() (*mygo.ContentRules, error) {
	// The native player owns media playback; the hidden page only supplies
	// CNTVModule for H5E slice decryption.
	return mygo.CompileContentRules("mydouyin-cctv-h5e", `[
		{"trigger":{"url-filter":".*","resource-type":["media"]},"action":{"type":"block"}},
		{"trigger":{"url-filter":"\\.ts$"},"action":{"type":"block"}},
		{"trigger":{"url-filter":"\\.ts[?#]"},"action":{"type":"block"}}
	]`)
})

const cctvH5EStopPageMedia = `(() => {
  try {
    document.querySelectorAll('video, audio').forEach((v) => {
      v.muted = true;
      try { v.pause(); } catch (e) {}
      try { v.removeAttribute('src'); v.srcObject = null; v.load(); } catch (e) {}
    });
  } catch (e) {}
  return 'ok';
})()`

type cctvH5EPage interface {
	EvalContext(context.Context, string) (any, error)
}

type cctvH5EView interface {
	Page() cctvH5EPage
	Destroy()
}

type mygoCCTVH5EView struct {
	v *mygo.WebView
}

func (w mygoCCTVH5EView) Page() cctvH5EPage      { return w.v.Page() }
func (w mygoCCTVH5EView) Destroy()               { w.v.Destroy() }
func (w mygoCCTVH5EView) LoadURL(u string) error { return w.v.Page().LoadURL(u) }

type cctvH5EState struct {
	opMu sync.Mutex

	mu        sync.Mutex
	a         *app
	v         cctvH5EView
	installed bool
	ready     bool
	busy      int
	idle      *time.Timer
	gen       int
	closed    bool
	idleDur   time.Duration
	openView  func(*app) (cctvH5EView, error)
}

var cctvH5E cctvH5EState

func (a *app) installCCTVH5E() {
	cctvH5E.mu.Lock()
	defer cctvH5E.mu.Unlock()
	cctvH5E.a = a
	cctvH5E.closed = false
	if !cctvH5E.installed {
		cctvH5E.installed = true
		media.SetH5EDecryptNals(cctvH5E.decrypt)
	}
}

func openCCTVH5EView(a *app) (cctvH5EView, error) {
	if a == nil || a.win == nil {
		return nil, errors.New("cctv h5e: window not ready")
	}
	opts := mygo.PageOptions{
		Untrusted: true,
		Session:   mygo.NewEphemeralSession(),
	}
	if rules, err := cctvPageRules(); err == nil && rules != nil {
		opts.ContentRules = []*mygo.ContentRules{rules}
	}
	v, err := newWebView(a.win, mygo.WebViewOptions{
		URL:  "https://tv.cctv.com/live/cctv13/",
		Page: opts,
	})
	if err != nil {
		return nil, fmt.Errorf("cctv h5e: %w", err)
	}
	v.Page().SetAudioMuted(true)
	return mygoCCTVH5EView{v: v}, nil
}

func (s *cctvH5EState) touchLocked() {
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
		dur = cctvH5EIdle
	}
	gen := s.gen
	s.idle = time.AfterFunc(dur, func() {
		s.expire(gen)
	})
}

func (s *cctvH5EState) expire(gen int) {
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

func (s *cctvH5EState) destroyIfIdle() {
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

func (s *cctvH5EState) close() {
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

func (s *cctvH5EState) decrypt(nals [][]byte) ([][]byte, error) {
	if len(nals) == 0 {
		return nil, nil
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, errors.New("cctv h5e: closed")
	}
	s.busy++
	s.gen++
	if s.idle != nil {
		s.idle.Stop()
		s.idle = nil
	}
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		s.busy--
		if !s.closed && s.v != nil {
			s.touchLocked()
		}
		s.mu.Unlock()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	v, p, err := s.ensurePage(ctx)
	if err != nil {
		return nil, err
	}

	expr := fmt.Sprintf("(async () => await window.__h5eDec(%q))()", media.H5EPayload(nals))
	out, err := p.EvalContext(ctx, expr)
	if err != nil {
		// A reload of the hidden page drops the helper and its module; let the
		// next call install it again.
		s.mu.Lock()
		if s.v == v {
			s.ready = false
		}
		s.mu.Unlock()
		return nil, fmt.Errorf("cctv h5e: %w", err)
	}
	str, ok := out.(string)
	if !ok {
		return nil, errors.New("cctv h5e: unexpected decryptor output")
	}
	return media.ParseH5EReply([]byte(str), len(nals))
}

func (s *cctvH5EState) ensurePage(ctx context.Context) (cctvH5EView, cctvH5EPage, error) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, nil, errors.New("cctv h5e: closed")
	}
	v := s.v
	ready := s.ready
	a := s.a
	openFn := s.openView
	s.mu.Unlock()

	if v == nil {
		if openFn == nil {
			openFn = openCCTVH5EView
		}
		created, err := openFn(a)
		if err != nil {
			return nil, nil, err
		}
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			created.Destroy()
			return nil, nil, errors.New("cctv h5e: closed")
		}
		s.v = created
		s.ready = false
		v = created
		ready = false
		s.mu.Unlock()
	}

	p := v.Page()
	if ready {
		return v, p, nil
	}
	// The page may still be navigating when the first segment arrives; retry
	// until its scripts have defined CNTVModule and our helper is installed.
	deadline := time.Now().Add(25 * time.Second)
	for {
		if _, err := p.EvalContext(ctx, media.H5EInstall); err == nil {
			// Stop the page's own playback; our private modules only need the
			// loader globals. Best effort, never fatal.
			_, _ = p.EvalContext(ctx, cctvH5EStopPageMedia)
			s.mu.Lock()
			if s.v == v {
				s.ready = true
			}
			s.mu.Unlock()
			return v, p, nil
		}
		if time.Now().After(deadline) {
			return nil, nil, errors.New("cctv h5e: could not install decryptor")
		}
		select {
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}
