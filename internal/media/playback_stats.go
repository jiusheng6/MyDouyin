//go:build windows || (darwin && !ios) || (linux && !android && !mydouyin_web)

package media

import (
	"runtime"
	"time"
)

// PlaybackStats describes the active player and its own route. A zero rate on
// a full buffer is normal. Missing metrics are distinct from measured zeros.
type PlaybackStats struct {
	Engine, Codec string
	// Decoder is libmpv's hwdec-current: "no" for software, a backend
	// name for hardware, or empty when the decoder has not reported it.
	Decoder       string
	Width, Height int
	BytesPerSec   float64
	SpeedKnown    bool
	Buffered      time.Duration
	BufferKnown   bool
	Dropped       int64
	DropsKnown    bool
}

// ReadPlaybackStats never calls the decoder or the network on the UI thread.
func ReadPlaybackStats(l *Live) (out PlaybackStats) {
	if l == nil {
		return
	}
	if p := l.MPVPlayer(); p != nil {
		p.fillStats(&out)
	} else {
		switch runtime.GOOS {
		case "windows":
			out.Engine = "Media Foundation"
		case "darwin":
			out.Engine = "AVPlayer"
		case "linux":
			out.Engine = "GStreamer"
		}
	}
	if r := l.loopbackRoute(); r != nil && r.speed != nil {
		out.BytesPerSec, out.SpeedKnown = r.speed.rate(time.Now())
	}
	return
}

// DelayBuffering reports whether the live stream is still accumulating its
// configured playback delay buffer behind the live edge.
func (l *Live) DelayBuffering() bool {
	if l == nil {
		return false
	}
	return l.loopbackRoute().delayBuffering()
}
