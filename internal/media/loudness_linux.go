//go:build linux && !android && !mydouyin_web

package media

import "github.com/egoist/mygo/ui/video"

// SetLoudnessNorm turns loudness levelling on or off.
func (l *Live) SetLoudnessNorm(enabled bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed || l.vp == nil {
		return
	}
	l.normEnabled = enabled
	l.applyVolumeLocked()
}

// SetLoudnessMeta adopts the stream's loudness learnt after it opened.
func (l *Live) SetLoudnessMeta(meta LoudnessMeta) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed || l.vp == nil {
		return
	}
	l.meta = meta
	l.leveler.SetMeta(meta)
	l.applyVolumeLocked()
}

func (l *Live) applyVolumeLocked() {
	base := l.leveler.EffectiveVolume(min(l.userVol, 1), l.normEnabled)
	boost := max(1.0, min(MaxVolumeBoost, l.userVol))
	l.appliedVol = base * boost
	if l.muted {
		// Not SetMuted: MyGo takes a muted video for a moving background, and
		// holds it still out of sight or with animations off (#595, #1381).
		l.vp.SetVolume(0)
		return
	}
	if l.appliedVol > 1 {
		l.vp.SetVolume(1)
		video.SetVolumeBoost(l.vp, l.appliedVol)
		return
	}
	l.vp.SetVolume(l.appliedVol)
}
