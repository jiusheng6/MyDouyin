package app

import (
	"encoding/json"
	"strings"
	"testing"

	"douyin/internal/plugin"
)

// builtinManifest is the manifest.json shipped for the built-in plugin id.
func builtinManifest(id string) plugin.Manifest {
	b, _ := plugin.BuiltinBundle(id)
	var m plugin.Manifest
	if err := json.Unmarshal(b.ManifestJSON, &m); err != nil {
		panic(id + ": " + err.Error())
	}
	return m
}

func TestPluginDeclarativeUIThirdPartyPixelfedChannelsAndCardSlots(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	const (
		feedSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><circle cx="12" cy="12" r="8"/></svg>`
		gridSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><rect x="4" y="4" width="16" height="16" rx="3"/></svg>`
	)

	manifestJSON := []byte(`{
		"id": "pixelfed",
		"version": "1.0.0",
		"name": "Pixelfed",
		"label": "Pixelfed",
		"group": "video_community",
		"accentColor": "#06B6D4",
		"layout": "waterfall",
		"entry": "plugin.ts",
		"capabilities": ["home", "catalog", "detail"],
		"channels": [
			{
				"id": "feed",
				"title": "动态流",
				"kind": "grid",
				"icon": "icons/feed.svg",
				"view": "stream",
				"viewOptions": {"cardStyle": "social"},
				"filters": [
					{
						"key": "scope",
						"label": "范围",
						"options": [
							{"value": "following", "label": "关注流"},
							{"value": "local", "label": "本站"}
						]
					}
				]
			},
			{
				"id": "discover",
				"title": "发现墙",
				"kind": "grid",
				"icon": "icons/grid.svg",
				"view": "masonry",
				"viewOptions": {
					"cardStyle": "social",
					"minColWidth": 240,
					"maxCols": 4,
					"minAspect": 0.65,
					"maxAspect": 1.4,
					"defaultAspect": 0.8
				}
			},
			{
				"id": "account",
				"title": "创作者主页",
				"kind": "grid",
				"view": "profile",
				"filters": [
					{
						"key": "tab",
						"label": "栏目",
						"options": [
							{"value": "posts", "label": "作品"},
							{"value": "saved", "label": "精选"}
						]
					}
				]
			}
		]
	}`)

	scriptTS := []byte(`
export async function channels() {
	return [
		{
			id: "feed",
			title: "动态流",
			kind: "grid",
			icon: "icons/feed.svg",
			view: "stream",
			viewOptions: { cardStyle: "social" },
			filters: [
				{
					key: "scope",
					label: "范围",
					options: [
						{ value: "following", label: "关注流" },
						{ value: "local", label: "本站" }
					]
				}
			]
		},
		{
			id: "discover",
			title: "发现墙",
			kind: "grid",
			icon: "icons/grid.svg",
			view: "masonry",
			viewOptions: {
				cardStyle: "social",
				minColWidth: 240,
				maxCols: 4,
				minAspect: 0.65,
				maxAspect: 1.4,
				defaultAspect: 0.8
			}
		},
		{
			id: "account",
			title: "创作者主页",
			kind: "grid",
			view: "profile",
			filters: [
				{
					key: "tab",
					label: "栏目",
					options: [
						{ value: "posts", label: "作品" },
						{ value: "saved", label: "精选" }
					]
				}
			]
		}
	];
}

export async function userProfile(userId: string) {
	return {
		id: userId || "alice",
		name: "Alice Photographer",
		red_id: "alice",
		desc: "Street photographer in Berlin",
		posts: 18,
		fans: 320,
		follows: 45
	};
}

export async function browseCatalog(q: any) {
	if (q.kind === "feed") {
		return {
			page: 1,
			has_more: false,
			cards: [
				{
					id: "pf:stream1",
					title: "StreamFirst",
					description: "Morning fog over Spree",
					content_kind: "gallery",
					poster_aspect: 1.0,
					badges: [{ text: "3图", icon: "images", position: "top_right" }],
					author_view: { handle: "alice", ring_colors: ["#06B6D4", "#3B82F6"], verified_kind: "blue" },
					meta_items: ["刚刚", "柏林"],
					actions: [
						{ id: "like", label: "赞", count: 42, active: true, active_color: "#FF3040" },
						{ id: "comment", label: "评论", count: 7 }
					]
				},
				{
					id: "pf:stream2",
					title: "StreamSecond",
					description: "Evening tram lights",
					content_kind: "gallery",
					poster_aspect: 1.0,
					author_view: { handle: "bob", ring_colors: ["#22C55E", "#10B981"] },
					meta_items: ["5分钟前", "慕尼黑"]
				}
			]
		};
	}
	if (q.kind === "discover") {
		return {
			page: 1,
			has_more: false,
			cards: [
				{
					id: "pf:tall",
					title: "MasonryTall",
					description: "Vertical alley in Kreuzberg",
					content_kind: "gallery",
					poster_aspect: 0.7,
					badges: [{ text: "3图", icon: "images", position: "top_right" }],
					author_view: { handle: "alice", ring_colors: ["#06B6D4", "#3B82F6"], verified_kind: "blue" },
					meta_items: ["刚刚", "柏林"]
				},
				{
					id: "pf:wide",
					title: "MasonryWide",
					description: "Wide sunset panorama",
					content_kind: "gallery",
					poster_aspect: 1.35,
					author_view: { handle: "clara", ring_colors: ["#F59E0B", "#EF4444"] },
					meta_items: ["1小时前", "汉堡"]
				}
			]
		};
	}
	return {
		page: 1,
		has_more: false,
		cards: [
			{
				id: "pf:me1",
				title: "ProfileShot",
				description: "Portfolio highlight frame",
				content_kind: "gallery",
				poster_aspect: 0.8,
				badges: [{ text: "精选", icon: "pin", position: "top_left", color: "#0F172A" }],
				author_view: { handle: "alice", ring_colors: ["#06B6D4", "#3B82F6"] },
				meta_items: ["昨天", "柏林"]
			}
		]
	};
}
`)

	env := newPluginTestEnv(t)
	a, tt := env.a, env.tt
	t.Cleanup(a.pluginsClose)
	tt.SetSize(1440, 960)

	reg := a.ensurePluginRegistry()
	if _, err := reg.Install(plugin.Bundle{
		ID:           "pixelfed",
		ManifestJSON: manifestJSON,
		Files: map[string][]byte{
			"plugin.ts":      scriptTS,
			"icons/feed.svg": []byte(feedSVG),
			"icons/grid.svg": []byte(gridSVG),
		},
	}); err != nil {
		t.Fatalf("Install(pixelfed): %v", err)
	}
	inst, err := reg.Open("pixelfed")
	if err != nil {
		t.Fatalf("Open(pixelfed): %v", err)
	}
	m := inst.Manifest()
	internPluginManifest(m)

	a.switchMode(pluginMode("pixelfed"))
	p := a.activePlugin()
	if p == nil || p.id != "pixelfed" {
		t.Fatalf("activePlugin = %+v, want pixelfed", p)
	}
	if p.socialStyle() {
		t.Fatal("pixelfed has no social_home channel, its pages must not take the social style")
	}

	env.wait(t, "pixelfed stream channel loaded", func() bool {
		return tt.HasText("Morning fog over Spree") && tt.HasText("Evening tram lights")
	})

	// 1. Custom SVG icons resolved from Manifest.Icons (not fallback icons).
	feedIcon := pluginWaterfallChannelIcon(p, "feed")
	gridIcon := pluginWaterfallChannelIcon(p, "discover")
	if feedIcon == nil || feedIcon == iconGrid || feedIcon == iconInsHome || feedIcon == iconCompass {
		t.Fatalf("feed channel did not resolve custom SVG icon: %p", feedIcon)
	}
	if gridIcon == nil || gridIcon == iconGrid || gridIcon == feedIcon {
		t.Fatalf("discover channel did not resolve distinct custom SVG icon: %p", gridIcon)
	}

	// 2. Stream channel: tabs, badges, author_view handle, meta_items, custom actions, and single-column stacking.
	for _, want := range []string{"动态流", "发现墙", "创作者主页", "关注流", "本站", "alice", "3图", "刚刚 · 柏林", "42", "7"} {
		if !tt.HasText(want) {
			t.Fatalf("stream view missing %q; texts=%q", want, tt.Texts())
		}
	}
	firstRect, ok1 := tt.Find("StreamFirst")
	secondRect, ok2 := tt.Find("StreamSecond")
	if !ok1 || !ok2 {
		t.Fatalf("stream cards not found: ok1=%v ok2=%v", ok1, ok2)
	}
	if firstRect.X != secondRect.X || secondRect.Y <= firstRect.Y+firstRect.H {
		t.Fatalf("stream view must stack cards vertically in a single column: first=%+v second=%+v", firstRect, secondRect)
	}

	// 3. Masonry channel: side-by-side columns preserving declared aspect bounds, badge, and meta_items.
	if err := tt.Click("发现墙"); err != nil {
		t.Fatalf("click 发现墙: %v; texts=%q", err, tt.Texts())
	}
	env.wait(t, "pixelfed masonry channel loaded", func() bool {
		return tt.HasText("Vertical alley in Kreuzberg") && tt.HasText("Wide sunset panorama")
	})
	for _, want := range []string{"alice", "3图", "刚刚 · 柏林"} {
		if !tt.HasText(want) {
			t.Fatalf("masonry view missing %q; texts=%q", want, tt.Texts())
		}
	}
	tallRect, okTall := tt.Find("MasonryTall")
	wideRect, okWide := tt.Find("MasonryWide")
	if !okTall || !okWide {
		t.Fatalf("masonry cards not found: tall=%v wide=%v", okTall, okWide)
	}
	if tallRect.W != wideRect.W || tallRect.H <= wideRect.H+tallRect.W*0.35 {
		t.Fatalf("masonry did not honor aspect ratios: tall=%+v wide=%+v", tallRect, wideRect)
	}
	if !(tallRect.X+tallRect.W <= wideRect.X || wideRect.X+wideRect.W <= tallRect.X) {
		t.Fatalf("masonry cards did not lay out in separate columns: tall=%+v wide=%+v", tallRect, wideRect)
	}

	// 4. Profile channel: profile header + stats + sub-tabs + cards.
	if err := tt.Click("创作者主页"); err != nil {
		t.Fatalf("click 创作者主页: %v; texts=%q", err, tt.Texts())
	}
	env.wait(t, "pixelfed profile channel loaded", func() bool {
		return tt.HasText("Street photographer in Berlin") && tt.HasText("Portfolio highlight frame")
	})
	for _, want := range []string{"Alice Photographer", "Street photographer in Berlin", "帖子", "粉丝", "关注", "作品", "精选", "昨天 · 柏林"} {
		if !tt.HasText(want) {
			t.Fatalf("profile view missing %q; texts=%q", want, tt.Texts())
		}
	}
}

