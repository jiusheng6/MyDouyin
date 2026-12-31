#!/bin/bash
set -euo pipefail

script_dir=$(cd "$(dirname "$0")" && pwd)
build_script="$script_dir/build-release.sh"
publish_script="$script_dir/publish-release.sh"
mobile_script="$script_dir/release-mobile.sh"
companion_script="$script_dir/publish-companion-linux.sh"

# Preserve Go build/module caches before isolating HOME.
export GOMODCACHE="${GOMODCACHE:-$(go env GOMODCACHE)}"
export GOCACHE="${GOCACHE:-$(go env GOCACHE)}"
export GOPATH="${GOPATH:-$(go env GOPATH)}"
REAL_CURL=$(command -v curl)

# Clear all external release/cloud/signing env vars so host state can never
# leak into or interfere with these tests.
unset BUILD_REF R2_S3_ENDPOINT R2_BUCKET R2_PREFIX R2_PUBLIC_URL GH_REPO GH_TOKEN GITHUB_TOKEN \
      GITHUB_ACTIONS GITHUB_REPOSITORY BUILD_ANDROID_TV_SCRIPT BUILD_IOS_IPA_SCRIPT \
      CLOUDFLARE_API_TOKEN AWS_ACCESS_KEY_ID AWS_SECRET_ACCESS_KEY \
      AWS_SESSION_TOKEN MYGO_UPDATER_PRIVATE_KEY MYGO_UPDATER_KEY_FILE \
      HG_CONFIG_PRIVATE_KEY EXISTING_MOBILE_MANIFEST_FILE EXISTING_SHA256SUMS_FILE

tmp=$(mktemp -d "${TMPDIR:-/tmp}/mydouyin-test-build-release.XXXXXX")
server_pid=""
cleanup() {
  if [[ -n $server_pid ]]; then
    kill "$server_pid" >/dev/null 2>&1 || true
    wait "$server_pid" >/dev/null 2>&1 || true
  fi
  rm -rf "$tmp"
}
trap cleanup EXIT

export HOME="$tmp/home"
mkdir -p "$HOME"

# A local invocation must stop before building, looking up a tag or uploading.
(
  export MYDOUYIN_REPO="$tmp/empty" CI=true
  mkdir -p "$MYDOUYIN_REPO" "$tmp/deny-bin"
  for tool in git go gh wrangler; do
    printf '%s\n' '#!/bin/bash' 'echo "$0" >>"$HOME/unexpected-command"; exit 99' >"$tmp/deny-bin/$tool"
    chmod +x "$tmp/deny-bin/$tool"
  done
  export PATH="$tmp/deny-bin:$PATH"
  expect_blocked() {
    if "$@" >"$tmp/blocked.log" 2>&1 ||
        ! grep -Fq 'GitHub Actions' "$tmp/blocked.log" || [[ -e $HOME/unexpected-command ]]; then
      echo "release guard failed: $*" >&2
      cat "$tmp/blocked.log" >&2
      exit 1
    fi
  }
  expect_blocked "$build_script"
  expect_blocked "$script_dir/release-desktop.sh" --release-dir "$tmp/empty"
  expect_blocked "$publish_script" --github-only --create-only
  expect_blocked "$publish_script" --r2-only
  expect_blocked "$mobile_script" --only android
  expect_blocked "$mobile_script" --no-upload
  expect_blocked "$mobile_script" --dry-run
  expect_blocked "$script_dir/build-android-tv.sh" release
  expect_blocked "$script_dir/build-ios-ipa.sh"
  expect_blocked "$companion_script"
  expect_blocked "$companion_script" --dry-run
  expect_blocked "$script_dir/publish-tvbox-engine.sh" --upload-only "$tmp/empty"
  expect_blocked "$script_dir/publish-tvbox-engine.sh" --no-upload
  GITHUB_ACTIONS=false GITHUB_REPOSITORY=jiusheng6/MyDouyin expect_blocked "$publish_script"
  GITHUB_ACTIONS=true GITHUB_REPOSITORY=other/fork expect_blocked "$mobile_script"
  GITHUB_ACTIONS=true GITHUB_REPOSITORY=jiusheng6/MyDouyin GH_REPO=other/fork expect_blocked "$publish_script"
  if command -v pwsh >/dev/null; then
    expect_blocked pwsh -NoProfile -NonInteractive -File "$script_dir/build-windows.ps1" -Arch all
  fi
)

# Build a small local Go helper for Ed25519 key generation, signed desktop
# release fixture generation, and a 127.0.0.1 loopback HTTP server.
cat >"$tmp/fixture_helper.go" <<'GO'
//go:build ignore

package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"debug/pe"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: fixture_helper <keygen|corrupt-key|make-desktop|serve-mobile>")
		os.Exit(2)
	}
	switch os.Args[1] {
	case "keygen":
		cmdKeygen(os.Args[2:])
	case "corrupt-key":
		cmdCorruptKey(os.Args[2:])
	case "make-desktop":
		cmdMakeDesktop(os.Args[2:])
	case "serve-mobile":
		cmdServeMobile(os.Args[2:])
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n", os.Args[1])
		os.Exit(2)
	}
}

func cmdKeygen(args []string) {
	fs := flag.NewFlagSet("keygen", flag.ExitOnError)
	outPrefix := fs.String("out", "", "output prefix (.key and .pub)")
	_ = fs.Parse(args)
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		panic(err)
	}
	if err := os.MkdirAll(filepath.Dir(*outPrefix), 0o700); err != nil {
		panic(err)
	}
	if err := os.WriteFile(*outPrefix+".key", []byte(base64.StdEncoding.EncodeToString(priv)+"\n"), 0o600); err != nil {
		panic(err)
	}
	if err := os.WriteFile(*outPrefix+".pub", []byte(base64.StdEncoding.EncodeToString(pub)+"\n"), 0o644); err != nil {
		panic(err)
	}
}

func cmdCorruptKey(args []string) {
	fs := flag.NewFlagSet("corrupt-key", flag.ExitOnError)
	inKey := fs.String("in", "", "valid .key path")
	outKey := fs.String("out", "", "corrupted .key path")
	_ = fs.Parse(args)
	raw, err := os.ReadFile(*inKey)
	if err != nil {
		panic(err)
	}
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil || len(b) != ed25519.PrivateKeySize {
		panic("bad key")
	}
	// Flip a byte in the embedded public half while keeping the 32-byte seed intact.
	b[40] ^= 0xff
	if err := os.WriteFile(*outKey, []byte(base64.StdEncoding.EncodeToString(b)+"\n"), 0o600); err != nil {
		panic(err)
	}
}

// Real NSIS containers and small PE headers let the release verifier exercise
// unpacking, architecture checks and byte comparisons on non-Windows hosts.
func windowsFixture(dir, version, arch string, sums *strings.Builder) []byte {
	work, err := os.MkdirTemp("", "mydouyin-nsis-")
	if err != nil { panic(err) }
	defer os.RemoveAll(work)
	exe := make([]byte, 128)
	copy(exe, "MZ")
	binary.LittleEndian.PutUint32(exe[60:], 64)
	copy(exe[64:], "PE\x00\x00")
	machine := map[string]uint16{"amd64": pe.IMAGE_FILE_MACHINE_AMD64, "arm64": pe.IMAGE_FILE_MACHINE_ARM64}[arch]
	binary.LittleEndian.PutUint16(exe[68:], machine)
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	dll := bytes.Clone(exe)
	binary.LittleEndian.PutUint16(dll[86:], pe.IMAGE_FILE_DLL)
	if err := os.Mkdir(filepath.Join(work, "libmpv"),0755);err!=nil{panic(err)}
	for name, data := range map[string][]byte{"MyDouyin.exe": exe, ".mygo-files": []byte("MyDouyin.exe\nlibmpv\n"),
		"libmpv/libmpv-2.dll":dll, "libmpv/LICENSES.txt":[]byte("fixture notices\n")} {
		if err := os.WriteFile(filepath.Join(work, name), data, 0644); err != nil { panic(err) }
		if err := tw.WriteHeader(&tar.Header{Name:name, Size:int64(len(data)), Mode:0644}); err != nil { panic(err) }
		if _, err := tw.Write(data); err != nil { panic(err) }
	}
	if err := tw.Close(); err != nil { panic(err) }
	if err := gz.Close(); err != nil { panic(err) }
	script := "OutFile setup.exe\nRequestExecutionLevel user\nSection\nFile MyDouyin.exe\nFile .mygo-files\nSetOutPath $INSTDIR\\libmpv\nFile libmpv\\*.*\nSectionEnd\n"
	if err := os.WriteFile(filepath.Join(work,"test.nsi"), []byte(script), 0644); err != nil { panic(err) }
	cmd := exec.Command("makensis", "-V2", "test.nsi")
	cmd.Dir = work
	if out, err := cmd.CombinedOutput(); err != nil { panic(fmt.Sprintf("makensis: %v %s",err,out)) }
	setup, err := os.ReadFile(filepath.Join(work, "setup.exe"))
	if err != nil { panic(err) }
	base := fmt.Sprintf("mydouyin-setup-%s-%s.exe",version,arch)
	if err := os.WriteFile(filepath.Join(dir,base),setup,0644); err != nil { panic(err) }
	fmt.Fprintf(sums,"%x  %s\n",sha256.Sum256(setup),base)
	return buf.Bytes()
}

