package aisub

import (
	"regexp"
	"strings"
)

// Live ranking shows use 엑셀 to describe the programme format. Keep the
// original transcript and leave spreadsheets, driving, and names alone.
var (
	broadcastRanking   = regexp.MustCompile(`(^|[ ,])(엑셀|엑샐|엑쎌)(?:방송|방|을|에|[ ,]|$)`)
	broadcastActivity  = regexp.MustCompile(`^( *방송| *방(?:[ .]|$)|을 +계속$|(?:을|에)? *(?:(?:계속|자주|많이|좀|그래도|또|다시) +)*(?:하|했|해|하면서|나오|나왔|출연|참가))`)
	nonBroadcast       = regexp.MustCompile(`파일|시트|스프레드|서식|열기|데이터|함수|표를|셀에|단축키|수식|문서|피벗|워드|회사|마이크로소프트|자동차|운전|밟|브레이크|가속|페달`)
	broadcastSignature = regexp.MustCompile(`(^|[ ,])시그(로|를|가|는|만|도|[ ,.]|$)`)
	signatureSwing     = regexp.MustCompile(`(^|[ ,])(?:식으로|시그로) +하나로 +(역전|뒤처|뒤쳐)`)
	backAndForth       = regexp.MustCompile(`(?:하나씩|번갈아|서로|계속) *핑퐁(?:하|을 하)`)
)

// Keep compounds such as 일본계 and 본계약 out while allowing common particles.
const accountEnding = `(?:가|는|를|랑|도|만|야|(?:로|에서?)(?:만|도|는)?|인데요?|거든요?)?(?:[ ,.?!~…]|$)`

var (
	mainAccount      = regexp.MustCompile(`(?:^|[ ,])본계` + accountEnding)
	altAccount       = regexp.MustCompile(`(?:^|[ ,])부계` + accountEnding)
	accountContext   = regexp.MustCompile(`계정|로그인|접속|아이디|채팅|차단|닉네임|팔로우|부계가 +정지`)
	accountName      = regexp.MustCompile(`(?:^|[ ,])[본부]계 +(?:님|씨|오빠|언니|누나|형)`)
	familyLine       = regexp.MustCompile(`혈통|가계도|부계 *사회|모계|유전|친족|족보|혈연`)
	fanJoined        = regexp.MustCompile(`^(?:(?:와|우와|오|어|아|헐|여러분)[ ,.!~…]+)?팬 *가입(?:이다|이야|이에요|입니다)(?:[ ,.!~…]+팬 *가입)?[ .!~…]*$`)
	banking          = regexp.MustCompile(`은행|금융|계좌|뱅크|뱅킹|입금|송금|카드|대출|인증|예금|통장|번호|잔액|보험`)
	signatureShort   = regexp.MustCompile(`(?:^|[ ,])시그(?:까지|를|가|는|만|도)?(?:[ ,.?!~…]|$)`)
	signatureContext = regexp.MustCompile(`네임택|후원|별풍|하트(?:가|를|도|만)?(?:[ ,.!?]|$)|이펙트|오빠 +시그(?:[ ,.!?]|$)`)
	otherSignature   = regexp.MustCompile(`시즌|달력|앨범|포카|굿즈|주문|예약|구매|샀|배송|판매|싸인|사인|게임|총기|야구|노래|시그 *(?:송|춤|음악|곡|틀어|재생)`)
)

func pandaBroadcastHint(topic, text string) string {
	if fanJoined.MatchString(text) {
		return "팬 가입 表示刚刚有人加入粉丝团。"
	}
	// Don't form a phrase like 오빠 시그 across two separate utterances.
	mentions := func(re *regexp.Regexp) bool {
		return re.MatchString(text) || re.MatchString(topic)
	}
	var hint string
	if strings.Contains(text, "계") && !accountName.MatchString(text) {
		main := mainAccount.MatchString(text)
		if main {
			hint += "본계 指主账号、大号。"
		}
		// 부계 can also refer to paternal lineage.
		if altAccount.MatchString(text) && !mentions(familyLine) && (main || mentions(accountContext)) {
			hint += "부계 指小号、备用账号。"
		}
	}
	if signatureShort.MatchString(text) && mentions(signatureContext) && !mentions(otherSignature) {
		hint += "直播中 시그 指专属特效。"
	}
	return hint
}

func broadcastSuffix(tail string) string {
	if rest, ok := strings.CutPrefix(strings.TrimSpace(tail), "방송"); ok {
		return rest
	}
	return tail
}

// Apply only to Korean speech sent to the local translator, never the
// displayed transcript, future history, chat, or an external service.
func pandaBroadcastTerms(history []string, text string) string {
	// Require a whole, repeated announcement before correcting the ASR homophone.
	if strings.Count(text, "뱅") == 2 && !banking.MatchString(strings.Join(history, " ")) {
		if corrected := strings.ReplaceAll(text, "뱅", "팬"); fanJoined.MatchString(corrected) {
			return corrected
		}
	}
	if m := broadcastRanking.FindStringSubmatchIndex(text); m != nil && !nonBroadcast.MatchString(text+" "+strings.Join(history, " ")) && broadcastActivity.MatchString(text[m[5]:]) {
		text = text[:m[4]] + "랭킹전 방송" + broadcastSuffix(text[m[5]:])
	}
	text = signatureSwing.ReplaceAllString(text, "${1}시그 하나로 $2")
	if strings.Contains(text, "역전") || strings.Contains(text, "뒤처") || strings.Contains(text, "뒤쳐") || strings.Contains(text, "선물") {
		text = broadcastSignature.ReplaceAllString(text, "${1}시그니처 선물$2")
	}
	if backAndForth.MatchString(text) && !strings.Contains(text, "탁구") && !strings.Contains(text, "공을") {
		text = strings.ReplaceAll(text, "핑퐁하는", "주고받는")
		text = strings.ReplaceAll(text, "핑퐁을 하는", "주고받는")
	}
	// The clipped verb can sound like 떠나잡다. Only infer catching up
	// when a preceding turn actually refers to a gap or a score.
	if strings.HasPrefix(text, "떠나잡") && len(history) > 0 {
		last := history[len(history)-1]
		if strings.Contains(last, "차이가") || strings.Contains(last, "격차") || strings.Contains(last, "점수") {
			text = "따라잡" + strings.TrimPrefix(text, "떠나잡")
		}
	}
	return text
}
