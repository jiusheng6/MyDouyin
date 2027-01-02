package plugin

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"
)

const (
	sdkTypesFile  = "mydouyin-plugin.d.ts"
	sdkSchemaFile = "manifest.schema.json"
	sdkMatrixFile = "compat-matrix.json"

	manifestSchemaURL = "https://raw.githubusercontent.com/margbug01/MyDouyin/main/sdk/" + sdkSchemaFile
	sdkUpdateCommand  = "go test ./internal/plugin -run TestPluginSDKArtifactsInSync -update-sdk"
)

// sdkArtifacts writes the files of sdk/ from the plugin interface itself, by
// file name. What reflection cannot see (argument names, enumerations, notes)
// is in the tables below, and one that names nothing real is an error.
func sdkArtifacts() (map[string][]byte, error) {
	types, err := sdkTypes()
	if err != nil {
		return nil, err
	}
	schema, err := sdkManifestSchema()
	if err != nil {
		return nil, err
	}
	matrix, err := sdkCompatMatrix()
	if err != nil {
		return nil, err
	}
	return map[string][]byte{sdkTypesFile: types, sdkSchemaFile: schema, sdkMatrixFile: matrix}, nil
}

// sdkHook is one hook as a script sees it. The result type is that of fn, the
// method that calls the hook; params are the arguments fn passes.
type sdkHook struct {
	name   string
	fn     any
	params []string
	doc    string
}

var sdkHooks = []sdkHook{
	{"channels", (*scriptInstance).Channels, nil, "频道随登录态等变化时才需要，不导出就用 manifest.json 的 channels。"},
	{"homeFeed", (*scriptInstance).HomeFeed, []string{"cursor: string"}, "首页。首次 cursor 为空，之后是上次返回的 next_cursor。"},
	{"browseCatalog", (*scriptInstance).BrowseCatalog, []string{"query: BrowseQuery"}, "频道列表、分类筛选和搜索。"},
	{"suggest", (*scriptInstance).Suggest, []string{"prefix: string"}, "搜索联想。"},
	{"shortDramaFeed", (*scriptInstance).ShortDramaFeed, []string{"sort: string", "cursor: string", "limit: number"}, "竖屏连播列表，kind 为 short_feed 的频道也用它。"},
	{"watchCalendar", (*scriptInstance).WatchCalendar, []string{"kind: string"}, "追剧日历。"},
	{"detail", (*scriptInstance).Detail, []string{"variantId: string"}, "作品详情，variantId 是卡片的 id。"},
	{"episodes", (*scriptInstance).Episodes, []string{"variantId: string", "offset: number", "limit: number"}, "分页选集，也是阅读器和漫画的目录。"},
	{"allEpisodes", (*scriptInstance).AllEpisodes, []string{"variantId: string"}, "一次返回全部选集，不导出时主程序用 episodes 翻页取全。"},
	{"resolveEpisode", (*scriptInstance).ResolveEpisode, []string{"episodeToken: string"}, "列出一集的线路。"},
	{"resolveLine", (*scriptInstance).ResolveLine, []string{"ticket: string"}, "解析 resolve_required 的线路。"},
	{"resolvePlayable", (*scriptInstance).ResolvePlayable, []string{"episodeToken: string", "preferredProviderId: string"}, "返回可以直接播放的地址。"},
	{"transcript", (*scriptInstance).Transcript, []string{"episodeToken: string"}, "播客或音频节目的文字稿。"},
	{"danmaku", (*scriptInstance).DanmakuStream, []string{"episodeId: string", "emitBatch: (batch: DanmakuItem[]) => boolean | undefined", "request: DanmakuRequest"}, "弹幕。可以多次调用 emitBatch 先送出一部分；最后返回空数组时，以送出的为准。"},
	{"aiSearch", (*scriptInstance).AISearch, []string{"prompt: string", "emitDelta: (text: string) => void"}, "AI 找片，emitDelta 逐段送出回答。"},
	{"authStatus", (*scriptInstance).AuthStatus, nil, "当前登录状态。"},
	{"importCookie", (*scriptInstance).ImportCookie, []string{"raw: string"}, "用户粘贴的 Cookie。"},
	{"logout", (*scriptInstance).Logout, nil, "退出登录。"},
	{"qrStart", (*scriptInstance).QRSessionStart, nil, "创建登录二维码。"},
	{"qrPoll", (*scriptInstance).QRSessionPoll, []string{"sessionId: string"}, "查询扫码状态。"},
	{"readChapter", (*scriptInstance).ReadChapter, []string{"bookId: string", "itemId: string"}, "正文。itemId 为空时从上次读到的章节开始。"},
	{"saveChapterProgress", (*scriptInstance).SaveChapterProgress, []string{"bookId: string", "itemId: string", "paragraph: number", "offset: number"}, "保存阅读位置，参数逐个传入。"},
	{"chapterNotes", (*scriptInstance).ChapterNotes, []string{"bookId: string", "itemId: string"}, "一章里的划线和想法。"},
	{"addChapterNote", (*scriptInstance).AddChapterNote, []string{"bookId: string", "itemId: string", "paragraph: number", "note: string"}, "note 为空是划线，否则是想法。"},
	{"removeChapterNote", (*scriptInstance).RemoveChapterNote, []string{"noteId: string", "thought: boolean"}, "删除划线或想法。"},
	{"comicChapter", (*scriptInstance).ComicChapter, []string{"bookId: string", "chapterId: string"}, "一话漫画的全部图片。"},
	{"saveComicProgress", (*scriptInstance).SaveComicProgress, []string{"progress: ComicProgress"}, "保存漫画阅读位置。"},
	{"comments", (*scriptInstance).Comments, []string{"workId: string", "cursor: string", "rootCommentId: string", "replyCursor: string", "avatarsLater: boolean"}, "评论。rootCommentId 不为空时返回这条评论的回复，放在 replies。avatarsLater 为 true 时可以先不带头像，用 avatars_cursor 补。"},
	{"postComment", (*scriptInstance).PostComment, []string{"workId: string", "text: string", "targetCommentId: string"}, "发表评论，targetCommentId 不为空时是回复。"},
	{"interact", (*scriptInstance).Interact, []string{"workId: string", "action: InteractAction", "on: boolean"}, "点赞、收藏、关注等，on 为 false 是取消。"},
	{"collectionBoards", (*scriptInstance).CollectionBoards, nil, "用户的收藏夹，要和 collectToBoard 一起导出。"},
	{"collectToBoard", (*scriptInstance).CollectToBoard, []string{"workId: string", "boardId: string"}, "收藏到指定收藏夹。"},
	{"imageHeaders", (*scriptInstance).imageHeaders, []string{"rawUrl: string"}, "返回拉取自建服务器图片所需的请求头（仅限用户配置的服务器来源）。"},
	{"emojis", (*scriptInstance).Emojis, nil, "站内表情：名字对应图片地址。"},
	{"userProfile", (*scriptInstance).UserProfile, []string{"userId: string"}, "用户主页的头部资料。"},
	{"translate", (*scriptInstance).Translate, []string{"targetId: string", "destLang: string"}, "翻译帖子或评论，用户简介的 targetId 是 profile:<id>。"},
	{"settingsSchema", (*scriptInstance).SettingsSchema, nil, "插件设置页。"},
	{"callAction", (*scriptInstance).CallAction, []string{"actionId: string", "payload: Record<string, string>"}, "设置页里的按钮和开关。"},
	{"reportPlayProgress", (*scriptInstance).ReportPlayProgress, []string{"event: PlayProgressEvent"}, "播放开始、进度、暂停和停止。"},
	{"watchHistory", (*scriptInstance).WatchHistory, nil, "登录账号在站点上的观看记录，最近的在前。登录后和回到插件时并入本机的「继续观看」。"},
}

