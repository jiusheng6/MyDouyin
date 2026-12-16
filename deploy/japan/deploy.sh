#!/usr/bin/env bash
# Upgrade the existing private deployment. No local Windows profiles are copied.
set -Eeuo pipefail
umask 077
cd -- "$(dirname -- "$0")"
base=$(dirname "$PWD")
name=mydouyin-jp
env_file=$base/web.env
key=$base/panda.key
state=$base/.previous-container
rotate=0
panda=0
offline=0
reuse=0
pull=''
rollback=0
die() { echo "$*" >&2; exit 1; }
for arg in "$@"; do
  case "$arg" in
    --rotate) rotate=1 ;;
    --panda-only) panda=1 ;;
    --offline) offline=1 ;;
    --reuse-runtime) reuse=1 ;;
    --pull|--pull=*)
      [[ -z $pull ]] || die "只能指定一个镜像版本"
      pull=latest
      if [[ $arg == --pull=* ]]; then
        pull=${arg#--pull=}
        [[ $pull =~ ^sha-[0-9a-f]{40}$ || $pull =~ ^sha256:[0-9a-f]{64}$ ]] ||
          die "版本应为 sha- 加完整的 40 位提交号，或 sha256: 加 64 位镜像摘要"
      fi
      ;;
    rollback) rollback=1 ;;
    *) echo "用法: bash deploy.sh [--rotate] [--panda-only] [--pull[=版本]|--offline|--reuse-runtime] 或 bash deploy.sh rollback" >&2; exit 2 ;;
  esac
