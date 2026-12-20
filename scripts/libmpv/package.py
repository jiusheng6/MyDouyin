"""Fetch locked inputs or produce the public runtime, notices and source archive."""
import argparse
import hashlib
import json
from pathlib import Path
import shutil
import subprocess
import tarfile
import zipfile

recipe = Path(__file__).resolve().parent
tag = "libmpv-0.42.0-puffin.1"
source_name = tag + "-source.zip"
base = "https://github.com/jiusheng6/MyDouyin/releases/download/" + tag + "/"
inputs = (recipe / "sources.lock").read_text().splitlines()


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def verify_inputs(src, fetch):
    src.mkdir(parents=True, exist_ok=True)
    for line in inputs:
        name, expected, url = line.split()
        path = src / name
        if fetch and not path.exists():
            subprocess.run(["curl", "-fSL", "--retry", "3", url, "-o", str(path)], check=True)
        if digest(path) != expected:
            raise SystemExit("Invalid SHA-256 for " + name)


# All files are read directly from the hash-checked inputs, without extracting
# arbitrary archive paths. Keep the license texts in the installed directory.
licenses = {
    "mpv": ["Copyright", "LICENSE.LGPL"],
    "ffmpeg": ["LICENSE.md", "COPYING.LGPLv2.1", "COPYING.LGPLv3", "COPYING.GPLv3"],
    "dav1d": ["COPYING"],
    "libass": ["COPYING"],
    "fribidi": ["COPYING"],
    "harfbuzz": ["COPYING"],
    "freetype": ["LICENSE.TXT", "docs/FTL.TXT"],
    "libplacebo": ["LICENSE"],
    "fast_float": ["LICENSE-MIT", "LICENSE-APACHE", "LICENSE-BOOST"],
    "zlib": ["LICENSE"],
    "llvm-mingw": ["LICENSE.TXT"] + [
        arch + "-w64-mingw32/share/mingw32/" + filename
        for arch in ("x86_64", "aarch64")
        for filename in ("COPYING", "COPYING.MinGW-w64-runtime.txt",
                         "COPYING.MinGW-w64.txt", "COPYING.winpthreads.txt")
    ],
}


def notices(src):
    chunks = [f"""海雀 Puffin | Windows libmpv 0.42.0 | {tag}
This Windows build uses libmpv and FFmpeg under the GNU Lesser General Public
License. The combined player DLL is distributed under LGPL version 3.
The original licenses and notices of individual components are retained below.
This software is based in part on the work of the FreeType Team.
FFmpeg is a trademark of Fabrice Bellard. https://ffmpeg.org/
mpv project: https://mpv.io/

Corresponding source, pinned inputs, modifications and rebuild instructions
for both architectures are available without charge at
{base}{source_name}

Puffin dynamically loads libmpv/libmpv-2.dll from its installation directory.
You may replace that DLL with a modified ABI-compatible build (client API 2).
Modification for your use and reverse engineering to debug modifications are
permitted. Close Puffin before replacing the DLL. Keep your own copy as an
application update may replace the bundled version. No warranty is provided.

Puffin build changes (2026-12-20)
mpv meson.build includes the D3D11 colorspace helpers and SDK detection when
using D3D11 video processing without standalone GPU output. See build.sh.
mpv GPL features, executable and script engines are disabled. FFmpeg has
GPL, nonfree and version3-only code disabled. The other linked libraries
are built statically into the replaceable DLL. The application is separate.

Input filenames, SHA-256 hashes and upstream URLs
""" + "\n".join(inputs)]
    for name in ("LGPL-3.0-only.txt", "GPL-3.0-only.txt"):
        chunks.append(name + "\n\n" + (src / name).read_text(encoding="utf-8"))
    for project, paths in licenses.items():
        name = next(line.split()[0] for line in inputs if line.startswith(project + "-"))
        with tarfile.open(src / name, "r|*") as archive:
            texts = {}
            for member in archive:
                path = member.name.partition("/")[2]
                if path in paths and member.isfile():
                    raw = archive.extractfile(member).read()
                    try:
                        texts[path] = raw.decode("utf-8")
                    except UnicodeDecodeError:
                        texts[path] = raw.decode("latin-1")
                    if len(texts) == len(paths):
                        break
            for path in paths:
                chunks.append(name + " / " + path + "\n\n" + texts[path])
    return ("\n\n" + "=" * 74 + "\n\n").join(chunks).replace("\r\n", "\n").encode()


def bundle(work):
    src, out = work / "src", work / "dist"
    out.mkdir(exist_ok=True)
    notice = out / "libmpv-LICENSES.txt"
    notice.write_bytes(notices(src))
    lock = {"tag": tag, "notices": digest(notice), "dll": {}}
    for arch in ("amd64", "arm64"):
        dll = out / ("libmpv-2-" + arch + ".dll")
        shutil.copyfile(work / arch / "libmpv-2.dll", dll)
        lock["dll"][arch] = digest(dll)
    (work / "runtime.json").write_bytes((json.dumps(lock, indent=2) + "\n").encode())
    with zipfile.ZipFile(out / source_name, "w") as archive:
        def add(name, data):
            archive.writestr(zipfile.ZipInfo(name), data)
        for name in ("build.sh", "sources.lock", "Dockerfile", "package.py", "README.md"):
            add("recipe/" + name, (recipe / name).read_bytes().replace(b"\r\n", b"\n"))
        for line in inputs:
            name = line.split()[0]
            # The unmodified compiler is a general purpose tool, fetched by hash.
            if not name.startswith("llvm-mingw-"):
                add("src/" + name, (src / name).read_bytes())
        add("runtime.json", (work / "runtime.json").read_bytes())
        add(notice.name, notice.read_bytes())


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("command", choices=["fetch", "bundle"])
    parser.add_argument("work", type=Path)
    args = parser.parse_args()
    verify_inputs(args.work / "src", args.command == "fetch")
    if args.command == "bundle":
        bundle(args.work)
