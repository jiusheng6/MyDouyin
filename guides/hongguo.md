# 红果短剧模式（MyHongguo）指南

[返回 README 总览](../README.md) · [English](en/hongguo.md)

红果短剧（`MyHongguo`）属于「红果短剧」独立模式分组，按 `⌘2`（macOS）或 `Ctrl+2`（Windows / Linux）进入。无需登录账号、无需安卓模拟器即可在 macOS 与 Windows 上直接浏览并播放红果免费短剧与漫剧。

<div align="center">

<img src="../docs/screenshots/hongguo-orbit.webp" width="880" alt="MyHongguo 红果短剧双星引力场首页截图，左侧真人剧浅色主题翼与右侧漫剧深色主题翼环绕居中搜索栏">

<br>

<table>
  <tr>
    <td align="center" width="50%">
      <img src="../docs/screenshots/hongguo-detail.webp" alt="MyHongguo 红果短剧详情页截图，展示竖版海报、热度与分类标签、主演列表、分组选集和剧评">
      <br><sub>红果剧集详情 · 分组选集 · 剧评</sub>
    </td>
    <td align="center" width="50%">
      <img src="../docs/screenshots/hongguo-player.webp" alt="MyHongguo 红果短剧原生播放页截图，展示实时 CENC 解密画面、播放控制栏与右侧选集评论弹幕抽屉">
      <br><sub>原生短剧播放 · 选集 / 评论 / 弹幕抽屉</sub>
    </td>
  </tr>
</table>

</div>

---

## 核心功能

| 模块 | 说明 |
| --- | --- |
| **双星引力场首页** | 以 3:4 竖版海报构建左右双翼首页（左翼真人剧暖红氛围光、右翼漫剧靛紫氛围光），支持 `双星 / 真人剧 / 漫剧 / 追剧` 四种视图、点击翼头聚焦单频道、滚轮翻批、搜索联想、短剧热搜及本地首屏快照秒开。 |
| **全频道找剧与上新筛选** | 侧栏覆盖「引力场 / 发现 / 榜单 / 分类 / 上新 / 追剧」。发现页（推荐 / 真人剧 / 漫剧）后台按批补齐封面右下角热度；榜单涵盖剧集榜与演员榜；分类页支持多维筛选；「上新」日历日期栏下方支持「全部 / 真人剧 / 漫剧」跨日期筛选与自动续拉补齐；搜索支持按真人剧、漫剧、AI 剧、影视剧过滤并直达演员主页。 |
| **详情页、相关作品与原著联动** | 详情页展示评分、热度、追剧收藏人数、主演跳转、简介、多季切换、分组选集、剧评与楼中楼回复，并新增「相关作品」区块（漫剧详情页优先推荐漫剧并排除同系列各季）。播放页与「刷剧」侧栏保持 `选集 / 简介 / 评论 / 弹幕` 四标签，在「简介」底部直接内嵌**番茄原著跳转卡片**（一键打开 `MyFanqie` 阅读）、含「正在观看」标记的同原著全部改编清单（标注真人短剧 / 漫剧、集数、主演与热度，点击直接切剧）及同类型漫剧推荐。 |
| **流式 CENC 解密与跨季连播** | 匿名解析播放地址并通过纯 Go 回环代理实时解密 ISO-BMFF CENC（AES-128-CTR）流。首轮 512 KiB 探测拉齐 `moov` 与开篇关键帧，75% 进度预热下一集，完整排空片尾对白不吞尾字。播完本季最后一集后自动衔接已上线的下一季第 1 集；支持后台或最小化期间自动切集续播、全屏沉浸连播与网页全屏「贴合视频」。 |
| **弹幕、评论与清屏独立控制** | 播放页右侧抽屉集成选集、简介、本集评论、剧评与弹幕列表（点击弹幕跳转对应时间点），支持实时发送弹幕与画面避让渲染。清屏仅隐藏左上角剧名与淡出底栏，弹幕显隐仍由底栏「弹」按钮单独控制。 |
| **追剧、预约与完播筛选** | 本地每 2 秒后台持久化断点进度。「我的追剧」与「最近观看」支持「全部 / 未看完 / 已看完」筛选、显示「已看完」标签并可逐条删除本机观看记录；「我的预约」支持全量自动分页（单类上限 1000 部）与「全部 / 待上线 / 已上线」筛选。 |
| **单集下载与 HEIC 封面** | 支持下载单集到本地下载目录（`<下载目录>/<剧名>/第001集.mp4`）。红果签名 HEIC 封面在 macOS 走系统 ImageIO、在 Windows 走内置纯 Go `h265/heic` 解码并转为紧凑 JPEG 缓存，无需微软商店 HEIF 扩展。 |