// openThirdParty installs a plugin the host has never heard of and shows it.
func openThirdParty(t *testing.T, id, manifest, script string) (*pluginTestEnv, *pluginApp) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	env := newPluginTestEnv(t)
	t.Cleanup(env.a.pluginsClose)
	env.tt.SetSize(1440, 960)
	if _, err := env.a.applyInstalledBundle(plugin.Bundle{
		ID: id, ManifestJSON: []byte(manifest), Files: map[string][]byte{"plugin.ts": []byte(script)},
	}); err != nil {
		t.Fatal(err)
	}
	env.a.switchMode(pluginMode(id))
	return env, env.a.activePlugin()
}

func wantTexts(t *testing.T, env *pluginTestEnv, want ...string) {
	t.Helper()
	for _, w := range want {
		if !env.tt.HasText(w) {
			t.Errorf("missing %q; texts=%q", w, env.tt.Texts())
		}
	}
}

func TestPluginDeclarativeUIThirdPartyForumTimeline(t *testing.T) {
	env, p := openThirdParty(t, "lemmy", `{
		"id": "lemmy", "version": "1.0.0", "name": "Lemmy", "label": "Lemmy", "group": "video_community",
		"layout": "timeline", "entry": "plugin.ts",
		"capabilities": ["home", "catalog", "detail", "comments", "comment_post", "interact"],
		"channels": [
			{"id": "home", "title": "首页", "kind": "grid"},
			{"id": "explore", "title": "社区", "kind": "grid", "filters": [{"key": "category", "label": "社区", "options": [
				{"value": "rust", "label": "Rust 圈"}, {"value": "go+zig", "label": "系统语言"}]}]}
		],
		"timeline": {
			"handlePrefix": "u/", "showDistinctTitle": true, "composer": false,
			"exploreIcon": "search", "exploreHeading": "Lemmy 热门", "communityPrefix": "c/",
			"postUrls": ["https://lemmy.example/c/{community}/post/{id}", "https://lemmy.example/post/{id}"],
			"voteBar": true, "threadReplies": true,
			"commentSorts": [{"value": "", "label": "活跃"}, {"value": "Old", "label": "最早"}],
			"profileStats": [{"value": "fans", "label": "积分"}]
		}
	}`, `
		const post = { id: "42", title: "Borrow checker tips", description: "Prefer owned values at boundaries.",
			content_kind: "gallery", actors: ["ferris"], author_id: "ferris", author_handle: "ferris", area: "c/rust" };
		export function browseCatalog() { return { cards: [post], page: 1, has_more: false }; }
		export function detail() { return { card: post, description: post.description }; }
		export function comments(_id: string, cursor: string) {
			return { comments: [{ id: "r1", author: "gopher", author_id: "gopher", author_handle: "gopher",
				text: cursor === "Old" ? "oldest reply" : "active reply" }], has_more: false };
		}
		export function postComment() { return {}; }
		export function interact() { return {}; }
		export function userProfile(id: string) { return { id, name: "Ferris", fans: 77, posts: 5 }; }
	`)
	env.wait(t, "the post in the list", func() bool { return env.tt.HasText("Borrow checker tips") })
	wantTexts(t, env, "Prefer owned values at boundaries.", "u/ferris", "c/rust", "Lemmy 热门", "c/go 等 2 个社区")
	if pluginTimelineDockIcon(p, "explore") != iconSearch {
		t.Error("exploreIcon is not used")
	}
	card := plugin.CatalogCard{ID: "42", Area: "c/rust"}
	if got := timelinePostURLFor(p, card, nil); got != "https://lemmy.example/c/rust/post/42" {
		t.Errorf("post address = %q", got)
	}

	if err := env.tt.Click("Borrow checker tips"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "the replies", func() bool { return env.tt.HasText("active reply") })
	wantTexts(t, env, "u/gopher", "活跃", "最早", "赞同")
	if err := env.tt.Click("最早"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "the replies in the other order", func() bool { return env.tt.HasText("oldest reply") })

	env.a.pluginOpenUser(p, plugin.NoteUser{ID: "ferris", Name: "Ferris"})
	env.wait(t, "the profile", func() bool { return env.tt.HasText("77 积分") })
	if env.tt.HasText("正在关注") {
		t.Errorf("the profile shows a microblog's counts: %q", env.tt.Texts())
	}
}