// sdkHostMethods words the functions of hostGlobals for a script.
var sdkHostMethods = []struct{ name, signature, doc string }{
	{"config", "(): HostConfig", "当前网络配置。"},
	{"env", "(): HostEnv", "主程序的版本、平台和支持的能力。"},
	{"supports", "(feature: HostFeature | (string & {})): boolean", "当前主程序是否支持某个能力，不认识的名字返回 false。"},
	{"hmacSHA256Hex", "(secret: string, message: string): string", ""},
	{"sha256Hex", "(message: string): string", ""},
	{"md5Hex", "(message: string): string", ""},
	{"toSimplifiedChinese", "(text: string): string", "繁体转简体，不联网。"},
	{"randomHex", "(bytes?: number): string", "随机字节的十六进制，默认 16 字节，最多 4096。"},
	{"episodeLabel", "(season: number, number: number, name: string): string", "各端统一的分集名，season 小于 0 表示未知。"},
	{"nowMillis", "(): number", "当前 Unix 毫秒。"},
	{"sleepMillis", "(ms: number): void", "同步等待，最多 5 秒。"},
	{"kvGet", "(key: string): string | undefined", "读取保存在本机的数据。"},
	{"kvSet", "(key: string, value: string | null | undefined): void", "保存到本机，null 或 undefined 是删除。"},
	{"cacheGet", "(key: string, load?: boolean): string", "读取内存缓存，没有时返回空字符串。load 为 true 时由本次调用负责加载，同时请求这个键的其他调用会等它结束；一次 Hook 只能用一回。"},
	{"cacheSet", "(key: string, value: string): void", "写入内存缓存，最多 40 条；键为空时清空。"},
	{"secretGet", "(key: string): string | undefined", "读取密码、令牌等。"},
	{"secretSet", "(key: string, value: string | null | undefined): void", "保存密码、令牌等，null 或 undefined 是删除。"},
	{"secretDelete", "(key: string): void", ""},
	{"configuredOrigins", "(): string[]", "用户填写并已保存的服务器地址。"},
	{"setConfiguredOrigins", "(origins: string[]): void", "保存用户填写的服务器地址，需要 network.allowConfiguredOrigins。"},
	{"setPendingOrigins", "(origins: string[]): void", "临时放行待验证的地址，需要 network.allowConfiguredOrigins。"},
	{"clearPendingOrigins", "(): void", ""},
	{"getCookieHeader", "(url: string): string", "发往该地址的 Cookie 请求头；网页登录的会话读不到，返回空字符串。"},
	{"importCookie", "(raw: string, targetUrl?: string): void", "把 Cookie 存进插件会话，默认用于 network.baseUrl。"},
	{"clearCookies", "(): void", "清空插件会话的 Cookie。"},
}

