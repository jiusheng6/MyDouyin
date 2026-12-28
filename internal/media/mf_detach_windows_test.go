//go:build windows

package media

import (
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/ui"
)

type fakeDetachableWindowsPlayer struct {
	detachCount  atomic.Int32
	closeStarted chan struct{}
	allowClose   chan struct{}
	closeCount   atomic.Int32
	syncClosed   atomic.Int32
}

func (f *fakeDetachableWindowsPlayer) Play()                         {}
func (f *fakeDetachableWindowsPlayer) Pause()                        {}
func (f *fakeDetachableWindowsPlayer) Ready() bool                   { return true }
func (f *fakeDetachableWindowsPlayer) Ended() bool                   { return false }
func (f *fakeDetachableWindowsPlayer) Buffering() bool               { return false }
func (f *fakeDetachableWindowsPlayer) Err() error                    { return nil }
func (f *fakeDetachableWindowsPlayer) Duration() time.Duration       { return 0 }
func (f *fakeDetachableWindowsPlayer) Position() time.Duration       { return 0 }
func (f *fakeDetachableWindowsPlayer) PictureCount() uint64          { return 1 }
func (f *fakeDetachableWindowsPlayer) Size() (int, int)              { return 1280, 720 }
func (f *fakeDetachableWindowsPlayer) Seek(time.Duration)            {}
func (f *fakeDetachableWindowsPlayer) SetLoop(bool) *ui.VideoPlayer  { return nil }
func (f *fakeDetachableWindowsPlayer) SetMuted(bool) *ui.VideoPlayer { return nil }
func (f *fakeDetachableWindowsPlayer) SetRate(float64) *ui.VideoPlayer {
	return nil
}
func (f *fakeDetachableWindowsPlayer) SetVolume(float64) *ui.VideoPlayer {
	return nil
}
func (f *fakeDetachableWindowsPlayer) Close() {
	f.syncClosed.Add(1)
}
func (f *fakeDetachableWindowsPlayer) Detach() func() {
	if f.detachCount.Add(1) > 1 {
		return nil
	}
	return func() {
		if f.closeCount.Add(1) == 1 {
			close(f.closeStarted)
		}
		<-f.allowClose
	}
}

// #1087: Live.Close must detach an engine-backed player immediately on the UI
// thread without waiting for slow Media Foundation shutdown, while
// ShutdownPlayback still drains the background close before exit.
func TestLiveCloseDetachesOffUIThreadAndDrainsOnShutdown1087(t *testing.T) {
	isolatePlayback(t)
	vp := &fakeDetachableWindowsPlayer{
		closeStarted: make(chan struct{}),
		allowClose:   make(chan struct{}),
	}
	l := &Live{
		vp:    vp,
		group: playback,
	}
	if !playback.add(l, func() { _ = l.Close() }) {
		t.Fatal("failed to register test Live in playbackGroup")
	}

	// Live.Close must return immediately even though release() blocks.
	start := time.Now()
	if err := l.Close(); err != nil {
		t.Fatalf("Live.Close: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 200*time.Millisecond {
		t.Fatalf("Live.Close blocked caller for %v", elapsed)
	}
	if vp.detachCount.Load() != 1 || vp.syncClosed.Load() != 0 {
		t.Fatalf("detach=%d syncClosed=%d, want 1/0", vp.detachCount.Load(), vp.syncClosed.Load())
	}

	select {
	case <-vp.closeStarted:
	case <-time.After(time.Second):
		t.Fatal("background release never started")
	}

	// ShutdownPlayback must wait while the detached close is still in flight.
	if ShutdownPlayback(25 * time.Millisecond) {
		t.Fatal("ShutdownPlayback returned before detached close finished")
	}
	close(vp.allowClose)
	if !ShutdownPlayback(2 * time.Second) {
		t.Fatal("ShutdownPlayback timed out after detached close unblocked")
	}
	if vp.closeCount.Load() != 1 {
		t.Fatalf("release called %d times, want 1", vp.closeCount.Load())
	}
}

// #1087: closeWindowsPlayerAsync detaches immediately and drains on ShutdownPlayback.
func TestCloseWindowsPlayerAsyncDrainsOnShutdown1087(t *testing.T) {
	isolatePlayback(t)
	vp := &fakeDetachableWindowsPlayer{
		closeStarted: make(chan struct{}),
		allowClose:   make(chan struct{}),
	}
	closeWindowsPlayerAsync(vp)
	if vp.detachCount.Load() != 1 || vp.syncClosed.Load() != 0 {
		t.Fatalf("detach=%d syncClosed=%d, want 1/0", vp.detachCount.Load(), vp.syncClosed.Load())
	}
	select {
	case <-vp.closeStarted:
	case <-time.After(time.Second):
		t.Fatal("async release never started")
	}
	if ShutdownPlayback(25 * time.Millisecond) {
		t.Fatal("ShutdownPlayback returned before async close finished")
	}
	close(vp.allowClose)
	if !ShutdownPlayback(2 * time.Second) {
		t.Fatal("ShutdownPlayback timed out after async close unblocked")
	}
}

func TestCloseWindowsPlayerAsyncStopsSourceReader(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		isolatePlayback(t)
		d := &sourceClip{closed: make(chan struct{}), block: make(chan struct{})}
		p, err := NewSourcePlayer(d)
		if err != nil {
			t.Fatal(err)
		}
		p.start(nil, -1)
		synctest.Wait() // Next is in flight.
		closeWindowsPlayerAsync(p)
		synctest.Wait()
		select {
		case <-p.stop:
		default:
			t.Error("replacement did not signal the Source Reader")
			p.Close()
		}
		select {
		case <-d.closed:
			t.Error("closed the decoder while Next was running")
		default:
		}
		close(d.block)
		synctest.Wait()
		select {
		case <-d.closed:
		default:
			t.Error("decoder was not closed after Next returned")
		}
	})
}
