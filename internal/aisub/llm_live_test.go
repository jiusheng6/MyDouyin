package aisub

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSubtitleLLMDirectRequest(t *testing.T) {
	if SameAPIOrigin("https://a.invalid", "http://a.invalid") || SameAPIOrigin("https://a.invalid", "https://a.invalid:8443") ||
		!SameAPIOrigin("https://a.invalid/one", "https://A.invalid/two") {
		t.Fatal("unexpected credential origins")
	}
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var body struct {
			Messages []struct{ Content string }
			Effort   string `json:"reasoning_effort"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil || len(body.Messages) != 2 || r.URL.Path != "/v1/chat/completions" {
			t.Error("invalid chat request")
			return
		}
		if calls == 1 {
			if body.Effort != "none" || !strings.Contains(body.Messages[0].Content, "Keep names") || !strings.Contains(body.Messages[0].Content, "live speech") ||
				strings.Contains(body.Messages[1].Content, "old") || !strings.Contains(body.Messages[1].Content, "recent") || r.Header.Get("Authorization") != "" {
				t.Error("wrong provider, prompt or context")
			}
		} else if body.Effort != "" || strings.Contains(body.Messages[1].Content, "preceding_context") || r.Header.Get("Authorization") != "Bearer translation" {
			t.Error("defaults not respected")
		}
		fmt.Fprint(w, `{"choices":[{"message":{"content":"[\"你好\"]"}}],"usage":{"prompt_tokens":75,"completion_tokens":8}}`)
	}))
	defer srv.Close()
	cfg := Config{LLMBaseURL: srv.URL + "/v1", LLMModel: "test", LLMStyle: "live", LLMInstruction: "Keep names", LLMDirect: true,
		BaseURL: "https://asr.invalid", APIKey: "never", LLMNoReasoning: true, LLMContext: "1", TranslateMode: TranslateLLM}.Normalized()
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) { t.Fatal("used stream transport"); return nil, nil })}
	var usage Metrics
	tr := translator{cfg: cfg, http: client, usage: &usage}
	for i := 0; i < 2; i++ {
		vals, err := tr.translateLLM(t.Context(), []string{"old", "recent"}, []string{"안녕"})
		if err != nil || len(vals) != 1 || vals[0] != "你好" {
			t.Fatal(vals, err)
		}
		tr.cfg.LLMNoReasoning = false
		tr.cfg.LLMAPIKey = "translation"
		tr.cfg.LLMContext = "0"
	}
	if usage.Requests != 2 || usage.InputTokens != 150 || usage.OutputTokens != 16 {
		t.Fatal(usage)
	}
}

func TestSubtitleLLMFallbackAndRecovery(t *testing.T) {
	calls := 0
	hy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("key reached local fallback")
		}
		fmt.Fprint(w, `{"choices":[{"message":{"content":"本机"}}]}`)
	}))
	defer hy.Close()
	client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		if calls == 1 {
			return &http.Response{StatusCode: 429, Body: http.NoBody}, nil
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"choices":[{"message":{"content":"[\"网络\"]"}}]}`))}, nil
	})}
	cfg := Config{TranslateMode: TranslateLLM, LLMBaseURL: "https://example.invalid", LLMAPIKey: "test", LLMFallback: true, TargetLang: "zh-CN"}
	tr := translator{http: client, cfg: cfg, hyBaseURL: hy.URL + "/v1"}
	s := subtitleSession{ctx: t.Context(), live: true, status: Status{Kind: StatusRunning}, store: NewCueStore()}
	var retry time.Time
	for i, want := range []string{"本机", "本机", "网络"} {
		if i == 2 {
			retry = time.Time{}
		}
		at := time.Duration(i) * time.Second
		c := Cue{Text: "안녕", Start: at, End: at + time.Second}
		s.store.Append(c)
		s.translateJob(t.Context(), tr, translationJob{cues: []Cue{c}, detected: "ko"}, &retry)
		if s.Cues()[i].Translated != want {
			t.Fatalf("wrong source %v", s.Cues())
		}
	}
	if calls != 2 || s.status.Metrics.Fallbacks != 2 || s.status.Detail != "" {
		t.Fatalf("status %+v", s.status)
	}
}

func TestSubtitleLLMContinuation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	store := NewCueStore()
	jobs := make(chan translationJob, 4)
	for i, line := range []string{"오늘은", "어때요?", "저는", "괜찮아요."} {
		at := time.Duration(i) * time.Second
		if i == 3 {
			at += 5 * time.Second
		}
		cue := Cue{Text: line, Start: at, End: at + time.Second}
		store.Append(cue)
		jobs <- translationJob{cues: []Cue{cue}, detected: "ko"}
	}
	close(jobs)
	if n := len(store.preceding(9*time.Second, 6)); n != 1 {
		t.Fatal(n)
	}
	if n := len(store.preceding(3*time.Second, 6)); n != 3 {
		t.Fatal(n)
	}
	calls := 0
	client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		content := `["单句"]`
		if calls == 1 {
			content = `["今天","怎么样？"]`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(fmt.Sprintf(`{"choices":[{"message":{"content":%q}}]}`, content)))}, nil
	})}
	s := subtitleSession{ctx: ctx, live: true, store: store, status: Status{Kind: StatusRunning}}
	s.translate(ctx, translator{cfg: Config{TranslateMode: TranslateLLM, LLMBaseURL: "https://example.invalid", LLMStyle: "live", TargetLang: "zh-CN"}, http: client}, jobs)
	if calls != 3 || s.Cues()[1].Translated != "怎么样？" || s.Cues()[3].Translated != "单句" {
		t.Fatal(calls, s.Cues())
	}
}
