# MyDouyin 日本线路

Windows 客户端和手机浏览器共用同一个 HTTPS 站点。**桌面端「设置 → 网络与互联 → 远程服务器」入口、远程线路路由及 `--pair` 本机授权绑定仅适用于 Windows**（macOS / Linux 桌面版不开放该设置入口与 `--pair` 绑定）。客户端直接调用站点接口，继续在 MyLive、MyYouTube 和 MyTikTok 界面里浏览和播放。仅在手动管理服务器账号时打开授权窗口。日本服务器请求数据和媒体，终端负责解码。手机可在电脑关机后独立观看。这里使用单人服务器，所有能登录站点的人都能使用同一份服务器账号、历史和设置。

## 同步本机登录

公开版默认使用本地线路。在 Windows 版「设置 → 网络与互联 → 远程服务器」输入自己的 HTTPS 站点根地址并应用，绑定本机或登录服务器，关闭服务器窗口。已绑定时会读取服务器账号状态，即使播放线路仍为本地。应用地址、绑定本机和切换线路都不会上传本机平台登录。

在 PandaLive 或 TikTok 行点「同步本机登录」。首次请核对完整站点地址和平台，再点「确认授权」。服务器须启用访问口令和相应平台的加密存储。**这会替换服务器上该平台的账号，能登录站点的设备均可使用它。** 本机只记住一个站点，两平台共用，之后仍需手动点击同步。更换域名或非默认端口须重新确认。开发回环也要使用有效的 HTTPS 证书，明文 HTTP 不支持绑定或同步。

- 「撤回同步信任」只让下次同步重新确认。从本机 `settings.json.bak` 恢复时会保留地址和播放线路，下次同步仍需确认。设置导出、WebDAV 备份和伴侣同步均不携带此信任。
- 「解除绑定」会撤回信任并退出本机的服务器会话，保留其他设备和服务器平台账号。
- 「管理授权」可在服务器上查看或移除该平台的账号，保留本机登录。

<details>
<summary>本机已绑定，却找不到「同步本机登录」</summary>

先检查输入框中的 HTTPS 地址是否已应用。如果卡片与左图一样，说明该客户端仍限制手动配置的站点。支持同步的版本会显示右图中的两个平台入口。图中使用示例域名和模拟账号。

| 旧版自建站点 | 支持同步的版本 |
| --- | --- |
| ![旧版仅有 TikTok 管理入口](screenshots/remote-legacy.png) | ![本机绑定与两个平台分别显示授权状态](screenshots/remote-accounts.png) |

首次同步时请核对下方加粗的完整地址和平台。如果站点不属于自己或地址有误，点「取消」。

![首次将 PandaLive 登录同步到示例站点时的确认界面](screenshots/remote-confirm.png)

</details>

自用 Windows 构建仍可在 Git 忽略的 `internal/app/remote_site_local_windows.go` 设置默认站点，首次同步同样需要确认。勿在此文件填写账号或口令。

```go
package app

func init() { remoteJapan = remoteOrigin("https://media.example.com") }
```

## PandaLive 弹幕

Windows 客户端和网页共用服务器上授权的 PandaLive 账号。**能登录本站的人也能用这个账号发言**，请勿共享网站口令和设备授权。升级后重新进入直播间，等待订阅成功。只接收进入后实时推送的消息，安静的房间可能暂时没有内容。

客户端显示「已连接服务器」时，仅表示连到了本站。新版服务器确认直播间订阅后，状态更新为「弹幕已订阅」，收到第一条文字时显示「已收到弹幕」。旧服务器仍能转发消息，无法提供新版本的发言权限确认。

只有登录有效且房间允许发言时才会开放输入。客户端和网页只支持单行普通文字，每条最多 100 字。发送后以平台实际推送为准。超时不会自动重发，请先查看聊天记录再决定是否重试。站点的 `check.sh` 不会向任何直播间发消息。

## 部署前

