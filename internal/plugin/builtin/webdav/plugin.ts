// MyWebDAV: films and series straight from Alist, OpenList or any WebDAV
// folder, as a poster wall and as the folders themselves.

import {
  Entry,
  enabledServers,
  fileUrl,
  findServer,
  getDraft,
  getPrefs,
  getServers,
  hasPassword,
  listDir,
  listThumbs,
  mediaHeaders,
  removeServer,
  SEC_TMDB_KEY,
  Server,
  setDraft,
  setDraftPassword,
  setDraftUrl,
  setPrefs,
  setServers,
  testAndSave,
} from "./api.ts";
import { fetchDanmaku } from "./danmu.ts";
import {
  coverOf,
  Episode,
  extension,
  getIndex,
  isImage,
  isSubtitle,
  isVideo,
  naturalCompare,
  needsScan,
  parseFolder,
  Parsed,
  restartScan,
  scannedFolders,
  scanStep,
  splitPath,
  stem,
  titleKey,
  Work,
  worksOf,
} from "./library.ts";
import { forgetMeta, keptMeta, loadCredits, loadMeta, Meta, metaKey } from "./tmdb.ts";
import { normalizeBaseUrl } from "mydouyin:kit/http";
import { parseJSON } from "mydouyin:kit/text";

declare const host: {
  kvGet(key: string): string | undefined;
  kvSet(key: string, val: string | null): void;
  secretGet(key: string): string | undefined;
  secretSet(key: string, val: string | null): void;
  cacheGet(key: string, lock?: boolean): string;
  cacheSet(key: string, val: string): void;
  sha256Hex(s: string): string;
  nowMillis(): number;
  episodeLabel(season: number, number: number, name: string): string;
};

const FIRST_SCAN_MS = 8000;
const RESCAN_MS = 3000;
const SERVER_DOWN_MS = 60_000;
const SHELF_CARDS = 18;
const POSTERS_MS = 4000; // a page waits no longer for thumbnails
const POSTERS_PARALLEL = 3;
const KV_PROGRESS = "progress";
const PROGRESS_KEPT = 600;
const PROGRESS_WRITE_MS = 30_000; // a router's flash and a phone's need no write a second
const WATCHED_AT = 0.92;
const MAX_IMAGE_BYTES = 12 << 20; // the host loads no larger picture

// Ids name what they open: w:<server>:<work key>, d:<server>:<folder path>,
// f:<server>:<file path>. A file is an episode's id and its play token.
function parseId(id: string): { kind: string; srv: Server; rest: string } {
  const m = /^([wdf]):([^:]+):([\s\S]*)$/.exec((id || "").trim());
  if (!m) throw new Error("打不开这个条目：" + id);
  return { kind: m[1], srv: findServer(m[2]), rest: m[3] };
}

const workId = (srv: Server, w: Work) => `w:${srv.id}:${w.key}`;
const folderId = (srv: Server, path: string) => `d:${srv.id}:${path}`;
const fileId = (srv: Server, path: string) => `f:${srv.id}:${path}`;

// ---- watch progress ----

interface Progress {
  pos: number;
  dur: number;
  at: number;
  work: string;
  watched?: boolean;
}

function getProgress(): Record<string, Progress> {
  return parseJSON<Record<string, Progress>>(host.kvGet(KV_PROGRESS)) || {};
}

function progressFields(p?: Progress) {
  if (!p) return {};
  return {
    position_sec: p.pos,
    duration_sec: p.dur,
    progress_percent: p.dur > 0 ? Math.min(100, Math.round((p.pos / p.dur) * 1000) / 10) : 0,
    watched: Boolean(p.watched),
  };
}

export async function reportPlayProgress(ev: {
  event: string;
  work_id?: string;
  episode_id?: string;
  episode_token?: string;
  position_sec?: number;
  duration_sec?: number;
}): Promise<void> {
  const id = (ev.episode_token || ev.episode_id || "").trim();
  const pos = ev.position_sec || 0;
  const dur = ev.duration_sec || 0;
  if (!id.startsWith("f:") || ev.event === "start" || pos <= 0) return;
  const all = getProgress();
  const prev = all[id];
  const now = host.nowMillis();
  if (ev.event === "progress" && prev && now - prev.at < PROGRESS_WRITE_MS) return;
  all[id] = { pos, dur: dur || prev?.dur || 0, at: now, work: ev.work_id || id, watched: dur > 0 && pos / dur >= WATCHED_AT };
  const ids = Object.keys(all);
  if (ids.length > PROGRESS_KEPT) {
    ids.sort((a, b) => all[a].at - all[b].at);
    for (const old of ids.slice(0, ids.length - PROGRESS_KEPT)) delete all[old];
  }
  host.kvSet(KV_PROGRESS, JSON.stringify(all));
}

// ---- cards ----

function sizeLabel(bytes: number): string {
  if (bytes >= 1 << 30) return `${(bytes / (1 << 30)).toFixed(1)} GB`;
  return bytes > 0 ? `${Math.max(1, Math.round(bytes / (1 << 20)))} MB` : "";
}

function resolutionLabel(name: string): string {
  if (/2160p|\b4k\b|uhd/i.test(name)) return "4K";
  const m = /(1080|720|480)[pi]/i.exec(name);
  return m ? m[1] + "P" : "";
}

