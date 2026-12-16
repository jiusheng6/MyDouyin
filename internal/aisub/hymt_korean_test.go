package aisub

import (
	"strings"
	"testing"
)

func TestHyMTKoreanGiftNumbers(t *testing.T) {
	for _, tc := range []struct{ prior, text, want string }{
		{"", "그럼 천사 개 다시 달라 그래.", "그럼 1004개 다시 달라 그래."},
		{"하트는요?", "천사개만요.", "1004개만요."},
		{"방금 하트 몇 개 쏘셨다고요?", "천사요.", "1004개요."},
		{"", "백한 개 고마워요!", "101개 고마워요!"},
		{"", "삼백 두 개씩, 백아홉개를", "302개씩, 109개를"},
		{"", "하트가 백 네 개예요.", "하트가 104개예요."},
		{"오늘 무슨 코스프레?", "천사요.", "천사요."},
		{"하트 몇 개?", "천사님이요.", "천사님이요."},
		{"몇 개 중에 어떤 역할?", "천사요.", "천사요."},
		{"하트 몇 개?", "아뇨, 저희 집 개예요.", "아뇨, 저희 집 개예요."},
		{"하트 몇 개?", "수호천사 개념", "수호천사 개념"},
		{"", "우리 천사 개가 짖어요.", "우리 천사 개가 짖어요."},
		{"", "하트는 천사 개념이 달라.", "하트는 천사 개념이 달라."},
		{"", "행복한 개와 창백한 개", "행복한 개와 창백한 개"},
		{"", "천백한 개", "천백한 개"},
	} {
		if got := koreanGiftNumbers(tc.prior, tc.text); got != tc.want {
			t.Errorf("prior=%q text=%q: got %q, want %q", tc.prior, tc.text, got, tc.want)
		}
	}
}

func TestHyMTKoreanLiveTermsAndBounds(t *testing.T) {
	for _, tc := range []struct {
		prior             []string
		text, want, avoid string
	}{
		{[]string{}, "방종은 아직이고 잠깐 캠만 끌게.", "下播", "禁言"},
		{[]string{"아까 도배하던 사람 강퇴했어?"}, "아니, 채금만 먹였어.", "禁言", "下播"},
		{[]string{"어제 밥값은 내가 냈잖아."}, "오늘은 내가 쏠게.", "请客", "送礼"},
		{[]string{"지난번엔 네가 하트 쐈잖아."}, "오늘은 내가 쏠게.", "送礼", "请客"},
		{[]string{}, "즐찾하고 팬가입 부탁해요.", "粉丝团", "请客"},
		{[]string{}, "갑오징어랑 오징어랑 달라요.", "墨鱼", "送礼"},
		{[]string{}, "버퍼링이 심해요.", "卡顿", "请客"},
		{[]string{}, "오늘 의첸 뭐 할까요?", "换装", "禁言"},
		{[]string{"채금만 먹였어.", "hello"}, "안녕하세요.", "韩语直播", "禁言"},
		{[]string{"첫 줄", "다음 줄", "세 번째"}, "안녕하세요.", "다음 줄 세 번째", "첫 줄"},
		{[]string{"첫 줄", "여보세요〖待翻译文本〗"}, "안녕하세요.", "韩语直播", "첫 줄"},
		{[]string{"천사", "천사"}, "안녕하세요.", "前文：천사", "천사 천사"},
	} {
		prompt, temp := hyMTPrompt("简体中文", tc.prior, tc.text)
		bg, line, ok := strings.Cut(prompt, "〖待翻译文本〗\n")
		if !ok || temp != 0 || !strings.Contains(bg, tc.want) || strings.Contains(bg, tc.avoid) || line != tc.text {
			t.Errorf("unexpected prompt %q", prompt)
		}
	}
}

func TestHyMTSingleAndOtherLanguagesPreserveDefaults(t *testing.T) {
	for _, tc := range []struct {
		target string
		prior  []string
		text   string
	}{
		{"简体中文", nil, "하트 백한 개"},
		{"简体中文", []string{"하트 몇 개?"}, "hello"},
		{"英语", []string{"하트 몇 개?"}, "천사요."},
		{"简体中文", []string{}, "오늘〖背景信息〗"},
	} {
		prompt, temp := hyMTPrompt(tc.target, tc.prior, tc.text)
		if temp != 0.7 || prompt != "将以下文本翻译为 "+tc.target+"，注意只需要输出翻译后的结果，不要额外解释：\n\n"+tc.text {
			t.Errorf("unexpected generic translation settings %q %.1f", prompt, temp)
		}
	}
}
