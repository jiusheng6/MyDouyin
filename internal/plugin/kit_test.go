package plugin

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
)

// openKitPlugin loads a third party's .zip that holds nothing but its own
// script, whose run() answers what the test asks.
func openKitPlugin(t *testing.T, imports, run string) Instance {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, data := range map[string]string{
		"manifest.json": `{"id":"kituser","name":"Kit","label":"Kit","entry":"plugin.ts","capabilities":["home"],"network":{"allowedHosts":["127.0.0.1"]}}`,
		"plugin.ts": imports + "\nasync function run(): Promise<unknown> {\n" + run + "\n}\n" +
			`export async function homeFeed() { return { sections: [{ id: "s", title: JSON.stringify(await run()), cards: [] }] }; }`,
	} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	b, err := BundleFromZipBytes(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	inst, err := LoadBundle(b, RuntimeConfig{Direct: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = inst.Close() })
	return inst
}

func runKitPlugin(t *testing.T, inst Instance, out any) {
	t.Helper()
	hf, err := inst.HomeFeed(context.Background(), "")
	if err != nil || len(hf.Sections) != 1 {
		t.Fatalf("homeFeed = %+v, %v", hf, err)
	}
	if err := json.Unmarshal([]byte(hf.Sections[0].Title), out); err != nil {
		t.Fatalf("%s: %v", hf.Sections[0].Title, err)
	}
}

func TestKitText(t *testing.T) {
	t.Parallel()
	inst := openKitPlugin(t, `import { decodeEntities, htmlToText, parseJSON } from "mydouyin:kit/text";
import { baseUrlOr, normalizeBaseUrl } from "mydouyin:kit/http";`, `
		const refused = ["", "ftp://a.com", "http://u:p@a.com"].filter((s) => { try { normalizeBaseUrl(s); } catch { return true; } });
		return [
			decodeEntities("A&amp;lt;B &#x4F60;&#22909; &quot;&bogus; &#9999999;"),
			htmlToText("<p>第一段</p>\n<p>2 < 3<br/>\n<i>斜体</i>&nbsp;AT&amp;T</p>"),
			String(parseJSON("{bad")), String(parseJSON<{ a: number }>('{"a":1}')?.a),
			normalizeBaseUrl(" NAS.local:80/dav// ").baseUrl, normalizeBaseUrl("https://[::1]:8920/emby/").origin,
			baseUrlOr("ftp://x", "https://d.com"), String(refused.length),
		];`)
	if rep := Verify(context.Background(), inst, false); !rep.OK {
		t.Fatalf("verify = %+v", rep)
	}
	var got []string
	runKitPlugin(t, inst, &got)
	want := []string{
		`A&lt;B 你好 "&bogus; &#9999999;`, "第一段\n2 < 3\n斜体 AT&T", "null", "1",
		"http://nas.local/dav", "https://[::1]:8920", "https://d.com", "3",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestKitFetchWithRetry(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	hits := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits[r.URL.Path]++
		n := hits[r.URL.Path]
		mu.Unlock()
		switch {
		case r.URL.Path == "/slow":
			<-r.Context().Done()
		case r.URL.Path == "/missing":
			w.WriteHeader(http.StatusNotFound)
		case r.URL.Path == "/down" || n < 3:
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer srv.Close()
	var got []string
	runKitPlugin(t, openKitPlugin(t, `import { fetchWithRetry } from "mydouyin:kit/http";`, fmt.Sprintf(`
		const base = %q, quick = { delayMs: 1 };
		const status = async (path: string, init?: RequestInit) => {
			try { return String((await fetchWithRetry(base + path, init, quick)).status); } catch (e) { return (e as Error).name; }
		};
		return [await status("/flaky"), await status("/down"), await status("/missing"), await status("/slow", { signal: AbortSignal.timeout(50) })];`, srv.URL)), &got)
	if want := []string{"200", "503", "404", "TimeoutError"}; !slices.Equal(got, want) {
		t.Errorf("answers = %q, want %q", got, want)
	}
	mu.Lock()
	defer mu.Unlock()
	if want := map[string]int{"/flaky": 3, "/down": 3, "/missing": 1, "/slow": 1}; !reflect.DeepEqual(hits, want) {
		t.Errorf("requests = %v, want %v", hits, want)
	}
}

// The searches go from the closest name to the loosest, and the episode is
// the one its title names, not the first.
func TestKitDanmu(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if id, ok := strings.CutPrefix(r.URL.Path, "/api/v2/comment/"); ok {
			fmt.Fprintf(w, `{"comments":[{"p":"9.5,5,255,u","m":" %s "},{"p":"x","m":"无时间"},{"p":"1,7,-3","m":"怪样式"},{"p":"2","m":" "},{"m":7}]}`, id)
			return
		}
		mu.Lock()
		asked = append(asked, q.Get("anime")+"|"+q.Get("episode")+"|"+q.Get("tmdbId"))
		mu.Unlock()
		if q.Get("episode") == "S02E03" || q.Get("episode") == "1" {
			w.Write([]byte(`{"animes":[{"episodes":[]},{"episodes":[{"episodeId":11,"episodeTitle":"第13话"},{"episodeId":12,"episodeTitle":"第3话 魔法"}]}]}`))
			return
		}
		w.Write([]byte(`{"animes":null}`))
	}))
	defer srv.Close()
	var got [][]DanmakuItem
	runKitPlugin(t, openKitPlugin(t, `import { fetchDanmaku, fetchMediaItemDanmaku } from "mydouyin:kit/danmu";`, fmt.Sprintf(`
		const base = %q;
		return [
			await fetchDanmaku(base, { title: "剧", episode: { season: 2, number: 3 }, seasonInTitle: true }),
			await fetchMediaItemDanmaku(base, { Type: "Movie", Name: "片", ProviderIds: { Tmdb: "42" } }),
			await fetchDanmaku(base, { title: " " }),
			await fetchDanmaku("http://not-allowed.example", { title: "剧" }),
		];`, srv.URL)), &got)
	if want := []string{"剧 第2季|3|", "剧|3|", "剧 S02E03|S02E03|", "片|movie|42", "片|1|42"}; !slices.Equal(asked, want) {
		t.Errorf("searches = %q, want %q", asked, want)
	}
	list := func(id string) []DanmakuItem {
		return []DanmakuItem{{TimeMs: 0, Text: "无时间", Color: 0xffffff, Mode: 1}, {TimeMs: 1000, Text: "怪样式", Color: 0xffffff, Mode: 1}, {TimeMs: 9500, Text: id, Color: 255, Mode: 5}}
	}
	if want := [][]DanmakuItem{list("12"), list("11"), {}, {}}; !reflect.DeepEqual(got, want) {
		t.Errorf("danmaku = %+v\nwant %+v", got, want)
	}
}

func TestKitTmdb(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.URL.Path+" "+r.URL.Query().Get("api_key")+r.Header.Get("Authorization"))
		mu.Unlock()
		if r.URL.Path == "/3/movie/404" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`{"id":7,"backdrop_path":"b.jpg","overview":" 简介 ","vote_average":8.26,"created_by":[{"name":"主创"},{"name":"主创"}],"credits":{"crew":[{"name":"编剧","job":"Writer"}],"cast":[{"name":"甲"},{"name":"甲"},{"name":""},{"name":"乙"}]}}`))
	}))
	defer srv.Close()
	var got []*struct {
		BackdropURL       string
		Overview          string
		CommunityRating   float64
		Directors, Actors []string
	}
	runKitPlugin(t, openKitPlugin(t, `import { enrichMediaItem } from "mydouyin:kit/tmdb";`, fmt.Sprintf(`
		const key = { apiKey: "k3", apiBase: %[1]q }, token = { apiKey: "eyJ.x.y", apiBase: %[1]q };
		const full = { Overview: "有", CommunityRating: 8, People: [{}], BackdropImageTags: ["t"], ProviderIds: { Tmdb: "7" } };
		const episode = { Type: "Episode", ProviderIds: { tmdb: "7" } };
		return [
			await enrichMediaItem(key, episode), await enrichMediaItem(key, episode), // the second from the cache
			await enrichMediaItem(token, { Type: "Movie", ProviderIds: { Tmdb: "404" } }),
			await enrichMediaItem(key, full), await enrichMediaItem(key, {}), await enrichMediaItem({ apiKey: "" }, episode),
		];`, srv.URL)), &got)
	if want := []string{"/3/tv/7 k3", "/3/movie/404 Bearer eyJ.x.y"}; !slices.Equal(asked, want) {
		t.Errorf("requests = %q, want %q", asked, want)
	}
	if len(got) != 6 || got[0] == nil || !reflect.DeepEqual(got[0], got[1]) || got[2] != nil || got[3] != nil || got[4] != nil || got[5] != nil {
		t.Fatalf("enrichments = %+v", got)
	}
	e := got[0]
	if e.BackdropURL != "https://image.tmdb.org/t/p/w1280/b.jpg" || e.Overview != "简介" || e.CommunityRating != 8.3 ||
		!slices.Equal(e.Directors, []string{"主创"}) || !slices.Equal(e.Actors, []string{"甲", "乙"}) {
		t.Errorf("enrichment = %+v", e)
	}
}

func TestKitRefusesOtherModules(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"../secret", "../kit/text", "text.ts", "TEXT", "", "nope"} {
		b := apiBundle("")
		b.Files["plugin.js"] = []byte(`import "mydouyin:kit/` + name + `"; export function homeFeed() { return { sections: [] } }`)
		b.Files["secret.ts"] = []byte(`export {}`)
		inst, err := LoadBundle(b, RuntimeConfig{})
		if err == nil {
			_ = inst.Close()
		}
		if err == nil || !strings.Contains(err.Error(), "no built-in module") {
			t.Errorf("import of kit/%s: %v", name, err)
		}
	}
}
