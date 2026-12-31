package plugin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

func pbVarint(dst []byte, v uint64) []byte {
	for v >= 0x80 {
		dst = append(dst, byte(v&0x7F)|0x80)
		v >>= 7
	}
	return append(dst, byte(v))
}

func pbTag(dst []byte, fieldNo, wt int) []byte {
	return pbVarint(dst, uint64(fieldNo<<3|wt))
}

func pbBytes(dst []byte, fieldNo int, b []byte) []byte {
	dst = pbTag(dst, fieldNo, 2)
	dst = pbVarint(dst, uint64(len(b)))
	return append(dst, b...)
}

func pbStr(dst []byte, fieldNo int, s string) []byte {
	return pbBytes(dst, fieldNo, []byte(s))
}

func pbUint(dst []byte, fieldNo int, v uint64) []byte {
	dst = pbTag(dst, fieldNo, 0)
	return pbVarint(dst, v)
}

func buildYspPageFixture(channels [][4]string) []byte {
	var mod []byte
	mod = pbStr(mod, 2, "tvChannel")
	for _, ch := range channels {
		// ch: pid, name, streamId, channelType
		var entry []byte
		entry = pbStr(entry, 2, ch[1])
		entry = pbStr(entry, 4, ch[0])
		entry = pbStr(entry, 5, "https://resources.yangshipin.cn/logo/"+ch[0]+".png")
		entry = pbStr(entry, 6, ch[2])
		entry = pbStr(entry, 11, ch[3])
		mod = pbBytes(mod, 15, entry)
	}
	var data []byte
	data = pbStr(data, 1, "PG00000004")
	data = pbBytes(data, 2, mod)
	var resp []byte
	resp = pbUint(resp, 1, 200)
	resp = pbBytes(resp, 2, data)
	return resp
}

func buildYspEpgFixture(now int64) []byte {
	var p []byte
	p = pbStr(p, 1, "prog-1")
	p = pbStr(p, 2, "央视频黄金剧场")
	p = pbUint(p, 3, uint64(now-1800))
	p = pbUint(p, 4, uint64(now+1800))
	p = pbStr(p, 5, "18:00")
	p = pbStr(p, 6, "19:00")
	var resp []byte
	resp = pbUint(resp, 1, 200)
	resp = pbBytes(resp, 2, p)
	return resp
}

