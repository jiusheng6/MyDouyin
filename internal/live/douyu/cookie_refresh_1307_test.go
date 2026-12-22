package douyu

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestCaptureSetCookieUpdatesAndPreservesUnrelatedCookies(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/betard/288016" {
			http.NotFound(w, r)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "acf_auth", Value: "renewed_auth_2", Domain: ".douyu.com", Path: "/", MaxAge: 604800})
		http.SetCookie(w, &http.Cookie{Name: "acf_stk", Value: "renewed_stk_2", Domain: ".douyu.com", Path: "/", MaxAge: 604800})
		// Expired / deleted Set-Cookie must never clobber existing valid cookies.
		http.SetCookie(w, &http.Cookie{Name: "acf_uid", Value: "deleted", MaxAge: -1})
		http.SetCookie(w, &http.Cookie{Name: "LTP0", Value: ""})
		_ = json.NewEncoder(w).Encode(map[string]any{
			"room": map[string]any{
				"room_id":     288016,
				"room_name":   "LPL",
				"nickname":    "英雄联盟赛事",
				"show_status": 1,
			},
		})
	}))
	defer srv.Close()

	var mu sync.Mutex
	stored := "acf_uid=10086; acf_auth=old_auth_1; LTP0=long_ticket_abc; dy_did=dev_fixed_1"
	var persistCalls atomic.Int32

	c := NewClient(srv.Client(), func() string {
		mu.Lock()
		defer mu.Unlock()
		return stored
	})
	c.WebBaseURL = srv.URL
	c.OnCookiesUpdated = func(cs []*http.Cookie) {
		persistCalls.Add(1)
		mu.Lock()
		defer mu.Unlock()
		stored, _ = MergeCookieHeader(stored, cs, time.Now())
	}

	if _, err := c.CheckStatus(context.Background(), "288016"); err != nil {
		t.Fatalf("CheckStatus: %v", err)
	}
	if persistCalls.Load() != 1 {
		t.Fatalf("persistCalls = %d, want 1", persistCalls.Load())
	}

	mu.Lock()
	got := stored
	mu.Unlock()
	for _, want := range []string{"acf_uid=10086", "LTP0=long_ticket_abc", "dy_did=dev_fixed_1", "acf_auth=renewed_auth_2", "acf_stk=renewed_stk_2"} {
		if !strings.Contains(got, want) {
			t.Fatalf("merged cookie %q missing %q", got, want)
		}
	}

	// Identical Set-Cookie values on the next call must not trigger redundant writes.
	if _, err := c.CheckStatus(context.Background(), "288016"); err != nil {
		t.Fatalf("second CheckStatus: %v", err)
	}
	if persistCalls.Load() != 1 {
		t.Fatalf("persistCalls after no-op Set-Cookie = %d, want 1", persistCalls.Load())
	}
}

