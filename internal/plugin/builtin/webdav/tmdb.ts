// Posters and synopses from TMDB, for a user who set a key. Every answer is
// kept, a miss too, so a page asks for each title once.

import { DEFAULT_TMDB_API, normalizeBaseUrl, parseJSON, Prefs, SEC_TMDB_KEY } from "./api.ts";
import { titleKey, Work } from "./library.ts";

declare const host: {
  kvGet(key: string): string | undefined;
  kvSet(key: string, val: string | null): void;
  secretGet(key: string): string | undefined;
  cacheGet(key: string): string;
  cacheSet(key: string, val: string): void;
  nowMillis(): number;
};

const KV_TMDB = "tmdb";
const MISS_RETRY_MS = 7 * 86400_000;
const MAX_KEPT = 3000;
const TIMEOUT_MS = 4000;
const PARALLEL = 6;

export interface Meta {
  at: number;
  id?: number; // none: TMDB does not know it
  title?: string;
  year?: number;
  poster?: string;
  backdrop?: string;
  overview?: string;
  score?: number;
}

export interface Credits {
  genres: string[];
  area: string;
  directors: string[];
  actors: string[];
}

interface TmdbItem {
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

export function metaKey(w: Work): string {
  return `${w.series ? "tv" : "movie"}:${titleKey(w.title)}:${w.year || ""}`;
}

export function keptMeta(): Record<string, Meta> {
  return parseJSON<Record<string, Meta>>(host.kvGet(KV_TMDB)) || {};
}

async function request<T>(prefs: Prefs, path: string, params: Record<string, string>): Promise<T | null> {
  const key = (host.secretGet(SEC_TMDB_KEY) || "").trim();
  if (!key) return null;
  const base = prefs.tmdbApiBase ? normalizeBaseUrl(prefs.tmdbApiBase).baseUrl : DEFAULT_TMDB_API;
  const query = new URLSearchParams({ language: "zh-CN", ...params });
  const headers: Record<string, string> = { Accept: "application/json" };
  if (key.startsWith("eyJ")) headers.Authorization = `Bearer ${key}`;
  else query.set("api_key", key);
  const resp = await fetch(`${base}/3/${path}?${query}`, { headers, signal: AbortSignal.timeout(TIMEOUT_MS) });
  if (!resp.ok) throw new Error(`TMDB HTTP ${resp.status}`);
  return (await resp.json()) as T;
}

function imageUrl(path: string | undefined, size: string): string | undefined {
  return path ? `https://image.tmdb.org/t/p/${size}${path}` : undefined;
}

async function search(w: Work, prefs: Prefs): Promise<Meta> {
  const kind = w.series ? "tv" : "movie";
  const params: Record<string, string> = { query: w.title };
  // A series' files often carry the year of the season, not of the show.
  if (w.year && !w.series) params.year = String(w.year);
  const page = await request<{ results?: TmdbItem[] }>(prefs, `search/${kind}`, params);
  const results = page?.results || [];
  const want = titleKey(w.title);
  const it = results.find((r) => titleKey(r.title || r.name || "") === want) || results[0];
  if (!it) return { at: host.nowMillis() };
  return {
    at: host.nowMillis(),
    id: it.id,
    title: it.title || it.name,
    year: Number((it.release_date || it.first_air_date || "").slice(0, 4)) || undefined,
    poster: imageUrl(it.poster_path, "w500"),
    backdrop: imageUrl(it.backdrop_path, "w1280"),
    overview: (it.overview || "").slice(0, 400) || undefined,
    score: it.vote_average ? Math.round(it.vote_average * 10) / 10 : undefined,
  };
}

// loadMeta looks up those of works not known yet. TMDB out of reach leaves
// them for the next time and the page goes on with file names.
export async function loadMeta(works: Work[], prefs: Prefs): Promise<Record<string, Meta>> {
  const kept = keptMeta();
  if (!host.secretGet(SEC_TMDB_KEY)) return kept;
  const now = host.nowMillis();
  const wanted = new Map<string, Work>();
  for (const w of works) {
    const m = kept[metaKey(w)];
    if (!m || (!m.id && now - m.at > MISS_RETRY_MS)) wanted.set(metaKey(w), w);
  }
  if (wanted.size === 0) return kept;

  const queue = [...wanted];
  const found: Record<string, Meta> = {};
  let down = false;
  const worker = async () => {
    for (let next = queue.shift(); next && !down; next = queue.shift()) {
      try {
        found[next[0]] = await search(next[1], prefs);
      } catch {
        down = true;
      }
    }
  };
  await Promise.all(Array.from({ length: PARALLEL }, worker));
  if (Object.keys(found).length === 0) return kept;

  // Read again: another page may have kept its own meanwhile.
  const merged = { ...keptMeta(), ...found };
  const keys = Object.keys(merged);
  if (keys.length > MAX_KEPT) {
    keys.sort((a, b) => merged[a].at - merged[b].at);
    for (const k of keys.slice(0, keys.length - MAX_KEPT)) delete merged[k];
  }
  host.kvSet(KV_TMDB, JSON.stringify(merged));
  return merged;
}

export function forgetMeta(): void {
  host.kvSet(KV_TMDB, null);
}

export async function loadCredits(w: Work, meta: Meta | undefined, prefs: Prefs): Promise<Credits | null> {
  if (!meta?.id) return null;
  const path = `${w.series ? "tv" : "movie"}/${meta.id}`;
  let it = parseJSON<TmdbItem>(host.cacheGet("tmdb:" + path));
  if (!it) {
    it = await request<TmdbItem>(prefs, path, { append_to_response: "credits" }).catch(() => null);
    if (!it) return null;
    host.cacheSet("tmdb:" + path, JSON.stringify(it));
  }
  const names = (list?: Array<{ name: string }>) => [...new Set((list || []).map((p) => p.name))];
  const directors = names(it.credits?.crew?.filter((c) => c.job === "Director"));
  return {
    genres: names(it.genres),
    area: names(it.production_countries).join(" / "),
    directors: directors.length > 0 ? directors : names(it.created_by),
    actors: names(it.credits?.cast).slice(0, 12),
  };
}
