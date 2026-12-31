package plugin

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// ScaffoldTemplate is one kind of plugin Scaffold can start.
type ScaffoldTemplate struct {
	Name  string
	Title string

	manifest Manifest
	types    string // what the script imports from the type definitions
	script   []string
	kinds    []string // the kinds its sample works take turns at
	noun     string   // what a sample work is called
	glyph    []iconShape
}

// DefaultScaffoldTemplate is the template of a plugin started without one.
const DefaultScaffoldTemplate = "vod"

const (
	scaffoldTypesCatalog = "BrowsePage, BrowseQuery, CatalogCard, HomeFeed, WorkDetail"
	scaffoldTypesPlay    = "EpisodeItem, EpisodePage, EpisodeResolve, LineOption, ResolvedStream"
	scaffoldTypesPages   = "EpisodeItem, EpisodePage"
	scaffoldTypesSocial  = "CommentsPage, InteractAction, NoteSocial"
)

var scaffoldVideoHosts = []string{"test-streams.mux.dev", "interactive-examples.mdn.mozilla.net"}

var scaffoldTemplates = []ScaffoldTemplate{
	{
		Name: "vod", Title: "影视剧集：选集、线路、弹幕",
		manifest: Manifest{
			Group: GroupVODDrama, AccentColor: "#6366F1", CardAspect: "2:3",
			OptionalFeatures: []string{FeatureRelated},
			Network:          NetworkPolicy{AllowedHosts: scaffoldVideoHosts},
			Capabilities:     []string{CapHome, CapCatalog, CapDetail, CapSearch, CapDanmaku},
			Channels: []ChannelSpec{
				{ID: "home", Title: "推荐", Kind: "shelves"},
				{ID: "movie", Title: "电影", Kind: "grid"},
				{ID: "series", Title: "剧集", Kind: "grid"},
			},
		},
		types:  scaffoldTypesCatalog + ", " + scaffoldTypesPlay + ", DanmakuItem",
		script: []string{scaffoldCatalogTS, scaffoldVODTS, scaffoldEpisodesTS, scaffoldVideoTS, scaffoldPlayTS, scaffoldDanmakuTS},
		kinds:  []string{"series", "movie"}, noun: "示例影片",
		glyph: []iconShape{iconBox(300, 340, 424, 344, 56), iconPlay(456, 424, 150, 176)},
	},
	{
		Name: "short-drama", Title: "竖屏短剧：上下滑动连播",
		manifest: Manifest{
			Group: GroupShortVideo, AccentColor: "#F43F5E", CardAspect: "9:16", IsVertical: true,
			OptionalFeatures: []string{FeaturePlayer, FeatureRelated},
			Player:           PlayerSpec{Flow: PlayerFlowVertical, Fit: PlayerFitCover, Title: PlayerTitleWrap},
			Network:          NetworkPolicy{AllowedHosts: scaffoldVideoHosts},
			Capabilities:     []string{CapHome, CapCatalog, CapShortDrama, CapDetail, CapSearch},
			Channels: []ChannelSpec{
				{ID: "short", Title: "连播", Kind: ChannelViewShortFeed},
				{ID: "city", Title: "都市", Kind: "grid"},
				{ID: "costume", Title: "古装", Kind: "grid"},
			},
			ShortSortOptions: []FilterOption{{Value: "hot", Label: "最热"}, {Value: "new", Label: "最新"}},
		},
		types:  scaffoldTypesCatalog + ", " + scaffoldTypesPlay + ", ShortDramaFeed",
		script: []string{scaffoldCatalogTS, scaffoldShortDramaTS, scaffoldEpisodesTS, scaffoldVideoTS, scaffoldPlayTS},
		kinds:  []string{"city", "costume"}, noun: "示例短剧",
		glyph: []iconShape{iconBox(376, 284, 272, 456, 60), iconPlay(456, 430, 134, 158)},
	},
	{
		Name: "video", Title: "横屏视频社区：弹幕、评论、相关推荐",
		manifest: Manifest{
			Group: GroupVideoCommunity, AccentColor: "#0EA5E9", Layout: LayoutVideo, CardAspect: "16:9",
			OptionalFeatures: []string{FeatureRelated},
			Network:          NetworkPolicy{AllowedHosts: scaffoldVideoHosts},
			Capabilities:     []string{CapHome, CapCatalog, CapDetail, CapSearch, CapDanmaku, CapComments},
			Channels: []ChannelSpec{
				{ID: "home", Title: "推荐", Kind: "shelves"},
				{ID: "game", Title: "游戏", Kind: "grid"},
				{ID: "music", Title: "音乐", Kind: "grid"},
			},
		},
		types:  scaffoldTypesCatalog + ", " + scaffoldTypesPlay + ", CommentsPage, DanmakuItem",
		script: []string{scaffoldCatalogTS, scaffoldVideoCommunityTS, scaffoldEpisodesTS, scaffoldVideoTS, scaffoldPlayTS, scaffoldDanmakuTS, scaffoldCommentsTS},
		kinds:  []string{"game", "music"}, noun: "示例视频",
		glyph: []iconShape{iconBox(284, 316, 456, 312, 72), iconPlay(464, 398, 128, 148), iconAccentBox(284, 668, 296, 36, 18), iconBox(604, 668, 136, 36, 18)},
	},
	{
		Name: "masonry", Title: "瀑布流社区：图集、视频、评论、互动",
		manifest: Manifest{
			Group: GroupVideoCommunity, AccentColor: "#FF2442", Layout: LayoutWaterfall,
			OptionalFeatures: []string{FeatureUISlots},
			Network:          NetworkPolicy{AllowedHosts: scaffoldVideoHosts},
			Capabilities:     []string{CapHome, CapCatalog, CapDetail, CapSearch, CapComments, CapInteract},
			Channels: []ChannelSpec{
				{ID: "explore", Title: "发现", Kind: "grid", View: ChannelViewMasonry, ViewOptions: &ChannelViewOptions{MinAspect: 0.56, MaxAspect: 1.5, DefaultAspect: 0.75}},
				{ID: "photo", Title: "图文", Kind: "grid", View: ChannelViewMasonry},
				{ID: "clip", Title: "视频", Kind: "grid", View: ChannelViewMasonry},
			},
		},
		types:  scaffoldTypesCatalog + ", " + scaffoldTypesPlay + ", " + scaffoldTypesSocial,
		script: []string{scaffoldCatalogTS, scaffoldMasonryTS, scaffoldEpisodesTS, scaffoldVideoTS, scaffoldPlayTS, scaffoldSocialTS, scaffoldCommentsTS},
		kinds:  []string{"photo", "photo", "clip"}, noun: "示例笔记",
		glyph: []iconShape{iconBox(296, 296, 204, 256, 40), iconAccentBox(524, 296, 204, 176, 40), iconAccentBox(296, 576, 204, 152, 40), iconBox(524, 496, 204, 232, 40)},
	},
	{
		Name: "timeline", Title: "时间线社区：引用、外链卡片、评论、互动",
		manifest: Manifest{
			Group: GroupVideoCommunity, AccentColor: "#1D9BF0", Layout: LayoutTimeline, HomePreload: true,
			OptionalFeatures: []string{FeatureHomePreload},
			Capabilities:     []string{CapHome, CapCatalog, CapDetail, CapSearch, CapComments, CapInteract},
			Channels: []ChannelSpec{
				{ID: "home", Title: "主页", Kind: "grid"},
				{ID: "tech", Title: "科技", Kind: "grid"},
				{ID: "life", Title: "生活", Kind: "grid"},
			},
		},
		types:  scaffoldTypesCatalog + ", " + scaffoldTypesSocial,
		script: []string{scaffoldCatalogTS, scaffoldTimelineTS, scaffoldSocialTS, scaffoldCommentsTS},
		kinds:  []string{"tech", "life"}, noun: "示例动态",
		glyph: []iconShape{
			iconAccentBox(292, 316, 92, 92, 46), iconBox(420, 338, 312, 48, 24),
			iconAccentBox(292, 466, 92, 92, 46), iconBox(420, 488, 240, 48, 24),
			iconAccentBox(292, 616, 92, 92, 46), iconBox(420, 638, 280, 48, 24),
		},
	},
	{
		Name: "reader", Title: "阅读器：目录、Markdown 正文、阅读进度",
		manifest: Manifest{
			Group: GroupReadListen, AccentColor: "#1B6FF2", Layout: LayoutFeed,
			OptionalFeatures: []string{FeatureChapterMarkdown, FeatureToSimplified},
			Capabilities:     []string{CapHome, CapCatalog, CapDetail, CapSearch, CapReader},
			Channels: []ChannelSpec{
				{ID: "latest", Title: "最新", Kind: "grid"},
				{ID: "essay", Title: "随笔", Kind: "grid"},
				{ID: "column", Title: "专栏", Kind: "grid"},
			},
		},
		types:  scaffoldTypesCatalog + ", " + scaffoldTypesPages + ", ChapterContent",
		script: []string{scaffoldCatalogTS, scaffoldReaderTS, scaffoldEpisodesTS},
		kinds:  []string{"essay", "column"}, noun: "示例文章",
		glyph: []iconShape{iconBox(284, 324, 216, 376, 40), iconBox(524, 324, 216, 376, 40), iconAccentBox(604, 324, 72, 196, 16)},
	},
	{
		Name: "comic", Title: "漫画：分话目录、图片页、阅读进度",
		manifest: Manifest{
			Group: GroupReadListen, AccentColor: "#F97316", CardAspect: "3:4",
			OptionalFeatures: []string{FeatureToSimplified},
			Capabilities:     []string{CapHome, CapCatalog, CapDetail, CapSearch, CapComic},
			Channels: []ChannelSpec{
				{ID: "home", Title: "推荐", Kind: "shelves"},
				{ID: "action", Title: "热血", Kind: "grid"},
				{ID: "daily", Title: "日常", Kind: "grid"},
			},
		},
		types:  scaffoldTypesCatalog + ", " + scaffoldTypesPages + ", ComicChapter, ComicProgress",
		script: []string{scaffoldCatalogTS, scaffoldComicTS, scaffoldEpisodesTS},
		kinds:  []string{"action", "daily"}, noun: "示例漫画",
		glyph: []iconShape{iconBox(296, 296, 432, 196, 40), iconAccentBox(296, 516, 184, 212, 40), iconBox(504, 516, 224, 212, 40)},
	},
	{
		Name: "audio", Title: "音频：电台、播客、有声书",
		manifest: Manifest{
			Group: GroupReadListen, AccentColor: "#14B8A6", CardAspect: "1:1",
			OptionalFeatures: []string{FeatureRelated},
			Network:          NetworkPolicy{AllowedHosts: []string{"www.soundhelix.com"}},
			Capabilities:     []string{CapHome, CapCatalog, CapDetail, CapSearch, CapAudio},
			Channels: []ChannelSpec{
				{ID: "home", Title: "推荐", Kind: "shelves"},
				{ID: "podcast", Title: "播客", Kind: "grid"},
				{ID: "music", Title: "音乐", Kind: "grid"},
			},
		},
		types:  scaffoldTypesCatalog + ", " + scaffoldTypesPlay,
		script: []string{scaffoldCatalogTS, scaffoldAudioTS, scaffoldEpisodesTS, scaffoldPlayTS},
		kinds:  []string{"podcast", "music"}, noun: "示例节目",
		glyph: []iconShape{
			iconBox(300, 442, 48, 140, 24), iconBox(394, 372, 48, 280, 24), iconAccentBox(488, 304, 48, 416, 24),
			iconBox(582, 392, 48, 240, 24), iconBox(676, 452, 48, 120, 24),
		},
	},
}

