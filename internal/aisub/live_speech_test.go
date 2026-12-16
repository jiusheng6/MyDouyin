package aisub

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"douyin/internal/media"
)

func TestLiveSpeechAudioSplitsAtPauseWithoutGaps(t *testing.T) {
	const rate = media.SubtitleSampleRate
	data := make([]int16, 7*rate+13)
	for i := range data {
		data[i] = int16((i%19 - 9) * 260)
	}
	clear(data[rate*13/10 : rate*15/10])
	cursor := 0
	a := newLiveSpeechAudio(subtitleAudioFunc(func(ctx context.Context, at, d time.Duration) (media.SubtitlePCM, error) {
		if at != time.Duration(cursor)*pcmFrame {
			t.Fatalf("read at %s after %d samples", at, cursor)
		}
		stop := min(len(data), cursor+int(d/pcmFrame))
		part := media.SubtitlePCM{Start: at, End: time.Duration(stop) * pcmFrame, Samples: data[cursor:stop]}
		cursor = stop
		if stop == len(data) {
			return part, io.EOF
		}
		return part, nil
	}), "")
	var joined []int16
	for at := time.Duration(0); ; {
		chunk, err := a.Read(t.Context(), at, a.limit)
		if chunk.Start != at || chunk.End <= at || chunk.End-at > a.limit {
			t.Fatalf("wrong range %s..%s", at, chunk.End)
		}
		if at == 0 && (chunk.End < 1300*time.Millisecond || chunk.End >= 1500*time.Millisecond || cursor != rate*16/10) {
			t.Fatalf("missed first pause, end=%s read=%d", chunk.End, cursor)
		}
		joined = append(joined, chunk.Samples...)
		at = chunk.End
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(joined, data) {
		t.Fatal("samples lost or repeated at boundary")
	}
}

func TestLiveSpeechReadRetryAndDeadline(t *testing.T) {
	for mode, ms := range map[string]int{"fast": 2000, "": 2800, "precise": 4000} {
		t.Run(mode, func(t *testing.T) {
			calls := 0
			var cursor time.Duration
			transient := errors.New("temporary")
			a := newLiveSpeechAudio(subtitleAudioFunc(func(ctx context.Context, at, d time.Duration) (media.SubtitlePCM, error) {
				calls++
				if at != cursor {
					t.Fatal("retry lost buffered audio")
				}
				if calls == 2 {
					return media.SubtitlePCM{}, transient
				}
				pcm := make([]int16, d/pcmFrame)
				for i := range pcm {
					pcm[i] = int16(5000 * (i%2*2 - 1))
				}
				cursor += d
				return media.SubtitlePCM{Start: at, End: cursor, Samples: pcm}, nil
			}), mode)
			if _, err := a.Read(t.Context(), 0, a.limit); !errors.Is(err, transient) {
				t.Fatal(err)
			}
			got, err := a.Read(t.Context(), 0, a.limit)
			if err != nil || got.End != time.Duration(ms)*time.Millisecond || got.End != cursor {
				t.Fatal(got.End, err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if _, err := a.Read(ctx, cursor, a.limit); !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
		})
	}
}

func TestLiveSpeechEarlyPauseAndShortBreath(t *testing.T) {
	for _, tt := range []struct {
		mode string
		want time.Duration
	}{
		{"fast", 800 * time.Millisecond},
		{"", 800 * time.Millisecond},
		{"precise", 1200 * time.Millisecond},
	} {
		t.Run(tt.mode, func(t *testing.T) {
			var cursor time.Duration
			a := newLiveSpeechAudio(subtitleAudioFunc(func(ctx context.Context, at, d time.Duration) (media.SubtitlePCM, error) {
				if cursor != at {
					t.Fatalf("read at %s after %s", at, cursor)
				}
				samples := make([]int16, d/pcmFrame)
				for i := range samples {
					amplitude := 1800
					if at+time.Duration(i)*pcmFrame >= 500*time.Millisecond {
						amplitude = 300 // background music
					}
					samples[i] = int16((i%2*2 - 1) * amplitude)
				}
				cursor += d
				return media.SubtitlePCM{Start: at, End: cursor, Samples: samples}, nil
			}), tt.mode)
			chunk, err := a.Read(t.Context(), 0, a.limit)
			if err != nil || cursor != tt.want || chunk.End < 500*time.Millisecond || chunk.End >= cursor {
				t.Fatalf("premature or slow endpoint at %s after %s: %v", chunk.End, cursor, err)
			}
		})
	}
}

func TestLiveSpeechBoundaryRejectsNoiseAndUsesShortDipAtDeadline(t *testing.T) {
	const first = 1600 * time.Millisecond
	const ms = media.SubtitleSampleRate / 1000
	speech := make([]int16, 2800*ms)
	for i := range speech {
		speech[i] = int16((i%2*2 - 1) * 400)
	}
	// A brief loud transient can't make ordinary speech look like silence.
	for i := range speech[:40*ms] {
		speech[i] *= 60
	}
	if cut := speechBoundary(speech[:1600*ms], first, false); cut != 0 {
		t.Fatalf("cut steady speech after a transient at %d", cut)
	}
	clear(speech[640*ms : 800*ms])
	if cut := speechBoundary(speech[:800*ms], first, false); cut != 0 {
		t.Fatalf("cut at short breath at %d", cut)
	}
	clear(speech[2550*ms : 2630*ms])
	if cut := speechBoundary(speech, first, false); cut != 0 {
		t.Fatalf("cut before deadline at %d", cut)
	}
	if cut := speechBoundary(speech, first, true); cut < 2550*ms || cut >= 2630*ms {
		t.Fatalf("missed dip near deadline at %d", cut)
	}
}

func TestLiveSpeechDoesNotSplitQuietSpeechAfterStress(t *testing.T) {
	const ms = media.SubtitleSampleRate / 1000
	samples := make([]int16, 1800*ms)
	for i := range samples {
		level := 2300
		if i >= 1500*ms {
			level = 460
		}
		samples[i] = int16((i%2*2 - 1) * level)
	}
	if cut := speechBoundary(samples, 1600*time.Millisecond, false); cut != 0 {
		t.Fatalf("cut softer speech after a loud syllable at %d", cut)
	}
	// A single 100ms gap lowers the average below the pause threshold.
	// The preceding 100ms still has audible speech.
	clear(samples[1700*ms:])
	if cut := speechBoundary(samples, 1600*time.Millisecond, false); cut != 0 {
		t.Fatalf("one quiet half split a sentence at %d", cut)
	}
}

func TestLiveSpeechBoundaryKeepsOnsetAfterQuiet(t *testing.T) {
	const ms = media.SubtitleSampleRate / 1000
	samples := make([]int16, 1600*ms)
	for i := 1510 * ms; i < len(samples); i++ {
		samples[i] = int16((i%2*2 - 1) * 1200)
	}
	if cut := speechBoundary(samples, 1600*time.Millisecond, false); cut <= 0 || cut > 1510*ms {
		t.Fatalf("did not preserve speech onset after long silence: %d", cut)
	}
}

func TestLiveKoreanRecognition(t *testing.T) {
	var k liveKorean
	auto := Config{}
	reply := transcription{Language: "ko"}
	k.observe(reply, nil, 0)
	k.observe(reply, []Cue{{Text: "123"}}, 0)
	if k.config(auto, 0).Language != "" {
		t.Fatal("non-speech locked language")
	}
	k.observe(reply, []Cue{{Text: "안녕하세요"}}, 2*time.Second)
	if k.config(auto, 4*time.Second).Language != "ko" || k.config(auto, 20*time.Second).Language != "" || k.config(Config{Language: "ja"}, 4*time.Second).Language != "ja" {
		t.Fatal("must periodically re-detect and respect the explicit language")
	}
	loop := transcription{Language: "ko", Segments: []transcriptionSegment{
		{Start: 0, End: 1, Text: "네 네 네", Compression: 3.1},
		{Start: 1, End: 2, Text: strings.Repeat("라라라", 70), Compression: 21},
	}}
	cues := loop.cleanLiveSpeech().cues(media.SubtitlePCM{End: 2 * time.Second})
	if len(cues) != 1 || cues[0].Text != "네 네 네" {
		t.Fatal("failed to isolate decoder loop")
	}
	if cfg := (Config{LiveRecognition: "bad", LiveTranslation: "bad"}).Normalized(); cfg.LiveRecognition != "" || cfg.LiveTranslation != "" {
		t.Fatal("unexpected mode persisted")
	}
}
