package plugin

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"douyin/internal/netproxy"
)

const (
	// DefaultMarketURL is the official MyDouyin Plugin Market index.
	DefaultMarketURL = "https://raw.githubusercontent.com/margbug01/mydouyin-plugins/main/index.json"

	maxMarketIndexBytes = 2 << 20 // 2 MiB
	marketFetchTimeout  = 20 * time.Second
)

// MarketItem describes one plugin card in the Plugin Market catalog.
type MarketItem struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Label         string   `json:"label"`
	LabelEn       string   `json:"labelEn,omitempty"`
	Version       string   `json:"version"`
	Author        string   `json:"author,omitempty"`
	Description   string   `json:"description"`
	DescriptionEn string   `json:"descriptionEn,omitempty"`
	Group         string   `json:"group,omitempty"`
	AccentColor   string   `json:"accentColor,omitempty"`
	Capabilities  []string `json:"capabilities,omitempty"`
	Tags          []string `json:"tags,omitempty"`
	TagsEn        []string `json:"tagsEn,omitempty"`
	IconURL       string   `json:"iconUrl,omitempty"`
	DownloadURL   string   `json:"downloadUrl"`
	SHA256        string   `json:"sha256,omitempty"`
	// Requires is the manifest's, so that a host lacking one of them says so
	// before the download, and MinAppVersion the desktop version with them all.
	Requires      []string `json:"requires,omitempty"`
	MinAppVersion string   `json:"minAppVersion,omitempty"`

	Official bool   `json:"official,omitempty"`
	IconPNG  []byte `json:"-"`
	// Source is the user's subscription the item came from, "" for the
	// official market. ReplacesOfficial marks one that takes the place of an
	// official plugin of the same id.
	Source           string `json:"-"`
	ReplacesOfficial bool   `json:"-"`
}

// HostGap is what this host lacks to run the item's plugin, if anything.
func (it MarketItem) HostGap() (HostGap, bool) { return hostGap(it.Requires, it.MinAppVersion) }

// CheckHost is Manifest.CheckHost before the download, as far as the index
// tells: an index without requires leaves it to Install.
func (it MarketItem) CheckHost() error {
	gap, lacks := it.HostGap()
	if !lacks {
		return nil
	}
	return gap.err(cmp.Or(strings.TrimSpace(it.Label), strings.TrimSpace(it.Name), it.ID))
}

// MarketIndex is the JSON payload served by a Plugin Market subscription URL.
type MarketIndex struct {
	UpdatedAt string       `json:"updatedAt,omitempty"`
	Plugins   []MarketItem `json:"plugins"`
}