// ScaffoldTemplates lists the templates Scaffold takes.
func ScaffoldTemplates() []ScaffoldTemplate { return slices.Clone(scaffoldTemplates) }

var scaffoldID = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// Scaffold writes a working plugin to start from into dir, which must be
// empty or not exist yet.
func Scaffold(id, template, dir string) error {
	if !scaffoldID.MatchString(id) {
		return fmt.Errorf("插件 ID %q 只能用小写字母、数字、- 和 _，并以字母或数字开头", id)
	}
	if _, taken := BuiltinBundle(id); taken {
		return fmt.Errorf("插件 ID %q 已被官方插件使用，请换一个", id)
	}
	i := slices.IndexFunc(scaffoldTemplates, func(t ScaffoldTemplate) bool { return t.Name == template })
	if i < 0 {
		names := make([]string, len(scaffoldTemplates))
		for i, t := range scaffoldTemplates {
			names[i] = t.Name
		}
		return fmt.Errorf("没有模板 %q，可用的模板是 %s", template, strings.Join(names, "、"))
	}
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("不能写入 %s：%w", dir, err)
	}
	if len(entries) > 0 {
		return fmt.Errorf("目录 %s 不是空的，为免覆盖已有文件没有写入", dir)
	}
	files, err := scaffoldTemplates[i].files(id)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			return err
		}
	}
	return nil
}

