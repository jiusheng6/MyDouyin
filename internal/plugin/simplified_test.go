package plugin

import "testing"

func TestToSimplifiedChinese(t *testing.T) {
	got := toSimplifiedChinese("繁體中文漫畫：這裡有許多章節，請閱讀並收藏。")
	want := "繁体中文漫画：这里有许多章节，请阅读并收藏。"
	if got != want {
		t.Fatalf("toSimplifiedChinese() = %q, want %q", got, want)
	}
	if got := toSimplifiedChinese("獵人隱藏惡魔鬥羅大陸"); got != "猎人隐藏恶魔斗罗大陆" {
		t.Fatalf("common characters were not converted: %q", got)
	}
	if got := toSimplifiedChinese("English 123"); got != "English 123" {
		t.Fatalf("ASCII text changed to %q", got)
	}
}
