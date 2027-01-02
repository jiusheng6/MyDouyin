# 插件开发者手册

[返回插件指南](../plugins.md) · [踩坑宝典](plugin-pitfalls.md) · [AI 写插件速查包](../../sdk/AI_GUIDE.md)

插件是一份 `manifest.json` 加一个 TypeScript 或 JavaScript 入口脚本，由主程序内置的纯 Go 引擎 `moejs` 运行。脚本只负责取数据，界面、播放器和登录窗口都由主程序提供。同一个包在桌面、Android 手机、Android TV、iOS 和网页版通用。

机器可读的契约在 `sdk/`：

| 文件 | 用途 |
| --- | --- |
| [`sdk/mydouyin-plugin.d.ts`](../../sdk/mydouyin-plugin.d.ts) | 全部类型、Hook 签名和 `host` 声明 |
| [`sdk/manifest.schema.json`](../../sdk/manifest.schema.json) | `manifest.json` 的 JSON Schema |
| [`sdk/compat-matrix.json`](../../sdk/compat-matrix.json) | 各端能力矩阵 |
| [`sdk/AI_GUIDE.md`](../../sdk/AI_GUIDE.md) | 可以整份交给 AI 的单文件指南 |

这些契约与源码是否一致，用 `go test ./internal/plugin -run TestPluginSDKArtifactsInSync` 检查。本手册和源码不一致时，以源码为准。

## 目录