func cmdMakeDesktop(args []string) {
	fs := flag.NewFlagSet("make-desktop", flag.ExitOnError)
	dir := fs.String("dir", "", "release output directory")
	keyFile := fs.String("key", "", "private key file")
	version := fs.String("version", "0.2.99", "release version")
	ghRepo := fs.String("gh-repo", "jiusheng6/MyDouyin", "GitHub repo")
	publicURL := fs.String("public-url", "", "optional R2 public base URL")
	withDelta := fs.Bool("with-delta", false, "include a signed delta for darwin-arm64")
	nested := fs.Bool("nested", false, "stage artifacts in platform subdirs")
	_ = fs.Parse(args)

	rawKey, err := os.ReadFile(*keyFile)
	if err != nil {
		panic(err)
	}
	privBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(rawKey)))
	if err != nil || len(privBytes) != ed25519.PrivateKeySize {
		panic("invalid private key")
	}
	priv := ed25519.PrivateKey(privBytes)

	platforms := []string{"darwin-arm64", "darwin-amd64", "windows-amd64", "windows-arm64", "linux-amd64"}
	var sums strings.Builder
	for _, plat := range platforms {
		targetDir := *dir
		if *nested {
			targetDir = filepath.Join(*dir, plat)
		}
		if err := os.MkdirAll(targetDir, 0o755); err != nil {
			panic(err)
		}
		if *nested && !strings.HasPrefix(plat, "darwin-") {
			// The loose build inventory differs by platform and is never uploaded.
			inventory := "mydouyin\nmydouyin.desktop\n"
			if strings.HasPrefix(plat, "windows-") { inventory = "MyDouyin.exe\nlibmpv\n" }
			if err := os.WriteFile(filepath.Join(targetDir, ".mygo-files"), []byte(inventory), 0644); err != nil { panic(err) }
		}
		archiveName := fmt.Sprintf("mydouyin-%s-%s.tar.gz", *version, plat)
		archiveBytes := []byte(fmt.Sprintf("mock-archive-%s-%s\n", *version, plat))
		if arch, ok := strings.CutPrefix(plat, "windows-"); ok {
			archiveBytes = windowsFixture(targetDir, *version, arch, &sums)
			ps1 := []byte("installer-ps1-v1\n")
			if err := os.WriteFile(filepath.Join(targetDir,"install.ps1"),ps1,0644); err != nil { panic(err) }
			if arch == "amd64" { fmt.Fprintf(&sums,"%x  install.ps1\n",sha256.Sum256(ps1)) }
		}
		archivePath := filepath.Join(targetDir, archiveName)
		if err := os.WriteFile(archivePath, archiveBytes, 0o644); err != nil {
			panic(err)
		}
		sum := sha256.Sum256(archiveBytes)
		sig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, sum[:]))
		fmt.Fprintf(&sums, "%x  %s\n", sum, archiveName)

		assetURL := func(name string) string {
			if *publicURL != "" {
				return strings.TrimRight(*publicURL, "/") + "/" + name
			}
			return fmt.Sprintf("https://github.com/%s/releases/download/v%s/%s", *ghRepo, *version, name)
		}

		manifest := map[string]any{
			"version":   *version,
			"url":       assetURL(archiveName),
			"size":      len(archiveBytes),
			"signature": sig,
		}
		if *withDelta && plat == "darwin-arm64" {
			deltaName := fmt.Sprintf("mydouyin-0.2.98-to-%s-%s.delta", *version, plat)
			deltaBytes := []byte("mock-delta-payload\n")
			if err := os.WriteFile(filepath.Join(targetDir, deltaName), deltaBytes, 0o644); err != nil {
				panic(err)
			}
			dSum := sha256.Sum256(deltaBytes)
			dSig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, dSum[:]))
			manifest["deltas"] = []map[string]any{{
				"from":      "0.2.98",
				"url":       assetURL(deltaName),
				"size":      len(deltaBytes),
				"signature": dSig,
			}}
		}
		rawManifest, err := json.MarshalIndent(manifest, "", "  ")
		if err != nil {
			panic(err)
		}
		if err := os.WriteFile(filepath.Join(targetDir, "update-"+plat+".json"), append(rawManifest, '\n'), 0o644); err != nil {
			panic(err)
		}
	}
	if err := os.WriteFile(filepath.Join(*dir, "SHA256SUMS"), []byte(sums.String()), 0o644); err != nil {
		panic(err)
	}
}

func cmdServeMobile(args []string) {
	fs := flag.NewFlagSet("serve-mobile", flag.ExitOnError)
	addrFile := fs.String("addr-file", "", "file to write http://127.0.0.1:<port>")
	okFile := fs.String("ok-file", "", "path to valid mobile-latest.json")
	_ = fs.Parse(args)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/ok/mobile-latest.json", func(w http.ResponseWriter, r *http.Request) {
		b, err := os.ReadFile(*okFile)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(b)
	})
	mux.HandleFunc("/bad-json/mobile-latest.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("{corrupt-json"))
	})
	mux.HandleFunc("/ios-only/mobile-latest.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"version":"0.4.0","assets":{"mydouyin-ios-0.4.0-unsigned.ipa":{"sha256":"` + strings.Repeat("a", 64) + `"}}}`))
	})
	mux.HandleFunc("/android-only/mobile-latest.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"version":"0.4.0","assets":{"mydouyin-tv-0.4.0-arm64-v8a.apk":{"sha256":"` + strings.Repeat("b", 64) + `"}}}`))
	})
	mux.HandleFunc("/slow/mobile-latest.json", func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(10 * time.Second):
		case <-r.Context().Done():
		}
	})
	mux.HandleFunc("/404/mobile-latest.json", func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	})
	mux.HandleFunc("/500/mobile-latest.json", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "upstream error", http.StatusInternalServerError)
	})

	if err := os.WriteFile(*addrFile, []byte("http://"+ln.Addr().String()+"\n"), 0o644); err != nil {
		panic(err)
	}
	_ = http.Serve(ln, mux)
}
GO
GOWORK=off go build -o "$tmp/fixture-helper" "$tmp/fixture_helper.go"

"$tmp/fixture-helper" keygen -out "$tmp/keys/keyA"
"$tmp/fixture-helper" keygen -out "$tmp/keys/keyB"
"$tmp/fixture-helper" corrupt-key -in "$tmp/keys/keyA.key" -out "$tmp/keys/keyA-corrupt.key"
pubA=$(tr -d '[:space:]' < "$tmp/keys/keyA.pub")
privA=$(tr -d '[:space:]' < "$tmp/keys/keyA.key")
privB=$(tr -d '[:space:]' < "$tmp/keys/keyB.key")

repo="$tmp/repo"
mkdir -p "$repo/scripts"
git -C "$repo" init -q
git -C "$repo" config user.name test
git -C "$repo" config user.email test@example.com
cat >"$repo/mygo.json" <<EOF
{
  "name": "MyDouyin",
  "identifier": "dev.margbug.mydouyin",
  "version": "0.2.99",
  "out": "build.noindex",
  "updates": {
    "publicKey": "${pubA}",
    "github": "jiusheng6/MyDouyin",
    "deltas": 1
  }
}
EOF
cat >"$repo/scripts/build-android-tv.sh" <<'EOF'
#!/bin/bash
set -euo pipefail
if [[ -n ${MOCK_TV_ENV_LOG:-} ]]; then
  if [[ -n ${MYGO_UPDATER_PRIVATE_KEY+x} ]]; then
    printf 'LEAKED\n' >>"$MOCK_TV_ENV_LOG"
  else
    printf 'CLEAN\n' >>"$MOCK_TV_ENV_LOG"
  fi
fi
EOF
chmod +x "$repo/scripts/build-android-tv.sh"
mkdir -p "$repo/scripts/libmpv"
cp "$script_dir/verify-release.go" "$repo/scripts/"
export PUFFIN_LIBMPV_CACHE="$tmp/offline-mpv"
mkdir "$PUFFIN_LIBMPV_CACHE"
python3 - "$repo/scripts/libmpv/runtime.json" "$PUFFIN_LIBMPV_CACHE" <<'PY'
import hashlib,json,pathlib,struct,sys
cache=pathlib.Path(sys.argv[2])
def put(name,data):
    (cache/name).write_bytes(data)
    return hashlib.sha256(data).hexdigest()
lock={"tag":"libmpv-test","notices":put("libmpv-LICENSES.txt",b"fixture notices\n"),"dll":{}}
for arch, machine in (("amd64",0x8664),("arm64",0xaa64)):
    b=bytearray(128)
    b[:2]=b'MZ'
    struct.pack_into('<I4sH',b,60,64,b'PE\0\0',machine)
    struct.pack_into('<H',b,86,0x2000)
    lock["dll"][arch]=put("libmpv-2-"+arch+".dll",b)
pathlib.Path(sys.argv[1]).write_text(json.dumps(lock))
PY
git -C "$repo" add mygo.json scripts
git -C "$repo" commit -qm "init"
export MOCK_DESKTOP_SHA=$(git -C "$repo" rev-parse HEAD)

build_fake_bin="$tmp/build-bin"
export REAL_RELEASE_GO="$(command -v go)"
mkdir -p "$build_fake_bin"
cat >"$build_fake_bin/go" <<'EOF'
#!/bin/bash
set -euo pipefail
if [[ $1 == run && $2 == scripts/verify-release.go ]]; then
  [[ -z ${MYGO_UPDATER_PRIVATE_KEY:-} ]] || exit 90
  exec "$REAL_RELEASE_GO" "$@"
fi
out=""
platform=""
prev=""
for arg in "$@"; do
  if [[ $prev == "-o" ]]; then
    out=$arg
  elif [[ $prev == "-platform" ]]; then
    platform=$arg
  fi
  prev=$arg
done
if [[ -n ${MOCK_GO_LOG:-} ]]; then
  printf '%s\n' "$platform" >>"$MOCK_GO_LOG"
fi
if [[ -n ${MOCK_GO_KEY_LOG:-} ]]; then
  if [[ -n ${MYGO_UPDATER_PRIVATE_KEY+x} ]]; then
    printf 'SET:%s\n' "$MYGO_UPDATER_PRIVATE_KEY" >>"$MOCK_GO_KEY_LOG"
  else
    printf 'UNSET\n' >>"$MOCK_GO_KEY_LOG"
  fi
fi
if [[ ${MOCK_GO_FAIL:-0} == 1 ]]; then
  mkdir -p "$out/windows-amd64"
  echo partial >"$out/windows-amd64/partial.bin"
  exit 1
fi
# Verify no external FFmpeg binaries are staged for Windows builds.
for arch in amd64 arm64; do
  case ",$platform," in
    *,windows/"$arch",*)
      cmp "resources/windows-$arch/libmpv/libmpv-2.dll" "$PUFFIN_LIBMPV_CACHE/libmpv-2-$arch.dll"
      cmp "resources/windows-$arch/libmpv/LICENSES.txt" "$PUFFIN_LIBMPV_CACHE/libmpv-LICENSES.txt" ;;
  esac
done
[[ ! -e resources/windows-amd64/ffmpeg.exe ]] || { echo "unexpected ffmpeg.exe in snapshot" >&2; exit 2; }
[[ ! -e resources/windows-arm64/ffmpeg.exe ]] || { echo "unexpected arm64 ffmpeg.exe in snapshot" >&2; exit 2; }
mkdir -p "$out/windows-amd64" "$out/windows-arm64" "$out/darwin-arm64"
printf 'ok-amd64\n' >"$out/windows-amd64/MyDouyin.exe"
printf 'ok-arm64\n' >"$out/windows-arm64/MyDouyin.exe"
for arch in amd64 arm64; do
  [[ ${MOCK_MISSING_SETUP:-} == "$arch" ]] && continue
  printf 'setup\n' >"$out/windows-$arch/mydouyin-setup-0.2.99-$arch.exe"
  printf 'bootstrap\n' >"$out/windows-$arch/install.ps1"
done
printf 'ok\n' >"$out/darwin-arm64/MyDouyin.app"
EOF
chmod +x "$build_fake_bin/go"

# Seed 3 old releases (one with a leftover src/ dir) plus an unrelated darwin-arm64 dir.
mkdir -p "$repo/build.noindex/darwin-arm64" \
         "$repo/build.noindex/release-0.2.20/src" \
         "$repo/build.noindex/release-0.2.21/src" \
         "$repo/build.noindex/release-0.2.22/src"
