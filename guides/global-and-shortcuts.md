# 全局功能、快捷键、CLI、数据路径与 FAQ

[返回 README 总览](../README.md) · [English](en/global-and-shortcuts.md)

本页汇总跨模式通用的桌面功能、完整快捷键列表、命令行（CLI）用法、Windows 兼容渲染与诊断信息、Linux 源码构建说明、本机数据路径与常见问题。

---

## 一、六大模式分组与统一工作台

MyDouyin 将十种内置模式按内容形态归并为六大分类组（已安装插件按清单归入对应组），按 `⌘1` 到 `⌘6`（macOS）或 `Ctrl+1` 到 `Ctrl+6`（Windows / Linux）进入分组，在分组内再次按下同一快捷键即可循环切换组内子模式：

| 快捷键 | 分组 | 包含模式 |
| --- | --- | --- |
| `⌘1` / `Ctrl+1` | 短视频 | 抖音（MyDouyin）、TikTok（MyTikTok） |
| `⌘2` / `Ctrl+2` | 红果短剧 | 红果短剧（MyHongguo） |
| `⌘3` / `Ctrl+3` | 视频社区 | 哔哩哔哩（MyBili）、YouTube（MyYouTube） |
| `⌘4` / `Ctrl+4` | 影视剧集 | 人人视频（MyRenren）、TVBox 影视（MyTV）、影视类插件（如懂片帝） |
| `⌘5` / `Ctrl+5` | 聚合直播 | 聚合直播（MyLive） |
| `⌘6` / `Ctrl+6` | 阅读听书 | 番茄小说（MyFanqie）、喜马拉雅（MyXimalaya） |

- **按需懒加载**：未切入的模式不初始化，零后台网络请求，冷启动不主动读取系统钥匙串。
- **跨平台历史与全局搜索**：左侧悬浮栏顶部提供统一的跨模式 **历史**（`hub.json`），汇总全部模式的观看、阅读与收听记录；任意模式搜索框均共享「最近搜索」与「在所有来源中搜索」。
- **双主题与中英界面**：支持「极净瓷白」浅色主题与「纯黑黑洞」深色主题（浅色全屏 / 网页全屏无四角圆角露白）；「设置」侧栏顶部支持即时切换简体中文与 English 界面。

---

## 二、全局窗口、播放与实用功能

### 同进程分屏与双屏独立副窗口

- **窗口内分屏（`T` 键）**：支持左右或上下分屏，可一边看视频一边在右侧副栏浏览另一模式、看 `MyLive` 多路直播或用 `MyFanqie` 读小说；支持交换主副栏与副栏全屏。
- **弹出独立副窗口**：在分屏栏点击 **弹出独立窗口**，可在**同一进程内**将副栏视频舞台或 `MyLive` 多路网格无损迁出为独立原生窗口，拖至第二块显示器独立缩放、`F11` / `F` / `H` 全屏或置顶，主窗口立即恢复 `100%` 宽度且避免双进程 WebView 互踢掉线。点击 **收回分屏** 平滑迁回主窗口不中断播放。也可通过 CLI 参数 `--new-window [模式]` 或 `--secondary [模式]` 直接唤起。

### 隐身模式、老板键、窗口置顶与托盘省电

- **隐身模式**：抖音 / TikTok、红果、B 站与小窗控制栏提供眼睛图标按钮，亦可在「设置 → 快捷键 → 窗口」绑定全局系统热键。开启后鼠标移出窗口即变为完全透明、点击穿透至底层应用、去除阴影并**自动暂停播放**；鼠标移回原窗口区域自动显形（仅当次运行有效，重启默认关闭）。
- **老板键**：可在「设置 → 快捷键 → 窗口」绑定全局系统热键一键隐藏。
- **窗口置顶与半透明**：点击右上角图钉或按 `⌘⇧T` / `Ctrl+Shift+T` 切换置顶（会话级）；按 `⌘⇧[` / `⌘⇧]`（Windows 为 `Ctrl+Shift+[` / `]`）调节当前窗口的透明度。小窗有自己的透明度（0%～70%），也可在「设置 → 外观与窗口 → 小窗透明度」调，或右键小窗的图钉。
- **小窗方向锁定**：小窗支持「自动 / 竖屏 9:16 / 横屏 16:9」方向锁定，固定后换视频不翻转窗口尺寸，并支持滚轮与快捷键切条 / 切集。
- 在「设置 → 外观与窗口」可开启 **最小化窗口时缩到托盘** 与 **缩到托盘时继续播放**。小窗开着时关闭主窗口，主窗口缩到托盘、不占任务栏，小窗接着播；点托盘图标或小窗的「回到主窗口」恢复，托盘右键「退出」关闭整个程序。Windows 系统内核在窗口不可见满 2 秒后停止后台视频纹理硬解，音频与自动连播继续推进，还原窗口时画面自动同步。