// SeedMarketItems returns the built-in official catalog cards so the Plugin
// Market renders immediately even when offline or before R2 index deployment.
func SeedMarketItems() []MarketItem {
	var dpPNG []byte
	var dpCaps []string
	dpVer := "0.1.0"
	if sub, err := fs.Sub(builtinFS, "builtin/dongpian"); err == nil {
		if m, merr := readManifestFromFS(sub, true, ""); merr == nil {
			dpPNG = m.PNGBytes
			dpCaps = slices.Clone(m.Capabilities)
			if strings.TrimSpace(m.Version) != "" {
				dpVer = strings.TrimSpace(m.Version)
			}
		}
	}
	var radioPNG []byte
	var radioCaps []string
	radioVer := "0.1.0"
	if sub, err := fs.Sub(builtinFS, "builtin/radio"); err == nil {
		if m, merr := readManifestFromFS(sub, true, ""); merr == nil {
			radioPNG = m.PNGBytes
			radioCaps = slices.Clone(m.Capabilities)
			if strings.TrimSpace(m.Version) != "" {
				radioVer = strings.TrimSpace(m.Version)
			}
		}
	}
	var cctvPNG []byte
	var cctvCaps []string
	cctvVer := "0.1.0"
	if sub, err := fs.Sub(builtinFS, "builtin/cctv"); err == nil {
		if m, merr := readManifestFromFS(sub, true, ""); merr == nil {
			cctvPNG = m.PNGBytes
			cctvCaps = slices.Clone(m.Capabilities)
			if strings.TrimSpace(m.Version) != "" {
				cctvVer = strings.TrimSpace(m.Version)
			}
		}
	}
	var xhsPNG []byte
	var xhsCaps []string
	xhsVer := "0.1.0"
	if sub, err := fs.Sub(builtinFS, "builtin/xhs"); err == nil {
		if m, merr := readManifestFromFS(sub, true, ""); merr == nil {
			xhsPNG = m.PNGBytes
			xhsCaps = slices.Clone(m.Capabilities)
			if strings.TrimSpace(m.Version) != "" {
				xhsVer = strings.TrimSpace(m.Version)
			}
		}
	}
	var wxrPNG []byte
	var wxrCaps []string
	wxrVer := "0.1.0"
	if sub, err := fs.Sub(builtinFS, "builtin/weread"); err == nil {
		if m, merr := readManifestFromFS(sub, true, ""); merr == nil {
			wxrPNG = m.PNGBytes
			wxrCaps = slices.Clone(m.Capabilities)
			if strings.TrimSpace(m.Version) != "" {
				wxrVer = strings.TrimSpace(m.Version)
			}
		}
	}
	var ha Manifest
	if sub, err := fs.Sub(builtinFS, "builtin/hanime"); err == nil {
		ha, _ = readManifestFromFS(sub, true, "")
	}
	var zhPNG []byte
	var zhCaps []string
	zhVer := "0.1.0"
	if sub, err := fs.Sub(builtinFS, "builtin/zhihu"); err == nil {
		if m, merr := readManifestFromFS(sub, true, ""); merr == nil {
			zhPNG = m.PNGBytes
			zhCaps = slices.Clone(m.Capabilities)
			if strings.TrimSpace(m.Version) != "" {
				zhVer = strings.TrimSpace(m.Version)
			}
		}
	}
	var twPNG []byte
	var twCaps []string
	twVer := "0.1.0"
	if sub, err := fs.Sub(builtinFS, "builtin/twitter"); err == nil {
		if m, merr := readManifestFromFS(sub, true, ""); merr == nil {
			twPNG = m.PNGBytes
			twCaps = slices.Clone(m.Capabilities)
			if strings.TrimSpace(m.Version) != "" {
				twVer = strings.TrimSpace(m.Version)
			}
		}
	}
	var insPNG []byte
	var insCaps []string
	insVer := "0.1.4"
	if sub, err := fs.Sub(builtinFS, "builtin/ins"); err == nil {
		if m, merr := readManifestFromFS(sub, true, ""); merr == nil {
			insPNG = m.PNGBytes
			insCaps = slices.Clone(m.Capabilities)
			if strings.TrimSpace(m.Version) != "" {
				insVer = strings.TrimSpace(m.Version)
			}
		}
	}
	var comicPNG []byte
	var comicCaps []string
	comicVer := "0.1.0"
	if sub, err := fs.Sub(builtinFS, "builtin/comic"); err == nil {
		if m, merr := readManifestFromFS(sub, true, ""); merr == nil {
			comicPNG = m.PNGBytes
			comicCaps = slices.Clone(m.Capabilities)
			if strings.TrimSpace(m.Version) != "" {
				comicVer = strings.TrimSpace(m.Version)
			}
		}
	}
	var embyPNG []byte
	var embyCaps []string
	embyVer := "0.1.0"
	if sub, err := fs.Sub(builtinFS, "builtin/emby"); err == nil {
		if m, merr := readManifestFromFS(sub, true, ""); merr == nil {
			embyPNG = m.PNGBytes
			embyCaps = slices.Clone(m.Capabilities)
			if strings.TrimSpace(m.Version) != "" {
				embyVer = strings.TrimSpace(m.Version)
			}
		}
	}
	var jfPNG []byte
	var jfCaps []string
	jfVer := "0.1.0"
	if sub, err := fs.Sub(builtinFS, "builtin/jellyfin"); err == nil {
		if m, merr := readManifestFromFS(sub, true, ""); merr == nil {
			jfPNG = m.PNGBytes
			jfCaps = slices.Clone(m.Capabilities)
			if strings.TrimSpace(m.Version) != "" {
				jfVer = strings.TrimSpace(m.Version)
			}
		}
	}
	var davPNG []byte
	var davCaps []string
	davVer := "0.1.0"
	if sub, err := fs.Sub(builtinFS, "builtin/webdav"); err == nil {
		if m, merr := readManifestFromFS(sub, true, ""); merr == nil {
			davPNG = m.PNGBytes
			davCaps = slices.Clone(m.Capabilities)
			if strings.TrimSpace(m.Version) != "" {
				davVer = strings.TrimSpace(m.Version)
			}
		}
	}
	var rdPNG []byte
	var rdCaps []string
	rdVer := "0.1.0"
	if sub, err := fs.Sub(builtinFS, "builtin/reddit"); err == nil {
		if m, merr := readManifestFromFS(sub, true, ""); merr == nil {
			rdPNG = m.PNGBytes
			rdCaps = slices.Clone(m.Capabilities)
			if strings.TrimSpace(m.Version) != "" {
				rdVer = strings.TrimSpace(m.Version)
			}
		}
	}
	var acfunPNG []byte
	var acfunCaps []string
	acfunVer := "0.1.0"
	if sub, err := fs.Sub(builtinFS, "builtin/acfun"); err == nil {
		if m, merr := readManifestFromFS(sub, true, ""); merr == nil {
			acfunPNG = m.PNGBytes
			acfunCaps = slices.Clone(m.Capabilities)
			if strings.TrimSpace(m.Version) != "" {
				acfunVer = strings.TrimSpace(m.Version)
			}
		}
	}
	kj, _, _ := embeddedSeedPlugin("kanju", "")
	items := []MarketItem{
		{
			ID:            "dongpian",
			Name:          "MyDongpian",
			Label:         "懂片帝",
			LabelEn:       "Dongpian",
			Version:       dpVer,
			Author:        "MyDouyin Official",
			Description:   "聚合电影、剧集、动漫、综艺、竖屏短剧与追剧周表，支持自然语言 AI 剧情找片与多线路弹幕播放",
			DescriptionEn: "Movies, series, anime, variety, vertical short dramas, release schedule, streaming AI plot finder, and multi-line danmaku",
			Group:         GroupVODDrama,
			AccentColor:   "#6366F1",
			Capabilities:  dpCaps,
			Tags:          []string{"官方精选", "AI 找片", "竖屏短剧", "追剧周表", "弹幕"},
			TagsEn:        []string{"Official", "AI Finder", "Short Dramas", "Schedule", "Danmaku"},
			DownloadURL:   "https://raw.githubusercontent.com/margbug01/mydouyin-plugins/main/dist/dongpian-" + dpVer + ".mdp",
			Official:      true,
			IconPNG:       dpPNG,
		},
		{
			ID:            "kanju",
			Name:          "MyKanju",
			Label:         "看剧AI",
			LabelEn:       "Kanju AI",
			Version:       kj.Version,
			Author:        "MyDouyin Official",
			Description:   "看剧AI 的电影、剧集、动漫、综艺与短剧：每周追剧表、片库筛选与搜索、多线路播放、弹幕和链接直开，免登录，入口打不开时自动换线路域名",
			DescriptionEn: "Movies, series, anime, variety and short dramas from Kanju AI: weekly release schedules, library filters and search, multi-line playback, danmaku and direct links, with no sign-in and automatic fallback to another domain",
			Group:         GroupVODDrama,
			AccentColor:   "#D97706",
			Capabilities:  kj.Capabilities,
			Tags:          []string{"官方精选", "追剧周表", "影视", "短剧", "多线路", "弹幕"},
			TagsEn:        []string{"Official", "Schedule", "Movies & TV", "Short Dramas", "Multi-Line", "Danmaku"},
			DownloadURL:   "https://raw.githubusercontent.com/margbug01/mydouyin-plugins/main/dist/kanju-" + kj.Version + ".mdp",
			Official:      true,
			IconPNG:       kj.PNGBytes,
		},
		{
			ID:            "radio",
			Name:          "MyRadio",
			Label:         "网络电台",
			LabelEn:       "Radio",
			Version:       radioVer,
			Author:        "MyDouyin Official",
			Description:   "聚合全球网络电台与直播广播（Radio Browser），支持华语电台、音乐流派、新闻资讯与全球广播按地区筛选收听",
			DescriptionEn: "Global live internet radio directory powered by Radio Browser with Chinese, music, news, and country channels",
			Group:         GroupReadListen,
			AccentColor:   "#0EA5E9",
			Capabilities:  radioCaps,
			Tags:          []string{"官方精选", "网络电台", "全球广播", "音乐电台", "直播音频"},
			TagsEn:        []string{"Official", "Internet Radio", "Global FM", "Music", "Live Audio"},
			DownloadURL:   "https://raw.githubusercontent.com/margbug01/mydouyin-plugins/main/dist/radio-" + radioVer + ".mdp",
			Official:      true,
			IconPNG:       radioPNG,
		},
		{
			ID:            "cctv",
			Name:          "MyTVLive",
			Label:         "电视直播",
			LabelEn:       "Live TV",
			Version:       cctvVer,
			Author:        "MyDouyin Official",
			Description:   "央视官方直播、全国卫视（央视频官方源）与荔枝网广东地方台/广播，含 EPG 节目单、正在播出提示、多清晰度线路与实时节目搜索",
			DescriptionEn: "Official CCTV channels, national satellite TV via Yangshipin, and GDTV/Lizhi Guangdong TV and radio with EPG and multi-quality lines",
			Group:         GroupLiveHub,
			AccentColor:   "#C8281E",
			Capabilities:  cctvCaps,
			Tags:          []string{"官方精选", "电视直播", "央视", "卫视", "广东台", "EPG 节目单"},
			TagsEn:        []string{"Official", "Live TV", "CCTV", "Satellite TV", "GDTV", "EPG Guide"},
			DownloadURL:   "https://raw.githubusercontent.com/margbug01/mydouyin-plugins/main/dist/cctv-" + cctvVer + ".mdp",
			Official:      true,
			IconPNG:       cctvPNG,
		},
		{
			ID:            "xhs",
			Name:          "MyXHS",
			Label:         "小红书",
			LabelEn:       "Xiaohongshu",
			Version:       xhsVer,
			Author:        "MyDouyin Official",
			Description:   "小红书图文与视频笔记：推荐/频道信息流、综合与视频搜索、图文图集浏览、视频多码率播放，支持扫码登录与 Cookie 导入",
			DescriptionEn: "Xiaohongshu (RED) image-and-video notes: recommended feed and category channels, search with sort and type filters, gallery reader, multi-bitrate playback, QR login and cookie import",
			Group:         GroupVideoCommunity,
			AccentColor:   "#FF2442",
			Capabilities:  xhsCaps,
			Tags:          []string{"官方精选", "小红书", "图文笔记", "视频笔记", "扫码登录"},
			TagsEn:        []string{"Official", "Xiaohongshu", "RED Notes", "Video Notes", "QR Login"},
			DownloadURL:   "https://raw.githubusercontent.com/margbug01/mydouyin-plugins/main/dist/xhs-" + xhsVer + ".mdp",
			Official:      true,
			IconPNG:       xhsPNG,
		},
		{
			ID:            "weread",
			Name:          "MyWXRead",
			Label:         "微信读书",
			LabelEn:       "WeRead",
			Version:       wxrVer,
			Author:        "MyDouyin Official",
			Description:   "微信读书：微信扫码登录，书架与阅读进度和网页/App 同步，榜单分类与搜索，EPUB/TXT 正文与插图，付费章试读，书评",
			DescriptionEn: "WeChat Read: WeChat QR sign-in, shelf and reading progress synced with the web and app, rankings, categories and search, EPUB/TXT chapters with pictures, paid-chapter previews, book reviews",
			Group:         GroupReadListen,
			AccentColor:   "#1B6FF2",
			Capabilities:  wxrCaps,
			Tags:          []string{"官方精选", "微信读书", "电子书", "进度同步", "扫码登录", "书评"},
			TagsEn:        []string{"Official", "WeRead", "Ebooks", "Progress Sync", "QR Login", "Reviews"},
			DownloadURL:   "https://raw.githubusercontent.com/margbug01/mydouyin-plugins/main/dist/weread-" + wxrVer + ".mdp",
			Official:      true,
			IconPNG:       wxrPNG,
		},
		{
			ID: ha.ID, Name: ha.Name, Label: ha.Label, LabelEn: ha.Label,
			Version: ha.Version, Group: GroupVODDrama, AccentColor: ha.AccentColor,
			Capabilities: ha.Capabilities, IconPNG: ha.PNGBytes, Author: "Puffin", Official: true, // bundled: only official items install from the app itself
			Description:   "成人限定 · 独立影视插件，支持搜索与多画质播放。日本线路不可用，远程需单独设置。",
			DescriptionEn: "Adults only. Separate video catalog, search and quality selection. Requires a supported region and a separate remote setting.",
			Tags:          []string{"18+", "影视剧集"}, TagsEn: []string{"18+", "Video"},
		}, {
			ID:            "zhihu",
			Name:          "MyZhihu",
			Label:         "知乎",
			LabelEn:       "Zhihu",
			Version:       zhVer,
			Author:        "MyDouyin Official",
			Description:   "知乎问答、热榜、专栏长文、想法图集与知乎视频：免登录看全站热榜，支持多回答目录阅读、高清插图、视频播放、评论互动与扫码/Cookie 登录",
			DescriptionEn: "Zhihu Q&A, Hot List, Zhuanlan articles, Pin photo galleries, and ZVideos: guest hot list, multi-answer chapter reader with HD images, MP4 playback, comments, interactions, and QR/Cookie sign-in",
			Group:         GroupReadListen,
			AccentColor:   "#1772F6",
			Capabilities:  zhCaps,
			Tags:          []string{"官方精选", "知乎", "热榜", "问答专栏", "知乎视频", "扫码登录"},
			TagsEn:        []string{"Official", "Zhihu", "Hot List", "Q&A & Columns", "ZVideo", "QR Login"},
			DownloadURL:   "https://raw.githubusercontent.com/margbug01/mydouyin-plugins/main/dist/zhihu-" + zhVer + ".mdp",
			Official:      true,
			IconPNG:       zhPNG,
		},
		{
			ID:            "twitter",
			Name:          "MyTwitter",
			Label:         "推特",
			LabelEn:       "X (Twitter)",
			Version:       twVer,
			Author:        "MyDouyin Official",
			Description:   "X (Twitter) 推文与视频时间线：免登录浏览热门趋势与话题，支持内置网页登录与 Cookie 导入，含为你推荐/正在关注/书签/个人资料、蓝V认证、Grok 自动翻译、转推与引用、文章卡片及评论互动",
			DescriptionEn: "X (Twitter) posts and video timeline: guest trending and topics, built-in WebView and Cookie sign-in, For You, Following, Bookmarks, Profile, verified badges, Grok auto-translation, retweets, articles, and replies",
			Group:         GroupVideoCommunity,
			AccentColor:   "#1D9BF0",
			Capabilities:  twCaps,
			Tags:          []string{"官方精选", "推特", "X", "时间线", "视频推文", "自动翻译"},
			TagsEn:        []string{"Official", "Twitter", "X", "Timeline", "Video Posts", "Auto-Translate"},
			DownloadURL:   "https://raw.githubusercontent.com/margbug01/mydouyin-plugins/main/dist/twitter-" + twVer + ".mdp",
			Official:      true,
			IconPNG:       twPNG,
		},
		{
			ID:            "ins",
			Name:          "MyIns",
			Label:         "Instagram",
			LabelEn:       "Instagram",
			Version:       insVer,
			Author:        "MyDouyin Official",
			Description:   "Instagram 图文、多图轮播与 Reels 短视频：推荐与分类瀑布流、博主主页、关键词与话题搜索、无损原图浏览、多码率视频播放、评论互动与网页/Cookie 登录",
			DescriptionEn: "Instagram photos, carousels, and Reels: masonry waterfall feeds, discovery channels, creator profiles, search, full-resolution gallery viewer, multi-bitrate video playback, comments, interactions, and Web/Cookie sign-in",
			Group:         GroupVideoCommunity,
			AccentColor:   "#E1306C",
			Capabilities:  insCaps,
			Tags:          []string{"官方精选", "Instagram", "图文轮播", "Reels", "博主主页", "瀑布流"},
			TagsEn:        []string{"Official", "Instagram", "Carousels", "Reels", "Profiles", "Waterfall"},
			DownloadURL:   "https://raw.githubusercontent.com/margbug01/mydouyin-plugins/main/dist/ins-" + insVer + ".mdp",
			Official:      true,
			IconPNG:       insPNG,
		},
		{
			ID:            "comic",
			Name:          "MyComic",
			Label:         "漫画",
			LabelEn:       "Comics",
			Version:       comicVer,
			Author:        "MyDouyin Official",
			Description:   "聚合漫画阅读器：支持订阅 Venera 漫源仓库与第三方 .js 漫画源，跨源搜索、统一追更书架、条漫瀑布流与日漫页漫阅读，支持图片反混淆解密",
			DescriptionEn: "Multi-source comic reader supporting Venera JS comic source repos, cross-source search, unified bookshelf, vertical webtoon and RTL/LTR paged reading, and image descrambling",
			Group:         GroupReadListen,
			AccentColor:   "#F97316",
			Capabilities:  comicCaps,
			Tags:          []string{"官方精选", "漫画", "Venera 漫源", "条漫", "页漫", "追更书架"},
			TagsEn:        []string{"Official", "Comics", "Venera Sources", "Webtoon", "Manga", "Bookshelf"},
			DownloadURL:   "https://raw.githubusercontent.com/margbug01/mydouyin-plugins/main/dist/comic-" + comicVer + ".mdp",
			Official:      true,
			IconPNG:       comicPNG,
		},
		{
			ID:            "emby",
			Name:          "MyEmby",
			Label:         "Emby",
			LabelEn:       "Emby",
			Version:       embyVer,
			Author:        "MyDouyin Official",
			Description:   "纯原生 Emby 媒体库客户端：支持账号密码与 API 密钥直连、继续观看/接下来播放与动态媒体库频道、多版本 4K 原片直连与转码回退、外挂多语言特效字幕、多音轨切换、弹弹play 弹幕匹配、TMDB 元数据补全与播放进度双向同步",
			DescriptionEn: "Native Emby client with password & API key auth, Continue Watching, Next Up, dynamic library channels, multi-version 4K DirectPlay & HLS transcode fallback, external multi-format subtitles, multi-audio tracks, Dandanplay danmaku, TMDB enrichment, and playback progress sync",
			Group:         GroupVODDrama,
			AccentColor:   "#52B54B",
			Capabilities:  embyCaps,
			Tags:          []string{"官方精选", "Emby", "NAS 媒体库", "原片直连", "弹幕", "进度同步"},
			TagsEn:        []string{"Official", "Emby", "NAS Media", "DirectPlay", "Danmaku", "Progress Sync"},
			DownloadURL:   "https://raw.githubusercontent.com/margbug01/mydouyin-plugins/main/dist/emby-" + embyVer + ".mdp",
			Official:      true,
			IconPNG:       embyPNG,
		},
		{
			ID:            "jellyfin",
			Name:          "MyJellyfin",
			Label:         "Jellyfin",
			LabelEn:       "Jellyfin",
			Version:       jfVer,
			Author:        "MyDouyin Official",
			Description:   "纯原生 Jellyfin 媒体库客户端：支持账号密码与 API 密钥及 Quick Connect 直连（兼容 10.8 至 10.11+）、继续观看/接下来播放与动态媒体库频道、多版本 4K 原片直连与 HLS 转码回退、外挂多语言字幕、多音轨切换、弹弹play 弹幕匹配、TMDB 元数据补全与播放进度双向同步",
			DescriptionEn: "Native Jellyfin client (10.8–10.11+) with password, API key & Quick Connect auth, Continue Watching, Next Up, dynamic library channels, multi-version 4K DirectPlay & HLS transcode fallback, external multi-format subtitles, multi-audio tracks, Dandanplay danmaku, TMDB enrichment, and playback progress sync",
			Group:         GroupVODDrama,
			AccentColor:   "#00A4DC",
			Capabilities:  jfCaps,
			Tags:          []string{"官方精选", "Jellyfin", "NAS 媒体库", "Quick Connect", "原片直连", "弹幕", "进度同步"},
			TagsEn:        []string{"Official", "Jellyfin", "NAS Media", "Quick Connect", "DirectPlay", "Danmaku", "Progress Sync"},
			DownloadURL:   "https://raw.githubusercontent.com/margbug01/mydouyin-plugins/main/dist/jellyfin-" + jfVer + ".mdp",
			Official:      true,
			IconPNG:       jfPNG,
		},
		{
			ID:            "webdav",
			Name:          "MyWebDAV",
			Label:         "网盘影视",
			LabelEn:       "WebDAV",
			Version:       davVer,
			Author:        "MyDouyin Official",
			Description:   "直接播放 Alist / OpenList 与任意 WebDAV 里的影视：多服务器、文件夹浏览与海报墙、按文件名自动整理剧集和电影、原片直连与 302 直链、同目录外挂字幕、继续观看、可选 TMDB 海报简介与弹弹play 弹幕，服务器不转码，低性能主机也流畅",
			DescriptionEn: "Play films and series straight from Alist, OpenList or any WebDAV server: multiple servers, folder browsing and a poster wall organized from file names, DirectPlay with 302 links, sidecar subtitles, Continue Watching, optional TMDB metadata and Dandanplay danmaku, with no server-side transcoding",
			Group:         GroupVODDrama,
			AccentColor:   "#0D9488",
			Capabilities:  davCaps,
			Tags:          []string{"官方精选", "Alist", "WebDAV", "网盘影视", "原片直连", "弹幕"},
			TagsEn:        []string{"Official", "Alist", "WebDAV", "Cloud Drive", "DirectPlay", "Danmaku"},
			DownloadURL:   "https://raw.githubusercontent.com/margbug01/mydouyin-plugins/main/dist/webdav-" + davVer + ".mdp",
			Official:      true,
			IconPNG:       davPNG,
		},
		{
			ID:            "reddit",
			Name:          "MyReddit",
			Label:         "Reddit",
			LabelEn:       "Reddit",
			Version:       rdVer,
			Author:        "MyDouyin Official",
			Description:   "Reddit 社区信息流与讨论：首页推荐、全站热门、分类与自选 Subreddit、多图图集、v.redd.it 音视频播放、跨站转发、外链卡片、多级嵌套评论排序与投票收藏互动，支持 Cookie 导入与可选 OAuth Token",
			DescriptionEn: "Reddit feeds and discussions: Home, Popular, Explore and pinned Subreddits, full image galleries, v.redd.it HLS/MP4 videos, crossposts, link cards, nested comment trees with sorting, voting/saving/commenting, Cookie import and optional OAuth Bearer token",
			Group:         GroupVideoCommunity,
			AccentColor:   "#FF4500",
			Capabilities:  rdCaps,
			Tags:          []string{"官方精选", "Reddit", "社区讨论", "图集视频", "嵌套评论", "OAuth"},
			TagsEn:        []string{"Official", "Reddit", "Communities", "Media & Video", "Threads", "OAuth"},
			DownloadURL:   "https://raw.githubusercontent.com/margbug01/mydouyin-plugins/main/dist/reddit-" + rdVer + ".mdp",
			Official:      true,
			IconPNG:       rdPNG,
		},
		{
			ID:            "acfun",
			Name:          "MyAcFun",
			Label:         "AcFun",
			LabelEn:       "AcFun",
			Version:       acfunVer,
			Author:        "MyDouyin Official",
			Description:   "AcFun 视频、分区、排行榜与直播，支持多清晰度 HLS/FLV 播放、弹幕、评论、搜索和 ac/直播链接直达",
			DescriptionEn: "AcFun videos, categories, rankings and live rooms with multi-quality HLS/FLV playback, danmaku, comments, search and direct video/live links",
			Group:         GroupVideoCommunity,
			AccentColor:   "#FD4C5D",
			Capabilities:  acfunCaps,
			Tags:          []string{"官方精选", "AcFun", "A站", "视频", "直播", "弹幕", "评论"},
			TagsEn:        []string{"Official", "AcFun", "A-Site", "Video", "Live", "Danmaku", "Comments"},
			DownloadURL:   "https://raw.githubusercontent.com/margbug01/mydouyin-plugins/main/dist/acfun-" + acfunVer + ".mdp",
			Official:      true,
			IconPNG:       acfunPNG,
		},
	}
	for i := range items {
		if m, _, ok := embeddedSeedPlugin(items[i].ID, ""); ok {
			items[i].Requires = m.Requires
		}
	}
	return items
}