touch -t 202611240100 "$repo/build.noindex/release-0.2.20"
touch -t 202611240200 "$repo/build.noindex/release-0.2.21"
touch -t 202611240300 "$repo/build.noindex/release-0.2.22"

# 1. --prune-only --keep 2 keeps 0.2.21 and 0.2.22, removes 0.2.20, strips leftover src/, leaves darwin-arm64.
MYDOUYIN_REPO="$repo" "$build_script" --prune-only --keep 2
[[ ! -d "$repo/build.noindex/release-0.2.20" ]] || { echo "0.2.20 should be pruned" >&2; exit 1; }
[[ -d "$repo/build.noindex/release-0.2.21" && ! -d "$repo/build.noindex/release-0.2.21/src" ]] || { echo "0.2.21 kept without src" >&2; exit 1; }
[[ -d "$repo/build.noindex/release-0.2.22" && ! -d "$repo/build.noindex/release-0.2.22/src" ]] || { echo "0.2.22 kept without src" >&2; exit 1; }
[[ -d "$repo/build.noindex/darwin-arm64" ]] || { echo "darwin-arm64 must stay" >&2; exit 1; }

# 2. Failed build cleans up its partial output dir and leaves existing releases intact.
# All release paths below use fixtures and mock upload clients.
export GITHUB_ACTIONS=true GITHUB_REPOSITORY=jiusheng6/MyDouyin
if PATH="$build_fake_bin:$PATH" MYDOUYIN_REPO="$repo" MOCK_GO_FAIL=1 \
    "$build_script" >/dev/null 2>&1; then
  echo "expected failed build to exit non-zero" >&2
  exit 1
fi
count_after_fail=$(ls -d "$repo"/build.noindex/release-* | wc -l | tr -d ' ')
[[ $count_after_fail == "2" ]] || { echo "expected 2 releases after failed build, got $count_after_fail" >&2; exit 1; }

# 3. Successful unsigned build (neither default .key nor .pub exists) includes windows/arm64,
#    prunes down to default KEEP_RELEASES=1, leaves no src/, and passes UNSET key to go.
if PATH="$build_fake_bin:$PATH" MYDOUYIN_REPO="$repo" MOCK_MISSING_SETUP=arm64 "$build_script" >/dev/null 2>&1; then
  echo "expected missing Windows ARM64 installer to abort the build" >&2
  exit 1
fi
for file in libmpv-2-amd64.dll libmpv-2-arm64.dll libmpv-LICENSES.txt; do
  cp "$PUFFIN_LIBMPV_CACHE/$file" "$tmp/clean"
  printf x >>"$PUFFIN_LIBMPV_CACHE/$file"
  if PATH="$build_fake_bin:$PATH" MYDOUYIN_REPO="$repo" "$build_script" >"$tmp/reject.log" 2>&1 ||
      ! grep -q "SHA-256 mismatch for $file" "$tmp/reject.log"; then
    cat "$tmp/reject.log" >&2
    echo "expected staging to reject tampered $file" >&2
    exit 1
  fi
  cp "$tmp/clean" "$PUFFIN_LIBMPV_CACHE/$file"
done
go_log="$tmp/go-platforms.log"
go_key_log="$tmp/go-key.log"
: >"$go_log"
: >"$go_key_log"
reported_dir=$(PATH="$build_fake_bin:$PATH" MYDOUYIN_REPO="$repo" MOCK_GO_LOG="$go_log" MOCK_GO_KEY_LOG="$go_key_log" \
  "$build_script" --print-output-dir 2>"$tmp/build.log")
grep -q "windows/arm64" "$go_log" || { echo "default platforms must include windows/arm64, got: $(cat "$go_log")" >&2; exit 1; }
grep -q "windows/amd64" "$go_log" || { echo "default platforms must include windows/amd64, got: $(cat "$go_log")" >&2; exit 1; }
[[ $(cat "$go_key_log") == "UNSET" ]] || { echo "unsigned build should not set MYGO_UPDATER_PRIVATE_KEY, got: $(cat "$go_key_log")" >&2; exit 1; }
releases=("$repo"/build.noindex/release-*)
[[ ${#releases[@]} == 1 ]] || { echo "expected 1 release after build, got ${#releases[@]}" >&2; exit 1; }
[[ $reported_dir == "${releases[0]}" ]] || { echo "unexpected build path: $reported_dir" >&2; exit 1; }
[[ -f "${releases[0]}/SOURCE_COMMIT" ]] || { echo "missing SOURCE_COMMIT" >&2; exit 1; }
[[ ! -d "${releases[0]}/src" ]] || { echo "release must not contain src/" >&2; exit 1; }
[[ -d "$repo/build.noindex/darwin-arm64" ]] || { echo "darwin-arm64 must stay" >&2; exit 1; }

# 4. --prune-only --keep 0 clears all release-* dirs; empty prune succeeds cleanly.
MYDOUYIN_REPO="$repo" "$build_script" --prune-only --keep 0
shopt -s nullglob
remaining=("$repo"/build.noindex/release-*)
[[ ${#remaining[@]} == 0 ]] || { echo "expected 0 releases after --keep 0" >&2; exit 1; }
MYDOUYIN_REPO="$repo" "$build_script" --prune-only

# 5. build-release.sh updater key precedence, half-pair / mismatch rejection,
#    and non-signing child process isolation (--with-android-tv).
default_key_dir="$HOME/Library/Application Support/mygo/update-keys/MyDouyin"
mkdir -p "$default_key_dir"

# 5a. Half-pair: only default .key exists (no .pub) -> must fail.
cp "$tmp/keys/keyA.key" "$default_key_dir/mygo-update.key"
if PATH="$build_fake_bin:$PATH" MYDOUYIN_REPO="$repo" "$build_script" >/dev/null 2>&1; then
  echo "expected half-pair (.key without .pub) to fail" >&2
  exit 1
fi

# 5b. Half-pair: only default .pub exists (no .key) -> must fail.
rm -f "$default_key_dir/mygo-update.key"
cp "$tmp/keys/keyA.pub" "$default_key_dir/mygo-update.pub"
if PATH="$build_fake_bin:$PATH" MYDOUYIN_REPO="$repo" "$build_script" >/dev/null 2>&1; then
  echo "expected half-pair (.pub without .key) to fail" >&2
  exit 1
fi

# 5c. Mismatched .key / .pub -> must fail.
cp "$tmp/keys/keyA.key" "$default_key_dir/mygo-update.key"
cp "$tmp/keys/keyB.pub" "$default_key_dir/mygo-update.pub"
if PATH="$build_fake_bin:$PATH" MYDOUYIN_REPO="$repo" "$build_script" >/dev/null 2>&1; then
  echo "expected mismatched .key/.pub pair to fail" >&2
  exit 1
fi

# 5d. Corrupted 64-byte .key (public half disagrees with 32-byte seed) -> must fail.
cp "$tmp/keys/keyA-corrupt.key" "$default_key_dir/mygo-update.key"
cp "$tmp/keys/keyA.pub" "$default_key_dir/mygo-update.pub"
if PATH="$build_fake_bin:$PATH" MYDOUYIN_REPO="$repo" "$build_script" >/dev/null 2>&1; then
  echo "expected corrupted 64-byte key to fail seed check" >&2
  exit 1
fi

# 5e. Valid Key B pair disagrees with mygo.json updates.publicKey (Key A) -> must fail.
cp "$tmp/keys/keyB.key" "$default_key_dir/mygo-update.key"
cp "$tmp/keys/keyB.pub" "$default_key_dir/mygo-update.pub"
if PATH="$build_fake_bin:$PATH" MYDOUYIN_REPO="$repo" "$build_script" >/dev/null 2>&1; then
  echo "expected key pair mismatching mygo.json publicKey to fail" >&2
  exit 1
fi

# 5f. Priority: MYGO_UPDATER_KEY_FILE (Key A) overrides invalid/mismatched default path (Key B).
: >"$go_key_log"
PATH="$build_fake_bin:$PATH" MYDOUYIN_REPO="$repo" \
  MYGO_UPDATER_KEY_FILE="$tmp/keys/keyA.key" MOCK_GO_KEY_LOG="$go_key_log" \
  "$build_script" >/dev/null
[[ $(cat "$go_key_log") == "SET:$privA" ]] || { echo "MYGO_UPDATER_KEY_FILE failed to override default path" >&2; exit 1; }

# 5g. MYGO_UPDATER_KEY_FILE half-pair (missing sibling .pub) -> must fail.
mkdir -p "$tmp/keys-half"
cp "$tmp/keys/keyA.key" "$tmp/keys-half/only.key"
if PATH="$build_fake_bin:$PATH" MYDOUYIN_REPO="$repo" \
    MYGO_UPDATER_KEY_FILE="$tmp/keys-half/only.key" "$build_script" >/dev/null 2>&1; then
  echo "expected MYGO_UPDATER_KEY_FILE missing sibling .pub to fail" >&2
  exit 1
fi

# 5h. Priority: MYGO_UPDATER_PRIVATE_KEY (Key A) overrides broken MYGO_UPDATER_KEY_FILE and default path.
: >"$go_key_log"
tv_env_log="$tmp/tv-env.log"
: >"$tv_env_log"
out_5h=$(PATH="$build_fake_bin:$PATH" MYDOUYIN_REPO="$repo" \
  MYGO_UPDATER_PRIVATE_KEY="$privA" \
  MYGO_UPDATER_KEY_FILE="$tmp/keys-half/only.key" \
  MOCK_GO_KEY_LOG="$go_key_log" MOCK_TV_ENV_LOG="$tv_env_log" \
  "$build_script" --with-android-tv 2>&1)
[[ $(cat "$go_key_log") == "SET:$privA" ]] || { echo "MYGO_UPDATER_PRIVATE_KEY did not reach mygo build" >&2; exit 1; }
[[ $(grep -c '^CLEAN$' "$tv_env_log") -eq 3 ]] || { echo "build-android-tv.sh should run 3 times with CLEAN env, got: $(cat "$tv_env_log")" >&2; exit 1; }
if grep -q 'LEAKED' "$tv_env_log"; then
  echo "MYGO_UPDATER_PRIVATE_KEY leaked into build-android-tv.sh" >&2
  exit 1
fi
if [[ $out_5h == *"$privA"* ]]; then
  echo "build-release.sh output leaked private key" >&2
  exit 1
fi

# 5i. Default path (Key A) with --with-android-tv: mygo build gets key, Android TV subprocess stays CLEAN.
cp "$tmp/keys/keyA.key" "$default_key_dir/mygo-update.key"
cp "$tmp/keys/keyA.pub" "$default_key_dir/mygo-update.pub"
: >"$go_key_log"
: >"$tv_env_log"
PATH="$build_fake_bin:$PATH" MYDOUYIN_REPO="$repo" \
  MOCK_GO_KEY_LOG="$go_key_log" MOCK_TV_ENV_LOG="$tv_env_log" \
  "$build_script" --with-android-tv >/dev/null
[[ $(cat "$go_key_log") == "SET:$privA" ]] || { echo "default key pair did not reach mygo build" >&2; exit 1; }
[[ $(grep -c '^CLEAN$' "$tv_env_log") -eq 3 ]] || { echo "default key leaked to build-android-tv.sh: $(cat "$tv_env_log")" >&2; exit 1; }

# Clean default key dir so subsequent tests stay isolated.
rm -rf "$default_key_dir"

# Separate fake bin for publish scripts (NO fake `go`, so real `go run scripts/verify-release.go` runs!).
pub_fake_bin="$tmp/pub-bin"
mkdir -p "$pub_fake_bin"
pub_log="$tmp/publish.log"
cat >"$pub_fake_bin/wrangler" <<'EOF'
#!/bin/bash
set -euo pipefail
[[ $1 == "whoami" ]] && exit 0
sleep 0.05
if [[ ${MOCK_WRANGLER_FAIL:-0} == 1 && "$*" == *"windows-amd64.tar.gz"* ]]; then
  exit 1
fi
key=""
file=""
prev=""
for arg in "$@"; do
  if [[ $prev == "put" ]]; then
    key=$arg
  elif [[ $prev == "--file" ]]; then
    file=$arg
  fi
  prev=$arg
done
if [[ -n ${MOCK_CAPTURE_DIR:-} && -n $file && -f $file ]]; then
  cp "$file" "$MOCK_CAPTURE_DIR/$(basename "$key")"
fi
ts=$(python3 -c 'import time; print(f"{time.time():.6f}")')
printf '%s %s\n' "$ts" "$*" >>"$MOCK_PUB_LOG"
EOF
cat >"$pub_fake_bin/gh" <<'EOF'
#!/bin/bash
set -euo pipefail
if [[ -n ${MYGO_UPDATER_PRIVATE_KEY+x} ]]; then
  echo "signing key leaked to gh" >&2
  exit 90
fi
if [[ $1 == api ]]; then
  case "$2" in
    repos/jiusheng6/MyDouyin/git/matching-refs/tags/v0.2.99)
      echo refs/tags/v0.2.990
      if [[ ${MOCK_TAG_PRESENT:-1} == 1 ]]; then echo refs/tags/v0.2.99; fi ;;
    repos/jiusheng6/MyDouyin/commits/refs/tags/v0.2.99) echo "${MOCK_TAG_SHA:-$MOCK_DESKTOP_SHA}" ;;
    repos/jiusheng6/MyDouyin/commits/"$MOCK_DESKTOP_SHA") echo "$MOCK_DESKTOP_SHA" ;;
    *) echo "unexpected API query: $2" >&2; exit 1 ;;
  esac
  exit 0
fi
if [[ $1 == "release" && $2 == "view" ]]; then
  case "${MOCK_GH_VIEW_MODE:-exists}" in
    exists) exit 0 ;;
    notfound) echo "release not found" >&2; exit 1 ;;
    error) echo "network timeout contacting api.github.com" >&2; exit 1 ;;
    mobile-only-rolling)
      if [[ $3 == "mobile-latest" ]]; then exit 0; fi
      echo "release not found" >&2; exit 1 ;;
  esac
