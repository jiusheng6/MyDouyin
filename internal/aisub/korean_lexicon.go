package aisub

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Only single Korean words are eligible. Don't rewrite names, substrings,
// mixed-language tokens, or an independent ambiguous word based on phonetics.
type koreanLexicon map[string]string

// The complete idiom constrains a homophone that is otherwise a verb
// used to describe wind. Never correct the isolated word.
var koreanEnvy = regexp.MustCompile(`(^|[\s,.!?])불어오면( 지는 거(?:야|지|예요|죠|다))([\s,.!?]|$)`)

// Before the copula 차례인 means "whose turn it is". Do not change
// the imperative 차려 (get ready), or a name containing the same sound.
var koreanTurn = regexp.MustCompile(`(^|[ ,])차려인( (?:것|거|줄)(?:[ ,.!?]|$))`)

var koreanWord = regexp.MustCompile(`[\pL\pM\pN_]+`)
var koreanSpelling = regexp.MustCompile(`^[가-힣]{2,20}$`)

func loadKoreanLexicon(dir string) koreanLexicon {
	lex := koreanLexicon{
		"꼬바로우": "꿔바로우", "꺼바로우": "꿔바로우",
		"꿔바로오": "꿔바로우", "방역목": "방명록",
		"마라샹궈우": "마라샹궈", "마라샹꿔": "마라샹궈",
		"마라샹구어": "마라샹궈", "마라상궈": "마라샹궈",
		"시그니쳐": "시그니처", "리엑션": "리액션", "컨텐츠": "콘텐츠",
		"챗팅": "채팅", "체팅": "채팅", "챗팅창": "채팅창", "체팅창": "채팅창",
		"메세지": "메시지", "이모티컨": "이모티콘", "렝크": "랭크", "렝겜": "랭겜",
		"해드셋": "헤드셋", "해드폰": "헤드폰", "딜래이": "딜레이",
	}
	if dir == "" {
		return lex
	}
	f, err := os.Open(filepath.Join(dir, "korean_terms.tsv"))
	if err != nil {
		return lex
	}
	defer f.Close()
	info, err := f.Stat()
	if err == nil && info.Mode().IsRegular() && info.Size() <= 64<<10 {
		lex.read(io.LimitReader(f, 64<<10))
	}
	return lex
}

func (lex koreanLexicon) read(r io.Reader) {
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		src, dst, ok := strings.Cut(strings.TrimPrefix(sc.Text(), "\uFEFF"), "\t")
		if ok && koreanSpelling.MatchString(src) && koreanSpelling.MatchString(dst) {
			lex[src] = dst
		}
	}
}

func (lex koreanLexicon) correct(line string) string {
	line = koreanTurn.ReplaceAllString(line, "${1}차례인$2")
	line = koreanEnvy.ReplaceAllString(line, "${1}부러우면$2$3")
	return koreanWord.ReplaceAllStringFunc(line, func(word string) string {
		if dst, ok := lex[word]; ok {
			return dst
		}
		if utf8.RuneCountInString(word) >= 3 {
			for _, particle := range []string{
				"에서도", "에서만", "이에요", "이랑", "이야", "예요", "하고", "까지", "으로", "부터", "에서", "에도", "에는",
				"에", "만", "이", "가", "은", "는", "을", "를", "도", "랑", "와", "과", "야", "요",
			} {
				if stem, ok := strings.CutSuffix(word, particle); ok {
					if dst, ok := lex[stem]; ok {
						return dst + particle
					}
				}
			}
		}
		return word
	})
}
