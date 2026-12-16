package app

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"douyin/internal/aisub"
)

var aiSubTranslationStyles = []aiSubOption{
	{label: "通用", value: ""},
	{label: "自然口语", value: "natural"},
	{label: "忠实原文", value: "literal"},
	{label: "直播专用", value: "live"},
}

var aiSubGPTPresets = []aiSubOption{
	{label: "5.4 mini", value: "gpt-5.4-mini"},
	{label: "6.1 Terra", value: "gpt-6.1-terra"},
	{label: "6 Luna", value: "gpt-6-luna"},
}

var aiSubTranslationContext = []aiSubOption{
	{label: "不引用", value: "0"},
	{label: "前 1 句", value: "1"},
	{label: "前 2 句", value: "2"},
	{label: "前 3 句", value: "3"},
	{label: "前 4 句", value: "4"},
	{label: "前 5 句", value: "5"},
	{label: "前 6 句", value: "6"},
}

// Compare against the address before the user started typing. A partially
// typed first URL must not be mistaken for a switch to another provider.
type aiSubEndpointEdit struct {
	focused bool
	initial string
}

func (e *aiSubEndpointEdit) changed(focused bool, before, after string) bool {
	if !e.focused {
		e.initial = before
	}
	e.focused = focused
	return before != after && strings.TrimSpace(e.initial) != "" && !aisub.SameAPIOrigin(strings.TrimSpace(e.initial), strings.TrimSpace(after))
}

func (s *aiSubState) editingAPI(c *ui.Context) bool {
	return c.Focused(s.urlBox) || c.Focused(s.keyBox) || c.Focused(s.modelBox) ||
		c.Focused(s.llmURLBox) || c.Focused(s.llmKeyBox) || c.Focused(s.llmModelBox) || c.Focused(s.llmInstructionBox)
}

func (a *app) aiSubTranslationRows(c *ui.Context, row func(string, string, func()),
	textField func(string, *ui.Handle, *string, string, string, bool, *bool)) {
	s := &a.aiSub
	cfg := &s.cfg
	row("翻译接口地址", "填写可信的接口地址，字幕文本将发送到该服务。", func() {
		before := cfg.LLMBaseURL
		textField("aisub-llm-url", &s.llmURLBox, &cfg.LLMBaseURL, "https://api.openai.com/v1", "AI 翻译接口地址", false, nil)
		if s.llmEdit.changed(c.Focused(s.llmURLBox), before, cfg.LLMBaseURL) && cfg.LLMAPIKey != "" {
			cfg.LLMAPIKey, s.showLLMKey = "", false
			a.toast = "接口已更换，请重新填写对应的 API Key"
		}
	})
	note, placeholder := "不同服务需单独填写翻译密钥", "sk-..."
	if cfg.LocalASR {
		note = "本地识别时不会复用语音识别的 API Key"
	} else if aisub.SameAPIOrigin(cfg.BaseURL, cfg.LLMBaseURL) {
		note, placeholder = "留空则复用上方语音识别的 API Key", "留空复用上方 Key"
	}
	row("翻译 API Key", note, func() {
		textField("aisub-llm-key", &s.llmKeyBox, &cfg.LLMAPIKey, placeholder, "AI 翻译 API Key", true, &s.showLLMKey)
	})
	row("翻译模型名", "可选 GPT 预设，或直接填写服务支持的模型名。", func() {
		ui.Column(c.Key("aisub-llm-model-fields")).Gap(6).Children(func() {
			cur := ""
			var names []string
			for _, preset := range aiSubGPTPresets {
				names = append(names, preset.label)
				if cfg.LLMModel == preset.value {
					cur = preset.label
				}
			}
			segmented(c, "aisub-llm-presets", "GPT 翻译模型", cur, names, func(label string) {
				for _, preset := range aiSubGPTPresets {
					if label == preset.label {
						cfg.LLMModel = preset.value
						break
					}
				}
			})
			textField("aisub-llm-model", &s.llmModelBox, &cfg.LLMModel, "gpt-5.4-mini", "AI 翻译模型名", false, nil)
		})
	})
	row("直连翻译接口", "跳过客户端的代理设置，仅影响自定义翻译。", func() {
		ui.Switch(c.Key("aisub-llm-direct"), &cfg.LLMDirect).Label(tl("直连翻译接口开关"))
	})
	row("关闭模型推理", "默认跟随模型。支持 reasoning_effort 的服务可设为 none，减少等待。", func() {
		ui.Switch(c.Key("aisub-llm-reasoning"), &cfg.LLMNoReasoning).Label(tl("关闭翻译推理开关"))
	})
	row("翻译风格", "直播专用会提示模型保留说话人的语气和互动用语。", func() {
		aiSubSelect(c.Key("aisub-llm-style"), "选择翻译风格", &cfg.LLMStyle, aiSubTranslationStyles)
	})
	row("翻译上下文", "参考近期原文。引用越多，发送的文本越长。", func() {
		n := cfg.LLMContext
		if n == "" {
			n = "2"
		}
		selected := n
		aiSubSelect(c.Key("aisub-llm-context"), "选择上下文句数", &selected, aiSubTranslationContext)
		if selected != n {
			cfg.LLMContext = selected
		}
	})
	row("补充提示词", "可选，最多 1000 字。请勿输入密钥或个人信息。", func() {
		ui.Row(c.Key("aisub-llm-instruction-box")).Width(230).MinHeight(56).Padding(8, 10).Radius(8).
			Background(pal.searchTint).Border(1, onOff(c.Focused(s.llmInstructionBox), pal.focusBorder, pal.searchBorder)).Children(func() {
			ui.TextAreaBase(c.Key("aisub-llm-instruction"), &cfg.LLMInstruction).Bind(&s.llmInstructionBox).
				Grow(1).MinWidth(0).MaxHeight(110).FontSize(12.5).
				Placeholder(tl("例如，保留主播昵称和游戏术语")).Label(tl("AI 翻译补充提示词"))
		})
	})
	if aisub.LocalSupported() || cfg.LLMFallback {
		row("本地备用翻译", "同时加载 Hy-MT3。接口失败时改用本机翻译。", func() {
			ui.Switch(c.Key("aisub-llm-fallback"), &cfg.LLMFallback).Label(tl("本地备用翻译开关"))
		})
		if cfg.LLMFallback {
			a.aiSubServiceRows(c, row, true)
		}
	}
	row("翻译单价", "可选。按同一币种填写每百万 token 的输入和输出单价，仅用于估算。", func() {
		ui.Row(c.Key("aisub-llm-prices")).Gap(8).Children(func() {
			aiSubPrice(c, "aisub-llm-input-price", "输入", &s.llmInputPriceBox, &cfg.LLMInputPrice)
			aiSubPrice(c, "aisub-llm-output-price", "输出", &s.llmOutputPriceBox, &cfg.LLMOutputPrice)
		})
	})
}