func (t ScaffoldTemplate) files(id string) (map[string][]byte, error) {
	m := t.manifest
	m.Schema = manifestSchemaURL
	m.ID, m.Name, m.Label = id, id, id
	m.Version, m.APIVersion = "0.1.0", APIVersion
	m.Entry, m.Icon, m.IconPNG = "plugin.ts", "icon.svg", "icon.png"
	m.SearchHint = "搜索" + strings.TrimPrefix(t.noun, "示例")
	m.Network.BaseURL = "https://example.com"
	m.Network.AllowedHosts = append([]string{"example.com", "picsum.photos", "*.picsum.photos"}, m.Network.AllowedHosts...)
	m.Open = OpenMatcher{URLHosts: []string{"example.com"}, IDPattern: `/play/(w\d+)`}
	manifest, err := sdkJSON(m)
	if err != nil {
		return nil, err
	}
	sdk, err := sdkArtifacts()
	if err != nil {
		return nil, err
	}
	icon, err := scaffoldIconPNG(t.glyph, m.AccentColor)
	if err != nil {
		return nil, err
	}
	script := strings.NewReplacer(
		"__TITLE__", t.Title,
		"__TYPES__", strings.ReplaceAll(t.types, ", ", ",\n  "),
		"__KINDS__", `["`+strings.Join(t.kinds, `", "`)+`"]`,
		"__NOUN__", t.noun,
	).Replace(scaffoldHeadTS + strings.Join(t.script, ""))
	return map[string][]byte{
		"manifest.json": manifest,
		"plugin.ts":     []byte(script),
		sdkTypesFile:    sdk[sdkTypesFile],
		"icon.svg":      scaffoldIconSVG(t.glyph, m.AccentColor),
		"icon.png":      icon,
	}, nil
}

const scaffoldHeadTS = `/// <reference path="./mydouyin-plugin.d.ts" />
// __TITLE__
//
// 现在返回的是演示数据，挂载后就能看到效果。接入真实站点时，把 WORKS 和播放地址换成请求结果：
//   const res = await fetch("https://example.com/api/list?page=1", { signal: AbortSignal.timeout(8000) });
// 请求的域名要写进 manifest.json 的 network.allowedHosts。
// 全部接口见 mydouyin-plugin.d.ts，它来自 MyDouyin 仓库的 sdk/mydouyin-plugin.d.ts。
import type {
  __TYPES__,
} from "./mydouyin-plugin";
`

