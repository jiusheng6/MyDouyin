# 海雀 Windows libmpv 0.42.0

[对应源码与构建脚本](https://github.com/jiusheng6/MyDouyin/releases/download/libmpv-0.42.0-puffin.1/libmpv-0.42.0-puffin.1-source.zip) · [完整许可与来源](https://github.com/jiusheng6/MyDouyin/releases/download/libmpv-0.42.0-puffin.1/libmpv-LICENSES.txt)

海雀动态加载安装目录下的 `libmpv/libmpv-2.dll`。随附的库含 [mpv](https://github.com/mpv-player/mpv/tree/v0.42.0)、[FFmpeg](https://ffmpeg.org/)、dav1d、libplacebo、libass 等，组合库按 LGPLv3 分发。详见同目录的 `LICENSES.txt`。可用自行修改的同架构、兼容客户端 API 2 的库替换，允许为调试修改而进行逆向工程。请在退出海雀后替换，更新前另存自己的版本。应用自身沿用仓库许可。

## Rebuilding from corresponding source

Use Linux x86-64 with Docker and Python 3.10 or newer. From the downloaded
source ZIP root set `recipe="$PWD/recipe"`. From the application checkout
set `recipe="$PWD/scripts/libmpv"` and use a clean working directory.
The ZIP includes the original sources of the libraries, notices, build
instructions, and the mpv build-system adjustment in build.sh. The fetch
step also obtains the unmodified LLVM-MinGW compiler by SHA-256.

```bash
python3 "$recipe/package.py" fetch .
docker build -t puffin-mpv-builder "$recipe"
for arch in amd64 arm64; do
  mkdir -p "$arch"
  docker run --rm --network none -e JOBS=8 \
    -v "$recipe:/recipe:ro" -v "$PWD/src:/src:ro" -v "$PWD/$arch:/out" \
    puffin-mpv-builder bash /recipe/build.sh "$arch"
done
python3 "$recipe/package.py" bundle .
```

The DLLs are in `amd64/` and `arm64/`. To use a modified version, replace
the relevant input and its SHA-256 in sources.lock before building.
The SDK headers are build inputs only. Video uses the libmpv software
render API with optional D3D11VA-copy or DXVA2-copy. The network path
uses FFmpeg with Windows Schannel. No Lua, JS, Vulkan loader or standalone
player is needed. The FFmpeg command-line program is not shipped.

## 发布维护

首次构建或更换依赖时使用新的独立预发布标签，更新 `package.py`、本文档和发布说明的链接。
核对 `dist/` 下两份 DLL、许可全文、源码包及生成的 `runtime.json`，将锁文件放在本目录。
在干净环境测试两种架构后上传依赖与对应源码，保留旧版本，避免已发布版本的源码链接失效。
不要将构建目录、签名密钥、个人开发版 DLL 或整个工具链放入 Git。

日常发布直接运行仓库桌面构建脚本。脚本会按 `runtime.json` 下载并验证 DLL 和许可。
离线构建可将 `PUFFIN_LIBMPV_CACHE` 设为已核对的 `dist` 绝对路径，校验规则相同。
正式更新只在原签名机生成，独立预发布不替换稳定标签或更新清单。
