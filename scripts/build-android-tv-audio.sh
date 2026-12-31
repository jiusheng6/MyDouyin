#!/usr/bin/env bash
# Build libmydouyin_audio.so, the Android app's own decoder for the sound many
# boxes have none for (#1703): AC-3, E-AC-3, DTS, TrueHD and FLAC. It is
# tv/android/audio/mydouyin_audio.c over FFmpeg's libavcodec, configured without
# any GPL or nonfree part (LGPL 2.1 or later), and goes to
# tv/android/app/src/main/jniLibs/<abi>/ beside the Go core.
#
# Usage:
#   ./scripts/build-android-tv-audio.sh [--abi arm64-v8a|armeabi-v7a|x86_64]... [--out DIR] [--no-copy]
#
# Environment: ANDROID_NDK_HOME (default: the newest NDK under $ANDROID_HOME/ndk
# or /opt/homebrew/share/android-commandlinetools/ndk), ANDROID_API (default 23).
# The FFmpeg source is downloaded once, into build.noindex/ffmpeg.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
VERSION=8.1.4
SHA256=8155bdaf6640bfcec206d543a152832d1737a225eb64edf7d9e4f912f0f04bac
DECODERS=ac3,eac3,dca,truehd,mlp,flac

ABIS=()
OUT="$ROOT/build.noindex/android-tv-audio"
COPY=1
while [[ $# -gt 0 ]]; do
	case "$1" in
	--abi) ABIS+=("$2"); shift 2 ;;
	--out) OUT="$2"; shift 2 ;;
	--no-copy) COPY=0; shift ;;
	-h|--help) sed -n '2,16p' "$0"; exit 0 ;;
	*) echo "unknown option: $1" >&2; exit 2 ;;
	esac
done
[[ ${#ABIS[@]} -gt 0 ]] || ABIS=(arm64-v8a armeabi-v7a x86_64)
[[ $OUT == /* ]] || OUT="$PWD/$OUT"

if [[ -z "${ANDROID_NDK_HOME:-}" ]]; then
	for base in "${ANDROID_HOME:-}/ndk" /opt/homebrew/share/android-commandlinetools/ndk "$HOME/Library/Android/sdk/ndk"; do
		[[ -d "$base" ]] || continue
		ANDROID_NDK_HOME="$(ls -d "$base"/*/ 2>/dev/null | sort -V | tail -1)"
		ANDROID_NDK_HOME="${ANDROID_NDK_HOME%/}"
		[[ -n "$ANDROID_NDK_HOME" ]] && break
	done
fi
[[ -d "${ANDROID_NDK_HOME:-}" ]] || { echo "Android NDK not found (set ANDROID_NDK_HOME)" >&2; exit 1; }
API="${ANDROID_API:-23}"
case "$(uname -s)" in
Darwin) HOST=darwin-x86_64 ;; # the NDK ships one universal macOS toolchain
Linux) HOST=linux-x86_64 ;;
*) echo "unsupported host $(uname -s)" >&2; exit 1 ;;
esac
TC="$ANDROID_NDK_HOME/toolchains/llvm/prebuilt/$HOST/bin"

SRC="$ROOT/build.noindex/ffmpeg/ffmpeg-$VERSION"
if [[ ! -f "$SRC/configure" ]]; then
	mkdir -p "${SRC%/*}"
	tarball="$SRC.tar.xz"
	[[ -f "$tarball" ]] || curl -fsSL -o "$tarball" "https://ffmpeg.org/releases/ffmpeg-$VERSION.tar.xz"
	got="$(shasum -a 256 "$tarball" | cut -d' ' -f1)"
	[[ "$got" == "$SHA256" ]] || { rm -f "$tarball"; echo "ffmpeg-$VERSION.tar.xz: sha256 $got, want $SHA256" >&2; exit 1; }
	tar -xf "$tarball" -C "${SRC%/*}"
fi

build() {
	local abi="$1" arch triple flags=()
	case "$abi" in
	arm64-v8a) arch=aarch64; triple=aarch64-linux-android ;;
	armeabi-v7a) arch=arm; triple=armv7a-linux-androideabi; flags=(--cpu=armv7-a) ;;
	x86_64) arch=x86_64; triple=x86_64-linux-android; flags=(--disable-x86asm) ;;
	*) echo "unsupported ABI $abi" >&2; exit 2 ;;
	esac
	local cc="$TC/$triple$API-clang" dir="$OUT/$abi" so="$OUT/$abi/libmydouyin_audio.so"
	[[ -x "$cc" ]] || { echo "missing $cc" >&2; exit 1; }
	echo "==> $abi (FFmpeg $VERSION, API $API)"
	mkdir -p "$dir/ffmpeg"
	(
		cd "$dir/ffmpeg"
		"$SRC/configure" --target-os=android --arch="$arch" --enable-cross-compile ${flags[@]+"${flags[@]}"} \
			--cc="$cc" --ar="$TC/llvm-ar" --ranlib="$TC/llvm-ranlib" --nm="$TC/llvm-nm" --strip="$TC/llvm-strip" \
			--enable-pic --enable-static --disable-shared --enable-small \
			--disable-everything --disable-autodetect --disable-programs --disable-doc --disable-network \
			--disable-avdevice --disable-avformat --disable-avfilter --disable-swscale --disable-swresample \
			--enable-decoder="$DECODERS" >/dev/null
		grep -q '^#define FFMPEG_LICENSE "LGPL' config.h || { echo "FFmpeg was not configured as LGPL" >&2; exit 1; }
		make -j"$(getconf _NPROCESSORS_ONLN)" libavcodec/libavcodec.a libavutil/libavutil.a >/dev/null
	)
	# 16 KB pages: Android 15+ devices load only 16 KB-aligned libraries.
	"$cc" -shared -fPIC -Os -Wall -Werror -fvisibility=hidden -I"$SRC" -I"$dir/ffmpeg" \
		-Wl,--gc-sections -Wl,--exclude-libs,ALL -Wl,-Bsymbolic -Wl,-z,max-page-size=16384 -Wl,--no-undefined -s \
		-o "$so" "$ROOT/tv/android/audio/mydouyin_audio.c" \
		"$dir/ffmpeg/libavcodec/libavcodec.a" "$dir/ffmpeg/libavutil/libavutil.a" -lm
	local align
	align="$("$TC/llvm-readelf" -lW "$so" | awk '$1=="LOAD" {print $NF}' | sort -u)"
	[[ "$align" == "0x4000" ]] || { echo "$so LOAD alignment $align, want 0x4000" >&2; exit 1; }
	echo "    $(du -h "$so" | cut -f1)  $so"
	if [[ $COPY == 1 ]]; then
		local dst="$ROOT/tv/android/app/src/main/jniLibs/$abi"
		mkdir -p "$dst"
		cp "$so" "$dst/"
		echo "    -> ${dst#"$ROOT"/}/${so##*/}"
	fi
}

for abi in "${ABIS[@]}"; do build "$abi"; done