func aiSubPrice(c *ui.Context, key, label string, box *ui.Handle, value *string) {
	ui.Row(c.Key(key+"-wrap")).Width(111).Height(32).PaddingX(8).Gap(6).Radius(8).AlignItems(ui.Center).
		Background(pal.searchTint).Border(1, onOff(c.Focused(*box), pal.focusBorder, pal.searchBorder)).Children(func() {
		ui.Text(c, tl(label)).FontSize(11.5).TextColor(pal.muted).SingleLine()
		ui.TextInputBase(c.Key(key), value).Bind(box).Grow(1).MinWidth(0).FontSize(12.5).Placeholder("—").Label(tl(label + "单价"))
	})
}

// Use only reported usage and the user's own relay prices. Missing usage
// must not be presented as a free request.
func aiSubUsage(m aisub.Metrics, cfg aisub.Config) string {
	var parts []string
	if m.ASR > 0 {
		parts = append(parts, fmt.Sprintf(tl("最近识别 %d ms"), m.ASR.Milliseconds()))
	}
	if m.MT > 0 {
		parts = append(parts, fmt.Sprintf(tl("最近翻译 %d ms"), m.MT.Milliseconds()))
	}
	if m.Requests > 0 {
		parts = append(parts, fmt.Sprintf(tl("请求 %d 次"), m.Requests))
		if m.InputTokens > 0 || m.OutputTokens > 0 {
			parts = append(parts, fmt.Sprintf(tl("已报告输入 %d、输出 %d token"), m.InputTokens, m.OutputTokens))
			in, errIn := strconv.ParseFloat(strings.TrimSpace(cfg.LLMInputPrice), 64)
			out, errOut := strconv.ParseFloat(strings.TrimSpace(cfg.LLMOutputPrice), 64)
			cost := (in*float64(m.InputTokens) + out*float64(m.OutputTokens)) / 1e6
			if errIn == nil && errOut == nil && in >= 0 && out >= 0 && !math.IsInf(cost, 0) && !math.IsNaN(cost) {
				price := strings.TrimRight(strings.TrimRight(strconv.FormatFloat(cost, 'f', 6, 64), "0"), ".")
				if cost > 0 && price == "0" {
					price = "<0.000001"
				}
				parts = append(parts, fmt.Sprintf(tl("估算费用 %s"), price))
			}
		} else {
			parts = append(parts, tl("接口未报告 token"))
		}
	}
	if m.Fallbacks > 0 {
		parts = append(parts, fmt.Sprintf(tl("本地备用 %d 次"), m.Fallbacks))
	}
	return strings.Join(parts, " · ")
}
