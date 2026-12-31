package app

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/plugin"
)

func TestYSPLiveStateDecryptResolveAndIdleRecreate(t *testing.T) {
	t.Parallel()

	var (
		decCalls atomic.Int32
		resCalls atomic.Int32
		opened   atomic.Int32
	)

	s := &yspLiveState{
		idleDur: 30 * time.Millisecond,
		openView: func(*app) (cctvH5EView, error) {
			opened.Add(1)
			return &fakeCCTVH5EView{page: &fakeCCTVH5EPage{
				evalFn: func(_ context.Context, script string) (any, error) {
					switch {
					case script == yspLiveInstall:
						return "ok", nil
					case strings.HasPrefix(script, "(window.__yspCMGDec("):
						raw := strings.TrimPrefix(script, "(window.__yspCMGDec(")
						raw = strings.TrimSuffix(raw, "))")
						b64, err := strconv.Unquote(raw)
						if err != nil {
							return nil, err
						}
						payload, err := base64.StdEncoding.DecodeString(b64)
						if err != nil {
							return nil, err
						}
						// Verify little-endian uint32 length framing matches Go side.
						var nals []string
						for off := 0; off+4 <= len(payload); {
							n := int(binary.LittleEndian.Uint32(payload[off : off+4]))
							off += 4
							nals = append(nals, string(payload[off:off+n]))
							off += n
						}
						if len(nals) != 2 || nals[0] != "nalA" || nals[1] != "nalB" {
							return nil, errString("unexpected packed NALs: " + strings.Join(nals, ","))
						}
						decCalls.Add(1)
						out, _ := json.Marshal([]string{
							base64.StdEncoding.EncodeToString([]byte("plainA")),
							base64.StdEncoding.EncodeToString([]byte("plainB")),
						})
						return string(out), nil
					case strings.HasPrefix(script, "window.__yspResolveAll("):
						if !strings.Contains(script, `"600002485"`) || !strings.Contains(script, `"2024060903"`) {
							return nil, errString("missing pid/streamId in resolve call")
						}
						resCalls.Add(1)
						b, _ := json.Marshal(map[string]any{
							"lines": []map[string]any{
								{"defn": "fhd", "label": "央视频 · 蓝光 1080P", "url": "https://live.example/ysp-fhd.m3u8"},
							},
							"error": "",
						})
						return string(b), nil
					default:
						return "ok", nil
					}
				},
			}}, nil
		},
	}
	defer s.close()

	nals := [][]byte{[]byte("nalA"), []byte("nalB")}
	got, err := s.decrypt(nals)
	if err != nil || len(got) != 2 || string(got[0]) != "plainA" || string(got[1]) != "plainB" {
		t.Fatalf("decrypt = %v, %v", got, err)
	}

	lines, err := s.resolveLines(context.Background(), "600002485", "2024060903", []string{"fhd"})
	if err != nil || len(lines) != 1 || lines[0].Defn != "fhd" || lines[0].URL != "https://live.example/ysp-fhd.m3u8" {
		t.Fatalf("resolveLines = %+v, %v", lines, err)
	}

	s.destroyIfIdle()
	s.mu.Lock()
	vAfter := s.v
	s.mu.Unlock()
	if vAfter != nil {
		t.Fatal("destroyIfIdle did not destroy idle view")
	}

	got, err = s.decrypt(nals)
	if err != nil || len(got) != 2 {
		t.Fatalf("decrypt after idle destroy failed: %v", err)
	}
	if opened.Load() < 2 {
		t.Fatalf("expected hidden view to be recreated after idle destroy, opened=%d", opened.Load())
	}
}

type errString string

func (e errString) Error() string { return string(e) }

