package app

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"douyin/internal/aisub"
)

func TestAISubCustomTranslationSettings(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	file := filepath.Join(t.TempDir(), "settings.json")
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 16)})
	a.loadSettings(file)
	s := &a.aiSub
	s.cfg = aisub.Config{
		LocalASR: true, WhisperModel: aisub.WhisperLiveFullID, WhisperLiveDir: t.TempDir(),
		TranslateMode: aisub.TranslateLLM, LLMModel: "custom", LLMBaseURL: "https://example.com/v1", LLMAPIKey: "fake-key",
	}
	a.openAISubSettings()
	tt := newTester(a)
	tt.Frame()
	click := func(label string) {
		t.Helper()
		clickScrolled(t, tt, label)
		tt.Frame()
	}
	if !tt.HasText("前 2 句") || !tt.HasText("通用") || tt.HasText("本次字幕统计") {
		t.Fatal("expected two context lines, general style and no idle session metrics")
	}
	for _, preset := range aiSubGPTPresets {
		click(preset.label)
		if s.cfg.LLMModel != preset.value || s.cfg.LLMAPIKey != "fake-key" {
			t.Errorf("preset %s should only change the model", preset.label)
		}
	}
	click("AI 翻译模型名")
	tt.Type("x")
	tt.Frame()
	if !strings.Contains(s.cfg.LLMModel, "x") {
		t.Fatal("choosing a preset prevented manual model input")
	}
	click("6.1 Terra")
	click("直连翻译接口开关")
	click("关闭翻译推理开关")
	click("选择翻译风格")
	click("直播专用")
	click("选择上下文句数")
	click("前 3 句")
	click("AI 翻译补充提示词")
	tt.Type("Keep nicknames")
	tt.Frame()
	if aisub.LocalSupported() {
		click("本地备用翻译开关")
		if !s.cfg.LLMFallback || !tt.HasText("选择翻译目录") || !tt.HasText("选择服务目录") || s.cfg.HyMTDir != "" {
			t.Fatal("fallback needs a separate trusted translation folder")
		}
	}
	click("输入单价")
	tt.Type("1")
	click("输出单价")
	tt.Type("5")
	tt.Frame()
	flushTestSettings(t, a)
	next := &app{}
	next.loadSettings(file)
	cfg := next.aiSub.engineConfig()
	if cfg.WhisperModel != aisub.WhisperLiveFullID || !cfg.LLMDirect || !cfg.LLMNoReasoning || cfg.LLMStyle != "live" ||
		cfg.LLMModel != "gpt-6.1-terra" || cfg.LLMContext != "3" || cfg.LLMInstruction != "Keep nicknames" ||
		cfg.LLMFallback != aisub.LocalSupported() || cfg.LLMInputPrice != "1" || cfg.LLMOutputPrice != "5" {
		t.Fatal("custom translation choices did not survive settings round trip")
	}
	backup := settings{AISub: &cfg}
	backup.keepLocal(settings{})
	if backup.AISub.LLMAPIKey != "" || backup.AISub.LLMBaseURL != "" || backup.AISub.LLMDirect || backup.AISub.LLMInputPrice != "" ||
		backup.AISub.LLMOutputPrice != "" || backup.AISub.WhisperLiveDir != "" || backup.AISub.LLMModel != cfg.LLMModel {
		t.Fatal("backup must carry model choices without keys and relay settings")
	}
	backup.AISub.LLMBaseURL = "https://another.example/v1"
	backup.keepLocal(settings{AISub: &cfg})
	if backup.AISub.LLMBaseURL != cfg.LLMBaseURL || backup.AISub.LLMAPIKey != cfg.LLMAPIKey || !backup.AISub.LLMDirect {
		t.Fatal("restoring settings must not redirect a saved key")
	}
}

func TestAISubEndpointEdit(t *testing.T) {
	var e aiSubEndpointEdit
	if e.changed(true, "", "https://r") || e.changed(true, "https://r", "https://relay.example") ||
		e.changed(false, "https://relay.example", "https://relay.example/v1") {
		t.Fatal("typing the initial address should not clear a key")
	}
	if e.changed(true, "https://relay.example/v1", "https://relay.example/openai") {
		t.Fatal("same origin should retain the current key")
	}
	if !e.changed(true, "https://relay.example/openai", "https://other.example/v1") {
		t.Fatal("changing provider must unbind the previous key")
	}
}

func TestAISubUsage(t *testing.T) {
	m := aisub.Metrics{ASR: 119 * time.Millisecond, MT: 240 * time.Millisecond, Requests: 3, Fallbacks: 1}
	cfg := aisub.Config{LLMInputPrice: "1", LLMOutputPrice: "5"}
	if got := aiSubUsage(m, cfg); strings.Contains(got, "费用") || !strings.Contains(got, "未报告") {
		t.Fatal("did not distinguish missing token counts from zero cost")
	}
	m.InputTokens, m.OutputTokens = 500, 60
	got := aiSubUsage(m, cfg)
	for _, want := range []string{"119 ms", "240 ms", "请求 3 次", "500", "60 token", "0.0008", "本地备用 1 次"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
	for _, price := range []string{"", "-1", "NaN", "Inf", "unknown"} {
		next := cfg
		next.LLMOutputPrice = price
		if strings.Contains(aiSubUsage(m, next), "费用") || !sameAISubSessionConfig(cfg, next) {
			t.Errorf("invalid display rate %q used for estimation or restarted session", price)
		}
	}
}
