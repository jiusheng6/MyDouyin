package core

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/comic"
	"douyin/internal/hub"
	"douyin/internal/plugin"
)

func TestComicCoreEndToEnd(t *testing.T) {
	t.Cleanup(func() { hub.UnregisterSource("comic") })

	comicZip, comicVer := bundleZip(t, "comic")

	// Build a 4-strip vertically scrambled PNG (Red, Green, Blue, Yellow reversed
	// to Yellow, Blue, Green, Red) to verify JM-style modifyImage descrambling
	// through GET /api/v1/modes/comic/comic/image?ticket=...
	const (
		imgW   = 20
		stripH = 10
		imgH   = stripH * 4
	)
	wantStrips := []color.NRGBA{
		{R: 220, G: 20, B: 20, A: 255},
		{R: 20, G: 200, B: 20, A: 255},
		{R: 20, G: 40, B: 220, A: 255},
		{R: 230, G: 210, B: 20, A: 255},
	}
	scrambled := image.NewNRGBA(image.Rect(0, 0, imgW, imgH))
	for i := range 4 {
		c := wantStrips[3-i]
		for y := i * stripH; y < (i+1)*stripH; y++ {
			for x := 0; x < imgW; x++ {
				scrambled.SetNRGBA(x, y, c)
			}
		}
	}
	var scrambledPNG bytes.Buffer
	if err := png.Encode(&scrambledPNG, scrambled); err != nil {
		t.Fatalf("encode scrambled png: %v", err)
	}

	var extraChapter atomic.Bool
	var srvURL string
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	defer srv.Close()
	srvURL = srv.URL

	// Fake plugin market serving the embedded comic bundle.
	mux.HandleFunc("/market/index.json", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"plugins":[
			{"id":"comic","name":"MyComic","label":"漫画","version":%q,"group":"read_listen","accentColor":"#F97316","capabilities":["home","catalog","detail","search","interact","comic","comic_sources"],"official":true,"downloadUrl":%q}
		]}`, comicVer, srvURL+"/market/comic.mdp")
	})
	mux.HandleFunc("/market/comic.mdp", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(comicZip)
	})

	// Fake Venera repo index + two sources (alpha with grouped chapters + JM descramble, beta for cross-source search).
	mux.HandleFunc("/venera/index.json", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[
			{"key":"alpha","name":"Alpha 漫画","fileName":"alpha.js","version":"1.0.0","description":"主测试源"},
			{"key":"beta","name":"Beta 漫画","fileName":"beta.js","version":"1.0.0","description":"副测试源"}
		]`))
	})
	mux.HandleFunc("/venera/alpha.js", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, `
class AlphaComicSource extends ComicSource {
  name = "Alpha 漫画"
  key = "alpha"
  version = "1.0.0"
  url = %q

  settings = {
    quality: {
      title: "画质",
      type: "select",
      options: [
        { value: "sd", text: "标清" },
        { value: "hd", text: "高清" }
      ],
      default: "sd"
    },
    syncDomain: {
      title: "更新域名",
      type: "callback",
      callback: () => {
        this.saveData("cb_ok", "1");
      }
    }
  }

  explore = [
    {
      title: "精选推荐",
      type: "multiPartPage",
      load: async () => [
        {
          title: "热门连载",
          comics: [new Comic({ id: "c-1", title: "海贼测试", subTitle: "尾田", cover: this.url + "/img/cover.png", tags: ["热血"] })]
        }
      ]
    }
  ]

  category = {
    title: "分类",
    parts: [
      {
        name: "题材",
        type: "fixed",
        categories: ["热血", "科幻"],
        itemType: "category"
      }
    ]
  }

  categoryComics = {
    load: async (category, param, options, page) => ({
      comics: [new Comic({ id: "c-1", title: "海贼测试-" + category, cover: this.url + "/img/cover.png" })],
      maxPage: 1
    })
  }

  search = {
    load: async (keyword, options, page) => ({
      comics: [new Comic({
        id: "c-1",
        title: "Alpha " + keyword + " [" + (this.loadSetting("quality") || "sd") + "]",
        subTitle: "尾田",
        cover: this.url + "/img/cover.png",
        tags: ["热血", "冒险"]
      })],
      maxPage: 1
    })
  }

  comic = {
    loadInfo: async (id) => {
      const res = await Network.get(this.url + "/api/alpha/" + id);
      const data = JSON.parse(res.body);
      return new ComicDetails({
        title: data.title,
        subtitle: "尾田",
        cover: this.url + "/img/cover.png",
        description: "分组章节与反混淆测试漫画",
        updateTime: data.updateTime,
        tags: { "作者": ["尾田"], "题材": ["热血", "冒险"] },
        chapters: data.chapters,
        recommend: [new Comic({ id: "c-2", title: "推荐番外", cover: this.url + "/img/cover.png" })]
      });
    },
    loadEp: async (comicId, epId) => ({
      images: [this.url + "/img/page1.png"]
    }),
    onImageLoad: (imgUrl, comicId, epId) => {
      if (imgUrl.endsWith("/page1.png")) {
        return {
          url: imgUrl,
          modifyImage: %s
            function modifyImage(image) {
              const w = image.width;
              const h = image.height;
              const num = 4;
              const sliceH = Math.floor(h / num);
              const out = Image.empty(w, h);
              for (let i = 0; i < num; i++) {
                const srcY = h - sliceH * (i + 1);
                const dstY = sliceH * i;
                out.fillImageRangeAt(0, dstY, image, 0, srcY, w, sliceH);
              }
              return out;
            }
          %s
        };
      }
      return { url: imgUrl };
    }
  }
}
`, srvURL, "`", "`")
	})
	mux.HandleFunc("/venera/beta.js", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, `
class BetaComicSource extends ComicSource {
  name = "Beta 漫画"
  key = "beta"
  version = "1.0.0"
  url = %q

  search = {
    load: async (keyword, options, page) => ({
      comics: [new Comic({ id: "b-1", title: "Beta " + keyword, cover: this.url + "/img/cover.png" })],
      maxPage: 1
    })
  }
}
`, srvURL)
	})
	mux.HandleFunc("/api/alpha/c-1", func(w http.ResponseWriter, r *http.Request) {
		mainChs := []map[string]string{
			{"id": "ch-1", "title": "第1话"},
			{"id": "ch-2", "title": "第2话"},
		}
		upd := "2026-12-20"
		if extraChapter.Load() {
			mainChs = append(mainChs, map[string]string{"id": "ch-3", "title": "第3话"})
			upd = "2026-12-21"
		}
		chapters := []map[string]any{
			{"title": "正篇", "chapters": mainChs},
			{"title": "番外", "chapters": []map[string]string{{"id": "sp-1", "title": "番外篇1"}}},
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"title":      "海贼测试",
			"updateTime": upd,
			"chapters":   chapters,
		})
	})
	mux.HandleFunc("/img/cover.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(scrambledPNG.Bytes())
	})
	mux.HandleFunc("/img/page1.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(scrambledPNG.Bytes())
	})

	marketSources = []string{srvURL + "/market/index.json"}
	plugin.StandInOfficialMarket(t, srvURL+"/market/index.json")
	t.Cleanup(func() { marketSources = nil })

	c := startCore(t, Config{})

	// 1. Install "comic" via Plugin Market and confirm /api/v1/modes lists it with comic + comic_sources capabilities.
	if st := call(t, c, "POST", "/api/v1/plugins/market/comic/install", nil, nil); st != http.StatusOK {
		t.Fatalf("install comic plugin status = %d", st)
	}
	var modesResp struct {
		Modes []ModeInfo `json:"modes"`
	}
	if st := call(t, c, "GET", "/api/v1/modes", nil, &modesResp); st != http.StatusOK {
		t.Fatalf("GET /api/v1/modes status = %d", st)
	}
	var comicMode ModeInfo
	found := false
	for _, m := range modesResp.Modes {
		if m.ID == "comic" {
			comicMode = m
			found = true
			break
		}
	}
	if !found || !comicMode.IsPlugin {
		t.Fatalf("comic mode missing from /api/v1/modes: %+v", modesResp.Modes)
	}
	if !slices.Contains(comicMode.Capabilities, plugin.CapComic) ||
		!slices.Contains(comicMode.Capabilities, plugin.CapComicSources) {
		t.Fatalf("comic mode missing expected capabilities: %v", comicMode.Capabilities)
	}

	// Empty-state HomeFeed succeeds cleanly before any sources are installed.
	var emptyFeed FeedPage
	if st := call(t, c, "GET", "/api/v1/modes/comic/feed?channel=shelf", nil, &emptyFeed); st != http.StatusOK {
		t.Fatalf("empty comic shelf feed status = %d", st)
	}

	// Permit loopback repo index for this httptest server only.
	a, err := c.mode("comic")
	if err != nil {
		t.Fatalf("c.mode(comic): %v", err)
	}
	pm := a.(*pluginMode)
	pm.inst.(comic.ManagerProvider).ComicManager().SetRepoAllowLoopbackForTest(true)

	// 2. Add fake Venera repo -> install alpha & beta sources with allowLocal: true -> toggle settings.
	repoURL := srvURL + "/venera/index.json"
	var sub comic.RepoSubscription
	if st := call(t, c, "POST", "/api/v1/modes/comic/comic/repos", map[string]any{"url": repoURL}, &sub); st != http.StatusOK {
		t.Fatalf("POST /comic/repos status = %d", st)
	}
	if len(sub.Sources) != 2 || sub.Sources[0].Key != "alpha" {
		t.Fatalf("unexpected repo subscription: %+v", sub)
	}

	for _, s := range sub.Sources {
		var installed comic.SourceMeta
		st := call(t, c, "POST", "/api/v1/modes/comic/comic/sources", map[string]any{
			"url":        s.URL,
			"repoUrl":    repoURL,
			"allowLocal": true,
		}, &installed)
		if st != http.StatusOK || installed.Key != s.Key || !installed.Enabled {
			t.Fatalf("install source %s failed: st=%d meta=%+v", s.Key, st, installed)
		}
	}

	// Toggle alpha's quality setting and invoke callback setting via PUT /comic/sources/alpha.
	var updatedAlpha comic.SourceMeta
	if st := call(t, c, "PUT", "/api/v1/modes/comic/comic/sources/alpha", map[string]any{
		"settings":    map[string]any{"quality": "hd"},
		"callbackKey": "syncDomain",
	}, &updatedAlpha); st != http.StatusOK {
		t.Fatalf("PUT /comic/sources/alpha status = %d", st)
	}
	if updatedAlpha.Settings["quality"] != "hd" {
		t.Fatalf("updated alpha settings = %+v, want quality=hd", updatedAlpha.Settings)
	}

	// Verify GET /comic/sources lists both repo and sources, and GET /comic/categories works.
	var srcWire ComicSourcesWire
	if st := call(t, c, "GET", "/api/v1/modes/comic/comic/sources", nil, &srcWire); st != http.StatusOK {
		t.Fatalf("GET /comic/sources status = %d", st)
	}
	if len(srcWire.Repos) != 1 || len(srcWire.Sources) != 2 {
		t.Fatalf("GET /comic/sources = %+v", srcWire)
	}
	var catPage comic.CategoryPage
	if st := call(t, c, "GET", "/api/v1/modes/comic/comic/categories?source=alpha", nil, &catPage); st != http.StatusOK {
		t.Fatalf("GET /comic/categories status = %d", st)
	}
	if len(catPage.Parts) != 1 || len(catPage.Parts[0].Categories) != 2 {
		t.Fatalf("GET /comic/categories = %+v", catPage)
	}

	// 3. Cross-source search -> detail with grouped Routes ("正篇" / "番外") -> chapter -> descrambled image.
	var searchResp struct {
		Sections []SearchSection `json:"sections"`
	}
	if st := call(t, c, "GET", "/api/v1/search?mode=comic&q=OnePiece", nil, &searchResp); st != http.StatusOK {
		t.Fatalf("GET /api/v1/search?mode=comic status = %d", st)
	}
	if len(searchResp.Sections) != 1 || len(searchResp.Sections[0].Items) != 2 {
		t.Fatalf("cross-source search sections = %+v", searchResp.Sections)
	}
	var alphaCard MediaCard
	for _, it := range searchResp.Sections[0].Items {
		if it.ID == "alpha::c-1" {
			alphaCard = it
		}
	}
	if alphaCard.ID != "alpha::c-1" || !strings.Contains(alphaCard.Title, "[hd]") {
		t.Fatalf("expected alpha card with [hd] setting applied, got %+v", alphaCard)
	}
	if !strings.Contains(alphaCard.Cover, "/api/v1/modes/comic/comic/image?ticket=") {
		t.Fatalf("expected comic cover routed through /comic/image?ticket=..., got %q", alphaCard.Cover)
	}

	var det Detail
	if st := call(t, c, "GET", "/api/v1/modes/comic/detail?id="+url.QueryEscape("alpha::c-1"), nil, &det); st != http.StatusOK {
		t.Fatalf("GET /detail status = %d", st)
	}
	if len(det.Routes) != 2 || det.Routes[0].Name != "正篇" || det.Routes[1].Name != "番外" {
		t.Fatalf("expected grouped Routes [正篇, 番外], got %+v", det.Routes)
	}
	if len(det.Routes[0].Episodes) != 2 || len(det.Routes[1].Episodes) != 1 {
		t.Fatalf("unexpected route episode counts: %+v", det.Routes)
	}
	if !det.CanCollect || det.Collected {
		t.Fatalf("expected CanCollect=true Collected=false before shelf add, got can=%v col=%v", det.CanCollect, det.Collected)
	}

	// Fetch chapter pages (passing encoded Episode.ID "ch-2|ch-2" to verify unwrap compatibility too!).
	var chWire ComicChapterWire
	chPath := "/api/v1/modes/comic/comic/chapter?id=" + url.QueryEscape("alpha::c-1") + "&ep=" + url.QueryEscape(det.Routes[0].Episodes[1].ID)
	if st := call(t, c, "GET", chPath, nil, &chWire); st != http.StatusOK {
		t.Fatalf("GET /comic/chapter status = %d", st)
	}
	if chWire.BookID != "alpha::c-1" || chWire.ChapterID != "ch-2" || chWire.PrevID != "ch-1" || chWire.NextID != "sp-1" || len(chWire.Pages) != 1 {
		t.Fatalf("unexpected ComicChapterWire: %+v", chWire)
	}
	pageURL := chWire.Pages[0].URL
	if !strings.Contains(pageURL, "/api/v1/modes/comic/comic/image?ticket=") {
		t.Fatalf("page URL = %q, want /api/v1/modes/comic/comic/image?ticket=...", pageURL)
	}

	// Fetch page image and verify JM-style descrambling restored the 4 color strips!
	imgResp, err := http.Get(pageURL)
	if err != nil {
		t.Fatalf("GET page image %s: %v", pageURL, err)
	}
	defer imgResp.Body.Close()
	if imgResp.StatusCode != http.StatusOK {
		t.Fatalf("GET page image status = %d", imgResp.StatusCode)
	}
	if cc := imgResp.Header.Get("Cache-Control"); cc != "private, max-age=86400" {
		t.Fatalf("Cache-Control = %q, want private, max-age=86400", cc)
	}
	imgBytes, err := io.ReadAll(imgResp.Body)
	if err != nil {
		t.Fatalf("read page image: %v", err)
	}
	decodedImg, err := png.Decode(bytes.NewReader(imgBytes))
	if err != nil {
		t.Fatalf("png.Decode descrambled image: %v", err)
	}
	for i, want := range wantStrips {
		y := i*stripH + stripH/2
		got := color.NRGBAModel.Convert(decodedImg.At(imgW/2, y)).(color.NRGBA)
		if got != want {
			t.Fatalf("descrambled strip %d pixel = %+v, want %+v", i, got, want)
		}
	}

	// 4. Save progress -> verify detail ResumeRouteID/ResumeEpisodeIndex restores it!
	if st := call(t, c, "POST", "/api/v1/modes/comic/comic/progress", ComicProgressWire{
		BookID:         "alpha::c-1",
		ChapterID:      "sp-1",
		ChapterTitle:   "番外篇1",
		ChapterIndex:   2,
		PageIndex:      0,
		TotalPages:     1,
		ScrollFraction: 0.5,
	}, nil); st != http.StatusOK {
		t.Fatalf("POST /comic/progress status = %d", st)
	}
	var detAfterProg Detail
	if st := call(t, c, "GET", "/api/v1/modes/comic/detail?id="+url.QueryEscape("alpha::c-1"), nil, &detAfterProg); st != http.StatusOK {
		t.Fatalf("GET /detail after progress status = %d", st)
	}
	if detAfterProg.ResumeRouteID != "group-1" || detAfterProg.ResumeEpisodeIndex != 0 {
		t.Fatalf("expected resume on group-1 idx 0 (sp-1), got route=%q idx=%d", detAfterProg.ResumeRouteID, detAfterProg.ResumeEpisodeIndex)
	}

	// 5. Shelf API + /play/interact collect + check-updates.
	if st := call(t, c, "POST", "/api/v1/modes/comic/comic/shelf", comic.ShelfEntry{
		SourceKey:        "alpha",
		ComicID:          "c-1",
		Title:            "海贼测试",
		Cover:            srvURL + "/img/cover.png",
		TotalChapters:    3,
		LatestUpdateTime: "2026-12-20",
	}, nil); st != http.StatusOK {
		t.Fatalf("POST /comic/shelf status = %d", st)
	}
	var shelfWire ComicShelfWire
	if st := call(t, c, "GET", "/api/v1/modes/comic/comic/shelf", nil, &shelfWire); st != http.StatusOK {
		t.Fatalf("GET /comic/shelf status = %d", st)
	}
	if len(shelfWire.Items) != 1 || shelfWire.Items[0].ComicID != "c-1" {
		t.Fatalf("GET /comic/shelf = %+v", shelfWire)
	}

	// Toggle off via POST /api/v1/play/interact (collect=false), then toggle back on (collect=true).
	var actOff PlayActions
	if st := call(t, c, "POST", "/api/v1/play/interact", Interaction{
		Source: "comic", ID: "alpha::c-1", Action: "collect", On: false,
	}, &actOff); st != http.StatusOK || actOff.Collected {
		t.Fatalf("interact collect=false: st=%d act=%+v", st, actOff)
	}
	var actOn PlayActions
	if st := call(t, c, "POST", "/api/v1/play/interact", Interaction{
		Source: "comic", ID: "alpha::c-1", Action: "collect", On: true,
	}, &actOn); st != http.StatusOK || !actOn.Collected {
		t.Fatalf("interact collect=true: st=%d act=%+v", st, actOn)
	}

	// Server publishes chapter 3 -> POST /comic/shelf/check-updates flags HasUpdate!
	extraChapter.Store(true)
	var updatedShelf ComicShelfWire
	if st := call(t, c, "POST", "/api/v1/modes/comic/comic/shelf/check-updates", nil, &updatedShelf); st != http.StatusOK {
		t.Fatalf("POST /comic/shelf/check-updates status = %d", st)
	}
	if len(updatedShelf.Items) != 1 || !updatedShelf.Items[0].HasUpdate || updatedShelf.Items[0].TotalChapters != 4 {
		t.Fatalf("expected HasUpdate=true and TotalChapters=4, got %+v", updatedShelf.Items)
	}

	// A downloaded chapter reads, pictures descrambled, with its site gone (#1652).
	req := DownloadRequest{Source: "comic", ID: "alpha::c-1", Title: "测试漫画", EpisodeIndex: 1, EpisodeID: det.Routes[0].Episodes[1].ID}
	var job DownloadItem
	if st := call(t, c, "POST", "/api/v1/downloads", req, &job); st != http.StatusOK || job.MediaType != "comic" {
		t.Fatalf("download HTTP %d %+v", st, job)
	}
	for deadline := time.Now().Add(10 * time.Second); job.Status != DownloadCompleted; time.Sleep(20 * time.Millisecond) {
		var list DownloadList
		if call(t, c, "GET", "/api/v1/downloads", nil, &list); len(list.Items) != 1 || list.Items[0].Status == DownloadFailed || time.Now().After(deadline) {
			t.Fatalf("downloads = %+v", list.Items)
		}
		job = list.Items[0]
	}
	srv.Close()
	var saved ComicChapterWire
	if st := call(t, c, "GET", chPath, nil, &saved); st != http.StatusOK || len(saved.Pages) != 1 {
		t.Fatalf("saved chapter HTTP %d %+v", st, saved)
	}
	if resp, err := http.Get(saved.Pages[0].URL); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("saved picture = %v, %v", resp, err)
	}
	if st := call(t, c, "DELETE", "/api/v1/downloads/"+job.JobID, nil, nil); st != http.StatusOK {
		t.Fatalf("delete HTTP %d", st)
	}
	if resp, err := http.Get(saved.Pages[0].URL); err != nil || resp.StatusCode == http.StatusOK {
		t.Fatalf("a deleted picture still came without its site: %v, %v", resp, err)
	}

	// 6. Cleanly uninstall "comic" via DELETE /api/v1/plugins/comic.
	if st := call(t, c, "DELETE", "/api/v1/plugins/comic", nil, nil); st != http.StatusOK {
		t.Fatalf("DELETE /api/v1/plugins/comic status = %d", st)
	}
	modesResp.Modes = nil
	if st := call(t, c, "GET", "/api/v1/modes", nil, &modesResp); st != http.StatusOK {
		t.Fatalf("GET /api/v1/modes after uninstall status = %d", st)
	}
	if slices.ContainsFunc(modesResp.Modes, func(m ModeInfo) bool { return m.ID == "comic" }) {
		t.Fatalf("comic mode still present after uninstall: %+v", modesResp.Modes)
	}
}

