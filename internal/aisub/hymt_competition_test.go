package aisub

import (
	"strings"
	"testing"
)

func TestHyMTKoreanCompetitionTerms(t *testing.T) {
	for _, tc := range []struct{ line, want, avoid string }{
		{"팬더클래스 오늘 1등은 누구예요?", "Panda Class", "字母"},
		{"이니셜을 다 모았어요.", "字母", "Panda Class"},
		{"하트 50개 보내셨어요.", "爱心", "星气球"},
		{"룰렛을 돌려 주세요.", "韩语直播", "还给谁"},
		{"하트로 룰렛을 돌려 주세요.", "爱心", "还给谁"},
		{"하트를 돌려 주세요.", "还给谁", "星气球"},
		{"오늘 1위는 750점입니다.", "名次", "万韩元"},
		{"100점짜리 선물이에요.", "得分", "投票"},
		{"200포인트씩 받아요.", "得分", "名次"},
		{"3번 후보에게 투표하세요.", "按序号", "不猜单位"},
		{"이번 투표에서는 3번 후보를 찍었어.", "按序号", "重复次数"},
		{"3번에게 투표했어요.", "按序号", "重复次数"},
		{"이번에 2번 투표했어요.", "重复次数", "按序号"},
		{"3번 후보에게 2번 투표했어요.", "区分编号", "不猜单位"},
		{"1등이 30표 차이로 이겼어요.", "票数", "得分"},
		{"화면에 표를 띄워 주세요.", "屏幕", "票数"},
		{"2등급 기차표를 구했어요.", "韩语直播", "名次"},
		{"오늘 점심에 뭐 먹지?", "韩语直播", "得分"},
	} {
		p, _ := hyMTPrompt("简体中文", []string{}, tc.line)
		if !strings.Contains(p, tc.want) || strings.Contains(p, tc.avoid) {
			t.Errorf("%q: expected %q without %q, got %s", tc.line, tc.want, tc.avoid, p)
		}
	}
}

func TestHyMTKoreanCompetitionHistory(t *testing.T) {
	for _, tc := range []struct {
		prev, line string
		keep       bool
	}{
		{"별님 하트 100개 감사합니다.", "현재 1위는 500점입니다.", false},
		{"1등 상금은 200만 원이야.", "2등은 100점, 3등은 50점.", false},
		{"지금 2위가 300점이에요.", "3번 후보에게 투표해 주세요.", false},
		{"하늘님 하트 200개 감사합니다.", "달님 하트 30개 고마워요.", false},
		{"1등 상금은 200만 원이야.", "2등은 100, 3등은 50.", true},
		{"하트 10개에 몇 점이에요?", "50점이요.", true},
		{"누구에게 투표할까요?", "3번이요.", true},
	} {
		p, _ := hyMTPrompt("简体中文", []string{tc.prev}, tc.line)
		if strings.Contains(p, tc.prev) != tc.keep {
			t.Errorf("history kept != %t for %q: %s", tc.keep, tc.line, p)
		}
	}
}

func TestHyMTKoreanVoteCounts(t *testing.T) {
	if hint := koreanCounterHint("누구에게 투표할까요?", "3번이요."); !strings.Contains(hint, "按序号") {
		t.Errorf("lost the voting question before a short answer: %s", hint)
	}
	for _, tc := range []struct{ line, want string }{
		{"삼십 표를 얻었어요.", "30표를 얻었어요."},
		{"스물두 표 차이로 이겼다.", "22표 차이로 이겼다."},
		{"두세 표만 더", "두세 표만 더"},
		{"한 표, 기차표, 만점", "한 표, 기차표, 만점"},
	} {
		if got := koreanSpokenCount(tc.line); got != tc.want {
			t.Errorf("%q: got %q, want %q", tc.line, got, tc.want)
		}
	}
}
