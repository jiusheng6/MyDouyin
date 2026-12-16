//go:build windows || (darwin && !ios) || (linux && !android && !mydouyin_web)

package media

import (
	"context"
	"errors"
	"sync"
	"time"
)

// Keep the two counters consistent even while a player is closing during
// another open. Nothing in this lock calls libmpv or touches a UI object.
var mpvSessions struct {
	sync.Mutex
	nextID          uint64
	active, closing int
}

// MPVSessionCounts includes opening players, audio and video. Closing
// players are a subset of active until the native context is destroyed.
func MPVSessionCounts() (active, closing int) {
	mpvSessions.Lock()
	defer mpvSessions.Unlock()
	return mpvSessions.active, mpvSessions.closing
}

const mpvSlowClose = 5 * time.Second

type mpvLifetime struct {
	id      uint64
	started time.Time
	// Guarded by mpvSessions. The timer never holds a player or a frame.
	closingAt time.Time
	watch     *time.Timer
	finished  bool
}

func newMPVLifetime() *mpvLifetime {
	mpvSessions.Lock()
	defer mpvSessions.Unlock()
	mpvSessions.nextID++
	mpvSessions.active++
	return &mpvLifetime{id: mpvSessions.nextID, started: time.Now()}
}

// Either the caller or a decoder error can initiate teardown. The first
// one starts the watchdog, including time spent in a blocked native call.
func (l *mpvLifetime) beginClose() {
	if l == nil {
		return
	}
	mpvSessions.Lock()
	defer mpvSessions.Unlock()
	if l.finished || l.watch != nil {
		return
	}
	l.closingAt = time.Now()
	mpvSessions.closing++
	l.watch = time.AfterFunc(mpvSlowClose, func() {
		mpvSessions.Lock()
		pending := !l.finished
		mpvSessions.Unlock()
		if pending {
			mpvDiagf("session=%d release_pending elapsed_ms=%d", l.id, time.Since(l.closingAt).Milliseconds())
		}
	})
}

func (l *mpvLifetime) finish(err error) {
	mpvSessions.Lock()
	var delay time.Duration
	if l.watch != nil {
		l.watch.Stop()
		l.watch = nil
		mpvSessions.closing--
		delay = time.Since(l.closingAt)
	}
	l.finished = true
	mpvSessions.active--
	active, closing := mpvSessions.active, mpvSessions.closing
	mpvSessions.Unlock()
	mpvDiagf("session=%d released elapsed_ms=%d failed=%t active=%d closing=%d",
		l.id, delay.Milliseconds(), err != nil && !errors.Is(err, context.Canceled), active, closing)
}