func TestComicCoreNetworkRoutingWebAuthPromptsAndDynamicFeeds(t *testing.T) {
	t.Cleanup(func() { hub.UnregisterSource("comic") })

	comicZip, comicVer := bundleZip(t, "comic")

	// Tiny PNG for captcha prompt.
	tiny := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	tiny.SetNRGBA(0, 0, color.NRGBA{R: 50, G: 100, B: 150, A: 255})
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, tiny); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}

	proxyCustom := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("custom-proxy:" + r.Host))
	}))
	defer proxyCustom.Close()

	var srvURL string
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	defer srv.Close()
	srvURL = srv.URL

	mux.HandleFunc("/market/index.json", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"plugins":[
			{"id":"comic","name":"MyComic","label":"漫画","version":%q,"group":"read_listen","accentColor":"#F97316","capabilities":["home","catalog","detail","search","interact","comic","comic_sources"],"official":true,"downloadUrl":%q}
		]}`, comicVer, srvURL+"/market/comic.mdp")
	})
	mux.HandleFunc("/market/comic.mdp", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(comicZip)
	})
	mux.HandleFunc("/captcha.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngBuf.Bytes())
	})

	marketSources = []string{srvURL + "/market/index.json"}
	plugin.StandInOfficialMarket(t, srvURL+"/market/index.json")
	t.Cleanup(func() { marketSources = nil })

	c := startCore(t, Config{})
	if st := call(t, c, "POST", "/api/v1/plugins/market/comic/install", nil, nil); st != http.StatusOK {
		t.Fatalf("install comic plugin status = %d", st)
	}

	// Install 3 sources:
	// 1. broken_exp: fails explore page 1 (to verify fallthrough)
	// 2. main_src: multi-tab explore, dynamic showWhen/notShowWhen category, captcha login + select callback, checkStatus
	// 3. cf_only: no account block, SiteURL derived from baseUrl, second category source
	brokenScript := `
