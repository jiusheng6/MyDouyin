#!/bin/bash
set -euo pipefail
unset MYGO_UPDATER_PRIVATE_KEY

repo=${MYDOUYIN_REPO:-$(cd "$(dirname "$0")/.." && pwd)}
build_root="$repo/build.noindex"
bucket=${R2_BUCKET:-}
prefix=${R2_PREFIX:-mydouyin}
public_url=${R2_PUBLIC_URL:-}
gh_repo=${GH_REPO:-jiusheng6/MyDouyin}

release_dir=""
r2_only=0
github_only=0
create_only=0
dry_run=0
site=1
no_prune=0
version_override=""
r2_jobs=${R2_JOBS:-8}
script_dir=$(cd "$(dirname "$0")" && pwd)

die() { printf 'publish-release: %s\n' "$*" >&2; exit 1; }

usage() {
  cat <<'EOF'
Usage: scripts/publish-release.sh [options] [release-dir]

Without a directory, select the only completed build for BUILD_REF (default HEAD).
GitHub uploads require SOURCE_COMMIT. A pre-existing tag must match that commit.
Uploads require GitHub Actions. --dry-run only verifies local artifacts.

Publishes a verified desktop MyDouyin release built by scripts/build-release.sh:
  1. Verifies all required desktop platform manifests (darwin-arm64, darwin-amd64,
     windows-amd64, windows-arm64, linux-amd64), archive sizes, target URLs, and
     Ed25519 signatures over raw 32-byte SHA-256 digests against mygo.json
     updates.publicKey BEFORE any remote write (including --dry-run).
     Checks the Windows installers against SHA256SUMS and extracts their payloads
     with 7zz or 7z to compare them to the signed Windows archives.
  2. By default (when R2_PUBLIC_URL is unset), publishes only to GitHub Releases
     (jiusheng6/MyDouyin) as v<version>.
  3. When R2_PUBLIC_URL and R2_BUCKET are explicitly configured (and --github-only
     is not passed), also uploads artifacts to Cloudflare R2 via wrangler and
     deploys docs/ only when PAGES_PROJECT is configured.

Options:
  --version <ver>   Override release version (must match mygo.json and manifests)
  --r2-only         Upload to Cloudflare R2 only (requires R2_PUBLIC_URL and R2_BUCKET)
  --github-only     Upload to GitHub Releases only (skip Cloudflare R2)
  --create-only     Refuse to overwrite an existing GitHub Release
  --jobs <N>        Max concurrent R2 uploads per phase (default: R2_JOBS or 8)
  --dry-run         Verify release and print planned uploads without mutating remotes
  --no-site         Skip deploying the site to Cloudflare Pages
  --no-prune        Skip pruning older release versions in R2 after upload
  -h, --help        Show this help
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    -h|--help) usage; exit 0 ;;
    --r2-only) r2_only=1 ;;
    --github-only) github_only=1 ;;
    --create-only) create_only=1 ;;
    --dry-run) dry_run=1 ;;
    --no-site) site=0 ;;
    --no-prune) no_prune=1 ;;
    --version)
      [[ $# -ge 2 ]] || die "missing value for --version"
      version_override=$2; shift ;;
    --version=*)
      version_override=${1#*=} ;;
    --jobs)
      [[ $# -ge 2 ]] || die "missing value for --jobs"
      r2_jobs=$2; shift ;;
    --jobs=*)
      r2_jobs=${1#*=} ;;
    -*)
      die "unknown option: $1" ;;
    *)
      [[ -z $release_dir ]] || die "unexpected extra argument: $1"
      release_dir=$1 ;;
  esac
  shift
done

if [[ $dry_run -eq 0 ]]; then
  source "$script_dir/require-release-actions.sh"
fi

if [[ $r2_only -eq 1 && $github_only -eq 1 ]]; then
  die "--r2-only and --github-only cannot be used together"
fi
[[ $r2_jobs =~ ^[1-9][0-9]*$ ]] || die "--jobs must be a positive integer: $r2_jobs"

r2_enabled=0
if [[ $r2_only -eq 1 ]]; then
  [[ -n $public_url && -n $bucket ]] || die "--r2-only requires explicit R2_PUBLIC_URL and R2_BUCKET"
  r2_enabled=1
elif [[ $github_only -eq 0 && -n $public_url ]]; then
  [[ -n $bucket ]] || die "R2_BUCKET must be set when R2_PUBLIC_URL is configured"
  r2_enabled=1
fi

if [[ -z $release_dir ]]; then
  expected=$(git -C "$repo" rev-parse --verify --end-of-options "${BUILD_REF:-HEAD}^{commit}")
  for candidate in "$build_root"/release-*; do
    [[ -f "$candidate/SOURCE_COMMIT" ]] || continue
    [[ $(<"$candidate/SOURCE_COMMIT") == "$expected" ]] || continue
    [[ -z $release_dir ]] || die "multiple builds for $expected; pass the release directory explicitly"
    release_dir=$candidate
  done
  [[ -n $release_dir ]] || die "no completed build for $expected; build it or pass a release directory"
fi
[[ -n $release_dir && -d $release_dir ]] || die "release directory not found (pass a path or run ./scripts/build-release.sh first)"

# Collect publishable files from the release output directory (both root and platform subdirs).
immutable_files=()
mutable_files=()
github_files=() # unversioned build output (MyDouyin.exe): GitHub Release only
all_files=()

collect_file() {
  local f=$1
  local base parent seen
  base=$(basename "$f")
  case "$base" in
    SOURCE_COMMIT|.DS_Store|*.app|*.exe.sig) return 0 ;;
  esac
  # Only windows-amd64 publishes its unversioned bare stage MyDouyin.exe to
  # GitHub Releases. Other Windows arches (e.g. windows-arm64) ship their
  # versioned installer/archive and would collide on the bare basename or
  # serve an ARM64 binary under the legacy x64 MyDouyin.exe name.
  if [[ $base == *.exe && $base != *[0-9].[0-9]* ]]; then
    parent=$(basename "$(dirname "$f")")
    if [[ $parent == windows-* && $parent != windows-amd64 ]]; then
      return 0
    fi
  fi
  # Both darwin-arm64 and darwin-amd64 get the same install.sh, and both
  # windows-amd64 and windows-arm64 get the same install.ps1; R2 and GitHub
  # assets are keyed by name, so publish one and refuse names that differ.
  for seen in ${all_files[@]+"${all_files[@]}"}; do
    [[ $(basename "$seen") == "$base" ]] || continue
    cmp -s "$seen" "$f" || die "$base differs between $seen and $f"
    return 0
  done
  case "$base" in
    update-*.json|companion-latest.json|SHA256SUMS|install.sh|install.ps1|install-companion.sh)
      mutable_files+=("$f")
      all_files+=("$f")
      ;;
    *.dmg|*.exe|*.tar.gz|*.delta|*.zip|*.deb|*.rpm|*.apk)
      # R2 caches these for a year as immutable, which only a name that
      # changes every release can bear. The bare build, as MyDouyin.exe,
      # keeps its name: on R2 it would stay the version first cached, and
      # nothing (updater, install scripts, README) fetches it from there.
      case "$base" in
        *[0-9].[0-9]*) immutable_files+=("$f") ;;
        *) github_files+=("$f") ;;
      esac
      all_files+=("$f")
      ;;
  esac
}

