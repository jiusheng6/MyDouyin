// Dandanplay & self-hosted danmu_api danmaku matcher for MyWebDAV.

import { DEFAULT_DANMU_API, normalizeBaseUrl, Prefs } from "./api.ts";
import { Parsed } from "./library.ts";

export interface DanmakuItem {
  time_ms: number;
  text: string;
  color: number;
  mode: number;
}

interface DandanEpisodeMatch {
  episodeId: number | string;
  episodeTitle?: string;
}

interface DandanAnimeMatch {
  animeId?: number | string;
  animeTitle?: string;
  type?: string;
  episodes?: DandanEpisodeMatch[];
}

interface DandanSearchResponse {
  animes?: DandanAnimeMatch[];
}

interface DandanComment {
  cid?: number | string;
  p?: string; // "timeSec,mode,colorDec,uid"
  m?: string; // danmaku text
}

interface DandanCommentResponse {
  comments?: DandanComment[];
}

function episodeCode(season: number, number: number): string {
  const pad = (n: number) => String(n).padStart(2, "0");
  return `S${pad(season)}E${pad(number)}`;
}

function resolveDanmuBase(prefs: Prefs): string {
  if (prefs.danmuApi) {
    try {
      return normalizeBaseUrl(prefs.danmuApi).baseUrl;
    } catch {
      return DEFAULT_DANMU_API;
    }
  }
  return DEFAULT_DANMU_API;
}

function pickBestEpisodeId(
  animes: DandanAnimeMatch[],
  epNum: number,
  seasonNum: number,
): string {
  const code = episodeCode(seasonNum, epNum).toLowerCase();
  const epMarker = epNum > 0 ? String(epNum) : "";

  for (const anime of animes) {
    const eps = Array.isArray(anime.episodes) ? anime.episodes : [];
    if (eps.length === 0) continue;
    if (code) {
      const exactCode = eps.find((e) => (e.episodeTitle || "").toLowerCase().includes(code));
      if (exactCode && exactCode.episodeId !== undefined && exactCode.episodeId !== "") {
        return String(exactCode.episodeId);
      }
    }
    if (epMarker) {
      const exactNum = eps.find((e) => {
        const title = (e.episodeTitle || "").trim();
        return (
          title.includes(`第${epMarker}集`) ||
          title.includes(`第${epMarker}话`) ||
          new RegExp(`\\b0?${epMarker}\\b`).test(title)
        );
      });
      if (exactNum && exactNum.episodeId !== undefined && exactNum.episodeId !== "") {
        return String(exactNum.episodeId);
      }
    }
    if (eps[0] && eps[0].episodeId !== undefined && eps[0].episodeId !== "") {
      return String(eps[0].episodeId);
    }
  }
  return "";
}

function parseDandanComments(comments: DandanComment[]): DanmakuItem[] {
  const out: DanmakuItem[] = [];
  for (const c of comments) {
    if (!c || typeof c.m !== "string") continue;
    const text = c.m.trim();
    if (!text) continue;

    let timeMs = 0;
    let mode = 1;
    let color = 0xffffff;

    if (typeof c.p === "string" && c.p.trim() !== "") {
      const parts = c.p.split(",");
      if (parts.length >= 1) {
        const sec = Number.parseFloat(parts[0].trim());
        if (Number.isFinite(sec) && sec >= 0) {
          timeMs = Math.round(sec * 1000);
        }
      }
      if (parts.length >= 2) {
        const m = Number.parseInt(parts[1].trim(), 10);
        if (m === 1 || m === 4 || m === 5) {
          mode = m;
        }
      }
      if (parts.length >= 3) {
        const dec = Number.parseInt(parts[2].trim(), 10);
        if (Number.isFinite(dec) && dec >= 0) {
          color = dec & 0xffffff;
        }
      }
    }

    out.push({
      time_ms: timeMs,
      text,
      color,
      mode,
    });
  }
  out.sort((a, b) => a.time_ms - b.time_ms);
  return out;
}

async function searchEpisode(base: string, anime: string, episode: string, season: number, number: number): Promise<string> {
  const params = new URLSearchParams({ anime, episode });
  const resp = await fetch(`${base}/api/v2/search/episodes?${params}`, { headers: { Accept: "application/json" } });
  if (!resp.ok) return "";
  const data = (await resp.json()) as DandanSearchResponse;
  return pickBestEpisodeId(data?.animes || [], number, season);
}

// fetchDanmaku is a file's danmaku by the name it goes by, [] when there is none.
export async function fetchDanmaku(p: Parsed, prefs: Prefs): Promise<DanmakuItem[]> {
  if (!prefs.danmuEnabled || !p.title) return [];
  try {
    const base = resolveDanmuBase(prefs);
    const { season, number } = p.episode || { season: 0, number: 1 };
    let cid = "";
    if (p.episode) {
      const code = episodeCode(season, number);
      if (season > 1) cid = await searchEpisode(base, `${p.title} 第${season}季`, String(number), season, number);
      cid = cid || (await searchEpisode(base, p.title, String(number), season, number));
      cid = cid || (await searchEpisode(base, `${p.title} ${code}`, code, season, number));
    } else {
      cid = (await searchEpisode(base, p.title, "movie", 0, 1)) || (await searchEpisode(base, p.title, "1", 0, 1));
    }
    if (!cid) return [];
    const resp = await fetch(`${base}/api/v2/comment/${encodeURIComponent(cid)}?withRelated=true`, {
      headers: { Accept: "application/json" },
    });
    if (!resp.ok) return [];
    return parseDandanComments(((await resp.json()) as DandanCommentResponse)?.comments || []);
  } catch {
    return [];
  }
}