class BrokenExpSource extends ComicSource {
  name = "Broken Explore"
  key = "broken_exp"
  url = "https://raw.githubusercontent.com/venera-app/venera-configs/main/broken.js"
  baseUrl = "https://broken.example.com"
  explore = [{
    title: "FailTab",
    type: "multiPageComicList",
    load: async () => { throw new Error("upstream 503"); }
  }]
}
`
	mainScript := fmt.Sprintf(`
class MainAdaptSource extends ComicSource {
  name = "Main Source"
  key = "main_src"
  url = "https://raw.githubusercontent.com/venera-app/venera-configs/main/main.js"
  baseUrl = "https://www.baozimh.com"

  settings = {
    chooseMirror: {
      title: "选择镜像",
      type: "callback",
      callback: async () => {
        const idx = await UI.showSelectDialog("选择镜像线路", ["线路A", "线路B"], 0);
        UI.showDialog("镜像已切换", "index=" + idx);
      }
    }
  }

  explore = [
    {
      title: "热门榜单",
      type: "multiPageComicList",
      load: async (page) => ({
        comics: [new Comic({ id: "e0-" + page, title: "Tab0 Item " + page })],
        maxPage: 2
      })
    },
    {
      title: "最新上架",
      type: "multiPageComicList",
      load: async (page) => ({
        comics: [new Comic({ id: "e1-" + page, title: "Tab1 Item " + page })],
        maxPage: 1
      })
    }
  ]