// NewMarketHTTPClient builds an HTTP client for market index and bundle pulls,
// honoring optional proxyURL, otherwise OS system proxy (Windows Internet
// Settings, macOS scutil, Android runtime proxy) and HTTP(S)_PROXY env vars,
// while bypassing loopback targets. The official plugins come through the
// release mirrors.
func NewMarketHTTPClient(proxyURL string) *http.Client {
	trimmed := strings.TrimSpace(proxyURL)
	if trimmed != "" && !strings.Contains(trimmed, "://") {
		trimmed = "http://" + trimmed
	}
	var resolver netproxy.Resolver
	if trimmed != "" {
		_ = resolver.Set(trimmed)
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DialContext = (&net.Dialer{
		Timeout:   5 * time.Second,
		KeepAlive: 30 * time.Second,
	}).DialContext
	tr.TLSHandshakeTimeout = 5 * time.Second
	tr.ResponseHeaderTimeout = 6 * time.Second
	tr.Proxy = func(req *http.Request) (*url.URL, error) {
		if req == nil || req.URL == nil || isLoopbackHost(req.URL.Hostname()) {
			return nil, nil
		}
		return resolver.Proxy(req)
	}
	return &http.Client{
		Transport: netproxy.WithReleaseMirror(tr),
		Timeout:   marketFetchTimeout,
	}
}

func marketHTTPClient(client *http.Client) *http.Client {
	if client != nil {
		return client
	}
	return NewMarketHTTPClient("")
}

// foldPluginID is id as a case-insensitive file system tells plugin folders
// apart: "Twitter" and "twitter." install over "twitter" on Windows.
func foldPluginID(id string) string {
	return strings.ToLower(strings.ToUpper(strings.TrimRight(strings.TrimSpace(id), " .")))
}

var seedMarketIDs = sync.OnceValue(func() map[string]bool {
	ids := map[string]bool{}
	for _, it := range SeedMarketItems() {
		ids[foldPluginID(it.ID)] = true
	}
	return ids
})

// IsOfficialID reports whether id belongs to a plugin of the built-in official
// catalog, which no other source may update.
func IsOfficialID(id string) bool {
	return seedMarketIDs()[foldPluginID(id)]
}

// testOfficialMarkets are the URLs given to StandInOfficialMarket.
var testOfficialMarkets sync.Map

// StandInOfficialMarket has FetchMarket take indexURL, when it is among its
// extraSources, for the official index, which tests do not reach.
func StandInOfficialMarket(tb testing.TB, indexURL string) {
	testOfficialMarkets.Store(indexURL, true)
	tb.Cleanup(func() { testOfficialMarkets.Delete(indexURL) })
}

// FetchMarket loads the official seed catalog and merges remote MarketIndex
// entries from DefaultMarketURL and any user-configured extraSources. An
// extra source only adds plugins: it cannot replace an official one, nor one
// of a source before it, and its items are never Official.
// SeedMarketItems are always returned so the UI renders even offline, while
// failures on DefaultMarketURL or extraSources are returned to the caller so
// explicit user refreshes can surface the reason instead of silently faking
// a successful refresh.
func FetchMarket(ctx context.Context, client *http.Client, extraSources []string) ([]MarketItem, error) {
	defaultURL := DefaultMarketURL
	if testing.Testing() {
		defaultURL = ""
		for _, src := range extraSources {
			if _, ok := testOfficialMarkets.Load(src); ok {
				defaultURL = src
			}
		}
	}
	return fetchMarketWithDefault(ctx, client, defaultURL, extraSources)
}

func fetchMarketWithDefault(ctx context.Context, client *http.Client, defaultURL string, extraSources []string) ([]MarketItem, error) {
	hc := marketHTTPClient(client)
	items := SeedMarketItems()
	byID := make(map[string]int, len(items))
	official := make(map[string]bool, len(items)) // by foldPluginID
	for i, it := range items {
		key := foldPluginID(it.ID)
		byID[key] = i
		official[key] = true
	}

	mergeOfficial := func(remote []MarketItem) {
		for _, it := range remote {
			it.ID = strings.TrimSpace(it.ID)
			if it.ID == "" || it.ID == HanimeID {
				continue
			}
			it.Source = ""
			it.ReplacesOfficial = false
			key := foldPluginID(it.ID)
			official[key] = true
			if idx, exists := byID[key]; exists {
				prev := items[idx]
				it.Official = it.Official || prev.Official
				if prev.Official && strings.TrimSpace(prev.Version) != "" && strings.TrimSpace(it.Version) != "" &&
					CompareVersions(prev.Version, it.Version) > 0 {
					continue
				}
				if len(it.IconPNG) == 0 {
					it.IconPNG = prev.IconPNG
				}
				if it.LabelEn == "" {
					it.LabelEn = prev.LabelEn
				}
				if it.DescriptionEn == "" {
					it.DescriptionEn = prev.DescriptionEn
				}
				if len(it.TagsEn) == 0 {
					it.TagsEn = prev.TagsEn
				}
				items[idx] = it
			} else {
				byID[key] = len(items)
				items = append(items, it)
			}
		}
	}

	thirdParty := map[string]bool{} // by foldPluginID
	mergeExtra := func(src string, remote []MarketItem) {
		for _, it := range remote {
			it.ID = strings.TrimSpace(it.ID)
			key := foldPluginID(it.ID)
			if key == "" || thirdParty[key] {
				continue
			}
			thirdParty[key] = true
			it.Official = false
			it.Source = src
			if official[key] {
				it.ReplacesOfficial = true
				host := ""
				if u, err := url.Parse(src); err == nil {
					host = u.Host
				}
				log.Printf("plugin market: %q from %s shadows an official plugin ID (marked replacesOfficial)", it.ID, host)
				if idx, exists := byID[key]; exists {
					prev := items[idx]
					if strings.TrimSpace(prev.Version) != "" && strings.TrimSpace(it.Version) != "" &&
						CompareVersions(prev.Version, it.Version) > 0 {
						continue
					}
					if len(it.IconPNG) == 0 {
						it.IconPNG = prev.IconPNG
					}
					if it.LabelEn == "" {
						it.LabelEn = prev.LabelEn
					}
					if it.DescriptionEn == "" {
						it.DescriptionEn = prev.DescriptionEn
					}
					if len(it.TagsEn) == 0 {
						it.TagsEn = prev.TagsEn
					}
					items[idx] = it
				} else {
					byID[key] = len(items)
					items = append(items, it)
				}
				continue
			}
			byID[key] = len(items)
			items = append(items, it)
		}
	}

	var defaultErr error
	if src := strings.TrimSpace(defaultURL); src != "" {
		if idx, err := FetchMarketIndex(ctx, hc, src); err == nil {
			mergeOfficial(idx.Plugins)
		} else {
			defaultErr = err
		}
	}

	var firstExtraErr error
	for _, src := range extraSources {
		src = strings.TrimSpace(src)
		if src == "" || src == defaultURL || src == DefaultMarketURL {
			continue
		}
		idx, err := FetchMarketIndex(ctx, hc, src)
		if err != nil {
			if firstExtraErr == nil {
				firstExtraErr = err
			}
			continue
		}
		mergeExtra(src, idx.Plugins)
	}
	if defaultErr != nil {
		return items, defaultErr
	}
	return items, firstExtraErr
}

// FetchMarketIndex fetches and parses a remote MarketIndex JSON URL.
func FetchMarketIndex(ctx context.Context, client *http.Client, indexURL string) (MarketIndex, error) {
	raw, _, err := fetchURLBytes(ctx, marketHTTPClient(client), indexURL, maxMarketIndexBytes)
	if err != nil {
		return MarketIndex{}, err
	}
	var idx MarketIndex
	if err := json.Unmarshal(raw, &idx); err != nil {
		return MarketIndex{}, fmt.Errorf("plugin market: invalid index JSON from %s: %w", indexURL, err)
	}
	if idx.Plugins == nil {
		return MarketIndex{}, fmt.Errorf("plugin market: %s missing plugins array", indexURL)
	}
	return idx, nil
}

// PullMarketItem pulls a MarketItem's Bundle over HTTP (verifying SHA256 when
// specified), falling back to the embedded official bundle if an official item's
// remote CDN package is temporarily offline or not yet uploaded. An item of
// another source never gets the embedded bundle.
func PullMarketItem(ctx context.Context, client *http.Client, item MarketItem) (Bundle, error) {
	if item.Official {
		if seedM, _, ok := embeddedSeedPlugin(item.ID, ""); ok &&
			strings.TrimSpace(seedM.Version) != "" && strings.TrimSpace(item.Version) != "" &&
			CompareVersions(seedM.Version, item.Version) > 0 {
			if seed, ok := BuiltinBundle(item.ID); ok {
				return seed, nil
			}
		}
	}
	hc := marketHTTPClient(client)
	dl := strings.TrimSpace(item.DownloadURL)
	if dl != "" {
		b, err := pullBundleWithSHA(ctx, hc, dl, item.SHA256)
		if err == nil {
			return b, nil
		}
		if item.Official {
			if seed, ok := BuiltinBundle(item.ID); ok {
				return seed, nil
			}
		}
		return Bundle{}, err
	}
	if item.Official {
		if seed, ok := BuiltinBundle(item.ID); ok {
			return seed, nil
		}
	}
	return Bundle{}, fmt.Errorf("plugin market: %q has no downloadUrl", item.ID)
}

func pullBundleWithSHA(ctx context.Context, client *http.Client, rawURL, wantSHA256 string) (Bundle, error) {
	wantSHA256 = strings.ToLower(strings.TrimSpace(wantSHA256))
	if wantSHA256 == "" {
		return PullBundleFromURL(ctx, client, rawURL)
	}
	raw, _, err := fetchURLBytes(netproxy.ExpectSHA256(ctx, wantSHA256), client, rawURL, maxBundleArchiveBytes)
	if err != nil {
		return Bundle{}, err
	}
	sum := sha256.Sum256(raw)
	if got := hex.EncodeToString(sum[:]); got != wantSHA256 {
		return Bundle{}, fmt.Errorf("plugin: sha256 mismatch for %s (got %s, want %s)", rawURL, got, wantSHA256)
	}
	return BundleFromZipBytes(raw)
}

// PullBundleFromURL downloads and packages a plugin Bundle from:
//  1. A .zip or .mdp HTTP(S) archive URL
//  2. A GitHub repository or subdirectory URL (https://github.com/owner/repo[/tree/ref/dir])
//  3. A direct manifest.json HTTP(S) URL (fetching entry script and icons relative to it)
func PullBundleFromURL(ctx context.Context, client *http.Client, rawURL string) (Bundle, error) {
	hc := marketHTTPClient(client)
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return Bundle{}, errors.New("plugin: empty URL")
	}
	u, err := url.Parse(trimmed)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return Bundle{}, fmt.Errorf("plugin: invalid HTTP(S) URL %q", trimmed)
	}

	if strings.EqualFold(u.Hostname(), "github.com") {
		if b, handled, gerr := pullFromGitHubURL(ctx, hc, u); handled {
			return b, gerr
		}
	}

	data, ct, err := fetchURLBytes(ctx, hc, trimmed, maxBundleArchiveBytes)
	if err != nil {
		return Bundle{}, err
	}

	// Detect ZIP / MDP archive by magic header PK\x03\x04 or file extension.
	lowerPath := strings.ToLower(u.Path)
	if (len(data) >= 4 && bytes.Equal(data[:4], []byte{'P', 'K', 3, 4})) ||
		strings.HasSuffix(lowerPath, ".zip") || strings.HasSuffix(lowerPath, ".mdp") ||
		strings.Contains(strings.ToLower(ct), "zip") {
		return BundleFromZipBytes(data)
	}

	// Otherwise treat as manifest.json (or a base directory URL containing manifest.json).
	manifestURL := u
	manifestRaw := data
	var m Manifest
	if err := json.Unmarshal(bytes.TrimSpace(manifestRaw), &m); err != nil || strings.TrimSpace(m.ID) == "" {
		// Try appending /manifest.json when user pasted a directory URL.
		dirURL := *u
		if !strings.HasSuffix(dirURL.Path, "/") {
			dirURL.Path += "/"
		}
		candURL, _ := dirURL.Parse("manifest.json")
		mdata, _, merr := fetchURLBytes(ctx, hc, candURL.String(), maxBundleFileBytes)
		if merr != nil {
			return Bundle{}, fmt.Errorf("plugin: URL did not return a .zip/.mdp archive or valid manifest.json: %w", err)
		}
		if jerr := json.Unmarshal(bytes.TrimSpace(mdata), &m); jerr != nil || strings.TrimSpace(m.ID) == "" {
			return Bundle{}, fmt.Errorf("plugin: invalid remote manifest.json: %w", jerr)
		}
		manifestURL = candURL
		manifestRaw = mdata
	}
	m.ID = strings.TrimSpace(m.ID)
	if err := validatePluginID(m.ID); err != nil {
		return Bundle{}, err
	}

	files := map[string][]byte{}
	entryCandidates := defaultEntryCandidates
	if e := strings.TrimSpace(m.Entry); e != "" {
		entryCandidates = []string{e}
	}
	var foundEntry bool
	for _, cand := range entryCandidates {
		clean, cerr := cleanPluginRelPath(cand)
		if cerr != nil {
			continue
		}
		ref, rerr := manifestURL.Parse(clean)
		if rerr != nil {
			continue
		}
		scriptBytes, _, ferr := fetchURLBytes(ctx, hc, ref.String(), maxBundleFileBytes)
		if ferr == nil {
			files[clean] = scriptBytes
			foundEntry = true
			break
		}
	}
	if !foundEntry {
		return Bundle{}, fmt.Errorf("plugin %s: could not fetch entry script relative to %s", m.ID, manifestURL.String())
	}

	for _, asset := range []string{m.Icon, m.IconPNG} {
		asset = strings.TrimSpace(asset)
		if asset == "" {
			continue
		}
		clean, cerr := cleanPluginRelPath(asset)
		if cerr != nil {
			continue
		}
		if ref, rerr := manifestURL.Parse(clean); rerr == nil {
			if abytes, _, ferr := fetchURLBytes(ctx, hc, ref.String(), maxBundleFileBytes); ferr == nil {
				files[clean] = abytes
			}
		}
	}
	return Bundle{
		ID:           m.ID,
		ManifestJSON: manifestRaw,
		Files:        files,
	}, nil
}

