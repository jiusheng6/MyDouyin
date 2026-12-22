#!/usr/bin/env bash
# Run in the Linux builder, with read-only /recipe and /src, fresh /build, writable /out.
set -euo pipefail
case "$1" in
    amd64) cpu=x86_64 ;;
    arm64) cpu=aarch64 ;;
    *) exit 2 ;;
esac
export SOURCE_DATE_EPOCH=1780531200 LC_ALL=C.UTF-8
target=$cpu-w64-mingw32
prefix=/build/prefix
jobs=${JOBS:-8}
cd /build
mkdir -p "$prefix" /out
while read -r file hash url; do
    echo "$hash  /src/$file" | sha256sum -c -
done < <(tr -d '\r' </recipe/sources.lock)

unpack() {
    if [[ ! -d $1 ]]; then
        mkdir "$1"
        tar -xf "/src/$2" -C "$1" --strip-components=1
    fi
}
unpack toolchain llvm-mingw-20261215-ucrt-ubuntu-22.04-x86_64.tar.xz
unpack ffmpeg ffmpeg-8.1.4.tar.xz
unpack dav1d dav1d-1.5.3.tar.gz
unpack zlib zlib-v1.3.2.tar.gz
unpack freetype freetype-VER-2-14-3.tar.gz
unpack fribidi fribidi-1.0.18.tar.xz
unpack harfbuzz harfbuzz-15.2.0.tar.xz
unpack libass libass-0.17.5.tar.xz
unpack placebo libplacebo-v7.387.0.tar.gz
unpack fast_float fast_float-v8.2.4.tar.gz
cp -r fast_float/include placebo/3rdparty/fast_float/
# libplacebo's disabled Vulkan backend still includes vulkan.h in its stubs.
unpack vkheaders Vulkan-Headers-v1.4.328.tar.gz
cp -r vkheaders/include/. "$prefix/include/"
unpack mpv mpv-v0.42.0.tar.gz
export PATH=/build/toolchain/bin:$PATH
export PKG_CONFIG_LIBDIR=$prefix/lib/pkgconfig
cat >cross.ini <<EOF
[binaries]
c = '$target-clang'
cpp = '$target-clang++'
ar = 'llvm-ar'
strip = 'llvm-strip'
windres = '$target-windres'
pkg-config = 'pkg-config'
[properties]
needs_exe_wrapper = true
[host_machine]
system = 'windows'
cpu_family = '$cpu'
cpu = '$cpu'
endian = 'little'
[built-in options]
c_args = ['-I$prefix/include']
cpp_args = ['-I$prefix/include']
c_link_args = ['-L$prefix/lib', '-static', '-Wl,--no-insert-timestamp']
cpp_link_args = ['-L$prefix/lib', '-static', '-Wl,--no-insert-timestamp']
EOF

build() {
    local dep=$1
    shift
    [[ ! -e "$dep.done" ]] || return 0
    echo "Building $dep for $cpu"
    meson setup "$dep-out" "$dep" --cross-file /build/cross.ini \
        --prefix="$prefix" --libdir=lib --wrap-mode=nodownload \
        --buildtype=release --default-library=static --prefer-static \
        -Dauto_features=disabled "$@"
    ninja -j "$jobs" -C "$dep-out" install
    touch "$dep.done"
}
if [[ ! -e zlib.done ]]; then
    (cd zlib && CC=$target-clang AR=llvm-ar RANLIB=llvm-ranlib ./configure --static --prefix="$prefix" &&
        make -j"$jobs" install)
    touch zlib.done
fi
build dav1d -Denable_tests=false -Denable_tools=false
if [[ ! -e ffmpeg.done ]]; then
    (cd ffmpeg
     ./configure --prefix="$prefix" --enable-cross-compile --target-os=mingw32 --arch="$cpu" \
        --cc="$target-clang" --cxx="$target-clang++" --ar=llvm-ar --ranlib=llvm-ranlib \
        --nm=llvm-nm --strip=llvm-strip --windres="$target-windres" \
        --pkg-config=pkg-config --pkg-config-flags=--static \
        --extra-cflags="-I$prefix/include" --extra-ldflags="-L$prefix/lib -static" \
        --enable-static --disable-shared --disable-doc --disable-programs --disable-debug \
        --disable-gpl --disable-version3 --disable-nonfree --disable-autodetect --disable-avdevice \
        --enable-w32threads --enable-schannel --enable-d3d11va --enable-dxva2 --enable-zlib \
        --enable-libdav1d --disable-encoders --enable-encoder=pcm_s16le,png,mjpeg,rawvideo,wrapped_avframe \
        --disable-muxers --enable-muxer=wav,mp4,matroska,webm,mp3,adts,mpegts,flac,ogg,spdif
     grep -q 'CONFIG_GPL 0' config.h
     grep -q 'CONFIG_NONFREE 0' config.h
     make -j"$jobs" install)
    touch ffmpeg.done
fi
build freetype -Dzlib=system -Dharfbuzz=disabled -Dbrotli=disabled -Dbzip2=disabled -Dpng=disabled
build fribidi -Dtests=false -Ddocs=false
build harfbuzz -Dtests=disabled -Dutilities=disabled
build libass -Ddirectwrite=enabled
build placebo -Ddemos=false
# Puffin change to mpv 0.42.0: D3D11 video processing also needs the
# SDK GUID check and colorspace helpers without a standalone GPU output.
tar -xOf /src/mpv-v0.42.0.tar.gz mpv-0.42.0/meson.build |
    sed "/^if features\\['d3d11'\\] or features\\['egl-angle-win32'\\]/s/^if /if get_option('d3d-hwaccel').enabled() or /" >mpv/meson.build
grep -q "^if get_option('d3d-hwaccel').enabled() or " mpv/meson.build
build mpv --default-library=shared -Dgpl=false -Dcplayer=false -Dlibmpv=true \
    -Dwin32-threads=enabled -Dwasapi=enabled -Dzlib=enabled -Dd3d-hwaccel=enabled \
    -Dd3d9-hwaccel=enabled -Dvector=enabled -Dgl=disabled
llvm-strip -o /out/libmpv-2.dll mpv-out/libmpv-2.dll
llvm-readobj --coff-imports /out/libmpv-2.dll | grep 'Name: '
sha256sum /out/libmpv-2.dll
