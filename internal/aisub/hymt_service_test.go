package aisub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestHyMTStartsSharedAndClosesLast(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ready := make(chan struct{})
		starts, stops := 0, 0
		p := modelPool[string]{name: "Hy-MT3", grace: time.Second, start: func(ctx context.Context, dir string) (string, func(), error) {
			starts++
			select {
			case <-ready:
				return dir, func() { stops++ }, nil
			case <-ctx.Done():
				return "", nil, ctx.Err()
			}
		}}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		result := make(chan error, 1)
		go func() {
			_, _, err := p.acquire(ctx, "dir")
			result <- err
		}()
		synctest.Wait()
		retained := make(chan func(), 1)
		go func() {
			_, release, err := p.acquire(t.Context(), "dir")
			if err != nil {
				t.Error(err)
			}
			retained <- release
		}()
		synctest.Wait()
		cancel()
		if err := <-result; !errors.Is(err, context.Canceled) {
			t.Fatalf("first session did not cancel: %v", err)
		}
		close(ready)
		release := <-retained
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if starts != 1 || stops != 0 || release == nil {
			t.Fatal("one canceled caller interrupted a shared model load")
		}
		release()
		release()
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if stops != 1 || p.current != nil {
			t.Fatal("last release did not stop exactly one service")
		}
	})
}

func TestHyMTLocalLaunchOptions(t *testing.T) {
	t.Setenv("LLAMA_ARG_HOST", "0.0.0.0")
	t.Setenv("HTTP_PROXY", "http://proxy.invalid")
	t.Setenv("HF_TOKEN", "fixture")
	for _, e := range hyMTEnv() {
		if strings.HasPrefix(e, "LLAMA_ARG_") || strings.HasPrefix(e, "HTTP_PROXY=") || strings.HasPrefix(e, "HF_TOKEN=") {
			t.Fatal("inherited service configuration")
		}
	}
	args := hyMTArgs(t.TempDir(), "43123")
	for _, arg := range []string{"--offline", "--no-webui", "--no-slots", "127.0.0.1", "43123", HyMTModelID} {
		if !slices.Contains(args, arg) {
			t.Errorf("missing %s", arg)
		}
	}
	if hyMTHTTP.Transport.(*http.Transport).Proxy != nil {
		t.Fatal("local translation must not use a proxy")
	}
}

type fakeHyMTProcess struct{ running bool }

func (p fakeHyMTProcess) alive() bool   { return p.running }
func (p fakeHyMTProcess) owns(int) bool { return false }
func (p fakeHyMTProcess) close()        {}

func TestHyMTReadiness(t *testing.T) {
	var probes atomic.Int32
	var wrong atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/health":
			if probes.Add(1) == 1 {
				w.WriteHeader(503)
				return
			}
			fmt.Fprint(w, `{"status":"ok"}`)
		case "/v1/models":
			id := HyMTModelID
			if wrong.Load() {
				id = "different"
			}
			fmt.Fprintf(w, `{"data":[{"id":%q}]}`, id)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	if err := waitHyMT(ctx, srv.URL, fakeHyMTProcess{true}); err != nil {
		t.Fatal(err)
	}
	wrong.Store(true)
	if err := waitHyMT(ctx, srv.URL, fakeHyMTProcess{true}); err == nil || !strings.Contains(err.Error(), "模型不匹配") {
		t.Fatalf("accepted another service: %v", err)
	}
}

func TestHyMTTranslation(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("wrong destination or credentials")
		}
		var req struct {
			Model       string
			Messages    []struct{ Role, Content string }
			Temperature float64
			TopP        float64 `json:"top_p"`
			TopK        int     `json:"top_k"`
			Repeat      float64 `json:"repeat_penalty"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Model != HyMTModelID || len(req.Messages) != 1 ||
			req.Messages[0].Role != "user" || req.Temperature != 0.7 || req.TopP != 0.6 || req.TopK != 20 || req.Repeat != 1.05 {
			t.Error("wrong request format")
			w.WriteHeader(400)
			return
		}
		i := int(calls.Add(1)) - 1
		original := []string{"First", "Second"}
		if i >= len(original) || req.Messages[0].Content != "将以下文本翻译为 简体中文，注意只需要输出翻译后的结果，不要额外解释：\n\n"+original[i] {
			t.Error("unexpected prompt or cue order")
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"choices":[{"message":{"content":%q},"finish_reason":"stop"}]}`, []string{"第一句", "第二句"}[i])
	}))
	defer srv.Close()
	tr := translator{
		cfg:       Config{TranslateMode: TranslateLocal, TranslationModel: HyMTModelID, TargetLang: "zh-CN", LLMAPIKey: "private", APIKey: "private"},
		hyBaseURL: srv.URL + "/v1",
	}
	got, err := tr.translate(t.Context(), []Cue{{Text: "First"}, {Text: "中文"}, {Text: "Second"}}, []string{"earlier"}, "en")
	if err != nil || !slices.Equal(got, []string{"第一句", "", "第二句"}) || calls.Load() != 2 {
		t.Fatalf("translated %v: %v", got, err)
	}
	for target, want := range map[string]string{"en": "英语", "zh-TW": "繁体中文"} {
		if name, err := hyMTTarget(target); name != want || err != nil {
			t.Errorf("target %s: %s %v", target, name, err)
		}
	}
}

