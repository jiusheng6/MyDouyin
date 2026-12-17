package aisub

import (
	"strings"
	"time"
	"unicode/utf8"
)

// Korean often puts the main verb at the very end. Only treat a short,
// unfinished clause as an invitation to join, never a full question or reply.
func koreanOpenClause(text string) bool {
	if !plainKorean(text) || utf8.RuneCountInString(text) < 3 {
		return false
	}
	// A trailing pronoun can be a postposed subject ("I do, I do").
	if strings.HasSuffix(text, " 나는") || strings.HasSuffix(text, " 저는") || strings.HasSuffix(text, " 너는") {
		return false
	}
	if koreanFragment([]Cue{{Text: text}}) {
		return true
	}
	for _, ending := range []string{"처럼", "같은", " 거의", " 이게", " 이런거", " 그런거", "이랑", "랑", "다가", "면서", "라서", "어서", "아서", "지만", "려고", "가지고", "한테", " 때문에", " 근데", " 진짜", " 너무", " 계속", " 무슨", " 이런", " 그런", " 이렇게", " 어떤", " 보고", " 먹고", " 하고", " 갖고"} {
		if strings.HasSuffix(text, ending) {
			return true
		}
	}
	return false
}

func koreanContinuation(a, b Cue) bool {
	if b.Start < a.End || b.Start-a.End > 220*time.Millisecond || b.End <= b.Start ||
		b.End-a.Start > 5500*time.Millisecond || a.Text == b.Text ||
		utf8.RuneCountInString(a.Text)+utf8.RuneCountInString(b.Text) > 48 ||
		!koreanOpenClause(a.Text) || !plainKorean(strings.TrimRight(b.Text, ".!?。！？")) {
		return false
	}
	first, _, _ := strings.Cut(strings.TrimRight(b.Text, ".!?。！？"), " ")
	switch first {
	case "네", "아니", "아니요", "응", "어", "아", "맞아", "잠깐", "안녕하세요", "감사합니다", "근데", "그런데", "어쨌든", "야", "와":
		return false
	}
	// Avoid attaching a hanging subject to an already long clause.
	if strings.HasSuffix(a.Text, "는데") && (strings.HasSuffix(b.Text, " 나도") || strings.HasSuffix(b.Text, " 저도")) {
		return false
	}
	return true
}

// No waiting for the next audio chunk. If the stream has decoded ahead, a
// fragment still in the future can be replaced before display. A delayed
// translation for its old text can no longer match SetTranslation's key.
func (s *CueStore) appendKorean(in []Cue, at time.Duration, contiguous bool) ([]Cue, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n := len(s.cues); n > 0 && contiguous && len(in) > 0 {
		prev := s.cues[n-1]
		if prev.Start >= at+350*time.Millisecond && koreanContinuation(prev, in[0]) {
			in[0].Start = prev.Start
			in[0].Text = prev.Text + " " + in[0].Text
			s.cues = s.cues[:n-1]
		}
	}
	out := in[:0]
	for _, cue := range in {
		if n := len(out); n > 0 && koreanContinuation(out[n-1], cue) {
			out[n-1].End = cue.End
			out[n-1].Text += " " + cue.Text
		} else {
			out = append(out, cue)
		}
	}
	return out, s.appendLocked(out)
}