done
(( reuse + offline + (${#pull} > 0) <= 1 )) || die "只能选择一种镜像来源"
[[ $EUID -eq 0 ]] || die "请在日本主机上以 root 执行"
for bin in docker flock curl; do
  command -v "$bin" >/dev/null || die "缺少命令 $bin，未更改原容器"
done
exec 9>"$base/.deploy.lock"
flock -n 9 || die "已有部署任务正在执行"
old=$(docker inspect -f '{{.Id}}' "$name") || die "未找到原容器 $name，请核对部署目录和容器名"
[[ $(docker port "$old" 8080/tcp) == 127.0.0.1:18080 ]] || die "现有端口不是 127.0.0.1:18080，已停止升级"
volume_of() { docker inspect -f '{{range .Mounts}}{{if eq .Destination "/data"}}{{.Name}}{{end}}{{end}}' "$1"; }
vol=$(volume_of "$old")
[[ $vol == mydouyin-jp-data ]] || die "现有 /data 挂载与预期不符，已保留原容器"
docker volume inspect "$vol" >/dev/null
[[ $(docker inspect -f '{{.State.Running}}' "$old") == true ]] || die "原容器未运行，未更改"
stamp=$(date -u +%Y%m%d-%H%M%S)-$$
prev=$name-previous-$stamp
label=mydouyin.jp.deploy
pending=''
next=''
restore=0
staging=''
original_policy=$(docker inspect -f '{{.HostConfig.RestartPolicy.Name}}' "$old")
[[ $original_policy == always || $original_policy == unless-stopped || $original_policy == no ]] || die "不支持当前容器的重启策略"
cleanup() {
  local rc=$?
  trap - EXIT INT TERM HUP
  set +e
  if [[ -n $staging ]]; then docker rm "$staging" >/dev/null; fi
  if ((restore)); then
    echo "启动检查未通过，正在还原原容器" >&2
    local current
    current=$(docker inspect -f '{{.Id}}' "$name" 2>/dev/null)
    if [[ -n $current && $current != "$old" ]]; then
      if ((rollback)) && [[ $current == "$next" ]]; then
        docker stop -t 10 "$current" >/dev/null
        docker rename "$current" "$saved"
      elif [[ $(docker inspect -f '{{index .Config.Labels "mydouyin.jp.deploy"}}' "$current") == "$stamp" ]]; then
        docker rm -f "$current" >/dev/null
      else
        echo "容器名被其他进程占用，请核查 $prev" >&2
        exit 1
      fi
    fi
    if [[ $(docker inspect -f '{{.Name}}' "$old") == "/$prev" ]]; then docker rename "$old" "$name"; fi
    docker update --restart="$original_policy" "$old" >/dev/null
    docker start "$old" >/dev/null || echo "请手动恢复 $old" >&2
  fi
  if [[ -n $pending ]]; then rm -f -- "$pending"; fi
  exit "$rc"
}
trap cleanup EXIT
trap 'exit 130' INT TERM HUP

pull_server() {
  local repo=ghcr.io/jiusheng6/mydouyin-jp ref revision arch
  ref=$repo:$pull
  if [[ $pull == sha256:* ]]; then ref=$repo@$pull; fi
  docker pull "$ref" || die "无法拉取 $ref，请检查工作流是否成功及 GHCR 读取权限。原站仍在运行"
  # Resolve the mutable tag once. All checks and the final run use this ID.
  image=$(docker image inspect -f '{{.Id}}' "$ref")
  [[ $image =~ ^sha256:[0-9a-f]{64}$ ]] || die "镜像 ID 异常"
  [[ $(docker image inspect -f '{{index .Config.Labels "org.opencontainers.image.source"}}' "$image") == https://github.com/jiusheng6/MyDouyin ]] ||
    die "镜像仓库标签不匹配"
  revision=$(docker image inspect -f '{{index .Config.Labels "org.opencontainers.image.revision"}}' "$image")
  [[ $revision =~ ^[0-9a-f]{40}$ && ( $pull != sha-* || $pull == "sha-$revision" ) ]] || die "镜像提交号不匹配"
  arch=$(docker image inspect -f '{{.Os}}/{{.Architecture}}' "$image")
  [[ $arch == linux/amd64 || $arch == linux/arm64 ]] || die "不支持的镜像架构"
  [[ $(docker image inspect -f '{{.Config.User}}' "$image") == 10001:10001 ]] || die "镜像用户不匹配"
  [[ $(docker image inspect -f '{{json .Config.Entrypoint}}' "$image") == '["/usr/local/bin/mydouyin-web"]' ]] || die "镜像入口不匹配"
  echo "已拉取 $arch 版本，提交 $revision"
  if (( !rotate )) && [[ $(docker inspect -f '{{.Image}}' "$old") == "$image" &&
      $(docker inspect -f '{{index .Config.Labels "mydouyin.jp.panda-only"}}' "$old") == "$panda" ]]; then
    echo "该版本已在运行，跳过重启"
    exit 0
  fi
}

if ((rollback)); then
  [[ $# == 1 && -f $state ]] || die "没有可用的回退记录，或参数冲突"
  read -r saved next < "$state"
  [[ $saved =~ ^mydouyin-jp-previous-[0-9-]+$ && $next =~ ^[a-f0-9]{64}$ ]] || die "回退记录格式不正确"
  [[ $(docker inspect -f '{{.Id}}' "$saved") == "$next" && $(volume_of "$next") == "$vol" ]] || die "回退容器与记录不一致"
  [[ $(docker inspect -f '{{.State.Running}}' "$next") == false ]] || die "回退容器正在运行"
  echo "回退会恢复上一个容器的访问口令，数据卷不会回退。"
else
  if [[ -n $pull ]]; then
    # The only local runtime file in this mode is the sandbox profile.
    if (( !panda )); then
      [[ -f seccomp.json && ! -L seccomp.json ]] || die "缺少原部署目录的 seccomp.json"
      printf '%s  seccomp.json\n' cc3e61cabda6bbc1e53e54d27ba4d55a9d3be829b6dd1a596f4a7b31b1cc7849 | sha256sum --check --strict
    fi
    pull_server
  else
    # Restore only a missing dotfile. Always verify the local build context.
    [[ ! -L .dockerignore ]] || die ".dockerignore 不能是符号链接"
    if [[ ! -e .dockerignore ]]; then
      (set -C; printf '%s\n' '*' '!Dockerfile' '!package.json' '!package-lock.json' '!mydouyin-web-amd64' '!mydouyin-web-arm64' > .dockerignore)
      echo "已补回上传时遗漏的 .dockerignore，正在校验"
    fi
    sha256sum --check --strict SHA256SUMS
  fi
  [[ -f $env_file && ! -L $env_file ]] || die "找不到 $env_file，请上传到原 mydouyin-jp 目录中"
  if ((rotate)); then
    read -r -s -p "新网站口令（至少 16 位，无空白）: " pw; echo
    read -r -s -p "重复新口令: " again; echo
    [[ $pw == "$again" && ${#pw} -ge 16 && $pw != *[[:space:]]* ]] || die "两次输入不一致，或口令不符合要求"
    pending=$(mktemp "$base/.web.env.XXXXXXXX")
    awk '!/^[[:space:]]*MYDOUYIN_WEB_PASSWORD[[:space:]]*(=|$)/' "$env_file" >"$pending"
    printf 'MYDOUYIN_WEB_PASSWORD=%s\n' "$pw" >>"$pending"
    unset pw again
  fi
  use_env=${pending:-$env_file}
  grep -qE '^MYDOUYIN_WEB_PASSWORD=[^[:space:]]{16,}' "$use_env" || die "请用 --rotate 设置新访问口令"
  [[ ! -L $key ]] || die "密钥路径异常"
  if [[ ! -e $key ]]; then
    if docker inspect -f '{{range .Mounts}}{{println .Destination}}{{end}}' "$old" | grep -qx /run/secrets/panda.key; then
      die "原站使用的密钥不存在，请先恢复 panda.key，不能用新密钥替换"
    fi
    (set -o noclobber; openssl rand -hex 32 > "$key")
  fi
  [[ -f $key && $(wc -c < "$key") -le 65 ]] && grep -qEx '[a-fA-F0-9]{64}' "$key" || die "密钥格式异常，请恢复原来的 panda.key"
  chown 10001:10001 "$key"
  chmod 400 "$key"
  chmod 600 "$env_file"
  if ((reuse)); then
    # Never snapshot the running container. Its environment contains secrets.
    # Use a new, stopped container from the original image with no user mounts.
    runtime=$(docker inspect -f '{{.Image}}' "$old")
    arch=$(docker image inspect -f '{{.Architecture}}' "$runtime")
    [[ $arch == amd64 || $arch == arm64 ]] || die "原镜像架构不支持"
    [[ $(docker image inspect -f '{{.Config.User}}' "$runtime") == 10001:10001 ]] || die "原镜像用户不匹配，请使用完整构建"
    [[ $(docker image inspect -f '{{json .Config.Entrypoint}}' "$runtime") == '["/usr/local/bin/mydouyin-web"]' ]] || die "原镜像入口不匹配"
    [[ -f mydouyin-web-$arch && ! -L mydouyin-web-$arch ]] || die "二进制文件异常"
    staging=$(docker create --pull=never --network none "$runtime")
    chmod 755 "mydouyin-web-$arch"
    docker cp "mydouyin-web-$arch" "$staging:/usr/local/bin/mydouyin-web"
    image=$(docker commit "$staging" "mydouyin-jp-local:$stamp")
    docker rm "$staging" >/dev/null
    staging=''
    echo "已复用本机 Node 和 Chromium，正在验证新镜像"
  elif ((offline)); then
    # Use exactly the local image for this deployment, without pulling a
    # similarly named image. Check the binary before touching the old site.
    digest=$(sha256sum SHA256SUMS)
    tag=mydouyin-jp-local:offline-${digest:0:16}
    image=$(docker image inspect --format '{{.Id}}' "$tag") || die "未找到本次部署的离线镜像，请先传输 $tag"
  fi
  if ((offline || reuse)); then
    arch=$(docker image inspect --format '{{.Architecture}}' "$image")
    [[ $arch == amd64 || $arch == arm64 ]] || die "不支持的镜像架构"
    actual=$(docker run --rm --pull=never --network none --cap-drop ALL --entrypoint /usr/bin/sha256sum "$image" /usr/local/bin/mydouyin-web)
    expected=$(sha256sum "mydouyin-web-$arch")
    [[ ${actual%% *} == "${expected%% *}" ]] || die "镜像与本次部署文件不匹配，原站未更改"
  elif [[ -z $pull ]]; then
    image=mydouyin-jp-local:$stamp
    DOCKER_BUILDKIT=1 docker build -t "$image" . || die "镜像构建失败，原站仍在运行。若无法访问 Docker Hub，可从 Windows 传输离线镜像。"
  fi
  flags=(--init --security-opt no-new-privileges:true --cap-drop ALL --shm-size 256m)
  chrome=/usr/bin/chromium
  if ((panda)); then
    chrome=''
  else
    flags+=(--security-opt "seccomp=$PWD/seccomp.json" --cap-add SYS_CHROOT)
    docker run --rm "${flags[@]}" --network none --tmpfs /data:uid=10001,gid=10001 "$image" --check-browser ||
      die "浏览器沙箱检查失败，原站仍运行。可用 --panda-only 单独启动 PandaLive"
  fi
  docker run --rm --network none --entrypoint /bin/sh --mount "type=bind,src=$key,dst=/run/secrets/panda.key,readonly" "$image" -c 'test -r /run/secrets/panda.key' ||
    die "无法读取独立密钥，原站未更改"
fi

# Use the existing volume only after stopping its sole writer.
[[ $(docker inspect -f '{{.Id}}' "$name") == "$old" ]] || die "容器已变更，取消升级"
restore=1
if [[ $original_policy == always ]]; then docker update --restart=unless-stopped "$old" >/dev/null; fi
docker stop -t 20 "$old" >/dev/null
docker rename "$old" "$prev"
if ((rollback)); then
  docker rename "$next" "$name"
  docker start "$next" >/dev/null
else
  docker run -d --name "$name" --label "$label=$stamp" --label "mydouyin.jp.panda-only=$panda" --restart unless-stopped \
    "${flags[@]}" --env-file "$use_env" \
    -e MYDOUYIN_WEB_ADDR=0.0.0.0:8080 -e MYDOUYIN_DATA_DIR=/data \
    -e MYDOUYIN_WEB_CHROMIUM="$chrome" -e MYDOUYIN_PROXY= \
    -e MYDOUYIN_PANDA_KEY_FILE=/run/secrets/panda.key \
    -p 127.0.0.1:18080:8080 --mount "type=volume,src=$vol,dst=/data" \
    --mount "type=bind,src=$key,dst=/run/secrets/panda.key,readonly" "$image" >/dev/null
fi
ok=0
for ((attempt=0; attempt<30; attempt++)); do
  if curl --noproxy '*' -fsS --max-time 2 http://127.0.0.1:18080/healthz >/dev/null 2>&1 &&
     [[ $(curl --noproxy '*' -s --max-time 2 -o /dev/null -w '%{http_code}' http://127.0.0.1:18080/api/v1/modes) == 401 ]]; then
    ok=1; break
  fi
  sleep 1
done
((ok)) || die "健康检查或登录保护检查失败"
printf '%s %s\n' "$prev" "$old" > "$state.new"
mv -f "$state.new" "$state"
if [[ -n $pending ]]; then mv -f "$pending" "$env_file"; pending=''; fi
restore=0
echo "站点已就绪，健康检查与未登录拦截均通过。旧容器 $prev 已停止并保留。"
echo "请用 HTTPS 打开原站，在聚合直播里选择 PandaLive"
if ((rollback)); then echo "已恢复旧容器口令，web.env 仍保留最近设置的口令。"; fi
