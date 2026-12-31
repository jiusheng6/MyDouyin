// The site's own danmaku: a manifest on its CDN that lists 5-minute segments.

import { fetchWithRetry } from "mydouyin:kit/http";
import type { DanmakuItem } from "../../../../sdk/mydouyin-plugin";
import { api, trimStr } from "./site.ts";

const CONCURRENCY = 3;
const TIMEOUT_MS = 8000;

async function getJSON(url: string): Promise<any> {
  // A connection of its own: files that share one stall together behind a proxy.
  const init = { headers: { Accept: "application/json", Connection: "close" }, signal: AbortSignal.timeout(TIMEOUT_MS) };
  const resp = await fetchWithRetry(url, init);
  if (!resp.ok) throw new Error(`弹幕 HTTP ${resp.status}`);
  return resp.json();
}

/** An item is [milliseconds, mode, color, font size, text, id]. */
function toItem(raw: any): DanmakuItem | null {
  const text = Array.isArray(raw) ? trimStr(raw[4]) : "";
  if (!text) return null;
  return {
    time_ms: Math.max(0, Number(raw[0]) || 0),
    mode: raw[1] === 4 || raw[1] === 5 ? raw[1] : 1,
    color: Number.isInteger(raw[2]) ? raw[2] & 0xffffff : 0xffffff,
    text,
  };
}

export async function siteDanmaku(
  episodeId: string,
  emitBatch: (batch: DanmakuItem[]) => boolean | undefined,
): Promise<DanmakuItem[]> {
  const source = await api("GET", `/v1/danmuku/episodes/${encodeURIComponent(episodeId)}/source`);
  const manifestURL = trimStr(source?.manifestUrl);
  if (source?.status !== "ready" || !manifestURL) return [];
  const manifest = await getJSON(manifestURL);
  const urls: string[] = (Array.isArray(manifest?.segments) ? manifest.segments : [])
    .filter((s: any) => trimStr(s?.url) && s.count !== 0)
    .map((s: any) => new URL(s.url, manifestURL).href);

  const kept: DanmakuItem[] = [];
  let next = 0;
  let failure: unknown;
  let loaded = 0;
  const loadNext = async () => {
    try {
      const segment = await getJSON(urls[next++]);
      const items = (Array.isArray(segment?.items) ? segment.items : []).map(toItem).filter(Boolean) as DanmakuItem[];
      loaded++;
      if (items.length > 0 && emitBatch(items) !== true) for (const item of items) kept.push(item);
    } catch (e) {
      failure = e; // the other segments still show
    }
  };
  if (urls.length > 0) await loadNext(); // the start of the episode first
  const worker = async () => {
    while (next < urls.length) await loadNext();
  };
  await Promise.all(Array.from({ length: CONCURRENCY }, worker));
  if (loaded === 0 && failure) throw failure;
  return kept.sort((a, b) => a.time_ms - b.time_ms);
}
