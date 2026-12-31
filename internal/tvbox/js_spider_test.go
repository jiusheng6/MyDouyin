package tvbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestJSSpiderBesideJarKeepsEngine(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, `{
			"spider":"./spider.jar",
			"sites":[
				{"key":"module","name":"Module","type":3,"api":"./source.js"},
				{"key":"jar","name":"Jar","type":3,"api":"csp_Wogg"}
			]
		}`)
	}))
	defer server.Close()

	loaded, err := New(Config{}).LoadConfig(context.Background(), server.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Diag.SkippedType3 != 2 || len(loaded.Sites) != 0 {
		t.Fatalf("mixed JAR subscription should stay on T3 engine: diagnostics=%+v sites=%d",
			loaded.Diag, len(loaded.Sites))
	}
}

func TestJSSpiderRunsWithoutEngine(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/config.json":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"sites": []any{map[string]any{
					"key": "quick", "name": "Quick JS", "type": 3,
					"api":        server.URL + "/spider.js",
					"ext":        map[string]any{"marker": "configured"},
					"searchable": 1, "quickSearch": 1, "filterable": 1, "changeable": 1,
				}},
			})
		case "/helper.js":
			_, _ = fmt.Fprint(w, `export function card(id, name) { return {vod_id: id, vod_name: name, vod_pic: ""}; }`)
		case "/spider.js":
			_, _ = fmt.Fprint(w, `
				import {card} from "./helper.js";
				export default function () {
					let marker = "";
					return {
						init: async ext => { marker = JSON.parse(ext).marker; },
						home: async () => ({class: [{type_id:"movie",type_name:"Movie"}], list:[card("1", marker)]}),
						homeVod: async () => ({list:[card("home", marker)]}),
						category: async (tid, pg) => ({page:pg,list:[card(tid, "page-"+pg)]}),
						detail: async id => ({list:[{vod_id:id,vod_name:marker,vod_play_from:"QJS",vod_play_url:"one$http://media.test/one.m3u8"}]}),
						search: async keyword => {
							const response = await net.http(locationOrigin + "/search", {headers: {Accept:"application/json"}});
							const data = JSON.parse(response.content);
							return {list:[card(keyword, data.name)]};
						},
						play: async (flag, id) => ({parse:0,jx:0,url:id,header:{Referer:"https://example.test/"}})
					};
				}
				const locationOrigin = `+fmt.Sprintf("%q", server.URL)+`;
			`)
		case "/search":
			_, _ = fmt.Fprint(w, `{"name":"network"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := New(Config{})
	loaded, err := client.LoadConfig(context.Background(), server.URL+"/config.json", "")
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Diag.SkippedType3 != 0 || len(loaded.Sites) != 1 {
		t.Fatalf("load diagnostics = %+v, sites = %d", loaded.Diag, len(loaded.Sites))
	}
	if loaded.Diag.EnabledJS != 1 || loaded.Diag.EnabledType3 != 0 || loaded.Sites[0].TypeLabel() != "JS" {
		t.Fatalf("JS classification = %+v, site = %+v", loaded.Diag, loaded.Sites[0])
	}
	site := loaded.Sites[0]
	home, err := client.Home(context.Background(), site)
	if err != nil {
		t.Fatal(err)
	}
	if len(home.Categories) != 1 || len(home.Items) != 1 || home.Items[0].Title != "configured" {
		t.Fatalf("home = %+v", home)
	}
	category, err := client.Category(context.Background(), site, "movie", 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	if category.Page != 2 || len(category.Items) != 1 || category.Items[0].Title != "page-2" {
		t.Fatalf("category = %+v", category)
	}
	search, err := client.Search(context.Background(), site, "love", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(search.Items) != 1 || search.Items[0].Title != "network" {
		t.Fatalf("search = %+v", search)
	}
	hits := client.SearchSites(context.Background(), []Site{site}, "all", nil)
	if len(hits) != 1 || len(hits[0].Items) != 1 || hits[0].Err != "" {
		t.Fatalf("search sites = %+v", hits)
	}
	detail, err := client.Detail(context.Background(), site, "1")
	if err != nil {
		t.Fatal(err)
	}
	if detail.Vod.Title != "configured" || len(detail.Routes) != 1 || detail.Routes[0].Episodes[0].URL != "http://media.test/one.m3u8" {
		t.Fatalf("detail = %+v", detail)
	}
	play, err := client.Play(context.Background(), site, "QJS", "https://media.test/movie.mp4")
	if err != nil {
		t.Fatal(err)
	}
	if play.URL != "https://media.test/movie.mp4" || play.Headers["Referer"] != "https://example.test/" {
		t.Fatalf("play = %+v", play)
	}
}

// jsTitle serves script, with SELF as its server's address, as a site of its
// own and returns the title of the one card its home shows.
func jsTitle(t *testing.T, c *Client, script string) (string, error) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if to := r.URL.Query().Get("to"); to != "" {
			http.Redirect(w, r, to, http.StatusFound)
			return
		}
		fmt.Fprint(w, strings.ReplaceAll(script, "SELF", "http://"+r.Host))
	}))
	defer srv.Close()
	return jsHomeTitle(c, Site{Key: srv.URL, Name: "JS", Type: SiteSpider, API: srv.URL + "/spider.js"})
}

func jsHomeTitle(c *Client, site Site) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	home, err := c.Home(ctx, site)
	if err != nil || len(home.Items) == 0 {
		return "", err
	}
	return home.Items[0].Title, nil
}

// jsShow is a spider whose home shows the value of a JavaScript expression.
func jsShow(expr string) string {
	return `export default {home: async () => ({class: [], list: [{vod_id: "1", vod_name: String(` + expr + `)}]})};`
}

func TestJSSpiderHost(t *testing.T) {
	c := New(Config{})
	page := "`<div class=l><a href=/1>A</a></div><div class=l><a href=/2>B <b>C</b></a></div>`"
	for name, tc := range map[string]struct{ script, want string }{
		"class":            {`import {Spider} from "catvod"; export default class extends Spider { homeContent() { return {list: [{vod_id: "1", vod_name: "class"}]}; } }`, "class"},
		"prototype":        {`String.prototype.twice = function () { return this + this; }; ` + jsShow(`"ab".twice()`), "abab"},
		"timer left on":    {`setInterval(() => {}, 50); ` + jsShow(`"done"`), "done"},
		"rule attribute":   {jsShow(`pdfh(` + page + `, "body&&.l:eq(1)&&a&&href")`), "/2"},
		"rule text":        {jsShow(`pdfh(` + page + `, ".l:eq(-1)&&Text")`), "B C"},
		"rule first":       {jsShow(`pdfa(` + page + `, ".l&&a").length`), "1"},
		"rule all":         {jsShow(`pdfa(` + page + `, "body&&a").length`), "2"},
		"stored":           {jsShow(`(ENV.set("k", "v"), local.set("a", "b", "c"), ENV.get("k") + local.get("a", "b") + ENV.get("none", "-"))`), "vc-"},
		"top-level await":  {`const v = await Promise.resolve("later"); ` + jsShow(`v`), "later"},
	} {
		if got, err := jsTitle(t, c, tc.script); err != nil || got != tc.want {
			t.Errorf("%s: %q, %v; want %q", name, got, err, tc.want)
		}
	}
	// Every site above has its own address, and so has this one.
	if got, err := jsTitle(t, c, jsShow(`ENV.get("k") + "|" + local.get("a", "b")`)); err != nil || got != "|" {
		t.Errorf("another site's values: %q, %v", got, err)
	}
}

// A subscription's code must not read this device's files or network.
func TestJSSpiderIsConfined(t *testing.T) {
	c := New(Config{})
	dir := t.TempDir()
	secret := filepath.Join(dir, "secret.js")
	if err := os.WriteFile(secret, []byte(`export const v = "secret"; `+jsShow(`v`)), 0o600); err != nil {
		t.Fatal(err)
	}
	fileURL := "file://" + filepath.ToSlash(secret)
	lan := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `export const v = "secret";`) }))
	defer lan.Close()
	for name, script := range map[string]string{
		"static file import":  `import {v} from "` + fileURL + `"; ` + jsShow(`v`),
		"dynamic file import": jsShow(`(await import("` + fileURL + `")).v`),
		"eval file import":    jsShow(`(await (0, eval)('import("` + fileURL + `")')).v`),
		"fetch":               jsShow(`(await net.http("` + lan.URL + `")).content`),
		"redirect":            jsShow(`(await net.http("SELF/?to=` + lan.URL + `")).content`),
		"module import":       jsShow(`(await import("` + lan.URL + `/x.js")).v`),
		"module redirect":     jsShow(`(await import("./x.js?to=` + lan.URL + `")).v`),
	} {
		if got, err := jsTitle(t, c, script); err == nil || !strings.Contains(err.Error(), "不能") {
			t.Errorf("%s: %q, %v; want it refused", name, got, err)
		}
	}
	for address, ok := range map[string]bool{
		"127.0.0.1:80": false, "[::1]:80": false, "[::ffff:127.0.0.1]:80": false, "0.0.0.0:80": false, "10.0.0.1:80": false,
		"169.254.169.254:80": false, "100.100.100.200:80": false, "[fd00::1]:80": false,
		"1.1.1.1:443": true, "198.18.0.5:443": true, "[2606:4700::1111]:443": true,
	} {
		if err := jsDialControl("tcp", address, nil); (err == nil) != ok {
			t.Errorf("dial %s: %v", address, err)
		}
	}
	// A pasted or remote config naming a file is not a site either.
	cfg, err := c.ParseTextConfig(context.Background(), `{"sites":[{"key":"f","type":3,"api":"`+fileURL+`"}]}`)
	if err != nil || len(cfg.Sites) != 0 {
		t.Fatalf("file site: %+v, %v", cfg, err)
	}
}

func TestJSSpiderStops(t *testing.T) {
	c := New(Config{})
	for name, script := range map[string]string{
		"loading": `while (true) {}; ` + jsShow(`1`),
		"called":  jsShow(`(() => { while (true) {} })()`),
		"waiting": jsShow(`await new Promise(r => setTimeout(r, 1e9))`),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			start := time.Now()
			if _, err := jsTitle(t, c, script); !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 10*time.Second {
				t.Errorf("%v after %s", err, time.Since(start))
			}
		})
	}
	if _, err := jsTitle(t, c, jsShow(`(() => { const a = []; for (;;) a.push(new Uint8Array(1 << 20)); })()`)); err == nil || !strings.Contains(err.Error(), "memory limit") {
		t.Errorf("allocating: %v", err)
	}
}

// A local subscription's scripts are read in its folder and nowhere else.
func TestJSSpiderLocalSubscription(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{
		"outside.js":     `export const v = "outside";`,
		"sub/lib/a b.js": `export const v = "inside";`,
		"sub/ok.js":      `import {v} from "./lib/a b.js"; ` + jsShow(`v`),
		"sub/up.js":      `import {v} from "../outside.js"; ` + jsShow(`v`),
		"sub/link.js":    `import {v} from "./out/outside.js"; ` + jsShow(`v`),
		"sub/tv.json":    `{"sites":[{"key":"ok","type":3,"api":"./ok.js"},{"key":"up","type":3,"api":"./up.js"},{"key":"link","type":3,"api":"./link.js"},{"key":"entry","type":3,"api":"../outside.js"}]}`,
	} {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.Symlink(dir, filepath.Join(dir, "sub", "out")) // Windows may refuse; the import then fails anyway
	c := New(Config{})
	cfg, err := c.LoadConfig(context.Background(), filepath.Join(dir, "sub", "tv.json"), "")
	if err != nil || len(cfg.Sites) != 4 {
		t.Fatalf("config: %+v, %v", cfg, err)
	}
	for _, site := range cfg.Sites {
		got, err := jsHomeTitle(c, site)
		if site.Key == "ok" && got != "inside" || site.Key != "ok" && err == nil {
			t.Errorf("%s: %q, %v", site.Key, got, err)
		}
	}
}

func TestIsJSSpider(t *testing.T) {
	for api, want := range map[string]bool{
		"https://h.test/a.js": true, "https://h.test/a.mjs?rev=2": true, "https://h.test/drpy2.min.js": false, "https://h.test/drpy2.js?x": false,
		"https://h.test/a.py": false, "https://h.test/a.json": false, "csp_Wogg": false, "file:///etc/a.js": false, `C:\tv\a.js`: false,
	} {
		if got := (Site{Type: SiteSpider, API: api}).IsJSSpider(); got != want {
			t.Errorf("%s: %v", api, got)
		}
	}
	if !(Site{Type: SiteSpider, API: `C:\tv\a.js`, LocalDir: `C:\tv`}).IsJSSpider() {
		t.Error("a script of a local subscription on Windows")
	}
}
