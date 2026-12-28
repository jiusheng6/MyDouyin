package bili

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestVideoConclusionWBIAndParsing1297(t *testing.T) {
	var seenQuery map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/x/frontend/finger/spi":
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"b_3": "b3", "b_4": "b4"}})
		case "/x/web-interface/nav":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": -101,
				"data": map[string]any{"wbi_img": map[string]any{
					"img_url": "https://i0.hdslb.com/bfs/wbi/7cd084941338484aae1ad9425b84077c.png",
					"sub_url": "https://i0.hdslb.com/bfs/wbi/4932caff0ff746eab6f01bf08b70ac45.png",
				}},
			})
		case "/x/web-interface/view/conclusion/get":
			seenQuery = map[string]string{
				"bvid":   r.URL.Query().Get("bvid"),
				"cid":    r.URL.Query().Get("cid"),
				"up_mid": r.URL.Query().Get("up_mid"),
				"w_rid":  r.URL.Query().Get("w_rid"),
				"wts":    r.URL.Query().Get("wts"),
			}
			switch r.URL.Query().Get("bvid") {
			case "BV1ai0000001":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code": 0,
					"data": map[string]any{
						"code": 0,
						"model_result": map[string]any{
							"result_type": 2,
							"summary":     "本期视频深入拆解了 Go 并发调度器与内存逃逸分析。",
							"outline": []map[string]any{
								{
									"title":     "GMP 调度模型核心",
									"timestamp": 15,
									"part_outline": []map[string]any{
										{"timestamp": 18, "content": "解释 G、M、P 三者协作关系"},
										{"timestamp": 84, "content": "演示 work-stealing 工作窃取过程"},
									},
								},
								{
									"title":     "逃逸分析实战优化",
									"timestamp": 210,
									"part_outline": []map[string]any{
										{"timestamp": 225, "content": "用 go build -gcflags=-m 定位堆分配"},
									},
								},
							},
						},
					},
				})
			case "BV1none00001":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code": 0,
					"data": map[string]any{
						"code":         1,
						"model_result": map[string]any{"result_type": 0, "summary": ""},
					},
				})
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := New(Config{BaseURL: srv.URL, HTTPClient: srv.Client()})

	got, err := c.VideoConclusion(context.Background(), "BV1ai0000001", 9001, 4242)
	if err != nil {
		t.Fatalf("VideoConclusion error: %v", err)
	}
	if seenQuery["bvid"] != "BV1ai0000001" || seenQuery["cid"] != "9001" || seenQuery["up_mid"] != "4242" || seenQuery["w_rid"] == "" || seenQuery["wts"] == "" {
		t.Fatalf("unexpected WBI query params: %+v", seenQuery)
	}
	if got == nil || !got.HasContent() || got.Source != VideoSummarySourceAI || got.ResultType != 2 {
		t.Fatalf("unexpected VideoSummary metadata: %+v", got)
	}
	if len(got.Outline) != 2 || got.Outline[0].Title != "GMP 调度模型核心" || got.Outline[0].At != 15*time.Second || len(got.Outline[0].Points) != 2 {
		t.Fatalf("unexpected outline: %+v", got.Outline)
	}
	if got.Outline[0].Points[1].At != 84*time.Second || got.Outline[1].Points[0].At != 225*time.Second {
		t.Fatalf("unexpected bullet timestamps: %+v", got.Outline)
	}

	md := FormatVideoSummaryMarkdown("Go 性能优化指南", got)
	if !strings.Contains(md, "# Go 性能优化指南") || !strings.Contains(md, "## [00:15] GMP 调度模型核心") || !strings.Contains(md, "- [01:24] 演示 work-stealing 工作窃取过程") {
		t.Fatalf("unexpected Markdown:\n%s", md)
	}

	empty, err := c.VideoConclusion(context.Background(), "BV1none00001", 9002, 4242)
	if err != nil {
		t.Fatalf("empty conclusion error: %v", err)
	}
	if empty == nil || empty.HasContent() || empty.Source != VideoSummarySourceNone {
		t.Fatalf("expected empty non-AI result, got %+v", empty)
	}
}

func TestBuildFallbackVideoSummary1297(t *testing.T) {
	t.Run("chapters_and_subtitles", func(t *testing.T) {
		chapters := []Chapter{
			{From: 0, To: 60 * time.Second, Title: "开场引入"},
			{From: 60 * time.Second, To: 180 * time.Second, Title: "核心拆解"},
		}
		cues := []SubtitleCue{
			{From: 5 * time.Second, To: 10 * time.Second, Text: "大家好欢迎收看本期视频"},
			{From: 70 * time.Second, To: 80 * time.Second, Text: "这里我们重点看架构设计"},
			{From: 95 * time.Second, To: 110 * time.Second, Text: "通过分段缓存避免卡顿"},
		}
		fb := BuildFallbackVideoSummary("BV1fb0000001", 100, chapters, cues)
		if fb == nil || !fb.HasContent() || fb.Source != VideoSummarySourceChapters {
			t.Fatalf("unexpected fallback: %+v", fb)
		}
		if len(fb.Outline) != 2 || fb.Outline[0].Title != "开场引入" || len(fb.Outline[0].Points) != 1 || len(fb.Outline[1].Points) != 2 {
			t.Fatalf("unexpected chapter outline: %+v", fb.Outline)
		}
		if !strings.Contains(fb.Summary, "共 2 个章节") {
			t.Fatalf("unexpected summary: %q", fb.Summary)
		}
	})

	t.Run("subtitles_only_grouped_into_60_90s_sections", func(t *testing.T) {
		var cues []SubtitleCue
		for i := range 10 {
			start := time.Duration(i*20) * time.Second
			cues = append(cues, SubtitleCue{
				From: start,
				To:   start + 15*time.Second,
				Text: "字幕内容第" + string(rune('A'+i)) + "句",
			})
		}
		fb := BuildFallbackVideoSummary("BV1fb0000002", 200, nil, cues)
		if fb == nil || !fb.HasContent() || fb.Source != VideoSummarySourceChapters {
			t.Fatalf("unexpected subtitle-only fallback: %+v", fb)
		}
		if len(fb.Outline) < 2 {
			t.Fatalf("expected >= 2 time-grouped sections for 180s subtitles, got %d: %+v", len(fb.Outline), fb.Outline)
		}
		if fb.Outline[0].At != 0 || fb.Outline[1].At < 60*time.Second {
			t.Fatalf("unexpected section start times: %+v", fb.Outline)
		}
	})

	t.Run("empty_returns_nil", func(t *testing.T) {
		if fb := BuildFallbackVideoSummary("BV1fb0000003", 300, nil, nil); fb != nil {
			t.Fatalf("expected nil fallback when no chapters or subtitles, got %+v", fb)
		}
	})
}