1. [快速上手](#1-快速上手)
2. [8 套模板选型](#2-8-套模板选型)
3. [manifest.json 详解](#3-manifestjson-详解)
4. [运行时与 host 速查](#4-运行时与-host-速查)
5. [37 个 Hook](#5-37-个-hook)
6. [五端支持与降级](#6-五端支持与降级)
7. [verify 体检](#7-verify-体检)
8. [打包、同步与市场发布](#8-打包同步与市场发布)

---

## 1. 快速上手

```sh
# 1. 生成骨架
mydouyin plugin init mysite --template vod --dir ./mysite

# 2. 挂载目录，改文件后自动重载
mydouyin --plugin-dev ./mysite

# 3. 离线体检，再联网体检
mydouyin plugin verify ./mysite
mydouyin plugin verify ./mysite --probe

# 4. 打包，再检查一次包本身
cd mysite && zip -r ../mysite.mdp . -x '.*' -x 'node_modules/*' && cd ..
mydouyin plugin verify ./mysite.mdp

# 5. 安装到本机
mydouyin plugin install ./mysite.mdp
```

- `init` 的完整写法是 `mydouyin plugin init <id> [--template <preset>] [--dir <outDir>]`。
- `--plugin-dev` 可以重复写，也可以设环境变量 `MYDOUYIN_PLUGIN_DEV`。它监听 `manifest.json` 和 `.ts`、`.mts`、`.js`、`.mjs`、`.json`、`.svg`、`.png`，跳过隐藏目录和 `node_modules`。挂载的目录优先级最高，会盖过同 ID 的已装插件。
- 挂载的目录不算已安装，不会同步到手机和电视。要同步，先 `plugin install`。
- `.mdp` 就是换了扩展名的 zip。

### 最小示例

`manifest.json`：

```json
{
  "id": "mysite",
  "version": "0.1.0",
  "apiVersion": 2,
  "name": "MySite",
  "label": "我的站点",
  "group": "vod_drama",
  "entry": "plugin.ts",
  "network": {
    "baseUrl": "https://api.example.com",
    "allowedHosts": ["api.example.com", "*.example.com"],
    "imageReferer": "https://www.example.com/"
  },
  "capabilities": ["home", "catalog", "detail", "search"],
  "channels": [
    { "id": "home", "title": "推荐", "kind": "shelves" },
    { "id": "movie", "title": "电影", "kind": "grid" }
  ]
}
```

`plugin.ts`：

```ts
async function getJSON(path: string): Promise<any> {
  const res = await fetch(host.config().baseUrl + path);
  if (!res.ok) throw new Error(`站点返回 HTTP ${res.status}`);
  return res.json();
}

const toCard = (v: any) => ({ id: String(v.id), title: v.name, poster_url: v.cover, playable: true });

export async function homeFeed(cursor: string) {
  const d = await getJSON(`/home?cursor=${encodeURIComponent(cursor)}`);
  const next = d.next ? String(d.next) : "";
  return {
    sections: [{ id: "hot", title: "热门", cards: d.list.map(toCard) }],
    next_cursor: next,
    has_more: next !== "",
  };
}

export async function browseCatalog(q: any) {
  const page = q.page || 1;
  const d = await getJSON(`/list?kind=${encodeURIComponent(q.kind || "")}&q=${encodeURIComponent(q.query || "")}&page=${page}`);
  return { cards: d.list.map(toCard), page, has_more: !!d.more };
}

export async function detail(id: string) {
  const d = await getJSON(`/detail?id=${encodeURIComponent(id)}`);
  return { card: toCard(d), description: d.intro, total_episode_count: d.total };
}

export async function episodes(id: string, offset: number, limit: number) {
  const d = await getJSON(`/episodes?id=${encodeURIComponent(id)}&offset=${offset}&limit=${limit}`);
  return {
    episodes: d.list.map((e: any) => ({
      id: String(e.id), number: e.no, title: host.episodeLabel(-1, e.no, e.name || ""), token: `${id}:${e.id}`,
    })),
    offset, limit, total_count: d.total, has_more: offset + d.list.length < d.total,
  };
}

export async function resolvePlayable(token: string, preferred: string) {
  const d = await getJSON(`/play?token=${encodeURIComponent(token)}`);
  const lines = d.lines.map((l: any) => ({
    id: String(l.id), provider_id: String(l.source), label: l.name, url: l.url, url_kind: "m3u8",
  }));
  const pick = lines.find((l: any) => [l.provider_id, l.label, l.id].includes(preferred)) || lines[0];
  if (!pick) throw new Error("没有可用线路");
  return { stream_url: pick.url, url_kind: pick.url_kind, provider_id: pick.provider_id, label: pick.label, lines };
}
```

Hook 可以用具名导出，也可以放在 `export default { homeFeed, ... }` 里。

---

## 2. 8 套模板选型

`--template` 接受下面 8 个预设名。先选最接近的一个，再增减能力，不要从空白清单写起。表里列的是决定界面走向的关键字段，完整内容以 `init` 生成的骨架为准。

| 预设 | 适合 | 关键字段 | 能力 | 要写的 Hook |
| --- | --- | --- | --- | --- |
| `vod` | 影视、剧集、网盘片库 | `group: "vod_drama"`，频道 `shelves`、`grid` | `home` `catalog` `detail` `search` | `homeFeed` `browseCatalog` `detail` `episodes` `resolvePlayable` |
| `short-drama` | 竖屏短剧、短视频 | `player: { flow: "vertical", fit: "cover" }`，频道 `kind: "short_feed"` | `short_drama` `catalog` `detail` `search` | `shortDramaFeed` `browseCatalog` `detail` `episodes` `resolvePlayable` |
| `video` | 横屏视频社区 | `group: "video_community"`，`layout: "video"`，`cardAspect: "16:9"` | `home` `catalog` `detail` `search` | `homeFeed` `browseCatalog` `detail` `episodes` `resolvePlayable` |
| `masonry` | 图文笔记、图片社区 | `group: "video_community"`，`layout: "waterfall"` | `catalog` `detail` `search` | `browseCatalog` `detail`，有视频再加 `episodes` `resolvePlayable` |
| `timeline` | 微博式时间线 | `group: "video_community"`，`layout: "timeline"` | `catalog` `detail` `search` `comments` | `browseCatalog` `detail` `comments`，有视频再加 `episodes` `resolvePlayable` |
| `reader` | 小说、文章、RSS、文档 | `group: "read_listen"`，问答和文章类再加 `layout: "feed"` | `home` `detail` `search` `reader` | `homeFeed` `browseCatalog` `detail` `episodes` `readChapter` `saveChapterProgress` |
| `comic` | 漫画 | `group: "read_listen"`，`cardAspect: "3:4"` | `home` `catalog` `detail` `search` `comic` | `homeFeed` `browseCatalog` `detail` `episodes` `comicChapter` `saveComicProgress` |
| `audio` | 电台、播客、音乐 | `group: "read_listen"`，`cardAspect: "square"` | `home` `catalog` `detail` `search` `audio` | `homeFeed` `browseCatalog` `detail` `episodes` `resolvePlayable` |

各端的表现：

| 预设 | 桌面 | Android 手机、TV | iOS | 网页版 |
| --- | --- | --- | --- | --- |
| `vod` | 书架加网格 | 相同结构，按各自界面显示 | 同左 | 普通网格 |
| `short-drama` | 滚轮和 `↑/↓` 切作品 | 直接进入上下滑动的视频流 | 见[第 6 节](#6-五端支持与降级)对 `player` 的说明 | 普通播放页 |
| `video` | 横屏网格加侧栏频道 | 普通网格 | 普通网格 | 普通网格 |
| `masonry` | 侧栏加瀑布流 | 按笔记社区显示，频道由 `browseCatalog` 提供 | 两列笔记社区 | 忽略 `view` 和 `viewOptions` |
| `timeline` | 三栏时间线 | 与 `masonry` 同一类 | 单列时间线 | 忽略 `view` 和 `viewOptions` |
| `reader` | 阅读器，`layout: "feed"` 时为双栏 | 需要 `mobile-v0.4.24` 起；手机上 `layout: "feed"` 为文章详情页 | 按 `reader` 进入阅读器 | 没有第三方插件的文字阅读器 |
| `comic` | 漫画阅读器 | 按 `comic` 能力进入漫画阅读器 | 同左 | 同左 |
| `audio` | 音频舞台 | 手机上卡片 `content_kind` 为 `radio`、`audio`、`podcast`、`music` 时按电台显示 | 按 `audio` 能力进入音频播放器 | 普通播放页 |

选型时容易忽略的几点：

- `layout` 为 `waterfall` 或 `timeline` 时，手机和电视的频道数据来自 `browseCatalog`，`kind: "short_feed"` 的频道也是。只写 `homeFeed` 或 `shortDramaFeed` 会得到空列表。
- `audio` 的卡片还要写 `content_kind`，线路的 `url_kind` 用 `mp3`、`aac`、`m4a`、`ogg`、`flac`、`audio` 或直播的 `live_audio`。
- `mobile-v0.4.24` 之前，Android 端的文字阅读器只认内置的番茄小说和微信读书，第三方 `reader` 插件会走到播放页（[#1832](https://github.com/margbug01/MyDouyin/issues/1832)）。

---

## 3. manifest.json 详解

字段名一律小驼峰。运行时返回的数据用下划线（`poster_url`），两者不要混。加载时未知字段会被忽略，`verify` 会报错。

### 基本字段

| 字段 | 说明 |
| --- | --- |
| `id` | 必填。不能含 `/`、`\`，不能以 `.` 开头。会话、历史和设置文件都以它命名，发布后不要改 |
| `version` | 点分数字，例如 `0.1.2`。每次发布都要递增，否则用户收不到更新 |
| `apiVersion` | 编写时依据的接口版本，当前为 `2`，不写按 `1`。`player` 和 `related` 从 2 开始。比主程序新时拒绝加载 |
| `name`、`label` | 英文名和显示名。`verify` 要求 `label` 不为空 |
| `aliases` | 命令行和搜索框可用的别名 |
| `group` | `short_video`、`hongguo`、`video_community`、`vod_drama`、`live_hub`、`read_listen`，默认 `vod_drama` |
| `layout` | `waterfall`、`feed`、`timeline`、`video`，不写为书架加网格 |
| `cardAspect` | 封面宽高比，见下文 |
| `entry` | 入口脚本。不写时依次找 `plugin.ts`、`plugin.js`、`index.ts`、`index.js` |
| `icon`、`iconPng` | 包内的 SVG 和 PNG 路径。PNG 规范见[图标](plugin-pitfalls.md#4-图标与打包) |
| `accentColor` | `#RRGGBB`，默认 `#6366F1` |
| `searchHint` | 搜索框提示 |
| `homePreload` | 桌面首页滚到距底部约一屏时提前取下一页 |
| `catalogFilters`、`shortSortOptions`、`calendarKinds`、`routes`、`aiExamplePrompts` | 分类筛选、短剧排序、日历分类、线路名、AI 搜索示例 |

`isVertical` 也在类型里。`builtin` 由主程序填写，不要自己写。

### `network`

| 字段 | 说明 |
| --- | --- |
| `baseUrl` | 站点接口地址，脚本里用 `host.config().baseUrl` 读取。它的域名会自动放行 |
| `allowedHosts` | 脚本 `fetch` 能访问的域名，只写域名，不带协议和路径。`*.example.com` 只匹配子域名，不含 `example.com` 本身。重定向的每一跳都要在名单里 |
| `allowConfiguredOrigins` | 允许访问用户自己填写的服务器，包括局域网。配合 `host.setConfiguredOrigins` 使用 |
| `loginUrl` | 登录页地址。网页扫码和 `webSign` 优先用 `auth.loginUrl`；普通 Cookie 登录窗口和 `web_login` 只读这里 |
| `proxyPolicy` | `direct` 总是直连，`proxy` 和 `system` 走代理。不写时，用户没有设置代理就直连 |
| `imageReferer` | 加载封面时带的 Referer |
| `userAgent` | 内置登录页和脚本请求统一使用的 UA，会覆盖脚本自己设的值。只能是可打印 ASCII。视频流和封面不受影响 |

### `auth`

| 字段 | 说明 |
| --- | --- |
| `webSign` | 开启桌面的内置网页登录，自动收集 Cookie |
| `preferWebQR` | 有内置网页时，只展示网页扫码和导入 Cookie |
| `loginUrl` | 网页扫码、`webSign` 和手机内置登录页的地址，不写时用 `network.loginUrl`。要写真正的登录网页，不要写返回 JSON 的接口 |
| `sessionCookies` | 登录后才有的 Cookie 名，有其中一个就算已登录 |
| `requiredCookies` | 必须全部都有才算登录完成的 Cookie 名。和 `sessionCookies` 都写时，两条都要满足 |
| `visitorSession` | 没登录的访客也会拿到 `sessionCookies` 时写 `true`。各端不再只凭 Cookie 认定登录，访客的 Cookie 被拒绝时安静地继续等 |
| `nativeUserAgent` | 登录页使用系统默认浏览器 UA（例如 Google 登录，不伪装成桌面 UA） |
| `warmupUrl` | 网页扫码时，打开登录页之前先访问的页面 |
| `cookieDomains` | 登录后 Cookie 还可能落到的其他主域名，例如 `["rednote.com"]` |
| `clearCookies` | 退出或重新登录时要清掉的 Cookie 名。不写则清掉该域名下的全部 Cookie，与其他服务共用主域名时一定要写 |
| `volatileCookies` | 经常变化、与登录无关的 Cookie 名，不计入登录状态比较 |
| `popupHosts` | 登录时允许打开的第三方登录域名，例如 `["google.com"]` |
| `popupHosts` | 网页登录可以跳转的第三方 OAuth / 登录域名（桌面、Android、iOS 共用） |

例如，登录要同时拿到 `sid` 和 `csrf`，并且支持 Google 登录：

```json
{
  "network": { "baseUrl": "https://api.example.com", "loginUrl": "https://www.example.com/login" },
  "auth": {
    "sessionCookies": ["sid"],
    "requiredCookies": ["csrf"],
    "popupHosts": ["google.com", "googleusercontent.com", "gstatic.com"],
    "clearCookies": ["sid", "csrf"]
  },
  "capabilities": ["cookie_auth"]
}
```

各端怎么用这些声明：

| 端 | 行为 |
| --- | --- |
| Android、iOS | 声明了 `cookie_auth` 和登录页就有「网页登录」，不需要 `webSign`。出现 `sessionCookies` 且 `requiredCookies` 齐全时自动导入；两个都没写时，要用户自己点完成。只能跳转到本站、`cookieDomains` 和 `popupHosts`。同时支持 `qr_login` 时，扫码排在前面 |
| 桌面伴侣、NAS | 粘贴 Cookie 时按 `sessionCookies` 和 `requiredCookies` 检查，并在提示里列出缺哪些；也用它们判断已保存的会话要不要同步。都没写时，有任意会话内容就算已登录 |
| 桌面 | `webSign`、`preferWebQR`、`warmupUrl`、`volatileCookies` 只在桌面端生效 |

手机内置登录页要求 `baseUrl` 和登录页都是不带端口的 HTTPS 地址，且主域名相同；登录页路径不以 `/api/` 开头。不满足时不显示「网页登录」，只能导入 Cookie。

三种登录方式按能力区分：

| 能力 | 适用条件 | 插件要做的事 |
| --- | --- | --- |
| `cookie_auth` | 登录态是 Cookie | 导出 `importCookie`、`authStatus`、`logout`。加 `auth.webSign` 可自动收集 |
| `qr_login` | 站点有扫码接口 | 导出 `qrStart` 和 `qrPoll`，建议同时声明 `cookie_auth` |
| `web_login` | 接口与登录页同域，且只需要 GET | 导出 `authStatus`。Cookie 由宿主保管，脚本读不到，请求只能是同源 HTTPS GET，自定义请求头除 `Accept` 外都会丢掉 |

`auth.webSign` 生效还需要：声明了 `cookie_auth`，没有声明 `web_login` 和 `qr_login`；`baseUrl` 与登录页都是不带端口的 HTTPS 地址，且主域名相同；登录页路径不以 `/api/` 开头。

写了 `auth` 之后，`webSign`、`preferWebQR`、`volatileCookies`、`popupHosts` 不再使用内置默认值。需要 Google 或 Apple 登录时，要自己在 `popupHosts` 里列出。

### `timeline`

`layout: "timeline"` 的细节，只有桌面端使用。全部可以不写，默认是微博的样子：`@` 用户名、首页有发帖框、没有社区。

| 字段 | 说明 |
| --- | --- |
| `handlePrefix` | 用户名前缀，默认 `@`，论坛可以写 `u/` |
| `showDistinctTitle` | 默认 `true`，标题和正文不重复时显示在正文上方。帖子没有标题的站点写 `false` |
| `composer` | 默认 `true`。写 `false` 时首页频道没有发帖框 |
| `exploreIcon` | 探索频道的图标，`search` 或 `compass`，默认 `compass` |
| `exploreHeading` | 右侧话题栏的标题 |
| `exploreTiles` | 右侧话题栏的条目 `{ value, label }`，`value` 是探索频道的筛选值。不写时用探索频道自己的筛选项 |
| `darkAccentColor` | 深色主题下文字和图标用的强调色 |
| `communityPrefix` | 帖子属于社区（卡片的 `area`）时写它的前缀，例如 `r/`。社区可以加入 |
| `postUrls` | 帖子网址，可用 `{id}`、`{handle}`、`{community}`，取第一个能填全的。不写就没有「复制帖子链接」 |
| `postIdPrefixes` | 填 `{id}` 前要去掉的前缀 |
| `voteBar` | 用赞同票代替点赞和转发 |
| `threadReplies` | 回复可以收起，点开不当作帖子 |
| `commentSorts` | 评论排序，`value` 是 `comments()` 首次收到的 `cursor`，默认排序写空字符串 |
| `embedLinks` | 展开正文里的链接 |
| `profileStats` | 用户主页的数字，`value` 只能是 `fans`、`follows`、`posts`、`liked`，第一项也显示在标题栏 |
| `hostTranslate` | 站点没有自己的翻译，由主程序翻译 |

```json
{
  "layout": "timeline",
  "timeline": {
    "handlePrefix": "u/", "communityPrefix": "r/", "composer": false, "voteBar": true, "threadReplies": true,
    "postUrls": ["https://www.example.com/r/{community}/comments/{id}/", "https://www.example.com/comments/{id}/"],
    "commentSorts": [{ "value": "", "label": "最佳" }, { "value": "sort:new", "label": "最新" }]
  }
}
```

### `profile`

瀑布流插件用户主页上的文字，只有桌面端使用。

| 字段 | 说明 |
| --- | --- |
| `idLabel` | 账号 ID 前的文字，例如 `小红书号：`，默认 `账号：` |
| `locationLabel` | 所在地前的文字，例如 `IP属地：`，默认没有 |

### `player`

| 字段 | 值 |
| --- | --- |
| `flow` | `vertical`，像短视频一样连续播放 |
| `fit` | `contain` 完整显示，`cover` 铺满裁切 |
| `title` | `wrap` 长标题换行，`hidden` 隐藏 |

写了其他值，插件无法加载。用户在设置里选过的，以用户的为准。

### `channels` 与 `viewOptions`

```json
{
  "id": "reels", "title": "视频", "kind": "short_feed",
  "icon": "icons/reels.svg", "view": "masonry",
  "viewOptions": { "cardStyle": "reels", "minAspect": 0.56, "maxAspect": 0.78, "defaultAspect": 0.5625 },
  "filters": [{ "key": "sort", "label": "排序", "options": [{ "value": "new", "label": "最新" }] }]
}
```

- `kind`：`shelves`、`grid`、`short_feed`、`calendar`、`live`。`shelves` 走 `homeFeed`，`grid` 走 `browseCatalog` 且 `q.kind` 等于频道 `id`，`short_feed` 走 `shortDramaFeed`，`calendar` 走 `watchCalendar`。
- `view`：`shelves`、`grid`、`masonry`、`stream`、`split_reader`、`profile`、`short_feed`。只有桌面端识别，不写时由 `layout` 和 `kind` 推导。
- `viewOptions`：`minColWidth`、`maxCols`、`minAspect`、`maxAspect`、`defaultAspect`、`cardAspect`、`cardStyle`。`cardStyle` 常用 `social`、`social_home`、`note`、`poster`、`reels`。
- `cardStyle: "social_home"` 写在图片社区的首页频道上，瀑布流顶部用下划线标签切换第一组筛选项。只要有一个频道这样写，搜索、用户主页和帖子详情也会用图片社区的样式，而不是笔记的样式。只有桌面端识别。
- `icon` 和 `activeIcon` 是包内 `.svg` 路径。
- 频道要随登录状态变化时，导出 `channels()`，它的返回值取代清单里的列表。

封面比例可以写 `portrait`、`landscape`、`square`、`poster`，或 `3:4`、`16:9`、`1.5`，结果限制在 0.45 到 2.40。优先级是卡片、分区或页面、频道、清单。卡片上写 `cover_aspect`，或直接给 `width` 和 `height`。

### `capabilities`

能力决定各端显示哪些入口，Hook 决定入口里有没有内容，两边都要写。不写 `capabilities` 时按 `home`、`catalog`、`detail`、`search` 处理。

| 能力 | 对应 Hook | 缺少时 `verify` |
| --- | --- | --- |
| `reader` | `readChapter` | 报错 |
| `comic` | `comicChapter` | 报错 |
| `qr_login` | `qrStart`、`qrPoll` | 报错 |
| `comments` | `comments` | 报错 |
| `comment_post` | `postComment` | 报错 |
| `interact` | `interact` | 报错 |
| `chapter_notes` | `chapterNotes` | 报错；缺 `addChapterNote`、`removeChapterNote` 为告警 |
| `settings` | `settingsSchema`、`callAction` | 报错 |
| `home` | `homeFeed` | 告警 |
| `catalog`、`search` | `browseCatalog` | 告警 |
| `detail` | `detail` | 告警 |
| `short_drama` | `shortDramaFeed` | 告警 |
| `calendar` | `watchCalendar` | 告警 |
| `suggest` | `suggest` | 告警 |
| `danmaku` | `danmaku` | 告警 |
| `ai_search` | `aiSearch` | 告警 |
| `play_progress` | `reportPlayProgress` | 告警；`watchHistory` 可选 |
| `cookie_auth`、`web_login`、`audio`、`comic_sources` | 无固定 Hook | 不检查 |

`comic_sources` 是内置漫画插件管理漫源用的，普通漫画插件用 `comic` 就够。

### `requires` 与 `optionalFeatures`

`apiVersion` 之后新增的宿主能力都有名字，见[第 6 节](#6-五端支持与降级)。

- `requires`：缺了就没法用。不支持的端会拒绝安装，并告诉用户支持哪些设备。
- `optionalFeatures`：有则更好。不影响安装，`verify` 会检查名字并提示哪些端没有。

```json
{ "optionalFeatures": ["chapter_markdown.v1", "home_preload.v1"] }
```

能降级就用 `optionalFeatures`，再在脚本里用 `host.supports()` 判断。早于这套机制的主程序会忽略 `requires`，所以脚本仍要能容忍能力缺失。

### `open`

让用户把链接粘贴到搜索框就能直接打开。

```json
{
  "open": {
    "urlHosts": ["example.com"],
    "idPattern": "/video/([0-9]+)",
    "idQueryParams": ["id"],
    "searchQueryParams": ["q"]
  }
}
```

- `urlHosts` 自动包含子域名，开头的 `www.` 会忽略。
- `idPattern` 使用 Go 的 RE2 语法，没有前后断言。有捕获组就取第一组。规则里含 `/` 时先匹配整个路径，否则逐段匹配路径。
- 用户只粘贴 ID、没有链接时，也用 `idPattern` 匹配。写得太宽会把普通搜索词当成 ID。
- `idQueryParams` 不写时为 `id`、`variant_id`、`variantId`，`searchQueryParams` 不写时为 `q`、`query`、`prompt`。

---

## 4. 运行时与 host 速查

### 环境

有：`fetch`、`Headers`、`Request`、`Response`、`URL`、`URLSearchParams`、`AbortController`、`AbortSignal`、`ReadableStream`、`TextEncoder`、`TextDecoder`、`atob`、`btoa`、`structuredClone`、`setTimeout`、`setInterval`、`queueMicrotask`、`performance`。

没有：`document`、`window`、`DOMParser`、`localStorage`、`XMLHttpRequest`、`WebSocket`、`Blob`、`FormData`、`crypto`、`console`、`WebAssembly`，以及 `process`、`require`、`Buffer` 等 Node.js 接口。

| 限制 | 数值 |
| --- | --- |
| 单个运行实例内存 | 32 MiB |
| Hook 返回值 | 16 MiB，600,000 个节点 |
| 单次 `fetch` | 2 分钟，最多 10 次重定向 |
| 桌面端普通 Hook | 25 秒 |
| 桌面端其他调用 | `suggest` 6 秒，`authStatus` 多数为 10 秒，`reportPlayProgress` 10 秒，`aiSearch` 90 秒 |
| 未导出 `allEpisodes` 时自动拼页 | 每页 100，最多 2000 集 |

一个插件会同时有多个运行实例，空闲 45 秒后回收。模块顶层变量只能当作可丢的缓存，跨调用的状态要放进 `host.kvSet` 或 `host.cacheSet`。

### `host` 方法

全部是同步方法。

| 方法 | 说明 |
| --- | --- |
| `config()` | `{ baseUrl, proxyUrl, direct, userAgent?, hevcAudioProbe?, cctvH5E? }` |
| `env()` | `{ apiVersion, hostVersion, platform, features }` |
| `supports(name)` | 当前主程序是否有这个能力，未知名字返回 `false` |
| `kvGet(key)` | 读持久化字符串，没有时返回 `undefined` |
| `kvSet(key, value)` | 写入。`value` 为 `null` 或 `undefined` 时删除。键以 `__` 开头的只留在内存 |
| `cacheGet(key, load?)` | 读内存缓存，没有时返回空字符串。`load` 为 `true` 时同一个键只让一个 Hook 去取，其他等待；每个 Hook 只能用一次 |
| `cacheSet(key, value)` | 写内存缓存，最多 40 项，键为空字符串时清空全部 |
| `secretGet(key)`、`secretSet(key, value)`、`secretDelete(key)` | 加密保存的凭据，3 个字符及以上的值会在报错里替换成 `[REDACTED]` |
| `getCookieHeader(url?)` | 会话里适用于该地址的 Cookie 串。`web_login` 插件得到空字符串 |
| `importCookie(raw, url?)` | 把 `k=v; k2=v2` 写进会话，并标记为已登录。含换行会被拒绝 |
| `clearCookies()` | 清空会话 |
| `configuredOrigins()` | 用户已确认的服务器地址 |
| `setConfiguredOrigins(list)` | 保存服务器地址，需要 `allowConfiguredOrigins` |
| `setPendingOrigins(list)`、`clearPendingOrigins()` | 测试连接时临时放行、撤销 |
| `md5Hex(s)`、`sha256Hex(s)`、`hmacSHA256Hex(secret, s)` | 十六进制摘要 |
| `randomHex(n = 16)` | `n` 个随机字节的十六进制，最多 4096 字节 |
| `nowMillis()` | 当前毫秒时间戳 |
| `sleepMillis(ms)` | 等待，最多 5000 毫秒，调用取消时提前结束 |
| `episodeLabel(season, number, name)` | 统一的集名，例如 `第1季 第2集 事故`。季未知传 `-1`，`0` 是特别篇 |
| `toSimplifiedChinese(text)` | 繁体转简体，不联网 |

脚本自己没写 `Cookie` 请求头时，`fetch` 会自动带上会话 Cookie，响应的 `Set-Cookie` 也会自动保存，`web_login` 除外。

### 跨端降级写法

判断能力，不判断平台，也不比较版本号：

```ts
export async function readChapter(bookId: string, itemId: string) {
  const md = await loadMarkdown(bookId, itemId);
  const chapter: any = {
    book_id: bookId, item_id: itemId, title: md.title, index: md.index, total: md.total,
    paragraphs: toPlainParagraphs(md.text),
  };
  if (host.supports("chapter_markdown.v1")) {
    chapter.format = "markdown";
    chapter.markdown = md.text;
  }
  return chapter;
}
```

`host` 上的方法是逐步加入的。要兼容没有 `supports` 的旧版本，写成 `host.supports?.("player.v2") ?? false`。

`host.env().platform` 目前有两处不够精确：Android TV 报告 `android`，网页版由服务端的桌面版内核运行，报告 `desktop`。因此网页版上 `supports()` 对桌面专属能力也返回 `true`。返回数据时要保留所有端都能用的字段，像上面的 `paragraphs` 一样，不能二选一。

---

## 5. 37 个 Hook

全部可以是同步函数或 `async` 函数。返回字段的完整定义见 [`sdk/mydouyin-plugin.d.ts`](../../sdk/mydouyin-plugin.d.ts)。

### 列表与搜索（7）

| Hook | 返回 | 说明 |
| --- | --- | --- |
| `channels()` | `ChannelSpec[]` | 动态频道，不导出时用清单里的 |
| `homeFeed(cursor)` | `HomeFeed` | 首次 `cursor` 为空字符串 |
| `browseCatalog(query)` | `BrowsePage` | 频道、分类、搜索和作者主页共用。`query.query` 是搜索词，`query.kind` 是频道 `id`，`query.page` 从 1 开始，`query.filters.list` 是「查看全部」或 `user:<id>:<token>` |
| `suggest(prefix)` | `Suggestion[]` | 搜索联想 |
| `shortDramaFeed(sort, cursor, limit)` | `ShortDramaFeed` | 竖屏流 |
| `watchCalendar(kind)` | `CalendarDay[]` | 追剧日历 |
| `aiSearch(prompt, emitDelta)` | `AISearchResult` | `emitDelta(text)` 逐段输出 |

### 详情与播放（7）

| Hook | 返回 | 说明 |
| --- | --- | --- |
| `detail(id)` | `WorkDetail` | 图文用 `content_kind: "gallery"` 加 `images` |
| `episodes(id, offset, limit)` | `EpisodePage` | 分页选集 |
| `allEpisodes(id)` | `EpisodeItem[]` | 可选，一次返回全部选集 |
| `resolvePlayable(token, preferred)` | `ResolvedStream` | 播放入口。`preferred` 可能是线路的 `provider_id`、`label` 或 `id`，也可能是 `direct` 或空 |
| `resolveEpisode(token)` | `EpisodeResolve` | 可选，`resolvePlayable` 没给 `lines` 时补线路列表 |
| `resolveLine(ticket)` | `LineOption` | 可选，`resolve_required: true` 的线路在选中时才解析。`ticket` 是线路 `url` 去掉 `resolve://` |
| `danmaku(episodeId, emitBatch, work)` | `DanmakuItem[]` | `emitBatch(items)` 可先送出一批，`work` 含片名和集数 |

### 登录（5）

| Hook | 返回 | 说明 |
| --- | --- | --- |
| `authStatus()` | `AuthInfo` | 访客会话要写 `signed_in: false, is_guest: true` |
| `importCookie(raw)` | 无 | 原始内容由脚本解析，再调用 `host.importCookie`。清单写了 `auth.cookieDomains` 时，网页扫码传来的是 `{"url","cookie"}` 形式的 JSON |
| `logout()` | 无 | 清会话和自己保存的登录信息 |
| `qrStart()` | `QRSessionStart` | 返回 `session_id`、`qr_url`、`expires_in_sec` |
| `qrPoll(sessionId)` | `QRSessionPoll` | `status` 为 `waiting`、`scanned`、`confirmed`、`expired`、`failed` |

### 阅读与笔记（5）

| Hook | 返回 | 说明 |
| --- | --- | --- |
| `readChapter(bookId, itemId)` | `ChapterContent` | 正文。`prev_id`、`next_id` 用于翻章 |
| `saveChapterProgress(bookId, itemId, paragraph, offset)` | 无 | 上报阅读位置 |
| `chapterNotes(bookId, itemId)` | `ChapterNote[]` | 划线与想法 |
| `addChapterNote(bookId, itemId, paragraph, note)` | 无 | `note` 为空是划线，否则是想法 |
| `removeChapterNote(id, thought)` | 无 | 删除一条 |

### 漫画（2）

| Hook | 返回 | 说明 |
| --- | --- | --- |
| `comicChapter(bookId, chapterId)` | `ComicChapter` | `pages` 按阅读顺序，每项含 `index` 和 `url` |
| `saveComicProgress(progress)` | 无 | 参数是一个对象 |

### 社区互动（8）

| Hook | 返回 | 说明 |
| --- | --- | --- |
| `comments(workId, cursor, rootId, replyCursor, avatarsLater)` | `CommentsPage` | `rootId` 不为空时取该评论的回复 |
| `postComment(workId, text, targetCommentId)` | `CommentItem` | `targetCommentId` 不为空时是回复 |
| `interact(workId, action, on)` | 无 | `action` 为 `like`、`collect`、`follow`、`repost`、`watched` |
| `collectionBoards()` | `CollectionBoard[]` | 收藏夹列表，与下一个一起导出才生效 |
| `collectToBoard(workId, boardId)` | 无 | 收藏到指定收藏夹 |
| `userProfile(userId)` | `UserProfile` | 作者主页头部 |
| `emojis()` | `Record<string, string>` | 表情名到图片地址 |
| `translate(targetId, destLang)` | `PostTranslation` | 原生翻译，简介的 `targetId` 是 `profile:<id>` |

### 设置与进度（3）

| Hook | 返回 | 说明 |
| --- | --- | --- |
| `settingsSchema()` | `SettingsSchema` | 字段类型为 `toggle`、`select`、`text`、`password`、`button`、`list` |
| `callAction(actionId, payload)` | `ActionResult` | `payload` 的值都是字符串。返回 `reload: true` 会清缓存并刷新 |
| `reportPlayProgress(event)` | 无 | `event.event` 为 `start`、`progress`、`pause`、`stop` |
| `watchHistory()` | `WatchRecord[]` | 登录账号在站点上的观看记录，最近的在前。桌面端在登录后和回到插件时并入「继续观看」，本机更新的记录和删过的记录不会被覆盖 |

不支持某个调用时，抛出消息为 `ERR_UNSUPPORTED` 的错误，主程序按“没有这个功能”处理。

---

## 6. 五端支持与降级

下表与 [`internal/plugin/host_api.go`](../../internal/plugin/host_api.go) 的 `hostFeatures` 一致。「起始版本」是桌面版版本号。

| 能力名 | 起始版本 | 桌面 | Android 手机 | Android TV | iOS | 网页版 | 不支持时 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `player.v2` | 0.3.40 | 有 | 有 | 有 | 有 | 无 | 网页版按普通方式播放 |
| `work.related.v1` | 0.3.40 | 有 | 有 | 有 | 有 | 无 | 网页版不显示相关推荐 |
| `media_transform.v1` | 0.3.41 | 有 | 有 | 有 | 有 | 有 | |
| `poster_transform.v1` | 0.3.36 | 有 | 有 | 有 | 有 | 有 | |
| `to_simplified.v1` | 0.3.41 | 有 | 有 | 有 | 有 | 有 | |
| `chapter_markdown.v1` | 0.3.44 | 有 | 无 | 无 | 无 | 无 | 只显示 `paragraphs`，两种都要填 |
| `episode_locked.v1` | 0.3.45 | 有 | 有 | 有 | 无 | 无 | 桌面置灰，手机和电视切集时跳过 |
| `chapter_notes.v1` | 0.3.44 | 有 | 无 | 无 | 无 | 无 | 没有划线和想法入口，正文要能单独阅读 |
| `auth.web_sign.v1` | 0.3.30 | 有 | 有 | 有 | 有 | 无 | 网页版请同时声明 `cookie_auth` 或 `qr_login` 提供登录 |
| `network.user_agent.v1` | 0.3.38 | 有 | 有 | 有 | 有 | 有 | |
| `home_preload.v1` | 0.3.22 | 有 | 无 | 无 | 无 | 无 | 滚到页尾才加载，`homeFeed` 仍要正常分页 |
| `ui_slots.v1` | 0.3.30 | 有 | 无 | 无 | 无 | 无 | 忽略 `view`、`viewOptions` 和频道图标，按 `kind` 显示 |
| `kit.v1` | 0.3.46 | 有 | 有 | 有 | 有 | 有 | 宿主内置 `mydouyin:kit/{danmu,tmdb,http,text}`，使用这些模块时写入 `requires` |
| `media.h5e` | 0.3.19 | 有 | 无 | 无 | 无 | 无 | 改用不加密的线路 |

- `media.h5e` 需要桌面窗口装载的解密器。终端命令里没有，所以写进 `requires` 的插件过不了命令行的 `verify` 和 `install`，应放在 `optionalFeatures`。
- 降级的原则是数据完整、增强可选：先返回所有端都能用的内容，再附加增强字段。

---

## 7. verify 体检

```sh
mydouyin plugin verify <dir|.zip|.mdp|id> [--probe]
```

有任何一步 `FAIL`，退出码为 1，可直接用于 CI。`WARN` 不影响退出码，但每一条都要看。整次运行最多 20 秒。

加载阶段先编译脚本，并检查 `apiVersion`、`requires` 和 `player` 的取值。这里失败会直接报“加载插件目录失败”，后面的步骤不会执行。

| 步骤 | 失败条件 | 告警条件 |
| --- | --- | --- |
| `manifest` | 缺 `id` 或 `label`，`id` 不合法 | |
| `fields` | `manifest.json` 有主程序不认识的字段，或类型不对 | |
| `policy` | `group`、`layout`、`proxyPolicy`、频道 `kind`、`view` 的值不在允许范围；`optionalFeatures` 有未知名字；`allowedHosts` 带了协议或路径；`baseUrl` 或登录地址不是完整 URL | `allowedHosts` 含 `*`；`baseUrl` 或登录地址的域名不在 `allowedHosts` |
| `hooks` | 能力缺少必需 Hook | 能力缺少可选 Hook；导出了 Hook 但没声明能力；能力名不认识 |
| `icon` | 写了 `iconPng` 但文件不存在、不是 PNG、小于 16×16，或四角不透明 | |
| `channels` | `channels()` 抛错 | |
| `homeFeed`（`--probe`） | 抛错；卡片没有 `id`；封面不是 `http(s)://`；有卡片且 `has_more` 为真但 `next_cursor` 为空 | 没有卡片时 `next_cursor` 为空 |
| `browseCatalog`（`--probe`） | 抛错；卡片没有 `id`；封面不是 `http(s)://` | |

另外，用到只有部分端支持的能力时会列出不支持的端和降级方式。

`verify` 不检查 `detail`、选集、播放、登录和评论。这些要用 `--plugin-dev` 在界面里实际走一遍。

---

## 8. 打包、同步与市场发布

### 打包

- 压缩包不超过 24 MiB，包内单个文件不超过 8 MiB。
- 支持目录、`.zip`、`.mdp`。包内有多层目录时，取路径最短的 `manifest.json` 所在目录为根。
- 隐藏文件和 `__MACOSX` 会忽略。`node_modules` 只在从目录安装时忽略，自己打 zip 时要排除。
- 用 `manifest.json` 直链安装时，只会下载入口脚本、`icon` 和 `iconPng`，不会下载被 `import` 的其他文件和频道图标。多文件插件请发布 `.mdp` 或 GitHub 目录链接。

### 同步到手机和电视

在电脑上安装插件，配对后点「立即同步」；或把 `.mdp`、`.zip` 传到设备，从「设置 → 插件市场」安装。步骤见[插件指南](../plugins.md#把自己的插件装到手机和平板)。

### 发布订阅源

订阅源是一个 JSON 文件，不超过 2 MiB：

```json
{
  "updatedAt": "2026-12-30",
  "plugins": [
    {
      "id": "mysite",
      "name": "MySite",
      "label": "我的站点",
      "version": "0.1.0",
      "author": "you",
      "description": "一句话说明",
      "capabilities": ["home", "catalog", "detail", "search"],
      "iconUrl": "https://example.com/mysite/icon.png",
      "downloadUrl": "https://example.com/mysite-0.1.0.mdp",
      "sha256": "<压缩包的 SHA-256>"
    }
  ]
}
```

规则：

- **不能占用官方插件 ID。** 第三方源里与官方插件同 ID 的条目会被忽略。比较时不分大小写，并去掉末尾的点和空格，`Twitter` 和 `twitter.` 都算 `twitter`。
- **`official: true` 无效。** 第三方源的条目一律按非官方处理，来源地址由主程序填写。`official` 也不是 `manifest.json` 的字段，写进去 `verify` 会报错。
- **先到先得。** 几个第三方源有相同 ID 时，排在前面的源生效。
- **ID 要对得上。** 从市场安装时，下载到的包里的 `id` 必须与条目一致。
- **用了 `requires` 就写进索引。** 把 `manifest.json` 的 `requires` 原样抄到条目里，再用 `minAppVersion` 写明桌面端从哪个版本起支持（如 `"0.3.46"`，见 `sdk/compat-matrix.json` 的 `since`）。旧版客户端会在下载前提示需要升级；不写的话，要下载后才会提示，而且说不出该升到哪个版本。
- **建议填写 `sha256`。** 填了就会校验，不匹配则拒绝安装。它按压缩包计算，所以 `downloadUrl` 要指向 `.zip` 或 `.mdp`。

### 权限披露

桌面端安装非官方插件时，先下载，再列出来源和权限，用户点「确认安装」后才写入磁盘。通过链接安装与官方插件同 ID 的包时，会额外提示将替换官方插件。

| 声明 | 用户看到的说明 | 高风险 |
| --- | --- | --- |
| `allowedHosts: ["*"]` | 可访问任意网站 | 是 |
| `allowConfiguredOrigins: true` | 可访问你在插件里填写的任意服务器，包括局域网设备 | 是 |
| `auth.webSign`、`cookie_auth`、`web_login` | 会用到你的网页登录并读取 Cookie，附涉及的域名 | 是 |
| 具体的 `allowedHosts` | 列出每个域名 | 否 |

非官方插件不会在后台静默更新，每次更新都会重新确认。命令行 `plugin install` 不弹出确认，执行前请自己核对来源。

发布前过一遍[踩坑宝典](plugin-pitfalls.md)的[发布前清单](plugin-pitfalls.md#发布前清单)。
