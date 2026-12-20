# MyDouyin

Go desktop + Android TV client (`internal/core`, `tv/android`). Verify with `go test -short . ./internal/...`.

## 正式发版

正式版本严禁本地构建上传，统一通过 Git 标签 / GitHub Actions 全自动编译发版。仅在 `jiusheng6/MyDouyin` 的 Actions 中构建、签名并发布，禁止本地打包后补传、伪造 CI 环境或绕过脚本直接发布。

- 桌面版从最新 `main` 推送与 `mygo.json` 一致的 `vX.Y.Z` 标签，或在 `main` 手动运行 `release-desktop.yml` 并勾选 `publish`。默认运行只检查配置。
- 缺少签名密钥或对应工作流时停止发版并说明缺项。不得用测试密钥代替生产密钥，未经单独授权不得上传本机私钥。
- 本地仅做开发、测试和不生成版本包的预演。参见 [正式发版](README.md#正式发版)。