func TestGDTvLiveStateMethods(t *testing.T) {
	t.Parallel()

	var navigated atomic.Bool
	s := &gdtvLiveState{
		idleDur: time.Second,
		openView: func(*app) (cctvH5EView, error) {
			return &fakeCCTVH5EView{page: &fakeCCTVH5EPage{
				evalFn: func(_ context.Context, script string) (any, error) {
					switch {
					case script == gdtvLiveInstall:
						return "ok", nil
					case strings.Contains(script, "location.href = "):
						navigated.Store(true)
						return "nav", nil
					case strings.Contains(script, "window.__gdtvPrevDoc") && strings.Contains(script, "getEntriesByType"):
						if !strings.Contains(script, "'/tvChannelDetail/44'") {
							return nil, errString("peek did not check target pk path")
						}
						if !navigated.Load() {
							return `{"url":""}`, nil
						}
						return `{"url":"https://tcdn.itouchtv.cn/live/gdzj.m3u8?t_token=abc"}`, nil
					case strings.HasPrefix(script, "window.__gdtvLiveApi.list("):
						return `[{"pk":44,"name":"广东珠江"}]`, nil
					case strings.HasPrefix(script, "window.__gdtvLiveApi.epgBatch("):
						return `{"44":[{"title":"剧","startTime":100,"endTime":200,"showTime":"00:01"}]}`, nil
					case strings.HasPrefix(script, "window.__gdtvLiveApi.radioUrl(85)"):
						return `{"url":"https://rlizhi.gdtv.cn/audio/fm914.m3u8?auth_key=x","name":"广东新闻广播"}`, nil
					default:
						return "ok", nil
					}
				},
			}}, nil
		},
	}
	defer s.close()

	rawList, err := s.list(context.Background(), 0)
	if err != nil || !strings.Contains(string(rawList), "广东珠江") {
		t.Fatalf("list = %s, %v", rawList, err)
	}
	rawEpg, err := s.epgBatch(context.Background(), []int{44}, "2026-12-29", "2026-12-30")
	if err != nil || !strings.Contains(string(rawEpg), "剧") {
		t.Fatalf("epgBatch = %s, %v", rawEpg, err)
	}
	radioURL, err := s.resolveRadio(context.Background(), 85)
	if err != nil || !strings.Contains(radioURL, "fm914") {
		t.Fatalf("resolveRadio = %s, %v", radioURL, err)
	}
	tvURL, err := s.resolveStream(context.Background(), 44)
	if err != nil || !strings.Contains(tvURL, "gdzj.m3u8") {
		t.Fatalf("resolveStream = %s, %v", tvURL, err)
	}
	if !navigated.Load() {
		t.Fatal("resolveStream did not navigate hidden page to channel detail URL")
	}
}

func TestHandleCCTVLiveBridgeEndpoints(t *testing.T) {
	// Mutate only scalar/func fields on the package-level singletons and restore on cleanup.
	cctvYSP.mu.Lock()
	savedYSPClosed, savedYSPView, savedYSPOpen := cctvYSP.closed, cctvYSP.v, cctvYSP.openView
	cctvYSP.closed, cctvYSP.v, cctvYSP.ready = false, nil, false
	cctvYSP.openView = func(*app) (cctvH5EView, error) {
		return &fakeCCTVH5EView{page: &fakeCCTVH5EPage{evalFn: func(_ context.Context, script string) (any, error) {
			if strings.HasPrefix(script, "window.__yspResolveAll(") {
				b, _ := json.Marshal(map[string]any{"lines": []map[string]any{{"defn": "hd", "label": "央视频", "url": "https://ysp.example/1.m3u8"}}})
				return string(b), nil
			}
			return "ok", nil
		}}}, nil
	}
	cctvYSP.mu.Unlock()
	t.Cleanup(func() {
		cctvYSP.close()
		cctvYSP.mu.Lock()
		cctvYSP.closed, cctvYSP.v, cctvYSP.openView = savedYSPClosed, savedYSPView, savedYSPOpen
		cctvYSP.mu.Unlock()
	})

	cctvGDTv.mu.Lock()
	savedGDTVClosed, savedGDTVView, savedGDTVOpen := cctvGDTv.closed, cctvGDTv.v, cctvGDTv.openView
	cctvGDTv.closed, cctvGDTv.v, cctvGDTv.ready = false, nil, false
	cctvGDTv.openView = func(*app) (cctvH5EView, error) {
		return &fakeCCTVH5EView{page: &fakeCCTVH5EPage{evalFn: func(_ context.Context, script string) (any, error) {
			switch {
			case strings.HasPrefix(script, "window.__gdtvLiveApi.list("):
				return `[{"pk":44,"name":"广东珠江"}]`, nil
			case strings.HasPrefix(script, "window.__gdtvLiveApi.radioUrl("):
				return `{"url":"https://rlizhi.gdtv.cn/audio/fm914.m3u8?auth_key=x"}`, nil
			case strings.Contains(script, "location.href = "):
				return "nav", nil
			case strings.Contains(script, "window.__gdtvPrevDoc") && strings.Contains(script, "getEntriesByType"):
				return `{"url":"https://tcdn.itouchtv.cn/live/gdws.m3u8?t_token=xyz"}`, nil
			default:
				return "ok", nil
			}
		}}}, nil
	}
	cctvGDTv.mu.Unlock()
	t.Cleanup(func() {
		cctvGDTv.close()
		cctvGDTv.mu.Lock()
		cctvGDTv.closed, cctvGDTv.v, cctvGDTv.openView = savedGDTVClosed, savedGDTVView, savedGDTVOpen
		cctvGDTv.mu.Unlock()
	})

	a := &app{}
	ctx := context.Background()

	st, body, err := a.handleCCTVLiveBridge(ctx, http.MethodGet, pluginBridgeURL("/health"), nil)
	if err != nil || st != http.StatusOK || !strings.Contains(string(body), `"ok":true`) {
		t.Fatalf("health: st=%d body=%s err=%v", st, body, err)
	}

	st, _, _ = a.handleCCTVLiveBridge(ctx, http.MethodPost, pluginBridgeURL("/ysp/resolve"), []byte(`{"pid":"bad;pid","streamId":"123"}`))
	if st != http.StatusBadRequest {
		t.Fatalf("invalid pid status = %d, want 400", st)
	}

	st, body, err = a.handleCCTVLiveBridge(ctx, http.MethodPost, pluginBridgeURL("/ysp/resolve"), []byte(`{"pid":"600002485","streamId":"2024060903"}`))
	if err != nil || st != http.StatusOK || !strings.Contains(string(body), "ysp.example") {
		t.Fatalf("ysp resolve: st=%d body=%s err=%v", st, body, err)
	}

	st, body, err = a.handleCCTVLiveBridge(ctx, http.MethodGet, pluginBridgeURL("/gdtv/list?category=0"), nil)
	if err != nil || st != http.StatusOK || !strings.Contains(string(body), "广东珠江") {
		t.Fatalf("gdtv list: st=%d body=%s err=%v", st, body, err)
	}

	st, body, err = a.handleCCTVLiveBridge(ctx, http.MethodPost, pluginBridgeURL("/gdtv/stream"), []byte(`{"pk":85,"radio":true}`))
	if err != nil || st != http.StatusOK || !strings.Contains(string(body), "fm914") {
		t.Fatalf("gdtv radio: st=%d body=%s err=%v", st, body, err)
	}

	st, body, err = a.handleCCTVLiveBridge(ctx, http.MethodPost, pluginBridgeURL("/gdtv/stream"), []byte(`{"pk":43,"radio":false}`))
	if err != nil || st != http.StatusOK || !strings.Contains(string(body), "t_token=xyz") {
		t.Fatalf("gdtv tv: st=%d body=%s err=%v", st, body, err)
	}
}

