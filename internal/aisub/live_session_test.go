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

type liveSubtitleDelay struct{}

func TestLiveTranslationReplacesProvisionalClause(t *testing.T) {
	var h liveTranslationHistory
	for i, s := range []string{"오늘 일찍 끝낼까?", "왜?", "기운이 없어서"} {
		h.preceding(Cue{Start: time.Duration(i) * time.Second, End: time.Duration(i+1) * time.Second, Text: s}, false)
	}
	before := h
	joined := Cue{Start: 2 * time.Second, End: 4 * time.Second, Text: "기운이 없어서 그래"}
	if got := h.preceding(joined, false); !slices.Equal(got, []string{"오늘 일찍 끝낼까?", "왜?"}) {
		t.Fatal(got)
	}
	if before.lines[2] != "기운이 없어서" {
		t.Fatal("preview changed history")
	}
	if got := h.preceding(Cue{Start: joined.End, End: joined.End + time.Second, Text: "그래?"}, false); !slices.Equal(got, []string{"왜?", joined.Text}) {
		t.Fatal(got)
	}
	if got := before.preceding(Cue{Start: joined.Start, End: joined.End, Text: "관계없는 이야기"}, false); got == nil || len(got) > 0 {
		t.Fatal("seek retained history", got)
	}
}

func TestLiveTranslationHistory(t *testing.T) {
	var h liveTranslationHistory
	for _, step := range []struct {
		at     int
		line   string
		single bool
		want   []string
	}{
		{1, "하나", false, []string{}},
		{2, "둘", false, []string{"하나"}},
		{3, "셋", false, []string{"하나", "둘"}},
		{7, "넷", false, []string{"둘", "셋"}},
		{12, "다섯", false, []string{}},
		{5, "여섯", false, []string{}},
		{6, "일곱", true, nil},
		{7, "여덟", false, []string{}},
	} {
		start := time.Duration(step.at) * time.Second
		got := h.preceding(Cue{Start: start, End: start + time.Second, Text: step.line}, step.single)
		if (got == nil) != (step.want == nil) || !slices.Equal(got, step.want) {
			t.Errorf("before %q got %#v want %#v", step.line, got, step.want)
		}
	}
}

func (liveSubtitleDelay) DelayBuffering() bool { return true }

func TestLiveSubtitleFirstChunkProgress(t *testing.T) {
	for _, tc := range []struct {
		name   string
		speech bool
		delay  bool
	}{
		{"speech", true, false},
		{"silence", false, false},
		{"intentional playback delay", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				audioReady, reply := make(chan struct{}), make(chan struct{})
				reads, requests := 0, 0
				engine := subtitleEngine{openAudio: func(context.Context, StreamSource) (subtitleAudio, error) {
					return subtitleAudioFunc(func(ctx context.Context, at, length time.Duration) (media.SubtitlePCM, error) {
						reads++
						if reads > 1 {
							<-ctx.Done()
							return media.SubtitlePCM{}, ctx.Err()
						}
						select {
						case <-audioReady:
						case <-ctx.Done():
							return media.SubtitlePCM{}, ctx.Err()
						}
						pcm := make([]int16, length*media.SubtitleSampleRate/time.Second)
						if tc.speech {
							for i := range pcm {
								pcm[i] = int16((i%81 - 40) * 50)
							}
						}
						return media.SubtitlePCM{Start: at, End: at + length, Samples: pcm}, nil
					}), nil
				}}
				client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
					defer r.Body.Close()
					requests++
					select {
					case <-reply:
						return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"text":"hello"}`))}, nil
					case <-r.Context().Done():
						return nil, r.Context().Err()
					}
				})}
				cfg := Config{BaseURL: "https://asr.invalid/v1", APIKey: "fixture", Model: "whisper", TranslateMode: TranslateOff}
				src := StreamSource{Live: true, Client: client}
				if tc.delay {
					src.Media = liveSubtitleDelay{}
				}
				s, err := engine.Start(t.Context(), cfg, src, nil)
				if err != nil {
					t.Fatal(err)
				}
				defer s.Close()
				s.UpdatePlayhead(0, false)
				if tc.delay {
					time.Sleep(media.MaxLiveDelay)
				}
				synctest.Wait()
				if st, _, _ := s.Snapshot(0); st.Kind != StatusPreparing || !strings.Contains(st.Detail, "读取") || reads != 1 {
					t.Fatalf("reading live audio: %+v, reads=%d", st, reads)
				}
				close(audioReady)
				synctest.Wait()
				if tc.speech {
					if st, _, _ := s.Snapshot(0); st.Kind != StatusPreparing || !strings.Contains(st.Detail, "识别") || requests != 1 {
						t.Fatalf("transcribing live audio: %+v, requests=%d", st, requests)
					}
					close(reply)
					synctest.Wait()
				} else if requests != 0 {
					t.Fatal("sent silence for transcription")
				}
				if st, _, ok := s.Snapshot(0); st.Kind != StatusRunning || st.Detail != "" || ok != tc.speech || reads != 2 {
					t.Fatalf("startup progress persisted: %+v, cue=%v, reads=%d", st, ok, reads)
				}
			})
		})
	}
}

func TestLiveSubtitleReadTimeoutAndEOF(t *testing.T) {
	for _, tc := range []struct {
		name, want string
	}{
		{"timeout", "读取直播音频超时"},
		{"empty EOF", "直播音频已中断"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				attempts := 0
				engine := subtitleEngine{openAudio: func(context.Context, StreamSource) (subtitleAudio, error) {
					return subtitleAudioFunc(func(ctx context.Context, at, length time.Duration) (media.SubtitlePCM, error) {
						attempts++
						if tc.name == "empty EOF" {
							return media.SubtitlePCM{}, io.EOF
						}
						<-ctx.Done()
						return media.SubtitlePCM{}, ctx.Err()
					}), nil
				}}
				cfg := Config{BaseURL: "https://asr.invalid/v1", APIKey: "fixture", Model: "whisper", TranslateMode: TranslateOff}
				s, err := engine.Start(t.Context(), cfg, StreamSource{Live: true}, nil)
				if err != nil {
					t.Fatal(err)
				}
				defer s.Close()
				s.UpdatePlayhead(0, false)
				synctest.Wait()
				if tc.name == "timeout" {
					time.Sleep(liveReadTimeout)
					synctest.Wait()
				}
				if st, _, _ := s.Snapshot(0); st.Kind != StatusPreparing || !strings.Contains(st.Detail, "重试") || attempts != 1 {
					t.Fatalf("retry progress = %+v, attempts=%d", st, attempts)
				}
				time.Sleep(liveReadTimeout + time.Second)
				synctest.Wait()
				if st, _, _ := s.Snapshot(0); st.Kind != StatusError || !strings.Contains(st.Detail, tc.want) || attempts != 2 {
					t.Fatalf("failed to bound reads: %+v, attempts=%d", st, attempts)
				}
			})
		})
	}
}