const scaffoldCatalogTS = `
interface Work {
  id: string;
  index: number;
  kind: string;
  title: string;
}

const KINDS = __KINDS__;
const PAGE_SIZE = 12;
const WORKS: Work[] = Array.from({ length: 36 }, (_, i) => ({
  id: "w" + (i + 1),
  index: i,
  kind: KINDS[i % KINDS.length],
  title: "__NOUN__ " + (i + 1),
}));

function workOf(id: string): Work {
  const work = WORKS.find((w) => w.id === id);
  if (!work) throw new Error("找不到作品 " + id);
  return work;
}

function pageOf(works: Work[], page: number): { cards: CatalogCard[]; has_more: boolean } {
  const end = page * PAGE_SIZE;
  return { cards: works.slice(end - PAGE_SIZE, end).map(cardOf), has_more: end < works.length };
}

function hostNote(): string {
  const env = host.env();
  return "MyDouyin " + (env.hostVersion || "开发版") + " · " + env.platform;
}

export async function homeFeed(cursor: string): Promise<HomeFeed> {
  const page = Number(cursor) || 1;
  const { cards, has_more } = pageOf(WORKS, page);
  return {
    sections: [{ id: "latest", title: "最新", subtitle: hostNote(), cards }],
    has_more,
    next_cursor: has_more ? String(page + 1) : "",
  };
}

// 频道、分类筛选和搜索都走这里：频道的 id 在 query.kind，关键词在 query.query。
export async function browseCatalog(query: BrowseQuery): Promise<BrowsePage> {
  const page = query.page || 1;
  const word = (query.query || "").trim();
  const kind = KINDS.includes(query.kind || "") ? query.kind : "";
  const found = WORKS.filter((w) => (!kind || w.kind === kind) && w.title.includes(word));
  return { ...pageOf(found, page), page };
}
`

const scaffoldEpisodesTS = `
export async function episodes(variantId: string, offset: number, limit: number): Promise<EpisodePage> {
  const all = episodesOf(workOf(variantId));
  const size = limit > 0 ? limit : all.length;
  return {
    episodes: all.slice(offset, offset + size),
    offset,
    limit: size,
    total_count: all.length,
    has_more: offset + size < all.length,
  };
}
`

const scaffoldVideoTS = `
const MAIN_LINE = { url: "https://test-streams.mux.dev/x36xhzz/x36xhzz.m3u8", url_kind: "hls" };
const BACKUP_LINE = { url: "https://interactive-examples.mdn.mozilla.net/media/cc0-videos/flower.mp4", url_kind: "mp4" };
`

const scaffoldPlayTS = `
// 分集的 token 是「作品 id:集数」。
function linesOf(token: string): LineOption[] {
  return [
    { id: "main", provider_id: "main", label: "主线路", ...MAIN_LINE },
    // 解析较慢的线路先给 resolve:// 票据，用户选中时主程序才调用 resolveLine()。
    { id: "backup", provider_id: "backup", label: "备用线路", url: "resolve://" + token, url_kind: BACKUP_LINE.url_kind, resolve_required: true },
  ];
}

export async function resolveLine(ticket: string): Promise<LineOption> {
  workOf(ticket.split(":")[0]);
  return { id: "backup", provider_id: "backup", label: "备用线路", ...BACKUP_LINE };
}

export async function resolveEpisode(episodeToken: string): Promise<EpisodeResolve> {
  const [id, number] = episodeToken.split(":");
  const all = episodesOf(workOf(id));
  const at = Number(number) - 1;
  return {
    episode_id: episodeToken,
    episode_token: episodeToken,
    episode_number: at + 1,
    prev_episode_token: all[at - 1]?.token,
    next_episode_token: all[at + 1]?.token,
    lines: linesOf(episodeToken),
  };
}

export async function resolvePlayable(episodeToken: string, preferredProviderId: string): Promise<ResolvedStream> {
  const { lines, next_episode_token } = await resolveEpisode(episodeToken);
  let line = lines.find((l) => l.provider_id === preferredProviderId) || lines[0];
  if (line.resolve_required) line = await resolveLine(episodeToken);
  return {
    stream_url: line.url,
    url_kind: line.url_kind,
    provider_id: line.provider_id,
    label: line.label,
    episode_id: episodeToken,
    episode_token: episodeToken,
    next_episode_token,
    lines,
  };
}
`

const scaffoldRelatedTS = `
// 相关推荐只有部分平台显示，不支持时不必多请求一次。
function relatedOf(work: Work): CatalogCard[] {
  if (!host.supports("work.related.v1")) return [];
  return WORKS.filter((w) => w.kind === work.kind && w.id !== work.id).slice(0, 6).map(cardOf);
}

export async function detail(variantId: string): Promise<WorkDetail> {
  const work = workOf(variantId);
  return {
    card: cardOf(work),
    description: "这里是" + work.title + "的简介。",
    total_episode_count: episodesOf(work).length,
    related: relatedOf(work),
  };
}
`

