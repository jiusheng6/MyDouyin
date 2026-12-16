package aisub

import (
	"context"
	"errors"
	"io"
	"strings"
	"time"
	"unicode"

	"douyin/internal/media"
)

// Only the local Whisper Live service takes short, variable length reads.
// Remote ASR billing, VOD lookahead and other local engines stay unchanged.
type liveSpeechAudio struct {
	subtitleAudio
	first, limit time.Duration
	next         time.Duration
	pending      []int16
}

func newLiveSpeechAudio(audio subtitleAudio, mode string) *liveSpeechAudio {
	a := &liveSpeechAudio{subtitleAudio: audio}
	switch mode {
	case "fast":
		a.first, a.limit = 1200*time.Millisecond, 2*time.Second
	case "precise":
		a.first, a.limit = 2400*time.Millisecond, 4*time.Second
	default:
		a.first, a.limit = 1600*time.Millisecond, 2800*time.Millisecond
	}
	return a
}

func (a *liveSpeechAudio) Read(ctx context.Context, at, length time.Duration) (media.SubtitlePCM, error) {
	if at != a.next {
		a.pending = nil // seek, reconnect or failed chunk skipped
		a.next = at
	}
	limit := int(min(length, a.limit) / pcmFrame)
	if limit < 1 {
		return media.SubtitlePCM{}, io.EOF
	}
	for {
		if err := ctx.Err(); err != nil {
			return media.SubtitlePCM{}, err
		}
		n := len(a.pending)
		want := min(limit, max(int(a.first/pcmFrame), n+int(400*time.Millisecond/pcmFrame)))
		var err error
		if want > n {
			from := at + time.Duration(n)*pcmFrame
			var part media.SubtitlePCM
			part, err = a.subtitleAudio.Read(ctx, from, time.Duration(want-n)*pcmFrame)
			if err != nil && !errors.Is(err, io.EOF) {
				return media.SubtitlePCM{}, err
			}
			if len(part.Samples) == 0 && n == 0 {
				return part, io.EOF
			}
			a.pending = append(a.pending, part.Samples...)
			if len(part.Samples) == 0 {
				err = io.EOF
			}
		}
		buf := a.pending[:min(limit, len(a.pending))]
		cut := speechBoundary(buf, a.first, len(buf) == limit)
		if cut == 0 {
			if err == nil && len(buf) < limit {
				continue
			}
			cut = len(buf)
		}
		a.next = at + time.Duration(cut)*pcmFrame
		// Never re-read the suffix. FLV is sequential and HLS may already
		// have dropped the segment from its sliding playlist.
		a.pending = a.pending[cut:]
		if len(a.pending) > 0 {
			err = nil
		}
		return media.SubtitlePCM{Start: at, End: a.next, Samples: buf[:cut:cut]}, err
	}
}

// A TV mix can have music under a pause. Compare 140ms windows to
// the local speech level. At the deadline prefer a dip near the end
// to cutting straight through a loud syllable.
func speechBoundary(buf []int16, first time.Duration, deadline bool) int {
	const frame = media.SubtitleSampleRate / 50
	minimum := int((first - 400*time.Millisecond) / pcmFrame)
	if len(buf) < minimum+7*frame {
		return 0
	}
	level := rms(buf)
	threshold := max(0.004, min(0.032, level*0.50))
	best, cut := level*0.8, 0
	for end := len(buf); end >= minimum+7*frame; end -= frame {
		v := rms(buf[end-7*frame : end])
		if v <= threshold {
			return end - 4*frame
		}
		if deadline && end >= len(buf)-20*frame && v < best {
			best, cut = v, end-4*frame
		}
	}
	return cut
}

// A music bed can make Whisper loop the same words until its token limit.
// Reject only extreme repetitions in short live windows, never ordinary
// interjections or repeats in song lyrics.
func (r transcription) cleanLiveSpeech() transcription {
	for i, seg := range r.Segments {
		if seg.Compression >= 3 && len([]rune(seg.Text)) > 80 {
			r.Segments[i].Text = ""
		}
	}
	return r
}

// A brief interjection or a jingle is a poor language detector. Stay
// with confirmed Korean for a few live chunks, then sample again.
type liveKorean struct {
	until time.Duration
}

// Conservative lookahead for Korean noun particles and connective endings.
// Punctuation, complete polite endings and other languages pass immediately.
func koreanFragment(cues []Cue) bool {
	if len(cues) == 0 {
		return false
	}
	text := strings.TrimSpace(cues[len(cues)-1].Text)
	for _, suffix := range []string{"은", "는", "을", "를", "에서", "하고", "해서", "니까", "는데", "면", " 그냥", " 어떻게", " 그거", " 줄"} {
		if strings.HasSuffix(text, suffix) {
			return true
		}
	}
	return false
}

func (k *liveKorean) config(cfg Config, at time.Duration) Config {
	if cfg.Language == "" && at < k.until {
		cfg.Language = "ko"
	}
	return cfg
}

func (k *liveKorean) observe(reply transcription, cues []Cue, end time.Duration) {
	if len(cues) == 0 {
		return
	}
	if languageCode(reply.Language) != "ko" {
		k.until = 0
		return
	}
	for _, c := range cues {
		if strings.ContainsFunc(c.Text, func(r rune) bool { return unicode.Is(unicode.Hangul, r) }) {
			k.until = end + 16*time.Second
			return
		}
	}
}