- 先确认主机商允许用作私人媒体中转。[GreenCloud 资源使用条款](https://greencloudvps.com/terms-of-service.php) 列出了 Streaming/Live Streaming 限制。部署到获准使用的主机。
- 此脚本升级现有的 `mydouyin-jp` 容器，检查 `127.0.0.1:18080`、`mydouyin-jp-data:/data` 及 `/root/mydouyin-jp/web.env`。只在服务器上运行。数据卷由新旧容器轮流使用，首次操作前建议另做私有快照。回退容器不会回滚数据。
- 目标主机需有 Docker Engine、BuildKit、Bash、curl、flock、openssl 和可用的 Chromium 沙箱。主机架构为 Linux AMD64 或 ARM64。Windows 生成的文件夹不含用户配置。请勿将口令、密钥或数据放进 JapanServer。
- 若需重新编译，先在 Windows 源码目录打开 PowerShell，配置好项目的 Go 工具链，然后执行 `.\deploy\japan\build.ps1`。已经生成的目录可直接传输。构建脚本校验 [Playwright 1.61.1 的 seccomp 配置](https://github.com/microsoft/playwright/blob/v1.61.1/utils/docker/seccomp_profile.json) 的固定 SHA-256。服务端通过 [Chromium 沙箱](https://playwright.dev/docs/docker) 启动受限的本地浏览器。

## 用 GHCR 更新现有站点

在仓库的 [Japan Server 工作流](https://github.com/jiusheng6/MyDouyin/actions/workflows/japan-docker.yml) 确认构建已成功。工作流只能手动选 `main` 运行，代码合入不会自动构建。它编译 Linux AMD64 和 ARM64，检查 AMD64 容器内的 Chromium 沙箱、健康接口和未登录拦截，再用 GitHub 的工作流令牌推送 `ghcr.io/jiusheng6/mydouyin-jp:latest` 和 `sha-<完整提交号>`。构建不需要服务器密码、平台令牌或 SSH 密钥，也不会访问或重启服务器。

首次从本地构建切换时，只需把本仓库的 `deploy/japan/deploy.sh` 上传到日本服务器现有的 `/root/mydouyin-jp/JapanServer/` 目录。保留原来的 `check.sh` 和 `seccomp.json`。可以在仓库根目录用 PowerShell 上传。

```powershell
$jp = Read-Host '日本主机 SSH 地址'
scp ./deploy/japan/deploy.sh "root@${jp}:/root/mydouyin-jp/JapanServer/deploy.sh"
```

私有镜像需要在服务器上执行一次 `docker login ghcr.io -u jiusheng6`，在交互式密码提示中输入只授予 `read:packages` 的 GitHub 经典个人访问令牌。公开镜像可匿名拉取。请参阅 [GitHub 容器注册表认证说明](https://docs.github.com/en/packages/working-with-a-github-packages-registry/working-with-the-container-registry)。

之后在服务器运行以下命令。无需上传二进制文件或校验清单，也不用重新编译。

```bash
cd /root/mydouyin-jp/JapanServer &&
bash deploy.sh --pull && bash check.sh
```

脚本先验证本机沙箱配置和镜像的仓库标签、提交号、系统架构、用户及入口，再按镜像 ID 启动。镜像和浏览器模式都未变时会跳过重启。正常更新保留 `web.env`、`panda.key` 和原数据卷。切换时播放会短暂中断，健康或登录保护检查失败会尝试自动恢复旧容器。可用 `bash deploy.sh rollback` 手动回退。

指定构建可用 `bash deploy.sh --pull=sha-<40位提交号>`。若要严格锁定镜像内容，请使用工作流发布的清单摘要，运行 `bash deploy.sh --pull=sha256:<64位摘要>`，把占位符连同尖括号替换掉。只有主动更换站点口令时才加 `--rotate`。

若希望定时更新，可在 root 的 `crontab -e` 里添加以下可选任务，每天按服务器当地时间凌晨 4 点检查一次。需要服务器已完成上述手动更新。任务不接触 SSH 密钥，也不从网上下载新脚本。

```cron
0 4 * * * cd /root/mydouyin-jp/JapanServer && bash deploy.sh --pull
```

## 从本地构建更新

如果要从 GHCR 切回本地构建模式，请重新生成并上传完整目录，以保证部署脚本与校验清单属于同一版。

在 Windows PowerShell 里运行下列命令，填写可 SSH 连接日本主机的地址。非 22 端口请给 scp 增加 `-P 端口`，给 ssh 增加 `-p 端口`。

```powershell
$jp = Read-Host '日本主机 SSH 地址'
scp -r ./build.noindex/JapanServer "root@${jp}:/root/mydouyin-jp/"
if ($LASTEXITCODE -eq 0) { ssh "root@$jp" }
```

登录后的 Linux 终端中执行以下命令。第一次用 `--rotate`，输入两次新的独立网站口令，至少 16 位、无空白。之后保留口令时直接运行 `bash deploy.sh`。

```bash
cd /root/mydouyin-jp/JapanServer
bash deploy.sh --rotate && bash check.sh
```

脚本会在本机构建镜像，检查独立密钥是否可读、浏览器沙箱是否正常，随后切换到新容器。如果启动检查失败会尝试恢复旧站。`check.sh` 只输出平台接口状态、数量和耗时，使用短暂站点会话，不显示口令、用户或直播链接。它验证列表，不代表视频一定可播放。若 Chromium 沙箱检查失败，可暂用 `bash deploy.sh --rotate --panda-only` 关闭服务器浏览器，仅验证 PandaLive。不要给容器加特权。`--panda-only` 不会隐藏其他平台菜单。

## 仅更新服务端程序

若当前站点已在使用本项目的 Node 和 Chromium 镜像，新版也没有修改运行时依赖，可使用下列命令复用原始镜像。脚本从原镜像新建一个未启动的临时容器，只替换已校验的服务程序，保留网站口令和数据卷。它不会提交运行中的容器或将其挂载的密钥放入镜像。更新会中断播放。首次从旧版升级时，旧版只在内存保存的站点会话会失效。

```bash
cd /root/mydouyin-jp/JapanServer
bash deploy.sh --reuse-runtime && bash check.sh
```

YouTube 的默认画质策略保持不变。若片源提供兼容的 AV1 MP4，客户端可以手动选择 1440p 或 2160p。视频由终端解码。没有兼容视频轨时，播放器可能回落至较低画质，请以实际选中的画质和解码尺寸为准。

## Windows 本机授权

> 仅适用于 **Windows** 桌面客户端（`internal/app/remote_desktop.go:160–165,364–366`）；macOS / Linux 桌面客户端没有远程服务器设置入口，不使用 `--pair` 绑定。

部署成功后，在日本服务器终端运行一次下列命令。请私下复制输出的 16 位授权码，避免截图或转发。授权码可用一次，10 分钟内有效。再次运行会替换尚未使用的旧码。

```bash
docker exec mydouyin-jp /usr/local/bin/mydouyin-web --pair
```

完全退出旧版，从开始菜单打开 MyDouyin，在「设置 → 网络与互联 → 远程服务器」确认 HTTPS 站点地址，在「本机授权」粘贴授权码，点「绑定本机」。无需填写网站口令。授权码过期或保存失败时，再生成一枚即可。每台设备使用单独的授权码。

本机保存该站点的独立登录会话，最长 365 天。使用网站口令登录的浏览器会话最长 30 天。普通更新请保留数据卷、网站口令和客户端数据目录。服务端在 `/data/.web-gateway` 中保存会话摘要和到期时间。更换网站口令会使旧会话失效。授权可访问此站点共享的账号和数据，请只在可信设备上绑定。

「解除绑定」只退出当前设备的站点登录。离线解除只能清除本机记录。如需撤销已丢失设备的访问权限，GHCR 部署使用 `bash deploy.sh --pull --rotate` 更换网站口令，本地构建则使用 `bash deploy.sh --reuse-runtime --rotate`。所有设备都需重新登录。Google、PandaLive 等平台的登录有效期仍由各平台决定。

## 上传或构建失败时

如果已经看到「站点已就绪」和各平台列表，请跳过本节。访问口令由 `--rotate` 更新，升级重试成功后无需再次更换。

- 新脚本会在发现缺失时补回 `.dockerignore`，然后按原清单严格校验所有文件。已有文件内容不符时会停止，请重新上传同一版目录。不要修改校验清单。
- 如果旧容器提示找不到 Node.js，先处理部署失败的原因。新版镜像已包含 Node.js。始终使用 `bash deploy.sh && bash check.sh`，避免在部署中断后检查旧容器。
- 如果是 `auth.docker.io/token` 返回 401，可以临时使用[独立 Docker CLI 配置](https://docs.docker.com/reference/cli/docker/#change-the-docker-directory)拉取公开镜像。首次需要更换网站口令时在下面的部署命令加上 `--rotate`。

```bash
(
  set -e
  cd /root/mydouyin-jp/JapanServer
  cfg=$(mktemp -d)
  export DOCKER_CONFIG="$cfg"
  docker pull node:22-bookworm-slim
  bash deploy.sh
  bash check.sh
)
```

若主机无法访问镜像仓库，可用 Windows 本机的 Docker Desktop 构建相同版本，再以 [docker image save](https://docs.docker.com/reference/cli/docker/image/save/) 导出。先按上述更新步骤上传完整的新版 JapanServer 目录。下面示例适用于 Linux AMD64，ARM64 请把构建平台改为 `linux/arm64`。镜像文件只在需要离线转移时生成，保存在部署目录外。

```powershell
$jp = Read-Host '日本主机 SSH 地址'
$dir = './build.noindex/JapanServer'
$tag = 'mydouyin-jp-local:offline-' + (Get-FileHash "$dir\SHA256SUMS").Hash.Substring(0,16).ToLowerInvariant()
$tar = Join-Path $env:TEMP ('mydouyin-jp-' + [guid]::NewGuid() + '.tar')
docker build --platform linux/amd64 -t $tag $dir
if ($LASTEXITCODE) { throw '构建失败' }
docker image save -o $tar $tag
if ($LASTEXITCODE) { throw '导出失败' }
scp $tar "root@${jp}:/root/mydouyin-jp/server-image.tar"
```

传输成功后在日本主机用 [docker image load](https://docs.docker.com/reference/cli/docker/image/load/) 导入，部署会验证镜像内程序的 SHA-256。仅使用自己构建并传输的镜像。

```bash
cd /root/mydouyin-jp/JapanServer &&
docker image load -i ../server-image.tar &&
bash deploy.sh --offline && bash check.sh
```

## HTTPS 反向代理

保持自己的域名和已有 HTTPS 证书。现有站点正常时不必更换配置。若无法授权、弹幕断开或分片长时间等待，核对现有 Nginx / OpenResty 站点中的代理设置，合并进已有的 `location /`，不要重复添加同名段。前端代理必须覆盖客户端传来的转发协议头。保留 WebSocket、Range 和长连接，关闭公共缓存，不记录授权请求体或带凭据的完整 URL。

```nginx
location / {
    proxy_pass http://127.0.0.1:18080;
    proxy_http_version 1.1;
    proxy_set_header Host $http_host;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_set_header Upgrade $http_upgrade;
    proxy_set_header Connection $jp_connection;
    proxy_set_header Range $http_range;
    proxy_set_header If-Range $http_if_range;
    proxy_cache off;
    proxy_buffering off;
    proxy_read_timeout 3600s;
}
```

若没有现成的 WebSocket 映射，可在 `http` 层定义一次 `map $http_upgrade $jp_connection { default upgrade; '' ''; }`。若反向代理在另一容器中，请保留原来可达的上游地址。改动后先检查配置，再通过原管理工具重载。不要将 18080 直接暴露在公网。Windows 系统代理若启用，保留此域名的直连规则。Web 设置里的海外代理留空即可使用服务器出口。

## 登录和验收

1. 「设置 → 网络与互联 → 远程服务器」可为三个平台分别选择远程或本地。原网站登录仍有效时可直接播放。首次使用或登录过期时，按上方步骤绑定本机。也可点「服务器登录与授权」输入网站口令，关闭窗口后客户端刷新账号状态。远程线路异常时不会自动改用本地出口。
2. 在 MyLive 打开 PandaLive，选一个直播间验证清晰度和弹幕。服务器已授权的账号可直接查看「官网关注」。需要新增授权时，在设置的「PandaLive 授权」点「同步本机登录」。需要本机之前已记住本人账号，请核对目标是否为本人信任的 HTTPS 站点。本机登录保留。服务器将授权加密保存在数据卷，单独保存 `/root/mydouyin-jp/panda.key`。请分别保管密钥和数据备份。平台会话过期时会提示重新授权，已保存的授权不会自动删除，只有撤销授权才会清除。平台年龄验证、会员和房间访问限制仍然生效。
3. 手机打开自己站点的 `/#feed?mode=live&channel=rec_pandalive`，用网站口令登录。检查「官网关注」、开播状态和弹幕。关闭电脑后再次打开新房间。网页登录「账号 → PandaLive」可撤销授权。撤销后不会删除桌面登录。
4. YouTube 和 TikTok 可使用游客模式，站点内地址分别为 `/#feed?mode=youtube` 和 `/#feed?mode=tiktok`。YouTube 在网页「账号」中独立授权，客户端不会上传 Google 登录。YouTube 提供的账号授权不能保证会员识别或所有片段可用。若 TikTok 没有推荐，可尝试搜索、粘贴完整作品链接、视频 ID 或直播频道。远程模式暂不提供本地下载、字幕翻译及 TikTok 好友列表等功能。
5. 回退到上一个容器时，在相同目录执行 `bash deploy.sh rollback`。它会启用上一个容器自己的站点口令，`web.env` 仍保留最近一次部署设置。若旧口令已泄露，应先限制网站访问再回退，确认恢复后尽快更换。

## TikTok 客户端授权

1. 先升级日本站，保留原数据卷和 `panda.key`。在 Windows 客户端「设置 → 网络与互联」确认已绑定本机或已登录服务器。
2. 在「TikTok 授权」一行，已使用本客户端登录过 TikTok 可直接点「同步本机登录」。首次使用请先点「本机登录」，在内置官网完成登录，返回设置后再点「同步本机登录」。选择远程线路本身不会触发授权。
3. 首次同步时核对 HTTPS 站点和账号使用范围，再点「确认授权」。这会用本客户端保存的 TikTok 网页会话替换站点上的 TikTok 账号。**所有能登录本站的人均可使用该账号关注、点赞和评论。** 客户端不会读取外部浏览器的登录。
4. 在手机网页「账号 → TikTok」查看结果。若显示「待验证」，点「重新检查」。要撤销服务器账号，点 TikTok 卡片中的「退出登录」，本机登录会保留。TikTok 会话过期后需要重新授权。

更新服务器后，在 Windows 版 MyTikTok 点右上角头像或昵称，可进入「我的关注」和「账号与授权设置」。服务器核实作者 ID 后，还能打开「我的作品」。旧服务器只返回昵称时仍可管理账号。服务器重启后，客户端会请求核实已保存的账号，无需重新传送登录信息。

### 在服务器上完成人工验证

1. 保留原来的数据卷、`panda.key` 和网站口令，执行 `bash deploy.sh --pull && bash check.sh`。无需重新传送仍有效的授权。反向代理应保留原始 Host 和 Origin，并由 HTTPS 入口覆盖设置 `X-Forwarded-Proto: https`，无需开放新端口。
2. 在本站 HTTPS 网页打开「账号 → TikTok → 服务器人工验证」。已授权时也可从「关注列表」或「关注作品」顶部进入。Windows 远程模式使用同一份服务器会话，可在手机或电脑网页验证后回到客户端重试。
3. 如果 TikTok 显示官方验证区域，请亲自按提示点击或拖动，松开后画面更新。必要时点「刷新画面」。完成后点「完成并返回」。站点只会重试读取，不会自动重发评论或执行关注。验证期间服务器的 TikTok 浏览器由当前会话独占，关闭窗口或等 5 分钟会解除占用。
4. 若官网已加载但没有验证控件，可以关闭窗口。若提示仍在加载或网络故障，可稍后点「刷新画面」。若提示需要登录，先在账号页点「重新检查」。应用不自动完成验证，也不提供完整服务器桌面。本机浏览器单独通过验证不会更新服务器会话。

### 关注页显示空响应

账号核验、关注列表和关注作品分别读取。列表优先使用服务器核实的当前账号标识。HTTP 200 空响应表示接口没有返回有效内容，不能据此判断账号没有关注、签名是否有效或是否需要验证。可展开「查看请求详情」核对状态，无需反复验证或清空授权。

只有关注列表第一页收到 HTTP 200 空响应时，服务器才会尝试从 TikTok 官网关注页读取同一账号可见的已关注名单。若有结果，页面会明确标注为部分账号，最多展示 50 个。无法核对身份、未显示关注名单或会话变化时不会使用页面内容。已明确要求验证、登录或限流时不会再尝试读取名单。

服务端会将已授权账号的 TikTok 网页存储（localStorage、IndexedDB）加密保存到数据卷中的 `TikTok/browser.web.sealed`。它与现有授权分开存储，重启后仅为匹配的登录会话恢复。退出或更换账号会清理旧网页状态。验证画面、操作坐标和临时会话标识不写入该文件。

服务器用 `panda.key` 派生独立密钥，加密保存 TikTok 会话。首次升级会迁移原有会话，旧程序无法读取新格式。请将密钥和数据卷分开备份。若密钥错误或新旧会话冲突，先检查密钥和挂载，勿直接删除文件或生成新密钥。客户端在服务器未声明支持加密保存时会停止授权。
