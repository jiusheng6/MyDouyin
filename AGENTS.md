# MyDouyin

Go desktop + Android TV client (`internal/core`, `tv/android`). Verify with `go test -short . ./internal/...`.

## 正式发版

- 海雀桌面版仅在获明确授权后，从已合并且与版本标签一致的提交在可信本机编译、签名和验签，核对全部产物后发布至 `jiusheng6/MyDouyin`。桌面云端发版已停用。
- 生产私钥留在受控签名机上。禁止伪造 CI、替换密钥、跳过校验、改写标签或覆盖已发布版本。
- 日常开发不发版。移动端与伴侣独立管理。参见 [正式发版](README.md#正式发版)。
