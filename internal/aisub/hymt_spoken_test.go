package aisub

import (
	"strings"
	"testing"
)

func TestHyMTKoreanPartialSpeech(t *testing.T) {
	for _, c := range []struct{ prev, current, want string }{
		{"그럼 방…", "송을 끝낼게요.", "방송을 끝낼게요."},
		{"왜 단...", "축을 주는 거야?", "왜 단축을 주는 거야?"},
		{"채-", "팅에 올려줘", "채팅에 올려줘"},
		{"시간 단", "축을 주는 거야?", "축을 주는 거야?"},
		{"마이...", "크림을 사요", "크림을 사요"},
		{"저 방...", "송아지", "송아지"},
		{"단…", "축을\n한번 봐", "축을\n한번 봐"},
		{"시간이 없지만", "위한", "위한"},
		{"오늘은 너만", "위한 선물이야.", "너만을 위한 선물이야."},
		{"알았어", "언니 사진이라고?", "언니의 사진이라고?"},
		{"", "오빠, 다리라고?", "오빠, 다리라고?"},
		{"", "오늘 5방종은 몇 시예요?", "오늘 방종은 몇 시예요?"},
		{"", "오늘 5시 방종 맞지?", "오늘 5시 방종 맞지?"},
		{"", "15방종 몇시야?", "15방종 몇시야?"},
		{"", "서로 닉이 닮았어", "서로 닉네임이 닮았어"},
		{"", "유니크한 닉이야", "유니크한 닉이야"},
		{"", "내 친구 닉은 어디 있어요?", "내 친구 닉은 어디 있어요?"},
		{"단.", "축을 찾았어", "축을 찾았어"},
		{"", "그리고 하늘오빠만의", "그리고 하늘 오빠만의"},
	} {
		if got := koreanSpokenInput(c.prev, c.current); got != c.want {
			t.Errorf("after %q, %q -> %q, want %q", c.prev, c.current, got, c.want)
		}
	}
}

func TestHyMTKoreanClippedBoundaryScope(t *testing.T) {
	for _, tc := range []struct {
		lang       string
		hist       []string
		text, want string
	}{
		{"简体中文", []string{"방..."}, "송을 마칠게요", "방송을 마칠게요"},
		{"简体中文", nil, "오늘 5방종 몇시야?", "오늘 5방종 몇시야?"},
		{"简体中文", []string{"방...", "음..."}, "송을 마칠게요", "송을 마칠게요"},
		{"简体中文", []string{"방...", "hello"}, "송을 마칠게요", "송을 마칠게요"},
		{"英语", []string{"방..."}, "송을 마칠게요", "송을 마칠게요"},
	} {
		p, _ := hyMTPrompt(tc.lang, tc.hist, tc.text)
		if !strings.HasSuffix(p, "\n"+tc.want) {
			t.Errorf("unexpected source rewrite: %s", p)
		}
	}
}

func TestHyMTKoreanSpokenHints(t *testing.T) {
	for _, c := range []struct{ prev, text, want, avoid string }{
		{"", "차마 보기 무서워요", "不敢做", "昵称"},
		{"", "문을 열기 무섭게 들어왔어.", "韩语直播", "不敢做"},
		{"", "조금만 더 놀다 가세요.", "留下来", "年份"},
		{"", "904를…", "年份", "下播"},
		{"", "2026년을…", "韩语直播", "年份"},
		{"", "별빛오빠만", "별빛 是昵称", "年份"},
		{"", "고맙습니다 오빠", "韩语直播", "是昵称"},
		{"", "우리오빠", "韩语直播", "是昵称"},
		{"평소에 잠이 많은", "편이야", "程度", "昵称"},
		{"너 어느 편이야?", "편이야", "韩语直播", "程度"},
	} {
		p, _ := hyMTPrompt("简体中文", []string{c.prev}, c.text)
		if !strings.Contains(p, c.want) || strings.Contains(p, c.avoid) {
			t.Errorf("expected %q without %q: %s", c.want, c.avoid, p)
		}
	}
}

