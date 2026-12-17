package app

import (
	"strings"
	"testing"
)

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