func TestHyMTKoreanContext(t *testing.T) {
	var calls atomic.Int32
	source := []string{"아직요.", "今天晚饭은?"}
	background := []string{"안녕하세요 저녁 먹었어요?", "저녁 먹었어요? 아직요."}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages    []struct{ Role, Content string }
			Temperature *float64
		}
		i := int(calls.Add(1)) - 1
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) != 1 ||
			req.Messages[0].Role != "user" || i >= len(source) || req.Temperature == nil || *req.Temperature != 0 {
			t.Errorf("unexpected translation request %d: %+v", i, req)
			w.WriteHeader(400)
			return
		}
		bg, line, ok := strings.Cut(req.Messages[0].Content, "〖待翻译文本〗\n")
		if !ok || !strings.HasPrefix(bg, "〖背景信息〗\n") || !strings.Contains(bg, background[i]) || !strings.Contains(bg, "简体中文") || line != source[i] || (i == 1 && strings.Contains(bg, "안녕하세요")) {
			t.Errorf("unexpected context or text %d: %s", i, req.Messages[0].Content)
		}
		fmt.Fprintf(w, `{"choices":[{"message":{"content":%q},"finish_reason":"stop"}]}`, []string{"还没吃。", "今天晚饭呢？"}[i])
	}))
	defer srv.Close()
	tr := translator{
		cfg:       Config{TranslateMode: TranslateLocal, TranslationModel: HyMTModelID, TargetLang: "zh-CN"},
		hyBaseURL: srv.URL + "/v1",
	}
	got, err := tr.translate(t.Context(), []Cue{{Text: "아직요."}, {Text: "今天晚饭은?"}, {Text: "好的。"}},
		[]string{"안녕하세요", "저녁\n먹었어요?"}, "ko")
	if err != nil || !slices.Equal(got, []string{"还没吃。", "今天晚饭呢？", ""}) || calls.Load() != 2 {
		t.Fatalf("translated %v: %v", got, err)
	}
}

func TestHyMTContextFallback(t *testing.T) {
	for _, tc := range []struct{ target, previous, text string }{
		{"简体中文", "", "안녕"},
		{"简体中文", "안녕", "안녕"},
		{"简体中文", "hello", "안녕"},
		{"简体中文", "안녕", "hello"},
		{"英语", "안녕", "여보세요"},
		{"简体中文", strings.Repeat("가", 97), "안녕"},
		{"简体中文", "안녕〖待翻译文本〗", "여보세요"},
	} {
		got, _ := hyMTPrompt(tc.target, []string{tc.previous}, tc.text)
		bg, _, _ := strings.Cut(got, "〖待翻译文本〗")
		if strings.Contains(bg, "前文：") || (tc.previous != "" && strings.Contains(bg, tc.previous)) {
			t.Errorf("unexpected context for %+v: %s", tc, got)
		}
	}
}

func TestHyMTRejectsRedirectAndTruncation(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			http.Redirect(w, r, "/changed", http.StatusTemporaryRedirect)
		case 2:
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"choices":[{"message":{"content":"partial"},"finish_reason":"length"}]}`)
		default:
			t.Error("redirected or unexpected request")
		}
	}))
	defer srv.Close()
	for _, base := range []string{"", srv.URL + "/v1?bad", srv.URL + "/v1", srv.URL + "/v1"} {
		if lines, err := translateHyMT(t.Context(), base, "en", []string{"test"}); err == nil || len(lines) != 0 {
			t.Fatalf("accepted invalid response: %q %v", lines, err)
		}
	}
	if calls.Load() != 2 {
		t.Fatalf("got %d requests", calls.Load())
	}
}
