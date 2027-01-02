package plugin

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

var kanjuTestSecret = strings.Repeat("1234", 16)

// kanjuSite stands for the site on all its domains: the plugin reaches it
// through a proxy, so its own allowedHosts decide where it may go.
type kanjuSite struct {
	mu     sync.Mutex
	secret string
	lines  map[string]http.HandlerFunc // what a domain does in place of the API
	routes map[string]http.HandlerFunc
	asked  []string // "METHOD host/path?query"
}

func (s *kanjuSite) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	host := r.URL.Host
	s.mu.Lock()
	s.asked = append(s.asked, r.Method+" "+host+r.URL.RequestURI())
	line, route, secret := s.lines[host], s.routes[r.URL.Path], s.secret
	s.mu.Unlock()
	if line != nil {
		line(w, r)
		return
	}
	if route == nil {
		switch r.URL.Path {
		case "/":
			_, _ = io.WriteString(w, `<script src="/assets/route-transport-test.js"></script>`)
			return
		case "/assets/route-transport-test.js":
			_, _ = io.WriteString(w, `const L="x-ai-movie-signature",l="`+secret+`";`)
			return
		}
	}
	if strings.HasPrefix(r.URL.Path, "/v1/") {
		w.Header().Set("Content-Type", "application/json")
		mac := hmac.New(sha256.New, []byte(secret))
		fmt.Fprintf(mac, "%s\n%s\n%s\n%s", r.Method, r.URL.RequestURI(), r.Header.Get("x-ai-movie-timestamp"), r.Header.Get("x-ai-movie-nonce"))
		if r.Header.Get("x-ai-movie-signature") != hex.EncodeToString(mac.Sum(nil)) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":{"message":"Invalid request signature.","code":"invalid_request_signature"}}`)
			return
		}
		if r.URL.Path == "/v1/sites/home-address" {
			_, _ = io.WriteString(w, `{"object":"home_address.assignment","enabled":false}`)
			return
		}
	}
	if route == nil {
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"code":"not_found","message":"没有这个内容"}`)
		return
	}
	route(w, r)
}

func (s *kanjuSite) requests(part string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, a := range s.asked {
		if strings.Contains(a, part) {
			out = append(out, a)
		}
	}
	return out
}

func (s *kanjuSite) setLine(host string, h http.HandlerFunc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lines[host] = h
}

func kanjuJSON(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, body) }
}

func openKanju(t *testing.T, routes map[string]http.HandlerFunc) (*kanjuSite, Instance) {
	t.Helper()
	site := &kanjuSite{secret: kanjuTestSecret, lines: map[string]http.HandlerFunc{}, routes: routes}
	proxy := httptest.NewServer(site)
	t.Cleanup(proxy.Close)
	b, ok := BuiltinBundle("kanju")
	if !ok {
		t.Fatal("kanju is not embedded")
	}
	inst, err := LoadBundle(b, RuntimeConfig{BaseURL: "http://kanju.ai", ProxyURL: proxy.URL, ProfileDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = inst.Close() })
	return site, inst
}

const kanjuCardJSON = `{"id":"av_meishun01","work_id":"aw_1","title":"美顺与长生","content_kind":"series","year":2026,"area":"中国大陆","genres":["剧情"],"poster_url":"https://img.example/1.webp","remarks":"更新至8集","availability":{"playable":true}}`

func TestKanjuHomeCatalogSearchAndVerify(t *testing.T) {
	t.Parallel()
	site, inst := openKanju(t, map[string]http.HandlerFunc{
		"/v1/feed/home": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("cursor") == "c2" && r.URL.Query().Get("mode") == "page" {
				_, _ = io.WriteString(w, `{"sections":[{"id":"movies","title":"电影热播","cards":[`+kanjuCardJSON+`]}],"meta":{}}`)
				return
			}
			_, _ = io.WriteString(w, `{"sections":[{"id":"hot","title":"大家都在看","cards":[`+kanjuCardJSON+`]},{"id":"empty","title":"空","cards":[]}],"next_cursor":"c2"}`)
		},
		"/v1/browse/catalog": kanjuJSON(`{"cards":[` + kanjuCardJSON + `],"pagination":{"has_more":true}}`),
		"/v1/suggest":        kanjuJSON(`{"suggestions":[{"type":"action","label":"找悬疑片"},{"type":"title","label":"庆余年 第2季","subtitle":"2024 · 剧集","target":{"variant_id":"av_qyn2"}}]}`),
	})
	ctx := context.Background()

	home, err := inst.HomeFeed(ctx, "")
	if err != nil || len(home.Sections) != 1 || !home.HasMore || home.NextCursor != "c2" {
		t.Fatalf("home = %+v, %v", home, err)
	}
	if c := home.Sections[0].Cards[0]; c.ID != "av_meishun01" || c.Title != "美顺与长生" || c.Remarks != "更新至8集" || !c.Playable {
		t.Fatalf("card = %+v", c)
	}
	if last, err := inst.HomeFeed(ctx, "c2"); err != nil || last.HasMore || last.Sections[0].Title != "电影热播" {
		t.Fatalf("last page = %+v, %v", last, err)
	}

	page, err := inst.BrowseCatalog(ctx, BrowseQuery{Kind: "series", Page: 2, Filters: map[string]string{"area": "韩国", "year": "2025", "sort": "trending"}})
	if err != nil || len(page.Cards) != 1 || page.Page != 2 || !page.HasMore {
		t.Fatalf("browse = %+v, %v", page, err)
	}
	if _, err := inst.BrowseCatalog(ctx, BrowseQuery{Query: "庆余年"}); err != nil {
		t.Fatal(err)
	}
	asked := site.requests("/v1/browse/catalog")
	for i, want := range [][]string{
		{"kind=series", "page=2", "area=%E9%9F%A9%E5%9B%BD", "year=2025", "sort=trending", "window=week"},
		{"q=%E5%BA%86%E4%BD%99%E5%B9%B4", "query_mode=fast_v3"},
	} {
		for _, param := range want {
			if !strings.Contains(asked[i], param) {
				t.Errorf("request %d lacks %s: %s", i, param, asked[i])
			}
		}
	}

	if got, err := inst.Suggest(ctx, "庆余"); err != nil || len(got) != 1 || got[0].Label != "庆余年 第2季" || got[0].VariantID != "av_qyn2" {
		t.Fatalf("suggest = %+v, %v", got, err)
	}
	if rep := Verify(ctx, inst, true); !rep.OK || len(rep.Warnings) != 0 {
		t.Fatalf("verify = %+v", rep)
	}
}

func TestKanjuCalendarHasTheWholeWeek(t *testing.T) {
	t.Parallel()
	names := []string{"", "周一", "周二", "周三", "周四", "周五", "周六", "周日"}
	_, inst := openKanju(t, map[string]http.HandlerFunc{
		"/v1/watch-calendar": func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			item := func(id string) string {
				poster := ""
				if strings.HasPrefix(id, "av_a") {
					poster = "https://img.example/series.webp"
				}
				return fmt.Sprintf(`{"id":%q,"variant_id":%q,"title":"剧","content_kind":"series","year":2026,"poster_url":%q,"latest_episode_label":"更新至第4集"}`, id, id, poster)
			}
			day := func(n int, groups string) string {
				return fmt.Sprintf(`{"date":"2026-12-%d","weekday":%d,"weekday_label":%q,"groups":{%s}}`, 27+min(n, 4), n, names[n], groups)
			}
			if q.Get("kind") == "all" {
				_, _ = io.WriteString(w, `{"days":[`+day(1, `"movie":{"preview":[`+item("m")+`]},"series":{"preview":[`+item("s")+`]}`)+`]}`)
				return
			}
			n, _ := strconv.Atoi(q.Get("weekday"))
			more, id := `"/v1/watch-calendar?kind=series&weekday=`+q.Get("weekday")+`&cursor=p2"`, "a"
			if q.Get("cursor") == "p2" {
				more, id = "null", "b"
			}
			_, _ = io.WriteString(w, `{"days":[`+day(n, `"series":{"total":2,"preview":[`+item(fmt.Sprintf("av_%s%d", id, n))+`],"more_url":`+more+`}`)+`]}`)
		},
	})

	days, err := inst.WatchCalendar(context.Background(), "series")
	if err != nil || len(days) != 7 {
		t.Fatalf("%d days, %v", len(days), err)
	}
	for i, d := range days {
		if d.Day != names[i+1] || len(d.Cards) != 2 || d.Cards[0].ID != fmt.Sprintf("av_a%d", i+1) || d.Cards[1].ID != fmt.Sprintf("av_b%d", i+1) {
			t.Errorf("day %d = %+v", i, d)
		}
	}
	if days[0].Cards[1].PosterURL != "https://img.example/series.webp" {
		t.Error("missing artwork for second cut")
	}
	if !strings.HasPrefix(days[0].Label, "周一 · 12月28日") || days[0].Cards[0].Remarks != "更新至第4集" {
		t.Errorf("monday = %+v", days[0])
	}

	top, err := inst.WatchCalendar(context.Background(), "all")
	if err != nil || len(top) != 1 || len(top[0].Cards) != 2 || top[0].Cards[0].ID != "s" {
		t.Fatalf("all kinds = %+v, %v", top, err)
	}
}

func TestKanjuDetailEpisodesAndShortDramas(t *testing.T) {
	t.Parallel()
	const total = 205
	_, inst := openKanju(t, map[string]http.HandlerFunc{
		"/v1/catalog/av_meishun01/detail": kanjuJSON(`{"id":"av_meishun01","title":"美顺与长生","content_kind":"series","description":"北大荒","current_episode_count":8,"total_episode_count":34,"episode_progress_text":"更新至8集",
			"variants":[{"variant_id":"v1","title":"第1季","season_label":"第1季"},{"variant_id":"v2","title":"第1季（粤语）","season_label":"第1季"},{"variant_id":"v3","title":"剧名 第2季","season_label":"第2季"}]}`),
		"/v1/catalog/av_meishun01/episodes": func(w http.ResponseWriter, r *http.Request) {
			from, _ := strconv.Atoi(r.URL.Query().Get("offset"))
			limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
			var eps []map[string]any
			for n := from + 1; n <= min(from+min(limit, 200), total); n++ {
				eps = append(eps, map[string]any{"id": fmt.Sprint("ep", n), "number": n, "title": fmt.Sprintf("第%d集", n), "token": fmt.Sprint("tok", n)})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"episodes": eps, "episode_pagination": map[string]any{"total_count": total, "has_more": from+len(eps) < total}})
		},
		"/v1/catalog/av_film/episodes": kanjuJSON(`{"episodes":[{"id":"f","title":"高清","token":"tf"}],"episode_pagination":{"total_count":1,"has_more":false}}`),
		"/v1/short-drama/feed": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("sort") != "hot" {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"code":"short_drama_sort_invalid","message":"不支持的短剧排序"}`)
				return
			}
			_, _ = io.WriteString(w, `{"items":[{"id":"av_sd","title":"短剧","content_kind":"short_drama","playback_entry":{"episode_id":"e1","token":"t1","episode_number":1}}],"next_cursor":"n2"}`)
		},
	})
	ctx := context.Background()

	d, err := inst.Detail(ctx, "av_meishun01")
	if err != nil || d.Card.Title != "美顺与长生" || d.Description != "北大荒" || d.CurrentEpisodeCount != 8 || d.TotalEpisodeCount != 34 {
		t.Fatalf("detail = %+v, %v", d, err)
	}
	var seasons []string
	for _, v := range d.Variants {
		seasons = append(seasons, v.Season)
	}
	if !slices.Equal(seasons, []string{"第1季", "第1季（粤语）", "第2季"}) {
		t.Errorf("seasons = %q", seasons)
	}
	all, err := inst.AllEpisodes(ctx, "av_meishun01")
	if err != nil || len(all) != total || all[total-1].Number != total || all[total-1].Token != "tok205" {
		t.Fatalf("%d episodes, %v", len(all), err)
	}
	if film, err := inst.AllEpisodes(ctx, "av_film"); err != nil || len(film) != 1 || film[0].Number != 1 {
		t.Fatalf("film = %+v, %v", film, err)
	}
	if short, err := inst.ShortDramaFeed(ctx, "hot", "", 6); err != nil || len(short.Items) != 1 || short.Items[0].Entry.Token != "t1" || !short.HasMore {
		t.Fatalf("short dramas = %+v, %v", short, err)
	}
	if _, err := inst.ShortDramaFeed(ctx, "trending", "", 6); err == nil || !strings.Contains(err.Error(), "不支持的短剧排序") {
		t.Fatalf("the site's own message is lost: %v", err)
	}
}

