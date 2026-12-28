//go:build windows || (darwin && !ios) || (linux && !android && !mydouyin_web)

package media

import (
	"image"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"
)

// New streams read the preference once. Players already in use keep their
// own decoder and proxy until closed.
var mpvDisabled atomic.Bool
var mpvSoftwareOnly atomic.Bool

// MPVSupported describes the client ABI, independent of whether the sidecar is installed.
const MPVSupported = runtime.GOOS == "windows" && (runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64")

func SetMPVEnabled(enabled bool) { mpvDisabled.Store(!enabled) }
func MPVEnabled() bool           { return !mpvDisabled.Load() && MPVAvailable() }

func SetMPVSoftwareOnly(enabled bool) { mpvSoftwareOnly.Store(enabled) }
func MPVSoftwareOnly() bool           { return mpvSoftwareOnly.Load() }

type mpvControls struct {
	paused, muted, loop bool
	volume, speed       float64
	seek, start, end    time.Duration
	seekID              uint64
}

type mpvStatus struct {
	pos, duration           time.Duration
	demuxStart              time.Duration
	demuxStartKnown         bool
	width, height           int
	codec, decoder          string
	buffered                time.Duration
	bufferKnown             bool
	voDrops, decoderDrops   int64
	voKnown, decoderKnown   bool
	pictures                uint64
	ready, buffering, ended bool
	err                     error
}

// MPVPlayer presents libmpv video in the same scene as the app's controls.
// Only the worker calls libmpv. UI input coalesces into the latest requested
// controls, so closing or seeking never waits on the network or decoder.
type MPVPlayer struct {
	softwareOnly bool // immutable, captured at open rather than read at display time
	life         *mpvLifetime
	mu           sync.Mutex
	want         mpvControls
	status       mpvStatus
	seekUntil    time.Time
	closed       bool
	wake         chan struct{}
	done         chan struct{}
	// The worker owns its render buffer. At most one frame waits for the
	// UI, which keeps the presented frame until the next Bitmap.Update.
	next, spare *image.RGBA
	front       *image.RGBA
	bitmap      *ui.Bitmap
}

func (p *MPVPlayer) state() mpvStatus {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.status
}

// fillStats only reads the snapshot published by the playback worker.
func (p *MPVPlayer) fillStats(out *PlaybackStats) {
	s := p.state()
	out.Engine, out.Codec, out.Decoder = "libmpv", s.codec, s.decoder
	out.Width, out.Height = s.width, s.height
	out.Buffered, out.BufferKnown = s.buffered, s.bufferKnown
	// mpv counts frames discarded by its video output separately from
	// those skipped by the decoder. A mistimed frame can still be shown.
	out.Dropped = s.voDrops + s.decoderDrops
	out.DropsKnown = s.voKnown || s.decoderKnown
}

func (p *MPVPlayer) change(fn func(*mpvControls)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return
	}
	old := p.want
	fn(&p.want)
	if old != p.want {
		select {
		case p.wake <- struct{}{}:
		default:
		}
	}
}

func (p *MPVPlayer) Play()  { p.change(func(c *mpvControls) { c.paused = false }) }
func (p *MPVPlayer) Pause() { p.change(func(c *mpvControls) { c.paused = true }) }
func (p *MPVPlayer) Seek(at time.Duration) {
	p.change(func(c *mpvControls) {
		c.seek = max(0, at)
		c.seekID++
		p.status.ended = false
		p.seekUntil = time.Now().Add(1500 * time.Millisecond)
	})
}
func (p *MPVPlayer) SetMuted(v bool) *ui.VideoPlayer {
	p.change(func(c *mpvControls) { c.muted = v })
	return nil
}
func (p *MPVPlayer) SetVolume(v float64) *ui.VideoPlayer {
	if !math.IsNaN(v) {
		p.change(func(c *mpvControls) { c.volume = max(0, min(v, MaxVolumeBoost)) })
	}
	return nil
}
func (p *MPVPlayer) SetRate(v float64) *ui.VideoPlayer {
	if v > 0 && !math.IsInf(v, 0) {
		p.change(func(c *mpvControls) { c.speed = v })
	}
	return nil
}
func (p *MPVPlayer) SetLoop(v bool) *ui.VideoPlayer {
	p.change(func(c *mpvControls) { c.loop = v; c.start, c.end = 0, 0 })
	return nil
}
func (p *MPVPlayer) SetLoopRange(start, end time.Duration) {
	start = max(0, start)
	if d := p.Duration(); d > 0 {
		if start >= d {
			start = 0
		}
		if end <= start || end > d {
			end = d
		}
		if start == 0 && end == d {
			end = 0
		}
	}
	p.change(func(c *mpvControls) { c.loop = true; c.start = start; c.end = end })
}

func (p *MPVPlayer) Muted() bool { p.mu.Lock(); defer p.mu.Unlock(); return p.want.muted }
func (p *MPVPlayer) Playing() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return !p.closed && !p.want.paused && !p.status.ended && p.status.err == nil
}
func (p *MPVPlayer) Position() time.Duration { return p.state().pos }
func (p *MPVPlayer) Duration() time.Duration { return p.state().duration }
func (p *MPVPlayer) Decoder() string         { return p.state().decoder }
func (p *MPVPlayer) SoftwareOnly() bool      { return p.softwareOnly }
func (p *MPVPlayer) PictureCount() uint64    { return p.state().pictures }
func (p *MPVPlayer) Ready() bool             { return p.state().ready }
func (p *MPVPlayer) Buffering() bool         { return p.state().buffering }
func (p *MPVPlayer) Ended() bool             { return p.state().ended }
func (p *MPVPlayer) Err() error              { return p.state().err }
func (p *MPVPlayer) Size() (int, int)        { s := p.state(); return s.width, s.height }

func (p *MPVPlayer) Close() {
	p.closeWithError(nil)
}

func (p *MPVPlayer) isClosed() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.closed
}

func (p *MPVPlayer) closeWithError(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.closed {
		p.closed = true
		p.status.ready, p.status.decoder = false, ""
		if err != nil {
			p.status.err = err
		}
		// Drop references without mutating a bitmap in a UI scene.
		p.next, p.spare, p.front, p.bitmap = nil, nil, nil, nil
		p.life.beginClose()
		if p.wake != nil {
			close(p.wake)
		}
	}
}

// CurrentImage is borrowed on the UI thread, as for SourcePlayer.
func (p *MPVPlayer) CurrentImage() *image.RGBA {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.front
}

func (p *MPVPlayer) Draw(c *ui.Context) ui.Element {
	p.mu.Lock()
	frame, bitmap := p.next, p.bitmap
	p.next = nil
	moving := !p.closed && !p.status.ended && p.status.err == nil && (!p.want.paused || !p.status.ready || time.Now().Before(p.seekUntil))
	p.mu.Unlock()
	if frame != nil {
		if bitmap == nil {
			bitmap = ui.NewBitmap(frame)
		} else {
			bitmap.Update(frame)
		}
		p.mu.Lock()
		if p.closed {
			p.mu.Unlock()
			return ui.Box(c)
		}
		p.spare, p.front, p.bitmap = p.front, frame, bitmap
		p.mu.Unlock()
	}
	if moving {
		c.After(time.Second / 60)
	}
	if bitmap == nil {
		return ui.Box(c)
	}
	return ui.Image(c, bitmap)
}
