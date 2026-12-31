package app

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

type fakeBackPlugin struct {
	plugin.BaseInstance
	srv     string
	mu      sync.Mutex
	browses int
}

func (f *fakeBackPlugin) AuthStatus(context.Context) (plugin.AuthInfo, error) {
	return plugin.AuthInfo{SignedIn: true, UserID: "42", Nickname: "me"}, nil
}

func (f *fakeBackPlugin) Channels(context.Context) ([]plugin.ChannelSpec, error) {
	return f.M.Channels, nil
}

func (f *fakeBackPlugin) BrowseCatalog(_ context.Context, q plugin.BrowseQuery) (plugin.BrowsePage, error) {
	f.mu.Lock()
	f.browses++
	f.mu.Unlock()
	var cards []plugin.CatalogCard
	for i := range 12 {
		id := fmt.Sprintf("p%d_%d", q.Page, i)
		cards = append(cards, plugin.CatalogCard{ID: "ins:" + id, Title: "Card " + id, ContentKind: plugin.ContentKindGallery,
			PosterURL: f.srv + "/cover/" + id + ".jpg", PosterAspect: 0.8, Actors: []string{"creator"}, AuthorID: "creator"})
	}
	return plugin.BrowsePage{Cards: cards, Page: q.Page, HasMore: true}, nil
}

func (f *fakeBackPlugin) Detail(_ context.Context, id string) (plugin.WorkDetail, error) {
	d := plugin.WorkDetail{Card: plugin.CatalogCard{ID: id, ContentKind: plugin.ContentKindGallery}}
	for i := range 10 {
		d.Images = append(d.Images, plugin.GalleryImage{URL: fmt.Sprintf("%s/big/%s-%d.jpg", f.srv, strings.TrimPrefix(id, "ins:"), i), Width: 1080, Height: 1350})
	}
	return d, nil
}

// Opening a post and coming back shows the waterfall as it was: its posts
// are not asked for again, its covers are not fetched again, and the covers
// the cache kept show at once rather than fading in as if loading again.
func TestPluginWaterfallBackShowsCoversAtOnce(t *testing.T) {
	jpg := func(w, h int) []byte {
		var b bytes.Buffer
		_ = jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h)), nil)
		return b.Bytes()
	}
	cover, big := jpg(480, 600), jpg(1080, 1350)
	var mu sync.Mutex
	hits := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits[r.URL.Path]++
		mu.Unlock()
		w.Header().Set("Content-Type", "image/jpeg")
		if strings.HasPrefix(r.URL.Path, "/big/") {
			_, _ = w.Write(big)
			return
		}
		_, _ = w.Write(cover)
	}))
	defer srv.Close()
	fetched := func(prefix string) (n int) {
		mu.Lock()
		defer mu.Unlock()
		for p, c := range hits {
			if strings.HasPrefix(p, prefix) {
				n += c
			}
		}
		return n
	}
	refetched := func() (n int) {
		mu.Lock()
		defer mu.Unlock()
		for p, c := range hits {
			if strings.HasPrefix(p, "/cover/") && c > 1 {
				n++
			}
		}
		return n
	}

	m := plugin.Manifest{
		ID: "ins", Name: "MyIns", Label: "Instagram", Layout: plugin.LayoutWaterfall,
		Capabilities: []string{plugin.CapHome, plugin.CapCatalog, plugin.CapDetail, plugin.CapCookieAuth},
		Channels: []plugin.ChannelSpec{{ID: "home", Title: "首页", Kind: "grid", ViewOptions: &plugin.ChannelViewOptions{CardStyle: plugin.CardStyleSocialHome},
			Filters: []plugin.FilterGroup{{Key: "feed", Label: "动态", Options: []plugin.FilterOption{{Value: "for_you", Label: "为你推荐"}}}}}},
	}
	fake := &fakeBackPlugin{srv: srv.URL}
	env := newPluginTestEnv(t)
	a, tt := env.a, env.tt
	t.Cleanup(a.pluginsClose)
	tt.SetSize(1280, 720)
	reg := a.ensurePluginRegistry()
	reg.RegisterCustom(m, func(man plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
		fake.BaseInstance = plugin.BaseInstance{M: man, Hist: hist}
		return fake, nil
	})
	internPluginManifest(m)

	a.switchMode(pluginMode("ins"))
	frames := func(n int) {
		for range n {
			tt.Advance(50 * time.Millisecond)
			tt.Frame()
		}
	}
	p := a.activePlugin()
	covers := func() (bmps []*ui.Bitmap) {
		for k, pic := range p.img.m {
			if strings.Contains(k, "/cover/") && pic.bmp != nil {
				bmps = append(bmps, pic.bmp)
			}
		}
		return bmps
	}
	env.wait(t, "the first page's covers", func() bool { frames(2); return len(covers()) >= 12 })
	frames(10)
	browsesBefore := fake.browses

	ch, _ := p.waterfallChannel()
	a.pluginOpenCardFor(p, p.waterfallList(ch).items[0])
	env.wait(t, "the post's pictures", func() bool { frames(2); return fetched("/big/") >= 3 })
	frames(10)

	a.pluginPopFor(p)
	tt.Frame()
	for _, bmp := range covers() {
		if coverFadeFor(bmp).Duration != noFade.Duration {
			t.Fatal("a cover the cache kept fades in again on the way back")
		}
	}
	frames(20)
	if got := refetched(); got != 0 {
		t.Fatalf("back: %d covers fetched again", got)
	}
	if got := fake.browses - browsesBefore; got != 0 {
		t.Fatalf("back: posts asked for %d more times", got)
	}
}
