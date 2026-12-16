package aisub

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode"
)

func TestHyMTRequiresTrustedDirectoryAndCompleteWeights(t *testing.T) {
	if !LocalSupported() {
		t.Skip("Windows desktop only")
	}
	dir := t.TempDir()
	cfg := Config{BaseURL: "https://asr.invalid/v1", Model: "speech", TranslateMode: TranslateLocal, TranslationModel: " " + HyMTModelID + " ", DownloadDir: dir}.Normalized()
	if !cfg.UsesHyMT() || cfg.LocalModel(true).ID != HyMTModelID || cfg.LocalModel(true).Filename != HyMTModelFile {
		t.Fatal("Hy-MT selection fell back to another translator")
	}
	if cfg.Ready() || CheckHyMTDir(".") == nil {
		t.Fatal("trusted an implicit or relative installation directory")
	}
	if err := cfg.LocalModel(true).Install(t.Context(), nil); err == nil {
		t.Fatal("service executable installation must remain separate from weight downloads")
	}
	for _, name := range []string{HyMTServerFile, HyMTModelFile} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("not a complete model"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cfg.HyMTDir = dir
	if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), HyMTModelFile) {
		t.Fatalf("incomplete model: %v", err)
	}
	cfg.TranslateMode = TranslateOff
	if cfg.UsesHyMT() || !cfg.Ready() {
		t.Fatal("unused translator blocked transcription")
	}
	if (Config{HyMTDir: dir}).IsZero() {
		t.Fatal("lost explicit selection")
	}
}

// Opt in only with a trusted, pre-installed llama.cpp and official Q8_0 model.
func TestHyMTLocalTranslation(t *testing.T) {
	dir := os.Getenv("AISUB_TEST_HYMT_DIR")
	if dir == "" || !LocalSupported() {
		t.Skip("local translation installation not provided")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 150*time.Second)
	defer cancel()
	start := time.Now()
	base, release, err := acquireHyMT(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	t.Logf("model ready in %s", time.Since(start).Round(time.Millisecond))
	for _, line := range []string{"Hello, welcome to our live broadcast!", "안녕하세요. 오늘 방송을 시작하겠습니다.", "日本語から中国語に翻訳できます。"} {
		start = time.Now()
		got, err := translateHyMT(ctx, base, "zh-CN", []string{line})
		if err != nil || len(got) != 1 || !strings.ContainsFunc(got[0], func(r rune) bool { return unicode.Is(unicode.Han, r) }) || got[0] == line {
			t.Fatalf("unexpected translation: %q %v", got, err)
		}
		t.Logf("translated in %s: %s", time.Since(start).Round(time.Millisecond), got[0])
	}
	release()
	for deadline := time.Now().Add(8 * time.Second); time.Now().Before(deadline); {
		sharedHyMT.mu.Lock()
		stopped := sharedHyMT.current == nil
		sharedHyMT.mu.Unlock()
		if stopped {
			return
		}
		time.Sleep(80 * time.Millisecond)
	}
	t.Fatal("local translation service did not stop")
}