func TestResolveStreamAutoRefreshesOnDegraded4MAndRecoversOriginalQuality(t *testing.T) {
	var safeAuthHits atomic.Int32
	var playHits atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/betard/9999":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"room": map[string]any{
					"room_id":     9999,
					"room_name":   "原画测试间",
					"nickname":    "主播A",
					"show_status": 1,
				},
			})
		case "/swf_api/homeH5Enc":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": 0,
				"data":  map[string]string{"room9999": buildRealisticObfuscatedEncJS("v1", "s1")},
			})
		case "/lapi/passport/iframe/safeAuth":
			safeAuthHits.Add(1)
			if !strings.Contains(r.Header.Get("Cookie"), "LTP0=valid_ltp0") {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "acf_auth", Value: "fresh_auth_tok", Domain: ".douyu.com", Path: "/", MaxAge: 604800})
			http.SetCookie(w, &http.Cookie{Name: "acf_stk", Value: "fresh_stk_tok", Domain: ".douyu.com", Path: "/", MaxAge: 604800})
			w.WriteHeader(http.StatusOK)
		case "/lapi/live/getH5Play/9999":
			playHits.Add(1)
			multirates := []map[string]any{
				{"name": "原画1080P60", "rate": 0, "bit": 8000},
				{"name": "蓝光4M", "rate": 4, "bit": 4000},
				{"name": "高清", "rate": 2, "bit": 2000},
			}
			cdns := []map[string]any{{"name": "主线路", "cdn": "hw-h5"}}
			if strings.Contains(r.Header.Get("Cookie"), "acf_auth=fresh_auth_tok") {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"error": 0,
					"data": map[string]any{
						"rtmp_url":     "https://hw3.douyucdn2.cn/live",
						"rtmp_live":    "9999_orig.flv",
						"rtmp_cdn":     "hw-h5",
						"rate":         0,
						"multirates":   multirates,
						"cdnsWithName": cdns,
					},
				})
				return
			}
			// Weekly expired acf_auth: Douyu silently degrades rate=0 to rate=4 (蓝光4M).
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": 0,
				"data": map[string]any{
					"rtmp_url":     "https://hw3.douyucdn2.cn/live",
					"rtmp_live":    "9999_4m.flv",
					"rtmp_cdn":     "hw-h5",
					"rate":         4,
					"multirates":   multirates,
					"cdnsWithName": cdns,
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	var mu sync.Mutex
	stored := "acf_uid=42; acf_auth=expired_weekly_tok; LTP0=valid_ltp0; dy_did=dev_99"
	c := NewClient(srv.Client(), func() string {
		mu.Lock()
		defer mu.Unlock()
		return stored
	})
	c.WebBaseURL = srv.URL
	c.PassportBaseURL = srv.URL
	c.OnCookiesUpdated = func(cs []*http.Cookie) {
		mu.Lock()
		defer mu.Unlock()
		stored, _ = MergeCookieHeader(stored, cs, time.Now())
	}

	res, err := c.ResolveStream(context.Background(), StreamOptions{RoomID: "9999", AutoHighest: true})
	if err != nil {
		t.Fatalf("ResolveStream: %v", err)
	}
	if safeAuthHits.Load() != 1 {
		t.Fatalf("safeAuthHits = %d, want 1", safeAuthHits.Load())
	}
	if playHits.Load() != 2 {
		t.Fatalf("playHits = %d, want 2 (degraded + retried)", playHits.Load())
	}
	if res.FlvURL != "https://hw3.douyucdn2.cn/live/9999_orig.flv" {
		t.Fatalf("FlvURL = %q, want original quality URL", res.FlvURL)
	}
	if len(res.Qualities) == 0 || !res.Qualities[0].Active || res.Qualities[0].Rate != 0 {
		t.Fatalf("expected rate=0 原画 active after auto-refresh, got %+v", res.Qualities)
	}
	mu.Lock()
	persisted := stored
	mu.Unlock()
	if !strings.Contains(persisted, "acf_auth=fresh_auth_tok") || !strings.Contains(persisted, "LTP0=valid_ltp0") {
		t.Fatalf("persisted cookies = %q", persisted)
	}
}

func TestProactiveRefreshOnStaleCookieAndCooldownPreventsStorms(t *testing.T) {
	var safeAuthHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/lapi/passport/iframe/safeAuth":
			safeAuthHits.Add(1)
			http.SetCookie(w, &http.Cookie{Name: "acf_auth", Value: "proactive_fresh_tok", Domain: ".douyu.com", Path: "/", MaxAge: 604800})
			w.WriteHeader(http.StatusOK)
		case "/wgapi/livenc/liveweb/follow/list":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": 0,
				"data": map[string]any{
					"list": []map[string]any{
						{"room_id": 1001, "room_name": "开播中", "nickname": "主播1", "show_status": 1, "videoLoop": 0},
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	var mu sync.Mutex
	curNow := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	updatedAt := curNow.Add(-25 * time.Hour)
	stored := "acf_uid=7; acf_auth=aged_tok; LTP0=ticket_7"

	c := NewClient(srv.Client(), func() string {
		mu.Lock()
		defer mu.Unlock()
		return stored
	})
	c.WebBaseURL = srv.URL
	c.PassportBaseURL = srv.URL
	c.nowFn = func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return curNow
	}
	c.CookieUpdatedAt = func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return updatedAt
	}
	c.OnCookiesUpdated = func(cs []*http.Cookie) {
		mu.Lock()
		defer mu.Unlock()
		stored, _ = MergeCookieHeader(stored, cs, curNow)
		updatedAt = curNow
	}

	rooms, err := c.FollowedLive(context.Background())
	if err != nil || len(rooms) != 1 {
		t.Fatalf("FollowedLive = (%+v, %v), want 1 room", rooms, err)
	}
	if safeAuthHits.Load() != 1 {
		t.Fatalf("expected proactive safeAuth hit when cookie > 24h old, got %d", safeAuthHits.Load())
	}

	// Second call 1 hour later must not re-trigger proactive refresh.
	mu.Lock()
	curNow = curNow.Add(time.Hour)
	mu.Unlock()
	if _, err := c.FollowedLive(context.Background()); err != nil {
		t.Fatalf("second FollowedLive: %v", err)
	}
	if safeAuthHits.Load() != 1 {
		t.Fatalf("unexpected proactive refresh within 24h: hits=%d", safeAuthHits.Load())
	}
}