func TestCCTVPluginExtendedSourcesWithBridge(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	defer SetCCTVLiveBridgeHandler(nil)

	now := time.Now().Unix()
	pagePB := buildYspPageFixture([][4]string{
		{"600002309", "北京卫视", "2024052703", "weishi"},
		{"600002521", "江苏卫视", "2024171103", "weishi"},
		{"600002483", "东方卫视", "2024054503", "weishi"},
		{"600002520", "浙江卫视", "2024054703", "weishi"},
		{"600002475", "湖南卫视", "2024054803", "weishi"},
		{"600002508", "湖北卫视", "2024171203", "weishi"},
		{"600002485", "广东卫视", "2024060903", "weishi"},
		{"600002509", "广西卫视", "2024060703", "weishi"},
		{"610007058", "吉林卫视", "2051219401", "weishi"},
		{"600002498", "黑龙江卫视", "2029797003", "weishi"},
		{"600014550", "CGTN", "2024181701", "yangshi"},
	})
	epgPB := buildYspEpgFixture(now)

	cctvSrv := cctvFixtureServer(t, nil)
	defer cctvSrv.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/ysp/page/PG00000004":
			w.Header().Set("Content-Type", "application/octet-stream")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(pagePB)
			return
		case strings.HasPrefix(r.URL.Path, "/ysp/epg/"):
			w.Header().Set("Content-Type", "application/octet-stream")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(epgPB)
			return
		default:
			cctvSrv.Config.Handler.ServeHTTP(w, r)
			return
		}
	}))
	defer srv.Close()

	SetCCTVLiveBridgeHandler(func(ctx context.Context, method, rawURL string, body []byte) (int, []byte, error) {
		u, err := url.Parse(rawURL)
		if err != nil {
			return 400, nil, err
		}
		switch u.Path {
		case "/health":
			return 200, []byte(`{"ok":true}`), nil
		case "/gdtv/list":
			if u.Query().Get("category") == "1" {
				b, _ := json.Marshal([]map[string]any{
					{"pk": 85, "name": "广东新闻广播", "avatarUrl": "https://img.gdtv.cn/85.png"},
				})
				return 200, b, nil
			}
			b, _ := json.Marshal([]map[string]any{
				{"pk": 44, "name": "广东珠江", "avatarUrl": "https://img.gdtv.cn/44.png"},
				{"pk": 47, "name": "广东体育", "avatarUrl": "https://img.gdtv.cn/47.png"},
			})
			return 200, b, nil
		case "/gdtv/epg":
			var req struct {
				PKs []int `json:"pks"`
			}
			_ = json.Unmarshal(body, &req)
			out := map[string][]map[string]any{}
			for _, pk := range req.PKs {
				title := "广东珠江剧场"
				if pk != 44 {
					title = fmt.Sprintf("荔枝网节目-%d", pk)
				}
				out[strconv.Itoa(pk)] = []map[string]any{
					{"title": title, "startTime": now - 600, "endTime": now + 600, "showTime": "18:00"},
				}
			}
			b, _ := json.Marshal(out)
			return 200, b, nil
		case "/ysp/resolve":
			var req struct {
				PID string `json:"pid"`
			}
			if err := json.Unmarshal(body, &req); err != nil || req.PID == "" {
				return 400, []byte(`{"error":"missing pid"}`), nil
			}
			lines := []map[string]any{
				{"defn": "fhd", "label": "央视频 · 蓝光 1080P", "url": "https://live-dtocnc-cdn.ysp.cctv.cn/t/" + req.PID + "_fhd.m3u8"},
				{"defn": "shd", "label": "央视频 · 超清 720P", "url": "https://live-dtocnc-cdn.ysp.cctv.cn/t/" + req.PID + "_shd.m3u8"},
				{"defn": "hd", "label": "央视频 · 高清 540P", "url": "https://live-dtocnc-cdn.ysp.cctv.cn/t/" + req.PID + "_hd.m3u8"},
			}
			b, _ := json.Marshal(map[string]any{"lines": lines})
			return 200, b, nil
		case "/gdtv/stream":
			var req struct {
				PK    int  `json:"pk"`
				Radio bool `json:"radio"`
			}
			_ = json.Unmarshal(body, &req)
			u := "https://tcdn.itouchtv.cn/live/gdzj.m3u8?t_token=tok"
			if req.Radio {
				u = "https://rlizhi.gdtv.cn/audio/fm914.m3u8?auth_key=tok"
			}
			b, _ := json.Marshal(map[string]string{"url": u})
			return 200, b, nil
		}
		return 404, nil, fmt.Errorf("unhandled mock bridge path %s", u.Path)
	})

	reg, _ := installCCTVPlugin(t)
	defer reg.Close()
	m, _ := reg.Manifest("cctv")

	// Open matchers cover yangshipin pid URLs and GDTv detail URLs.
	if id, _, _, ok := m.MatchOpen("https://www.yangshipin.cn/tv/home?pid=600002475"); !ok || id != "600002475" {
		t.Fatalf("MatchOpen ysp URL = (%q, %v)", id, ok)
	}
	if id, _, _, ok := m.MatchOpen("https://www.gdtv.cn/tvChannelDetail/44"); !ok || id != "tvChannelDetail/44" {
		t.Fatalf("MatchOpen gdtv URL = (%q, %v)", id, ok)
	}
	if id, _, _, ok := m.MatchOpen("https://tv.cctv.com/live/cctv13/"); !ok || id != "cctv13" {
		t.Fatalf("MatchOpen cctv URL regressed: (%q, %v)", id, ok)
	}

	inst, err := reg.NewInstance("cctv", RuntimeConfig{BaseURL: srv.URL, Direct: true})
	if err != nil {
		t.Fatalf("NewInstance(cctv): %v", err)
	}
	defer inst.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	hf, err := inst.HomeFeed(ctx, "")
	if err != nil {
		t.Fatalf("HomeFeed: %v", err)
	}
	sectionsByID := map[string][]CatalogCard{}
	for _, sec := range hf.Sections {
		sectionsByID[sec.ID] = sec.Cards
	}
	for _, id := range []string{"hot", "weishi", "gd_tv", "cgtn_uhd", "gd_radio"} {
		if len(sectionsByID[id]) == 0 {
			t.Fatalf("HomeFeed missing or empty section %q", id)
		}
	}

	var sawYspEPG bool
	for _, c := range sectionsByID["weishi"] {
		if c.ID == "ysp-600002475" && strings.Contains(c.Remarks, "央视频黄金剧场") {
			sawYspEPG = true
		}
	}
	if !sawYspEPG {
		t.Fatalf("weishi shelf card missing yangshipin protobuf EPG remarks: %+v", sectionsByID["weishi"][0])
	}
	var sawGdEPG bool
	for _, c := range sectionsByID["gd_tv"] {
		if c.ID == "gd-44" && strings.Contains(c.Remarks, "广东珠江剧场") {
			sawGdEPG = true
		}
	}
	if !sawGdEPG {
		t.Fatal("gd_tv shelf card missing bridge GDTv EPG remarks")
	}

	// Browse by channel tabs and category filters.
	wsPage, err := inst.BrowseCatalog(ctx, BrowseQuery{Kind: "weishi", Page: 1, Limit: 50})
	if err != nil || len(wsPage.Cards) != 10 {
		t.Fatalf("BrowseCatalog(kind=weishi) cards=%d err=%v, want 10", len(wsPage.Cards), err)
	}
	radioPage, err := inst.BrowseCatalog(ctx, BrowseQuery{Kind: "all", Filters: map[string]string{"category": "radio"}, Page: 1, Limit: 50})
	if err != nil || len(radioPage.Cards) != 1 || radioPage.Cards[0].ID != "gd-85" {
		t.Fatalf("BrowseCatalog(category=radio) = %+v err=%v", radioPage.Cards, err)
	}
	gdSearch, err := inst.BrowseCatalog(ctx, BrowseQuery{Query: "广东珠江", Page: 1, Limit: 10})
	if err != nil || len(gdSearch.Cards) == 0 || gdSearch.Cards[0].ID != "gd-44" {
		t.Fatalf("search 广东珠江 = %+v err=%v", gdSearch.Cards, err)
	}
	progSearch, err := inst.BrowseCatalog(ctx, BrowseQuery{Query: "央视频黄金剧场", Page: 1, Limit: 10})
	if err != nil || len(progSearch.Cards) == 0 || !strings.HasPrefix(progSearch.Cards[0].ID, "ysp-") {
		t.Fatalf("program search = %+v err=%v", progSearch.Cards, err)
	}

	sug, err := inst.Suggest(ctx, "广东珠江")
	if err != nil {
		t.Fatalf("Suggest: %v", err)
	}
	sawGdSug := false
	for _, s := range sug {
		if s.VariantID == "gd-44" && s.Playable {
			sawGdSug = true
		}
	}
	if !sawGdSug {
		t.Fatalf("Suggest(广东珠江) missing gd-44: %+v", sug)
	}

	det, err := inst.Detail(ctx, "ysp-600002475")
	if err != nil || !strings.Contains(det.Description, "央视频黄金剧场") || !strings.Contains(det.Description, "18:00") || !strings.Contains(det.Card.Remarks, "央视频黄金剧场") {
		t.Fatalf("Detail(ysp) = %v desc=%q", err, det.Description)
	}

	// Playback lines and line preference.
	sp, err := inst.ResolvePlayable(ctx, "ysp-600002475", "ysp-shd")
	if err != nil {
		t.Fatalf("ResolvePlayable(ysp): %v", err)
	}
	if !strings.HasSuffix(sp.StreamURL, "_shd.m3u8") || len(sp.Lines) != 3 || sp.URLKind != "live_hls" || !sp.IsLiveStream() {
		t.Fatalf("unexpected ysp stream: %+v", sp)
	}
	if sp.Headers["Referer"] != "https://www.yangshipin.cn/" {
		t.Fatalf("ysp Referer header = %v", sp.Headers)
	}

	radioSp, err := inst.ResolvePlayable(ctx, "gd-85", "")
	if err != nil || radioSp.URLKind != "live_audio" || !strings.Contains(radioSp.StreamURL, "fm914") {
		t.Fatalf("radio stream = %+v err=%v", radioSp, err)
	}
	gdTvSp, err := inst.ResolvePlayable(ctx, "tvChannelDetail/44", "")
	if err != nil || gdTvSp.URLKind != "live_hls" || !strings.Contains(gdTvSp.StreamURL, "t_token=") {
		t.Fatalf("gdtv stream via MatchOpen id = %+v err=%v", gdTvSp, err)
	}
	// Yangshipin bare pid itemID from MatchOpen also resolves (canonical CCTV1 or ysp card).
	yspPidSp, err := inst.ResolvePlayable(ctx, "600002475", "")
	if err != nil || yspPidSp.StreamURL == "" {
		t.Fatalf("ysp pid itemID resolve err=%v", err)
	}

	// Original CNTV channels still resolve via CNTV CDN lines even with bridge enabled.
	cctvSp, err := inst.ResolvePlayable(ctx, "cctv13", "")
	if err != nil || !strings.Contains(cctvSp.StreamURL, "/cdn/") {
		t.Fatalf("CNTV channel resolve with bridge enabled = %+v err=%v", cctvSp, err)
	}
}

