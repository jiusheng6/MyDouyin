package plugin

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"golang.org/x/net/webdav"
)

// newAlist serves files as Alist does: a web page at /, WebDAV under /dav for
// alice, and what lies under /夸克 by a redirect to the drive's CDN.
func newAlist(t *testing.T, files map[string]string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	fs := webdav.NewMemFS()
	ctx := context.Background()
	for name, body := range files {
		dir := ""
		for seg := range strings.SplitSeq(strings.Trim(path.Dir(name), "/"), "/") {
			dir += "/" + seg
			_ = fs.Mkdir(ctx, dir, 0o755)
		}
		f, err := fs.OpenFile(ctx, name, os.O_RDWR|os.O_CREATE, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(f, body)
		f.Close()
	}
	dav := &webdav.Handler{Prefix: "/dav", FileSystem: fs, LockSystem: webdav.NewMemLS()}
	var listings atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/dav") {
			_, _ = io.WriteString(w, "<html>Alist</html>")
			return
		}
		if u, p, _ := r.BasicAuth(); u != "alice" || p != "密码 pw" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Method == "PROPFIND" {
			listings.Add(1)
		}
		if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/dav/夸克/") {
			http.Redirect(w, r, "http://cdn.example/signed.mkv?sig=1", http.StatusFound)
			return
		}
		dav.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv, &listings
}

func openTestWebDAV(t *testing.T, opts RegistryOptions) Instance {
	t.Helper()
	opts.PluginsDir, opts.ProfileDir, opts.DisableBuiltin = t.TempDir(), t.TempDir(), true
	reg, err := NewRegistry(opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { reg.Close() })
	bundle, ok := BuiltinBundle("webdav")
	if !ok {
		t.Fatal("no webdav bundle")
	}
	if _, err := reg.Install(bundle); err != nil {
		t.Fatal(err)
	}
	inst, err := reg.Open("webdav")
	if err != nil {
		t.Fatal(err)
	}
	return inst
}

func webdavAction(t *testing.T, inst Instance, id string, payload map[string]string) ActionResult {
	t.Helper()
	res, err := inst.(Configurable).CallAction(context.Background(), id, payload)
	if err != nil {
		t.Fatalf("%s: %v", id, err)
	}
	return res
}

func cardTitles(cards []CatalogCard) string {
	var out []string
	for _, c := range cards {
		out = append(out, c.Title)
	}
	slices.Sort(out)
	return strings.Join(out, "|")
}

func cardNamed(t *testing.T, cards []CatalogCard, title string) CatalogCard {
	t.Helper()
	i := slices.IndexFunc(cards, func(c CatalogCard) bool { return c.Title == title })
	if i < 0 {
		t.Fatalf("no %q in %s", title, cardTitles(cards))
	}
	return cards[i]
}

