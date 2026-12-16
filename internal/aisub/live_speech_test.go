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
