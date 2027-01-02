package app

import (
	"context"
	"image/png"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"douyin/internal/plugin"
	"github.com/egoist/mygo/ui"
	"golang.org/x/net/webdav"
)

func TestWebDAVCatalogFilename(t *testing.T) {
	const name = "是,大臣.Yes.Minister.S02E02.1981.1080p.BluRay.国语粤语双音轨.mkv"
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/"+name, []byte("video"), 0600); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(&webdav.Handler{FileSystem: webdav.Dir(dir), LockSystem: webdav.NewMemLS()})
	defer srv.Close()
	reg, err := plugin.NewRegistry(plugin.RegistryOptions{PluginsDir: t.TempDir(), ProfileDir: t.TempDir(), DisableBuiltin: true})
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	bundle, _ := plugin.BuiltinBundle("webdav")
	if _, err = reg.Install(bundle); err != nil {
		t.Fatal(err)
	}
	inst, err := reg.Open("webdav")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err = inst.(plugin.Configurable).CallAction(ctx, "test_and_save", map[string]string{"server_url": srv.URL}); err != nil {
		t.Fatal(err)
	}
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	p := newPluginApp("webdav", inst.Manifest(), inst, inst.History(), "")
	p.dynChannels, err = inst.Channels(ctx)
	if err != nil {
		t.Fatal(err)
	}
	p.activeCatalogCh = "folders"
	ch, _ := p.activeCatalogChannel()
	p.resetCatalogFiltersForChannel(ch)
	page, err := inst.BrowseCatalog(ctx, plugin.BrowseQuery{Kind: "folders"})
	if err != nil || len(page.Cards) != 1 {
		t.Fatal(page, err)
	}
	p.catalog.items = page.Cards
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Width(860).Height(400).Background(pal.raised).Children(func() { a.pluginCatalogView(c, p) })
	}, 860, 400)
	tt.Frame()
	r, ok := tt.Find(page.Cards[0].Title)
	if !ok {
		t.Fatal(tt.Texts())
	}
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	tt.Advance(time.Second)
	if !tt.HasText(name) {
		t.Fatalf("hover: %q", tt.Texts())
	}
	if out := os.Getenv("WEBDAV_PNG"); out != "" {
		f, err := os.Create(out)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err = png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
}
