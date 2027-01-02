# MyDouyin 插件开发：给 AI 的单文件指南

你要写一个 MyDouyin 插件：一份 `manifest.json` 加一个 `plugin.ts`。脚本只取数据，界面、播放器、登录窗口由主程序提供。只使用本文和类型文件里出现的 API，不要猜字段。

## 1. 工作方式

配套文件：

- `sdk/mydouyin-plugin.d.ts`：完整类型和 `host` 声明。本文没写到的字段以它为准。
- `sdk/manifest.schema.json`：清单的 JSON Schema。
- `sdk/compat-matrix.json`：各端能力矩阵。

步骤：

1. 问清站点、要做的功能、是否需要登录。拿到真实接口的响应样本再写解析，没有样本就说明，不要编造接口。
2. 从第 2 节选一个模板，运行 `mydouyin plugin init <id> [--template <preset>] [--dir <outDir>]`。
3. 实现 Hook，先通 `homeFeed` 或 `browseCatalog`，再做 `detail`、`episodes`、`resolvePlayable`。
4. 调试：`mydouyin --plugin-dev <dir>`，保存后自动重载。
5. **收尾必须运行 `mydouyin plugin verify <dir>`，能联网时再加 `--probe`。有 `FAIL` 不算完成，`WARN` 逐条处理或说明原因。**

命名规则：`manifest.json` 用小驼峰（`cardAspect`、`allowedHosts`）。Hook 返回的数据用下划线（`poster_url`、`has_more`）。

## 2. 模板决策表

| 预设 | 选它的条件 | group / layout | 频道 kind | capabilities | 必写 Hook |
| --- | --- | --- | --- | --- | --- |
| `vod` | 影视剧集 | `vod_drama` / 不写 | `shelves` `grid` | `home` `catalog` `detail` `search` | `homeFeed` `browseCatalog` `detail` `episodes` `resolvePlayable` |
| `short-drama` | 竖屏短剧、短视频 | `vod_drama` / 不写 | `short_feed` | `short_drama` `catalog` `detail` `search` | `shortDramaFeed` `browseCatalog` `detail` `episodes` `resolvePlayable` |
| `video` | 横屏视频社区 | `video_community` / `video` | `shelves` `grid` | `home` `catalog` `detail` `search` | `homeFeed` `browseCatalog` `detail` `episodes` `resolvePlayable` |
| `masonry` | 图文笔记 | `video_community` / `waterfall` | `grid` | `catalog` `detail` `search` | `browseCatalog` `detail` |
| `timeline` | 微博、推文 | `video_community` / `timeline` | `grid` | `catalog` `detail` `search` `comments` | `browseCatalog` `detail` `comments` |
| `reader` | 小说、文章、RSS | `read_listen` / 文章类用 `feed` | `shelves` | `home` `detail` `search` `reader` | `homeFeed` `browseCatalog` `detail` `episodes` `readChapter` |
| `comic` | 漫画 | `read_listen` / 不写 | `shelves` `grid` | `home` `catalog` `detail` `search` `comic` | `homeFeed` `browseCatalog` `detail` `episodes` `comicChapter` |
| `audio` | 电台、播客、音乐 | `read_listen` / 不写 | `shelves` `grid` | `home` `catalog` `detail` `search` `audio` | `homeFeed` `browseCatalog` `detail` `episodes` `resolvePlayable` |

`player`：只有 `short-drama` 需要写 `{ "flow": "vertical", "fit": "cover" }`，并设 `"apiVersion": 2`。其他模板不写。

补充：

- `masonry`、`timeline` 有视频时，再加 `episodes` 和 `resolvePlayable`。它们的频道数据都从 `browseCatalog` 取，`q.kind` 是频道 `id`。
- `audio` 的卡片写 `content_kind: "audio"`，电台写 `"radio"`。
- 图文详情写 `card.content_kind = "gallery"` 和 `images`，不需要选集和播放。

按需追加的能力（左）和 Hook（右）：

