package aisub

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"douyin/internal/media"
)

func TestKoreanAudioHistoryBoundaries(t *testing.T) {
	var h koreanAudioHistory
	a := media.SubtitlePCM{End: 4 * time.Second, Samples: make([]int16, 4*media.SubtitleSampleRate)}
	a.Samples[media.SubtitleSampleRate] = 7
	h.observe(a, true)
	clear(a.Samples)
	if prev := h.before(a.End); len(prev) != 3*media.SubtitleSampleRate || prev[0] != 7 {
		t.Fatal("lookback should retain only its own copy of the last three seconds")
	}
	if h.before(a.End+time.Millisecond) != nil || h.before(0) != nil {
		t.Fatal("unexpected context across a discontinuity")
	}
	h.observe(a, false)
	if len(h.before(a.End)) != 0 {
		t.Fatal("silence must drop history")
	}
}

// Same clear voice and decoder scores as the Python clear_speech regression.
const clearKoreanResponse = `{"language":"ko","text":"내일 봐요",
	"mylive":{"yamnet_frames":4,"speech_score":0.99,"music_score":0.001},
	"segments":[{"start":0.2,"end":1,"text":"내일 봐요","avg_logprob":-0.25,
	"compression_ratio":1,"no_speech_prob":0.86}]}`

func TestKoreanWindowNegotiation(t *testing.T) {
	old := whisperLiveHTTP
	t.Cleanup(func() { whisperLiveHTTP = old })
	for _, tc := range []struct {
		name, lang              string
		version                 int
		live, enabled, rejected bool
	}{
		{"old server", "ko", 0, true, false, false},
		{"unknown version", "ko", 2, true, false, false},
		{"vod", "ko", 1, false, false, false},
		{"not Korean", "ja", 1, true, false, false},
		{"ko live", "ko", 1, true, true, false},
		{"json fallback", "ko", 1, true, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			posts := 0
			whisperLiveHTTP = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				code, payload := 200, fmt.Sprintf(`{"ready":true,"pid":42,"service":"whisper-live","model":"large-v3","mylive_ko":%d}`, tc.version)
				if r.URL.Path == "/v1/audio/transcriptions" {
					posts++
					left := r.FormValue("mylive_ko_left")
					f, _, err := r.FormFile("file")
					if err != nil {
						t.Fatal(err)
					}
					defer f.Close()
					wav, err := io.ReadAll(f)
					if err != nil || len(wav) < 46 {
						t.Fatal("bad WAV")
					}
					if tc.enabled && posts == 1 {
						if left != "2" || len(wav) != 50 || binary.LittleEndian.Uint16(wav[44:]) != 7 {
							t.Fatal("missing lookback")
						}
						if tc.rejected {
							code = 422
						}
					} else if left != "" || len(wav) != 46 || binary.LittleEndian.Uint16(wav[44:]) != 9 {
						t.Fatal("history leaked into ordinary transcription")
					}
					// Even an ordinary response with the same fields cannot opt in.
					payload = clearKoreanResponse
				}
				return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(payload))}, nil
			})}
			cfg := Config{LocalASR: true, WhisperModel: WhisperLiveFullID, Language: tc.lang, workers: &localWorkers{livePID: 42}}
			out, err := transcribeWindow(t.Context(), nil, cfg, []int16{9}, tc.live, []int16{7, 8})
			if err != nil || out.Text != "내일 봐요" || (posts == 2) != tc.rejected {
				t.Fatalf("got %+v, %v, posts %d", out, err, posts)
			}
			pcm := media.SubtitlePCM{End: 2 * time.Second}
			if len(out.cleanKoreanSpeech().cues(pcm)) != 0 {
				t.Fatal("preview accepted a high silence probability")
			}
			if got := out.cleanKoreanFinal().cues(pcm); (len(got) == 1) != (tc.enabled && !tc.rejected) {
				t.Fatalf("final cues: %+v", got)
			}
		})
	}
}