### 响度均衡、全局倍速、AI 字幕与下载管理

- **响度均衡与全局默认倍速**：支持全局开启音频响度均衡；在「设置 → 播放 → 全局倍速」可设为 `2x` 等默认倍速，跨模式与重启均保留（直播保持原速）。
- **全局 AI 字幕**：支持配置本机 `whisper-server` 或 OpenAI 兼容语音转写接口（如 `whisper-large-v3-turbo`、`FunAudioLLM/SenseVoiceSmall`），为无原生字幕的视频自动生成实时字幕并支持双语显示开关。
- **自定义下载位置与 WebDAV 云备份**：「设置 → 通用 → 下载位置」与下载面板支持更改默认保存目录；「设置 → WebDAV 备份」可同步偏好设置、番茄书架 / 书签 / 自定义书源（本机下载路径自动隔离）。

#### 本地 AI 字幕（Windows x64）

在设置的「弹幕与 AI 字幕 → AI 实时字幕接口」将语音识别方式设为「本地模型」，选择 Whisper 模型并点击「下载模型」。也可从播放器的「配置 AI 字幕…」打开设置。选择模型、开启 GPU 或开始播放均不会自动下载文件。已有模型放入「模型下载目录」后，程序会检查文件大小，加载前再校验 SHA-256；已有匹配模型只需下载运行组件。

| 用途 | 模型 | 模型文件大小，约 |
| --- | --- | --- |
| 语音识别 | Whisper Tiny / Base / Small / Medium | 78 MB / 148 MB / 488 MB / 1.53 GB |
| 字幕翻译 | Qwen2.5 0.5B / 1.5B，Q4_K_M | 491 MB / 1.12 GB |

识别与翻译可以独立选择本地模型或 API。要让字幕处理完全离线，将翻译方式设为「本地模型翻译」或「仅转写不翻译」。默认的「内置免费翻译」仍会联网。视频自身的播放请求不受此设置影响。本地识别不会向云端发送音频，也不会复用保存的语音识别 API Key。

