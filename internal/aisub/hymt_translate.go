package aisub

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"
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
	return translateHyMTWithContext(ctx, baseURL, target, nil, texts, false)
}

func translateHyMTWithContext(ctx context.Context, baseURL, target string, preceding, texts []string, pandaLive bool) ([]string, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	hyMTJobs.startSubtitles()
	defer hyMTJobs.finish(false)
	return requestHyMT(ctx, baseURL, target, preceding, texts, pandaLive)
}

var errHyMTIncomplete = errors.New("Hy-MT3 未返回完整译文")

func requestHyMT(ctx context.Context, baseURL, target string, preceding, texts []string, pandaLive bool) ([]string, error) {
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
	// Do not append to the caller's history. A non-nil empty slice requests
	// live context for the first line without inheriting any earlier speech.
	previous := slices.Clip(preceding)
	for _, text := range texts {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		text = strings.TrimSpace(text)
		if text == "" {
			out = append(out, "")
			continue
		}
		prompt, temperature := hyMTLivePrompt(language, previous, text, pandaLive)
		if previous != nil {
			previous = append(previous[max(0, len(previous)-1):], text)
		}
		payload := map[string]any{
			"model": HyMTModelID, "stream": false, "max_tokens": 256,
			"temperature": temperature, "top_p": 0.6, "top_k": 20, "repeat_penalty": 1.05,
			"messages": []map[string]string{{"role": "user", "content": prompt}},
		}
		setHyMTAdapter(payload, baseURL, previous != nil, language, temperature)
		body, err := json.Marshal(payload)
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
			return out, errHyMTIncomplete
		}
		out = append(out, strings.TrimSpace(reply.Choices[0].Message.Content))
	}
	return out, nil
}
