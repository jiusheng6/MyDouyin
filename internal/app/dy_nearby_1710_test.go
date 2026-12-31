package app

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"douyin/internal/dy"
)

// 同城 in the sidebar shows the IP address's city; another, found by its
// pinyin in the menu, loads the list anew and is kept (#1710).
func TestDyNearbyCity1710(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var asked []string
	tr := &http.Transport{}
	tr.RegisterProtocol("https", startupTransport(func(r *http.Request) (*http.Response, error) {
		body := `{"device_id_str":"1","install_id_str":"2"}`
		switch r.URL.Path {
		case "/aweme/v1/city/list/":
			hz, sh := `{"code":"330100","name":"杭州","en":"Hangzhou","cn_pinyin":"Hzs"}`, `{"code":"310000","name":"上海","en":"Shanghai","cn_pinyin":"Shs"}`
			body = `{"status_code":0,"all":[` + sh + `,` + hz + `],"hot":[` + sh + `],"current":{"code":"330100","name":"西湖"}}`
		case "/aweme/v1/nearby/feed/":
			city := r.URL.Query().Get("city")
			mu.Lock()
			asked = append(asked, city)
			mu.Unlock()
			body = `{"status_code":0,"has_more":0,"aweme_list":[`
			for i := range 6 {
				body += fmt.Sprintf(`{"aweme_id":"%s%d","desc":"作品 %s","video":{"play_addr":{"url_list":["https://cdn.example/aweme/v1/play/?video_id=v"]}}},`, city, i, city)
			}
			body = strings.TrimSuffix(body, ",") + `]}`
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader([]byte(body)))}, nil
	}))
	c, err := dy.NewAt(t.TempDir(), tr)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "settings.json")
	a := withRoots(&app{c: c, pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 64)})
	a.nearby = a.nearbyPage(c)
	a.loadSettings(file)
	a.setFeedGrid(true)
	tt := newTester(a)
	click := func(label string) {
		t.Helper()
		tt.Frame()
		if err := tt.Click(label); err != nil {
			t.Fatalf("%v: %q", err, tt.Texts())
		}
		tt.Frame()
	}
	loaded := func(first string) {
		t.Helper()
		waitPosted(t, a, func() bool { return !a.nearby.fetching && len(a.nearby.list) == 6 })
		if id := a.nearby.list[0].v.ID; id != first {
			t.Fatalf("同城 starts at %s, want %s", id, first)
		}
	}
	click("同城")
	loaded("0")
	click("切换同城城市")
	waitPosted(t, a, func() bool { return len(a.cityMenu.cities.All) == 2 })
	tt.Frame()
	if !tt.HasText("自动定位（杭州）") {
		t.Fatalf("no city of the IP address: %q", tt.Texts())
	}
	shotMusic1481(t, tt, "nearby-menu")
	a.cityMenu.query = "shs"
	tt.Frame()
	if tt.HasText("杭州") {
		t.Fatalf("杭州 found by shs: %q", tt.Texts())
	}
	click("上海")
	loaded("3100000")
	if a.cityMenu.open || !tt.HasText("上海") {
		t.Fatalf("menu open %v, top bar %q", a.cityMenu.open, tt.Texts())
	}
	shotMusic1481(t, tt, "nearby-grid")
	mu.Lock()
	if want := []string{"", "310000"}; !slices.Equal(asked, want) {
		t.Errorf("asked for cities %q, want %q", asked, want)
	}
	mu.Unlock()
	flushTestSettings(t, a)
	again := &app{}
	again.loadSettings(file)
	if want := (dy.City{Code: "310000", Name: "上海", EN: "Shanghai"}); again.dyCity != want {
		t.Errorf("kept %+v, want %+v", again.dyCity, want)
	}
}