const scaffoldVODTS = `
function cardOf(work: Work): CatalogCard {
  const movie = work.kind === "movie";
  return {
    id: work.id,
    title: work.title,
    content_kind: work.kind,
    kind_label: movie ? "电影" : "剧集",
    poster_url: "https://picsum.photos/seed/" + work.id + "/400/600",
    remarks: movie ? "高清" : "更新至 8 集",
    playable: true,
  };
}

function episodesOf(work: Work): EpisodeItem[] {
  return Array.from({ length: work.kind === "movie" ? 1 : 8 }, (_, i) => {
    const token = work.id + ":" + (i + 1);
    return { id: token, token, number: i + 1, title: work.kind === "movie" ? "正片" : "第 " + (i + 1) + " 集" };
  });
}
` + scaffoldRelatedTS

const scaffoldShortDramaTS = `
function cardOf(work: Work): CatalogCard {
  return {
    id: work.id,
    title: work.title,
    content_kind: "short_drama",
    poster_url: "https://picsum.photos/seed/" + work.id + "/450/800",
    remarks: "全 20 集",
    playable: true,
  };
}

function episodesOf(work: Work): EpisodeItem[] {
  return Array.from({ length: 20 }, (_, i) => {
    const token = work.id + ":" + (i + 1);
    return { id: token, token, number: i + 1, title: "第 " + (i + 1) + " 集" };
  });
}

export async function shortDramaFeed(sort: string, cursor: string, limit: number): Promise<ShortDramaFeed> {
  const works = sort === "new" ? [...WORKS].reverse() : WORKS;
  const start = Number(cursor) || 0;
  const end = start + (limit > 0 ? limit : PAGE_SIZE);
  return {
    items: works.slice(start, end).map((work) => {
      const first = episodesOf(work)[0];
      return {
        card: cardOf(work),
        playback_entry: { episode_id: first.id, token: first.token, episode_number: 1, display_name: first.title },
      };
    }),
    has_more: end < works.length,
    next_cursor: end < works.length ? String(end) : "",
  };
}
` + scaffoldRelatedTS

const scaffoldVideoCommunityTS = `
function cardOf(work: Work): CatalogCard {
  return {
    id: work.id,
    title: work.title,
    content_kind: "video",
    poster_url: "https://picsum.photos/seed/" + work.id + "/640/360",
    author_handle: "示例作者",
    remarks: "10:34",
    playable: true,
  };
}

function episodesOf(work: Work): EpisodeItem[] {
  const token = work.id + ":1";
  return [{ id: token, token, number: 1, title: work.title }];
}
` + scaffoldRelatedTS

const scaffoldAudioTS = `
const MAIN_LINE = { url: "https://www.soundhelix.com/examples/mp3/SoundHelix-Song-1.mp3", url_kind: "mp3" };
const BACKUP_LINE = { url: "https://www.soundhelix.com/examples/mp3/SoundHelix-Song-2.mp3", url_kind: "mp3" };

function cardOf(work: Work): CatalogCard {
  return {
    id: work.id,
    title: work.title,
    content_kind: "audio",
    poster_url: "https://picsum.photos/seed/" + work.id + "/400/400",
    remarks: "共 6 期",
    playable: true,
  };
}

function episodesOf(work: Work): EpisodeItem[] {
  return Array.from({ length: 6 }, (_, i) => {
    const token = work.id + ":" + (i + 1);
    return { id: token, token, number: i + 1, title: "第 " + (i + 1) + " 期" };
  });
}
` + scaffoldRelatedTS

const scaffoldMasonryTS = `
// 瀑布流保留封面原来的形状，所以要给出宽高。
function pictureOf(work: Work, n: number): { url: string; width: number; height: number } {
  const height = [800, 600, 450][work.index % 3];
  return { url: "https://picsum.photos/seed/" + work.id + "-" + n + "/600/" + height, width: 600, height };
}

function cardOf(work: Work): CatalogCard {
  const cover = pictureOf(work, 1);
  return {
    id: work.id,
    title: work.title,
    content_kind: work.kind === "photo" ? "gallery" : "video",
    poster_url: cover.url,
    width: cover.width,
    height: cover.height,
    social: socialOf(work),
    playable: work.kind !== "photo",
  };
}

// 图文没有分集，主程序按图集打开。
function episodesOf(work: Work): EpisodeItem[] {
  if (work.kind === "photo") return [];
  const token = work.id + ":1";
  return [{ id: token, token, number: 1, title: work.title }];
}

export async function detail(variantId: string): Promise<WorkDetail> {
  const work = workOf(variantId);
  // 频道的 view 只有桌面端识别，其他端按普通列表显示，图集可以少给几张。
  const count = host.supports("ui_slots.v1") ? 4 : 2;
  return {
    card: cardOf(work),
    description: "这里是" + work.title + "的正文。",
    images: work.kind === "photo" ? Array.from({ length: count }, (_, i) => pictureOf(work, i + 1)) : [],
    social: socialOf(work),
  };
}
`

