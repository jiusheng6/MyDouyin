package aisub

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHyMTAdapterChecksMatchingManifest(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, hyMTKoreanAdapter)
	weights := []byte("GGUF-test")
	write := func(filename string, data []byte) {
		if err := os.WriteFile(filename, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(name+".gguf", weights)
	if verifiedHyMTAdapter(t.Context(), dir) != "" {
		t.Fatal("missing metadata")
	}
	manifest := fmt.Sprintf(`{"model_sha256":"%s","adapter_sha256":"%x","adapter_bytes":%d}`, HyMTModel().digest, sha256.Sum256(weights), len(weights))
	write(name+".json", []byte(manifest))
	if got := verifiedHyMTAdapter(t.Context(), dir); got != name+".gguf" {
		t.Fatal("valid adapter ignored")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if verifiedHyMTAdapter(ctx, dir) != "" {
		t.Fatal("canceled check")
	}
	for _, wrong := range []string{strings.Replace(manifest, HyMTModel().digest, "other", 1), strings.Replace(manifest, "adapter_sha256", "bad", 1), "{"} {
		write(name+".json", []byte(wrong))
		if verifiedHyMTAdapter(t.Context(), dir) != "" {
			t.Fatal("mismatched metadata")
		}
	}
}

func TestHyMTAdapterScope(t *testing.T) {
	base := "http://127.0.0.1:2/v1"
	hyMTAdapterServers.Store(base, struct{}{})
	defer hyMTAdapterServers.Delete(base)
	for _, c := range []struct {
		text, lang string
		history    []string
		scale      int
	}{
		{"뭐해요?", "简体中文", []string{}, 1},
		{"뭐해요?", "繁体中文", []string{}, 0},
		{"뭐해요?", "简体中文", nil, 0},
		{"hello", "简体中文", []string{}, 0},
	} {
		_, temp := hyMTPrompt(c.lang, c.history, c.text)
		body := map[string]any{}
		setHyMTAdapter(body, "unrelated", c.history != nil, c.lang, temp)
		if len(body) > 0 {
			t.Fatal("other process")
		}
		setHyMTAdapter(body, base, c.history != nil, c.lang, temp)
		if body["lora"].([]map[string]int)[0]["scale"] != c.scale {
			t.Fatal(c)
		}
	}
}

func TestHyMTKoreanLiveTerms(t *testing.T) {
	for _, c := range []struct {
		text, want string
		match      bool
	}{
		{"뉴패 소개 방송입니다", "新人", true},
		{"다시 건빵 되셨어요?", "普通观众", true},
		{"건빵 한 봉지 먹었어", "普通观众", false},
		{"캡쳐보드 어디 있지", "采集卡", true},
		{"신청곡 받습니다", "点歌", true},
	} {
		p, _ := hyMTPrompt("简体中文", []string{}, c.text)
		if strings.Contains(p, c.want) != c.match {
			t.Fatal(c)
		}
	}
}
