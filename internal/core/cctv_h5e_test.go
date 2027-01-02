package core

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket/wsjson"

	"douyin/internal/media"
)

// What the player gets of a CCTV live stream is decrypted in the app's
// WebView (#1877).
func TestCCTVLiveIsDecryptedInTheAppsWebView(t *testing.T) {
	t.Cleanup(func() { media.SetH5EDecryptNals(nil) })
	c := startCore(t, Config{})
	conn := dialWS(t, c, "/api/v1/native/bridge")
	payload := regexp.MustCompile(`window\.__h5eDec\("([A-Za-z0-9+/=]+)"\)`)
	go func() { // the Android app's side, whose page decrypts
		for {
			var req bridgeRequest
			if wsjson.Read(context.Background(), conn, &req) != nil {
				return
			}
			p := req.Params.(map[string]any)
			m := payload.FindStringSubmatch(p["js"].(string))
			if p["url"] != "https://tv.cctv.com/" || p["blank"] != true || m == nil {
				t.Errorf("asked for page %v, blank %v", p["url"], p["blank"])
				return
			}
			nal, _ := base64.StdEncoding.DecodeString(m[1])
			nal = nal[4:] // its length
			copy(nal[1:], "decrypted")
			value, _ := json.Marshal([][]byte{nal})
			_ = wsjson.Write(context.Background(), conn, map[string]any{
				"id": req.ID, "result": map[string]any{"value": string(value), "cookies": []string{}}})
		}
	}()
	for deadline := time.Now().Add(3 * time.Second); !c.env.bridge.Connected() || !media.H5EAvailable(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("no decryptor once the app is connected")
		}
	}

	// One TS packet: a PES of one slice, long enough to be encrypted.
	es := append([]byte{0, 0, 1, 0xE0, 0, 0, 0x80, 0, 0, 0, 0, 1, 0x65}, bytes.Repeat([]byte{0x34}, 140)...)
	pkt := append([]byte{0x47, 0x41, 0x00, 0x30, byte(183 - len(es)), 0}, bytes.Repeat([]byte{0xFF}, 182-len(es))...)
	pkt = append(pkt, es...)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".m3u8") {
			_, _ = io.WriteString(w, "#EXTM3U\n#EXT-X-TARGETDURATION:4\n#EXTINF:4,\n1.ts\n")
			return
		}
		_, _ = w.Write(pkt)
	}))
	defer up.Close()
	u, release, err := media.ExposeCoreProxy(context.Background(), up.URL+"/ldncctvwbcd/cdrmldcctv1_1/index.m3u8", media.StreamOptions{}, false)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	get := func(u string) []byte {
		resp, err := http.Get(u)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return b
	}
	list := strings.Fields(string(get(u)))
	seg := list[len(list)-1]
	if !strings.HasPrefix(seg, "http") {
		seg = u[:strings.Index(u[8:], "/")+8] + seg
	}
	if got := get(seg); len(got) != 188 || !bytes.Contains(got, []byte("\x65decrypted")) {
		t.Fatalf("the player got the encrypted picture: %q", got)
	}
}

// startH5ECore starts a core whose app's WebView answers each segment with
// what answer returns, and whose Go decryptor finds no script at a local
// server, which counts the tries. It skips where there is no Go decryptor.
func startH5ECore(t *testing.T, answer func(n int32) (errText string)) (c *Core, asked, goTries *atomic.Int32) {
	t.Helper()
	t.Cleanup(func() { media.SetH5EDecryptNals(nil) })
	c = startCore(t, Config{})
	if c.env.h5e == nil {
		t.Skip("wazero does not compile for this CPU")
	}
	if !media.H5EAvailable() {
		t.Fatal("no decryptor before the app's WebView connects")
	}
	asked, goTries = &atomic.Int32{}, &atomic.Int32{}
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		goTries.Add(1)
		http.NotFound(w, r)
	}))
	t.Cleanup(site.Close)
	c.env.h5e = media.NewWazeroH5E(t.TempDir(), site.URL, site.Client())
	conn := dialWS(t, c, "/api/v1/native/bridge")
	go func() {
		for {
			var req bridgeRequest
			if wsjson.Read(context.Background(), conn, &req) != nil {
				return
			}
			reply := map[string]any{"id": req.ID}
			if text := answer(asked.Add(1)); text != "" {
				reply["error"] = text
			} else {
				value, _ := json.Marshal([][]byte{[]byte("clear")})
				reply["result"] = map[string]any{"value": string(value), "cookies": []string{}}
			}
			_ = wsjson.Write(context.Background(), conn, reply)
		}
	}()
	for deadline := time.Now().Add(3 * time.Second); !c.env.bridge.Connected(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("bridge did not connect")
		}
	}
	return c, asked, goTries
}

// A WebView that failed once is asked for the next segment again; only that
// segment is left to the Go decryptor.
func TestCCTVLiveReturnsToTheWebViewAfterAHiccup(t *testing.T) {
	for _, text := range []string{
		"context deadline exceeded",
		"Timed out waiting for 40000 ms",
		"网页脚本超时（40000 毫秒）",
		"cctv h5e: player script did not load",
		"页面打不开：net::ERR_CONNECTION_RESET",
		"WebView 渲染进程已重启",
		errNoBridge.Error(),
		"cctv h5e: CNTVModule missing", // the script came cut short
	} {
		t.Run(text, func(t *testing.T) {
			c, asked, goTries := startH5ECore(t, func(n int32) string {
				if n == 1 {
					return text
				}
				return ""
			})
			if _, err := c.decryptH5E([][]byte{{0x65, 1, 2}}); err == nil || goTries.Load() != 1 {
				t.Fatalf("the failed segment did not go to the Go decryptor: %v, %d tries", err, goTries.Load())
			}
			out, err := c.decryptH5E([][]byte{{0x65, 1, 2}})
			if err != nil || len(out) != 1 || string(out[0]) != "clear" {
				t.Fatalf("the next segment got %q, %v, want the WebView's", out, err)
			}
			if asked.Load() != 2 {
				t.Fatalf("the WebView was asked %d times, want 2", asked.Load())
			}
		})
	}
}

// A WebView that cannot run the module is not asked for every segment.
func TestCCTVLiveGivesUpOnAWebViewThatCannotDecrypt(t *testing.T) {
	for text, want := range map[string]int32{
		"当前设备系统 WebView 版本过低（Chrome 52，需要 66 以上），无法播放 YouTube 等需要网页签名的内容": 1,
		"WebAssembly is not defined":     1,
		"cctv h5e: runtime init timeout": cctvH5EMissesMax,
		"此电视系统没有可用的 WebView：no provider": cctvH5EMissesMax,
	} {
		t.Run(text, func(t *testing.T) {
			c, asked, _ := startH5ECore(t, func(int32) string { return text })
			for range cctvH5EMissesMax + 2 {
				_, _ = c.decryptH5E([][]byte{{0x65, 1, 2}})
			}
			if asked.Load() != want {
				t.Fatalf("the WebView was asked %d times, want %d", asked.Load(), want)
			}
		})
	}
}