func pullFromGitHubURL(ctx context.Context, client *http.Client, u *url.URL) (Bundle, bool, error) {
	var segs []string
	for _, s := range strings.Split(strings.Trim(u.Path, "/"), "/") {
		if s != "" {
			segs = append(segs, s)
		}
	}
	if len(segs) < 2 {
		return Bundle{}, false, nil
	}
	// Let /releases/download/... or /archive/... go through normal archive download.
	if len(segs) >= 3 && (segs[2] == "releases" || segs[2] == "archive" || segs[2] == "raw") {
		return Bundle{}, false, nil
	}
	owner := segs[0]
	repo := strings.TrimSuffix(segs[1], ".git")
	var refs []string
	var subdir string
	switch {
	case len(segs) == 2:
		refs = []string{"refs/heads/main", "refs/heads/master"}
	case len(segs) >= 4 && segs[2] == "tree":
		refs = []string{segs[3]}
		if len(segs) > 4 {
			subdir = strings.Join(segs[4:], "/")
		}
	default:
		return Bundle{}, false, nil
	}

	var lastErr error
	for _, ref := range refs {
		zipURL := fmt.Sprintf("https://codeload.github.com/%s/%s/zip/%s", owner, repo, ref)
		data, _, err := fetchURLBytes(ctx, client, zipURL, maxBundleArchiveBytes)
		if err != nil {
			lastErr = err
			continue
		}
		b, berr := bundleFromZipBytesSubdir(data, subdir)
		return b, true, berr
	}
	return Bundle{}, true, fmt.Errorf("plugin: pull GitHub %s/%s failed: %w", owner, repo, lastErr)
}

