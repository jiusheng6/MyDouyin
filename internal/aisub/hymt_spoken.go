package aisub

import (
	"regexp"
	"strconv"
	"strings"
)

// A cue that trails off in the middle of a word can strand a homophone
// in the following cue (방... / 송을, 단... / 축을). Reconstruct a short,
// closed list of stream terms only at an explicit cut and only when the
// second half carries a particle. Never carry forward an entire sentence.
var (
	koreanPrizeRow      = regexp.MustCompile(`^(?:[0-9]+등(?:이|은)?\s*[0-9]+[, ]+)+[0-9]+등(?:이|은)?\s*[0-9]+[.! ]*$`)
	koreanPrizeUnit     = regexp.MustCompile(`[0-9]+등.{0,6}상금.{0,15}만\s*원`)
	koreanCutTerm       = regexp.MustCompile(`(?:^| )(왜 )?(방|후|연|단|채|팬|시|마이)(?:\.{2,}|[…-]+)\n([가-힣]{1,2}?)(?:이|가|을|를|은|는|으로|로|에|도|만|까지|부터)(?:[ ,?!….-]|$)`)
	koreanCloseTime     = regexp.MustCompile(`((?:^| )오늘\s*)5방종(\s*(?:은|이)?\s*몇\s*시)`)
	koreanTendency      = regexp.MustCompile(`^편(?:이야|이에요|입니다|이죠|이지|인데|인가요)[.!?~… ]*$`)
	koreanModifier      = regexp.MustCompile(`[가-힣](?:는|은)$`)
	koreanPartialNumber = regexp.MustCompile(`^[0-9]{2,6}(?:을|를|만|이|가|은|는)[.…-]+$`)
	koreanAddressAlone  = regexp.MustCompile(`^(뭐야[, ]+|아[, ]+|그리고 )?(@?[A-Za-z0-9_]{2,12}|[가-힣]{2,3})( ?)(오빠|언니|누나|형님)(만의?|[ ,]+반가[-…]+)?[.?!~… ]*$`)
	koreanAddressOther  = regexp.MustCompile(`^(?:우리|저희|사촌|친척|동네|옆집|진짜|잠깐|뭐야|아니|저기|어서|여기|그냥|맞아|어디|제발|알았어|미안해|고마워|안녕|어머|왜요)$`)
	koreanPossessive    = regexp.MustCompile(`^(오빠|언니|누나|형) ((?:다리|손|얼굴|사진|목소리|머리|팔)(?:이?라고|냐고)[?？]+)$`)
	koreanOnly          = regexp.MustCompile(`(?:^| )(@?[가-힣A-Za-z0-9_]{1,12}\s*(?:오빠|언니|형님|님|누나|씨)|나|너|우리|당신|저)만$`)
	koreanNickname      = regexp.MustCompile(`(^| )닉(이|은|을)([ ,.!?]|$)`)
	koreanHandleContext = regexp.MustCompile(`닉(?:이|을|은) .{0,12}(?:맞|닮|바꾸|바꿔|변경|같|비슷|다르|겹치)`)
	koreanDedication    = regexp.MustCompile(`^위한(?: |$|[.…-])`)
)

func koreanSpokenInput(last, text string) string {
	if strings.ContainsAny(text, "\n\r") {
		return text
	}
	if m := koreanCutTerm.FindStringSubmatch(last + "\n" + text); m != nil {
		switch m[2] + m[3] {
		case "방송", "방종", "후원", "연장", "단축", "채팅", "팬가입", "시간", "마이크":
			return m[1] + m[2] + text
		}
	}
	if koreanDedication.MatchString(text) {
		if m := koreanOnly.FindStringSubmatch(last); m != nil {
			return m[1] + "만을 " + text
		}
	}
	if m := koreanPossessive.FindStringSubmatch(text); m != nil {
		return m[1] + "의 " + m[2]
	}
	// 오방종 = 오늘 방송 종료. Do not rewrite an actual numeric time
	// (5시 방종), a standalone count, a name or part of a larger number.
	text = koreanCloseTime.ReplaceAllString(text, "${1}방종$2")
	if koreanHandleContext.MatchString(text) {
		text = koreanNickname.ReplaceAllString(text, "${1}닉네임$2$3")
	}
	// Preserve the boundary between a name and the suffix when the ASR
	// merged both. A bare kinship term need not be a username.
	if m := koreanAddressAlone.FindStringSubmatch(text); m != nil && m[3] == "" && m[1] != "" && spokenViewer(m) {
		return strings.Replace(text, m[2]+m[4], m[2]+" "+m[4], 1)
	}
	return text
}

