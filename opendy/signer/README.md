# opendy-signer

基于 unidbg 加载 `libmetasec_ml.so`（v04.10.05）的本地签名 HTTP 服务。默认行为与抖音 41.7.0 完全一致。

## 接口

- `GET /ready` → `{"ready":true}`（注意：`Metasec` 构造与 worker 线程 pump 完成后才监听端口，`/ready` 可通即代表 native `OP_INIT` 成功并拿到 handle）。
- `POST /feature-hash`，请求 JSON：`{"url":"https://...?...","body_hex":"..."}`。
  - 每次签名前，`Metasec.syncIdentity(url)` 会从 URL query 解析 `device_id` 与 `iid`，若与当前缓存不同则调用 `OP_SET_DEVICE_ID` / `OP_SET_INSTALL_ID`（`0x2000002` / `0x2000003`）写入 native handle。因此 URL 里携带的 `device_id`/`iid` 会直接成为 native 身份。
  - 签名输入是传入的完整 URL 字符串（SDK 内部自行读取 `ts`/`_rticket` 等参数，并返回 `X-Khronos`/`X-Argus`/`X-Ladon`/`X-Medusa`/`X-Gorgon`/`X-Helios`/`X-Perseus` 等头）。对于 GET，`body_hex` 传 `""`（空字节数组）。

## 环境变量

所有环境变量缺省时保持抖音 41.7.0 行为：

| 环境变量 | 默认值 | 说明 |
| --- | --- | --- |
| `SIGNER_SO_PATH` | `lib/arm64-v8a/libmetasec_ml.so` | native 库路径 |
| `SIGNER_HOST` | `127.0.0.1` | 监听地址（非 loopback 时必须设置 `SIGNER_TOKEN`） |
| `SIGNER_PORT` | `19831` | 监听端口 |
| `SIGNER_TOKEN` | `""` | 可选 Bearer 鉴权 token |
| `SIGNER_PACKAGE` | `com.ss.android.ugc.aweme` | 回调 `0x10002` 与 `getPackageName()`、进程名、`base.apk`/`.msdata` 路径使用的包名 |
| `SIGNER_VERSION_NAME` | `41.7.0` | 回调 `0x10001` 返回的 versionName |
| `SIGNER_UPDATE_VERSION_CODE` | `41070100` | 回调 `0x10008` 返回的 updateVersionCode |
| `SIGNER_NATIVE_CONFIG_JSON` | 空 | 直接传入完整 native init config JSON 字符串（优先级最高） |
| `SIGNER_NATIVE_CONFIG_PATH` | 空 | native init config JSON 文件路径（优先于 classpath） |
| `SIGNER_TRACE` / `SIGNER_TRACE_JNI` | 空 | 非空时输出 native 回调 / JNI 详细日志 |

native config 优先级：`SIGNER_NATIVE_CONFIG_JSON` > `SIGNER_NATIVE_CONFIG_PATH` > classpath `/native-config.json`。显式指定了文件或 JSON 但读取失败时进程会直接报错退出，不会静默回退到抖音 config。

其余说明：
- `channel`、元素 16 的 `tk_key`（如抖音 `["tk_key","douyin"]`）都在 native config JSON 里配置，不在 Java 代码里写死。
- Java 模拟的硬件/系统环境为 Xiaomi 14（`23127PN0CC`，Android 14，SDK 34），`http.agent` 与之对应；`SIGNER_PACKAGE` 只改包名与路径回调。
- `MetasecEmulator` 本身不硬编码包名，构造函数接收的 `processName` 现在传入的就是 `SIGNER_PACKAGE`。

## 红果（com.phoenix.read）用法

完整步骤、native config 数组格式与线上实测结论见仓库根目录 [`docs/hongguo-native-signer.md`](../../docs/hongguo-native-signer.md)。