function workCard(srv: Server, w: Work, meta?: Meta) {
  const res = resolutionLabel(w.episodes[0].files[0]);
  const remarks = w.series ? `共 ${w.episodes.length} 集` : res || sizeLabel(w.episodes[0].sizes[0]);
  return {
    id: workId(srv, w),
    work_id: workId(srv, w),
    title: meta?.title || w.title,
    tooltip: splitPath(w.episodes[0].files[0]).name,
    content_kind: w.series ? "series" : "movie",
    kind_label: w.series ? "剧集" : "电影",
    year: w.year || meta?.year || 0,
    poster_url: meta?.poster || "",
    backdrop_url: meta?.backdrop || "",
    description: meta?.overview || "",
    score: meta?.score ? meta.score.toFixed(1) : "",
    remarks,
    playable: true,
    cover_aspect: "2:3",
    badges: res ? [{ text: res, position: "top_left" }] : undefined,
  };
}

function fileCard(srv: Server, path: string, size: number, p?: Progress) {
  const { name } = splitPath(path);
  return {
    id: fileId(srv, path),
    title: stem(name),
    tooltip: name,
    content_kind: "video",
    remarks: [extension(name).toUpperCase(), sizeLabel(size)].filter((s) => s !== "").join(" · "),
    playable: true,
    cover_aspect: "16:9",
    ...progressFields(p),
  };
}

function imageCard(srv: Server, path: string, size: number) {
  const { name } = splitPath(path);
  return {
    id: fileId(srv, path),
    title: stem(name),
    tooltip: name,
    content_kind: "gallery",
    remarks: [extension(name).toUpperCase(), sizeLabel(size)].filter((s) => s !== "").join(" · "),
    cover_aspect: "16:9",
  };
}

// imageHeaders sign in for a picture on one of the servers, as mediaHeaders do
// for a video. Its address stays without the password.
export function imageHeaders(url: string): Record<string, string> {
  const srv = getServers().find((s) => url.startsWith(s.url + "/"));
  return srv ? mediaHeaders(srv) : {};
}

// Filmed is a card and the video it is of, with the picture kept beside that.
type Filmed<T> = { card: T; srv: Server; path: string; cover?: string };

// withPosters gives the cards TMDB has no poster for what a folder's cards
// show: the picture kept beside the video, else the drive's own thumbnail,
// asked for a folder at a time.
async function withPosters<T extends object>(items: Filmed<T>[]) {
  const posterOf = (card: T) => (card as { poster_url?: string }).poster_url;
  const folders = new Map<string, { srv: Server; dir: string; thumbs: Record<string, string> }>();
  const folderOf = (it: Filmed<T>) => it.srv.id + splitPath(it.path).dir;
  for (const it of items) {
    if (!posterOf(it.card) && !it.cover) folders.set(folderOf(it), { srv: it.srv, dir: splitPath(it.path).dir, thumbs: {} });
  }
  const queue = [...folders.values()];
  const deadline = host.nowMillis() + POSTERS_MS;
  const load = async () => {
    const f = queue.shift();
    if (f && host.nowMillis() < deadline) f.thumbs = await listThumbs(f.srv, f.dir);
  };
  await load(); // alone, as it may sign in
  await Promise.all(
    Array.from({ length: POSTERS_PARALLEL }, async () => {
      while (queue.length > 0) await load();
    }),
  );
  return items.map((it) => ({
    ...it.card,
    poster_url:
      posterOf(it.card) || (it.cover ? fileUrl(it.srv, it.cover) : folders.get(folderOf(it))!.thumbs[splitPath(it.path).name] || ""),
  }));
}

function filmed<T>(card: T, srv: Server, ep: Episode): Filmed<T> {
  return { card, srv, path: ep.files[0], cover: ep.cover };
}

type Placed = { srv: Server; work: Work };

function allWorks(): Placed[] {
  const placed = enabledServers().flatMap((srv) => worksOf(srv).map((work) => ({ srv, work })));
  return placed.sort((a, b) => b.work.mtime - a.work.mtime);
}

async function workCards(placed: Placed[]) {
  const metas = await loadMeta(placed.map((p) => p.work), getPrefs());
  return withPosters(placed.map(({ srv, work }) => filmed(workCard(srv, work, metas[metaKey(work)]), srv, work.episodes[0])));
}

// ---- browsing ----

export async function channels() {
  const home = { id: "home", title: "首页", kind: "shelves" };
  if (enabledServers().length === 0) return [home];
  return [
    home,
    ...["series", "movies", "folders"].map((id, i) => ({
      id, title: ["剧集", "电影", "文件夹"][i], kind: "grid",
      cardAspect: id === "folders" ? "16:9" : "2:3",
      filters: [{ key: "sort", label: "排序", options: sortOptions(id) }],
    })),
  ];
}

function sortOptions(list: string) {
  const labels: Record<string, string> = {
    name: "名称升序", name_desc: "名称降序", updated: "修改时间↓", oldest: "修改时间↑",
    folder: "按文件夹", year: "年份", score: "评分",
  };
  const values = list === "folders" ? ["name", "name_desc", "updated", "oldest"]
    : ["updated", "oldest", "name", "name_desc", "folder", "year", "score"];
  const saved = host.kvGet("sort:" + list);
  if (saved && values.includes(saved)) values.unshift(...values.splice(values.indexOf(saved), 1));
  return values.map((value) => ({ value, label: labels[value] }));
}

