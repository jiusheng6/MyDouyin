package aisub

import (
	"context"
	"errors"
	"testing"
	"time"

	"douyin/internal/media"
)

func TestKoreanSpeakerKeepsGuestsAndFiltersOnlyCorroboratedAudio(t *testing.T) {
	var h liveSpeaker
	run := func(index int, quality, music, speech, synthetic float64) transcription {
		v := make([]float64, 192)
		v[index] = 1
		r := transcription{Text: "안녕하세요", Language: "ko", Korean: &koreanPass{Speaker: v, Quality: quality, YamnetFrames: 4, Music: music, Speech: speech, Synthetic: synthetic}}
		h.process(&r, h.end, h.end+2*time.Second)
		if r.Korean.Speaker != nil {
			t.Fatal("vector retained in reply")
		}
		return r
	}
	for i := 0; i < 2; i++ {
		run(0, 1, 0, 1, 0)
	}
	if run(1, 1, .9, .02, 0).Text == "" {
		t.Fatal("unconfirmed reference")
	}
	run(0, 1, 0, 1, 0)
	if r := run(0, 1, .9, .02, 0); r.Text == "" {
		t.Fatal("host with backing")
	}
	if r := run(1, .41, .9, .02, 0); r.Text == "" {
		t.Fatal("uncertain guest")
	}
	if r := run(1, .95, .9, .02, 0); r.Text != "" || !r.Korean.Background {
		t.Fatal("singing over music")
	}
	if r := run(1, .95, .1, .8, .71); r.Text != "" {
		t.Fatal("synthetic announcement")
	}
	if r := run(1, .95, 0, .80, 0); r.Text == "" || !r.Korean.Changed {
		t.Fatal("guest should keep own caption")
	}
	if run(1, .95, 0, .80, 0).Korean.Changed {
		t.Fatal("same guest twice")
	}
	if !run(0, 1, 0, 1, 0).Korean.Changed {
		t.Fatal("context must reset on return")
	}
	h.end += 65 * time.Second
	if run(1, 1, .9, .02, 0).Text == "" || h.center != nil {
		t.Fatal("reference expired")
	}
}

func TestKoreanLookback(t *testing.T) {
	var h koreanAudioHistory
	for i := 0; i < 4; i++ {
		chunk := media.SubtitlePCM{Start: time.Duration(i) * time.Second, End: time.Duration(i+1) * time.Second, Samples: make([]int16, media.SubtitleSampleRate)}
		chunk.Samples[0] = int16(i)
		h.observe(chunk, true)
	}
	if len(h.tail) != 3*media.SubtitleSampleRate || h.tail[0] != 1 {
		t.Fatal("sliding tail")
	}
	if got := trimLookback("오늘 같이 게임을", "같이 게임을 하자"); got != "하자" {
		t.Fatal(got)
	}
	for _, s := range []string{"같이 게임을", "게임을 하자", "그래 그래 맞아"} {
		if trimLookback("오늘 같이 게임을", s) != s {
			t.Fatal(s)
		}
	}
}

func TestLiveFirstReadAndWarmupAreConcurrent(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	s := subtitleSession{ctx: ctx, at: time.Second}
	reading := make(chan struct{})
	loading := make(chan struct{})
	reads := 0
	reader := subtitleAudioFunc(func(ctx context.Context, at, n time.Duration) (media.SubtitlePCM, error) {
		reads++
		if reads == 1 {
			close(reading)
			select {
			case <-loading:
			case <-ctx.Done():
				return media.SubtitlePCM{}, ctx.Err()
			}
		}
		return media.SubtitlePCM{Start: at, End: at + n}, nil
	})
	releases := 0
	r, at, release, err := s.startLiveSpeech(reader, time.Second, StreamSource{}, func(ctx context.Context) (func(), error) {
		close(loading)
		select {
		case <-reading:
			return func() { releases++ }, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	for i := 1; i <= 2; i++ {
		pcm, e := r.Read(ctx, at, time.Second)
		if e != nil || pcm.Start != at || reads != i {
			t.Fatalf("read %d, got %v, %v", i, pcm, e)
		}
		at = pcm.End
	}
	release()
	if releases != 1 {
		t.Fatal("release count")
	}
}

func TestLiveStartupErrorCancelsPendingRead(t *testing.T) {
	s := subtitleSession{ctx: t.Context()}
	failed := errors.New("warmup")
	reader := subtitleAudioFunc(func(ctx context.Context, at, n time.Duration) (media.SubtitlePCM, error) {
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
			t.Error("pending read stuck")
		}
		return media.SubtitlePCM{}, ctx.Err()
	})
	_, _, release, err := s.startLiveSpeech(reader, time.Second, StreamSource{}, func(context.Context) (func(), error) { return nil, failed })
	if err != failed || release != nil {
		t.Fatal(err)
	}
}

func TestLiveCatchupNeverCoversNewSpeech(t *testing.T) {
	now := time.Now()
	first := Cue{Start: time.Second, End: 2 * time.Second, Text: "지금", Translated: "现在"}
	second := Cue{Start: 3 * time.Second, End: 5 * time.Second, Text: "맞아"}
	var h liveCatchup
	h.offer(first, 3*time.Second, 0, now)
	if c, ok := h.active(3*time.Second, Cue{}, false, now); !ok || c.Translated != "现在" {
		t.Fatal(c)
	}
	h.offer(Cue{Start: 2 * time.Second, End: 2500 * time.Millisecond, Translated: "下句"}, 3*time.Second, first.End, now.Add(100*time.Millisecond))
	if c, ok := h.active(3*time.Second, Cue{}, false, now.Add(150*time.Millisecond)); !ok || c.Translated != first.Translated {
		t.Fatal("flashed a burst of late lines")
	}
	if c, ok := h.active(3*time.Second, second, true, now); !ok || c.Text != second.Text {
		t.Fatal(c)
	}
	if _, ok := h.active(5*time.Second, Cue{}, false, now); ok {
		t.Fatal("stale replay")
	}
	h.offer(first, 5*time.Second, 0, now)
	if _, ok := h.active(5*time.Second, Cue{}, false, now.Add(2*time.Second)); ok {
		t.Fatal("expired")
	}
	h.offer(first, 5*time.Second, first.End, now)
	if _, ok := h.active(5*time.Second, Cue{}, false, now); ok {
		t.Fatal("already displayed")
	}
}