func TestFollowedLiveRecoversExpiredTokenAndStopsOnRevokedSession(t *testing.T) {
	var safeAuthHits atomic.Int32
	var memberCPHits atomic.Int32
	var revoked atomic.Bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/lapi/passport/iframe/safeAuth":
			safeAuthHits.Add(1)
			if !revoked.Load() {
				http.SetCookie(w, &http.Cookie{Name: "acf_auth", Value: "recovered_tok", Domain: ".douyu.com", Path: "/", MaxAge: 604800})
			}
			w.WriteHeader(http.StatusOK)
		case "/member/cp":
			memberCPHits.Add(1)
			http.Redirect(w, r, "https://passport.douyu.com/index/login?client_id=1", http.StatusFound)
		case "/wgapi/livenc/liveweb/follow/list":
			if strings.Contains(r.Header.Get("Cookie"), "acf_auth=recovered_tok") && !revoked.Load() {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"error": 0,
					"data": map[string]any{
						"list": []map[string]any{
							{"room_id": 2002, "room_name": "恢复成功", "nickname": "主播2", "show_status": 1, "videoLoop": 0},
						},
					},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": 1,
				"msg":   "用户未登陆或token已过期",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	var mu sync.Mutex
	curNow := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	stored := "acf_uid=88; acf_auth=expired_tok; LTP0=ticket_88"

	c := NewClient(srv.Client(), func() string {
		mu.Lock()
		defer mu.Unlock()
		return stored
	})
	c.WebBaseURL = srv.URL
	c.PassportBaseURL = srv.URL
	c.nowFn = func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return curNow
	}
	c.OnCookiesUpdated = func(cs []*http.Cookie) {
		mu.Lock()
		defer mu.Unlock()
		stored, _ = MergeCookieHeader(stored, cs, curNow)
	}

	// 1. Expired follow token recovers seamlessly via safeAuth.
	rooms, err := c.FollowedLive(context.Background())
	if err != nil || len(rooms) != 1 || rooms[0].RoomID != "2002" {
		t.Fatalf("FollowedLive recovery = (%+v, %v), want room 2002", rooms, err)
	}
	if safeAuthHits.Load() != 1 {
		t.Fatalf("safeAuthHits = %d, want 1", safeAuthHits.Load())
	}

	// 2. Server revokes session; after cooldown elapses, refresh returns ErrSessionExpired
	// and subsequent calls within cooldown do not loop or storm passport.
	revoked.Store(true)
	mu.Lock()
	curNow = curNow.Add(20 * time.Minute)
	mu.Unlock()

	if refreshed, rerr := c.RefreshSession(context.Background()); refreshed || !errors.Is(rerr, ErrSessionExpired) {
		t.Fatalf("revoked RefreshSession = (%v, %v), want (false, ErrSessionExpired)", refreshed, rerr)
	}
	if safeAuthHits.Load() != 2 || memberCPHits.Load() != 1 {
		t.Fatalf("revoked probe counts: safeAuth=%d memberCP=%d, want 2/1", safeAuthHits.Load(), memberCPHits.Load())
	}

	// Calling FollowedLive immediately after failed refresh must fail clearly without another safeAuth storm.
	if _, err := c.FollowedLive(context.Background()); err == nil || !strings.Contains(err.Error(), "过期") {
		t.Fatalf("revoked FollowedLive err = %v, want expiry error", err)
	}
	if safeAuthHits.Load() != 2 {
		t.Fatalf("cooldown failed to prevent refresh storm: safeAuthHits=%d, want 2", safeAuthHits.Load())
	}
}
