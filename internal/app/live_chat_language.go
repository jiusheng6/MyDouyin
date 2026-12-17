package app

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const liveChatSourceLimit = 240
const liveChatKoreanEmotes = `[ㅋㅎㅠㅜ]|하{2,}|히{2,}|헤{2,}`

var (
	liveChatHandles        = regexp.MustCompile(`^(?:[@＠][^:：,，、]*[:：,，、]?)+`)
	liveChatLink           = regexp.MustCompile(`(?i)^(?:[a-z]+://|www\.|(?:[\w-]+\.)+[a-z]{2,}(?:[/?#:]|$))`)
	liveChatReaction       = regexp.MustCompile(`(?i)^(?:` + liveChatKoreanEmotes + `|[wｗ]{2,}|h{2,}|k{3,}|(?:ha|he){2,}|lol)+$`)
	liveChatKoreanReaction = regexp.MustCompile(`^(?:` + liveChatKoreanEmotes + `|와우|우와|와|헐|헉|[^\pL\pN@＠#＃])+$`)
	liveChatReactionZH     = strings.NewReplacer(
		"와우", "哇哦", "우와", "哇", "와", "哇", "헐", "天哪", "헉", "天哪",
		"ㅋ", "哈", "하", "哈", "ㅎ", "嘿", "헤", "嘿", "히", "嘻", "ㅠ", "呜", "ㅜ", "呜",
	)
)

func validLiveChatText(text string, limit int) bool {
	return len(text) <= limit*utf8.UTFMax && utf8.ValidString(text) &&
		utf8.RuneCountInString(text) <= limit && !strings.ContainsRune(text, 0)
}

// Only translate whole reactions locally. In a sentence 와 can also mean
// "come" or "and". Keep the viewer's punctuation, spacing and emoji intact.
func liveChatReactionTranslation(text string) string {
	text = strings.TrimSpace(text)
	if !validLiveChatText(text, liveChatSourceLimit) || !liveChatKoreanReaction.MatchString(text) {
		return ""
	}
	translated := liveChatReactionZH.Replace(text)
	if translated == text {
		return ""
	}
	return translated
}

// Ignore handles, links and punctuation when deciding whether there's speech.
// Keep them in the model input, along with names and the viewer's spacing.
func liveChatSource(text string) string {
	text = strings.TrimSpace(text)
	if !validLiveChatText(text, liveChatSourceLimit) {
		return ""
	}
	var letters strings.Builder
	for word := range strings.FieldsSeq(text) {
		if strings.HasPrefix(word, "@") || strings.HasPrefix(word, "＠") {
			// Replies can begin immediately after a handle, e.g. @민지:안녕.
			word = strings.TrimPrefix(word, liveChatHandles.FindString(word))
		}
		if strings.ContainsAny(word, ".:") && liveChatLink.MatchString(word) {
			continue
		}
		for _, r := range word {
			if unicode.IsLetter(r) && !unicode.Is(unicode.Han, r) {
				letters.WriteRune(r)
			}
		}
	}
	if letters.Len() == 0 || liveChatReaction.MatchString(letters.String()) {
		return ""
	}
	return text
}

// The drawer targets Chinese. A reply with no Han characters would add
// a second untranslated line, even when the model changed punctuation.
func liveChatResult(source, translated string) string {
	source = strings.TrimSpace(source)
	translated = strings.TrimSpace(translated)
	if source == "" || translated == source || !validLiveChatText(translated, 2*liveChatSourceLimit) {
		return ""
	}
	for _, r := range translated {
		if unicode.Is(unicode.Han, r) {
			return translated
		}
	}
	return ""
}
