package bili

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"context"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func wrapSegElems(elems ...[]byte) []byte {
	var wire []byte
	for _, e := range elems {
		wire = binary.AppendUvarint(wire, uint64(1<<3|2))
		wire = binary.AppendUvarint(wire, uint64(len(e)))
		wire = append(wire, e...)
	}
	return wire
}

func TestParseDanmakuSegSanitizationAndModes1194(t *testing.T) {
	wire := wrapSegElems(
		// Normal scrolling, top pinned, bottom pinned, reverse scrolling (mode 6 -> 1)
		encodeTestDanmakuElem(1, 1500, 1, 0xFB7299, "前方高能\n第二行\t测试"),
		encodeTestDanmakuElem(2, 3000, 5, 0x00FF00, "  顶部固定字幕\r\n"),
		encodeTestDanmakuElem(3, 4500, 4, 0x000000, "底部黑色自动转白"),
		encodeTestDanmakuElem(4, 6000, 6, 0x199BFF, "逆向弹幕"),
		// Mode 7 advanced positioned JSON array: must extract [4] text cleanly instead of leaking raw JSON!
		encodeTestDanmakuElem(5, 7500, 7, 0xFFFF00, `[0.15,0.5,"1-1",4.5,"高级弹幕/n正文内容",0,0,0.5,0.5,500,0,true,"SimHei",1]`),
		// Mode 7 malformed / non-string element [4]: must be dropped
		encodeTestDanmakuElem(6, 8000, 7, 0xFFFFFF, `[0.1,0.2,"1-1",3.0,12345]`),
		// Mode 8 code danmaku and mode 9 BAS structured danmaku: must be dropped
		encodeTestDanmakuElem(7, 9000, 8, 0xFFFFFF, `Player.jump(100);`),
		encodeTestDanmakuElem(8, 9500, 9, 0xFFFFFF, `def text t { content = "BAS" }`),
		// Control chars / bidi overrides / whitespace-only: cleaned or dropped
		encodeTestDanmakuElem(9, 10000, 1, 0xFFFFFF, "\u202e反转控制符\x00测试"),
		encodeTestDanmakuElem(10, 10500, 1, 0xFFFFFF, "  \r\n\t  "),
		// Negative progress clamped to 0
		encodeTestDanmakuElem(11, -500, 1, 0xFFFFFF, "开场负时间"),
	)

	got := ParseDanmakuSeg(wire, 100)
	if len(got) != 7 {
		t.Fatalf("got %d danmaku, want 7: %+v", len(got), got)
	}

	if got[0].Text != "前方高能 第二行 测试" || got[0].Mode != 1 || got[0].Color != 0xFB7299 {
		t.Fatalf("dm[0] = %+v", got[0])
	}
	if got[1].Text != "顶部固定字幕" || got[1].Mode != 5 || got[1].Color != 0x00FF00 {
		t.Fatalf("dm[1] = %+v", got[1])
	}
	if got[2].Text != "底部黑色自动转白" || got[2].Mode != 4 || got[2].Color != 0xFFFFFF {
		t.Fatalf("dm[2] = %+v (expected black 0x000000 normalized to white 0xFFFFFF)", got[2])
	}
	if got[3].Text != "逆向弹幕" || got[3].Mode != 1 || got[3].Color != 0x199BFF {
		t.Fatalf("dm[3] = %+v", got[3])
	}
	if got[4].Text != "高级弹幕 正文内容" || got[4].Mode != 1 || got[4].Color != 0xFFFF00 {
		t.Fatalf("dm[4] mode-7 extraction failed: %+v", got[4])
	}
	if got[5].Text != "反转控制符测试" || strings.ContainsRune(got[5].Text, '\u202e') || strings.ContainsRune(got[5].Text, 0) {
		t.Fatalf("dm[5] bidi/control sanitize failed: %+v", got[5])
	}
	if got[6].At != 0 || got[6].Text != "开场负时间" {
		t.Fatalf("dm[6] negative progress clamp failed: %+v", got[6])
	}
}

func TestParseDanmakuXMLCompressedAndFiltered1194(t *testing.T) {
	xmlDoc := `<?xml version="1.0" encoding="UTF-8"?><i>
		<d p="12.500,1,25,16777215,1700000000,0,abcd,9001">普通XML弹幕</d>
		<d p="20.000,5,25,16478873,1700000001,0,abcd,9002">顶部XML</d>
		<d p="25.000,7,25,16776960,1700000002,2,abcd,9003">[0,0,"1-1",4,"高级XML提取"]</d>
		<d p="30.000,8,25,16777215,1700000003,2,abcd,9004">Script.run()</d>
		<d p="35.000,9,25,16777215,1700000004,2,abcd,9005">def text bas {}</d>
	</i>`

	compressRawFlate := func(in []byte) []byte {
		var buf bytes.Buffer
		w, _ := flate.NewWriter(&buf, flate.DefaultCompression)
		_, _ = w.Write(in)
		_ = w.Close()
		return buf.Bytes()
	}
	compressZlib := func(in []byte) []byte {
		var buf bytes.Buffer
		w := zlib.NewWriter(&buf)
		_, _ = w.Write(in)
		_ = w.Close()
		return buf.Bytes()
	}
	compressGzip := func(in []byte) []byte {
		var buf bytes.Buffer
		w := gzip.NewWriter(&buf)
		_, _ = w.Write(in)
		_ = w.Close()
		return buf.Bytes()
	}

	for _, tc := range []struct {
		name string
		data []byte
	}{
		{"plain", []byte(xmlDoc)},
		{"raw_deflate", compressRawFlate([]byte(xmlDoc))},
		{"zlib", compressZlib([]byte(xmlDoc))},
		{"gzip", compressGzip([]byte(xmlDoc))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseDanmakuXML(tc.data, 100)
			if len(got) != 3 {
				t.Fatalf("len = %d, want 3: %+v", len(got), got)
			}
			if got[0].ID != 9001 || got[0].At != 12500*time.Millisecond || got[0].Text != "普通XML弹幕" {
				t.Fatalf("got[0] = %+v", got[0])
			}
			if got[1].ID != 9002 || got[1].Mode != 5 || got[1].Color != 16478873 {
				t.Fatalf("got[1] = %+v", got[1])
			}
			if got[2].ID != 9003 || got[2].Mode != 1 || got[2].Text != "高级XML提取" {
				t.Fatalf("got[2] = %+v", got[2])
			}
		})
	}
}