// sdkFeatureFields places the features of hostFeatures on what they brought.
var sdkFeatureFields = map[string][]string{
	FeaturePlayer:          {"Manifest.player"},
	FeatureRelated:         {"WorkDetail.related"},
	FeatureMediaTransform:  {"LineOption.media_transform", "ResolvedStream.media_transform"},
	FeaturePosterTransform: {"CatalogCard.poster_transform"},
	FeatureToSimplified:    {"HostAPI.toSimplifiedChinese"},
	FeatureChapterMarkdown: {"ChapterContent.format", "ChapterContent.markdown"},
	FeatureChapterNotes:    {"PluginHooks.chapterNotes", "PluginHooks.addChapterNote", "PluginHooks.removeChapterNote"},
	FeatureWebSign:         {"AuthSpec.webSign"},
	FeatureUserAgent:       {"NetworkPolicy.userAgent"},
	FeatureHomePreload:     {"Manifest.homePreload"},
	FeatureUISlots:         {"ChannelSpec.view", "ChannelSpec.viewOptions", "ChannelSpec.icon", "ChannelSpec.activeIcon"},
	FeatureH5E:             {"HostConfig.cctvH5E"},
}

var sdkDocs = map[string]string{
	"Manifest.$schema":                     "给编辑器用的 JSON Schema 地址，主程序不读。",
	"Manifest.id":                          "唯一标识，也是安装目录名。",
	"Manifest.apiVersion":                  "编写时依据的接口版本，不写按 1 处理。",
	"Manifest.requires":                    "缺了就不能运行的能力，不支持的端会拒绝安装。",
	"Manifest.optionalFeatures":            "有更好、没有也能运行的能力，运行时用 host.supports() 判断。",
	"Manifest.entry":                       "入口脚本，默认依次找 plugin.ts、plugin.js、index.ts、index.js。",
	"Manifest.iconPng":                     "128×128、圆角外透明的 PNG。",
	"Manifest.cardAspect":                  "封面宽高比，如 16:9、3:4、portrait。",
	"Manifest.timeline":                    "layout 为 timeline 时的界面选项，不写就是微博客的样子。",
	"Manifest.profile":                     "layout 为 waterfall 时用户主页的文字。",
	"ProfileSpec.idLabel":                  "账号前面的文字，默认「账号：」。以 @ 开头的账号不加。",
	"ProfileSpec.locationLabel":            "地点前面的文字，默认没有。",
	"ChannelViewOptions.cardStyle":         "如 social、social_home、note、poster、reels。有频道写 social_home 时，搜索、用户主页和帖子详情也用图片社区的样式。",
	"TimelineSpec.handlePrefix":            "用户名前缀，默认 @，论坛可写 u/。",
	"TimelineSpec.showDistinctTitle":       "正文没有重复标题时单独显示标题，默认 true。帖子没有标题的站点写 false。",
	"TimelineSpec.composer":                "登录后在 id 为 home 的频道显示发帖框，默认 true，需要 comment_post。",
	"TimelineSpec.exploreIcon":             "探索频道的图标，search 是放大镜，默认指南针。",
	"TimelineSpec.exploreHeading":          "右侧话题栏的标题，默认「探索频道」。",
	"TimelineSpec.exploreTiles":            "右侧话题栏的条目，value 是探索频道的筛选值。默认用探索频道自己的筛选项。",
	"TimelineSpec.darkAccentColor":         "深色主题下文字和图标用的强调色，如 #FF7849。",
	"TimelineSpec.communityPrefix":         "帖子属于社区（卡片的 area）时写它的前缀，如 r/。社区可以加入。",
	"TimelineSpec.postUrls":                "帖子网址，可用 {id}、{handle}、{community}，取第一个能填全的。不写就没有「复制帖子链接」。",
	"TimelineSpec.postIdPrefixes":          "填 {id} 前要去掉的前缀。",
	"TimelineSpec.voteBar":                 "帖子下面用赞同票，不用点赞和转发。",
	"TimelineSpec.threadReplies":           "回复可以收起，点开不当作帖子。",
	"TimelineSpec.commentSorts":            "评论排序，value 是 comments() 首次收到的 cursor，默认排序写空字符串。",
	"TimelineSpec.embedLinks":              "展开正文里的链接。",
	"TimelineSpec.profileStats":            "用户主页的数字，value 是 fans、follows、posts、liked，第一项也显示在标题栏。",
	"TimelineSpec.hostTranslate":           "站点没有自己的翻译，由主程序翻译。",
	"Manifest.builtin":                     "由主程序设置，插件写了不起作用。",
	"NetworkPolicy.allowedHosts":           "脚本可以访问的域名，支持 *.example.com，不带协议和路径。",
	"NetworkPolicy.allowConfiguredOrigins": "允许访问用户自己填写的服务器地址。",
	"AuthSpec.loginUrl":                    "登录网页，不写用 network.loginUrl。内置网页登录要求它和 network.baseUrl 是同一站点的 https 地址。",
	"AuthSpec.cookieDomains":               "登录后 Cookie 还可能落在的其他站点。",
	"AuthSpec.sessionCookies":              "登录后才有的 Cookie 名，有其中一个就算已登录。",
	"AuthSpec.requiredCookies":             "必须全部都有才算登录完成的 Cookie 名。",
	"AuthSpec.visitorSession":              "没登录的访客也会拿到 sessionCookies 时写 true。",
	"AuthSpec.nativeUserAgent":             "登录页使用系统默认浏览器 UA（例如 Google 登录）。",
	"AuthSpec.popupHosts":                  "网页登录可以跳转的第三方登录域名。",
	"BrowseQuery.kind":                     "频道列表里是频道 id，否则是用户选的分类。",
	"BrowseQuery.page":                     "从 1 开始。",
	"BrowseQuery.filters":                  "其他筛选项。list 是分区「查看全部」或 content_kind 为 list 的卡片打开的列表。",
	"CatalogCard.id":                       "传给 detail() 的标识，不能为空。",
	"CatalogCard.content_kind":             "gallery 按图集打开，list 打开一个列表，episode 是单独一集；其余按作品打开。",
	"CatalogCard.poster_url":               "必须以 http:// 或 https:// 开头。",
	"CatalogCard.poster_aspect":            "封面宽除以高。",
	"CatalogCard.read_at":                  "Unix 毫秒。",
	"FeedSection.more":                     "「查看全部」打开的列表，经 browseCatalog 的 filters.list 传入。",
	"HomeFeed.next_cursor":                 "has_more 为 true 时必填。",
	"EpisodeItem.token":                    "传给 resolveEpisode() 和 resolvePlayable()。",
	"LineOption.resolve_required":          "播放前要先经 resolveLine() 解析。",
	"LineOption.url_kind":                  "如 mp4、hls、audio、live_hls、live_audio。",
	"ResolvedStream.url_kind":              "如 mp4、hls、audio、live_hls、live_audio。",
	"ResolvedStream.headers":               "主程序取流时带的请求头。",
	"DanmakuItem.color":                    "十进制的 0xRRGGBB。",
	"ChapterContent.paragraphs":            "纯文本段落。写了 markdown 也要填，其他端只读它。",
	"ChapterContent.paragraph":             "上次读到的段落。",
	"ChapterContent.progress_at":           "Unix 毫秒。",
	"ChapterImage.index":                   "图片占用的空段落在 paragraphs 里的位置。",
	"ChapterImage.ratio":                   "高除以宽，未知为 0。",
	"ChapterNote.created_at":               "Unix 秒。",
	"ChapterProgress":                      "阅读位置。saveChapterProgress() 收到的是逐个传入的参数，不是这个对象。",
	"ResponseBodyTransform.strip_prefix":   "base64。",
	"ResponseBodyTransform.strip_suffix":   "base64。",
	"WatchRecord.watched_at":               "Unix 毫秒。",
	"HostConfig.userAgent":                 "manifest.json 里写了 network.userAgent 才有。",
}