| 能力 | Hook |
| --- | --- |
| `suggest` | `suggest(prefix)` |
| `danmaku` | `danmaku(episodeId, emitBatch, work)` |
| `calendar` | `watchCalendar(kind)` |
| `ai_search` | `aiSearch(prompt, emitDelta)` |
| `cookie_auth` | `importCookie(raw)` `authStatus()` `logout()` |
| `qr_login` | `qrStart()` `qrPoll(sessionId)` |
| `comments` / `comment_post` | `comments(workId, cursor, rootId, replyCursor, avatarsLater)` / `postComment(workId, text, targetId)` |
| `interact` | `interact(workId, action, on)`，`action` 为 `like` `collect` `follow` `repost` `watched` |
| `settings` | `settingsSchema()` `callAction(actionId, payload)` |
| `play_progress` | `reportPlayProgress(event)` `watchHistory()` |
| `chapter_notes` | `chapterNotes` `addChapterNote` `removeChapterNote` |
| 不需要能力 | `channels` `allEpisodes` `resolveEpisode` `resolveLine` `userProfile` `emojis` `translate` `collectionBoards` `collectToBoard` |

Cookie 登录要写的 `auth`：

- 写上 `sessionCookies`、`requiredCookies` 和真正的登录网页 `loginUrl`。Android 和 iOS 据此提供「网页登录」并自动导入，桌面伴侣和 NAS 据此检查粘贴的 Cookie、判断会话是否有效。这些不需要 `webSign`，它只开启桌面的内置网页登录。
- `baseUrl` 和登录页都要是不带端口的 HTTPS，主域名相同，登录页路径不以 `/api/` 开头，否则手机上没有「网页登录」。
- 访客也有同名 Cookie 时写 `visitorSession: true`；Google 登录等需要系统 UA 时写 `nativeUserAgent: true`；第三方 OAuth 域名列进 `popupHosts`。
- Cookie 名从真实登录后的浏览器里核对，不要猜。

进度保存：`saveChapterProgress(bookId, itemId, paragraph, offset)`、`saveComicProgress(progress)`。

## 3. 类型速查

`?` 表示可省略。这里是常用字段，不是全部。