---

## 红果专属快捷键

可在「设置 → 快捷键」自定义：

| 操作 | 默认快捷键 |
| --- | --- |
| 上一集 / 下一集（刷剧里换一部或换一集） | `↑` / `↓` 或 `W` / `S` |
| 打开 / 关闭评论 | `X` |
| 换一部（刷剧下一部，或从别处进入刷剧） | `N` |
| 追剧 / 取消追剧 | `C` |
| 打开选集面板（方向键挑、回车播放、`Esc` 关闭） | `E` |
| 选季（切换到下一季） | `Shift+E` |
| 下载当前集到「下载」目录 | `V` |

---

## 登录时提示设备尚未注册

红果官网的登录页和设备注册使用不同的域名。若提示无法解析 `log5-applog-lq.fqnovel.com`，请先检查网络、DNS 或广告过滤记录。确认该域名被误拦截时，只需针对这个域名设置例外。

- 扫码前设备检查失败时，恢复连接后点 **重新获取**。网页还没登录时，点 **刷新** 重新检查。
- 已在官网完成登录后，若账号校验遇到临时网络问题，保留当前窗口。应用会自动重试一次，也可以在连接恢复后点 **重试校验**。遇到请求频率限制时，请稍后手动重试。

## Windows HEVC 解码与风控排查

### 1. Windows 安装免费 HEVC 视频扩展

红果短剧视频全部为 HEVC（H.265）编码，需要微软 HEVC 视频扩展。未安装时，播放页会提示点击 **一键安装**：应用直接从微软官方下载服务器获取免费的 `HEVC Video Extensions from Device Manufacturer`，校验后自动安装并在数秒内继续播放，不依赖微软商店或 Windows 更新（仅在连不上微软服务器时回退微软商店）。

请勿从第三方网站下载付费版安装包，它们会因授权校验失败报 `0xc00db3b3`；如果此前已误装，点击播放页提示里的 **一键修复** 即可卸载并换装免费版。Windows N / KN 精简版需先在「设置 › 应用 › 可选功能」安装 Media Feature Pack。

### 2. 装好 HEVC 扩展后仍报 `0xc00d36b4` 的诊断步骤

1. 播放一集直到报错，打开「设置 → 更新」，点击「诊断信息」行的 **复制**，把内容贴入 issue（包含应用版本、系统、显卡驱动版本与 `MF playback failure:` 行）。
2. 如需更细的播放日志，完全退出 MyDouyin，在 `MyDouyin.exe` 所在目录打开 PowerShell 运行：

```powershell
$env:MYDOUYIN_VIDEO_DIAG = '1'
.\MyDouyin.exe
```

复现报错后提取最后一条失败记录：

```powershell
Select-String -Path "$env:TEMP\mydouyin-video-diag.log" -Pattern 'MF playback failure:' | Select-Object -Last 1 -ExpandProperty Line
```

输出中 `size` 表示 MP4 视频条目的宽高，`general_level_idc=186->153 rewrite=true` 表示本地代理把声明 Level 从 6.2 降到了 5.1，`rewrite=false` 表示检查过但未改写，`unobserved` 表示该路径无观测值。

3. 若安装了 Windows SDK，需要区分解码器输入是 `MFVideoFormat_HEVC`（GUID 开头 `43564548`）还是 `MFVideoFormat_HEVC_ES`（GUID 开头 `53564548`），可在打开 MyDouyin 但尚未点播时于另一 PowerShell 窗口运行：

```powershell
$mftrace = Get-ChildItem "${env:ProgramFiles(x86)}\Windows Kits\10\bin\*\x64\mftrace.exe" | Sort-Object FullName -Descending | Select-Object -First 1
& $mftrace.FullName -a MyDouyin.exe -o "$env:TEMP\mydouyin-mftrace.txt"
Select-String -Path "$env:TEMP\mydouyin-mftrace.txt" -Pattern 'SetInputType|c00d36b4' -Context 1,1
```

反馈 issue 时只需摘录 `SetInputType` 的 subtype、返回码和调用顺序，不要上传可能包含播放地址的完整 trace（详见[微软 MFTrace 文档](https://learn.microsoft.com/windows/win32/medfound/using-mftrace)）。

### 3. 地区限制、代理异常或风控限流

打开右上角「设置 → 各模式专属 → 红果短剧」，确认 **绕过系统代理直连** 处于开启状态（默认开启）。若匿名设备触发限流，点击 **重置匿名设备** 重新生成身份；进阶用户也可在此配置自定义远端签名服务地址与 Token。
