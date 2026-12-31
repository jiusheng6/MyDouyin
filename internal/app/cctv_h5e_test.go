package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/media"
)

type fakeCCTVH5EPage struct {
	evalFn func(context.Context, string) (any, error)
}

func (p *fakeCCTVH5EPage) EvalContext(ctx context.Context, script string) (any, error) {
	return p.evalFn(ctx, script)
}

type fakeCCTVH5EView struct {
	page      *fakeCCTVH5EPage
	destroyed atomic.Int32
}

func (v *fakeCCTVH5EView) Page() cctvH5EPage { return v.page }
func (v *fakeCCTVH5EView) Destroy()          { v.destroyed.Add(1) }

func TestCCTVH5EIdleDestroyAndReopen(t *testing.T) {
	t.Parallel()

	var (
		mu       sync.Mutex
		views    []*fakeCCTVH5EView
		stopped  atomic.Int32
		trims    atomic.Int32
		trimDone = make(chan struct{}, 4)
	)
	a := &app{
		heapTrimFn: func() {
			trims.Add(1)
			select {
			case trimDone <- struct{}{}:
			default:
			}
		},
	}

	s := &cctvH5EState{
		a:       a,
		idleDur: 30 * time.Millisecond,
		openView: func(*app) (cctvH5EView, error) {
			v := &fakeCCTVH5EView{
				page: &fakeCCTVH5EPage{
					evalFn: func(_ context.Context, script string) (any, error) {
						switch {
						case script == media.H5EInstall:
							return "ok", nil
						case script == cctvH5EStopPageMedia:
							stopped.Add(1)
							return "ok", nil
						case strings.HasPrefix(script, "(async () => await window.__h5eDec("):
							out, _ := json.Marshal([]string{base64.StdEncoding.EncodeToString([]byte("plain"))})
							return string(out), nil
						default:
							return "ok", nil
						}
					},
				},
			}
			mu.Lock()
			views = append(views, v)
			mu.Unlock()
			return v, nil
		},
	}
	defer s.close()

	got, err := s.decrypt([][]byte{[]byte("cipher")})
	if err != nil {
		t.Fatalf("first decrypt failed: %v", err)
	}
	if len(got) != 1 || string(got[0]) != "plain" {
		t.Fatalf("first decrypt = %q, want plain", got)
	}
	if stopped.Load() != 1 {
		t.Fatalf("stop page media count = %d, want 1", stopped.Load())
	}

	// Wait for idle expiry to destroy the offscreen WebView and trim the heap.
	select {
	case <-trimDone:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for idle expiry heap trim")
	}

	mu.Lock()
	first := views[0]
	mu.Unlock()
	if first.destroyed.Load() != 1 {
		t.Fatalf("first view destroyed = %d, want 1", first.destroyed.Load())
	}

	// A later decrypt must transparently recreate the WebView.
	got, err = s.decrypt([][]byte{[]byte("cipher2")})
	if err != nil {
		t.Fatalf("second decrypt after idle destroy failed: %v", err)
	}
	if len(got) != 1 || string(got[0]) != "plain" {
		t.Fatalf("second decrypt = %q, want plain", got)
	}
	mu.Lock()
	count := len(views)
	mu.Unlock()
	if count != 2 {
		t.Fatalf("opened view count = %d, want 2", count)
	}
}

func TestCCTVH5EDestroyIfIdleGuardsBusy(t *testing.T) {
	t.Parallel()

	entered := make(chan struct{})
	release := make(chan struct{})
	var view *fakeCCTVH5EView

	s := &cctvH5EState{
		idleDur: time.Hour,
		openView: func(*app) (cctvH5EView, error) {
			view = &fakeCCTVH5EView{
				page: &fakeCCTVH5EPage{
					evalFn: func(_ context.Context, script string) (any, error) {
						if strings.HasPrefix(script, "(async () => await window.__h5eDec(") {
							close(entered)
							<-release
							out, _ := json.Marshal([]string{base64.StdEncoding.EncodeToString([]byte("ok"))})
							return string(out), nil
						}
						return "ok", nil
					},
				},
			}
			return view, nil
		},
	}
	defer s.close()

	done := make(chan error, 1)
	go func() {
		_, err := s.decrypt([][]byte{[]byte("x")})
		done <- err
	}()

	<-entered
	s.destroyIfIdle()
	if view.destroyed.Load() != 0 {
		t.Fatal("destroyIfIdle destroyed an active view while decrypt was in flight")
	}

	close(release)
	if err := <-done; err != nil {
		t.Fatalf("decrypt failed: %v", err)
	}

	s.destroyIfIdle()
	if view.destroyed.Load() != 1 {
		t.Fatalf("destroyIfIdle did not destroy idle view: destroyed=%d", view.destroyed.Load())
	}
}

func TestCCTVH5ECloseDestroysAndBlocksNewViews(t *testing.T) {
	t.Parallel()

	var opens atomic.Int32
	var view *fakeCCTVH5EView
	s := &cctvH5EState{
		idleDur: time.Hour,
		openView: func(*app) (cctvH5EView, error) {
			opens.Add(1)
			view = &fakeCCTVH5EView{
				page: &fakeCCTVH5EPage{
					evalFn: func(_ context.Context, script string) (any, error) {
						if strings.HasPrefix(script, "(async () => await window.__h5eDec(") {
							out, _ := json.Marshal([]string{base64.StdEncoding.EncodeToString([]byte("ok"))})
							return string(out), nil
						}
						return "ok", nil
					},
				},
			}
			return view, nil
		},
	}

	if _, err := s.decrypt([][]byte{[]byte("x")}); err != nil {
		t.Fatalf("decrypt failed: %v", err)
	}
	s.close()
	if view.destroyed.Load() != 1 {
		t.Fatalf("close destroyed count = %d, want 1", view.destroyed.Load())
	}
	if _, err := s.decrypt([][]byte{[]byte("y")}); err == nil {
		t.Fatal("decrypt after close succeeded, want error")
	}
	if opens.Load() != 1 {
		t.Fatalf("opens after close = %d, want 1", opens.Load())
	}
}
