#!/bin/bash
set -euo pipefail

export -n MYGO_UPDATER_PRIVATE_KEY
repo=${MYDOUYIN_REPO:-$(cd "$(dirname "$0")/.." && pwd)}
build_root="$repo/build.noindex"
keep_releases=${KEEP_RELEASES:-1}
default_key_file="$HOME/Library/Application Support/mygo/update-keys/MyDouyin/mygo-update.key"
key_file_env=${MYGO_UPDATER_KEY_FILE:-}
env_private_key=${MYGO_UPDATER_PRIVATE_KEY:-}
# Never keep MYGO_UPDATER_PRIVATE_KEY in the exported environment: non-signing
# child processes (such as --with-android-tv) must never inherit the secret.
unset MYGO_UPDATER_PRIVATE_KEY

platforms=${PLATFORMS:-darwin/arm64,darwin/amd64,windows/amd64,windows/arm64,linux/amd64}
skip_installer=0
prune_only=0
print_output_dir=0
with_android_tv=0
mygo_args=()

die() { printf 'build-release: %s\n' "$*" >&2; exit 1; }

usage() {
  cat <<'EOF'
Usage: scripts/build-release.sh [options] [mygo build flags...]

GitHub Actions only (except --prune-only).
Builds MyDouyin from a committed Git snapshot in a temporary directory (always
deleted on exit) and prunes old build.noindex/release-* directories so disk
usage stays bounded. Windows targets include NSIS installers and install.ps1.
For cross-compilation, install NSIS first (brew install makensis or apt install nsis).

Updater key precedence:
  1. MYGO_UPDATER_PRIVATE_KEY env (validated against seed & mygo.json publicKey)
  2. MYGO_UPDATER_KEY_FILE env (both .key and sibling .pub must exist and match)
  3. Default path ($HOME/Library/Application Support/mygo/update-keys/MyDouyin/mygo-update.{key,pub})
  4. Unsigned build when neither default .key nor .pub exists

Options:
  --platform, -platform <list>  Target platforms (default: darwin/arm64,darwin/amd64,windows/amd64,windows/arm64,linux/amd64)
  --keep <N>                    Number of release-* dirs to keep (default: 1;
                                0 allowed only with --prune-only)
  --with-android-tv             Build signed Android TV APKs in parallel into <output>/android-tv
  -skip-installer               Archive-only build, not publishable
  --print-output-dir            Print only the completed directory on stdout (logs on stderr)
  --prune-only                  Only prune build.noindex/release-* without building
  -h, --help                    Show this help
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    -h|--help)
      usage; exit 0 ;;
    --print-output-dir)
      print_output_dir=1 ;;
    --prune-only)
      prune_only=1 ;;
    --with-android-tv)
      with_android_tv=1 ;;
    -skip-installer|--skip-installer|-skip-installer=true|--skip-installer=true)
      skip_installer=1; mygo_args+=("-skip-installer") ;;
    --keep)
      [[ $# -ge 2 ]] || die "missing value for $1"
      keep_releases=$2; shift ;;
    --keep=*)
      keep_releases=${1#*=} ;;
    -platform|--platform)
      [[ $# -ge 2 ]] || die "missing value for $1"
      platforms=$2; shift ;;
    -platform=*|--platform=*)
      platforms=${1#*=} ;;
    -o|-o=*|--o|--o=*|--)
      die "output directory is managed by build-release.sh" ;;
    -sign|--sign)
      [[ $# -ge 2 ]] || die "missing value for $1"
      mygo_args+=("$1" "$2"); shift ;;
    -*)
      mygo_args+=("$1") ;;
    *)
      die "unexpected argument: $1 (pass flags only; source comes from BUILD_REF/HEAD)" ;;
  esac
  shift
done

[[ $keep_releases =~ ^[0-9]+$ ]] || die "--keep must be a non-negative integer: $keep_releases"
if [[ $prune_only -eq 0 && $keep_releases -lt 1 ]]; then
  die "--keep must be >= 1 when building (use --prune-only --keep 0 to clear all releases)"
fi

prune_releases() {
  local keep=$1
  local protect=${2:-}
  [[ -d $build_root ]] || return 0

  local dirs=()
  local d
  while IFS= read -r d; do
    [[ -n $d && -d $d ]] || continue
    [[ -n $protect && $d == "$protect" ]] && continue
    dirs+=("$d")
  done < <(ls -dt "$build_root"/release-* 2>/dev/null || true)

  local remain=$keep
  if [[ -n $protect ]]; then
    remain=$((keep > 0 ? keep - 1 : 0))
  fi

  local idx=0
  for d in ${dirs[@]+"${dirs[@]}"}; do
    # Remove any leftover src/ snapshot inside kept releases from old manual builds.
    if [[ $idx -lt $remain ]]; then
      [[ -d "$d/src" ]] && rm -rf "$d/src"
    else
      rm -rf "$d"
    fi
    idx=$((idx + 1))
  done
}

if [[ $print_output_dir -eq 1 ]]; then
  [[ $prune_only -eq 0 ]] || die "--print-output-dir needs a build"
  exec 3>&1 1>&2
fi

if [[ $prune_only -eq 1 ]]; then
  prune_releases "$keep_releases"
  exit 0
fi

source "$(dirname "${BASH_SOURCE[0]}")/require-release-actions.sh"

# Verify a 64-byte Ed25519 private key by regenerating the full 64-byte key
# from its 32-byte seed (RFC 8032), comparing against optional .pub file and
# snapshot mygo.json updates.publicKey. Never reads key from argv or prints it.
validate_ed25519_key() {
  local mode=$1       # "stdin" or "file"
  local key_path=$2   # empty when mode=stdin
  local pub_path=$3   # optional .pub path
  local cfg_path=$4   # snapshot mygo.json path
  python3 -c '
import base64
import hashlib
import json
import os
import sys

mode, key_path, pub_path, cfg_path = sys.argv[1:5]

P = (1 << 255) - 19
D = (-121665 * pow(121666, P - 2, P)) % P
GY = (4 * pow(5, P - 2, P)) % P
GX = 15112221349535400772501151409588531511454012693041857206046113283949847762202
G = (GX, GY, 1, (GX * GY) % P)
IDENTITY = (0, 1, 1, 0)

def ed_add(p1, p2):
    x1, y1, z1, t1 = p1
    x2, y2, z2, t2 = p2
    a = ((y1 - x1) * (y2 - x2)) % P
    b = ((y1 + x1) * (y2 + x2)) % P
    c = (2 * D * t1 * t2) % P
    d = (2 * z1 * z2) % P
    e = (b - a) % P
    f = (d - c) % P
    g = (d + c) % P
    h = (b + a) % P
    return ((e * f) % P, (g * h) % P, (f * g) % P, (e * h) % P)

def ed_scalar_mult(pt, k):
    res = IDENTITY
    addend = pt
    while k > 0:
        if k & 1:
            res = ed_add(res, addend)
        addend = ed_add(addend, addend)
        k >>= 1
    return res

def pub_from_seed(seed: bytes) -> bytes:
    h = hashlib.sha512(seed).digest()
    scalar = bytearray(h[:32])
    scalar[0] &= 248
    scalar[31] &= 63
    scalar[31] |= 64
    a = int.from_bytes(scalar, "little")
    x, y, z, _ = ed_scalar_mult(G, a)
    inv_z = pow(z, P - 2, P)
    ax = (x * inv_z) % P
    ay = (y * inv_z) % P
    out = bytearray(ay.to_bytes(32, "little"))
    out[31] |= (ax & 1) << 7
    return bytes(out)

def decode_b64(text: str, want_len: int, label: str) -> bytes:
    try:
        raw = base64.b64decode(text.strip(), validate=True)
    except Exception:
        sys.exit(f"build-release: invalid base64 for {label}")
    if len(raw) != want_len:
        sys.exit(f"build-release: invalid {label} length {len(raw)}, want {want_len}")
    return raw

if mode == "stdin":
    raw_priv_text = sys.stdin.read()
else:
    try:
        raw_priv_text = open(key_path, "r", encoding="utf-8").read()
    except OSError as exc:
        sys.exit(f"build-release: cannot read private key file {key_path}: {exc}")

priv = decode_b64(raw_priv_text, 64, "Ed25519 private key")
seed = priv[:32]
derived_pub = pub_from_seed(seed)
if seed + derived_pub != priv:
    sys.exit("build-release: Ed25519 private key 64-byte payload does not match regenerated key from 32-byte seed")

if pub_path:
    try:
        pub_text = open(pub_path, "r", encoding="utf-8").read()
    except OSError as exc:
        sys.exit(f"build-release: cannot read public key file {pub_path}: {exc}")
    file_pub = decode_b64(pub_text, 32, f"Ed25519 public key ({pub_path})")
    if derived_pub != file_pub:
        sys.exit(f"build-release: private key does not match public key in {pub_path}")

if cfg_path and os.path.isfile(cfg_path):
    cfg = json.loads(open(cfg_path, "r", encoding="utf-8").read())
    cfg_pub_text = ((cfg.get("updates") or {}).get("publicKey") or "").strip()
    if cfg_pub_text:
        cfg_pub = decode_b64(cfg_pub_text, 32, f"updates.publicKey in {cfg_path}")
        if derived_pub != cfg_pub:
            sys.exit(f"build-release: updater private key does not match updates.publicKey in {cfg_path}")
' "$mode" "$key_path" "$pub_path" "$cfg_path"
}

pub_path_for_key_file() {
  local kp=$1
  if [[ $kp == *.key ]]; then
    printf '%s.pub\n' "${kp%.key}"
  else
    printf '%s.pub\n' "$kp"
  fi
}

commit=$(git -C "$repo" rev-parse --verify --end-of-options "${BUILD_REF:-HEAD}^{commit}")
short_commit=${commit:0:12}

snapshot=$(mktemp -d "${TMPDIR:-/tmp}/mydouyin-release-source.XXXXXX")
tv_log=""
mkdir -p "$build_root"
output=""
cleanup() {
  rm -rf "$snapshot"
  [[ -n $tv_log ]] && rm -f "$tv_log"
  if [[ -n $output && ! -f "$output/SOURCE_COMMIT" ]]; then
    rm -rf "$output"
  fi
}
trap cleanup EXIT

git -C "$repo" archive "$commit" | tar -xf - -C "$snapshot"

# Resolve updater private key into a local non-exported variable only.
# Precedence: MYGO_UPDATER_PRIVATE_KEY > MYGO_UPDATER_KEY_FILE > default path > unsigned.
updater_private_key=""
if [[ -n $env_private_key ]]; then
  validate_ed25519_key "stdin" "" "" "$snapshot/mygo.json" <<<"$env_private_key"
  updater_private_key=$env_private_key
elif [[ -n $key_file_env ]]; then
  pub_file_env=$(pub_path_for_key_file "$key_file_env")
  [[ -e $key_file_env && -e $pub_file_env ]] || die "incomplete updater key pair for MYGO_UPDATER_KEY_FILE (both $key_file_env and $pub_file_env must exist)"
  [[ -r $key_file_env && -r $pub_file_env ]] || die "updater key pair is not readable ($key_file_env / $pub_file_env)"
  validate_ed25519_key "file" "$key_file_env" "$pub_file_env" "$snapshot/mygo.json"
  updater_private_key=$(cat "$key_file_env")
else
  default_pub_file=$(pub_path_for_key_file "$default_key_file")
  if [[ -e $default_key_file && -e $default_pub_file ]]; then
    [[ -r $default_key_file && -r $default_pub_file ]] || die "default updater key pair is not readable ($default_key_file / $default_pub_file)"
    validate_ed25519_key "file" "$default_key_file" "$default_pub_file" "$snapshot/mygo.json"
    updater_private_key=$(cat "$default_key_file")
  elif [[ -e $default_key_file || -e $default_pub_file ]]; then
    die "incomplete default updater key pair: both $default_key_file and $default_pub_file must exist (or remove both for unsigned build)"
  fi
fi

version=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["version"])' "$snapshot/mygo.json")
windows_arches=()
if [[ $skip_installer -eq 0 ]]; then
  for arch in amd64 arm64; do
    case ",$platforms," in
      *,windows/"$arch",*) windows_arches+=("$arch") ;;
    esac
  done