func sdkHostFeatureNames() []string {
	names := make([]string, len(hostFeatures))
	for i, f := range hostFeatures {
		names[i] = f.name
	}
	return names
}

// sdkEnums lists the fixed choices of string fields. A test holds those of the
// manifest against what checkPolicy accepts.
func sdkEnums() map[string][]string {
	var caps []string
	for _, c := range capHooks {
		if !slices.Contains(caps, c.capability) {
			caps = append(caps, c.capability)
		}
	}
	return map[string][]string{
		"Manifest.group":            {GroupShortVideo, GroupHongguo, GroupVideoCommunity, GroupVODDrama, GroupLiveHub, GroupReadListen},
		"Manifest.layout":           {LayoutWaterfall, LayoutFeed, LayoutTimeline, LayoutVideo},
		"Manifest.capabilities":     caps,
		"Manifest.requires":         sdkHostFeatureNames(),
		"Manifest.optionalFeatures": sdkHostFeatureNames(),
		"NetworkPolicy.proxyPolicy": {"direct", "proxy", "system"},
		"ChannelSpec.kind":          {"shelves", "grid", "short_feed", "calendar", "live"},
		"ChannelSpec.view": {ChannelViewShelves, ChannelViewGrid, ChannelViewMasonry, ChannelViewStream,
			ChannelViewSplitReader, ChannelViewProfile, ChannelViewShortFeed},
		"PlayerSpec.flow":                {PlayerFlowVertical},
		"PlayerSpec.fit":                 {PlayerFitContain, PlayerFitCover},
		"PlayerSpec.title":               {PlayerTitleWrap, PlayerTitleHidden},
		"SettingField.kind":              {SettingKindToggle, SettingKindSelect, SettingKindText, SettingKindPassword, SettingKindButton, SettingKindList},
		"PlayProgressEvent.event":        {PlayEventStart, PlayEventProgress, PlayEventPause, PlayEventStop},
		"QRSessionPoll.status":           {"waiting", "scanned", "confirmed", "expired", "failed"},
		"ChapterContent.format":          {"markdown"},
		"PosterTransform.type":           {"aes-cbc"},
		"PosterTransform.padding":        {"pkcs7", "zero", "nopadding", "none"},
		"ResponseBodyTransform.encoding": {"identity", "base64", "gzip"},
	}
}