```ts
// manifest.json
interface Manifest {
  id: string; version: string; name: string; label: string;
  apiVersion?: 2;                    // 用到 player 或 related 时写 2
  requires?: string[];               // 缺了就拒绝安装，慎用
  optionalFeatures?: string[];       // 有则更好，配合 host.supports()
  group?: "short_video" | "hongguo" | "video_community" | "vod_drama" | "live_hub" | "read_listen";
  layout?: "waterfall" | "feed" | "timeline" | "video";
  cardAspect?: string;               // "3:4" "16:9" "square" "poster"，限制在 0.45 到 2.40
  entry?: string; icon?: string; iconPng?: string;
  accentColor?: string; searchHint?: string; aliases?: string[]; homePreload?: boolean;
  network?: {
    baseUrl?: string; loginUrl?: string; allowedHosts?: string[];
    allowConfiguredOrigins?: boolean; proxyPolicy?: "direct" | "proxy" | "system";
    imageReferer?: string; userAgent?: string;
  };
  auth?: {
    webSign?: boolean; preferWebQR?: boolean; loginUrl?: string; warmupUrl?: string;
    cookieDomains?: string[]; clearCookies?: string[]; volatileCookies?: string[];
    sessionCookies?: string[];       // 有其中一个就算已登录
    requiredCookies?: string[];      // 必须全部都有
    visitorSession?: boolean;        // 访客也会拿到 sessionCookies
    nativeUserAgent?: boolean;       // 使用系统默认浏览器 UA（如 Google 登录）
    popupHosts?: string[];           // 第三方 OAuth / 登录跳转域名
  };
  timeline?: {                       // 只配合 layout: "timeline"，桌面端使用，全部可省略
    handlePrefix?: string; communityPrefix?: string; // "u/"、"r/"，默认 "@"、没有社区
    showDistinctTitle?: boolean; composer?: boolean; // 默认都是 true
    exploreIcon?: "search" | "compass"; exploreHeading?: string; exploreTiles?: { value: string; label: string }[];
    darkAccentColor?: string; postUrls?: string[]; postIdPrefixes?: string[]; // 网址可用 {id} {handle} {community}
    voteBar?: boolean; threadReplies?: boolean; embedLinks?: boolean; hostTranslate?: boolean;
    commentSorts?: { value: string; label: string }[];   // value 是 comments() 的首个 cursor
    profileStats?: { value: "fans" | "follows" | "posts" | "liked"; label: string }[];
  };
  profile?: { idLabel?: string; locationLabel?: string }; // 瀑布流用户主页的文字，桌面端使用
  player?: { flow?: "vertical"; fit?: "contain" | "cover"; title?: "wrap" | "hidden" };
  capabilities?: string[];
  channels?: {
    id: string; title: string; kind: "shelves" | "grid" | "short_feed" | "calendar" | "live";
    icon?: string; activeIcon?: string; view?: string; cardAspect?: string;
    viewOptions?: { minColWidth?: number; maxCols?: number; minAspect?: number; maxAspect?: number;
      defaultAspect?: number; cardAspect?: string;
      cardStyle?: string };          // social note poster reels；图片社区的首页频道写 social_home
    filters?: { key: string; label: string; options: { value: string; label: string }[] }[];
  }[];
  open?: { urlHosts?: string[]; idPattern?: string; idQueryParams?: string[]; searchQueryParams?: string[] };
}

interface CatalogCard {
  id: string; title: string;         // id 必填且稳定
  work_id?: string; content_kind?: string; poster_url?: string; // 只能是 http(s)
  remarks?: string; description?: string; year?: number; score?: string; playable?: boolean;
  width?: number; height?: number; cover_aspect?: string;
  author_id?: string; author_token?: string; avatar_url?: string; time_text?: string;
  poster_transform?: { type: "aes-cbc"; key: string; iv: string; padding?: "pkcs7" | "zero" | "nopadding" };
}

interface HomeFeed { sections: { id: string; title: string; cards: CatalogCard[]; more?: string }[]; next_cursor?: string; has_more?: boolean }
interface BrowseQuery { query?: string; kind?: string; sort?: string; page?: number; limit?: number; filters?: Record<string, string> }
interface BrowsePage { cards: CatalogCard[]; page: number; has_more: boolean }
interface ShortDramaFeed { items: { card: CatalogCard; playback_entry: { episode_id: string; token: string; episode_number?: number } }[]; next_cursor?: string; has_more?: boolean }

interface WorkDetail {
  card: CatalogCard; description?: string;
  images?: { url: string; width?: number; height?: number }[];
  current_episode_count?: number; total_episode_count?: number;
  variants?: { id: string; title: string; season?: string }[]; // 其他季
  related?: CatalogCard[];
}

interface EpisodeItem {
  id: string; number: number; title: string; token: string;    // token 会原样传给 resolvePlayable
  duration_sec?: number; locked?: boolean; note?: string;      // locked、note：桌面 0.3.45 起
}
interface EpisodePage { episodes: EpisodeItem[]; offset: number; limit: number; total_count: number; has_more: boolean }

interface LineOption {
  id: string; provider_id: string; label: string; url: string;
  url_kind: string;                  // m3u8 dash mp4 flv / mp3 aac m4a ogg flac audio / live live_hls live_audio
  transcoded?: boolean;              // 服务器边读边转码时为 true
  resolve_required?: boolean;        // true 时 url 是票据，选中后调用 resolveLine(ticket)
  backup_urls?: string[]; quality?: string; subtitles?: SubtitleTrack[]; media_transform?: MediaTransform;
}
interface ResolvedStream {
  stream_url: string; url_kind: string; is_live?: boolean; transcoded?: boolean;
  provider_id?: string; label?: string; lines?: LineOption[];
  headers?: Record<string, string>;  // 播放要求的 Referer、User-Agent 写这里
  subtitles?: SubtitleTrack[]; resume_position_sec?: number; duration_sec?: number;
  next_episode_token?: string; media_transform?: MediaTransform;
}
interface SubtitleTrack { id: string; label: string; url: string; lang?: string; format?: string; default?: boolean }
interface MediaTransform { manifest?: BodyTransform; segment?: BodyTransform }
interface BodyTransform { encoding?: "identity" | "base64" | "gzip"; content_type?: string; strip_prefix?: string; strip_suffix?: string } // strip_* 是 Base64

interface ChapterContent {
  book_id: string; item_id: string; title: string; index: number; total: number;
  paragraphs?: string[];             // 必须填，多数端只显示它
  format?: "markdown"; markdown?: string; // 桌面增强
  images?: { index: number; url: string; ratio?: number }[]; // index 指向 paragraphs 里的空段
  prev_id?: string; next_id?: string; locked?: boolean; notice?: string;
}
interface ComicChapter { book_id: string; chapter_id: string; title: string; index: number; total: number; prev_id?: string; next_id?: string; pages?: { index: number; url: string; width?: number; height?: number }[] }

interface AuthInfo { signed_in: boolean; is_guest?: boolean; user_id?: string; nickname?: string; avatar?: string }
interface QRSessionStart { session_id: string; qr_url: string; expires_in_sec: number; poll_interval_sec?: number; hint?: string }
interface QRSessionPoll { status: "waiting" | "scanned" | "confirmed" | "expired" | "failed"; message?: string }

declare const host: {               // 全部同步
  config(): { baseUrl: string; proxyUrl: string; direct: boolean; userAgent?: string };
  env(): { apiVersion: number; hostVersion: string; platform: string; features: string[] };
  supports(feature: string): boolean;
  kvGet(key: string): string | undefined;         // 明文落盘
  kvSet(key: string, value: string | null): void; // null 为删除
  cacheGet(key: string, load?: boolean): string;  // 内存，40 项，没有时为 ""
  cacheSet(key: string, value: string): void;
  secretGet(key: string): string | undefined;     // 加密保存，报错自动脱敏
  secretSet(key: string, value: string | null): void;
  secretDelete(key: string): void;
  getCookieHeader(url?: string): string;
  importCookie(raw: string, url?: string): void;  // raw 为 "k=v; k2=v2"
  clearCookies(): void;
  configuredOrigins(): string[];
  setConfiguredOrigins(origins: string[]): void;  // 需要 allowConfiguredOrigins
  setPendingOrigins(origins: string[]): void;
  clearPendingOrigins(): void;
  md5Hex(s: string): string; sha256Hex(s: string): string; hmacSHA256Hex(secret: string, s: string): string;
  randomHex(bytes?: number): string; nowMillis(): number;
  sleepMillis(ms: number): void;                  // 最多 5000
  episodeLabel(season: number, number: number, name: string): string; // 季未知传 -1
  toSimplifiedChinese(text: string): string;
};
```

