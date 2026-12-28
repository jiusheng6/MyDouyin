package aisub

import (
	"slices"
	"strings"
	"time"
	"unicode"

	"douyin/internal/media"
)

// Live Korean recognition is opt-in per local request. Never store a prompt or
// audio on the shared service. One short lookback belongs to one playback.
type koreanAudioHistory struct {
	end  time.Duration
	tail []int16
}

func (h *koreanAudioHistory) before(start time.Duration) []int16 {
	if h.end != start {
		return nil
	}
	return h.tail
}

func (h *koreanAudioHistory) observe(chunk media.SubtitlePCM, keep bool) {
	prev := h.before(chunk.Start)
	h.end = chunk.End
	h.tail = nil
	if keep {
		const limit = 3 * media.SubtitleSampleRate
		fresh := chunk.Samples[max(0, len(chunk.Samples)-limit):]
		h.tail = slices.Concat(prev[max(0, len(prev)+len(fresh)-limit):], fresh)
	}
}

type koreanPass struct {
	Enhanced, Overlap, Retry, Replaced bool
	YamnetFrames                       int       `json:"yamnet_frames"`
	MusicFiltered                      bool      `json:"music_filtered"`
	MDXReady                           bool      `json:"mdx_ready"`
	MDXUsed                            bool      `json:"mdx_used"`
	MDXFailed                          bool      `json:"mdx_failed"`
	MDXTimeout                         bool      `json:"mdx_timeout"`
	MDXMillis                          float64   `json:"mdx_ms"`
	YamnetFailed                       bool      `json:"yamnet_failed"`
	Rolling                            bool      `json:"rolling"`
	Speaker                            []float64 `json:"speaker"`
	Quality                            float64   `json:"speaker_quality"`
	Music                              float64   `json:"music_score"`
	Singing                            float64   `json:"singing_score"`
	Speech                             float64   `json:"speech_score"`
	Synthetic                          float64   `json:"synthetic_score"`
	Changed                            bool      `json:"-"`
	Background                         bool      `json:"-"`
	negotiated                         bool      // local Whisper Live accepted the Korean window
}

// A Korean room can have English-speaking guests. A foreign phrase by
// itself is not a reason to discard it. Require an isolated vocal on a
// music-heavy track with weak speech evidence and a song/stock tag.
func (r transcription) backingVocal() bool {
	k := r.Korean
	if k == nil || !k.negotiated || !k.MDXUsed || k.YamnetFailed || k.YamnetFrames < 3 || k.Speech >= .35 || k.Music < .4 || len(r.Segments) != 1 {
		return false
	}
	s := r.Segments[0]
	// Under loud backing music the separated English vocal can also
	// turn into an uncertain string of Korean phonetic approximations.
	if k.Music >= .60 && s.AvgLogprob < -1 && len(strings.Fields(s.Text)) >= 3 {
		return true
	}
	if k.Speech >= .25 {
		return false
	}
	text := strings.TrimRight(s.Text, " .!~。！")
	if k.Music >= .55 && s.AvgLogprob < -.50 && (text == "다음 영상에서 만나요" || text == "시청해 주셔서 감사합니다" || text == "시청해주셔서 감사합니다") {
		return true
	}
	if k.Singing < .025 || len(strings.Fields(text)) < 4 {
		return false
	}
	for _, c := range text {
		if unicode.IsLetter(c) && !unicode.Is(unicode.Latin, c) {
			return false
		}
	}
	return strings.ContainsFunc(text, unicode.IsLetter)
}

// Whisper's silence probability covers the whole window. The local decoder
// can retain a clear phrase after checking both Silero and YAMNet. Only the
// final pass may rely on that decision; previews keep their usual gates.
func (r transcription) cleanKoreanFinal() transcription {
	k := r.Korean
	if r.backingVocal() {
		k.Background = true
		r.Segments, r.Text = nil, ""
		return r
	}
	r.clearKorean = k != nil && k.negotiated && !k.Replaced && !k.YamnetFailed && !k.MusicFiltered &&
		k.YamnetFrames > 0 && k.Speech >= .8 && k.Speech <= 1 && k.Music >= 0 && k.Music < .05
	return r.cleanKoreanSpeech()
}

// Match whisper_korean.py's clear_speech exception in both the fragment
// joiner and the cue builder. Missing decoder scores cannot qualify.
func (r transcription) noSpeech(seg transcriptionSegment) bool {
	if seg.NoSpeech < .8 {
		return false
	}
	return !(r.clearKorean && seg.NoSpeech < .95 && seg.AvgLogprob > -.45 &&
		seg.AvgLogprob < 0 && seg.Compression > 0 && seg.Compression < 1.8)
}

// Work only on a single live Whisper response. A phrase split at a Korean
// particle is easier to translate together, without waiting for more audio.
func (r transcription) cleanKoreanSpeech() transcription {
	if languageCode(r.Language) != "ko" || len(r.Segments) == 0 {
		return r
	}
	out := r.Segments[:0]
	var previous *transcriptionSegment
	for _, seg := range r.Segments {
		seg.Text = strings.TrimSpace(seg.Text)
		if seg.Text == "" || seg.Start < 0 || seg.End <= seg.Start || r.noSpeech(seg) || koreanDecoderLoop(seg) {
			previous = nil
			continue
		}
		if previous != nil && seg.Start >= previous.End && seg.Start <= previous.End+0.12 &&
			seg.End-previous.Start <= 3 && koreanFragment([]Cue{{Text: previous.Text}}) &&
			koreanJoinTiming(time.Duration((seg.Start-previous.Start)*float64(time.Second)), time.Duration((seg.End-seg.Start)*float64(time.Second)), seg.Text) &&
			koreanJoinText(previous.Text, seg.Text, time.Duration((seg.Start-previous.End)*float64(time.Second))) {
			previous.Text += " " + seg.Text
			previous.End = seg.End
			continue
		}
		out = append(out, seg)
		previous = &out[len(out)-1]
	}
	r.Segments = out
	// cues falls back to the response-level text when no segments remain.
	var text strings.Builder
	for i, seg := range out {
		if i > 0 {
			text.WriteByte(' ')
		}
		text.WriteString(seg.Text)
	}
	r.Text = text.String()
	return r
}

func plainKorean(text string) bool {
	hangul := false
	for _, ch := range text {
		if unicode.Is(unicode.Hangul, ch) {
			hangul = true
		} else if !unicode.IsSpace(ch) && !unicode.IsDigit(ch) {
			return false
		}
	}
	return hangul
}

// Music sometimes produces an exact loop well below the general 80-rune
// threshold. Require weak decoder evidence AND implausible syllable density.
// Keep short answers, ordinary repeated phrases and mixed-language lines.
func koreanDecoderLoop(seg transcriptionSegment) bool {
	if seg.AvgLogprob > -1 && seg.NoSpeech < 0.6 && seg.Compression < 2.4 {
		return false
	}
	var syllables []rune
	for _, ch := range seg.Text {
		if ch >= '가' && ch <= '힣' {
			syllables = append(syllables, ch)
		} else if !unicode.IsSpace(ch) && !unicode.IsPunct(ch) {
			return false
		}
	}
	n := len(syllables)
	if n < 16 || float64(n) <= 13*(seg.End-seg.Start) {
		return false
	}
	for width := 1; width <= 12 && 4*width <= n; width++ {
		if n%width == 0 && slices.Equal(syllables[width:], syllables[:n-width]) {
			return true
		}
	}
	return false
}
