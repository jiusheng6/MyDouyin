# 影视模式（MyTV / TVBox）指南

[返回 README 总览](../README.md) · [English](en/mytv-tvbox.md)

MyTV 位于「影视剧集」模式分组（`⌘4` / `Ctrl+4`，与人人视频同组），用纯 Go 实现 TVBox 客户端，可直接使用电视盒子生态的订阅源，并播放自己的 OpenList（AList）或 WebDAV 网盘视频。左侧悬浮导航轨提供跨平台 **历史** 以及 **发现、片库、网盘、直播、我的** 入口。

> [!IMPORTANT]
> MyTV 不内置、不提供、也不推荐任何片源。首次进入时，请先在「片源管理」中添加你自己准备的 TVBox 订阅、网盘或直播源，并自行确认其合法性。

---

## 核心功能

| 模块 | 说明 |
| --- | --- |
| **TVBox 订阅导入** | 粘贴订阅链接或整段 JSON 配置，兼容 FongMi 格式加密配置与多仓库订阅。拉取远程 HTTP(S) 订阅时优先以 `User-Agent: okhttp/3.15` 协商并支持回退默认 UA（兼容摸鱼源等订阅）。支持 T4 接口、CMS（`type 0 / 1`，JSON 与 XML）和纯 JS（`type 3`）站点；整份配置载入成功后才保存，失败不留脏记录。 |
| **alist-tvbox 对接** | 推荐填写 alist-tvbox 后台「系统配置 → T4 接口」中的 `/t4/{token}` 地址，无需安装额外引擎即可使用阿里、夸克、115 网盘与插件源。PG 订阅（`/sub/pg`）大多包含安卓站点，安装下方「安卓源引擎」后即可使用。 |
| **OpenList / WebDAV 网盘直连** | 连接 OpenList（AList，支持账号密码或 Token）或 WebDAV（群晖、坚果云等），在应用内浏览目录、按文件名搜索并直接播放，自动加载同名 `SRT / ASS` 字幕。 |
| **纯 Go MKV 转封装、多音轨与内嵌字幕** | MKV 文件经本地代理以纯 Go 实时转封装为 fMP4 交给系统原生播放器，无需安装第三方解码器。内置播放器支持识别转封装 MKV 中的多条音轨并在底栏无缝切换续播，同时边播边提取内嵌 `UTF-8 / ASS / SSA / WEBVTT` 文本字幕（`PGS / VOBSUB` 位图字幕与 `DTS / TrueHD` 音轨请转交外部播放器）。 |
| **发现页与并发全网搜片** | 发现页默认使用豆瓣热门片单；在「设置 → 各模式专属 → MyTV」填写 TMDB 密钥后切换为 TMDB 片单与高清海报。单次搜索并发查询全部片源并实时显示进度，已接入顶栏「在所有来源中搜索」与全局历史。 |
| **原生播放、去广告与 4K 海外源** | macOS 走 AVFoundation、Windows 走 Media Foundation 硬解。支持多线路与选集（线路不可用自动切下一条）、倍速、跳过片头片尾、m3u8 插播广告过滤、外挂字幕与在线字幕搜索（简中 / 英文）、纯音频歌曲免误报；部分影片可一键匹配英语原声「4K 海外源」，无匹配时自动切回站内源。 |
| **M3U / TXT 直播源** | 导入 M3U 或 TXT 直播源后，在「直播」页按频道分组（M3U 的 `group-title`）切台观看。 |
| **DLNA 投屏与外部播放器** | 自动发现局域网 DLNA（UPnP）电视并投屏，播放页展示投屏状态并支持随时停止。也可将当前视频交给本机外部播放器（统一在「设置 → 通用 → 外部播放器」配置，支持自动检测与一键清空恢复）：macOS 识别 IINA、mpv、Infuse、VLC 与 Movist Pro；Windows 识别 PotPlayer、mpv、VLC 与 MPC-HC（含 `winget` 与非系统盘路径）。 |
| **网盘扫码登录** | 订阅里的网盘爬虫要求扫码时，应用内直接弹出二维码；订阅带有配置站时，播放失败后的「重新扫码」会打开配置站对应网盘登录页，关闭登录弹窗后立即销毁 WebView 回收内存并自动重播。 |

---

## 可选安卓源引擎（type 3 Spider）

普通 T4、CMS 订阅、网盘、直播源和**纯 JS 站点**不需要安装引擎。只有订阅包含安卓 JAR、Python、PHP 或 drpy 站点（`type: 3`）时才需要启用。

纯 JS 站点指 `type: 3`、`api` 指向 `.js` / `.mjs` ES module、站点和订阅都没有 `jar` / `spider` 字段的站点，由应用内置的 JavaScript 运行时执行，桌面、网页、Android 和 iOS 都能用。脚本只能访问公网和它自己所在的服务器；只有本地订阅文件能加载同目录及子目录里的脚本。`drpy2.js` 规则依赖引擎提供的函数，仍要装引擎。

启用安卓源引擎：

1. 在「设置 → 各模式专属 → MyTV」点击 **一键安装**，或点击片源提示条里的 **安装安卓源引擎**。
2. 安装包自带 Java 运行时（macOS 约 110 MB；Windows 约 210 MB，附带 Python、Node 与 PHP 运行时；Windows ARM64 若缺少原生 ARM64 Java 支持经 Prism 转译运行 x64 JRE），无需手工装 Java。
3. 引擎基于 GPL-3.0 的 [xiugou-tv](https://github.com/qfw66/xiugou-tv)，不打包进 MyDouyin，仅在需要时作为独立子进程启动并随应用退出（Windows 优先使用 `javaw.exe` 无控制台黑框）。你也可以运行 `./scripts/build-tvbox-engine.sh` 自行构建并在「手动配置」中指定本地 `.zip` 路径。
4. 若在 Android TV 端使用需要引擎的 `type: 3` Spider 源，需配对桌面客厅伴侣或内置 JRE 21 的 Docker 无头伴侣（详见 [Android TV 与客厅伴侣指南](android-tv-and-companion.md)）。

---

## MyTV 代理策略

- **留空海外代理时**：订阅与站点接口保持直连；仅 TMDB 片单与海报自动跟随系统代理，无需手填代理也能通过 TMDB 密钥测试。
- **填写海外代理时**：订阅与站点接口走海外代理；视频流**先直连**，避免国内 CDN 拒绝海外节点，直连失败后自动回退代理并记住该域名 30 分钟。
- **内网始终直连**：局域网、`.local` 与 Tailscale（`100.64.0.0/10`）地址始终直连，NAS 网盘不受任何代理影响。
