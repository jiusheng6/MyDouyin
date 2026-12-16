package aisub

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

func hyMTTarget(target string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(target)) {
	case "", "zh", "zh-cn", "zh-hans":
		return "简体中文", nil
	case "zh-tw", "zh-hk", "zh-hant":
		return "繁体中文", nil
	case "en":
		return "英语", nil
	default:
		return "", errors.New("Hy-MT3 暂不支持所选字幕目标语言")
	}
}

// Hy-MT3's translation template expects a single user message. Give each
// cue its own request so the model never has to reproduce JSON or timestamps.
func translateHyMT(ctx context.Context, baseURL, target string, texts []string) ([]string, error) {
	return translateHyMTWithContext(ctx, baseURL, target, nil, texts)
}

// Use the Hy-MT3 model card's background-information template for a short
// Korean exchange. Keep the previous source separate from the text to translate.
func hyMTPrompt(language, previous, text string) string {
	hasHangul := func(r rune) bool { return unicode.Is(unicode.Hangul, r) }
	previous = strings.TrimSpace(previous)
	if (language == "简体中文" || language == "繁体中文") && previous != text &&
		strings.ContainsFunc(text, hasHangul) && strings.ContainsFunc(previous, hasHangul) &&
		utf8.RuneCountInString(previous) <= 96 && !strings.ContainsAny(previous, "〖〗") {
		return "〖背景信息〗\n" + strings.Join(strings.Fields(previous), " ") +
			"\n请结合背景信息将以下文本翻译为 " + language + "。\n〖待翻译文本〗\n" + text
	}
	return "将以下文本翻译为 " + language + "，注意只需要输出翻译后的结果，不要额外解释：\n\n" + text
}

func translateHyMTWithContext(ctx context.Context, baseURL, target string, preceding, texts []string) ([]string, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	endpoint := strings.TrimSuffix(strings.TrimPrefix(baseURL, "http://"), "/v1")
	addr, err := netip.ParseAddrPort(endpoint)
	if err != nil || addr.Addr().String() != "127.0.0.1" || addr.Port() == 0 || baseURL != "http://"+addr.String()+"/v1" {
		return nil, errors.New("Hy-MT3 本机服务未就绪")
	}
	language, err := hyMTTarget(target)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	out := make([]string, 0, len(texts))
	var previous string
	if len(preceding) > 0 {
		previous = preceding[len(preceding)-1]
	}
	for _, text := range texts {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		text = strings.TrimSpace(text)
		if text == "" {
			out = append(out, "")
			continue
		}
		prompt := hyMTPrompt(language, previous, text)
		if len(preceding) > 0 {
			previous = text
		}
		body, err := json.Marshal(map[string]any{
			"model": HyMTModelID, "stream": false, "max_tokens": 256,
			"temperature": 0.7, "top_p": 0.6, "top_k": 20, "repeat_penalty": 1.05,
			"messages": []map[string]string{{"role": "user", "content": prompt}},
		})
		if err != nil {
			return out, err
		}
		var reply struct {
			Choices []struct {
				Message      struct{ Content string }
				FinishReason string `json:"finish_reason"`
			}
		}
		if err := endpointRequest(ctx, hyMTHTTP, "Hy-MT3", http.MethodPost, baseURL, "chat/completions", "", "application/json", bytes.NewReader(body), &reply); err != nil {
			return out, err
		}
		if len(reply.Choices) == 0 || reply.Choices[0].FinishReason == "length" || strings.TrimSpace(reply.Choices[0].Message.Content) == "" {
			return out, errors.New("Hy-MT3 未返回完整译文")
		}
		out = append(out, strings.TrimSpace(reply.Choices[0].Message.Content))
	}
	return out, nil
}
