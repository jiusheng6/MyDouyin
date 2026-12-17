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

func TestLiveCatchupDoesNotResurfaceOldTranslations(t *testing.T) {
	var c liveCatchup
	now := time.Now()
	old := Cue{Start: time.Second, End: 2 * time.Second, Text: "지금", Translated: "现在"}
	c.offer(old, 4*time.Second, 0, now)
	if _, ok := c.active(4*time.Second, Cue{}, false, now); ok {
		t.Fatal("old translation replayed")
	}
}