  category = {
    title: "漫画分类",
    parts: [
      {
        name: "常用",
        type: "fixed",
        categories: ["全部", "排行榜"],
        categoryParams: ["p-all", "p-rank"],
        itemType: "category"
      },
      {
        name: "重复校验",
        type: "fixed",
        categories: ["全部", "热血"],
        categoryParams: ["p-dup", "p-hot"],
        itemType: "category"
      }
    ]
  }

  categoryComics = {
    optionList: [
      { label: "地区", options: ["-全部", "jp-日漫", "cn-国漫"], notShowWhen: ["排行榜"] },
      { label: "排序", options: ["-id-最新", "hot-热门"], default: "-id", notShowWhen: ["排行榜"] },
      { label: "周期", options: ["day-日榜", "month-月榜"], showWhen: ["排行榜"] }
    ],
    load: async (cat, param, options, page) => ({
      comics: [new Comic({ id: "cat-" + cat, title: cat + "|" + (param || "") + "|" + options.join(",") })],
      maxPage: 1
    })
  }

  account = {
    login: async (user, pwd) => {
      const cap = await Network.fetchBytes("GET", %q + "/captcha.png");
      const code = await UI.showInputDialog("输入图形验证码", (v) => {
        if (v !== "ABCD") return "验证码错误";
        return null;
      }, cap.bytes);
      if (!code) throw new Error("cancelled");
      UI.showMessage("登录成功:" + user + ":" + code);
    },
    loginWithWebview: {
      url: "https://www.baozimh.com/user/login",
      checkStatus: async () => {
        const cks = Network.getCookies("https://static-tw.baozimh.com/");
        const ok = cks.some((c) => c.name === "cf_clearance" && c.value === "ok_cf");
        if (ok) UI.showMessage("过盾验证通过");
        return ok;
      }
    }
  }
}
`, srvURL)

	cfOnlyScript := `