fi
printf 'GH %s\n' "$*" >>"$MOCK_PUB_LOG"
EOF
cat >"$pub_fake_bin/curl" <<EOF
#!/bin/bash
set -euo pipefail
args=()
for a in "\$@"; do
  if [[ \$a == "https://github.com/jiusheng6/MyDouyin/releases/download/mobile-latest/mobile-latest.json" && -n \${MOCK_CURL_MOBILE_MANIFEST_URL:-} ]]; then
    args+=("\$MOCK_CURL_MOBILE_MANIFEST_URL")
  elif [[ \$a == "15" && -n \${MOCK_CURL_FAST_TIMEOUT:-} ]]; then
    args+=("\$MOCK_CURL_FAST_TIMEOUT")
  else
    args+=("\$a")
  fi
done
exec "$REAL_CURL" "\${args[@]}"
EOF
chmod +x "$pub_fake_bin/wrangler" "$pub_fake_bin/gh" "$pub_fake_bin/curl"

# 6. Desktop publish pre-flight verification:
#    (a) Valid signed 5-platform release with delta defaults to GitHub-only (jiusheng6/MyDouyin, 0 wrangler calls).
valid_gh_rel="$tmp/release-valid-gh-0.2.99"
"$tmp/fixture-helper" make-desktop -dir "$valid_gh_rel" -key "$tmp/keys/keyA.key" -version 0.2.99 -gh-repo jiusheng6/MyDouyin -with-delta
echo "$MOCK_DESKTOP_SHA" >"$valid_gh_rel/SOURCE_COMMIT"
: >"$pub_log"
PATH="$pub_fake_bin:$PATH" MYDOUYIN_REPO="$repo" MOCK_PUB_LOG="$pub_log" \
  "$publish_script" --no-site "$valid_gh_rel" >/dev/null
python3 - "$pub_log" <<'PY'
import sys
lines = open(sys.argv[1]).read().splitlines()
gh = [l for l in lines if l.startswith("GH ")]
r2 = [l for l in lines if not l.startswith("GH ")]
assert len(r2) == 0, f"expected zero R2 writes when R2_PUBLIC_URL unset, got: {r2}"
assert len(gh) == 1 and "release upload v0.2.99 -R jiusheng6/MyDouyin" in gh[0], gh
assert "mydouyin-0.2.98-to-0.2.99-darwin-arm64.delta" in gh[0], gh[0]
for asset in ("mydouyin-setup-0.2.99-amd64.exe", "mydouyin-setup-0.2.99-arm64.exe", "install.ps1"):
    assert gh[0].count(asset) == 1, gh
PY

# Automation must never clobber a release published by a previous run.
: >"$pub_log"
if PATH="$pub_fake_bin:$PATH" MYDOUYIN_REPO="$repo" MOCK_PUB_LOG="$pub_log" \
    "$publish_script" --github-only --create-only "$valid_gh_rel" >"$tmp/create-only.log" 2>&1; then
  echo "create-only accepted an existing release" >&2; exit 1
fi
grep -Fq "refusing to overwrite" "$tmp/create-only.log"
[[ ! -s $pub_log ]]
PATH="$pub_fake_bin:$PATH" MYDOUYIN_REPO="$repo" MOCK_PUB_LOG="$pub_log" \
  MOCK_GH_VIEW_MODE=notfound MOCK_TAG_PRESENT=0 \
  "$publish_script" --github-only --create-only "$valid_gh_rel" >/dev/null
grep -Fq "release create v0.2.99 -R jiusheng6/MyDouyin --target $MOCK_DESKTOP_SHA" "$pub_log"

# The wrapper must publish what its builder returned, even with a newer
# directory alongside it. Only that build process receives the signing key.
cat >"$repo/scripts/build-release.sh" <<'EOF'
#!/bin/bash
set -euo pipefail
[[ $1 == --print-output-dir && ${MYGO_UPDATER_PRIVATE_KEY:-} == fixture ]]
mkdir -p "$MYDOUYIN_REPO/build.noindex/release-later"
printf '%s\n' "$MOCK_BUILD_OUTPUT"
EOF
chmod +x "$repo/scripts/build-release.sh"
: >"$pub_log"
PATH="$pub_fake_bin:$PATH" MYDOUYIN_REPO="$repo" MOCK_PUB_LOG="$pub_log" \
  MOCK_BUILD_OUTPUT="$valid_gh_rel" MYGO_UPDATER_PRIVATE_KEY=fixture \
  MOCK_GH_VIEW_MODE=notfound MOCK_TAG_PRESENT=0 \
  "$script_dir/release-desktop.sh" --github-only >/dev/null
grep -Fq "release create v0.2.99 -R jiusheng6/MyDouyin --target $MOCK_DESKTOP_SHA" "$pub_log"

# An implicit build directory must be unambiguous. Explicit dry runs
# validate the artifacts without querying the remote.
for name in first second; do
  cp -R "$valid_gh_rel" "$repo/build.noindex/release-$name"
done
: >"$pub_log"
if PATH="$pub_fake_bin:$PATH" MYDOUYIN_REPO="$repo" MOCK_PUB_LOG="$pub_log" \
    "$script_dir/release-desktop.sh" --skip-build >"$tmp/ambiguous.log" 2>&1; then
  echo "accepted ambiguous build directories" >&2; exit 1
fi
grep -Fq "multiple builds" "$tmp/ambiguous.log"
GITHUB_ACTIONS=false PATH="$pub_fake_bin:$PATH" MYDOUYIN_REPO="$repo" MOCK_PUB_LOG="$pub_log" MOCK_GH_VIEW_MODE=error \
  "$script_dir/release-desktop.sh" --dry-run --release-dir "$valid_gh_rel" >"$tmp/plan.log"
grep -Fq "at $MOCK_DESKTOP_SHA" "$tmp/plan.log"
[[ ! -s $pub_log ]]

#    (b) All invalid desktop release cases MUST exit non-zero with ZERO remote writes (normal AND --dry-run).
assert_publish_rejected() {
  local label=$1
  local rel_dir=$2
  shift 2
  : >"$pub_log"
  if PATH="$pub_fake_bin:$PATH" MYDOUYIN_REPO="$repo" MOCK_PUB_LOG="$pub_log" \
      "$publish_script" --no-site "$@" "$rel_dir" >/dev/null 2>&1; then
    echo "expected publish rejection ($label), but exited 0" >&2
    exit 1
  fi
  if [[ -s $pub_log ]]; then
    echo "rejected publish ($label) performed remote writes: $(cat "$pub_log")" >&2
    exit 1
  fi
  local dry_out=""
  if dry_out=$(PATH="$pub_fake_bin:$PATH" MYDOUYIN_REPO="$repo" MOCK_PUB_LOG="$pub_log" \
      "$publish_script" --dry-run --no-site "$@" "$rel_dir" 2>&1); then
    echo "expected --dry-run rejection ($label), but exited 0" >&2
    exit 1
  fi
  if [[ $dry_out == *"[dry-run] GitHub Release"* || $dry_out == *"[dry-run] R2 put"* ]]; then
    echo "rejected --dry-run ($label) printed upload plan: $dry_out" >&2
    exit 1
  fi
}

bad_source="$tmp/release-bad-source"
cp -R "$valid_gh_rel" "$bad_source"
echo main >"$bad_source/SOURCE_COMMIT"
assert_publish_rejected "invalid SOURCE_COMMIT" "$bad_source"
rm "$bad_source/SOURCE_COMMIT"
assert_publish_rejected "missing SOURCE_COMMIT" "$bad_source"

