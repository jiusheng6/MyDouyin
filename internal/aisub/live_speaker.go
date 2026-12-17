package aisub

import (
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// The reference is local to a single playback. A frequent, clear voice is
// evidence, not an identity. Never discard ordinary conversations on distance
// alone, or share this state between rooms using the same Whisper process.
type liveSpeaker struct {
	center    []float64
	count     int
	seen, end time.Duration
	guest     []float64
	last      string
}

func normalizeVoice(v []float64) bool {
	var sum float64
	for _, value := range v {
		sum += value * value
	}
	if !(sum > 0.5 && sum < 1.5) {
		return false
	}
	scale := 1 / math.Sqrt(sum)
	for i := range v {
		v[i] *= scale
	}
	return true
}

func (h *liveSpeaker) process(r *transcription, start, end time.Duration) {
	k := r.Korean
	if start < h.end || start-h.seen > 60*time.Second {
		*h = liveSpeaker{}
	}
	if start != h.end {
		h.last = ""
	}
	h.end = end
	if k == nil || r.Text == "" {
		h.last = ""
		if k != nil {
			k.Speaker = nil
		}
		return
	}
	v := k.Speaker
	k.Speaker = nil
	if len(v) == 192 && k.Quality >= 0.65 && normalizeVoice(v) {
		h.observe(k, v, end)
	}
	if k.Background {
		r.Text, r.Segments, h.last = "", nil, ""
		return
	}
	if k.Rolling && !k.Changed && len(r.Segments) > 0 {
		first := &r.Segments[0]
		if text := trimLookback(h.last, first.Text); text != first.Text {
			first.Text = text
			*r = r.cleanKoreanSpeech()
		}
	}
	h.last = r.Text
}

func (h *liveSpeaker) observe(k *koreanPass, v []float64, end time.Duration) {
	// A song or a game announcement cannot become the initial reference.
	clearVoice := k.Singing < .08 && k.Synthetic < .15 && (k.YamnetFrames == 0 || k.Speech >= .20)
	var cosine float64
	for i, c := range h.center {
		cosine += c * v[i]
	}
	if len(h.center) == 0 || (h.count < 3 && cosine < .14) {
		if clearVoice {
			h.center, h.count, h.seen = slices.Clone(v), 1, end
		}
		return
	}
	if cosine >= .40 {
		k.Changed, h.guest = h.guest != nil, nil
		if clearVoice {
			alpha := 1 / float64(min(h.count+1, 6))
			for i := range v {
				h.center[i] += alpha * (v[i] - h.center[i])
			}
			normalizeVoice(h.center)
			h.count++
			h.seen = end
		}
		return
	}
	if h.count < 3 || cosine >= .14 {
		return
	}
	if (k.Music >= .60 && (k.Singing >= .08 || k.Speech < .08)) || k.Synthetic >= .55 {
		k.Background = true
		return
	}
	// Preserve guests and ambiguous audio but never append them to the host.
	var last float64
	for i, c := range h.guest {
		last += c * v[i]
	}
	k.Changed, h.guest = last < .14, slices.Clone(v)
}

// Only trim a substantial exact suffix at an aligned join, never a standalone
// repeated answer, an interjection, or partial words.
func trimLookback(previous, text string) string {
	prev, now := strings.Fields(previous), strings.Fields(text)
	for n := min(len(prev), len(now)-1, 6); n >= 2; n-- {
		if slices.Equal(prev[len(prev)-n:], now[:n]) && now[0] != now[1] {
			match := strings.Join(now[:n], "")
			if plainKorean(match) && utf8.RuneCountInString(match) >= 4 {
				return strings.Join(now[n:], " ")
			}
		}
	}
	return text
}
