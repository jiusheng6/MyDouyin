package aisub

import (
	"context"
	"io"
	"time"

	"douyin/internal/media"
)

// Keep the HLS decoder fetching the next phrase while Whisper processes the
// current one. There is one reader per playlist, never a second live stream.
// The ~3s buffer is a ceiling, not a startup threshold.
const aheadStep = 200 * time.Millisecond

type aheadBlock struct {
	pcm media.SubtitlePCM
	err error
}

type liveAheadAudio struct {
	subtitleAudio
	parent  context.Context
	stop    context.CancelFunc
	done    chan struct{}
	blocks  chan aheadBlock
	next    time.Duration
	tail    []int16
	tailErr error
}

func prefetchLiveHLS(ctx context.Context, audio subtitleAudio) subtitleAudio {
	if h, ok := audio.(interface{ LiveHLS() bool }); ok && h.LiveHLS() {
		return &liveAheadAudio{subtitleAudio: audio, parent: ctx}
	}
	return audio
}

func (a *liveAheadAudio) begin(at time.Duration) {
	ctx, cancel := context.WithCancel(a.parent)
	q := make(chan aheadBlock, 14)
	done := make(chan struct{})
	a.next, a.stop, a.done, a.blocks = at, cancel, done, q
	go func() {
		defer close(done)
		defer close(q)
		for ctx.Err() == nil {
			pcm, err := a.subtitleAudio.Read(ctx, at, aheadStep)
			if err == nil && len(pcm.Samples) == 0 {
				err = io.EOF
			}
			select {
			case q <- aheadBlock{pcm, err}:
			case <-ctx.Done():
				return
			}
			if err != nil {
				return
			}
			at = pcm.End
		}
	}()
}

// All operations on the underlying decoder, including timeline resets, are
// serialized. Cancellation also releases a blocked playlist refresh.
func (a *liveAheadAudio) discard() {
	if a.stop != nil {
		a.stop()
		<-a.done
		a.stop, a.done, a.blocks = nil, nil, nil
	}
	a.tail, a.tailErr = nil, nil
}

func (a *liveAheadAudio) ResetLiveTimeline() {
	a.discard()
	if h, ok := a.subtitleAudio.(liveTimeline); ok {
		h.ResetLiveTimeline()
	}
}

func (a *liveAheadAudio) Close() {
	a.discard()
	a.subtitleAudio.Close()
}

func (a *liveAheadAudio) Read(ctx context.Context, at, length time.Duration) (media.SubtitlePCM, error) {
	return a.readUntil(ctx, at, length, nil)
}

// The phrase reader can use a soft deadline once it has enough speech.
// Retain both the buffered suffix and the in-flight HLS fetch on expiry;
// canceling the context instead would discard the decoder's work.
func (a *liveAheadAudio) readUntil(ctx context.Context, at, length time.Duration, deadline <-chan time.Time) (media.SubtitlePCM, error) {
	if a.stop != nil && a.next != at {
		a.discard()
	}
	if a.stop == nil {
		a.begin(at)
	}
	out := media.SubtitlePCM{Start: at, End: at, Samples: make([]int16, 0, length/pcmFrame)}
	for len(out.Samples) < cap(out.Samples) {
		if len(a.tail) == 0 {
			select {
			case <-ctx.Done():
				a.discard()
				return out, ctx.Err()
			case <-deadline:
				return out, nil
			case block, open := <-a.blocks:
				if !open {
					return out, a.parent.Err()
				}
				a.tail, a.tailErr = block.pcm.Samples, block.err
			}
		}
		n := min(cap(out.Samples)-len(out.Samples), len(a.tail))
		out.Samples = append(out.Samples, a.tail[:n]...)
		a.tail = a.tail[n:]
		out.End += time.Duration(n) * pcmFrame
		a.next = out.End
		if len(a.tail) == 0 && a.tailErr != nil {
			err := a.tailErr
			a.discard()
			return out, err
		}
	}
	return out, nil
}