# 6b-1: Unsigned bare .exe only (no update-*.json manifests).
bare_exe_rel="$tmp/release-bare-exe"
mkdir -p "$bare_exe_rel/windows-amd64"
printf 'unsigned-exe\n' >"$bare_exe_rel/windows-amd64/MyDouyin.exe"
assert_publish_rejected "no manifests (unsigned .exe only)" "$bare_exe_rel"

# 6b-2: Missing required platform (linux-amd64 removed).
missing_plat_rel="$tmp/release-missing-linux"
cp -R "$valid_gh_rel" "$missing_plat_rel"
rm -f "$missing_plat_rel/update-linux-amd64.json" "$missing_plat_rel/mydouyin-0.2.99-linux-amd64.tar.gz"
assert_publish_rejected "missing linux-amd64 platform" "$missing_plat_rel"

# 6b-3: Wrong version in manifest.
wrong_ver_rel="$tmp/release-wrong-ver"
cp -R "$valid_gh_rel" "$wrong_ver_rel"
python3 - "$wrong_ver_rel/update-darwin-arm64.json" <<'PY'
import json, pathlib, sys
p = pathlib.Path(sys.argv[1])
d = json.loads(p.read_text())
d["version"] = "0.2.98"
p.write_text(json.dumps(d))
PY
assert_publish_rejected "manifest version mismatch" "$wrong_ver_rel"

# 6b-4: Wrong repo URL (margbug01/MyDouyin instead of jiusheng6/MyDouyin).
wrong_url_rel="$tmp/release-wrong-url"
cp -R "$valid_gh_rel" "$wrong_url_rel"
python3 - "$wrong_url_rel/update-windows-amd64.json" <<'PY'
import json, pathlib, sys
p = pathlib.Path(sys.argv[1])
d = json.loads(p.read_text())
d["url"] = d["url"].replace("jiusheng6/MyDouyin", "margbug01/MyDouyin")
p.write_text(json.dumps(d))
PY
assert_publish_rejected "wrong target repo URL" "$wrong_url_rel"

# 6b-5: Tampered archive bytes (Ed25519 signature invalid).
bad_sig_rel="$tmp/release-bad-sig"
cp -R "$valid_gh_rel" "$bad_sig_rel"
python3 - "$bad_sig_rel/mydouyin-0.2.99-windows-amd64.tar.gz" <<'PY'
import pathlib, sys
p = pathlib.Path(sys.argv[1])
b = bytearray(p.read_bytes())
b[0] ^= 0x01
p.write_bytes(bytes(b))
PY
assert_publish_rejected "tampered archive signature mismatch" "$bad_sig_rel"

# 6b-6: Tampered delta bytes (delta Ed25519 signature invalid).
bad_delta_rel="$tmp/release-bad-delta"
cp -R "$valid_gh_rel" "$bad_delta_rel"
python3 - "$bad_delta_rel/mydouyin-0.2.98-to-0.2.99-darwin-arm64.delta" <<'PY'
import pathlib, sys
p = pathlib.Path(sys.argv[1])
b = bytearray(p.read_bytes())
b[0] ^= 0x01
p.write_bytes(bytes(b))
PY
assert_publish_rejected "tampered delta signature mismatch" "$bad_delta_rel"

# 6b-7: Wrong key signed manifests (signed with Key B while mygo.json has Key A).
wrong_key_rel="$tmp/release-wrong-key"
"$tmp/fixture-helper" make-desktop -dir "$wrong_key_rel" -key "$tmp/keys/keyB.key" -version 0.2.99 -gh-repo jiusheng6/MyDouyin
assert_publish_rejected "signed with wrong key" "$wrong_key_rel"

# 6c: Missing, altered or mislabeled Windows assets must fail before any write.
for name in mydouyin-setup-0.2.99-amd64.exe mydouyin-setup-0.2.99-arm64.exe install.ps1 SHA256SUMS; do
  missing="$tmp/missing-$name"
  cp -R "$valid_gh_rel" "$missing"
  rm -f "$missing/$name"
  assert_publish_rejected "missing $name" "$missing"
done
wrong_installer="$tmp/wrong-installer"
cp -R "$valid_gh_rel" "$wrong_installer"
cp "$wrong_installer/mydouyin-setup-0.2.99-amd64.exe" "$wrong_installer/mydouyin-setup-0.2.99-arm64.exe"
assert_publish_rejected "altered installer" "$wrong_installer"
python3 - "$wrong_installer" <<'PY'
import hashlib, pathlib, sys
root = pathlib.Path(sys.argv[1])
sums = root / "SHA256SUMS"
name = "mydouyin-setup-0.2.99-arm64.exe"
digest = hashlib.sha256((root / name).read_bytes()).hexdigest()
sums.write_text("".join((digest + "  " + name + "\n") if line.endswith(name + "\n") else line
                        for line in sums.read_text().splitlines(keepends=True)))
PY
assert_publish_rejected "x64 payload in ARM64 installer with matching checksum" "$wrong_installer"

# 7. Explicit R2 + GitHub publish: immutable-before-mutable ordering, dual Windows arches,
#    shared install.ps1 dedup/mismatch, and SHA256SUMS merge preserving mobile entries.
r2_pub_rel="$tmp/release-r2-dual-0.2.99"
"$tmp/fixture-helper" make-desktop -dir "$r2_pub_rel" -key "$tmp/keys/keyA.key" -version 0.2.99 \
  -gh-repo jiusheng6/MyDouyin -public-url "http://127.0.0.1:18999/mydouyin" -nested
printf 'pe-amd64-bytes\n' >"$r2_pub_rel/windows-amd64/MyDouyin.exe"
printf 'pe-arm64-bytes-different\n' >"$r2_pub_rel/windows-arm64/MyDouyin.exe"

echo "$MOCK_DESKTOP_SHA" >"$r2_pub_rel/SOURCE_COMMIT"
# A GitHub outage or mismatched tag must stop both targets before any writes.
for mode in error exists notfound; do
  : >"$pub_log"
  if PATH="$pub_fake_bin:$PATH" MYDOUYIN_REPO="$repo" MOCK_PUB_LOG="$pub_log" \
      R2_BUCKET=test-bucket R2_PUBLIC_URL="http://127.0.0.1:18999/mydouyin" \
      MOCK_GH_VIEW_MODE="$mode" MOCK_TAG_SHA=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa \
      "$publish_script" --no-site --no-prune "$r2_pub_rel" >"$tmp/preflight.log" 2>&1; then
    echo "unexpected publish after failed GitHub preflight ($mode)" >&2; exit 1
  fi
  if [[ $mode == error ]]; then
    grep -q 'network timeout' "$tmp/preflight.log"
  else
    grep -q 'v0.2.99 points to' "$tmp/preflight.log"
  fi
  [[ ! -s $pub_log ]] || { echo "wrote before GitHub preflight" >&2; exit 1; }
done

# 7a: Failed immutable R2 upload aborts before any no-cache mutable upload.
: >"$pub_log"
if PATH="$pub_fake_bin:$PATH" MYDOUYIN_REPO="$repo" MOCK_PUB_LOG="$pub_log" \
    R2_BUCKET=test-bucket R2_PUBLIC_URL="http://127.0.0.1:18999/mydouyin" \
    MOCK_WRANGLER_FAIL=1 \
    "$publish_script" --no-site --no-prune --jobs 4 "$r2_pub_rel" >/dev/null 2>&1; then
  echo "expected failed R2 upload to exit non-zero" >&2
  exit 1
fi
if grep -q "no-cache" "$pub_log"; then
  echo "mutable manifests must not upload when an immutable upload fails" >&2
  exit 1
fi

# 7b: Full R2 + GitHub dual publish with EXISTING_SHA256SUMS_FILE preserving mobile lines.
existing_r2_sums="$tmp/existing-r2-sha256sums"
cat >"$existing_r2_sums" <<'EOF'
1111111111111111111111111111111111111111111111111111111111111111  install.sh
2222222222222222222222222222222222222222222222222222222222222222  mydouyin-0.2.98-darwin-arm64.tar.gz
5555555555555555555555555555555555555555555555555555555555555555  mydouyin-tv-0.4.0-arm64-v8a.apk
6666666666666666666666666666666666666666666666666666666666666666  mydouyin-tv-api22-0.4.0-universal.apk
7777777777777777777777777777777777777777777777777777777777777777  mydouyin-ios-0.4.0-unsigned.ipa
EOF
capture_dir="$tmp/r2-capture"
mkdir -p "$capture_dir"
: >"$pub_log"
PATH="$pub_fake_bin:$PATH" MYDOUYIN_REPO="$repo" MOCK_PUB_LOG="$pub_log" \
  MOCK_CAPTURE_DIR="$capture_dir" EXISTING_SHA256SUMS_FILE="$existing_r2_sums" \
  R2_BUCKET=test-bucket R2_PUBLIC_URL="http://127.0.0.1:18999/mydouyin" \
  "$publish_script" --no-site --no-prune --jobs 4 "$r2_pub_rel" >/dev/null

python3 - "$pub_log" "$capture_dir/SHA256SUMS" "$r2_pub_rel/SHA256SUMS" <<'PY'
import sys
lines = open(sys.argv[1]).read().splitlines()
imm = [l for l in lines if "immutable" in l]
mut = [l for l in lines if "no-cache" in l]
gh = [l for l in lines if l.startswith("GH ")]
assert len(imm) == 7, imm
assert len(mut) == 7, mut
assert max(float(l.split()[0]) for l in imm) <= min(float(l.split()[0]) for l in mut)
assert len(gh) == 1 and "windows-amd64/MyDouyin.exe" in gh[0] and "windows-arm64/MyDouyin.exe" not in gh[0], gh
uploaded = open(sys.argv[2], encoding="utf-8").read()
local = open(sys.argv[3], encoding="utf-8").read()
assert "mydouyin-0.2.99-darwin-arm64.tar.gz" in uploaded and "mydouyin-0.2.98-darwin-arm64.tar.gz" not in uploaded
assert "mydouyin-tv-0.4.0-arm64-v8a.apk" in uploaded and "mydouyin-ios-0.4.0-unsigned.ipa" in uploaded
assert "mydouyin-tv-0.4.0-arm64-v8a.apk" not in local
PY

# 7c: Differing shared install.ps1 across Windows arches must fail loudly.
printf 'installer-ps1-different\n' >"$r2_pub_rel/windows-arm64/install.ps1"
if PATH="$pub_fake_bin:$PATH" MYDOUYIN_REPO="$repo" MOCK_PUB_LOG="$pub_log" \
    R2_BUCKET=test-bucket R2_PUBLIC_URL="http://127.0.0.1:18999/mydouyin" \
    "$publish_script" --no-site --no-prune --jobs 4 "$r2_pub_rel" >/dev/null 2>&1; then
  echo "expected mismatched install.ps1 to fail" >&2
  exit 1