func TestPluginDeclarativeUIThirdPartySocialHome(t *testing.T) {
	env, p := openThirdParty(t, "fediverse", `{
		"id": "fediverse", "version": "1.0.0", "name": "Fediverse", "label": "Fediverse", "group": "video_community",
		"layout": "waterfall", "entry": "plugin.ts",
		"capabilities": ["home", "catalog", "detail", "search"],
		"channels": [
			{"id": "timeline", "title": "动态", "kind": "grid", "view": "masonry", "viewOptions": {"cardStyle": "social_home"}},
			{"id": "account", "title": "我的主页", "kind": "grid", "view": "profile"}
		]
	}`, `
		const cards = [
			{ id: "p1", title: "Harbour", description: "Harbour at dawn", content_kind: "gallery", actors: ["mira"], author_id: "mira", remarks: "3图" },
			{ id: "p2", title: "Ferry", description: "Ferry clip", playable: true, actors: ["mira"], author_id: "mira" },
		];
		export function browseCatalog() { return { cards, page: 1, has_more: false }; }
		export function detail(id: string) { return { card: cards.find((c) => c.id === id) }; }
		export function userProfile(id: string) { return { id, name: "Mira Sol", red_id: "mira", desc: "Analog only", posts: 9, fans: 12, follows: 3 }; }
	`)
	env.wait(t, "the home channel", func() bool { return env.tt.HasText("Harbour at dawn") })
	wantTexts(t, env, "mira", "3图", "Reels")

	if err := env.tt.Click("我的主页"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "the profile channel", func() bool { return env.tt.HasText("Analog only") })
	wantTexts(t, env, "Mira Sol", "帖子", "粉丝")

	// Another user's page and the search take the social style too.
	env.a.pluginOpenUser(p, plugin.NoteUser{ID: "mira", Name: "mira"})
	env.wait(t, "the user's page", func() bool { return env.tt.HasText("Analog only") && env.tt.HasText("Harbour at dawn") })
	wantTexts(t, env, "帖子", "Reels")
	env.a.pluginSearchFor(p, "harbour")
	env.wait(t, "the search", func() bool { return env.tt.HasText("共找到 2 条相关帖子") })
	if texts := strings.Join(env.tt.Texts(), "\n"); strings.Contains(texts, "笔记") {
		t.Errorf("a note site's words on a social plugin: %q", texts)
	}
}