主要签名：

```ts
export async function homeFeed(cursor: string): Promise<HomeFeed>;           // 首次 cursor 为 ""
export async function browseCatalog(q: BrowseQuery): Promise<BrowsePage>;    // 频道、搜索共用，page 从 1 开始
export async function shortDramaFeed(sort: string, cursor: string, limit: number): Promise<ShortDramaFeed>;
export async function detail(id: string): Promise<WorkDetail>;
export async function episodes(id: string, offset: number, limit: number): Promise<EpisodePage>;
export async function resolvePlayable(token: string, preferred: string): Promise<ResolvedStream>;
export async function readChapter(bookId: string, itemId: string): Promise<ChapterContent>;
export async function comicChapter(bookId: string, chapterId: string): Promise<ComicChapter>;
```

运行环境有 `fetch`、`URL`、`URLSearchParams`、`Headers`、`AbortSignal`、`TextEncoder`、`TextDecoder`、`atob`、`btoa`、`setTimeout`。会话 Cookie 由 `fetch` 自动携带和保存。

可用 `host.supports()` 查询的能力名：`player.v2`、`work.related.v1`、`media_transform.v1`、`poster_transform.v1`、`to_simplified.v1`、`chapter_markdown.v1`、`episode_locked.v1`、`chapter_notes.v1`、`auth.web_sign.v1`、`network.user_agent.v1`、`home_preload.v1`、`ui_slots.v1`、`kit.v1`、`media.h5e`。