// sdkEnumAliases names the choices that are too long to repeat in place.
var sdkEnumAliases = map[string]string{
	"Manifest.capabilities":     "PluginCapability",
	"Manifest.requires":         "HostFeature",
	"Manifest.optionalFeatures": "HostFeature",
}

// sdkLooseTypes are the types whose UnmarshalJSON takes shorter forms too.
var sdkLooseTypes = map[reflect.Type]string{
	reflect.TypeFor[PreviewVideo]():   "string | PreviewVideo",
	reflect.TypeFor[PreviewFrame]():   "string | PreviewFrame",
	reflect.TypeFor[PreviewSprites](): "string | (string | PreviewFrame)[] | PreviewSprites",
}

// sdkNotes hands out the note of each field and remembers which were asked
// for, so that one left on a renamed field is found.
type sdkNotes struct {
	notes map[string][]string
	used  map[string]bool
}

func newSDKNotes() *sdkNotes {
	n := &sdkNotes{notes: map[string][]string{}, used: map[string]bool{}}
	for key, doc := range sdkDocs {
		n.notes[key] = append(n.notes[key], doc)
	}
	for _, f := range hostFeatures {
		note := fmt.Sprintf("能力 %s，桌面 %s 起", f.name, f.since)
		if len(f.platforms) < len(allPlatforms) {
			note += "，仅" + platformLabels(f.platforms)
		}
		note += "。"
		if f.fallback != "" {
			note += f.fallback + "。"
		}
		for _, key := range sdkFeatureFields[f.name] {
			n.notes[key] = append(n.notes[key], note)
		}
	}
	return n
}

func (n *sdkNotes) take(key string) []string {
	n.used[key] = true
	return n.notes[key]
}

func (n *sdkNotes) unused() error {
	for _, key := range slices.Sorted(maps.Keys(n.notes)) {
		if !n.used[key] {
			return fmt.Errorf("plugin sdk: a note is on %s, which does not exist", key)
		}
	}
	return nil
}

type sdkField struct {
	name     string
	typ      reflect.Type
	optional bool
}

// sdkFields lists the JSON fields of struct t, and the structs it embeds.
func sdkFields(t reflect.Type) (fields []sdkField, embedded []reflect.Type) {
	for i := range t.NumField() {
		f := t.Field(i)
		tag := f.Tag.Get("json")
		name, opts, _ := strings.Cut(tag, ",")
		if f.Anonymous && name == "" {
			embedded = append(embedded, f.Type)
			continue
		}
		if !f.IsExported() || tag == "-" {
			continue
		}
		if name == "" {
			name = f.Name
		}
		fields = append(fields, sdkField{name, f.Type, strings.Contains(opts, "omitempty") || strings.Contains(opts, "omitzero")})
	}
	return fields, embedded
}

func sdkIndirect(t reflect.Type) reflect.Type {
	if t.Kind() == reflect.Pointer {
		return t.Elem()
	}
	return t
}

