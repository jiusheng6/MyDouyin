package media

import (
	"fmt"
	"time"
)

const (
	resumeWatchPause = 10 * time.Second // a pause this long is watched as it ends
	resumeWatchFor   = 2 * time.Second  // for this long after it ends
)

// resumeWatch tells app.log how a split stream's sound came back after a
// long pause: whether it played on with the picture, which a silent start
// then is the output device's (mygo closes it after 5 s with nothing
// playing, and a device waking from idle may drop what comes first), or
// stood, or was sought ahead, which is the sound's data coming late (#347).
type resumeWatch struct {
	pausedAt time.Time // when the pause began, zero while playing
	since    time.Time // when the watched resume began, zero for none
	paused   time.Duration
	playing  time.Duration // picture minus sound as the pause began
	v, a     time.Duration // the picture's and the sound's positions then
	seeks    int
	rate     float64
	changed  bool
	jumped   bool
}

// pause notes the stream paused at now, the picture then drift past the
// sound, unless it already was. The output plays out the 40 ms it mixed ahead
// after a pause, and is as late to start again: sound level with the picture
// reads 40 ms ahead of it while paused, which is no drift (#1829).
func (w *resumeWatch) pause(now time.Time, drift time.Duration) {
	if w.pausedAt.IsZero() {
		w.since = time.Time{}
		w.pausedAt = now
		w.playing = drift
	}
}

// resume notes the stream plays again at now, the picture at v and the
// sound at a, sought there as it resumed or not.
func (w *resumeWatch) resume(now time.Time, v, a time.Duration, rate float64, sought bool) {
	if !w.pausedAt.IsZero() && now.Sub(w.pausedAt) >= resumeWatchPause {
		*w = resumeWatch{since: now, paused: now.Sub(w.pausedAt), playing: w.playing, v: v, a: a, rate: rate}
		if sought {
			w.seeks = 1
		}
	}
	w.pausedAt = time.Time{}
}

// sought notes the sound was sought to the picture.
func (w *resumeWatch) sought() {
	if !w.since.IsZero() {
		w.seeks++
	}
}

// report returns the line for app.log once the watch is over, the picture
// at v and the sound at a, and "" before then or with no watch.
func (w *resumeWatch) report(now time.Time, v, a time.Duration) string {
	took := now.Sub(w.since)
	if w.since.IsZero() || took < resumeWatchFor {
		return ""
	}
	w.since = time.Time{}
	ms := func(d time.Duration) time.Duration { return d.Round(time.Millisecond) }
	return fmt.Sprintf("split: resumed after %v paused: in %v the picture moved %v and the sound %v, the sound sought %d times, target %.2fx, speed changed=%t, video seek=%t, picture minus sound %v playing before the pause, %v to %v since",
		w.paused.Round(time.Second), ms(took), ms(v-w.v), ms(a-w.a), w.seeks, w.rate, w.changed, w.jumped, ms(w.playing), ms(w.v-w.a), ms(v-a))
}