func TestWhisperLiveKoreanClearFinal(t *testing.T) {
	old := whisperLiveHTTP
	t.Cleanup(func() { whisperLiveHTTP = old })
	whisperLiveHTTP = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		body := clearKoreanResponse
		if r.URL.Path == "/health" {
			body = `{"ready":true,"pid":42,"service":"whisper-live","model":"large-v3","mylive_ko":1}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	chunk := media.SubtitlePCM{End: 2 * time.Second, Samples: make([]int16, 2*media.SubtitleSampleRate)}
	for i := range chunk.Samples {
		chunk.Samples[i] = int16(i%2) * 1000
	}
	audio := subtitleAudioFunc(func(context.Context, time.Duration, time.Duration) (media.SubtitlePCM, error) {
		return chunk, nil
	})
	cfg := Config{LocalASR: true, WhisperModel: WhisperLiveFullID, Language: "ko", workers: &localWorkers{livePID: 42}}
	s := &subtitleSession{}
	result := s.readAndTranscribeChunk(t.Context(), audio, nil, cfg, StreamSource{Live: true}, 0, chunk.End, true)
	got := result.reply.cues(chunk)
	if result.err != nil || len(got) != 1 || got[0] != (Cue{Start: 200 * time.Millisecond, End: time.Second, Text: "내일 봐요"}) {
		t.Fatalf("local clear speech: %+v, %v", got, result.err)
	}
	if result.reply.Segments[0].NoSpeech != .86 || len(s.koreanAudio.before(chunk.End)) == 0 {
		t.Fatal("lost the original score or the next window's acoustic history")
	}
	cfg = Config{Language: "ko", BaseURL: "https://example.test/v1"}
	remote, err := transcribeWindow(t.Context(), whisperLiveHTTP, cfg, chunk.Samples, true, nil)
	if err != nil || len(remote.cleanKoreanFinal().cues(chunk)) != 0 {
		t.Fatalf("remote response opted in: %+v, %v", remote, err)
	}
}

func TestWhisperLiveKoreanClearSpeechEvidence(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*koreanPass, *transcriptionSegment)
		want   bool
	}{
		{"threshold", func(k *koreanPass, s *transcriptionSegment) { k.Speech, s.NoSpeech = .8, .8 }, true},
		{"ordinary", func(k *koreanPass, s *transcriptionSegment) { k.Speech, s.NoSpeech = .1, .79 }, true},
		{"music", func(k *koreanPass, _ *transcriptionSegment) { k.Music = .05 }, false},
		{"weak", func(k *koreanPass, _ *transcriptionSegment) { k.Speech = .79 }, false},
		{"no frames", func(k *koreanPass, _ *transcriptionSegment) { k.YamnetFrames = 0 }, false},
		{"failed classifier", func(k *koreanPass, _ *transcriptionSegment) { k.YamnetFailed = true }, false},
		{"filtered", func(k *koreanPass, _ *transcriptionSegment) { k.MusicFiltered = true }, false},
		{"alternate", func(k *koreanPass, _ *transcriptionSegment) { k.Replaced = true }, false},
		{"silence", func(_ *koreanPass, s *transcriptionSegment) { s.NoSpeech = .95 }, false},
		{"weak decoder", func(_ *koreanPass, s *transcriptionSegment) { s.AvgLogprob = -.45 }, false},
		{"missing probability", func(_ *koreanPass, s *transcriptionSegment) { s.AvgLogprob = 0 }, false},
		{"repetitive", func(_ *koreanPass, s *transcriptionSegment) { s.Compression = 1.8 }, false},
		{"missing compression", func(_ *koreanPass, s *transcriptionSegment) { s.Compression = 0 }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var r transcription
			if err := json.Unmarshal([]byte(clearKoreanResponse), &r); err != nil {
				t.Fatal(err)
			}
			r.Korean.negotiated = true
			tc.change(r.Korean, &r.Segments[0])
			final := r.cleanKoreanFinal()
			got := final.cues(media.SubtitlePCM{End: 2 * time.Second})
			if (len(got) == 1) != tc.want || (final.Text != "") != tc.want {
				t.Fatalf("text %q, cues %+v", final.Text, got)
			}
		})
	}
}

func TestWhisperLiveKoreanRejoinsAdjacentFragments(t *testing.T) {
	r := transcription{Language: "ko", Segments: []transcriptionSegment{
		{Start: 0.1, End: 1, Text: " 안 물어봤잖아 어떻게 하면 줄 "},
		{Start: 1.02, End: 2.2, Text: " 건지 그냥 오빠가 그냥."},
		{Start: 2.2, End: 2.65, Text: "네"},
	}}
	got := r.cleanKoreanSpeech().cues(media.SubtitlePCM{End: 3 * time.Second})
	if len(got) != 2 || got[0].Start != 100*time.Millisecond || got[0].End != 2200*time.Millisecond ||
		got[0].Text != "안 물어봤잖아 어떻게 하면 줄 건지 그냥 오빠가 그냥." || got[1].Text != "네" {
		t.Fatalf("rejoined cues: %+v", got)
	}
}

func TestWhisperLiveKoreanKeepsBoundaries(t *testing.T) {
	for _, test := range []struct {
		lang, a, b string
		start, end float64
	}{
		{"ko", "나는", "몰라", 1.2, 2},
		{"ko", "나는", "몰라", 0.9, 2},
		{"ko", "나는", "몰라", 1, 3.1},
		{"ko", "나는?", "몰라", 1, 2},
		{"ko", "나는", "— 몰라", 1, 2},
		{"ko", "나는", "OK 오빠", 1, 2},
		{"ko", "나는", "1400", 1, 2},
		{"ko", "나는", "はい", 1, 2},
		{"ko", "네", "네", 1, 2},
		{"ja", "나는", "몰라", 1, 2},
	} {
		r := transcription{Language: test.lang, Segments: []transcriptionSegment{
			{End: 1, Text: test.a}, {Start: test.start, End: test.end, Text: test.b},
		}}
		if len(r.cleanKoreanSpeech().Segments) != 2 {
			t.Errorf("incorrectly merged %+v", test)
		}
	}
}

func TestWhisperLiveKoreanLoopsAndShortResponses(t *testing.T) {
	var r transcription
	if err := json.Unmarshal([]byte(`{"language":"ko","text":"안녕하세요 안녕하세요 안녕하세요 안녕하세요","segments":[
		{"start":0,"end":1,"text":"안녕하세요! 안녕하세요 안녕하세요 안녕하세요.","avg_logprob":-1.2}
	]}`), &r); err != nil {
		t.Fatal(err)
	}
	got := r.cleanKoreanSpeech()
	if got.Text != "" || len(got.cues(media.SubtitlePCM{End: time.Second})) != 0 {
		t.Fatal("loop reappeared via response-level text")
	}
	loop := strings.Repeat("감사합니다 ", 4)
	mixed := transcription{Language: "ko", Segments: []transcriptionSegment{
		{End: 1, Text: "오늘은"},
		{Start: 1, End: 1.1, Text: loop, NoSpeech: 0.65},
		{Start: 1.1, End: 1.8, Text: "여기까지"},
	}}
	if clean := mixed.cleanKoreanSpeech(); len(clean.Segments) != 2 || clean.Text != "오늘은 여기까지" {
		t.Fatalf("joined across a discarded segment: %+v", clean)
	}
	for _, seg := range []transcriptionSegment{
		{Text: "네", End: 0.15, AvgLogprob: -1.3},
		{Text: "들려? 들려? 이제 들려?", End: 0.5, NoSpeech: 0.7},
		{Text: strings.Repeat("고맙습니다 여러분 ", 3), End: 1, Compression: 2.5},
		{Text: loop, End: 1},
		{Text: loop, End: 3, NoSpeech: 0.61},
		{Text: loop + "잘 자요", End: 1, Compression: 2.5},
	} {
		if koreanDecoderLoop(seg) {
			t.Errorf("discarded plausible response %+v", seg)
		}
	}
}