fi

# 8. R2 SigV4 pruning across desktop, mobile, companion, tvbox, and plugins scopes.
cat >"$tmp/prune_check.go" <<'GO'
//go:build ignore

package main

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

func main() {
	pruneBin := os.Args[1]
	workDir := os.Args[2]

	var mu sync.Mutex
	store := map[string][]byte{
		"alma-go-0.12.190-darwin-arm64.tar.gz":                []byte("root-almago"),
		"mydouyin/hg-playback.json":                           []byte("{}"),
		"mydouyin/install.sh":                                 []byte("sh"),
		"mydouyin/install.ps1":                                []byte("ps1"),
		"mydouyin/install-companion.sh":                       []byte("comp-sh"),
		"mydouyin/mydouyin-0.3.1-to-0.3.2-darwin-arm64.delta": []byte("old-delta"),
		"mydouyin/mydouyin-0.3.2-darwin-arm64.tar.gz":         []byte("old-tar"),
		"mydouyin/mydouyin-setup-0.3.2-amd64.exe":             []byte("old-setup"),
		"mydouyin/mydouyin_0.3.2_amd64.deb":                   []byte("old-deb"),
		"mydouyin/mydouyin-0.3.2-to-0.3.3-darwin-arm64.delta": []byte("cur-delta"),
		"mydouyin/mydouyin-0.3.3-darwin-arm64.tar.gz":         []byte("cur-tar"),
		"mydouyin/mydouyin-setup-0.3.3-amd64.exe":             []byte("cur-setup"),
		"mydouyin/mydouyin_0.3.3_amd64.deb":                   []byte("cur-deb"),
		"mydouyin/mydouyin-0.3.3-1.x86_64.rpm":                []byte("cur-rpm"),
		"mydouyin/mydouyin-tv-0.3.2-universal.apk":            []byte("old-apk"),
		"mydouyin/mydouyin-tv-api22-0.3.2-arm64-v8a.apk":      []byte("old-apk22"),
		"mydouyin/mydouyin-ios-0.3.2-unsigned.ipa":            []byte("old-ipa"),
		"mydouyin/mydouyin-tv-0.4.0-universal.apk":            []byte("cur-apk"),
		"mydouyin/mydouyin-tv-api22-0.4.0-arm64-v8a.apk":      []byte("cur-apk22"),
		"mydouyin/mydouyin-ios-0.4.0-unsigned.ipa":            []byte("cur-ipa"),
		"mydouyin/update-darwin-arm64.json": []byte(`{
  "version": "0.3.3",
  "url": "https://dl.example.invalid/mydouyin/mydouyin-0.3.3-darwin-arm64.tar.gz",
  "deltas": [{"from": "0.3.2", "url": "https://dl.example.invalid/mydouyin/mydouyin-0.3.2-to-0.3.3-darwin-arm64.delta"}]
}`),
		"mydouyin/SHA256SUMS": []byte(strings.Join([]string{
			strings.Repeat("1", 64) + "  install.sh",
			strings.Repeat("2", 64) + "  mydouyin-0.3.2-darwin-arm64.tar.gz",
			strings.Repeat("3", 64) + "  mydouyin-0.3.3-darwin-arm64.tar.gz",
			strings.Repeat("4", 64) + "  mydouyin-tv-0.3.2-universal.apk",
			strings.Repeat("5", 64) + "  mydouyin-ios-0.3.2-unsigned.ipa",
			strings.Repeat("6", 64) + "  mydouyin-tv-0.4.0-universal.apk",
			strings.Repeat("7", 64) + "  mydouyin-tv-api22-0.4.0-arm64-v8a.apk",
			strings.Repeat("8", 64) + "  mydouyin-ios-0.4.0-unsigned.ipa",
		}, "\n") + "\n"),
		"mydouyin/mydouyin-companion-0.3.2-linux-amd64.tar.gz": []byte("old-comp"),
		"mydouyin/mydouyin-companion-0.3.3-linux-amd64.tar.gz": []byte("cur-comp"),
		"mydouyin/companion-latest.json": []byte(`{
  "version": "0.3.3",
  "packages": {"linux-amd64": {"url": "https://dl.example.invalid/mydouyin/mydouyin-companion-0.3.3-linux-amd64.tar.gz"}}
}`),
		"mydouyin/tvbox-engine-1.3.2-jvm.zip":       []byte("old-tvbox"),
		"mydouyin/tvbox-engine-1.3.2-source.tar.gz": []byte("old-tvbox-src"),
		"mydouyin/tvbox-engine-1.6.1-jvm.zip":       []byte("cur-tvbox"),
		"mydouyin/tvbox-engine-1.6.1-source.tar.gz": []byte("cur-tvbox-src"),
		"mydouyin/tvbox-engine.json": []byte(`{
  "version": "1.6.1",
  "packages": {"jvm": {"url": "https://dl.example.invalid/mydouyin/tvbox-engine-1.6.1-jvm.zip"}}
}`),
		"mydouyin/plugins/dist/radio-0.1.0.mdp":    []byte("old-radio"),
		"mydouyin/plugins/dist/radio-0.1.1.mdp":    []byte("cur-radio"),
		"mydouyin/plugins/dist/dongpian-0.1.3.mdp": []byte("cur-dongpian"),
		"mydouyin/plugins/plugins/radio/icon.png":  []byte("icon"),
		"mydouyin/plugins/index.json": []byte(`{
  "plugins": [
    {"id": "dongpian", "version": "0.1.3", "downloadUrl": "https://dl.example.invalid/mydouyin/plugins/dist/dongpian-0.1.3.mdp"},
    {"id": "radio", "version": "0.1.1", "downloadUrl": "https://dl.example.invalid/mydouyin/plugins/dist/radio-0.1.1.mdp"}
  ]
}`),
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential=test-ak/") {
			http.Error(w, "missing auth", http.StatusForbidden)
			return
		}
		key := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/test-bucket"), "/")
		mu.Lock()
		defer mu.Unlock()
		if key == "" && r.Method == http.MethodGet && r.URL.Query().Get("list-type") == "2" {
			pfx := r.URL.Query().Get("prefix")
			delim := r.URL.Query().Get("delimiter")
			var keys []string
			for k := range store {
				if !strings.HasPrefix(k, pfx) {
					continue
				}
				rest := strings.TrimPrefix(k, pfx)
				if delim == "/" && strings.Contains(rest, "/") {
					continue
				}
				keys = append(keys, k)
			}
			slices.Sort(keys)
			var buf bytes.Buffer
			buf.WriteString(`<?xml version="1.0" encoding="UTF-8"?><ListBucketResult><IsTruncated>false</IsTruncated>`)
			for _, k := range keys {
				var esc bytes.Buffer
				_ = xml.EscapeText(&esc, []byte(k))
				fmt.Fprintf(&buf, "<Contents><Key>%s</Key><Size>%d</Size></Contents>", esc.String(), len(store[k]))
			}
			buf.WriteString(`</ListBucketResult>`)
			_, _ = w.Write(buf.Bytes())
			return
		}
		switch r.Method {
		case http.MethodGet:
			b, ok := store[key]
			if !ok {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write(b)
		case http.MethodDelete:
			delete(store, key)
			w.WriteHeader(http.StatusNoContent)
		case http.MethodPut:
			b, _ := io.ReadAll(r.Body)
			store[key] = b
			w.WriteHeader(http.StatusOK)
		default:
			http.Error(w, "bad method", http.StatusMethodNotAllowed)
		}
	}))
	defer srv.Close()

	cfgPath := filepath.Join(workDir, "prune-mygo.json")
	cfg := fmt.Sprintf(`{"name":"MyDouyin","version":"0.3.3","updates":{"url":"https://dl.example.invalid/mydouyin","deltas":1,"s3":{"bucket":"test-bucket","prefix":"mydouyin","endpoint":%q}}}`, srv.URL)
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o644); err != nil {
		panic(err)
	}

	execPrune := func(args ...string) (string, error) {
		cmd := exec.Command(pruneBin, append([]string{"-config", cfgPath}, args...)...)
		cmd.Env = append(os.Environ(), "AWS_ACCESS_KEY_ID=test-ak", "AWS_SECRET_ACCESS_KEY=test-sk", "ALMAGO_R2_ENV="+filepath.Join(workDir, "no.env"))
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	run := func(args ...string) string {
		out, err := execPrune(args...)
		if err != nil {
			fmt.Fprintf(os.Stderr, "prune %v failed: %v\n%s\n", args, err, out)
			os.Exit(1)
		}
		return out
	}

	if out, err := execPrune("-scope", "mobile"); err == nil {
		fmt.Fprintf(os.Stderr, "expected -scope mobile to fail without mobile-latest.json, got: %s\n", out)
		os.Exit(1)
	}
	before := len(store)
	dryOut := run("-scope", "all", "-dry-run")
	if len(store) != before || !strings.Contains(dryOut, "mobile") || !strings.Contains(dryOut, "skipped") {
		fmt.Fprintf(os.Stderr, "dry-run failed: len %d->%d out:\n%s\n", before, len(store), dryOut)
		os.Exit(1)
	}

	run("-scope", "desktop", "-version", "0.3.3")
	for _, gone := range []string{
		"mydouyin/mydouyin-0.3.1-to-0.3.2-darwin-arm64.delta",
		"mydouyin/mydouyin-0.3.2-darwin-arm64.tar.gz",
		"mydouyin/mydouyin-setup-0.3.2-amd64.exe",
		"mydouyin/mydouyin_0.3.2_amd64.deb",
	} {
		if _, ok := store[gone]; ok {
			fmt.Fprintf(os.Stderr, "[desktop] expected %s to be deleted\n", gone)
			os.Exit(1)
		}
	}
	for _, kept := range []string{
		"mydouyin/mydouyin-0.3.3-darwin-arm64.tar.gz",
		"mydouyin/mydouyin-tv-0.4.0-universal.apk",
		"mydouyin/mydouyin-ios-0.4.0-unsigned.ipa",
	} {
		if _, ok := store[kept]; !ok {
			fmt.Fprintf(os.Stderr, "[desktop] protected key deleted: %s\n", kept)
			os.Exit(1)
		}
	}

	mu.Lock()
	store["mydouyin/mobile-latest.json"] = []byte(`{
  "version": "0.4.0",
  "notes": "Mobile 0.4.0",
  "assets": {
    "mydouyin-tv-0.4.0-universal.apk": {"sha256": "` + strings.Repeat("6", 64) + `"},
    "mydouyin-tv-api22-0.4.0-arm64-v8a.apk": {"sha256": "` + strings.Repeat("7", 64) + `"},
    "mydouyin-ios-0.4.0-unsigned.ipa": {"sha256": "` + strings.Repeat("8", 64) + `"}
  }
}`)
	store["mydouyin/mydouyin-0.3.1-darwin-arm64.tar.gz"] = []byte("decoy-old-desktop")
	store["mydouyin/SHA256SUMS"] = append(store["mydouyin/SHA256SUMS"], []byte(strings.Repeat("9", 64)+"  mydouyin-0.3.1-darwin-arm64.tar.gz\n")...)
	mu.Unlock()

	run("-scope", "mobile", "-version", "0.4.0")
	for _, gone := range []string{
		"mydouyin/mydouyin-tv-0.3.2-universal.apk",
		"mydouyin/mydouyin-tv-api22-0.3.2-arm64-v8a.apk",
		"mydouyin/mydouyin-ios-0.3.2-unsigned.ipa",
	} {
		if _, ok := store[gone]; ok {
			fmt.Fprintf(os.Stderr, "[mobile] expected %s to be deleted\n", gone)
			os.Exit(1)
		}
	}
	run("-scope", "all")
	for _, kept := range []string{
		"alma-go-0.12.190-darwin-arm64.tar.gz",
		"mydouyin/hg-playback.json",
		"mydouyin/mydouyin-0.3.3-darwin-arm64.tar.gz",
		"mydouyin/mydouyin-tv-0.4.0-universal.apk",
		"mydouyin/mydouyin-ios-0.4.0-unsigned.ipa",
		"mydouyin/mydouyin-companion-0.3.3-linux-amd64.tar.gz",
		"mydouyin/tvbox-engine-1.6.1-jvm.zip",
		"mydouyin/plugins/dist/radio-0.1.1.mdp",
	} {
		if _, ok := store[kept]; !ok {
			fmt.Fprintf(os.Stderr, "[all] protected key deleted: %s (have=%v)\n", kept, slices.Sorted(maps.Keys(store)))
			os.Exit(1)
		}
	}
}
GO
prune_bin="$tmp/prune-r2$(go env GOEXE)"
GOWORK=off go build -o "$prune_bin" "$script_dir/prune-r2.go"
GOWORK=off go run "$tmp/prune_check.go" "$prune_bin" "$tmp"

