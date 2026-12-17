package aisub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestChatTranslatorLocalOnly(t *testing.T) {
	if _, err := NewChatTranslator(t.Context(), "https://example.invalid/v1"); err == nil {
		t.Fatal("accepted an endpoint as a local installation")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := NewChatTranslator(ctx, ""); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Model    string
			Messages []struct{ Role, Content string }
			LoRA     []struct{ Scale *int }
		}
		i := int(calls.Add(1)) - 1
		texts := []string{"안녕 친구들", "good  morning"}
		if i >= len(texts) || r.Method != "POST" || r.URL.Path != "/v1/chat/completions" ||
			r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" ||
			json.NewDecoder(r.Body).Decode(&req) != nil || req.Model != HyMTModelID ||
			len(req.Messages) != 1 || req.Messages[0].Role != "user" ||
			req.Messages[0].Content != "将以下文本翻译为 简体中文，注意只需要输出翻译后的结果，不要额外解释：\n\n"+texts[i] ||
			len(req.LoRA) != 1 || req.LoRA[0].Scale == nil || *req.LoRA[0].Scale != 0 {
			t.Errorf("unexpected comment request %d: %+v", i, req)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		fmt.Fprintf(w, `{"choices":[{"message":{"content":%q},"finish_reason":"stop"}]}`, []string{" 大家\n好 ", "早上好"}[i])
	}))
	defer srv.Close()
	base := srv.URL + "/v1"
	hyMTAdapterServers.Store(base, struct{}{})
	defer hyMTAdapterServers.Delete(base)
	releases := 0
	tr := ChatTranslator{baseURL: base, release: func() { releases++ }}
	for _, tc := range []struct{ text, want string }{
		{" \t\n", ""}, {" 안녕\r\n친구들 ", "大家 好"}, {"good  morning", "早上好"},
	} {
		if got, err := tr.Translate(t.Context(), tc.text); err != nil || got != tc.want {
			t.Fatalf("got %q, %v", got, err)
		}
	}
	tr.Close()
	tr.Close()
	if _, err := tr.Translate(t.Context(), "closed"); err == nil || releases != 1 || calls.Load() != 2 {
		t.Fatalf("closed lease: %v, releases %d, requests %d", err, releases, calls.Load())
	}
}

func TestChatTranslatorTruncatedReplySkipsOnlyOne(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			fmt.Fprint(w, `{"choices":[{"message":{"content":"半句"},"finish_reason":"length"}]}`)
			return
		}
		fmt.Fprint(w, `{"choices":[{"message":{"content":"你好"},"finish_reason":"stop"}]}`)
	}))
	defer srv.Close()
	tr := ChatTranslator{baseURL: srv.URL + "/v1"}
	if got, err := tr.Translate(t.Context(), "long"); err != nil || got != "" {
		t.Fatalf("unexpected partial reply: %q, %v", got, err)
	}
	if got, err := tr.Translate(t.Context(), "hi"); err != nil || got != "你好" {
		t.Fatalf("next comment: %q, %v", got, err)
	}
}

func TestChatTranslatorYieldsToSubtitles(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	started := make(chan struct{})
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		i := calls.Add(1)
		if i == 1 {
			close(started)
			select {
			case <-r.Context().Done():
			case <-ctx.Done():
				t.Error("subtitle did not interrupt chat")
			}
			return
		}
		if i == 2 && strings.Contains(string(body), "subtitle") {
			fmt.Fprint(w, `{"choices":[{"message":{"content":"字幕"}}]}`)
		} else if i == 3 && strings.Contains(string(body), "comment") {
			fmt.Fprint(w, `{"choices":[{"message":{"content":"评论"}}]}`)
		} else {
			t.Errorf("unexpected call %d: %s", i, body)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer srv.Close()
	tr := ChatTranslator{baseURL: srv.URL + "/v1"}
	done := make(chan struct{})
	go func() {
		defer close(done)
		if got, err := tr.Translate(ctx, "comment"); err != nil || got != "评论" {
			t.Errorf("chat did not resume: %q, %v", got, err)
		}
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	lines, err := translateHyMT(ctx, tr.baseURL, "zh-CN", []string{"subtitle"})
	if err != nil || len(lines) != 1 || lines[0] != "字幕" {
		t.Errorf("subtitle: %q, %v", lines, err)
	}
	<-done
}

func TestChatTranslatorCancelWhileQueued(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		hyMTJobs.startSubtitles()
		defer hyMTJobs.finish(false)
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if _, err := (&ChatTranslator{}).Translate(ctx, "comment"); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("queue did not honor deadline: %v", err)
		}
	})
}

func TestChatTranslatorBoundedCancellation(t *testing.T) {
	for _, tc := range []struct {
		name string
		want int32
	}{{"caller canceled", 1}, {"subtitles interrupted twice", 2}} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				if calls.Add(1) > tc.want {
					t.Error("retried a discarded comment")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				if tc.want == 1 {
					cancel()
				} else {
					hyMTJobs.startSubtitles()
					hyMTJobs.finish(false)
				}
				select {
				case <-r.Context().Done():
				case <-time.After(3 * time.Second):
					t.Error("HTTP request was not canceled")
				}
			}))
			defer srv.Close()
			tr := ChatTranslator{baseURL: srv.URL + "/v1"}
			if got, err := tr.Translate(ctx, "comment"); got != "" || !errors.Is(err, context.Canceled) || calls.Load() != tc.want {
				t.Fatalf("got %q, %v after %d calls", got, err, calls.Load())
			}
		})
	}
}