func tsUnion(values []string) string {
	quoted := make([]string, len(values))
	for i, v := range values {
		quoted[i] = fmt.Sprintf("%q", v)
	}
	return strings.Join(quoted, " | ")
}

type tsWriter struct {
	buf   bytes.Buffer
	notes *sdkNotes
	enums map[string][]string
	queue []reflect.Type
}

// typeOf words t in TypeScript and queues the structs it names.
func (w *tsWriter) typeOf(t reflect.Type) string {
	t = sdkIndirect(t)
	switch t.Kind() {
	case reflect.String:
		return "string"
	case reflect.Bool:
		return "boolean"
	case reflect.Int, reflect.Int32, reflect.Int64, reflect.Uint32, reflect.Float64:
		return "number"
	case reflect.Map:
		return "Record<string, " + w.typeOf(t.Elem()) + ">"
	case reflect.Slice:
		if t.Elem().Kind() == reflect.Uint8 {
			return "string"
		}
		elem := w.typeOf(t.Elem())
		if strings.Contains(elem, " ") {
			elem = "(" + elem + ")"
		}
		return elem + "[]"
	case reflect.Struct:
		if !slices.Contains(w.queue, t) {
			w.queue = append(w.queue, t)
		}
		if loose, ok := sdkLooseTypes[t]; ok {
			return loose
		}
		return t.Name()
	}
	panic("plugin sdk: no TypeScript type for " + t.String())
}

func (w *tsWriter) fieldType(key string, t reflect.Type) string {
	values, ok := w.enums[key]
	if !ok {
		return w.typeOf(t)
	}
	union := tsUnion(values)
	if alias := sdkEnumAliases[key]; alias != "" {
		union = alias
	}
	if t.Kind() == reflect.Slice {
		return union + "[]"
	}
	return union
}

func (w *tsWriter) doc(indent string, notes ...string) {
	notes = slices.DeleteFunc(notes, func(s string) bool { return s == "" })
	switch len(notes) {
	case 0:
	case 1:
		fmt.Fprintf(&w.buf, "%s/** %s */\n", indent, notes[0])
	default:
		fmt.Fprintf(&w.buf, "%s/**\n", indent)
		for _, n := range notes {
			fmt.Fprintf(&w.buf, "%s * %s\n", indent, n)
		}
		fmt.Fprintf(&w.buf, "%s */\n", indent)
	}
}

func (w *tsWriter) writeStruct(t reflect.Type) {
	fields, embedded := sdkFields(t)
	w.buf.WriteByte('\n')
	w.doc("", w.notes.take(t.Name())...)
	fmt.Fprintf(&w.buf, "export interface %s ", t.Name())
	for i, e := range embedded {
		if i == 0 {
			w.buf.WriteString("extends ")
		} else {
			w.buf.WriteString(", ")
		}
		w.buf.WriteString(w.typeOf(e))
		if i == len(embedded)-1 {
			w.buf.WriteByte(' ')
		}
	}
	w.buf.WriteString("{\n")
	for _, f := range fields {
		key := t.Name() + "." + f.name
		w.doc("  ", w.notes.take(key)...)
		mark := ""
		if f.optional {
			mark = "?"
		}
		fmt.Fprintf(&w.buf, "  %s%s: %s;\n", f.name, mark, w.fieldType(key, f.typ))
	}
	w.buf.WriteString("}\n")
}

func (w *tsWriter) writeHooks() {
	w.buf.WriteString(`
/** Hook 可以同步返回，也可以返回 Promise。 */
export type Awaitable<T> = T | Promise<T>;

/** 脚本可以导出的全部 Hook，写成 export function，或放在 export default 的对象里。按 capabilities 导出需要的即可。 */
export interface PluginHooks {
`)
	for _, h := range sdkHooks {
		fn := reflect.TypeOf(h.fn)
		result := "void"
		if fn.NumOut() == 2 {
			result = w.typeOf(fn.Out(0))
		}
		params := strings.Join(h.params, ", ")
		for in := range fn.Ins() {
			if in.Kind() == reflect.Struct && strings.Contains(params, ": "+in.Name()) {
				w.typeOf(in)
			}
		}
		notes := []string{h.doc}
		if caps := hookCaps[h.name]; len(caps) > 0 {
			notes = append(notes, "需要在 capabilities 声明 "+strings.Join(caps, " 或 ")+"。")
		}
		w.doc("  ", append(notes, w.notes.take("PluginHooks."+h.name)...)...)
		fmt.Fprintf(&w.buf, "  %s?(%s): Awaitable<%s>;\n", h.name, params, result)
	}
	w.buf.WriteString("}\n")
}