# 9. merge-sha256sums.py cleanly replaces only the target track and preserves the other track.
merge_script="$script_dir/merge-sha256sums.py"
merge_dir="$tmp/merge-test"
mkdir -p "$merge_dir"
cat >"$merge_dir/existing" <<'EOF'
1111111111111111111111111111111111111111111111111111111111111111  install.sh
2222222222222222222222222222222222222222222222222222222222222222  mydouyin-0.3.18-darwin-arm64.tar.gz
5555555555555555555555555555555555555555555555555555555555555555  mydouyin-tv-0.4.0-arm64-v8a.apk
7777777777777777777777777777777777777777777777777777777777777777  mydouyin-ios-0.4.0-unsigned.ipa
EOF
cat >"$merge_dir/new-desktop" <<'EOF'
aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa  mydouyin-0.3.19-darwin-arm64.tar.gz
EOF
python3 "$merge_script" --track desktop --existing "$merge_dir/existing" --new "$merge_dir/new-desktop" --out "$merge_dir/after-desktop"
cat >"$merge_dir/new-mobile" <<'EOF'
cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc  mydouyin-tv-0.4.1-arm64-v8a.apk
dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd  mydouyin-ios-0.4.1-unsigned.ipa
EOF
python3 "$merge_script" --track mobile --existing "$merge_dir/after-desktop" --new "$merge_dir/new-mobile" --out "$merge_dir/after-mobile"
python3 - "$merge_dir/after-desktop" "$merge_dir/after-mobile" <<'PY'
import sys
def parse(path):
    lines = open(path, encoding="utf-8").read().splitlines()
    names = [l.split("  ", 1)[1] for l in lines]
    assert names == sorted(names), names
    return set(names)
assert parse(sys.argv[1]) == {"install.sh", "mydouyin-0.3.19-darwin-arm64.tar.gz", "mydouyin-tv-0.4.0-arm64-v8a.apk", "mydouyin-ios-0.4.0-unsigned.ipa"}
assert parse(sys.argv[2]) == {"install.sh", "mydouyin-0.3.19-darwin-arm64.tar.gz", "mydouyin-tv-0.4.1-arm64-v8a.apk", "mydouyin-ios-0.4.1-unsigned.ipa"}
PY

# 10. Mobile release (release-mobile.sh): default GitHub-only (jiusheng6/MyDouyin, --latest=false),
#     bidirectional --only preservation, and zero overwrite on timeout / bad JSON / missing other OS.
mob_repo="$tmp/mobile-repo"
mkdir -p "$mob_repo/scripts"
cat >"$mob_repo/mygo.json" <<'EOF'
{
  "name": "MyDouyin",
  "version": "0.3.25",
  "updates": {}
}
EOF
printf '0.4.5\n' >"$mob_repo/mobile-version.txt"
cat >"$mob_repo/CHANGELOG.md" <<'EOF'
# Changelog

## [mobile-v0.4.5]
- Decoupled mobile release track
- Added unsigned iOS IPA build
EOF
cat >"$mob_repo/scripts/build-android-tv.sh" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
api22=0; ver=""; rel_dir=""
while [[ $# -gt 0 ]]; do
  case "$1" in
    --api22) api22=1 ;;
    --skip-core) ;;
    --version) ver=$2; shift ;;
    --release-dir) rel_dir=$2; shift ;;
    release|debug) ;;
    *) echo "unexpected mock android arg: $1" >&2; exit 2 ;;
  esac
  shift
done
pfx="mydouyin-tv"
[[ $api22 -eq 1 ]] && pfx="mydouyin-tv-api22"
mkdir -p "$rel_dir/android-tv"
for abi in arm64-v8a armeabi-v7a universal; do
  printf 'mock-%s-%s-%s\n' "$pfx" "$ver" "$abi" >"$rel_dir/android-tv/${pfx}-${ver}-${abi}.apk"
done
EOF
cat >"$mob_repo/scripts/build-ios-ipa.sh" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
ver=""; rel_dir=""
while [[ $# -gt 0 ]]; do
  case "$1" in
    --skip-core) ;;
    --version) ver=$2; shift ;;
    --release-dir) rel_dir=$2; shift ;;
    *) echo "unexpected mock ios arg: $1" >&2; exit 2 ;;
  esac
  shift
done
mkdir -p "$rel_dir/ios"
python3 - "$ver" "$rel_dir/ios/mydouyin-ios-${ver}-unsigned.ipa" <<'PY'
import plistlib, sys, zipfile
with zipfile.ZipFile(sys.argv[2], "w") as z:
    z.writestr("Payload/MyDouyin.app/Info.plist", plistlib.dumps({
        "CFBundleIdentifier": "dev.margbug.mydouyin.ios", "CFBundleShortVersionString": sys.argv[1],
        "CFBundleVersion": "7", "MinimumOSVersion": "16.0", "NSCameraUsageDescription": "scan",
    }, fmt=plistlib.FMT_BINARY))
PY
EOF
chmod +x "$mob_repo/scripts/build-android-tv.sh" "$mob_repo/scripts/build-ios-ipa.sh"

# 10a. Full mobile release without R2_PUBLIC_URL publishes ONLY to GitHub jiusheng6/MyDouyin with --latest=false.
mob_out="$tmp/mob-out"
mob_log="$tmp/mob-pub.log"
: >"$mob_log"
PATH="$pub_fake_bin:$PATH" MYDOUYIN_REPO="$mob_repo" MOCK_PUB_LOG="$mob_log" \
  MOCK_GH_VIEW_MODE=mobile-only-rolling \
  "$mobile_script" --out "$mob_out" --no-prune --jobs 4 >/dev/null

python3 - "$mob_out" "$mob_log" <<'PY'
import json, pathlib, sys
mob_out = pathlib.Path(sys.argv[1])
lines = pathlib.Path(sys.argv[2]).read_text(encoding="utf-8").splitlines()
r2 = [l for l in lines if not l.startswith("GH ")]
gh = [l for l in lines if l.startswith("GH ")]
assert len(r2) == 0, f"expected zero R2 writes when R2_PUBLIC_URL unset, got: {r2}"
m = json.loads((mob_out / "mobile-latest.json").read_text(encoding="utf-8"))
assert m["version"] == "0.4.5" and len(m["assets"]) == 7, m
v_create = [l for l in gh if "release create mobile-v0.4.5" in l]
latest_up = [l for l in gh if "release upload mobile-latest" in l]
latest_ed = [l for l in gh if "release edit mobile-latest" in l]
assert len(v_create) == 1 and "-R jiusheng6/MyDouyin" in v_create[0] and "--latest=false" in v_create[0], gh
assert len(latest_up) == 1 and "--clobber" in latest_up[0], gh
assert len(latest_ed) == 1 and "--latest=false" in latest_ed[0], gh

# The SideStore source is Puffin's own, on its GitHub releases, and says what the IPA says.
assert "sidestore-source.json" in v_create[0] and "sidestore-source.json" in latest_up[0], gh
source = json.loads((mob_out / "sidestore-source.json").read_text(encoding="utf-8"))
base = "https://github.com/jiusheng6/MyDouyin/releases/download/mobile-latest"
assert source["identifier"] == "com.github.jiusheng6.mydouyin.source", source
assert source["sourceURL"] == base + "/sidestore-source.json", source
assert "margbug01" not in json.dumps(source) and "mydouyin.pages.dev" not in json.dumps(source), source
app, = source["apps"]
version, = app["versions"]
ipa = mob_out / "ios" / "mydouyin-ios-0.4.5-unsigned.ipa"
assert app["bundleIdentifier"] == "dev.margbug.mydouyin.ios", app
assert version["version"] == "0.4.5" and version["size"] == ipa.stat().st_size, version
assert version["downloadURL"] == base + "/mydouyin-ios-0.4.5-unsigned.ipa", version
assert (version["buildVersion"], version["minOSVersion"]) == ("7", "16.0"), version
assert app["appPermissions"] == {"entitlements": [], "privacy": {"NSCameraUsageDescription": "scan"}}, app
PY

# Start local 127.0.0.1 loopback server serving valid/bad/slow mobile manifests.
addr_file="$tmp/mobile-srv.addr"
"$tmp/fixture-helper" serve-mobile -addr-file "$addr_file" -ok-file "$mob_out/mobile-latest.json" &
server_pid=$!
for _ in $(seq 1 50); do
  [[ -s $addr_file ]] && break
  sleep 0.05
done
[[ -s $addr_file ]] || { echo "loopback mobile server failed to start" >&2; exit 1; }
mob_srv_url=$(tr -d '[:space:]' < "$addr_file")

