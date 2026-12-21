FROM debian:trixie-slim@sha256:353279db7fe205451ab3aaf24621c31ce51c344b72fc8a1e9e8003dc03833747
RUN apt-get update && apt-get install -y --no-install-recommends \
    build-essential cmake meson ninja-build pkg-config nasm python3-jinja2 \
    python3-packaging python3-setuptools xz-utils file git && rm -rf /var/lib/apt/lists/*
WORKDIR /build
