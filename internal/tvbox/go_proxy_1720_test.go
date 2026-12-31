package tvbox

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"runtime"
	"testing"
)

func pingGoProxy() string {
	resp, err := http.Get("http://" + goProxyAddr + "/api/ping")
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return string(b)
}

// A netdisk JAR finds the Go accelerator online for as long as the engine
// runs, also after a restart (#1720).
func TestGoProxyIsOnlineWithTheEngine(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake java is a shell script")
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	old := goProxyAddr
	goProxyAddr = l.Addr().String()
	defer func() { goProxyAddr = old }()
	l.Close()

	fake := newFakeCompanion(t)
	engine := t.TempDir()
	writeFile(t, filepath.Join(engine, companionJar), "jar")
	java, _ := fakeJava(t, fake.port, "")
	c := newCompanionClient(t, Config{})
	c.ConfigureCompanion(engine, java, "")
	for range 2 {
		if _, err := c.StartCompanion(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := pingGoProxy(); got != "ok" {
			t.Fatalf("with the engine running the JAR's ping gets %q", got)
		}
		if err := c.StopCompanion(); err != nil {
			t.Fatal(err)
		}
		if got := pingGoProxy(); got != "" {
			t.Fatalf("with the engine stopped the JAR's ping gets %q", got)
		}
	}
}

// What the JAR hands out for the accelerator plays as the netdisk link in it,
// with the headers the link needs, except on a device that runs it (#1720).
func TestPlayTakesTheLinkOutOfTheGoProxy(t *testing.T) {
	link := "https://d.pcs.baidu.com/file/ab?fid=1&sign=x%2By"
	want := map[string]string{"User-Agent": "netdisk", "Cookie": "BDUSS=a=b;"}
	header, _ := json.Marshal(want)
	wrapped := "http://127.0.0.1:5266?url=" + url.QueryEscape(link) + "&thread=16&header=" + url.QueryEscape(string(header))
	play, _ := json.Marshal(map[string]any{"parse": 0, "url": wrapped})
	reply, _ := json.Marshal(map[string]any{"code": 0, "data": string(play)})
	c := spiderEngine(t, func(*http.Request, string) (string, error) { return string(reply), nil })
	site := spiderSite
	site.Headers = nil
	res, err := c.Play(t.Context(), site, "百度无限#1", "ep")
	if err != nil {
		t.Fatal(err)
	}
	if res.URL != link || !maps.Equal(res.Headers, want) {
		t.Errorf("plays %q with %v", res.URL, res.Headers)
	}

	tv := New(Config{})
	tv.SetAndroidSpider(func(_ context.Context, _ string, _ any) (json.RawMessage, error) { return reply, nil }, func() bool { return false })
	if res, err = tv.Play(t.Context(), site, "百度无限#1", "ep"); err != nil || res.URL != wrapped {
		t.Errorf("on a device running the accelerator: %+v, %v", res, err)
	}
}