func TestKanjuPlaysAnotherLineWhenOneFails(t *testing.T) {
	t.Parallel()
	reply := func(w http.ResponseWriter, status int, body string) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
	site, inst := openKanju(t, map[string]http.HandlerFunc{
		"/v1/playback/resolve/tok": kanjuJSON(`{"current_episode":{"id":"ep1","token":"tok","display_name":"第1集","episode_number":1,"next_episode_token":"tok2"},"line_options":[
			{"id":"l3","provider_id":"hongniu","label":"红牛资源","url":"https://cdn.example/a/index.m3u8","url_kind":"m3u8","preference_weight":920},
			{"id":"l1","provider_id":"broken","label":"1080P-官方S","url":"resolve://t-broken","url_kind":"resolve_ticket","resolve_required":true,"preference_weight":999},
			{"id":"l2","provider_id":"good","label":"1080P-官方Z","url":"resolve://t-good","url_kind":"resolve_ticket","resolve_required":true,"preference_weight":998}]}`),
		"/v1/playback/resolve/member": kanjuJSON(`{"current_episode":{"id":"ep9"},"line_options":[
			{"id":"m1","provider_id":"o1","label":"官方1","url":"resolve://t-member","resolve_required":true,"preference_weight":999},
			{"id":"m2","provider_id":"o2","label":"官方2","url":"resolve://t-member","resolve_required":true,"preference_weight":998},
			{"id":"bad","provider_id":"bad","url":"file:///missing","preference_weight":930},
			{"id":"m3","provider_id":"hongniu","label":"红牛资源","url":"https://cdn.example/b/index.m3u8","preference_weight":920}]}`),
		"/v1/playback/resolve-line": func(w http.ResponseWriter, r *http.Request) {
			var in struct{ Ticket string }
			_ = json.NewDecoder(r.Body).Decode(&in)
			switch in.Ticket {
			case "t-good":
				reply(w, 201, `{"line":{"id":"l2","provider_id":"good","label":"1080P-官方Z","url":"https://cdn.example/v.mp4?sign=1","url_kind":"mp4"}}`)
			case "t-member":
				reply(w, 401, `{"statusCode":401,"code":"playback_user_session_required","message":"该内容需要登录后播放"}`)
			default:
				reply(w, 404, `{"code":"gone","message":"播放资源暂时不可用"}`)
			}
		},
	})
	ctx := context.Background()

	for _, tt := range []struct{ token, preferred, url, provider string }{
		{"tok", "", "https://cdn.example/v.mp4?sign=1", "good"},
		{"tok", "hongniu", "https://cdn.example/a/index.m3u8", "hongniu"},
		{"tok", "红牛资源", "https://cdn.example/a/index.m3u8", "hongniu"},
		{"tok", "direct", "https://cdn.example/a/index.m3u8", "hongniu"},
		{"tok", "no-such-line", "https://cdn.example/v.mp4?sign=1", "good"},
		{"member", "", "https://cdn.example/b/index.m3u8", "hongniu"},
	} {
		st, err := inst.ResolvePlayable(ctx, tt.token, tt.preferred)
		if err != nil || st.StreamURL != tt.url || st.ProviderID != tt.provider || !st.SniffContainerMagic {
			t.Errorf("%s by %q = %+v, %v", tt.token, tt.preferred, st, err)
		}
	}
	if st, _ := inst.ResolvePlayable(ctx, "tok", ""); st.URLKind != "mp4" || len(st.Lines) != 3 || st.NextEpisodeToken != "tok2" {
		t.Errorf("stream = %+v", st)
	}

	before := len(site.requests("resolve-line"))
	if _, err := inst.ResolvePlayable(ctx, "member", ""); err != nil {
		t.Fatal(err)
	}
	if n := len(site.requests("resolve-line")) - before; n != 1 {
		t.Errorf("asked for %d members' lines, want 1: all of them need the account", n)
	}
	if line, err := inst.ResolveLine(ctx, "t-good"); err != nil || line.URLKind != "mp4" || line.ResolveRequired {
		t.Errorf("line = %+v, %v", line, err)
	}
	if _, err := inst.ResolveLine(ctx, "t-member"); err == nil || !strings.Contains(err.Error(), "登录") {
		t.Errorf("member line error = %v", err)
	}
}

