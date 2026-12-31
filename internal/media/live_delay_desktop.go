//go:build (darwin && !ios) || windows || (linux && !android && !mydouyin_web)

package media

import "time"

// DelayBuffering reports whether the live stream is still accumulating its
// configured playback delay buffer behind the live edge.
func (l *Live) DelayBuffering() bool {
	if l == nil {
		return false
	}
	return l.loopbackRoute().delayBuffering()
}

// Window is what a broadcast with SABRSource.DVR can be sought in, on the
// clock Position keeps; both 0 for any other stream.
func (l *Live) Window() (start, end time.Duration) {
	if r := l.loopbackRoute(); r.rewinds() {
		return r.sabr.dvrWindow()
	}
	return 0, 0
}

func (r *proxyRoute) rewinds() bool {
	return r != nil && r.sabr != nil && r.sabr.src.DVR > 0
}