func TestHyMTKoreanColloquialSemantics(t *testing.T) {
	for _, tc := range []struct {
		prev              []string
		line, want, avoid string
	}{
		{[]string{}, "화면에 자료를 띄워 줄래?", "屏幕", "名次"},
		{[]string{}, "연을 띄워 줄래?", "韩语直播", "屏幕"},
		{[]string{}, "지각해서 회사에서 잘리게 생겼네.", "韩语直播", "昵称"},
		{[]string{}, "이러다 굶게 생겼어요.", "眼看", "昵称"},
		{[]string{}, "건물이 이상하게 생겼다.", "韩语直播", "眼看"},
		{[]string{}, "동네에 가게 생겼어요.", "韩语直播", "眼看"},
		{[]string{}, "오늘 집에 간다매?", "你不是说", "昵称"},
		{[]string{}, "그럼 다시 하면 되지 뭐.", "那就", "昵称"},
		{[]string{}, "팬 가입 어떻게 해요?", "加入粉丝团", "收藏了"},
		{[]string{"1등 상금은 200만 원이야."}, "2등은 100, 3등은 50.", "万韩元", "送礼"},
		{[]string{"1등 상금은 200만 원이야.", "다른 얘기인데"}, "2등은 100, 3등은 50.", "韩语直播", "万韩元"},
		{[]string{"1등 상금은 200만 원이야."}, "2등은 100점, 3등은 50점.", "韩语直播", "万韩元"},
		{[]string{"1등 상금은 200만 원이야.", "2등은 100, 3등은 50."}, "4등이 30, 5등이 20.", "万韩元", "送礼"},
	} {
		prompt, _ := hyMTPrompt("简体中文", tc.prev, tc.line)
		if !strings.Contains(prompt, tc.want) || strings.Contains(prompt, tc.avoid) {
			t.Errorf("after %q, %q => %s", tc.prev, tc.line, prompt)
		}
	}
}

func TestHyMTKoreanCounters(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"오천 점을 얻었어.", "5000점을 얻었어."},
		{"구십삼 번부터 구십육 번까지", "93번부터 96번까지"},
		{"스물세 명, 서른 두 장, 열다섯 번", "23명, 32장, 15번"},
		{"칠백오십 점짜리", "750점짜리"},
		{"열한 번.", "11번."},
		{"두세 번만, 한 번 더", "두세 번만, 한 번 더"},
		{"일이십 번", "일이십 번"},
		{"2천 점", "2천 점"},
		{"만점 만 점 천사님 백점님", "만점 만 점 천사님 백점님"},
		{"일점오점 삼십점오", "일점오점 삼십점오"},
		{"#열한번 @십일명", "#열한번 @십일명"},
	} {
		if got := koreanSpokenCount(tc.in); got != tc.want {
			t.Errorf("%q => %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestHyMTKoreanCounterContext(t *testing.T) {
	for _, tc := range []struct{ prev, text, want string }{
		{"번호 뽑았어요?", "열일곱 번.", "按序号"},
		{"번호 뽑았어요?", "열일곱 번 했어.", "重复次数"},
		{"너 언제 왔어?", "열일곱 번.", "不猜单位"},
		{"", "오천 점 먹을래", "得分"},
		{"", "별하님 룰렛 돌릴까요?", "不推测性别"},
	} {
		prompt, _ := hyMTPrompt("简体中文", []string{tc.prev}, tc.text)
		if !strings.Contains(prompt, tc.want) {
			t.Errorf("after %q, %q => %s", tc.prev, tc.text, prompt)
		}
	}
}

func TestHyMTKoreanTitleNotHandle(t *testing.T) {
	for _, s := range []string{"선생님이 왔어요.", "아버님, 안녕하세요", "하늘 형님 감사합니다."} {
		if strings.Contains(koreanCounterHint("", s), "不推测性别") {
			t.Errorf("explicit title in %q treated as nickname", s)
		}
	}
}
