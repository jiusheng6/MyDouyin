# MyDouyin

Go desktop + Android TV client (`internal/core`, `tv/android`).

## Testing & Verification

- **Iterating / subagent tasks**: run targeted package & `-run` tests first (e.g. `go test -short ./internal/<pkg> -run ...`), verify `internal/app` compiles (`go test -c ./internal/app -o /dev/null`), and run `GOOS=windows GOARCH=amd64 go vet` on touched packages.
- **Before merging / when touching shared `internal/app` code**: run `go test -short . ./internal/...`.
- **Android (`tv/android`)**: only run when Android files changed; prefer targeted `./gradlew :app:testDebugUnitTest --tests '*TargetTest*'` and avoid `--stop` so the Gradle daemon stays warm (local default `testParallelForks` is `2`; override with `-PtestParallelForks=N` if needed).
- **iOS**: only run when iOS files changed; prefer `-only-testing` for targeted checks.

## Mode & Plugin Icon Spec (No Square White Corners)

- **Unified Porcelain Geometry (`icon.svg`)**: `width="1024" height="1024" viewBox="64 64 896 896"`, outer squircle `<clipPath id="sqClip"><rect x="64" y="64" width="896" height="896" rx="206" /></clipPath>`, cool porcelain silver-white base (`#D7E0EC → #EEF2F8 → #DCE4F0`), `5px` specular rim (`x="66.5" y="66.5" width="891" height="891" rx="203.5"`), elevated pure-white porcelain cushion (`#FFFFFF → #FCFDFE → #F1F5FB`) with neutral slate shadow (`dy="22" stdDeviation="26" flood-color="#0F172A" flood-opacity="0.16"`), sculpted obsidian accents (`#354361 → #161D2E → #070A12`) + brand color.
- **Vector Portability**: never use `<text>` tags (convert glyphs to pure vector `<path>`s); use `gradientUnits="userSpaceOnUse"` on stroked paths; pre-compute global coordinates instead of combining `scale()`/`rotate()` with `filterUnits="userSpaceOnUse"`.
- **Transparent-Corner PNG Export (`icon.png`, `128×128`)**: **NEVER** use macOS `qlmanage -t` or `sips` to rasterize SVG icons—they composite onto an opaque `#FFFFFF` square canvas, causing visible square white corners and white halos on dark desktop surfaces. Always rasterize onto a cleared transparent RGBA canvas (`alpha == 0` outside `rx=206`), bump the plugin's `manifest.json` patch `"version"` so installed on-disk seeds upgrade, and verify with `go test -short ./internal/plugin ./internal/app -run 'TestBuiltinPluginIcons|TestModeLogosTransparentCorners'`.

## 正式发版

- 海雀桌面版仅在获明确授权后，从已合并且与版本标签一致的提交在可信本机编译、签名和验签，核对全部产物后发布至 `jiusheng6/MyDouyin`。云端 `Desktop release` 只在推送正式 `v*` 标签或手动运行时执行。
- 生产私钥留在受控签名机上。禁止伪造 CI、替换密钥、跳过校验、改写标签或覆盖已发布版本。
- 日常提交与 PR 不触发任何 GitHub Actions，新增或合入上游工作流时保持这一点，验证在本机完成。
- 日常开发不发版。移动端与伴侣独立管理。参见 [正式发版](README.md#正式发版)。
