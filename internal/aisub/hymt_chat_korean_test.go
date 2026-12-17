package aisub

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestKoreanChatPhrases(t *testing.T) {
	for _, tc := range []struct{ text, want string }{
		{"하트 1,004개 감사합니다!!", "谢谢送的1,004颗爱心!!"},
		{"별풍선 스물세 개", "23个星气球"},
		{"하트100개씩 쏴 주세요", "请各送100颗爱心"},
		{"선물 20개", "20份礼物"},
		{"100개", "100个"},
		{"3대 2", "3比2"},
		{"현재 스코어 01:01", "当前比分01比01"},
		{"몇 대 몇이에요?", "现在几比几?"},
		{"1등 2,000점", "第1名，2,000分"},
		{"2위", "第2名"},
		{"25표 차이", "差25票"},
		{"500포인트", "500积分"},
		{"3번 후보에게 투표해 주세요", "请投给3号候选人"},
		{"3번 후보 투표 부탁드립니다", "请投给3号候选人"},
		{"5번 응원합니다", "支持5号"},
		{"07번 선수", "07号选手"},
		{"2번 파이팅!!💪", "2号加油!!💪"},
		{"화이팅 홧팅", "加油加油"},
		{"ㅎㅇㅌ!", "加油!"},
		{"우승 가즈아!", "冲冠军吧!"},
		{"구독과 좋아요 알림 설정 부탁드립니다!", "请大家订阅、点赞、开启通知!"},
		{"추천+즐찾 한 번씩 눌러 주세요", "请大家点推荐、收藏"},
		{"여러분 팔로우 부탁드려요", "请大家关注"},
		{"방송 보러 오세요!", "欢迎来看直播!"},
		{"후원 감사합니다", "谢谢打赏"},
		{"@user_42:안녕하세요 👋", "@user_42:你好 👋"},
		{"하트님 어서 오세요~", "하트님 欢迎光临~"},
		{"축하합니다ㅋㅋ", "恭喜哈哈"},
	} {
		if got := koreanChatTranslation(tc.text); got != tc.want {
			t.Errorf("%q: got %q, want %q", tc.text, got, tc.want)
		}
	}
}

func TestKoreanChatPreservesAmbiguity(t *testing.T) {
	for _, text := range []string{
		"3번", "2번 투표했어요", "2번 투표해주세요", "이번 투표", "3번 후보가 아니야", "3번째", "3번 더",
		"12:30", "현재 12:30", "1대1", "2등급", "1 2위", "1,23점", "20점심", "25표가 맞아?",
		"하트", "별풍선", "하트님", "하트가 귀엽다", "강아지 두 마리", "천사개", "두세 개",
		"하트 한 두 개", "하트 1 2개", "하트 20개 보내지 마세요", "꽃이 만개",
		"안녕 친구들", "고마워요라고 해", "@화이팅", "#파이팅", "추천", "좋아요", "추천하지 마세요",
		"hello", "123", "こんにちは", "加油!", "你好ㅋㅋㅋ", "@한별 Hello", "https://example.org/화이팅",
	} {
		if got := koreanChatTranslation(text); got != "" {
			t.Errorf("unexpected local translation %q for %q", got, text)
		}
	}
}

func TestChatTranslatorKoreanBypassesBusySlot(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		fmt.Fprint(w, `{"choices":[{"message":{"content":"模型译文"},"finish_reason":"stop"}]}`)
	}))
	defer srv.Close()
	tr := ChatTranslator{baseURL: srv.URL + "/v1"}
	func() {
		hyMTJobs.startSubtitles()
		defer hyMTJobs.finish(false)
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if got, err := tr.Translate(ctx, " 3번\r\n화이팅! "); got != "3号加油!" || err != nil || calls.Load() != 0 {
			t.Fatalf("local cheer: got %q, %v, requests %d", got, err, calls.Load())
		}
		cancel()
		if got, err := tr.Translate(ctx, "화이팅"); got != "" || !errors.Is(err, context.Canceled) {
			t.Fatalf("ignored cancellation: got %q, %v", got, err)
		}
	}()
	if got, err := tr.Translate(t.Context(), "3번 더 시도했어요"); err != nil || got != "模型译文" || calls.Load() != 1 {
		t.Fatalf("fallback: got %q, %v, requests %d", got, err, calls.Load())
	}
}