while IFS= read -r -d '' f; do
  collect_file "$f"
done < <(find "$release_dir" -maxdepth 2 -type f -print0 | sort -z)

[[ ${#all_files[@]} -gt 0 ]] || die "no release artifacts found in $release_dir"

detect_version() {
  if [[ -n $version_override ]]; then
    printf '%s\n' "${version_override#v}"
    return
  fi
  local m
  for m in ${mutable_files[@]+"${mutable_files[@]}"}; do
    if [[ $(basename "$m") == update-*.json ]]; then
      python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["version"])' "$m"
      return
    fi
  done
  python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["version"])' "$repo/mygo.json"
}

version=$(detect_version)
[[ -n $version ]] || die "could not determine release version"
tag="v${version}"

# Mandatory pre-flight integrity & Ed25519 signature verification before ANY
# remote write or dry-run upload plan. Refuses missing manifests/platforms,
# version/URL/size mismatches, or invalid Ed25519 signatures.
verify_script="$script_dir/verify-release.go"
[[ -f $verify_script ]] || die "missing verification helper: $verify_script"
verify_args=(
  -config "$repo/mygo.json"
  -dir "$release_dir"
  -version "$version"
  -gh-repo "$gh_repo"
)
if [[ -n $public_url ]]; then
  verify_args+=(-public-url "$public_url")
fi
GOWORK=off go run "$verify_script" "${verify_args[@]}" || die "pre-flight desktop release verification failed; aborting before any remote write"

content_type_for() {
  case "$(basename "$1")" in
    *.json) echo "application/json; charset=utf-8" ;;
    *.sh|*.ps1|SHA256SUMS) echo "text/plain; charset=utf-8" ;;
    *.tar.gz) echo "application/gzip" ;;
    *.dmg) echo "application/x-apple-diskimage" ;;
    *.exe) echo "application/vnd.microsoft.portable-executable" ;;
    *.deb) echo "application/vnd.debian.binary-package" ;;
    *.rpm) echo "application/x-rpm" ;;
    *.apk) echo "application/vnd.android.package-archive" ;;
    *) echo "application/octet-stream" ;;
  esac
}