const scaffoldTimelineTS = `
function cardOf(work: Work): CatalogCard {
  const picture = { url: "https://picsum.photos/seed/" + work.id + "/800/450", width: 800, height: 450 };
  const card: CatalogCard = {
    id: work.id,
    title: work.title + "：正文写在 title 里，时间线会完整显示。",
    content_kind: "gallery",
    poster_url: picture.url,
    width: picture.width,
    height: picture.height,
    media: [picture],
    author_id: "demo",
    author_handle: "@demo",
    time_text: work.index + 1 + " 小时前",
    social: socialOf(work),
  };
  if (work.index % 3 === 1) {
    card.quoted = { id: "q" + work.id, author_name: "被引用的人", author_handle: "@quoted", text: "这是一条被引用的动态。" };
  }
  if (work.index % 3 === 2) {
    card.link_card = {
      kind: "link",
      url: "https://example.com/post/" + work.id,
      domain: "example.com",
      title: "外链标题",
      description: "外链摘要",
    };
  }
  return card;
}

export async function detail(variantId: string): Promise<WorkDetail> {
  const card = cardOf(workOf(variantId));
  // 支持预加载的平台滚动更快，这里顺便演示按能力分支。
  const note = host.supports("home_preload.v1") ? "首页会提前加载下一页。" : "首页滚动到底才加载下一页。";
  return { card, description: card.title + "\n" + note, images: card.media, social: card.social };
}
`

const scaffoldSocialTS = `
// 演示时把点赞、收藏记在本机；真实站点在 interact() 里提交，在这里读取站点返回的状态。
function socialOf(work: Work): NoteSocial {
  const did = (action: InteractAction) => host.kvGet(action + ":" + work.id) === "1";
  return {
    author_id: "demo",
    author_name: "示例作者",
    author_handle: "@demo",
    time_text: "刚刚",
    likes: 128 + (did("like") ? 1 : 0),
    collects: 36 + (did("collect") ? 1 : 0),
    comments: 2,
    liked: did("like"),
    collected: did("collect"),
    reposted: did("repost"),
  };
}

export async function interact(workId: string, action: InteractAction, on: boolean): Promise<void> {
  host.kvSet(action + ":" + workId, on ? "1" : null);
}
`

const scaffoldCommentsTS = `
export async function comments(workId: string, _cursor: string, rootCommentId: string): Promise<CommentsPage> {
  if (rootCommentId) {
    return {
      comments: [],
      root_id: rootCommentId,
      replies: [{ id: rootCommentId + "-r1", author: "丙", text: "这是一条回复。", reply_to: "甲" }],
    };
  }
  return {
    comments: [
      { id: workId + "-c1", author: "甲", text: "第一条评论。", time_text: "1 小时前", like_count: 8, reply_count: 1 },
      { id: workId + "-c2", author: "乙", text: "第二条评论。", time_text: "2 小时前" },
    ],
  };
}
`

const scaffoldDanmakuTS = `
export async function danmaku(episodeId: string): Promise<DanmakuItem[]> {
  workOf(episodeId.split(":")[0]);
  return ["开始了", "画质不错", "前排"].map((text, i) => ({ time_ms: (i + 1) * 2000, text, color: 0xffffff, mode: 1 }));
}
`

const scaffoldReaderTS = `
function simplified(text: string): string {
  return host.supports("to_simplified.v1") ? host.toSimplifiedChinese(text) : text;
}

function cardOf(work: Work): CatalogCard {
  return {
    id: work.id,
    title: simplified(work.title),
    content_kind: "article",
    poster_url: "https://picsum.photos/seed/" + work.id + "/600/400",
    description: "这里是摘要。",
    author_handle: "示例作者",
  };
}

// 目录就是选集。
function episodesOf(work: Work): EpisodeItem[] {
  return Array.from({ length: 3 }, (_, i) => {
    const id = work.id + ":" + (i + 1);
    return { id, token: id, number: i + 1, title: "第 " + (i + 1) + " 章" };
  });
}

export async function detail(variantId: string): Promise<WorkDetail> {
  const work = workOf(variantId);
  return { card: cardOf(work), description: "这里是" + work.title + "的简介。", total_episode_count: episodesOf(work).length };
}

interface ReadRecord {
  item: string;
  paragraph: number;
  at: number;
}

export async function readChapter(bookId: string, itemId: string): Promise<ChapterContent> {
  const chapters = episodesOf(workOf(bookId));
  const saved: ReadRecord | null = JSON.parse(host.kvGet("read:" + bookId) || "null");
  const index = Math.max(0, chapters.findIndex((c) => c.id === (itemId || saved?.item)));
  const chapter = chapters[index];
  const resumed = saved?.item === chapter.id ? saved : null;
  const paragraphs = [chapter.title + "的第一段。", "第二段里有一句重点。", "第三段。"];
  return {
    book_id: bookId,
    item_id: chapter.id,
    title: chapter.title,
    index,
    total: chapters.length,
    prev_id: chapters[index - 1]?.id,
    next_id: chapters[index + 1]?.id,
    // 只有桌面端显示 markdown，其他端读 paragraphs，两种都要填。
    format: "markdown",
    markdown: "## " + chapter.title + "\n\n" + paragraphs[0] + "\n\n第二段里有一句**重点**。\n\n" + paragraphs[2],
    paragraphs,
    paragraph: resumed?.paragraph,
    progress_at: resumed?.at,
  };
}

export async function saveChapterProgress(bookId: string, itemId: string, paragraph: number): Promise<void> {
  const record: ReadRecord = { item: itemId, paragraph, at: host.nowMillis() };
  host.kvSet("read:" + bookId, JSON.stringify(record));
}
`

