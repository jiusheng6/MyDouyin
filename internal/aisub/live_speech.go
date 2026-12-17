package aisub

import (
	"context"
	"errors"
	"io"
	"slices"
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
	adaptive     bool
	pending      []int16
	preview      func(context.Context, media.SubtitlePCM)
	playhead     func() time.Duration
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

// Only extend a balanced Korean turn when the decoder already has the
// full window in hand. A pause can still end the turn at the first probe.
func (a *liveSpeechAudio) koreanWindow(lead time.Duration, single bool) time.Duration {
	const extended = 4 * time.Second
	if _, ok := a.subtitleAudio.(*liveAheadAudio); ok && !single &&
		a.limit == 2800*time.Millisecond && lead >= extended {
		return extended
	}
	return a.limit
}

func (a *liveSpeechAudio) Read(ctx context.Context, at, length time.Duration) (media.SubtitlePCM, error) {
	if at != a.next {
		a.pending = nil // seek, reconnect or failed chunk skipped
		a.next = at
	}
	limit := int(min(length, a.koreanWindow(length, false)) / pcmFrame)
	if limit < 1 {
		return media.SubtitlePCM{}, io.EOF
	}
	preview := a.preview
	for {
		if err := ctx.Err(); err != nil {
			return media.SubtitlePCM{}, err
		}
		n := len(a.pending)
		// A short, complete reply should not have to wait for a full
		// phrase. Probe early, then check every 200ms as audio arrives.
		want := min(limit, max(int(a.first/2/pcmFrame), n+int(200*time.Millisecond/pcmFrame)))
		var err error
		if want > n {
			from := at + time.Duration(n)*pcmFrame
			var part media.SubtitlePCM
			need := time.Duration(want-n) * pcmFrame
			if hls, ok := a.subtitleAudio.(*liveAheadAudio); ok && a.playhead != nil &&
				time.Duration(n)*pcmFrame >= a.first && len(hls.blocks) == 0 && hasSpeechEnergy(a.pending) {
				// Preserve the full phrase when well ahead. Near the playhead
				// leave a second for ASR and translation instead of blocking
				// indefinitely on the next segment of an existing utterance.
				budget := max(80*time.Millisecond, from-a.playhead()-time.Second)
				part, err = hls.readUntil(ctx, from, need, time.After(budget))
				if err == nil && len(part.Samples) < want-n {
					limit = n + len(part.Samples)
				}
			} else {
				part, err = a.subtitleAudio.Read(ctx, from, need)
			}
			if err != nil && !errors.Is(err, io.EOF) {
				return media.SubtitlePCM{}, err
			}
			if len(part.Samples) == 0 && n == 0 {
				return part, io.EOF
			}
			a.pending = append(a.pending, part.Samples...)
			if len(part.Samples) == 0 && n < limit {
				err = io.EOF
			}
		}
		buf := a.pending[:min(limit, len(a.pending))]
		// A soft pre-roll can use up most of the first window and strand
		// the predicate of a long sentence in the next one. Keep its timing.
		balanced := a.adaptive && a.preview != nil && a.limit == 2800*time.Millisecond
		cut := 0
		if balanced && err == nil {
			cut = quietLead(buf)
		}
		// Only spend already buffered audio on a continuing Korean turn.
		// A natural pause, a late playhead or a short read still ends it now.
		if cut == 0 && balanced && err == nil && len(buf) == limit &&
			limit == int(a.limit/pcmFrame) && a.playhead != nil && at-a.playhead() >= time.Second &&
			speechBoundary(buf, a.first, false) == 0 && lateSpeechAttack(buf) == 0 {
			if hls, ok := a.subtitleAudio.(*liveAheadAudio); ok && len(hls.blocks) >= 6 {
				limit = int(4 * time.Second / pcmFrame)
				continue
			}
		}
		if cut == 0 {
			cut = speechBoundary(buf, a.first, len(buf) == limit)
		}
		if cut == 0 {
			if err == nil && len(buf) < limit {
				// Keep reading the entire phrase while a local preview runs.
				// Short replies and pauses go straight to the final decoder.
				if preview != nil && len(buf) >= int(1200*time.Millisecond/pcmFrame) &&
					time.Duration(limit-len(buf))*pcmFrame >= 750*time.Millisecond && hasSpeechEnergy(buf) {
					probe, cancel := context.WithTimeout(ctx, time.Second)
					defer cancel()
					preview(probe, media.SubtitlePCM{Start: at, End: at + time.Duration(len(buf))*pcmFrame, Samples: buf[:len(buf):len(buf)]})
					preview = nil
				}
				continue
			}
			cut = len(buf)
		}
		// At a hard deadline a new voice may have just started over a
		// steady music bed. Carry its attack into the next buffered read.
		if len(buf) == limit && a.preview != nil && err == nil && a.limit == 2800*time.Millisecond {
			if _, ok := a.subtitleAudio.(*liveAheadAudio); ok {
				if onset := lateSpeechAttack(buf); onset > 0 && onset < cut {
					cut = onset
				}
			}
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

// Return a separate, timestamped piece of room tone before the first
// sustained voice. Never drop samples, cut a breath inside speech, or
// interpret an isolated click as the start of a phrase.
func quietLead(buf []int16) int {
	const frame = media.SubtitleSampleRate / 25
	if len(buf) < 20*frame || len(buf) > 40*frame {
		return 0
	}
	for i := 0; i+4*frame <= len(buf); i += frame {
		if rms(buf[i:i+frame]) < .010 {
			continue
		}
		if i >= 15*frame && rms(buf[i:i+2*frame]) >= .035 && rms(buf[i+2*frame:i+4*frame]) >= .035 {
			return i - 4*frame
		}
		break
	}
	return 0
}

// Keep a late, sustained level jump together. Compare to a full second
// of background and require energy in multiple frames, never a lone clap.
// The retained 160 ms protects quiet consonants at the start of a sentence.
func lateSpeechAttack(buf []int16) int {
	const frame = media.SubtitleSampleRate / 25
	if len(buf) < 60*frame {
		return 0
	}
	start := len(buf) - 30*frame
	base := rms(buf[start-25*frame : start])
	if base < .01 || rms(buf[len(buf)-5*frame:]) < 1.6*base {
		return 0
	}
	for i := start; i+5*frame <= len(buf); i += frame {
		if rms(buf[i:i+frame]) < 2.1*base {
			continue
		}
		strong := 0
		for j := i; j < i+5*frame; j += frame {
			if rms(buf[j:j+frame]) > 1.55*base {
				strong++
			}
		}
		if strong >= 4 {
			return i - 4*frame
		}
	}
	return 0
}

// Look for a pause over the local background, including music. The
// upper quartile of the last second's 20ms levels gives a reference
// that won't jump with a loud clap or a brief notification sound.
func speechBoundary(buf []int16, first time.Duration, deadline bool) int {
	const frame = media.SubtitleSampleRate / 50
	if len(buf) < max(int(first/2/pcmFrame), 12*frame) {
		return 0
	}
	early := len(buf) < int(first/pcmFrame)
	if !hasSpeechEnergy(buf) {
		if early {
			return 0
		}
		// Keep enough of the tail for speech just starting at this probe.
		return len(buf) - 8*frame
	}
	var levels [50]float64
	n := min(len(levels), len(buf)/frame)
	for i := range n {
		end := len(buf) - i*frame
		levels[i] = rms(buf[end-frame : end])
	}
	slices.Sort(levels[:n])
	level := levels[n*3/4]
	// Soft syllables often follow a loud stressed vowel. A relative dip
	// alone is not enough while the quieter speaker is still audible.
	pause, threshold := 10*frame, min(0.010, level*0.32)
	if early {
		// A breath between words is not enough to end a short reply.
		pause, threshold = 12*frame, min(0.010, level*0.25)
	}
	for end := len(buf); end >= max(pause, len(buf)-10*frame); end -= frame {
		// Require both halves to be quiet. A near-zero packet at one end
		// must not turn a much shorter breath into a sentence boundary.
		mid := end - pause/2
		if max(rms(buf[end-pause:mid]), rms(buf[mid:end])) <= max(0.003, threshold) {
			return mid
		}
	}
	if !deadline {
		return 0
	}
	// On continuous speech favour a short dip between syllables near
	// the deadline. Keep the full window if there's no meaningful dip.
	best, cut := level*0.65, 0
	for end := len(buf); end >= max(3*frame, len(buf)-20*frame); end -= frame {
		if v := rms(buf[end-3*frame : end]); v < best {
			best, cut = v, end-3*frame/2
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
