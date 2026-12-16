package media

import (
	"context"
	"sync"
	"time"
)

// Only an embedded YouTube VOD route has this state. One speculative batch
// can overlap mux delivery and decoding. It uses the same fetch lock, session
// and bounded segment cache as foreground playback, never a second session.
type sabrReadAhead struct {
	mu         sync.Mutex
	generation uint64
	resume     int
	active     int
	claimed    bool
	cancel     context.CancelFunc
}

func (p *sabrPlan) enableReadAhead(resume time.Duration) {
	a := &sabrReadAhead{}
	if resume > 0 && resume < p.src.Duration {
		a.resume = p.video.segIndexAtMs(resume.Milliseconds())
	}
	p.ahead = a
}

// beginSegment invalidates old completions after a seek. A request for
// the predicted segment joins its download through getSegment.
func (p *sabrPlan) beginSegment(num int) uint64 {
	a := p.ahead
	if a == nil {
		return 0
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.generation++
	if a.active == num {
		a.claimed = true
	} else if a.cancel != nil && !a.claimed && a.active != num+1 {
		a.cancel()
	}
	return a.generation
}

func (p *sabrPlan) readAhead(request uint64, num int) {
	a := p.ahead
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if request != a.generation {
		return
	}
	next := num + 1
	// Probing the first fragment for headers should not cause another
	// fetch at the beginning of a long video when resuming near its end.
	if num == 1 && a.resume > 1 {
		next = a.resume
	}
	a.resume = 0
	a.startLocked(p, next)
}

// A scrub supersedes any prediction, even if the decoder has enough cached
// data to avoid requesting a new segment right away. Do not start downloads
// for every position traversed while dragging the slider.
func (p *sabrPlan) prepareSeek(at time.Duration) {
	a := p.ahead
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.generation++
	a.resume = 0
	// Once libavformat is already reading this segment it will retry a
	// cancelled upstream read. Let the shared transfer finish just once.
	if a.cancel != nil && !a.claimed && a.active != p.video.segIndexAtMs(at.Milliseconds()) {
		a.cancel()
	}
}

func (a *sabrReadAhead) startLocked(p *sabrPlan, num int) {
	if num > p.video.numSegs || a.cancel != nil || p.life.Err() != nil {
		return
	}
	if _, ok := p.video.getSeg(num); ok || !p.fetchMu.TryLock() {
		return
	}
	if _, ok := p.video.getSeg(num); ok || time.Now().Before(p.nextBackoffUntil) {
		p.unlockFetch()
		return
	}
	ctx, cancel := context.WithCancel(p.life)
	a.active, a.cancel, a.claimed = num, cancel, false
	go func() {
		// A speculative error never stops playback. A foreground miss will
		// follow the normal request path with the latest server state.
		_ = p.fetchSegmentLocked(ctx, p.video, num)
		cancel()
		a.mu.Lock()
		a.active, a.cancel = 0, nil
		p.unlockFetch()
		a.mu.Unlock()
	}()
}