function sortWorks(works: Placed[], sort: string, metas: Record<string, Meta>) {
  const title = (p: Placed) => metas[metaKey(p.work)]?.title || p.work.title;
  const dir = (p: Placed) => p.srv.name + splitPath(p.work.episodes[0].files[0]).dir;
  const score = (p: Placed) => metas[metaKey(p.work)]?.score || 0;
  works.sort((a, b) => {
    let delta = 0;
    switch (sort) {
      case "updated": delta = b.work.mtime - a.work.mtime; break;
      case "oldest": delta = a.work.mtime - b.work.mtime; break;
      case "folder": delta = naturalCompare(dir(a), dir(b)); break;
      case "year": delta = b.work.year - a.work.year; break;
      case "score": delta = score(b) - score(a); break;
    }
    return delta || (sort === "name_desc" ? -1 : 1) * naturalCompare(title(a), title(b));
  });
}

// scanLibrary goes on with every server's scan for a while and tells whether
// one is still unfinished. A server that is away is left alone for a minute.
async function scanLibrary(): Promise<boolean> {
  host.cacheGet("scan", true); // one page scans at a time
  let unfinished = false;
  let failure: unknown = null;
  for (const srv of enabledServers()) {
    if (!needsScan(srv) || host.nowMillis() - Number(host.cacheGet("down:" + srv.id)) < SERVER_DOWN_MS) continue;
    const index = getIndex(srv);
    try {
      const budget = !index || index.partial ? FIRST_SCAN_MS : RESCAN_MS;
      if (!(await scanStep(srv, host.nowMillis() + budget))) unfinished = true;
    } catch (e) {
      host.cacheSet("down:" + srv.id, String(host.nowMillis()));
      if (!getIndex(srv)?.dirs.length) failure = new Error(`连不上「${srv.name}」：${e instanceof Error ? e.message : e}`);
    }
    if (unfinished) break;
  }
  if (failure && allWorks().length === 0) throw failure;
  return unfinished;
}

function resumeCards(): Filmed<object>[] {
  const all = getProgress();
  const servers = new Map(enabledServers().map((s) => [s.id, s]));
  const metas = keptMeta();
  const seen = new Set<string>();
  const cards: Filmed<object>[] = [];
  for (const [id, p] of Object.entries(all).sort((a, b) => b[1].at - a[1].at)) {
    const srv = servers.get(id.split(":")[1]);
    if (!srv || seen.has(p.work)) continue;
    seen.add(p.work); // only the last episode of a series
    if (p.watched) continue;
    const path = id.slice(`f:${srv.id}:`.length);
    const card = fileCard(srv, path, 0, p);
    const work = p.work.startsWith("w:") ? worksOf(srv).find((w) => workId(srv, w) === p.work) : undefined;
    const ep = work?.episodes.find((e) => e.files.includes(path));
    if (!work || !ep) {
      cards.push({ card, srv, path });
      continue;
    }
    const meta = metas[metaKey(work)];
    const episode = {
      ...workCard(srv, work, meta),
      tooltip: card.tooltip,
      ...progressFields(p),
      poster_url: meta?.backdrop || meta?.poster || "",
      cover_aspect: "16:9",
      remarks: work.series ? host.episodeLabel(ep.season, ep.number, ep.name) : "",
    };
    cards.push({ card: episode, srv, path, cover: ep.cover });
  }
  return cards;
}

export async function homeFeed(cursor: string) {
  if (enabledServers().length === 0) return { sections: [], has_more: false };
  const unfinished = await scanLibrary();
  const works = allWorks();
  const series = works.filter((p) => p.work.series);
  const movies = works.filter((p) => !p.work.series);
  const metas = keptMeta();
  const seriesOrder = sortOptions("series")[0];
  const movieOrder = sortOptions("movies")[0];
  sortWorks(series, seriesOrder.value, metas);
  sortWorks(movies, movieOrder.value, metas);
  const cards = await workCards([...series.slice(0, SHELF_CARDS), ...movies.slice(0, SHELF_CARDS)]);
  const seriesShown = Math.min(series.length, SHELF_CARDS);
  const sections = [
    { id: "resume", title: "继续观看", more: "resume", card_aspect: "16:9", cards: cursor ? [] : await withPosters(resumeCards().slice(0, SHELF_CARDS)) },
    { id: "series", title: `剧集 · ${seriesOrder.label}`, more: "series", card_aspect: "2:3", cards: cards.slice(0, seriesShown) },
    { id: "movies", title: `电影 · ${movieOrder.label}`, more: "movies", card_aspect: "2:3", cards: cards.slice(seriesShown) },
  ].filter((s) => s.cards.length > 0);
  // The next page of an unfinished library is the rest of its scan.
  const scanned = enabledServers().reduce((n, srv) => n + scannedFolders(srv), 0);
  return { sections, has_more: unfinished, next_cursor: unfinished ? `scan:${scanned}` : "" };
}

function paged<T>(items: T[], page: number, limit: number): { items: T[]; page: number; has_more: boolean } {
  const start = (page - 1) * limit;
  return { items: items.slice(start, start + limit), page, has_more: start + limit < items.length };
}

