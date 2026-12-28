package davsync

import (
	"errors"
	"net/http"
	"strconv"
	"sync"
	"time"
)

const (
	autoSettle = 30 * time.Second // from a change to its sync, so a burst makes one
	autoGap    = 5 * time.Minute  // between two syncs, as a playing video changes the history all along
	autoPoll   = 10 * time.Minute // between looks at what other devices changed
	autoMaxGap = time.Hour        // between tries while the server is out of reach
)

// ThrottledError is a server asking for fewer requests: 坚果云 answers 503
// past its 600 requests in half an hour, others 429.
type ThrottledError struct {
	Wait time.Duration // as Retry-After says, 0 when it does not
}

func (e *ThrottledError) Error() string {
	return "WebDAV 请求太频繁被限流了，稍后会自动再试"
}

func throttled(resp *http.Response, err error) error {
	if resp.StatusCode != http.StatusTooManyRequests && resp.StatusCode != http.StatusServiceUnavailable {
		return err
	}
	secs, _ := strconv.Atoi(resp.Header.Get("Retry-After"))
	return &ThrottledError{Wait: time.Duration(secs) * time.Second}
}

// Auto decides when to sync: soon after something changed, not again until a
// while later, and ever more rarely while it fails.
type Auto struct {
	run func() error

	mu      sync.Mutex
	on      bool
	timer   *time.Timer
	due     time.Time
	earlier time.Time // no sync before this
	fails   int
	busy    bool // the server asked to wait
}

// NewAuto calls run, off the caller's goroutine, whenever a sync is due.
func NewAuto(run func() error) *Auto { return &Auto{run: run} }

// SetOn starts or stops automatic sync. Starting syncs after delay.
func (a *Auto) SetOn(on bool, delay time.Duration) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.on = on
	a.fails, a.busy, a.earlier = 0, false, time.Time{}
	if a.timer != nil {
		a.timer.Stop()
		a.timer = nil
	}
	if on {
		a.scheduleLocked(delay)
	}
}

// Changed is something here having changed.
func (a *Auto) Changed() { a.soon(autoSettle) }

// Resumed is the app back in front of the user, who may be online again.
func (a *Auto) Resumed() {
	a.mu.Lock()
	if a.fails > 0 && !a.busy {
		a.fails, a.earlier = 0, time.Time{}
	}
	a.mu.Unlock()
	a.soon(time.Second)
}

func (a *Auto) soon(d time.Duration) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.on {
		a.scheduleLocked(d)
	}
}

// scheduleLocked has a sync in d, or when the gap after the last one is over;
// one due earlier stays.
func (a *Auto) scheduleLocked(d time.Duration) {
	due := time.Now().Add(d)
	if due.Before(a.earlier) {
		due = a.earlier
	}
	if a.timer != nil {
		if !a.due.After(due) {
			return
		}
		a.timer.Stop()
	}
	a.due = due
	var t *time.Timer
	t = time.AfterFunc(time.Until(due), func() {
		a.mu.Lock()
		if a.timer != t {
			a.mu.Unlock()
			return
		}
		a.timer = nil
		a.earlier = time.Now().Add(autoGap) // what changes during the sync waits
		a.mu.Unlock()
		a.ran(a.run())
	})
	a.timer = t
}

func (a *Auto) ran(err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.on {
		return
	}
	if err == nil {
		a.fails, a.busy = 0, false
		a.earlier = time.Now().Add(autoGap)
		a.scheduleLocked(autoPoll)
		return
	}
	wait := min(autoGap<<min(a.fails, 5), autoMaxGap)
	a.fails++
	var busy *ThrottledError
	if a.busy = errors.As(err, &busy); a.busy {
		wait = max(wait, busy.Wait, 10*time.Minute)
	}
	a.earlier = time.Now().Add(wait)
	if a.timer != nil {
		a.timer.Stop()
		a.timer = nil
	}
	a.scheduleLocked(0)
}
