// Danmaku from dandanplay, or a self-hosted danmu_api, by a title's name.

import { baseUrlOr, fetchWithRetry } from "mydouyin:kit/http";

const DEFAULT_API = "https://api.dandanplay.net";

export interface DanmakuItem {
  time_ms: number;
  text: string;
  color: number;
  mode: number;
}

export interface DanmakuTarget {
  title: string;
  /** 不写表示电影。 */
  episode?: { season: number; number: number };
  tmdbId?: string;
  /** 第二季起先按「片名 第N季」搜索。 */
  seasonInTitle?: boolean;
}

/** Emby 和 Jellyfin 条目里用来匹配弹幕的字段。 */
export interface DanmakuMediaItem {
  Type?: string;
  Name?: string;
  SeriesName?: string;
  ParentIndexNumber?: number;
  IndexNumber?: number;
  ProviderIds?: Record<string, string>;
}

interface Anime {
  episodes?: Array<{ episodeId?: number | string; episodeTitle?: string }>;
}

interface Comment {
  p?: string; // "timeSec,mode,colorDec,uid"
  m?: string;
}

function episodeCode(season: number, number: number): string {
  const pad = (n: number) => String(n).padStart(2, "0");
  return `S${pad(season)}E${pad(number)}`;
}

function pickEpisodeId(animes: Anime[], season: number, number: number): string {
  const code = episodeCode(season, number).toLowerCase();
  const bare = new RegExp(`\\b0?${number}\\b`);
  for (const anime of animes) {
    const eps = Array.isArray(anime.episodes) ? anime.episodes : [];
    const byCode = eps.find((e) => (e.episodeTitle || "").toLowerCase().includes(code));
    const byNumber = eps.find((e) => {
      const title = e.episodeTitle || "";
      return title.includes(`第${number}集`) || title.includes(`第${number}话`) || bare.test(title);
    });
    for (const e of [byCode, byNumber, eps[0]]) {
      if (e && e.episodeId !== undefined && e.episodeId !== "") return String(e.episodeId);
    }
  }
  return "";
}

function parseComments(comments: Comment[]): DanmakuItem[] {
  const out: DanmakuItem[] = [];
  for (const c of comments) {
    const text = typeof c?.m === "string" ? c.m.trim() : "";
    if (!text) continue;
    const [at, mode, color] = (typeof c.p === "string" ? c.p : "").split(",");
    const sec = Number.parseFloat(at);
    const m = Number.parseInt(mode, 10);
    const rgb = Number.parseInt(color, 10);
    out.push({
      time_ms: sec >= 0 && Number.isFinite(sec) ? Math.round(sec * 1000) : 0,
      text,
      color: rgb >= 0 ? rgb & 0xffffff : 0xffffff,
      mode: m === 4 || m === 5 ? m : 1,
    });
  }
  return out.sort((a, b) => a.time_ms - b.time_ms);
}

async function getJSON<T>(url: string): Promise<T | null> {
  const resp = await fetchWithRetry(url, { headers: { Accept: "application/json" } }, { attempts: 2 });
  return resp.ok ? ((await resp.json()) as T) : null;
}

/** 按片名和集数匹配弹幕，找不到或接口出错时返回空数组。apiBase 为空时用弹弹play，也可以是自建 danmu_api 的地址；域名要在 network.allowedHosts 或用户填写的地址里。 */
export async function fetchDanmaku(apiBase: string, target: DanmakuTarget): Promise<DanmakuItem[]> {
  const title = target.title.trim();
  if (!title) return [];
  const { season, number } = target.episode || { season: 0, number: 1 };
  const code = episodeCode(season, number);
  const searches = target.episode
    ? [[title, String(number)], [`${title} ${code}`, code]]
    : [[title, "movie"], [title, "1"]];
  if (target.seasonInTitle && season > 1) searches.unshift([`${title} 第${season}季`, String(number)]);

  try {
    const base = baseUrlOr(apiBase, DEFAULT_API);
    for (const [anime, episode] of searches) {
      const params = new URLSearchParams({ anime, episode });
      if (target.tmdbId) params.set("tmdbId", target.tmdbId);
      const found = await getJSON<{ animes?: Anime[] }>(`${base}/api/v2/search/episodes?${params}`);
      const id = pickEpisodeId(Array.isArray(found?.animes) ? found.animes : [], season, number);
      if (!id) continue;
      const url = `${base}/api/v2/comment/${encodeURIComponent(id)}?withRelated=true`;
      const data = await getJSON<{ comments?: Comment[] }>(url);
      return parseComments(Array.isArray(data?.comments) ? data.comments : []);
    }
  } catch {
    // The video plays without.
  }
  return [];
}

/** 同 fetchDanmaku，直接传 Emby 或 Jellyfin 的条目。 */
export async function fetchMediaItemDanmaku(apiBase: string, item: DanmakuMediaItem): Promise<DanmakuItem[]> {
  const isEpisode = item.Type === "Episode";
  return fetchDanmaku(apiBase, {
    title: (isEpisode && item.SeriesName) || item.Name || "",
    episode: isEpisode ? { season: item.ParentIndexNumber || 1, number: item.IndexNumber || 1 } : undefined,
    tmdbId: (item.ProviderIds?.Tmdb || item.ProviderIds?.tmdb || "").trim(),
  });
}
