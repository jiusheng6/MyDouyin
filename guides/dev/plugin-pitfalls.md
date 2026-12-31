# 插件踩坑宝典

[返回插件指南](../plugins.md) · [开发者手册](plugin-sdk.md) · [AI 写插件速查包](../../sdk/AI_GUIDE.md)

这里收录项目里真实踩过的坑，以及从源码限制里能直接推出的坑。每条都按「现象、根因、正确写法、检查与依据」来写。

「检查」一栏说明 `mydouyin plugin verify` 能不能发现：

- **verify 拦截**：对应步骤 `FAIL`，退出码为 1。
- **verify 告警**：出现 `WARN`，不影响退出码。
- **加载时拒绝**：插件装不上，也跑不到 `verify` 的步骤。
- **运行时报错**：调用时才会失败。
- **无自动检查**：只能靠自测。

## 目录

1. [登录与风控](#1-登录与风控)
2. [网络与媒体](#2-网络与媒体)
3. [UI 模板与跨端](#3-ui-模板与跨端)
4. [图标与打包](#4-图标与打包)
5. [JS 运行时边界](#5-js-运行时边界)
6. [安全与合规](#6-安全与合规)
7. [发布前清单](#发布前清单)

---

## 1. 登录与风控

### 1.1 登录后跳到另一个主域名，Cookie 收不到（#1563）

- **现象**：小红书国际版账号扫码后，网页显示已登录，应用里仍是未登录。
- **根因**：国际版账号会跳到 `rednote.com`，登录态只写在 `.rednote.com`。登录窗口只读 `.xiaohongshu.com` 的 Cookie，而且原站接口也不认这个会话。
- **正确写法**：
  1. 在 `auth.cookieDomains` 里列出其他主域名，并把它们加进 `network.allowedHosts`。
  2. 写了 `cookieDomains` 后，网页扫码传给 `importCookie` 的是 `{"url","cookie"}` 形式的 JSON。按 `url` 判断是哪个站点。
  3. 记住会话属于哪个站点，之后的请求都发到那个站点的接口域名。

  ```json
  {
    "network": { "allowedHosts": ["*.xiaohongshu.com", "*.rednote.com"] },
    "auth": { "cookieDomains": ["rednote.com"] }
  }
  ```

- **检查与依据**：无自动检查。见 [`auth_spec.go`](../../internal/plugin/auth_spec.go) 的 `CookieDomains`、[`plugin_qr.go`](../../internal/app/plugin_qr.go) 的 `pluginWebCookieSites`、[`xhs/api.ts`](../../internal/plugin/builtin/xhs/api.ts) 的 `importTo`。`cookieDomains` 只用于网页扫码，不用于 `webSign`。

### 1.2 Cloudflare 人机验证无限循环（#1551）

- **现象**：在登录窗口通过了验证，脚本请求仍返回验证页，再验证还是一样。
- **根因**：`cf_clearance` 绑定拿到它时的 User-Agent。登录窗口和脚本请求的 UA 不同，Cookie 就无效。
- **正确写法**：设置 `network.userAgent`，登录页和脚本请求会用同一个值，脚本里自己设的 UA 会被替换。其他代码需要 UA 时，读 `host.config().userAgent`。视频流不受它影响，播放地址也校验 UA 时，要在 `ResolvedStream.headers` 里单独带上。
- **检查与依据**：值含非可打印 ASCII 时加载时拒绝，其余无自动检查。见 [`types.go`](../../internal/plugin/types.go) 的 `NetworkPolicy.UserAgent`、[`host_http.go`](../../internal/plugin/host_http.go) 的 `pluginRoundTripper.RoundTrip`。

### 1.3 伪装 UA 触发浏览器指纹风控（#1842，尚未确认）

- **现象**：Windows 上登录 X，填完账号后点「下一步」，页面提示「出错了。请重试。」。
- **根因**：目前是怀疑，没有实测结论。Windows 的 Cookie 登录窗口默认把 WebView2 报成 Firefox，这样能通过 Google 登录。但 WebView2 的内核是 Chromium，UA 和实际指纹对不上，X 可能因此拒绝。
- **正确写法**：
  - 不要随便写一个别家浏览器的 `userAgent`。确实要写时，选与内核一致的 UA，并在 Windows 和 macOS 上各走一遍登录。
  - 始终声明 `cookie_auth` 并实现 `importCookie`，网页登录走不通时用户还能导入 Cookie。
- **检查与依据**：无自动检查。见 [`plugin_cookie_web_login.go`](../../internal/app/plugin_cookie_web_login.go) 的 `pluginCookieWebPageOptions`、[`yt_auth.go`](../../internal/app/yt_auth.go) 的 `ytVerifyPageOptions`。进展看 [#1842](https://github.com/margbug01/MyDouyin/issues/1842)。

### 1.4 访客 Cookie 被当成登录态

- **现象**：没登录就显示已登录；或者登录窗口一打开就自动关闭；或者重新登录时一直是旧账号。
- **根因**：很多站点对访客也下发会话 Cookie。只判断“有没有某个 Cookie”分不清访客和用户。另外 `wd`、`dpr` 这类 Cookie 会不断变化，被误认为登录状态变了。
- **正确写法**：
  - `authStatus()` 请求一次“我是谁”接口再下结论。访客返回 `{ signed_in: false, is_guest: true }`。
  - `importCookie` 发现是访客会话时抛错。
  - `auth.clearCookies` 只列登录相关的 Cookie 名，保留设备标识，重新登录时不容易触发风控。留空会清掉该域名下的全部 Cookie。
  - `auth.volatileCookies` 列出会变但与登录无关的名字。写了 `auth` 就不再有默认值，`wd`、`dpr`、`rur` 要自己列。
- **检查与依据**：无自动检查。见 `auth_spec.go` 的 `ShouldClearWebQRCookie` 和 `IsVolatileAuthCookie`。写法参考 [`xhs/manifest.json`](../../internal/plugin/builtin/xhs/manifest.json) 和 [`ins/manifest.json`](../../internal/plugin/builtin/ins/manifest.json)。

### 1.5 第三方登录弹窗打不开

- **现象**：点「使用 Google 登录」没有反应。
- **根因**：登录窗口只允许名单内的 HTTPS 弹窗。写了 `auth` 但没写 `popupHosts` 时，`webSign` 的默认名单不再生效。
- **正确写法**：用 `auth.webSign` 时列全：

  ```json
  { "auth": { "webSign": true, "popupHosts": ["google.com", "googleusercontent.com", "apple.com"] } }
  ```

  没开 `webSign` 的普通 Cookie 登录窗口不读 `popupHosts`，它固定允许 Google、Apple、X 和插件自己的域名。
- **检查与依据**：无自动检查。见 `auth_spec.go` 的 `ExtraPopupHosts`、[`plugin_websign.go`](../../internal/app/plugin_websign.go) 的 `allowPluginWebSignPopupForManifest`、`plugin_cookie_web_login.go` 的 `pluginAllowCookieLoginPopup`。

### 1.6 登录页用自定义协议跳到外部浏览器

- **现象**：登录到一半跳出系统 Safari，应用里一直等不到登录结果。
- **根因**：X 会跳转到 `x-safari-https://redirect.x.com/...`，这个协议由系统浏览器接管。
- **正确写法**：主程序的 Cookie 登录窗口会拦下所有非 `http(s)` 跳转，其中 X 的地址会改写回 `https://x.com/...`。这条改写只针对 X。其他站点如果也这样跳转，会停在原页面，需要在 `loginUrl` 里选一个不触发跳转的登录地址，或改用导入 Cookie。`popupHosts` 解决不了这个问题。
- **检查与依据**：无自动检查。见 `plugin_cookie_web_login.go` 的 `pluginRewriteBlockedLoginRedirect`。

### 1.7 短期令牌过期后不会自动续（#1754）

- **现象**：微信读书登录约 90 分钟后掉线，每本书都提示重新登录。
- **根因**：`wr_skey` 有效期 90 分钟，`wr_rt` 有效期一年。续期代码早就有，但前提是 Cookie 里还有 `wr_skey`。它一过期，宿主就不再带它，插件判断为未登录，续期一次也没发出去。
- **正确写法**：
  - 只要长期令牌还在就算已登录。
  - 短期令牌不在时，先续期再发请求，不要等服务器报错。
  - 并发请求共用一次续期，用 `host.cacheGet(key, true)` 让其他调用等待。
  - 测试用的假服务器要给 Cookie 加 `Max-Age`，否则测不出来。
- **检查与依据**：无自动检查。见 [`weread/api.ts`](../../internal/plugin/builtin/weread/api.ts) 的 `signedIn`、[`weread_plugin_test.go`](../../internal/plugin/weread_plugin_test.go)。

### 1.8 把同名用户当成本人（#1764）

- **现象**：Instagram 账号 `@g2vv990` 登录后，主页打开的是另一个人 `@g2vv`。
- **根因**：接口没返回用户名，插件拿显示名代替，再用显示名去搜索，取了第一条结果。
- **正确写法**：用站点给的账号 ID（这里是 `ds_user_id`）识别本人。`user_id` 填 ID，`nickname` 只用于显示。拿不到用户名就留空，不要用显示名补。搜索结果不要默认取第一条。修正后，旧缓存要用新的键名或版本前缀作废。
- **检查与依据**：无自动检查。见 [`ins_own_account_1764_test.go`](../../internal/plugin/ins_own_account_1764_test.go)、[`ins/api.ts`](../../internal/plugin/builtin/ins/api.ts) 的 `sessionFingerprint`。

### 1.9 自建媒体服务器按客户端名拦截（#1641）

- **现象**：部分 Emby 服务器连接失败或首页空白，接口返回 `403 CLIENT_BLOCKED`。
- **根因**：服主限制了可接入的客户端名，`MyDouyin` 不在名单里。
- **正确写法**：
  - 识别这个错误并原样告诉用户，不要统一显示成“无法连接”，也不要自动换名重试。
  - 在 `settingsSchema` 里提供默认关闭的兼容开关，说明会以什么名义访问，由用户决定。
  - 开关要同时作用于接口、播放和字幕请求。
- **检查与依据**：无自动检查。见 [`emby/api.ts`](../../internal/plugin/builtin/emby/api.ts) 的 `compatClient`。

---

## 2. 网络与媒体

### 2.1 线路标识为空或重复（#1757）

- **现象**：桌面能看到 35 条线路，手机和电视只显示四五条。
- **根因**：移动端内核曾按 `provider_id` 去重，并跳过没有 `provider_id` 的线路。现在会列出全部线路，但选中的线路仍靠标识记住，标识不稳定，切到下一集就会丢。
- **正确写法**：
  - 每条线路都填 `id`、`provider_id`、`label`，同一集里 `label` 不重复。
  - `provider_id` 和 `label` 在各集之间保持不变，不要把每集不同的 ID 拼进去。
  - `resolvePlayable(token, preferred)` 要同时按 `provider_id`、`label`、`id` 匹配，匹配不到时自动选一条。
- **检查与依据**：无自动检查。见 [`mode_plugin.go`](../../internal/core/mode_plugin.go) 的 `pluginLineIDs`：依次取不重复的 `provider_id`、不重复的 `label`、`id`。

### 2.2 服务器漏发中间证书，手机连不上（#1772）

- **现象**：自建 Jellyfin 或 Emby 桌面正常，手机上只显示 `fetch failed`。
- **根因**：Windows 和 macOS 会自动补全中间证书，Android 和 Linux 上的 Go 不会，报 `x509: certificate signed by unknown authority`。
- **正确写法**：宿主已经会按证书里的地址取回中间证书再完整校验，插件不用处理，也没有关闭证书校验的选项。插件要做的是把 `error.cause` 里的具体原因显示出来：

  ```ts
  try {
    await fetch(url);
  } catch (e: any) {
    throw new Error(`连接失败：${e?.cause?.message || e?.message || e}`);
  }
  ```

  没有装进系统的自签名证书仍会被拒绝，请让用户修好证书链。
- **检查与依据**：运行时报错。见 [`host_chain.go`](../../internal/plugin/host_chain.go) 的 `chainTransport`。

### 2.3 实时转码流被两处同时读取（#1441）

- **现象**：从中间续播 Emby 转码线路时卡住，分片返回 404。
- **根因**：服务器边读边转码，一个会话只有一个 ffmpeg。画面和声音分开读取时，各自要求不同位置，ffmpeg 被来回拽着重启。
- **正确写法**：服务器实时转码的线路加 `transcoded: true`。`LineOption`、`ResolvedStream`、`AudioTrack` 都有这个字段，切换后仍是转码的要逐个标上。直连和只换封装的线路不要标，否则会失去进度条预览等功能。
- **检查与依据**：无自动检查。见 `types.go` 的 `LineOption.Transcoded`、[`plugin_player.go`](../../internal/app/plugin_player.go) 的 `opts.OneReader`。

### 2.4 HLS 清单或分片套了一层壳（#1662）

- **现象**：播放地址能打开，但播放器不认。内容是 Base64 文本，或分片前面多了一段 PNG 头。
- **根因**：站点把清单和分片伪装成图片或文本。
- **正确写法**：声明 `media_transform`，由宿主代理解包，不要在脚本里下载分片。

  ```ts
  const media_transform = {
    manifest: { encoding: "base64", content_type: "application/vnd.apple.mpegurl" },
    segment: { strip_prefix: btoa("PNG"), content_type: "video/mp2t" },
  };
  ```

  - `encoding` 只能是空、`identity`、`base64`、`gzip`。
  - `strip_prefix`、`strip_suffix` 是 Base64，各不超过 64 KiB。内容对不上会报错，不会跳过。
  - 解包前后都不能超过 16 MiB，所以不能用在整部 MP4 上。
  - `content_type` 有固定的允许列表，见源码。
- **检查与依据**：运行时报错。见 [`response_transform.go`](../../internal/media/response_transform.go)。

### 2.5 封面经过 AES 加密（#1487）

- **现象**：封面全部空白，单独下载下来不是图片。
- **根因**：站点对图片做了 AES-CBC 加密。
- **正确写法**：在卡片上写 `poster_transform`。`key` 为 16、24 或 32 字节，`iv` 为 16 字节，二进制值要带 `hex:` 或 `base64:` 前缀，不带前缀会当成 UTF-8 文本。列表和 `detail().card` 都要写。声明只保存在内存里，重启后旧封面要重新加载卡片才能显示。
- **检查与依据**：运行时报错，`verify` 不会尝试解密。见 [`poster.go`](../../internal/plugin/poster.go)。

### 2.6 用 `data:` 地址当图片（#1786）

- **现象**：封面或正文图片不显示。
- **根因**：图片地址只接受 `http` 和 `https`，`data:`、`blob:` 和包内相对路径都会拒绝。
- **正确写法**：返回站点的真实图片地址，`//cdn.example.com/a.jpg` 补成 `https:`。没有封面就不写 `poster_url`，由界面显示占位图。
- **检查与依据**：`homeFeed` 和 `browseCatalog` 的封面由 `verify --probe` 拦截，正文、头像和评论图片无自动检查。见 [`registry.go`](../../internal/plugin/registry.go) 的 `checkCards`、[`image.go`](../../internal/core/image.go)。

### 2.7 跳转后的 CDN 域名不在白名单（#1362）

- **现象**：接口能通，取数据或播放时报 `host ... is not allowed` 或 `origin ... is not authorized`。
- **根因**：302 之后的域名也要通过检查。Emby 服务器会把视频流跳转到 CDN，用户只配置了服务器地址。
- **正确写法**：
  - 脚本的 `fetch`：重定向的每一跳都要在 `allowedHosts` 里。用抓包列全域名。
  - `*.example.com` 不匹配 `example.com`，两个都要写。
  - 用 `allowConfiguredOrigins` 的插件：播放和封面请求可以自动跳到公网 CDN，跳转时会去掉令牌和 Referer 等请求头。不要自己解析清单，再把 CDN 加进 `setConfiguredOrigins`。
  - 跳到另一个没配置过的内网地址仍会拒绝，请让用户直接填写那个地址。
- **检查与依据**：`baseUrl` 和登录地址由 verify 告警，跳转后的域名在运行时报错。见 `host_http.go` 的 `checkRedirect` 和 `allowPublicMedia`、[`emby_cdn_1362_test.go`](../../internal/plugin/emby_cdn_1362_test.go)。

---

## 3. UI 模板与跨端

### 3.1 只填 `markdown`，其他端看不到正文（#1786）

- **现象**：桌面显示正常，手机和电视上章节是空的；或者桌面上图片只剩说明文字，链接点不动。
- **根因**：`format: "markdown"` 只在桌面 `layout: "feed"` 的正文栏生效，其他阅读器都显示 `paragraphs`。Markdown 里的链接和图片只认完整的 `http(s)` 地址。
- **正确写法**：`markdown` 和 `paragraphs` 都填。相对地址先补全：

  ```ts
  const abs = (href: string) => new URL(href, "https://github.com/owner/repo/raw/main/").href;
  ```

  图片在 `images` 里也写一份：`index` 指向 `paragraphs` 中留空的那一段。
- **检查与依据**：无自动检查。见 `types.go` 的 `ChapterContent.Format`、[`plugin_markdown.go`](../../internal/app/plugin_markdown.go)。

### 3.2 未更新的分集（#1830）

- **现象**：连载剧想显示还没上线的集数，点开却报错。
- **根因**：以前选集没有“不可播放”的状态。
- **正确写法**：桌面 0.3.45 起，`EpisodeItem` 可以写 `locked: true` 和说明文字 `note`。桌面会置灰并跳过，手机和电视在切集时跳过，但不置灰。iOS 和网页版没有适配，更早的主程序会忽略这两个字段，把它当普通分集。所以要同时做到：
  - 只在 `host.supports("episode_locked.v1")` 为真时返回未更新的集。
  - 标题写明状态，例如「第33集（未更新）」。
  - `resolvePlayable` 遇到这类 `token` 时抛出「这一集还没更新」。
- **检查与依据**：无自动检查。能力见 [`host_api.go`](../../internal/plugin/host_api.go) 的 `FeatureEpisodeLocked`，字段由提交 `e40c0b34` 加入。

### 3.3 首页翻页重复或停不下来（#928）

- **现象**：开了 `homePreload` 后，同一批卡片重复出现，或只剩「加载更多」按钮。
- **根因**：续页按 `work_id` 去重，没有时用 `id`。同一作品每页给不同 ID，就去不掉重复。游标没变，或整页都是旧卡片时，主程序会停止自动加载，避免死循环。
- **正确写法**：
  - `id` 和 `work_id` 用站点的稳定 ID，不要拼时间戳、随机数或签名。
  - 每页返回新的 `next_cursor`。到底时返回 `has_more: false`，不要重复上一个游标。
  - 分区沿用同一个 `id`，新卡片会接在后面。
  - `homePreload` 只作用于桌面的书架式首页，其他端仍靠正常分页。
- **检查与依据**：`has_more` 为真但游标为空时，`verify --probe` 拦截。重复 ID 和不变的游标无自动检查。见 [`plugin_state.go`](../../internal/app/plugin_state.go) 的 `pluginHomePreload`。

### 3.4 没声明能力，进错页面（#1832）

- **现象**：阅读插件在电视上显示「播放」，点开后尝试播放文章；漫画打开成视频播放器。
- **根因**：各端按 `capabilities` 决定打开哪种页面。`group: "read_listen"` 的插件如果没声明 `reader` 或 `comic`，还会被当成音频。早期 Android 端写死了可阅读的来源，第三方插件声明了也不行，`mobile-v0.4.24` 起改为按能力判断。
- **正确写法**：文字声明 `reader`，漫画声明 `comic`，声音声明 `audio`，不要指望从 `group` 或 `layout` 推断。音频卡片再加 `content_kind`。
- **检查与依据**：导出了 `readChapter` 或 `comicChapter` 但没声明能力时，verify 告警；声明了但没导出时，verify 拦截。`audio` 不检查。见 `types.go` 的 `IsAudio`、[`compile.go`](../../internal/plugin/compile.go) 的 `checkHooks`。

### 3.5 窄屏下比例和标题错乱（#1750）

- **现象**：分屏后图片只剩一小条；手机上封面裁掉关键内容，标题挤成一团。
- **根因**：桌面笔记页原来固定左右两列，右侧至少占 320。现在可用宽度不到 710 时自动改为上下排列。封面则按声明的比例显示，没声明就用默认值。
- **正确写法**：
  - 知道原图尺寸就在卡片上给 `width` 和 `height`，不知道就给 `cover_aspect`。
  - 竖图、横图混排的频道，在清单里设 `cardAspect` 作为兜底。
  - 比例会限制在 0.45 到 2.40，超长图会被裁切。
  - `title` 只放标题，集数、时长、更新状态放 `remarks`。
  - `viewOptions` 只有桌面使用，不要靠它修正手机排版。
- **检查与依据**：无自动检查。见 [`ui_slots.go`](../../internal/plugin/ui_slots.go) 的 `ResolveCardAspect`、[`plugin_note.go`](../../internal/app/plugin_note.go)。

### 3.6 网页版和电视的平台名不精确

- **现象**：用 `host.env().platform === "android_tv"` 或 `"web"` 写的分支从不执行。
- **根因**：平台取自内核的编译目标。电视和手机是同一个 Android 内核，报告 `android`；网页版由服务端的桌面版内核运行，报告 `desktop`，`supports()` 也按桌面回答。
- **正确写法**：不要按平台分支。基础字段始终填写，增强字段附加在上面。
- **检查与依据**：无自动检查。见 `host_api.go` 的 `buildPlatform`。

---

## 4. 图标与打包

### 4.1 图标四角发白

- **现象**：深色界面上，图标外面有一圈白色方角。
- **根因**：macOS 的 `qlmanage -t` 和 `sips` 转 SVG 时会垫一层不透明白底。
- **正确写法**：
  - 导出 128×128 的 RGBA PNG，圆角之外 `alpha` 为 0。画布先清成透明再绘制。
  - 圆角按 `viewBox="64 64 896 896"`、`rx="206"`。完整规范见 [`AGENTS.md`](../../AGENTS.md)。
  - SVG 里不要用 `<text>`，文字转成 `<path>`。
  - 改了图标要递增 `version`，否则已安装的用户看不到。
- **检查与依据**：写了 `iconPng` 时，`verify` 的 `icon` 步骤拦截。没写 `iconPng` 就不检查。见 [`icon_norm.go`](../../internal/plugin/icon_norm.go) 的 `CheckIconPNGTransparentCorners`。

### 4.2 包太大

- **现象**：安装时报 `exceeds ... bytes`。
- **根因**：压缩包上限 24 MiB，包内单个文件上限 8 MiB。
- **正确写法**：不要打包 `node_modules`、源图和测试数据。从目录安装时会自动跳过 `node_modules` 和隐藏文件，自己打的 zip 只跳过隐藏文件和 `__MACOSX`。大的数据表放到站点或 CDN 上按需取。
- **检查与依据**：对 `.zip`、`.mdp` 运行 `verify` 时加载时拒绝。对目录运行 `verify` 不检查大小，所以发布前要对成品包再跑一次。见 [`bundle.go`](../../internal/plugin/bundle.go)。

### 4.3 `import` 找不到模块

- **现象**：报 `unsupported non-relative module import` 或 `escapes plugin directory`。
- **根因**：没有 npm 解析，脚本只能导入包内的相对路径，或宿主内置的共享工具模块 `mydouyin:kit/*`（`danmu`、`tmdb`、`http`、`text`，对应能力 `kit.v1`）。
- **正确写法**：
  - 导入包内文件：`import { sign } from "./sign"`。会依次尝试原路径、`.ts`、`.js`、`/index.ts`、`/index.js`。写 `./sign.js` 时也会找 `./sign.ts`。
  - 导入宿主共享工具：`import { fetchDanmaku } from "mydouyin:kit/danmu"`（无需随包分发，记得在 `manifest.json` 写 `"requires": ["kit.v1"]`）。
  - 需要第三方库时，先用打包工具打成一个文件，并确认它不依赖 Node.js 或 DOM。
  - 多文件插件不要用 `manifest.json` 直链分发，这种方式只下载入口脚本和图标。
- **检查与依据**：静态 `import` 加载时拒绝。见 `compile.go` 的 `resolveModule`、[`market.go`](../../internal/plugin/market.go) 的 `PullBundleFromURL`。

### 4.4 清单字段拼错却没有提示

- **现象**：写了 `card_aspect` 或 `allowed_hosts`，安装成功但不起作用。
- **根因**：为了兼容新旧版本，加载时会忽略未知字段。
- **正确写法**：清单一律小驼峰，用 [`sdk/manifest.schema.json`](../../sdk/manifest.schema.json) 做编辑器校验。Hook 返回的数据则用下划线，例如 `poster_url`、`has_more`。
- **检查与依据**：清单字段由 `verify` 的 `fields` 步骤拦截。Hook 返回值里的错误字段无自动检查，会被直接忽略。见 `host_api.go` 的 `checkManifestFields`。

---

## 5. JS 运行时边界

### 5.1 内存和返回值上限

- **现象**：报 `memory limit exceeded`，或大列表返回失败。
- **根因**：每个运行实例最多 32 MiB 内存，Hook 返回值最多 16 MiB、600,000 个节点。响应文本、解析后的对象和中间字符串都算在内。
- **正确写法**：按 `limit` 分页，只保留要用的字段，用完的大字符串不要留在模块变量里。弹幕用 `emitBatch` 分批送出。不要在脚本里下载视频或图片。
- **检查与依据**：运行时报错。见 [`runtime.go`](../../internal/plugin/runtime.go) 的 `pluginMemoryLimit`、`maxDecodeBytes`、`maxDecodeNodes`。

### 5.2 19 位 ID 末几位变成 0

- **现象**：`1234567890123456789` 变成 `1234567890123456800`，详情打开的是别的内容或 404。
- **根因**：JavaScript 数字超过 2^53 就不精确，`JSON.parse` 和 `res.json()` 都会丢精度。
- **正确写法**：有字符串版本的字段（如 `id_str`）就用它。没有时先取文本，把大整数加上引号再解析：

  ```ts
  function parseBigJSON(raw: string): any {
    return JSON.parse(raw.replace(/"(?:\\.|[^"\\])*"|-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?/g,
      (m) => (/^-?\d{16,}$/.test(m) ? `"${m}"` : m)));
  }
  const data = parseBigJSON(await res.text());
  ```

  正则的前半段先吃掉整个字符串，正文里的长数字不会被改坏。很大的响应可以参考 [`zhihu/sign.ts`](../../internal/plugin/builtin/zhihu/sign.ts) 的 `quoteBigJSONInts`，它只扫描一遍，不用正则。
- **检查与依据**：无自动检查。发布前拿一个真实的长 ID 从列表走到详情。

### 5.3 用了浏览器或 Node.js 接口

- **现象**：报 `document is not defined`、`console is not defined`、`Buffer is not defined`。
- **根因**：运行环境不是浏览器，也不是 Node.js。连 `console` 和 `crypto` 都没有。
- **正确写法**：

  | 想用 | 改用 |
  | --- | --- |
  | `DOMParser`、`document` | 字符串处理或正则，优先找 JSON 接口 |
  | `localStorage` | `host.kvGet`、`host.kvSet` |
  | `crypto.getRandomValues` | `host.randomHex` |
  | `crypto.subtle` | `host.md5Hex`、`host.sha256Hex`、`host.hmacSHA256Hex`，其他算法用纯 JS 实现 |
  | `Buffer` | `Uint8Array`、`TextEncoder`、`atob`、`btoa` |
  | `FormData` | `URLSearchParams`，或手工拼 multipart |
  | `console.log` | 调试时抛出带内容的 `Error`，发布前删掉 |

- **检查与依据**：模块顶层用到时，加载脚本就会失败，`verify --probe` 能发现；在 Hook 里用到则是运行时报错。

### 5.4 Promise 没有结束，或调用超时

- **现象**：报 `async hook returned unsettled promise`，或页面提示超时。
- **根因**：Hook 返回后，宿主会等到事件循环没有任务。此时 Promise 还没有结果，就按失败处理。桌面端普通 Hook 限时 25 秒，用户离开页面也会取消。
- **正确写法**：
  - 每条分支都要 `resolve` 或 `reject`。用 `async` 函数，少手写 `new Promise`。
  - 并发请求用 `await Promise.all`，不要发出去不管。
  - 慢接口单独设短超时：`fetch(url, { signal: AbortSignal.timeout(8000) })`，给备用线路留时间。
  - 次要数据失败时返回主要内容，不要让整个 Hook 失败。
  - 不要吞掉取消后的错误继续重试。
- **检查与依据**：运行时报错。见 `runtime.go` 的 `callHook`、`plugin_state.go` 的 `pluginRequestTimeout`。

### 5.5 `sleepMillis` 等不够时间

- **现象**：写了 `host.sleepMillis(30000)`，5 秒就返回了。
- **根因**：单次最多等 5000 毫秒，超出会截断，不报错。它是同步的，等待期间这个运行实例不能做别的事。
- **正确写法**：只用于短暂重试。扫码不要在 `qrPoll` 里循环等待，查一次就返回，轮询间隔用 `poll_interval_sec` 告诉主程序。
- **检查与依据**：无自动检查。见 `runtime.go` 的 `sleepMillis`。

### 5.6 模块变量时有时无

- **现象**：上一个 Hook 存在全局变量里的数据，下一个 Hook 读不到。
- **根因**：并发调用会创建多个运行实例，变量不共享。空闲 45 秒后实例回收，变量清空。
- **正确写法**：跨调用的数据用 `host.cacheSet`（内存，最多 40 项）或 `host.kvSet`（落盘）。值只能是字符串，对象先 `JSON.stringify`。`cacheGet` 没有命中时返回空字符串，`kvGet` 返回 `undefined`。
- **检查与依据**：无自动检查。见 `runtime.go` 的 `maxIdleWorkers`、`idleWorkerTTL`、`cached`。

---

## 6. 安全与合规

### 6.1 密码和令牌写进了 `kvSet`

- **现象**：配置目录的 `<id>-kv.json` 里能直接看到令牌，报错信息也带出令牌。
- **根因**：`kvSet` 明文落盘，也不参与脱敏。
- **正确写法**：用 `host.secretSet`。它加密保存，已保存的值（3 个字符及以上，包括 URL 编码后的形式）会在插件报错里换成 `[REDACTED]`。`settingsSchema` 的密码项用 `kind: "password"`，只返回 `has_secret: true`，不要把原值放回 `value`。脚本自己拼的日志和返回内容不会自动脱敏，令牌不要放进卡片、标题或 `id`。
- **检查与依据**：无自动检查。见 [`secret_store.go`](../../internal/plugin/secret_store.go)。

### 6.2 `allowedHosts` 图省事写成 `*`

- **现象**：安装时提示「可访问任意网站」和「高风险权限」。
- **根因**：`*` 让脚本能把数据发到任何地方。
- **正确写法**：列出具体域名，同一站点用 `example.com` 加 `*.example.com`。如果是因为用户要填自己的服务器，用下一条的做法。只播放、不用脚本请求的 CDN 不需要列。
- **检查与依据**：verify 告警，安装时标为高风险。见 `host_api.go` 的 `checkPolicy`、[`market_permissions.go`](../../internal/plugin/market_permissions.go)。

### 6.3 连接用户自己的服务器

- **现象**：用户填的 `http://192.168.1.10:8096` 请求被拒绝。
- **根因**：地址写不进静态的 `allowedHosts`。
- **正确写法**：清单声明 `"allowConfiguredOrigins": true`，再分两步放行：

  ```ts
  async function connect(url: string) {
    const origin = new URL(url).origin;
    host.setPendingOrigins([origin]);
    try {
      const res = await fetch(origin + "/System/Info/Public");
      if (!res.ok) throw new Error(`服务器返回 HTTP ${res.status}`);
      host.setConfiguredOrigins([origin]);
    } finally {
      host.clearPendingOrigins();
    }
  }
  ```

  - `setConfiguredOrigins` 会覆盖整个列表。有多台服务器时要一起传入。
  - 来源包含协议和端口，换端口就是另一个来源。
  - 链路本地地址（含 `169.254.169.254`）、组播和云厂商元数据地址始终拒绝。
  - 提醒用户填 IP。Windows 能解析 `http://NAS:8096` 这样的电脑名，Android 多半不能。
- **检查与依据**：没声明就调用会抛错。安装时标为高风险。见 [`origins.go`](../../internal/plugin/origins.go)。

### 6.4 冒用官方插件

- **现象**：第三方源里的条目不显示，或 `official: true` 没有效果。
- **根因**：第三方源不能使用官方插件的 ID，`official` 标记会被改回 `false`。只改大小写或在末尾加点也不行。
- **正确写法**：用自己的 ID，例如 `yourname-site`。改进官方插件请提 PR。
- **检查与依据**：市场合并列表时忽略。`official` 写进 `manifest.json` 会被 `verify` 拦截。见 `market.go` 的 `mergeExtra` 和 `foldPluginID`。

---

## 发布前清单

- [ ] `mydouyin plugin verify <dir>` 没有 `FAIL`，每条 `WARN` 都看过。
- [ ] `mydouyin plugin verify <dir> --probe` 通过。
- [ ] 打好的 `.mdp` 单独再 `verify` 一次。
- [ ] 用 `--plugin-dev` 实际走过：首页翻页、搜索、详情、选集、播放、切线路。
- [ ] 有登录的：走过登录、重启后仍登录、退出、换账号、导入 Cookie。
- [ ] 至少在一台手机上装过，确认没有依赖桌面专属能力。
- [ ] 日志、报错和卡片里没有令牌。
- [ ] `version` 已递增。
