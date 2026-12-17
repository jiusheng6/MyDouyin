package aisub

import (
	"context"
	"log"
	"time"

	"douyin/internal/media"
)

// Open audio during CUDA startup, using the same sequential reader
// for the rest of the session. In particular, never reopen a live FLV tap.
type liveFirstRead struct {
	subtitleAudio
	pcm      media.SubtitlePCM
	err      error
	consumed bool
}

type liveTimeline interface{ ResetLiveTimeline() }

func (r *liveFirstRead) ResetLiveTimeline() {
	r.consumed, r.pcm = true, media.SubtitlePCM{}
	if a, ok := r.subtitleAudio.(liveTimeline); ok {
		a.ResetLiveTimeline()
	}
}

func (r *liveSpeechAudio) ResetLiveTimeline() {
	r.pending = nil
	if a, ok := r.subtitleAudio.(liveTimeline); ok {
		a.ResetLiveTimeline()
	}
}

func (r *liveFirstRead) Read(ctx context.Context, at, length time.Duration) (media.SubtitlePCM, error) {
	if !r.consumed {
		r.consumed = true
		pcm := r.pcm
		r.pcm = media.SubtitlePCM{}
		return pcm, r.err
	}
	return r.subtitleAudio.Read(ctx, at, length)
}

func (s *subtitleSession) startLiveSpeech(audio subtitleAudio, length time.Duration, src StreamSource, acquire func(context.Context) (func(), error)) (subtitleAudio, time.Duration, func(), error) {
	type initResult struct {
		release func()
		err     error
	}
	began := time.Now()
	ready := make(chan initResult, 1)
	ctx, cancel := context.WithCancel(s.ctx)
	defer cancel()
	go func() {
		release, err := acquire(s.ctx)
		if err == nil {
			log.Printf("aisub: live speech ready in %s", time.Since(began).Round(time.Millisecond))
			s.preparing("语音识别已就绪，正在读取直播音频…")
		}
		ready <- initResult{release, err}
		if err != nil {
			cancel()
		}
	}()
	// A player that hasn't produced its first PTS yet may jump from zero to
	// e.g. 28s. Don't anchor the HLS timeline to the zero placeholder.
	clock := func() time.Duration { s.mu.Lock(); defer s.mu.Unlock(); return s.at }
	r, _ := audio.(*liveSpeechAudio)
	if r != nil {
		r.playhead = clock
	}
	at := clock()
	deadline := time.Now().Add(2 * time.Second)
	for src.Media != nil && at == 0 && time.Now().Before(deadline) && sleepContext(ctx, 25*time.Millisecond) {
		at = clock()
	}
	budget := liveReadTimeout
	if d, ok := src.Media.(interface{ DelayBuffering() bool }); ok && d.DelayBuffering() {
		budget += media.MaxLiveDelay
	}
	read := func(at time.Duration) (media.SubtitlePCM, error) {
		pre, stop := context.WithTimeout(ctx, budget)
		defer stop()
		return audio.Read(pre, at, length)
	}
	pcm, readErr := read(at)
	if readErr == nil {
		log.Printf("aisub: live first PCM in %s window=%.2f..%.2f at=%.2f", time.Since(began).Round(time.Millisecond), pcm.Start.Seconds(), pcm.End.Seconds(), clock().Seconds())
	}
	// While CUDA is loading keep one relevant window ready. It is much
	// cheaper to advance through buffered PCM than to start another HTTP
	// playlist fetch right when the model becomes available.
	var tick <-chan time.Time
	if r != nil {
		if _, hls := r.subtitleAudio.(*liveAheadAudio); hls {
			timer := time.NewTicker(aheadStep)
			defer timer.Stop()
			tick = timer.C
		}
	}
	var result initResult
loading:
	for {
		select {
		case result = <-ready:
			break loading
		case <-tick:
			now := clock()
			if readErr == nil && now >= pcm.End && pcm.End > at {
				at = pcm.End
				if now-at > 2*length {
					r.ResetLiveTimeline()
					at = now
				}
				pcm, readErr = read(at)
			}
		}
	}
	if result.err != nil {
		return nil, at, nil, result.err
	}
	now := clock()
	if readErr == nil && now > pcm.End+6*time.Second {
		// A long stall or a timeline jump. Resume near the new live edge.
		if a, ok := audio.(liveTimeline); ok {
			a.ResetLiveTimeline()
		}
		return audio, now, result.release, nil
	}
	// A short first utterance can already be over by the time the first
	// HLS segment arrives. Do not tear down an aligned decoder and fetch
	// the same playlist again. Skip expired audio on the existing cursor.
	if tick != nil && readErr == nil && pcm.End > at && now-pcm.End > liveCatchupLimit {
		return audio, pcm.End, result.release, nil
	}
	return &liveFirstRead{subtitleAudio: audio, pcm: pcm, err: readErr}, at, result.release, nil
}

const liveCatchupLimit = 1200 * time.Millisecond

// Cold translation can finish just after a short phrase disappears. Let the
// latest missed phrase use an empty gap, never cover a newer source caption.
type liveCatchup struct {
	cue   Cue
	until time.Time
}

func (c *liveCatchup) offer(cue Cue, at, displayedThrough time.Duration, now time.Time) {
	if cue.Translated == "" || at < cue.End || at-cue.End > liveCatchupLimit || cue.End <= displayedThrough || cue.End <= c.cue.End {
		return
	}
	// A batch can finish in a burst after loading. Give the first visible
	// catch-up line time to be read. An on-time cue still wins immediately.
	if c.cue.End > 0 && c.cue.End <= displayedThrough && now.Before(c.until.Add(-700*time.Millisecond)) {
		return
	}
	c.cue, c.until = cue, now.Add(1600*time.Millisecond)
}

func (c *liveCatchup) active(at time.Duration, current Cue, ok bool, now time.Time) (Cue, bool) {
	if c.cue.Translated == "" {
		return current, ok
	}
	if !now.Before(c.until) || at < c.cue.End || at-c.cue.End > liveCatchupLimit+1600*time.Millisecond || (ok && current.Start > c.cue.Start) {
		*c = liveCatchup{}
		return current, ok
	}
	if ok && current.Start == c.cue.Start && current.Translated != "" {
		return current, true
	}
	return c.cue, true
}
