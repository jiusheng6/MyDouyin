// Posters and synopses from TMDB, for a user who set a key. Every answer is
// kept, a miss too, so a page asks for each title once.

import { parseJSON } from "mydouyin:kit/text";
import {
  TmdbConfig,
  tmdbDetail,
  tmdbGet,
  tmdbImage,
  TmdbItem,
  tmdbNames,
  tmdbPeople,
  tmdbScore,
} from "mydouyin:kit/tmdb";
import { Prefs, SEC_TMDB_KEY } from "./api.ts";
import { titleKey, Work } from "./library.ts";

declare const host: {
  kvGet(key: string): string | undefined;
  kvSet(key: string, val: string | null): void;
  secretGet(key: string): string | undefined;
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

export function metaKey(w: Work): string {
  return `${w.series ? "tv" : "movie"}:${titleKey(w.title)}:${w.year || ""}`;
}

export function keptMeta(): Record<string, Meta> {
  return parseJSON<Record<string, Meta>>(host.kvGet(KV_TMDB)) || {};
}

function config(prefs: Prefs): TmdbConfig {
  const apiKey = (host.secretGet(SEC_TMDB_KEY) || "").trim();
  return { apiKey, apiBase: prefs.tmdbApiBase, timeoutMs: TIMEOUT_MS };
}

async function search(w: Work, prefs: Prefs): Promise<Meta> {
  const kind = w.series ? "tv" : "movie";
  const params: Record<string, string> = { query: w.title };
  // A series' files often carry the year of the season, not of the show.
  if (w.year && !w.series) params.year = String(w.year);
  const page = await tmdbGet<{ results?: TmdbItem[] }>(config(prefs), `search/${kind}`, params);
  const results = page?.results || [];
  const want = titleKey(w.title);
  const it = results.find((r) => titleKey(r.title || r.name || "") === want) || results[0];
  if (!it) return { at: host.nowMillis() };
  return {
    at: host.nowMillis(),
    id: it.id,
    title: it.title || it.name,
    year: Number((it.release_date || it.first_air_date || "").slice(0, 4)) || undefined,
    poster: tmdbImage(it.poster_path, "w500"),
    backdrop: tmdbImage(it.backdrop_path, "w1280"),
    overview: (it.overview || "").slice(0, 400) || undefined,
    score: tmdbScore(it),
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
  const it = await tmdbDetail(config(prefs), w.series ? "tv" : "movie", meta.id);
  if (!it) return null;
  return {
    genres: tmdbNames(it.genres),
    area: tmdbNames(it.production_countries).join(" / "),
    ...tmdbPeople(it),
  };
}