func spokenViewer(m []string) bool {
	return (m[3] == "" || m[1] != "" || m[5] != "") &&
		!koreanAudience.MatchString(m[2]) && !koreanAddressOther.MatchString(m[2])
}

func koreanSpokenHint(last, text string) string {
	if koreanTendency.MatchString(text) && koreanModifier.MatchString(last) {
		return "편이다 表示程度，结合前一句译出是偏多还是偏少。"
	}
	if koreanPartialNumber.MatchString(text) {
		return "数字后只有助词，数字照写，不要添加年份、时间和单位。"
	}
	if m := koreanAddressAlone.FindStringSubmatch(text); m != nil && spokenViewer(m) {
		return m[2] + " 是昵称，保留韩语。称呼译成中文。"
	}
	return ""
}

// Counters are normalized for the model only. Never infer units for a bare
// number. Match the whole expression before checking it, including Arabic
// digits, so "2천" cannot be partially repaired as an extra thousand.
var (
	koreanScalar      = regexp.MustCompile(`(^|[^\pL\pN_@#])((?:(?:[0-9만천백십]|` + koreanDigit + `|` + koreanNativeTens + `|` + koreanNativeOnes + `)\s*)+)(번|명|마리|점|장|시간|살|판)([\pL\pN_]*)`)
	koreanSerial      = regexp.MustCompile(`번호|몇\s*번\s*(?:뽑|당첨)|번부터.{1,12}번까지|[0-9]+\s*번\s*(?:출구|버스|선수|문제|방|자리)`)
	koreanRepetitions = regexp.MustCompile(`번\s*(?:씩|더|했|하[고면세]|반복|먹|갔|왔|보[고면]|시도)|횟수`)
	koreanSequence    = regexp.MustCompile(`(?:몇|[0-9]+)\s*번(?:[ .?!…]|부터|까지|$)`)
	koreanPoints      = regexp.MustCompile(`[0-9]+\s*점(?:[.,?! ]|을|만|씩|이|은|도|$)`)
	koreanTitle       = regexp.MustCompile("형님|누님|사장님|선생님|부모님|어머님|아버님|아드님|따님|손님|회장님|선배님|고객님")
	koreanRespect     = regexp.MustCompile(`(?:^|[\s,])(?:[가-힣A-Za-z0-9_]{1,14})님(?:[ ,.!?~]|께|이|은|을|$)`)
)

func koreanSpokenCount(text string) string {
	return koreanScalar.ReplaceAllStringFunc(text, func(part string) string {
		m := koreanScalar.FindStringSubmatch(part)
		switch m[4] {
		case "", "이", "을", "은", "에", "를", "가", "도", "씩", "만", "까지", "부터", "랑", "하고", "이지", "입니다", "인데", "이야", "이에요", "요", "짜리":
		default:
			return part
		}
		number := strings.Join(strings.Fields(m[2]), "")
		// 만점 is a perfect score and 천사 can be a name. Avoid forcing
		// either reading, and leave small idioms (한 번, 두세 번) alone.
		n := koreanCountValue(number)
		if n < 10 || number == "만" || number == "천사" {
			return part
		}
		return m[1] + strconv.Itoa(n) + m[3] + m[4]
	})
}

func koreanCounterHint(last, text string) string {
	var hint string
	if koreanRespect.MatchString(text) && !koreanTitle.MatchString(text) {
		hint += "昵称后的 님 仅表敬意，不推测性别，不添加哥、姐或先生女士。"
	}
	if koreanPoints.MatchString(text) {
		hint += "数字照写。游戏中 점 是分，점 먹다 指得分。"
	}
	if !koreanSequence.MatchString(text) {
		return hint
	}
	switch {
	case koreanRepetitions.MatchString(text):
		hint += "动作的重复次数用“次”。"
	case koreanSerial.MatchString(text) || koreanSerial.MatchString(last) && !koreanRepetitions.MatchString(last):
		hint += "编号中的 번 表示“号”，按序号翻译。"
	default:
		hint += "번 可以指号数或次数，无法区分时只保留数字，不猜单位。"
	}
	return hint
}
