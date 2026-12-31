package hant

import "testing"

func TestConvert(t *testing.T) {
	for in, want := range map[string]string{
		"他的头发剪了，才发现皇后在后面":   "他的頭髮剪了，才發現皇后在後面",
		"干净的乾坤与干部的干涉":       "乾淨的乾坤與幹部的干涉",
		"这里有两只猫，只有一只是我的":    "這裡有兩隻貓，只有一隻是我的",
		"[头发]恢复视频a":         "[頭髮]恢復視頻a",
		"複製 Hello\ufffc123": "複製 Hello\ufffc123",
	} {
		if got := Convert(in); got != want || len(got) != len(in) {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
	}
}

func BenchmarkLabel(b *testing.B) {
	for b.Loop() {
		Convert("多条连接、多个节点同时下载，从下一个视频起生效")
	}
}
