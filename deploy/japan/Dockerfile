FROM node:22-bookworm-slim AS runtime
ENV DEBIAN_FRONTEND=noninteractive
RUN apt-get update && apt-get install -y --no-install-recommends \
    ca-certificates curl tzdata chromium chromium-sandbox fonts-liberation fonts-noto-cjk \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd -g 10001 mydouyin && useradd -u 10001 -g 10001 -d /data -M -s /usr/sbin/nologin mydouyin \
    && install -d -o 10001 -g 10001 /data
WORKDIR /opt/mydouyin
COPY package.json package-lock.json ./
RUN npm ci --omit=dev --ignore-scripts --no-audit --no-fund && npm cache clean --force
ENV NODE_PATH=/opt/mydouyin/node_modules MYDOUYIN_WEB_CHROMIUM=/usr/bin/chromium \
    MYDOUYIN_DATA_DIR=/data MYDOUYIN_WEB_ADDR=0.0.0.0:8080 TZ=Asia/Shanghai
USER 10001:10001
FROM runtime
ARG TARGETARCH
COPY --chmod=755 mydouyin-web-${TARGETARCH} /usr/local/bin/mydouyin-web
WORKDIR /data
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 CMD curl -fsS http://127.0.0.1:8080/healthz >/dev/null || exit 1
ENTRYPOINT ["/usr/local/bin/mydouyin-web"]
