# 韩语直播字幕的可选人声分离

Windows 版 Whisper Live 可在本机通过 DirectML 运行 UVR-MDX-NET-Inst_HQ_3。只处理韩语直播识别窗口。普通转写和离线分轨仍使用原来的运行环境。

## 安装

在服务停止时执行以下 PowerShell 命令。将路径换成自己的 Whisper Live 服务目录、YAMNet 和 MDX 模型文件。已有 YAMNet 时可省去 `-YamnetModelPath`。安装脚本会校验模型散列，保留已有的模型和服务设置。

```powershell
$root = 'D:\WhisperLive'
& "$root\.venv\Scripts\python.exe" -m pip install --target "$root\mdx-runtime" --no-deps --only-binary=:all: onnxruntime-directml==1.24.4
& ./scripts/install-whisper-korean.ps1 -Directory $root `
    -YamnetModelPath 'D:\Models\yamnet.onnx' `
    -MdxModelPath 'D:\Models\UVR-MDX-NET-Inst_HQ_3.onnx'
```

DirectML 放在专用子目录，避免覆盖主进程识别和说话人判定使用的 ONNX Runtime。需要可用的 DirectML 设备和兼容的 Python 环境。缺少可选文件时不启动分离进程。停用方法是停止服务后将 `mdx-runtime` 改名，其他模型无需变动。

## 运行与检查

- 首次初始化韩语识别器时在后台预热。随识别服务退出，不监听端口，不将分离音频写入文件。
- 先用原声判定人声、音乐和歌声。对有明显说话声并混有音乐的片段，使用 70% 分离人声和 30% 原声，保留部分容易被抹去的辅音。歌声也可能保留在分离声轨中，仍需结合原声和说话人特征判断。
- 预热中、忙碌、推理失败或等待超过 150 毫秒时，使用原有的识别路径。每个请求独立接收结果，迟到的音频不会用于下一句。分离结果必须与原输入等长且能量合理。
- 从客户端 `aisub: korean` 日志查看 `mdx_ready`、`mdx_used`、`mdx_ms`、`mdx_timeout` 和 `mdx_failed`。就绪后纯说话段也可能显示 `mdx_used=false`。耗时只覆盖本次分离请求。
- 设置环境变量 `MYDOUYIN_MDX_LIVE_ROOT` 为服务目录后，用该服务的 Python 运行 `-B -m unittest discover -s scripts -p 'test_whisper_mdx.py'` 可实测加载、音频管道和退出。