fi
# MyGo downloads NSIS on Windows. On cross-build hosts it otherwise warns
# and silently omits both bootstrap script and installers.
if [[ ${#windows_arches[@]} -gt 0 ]]; then
  case "$(uname -s)" in
    MINGW*|MSYS*|CYGWIN*) ;;
    *)
      if ! command -v makensis >/dev/null && command -v brew >/dev/null; then
        nsis_prefix=$(brew --prefix makensis 2>/dev/null || true)
        if [[ -x "$nsis_prefix/bin/makensis" ]]; then export PATH="$nsis_prefix/bin:$PATH"; fi
      fi
      command -v makensis >/dev/null || die "Windows installers need makensis (brew install makensis / apt install nsis)"
      ;;
  esac
fi
output=$(mktemp -d "$build_root/release-${version}-${short_commit}.XXXXXX")

# MyGo copies platform resources into both the NSIS payload and signed
# update archive. Stage these even for local -skip-installer builds.
case ",$platforms," in
  *,windows/*)
    (cd "$snapshot" && GOWORK=off go run scripts/verify-release.go -prepare-libmpv -platforms "$platforms")
    ;;
esac

run_desktop_build() {
  if [[ -n $updater_private_key ]]; then
    (
      cd "$snapshot"
      MYGO_UPDATER_PRIVATE_KEY="$updater_private_key" \
        go tool mygo build -platform "$platforms" ${mygo_args[@]+"${mygo_args[@]}"} -o "$output"
    )
  else
    (
      cd "$snapshot"
      go tool mygo build -platform "$platforms" ${mygo_args[@]+"${mygo_args[@]}"} -o "$output"
    )
  fi
}

printf 'Building MyDouyin %s (%s) for %s\nOutput: %s\n' "$version" "$short_commit" "$platforms" "$output"
# makensis aborts under the C locale when launched from GUI apps.
export LC_ALL=en_US.UTF-8
if [[ $with_android_tv -eq 1 ]]; then
  tv_log=$(mktemp "${TMPDIR:-/tmp}/mydouyin-tv-release.XXXXXX")
  "$repo/scripts/build-android-tv.sh" release >"$tv_log" 2>&1 &
  tv_pid=$!
  desk_rc=0
  run_desktop_build || desk_rc=$?
  tv_rc=0
  wait "$tv_pid" || tv_rc=$?
  cat "$tv_log"
  [[ $desk_rc -eq 0 && $tv_rc -eq 0 ]] || exit 1
  "$repo/scripts/build-android-tv.sh" --skip-core --release-dir "$output" release
  # The Android 5.1 package (#144) after it: one Gradle build of the project at a time.
  "$repo/scripts/build-android-tv.sh" --api22 --release-dir "$output" release
else
  run_desktop_build
fi

for arch in ${windows_arches[@]+"${windows_arches[@]}"}; do
  for asset in "mydouyin-setup-$version-$arch.exe" install.ps1; do
    [[ -s "$output/windows-$arch/$asset" ]] || die "missing windows-$arch/$asset after MyGo build"
  done
done
printf '%s\n' "$commit" > "$output/SOURCE_COMMIT"
prune_releases "$keep_releases" "$output"
printf 'Built %s (%s)\nOutput: %s\n' "$version" "$short_commit" "$output"
if [[ $print_output_dir -eq 1 ]]; then
  printf '%s\n' "$output" >&3
fi
