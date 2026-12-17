package aisub

import (
	"context"
	"log"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"douyin/internal/media"
)

// One speculative translation can be displayed while the rest of the same
// speech window arrives. Only full windows enter the store and dialogue history.
type livePreviewJob struct {
	ctx     context.Context
	start   time.Duration
	cue     Cue
	changed bool
}

type livePreview struct {
	start     time.Duration
	cue       Cue
	preceding []string
	until     time.Time
	final     bool
}

func (s *subtitleSession) previewSpeech(ctx context.Context, cfg Config, terms koreanLexicon, pcm media.SubtitlePCM) {
	s.mu.Lock()
	at, paused, stats, ready := s.at, s.paused, s.status.Metrics, s.liveMTReady
	s.mu.Unlock()
	if paused || pcm.Start-at > 750*time.Millisecond || at-pcm.End > 300*time.Millisecond ||
		!ready && stats.MT == 0 ||
		stats.ASR > 650*time.Millisecond || stats.MT > 550*time.Millisecond {
		return
	}
	// The final decoder owns the rolling speaker and audio state. The PCM
	// prefix and lookback are immutable, but process updates its voice center.
	voice := s.voice
	voice.center = slices.Clone(voice.center)
	previous := s.koreanAudio.before(pcm.Start)
	go func() {
		// A burst of buffered PCM normally finishes the read before this
		// timer. Neither model should spend any time on that prefix.
		if !sleepContext(ctx, 120*time.Millisecond) {
			return
		}
		reply, err := transcribeWindow(ctx, nil, cfg, pcm.Samples, true, previous)
		if err != nil || ctx.Err() != nil || languageCode(reply.Language) != "ko" {
			return
		}
		reply = reply.cleanLiveSpeech().cleanKoreanSpeech()
		voice.process(&reply, pcm.Start, pcm.End)
		cue, ok := koreanPreview(reply, pcm)
		if !ok {
			return
		}
		cue.Text = terms.correct(cue.Text)
		job := livePreviewJob{ctx: ctx, start: pcm.Start, cue: cue, changed: reply.Korean != nil && reply.Korean.Changed}
		select {
		case s.previews <- job:
		default: // Cold or busy translator. Leave its queue for finals only.
		}
	}()
}

// Do not guess the missing verb of an open clause or translate a syllable
// cut in half. Prefer a complete sentence or a confident conversational ending.
func koreanPreview(r transcription, pcm media.SubtitlePCM) (Cue, bool) {
	if len(r.Segments) == 0 {
		return Cue{}, false
	}
	first := r.Segments[0]
	if first.AvgLogprob < -0.65 || first.NoSpeech >= .35 || first.Compression >= 2.2 {
		return Cue{}, false
	}
	if k := r.Korean; k != nil && (k.Background || k.MusicFiltered || k.Singing >= .15 || k.Synthetic >= .45) {
		return Cue{}, false
	}
	r.Segments = r.Segments[:1]
	cues := r.cues(pcm)
	if len(cues) == 0 {
		return Cue{}, false
	}
	cue := cues[0]
	text := strings.TrimRight(cue.Text, ".!?。！？")
	if !plainKorean(text) || koreanOpenClause(text) {
		return Cue{}, false
	}
	if n := utf8.RuneCountInString(text); n < 4 {
		// A short reply needs an explicit sentence ending and a quiet tail.
		// A single syllable or an unfinished word is too easy to misread.
		if n < 2 || text == cue.Text || first.AvgLogprob < -.4 || first.NoSpeech > .2 ||
			pcm.End-cue.End < 100*time.Millisecond {
			return Cue{}, false
		}
	}
	last, _ := utf8.DecodeLastRuneInString(text)
	if text == cue.Text && !strings.ContainsRune("요다죠네까야어해래지아돼봐줘", last) {
		return Cue{}, false
	}
	return cue, true
}

func (s *subtitleSession) translatePreview(t translator, history liveTranslationHistory, job livePreviewJob) {
	if job.ctx.Err() != nil {
		return
	}
	if job.changed {
		history = liveTranslationHistory{}
	}
	preceding := history.preceding(job.cue, t.cfg.LiveTranslation == "single")
	values, err := t.translate(job.ctx, []Cue{job.cue}, preceding, "ko")
	if err != nil || len(values) != 1 || values[0] == "" {
		return
	}
	s.mu.Lock()
	at := s.at
	if job.ctx.Err() != nil || s.paused || at-job.cue.End > 750*time.Millisecond {
		s.mu.Unlock()
		return
	}
	job.cue.Translated = values[0]
	s.preview = livePreview{start: job.start, cue: job.cue, preceding: preceding, until: time.Now().Add(3 * time.Second)}
	s.mu.Unlock()
	log.Printf("aisub: live Korean preview ready_vs_start=%s", (at - job.cue.Start).Round(time.Millisecond))
	s.notify()
}

func (p *livePreview) finish(start time.Duration, final []Cue, now time.Time) {
	if p.cue.Translated == "" {
		return
	}
	if !now.Before(p.until) || start != p.start || len(final) == 0 ||
		!strings.HasPrefix(final[0].Text, strings.TrimRight(p.cue.Text, ".!?。！？")) {
		*p = livePreview{}
		return
	}
	// Bridge the short wait for a matching final translation. Don't briefly
	// revert to Korean between two Chinese lines, or hide a corrected source.
	p.final = final[0].Text == p.cue.Text
	// The full decoder may have found a later onset than the partial window.
	p.cue.Start, p.cue.End = final[0].Start, final[0].End
	p.until = now.Add(500 * time.Millisecond)
}

// A preview is reusable only for its own confirmed line and the identical
// translation prompt. nil denotes single-line mode, unlike an empty history.
func (p livePreview) translation(cue Cue, preceding []string, now time.Time) string {
	if p.final && now.Before(p.until) && cue.Start == p.cue.Start && cue.End == p.cue.End &&
		cue.Text == p.cue.Text && (p.preceding == nil) == (preceding == nil) && slices.Equal(p.preceding, preceding) {
		return p.cue.Translated
	}
	return ""
}

func (p *livePreview) active(at time.Duration, current Cue, ok bool, now time.Time) (Cue, bool) {
	if p.cue.Translated == "" {
		return Cue{}, false
	}
	if !now.Before(p.until) || at-p.start > 4500*time.Millisecond ||
		ok && current.Start >= p.start && (current.Translated != "" || current.Start >= p.cue.End) {
		*p = livePreview{}
		return Cue{}, false
	}
	return p.cue, at >= p.cue.Start
}