func fetchURLBytes(ctx context.Context, client *http.Client, targetURL string, maxBytes int64) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", "MyDouyin-PluginMarket/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("HTTP %d from %s", resp.StatusCode, targetURL)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, "", err
	}
	if int64(len(data)) > maxBytes {
		return nil, "", fmt.Errorf("response from %s exceeds %d bytes", targetURL, maxBytes)
	}
	return data, resp.Header.Get("Content-Type"), nil
}

// CompareVersions returns 1 if a > b, -1 if a < b, and 0 if equal (dotted ints).
func CompareVersions(a, b string) int {
	pa := parseVerParts(a)
	pb := parseVerParts(b)
	n := max(len(pa), len(pb))
	for i := range n {
		var va, vb int
		if i < len(pa) {
			va = pa[i]
		}
		if i < len(pb) {
			vb = pb[i]
		}
		if va > vb {
			return 1
		}
		if va < vb {
			return -1
		}
	}
	return 0
}

func parseVerParts(v string) []int {
	v = strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(v), "v"), "V")
	if idx := strings.IndexAny(v, "-+"); idx >= 0 {
		v = v[:idx]
	}
	if v == "" {
		return nil
	}
	parts := strings.Split(v, ".")
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		n, _ := strconv.Atoi(strings.TrimSpace(p))
		out = append(out, n)
	}
	return out
}
