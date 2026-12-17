package app

import (
	"strings"
	"testing"
)

func TestLiveChatReactionTranslation(t *testing.T) {
	for _, tc := range []struct{ text, want string }{
		{"와", "哇"}, {"ㅋㅋㅋ", "哈哈哈"}, {"ㅎㅎ", "嘿嘿"},
		{"ㅠㅠ", "呜呜"}, {"ㅜㅜ", "呜呜"}, {"하하하", "哈哈哈"},
		{"  우와!! 😍  ", "哇!! 😍"}, {"와우👏", "哇哦👏"},
		{"와  ㅋㅋㅋ!!", "哇  哈哈哈!!"}, {"ㅋ ㅋㅋ ㅎㅎ!", "哈 哈哈 嘿嘿!"},
		{"히히 헤헤", "嘻嘻 嘿嘿"}, {"헐…", "天哪…"}, {"헉!", "天哪!"},
	} {
		got := liveChatReactionTranslation(tc.text)
		if got != tc.want || liveChatResult(tc.text, got) != tc.want {
			t.Errorf("liveChatReactionTranslation(%q) = %q, want %q", tc.text, got, tc.want)
		}
	}
	for _, text := range []string{
		"여기로 와", "와 진짜 예쁘다!", "와줘서 고마워", "사과와 배", "ㅋㅋㅋ 안녕", "하", "hello",
	} {
		if got := liveChatReactionTranslation(text); got != "" || liveChatSource(text) != text {
			t.Errorf("expected %q to reach the model unchanged, got reaction %q", text, got)
		}
	}
	for _, text := range []string{
		"", "  ", "哈哈哈", "你好ㅋㅋㅋ", "😂❤️", "123", "lol", "@와", "＠ㅎㅎ", "#와",
		"\xff와", "와\x00", strings.Repeat("ㅋ", liveChatSourceLimit+1),
	} {
		if got := liveChatReactionTranslation(text); got != "" {
			t.Errorf("unexpected reaction %q for %q", got, text)
		}
	}
}

func TestLiveChatSource(t *testing.T) {
	for _, text := range []string{
		"안녕", "하이!", "네", "小明님  고마워요ㅋㅋ", "@한별  안녕하세요 👋", "@민지:안녕",
		"今日は晴れ", "カワイイ", "hello", "hi!", "Привет", "สวัสดี", "مرحبا",
		"check https://example.com", strings.Repeat("한", liveChatSourceLimit),
	} {
		if got := liveChatSource(" \t" + text + "　"); got != text {
			t.Errorf("liveChatSource(%q) = %q, want original body", text, got)
		}
	}
	for _, text := range []string{
		"", "  \n", "你好！", "歡迎來到直播間", "１２３…", "🎉👨‍👩‍👧‍👦",
		"@viewer_42", "＠한별 @foo 👋", "@Jenny 你好", "HTTPS://example.org/a?b=1",
		"@민지，@viewer", "@민지:https://example.org",
		"www.example.com", "example.org/room", "欢迎 https://example.org",
		"ㅋ ㅋㅋ ㅎㅎ!", "ㅠㅠ", "하하하", "HA ha 😂", "ｗｗｗ", "lol", "hhh",
		"\xffhello", "hello\x00", strings.Repeat("한", liveChatSourceLimit+1),
	} {
		if got := liveChatSource(text); got != "" {
			t.Errorf("liveChatSource(%q) = %q, want skipped", text, got)
		}
	}
}

func TestLiveChatResult(t *testing.T) {
	for _, tc := range []struct{ source, translated, want string }{
		{"안녕", " 你好！\n", "你好！"},
		{"小明님 하이", "小明，你好", "小明，你好"},
		{"네", "嗯", "嗯"},
		{" ", "你好", ""},
		{"hello", "  ", ""},
		{"小明님 하이", "  小明님 하이  ", ""},
		{"hello", "Hello!", ""},
		{"안녕", "??? 😂", ""},
		{"hi", "你好\xff", ""},
		{"hi", "你好\x00", ""},
		{"hi", strings.Repeat("好", 2*liveChatSourceLimit+1), ""},
	} {
		if got := liveChatResult(tc.source, tc.translated); got != tc.want {
			t.Errorf("liveChatResult(%q, %q) = %q, want %q", tc.source, tc.translated, got, tc.want)
		}
	}
}