「模型下载目录」同时用于查找已有模型和保存新模型，切换或重置目录不会移动、删除原文件。运行组件保存在 `%APPDATA%\Douyin\ai-subtitles\runtime`，与模型目录分开。备份不包含 API Key 或本机模型路径。模型来自 [Whisper GGML 仓库](https://huggingface.co/ggerganov/whisper.cpp)与 [Qwen GGUF 仓库](https://huggingface.co/Qwen)，运行组件来自 [whisper.cpp](https://github.com/ggml-org/whisper.cpp)、[Whisper.net](https://github.com/sandrohanea/whisper.net)和 [llama.cpp](https://github.com/ggml-org/llama.cpp)。下载失败会清理未完成的临时文件，再次点击会复用已校验的完整文件。

「GPU 加速」优先使用 Vulkan 显卡，缺少组件或初始化失败时退回 CPU，并在字幕区域提示。点击模型的下载或修复按钮安装 GPU 组件，再运行「测试配置」检查实际设备。CPU 处理较大模型时可能跟不上播放，字幕会出现延迟；可以选择较小模型或使用 GPU。「模型常驻」保留模型至本次字幕会话结束，以减少重复加载，代价是持续占用内存或显存。关闭 AI 字幕、换视频或退出程序会结束对应会话并释放模型。

这项本地推理暂不支持 Windows ARM64、macOS、Linux 或 Android；桌面端原有 API 字幕方式仍可使用。它按音频片段生成字幕，首次加载和直播均有延迟。遇到停止出字幕，可检查 `%APPDATA%\Douyin\logs\app.log` 中的 `aisub:` 记录，查看每段音频的读取耗时、识别耗时和实际设备；这些记录不包含识别出的正文。

##### 使用已有的 Whisper Live 服务

如果已在本机安装基于 Faster-Whisper 的 Whisper Live CUDA 服务，可在「本地模型」选择 Faster-Whisper Large v3 或 Large v3 Turbo，再点击「选择服务目录」。选择你信任的安装根目录，客户端会运行其中的 Python 代码。该目录只保存在本机，不随设置备份同步。

服务目录需要包含 `.venv/Scripts/python.exe`、`server.py`、自检样音 `diagnostics/sample.wav` 和所选模型的 CTranslate2 权重、配置及分词器。客户端不会自动安装 Python、CUDA 或权重。

| 版本 | 相对于服务目录的路径 | 本机端口 |
| --- | --- | --- |
| Large v3 Turbo | `models/large-v3-turbo/` | 8080 |
| [Large v3 完整版](https://huggingface.co/Systran/faster-whisper-large-v3) | `models/large-v3/` | 18081 |

完整版需要服务支持 `server.py --model large-v3`。只提供 Turbo 的旧版配套脚本可以先备份，再在服务目录执行 `git apply --check <补丁绝对路径>`。检查通过后执行 `git apply <补丁绝对路径>`，使用仓库中的 [兼容补丁](../scripts/whisper-live-large-v3.patch)。不带参数手动启动仍使用 Turbo。

开启播放器的「AI 实时字幕」或点击「测试配置」时，客户端检查对应端口的 `/health` 返回的服务名、模型、就绪状态和进程号，随后通过本机 `/v1/audio/transcriptions` 识别音频。不同窗口可共用同一模型，关闭最后一个字幕任务后约一秒开始释放。手动提前启动的服务会保留。若其他程序占用了该端口，客户端会提示冲突。

音频统一转成 16 kHz 单声道。Windows 原生解码失败时，普通本地文件可通过该环境中的 PyAV 读取，包括 Ogg/Opus。直播、网络地址和加密音轨仍由播放器处理，取决于流封装及系统解码支持。

MyLive 使用 libmpv 播放直通 FLV 时，字幕会从当前播放连接中提取 AAC 或 MP3 音轨。中途开启字幕也可以识别，无需重开房间。画面会依次提示准备服务、读取直播音频和识别语音。

使用 Whisper Live 时，可在「设置 → AI 字幕 → 直播语音识别」选择分段方式。客户端会寻找说话停顿，将切点后的音频留给下一段。HLS 直播会复用已解码的音频。表中的时间是每段音频的长度上限，实际出字幕时间还取决于直播源、播放器缓冲与模型加载。

| 模式 | 首次检查停顿 | 每段上限 | 适用场景 |
| --- | --- | --- | --- |
| 快速 | 0.6 秒 | 2 秒 | 短句互动，长句可能被拆开 |
| 均衡（默认） | 0.8 秒 | 2.8 秒 | 日常直播和多人聊天 |
| 精细 | 1.2 秒 | 4 秒 | 连续讲解，希望保留更多上下文 |

首次检查后，每积累约 0.2 秒音频就再查一次。短句遇到明确的停顿就能提前结束，连续说话时尽量在音量低谷切分。背景音乐较响时，歌曲和人声仍可能混在一起。

「自动检测」识别到韩语后，会短暂沿用韩语并定期重新检测。使用 Whisper Live 且「源语言」为「自动检测」时，可开启「PandaLive 韩语识别」，只在 PandaLive 直播中固定识别韩语。手动指定的源语言优先。直播分段和这个开关都不影响点播和云端识别。

##### 可选的韩语直播增强

使用支持完整版的 Whisper Live 服务时，可以为本机安装 [GTCRN](https://github.com/Xiaobin-Rong/gtcrn) 人声增强和韩语连续识别。先关闭字幕，等服务释放，再在项目根目录用 PowerShell 7.2 或更新版本运行以下命令。将路径改为本机的服务目录。

```powershell
./scripts/install-whisper-korean.ps1 -Directory C:\path\to\whisper-live
```

安装需要 Git 和服务环境中的 NumPy、ONNX Runtime、faster-whisper。安装脚本会核对服务补丁、备份被替换的文件并校验模型 SHA-256。首次安装从上游下载模型，也可用 `-ModelPath` 指定已下载的 `gtcrn_simple.onnx`。如由自己启动服务，安装后需要手动重启。原版服务仍可使用原有分段识别。

服务报告 `mylive_ko=1` 后，客户端仅在本机 Whisper Live 识别韩语直播时启用增强。先检查原音是否有人声，再按需抑制伴奏。播放音轨不变，歌曲中的人声仍可能被误认成说话。连续发言时，先带上前段末尾约 100 毫秒。置信度较低且处理未超时的片段最多重听一次，可以结合原音和最多 3 秒的前段音频，按词时间去掉前文。若第一遍只使用了本段原音，复核时会尝试增强人声。静音、音频时间跳变和新会话都会切断衔接。

###### 过滤背景歌曲和修正韩语词语

可选用 [Google YAMNet](https://github.com/tensorflow/models/tree/master/research/audioset/yamnet) 的 [ONNX 转换版](https://huggingface.co/zeropointnine/yamnet-onnx/blob/ac2ca3bd45d12ec1f19f1144205ea529b4e9dedf/yamnet.onnx)。下载该版本到本机后，关闭字幕并指定文件安装。脚本和服务都会校验文件的 SHA-256。无需另开识别服务。

```powershell
./scripts/install-whisper-korean.ps1 -Directory C:\path\to\whisper-live -YamnetModelPath C:\path\to\yamnet.onnx
```

识别前会在 CPU 上判断原音中是否有说话、音乐和歌唱声。仅在音乐或歌声特征明显、所有分析帧都缺少说话证据时跳过。短答和边放歌边说话的片段优先保留。它不能识别谁在说话，歌曲里的口播、游戏语音和跟唱仍可能出现在字幕中。模型不可用时保留原有识别流程。

本机 Whisper Live 的韩语直播识别会修正常见异写，例如 꺼바로우 → 꿔바로우。也可以在服务目录创建 UTF-8 的 `korean_terms.tsv`，每行左侧为识别错词，右侧为正确写法，中间按一次 Tab。每个词只用 2–20 个韩文字，文件不超过 64 KiB。可用同名条目覆盖内置词条。词典只匹配整词或带常见助词的整词，不做任意子串替换。重新打开字幕生效。请避免添加有歧义的短词。

##### 使用 Hy-MT3 本地翻译

在 Windows x64 上，将 [腾讯官方 Hy-MT3-7B-Q8_0.gguf](https://huggingface.co/tencent/Hy-MT3-7B-GGUF/tree/main)（约 8.73 GB）和 [llama.cpp](https://github.com/ggml-org/llama.cpp/releases) 的 `llama-server.exe` 及配套运行库放在同一个可信目录。使用 CUDA 版时需包含与该版本匹配的 CUDA 运行库。客户端会校验模型文件，其他量化版本不能通过改名替用。

在「设置 → AI 字幕」中选择「本地模型翻译 → Hy-MT3-7B Q8 → 选择翻译目录」，选中上述目录并设置目标语言。此目录允许执行程序，需在本机选择，不会随设置备份同步。开启 AI 字幕或测试配置时，客户端在本机独立端口启动翻译服务。译文就绪前先显示原文，已经是目标语言的字幕会跳过翻译。同一客户端的最后一个字幕或测试任务结束后，约一秒开始释放翻译服务。

使用 Hy-MT3 时，直播译文会逐条显示。「韩语直播翻译」默认选择「结合上下文」，韩译中时可参考最近两句韩语原文和相关的直播术语。相邻字幕间隔超过 3 秒、时间回退或切换直播间后，重新积累上下文。聊天里有明确的送礼或索还语境时，会辅助区分礼物数量和同音词，韩语原文保持不变。本机 Whisper Live 以均衡或精细模式识别时，韩译中还会合并紧邻的未完短句。只有在播放器还未播到上一句且有足够提前量时，才会跨音频片段合并。不会为等下一句暂停播放。多人轮流发言或话题跳跃时，可改为「逐句翻译」。

##### 使用自定义 AI 翻译

在「设置 → AI 字幕」选择「自定义 AI 翻译」。填写可信的 OpenAI 兼容接口地址（通常以 `/v1` 结尾）和翻译 API Key。客户端会追加 `/chat/completions`。本地识别时只发送待译文字、所选上下文和提示词，音频留在本机。模型预设仅填写模型名，具体支持范围和计费以所用服务为准。

- 「直连翻译接口」跳过播放器的代理设置，直播和语音识别线路不变。系统级网络转发仍可能生效。
- 「关闭模型推理」会发送 `reasoning_effort=none`。如果中转服务不支持此参数，可关掉该开关。切换接口后请核对模型名并测试配置。
- 「直播专用」侧重口语、语气与称呼。上下文默认两句，最多六句，遇到长停顿便中断引用。启用上下文时，均衡和精细模式可给疑似未说完的韩语短句留出最多 220 毫秒，若紧邻的后半句已到达，则一起翻译并保留各自行的时间。补充提示词可填写昵称和术语，避免填写任何密钥。
- 「本地备用翻译」会在字幕会话中并行预热 Hy-MT3，需要额外显存。本地服务就绪后，直播翻译请求超过 3.5 秒或失败时改用本地翻译，15 秒后再尝试在线服务。「测试配置」单独检查在线接口，避免备用翻译掩盖连接问题。
- 「本次字幕统计」显示最近一次识别和翻译耗时、在线请求及备用次数。填写同一币种每百万 token 的输入和输出单价，可按接口报告的用量估算费用。缺失的用量、分层价格及缓存折扣会影响估算，请以服务商账单为准。

### Windows 播放内核

在「设置 → 播放与弹幕 → 通用播放 → 视频播放内核」选择 **内置 libmpv**（默认）或 **系统默认**。应用会记住选择，切换只影响新打开的音视频，当前播放不中断。

- **内置 libmpv** 在应用内播放音视频，画面采用软件渲染。运行库缺失或不兼容时，应用会自动使用系统内核。
- **系统默认** 使用 Windows Media Foundation 播放。若遇到画面或声音问题，可切换到此选项后重新打开媒体。

直接使用 `go build` 编译时需自行提供同架构的 `libmpv/libmpv-2.dll`。发行版的 libmpv 含 FFmpeg，组合库按 LGPLv3 分发。[查看源码、许可与重建说明](../scripts/libmpv/README.md)

### Windows D3D11 兼容渲染与诊断信息

- **兼容渲染模式**：若 Windows 开启游戏 OSD 覆盖层、RTX HDR 或自动 HDR 导致画面过曝泛白，可在「设置 → 外观与窗口」开启 **兼容渲染模式（禁用 GPU 界面渲染）** 规避注入冲突。
- **一键复制诊断信息**：「设置 → 更新 → 诊断信息 → 复制」会自动输出应用版本、系统与显卡驱动版本、显示器 HDR 状态、已注入叠加层 DLL、进程内存 / 线程 / 句柄 / 协程计数及最近一次播放器错误日志，方便提交 issue。

---

## 三、完整快捷键一览

除带「固定」标记的窗口/系统键外，以下快捷键均可在「设置 → 快捷键」自定义，按 `?` 可随时在应用内呼出速查表。

### 窗口与通用播放

| 操作 | macOS | Windows / Linux |
| --- | --- | --- |
| 切换六大模式分组（同组再按切子模式） | `⌘1` – `⌘6`（固定） | `Ctrl+1` – `Ctrl+6`（固定） |
| 按顺序循环切换可见模式 | `M` | `M` |
| 打开 / 固定 / 退出分屏 | `T` | `T` |
| 切换窗口置顶（主窗口与副窗口均支持） | `⌘⇧T`（固定） | `Ctrl+Shift+T`（固定） |
| 调节主窗口透明度（在小窗里只调小窗） | `⌘⇧[` / `⌘⇧]`（固定） | `Ctrl+Shift+[` / `]`（固定） |
| 放大 / 缩小 / 还原界面缩放 | `⌘=` / `⌘-` / `⌘0`（固定） | `Ctrl+=` / `Ctrl+-` / `Ctrl+0`（固定） |
| 老板键 / 隐身模式（全局系统热键） | 默认未绑定（设置中自选） | 默认未绑定（设置中自选） |
| 播放 / 暂停 | `Space` | `Space` |
| 上一条 / 下一条视频（或上一集 / 下一集） | `↑` / `↓` 或 `W` / `S`（固定） | `↑` / `↓` 或 `W` / `S`（固定） |
| 后退 / 前进 5 秒（按住 `→` 或 `D` 2 倍速） | `←` / `→` 或 `A` / `D` | `←` / `→` 或 `A` / `D` |
| 清屏 / 系统全屏 / 网页全屏 | `J` / `H` / `Y` | `J` / `H` / `Y` |
| 增大 / 减小音量 | `Shift+=` / `Shift+-` | `Shift+=` / `Shift+-` |
| 加速 / 减速 / 切换 1 倍速与上次倍速 | `]` / `[` / `\` | `]` / `[` / `\` |
| 顺时针旋转画面 90° / 画面回正 | `R` / `Shift+R` | `R` / `Shift+R` |
| 查看全部快捷键 / 关闭弹窗或返回 | `?` / `Esc` | `?` / `Esc` |
| 评论原图切图 / 缩放 / 还原 | `←` `→` / `+` `-` / `0` | `←` `→` / `+` `-` / `0` |

各模式专属快捷键见对应指南：[抖音 / TikTok](douyin-tiktok.md#抖音--tiktok-常用快捷键)、[红果短剧](hongguo.md#红果专属快捷键)、[哔哩哔哩](bilibili.md#b-站专属快捷键)、[番茄小说](fanqie-ximalaya.md#番茄小说默认阅读快捷键)、[聚合直播](mylive.md#聚合直播专属快捷键)。

---

## 四、桌面命令行（CLI）唤起与后台控播

MyDouyin 支持冷启动参数与单实例转发，可直接切模式搜索、弹出独立副窗口、管理插件或在**不抢窗口焦点**的情况下控制播放。

macOS 终端可先建立软链或别名：

```sh
ln -sf /Applications/MyDouyin.app/Contents/MacOS/MyDouyin /usr/local/bin/mydouyin
```

常用命令：

```sh
# 切模式并搜索（红果支持直接开播，-s 仅搜索，-e 指定第 N 集）
mydouyin hg 龙王赘婿
mydouyin hg --ep 5 龙王赘婿
mydouyin hg -s 龙王赘婿
mydouyin bili BV1xx411c7mD
mydouyin dy <关键词>          # 同理支持 tt / yt / rr / tv / fq / live / xm / dp
mydouyin search 凡人修仙传     # 打开引力场跨平台全局搜索

# 在独立副屏窗口打开指定模式（别名 --secondary）
mydouyin --new-window live
mydouyin --secondary bili

# 后台播放控制（不抢当前应用焦点）
mydouyin toggle | pause | next | prev | mute

# 插件市场管理与版本帮助
mydouyin plugin market | list | install <ID|URL|目录> | remove <ID> | verify [ID|目录]
mydouyin --help
mydouyin --version
```

---

## 五、Linux 从源码编译与运行（实验性）

Linux 适配通过 MyGo（OpenGL）绘制界面、**GStreamer** 硬解视频（自动探测 VA-API / NVDEC）、**WebKitGTK 4.1** 加载按需签名与登录页（无需 Wine / Proton 或 CGo）。

1. 安装依赖（需 **Go 1.27.3+**）：

```sh
# Arch Linux / CachyOS（libayatana-appindicator 用于系统托盘，可选）
sudo pacman -S --needed go gtk3 webkit2gtk-4.1 gstreamer gst-plugins-base gst-plugins-good gst-plugins-bad gst-plugins-ugly gst-libav libayatana-appindicator

# Debian / Ubuntu（需自行确保 Go >= 1.27.3；libayatana-appindicator3-1 用于系统托盘，可选）
sudo apt install libgtk-3-0 libwebkit2gtk-4.1-0 gstreamer1.0-plugins-base gstreamer1.0-plugins-good gstreamer1.0-plugins-bad gstreamer1.0-plugins-ugly gstreamer1.0-libav libayatana-appindicator3-1
```

2. 编译与运行：

```sh
go build -o ./mydouyin-linux .
./mydouyin-linux
```

3. 仅支持 H.264 硬解的老显卡（自动检测之外）可手动强制 H.264：

```sh
MYDOUYIN_PREFER_H264=1 ./mydouyin-linux
```

---

## 六、数据存储路径与常见问题（FAQ）

### 个人配置、会话与记录保存在哪里？

所有个人数据仅保存在本机标准应用配置目录中（macOS 位于 `~/Library/Application Support/`，Windows 位于 `%APPDATA%\` 对应目录），覆盖安装或应用内增量更新均完整保留：

| 目录或文件 | 内容 |
| --- | --- |
| `Douyin/`、`TikTok/`、`mydouyin/` | 核心偏好设置、各模式配置与插件目录 |
| `hub.json` | 跨平台全局观看 / 阅读 / 收听历史 |
| `cookies.json`、`*-session.json`、`*-cookies.json`、`*-secrets.json`（`0600`） | 各平台与插件的登录会话，加密保存（见下文） |
| `TikTok/cookies.dpapi`（Windows） / `cookies.json`（macOS / Linux `0600`） | TikTok 独立登录会话，加密保存 |
| `live-follows.json`、`huya-cookies.json`、`douyu-cookies.json` | 聚合直播订阅与虎牙 / 斗鱼会话 |
| `Douyin/ximalaya/` | 喜马拉雅本地订阅、收听历史与登录会话 |
| `Douyin/tvbox/` | `tvbox-state.json`、`tvbox-favorites.json`、`tvbox-history.json` 与可选 `engine/` |
| `Douyin/fanqie/` | `fanqie-shelf.json`、`fanqie-sources.json`（`0600`）、`cache/`（默认 100 MiB）与 `tts-cache/`（默认 200 MiB）；网页账号凭证、Sidecar Token 与 TTS API Key 仅存系统钥匙串 |

### 登录信息在本机怎么保存？能防住什么？

登录 Cookie、Token、网盘和 WebDAV 密码、伴侣配对密钥在磁盘上是加密的，旧版本留下的明文文件会在第一次读取时自动换成密文，不用重新登录。

| 系统 | 密钥在哪里 |
| --- | --- |
| Windows | 系统 DPAPI，绑定当前 Windows 用户 |
| macOS | 登录钥匙串里的一条随机密钥（名称 `MyDouyin`），数据用 AES-256-GCM 加密 |
| Android 6 及以上 | Android Keystore 保护的随机密钥 |
| iOS | 本机钥匙串，不随备份迁移到别的设备 |
| Linux、Docker | 默认只有 `0600` 权限；设置 `MYDOUYIN_SECRET_KEY_FILE` 后加密 |

- **能防住**：别人拷走配置文件夹或硬盘、同一台电脑的其他用户，以及只扫描文件找 Cookie 的程序。
- **防不住**：以你的身份运行的恶意软件。它可以像 MyDouyin 一样向系统要密钥，也可以读内存。电脑中毒后仍要到各平台退出登录并改密码。
- **不在范围内**：内置网页自己的 Cookie 由系统浏览器组件保存；`settings.json` 里的 AI 字幕 API Key 和红果签名 Token，以及 Docker 伴侣的管理口令，仍是明文加 `0600`。
- **换电脑**：密文拿到另一台设备上解不开。请用「导出加密登录会话」、WebDAV 或客厅伴侣迁移。重装系统、把 iPhone 备份恢复到新手机后，需要重新登录。
- **退回旧版本**：0.3.42 及更早的版本读不了密文，需要重新登录。
- **便携模式**：数据要跟着 U 盘换电脑，所以仍以明文保存，请保管好 U 盘。

### 不登录账号可以使用哪些功能？

- **完全免登录**：红果短剧（本地追剧与续播）、MyTV（添加自有片源后即用，仅个别网盘源需扫码登录对应网盘）。
- **免登录可用公开内容**：番茄小说（直读免费章节、本地书架、缓存与系统离线听书）、聚合直播（观看五平台公开直播）、喜马拉雅（收听公开专辑）、抖音 / B 站 / YouTube / 人人视频（浏览公开推荐、分区、搜索、主页并播放公开视频）。
- **需要登录的场景**：个性化推荐流、云端书架 / 历史 / 收藏同步、评论互动、点赞收藏、发弹幕、B 站 AI 字幕与大会员高码率流、人人视频高清画质、喜马拉雅免费收听时长解锁 VIP 章节。

### macOS 首次打开提示「无法验证开发者」或「已损坏」怎么办？

因应用尚未做 Apple 官方公证，将 `MyDouyin.app` 拖入 `/Applications` 后，在「系统设置 › 隐私与安全性」点击 **仍要打开**，或在终端执行：

```sh
xattr -dr com.apple.quarantine /Applications/MyDouyin.app
```

### Mac 长时间刷视频会把缓存写满硬盘吗？

不会。macOS 上对 AVFoundation 显式启用 `AVURLAssetUsesNoPersistentCacheKey`，仅使用受限内存预读，不会向 `$TMPDIR/MediaCache` 写入整段 MP4；本地封面缓存也带有严格数量上限。

### 可以切换英文界面吗？

可以。打开右上角 **设置**，在左侧栏顶部 **Language · 界面语言** 选择 **English**，全部界面即时切换并持久化保存。