// #1949: signed out, every official line answered 401, so whichever was picked
// the ad-ridden direct one played. The site gives its own visitors a session first.
func TestKanjuPlaysThePickedOfficialLineAsAVisitor(t *testing.T) {
	t.Parallel()
	site, inst := openKanju(t, map[string]http.HandlerFunc{
		"/v1/playback/resolve/tok": kanjuJSON(`{"current_episode":{"id":"ep1","token":"tok"},"line_options":[
			{"id":"l1","provider_id":"official-v","label":"1080P-官方V","url":"resolve://t-v","resolve_required":true,"preference_weight":999},
			{"id":"l2","provider_id":"bytevod-lv2","label":"1080P-官方Z","url":"resolve://t-z","resolve_required":true,"preference_weight":998},
			{"id":"l3","provider_id":"hongniu","label":"红牛资源","url":"https://cdn.example/a/index.m3u8","preference_weight":920}]}`),
		"/v1/users/anonymous": func(w http.ResponseWriter, r *http.Request) {
			var in struct {
				ID string `json:"anonymous_id"`
			}
			if json.NewDecoder(r.Body).Decode(&in) != nil || in.ID == "" {
				t.Error("a visitor needs an anonymous_id")
			}
			http.SetCookie(w, &http.Cookie{Name: "ai_movie_session", Value: "visitor", Path: "/"})
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"object":"user.session"}`)
		},
		"/v1/playback/resolve-line": func(w http.ResponseWriter, r *http.Request) {
			if ck, err := r.Cookie("ai_movie_session"); err != nil || ck.Value != "visitor" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = io.WriteString(w, `{"statusCode":401,"code":"playback_user_session_required","state":"login_required","message":"该内容需要登录后播放"}`)
				return
			}
			var in struct{ Ticket string }
			_ = json.NewDecoder(r.Body).Decode(&in)
			fmt.Fprintf(w, `{"line":{"url":"https://cdn.example/%s.mp4","url_kind":"mp4"}}`, in.Ticket)
		},
	})
	for _, tt := range []struct{ preferred, url, provider string }{
		{"bytevod-lv2", "https://cdn.example/t-z.mp4", "bytevod-lv2"},
		{"official-v", "https://cdn.example/t-v.mp4", "official-v"},
	} {
		st, err := inst.ResolvePlayable(context.Background(), "tok", tt.preferred)
		if err != nil || st.StreamURL != tt.url || st.ProviderID != tt.provider {
			t.Errorf("picked %s: %s %s plays, %v", tt.preferred, st.ProviderID, st.StreamURL, err)
		}
	}
	if n := len(site.requests("/v1/users/anonymous")); n != 1 {
		t.Errorf("asked for %d sessions, want one kept for later lines", n)
	}
}

func TestKanjuFollowsTheSiteToAnotherDomain(t *testing.T) {
	t.Parallel()
	newInst := func(t *testing.T) (*kanjuSite, func() error) {
		site, inst := openKanju(t, map[string]http.HandlerFunc{"/v1/suggest": kanjuJSON(`{"suggestions":[]}`)})
		return site, func() error { _, err := inst.Suggest(context.Background(), "x"); return err }
	}
	blocked := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, "<html>blocked</html>")
	}
	lastHost := func(site *kanjuSite) string {
		asked := site.requests("/v1/suggest")
		host, _, _ := strings.Cut(strings.TrimPrefix(asked[len(asked)-1], "GET "), "/")
		return host
	}

	t.Run("redirect", func(t *testing.T) {
		site, ask := newInst(t)
		site.setLine("kanju.ai", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "http://kanju43.com"+r.URL.RequestURI(), http.StatusFound)
		})
		for range 2 {
			if err := ask(); err != nil {
				t.Fatal(err)
			}
		}
		if n := len(site.requests("GET kanju.ai/v1/suggest")); n != 1 || lastHost(site) != "kanju43.com" {
			t.Fatalf("the API used the original entry %d times, want once: %q", n, site.asked)
		}
	})
	t.Run("blocked", func(t *testing.T) {
		site, ask := newInst(t)
		for _, h := range []string{"kanju.ai", "kanju43.com", "kanju1.com", "kanju42.com", "kanju45.com", "kanju50.com", "kanju90.com"} {
			site.setLine(h, blocked)
		}
		if err := ask(); err != nil || lastHost(site) != "kanju93.com" {
			t.Fatalf("host %s, %v", lastHost(site), err)
		}
		// Later that line goes, and the entry is back.
		site.setLine("kanju93.com", blocked)
		site.setLine("kanju.ai", nil)
		if err := ask(); err != nil || lastHost(site) != "kanju.ai" {
			t.Fatalf("host %s, %v", lastHost(site), err)
		}
	})
	t.Run("stranger", func(t *testing.T) {
		site, ask := newInst(t)
		site.setLine("kanju.ai", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "http://kanju7.com"+r.URL.RequestURI(), http.StatusFound)
		})
		if err := ask(); err != nil {
			t.Fatal(err)
		}
		if got := site.requests("kanju7.com"); len(got) != 0 {
			t.Fatalf("followed the site to a domain that is not its own: %q", got)
		}
	})
	t.Run("all down", func(t *testing.T) {
		site, ask := newInst(t)
		for _, h := range []string{"kanju.ai", "kanju43.com", "kanju93.com", "kanju1.com", "kanju42.com", "kanju45.com", "kanju50.com", "kanju90.com"} {
			site.setLine(h, blocked)
		}
		if err := ask(); err == nil || !strings.Contains(err.Error(), "备用线路都连不上") {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestKanjuReadsANewSigningKeyFromTheSite(t *testing.T) {
	t.Parallel()
	secret := kanjuTestSecret
	site, inst := openKanju(t, map[string]http.HandlerFunc{
		"/v1/suggest":                  kanjuJSON(`{"suggestions":[]}`),
		"/":                            kanjuJSON(`<script src="https://static.example/assets/main-1.js"></script><link href="https://static.example/assets/route-transport-2.js">`),
		"/assets/route-transport-2.js": kanjuJSON(`const L="x-ai-movie-signature",l="` + secret + `".trim();`),
	})
	if _, err := inst.Suggest(context.Background(), "x"); err != nil {
		t.Fatal(err)
	}
	site.mu.Lock()
	site.secret = strings.Repeat("ab12", 16)
	site.routes["/assets/route-transport-2.js"] = kanjuJSON(`const L="x-ai-movie-signature",l="` + site.secret + `";`)
	site.mu.Unlock()
	for range 2 {
		if _, err := inst.Suggest(context.Background(), "x"); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(site.requests("/v1/suggest")); n != 4 {
		t.Fatalf("%d requests, want 4 including one retry after rotation", n)
	}
}

func TestKanjuDanmaku(t *testing.T) {
	t.Parallel()
	_, inst := openKanju(t, map[string]http.HandlerFunc{
		"/v1/danmuku/episodes/ep1/source": kanjuJSON(`{"status":"ready","manifestUrl":"http://lf5.wikjdd.cn/d/manifests/1.json"}`),
		"/v1/danmuku/episodes/ep2/source": kanjuJSON(`{"status":"missing"}`),
		"/d/manifests/1.json":             kanjuJSON(`{"segments":[{"url":"../segments/0.json","count":2},{"url":"../segments/gone.json","count":1},{"url":"../segments/1.json","count":1}]}`),
		"/d/segments/0.json":              kanjuJSON(`{"items":[[12000,1,16766720,25,"开头","dmc_1"],[13000,5,255,25,"顶部","dmc_2"],[1,1,1,25," ","dmc_3"]]}`),
		"/d/segments/1.json":              kanjuJSON(`{"items":[[300500,4,16777215,25,"第二段","dmc_4"]]}`),
	})
	got, err := inst.Danmaku(context.Background(), DanmakuRequest{EpisodeID: "ep1"})
	if err != nil {
		t.Fatal(err)
	}
	slices.SortFunc(got, func(a, b DanmakuItem) int { return int(a.TimeMs - b.TimeMs) })
	want := []DanmakuItem{{TimeMs: 12000, Text: "开头", Color: 16766720, Mode: 1}, {TimeMs: 13000, Text: "顶部", Color: 255, Mode: 5}, {TimeMs: 300500, Text: "第二段", Color: 16777215, Mode: 4}}
	if !slices.Equal(got, want) {
		t.Fatalf("danmaku = %+v", got)
	}
	if none, err := inst.Danmaku(context.Background(), DanmakuRequest{EpisodeID: "ep2"}); err != nil || len(none) != 0 {
		t.Fatalf("missing danmaku = %+v, %v", none, err)
	}
}

func TestKanjuAccountAndProgress(t *testing.T) {
	ctx := context.Background()
	site, inst := openKanju(t, map[string]http.HandlerFunc{
		"/v1/users/me": func(w http.ResponseWriter, r *http.Request) {
			if ck, err := r.Cookie("ai_movie_session"); err == nil && ck.Value == "member" {
				fmt.Fprint(w, `{"authenticated":true,"id":"u1","display_name":"影迷"}`)
				return
			}
			fmt.Fprint(w, `{"authenticated":false}`)
		},
		"/v1/users/me/quota":       kanjuJSON(`{"used_tokens":20,"limit_tokens":100}`),
		"/v1/users/me/history":     kanjuJSON(`{"items":[{"episode_id":"other","position_seconds":90},{"episode_id":"ep1","position_seconds":42}]}`),
		"/v1/playback/resolve/tok": kanjuJSON(`{"current_episode":{"id":"ep1","token":"tok"},"line_options":[{"url":"https://cdn.example/1.mp4"}]}`),
		"/v1/users/me/library/sync": func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				Ops []struct {
					ID      string `json:"op_id"`
					Type    string
					Payload map[string]any
				}
			}
			if json.NewDecoder(r.Body).Decode(&body) != nil || len(body.Ops) != 1 {
				t.Error("missing operation")
				return
			}
			op := body.Ops[0]
			if op.ID == "" || op.Type != "history_upsert" || op.Payload["variant_id"] != "av_1" || op.Payload["episode_id"] != "ep1" || op.Payload["position_seconds"] != float64(51) {
				t.Error("wrong episode checkpoint")
			}
			fmt.Fprintf(w, `{"accepted_op_ids":[%q]}`, op.ID)
		},
	})
	for _, value := range []string{"guest", "member"} {
		if err := inst.ImportCookie("ai_movie_session=" + value); err != nil {
			t.Fatal(err)
		}
		info, err := inst.AuthStatus(ctx)
		if err != nil || info.SignedIn != (value == "member") || info.SignedIn && (info.Nickname != "影迷" || info.QuotaUsed != 20 || info.QuotaMax != 100) {
			t.Fatalf("account %+v %v", info, err)
		}
	}
	st, err := inst.ResolvePlayable(ctx, "tok", "")
	if err != nil || st.ResumePositionSec != 42 {
		t.Fatalf("resume %v %v", st.ResumePositionSec, err)
	}
	ev := PlayProgressEvent{Event: PlayEventStop, WorkID: "av_1", EpisodeID: "ep1", EpisodeToken: "tok", PositionSec: 51.5, PlaySessionID: st.PlaySessionID}
	rep := inst.(PlayProgressReporter)
	if err := rep.ReportPlayProgress(ctx, ev); err != nil {
		t.Fatal(err)
	}
	if err := inst.Logout(ctx); err != nil {
		t.Fatal(err)
	}
	if err := rep.ReportPlayProgress(ctx, ev); err != nil || len(site.requests("/library/sync")) != 1 {
		t.Fatal("progress must only sync while signed in", err)
	}
}

// The items are as the site's own page parses them: the episode's token is in
// resume alone.
func TestKanjuWatchHistory(t *testing.T) {
	site, inst := openKanju(t, map[string]http.HandlerFunc{
		"/v1/users/me/history": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("cursor") == "" {
				fmt.Fprint(w, `{"object":"user.watch_history.list","items":[{"id":"wh_1","variant_id":"av_fire","title":"火场追凶","poster_url":"https://img.example/f.webp","content_kind":"series","episode_id":"ep8","episode_label":"第8集","episode_number":8,"position_seconds":106,"duration_seconds":2650,"progress":4,"card":{"genres":[]},"resume":{"episode_token":"tok8","genres":[]},"categories":{},"watched_at":"2026-12-31T16:00:00.000Z","updated_at":"2026-12-31T16:00:05.000Z"}],"meta":{"limit":100,"returned_count":1,"next_cursor":"c2"}}`)
				return
			}
			fmt.Fprint(w, `{"items":[{"id":"wh_2","variant_id":"av_mom","title":"妈妈又要嫁","content_kind":"movie","episode_label":"正片","position_seconds":198,"progress":4,"card":{"poster_url":"https://img.example/m.webp"},"resume":{},"watched_at":"2026-12-30T16:00:00Z","updated_at":"2026-12-30T16:00:00Z"}],"meta":{}}`)
		},
		"/v1/playback/resolve/tok8": kanjuJSON(`{"current_episode":{"token":"tok8"},"line_options":[{"url":"https://cdn.example/8.mp4"}]}`),
		"/v1/users/me":              kanjuJSON(`{"authenticated":true,"id":"u1"}`),
		"/v1/users/me/quota":        kanjuJSON(`{}`),
	})
	got, err := inst.(WatchHistoryLister).WatchHistory(context.Background())
	if err != nil || len(got) != 2 || len(site.requests("/users/me/history")) != 2 {
		t.Fatalf("history %+v %v", got, err)
	}
	want := time.Date(2026, 12, 31, 16, 0, 0, 0, time.UTC).UnixMilli()
	if r := got[0]; r.Card.ID != "av_fire" || r.Card.Title != "火场追凶" || r.Card.PosterURL != "https://img.example/f.webp" || r.EpisodeID != "ep8" ||
		r.EpisodeToken != "tok8" || r.EpisodeNum != 8 || r.EpisodeTitle != "第8集" || r.PositionSec != 106 || r.DurationSec != 2650 || r.WatchedAt != want {
		t.Fatalf("record %+v", r)
	}
	if r := got[1]; r.Card.ContentKind != "movie" || r.Card.PosterURL != "https://img.example/m.webp" || r.EpisodeTitle != "正片" {
		t.Fatalf("film %+v", r)
	}

	// An episode without an ID resumes by that token.
	if err := inst.ImportCookie("ai_movie_session=member"); err != nil {
		t.Fatal(err)
	}
	if _, err := inst.AuthStatus(context.Background()); err != nil {
		t.Fatal(err)
	}
	if st, err := inst.ResolvePlayable(context.Background(), "tok8", ""); err != nil || st.ResumePositionSec != 106 {
		t.Fatalf("resume %v %v", st.ResumePositionSec, err)
	}
}

func TestKanjuOpensItsLinks(t *testing.T) {
	t.Parallel()
	m, _, ok := embeddedSeedPlugin("kanju", "")
	if !ok {
		t.Fatal("kanju is not embedded")
	}
	const id = "av_eXSDNmTjzQkYYw113cactQJ870_Tw3HUA8dJsaSvkGRE"
	for text, want := range map[string]string{
		"https://kanju.ai/player/" + id:                              id,
		"https://kanju43.com/player/" + id + "?episode=av_token0001": id,
		"看这个 https://www.kanju93.com/short-drama/" + id:              id,
		"https://www.dongpian.ai/player/" + id:                       "",
		"https://kanju7.com/player/" + id:                            "", // someone else's site
		id:                                                           "", // 懂片帝's IDs look the same
	} {
		if got, _, _, _ := m.MatchOpen(text); got != want {
			t.Errorf("MatchOpen(%q) = %q, want %q", text, got, want)
		}
	}
	if !slices.ContainsFunc(SeedMarketItems(), func(it MarketItem) bool {
		return it.ID == "kanju" && it.Version == m.Version && it.Official && len(it.IconPNG) > 0 && slices.Contains(it.Capabilities, CapCalendar)
	}) {
		t.Error("the market does not offer kanju")
	}
}
