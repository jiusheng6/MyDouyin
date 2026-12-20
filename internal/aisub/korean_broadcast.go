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

func broadcastSuffix(tail string) string {
	if rest, ok := strings.CutPrefix(strings.TrimSpace(tail), "방송"); ok {
		return rest
	}
	return tail
}

// Apply only to Korean speech sent to the local translator, never the
// displayed transcript, future history, chat, or an external service.
func pandaBroadcastTerms(history []string, text string) string {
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