func TestCCTVLiveBridgeTransportGuard(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	defer SetCCTVLiveBridgeHandler(nil)

	bridgeReq := httptest.NewRequest(http.MethodGet, CCTVLiveBridgeBaseURL+"/health", nil)
	if !isCCTVLiveBridgeRequest(Manifest{ID: "cctv"}, bridgeReq) {
		t.Fatal("bridge URL should match cctv manifest")
	}
	if isCCTVLiveBridgeRequest(Manifest{ID: "radio"}, bridgeReq) {
		t.Fatal("bridge URL must not match non-cctv manifest")
	}

	// No handler registered -> 503 JSON response, never any outbound network.
	SetCCTVLiveBridgeHandler(nil)
	resp, err := serveCCTVLiveBridge(bridgeReq)
	if err != nil {
		t.Fatalf("serveCCTVLiveBridge err: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503 when handler unset", resp.StatusCode)
	}

	// Handler returning an explicit 4xx status with an error must preserve that status.
	SetCCTVLiveBridgeHandler(func(ctx context.Context, method, rawURL string, body []byte) (int, []byte, error) {
		return http.StatusBadRequest, nil, fmt.Errorf("invalid pid")
	})
	badResp, err := serveCCTVLiveBridge(bridgeReq)
	if err != nil {
		t.Fatalf("serveCCTVLiveBridge(400) err: %v", err)
	}
	badResp.Body.Close()
	if badResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 when handler returns 400 + error", badResp.StatusCode)
	}

	// Verify a cctv plugin instance's own HTTP transport routes bridge fetches to the mock handler.
	SetCCTVLiveBridgeHandler(func(ctx context.Context, method, rawURL string, body []byte) (int, []byte, error) {
		return 200, []byte(`{"ok":true}`), nil
	})
	reg2, err := NewRegistry(RegistryOptions{PluginsDir: t.TempDir(), ProfileDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer reg2.Close()
	bundle, ok := BuiltinBundle("cctv")
	if !ok {
		t.Fatal("BuiltinBundle(cctv) missing")
	}
	if _, err := reg2.Install(bundle); err != nil {
		t.Fatal(err)
	}
	localSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer localSrv.Close()
	inst, err := reg2.NewInstance("cctv", RuntimeConfig{BaseURL: localSrv.URL, Direct: true})
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()
	// Suggest triggers refreshExtendedPools -> bridge /health through moejs fetch transport.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	sugs, err := inst.Suggest(ctx, "湖南卫视")
	if err != nil || len(sugs) == 0 {
		t.Fatalf("bridge fetch via moejs transport failed: %v", err)
	}
}