func (w *tsWriter) writeHost() error {
	actual := (&scriptInstance{}).hostGlobals(nil)
	w.doc("  ", w.notes.take("HostConfig.userAgent")...)
	userAgentDoc := w.buf.String()
	w.buf.Reset()
	w.doc("  ", w.notes.take("HostConfig.cctvH5E")...)
	h5eDoc := w.buf.String()
	w.buf.Reset()

	fmt.Fprintf(&w.buf, `
export interface HostConfig {
  baseUrl: string;
  proxyUrl: string;
  direct: boolean;
%s  userAgent?: string;
  hevcAudioProbe?: boolean;
%s  cctvH5E?: boolean;
}

export interface HostEnv {
  /** 主程序支持的接口版本，目前是 %d。 */
  apiVersion: number;
  /** 应用版本，开发版可能为空。 */
  hostVersion: string;
  platform: HostPlatform;
  /** 当前平台支持的能力，按名字排序。 */
  features: HostFeature[];
}

/** 脚本里的全局对象 host。这些函数都是同步的。 */
export interface HostAPI {
`, userAgentDoc, h5eDoc, APIVersion)
	for _, m := range sdkHostMethods {
		if _, ok := actual[m.name]; !ok {
			return fmt.Errorf("plugin sdk: host.%s does not exist", m.name)
		}
		delete(actual, m.name)
		w.doc("  ", append([]string{m.doc}, w.notes.take("HostAPI."+m.name)...)...)
		fmt.Fprintf(&w.buf, "  %s%s;\n", m.name, m.signature)
	}
	if len(actual) > 0 {
		return fmt.Errorf("plugin sdk: sdkHostMethods lacks host.%s", strings.Join(slices.Sorted(maps.Keys(actual)), ", host."))
	}
	w.buf.WriteString("}\n\ndeclare global {\n  const host: HostAPI;\n}\n")
	return nil
}

func sdkTypes() ([]byte, error) {
	w := &tsWriter{notes: newSDKNotes(), enums: sdkEnums()}
	if err := w.writeHost(); err != nil {
		return nil, err
	}
	host := w.buf.String()
	w.buf.Reset()
	w.writeHooks()
	hooks := w.buf.String()
	w.buf.Reset()

	fmt.Fprintf(&w.buf, `// MyDouyin 插件接口（apiVersion %d）的类型定义。
// 由 internal/plugin/sdkgen.go 从主程序代码生成，请勿手改。更新命令：
//   %s

export type HostPlatform = %s;

/** host.supports() 认识的能力，各端支持情况见 compat-matrix.json。 */
export type HostFeature = %s;

export type PluginCapability = %s;

export type InteractAction = %s;
`, APIVersion, sdkUpdateCommand, tsUnion(allPlatforms), tsUnion(sdkHostFeatureNames()), tsUnion(w.enums["Manifest.capabilities"]),
		tsUnion([]string{InteractLike, InteractCollect, InteractFollow, InteractRepost, InteractWatched}))

	// The manifest first, then what the hooks take and give, as they name it.
	w.queue = slices.Insert(w.queue, 0, reflect.TypeFor[Manifest]())
	w.queue = append(w.queue, reflect.TypeFor[ChapterProgress]())
	for i := 0; i < len(w.queue); i++ {
		w.writeStruct(w.queue[i])
	}
	w.buf.WriteString(hooks)
	w.buf.WriteString(host)
	kit, err := sdkKitTypes()
	if err != nil {
		return nil, err
	}
	w.buf.WriteString(kit)
	if err := w.notes.unused(); err != nil {
		return nil, err
	}
	return w.buf.Bytes(), nil
}

var (
	kitExport    = regexp.MustCompile(`(?m)^export .*`)
	kitInterface = regexp.MustCompile(`(?ms)^((?:/\*\*[^\n]*\*/\n)?)export (interface \w+ \{\n.*?^\}\n)`)
	kitFunction  = regexp.MustCompile(`(?m)^((?:/\*\*.*\*/\n)?)export (?:async )?(function .*) \{$`)
)

// sdkKitTypes declares the modules of kit/ from their source. It reads an
// export only as an interface or a function whose signature is on one line.
func sdkKitTypes() (string, error) {
	var out strings.Builder
	out.WriteString(`
// 主程序内置的工具模块，直接 import，不用打进插件包。
// 本文件是模块，下面的声明要和一个同名的空声明合并才生效：在插件目录放一个
// 没有 import、export 的 kit.d.ts，每个用到的模块写一行，例如
//   declare module "mydouyin:kit/text" {}
`)
	for _, name := range slices.Sorted(maps.Keys(kitModules)) {
		src, err := kitSource(name)
		if err != nil {
			return "", err
		}
		interfaces := kitInterface.FindAllStringSubmatch(src, -1)
		functions := kitFunction.FindAllStringSubmatch(src, -1)
		if n := len(kitExport.FindAllString(src, -1)); n == 0 || n != len(interfaces)+len(functions) {
			return "", fmt.Errorf("plugin sdk: kit/%s.ts has %d exports, %d of them readable", name, n, len(interfaces)+len(functions))
		}
		var decl strings.Builder
		for _, m := range interfaces {
			decl.WriteString(m[1] + "export " + m[2])
		}
		for _, m := range functions {
			decl.WriteString(m[1] + "export " + m[2] + ";\n")
		}
		body := strings.TrimSuffix(decl.String(), "\n")
		fmt.Fprintf(&out, "\ndeclare module %q {\n  %s\n}\n", kitPrefix+name, strings.ReplaceAll(body, "\n", "\n  "))
	}
	return out.String(), nil
}