class CFOnlyCoreSource extends ComicSource {
  name = "CF Only"
  key = "cf_only"
  url = "https://cdn.jsdelivr.net/gh/venera-app/venera-configs/cf_only.js"
  domain = "mycomic.com"

  category = {
    title: "分类",
    parts: [{ name: "题材", type: "fixed", categories: ["恋爱"], categoryParams: ["love"], itemType: "category" }]
  }
  categoryComics = {
    load: async (cat, param) => ({
      comics: [new Comic({ id: "cf-1", title: "CF:" + cat + ":" + param })],
      maxPage: 1
    })
  }
}
`

	for _, sc := range []string{brokenScript, mainScript, cfOnlyScript} {
		var meta comic.SourceMeta
		if st := call(t, c, "POST", "/api/v1/modes/comic/comic/sources", map[string]any{
			"script":     sc,
			"allowLocal": true,
		}, &meta); st != http.StatusOK {
			t.Fatalf("install script failed: status=%d", st)
		}
	}

	// Verify SiteURL derived on GET /comic/sources.
	var srcWire ComicSourcesWire
	if st := call(t, c, "GET", "/api/v1/modes/comic/comic/sources", nil, &srcWire); st != http.StatusOK {
		t.Fatalf("GET /comic/sources status = %d", st)
	}
	byKey := map[string]comic.SourceMeta{}
	for _, s := range srcWire.Sources {
		byKey[s.Key] = s
	}
	if byKey["main_src"].SiteURL != "https://www.baozimh.com/user/login" {
		t.Fatalf("main_src SiteURL = %q", byKey["main_src"].SiteURL)
	}
	if byKey["cf_only"].SiteURL != "https://mycomic.com" {
		t.Fatalf("cf_only SiteURL = %q, want https://mycomic.com", byKey["cf_only"].SiteURL)
	}

	// 1. Per-source networkMode + proxyUrl via PUT /comic/sources/{key}.
	var updNet comic.SourceMeta
	if st := call(t, c, "PUT", "/api/v1/modes/comic/comic/sources/cf_only", map[string]any{
		"networkMode": "custom",
		"proxyUrl":    proxyCustom.URL,
	}, &updNet); st != http.StatusOK || updNet.NetworkMode != "custom" || updNet.ProxyURL != proxyCustom.URL {
		t.Fatalf("PUT custom networkMode failed: st=%d meta=%+v", st, updNet)
	}
	if st := call(t, c, "PUT", "/api/v1/modes/comic/comic/sources/cf_only", map[string]any{
		"networkMode": "custom",
		"proxyUrl":    "ftp://bad-proxy",
	}, nil); st != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid proxyUrl, got %d", st)
	}
	if st := call(t, c, "PUT", "/api/v1/modes/comic/comic/sources/cf_only", map[string]any{
		"networkMode": "direct",
	}, &updNet); st != http.StatusOK || updNet.NetworkMode != "direct" {
		t.Fatalf("PUT direct networkMode failed: st=%d meta=%+v", st, updNet)
	}

	// 2. WebView & cURL Cookie + UA injection via POST /comic/sources/{key}/auth.
	var cfAuthResp struct {
		OK       bool   `json:"ok"`
		SignedIn bool   `json:"signedIn"`
		Message  string `json:"message"`
	}
	if st := call(t, c, "POST", "/api/v1/modes/comic/comic/sources/cf_only/auth", map[string]any{
		"action":    "webview",
		"url":       "https://www.mycomic.com/",
		"cookie":    "cf_clearance=cf123",
		"userAgent": "Mozilla/5.0 WebView/1.0",
	}, &cfAuthResp); st != http.StatusOK || !cfAuthResp.OK {
		t.Fatalf("webview auth on account-less source failed: st=%d resp=%+v", st, cfAuthResp)
	}

	var mainWebResp struct {
		OK       bool   `json:"ok"`
		SignedIn bool   `json:"signedIn"`
		Message  string `json:"message"`
	}
	curlInput := "curl 'https://www.baozimh.com/' -H 'Cookie: cf_clearance=ok_cf' -H 'User-Agent: Mozilla/5.0 CurlUA/1.0'"
	if st := call(t, c, "POST", "/api/v1/modes/comic/comic/sources/main_src/auth", map[string]any{
		"action": "cookie",
		"cookie": curlInput,
	}, &mainWebResp); st != http.StatusOK || !mainWebResp.OK || !mainWebResp.SignedIn || mainWebResp.Message != "过盾验证通过" {
		t.Fatalf("cookie cURL auth failed: st=%d resp=%+v", st, mainWebResp)
	}

	// 3. Interactive prompts over HTTP: captcha input + validator retry + select dialog + 404 unknown prompt.
	if st := call(t, c, "POST", "/api/v1/modes/comic/comic/prompts/does-not-exist", comic.PromptReply{Value: "x"}, nil); st != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown prompt id, got %d", st)
	}

	pollPromptHTTP := func(wantKind string) comic.PromptRequest {
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			var pw ComicPromptsWire
			if st := call(t, c, "GET", "/api/v1/modes/comic/comic/prompts", nil, &pw); st == http.StatusOK {
				for _, p := range pw.Prompts {
					if p.Kind == wantKind {
						return p
					}
				}
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("timed out polling HTTP prompt kind=%s", wantKind)
		return comic.PromptRequest{}
	}

	type authOut struct {
		st   int
		body struct {
			OK       bool   `json:"ok"`
			SignedIn bool   `json:"signedIn"`
			Message  string `json:"message"`
		}
	}
	loginResCh := make(chan authOut, 1)
	go func() {
		var out authOut
		out.st = call(t, c, "POST", "/api/v1/modes/comic/comic/sources/main_src/auth", map[string]any{
			"action":   "login",
			"username": "bob",
			"password": "pw",
		}, &out.body)
		loginResCh <- out
	}()

	p1 := pollPromptHTTP("input")
	if !strings.HasPrefix(p1.ImageDataURL, "data:image/png;base64,") {
		t.Fatalf("HTTP captcha prompt ImageDataURL = %q", p1.ImageDataURL)
	}
	if st := call(t, c, "POST", "/api/v1/modes/comic/comic/prompts/"+p1.ID, comic.PromptReply{Value: "WRONG"}, nil); st != http.StatusOK {
		t.Fatalf("POST prompt p1 status = %d", st)
	}
	p2 := pollPromptHTTP("input")
	if p2.ID == p1.ID || p2.Message != "验证码错误" {
		t.Fatalf("expected retry prompt with 验证码错误, got %+v", p2)
	}
	if st := call(t, c, "POST", "/api/v1/modes/comic/comic/prompts/"+p2.ID, comic.PromptReply{Value: "ABCD"}, nil); st != http.StatusOK {
		t.Fatalf("POST prompt p2 status = %d", st)
	}
	lout := <-loginResCh
	if lout.st != http.StatusOK || !lout.body.OK || !lout.body.SignedIn || lout.body.Message != "登录成功:bob:ABCD" {
		t.Fatalf("login with captcha prompt failed: st=%d body=%+v", lout.st, lout.body)
	}

	// Callback with UI.showSelectDialog + UI.showDialog notice.
	cbDone := make(chan int, 1)
	go func() {
		cbDone <- call(t, c, "PUT", "/api/v1/modes/comic/comic/sources/main_src", map[string]any{
			"callbackKey": "chooseMirror",
		}, nil)
	}()
	ps := pollPromptHTTP("select")
	if len(ps.Options) != 2 || ps.Options[1] != "线路B" {
		t.Fatalf("select prompt options = %+v", ps)
	}
	if st := call(t, c, "POST", "/api/v1/modes/comic/comic/prompts/"+ps.ID, comic.PromptReply{Index: 1}, nil); st != http.StatusOK {
		t.Fatalf("POST select prompt status = %d", st)
	}
	if st := <-cbDone; st != http.StatusOK {
		t.Fatalf("PUT callbackKey status = %d", st)
	}
	var promptsAfter ComicPromptsWire
	if st := call(t, c, "GET", "/api/v1/modes/comic/comic/prompts", nil, &promptsAfter); st != http.StatusOK {
		t.Fatalf("GET /comic/prompts after callback status = %d", st)
	}
	if len(promptsAfter.Notices) == 0 || promptsAfter.Notices[len(promptsAfter.Notices)-1].Message != "index=1" {
		t.Fatalf("expected callback dialog notice index=1, got %+v", promptsAfter.Notices)
	}

	// 4. Explore multi-source fallback + source & tab filter groups + OOB tab clamp.
	var expPage FeedPage
	if st := call(t, c, "GET", "/api/v1/modes/comic/feed?channel=explore", nil, &expPage); st != http.StatusOK {
		t.Fatalf("GET explore feed status = %d", st)
	}
	if len(expPage.Items) != 1 || expPage.Items[0].Title != "Tab0 Item 1" {
		t.Fatalf("expected fallthrough from broken_exp to main_src Tab0, got %+v", expPage.Items)
	}
	filterKeys := func(gs []FilterGroup) []string {
		keys := make([]string, 0, len(gs))
		for _, g := range gs {
			keys = append(keys, g.Key)
		}
		return keys
	}
	if got := filterKeys(expPage.Filters); !slices.Equal(got, []string{"source", "tab"}) {
		t.Fatalf("explore filter keys = %v, want [source tab]", got)
	}

	var expTab1 FeedPage
	if st := call(t, c, "GET", "/api/v1/modes/comic/feed?channel=explore&filter="+url.QueryEscape("source=main_src&tab=1"), nil, &expTab1); st != http.StatusOK {
		t.Fatalf("GET explore tab 1 status = %d", st)
	}
	if len(expTab1.Items) != 1 || expTab1.Items[0].Title != "Tab1 Item 1" {
		t.Fatalf("explore tab 1 items = %+v", expTab1.Items)
	}

	var expOOB FeedPage
	if st := call(t, c, "GET", "/api/v1/modes/comic/feed?channel=explore&filter="+url.QueryEscape("source=main_src&tab=99"), nil, &expOOB); st != http.StatusOK {
		t.Fatalf("GET explore tab OOB status = %d", st)
	}
	if len(expOOB.Items) != 1 || expOOB.Items[0].Title != "Tab0 Item 1" {
		t.Fatalf("explore OOB tab fallback items = %+v", expOOB.Items)
	}

	// 5. Category dynamic filters (source + flattened deduplicated category + showWhen/notShowWhen optN + fallback).
	var catDefault FeedPage
	if st := call(t, c, "GET", "/api/v1/modes/comic/feed?channel=category", nil, &catDefault); st != http.StatusOK {
		t.Fatalf("GET category default status = %d", st)
	}
	// Default source = main_src, default category = "全部" (deduplicated -> 3 options: 全部, 排行榜, 热血),
	// visible filters = 地区 (opt0) + 排序 (opt1); 周期 (showWhen: ["排行榜"]) is hidden!
	if got := filterKeys(catDefault.Filters); !slices.Equal(got, []string{"source", "category", "opt0", "opt1"}) {
		t.Fatalf("category default filter keys = %v, want [source category opt0 opt1]", got)
	}
	if len(catDefault.Filters[1].Options) != 3 {
		t.Fatalf("expected 3 deduplicated categories, got %+v", catDefault.Filters[1].Options)
	}
	if len(catDefault.Items) != 1 || catDefault.Items[0].Title != "全部|p-all|,-id" {
		t.Fatalf("category default items = %+v, want 全部|p-all|,-id", catDefault.Items)
	}

	// Switch to "排行榜" -> notShowWhen hides 地区/排序, showWhen exposes 周期 as opt0!
	var catRank FeedPage
	if st := call(t, c, "GET", "/api/v1/modes/comic/feed?channel=category&filter="+url.QueryEscape("source=main_src&category=排行榜&opt0=month"), nil, &catRank); st != http.StatusOK {
		t.Fatalf("GET category 排行榜 status = %d", st)
	}
	if got := filterKeys(catRank.Filters); !slices.Equal(got, []string{"source", "category", "opt0"}) {
		t.Fatalf("category 排行榜 filter keys = %v, want [source category opt0]", got)
	}
	if catRank.Filters[2].Label != "周期" {
		t.Fatalf("expected 周期 filter for 排行榜, got %+v", catRank.Filters[2])
	}
	if len(catRank.Items) != 1 || catRank.Items[0].Title != "排行榜|p-rank|month" {
		t.Fatalf("category 排行榜 items = %+v", catRank.Items)
	}

	// Invalid category & invalid opt0 gracefully fall back to first category & default options.
	var catFallback FeedPage
	if st := call(t, c, "GET", "/api/v1/modes/comic/feed?channel=category&filter="+url.QueryEscape("source=main_src&category=不存在&opt0=bad&opt1=nope"), nil, &catFallback); st != http.StatusOK {
		t.Fatalf("GET category fallback status = %d", st)
	}
	if len(catFallback.Items) != 1 || catFallback.Items[0].Title != "全部|p-all|,-id" {
		t.Fatalf("category fallback items = %+v, want 全部|p-all|,-id", catFallback.Items)
	}
}