const scaffoldComicTS = `
function simplified(text: string): string {
  return host.supports("to_simplified.v1") ? host.toSimplifiedChinese(text) : text;
}

function cardOf(work: Work): CatalogCard {
  return {
    id: work.id,
    title: simplified(work.title),
    content_kind: "comic",
    poster_url: "https://picsum.photos/seed/" + work.id + "/600/800",
    remarks: "更新至 5 话",
  };
}

// 目录就是选集。
function episodesOf(work: Work): EpisodeItem[] {
  return Array.from({ length: 5 }, (_, i) => {
    const id = work.id + ":" + (i + 1);
    return { id, token: id, number: i + 1, title: "第 " + (i + 1) + " 话" };
  });
}

export async function detail(variantId: string): Promise<WorkDetail> {
  const work = workOf(variantId);
  return { card: cardOf(work), description: "这里是" + work.title + "的简介。", total_episode_count: episodesOf(work).length };
}

export async function comicChapter(bookId: string, chapterId: string): Promise<ComicChapter> {
  const work = workOf(bookId);
  const chapters = episodesOf(work);
  const saved: ComicProgress | null = JSON.parse(host.kvGet("comic:" + bookId) || "null");
  const index = Math.max(0, chapters.findIndex((c) => c.id === (chapterId || saved?.chapter_id)));
  const chapter = chapters[index];
  return {
    book_id: bookId,
    book_title: simplified(work.title),
    chapter_id: chapter.id,
    title: chapter.title,
    index,
    total: chapters.length,
    prev_id: chapters[index - 1]?.id,
    next_id: chapters[index + 1]?.id,
    page_index: saved?.chapter_id === chapter.id ? saved.page_index : 0,
    pages: Array.from({ length: 6 }, (_, i) => ({
      index: i,
      url: "https://picsum.photos/seed/" + work.id + "-" + (index + 1) + "-" + (i + 1) + "/800/1200",
      width: 800,
      height: 1200,
    })),
  };
}

export async function saveComicProgress(progress: ComicProgress): Promise<void> {
  host.kvSet("comic:" + progress.book_id, JSON.stringify(progress));
}
`

// iconShape is a rounded box, or a play triangle, in the 1024 px space of the
// icons. The SVG and the PNG are both drawn from it.
type iconShape struct {
	accent     bool
	triangle   bool
	x, y, w, h float64
	r          float64
}

func iconBox(x, y, w, h, r float64) iconShape { return iconShape{x: x, y: y, w: w, h: h, r: r} }

func iconAccentBox(x, y, w, h, r float64) iconShape {
	return iconShape{accent: true, x: x, y: y, w: w, h: h, r: r}
}

func iconPlay(x, y, w, h float64) iconShape {
	return iconShape{accent: true, triangle: true, x: x, y: y, w: w, h: h, r: 14}
}

// distance is how far the point is outside the shape, negative inside.
func (s iconShape) distance(px, py float64) float64 {
	if !s.triangle {
		return iconRoundRectSDF(px, py, s.x, s.y, s.x+s.w, s.y+s.h, s.r)
	}
	corners := [3][2]float64{{s.x, s.y}, {s.x + s.w, s.y + s.h/2}, {s.x, s.y + s.h}}
	nearest, inside := math.Inf(1), true
	for i, a := range corners {
		b := corners[(i+1)%3]
		ex, ey, dx, dy := b[0]-a[0], b[1]-a[1], px-a[0], py-a[1]
		along := math.Min(1, math.Max(0, (dx*ex+dy*ey)/(ex*ex+ey*ey)))
		nearest = math.Min(nearest, math.Hypot(dx-ex*along, dy-ey*along))
		inside = inside && ex*dy-ey*dx >= 0
	}
	if inside {
		nearest = -nearest
	}
	return nearest - s.r
}

const scaffoldIconHead = `<svg xmlns="http://www.w3.org/2000/svg" width="1024" height="1024" viewBox="64 64 896 896">
  <defs>
    <clipPath id="sqClip"><rect x="64" y="64" width="896" height="896" rx="206" /></clipPath>
    <linearGradient id="bgGrad" x1="0.5" y1="0" x2="0.5" y2="1">
      <stop offset="0%" stop-color="#D7E0EC" />
      <stop offset="42%" stop-color="#EEF2F8" />
      <stop offset="100%" stop-color="#DCE4F0" />
    </linearGradient>
    <linearGradient id="sqRim" x1="0.2" y1="0" x2="0.8" y2="1">
      <stop offset="0%" stop-color="#FFFFFF" stop-opacity="0.95" />
      <stop offset="100%" stop-color="#94A3B8" stop-opacity="0.55" />
    </linearGradient>
    <linearGradient id="porcelain" x1="0.5" y1="0" x2="0.5" y2="1">
      <stop offset="0%" stop-color="#FFFFFF" />
      <stop offset="74%" stop-color="#FCFDFE" />
      <stop offset="100%" stop-color="#F1F5FB" />
    </linearGradient>
    <linearGradient id="obsidian" gradientUnits="userSpaceOnUse" x1="512" y1="284" x2="512" y2="740">
      <stop offset="0%" stop-color="#354361" />
      <stop offset="54%" stop-color="#161D2E" />
      <stop offset="100%" stop-color="#070A12" />
    </linearGradient>
    <filter id="cushionShadow" filterUnits="userSpaceOnUse" x="64" y="64" width="896" height="896">
      <feDropShadow dx="0" dy="22" stdDeviation="26" flood-color="#0F172A" flood-opacity="0.16" />
    </filter>
  </defs>
  <g clip-path="url(#sqClip)">
    <rect x="64" y="64" width="896" height="896" fill="url(#bgGrad)" />
    <rect x="198" y="198" width="628" height="628" rx="154" fill="url(#porcelain)" filter="url(#cushionShadow)" />
`