func pluginBridgeURL(path string) string {
	return "https://cctv-live-bridge.invalid" + path
}

func TestTVLiveManifestAspectAndHomeHead(t *testing.T) {
	t.Parallel()
	b, ok := plugin.BuiltinBundle("cctv")
	if !ok {
		t.Fatal("BuiltinBundle(cctv) missing")
	}
	tmpReg, err := plugin.NewRegistry(plugin.RegistryOptions{PluginsDir: t.TempDir(), ProfileDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	defer tmpReg.Close()
	m, err := tmpReg.Install(b)
	if err != nil {
		t.Fatalf("Install(cctv): %v", err)
	}
	if m.CardAspect != "16:9" {
		t.Fatalf("cctv CardAspect = %q, want 16:9", m.CardAspect)
	}
	if m.Name != "MyTVLive" || m.Label != "电视直播" {
		t.Fatalf("cctv identity = (%q, %q), want (MyTVLive, 电视直播)", m.Name, m.Label)
	}

	env := newPluginTestEnv(t)
	reg := env.a.ensurePluginRegistry()
	reg.RegisterCustom(m, func(man plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
		return &tvLiveStubInst{BaseInstance: plugin.BaseInstance{M: man, Hist: hist}}, nil
	})
	internPluginManifest(m)
	env.tt.SetSize(1280, 600)
	env.a.switchMode(pluginMode("cctv"))
	env.wait(t, "tvlive home", func() bool { return env.tt.HasText("天津卫视") })
	if env.tt.HasText("热播影视精选与你的续看片单") {
		t.Fatal("MyTVLive home still shows VOD subtitle")
	}
	if !env.tt.HasText("央视、全国卫视、地方台与广播直播") {
		t.Fatalf("MyTVLive home missing live TV subtitle; texts=%q", env.tt.Texts())
	}
}

type tvLiveStubInst struct {
	plugin.BaseInstance
}

func (f *tvLiveStubInst) HomeFeed(context.Context, string) (plugin.HomeFeed, error) {
	return plugin.HomeFeed{
		Sections: []plugin.FeedSection{{
			ID:    "hot",
			Title: "全国卫视",
			Cards: []plugin.CatalogCard{{
				ID:          "ysp-600152137",
				Title:       "天津卫视",
				ContentKind: "tv_live",
				Genres:      []string{"全国卫视"},
				Remarks:     "正在播出：测试节目",
				Playable:    true,
			}},
		}},
	}, nil
}
