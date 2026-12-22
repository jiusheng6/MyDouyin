# Hy-MT3 韩语直播字幕 LoRA

在 Windows x64 上用本机 Hy‑MT3 7B Q8_0 训练韩译简中适配器。仅生成 GGUF 和同名 JSON 报告，不修改基座或应用配置。

## 本机准备

使用 Python 3.13、支持 BF16 的 CUDA 显卡及 PATH 中的 Go SDK。依赖版本见 requirements.txt，PyTorch 使用官方 CUDA 13.0 构建。若已有完整离线 wheel 目录，可在独立虚拟环境中执行以下命令。

    python -m pip install --no-index --find-links .\wheels -r scripts\hymt_lora\requirements.txt

选择可信的本机运行目录，其中应有 llama-server.exe、配套 DLL 和官方 Hy-MT3-7B-Q8_0.gguf。工具只核验基座大小和 SHA-256，校验值与 internal/aisub/hy_mt_model.go 一致。可执行文件和 DLL 的来源需自行确认。

## 训练

从仓库根目录运行。输入是 UTF-8 JSONL，每行一个对象，包含非空韩语原句 `ko` 和中文译文 `zh`。每条原句必须唯一。只使用获准训练的语料，独立评测数据另行存放。

可选字段 `history` 按时间顺序提供同一段对话的韩语前文，最多使用最近两句。换房、换人或间隔超过 3 秒时，请清空前文。对 PandaLive 直播样本设置布尔值 `panda_live` 为 `true`，让训练使用与播放器相同的平台术语处理。省略时按普通韩语直播处理。

    {"ko":"떠나잡고 싶습니다","zh":"想要追上。","history":["점수 차이가 커요"],"panda_live":true}

    python scripts\hymt_lora\train.py --runtime .\runtime --train .\train.jsonl --prior .\prior.jsonl --out .\build.noindex\ko-live.gguf

--prior 可省略。--train 至少两条，按固定随机种子留出部分样本选轮次，旧稿仅用于拟合。输出文件或报告已存在时需指定新文件名。训练完不会自动启用。先用独立样本比较原模型和候选的误译、漏译与延迟。确认效果后，将可信的适配器及其对应报告分别命名为 ko-live.gguf 和 ko-live.json，放到所选 Hy-MT3 运行目录，关闭所有本地字幕会话再重开。客户端校验文件大小、基座和适配器摘要，加载失败时回到原模型。校验仅能确认文件与报告相符，请勿安装未知来源的文件。

仅在使用上下文的韩语直播译为简体中文时应用适配器。单句翻译、其他语言和点播不应用。将这两个文件移出运行目录并重开字幕，即可停用。

工具将播放器的韩语提示词、口语和直播术语处理代码与 `prompt_main.go` 一起编译到临时目录。报告的 `prompt_sha256` 覆盖这四份编译输入。临时分词服务仅监听 127.0.0.1，使用一次性密钥和离线模式，子进程不继承代理、云凭据或 LLAMA_ARG_* 配置。训练不需要网络。输入与目标合计最多 2048 个词元。

默认训练最后 8 层的 Q、V、注意力输出及前馈下投影，秩 8，alpha 16，批量 4，共 4 轮。缓存的冻结层输出会占用主机内存，适用于小批量短字幕。PyTorch 显存池限制为显卡总容量的 25%，显存不足可调小 --batch 或 --layers。按开发集平均负对数似然选出适配器，报告中的词元预测准确率以正确前缀为条件，实际效果需要独立回放验证。

## 轻量测试

测试无需模型或 GPU。PATH 中有 Go SDK 时还会离线编译提示词生成器并核对实际输出，否则跳过该项。

    python -B -m unittest discover -s scripts\hymt_lora -v