func TestDanmakuWBIRetryAndXMLFallback1194(t *testing.T) {
	t.Run("retries_with_wbi_on_risk_json", func(t *testing.T) {
		var wbiHits atomic.Int32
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
			case "/x/v2/dm/web/seg.so":
				// Simulate HTTP 200 with JSON risk-control error (previously swallowed silently!)
				_, _ = w.Write([]byte(`{"code":-352,"message":"风控校验失败"}`))
			case "/x/v2/dm/wbi/web/seg.so":
				wbiHits.Add(1)
				if r.URL.Query().Get("w_rid") == "" || r.URL.Query().Get("wts") == "" {
					t.Errorf("missing WBI signature on %s", r.URL.RawQuery)
				}
				// Also test deflate Content-Encoding decompression on seg.so!
				wire := wrapSegElems(encodeTestDanmakuElem(501, 5000, 5, 0xFB7299, "WBI重签成功"))
				var buf bytes.Buffer
				zw := zlib.NewWriter(&buf)
				_, _ = zw.Write(wire)
				_ = zw.Close()
				w.Header().Set("Content-Encoding", "deflate")
				_, _ = w.Write(buf.Bytes())
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		c := New(Config{BaseURL: srv.URL, HTTPClient: srv.Client()})
		got, err := c.Danmaku(context.Background(), 999, 2*time.Minute)
		if err != nil {
			t.Fatalf("Danmaku error: %v", err)
		}
		if wbiHits.Load() != 1 {
			t.Fatalf("wbiHits = %d, want 1", wbiHits.Load())
		}
		if len(got) != 1 || got[0].Text != "WBI重签成功" || got[0].Mode != 5 {
			t.Fatalf("got = %+v", got)
		}
	})

	t.Run("falls_back_to_deflate_xml_list_so", func(t *testing.T) {
		var xmlHits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/x/frontend/finger/spi":
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"b_3": "b3", "b_4": "b4"}})
			case "/x/v2/dm/web/seg.so", "/x/v2/dm/wbi/web/seg.so":
				w.WriteHeader(http.StatusPreconditionFailed)
			case "/x/v1/dm/list.so":
				xmlHits.Add(1)
				var buf bytes.Buffer
				fw, _ := flate.NewWriter(&buf, flate.DefaultCompression)
				_, _ = fw.Write([]byte(`<i><d p="18.0,1,25,16777215,1700000000,0,h,701">XML兜底弹幕</d></i>`))
				_ = fw.Close()
				_, _ = w.Write(buf.Bytes())
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		c := New(Config{BaseURL: srv.URL, HTTPClient: srv.Client()})
		got, err := c.Danmaku(context.Background(), 888, 2*time.Minute)
		if err != nil {
			t.Fatalf("Danmaku XML fallback error: %v", err)
		}
		if xmlHits.Load() != 1 || len(got) != 1 || got[0].Text != "XML兜底弹幕" {
			t.Fatalf("xmlHits=%d got=%+v", xmlHits.Load(), got)
		}
	})

	t.Run("deduplicates_duplicate_ids_across_segments", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/x/v2/dm/web/seg.so" {
				http.NotFound(w, r)
				return
			}
			switch r.URL.Query().Get("segment_index") {
			case "1":
				_, _ = w.Write(wrapSegElems(
					encodeTestDanmakuElem(101, 359000, 1, 0xFFFFFF, "边界弹幕"),
					encodeTestDanmakuElem(100, 10000, 1, 0xFFFFFF, "首段弹幕"),
				))
			case "2":
				_, _ = w.Write(wrapSegElems(
					encodeTestDanmakuElem(101, 359000, 1, 0xFFFFFF, "边界弹幕"),
					encodeTestDanmakuElem(102, 420000, 1, 0xFFFFFF, "第二段弹幕"),
				))
			}
		}))
		defer srv.Close()

		c := New(Config{BaseURL: srv.URL, HTTPClient: srv.Client()})
		got, err := c.Danmaku(context.Background(), 777, 10*time.Minute)
		if err != nil {
			t.Fatalf("Danmaku error: %v", err)
		}
		if len(got) != 3 || got[0].ID != 100 || got[1].ID != 101 || got[2].ID != 102 {
			t.Fatalf("dedupe/sort failed: %+v", got)
		}
	})
}
