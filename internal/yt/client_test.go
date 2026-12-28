package yt

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"douyin/internal/media"
)

func TestWatchLoudnessFromAudioConfig(t *testing.T) {
	for _, tc := range []struct {
		name, audioConfig string
		want              media.LoudnessMeta
	}{
		// As a watch page has it: loudnessDb is relative to -14 LUFS, perceptualLoudnessDb absolute.
		{"both", `{"loudnessDb":0.98999977,"perceptualLoudnessDb":-13.01,"loudnessTargetLkfs":-14}`, media.LoudnessMeta{Valid: true, LUFS: -14 + 0.98999977}},
		{"louder than the target", `{"loudnessDb":3.5}`, media.LoudnessMeta{Valid: true, LUFS: -10.5}},
		{"quieter than the target", `{"loudnessDb":-4}`, media.LoudnessMeta{Valid: true, LUFS: -18}},
		{"perceptualLoudnessDb only", `{"perceptualLoudnessDb":-13.01}`, media.LoudnessMeta{Valid: true, LUFS: -13.01}},
		{"absent", `{"enablePerFormatLoudness":true}`, media.LoudnessMeta{}},
		{"no audioConfig", `null`, media.LoudnessMeta{}},
	} {
		var player map[string]any
		if err := json.Unmarshal([]byte(`{"playabilityStatus":{"status":"OK"},"playerConfig":{"audioConfig":`+tc.audioConfig+`}}`), &player); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		sess := &WatchSession{VideoID: "dQw4w9WgXcQ"}
		populateWatchFromPlayer(sess, player)
		if sess.Loudness != tc.want {
			t.Errorf("%s: got %+v, want %+v", tc.name, sess.Loudness, tc.want)
		}
	}
}

func TestWatchBotCheckUnplayableWantsSignIn(t *testing.T) {
	// YouTube 在被标记 IP 上即使登录态有效也返回 UNPLAYABLE/"The page needs to
	// be reloaded."（2026-12-14 用 TV OAuth token 实测）。它必须和
	// LOGIN_REQUIRED 一样显示登录验证入口，并保留用户选择的播放身份。
	const signedIn = "SAPISID=abc; LOGIN_INFO=xyz"
	const bot = `{"playabilityStatus":{"status":"UNPLAYABLE","reason":"The page needs to be reloaded."}}`
	const ok = `{"playabilityStatus":{"status":"OK"},"videoDetails":{"videoId":"M7lc1UVf-VE","title":"Demo"},"streamingData":{"serverAbrStreamingUrl":"https://rr1.googlevideo.com/videoplayback"}}`

	t.Run("populate marks it sign-in", func(t *testing.T) {
		var player map[string]any
		if err := json.Unmarshal([]byte(bot), &player); err != nil {
			t.Fatal(err)
		}
		sess := &WatchSession{VideoID: "M7lc1UVf-VE"}
		populateWatchFromPlayer(sess, player)
		if !sess.NeedSignIn {
			t.Fatalf("UNPLAYABLE bot check: NeedSignIn=false, want true")
		}
		// 真正的地区限制/版权 UNPLAYABLE 不能误判成 bot 校验
		for _, notBot := range []string{
			`{"playabilityStatus":{"status":"UNPLAYABLE","reason":"This video is not available in your country."}}`,
			`{"playabilityStatus":{"status":"UNPLAYABLE","reason":"This video is private."}}`,
			`{"playabilityStatus":{"status":"ERROR","reason":"Video unavailable"}}`,
		} {
			var p2 map[string]any
			if err := json.Unmarshal([]byte(notBot), &p2); err != nil {
				t.Fatal(err)
			}
			s2 := &WatchSession{VideoID: "x"}
			populateWatchFromPlayer(s2, p2)
			if s2.NeedSignIn {
				t.Fatalf("non-bot %s: NeedSignIn=true, want false", notBot[:60])
			}
		}
	})

	for _, tc := range []struct {
		name       string
		cookies    func() string
		noConsent  bool
		wantCookie string
		player     string
		wantSignIn bool
	}{
		{"signed in from the first request", func() string { return signedIn }, false, signedIn, ok, false},
		{"signed in but challenged", func() string { return signedIn }, false, signedIn, bot, true},
		{"anonymous", nil, false, consentCookie, bot, true},
		{"without consent", func() string { t.Error("read cookies without consent"); return signedIn }, true, consentCookie, bot, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := make(sessionTransport)
			c := New(Config{HTTPClient: &http.Client{Transport: tr}, WebCookies: tc.cookies, RequireWebConsent: tc.noConsent})
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			var ws *WatchSession
			done := make(chan error, 1)
			go func() {
				var err error
				ws, err = c.Watch(ctx, "M7lc1UVf-VE")
				done <- err
			}()
			r := tr.next(t, "/watch")
			if r.URL.Scheme != "https" || r.URL.Host != "www.youtube.com" || r.Header.Get("Cookie") != tc.wantCookie {
				t.Fatal("unexpected watch origin or playback identity")
			}
			r.respond(http.StatusOK, `<script>var ytInitialPlayerResponse = `+tc.player+`;</script>`)
			if tc.wantCookie == signedIn && tc.wantSignIn {
				// When the account itself is challenged the provider may also
				// try a guest page. That request must carry no account cookies.
				guest := tr.next(t, "/watch")
				if guest.Header.Get("Cookie") != consentCookie {
					t.Fatal("fallback retained website login")
				}
				guest.respond(http.StatusOK, `<script>var ytInitialPlayerResponse = `+bot+`;</script>`)
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if ws.NeedSignIn != tc.wantSignIn || (ws.ServerABRURL != "") == tc.wantSignIn {
				t.Fatalf("NeedSignIn=%v sabr=%q err=%q", ws.NeedSignIn, ws.ServerABRURL, ws.PlayabilityErr)
			}
		})
	}
}
