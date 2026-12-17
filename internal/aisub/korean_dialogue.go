package aisub

import (
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// These pairs form one predicate even across a short breath. Match both
// sides of the actual boundary (the newline), not just a common last syllable.
// Keep the source words as spoken. In particular, 지 마 and 지 않아 can
// reverse the meaning of the preceding words.
var koreanComplement = regexp.MustCompile(
	`기\n때문|고\n(?:싶|있|계시|계셔|계세|나서)|지\n(?:않|못하|못했|말[고자아]|마(?:요|세요)?(?: |$))` +
		`| (?:수|수가|수도|수는)\n(?:있|없)| (?:거|것|것만)\n같| (?:줄|줄은)\n(?:알|몰|모르)` +
		`| 게\n(?:(?:더|훨씬|제일) )?(?:나아|낫|좋|맞아|아니[야라에었])` +
		`|(?:지|진) 말고\n(?:일단|먼저|그냥|다시|좀)|(?:여기|저기|거기)나\n[^ ]+에서` +
		`|도\n(?:돼|되|될)|[0-9]\n(?:그리고 )?(?:하나|한 개)만 (?:주|해|보내)`)

// A short reported predicate can follow a named topic after a breath.
// Keep this exception narrow: a question or a new speaker starts a turn.
var koreanReportedPredicate = regexp.MustCompile(`^[가-힣A-Za-z0-9]{0,12}(?:오빠|언니|누나|형|님|씨)(?:은|는)\n[가-힣]{1,7}(?:대요?|래요?)[.!。！]?$`)

var koreanAddress = regexp.MustCompile(`^[가-힣A-Za-z0-9]{1,12}(?:오빠|누나|형님|님|언니)(?: |$)`)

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
	for _, ending := range []string{"처럼", "같은", " 거의", " 이게", " 이런거", " 그런거", "이랑", "랑", "다가", "면서", "라서", "어서", "아서", "지만", "려고", "가지고", "한테", " 때문에", " 근데", " 진짜", " 너무", " 계속", " 좀 더", " 조금 더", " 훨씬 더", " 무슨", " 이런", " 그런", " 이렇게", " 어떤", " 보고", " 먹고", " 하고", " 갖고"} {
		if strings.HasSuffix(text, ending) {
			return true
		}
	}
	return false
}

func koreanNewTurn(text string) bool {
	first, _, _ := strings.Cut(text, " ")
	switch first {
	case "네", "아니", "아니요", "응", "어", "아", "맞아", "잠깐", "안녕하세요", "감사합니다", "근데", "그런데", "어쨌든", "야", "와",
		"아뇨", "웅", "넵", "알겠어", "알겠어요", "고마워", "고마워요", "맞아요", "그렇죠", "안녕":
		return true
	}
	return koreanNewTopic.MatchString(text) || koreanCourtesy.MatchString(text)
}

func koreanContinuation(a, b Cue) bool {
	return a.Start < a.End && b.End > b.Start && b.End-a.Start <= 5500*time.Millisecond &&
		koreanJoinTiming(b.Start-a.Start, b.End-b.Start, b.Text) &&
		koreanJoinText(a.Text, b.Text, b.Start-a.End)
}

// Joining moves the second line to the start of the first. Avoid revealing
// the next clause several seconds early, including a chain of short joins.
// A clipped predicate ending like "그래" still belongs with its lead-in.
func koreanJoinTiming(advance, tail time.Duration, text string) bool {
	return advance <= 1200*time.Millisecond ||
		advance <= 2*time.Second && tail <= 500*time.Millisecond &&
			utf8.RuneCountInString(strings.TrimRight(text, ".!?。！？")) <= 3
}

func koreanJoinText(a, b string, gap time.Duration) bool {
	if gap < 0 || gap > 550*time.Millisecond ||
		utf8.RuneCountInString(a)+utf8.RuneCountInString(b) > 48 ||
		strings.ContainsAny(a, "\r\n") || strings.ContainsAny(b, "\r\n") {
		return false
	}
	left := strings.TrimRight(a, ",，")
	right := strings.TrimRight(b, ".!?。！？")
	if !plainKorean(left) || !plainKorean(right) || left == right {
		return false
	}
	if gap > 220*time.Millisecond && koreanReportedPredicate.MatchString(left+"\n"+b) {
		return true
	}
	if gap > 360*time.Millisecond {
		return false
	}
	if koreanComplement.MatchString(left + "\n" + right) {
		return true
	}
	if gap > 220*time.Millisecond || koreanNewTurn(right) {
		return false
	}
	if right == "그래" || right == "그래요" {
		// A short 그래 is often a reply. Only join a clipped reason at a
		// hard cut where Whisper could drop the 서 in 기운이 없어서 그래.
		if strings.ContainsAny(b, "?？") {
			return false
		}
		return koreanReasonEnding.MatchString(left) ||
			gap <= 140*time.Millisecond && koreanClippedReason.MatchString(left)
	}
	// A final topic particle in a vocative starts a new address.
	// E.g. "싫어하는데 / ○○오빠 오늘…" need not share one subtitle.
	if strings.HasSuffix(left, "는데") && koreanAddress.MatchString(right) {
		return false
	}
	if !koreanOpenClause(left) && left != "나는" && left != "저는" && left != "너는" {
		return false
	}
	// Avoid attaching a hanging subject to an already long clause.
	if strings.HasSuffix(left, "는데") && (strings.HasSuffix(right, " 나도") || strings.HasSuffix(right, " 저도")) {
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
