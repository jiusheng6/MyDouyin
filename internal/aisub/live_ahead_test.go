package aisub

import (
	"context"
	"io"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"douyin/internal/media"
)

func TestLivePrimeLeaseHandoffAndDisabled(t *testing.T) {
	for _, handoff := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			starts, stops := 0, 0
			p := modelPool[int]{grace: time.Second, start: func(context.Context, string) (int, func(), error) {
				starts++
				return starts, func() { stops++ }, nil
			}}
			ctx, cancel := context.WithCancel(t.Context())
			go primeLiveLease(ctx, func(ctx context.Context) (func(), error) {
				_, release, err := p.acquire(ctx, "test")
				return release, err
			})
			synctest.Wait()
			cancel()
			synctest.Wait()
			if p.current == nil || p.current.refs != 0 || starts != 1 || stops != 0 {
				t.Fatal("resolver retained a lease or stopped before session handoff")
			}
			if handoff {
				time.Sleep(500 * time.Millisecond)
				id, release, err := p.acquire(t.Context(), "test")
				if err != nil || id != 1 {
					t.Fatalf("did not reuse model: %v %d", err, id)
				}
				time.Sleep(2 * time.Second)
				if stops != 0 {
					t.Fatal("model stopped during active playback")
				}
				release()
			}
			time.Sleep(2 * time.Second)
			synctest.Wait()
			if starts != 1 || stops != 1 || p.current != nil {
				t.Fatalf("leaked model after handoff=%t: %d starts %d stops", handoff, starts, stops)
			}
		})
	}
}

func TestLiveSpeechKeepLateOnsetOverMusic(t *testing.T) {
	const rate = media.SubtitleSampleRate
	data := make([]int16, 4*rate)
	for i := range data {
		data[i] = 1200 * int16(2*(i%2)-1)
	}
	data[4*rate-1000] = 32000
	if lateSpeechAttack(data) != 0 {
		t.Fatal("cut on isolated spike")
	}
	for i := range data[3*rate:] {
		data[3*rate+i] = 4700 * int16(2*(i%2)-1)
	}
	if cut := lateSpeechAttack(data); cut != 3*rate-160*rate/1000 {
		t.Fatalf("wrong retained onset %d", cut)
	}
	for i := range data {
		data[i] = 4700 * int16(2*(i%2)-1)
	}
	if lateSpeechAttack(data) != 0 {
		t.Fatal("cut during uninterrupted speech")
	}
}

func TestLiveSpeechPreviewDoesNotConsumeLateOnset(t *testing.T) {
	const rate = media.SubtitleSampleRate
	data := make([]int16, 4*rate)
	for i := range data {
		level := int16(1200)
		if i >= 3*rate {
			level = 4700
		}
		data[i] = level * int16(2*(i%2)-1)
	}
	raw := &aheadTestSource{subtitleAudioFunc: func(ctx context.Context, at, n time.Duration) (media.SubtitlePCM, error) {
		i := int(at / pcmFrame)
		if i >= len(data) {
			return media.SubtitlePCM{}, io.EOF
		}
		p := data[i:min(i+int(n/pcmFrame), len(data))]
		return media.SubtitlePCM{Start: at, End: at + time.Duration(len(p))*pcmFrame, Samples: p}, nil
	}}
	r := newLiveSpeechAudio(prefetchLiveHLS(t.Context(), raw), "")
	defer r.Close()
	previews := 0
	r.preview = func(context.Context, media.SubtitlePCM) { previews++ }
	pcm, err := r.Read(t.Context(), 0, 4*time.Second)
	if err != nil || previews != 1 || pcm.End != 2840*time.Millisecond || !slices.Equal(append(slices.Clone(pcm.Samples), r.pending...), data) {
		t.Fatalf("preview=%d end=%s err=%v", previews, pcm.End, err)
	}
}

func TestLiveSpeechKoreanWindowRespectsLead(t *testing.T) {
	const balanced = 2800 * time.Millisecond
	for _, tt := range []struct {
		mode   string
		lead   time.Duration
		single bool
		want   time.Duration
	}{
		{"", 4 * time.Second, false, 4 * time.Second},
		{"", 4*time.Second - time.Millisecond, false, balanced},
		{"", 5 * time.Second, true, balanced},
		{"fast", 6 * time.Second, false, 2 * time.Second},
		{"precise", 6 * time.Second, false, 4 * time.Second},
	} {
		r := newLiveSpeechAudio(&liveAheadAudio{}, tt.mode)
		if got := r.koreanWindow(tt.lead, tt.single); got != tt.want {
			t.Errorf("%+v: got %v", tt, got)
		}
	}
	r := newLiveSpeechAudio(&aheadTestSource{}, "")
	if r.koreanWindow(6*time.Second, false) != balanced {
		t.Fatal("unbuffered stream would wait for extra speech")
	}
}