// sdkSchemaRules narrows manifest fields the way loading and Verify do.
var sdkSchemaRules = map[string]map[string]any{
	"Manifest.id":                {"pattern": `^[^./\\][^/\\]*$`},
	"Manifest.label":             {"minLength": 1},
	"Manifest.apiVersion":        {"minimum": 1, "maximum": APIVersion},
	"NetworkPolicy.userAgent":    {"pattern": `^[ -~]*$`},
	"NetworkPolicy.allowedHosts": {"items": map[string]any{"type": "string", "pattern": `^[^/]*$`}},
}

type schemaWriter struct {
	notes *sdkNotes
	enums map[string][]string
	defs  map[string]any
}

func (w *schemaWriter) object(t reflect.Type) map[string]any {
	props := map[string]any{}
	required := []string{}
	fields, _ := sdkFields(t)
	for _, f := range fields {
		key := t.Name() + "." + f.name
		prop := w.typeOf(f.typ)
		if values, ok := w.enums[key]; ok {
			target := prop
			if f.typ.Kind() == reflect.Slice {
				target = prop["items"].(map[string]any)
			}
			target["enum"] = values
		}
		maps.Copy(prop, sdkSchemaRules[key])
		if notes := w.notes.take(key); len(notes) > 0 {
			prop["description"] = strings.Join(notes, "")
		}
		props[f.name] = prop
		if !f.optional {
			required = append(required, f.name)
		}
	}
	out := map[string]any{"type": "object", "additionalProperties": false, "properties": props}
	if len(required) > 0 {
		out["required"] = required
	}
	return out
}

func (w *schemaWriter) typeOf(t reflect.Type) map[string]any {
	t = sdkIndirect(t)
	switch t.Kind() {
	case reflect.String:
		return map[string]any{"type": "string"}
	case reflect.Bool:
		return map[string]any{"type": "boolean"}
	case reflect.Int:
		return map[string]any{"type": "integer"}
	case reflect.Float64:
		return map[string]any{"type": "number"}
	case reflect.Slice:
		return map[string]any{"type": "array", "items": w.typeOf(t.Elem())}
	case reflect.Struct:
		if _, ok := w.defs[t.Name()]; !ok {
			w.defs[t.Name()] = nil
			w.defs[t.Name()] = w.object(t)
		}
		return map[string]any{"$ref": "#/$defs/" + t.Name()}
	}
	panic("plugin sdk: no JSON Schema type for " + t.String())
}

func sdkManifestSchema() ([]byte, error) {
	w := &schemaWriter{notes: newSDKNotes(), enums: sdkEnums(), defs: map[string]any{}}
	root := w.object(reflect.TypeFor[Manifest]())
	for key := range sdkSchemaRules {
		if !w.notes.used[key] {
			return nil, fmt.Errorf("plugin sdk: a schema rule is on %s, which does not exist", key)
		}
	}
	root["$schema"] = "https://json-schema.org/draft/2020-12/schema"
	root["$id"] = manifestSchemaURL
	root["$comment"] = "由 internal/plugin/sdkgen.go 生成，请勿手改。更新命令：" + sdkUpdateCommand
	root["title"] = "MyDouyin 插件 manifest.json"
	root["$defs"] = w.defs
	return sdkJSON(root)
}

func sdkCompatMatrix() ([]byte, error) {
	type feature struct {
		Name      string   `json:"name"`
		Since     string   `json:"since"`
		Platforms []string `json:"platforms"`
		Fallback  string   `json:"fallback"`
		// Dynamic: the host decides while it runs, whatever the platform.
		Dynamic bool `json:"dynamic"`
	}
	matrix := struct {
		APIVersion int       `json:"apiVersion"`
		Platforms  []string  `json:"platforms"`
		Features   []feature `json:"features"`
	}{APIVersion: APIVersion, Platforms: allPlatforms}
	for _, f := range hostFeatures {
		matrix.Features = append(matrix.Features, feature{f.name, f.since, f.platforms, f.fallback, f.available != nil})
	}
	return sdkJSON(matrix)
}

func sdkJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