const scaffoldIconTail = `  </g>
  <rect x="66.5" y="66.5" width="891" height="891" rx="203.5" fill="none" stroke="url(#sqRim)" stroke-width="5" />
</svg>
`

func scaffoldIconSVG(glyph []iconShape, accent string) []byte {
	var b bytes.Buffer
	b.WriteString(scaffoldIconHead)
	for _, s := range glyph {
		fill := "url(#obsidian)"
		if s.accent {
			fill = accent
		}
		if s.triangle {
			fmt.Fprintf(&b, "    <path d=\"M %g %g L %g %g L %g %g Z\" fill=\"%s\" stroke=\"%s\" stroke-width=\"%g\" stroke-linejoin=\"round\" />\n",
				s.x, s.y, s.x+s.w, s.y+s.h/2, s.x, s.y+s.h, fill, fill, 2*s.r)
			continue
		}
		fmt.Fprintf(&b, "    <rect x=\"%g\" y=\"%g\" width=\"%g\" height=\"%g\" rx=\"%g\" fill=\"%s\" />\n", s.x, s.y, s.w, s.h, s.r, fill)
	}
	b.WriteString(scaffoldIconTail)
	return b.Bytes()
}

type iconRGB [3]float64

func (c iconRGB) mix(to iconRGB, t float64) iconRGB {
	for i := range c {
		c[i] += (to[i] - c[i]) * t
	}
	return c
}

// iconGradient is the color at t of a gradient whose middle stop is at mid.
func iconGradient(from, middle, to iconRGB, mid, t float64) iconRGB {
	t = math.Min(1, math.Max(0, t))
	if t < mid {
		return from.mix(middle, t/mid)
	}
	return middle.mix(to, (t-mid)/(1-mid))
}

// scaffoldIconPNG draws what scaffoldIconSVG describes, clear outside the
// squircle.
func scaffoldIconPNG(glyph []iconShape, accent string) ([]byte, error) {
	rgb, err := strconv.ParseUint(strings.TrimPrefix(accent, "#"), 16, 24)
	if err != nil {
		return nil, fmt.Errorf("plugin: accent color %q: %w", accent, err)
	}
	accentRGB := iconRGB{float64(rgb >> 16), float64(rgb >> 8 & 0xFF), float64(rgb & 0xFF)}
	const size = 128
	const unit = 896.0 / size
	cover := func(distance float64) float64 { return iconSmoothCoverage(distance/unit, 0.55) }
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := range size {
		for x := range size {
			px, py := 64+(float64(x)+0.5)*unit, 64+(float64(y)+0.5)*unit
			edge := iconRoundRectSDF(px, py, 64, 64, 960, 960, 206)
			alpha := cover(edge)
			if alpha == 0 {
				continue
			}
			c := iconGradient(iconRGB{0xD7, 0xE0, 0xEC}, iconRGB{0xEE, 0xF2, 0xF8}, iconRGB{0xDC, 0xE4, 0xF0}, 0.42, (py-64)/896)
			shadow := iconSmoothCoverage(iconRoundRectSDF(px, py-22, 198, 198, 826, 826, 154), 52)
			c = c.mix(iconRGB{0x0F, 0x17, 0x2A}, 0.16*shadow)
			cushion := iconGradient(iconRGB{0xFF, 0xFF, 0xFF}, iconRGB{0xFC, 0xFD, 0xFE}, iconRGB{0xF1, 0xF5, 0xFB}, 0.74, (py-198)/628)
			c = c.mix(cushion, cover(iconRoundRectSDF(px, py, 198, 198, 826, 826, 154)))
			obsidian := iconGradient(iconRGB{0x35, 0x43, 0x61}, iconRGB{0x16, 0x1D, 0x2E}, iconRGB{0x07, 0x0A, 0x12}, 0.54, (py-284)/456)
			for _, s := range glyph {
				fill := obsidian
				if s.accent {
					fill = accentRGB
				}
				c = c.mix(fill, cover(s.distance(px, py)))
			}
			fall := (py - 64) / 896
			rim := iconRGB{0xFF, 0xFF, 0xFF}.mix(iconRGB{0x94, 0xA3, 0xB8}, fall)
			c = c.mix(rim, (0.95-0.4*fall)*cover(math.Abs(edge+2.5)-2.5))
			img.SetNRGBA(x, y, color.NRGBA{
				R: uint8(math.Round(c[0])), G: uint8(math.Round(c[1])), B: uint8(math.Round(c[2])),
				A: uint8(math.Round(255 * alpha)),
			})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