type aheadTestSource struct {
	subtitleAudioFunc
	reads, resets, closes int
}

func (r *aheadTestSource) LiveHLS() bool      { return true }
func (r *aheadTestSource) ResetLiveTimeline() { r.resets++ }
func (r *aheadTestSource) Close()             { r.closes++ }
func (r *aheadTestSource) Read(ctx context.Context, at, n time.Duration) (media.SubtitlePCM, error) {
	r.reads++
	return r.subtitleAudioFunc(ctx, at, n)
}

func TestLiveReadAheadPipelinesAndPreservesSamples(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		data := make([]int16, 5*media.SubtitleSampleRate+9)
		for i := range data {
			data[i] = int16(i)
		}
		raw := subtitleAudioFunc(func(ctx context.Context, at, n time.Duration) (media.SubtitlePCM, error) {
			i := int(at / pcmFrame)
			j := min(len(data), i+int(n/pcmFrame))
			var err error
			if j == len(data) {
				err = io.EOF
			}
			return media.SubtitlePCM{Start: at, End: time.Duration(j) * pcmFrame, Samples: data[i:j]}, err
		})
		if _, ok := prefetchLiveHLS(t.Context(), raw).(*liveAheadAudio); ok {
			t.Fatal("non-HLS source prefetched")
		}
		source := &aheadTestSource{subtitleAudioFunc: raw}
		r := prefetchLiveHLS(t.Context(), source)
		defer r.Close()
		var got []int16
		for {
			at := time.Duration(len(got)) * pcmFrame
			pcm, err := r.Read(t.Context(), at, 173*time.Millisecond)
			if pcm.Start != at || pcm.End != at+time.Duration(len(pcm.Samples))*pcmFrame {
				t.Fatal("incorrect timestamp")
			}
			got = append(got, pcm.Samples...)
			if at == 0 {
				synctest.Wait()
				if source.reads < 2 || source.reads > 16 {
					t.Fatalf("unbounded or missing read ahead: %d", source.reads)
				}
			}
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
		}
		if !slices.Equal(got, data) {
			t.Fatal("lost or repeated samples")
		}
	})
}

func TestLiveReadAheadResetAndCloseDuringNetworkWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		canceled := 0
		source := &aheadTestSource{subtitleAudioFunc: func(ctx context.Context, at, n time.Duration) (media.SubtitlePCM, error) {
			if at%time.Second != 0 {
				<-ctx.Done()
				canceled++
				return media.SubtitlePCM{}, ctx.Err()
			}
			buf := make([]int16, n/pcmFrame)
			buf[0] = int16(at / time.Second)
			return media.SubtitlePCM{Start: at, End: at + n, Samples: buf}, nil
		}}
		r := prefetchLiveHLS(t.Context(), source).(*liveAheadAudio)
		for i := 1; i <= 3; i++ {
			part, err := r.Read(t.Context(), time.Duration(i)*time.Second, 100*time.Millisecond)
			if err != nil || part.Samples[0] != int16(i) {
				t.Fatal("stale audio after reset", err)
			}
			synctest.Wait()
			if i == 1 {
				r.ResetLiveTimeline()
			}
		}
		r.Close()
		if canceled != 3 || source.resets != 1 || source.closes != 1 {
			t.Fatalf("canceled=%d resets=%d closes=%d", canceled, source.resets, source.closes)
		}
	})
}
func TestLiveColdStartTracksHLSPlayhead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		source := &aheadTestSource{subtitleAudioFunc: func(ctx context.Context, at, n time.Duration) (media.SubtitlePCM, error) {
			return media.SubtitlePCM{Start: at, End: at + n, Samples: make([]int16, n/pcmFrame)}, nil
		}}
		s := &subtitleSession{ctx: t.Context(), at: time.Second}
		r := newLiveSpeechAudio(prefetchLiveHLS(s.ctx, source), "")
		defer r.Close()
		warm, at, release, err := s.startLiveSpeech(r, r.limit, StreamSource{}, func(context.Context) (func(), error) {
			for i := 0; i < 9; i++ {
				time.Sleep(time.Second)
				s.mu.Lock()
				s.at += time.Second
				s.mu.Unlock()
			}
			time.Sleep(350 * time.Millisecond)
			return func() {}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		pcm, err := warm.Read(s.ctx, at, r.limit)
		if err != nil || at != pcm.Start || pcm.Start > s.at || pcm.End < s.at || source.resets != 0 {
			t.Fatalf("outdated preloaded window %s..%s at %s, resets=%d error=%v", pcm.Start, pcm.End, s.at, source.resets, err)
		}
	})
}