# 10b. --only ios against live 127.0.0.1 manifest preserves live Android APKs in mobile-latest.json and SHA256SUMS.
ios_only_out="$tmp/mobile-ios-only"
: >"$mob_log"
PATH="$pub_fake_bin:$PATH" MYDOUYIN_REPO="$mob_repo" MOCK_PUB_LOG="$mob_log" \
  MOCK_GH_VIEW_MODE=mobile-only-rolling \
  MOCK_CURL_MOBILE_MANIFEST_URL="${mob_srv_url}/ok/mobile-latest.json" \
  "$mobile_script" --only ios --version 0.4.6 --out "$ios_only_out" --no-prune >/dev/null
python3 - "$ios_only_out/mobile-latest.json" "$ios_only_out/SHA256SUMS" <<'PY'
import json, pathlib, sys
m = json.loads(pathlib.Path(sys.argv[1]).read_text(encoding="utf-8"))
sums = pathlib.Path(sys.argv[2]).read_text(encoding="utf-8")
assert m["version"] == "0.4.6", m
assert "mydouyin-ios-0.4.6-unsigned.ipa" in m["assets"], m["assets"]
assert "mydouyin-ios-0.4.5-unsigned.ipa" not in m["assets"], m["assets"]
assert "mydouyin-tv-0.4.5-arm64-v8a.apk" in m["assets"], m["assets"]
assert "mydouyin-tv-api22-0.4.5-universal.apk" in m["assets"], m["assets"]
assert "mydouyin-tv-0.4.5-arm64-v8a.apk" in sums and "mydouyin-ios-0.4.6-unsigned.ipa" in sums, sums
source = json.loads((pathlib.Path(sys.argv[1]).parent / "sidestore-source.json").read_text(encoding="utf-8"))
assert source["apps"][0]["versions"][0]["version"] == "0.4.6", source
PY

# 10c. --only android against live 127.0.0.1 manifest preserves live iOS IPA in mobile-latest.json and SHA256SUMS.
android_only_out="$tmp/mobile-android-only"
mkdir -p "$android_only_out"
printf '{"stale":true}\n' >"$android_only_out/sidestore-source.json"
: >"$mob_log"
PATH="$pub_fake_bin:$PATH" MYDOUYIN_REPO="$mob_repo" MOCK_PUB_LOG="$mob_log" \
  MOCK_GH_VIEW_MODE=mobile-only-rolling \
  MOCK_CURL_MOBILE_MANIFEST_URL="${mob_srv_url}/ok/mobile-latest.json" \
  "$mobile_script" --only android --version 0.4.6 --out "$android_only_out" --no-prune >/dev/null
[[ ! -e "$android_only_out/sidestore-source.json" ]] || { echo "android-only release retained stale SideStore source" >&2; exit 1; }
python3 - "$android_only_out/mobile-latest.json" "$android_only_out/SHA256SUMS" <<'PY'
import json, pathlib, sys
m = json.loads(pathlib.Path(sys.argv[1]).read_text(encoding="utf-8"))
sums = pathlib.Path(sys.argv[2]).read_text(encoding="utf-8")
assert m["version"] == "0.4.6", m
assert "mydouyin-tv-0.4.6-arm64-v8a.apk" in m["assets"], m["assets"]
assert "mydouyin-tv-0.4.5-arm64-v8a.apk" not in m["assets"], m["assets"]
assert "mydouyin-ios-0.4.5-unsigned.ipa" in m["assets"], m["assets"]
assert "mydouyin-ios-0.4.5-unsigned.ipa" in sums and "mydouyin-tv-0.4.6-arm64-v8a.apk" in sums, sums
PY

# 10d. Partial mobile release protection: timeout, corrupt JSON, missing other-OS entries,
#      or remote status check failure MUST abort with ZERO overwrite of mobile-latest.json / SHA256SUMS
#      and ZERO remote upload calls.
assert_mobile_partial_aborted() {
  local label=$1
  local only_os=$2
  local gh_mode=$3
  local manifest_url=$4
  local fast_timeout=${5:-}
  local guard_out="$tmp/mob-guard-${label}"
  mkdir -p "$guard_out"
  printf 'SENTINEL-MANIFEST\n' >"$guard_out/mobile-latest.json"
  printf 'SENTINEL-SUMS\n' >"$guard_out/SHA256SUMS"
  : >"$mob_log"
  if PATH="$pub_fake_bin:$PATH" MYDOUYIN_REPO="$mob_repo" MOCK_PUB_LOG="$mob_log" \
      MOCK_GH_VIEW_MODE="$gh_mode" \
      MOCK_CURL_MOBILE_MANIFEST_URL="$manifest_url" \
      MOCK_CURL_FAST_TIMEOUT="$fast_timeout" \
      "$mobile_script" --only "$only_os" --version 0.4.7 --out "$guard_out" --no-prune >/dev/null 2>&1; then
    echo "expected partial mobile abort ($label), but exited 0" >&2
    exit 1
  fi
  [[ $(cat "$guard_out/mobile-latest.json") == "SENTINEL-MANIFEST" ]] || { echo "partial mobile abort ($label) overwrote mobile-latest.json" >&2; exit 1; }
  [[ $(cat "$guard_out/SHA256SUMS") == "SENTINEL-SUMS" ]] || { echo "partial mobile abort ($label) overwrote SHA256SUMS" >&2; exit 1; }
  if [[ -s $mob_log ]]; then
    echo "partial mobile abort ($label) performed remote writes: $(cat "$mob_log")" >&2
    exit 1
  fi
}

assert_mobile_partial_aborted "timeout" "ios" "mobile-only-rolling" "${mob_srv_url}/slow/mobile-latest.json" "1"
assert_mobile_partial_aborted "corrupt-json" "ios" "mobile-only-rolling" "${mob_srv_url}/bad-json/mobile-latest.json"
assert_mobile_partial_aborted "missing-apk-for-ios-only" "ios" "mobile-only-rolling" "${mob_srv_url}/ios-only/mobile-latest.json"
assert_mobile_partial_aborted "missing-ipa-for-android-only" "android" "mobile-only-rolling" "${mob_srv_url}/android-only/mobile-latest.json"
assert_mobile_partial_aborted "fetch-500" "android" "mobile-only-rolling" "${mob_srv_url}/500/mobile-latest.json"
assert_mobile_partial_aborted "status-check-error" "ios" "error" "${mob_srv_url}/ok/mobile-latest.json"

# 10e. Confirmed absent mobile-latest (404/release not found) OR explicit --bootstrap allows single-OS init.
init_out="$tmp/mob-init-absent"
: >"$mob_log"
PATH="$pub_fake_bin:$PATH" MYDOUYIN_REPO="$mob_repo" MOCK_PUB_LOG="$mob_log" \
  MOCK_GH_VIEW_MODE=notfound \
  "$mobile_script" --only ios --version 0.4.5 --out "$init_out" --no-prune >/dev/null
python3 - "$init_out/mobile-latest.json" <<'PY'
import json, pathlib, sys
m = json.loads(pathlib.Path(sys.argv[1]).read_text(encoding="utf-8"))
assert set(m["assets"]) == {"mydouyin-ios-0.4.5-unsigned.ipa"}, m
PY

boot_out="$tmp/mob-init-bootstrap"
: >"$mob_log"
PATH="$pub_fake_bin:$PATH" MYDOUYIN_REPO="$mob_repo" MOCK_PUB_LOG="$mob_log" \
  MOCK_GH_VIEW_MODE=mobile-only-rolling \
  "$mobile_script" --only android --bootstrap --version 0.4.5 --out "$boot_out" --no-prune >/dev/null
python3 - "$boot_out/mobile-latest.json" <<'PY'
import json, pathlib, sys
m = json.loads(pathlib.Path(sys.argv[1]).read_text(encoding="utf-8"))
assert all(k.endswith(".apk") for k in m["assets"]) and len(m["assets"]) == 6, m
PY

# 11. Companion publish (publish-companion-linux.sh): both initial create and rolling update
#     MUST pass --latest=false on companion-v<ver> and companion-latest, default to jiusheng6/MyDouyin,
#     never invoke wrangler without R2_PUBLIC_URL, and never touch desktop Latest or v<ver>.
comp_out_create="$tmp/comp-create"
comp_log_create="$tmp/comp-create.log"
mkdir -p "$repo/cmd/mydouyin-companion"
echo 'module fixture' > "$repo/go.mod"
printf '%s\n' 'package main' 'func main() {}' > "$repo/cmd/mydouyin-companion/main.go"
: >"$comp_log_create"
PATH="$pub_fake_bin:$PATH" MYDOUYIN_REPO="$repo" MOCK_PUB_LOG="$comp_log_create" MOCK_GH_VIEW_MODE=notfound \
  "$companion_script" --version 0.2.99 --out "$comp_out_create" >/dev/null

comp_out_update="$tmp/comp-update"
comp_log_update="$tmp/comp-update.log"
: >"$comp_log_update"
PATH="$pub_fake_bin:$PATH" MYDOUYIN_REPO="$repo" MOCK_PUB_LOG="$comp_log_update" MOCK_GH_VIEW_MODE=exists \
  "$companion_script" --version 0.2.99 --out "$comp_out_update" >/dev/null

python3 - "$comp_log_create" "$comp_log_update" <<'PY'
import pathlib, sys
create_lines = pathlib.Path(sys.argv[1]).read_text(encoding="utf-8").splitlines()
update_lines = pathlib.Path(sys.argv[2]).read_text(encoding="utf-8").splitlines()

# Zero wrangler calls in both runs.
assert all(l.startswith("GH ") for l in create_lines), create_lines
assert all(l.startswith("GH ") for l in update_lines), update_lines

# Create: both companion-v0.2.99 and companion-latest use `gh release create ... --latest=false`.
assert len(create_lines) == 2, create_lines
for tag in ("companion-v0.2.99", "companion-latest"):
    hits = [l for l in create_lines if f"release create {tag} " in l]
    assert len(hits) == 1, (tag, create_lines)
    assert "-R jiusheng6/MyDouyin" in hits[0] and "--latest=false" in hits[0], hits[0]
assert not any(" v0.2.99 " in l for l in create_lines), create_lines

# Update: both companion-v0.2.99 and companion-latest upload --clobber AND edit with --latest=false.
assert len(update_lines) == 4, update_lines
for tag in ("companion-v0.2.99", "companion-latest"):
    up = [l for l in update_lines if f"release upload {tag} " in l]
    ed = [l for l in update_lines if f"release edit {tag} " in l]
    assert len(up) == 1 and "-R jiusheng6/MyDouyin" in up[0] and "--clobber" in up[0], (tag, update_lines)
    assert len(ed) == 1 and "-R jiusheng6/MyDouyin" in ed[0] and "--latest=false" in ed[0], (tag, update_lines)
assert not any(" v0.2.99 " in l for l in update_lines), update_lines
PY

echo "PASS: test-build-release.sh"
