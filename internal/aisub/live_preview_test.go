package aisub

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"douyin/internal/media"
)

func TestLiveKoreanPreviewConfidence(t *testing.T) {
	for _, tc := range []struct {
		text  string
		score float64
		want  bool
	}{
		{"지금 뭐 해요", -.4, true},
		{"지금 뭐 해요", -.95, false},
		{"게임을 하고", -.3, false},
		{"진짜 그거는.", -.3, false},
		{"지금 방", -.1, false},
		{"응", -.1, false},
		{"Hello!", -.1, false},
	} {
		r := transcription{Language: "ko", Segments: []transcriptionSegment{{Text: tc.text, Start: .1, End: 1.2, AvgLogprob: tc.score}}}
		_, ok := koreanPreview(r, media.SubtitlePCM{End: 1200 * time.Millisecond})
		if ok != tc.want {
			t.Errorf("preview %q = %t", tc.text, ok)
		}
	}
}

func TestLiveDelayedClockDropsStaleLines(t *testing.T) {
	s := subtitleSession{store: NewCueStore(), live: true, liveCueAt: time.Second, liveReady: time.Now()}
	line := Cue{Start: time.Second, End: 3 * time.Second, Text: "안녕하세요", Translated: "你好"}
	s.store.Append(line)
	if _, got, ok := s.Snapshot(4 * time.Second); !ok || got != line {
		t.Fatal("lost a just-missed translation", got)
	}
	if _, got, ok := s.Snapshot(4300 * time.Millisecond); ok || got != (Cue{}) {
		t.Fatal("replayed a stale translation on the fallback clock", got)
	}
}

func TestLiveKoreanPreviewExpiryAndCorrections(t *testing.T) {
	now := time.Now()
	probe := livePreview{start: time.Second, cue: Cue{Start: time.Second, End: 2 * time.Second, Text: "지금 뭐 해요", Translated: "现在在做什么？"}, until: now.Add(time.Second)}
	p := probe
	if _, ok := p.active(900*time.Millisecond, Cue{}, false, now); ok {
		t.Fatal("preview preceded speech")
	}
	p.finish(time.Second, []Cue{{Start: time.Second, End: 3 * time.Second, Text: "저녁 뭐 먹어요"}}, now)
	if _, ok := p.active(1200*time.Millisecond, Cue{}, false, now); ok {
		t.Fatal("preview hid corrected text")
	}
	p = probe
	if _, ok := p.active(2*time.Second, Cue{}, false, now.Add(time.Second)); ok {
		t.Fatal("preview outlived stalled audio")
	}
	p = probe
	if _, ok := p.active(2*time.Second, Cue{Start: 2 * time.Second, End: 4 * time.Second, Text: "다음"}, true, now); ok {
		t.Fatal("preview hid newer speech")
	}
}

func TestLiveKoreanPreviewDuringRead(t *testing.T) {
	for _, tc := range []struct {
		name           string
		lead           time.Duration
		delay, preview bool
	}{
		{"streaming", 0, true, true},
		{"buffered", 0, false, false},
		{"ahead", 2 * time.Second, true, false},
		{"stale", -3 * time.Second, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				const start = 8 * time.Second
				cfg := Config{LocalASR: true, WhisperModel: WhisperLiveID, Language: "ko",
					TranslateMode: TranslateLocal, TranslationModel: HyMTModelID, TargetLang: "zh-CN", workers: &localWorkers{livePID: 42}}
				oldASR, oldMT := whisperLiveHTTP, hyMTHTTP
				defer func() { whisperLiveHTTP, hyMTHTTP = oldASR, oldMT }()
				asr, mt := 0, 0
				client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
					var payload string
					switch r.URL.Path {
					case "/health":
						payload = `{"ready":true,"pid":42,"service":"whisper-live","model":"large-v3-turbo","mylive_ko":1}`
					case "/v1/audio/transcriptions":
						asr++
						payload = `{"language":"ko","segments":[{"start":0,"end":1.2,"text":"지금 뭐 해요","avg_logprob":-0.2}]}`
					case "/v1/chat/completions":
						mt++
						payload = `{"choices":[{"message":{"content":"现在在做什么？"}}]}`
					default:
						t.Errorf("unexpected local request %s", r.URL.Path)
					}
					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(payload))}, nil
				})}
				whisperLiveHTTP, hyMTHTTP = client, client
				s := subtitleSession{ctx: t.Context(), store: NewCueStore(), live: true, at: start - tc.lead, previews: make(chan livePreviewJob)}
				s.status.Metrics.MT = 100 * time.Millisecond
				stop := make(chan struct{})
				go func() {
					select {
					case job := <-s.previews:
						s.translatePreview(translator{cfg: cfg, hyBaseURL: "http://127.0.0.1:1234/v1"}, liveTranslationHistory{}, job)
					case <-stop:
					}
				}()
				synctest.Wait()
				want := make([]int16, 2800*time.Millisecond/pcmFrame)
				for i := range want {
					want[i] = int16((i%2*2 - 1) * 800)
				}
				reader := newLiveSpeechAudio(subtitleAudioFunc(func(ctx context.Context, at, d time.Duration) (media.SubtitlePCM, error) {
					if tc.delay && at-start == 1200*time.Millisecond {
						time.Sleep(300 * time.Millisecond)
						_, p, ok := s.Snapshot(s.at)
						if ok != tc.preview || ok && p.Translated != "现在在做什么？" {
							t.Errorf("preview while waiting = %+v, %v", p, ok)
						}
						if len(s.Cues()) != 0 || s.lastTranslatedEnd != 0 {
							t.Error("preview entered persistent state")
						}
					}
					return media.SubtitlePCM{Start: at, End: at + d, Samples: want[(at-start)/pcmFrame : (at+d-start)/pcmFrame]}, nil
				}), "")
				reader.preview = func(ctx context.Context, pcm media.SubtitlePCM) { s.previewSpeech(ctx, cfg, nil, pcm) }
				got, err := reader.Read(t.Context(), start, reader.limit)
				synctest.Wait()
				close(stop)
				if err != nil || !slices.Equal(got.Samples, want) || got.End != start+reader.limit {
					t.Fatal("final audio changed", got.End, err)
				}
				if (asr == 1 && mt == 1) != tc.preview || asr != mt || asr > 1 {
					t.Fatalf("ASR=%d MT=%d", asr, mt)
				}
				if !tc.preview {
					return
				}
				final := Cue{Start: start, End: got.End, Text: "지금 뭐 해요 여러분"}
				s.store.Append(final)
				s.preview.finish(start, []Cue{final}, time.Now())
				if _, cue, ok := s.Snapshot(start); !ok || cue.Translated == "" {
					t.Fatal("flashed untranslated text before the final")
				}
				s.store.SetTranslation(start, final.Text, "大家现在在做什么？")
				if _, cue, ok := s.Snapshot(start); !ok || cue.Text != final.Text || cue.Translated != "大家现在在做什么？" || s.lastTranslatedEnd != got.End {
					t.Fatal("final did not replace preview", cue)
				}
			})
		})
	}
}
