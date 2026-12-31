// Films and series on TMDB, with the user's own key.

import { baseUrlOr } from "mydouyin:kit/http";
import { parseJSON } from "mydouyin:kit/text";

declare const host: {
  cacheGet(key: string): string;
  cacheSet(key: string, val: string): void;
};

const DEFAULT_API = "https://api.themoviedb.org";

export interface TmdbConfig {
  /** v3 的 API Key 或 v4 的访问令牌。 */
  apiKey: string;
  /** 接口地址，为空时用官方的。 */
  apiBase?: string;
  timeoutMs?: number;
}

export interface TmdbItem {
  id: number;
  title?: string;
  name?: string;
  release_date?: string;
  first_air_date?: string;
  poster_path?: string;
  backdrop_path?: string;
  overview?: string;
  vote_average?: number;
  genres?: Array<{ name: string }>;
  production_countries?: Array<{ name: string }>;
  created_by?: Array<{ name: string }>;
  credits?: { cast?: Array<{ name: string }>; crew?: Array<{ name: string; job?: string }> };
}

export interface TmdbEnrichment {
  backdropUrl?: string;
  overview?: string;
  communityRating?: number;
  directors: string[];
  actors: string[];
}

/** Emby 和 Jellyfin 条目里决定要不要补全的字段。 */
export interface TmdbMediaItem {
  Type?: string;
  Overview?: string;
  CommunityRating?: number;
  People?: unknown[];
  ProviderIds?: Record<string, string>;
  BackdropImageTags?: string[];
  ParentBackdropImageTags?: string[];
}

/** 请求 TMDB v3 接口，path 如 search/movie，默认要中文资料。HTTP 出错时抛错。 */
export async function tmdbGet<T>(cfg: TmdbConfig, path: string, params: Record<string, string>): Promise<T> {
  const query = new URLSearchParams({ language: "zh-CN", ...params });
  const headers: Record<string, string> = { Accept: "application/json" };
  if (cfg.apiKey.startsWith("eyJ") && cfg.apiKey.includes(".")) headers.Authorization = `Bearer ${cfg.apiKey}`;
  else query.set("api_key", cfg.apiKey);
  const signal = cfg.timeoutMs ? AbortSignal.timeout(cfg.timeoutMs) : undefined;
  const resp = await fetch(`${baseUrlOr(cfg.apiBase, DEFAULT_API)}/3/${path}?${query}`, { headers, signal });
  if (!resp.ok) throw new Error(`TMDB HTTP ${resp.status}`);
  return (await resp.json()) as T;
}

/** 影片或剧集的资料和演职员，保存在内存缓存里。没有密钥或请求失败时返回 null。 */
export async function tmdbDetail(cfg: TmdbConfig, kind: "movie" | "tv", id: string | number): Promise<TmdbItem | null> {
  const path = `${kind}/${encodeURIComponent(id)}`;
  const kept = parseJSON<TmdbItem>(host.cacheGet("tmdb:" + path));
  if (kept || !cfg.apiKey) return kept;
  const item = await tmdbGet<TmdbItem>(cfg, path, { append_to_response: "credits" }).catch(() => null);
  if (item) host.cacheSet("tmdb:" + path, JSON.stringify(item));
  return item;
}

/** 图片地址，size 如 w500、w1280。 */
export function tmdbImage(path: string | undefined, size: string): string | undefined {
  return path ? `https://image.tmdb.org/t/p/${size}/${path.replace(/^\//, "")}` : undefined;
}

/** 保留一位小数的评分，没有评分时是 undefined。 */
export function tmdbScore(item: TmdbItem): number | undefined {
  return item.vote_average && item.vote_average > 0 ? Math.round(item.vote_average * 10) / 10 : undefined;
}

/** 名字列表，去掉空的和重复的。 */
export function tmdbNames(list: Array<{ name: string }> | undefined): string[] {
  return [...new Set((list || []).map((p) => p?.name).filter(Boolean))];
}

/** 导演和前 12 位演员，剧集没有导演时用主创。 */
export function tmdbPeople(item: TmdbItem): { directors: string[]; actors: string[] } {
  const directors = tmdbNames(item.credits?.crew?.filter((c) => c?.job === "Director"));
  return {
    directors: directors.length > 0 ? directors : tmdbNames(item.created_by),
    actors: tmdbNames(item.credits?.cast).slice(0, 12),
  };
}

/** 给缺少背景图、简介、评分或演职员的 Emby、Jellyfin 条目查 TMDB 资料。资料齐全、条目没有 TMDB 编号或查不到时返回 null。 */
export async function enrichMediaItem(cfg: TmdbConfig, item: TmdbMediaItem): Promise<TmdbEnrichment | null> {
  const id = (item.ProviderIds?.Tmdb || item.ProviderIds?.tmdb || "").trim();
  const complete =
    (item.BackdropImageTags?.length || item.ParentBackdropImageTags?.length) &&
    (item.Overview || "").trim() &&
    item.People?.length &&
    (item.CommunityRating || 0) > 0;
  if (!cfg.apiKey || !id || complete) return null;
  const isTv = item.Type === "Series" || item.Type === "Season" || item.Type === "Episode";
  const data = await tmdbDetail(cfg, isTv ? "tv" : "movie", id);
  if (!data) return null;
  return {
    backdropUrl: tmdbImage(data.backdrop_path, "w1280"),
    overview: (data.overview || "").trim() || undefined,
    communityRating: tmdbScore(data),
    ...tmdbPeople(data),
  };
}
