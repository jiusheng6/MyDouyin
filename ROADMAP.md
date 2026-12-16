# MyDouyin Roadmap

本文档记录 MyDouyin 的中长期大平台与跨端规划，与日常 Bug 修复和小版本交互迭代分开跟踪。

## 当前已支持范围

- **桌面端**：macOS（Apple Silicon / Intel）、Windows 10 / 11（x64 / ARM64），内置抖音（MyDouyin）、红果短剧（MyHongguo）、TikTok（MyTikTok）、哔哩哔哩（MyBili）、YouTube（MyYouTube）、人人视频（MyRenren）、TVBox 影视（MyTV）、番茄小说（MyFanqie）、聚合直播（MyLive：虎牙 / 斗鱼 / B站 / 抖音 / PandaLive / Twitch 六平台多屏同播）与喜马拉雅（MyXimalaya：有声书 / 播客与跨模式后台常驻续播）十种模式。
- **Android / Android TV**：已推出并持续迭代，版本进展与反馈集中追踪于 [#8](https://github.com/margbug01/MyDouyin/issues/8)。

## 大平台与跨端规划（远期）

以下方向涉及独立端架构或新平台协议体系，暂不排入近期小版本，待核心桌面端与 Android/TV 体验进一步稳定后评估推进：

| 规划项 | 跟踪 Issue | 说明 |
|---|---|---|
| **iOS / iPadOS 客户端** | [#133](https://github.com/margbug01/MyDouyin/issues/133) | 补齐苹果移动端与平板体验，需一并评估原生解码、交互适配与分发签名方案 |
| **Instagram 平台接入** | [#218](https://github.com/margbug01/MyDouyin/issues/218) | 评估以插件形式接入 Instagram 视频 / Reels 浏览，复用海外代理隔离链路 |
| **Android 端独立 TVBox 爬虫引擎** | [#494](https://github.com/margbug01/MyDouyin/issues/494) | 按需首次下载并运行本机 Android 爬虫引擎，脱离桌面客厅伴侣独立解析爬虫源 |
| **Android / TV 端插件市场接入** | [#528](https://github.com/margbug01/MyDouyin/issues/528) | 将纯数据型插件运行时（网络收音机、懂片帝等）通过 `internal/core` 桥接至 Android 与 TV 端 |

## 依赖上游或抓包阻塞项

以下功能已确认可行性方向，但受限于上游 SDK 或协议参数缺口，待条件齐备后接入：

| 事项 | 跟踪 Issue | 当前状态 |
|---|---|---|
| **红果短剧系列剧搜索卡片补齐** | [#172](https://github.com/margbug01/MyDouyin/issues/172) | 桌面端与 Android 端搜索范围切换已在 `v0.2.84` 发布；剩余系列剧多季结果依赖上游 `openhongguo` 补齐 `show_type 612/462` 解析 |
| **红果短剧发表评论** | [#173](https://github.com/margbug01/MyDouyin/issues/173) | 发弹幕已在 `v0.2.81` 上线；发评论接口待补齐 `commit_source` / `data_type` 抓包依据后接入 |