func TestLiveColdStartRetainsPrefetchedSequence(t *testing.T) {
	for _, lag := range []time.Duration{600 * time.Millisecond, 2 * time.Second, 8 * time.Second} {
		synctest.Test(t, func(t *testing.T) {
			const start = 22 * time.Second
			const firstEnd = start + 1440*time.Millisecond // quiet window with 160 ms lookback
			s := &subtitleSession{ctx: t.Context(), at: start}
			source := &aheadTestSource{subtitleAudioFunc: func(ctx context.Context, at, n time.Duration) (media.SubtitlePCM, error) {
				if at == start {
					s.mu.Lock()
					s.at = firstEnd + lag
					s.mu.Unlock()
				}
				return media.SubtitlePCM{Start: at, End: at + n, Samples: make([]int16, n/pcmFrame)}, nil
			}}
			r := newLiveSpeechAudio(prefetchLiveHLS(s.ctx, source), "")
			defer r.Close()
			warm, at, release, err := s.startLiveSpeech(r, r.limit, StreamSource{}, func(context.Context) (func(), error) {
				return func() {}, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			defer release()
			want, resets := start, 0
			if lag > 6*time.Second {
				want, resets = firstEnd+lag, 1
			} else if lag > liveCatchupLimit {
				want = firstEnd
			}
			pcm, err := warm.Read(s.ctx, at, r.limit)
			if err != nil || at != want || pcm.Start != want || source.resets != resets {
				t.Fatalf("lag=%v first=%v at=%v resets=%d err=%v", lag, pcm.Start, at, source.resets, err)
			}
		})
	}
}

func TestHLSStallPreservesSpeechAndInFlightFetch(t *testing.T) {
	for _, lead := range []time.Duration{0, 4 * time.Second} {
		synctest.Test(t, func(t *testing.T) {
			const stallAt = 1800 * time.Millisecond
			const stall = 2 * time.Second
			const length = 2800 * time.Millisecond
			data := make([]int16, 6*media.SubtitleSampleRate)
			for i := range data {
				data[i] = int16(5000 + i%1000)
			}
			waited := 0
			source := &aheadTestSource{subtitleAudioFunc: func(ctx context.Context, at, n time.Duration) (media.SubtitlePCM, error) {
				if at == stallAt {
					waited++
					time.Sleep(stall)
				}
				i := int(at / pcmFrame)
				if i >= len(data) {
					return media.SubtitlePCM{}, io.EOF
				}
				return media.SubtitlePCM{Start: at, End: at + n, Samples: data[i : i+int(n/pcmFrame)]}, nil
			}}
			r := newLiveSpeechAudio(prefetchLiveHLS(t.Context(), source), "")
			defer r.Close()
			r.playhead = func() time.Duration { return stallAt - lead }
			started := time.Now()
			first, err := r.Read(t.Context(), 0, length)
			want := length
			if lead == 0 {
				want = stallAt
				if time.Since(started) >= stall {
					t.Fatal("waited for next HLS segment at playhead")
				}
			}
			if err != nil || first.End != want || !slices.Equal(first.Samples, data[:want/pcmFrame]) {
				t.Fatalf("lead=%s first=%s err=%v", lead, first.End, err)
			}
			second, err := r.Read(t.Context(), first.End, length)
			if err != nil || waited != 1 || source.resets != 0 || !slices.Equal(second.Samples, data[want/pcmFrame:(want+length)/pcmFrame]) {
				t.Fatalf("lost or refetched audio, lead=%s waits=%d resets=%d err=%v", lead, waited, source.resets, err)
			}
		})
	}
}

func TestLiveCatchupDoesNotResurfaceOldTranslations(t *testing.T) {
	var c liveCatchup
	now := time.Now()
	old := Cue{Start: time.Second, End: 2 * time.Second, Text: "지금", Translated: "现在"}
	c.offer(old, 4*time.Second, 0, now)
	if _, ok := c.active(4*time.Second, Cue{}, false, now); ok {
		t.Fatal("old translation replayed")
	}
}