## 4. 十五条红线

1. **不用浏览器和 Node.js 接口。** 没有 `document`、`DOMParser`、`localStorage`、`crypto`、`console`、`Buffer`、`require`、`FormData`、`WebSocket`。
2. **只导入相对路径或 `mydouyin:kit/*`。** `import { x } from "./x"` 和宿主内置模块 `mydouyin:kit/{danmu,tmdb,http,text}`（需声明 `"requires": ["kit.v1"]`）可用，npm 包不行。
3. **长 ID 一律当字符串。** 响应里有 16 位以上的整数时，不用 `res.json()`，先给数字加引号再解析：
   `JSON.parse(raw.replace(/"(?:\\.|[^"\\])*"|-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?/g, (m) => /^-?\d{16,}$/.test(m) ? '"' + m + '"' : m))`
4. **能力和 Hook 成对出现。** 导出了 `readChapter` 就声明 `reader`，漫画声明 `comic`，声音声明 `audio`，否则手机和电视会进错页面。
5. **列全 `allowedHosts`，不写 `*`。** 只写域名。`*.a.com` 不含 `a.com`。脚本请求的重定向目标也要列。用户自填的服务器用 `allowConfiguredOrigins` 加 `host.setConfiguredOrigins`。
6. **图片地址必须是完整的 `http(s)`。** 不用 `data:`、`blob:`、相对路径。没有封面就省略 `poster_url`。
7. **`id` 稳定，翻页会结束。** 不把时间戳或签名拼进 `id`。`has_more` 为 `true` 时给出新的 `next_cursor`，到底返回 `false`。
8. **每条线路都有 `id`、`provider_id`、`label`。** 同一集里 `label` 不重复，跨集不变。`preferred` 要按这三个字段匹配，匹配不到就自动选。
9. **实时转码的线路标 `transcoded: true`。** 直连不要标。
10. **`markdown` 和 `paragraphs` 都填。** 增强字段只能附加，基础字段始终保留。按 `host.supports()` 判断，不按 `platform` 判断。
11. **凭据用 `host.secretSet`，不用 `kvSet`。** 令牌不进入卡片、标题、`id` 和自己拼的日志。
12. **区分访客和用户。** `authStatus()` 向站点核实，访客返回 `signed_in: false, is_guest: true`。用账号 ID 认人，不用昵称。
13. **先续期再判断掉线。** 长期令牌还在就算已登录，短期令牌缺失时先续期。`userAgent` 只在站点把 Cookie 与 UA 绑定时才写，不要冒充其他内核的浏览器。
14. **Promise 必须有结果，内存有上限。** 不留未处理的异步任务，慢请求加 `AbortSignal.timeout(8000)`。内存 32 MiB，返回值 16 MiB 且不超过 600,000 个节点。不在脚本里下载视频。`sleepMillis` 最多 5 秒，不用来轮询。
15. **图标四角透明，包不超限。** `icon.png` 为 128×128 RGBA，圆角外 `alpha` 为 0，不用 `qlmanage` 或 `sips` 导出。压缩包不超过 24 MiB，单个文件不超过 8 MiB。

交付前再运行一次：

```sh
mydouyin plugin verify <dir> --probe
```

`verify` 不检查详情、播放、登录和评论。没有实际测过的部分，要在回复里写明。更多背景见[开发者手册](../guides/dev/plugin-sdk.md)和[踩坑宝典](../guides/dev/plugin-pitfalls.md)。
