package aisub

import (
	"strings"
	"testing"
)

func TestHyMTKoreanDialogue(t *testing.T) {
	for _, tc := range []struct {
		history           []string
		line, want, avoid string
	}{
		{[]string{}, "나 너 받아줄 기운 오늘 없어 그래", "解释原因", "赞同"},
		{[]string{}, "장난 받아줄 힘이 없어서 그래.", "应付", "礼物"},
		{[]string{}, "선물 받아줄 사람이 없어.", "送出", "应付"},
		{[]string{"지금 너무 피곤해서"}, "그래", "解释原因", "行啊"},
		{[]string{"너 먼저 갈래?"}, "그래", "韩语直播", "解释原因"},
		{[]string{"난 시간이 없어."}, "그래?", "韩语直播", "解释原因"},
		{[]string{}, "그래가지고 그냥", "没说完", "请客"},
		{[]string{"왜냐하면 어제"}, "밤 8시 30분인가 일어났기 때문에", "大概", "送礼"},
		{[]string{}, "얼마인가요?", "韩语直播", "大概"},
		{[]string{}, "벌써 자러 간다고 오빠?", "转述", "送礼"},
		{[]string{}, "아니, 죄송하다고요 오빠.", "强调", "反问句"},
		{[]string{"하트 70개 고마워요!"}, "오빠 119 하나만 주면 안 돼?", "数字照写", "送礼"},
		{[]string{}, "한 번만 해주면 안 돼?", "请求", "禁止"},
		{[]string{"지금 들어가도 돼?"}, "안 돼!", "韩语直播", "请求"},
		{[]string{"한 번만 해주면 안 돼?"}, "안 돼?", "追问", "禁止"},
		{[]string{"밥값은 누가 낼래?", "음..."}, "내가 쏠게.", "请客", "送礼"},
		{[]string{"선물 줘!"}, "그건 그렇고 오늘은 내가 쏠게.", "韩语直播", "送礼"},
		{[]string{"후원 고마워", "그나저나 점심 먹었어?"}, "오늘은 내가 쏠게.", "请客", "후원"},
		{[]string{"어제 방송은 몇 시에 끝났어?"}, "오늘 방송은 몇 시야?", "前文", "请客"},
		{[]string{"하트 줬어?", "오늘은 내가 쏠게."}, "오늘은 내가 쏠게.", "韩语直播", "送礼"},
		{[]string{"토끼님 하트 150개 감사해요."}, "고마워요!", "韩语直播", "150"},
		{[]string{"토끼님 하트 150개 감사해요."}, "습격 어서와", "昵称原样保留为 습격", "토끼"},
		{[]string{}, "하트님 어서 오세요", "昵称原样保留为 하트", "打赏"},
		{[]string{"하트님 어서 오세요"}, "오늘은 내가 쏠게.", "韩语直播", "送礼"},
		{[]string{"틀어볼까", "귀찮아 꼭"}, "꼽는 것도 귀찮아", "插上", "暖气"},
		{[]string{"제일 좋아하는 노래는?"}, "꼽는 것도 귀찮아", "前文", "插上"},
		{[]string{}, "그치만 보일러 틀고 싶진 않아", "暖气", "插上"},
	} {
		for _, target := range []string{"简体中文", "繁体中文"} {
			p, temp := hyMTPrompt(target, tc.history, tc.line)
			bg, line, ok := strings.Cut(p, "〖待翻译文本〗\n")
			if !ok || temp != 0 || !strings.Contains(bg, tc.want) || strings.Contains(p, tc.avoid) || line != tc.line {
				t.Errorf("context for %q (after %q) should include %q and avoid %q: %s", tc.line, tc.history, tc.want, tc.avoid, p)
			}
		}
	}
}

func TestHyMTKoreanWelcomes(t *testing.T) {
	for _, tc := range []struct{ text, want string }{
		{"습격 어서와", "습격"},
		{"습격, 어서 와요!", "습격"},
		{"습격님 어서와용ㅎㅎ", "습격"},
		{"별이 오빠 어서와", "별이"},
		{"@Fox_2 어서 오세요", "@Fox_2"},
		{"예리님 어서와!", "예리"},
		{"형님 어서 와", ""},
		{"여러분 어서 오세요", ""},
		{"매니저님 어서 와요", ""},
		{"친구들 어서와", ""},
		{"집으로 어서 와", ""},
		{"빨리 어서 와", ""},
		{"여기 어서 와", ""},
		{"그냥 빨리 어서 와", ""},
		{"습격 어서와서 정리해", ""},
	} {
		if got := koreanWelcomeName(tc.text); got != tc.want {
			t.Errorf("viewer for %q = %q, want %q", tc.text, got, tc.want)
		}
	}
}

func TestHyMTKoreanCountAfterPause(t *testing.T) {
	for _, tc := range []struct{ interjection, want string }{
		{"잠깐만", "1004개요."},
		{"음...", "1004개요."},
		{"아니 됐어.", "천사요."},
		{"이번에 어떤 역할이에요?", "천사요."},
		{"어?", "천사요."},
	} {
		p, _ := hyMTPrompt("简体中文", []string{"하트 몇 개?", tc.interjection}, "천사요.")
		if _, line, ok := strings.Cut(p, "〖待翻译文本〗\n"); !ok || line != tc.want {
			t.Errorf("answer after %q = %q, want %q", tc.interjection, line, tc.want)
		}
	}
}