upload_r2_file() {
  local file=$1
  local cache_control=$2
  local base key ct
  base=$(basename "$file")
  key="${prefix}/${base}"
  ct=$(content_type_for "$file")
  if [[ $dry_run -eq 1 ]]; then
    printf '[dry-run] R2 put %s/%s (%s, %s)\n' "$bucket" "$key" "$ct" "$cache_control"
    return 0
  fi
  printf 'R2 uploading %s -> %s/%s\n' "$base" "$bucket" "$key"
  wrangler r2 object put "${bucket}/${key}" \
    --remote \
    --file "$file" \
    --content-type "$ct" \
    --cache-control "$cache_control" >/dev/null
}

upload_r2_batch() {
  local cache_control=$1
  shift
  [[ $# -gt 0 ]] || return 0
  if [[ $dry_run -eq 1 || $r2_jobs -le 1 ]]; then
    local f
    for f in "$@"; do
      upload_r2_file "$f" "$cache_control"
    done
    return 0
  fi
  local pids=()
  local f pid rc=0
  for f in "$@"; do
    upload_r2_file "$f" "$cache_control" &
    pids+=("$!")
    if [[ ${#pids[@]} -ge $r2_jobs ]]; then
      for pid in "${pids[@]}"; do
        wait "$pid" || rc=1
      done
      pids=()
      [[ $rc -eq 0 ]] || return "$rc"
    fi
  done
  for pid in ${pids[@]+"${pids[@]}"}; do
    wait "$pid" || rc=1
  done
  return "$rc"
}

publish_r2() {
  if [[ $dry_run -eq 0 ]]; then
    command -v wrangler >/dev/null 2>&1 || die "wrangler not found (install via brew install cloudflare-wrangler)"
    if [[ $r2_jobs -gt 1 && -z ${CLOUDFLARE_API_TOKEN:-} ]]; then
      wrangler whoami >/dev/null
    fi
  fi
  upload_r2_batch "public, max-age=31536000, immutable" ${immutable_files[@]+"${immutable_files[@]}"}

  local r2_mutable_files=()
  local merge_tmp=""
  local f
  for f in ${mutable_files[@]+"${mutable_files[@]}"}; do
    if [[ $dry_run -eq 0 && $(basename "$f") == "SHA256SUMS" && -f "$script_dir/merge-sha256sums.py" ]]; then
      merge_tmp=$(mktemp -d "${TMPDIR:-/tmp}/mydouyin-pub-sums.XXXXXX")
      local existing_sums="$merge_tmp/existing.SHA256SUMS"
      local merged_sums="$merge_tmp/SHA256SUMS"
      if [[ -n ${EXISTING_SHA256SUMS_FILE+x} ]]; then
        if [[ -n $EXISTING_SHA256SUMS_FILE && -f $EXISTING_SHA256SUMS_FILE ]]; then
          cp "$EXISTING_SHA256SUMS_FILE" "$existing_sums"
        else
          : >"$existing_sums"
        fi
      else
        if ! curl -fsSL --connect-timeout 5 --max-time 15 "${public_url%/}/SHA256SUMS" -o "$existing_sums" 2>/dev/null; then
          : >"$existing_sums"
        fi
      fi
      if ! python3 "$script_dir/merge-sha256sums.py" --track desktop --existing "$existing_sums" --new "$f" --out "$merged_sums"; then
        rm -rf "$merge_tmp"
        return 1
      fi
      r2_mutable_files+=("$merged_sums")
    else
      r2_mutable_files+=("$f")
    fi
  done

  local mut_rc=0
  upload_r2_batch "no-cache" ${r2_mutable_files[@]+"${r2_mutable_files[@]}"} || mut_rc=$?
  [[ -n $merge_tmp ]] && rm -rf "$merge_tmp"
  [[ $mut_rc -eq 0 ]] || return "$mut_rc"

  if [[ $no_prune -eq 0 && ${R2_PRUNE:-1} != 0 && -f "$script_dir/prune-r2.go" ]]; then
    local has_s3
    has_s3=$(python3 -c 'import json,os,sys; d=json.load(open(sys.argv[1])) if os.path.isfile(sys.argv[1]) else {}; ep=os.environ.get("R2_S3_ENDPOINT") or d.get("updates",{}).get("s3",{}).get("endpoint",""); print("1" if ep else "0")' "$repo/mygo.json")
    if [[ $has_s3 == 1 ]]; then
      if [[ $dry_run -eq 1 ]]; then
        printf '[dry-run] R2 prune desktop release artifacts older than %s in %s/%s\n' "$version" "$bucket" "$prefix"
      else
        GOWORK=off go run "$script_dir/prune-r2.go" -config "$repo/mygo.json" -scope desktop -bucket "$bucket" -prefix "$prefix" -version "$version"
      fi
    fi
  fi
  if [[ $dry_run -eq 0 ]]; then
    printf 'Cloudflare R2 updated: %s/\n' "$public_url"
  fi
}

# Finish the read-only GitHub checks before either destination starts uploading.
github_action=create
preflight_github() {
  [[ -f "$release_dir/SOURCE_COMMIT" ]] || die "missing SOURCE_COMMIT; rebuild with build-release.sh"
  source_commit=$(<"$release_dir/SOURCE_COMMIT")
  [[ $source_commit =~ ^[0-9a-f]{40}$ ]] || die "invalid SOURCE_COMMIT"
  if [[ $dry_run -eq 1 ]]; then return; fi

  command -v gh >/dev/null 2>&1 || die "gh CLI not found"
  local info refs target
  if info=$(gh release view "$tag" -R "$gh_repo" --json tagName 2>&1); then
    [[ $create_only -eq 0 ]] || die "GitHub Release $tag already exists; refusing to overwrite it"
    github_action=upload
  elif [[ $info != "release not found" ]]; then
    die "cannot query GitHub Release $tag: $info"
  fi

  # A tag may already exist without a Release. Resolve annotated tags to
  # commits as well, and distinguish an absent ref from an API failure.
  refs=$(gh api "repos/$gh_repo/git/matching-refs/tags/$tag" --jq '.[].ref') || die "cannot list tags for $tag"
  if grep -Fxq "refs/tags/$tag" <<<"$refs"; then
    target=$(gh api "repos/$gh_repo/commits/refs/tags/$tag" --jq '.sha') || die "cannot resolve $tag"
    [[ $target == "$source_commit" ]] || die "$tag points to $target, build is from $source_commit"
  elif [[ $github_action == upload ]]; then
    die "existing Release $tag has no matching tag"
  else
    target=$(gh api "repos/$gh_repo/commits/$source_commit" --jq '.sha') || die "push $source_commit to $gh_repo first"
    [[ $target == "$source_commit" ]] || die "cannot verify source commit $source_commit"
  fi
}

publish_github() {
  if [[ $dry_run -eq 1 ]]; then
    printf '[dry-run] GitHub Release %s (%s) at %s: %d files\n' "$tag" "$gh_repo" "$source_commit" "${#all_files[@]}"
    return 0
  fi
  if [[ $github_action == upload ]]; then
    printf 'Updating existing GitHub Release %s...\n' "$tag"
    gh release upload "$tag" -R "$gh_repo" --clobber "${all_files[@]}"
  else
    local notes_file
    notes_file=$(mktemp "${TMPDIR:-/tmp}/mydouyin-notes.XXXXXX")
    python3 - "$repo/CHANGELOG.md" "$version" "$public_url" "$gh_repo" "$repo/scripts/libmpv/runtime.json" > "$notes_file" <<'PY'
import re, sys, pathlib, json
changelog = pathlib.Path(sys.argv[1]).read_text() if pathlib.Path(sys.argv[1]).exists() else ""
ver, url, gh_repo = sys.argv[2], sys.argv[3].strip(), sys.argv[4]
releases = f"https://github.com/{gh_repo}/releases"
m = re.search(rf'^##\s+\[?v?{re.escape(ver)}\]?.*?\n(.*?)(?=^##\s+|\Z)', changelog, re.M | re.S)
body = m.group(1).strip() if m else f"MyDouyin v{ver}"
base = f"{releases}/download/v{ver}"
print(f"**海雀 Puffin · 桌面版**　移动端独立发布，可在[发布列表]({releases})中查找 `mobile-latest`。")
print()
print(f"**macOS 安装镜像**　[Apple Silicon]({base}/mydouyin-{ver}-arm64.dmg) · [Intel]({base}/mydouyin-{ver}-amd64.dmg)")
print()
print(f"**Windows 安装包**　[x64]({base}/mydouyin-setup-{ver}-amd64.exe) · [ARM64]({base}/mydouyin-setup-{ver}-arm64.exe) · [SHA256SUMS]({base}/SHA256SUMS)")
print()
player_tag = json.loads(pathlib.Path(sys.argv[5]).read_text())["tag"]
print("应用内更新使用 Ed25519 签名校验。macOS 安装包未经 Apple 公证，Windows 安装器未使用 Authenticode 签名。")
print()
print(f"Windows 安装和更新均包含可替换的 libmpv，含 FFmpeg，组合库采用 LGPLv3。[对应源码与许可](https://github.com/jiusheng6/MyDouyin/releases/tag/{player_tag})")
print()
print(body)
print("\n---\nmacOS 需要 13 Ventura 及以上（Apple Silicon 选 `arm64.dmg`，Intel 选 `amd64.dmg`；macOS 12 Monterey 及更早版本暂不支持）。")
print("macOS 13 Ventura or later is required (Apple Silicon: `arm64.dmg`, Intel: `amd64.dmg`; macOS 12 Monterey and earlier are not supported yet).")
if url:
    print(f"\nCloudflare R2 加速源：`{url.rstrip('/')}/`")
PY
    printf 'Creating GitHub Release %s...\n' "$tag"
    local gh_rc=0
    gh release create "$tag" -R "$gh_repo" --target "$source_commit" --title "MyDouyin ${tag}" --notes-file "$notes_file" "${all_files[@]}" || gh_rc=$?
    rm -f "$notes_file"
    [[ $gh_rc -eq 0 ]] || return "$gh_rc"
  fi
}

if [[ $r2_only -eq 0 ]]; then preflight_github; fi

printf 'Publishing MyDouyin %s from %s\n' "$tag" "$release_dir"
printf '  Immutable files: %d\n' "${#immutable_files[@]}"
printf '  Mutable files:   %d\n' "${#mutable_files[@]}"
printf '  GitHub only:     %d\n' "${#github_files[@]}"

if [[ $dry_run -eq 0 && $r2_enabled -eq 1 && $r2_only -eq 0 ]]; then
  publish_r2 &
  r2_pid=$!
  publish_github &
  gh_pid=$!
  pub_rc=0
  wait "$r2_pid" || pub_rc=1
  wait "$gh_pid" || pub_rc=1
  [[ $pub_rc -eq 0 ]] || exit "$pub_rc"
else
  if [[ $r2_enabled -eq 1 ]]; then
    publish_r2
  fi
  if [[ $r2_only -eq 0 ]]; then
    publish_github
  fi
fi

if [[ $site -eq 1 && -n ${PAGES_PROJECT:-} && $r2_enabled -eq 1 && $r2_only -eq 0 && $github_only -eq 0 ]]; then
  if [[ $dry_run -eq 1 ]]; then
    printf '[dry-run] Pages deploy docs/ stamped v%s\n' "$version"
  else
    "$repo/scripts/publish-site.sh" "$version"
  fi
fi

printf 'Done publishing %s\n' "$tag"