async function folderCards(srv: Server, path: string, sort: string) {
  const all = await listDir(srv, path);
  const images = all.filter((e) => !e.dir && isImage(e.name)).map((e) => e.name);
  const covers = new Map(all.filter((e) => !e.dir && isVideo(e.name)).map((e) => [e.name, coverOf(e.name, images)]));
  const thumbs = images.length > 0 || covers.size > 0 ? await listThumbs(srv, path) : {};
  const folderPosters = new Map<string, string>();
  if (all.some((e) => e.dir)) {
    for (const [dir, files] of getIndex(srv)?.dirs || []) {
      if (splitPath(dir).dir !== path) continue;
      const art = files.find((f) => f[3] && /^(poster|folder|cover)\./i.test(f[3]))?.[3] || files.find((f) => f[3])?.[3];
      if (art) folderPosters.set(dir, fileUrl(srv, `${dir}/${art}`));
    }
  }
  const shown = [...covers.values()]; // on their video's card, not as cards of their own
  const entries = all.filter((e) => (e.dir ? !/^[.@#$]/.test(e.name) : covers.has(e.name) || (isImage(e.name) && !shown.includes(e.name))));
  entries.sort(
    (a, b) =>
      Number(b.dir) - Number(a.dir) ||
      (sort === "updated" ? b.mtime - a.mtime : sort === "oldest" ? a.mtime - b.mtime : 0) ||
      (sort === "name_desc" ? -1 : 1) * naturalCompare(a.name, b.name),
  );
  const progress = getProgress();
  return entries.map((e) => {
    const child = `${path}/${e.name}`;
    if (covers.has(e.name)) {
      const cover = covers.get(e.name);
      const poster_url = thumbs[cover || e.name] || (cover ? fileUrl(srv, `${path}/${cover}`) : "");
      return { ...fileCard(srv, child, e.size, progress[fileId(srv, child)]), poster_url };
    }
    if (!e.dir) {
      const poster_url = thumbs[e.name] || (e.size <= MAX_IMAGE_BYTES ? fileUrl(srv, child) : "");
      return { ...imageCard(srv, child, e.size), poster_url };
    }
    return {
      id: folderId(srv, child), title: e.name, tooltip: e.name, content_kind: "list", remarks: "文件夹", cover_aspect: "16:9",
      poster_url: folderPosters.get(child) || thumbs[e.name],
    };
  });
}

export async function browseCatalog(q: {
  query?: string;
  kind?: string;
  sort?: string;
  page?: number;
  limit?: number;
  filters?: Record<string, string>;
}) {
  const page = Math.max(1, q?.page || 1);
  const limit = Math.max(1, Math.min(100, q?.limit || 24));
  const list = q?.filters?.list || q?.kind || "";
  let sort = q?.filters?.sort || q?.sort || "";
  const term = titleKey(q?.query || "");
  const channel = list.startsWith("d:") ? "folders" : list;
  if (!term && ["folders", "movies", "series"].includes(channel)) {
    const options = sortOptions(channel);
    if (!options.some((o) => o.value === sort)) sort = options[0].value;
    else if (page === 1 && sort !== options[0].value) host.kvSet("sort:" + channel, sort);
  }

  if (!term && (list === "folders" || list.startsWith("d:"))) {
    const servers = enabledServers();
    let cards;
    if (list === "folders" && servers.length !== 1) {
      cards = servers.map((s) => ({ id: folderId(s, ""), title: s.name, content_kind: "list", remarks: new URL(s.url).host }));
    } else {
      const { srv, rest } = list === "folders" ? { srv: servers[0], rest: "" } : parseId(list);
      cards = await folderCards(srv, rest, sort);
    }
    const p = paged(cards as unknown[], page, limit);
    return { cards: p.items, page, has_more: p.has_more, card_aspect: "16:9" };
  }
  if (!term && list === "resume") {
    const p = paged(resumeCards(), page, limit);
    return { cards: await withPosters(p.items), page, has_more: p.has_more, card_aspect: "16:9" };
  }

  const metas = keptMeta();
  let works = allWorks();
  if (term) works = works.filter(({ work }) => matches(work, metas[metaKey(work)], term));
  else if (list === "series" || list === "movies") works = works.filter(({ work }) => work.series === (list === "series"));
  if (sort) sortWorks(works, sort, metas);
  const p = paged(works, page, limit);
  return { cards: await workCards(p.items), page, has_more: p.has_more, card_aspect: "2:3" };
}

// A search finds a title, TMDB's name for it, or a file.
function matches(w: Work, meta: Meta | undefined, term: string): boolean {
  if (titleKey(w.title).includes(term) || titleKey(meta?.title || "").includes(term)) return true;
  return w.episodes.some((e) => e.files.some((f) => titleKey(splitPath(f).name).includes(term)));
}

export async function suggest(prefix: string) {
  const term = titleKey(prefix || "");
  if (!term) return [];
  const metas = keptMeta();
  return allWorks()
    .filter(({ work }) => matches(work, metas[metaKey(work)], term))
    .slice(0, 10)
    .map(({ srv, work }) => ({
      label: metas[metaKey(work)]?.title || work.title,
      subtitle: [work.series ? "剧集" : "电影", work.year || ""].filter((s) => s !== "").join(" · "),
      variant_id: workId(srv, work),
      playable: true,
    }));
}

// ---- detail and playback ----

function findWork(srv: Server, key: string): Work {
  const work = worksOf(srv).find((w) => w.key === key);
  if (!work) throw new Error("媒体库里已经没有这部影片了，文件可能被移动或删除");
  return work;
}

// A file opened from a folder goes on with the videos beside it.
async function siblings(srv: Server, path: string): Promise<Entry[]> {
  const videos = (await listDir(srv, splitPath(path).dir)).filter((e) => !e.dir && isVideo(e.name));
  return videos.sort((a, b) => naturalCompare(a.name, b.name));
}

export async function detail(id: string) {
  const { kind, srv, rest } = parseId(id);
  if (kind === "w") {
    const work = findWork(srv, rest);
    const prefs = getPrefs();
    const meta = (await loadMeta([work], prefs))[metaKey(work)];
    const credits = await loadCredits(work, meta, prefs);
    const [posted] = await withPosters([filmed(workCard(srv, work, meta), srv, work.episodes[0])]);
    const card = {
      ...posted,
      genres: credits?.genres,
      area: credits?.area,
      directors: credits?.directors,
      actors: credits?.actors,
    };
    const count = work.episodes.length;
    return {
      card,
      description: card.description || splitPath(work.episodes[0].files[0]).dir,
      current_episode_count: count,
      total_episode_count: count,
      episode_progress_text: work.series ? `共 ${count} 集` : "",
    };
  }
  if (kind !== "f") throw new Error("这是一个文件夹，请从「文件夹」里打开");
  const { dir, name } = splitPath(rest);
  const files = (await listDir(srv, dir)).filter((e) => !e.dir);
  const entry = files.find((e) => e.name === name);
  if (!entry) throw new Error("文件不在这个文件夹里了，可能被移动或删除");
  if (isImage(name)) return { card: imageCard(srv, rest, entry.size), images: [{ url: fileUrl(srv, rest) }], description: rest };
  const cover = coverOf(name, files.map((e) => e.name).filter(isImage));
  const [card] = await withPosters([{ card: fileCard(srv, rest, entry.size, getProgress()[id]), srv, path: rest, cover: cover && `${dir}/${cover}` }]);
  return { card, description: rest };
}

function seasonName(ep: Episode, series: boolean): string {
  if (!series) return "正片";
  return ep.season === 0 ? "特别篇" : `第 ${ep.season} 季`;
}

export async function allEpisodes(id: string) {
  const { kind, srv, rest } = parseId(id);
  const progress = getProgress();
  if (kind === "w") {
    const work = findWork(srv, rest);
    return work.episodes.map((ep) => {
      const token = fileId(srv, ep.files[0]);
      return {
        id: token,
        number: ep.number,
        track: seasonName(ep, work.series),
        key: work.series ? `S${ep.season}E${ep.number}` : "movie",
        title: work.series ? host.episodeLabel(ep.season, ep.number, ep.name) : "正片",
        token,
        playback_count: ep.files.length,
        ...progressFields(progress[token]),
      };
    });
  }
  const { dir } = splitPath(rest);
  return (await siblings(srv, rest)).map((e, i) => {
    const token = fileId(srv, `${dir}/${e.name}`);
    return { id: token, number: i + 1, title: stem(e.name), token, ...progressFields(progress[token]) };
  });
}

export async function episodes(id: string, offset: number, limit: number) {
  const all = await allEpisodes(id);
  const start = Math.max(0, offset || 0);
  const size = Math.max(1, limit || 50);
  return {
    episodes: all.slice(start, start + size),
    offset: start,
    limit: size,
    total_count: all.length,
    has_more: start + size < all.length,
  };
}

const SUBTITLE_LANGS: Array<{ lang: string; label: string; re: RegExp }> = [
  { lang: "zh-Hant", label: "繁体中文", re: /(^|[._\-\[( ])(cht|tc|big5|zh[-_]?(hant|tw|hk))([._\-\]) ]|$)|繁/i },
  { lang: "zh-Hans", label: "简体中文", re: /(^|[._\-\[( ])(chs|sc|gb|zh[-_]?(hans|cn)|zho?|chi)([._\-\]) ]|$)|简|中/i },
  { lang: "en", label: "英语", re: /(^|[._\-\[( ])(en|eng|english)([._\-\]) ]|$)|英/i },
  { lang: "ja", label: "日语", re: /(^|[._\-\[( ])(ja|jp|jpn)([._\-\]) ]|$)|日/i },
];

// subtitlesFor are the subtitle files that go with a video: those that begin
// with its name, else those of the same episode, or all beside a lone film.
function subtitlesFor(srv: Server, dir: string, video: string, entries: Entry[], subLang: string) {
  const subs = entries.filter((e) => !e.dir && isSubtitle(e.name)).sort((a, b) => naturalCompare(a.name, b.name));
  const videos = entries.filter((e) => !e.dir && isVideo(e.name));
  const base = stem(video).toLowerCase();
  let matched = subs.filter((s) => s.name.toLowerCase().startsWith(base));
  if (matched.length === 0 && videos.length === 1) matched = subs;
  if (matched.length === 0) {
    const names = videos.map((v) => v.name);
    const ep = parseFolder(dir, names)[names.indexOf(video)]?.episode;
    const parsed = parseFolder(dir, subs.map((s) => s.name));
    matched = ep ? subs.filter((_, i) => parsed[i].episode?.season === ep.season && parsed[i].episode?.number === ep.number) : [];
  }
  const tracks = matched.map((s) => {
    const own = stem(s.name);
    const suffix = own.toLowerCase().startsWith(base) ? own.slice(base.length) : own;
    const lang = SUBTITLE_LANGS.find((l) => l.re.test(suffix));
    return {
      id: "sub:" + s.name,
      label: `${lang?.label || suffix.replace(/^[._\- ]+/, "") || "外挂字幕"} · ${extension(s.name).toUpperCase()}`,
      lang: lang?.lang || "",
      format: extension(s.name),
      url: fileUrl(srv, `${dir}/${s.name}`),
      default: false,
    };
  });
  if (subLang !== "off" && tracks.length > 0) {
    // One without a language is most likely the only one there is.
    const best =
      tracks.find((t) => t.lang === subLang) ||
      tracks.find((t) => t.lang.slice(0, 2) === subLang.slice(0, 2)) ||
      tracks.find((t) => t.lang === "");
    if (best) best.default = true;
  }
  return tracks;
}

function urlKind(name: string): string {
  const ext = extension(name);
  if (ext === "m4v") return "mp4";
  return ext === "m2ts" || ext === "mts" ? "ts" : ext;
}

async function resolve(token: string) {
  const { kind, srv, rest: path } = parseId(token);
  if (kind !== "f") throw new Error("缺少要播放的文件");
  const { dir, name } = splitPath(path);
  const works = worksOf(srv);
  const work = works.find((w) => w.episodes.some((e) => e.files.includes(path)));
  const at = work ? work.episodes.findIndex((e) => e.files.includes(path)) : -1;
  const ep = work?.episodes[at];
  const entries = await listDir(srv, dir);
  const prefs = getPrefs();

  // The file asked for first, then the episode's other versions.
  const files = [path, ...(ep?.files.filter((f) => f !== path) || [])];
  const lines = files.map((f, i) => {
    const file = splitPath(f);
    const size = ep ? ep.sizes[ep.files.indexOf(f)] : entries.find((e) => e.name === name)?.size || 0;
    const quality = [resolutionLabel(f), extension(file.name).toUpperCase(), sizeLabel(size)].filter((s) => s !== "").join(" · ");
    const providerId = "file:" + host.sha256Hex(f).slice(0, 8);
    return {
      id: providerId,
      provider_id: providerId,
      label: `原片直连 · ${quality}`,
      url: fileUrl(srv, f),
      url_kind: urlKind(file.name),
      preference_weight: 100 - i,
      quality,
      subtitles: file.dir === dir ? subtitlesFor(srv, dir, file.name, entries, prefs.subLang) : [],
    };
  });

  let order: string[];
  if (work?.series) order = work.episodes.map((e) => e.files[0]);
  else order = (await siblings(srv, path)).map((e) => `${dir}/${e.name}`);
  const pos = work?.series ? at : order.indexOf(path);
  const neighbour = (i: number) => (work && !work.series) || !order[i] ? "" : fileId(srv, order[i]);

  return {
    lines,
    displayName: work ? (work.series ? `${work.title} ${host.episodeLabel(ep!.season, ep!.number, ep!.name)}` : work.title) : stem(name),
    number: ep?.number || 1,
    prev: neighbour(pos - 1),
    next: neighbour(pos + 1),
    headers: mediaHeaders(srv),
    progress: getProgress()[token],
    subLang: prefs.subLang,
  };
}

export async function resolveEpisode(token: string) {
  const r = await resolve(token);
  return {
    episode_id: token,
    episode_token: token,
    display_name: r.displayName,
    episode_number: r.number,
    prev_episode_token: r.prev,
    next_episode_token: r.next,
    lines: r.lines,
  };
}

export async function resolvePlayable(token: string, preferredProviderID: string) {
  const r = await resolve(token);
  const line = r.lines.find((l) => l.provider_id === preferredProviderID) || r.lines[0];
  return {
    stream_url: line.url,
    url_kind: line.url_kind,
    provider_id: line.provider_id,
    label: line.label,
    headers: r.headers,
    episode_id: token,
    episode_token: token,
    display_name: r.displayName,
    next_episode_token: r.next,
    lines: r.lines,
    subtitles: line.subtitles,
    subtitle_lang: r.subLang,
    resume_position_sec: r.progress && !r.progress.watched ? r.progress.pos : 0,
    duration_sec: r.progress?.dur || 0,
  };
}

export async function danmaku(id: string) {
  const { srv, rest: path } = parseId(id);
  const work = worksOf(srv).find((w) => w.episodes.some((e) => e.files.includes(path)));
  let parsed: Parsed;
  if (work) {
    const ep = work.episodes.find((e) => e.files.includes(path))!;
    parsed = { title: keptMeta()[metaKey(work)]?.title || work.title, year: work.year, episode: work.series ? ep : undefined };
  } else {
    const { dir, name } = splitPath(path);
    const names = (await siblings(srv, path)).map((e) => e.name);
    parsed = parseFolder(dir, names)[names.indexOf(name)];
  }
  return parsed ? fetchDanmaku(parsed, getPrefs()) : [];
}

// ---- settings ----

export async function authStatus() {
  const servers = enabledServers();
  return servers.length > 0
    ? { signed_in: true, user_id: servers[0].id, nickname: servers.map((s) => s.name).join("、") }
    : { signed_in: false };
}

export async function logout() {
  for (const srv of getServers()) removeServer(srv.id);
  host.cacheSet("", "");
}

function serverBadge(srv: Server): string {
  const index = getIndex(srv);
  if (!index) return "未整理";
  return index.partial ? "整理中" : `${worksOf(srv).length} 部`;
}

export function settingsSchema() {
  const servers = getServers();
  const draft = getDraft();
  const prefs = getPrefs();
  const editing = servers.find((s) => s.id === draft.id);
  const savedPassword = hasPassword();
  const hasTmdbKey = Boolean(host.secretGet(SEC_TMDB_KEY));
  const sections: Array<Record<string, unknown>> = [];

  if (servers.length > 0) {
    sections.push({
      id: "servers",
      title: "已添加的服务器",
      fields: [
        {
          key: "servers",
          kind: "list",
          label: "服务器",
          action_id: "manage_servers",
          items: servers.map((s) => ({
            id: s.id,
            title: s.name,
            subtitle: [s.url, ...s.roots.filter((r) => r !== "")].join(" · "),
            badge: serverBadge(s),
            enabled: s.enabled,
            has_toggle: true,
            removable: true,
          })),
        },
        {
          key: "rescan",
          kind: "button",
          label: "媒体库整理",
          description: "每 12 小时在打开首页时自动更新一次；刚传了新片可以立即整理",
          action_id: "rescan",
          button_label: "立即重新整理",
        },
      ],
    });
  }

  const form: Array<Record<string, unknown>> = [];
  if (servers.length > 0) {
    form.push({
      key: "edit_server",
      kind: "select",
      label: "添加或修改",
      value: draft.id || "",
      action_id: "edit_server",
      options: [{ value: "", label: "添加新服务器" }, ...servers.map((s) => ({ value: s.id, label: `修改「${s.name}」` }))],
    });
  }
  form.push(
    {
      key: "name",
      kind: "text",
      label: "名称（可选）",
      placeholder: "家里的 Alist",
      value: draft.name || "",
      action_id: "set_name",
    },
    {
      key: "server_url",
      kind: "text",
      label: "服务器地址",
      description: "Alist / OpenList 填网页地址即可，会自动找到 /dav；群晖、坚果云等填 WebDAV 地址",
      placeholder: "http://192.168.1.1:5244",
      value: draft.url || "",
      action_id: "set_server_url",
    },
    {
      key: "username",
      kind: "text",
      label: "用户名",
      placeholder: "Alist 用户要开「WebDAV 读取」权限",
      value: draft.username || "",
      action_id: "set_username",
    },
    {
      key: "password",
      kind: "password",
      label: "密码",
      placeholder: savedPassword ? "已保存密码（留空则保持不变）" : "WebDAV 密码或应用密码",
      value: "",
      has_secret: savedPassword,
      badge: savedPassword ? "已保存" : "",
      action_id: "set_password",
    },
    {
      key: "roots",
      kind: "text",
      label: "影视目录（可选）",
      description: "只整理这些目录，多个用逗号分开；留空整理全部。网盘很大时建议填写。放有 .nomedia 文件的文件夹不进影视库，仍可在「文件夹」里浏览",
      placeholder: "/电影, /剧集",
      value: draft.roots || "",
      action_id: "set_roots",
    },
    {
      key: "test_and_save",
      kind: "button",
      label: "连接验证",
      description: "连接成功并能读出目录后才会保存",
      action_id: "test_and_save",
      button_label: "测试并保存",
    },
  );
  sections.push(
    { id: "connection", title: editing ? `修改「${editing.name}」` : "添加 Alist / WebDAV", description: "密码单独保存，不写入明文配置，只发给这台服务器", fields: form },
    {
      id: "playback",
      title: "播放",
      fields: [
        {
          key: "sub_lang",
          kind: "select",
          label: "默认字幕语言",
          description: "自动加载与视频同目录的 SRT / ASS / VTT 字幕",
          value: prefs.subLang,
          action_id: "set_sub_lang",
          options: [
            { value: "zh-Hans", label: "简体中文" },
            { value: "zh-Hant", label: "繁体中文" },
            { value: "en", label: "英语" },
            { value: "off", label: "关闭" },
          ],
        },
      ],
    },
    {
      id: "enhancements",
      title: "海报与弹幕",
      fields: [
        {
          key: "tmdb_key",
          kind: "password",
          label: "TMDB API 密钥（可选）",
          description: "填写后自动匹配影视海报、简介和评分。也可在视频旁放同名图片或 poster.jpg、folder.jpg、cover.jpg，重新整理后显示。Alist / OpenList 可提供缩略图，普通 WebDAV 不自动截帧。",
          placeholder: hasTmdbKey ? "已保存 TMDB 密钥（留空不变）" : "填写 TMDB API Key",
          value: "",
          has_secret: hasTmdbKey,
          badge: hasTmdbKey ? "已保存" : "",
          action_id: "set_tmdb_key",
        },
        {
          key: "tmdb_api_base",
          kind: "text",
          label: "TMDB 接口地址（可选）",
          description: "连不上官方接口时填写反代地址",
          placeholder: "https://api.themoviedb.org",
          value: prefs.tmdbApiBase,
          action_id: "set_tmdb_api_base",
        },
        {
          key: "danmu_enabled",
          kind: "toggle",
          label: "启用弹幕匹配",
          description: "按片名和集数从弹弹play 或自建 danmu_api 匹配弹幕",
          bool_value: prefs.danmuEnabled,
          action_id: "set_danmu_enabled",
        },
        {
          key: "danmu_api",
          kind: "text",
          label: "自定义弹幕源（可选）",
          placeholder: "https://api.dandanplay.net",
          value: prefs.danmuApi,
          action_id: "set_danmu_api",
        },
      ],
    },
  );

  const on = enabledServers();
  return {
    title: "MyWebDAV 设置",
    status: on.length > 0 ? `已连接 ${on.length} 台服务器 · ${allWorks().length} 部影视` : "还没有服务器，填写下面的地址并点「测试并保存」",
    status_tone: on.length > 0 ? "ok" : "warn",
    sections,
  };
}

function result(message: string, reload = false) {
  return { message, reload, schema: settingsSchema() };
}

const DRAFT_FIELDS: Record<string, "name" | "username" | "roots"> = {
  set_name: "name",
  set_username: "username",
  set_roots: "roots",
};

export async function callAction(actionId: string, payload: Record<string, string>) {
  const data = payload || {};
  const value = (data.value ?? "").trim();
  const draftField = DRAFT_FIELDS[actionId];
  if (draftField) {
    setDraft({ ...getDraft(), [draftField]: value });
    return result("已暂存，点「测试并保存」生效");
  }

  switch (actionId) {
    case "set_server_url":
      setDraftUrl(value);
      return result("已暂存服务器地址，点「测试并保存」生效");
    case "set_password":
      if (data.value) setDraftPassword(data.value);
      return result("已暂存密码，点「测试并保存」生效");
    case "edit_server": {
      setDraft(null);
      const srv = getServers().find((s) => s.id === value);
      if (srv) setDraft({ id: srv.id, name: srv.name, url: srv.url, username: srv.username, roots: srv.roots.filter((r) => r).join(", ") });
      return result(srv ? `正在修改「${srv.name}」` : "填写新服务器");
    }
    case "test_and_save": {
      const srv = await testAndSave(data);
      host.cacheSet("", "");
      restartScan(srv);
      const done = await scanStep(srv, host.nowMillis() + FIRST_SCAN_MS);
      const found = worksOf(srv).length;
      return result(
        done ? `已连接「${srv.name}」，整理出 ${found} 部影视` : `已连接「${srv.name}」，先整理出 ${found} 部，其余在首页继续整理`,
        true,
      );
    }
    case "manage_servers": {
      const servers = getServers();
      const srv = servers.find((s) => s.id === data.item_id);
      if (!srv) throw new Error("没有找到这台服务器");
      if (data.op === "remove") {
        removeServer(srv.id);
        if (getDraft().id === srv.id) setDraft(null);
        return result(`已移除「${srv.name}」`, true);
      }
      srv.enabled = data.enabled === "true";
      setServers(servers);
      return result(`${srv.enabled ? "已启用" : "已停用"}「${srv.name}」`, true);
    }
    case "rescan": {
      let unfinished = false;
      const servers = enabledServers();
      for (const srv of servers) {
        restartScan(srv);
        if (!(await scanStep(srv, host.nowMillis() + FIRST_SCAN_MS / servers.length))) unfinished = true;
      }
      return result(unfinished ? "已开始整理，其余在打开首页时继续" : `整理完成，共 ${allWorks().length} 部影视`, true);
    }
    case "set_sub_lang":
      setPrefs({ ...getPrefs(), subLang: value || "zh-Hans" });
      return result("已更新默认字幕语言");
    case "set_danmu_enabled": {
      const on = (data.value ?? data.enabled ?? data.bool_value) === "true";
      setPrefs({ ...getPrefs(), danmuEnabled: on });
      return result(on ? "已启用弹幕匹配" : "已关闭弹幕匹配");
    }
    case "set_danmu_api":
      setPrefs({ ...getPrefs(), danmuApi: value ? normalizeBaseUrl(value).baseUrl : "" });
      return result(value ? "已设置自定义弹幕源" : "已恢复默认弹幕源");
    case "set_tmdb_api_base":
      setPrefs({ ...getPrefs(), tmdbApiBase: value ? normalizeBaseUrl(value).baseUrl : "" });
      forgetMeta();
      return result(value ? "已设置 TMDB 接口地址" : "已恢复 TMDB 官方接口", true);
    case "set_tmdb_key":
      host.secretSet(SEC_TMDB_KEY, value || null);
      forgetMeta();
      return result(value ? "已保存 TMDB 密钥，首页会自动补全海报" : "已清除 TMDB 密钥", true);
  }
  throw new Error(`不支持的操作：${actionId}`);
}
