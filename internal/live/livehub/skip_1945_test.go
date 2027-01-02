package livehub

import (
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"douyin/internal/live"
)

// askedSites answers nothing and keeps which sites were asked.
type askedSites struct {
	mu    sync.Mutex
	hosts []string
}

func (l *askedSites) RoundTrip(r *http.Request) (*http.Response, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.hosts = append(l.hosts, r.URL.Host)
	return &http.Response{StatusCode: http.StatusNotFound, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("{}")), Request: r}, nil
}

// #1945: the platforms switched off are not asked for a search or the popular
// rooms of every platform; the others are.
func TestSkippedPlatformsAreNotAsked1945(t *testing.T) {
	skip := []live.Platform{live.PlatformDouyu, live.PlatformTwitch, live.PlatformKick, live.PlatformSOOP, live.PlatformPandaLive}
	for name, ask := range map[string]func(*Hub){
		"search": func(h *Hub) { _, _ = h.Search(t.Context(), "英雄联盟", "", skip...) },
		"hot":    func(h *Hub) { _, _ = h.Hot(t.Context(), "", skip...)() },
	} {
		log := &askedSites{}
		h, err := New(Config{HTTPClient: &http.Client{Transport: log}})
		if err != nil {
			t.Fatal(err)
		}
		ask(h)
		asked := strings.Join(log.hosts, " ")
		if !strings.Contains(asked, "huya") {
			t.Errorf("%s: 虎牙 was not asked: %s", name, asked)
		}
		for _, off := range []string{"douyu", "twitch", "kick", "sooplive", "pandalive"} {
			if strings.Contains(asked, off) {
				t.Errorf("%s: %s was asked: %s", name, off, asked)
			}
		}
	}
}