func TestWebDAVLibraryAndPlayback(t *testing.T) {
	t.Parallel()
	alist, listings := newAlist(t, map[string]string{
		"/剧集/权力的游戏 (2011)/Season 1/Game.of.Thrones.S01E01.1080p.mkv":     "s1e1",
		"/剧集/权力的游戏 (2011)/Season 1/Game.of.Thrones.S01E01.2160p.mkv":     "s1e1 in 4K",
		"/剧集/权力的游戏 (2011)/Season 1/Game.of.Thrones.S01E02.1080p.mkv":     "0123456789",
		"/剧集/权力的游戏 (2011)/Season 1/Game.of.Thrones.S01E02.1080p.chs.srt": "sub",
		"/剧集/权力的游戏 (2011)/Season 1/Game.of.Thrones.S01E02.1080p.eng.ass": "sub",
		"/剧集/权力的游戏 (2011)/第二季/01.mp4":                                    "s2e1",
		"/剧集/权力的游戏 (2011)/第二季/02 & 终.mp4":                                "s2e2",
		"/电影/沙丘2.Dune.Part.Two.2024.2160p.WEB-DL.mkv":                    "dune",
		"/电影/1917.2019.1080p.mkv":                                        "1917",
		"/电影/readme.txt":                                                 "no video",
		"/夸克/影片 100%.mkv":                                                "on the CDN",
	})
	var cdnAuth atomic.Value
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Host == "cdn.example" {
			cdnAuth.Store("auth:" + r.Header.Get("Authorization") + " range:" + r.Header.Get("Range"))
			_, _ = io.WriteString(w, "CDN-BYTES")
		}
	}))
	defer proxy.Close()

	inst := openTestWebDAV(t, RegistryOptions{ProxyURL: proxy.URL})
	setTestLookup(inst, func(string) []netip.Addr { return []netip.Addr{netip.MustParseAddr("203.0.113.10")} })
	ctx := context.Background()

	if _, err := inst.(Configurable).CallAction(ctx, "test_and_save", map[string]string{"server_url": alist.URL, "username": "alice", "password": "wrong"}); err == nil || !strings.Contains(err.Error(), "用户名或密码不对") {
		t.Fatalf("a wrong password: %v", err)
	}
	// The address of Alist's web page is enough; /dav is found.
	res := webdavAction(t, inst, "test_and_save", map[string]string{"server_url": alist.URL, "username": "alice", "password": "密码 pw", "name": "家里"})
	if !strings.Contains(res.Message, "4 部") {
		t.Fatalf("after saving: %q", res.Message)
	}

	scanned := listings.Load()
	home, err := inst.HomeFeed(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if listings.Load() != scanned {
		t.Error("the home page read the folders again right after a scan")
	}
	if len(home.Sections) != 2 || cardTitles(home.Sections[0].Cards) != "权力的游戏" || cardTitles(home.Sections[1].Cards) != "1917|影片 100%|沙丘2" {
		t.Fatalf("home = %+v", home.Sections)
	}
	if dune := cardNamed(t, home.Sections[1].Cards, "沙丘2"); dune.Year != 2024 || dune.Remarks != "4K" {
		t.Errorf("沙丘2 = %+v", dune)
	}

	show := home.Sections[0].Cards[0].ID
	eps, err := inst.AllEpisodes(ctx, show)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range eps {
		got = append(got, e.Track+" "+e.Key)
	}
	if strings.Join(got, "|") != "第 1 季 S1E1|第 1 季 S1E2|第 2 季 S2E1|第 2 季 S2E2" {
		t.Fatalf("episodes = %v", got)
	}

	first, err := inst.ResolvePlayable(ctx, eps[0].Token, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Lines) != 2 || !strings.Contains(first.Lines[0].Label, "4K") || first.NextEpisodeToken != eps[1].Token {
		t.Errorf("S01E01 = %+v", first)
	}

	second, err := inst.ResolvePlayable(ctx, eps[1].Token, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Subtitles) != 2 || !second.Subtitles[0].Default || second.Subtitles[0].Lang != "zh-Hans" || second.Subtitles[1].Lang != "en" {
		t.Errorf("subtitles = %+v", second.Subtitles)
	}
	fetch := func(st ResolvedStream) (int, string) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, st.StreamURL, nil)
		for k, v := range st.Headers {
			req.Header.Set(k, v)
		}
		req.Header.Set("Range", "bytes=3-5")
		resp, err := inst.MediaClient().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	if code, body := fetch(second); code != http.StatusPartialContent || body != "345" {
		t.Errorf("a range of S01E02 = %d %q", code, body)
	}

	// By its folders, down to a file on a drive that redirects.
	list := func(id string) []CatalogCard {
		t.Helper()
		pg, err := inst.BrowseCatalog(ctx, BrowseQuery{Page: 1, Limit: 50, Filters: map[string]string{"list": id}})
		if err != nil {
			t.Fatal(err)
		}
		return pg.Cards
	}
	folders := list("folders")
	if cardTitles(folders) != "剧集|夸克|电影" || folders[0].ContentKind != ContentKindList {
		t.Fatalf("folders = %+v", folders)
	}
	file := cardNamed(t, list(cardNamed(t, folders, "夸克").ID), "影片 100%")
	st, err := inst.ResolvePlayable(ctx, file.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, body := fetch(st); body != "CDN-BYTES" || cdnAuth.Load() != "auth: range:bytes=3-5" {
		t.Errorf("through the redirect: %q, the CDN saw %v", body, cdnAuth.Load())
	}

	// 继续观看, then a search by file name.
	rep := inst.(PlayProgressReporter)
	if err := rep.ReportPlayProgress(ctx, PlayProgressEvent{Event: PlayEventStop, WorkID: show, EpisodeID: eps[1].ID, EpisodeToken: eps[1].Token, PositionSec: 600, DurationSec: 3000}); err != nil {
		t.Fatal(err)
	}
	home, err = inst.HomeFeed(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if r := home.Sections[0]; r.ID != "resume" || len(r.Cards) != 1 || r.Cards[0].ID != show || r.Cards[0].ProgressPercent != 20 {
		t.Errorf("继续观看 = %+v", r)
	}
	if again, err := inst.ResolvePlayable(ctx, eps[1].Token, ""); err != nil || again.ResumePositionSec != 600 {
		t.Errorf("resumes at %v, %v", again.ResumePositionSec, err)
	}
	found, err := inst.BrowseCatalog(ctx, BrowseQuery{Query: "game of thrones", Page: 1})
	if err != nil || cardTitles(found.Cards) != "权力的游戏" {
		t.Errorf("search = %s, %v", cardTitles(found.Cards), err)
	}

	removed := webdavAction(t, inst, "manage_servers", map[string]string{"item_id": strings.Split(show, ":")[1], "op": "remove"})
	if home, err := inst.HomeFeed(ctx, ""); err != nil || len(home.Sections) != 0 || removed.Schema.StatusTone != "warn" {
		t.Errorf("after removing the server: %+v, %v", home, err)
	}
}

// How file names are read, one folder each.
func TestWebDAVFileNames(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ files, series, movies string }{
		{"/下载/繁花.第01集.4K.mp4;/下载/繁花.第02集.4K.mp4;/下载/狂飙.EP03.mkv", "狂飙|繁花", ""},
		{"/动漫/[Sub] Frieren - 05 [1080p].mkv;/动漫/[Sub][Bocchi][02][1080P].mkv", "Bocchi|Frieren", ""},
		{"/电影/300.mkv;/电影/Heat (1995)/Heat.mkv;/电影/流浪地球 国语中字.mp4", "", "300|Heat|流浪地球"},
		{"/漫长的季节/漫长的季节 第一季/01.mp4;/漫长的季节/漫长的季节 第一季/02.mp4", "漫长的季节", ""},
		{"/电影/Dune.2021.mkv;/电影/Dune.1984.mkv", "", "Dune|Dune"},
	} {
		files := map[string]string{}
		for f := range strings.SplitSeq(tc.files, ";") {
			files[f] = "x"
		}
		srv, _ := newAlist(t, files)
		inst := openTestWebDAV(t, RegistryOptions{})
		webdavAction(t, inst, "test_and_save", map[string]string{"server_url": srv.URL + "/dav/", "username": "alice", "password": "密码 pw"})
		for list, want := range map[string]string{"series": tc.series, "movies": tc.movies} {
			pg, err := inst.BrowseCatalog(context.Background(), BrowseQuery{Kind: list, Page: 1})
			if err != nil {
				t.Fatal(err)
			}
			if got := cardTitles(pg.Cards); got != want {
				t.Errorf("%s: %s = %q, want %q", tc.files, list, got, want)
			}
		}
	}
}
