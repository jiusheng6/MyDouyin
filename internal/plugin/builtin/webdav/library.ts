// The library of a server: a scan of its folders, and the films and series
// their file names tell of.

import { parseJSON } from "mydouyin:kit/text";
import { DavError, Entry, listDir, Server } from "./api.ts";

declare const host: {
  kvGet(key: string): string | undefined;
  kvSet(key: string, val: string | null): void;
  cacheGet(key: string): string;
  cacheSet(key: string, val: string): void;
  nowMillis(): number;
};

const VIDEO_EXT = /\.(mp4|m4v|mkv|mov|webm|ts|m2ts|mts|flv|avi)$/i;
const IMAGE_EXT = /\.(jpe?g|png|webp|gif|heic)$/i;
const SUBTITLE_EXT = /\.(srt|ass|ssa|vtt)$/i;
const RESCAN_AFTER_MS = 12 * 3600_000;
// Few at a time: behind Alist each listing may be a cloud drive's API call,
// and a router serves the video meanwhile.
const SCAN_PARALLEL = 3;
const MAX_FOLDERS = 5000;
const MAX_FILES = 20000;

type FileRow = [name: string, size: number, mtimeSec: number, cover?: string];

export interface Index {
  at: number;
  partial?: boolean; // of a first scan still under way
  dirs: Array<[path: string, files: FileRow[]]>;
}

interface Scan {
  queue: string[];
  dirs: Index["dirs"];
  seen: number;
  files: number;
}

export interface Episode {
  season: number; // 0 for specials
  number: number;
  name: string;
  files: string[]; // paths, one per version, the largest first
  sizes: number[];
  cover?: string; // the path of the picture kept beside one of them
}

export interface Work {
  key: string;
  title: string;
  year: number;
  series: boolean;
  mtime: number; // sec, of its newest file
  episodes: Episode[];
}

export interface Parsed {
  title: string;
  year: number;
  episode?: { season: number; number: number; name: string };
}

export function isVideo(name: string): boolean {
  return VIDEO_EXT.test(name);
}

export function isImage(name: string): boolean {
  return IMAGE_EXT.test(name);
}

export function isSubtitle(name: string): boolean {
  return SUBTITLE_EXT.test(name);
}

export function stem(name: string): string {
  return name.replace(/\.[a-z0-9]{2,4}$/i, "");
}

export function extension(name: string): string {
  return (/\.([a-z0-9]{2,4})$/i.exec(name)?.[1] || "").toLowerCase();
}

export function splitPath(path: string): { dir: string; name: string } {
  const i = path.lastIndexOf("/");
  return { dir: path.slice(0, i), name: path.slice(i + 1) };
}

export function naturalCompare(a: string, b: string): number {
  const x = a.toLowerCase().match(/\d+|\D+/g) || [];
  const y = b.toLowerCase().match(/\d+|\D+/g) || [];
  for (let i = 0; i < x.length && i < y.length; i++) {
    if (x[i] === y[i]) continue;
    const d = Number(x[i]) - Number(y[i]);
    if (d) return d; // NaN when either is not a number
    return x[i] < y[i] ? -1 : 1;
  }
  return x.length - y.length;
}

// coverOf is the picture kept beside a video under its name, as film.jpg or
// Kodi's film-poster.jpg.
export function coverOf(video: string, images: string[]): string | undefined {
  const base = stem(video).toLowerCase();
  const names = ["", "-thumb", "-poster", "-cover", "-fanart"].map((s) => base + s);
  names.push("poster", "folder", "cover");
  return names.map((n) => images.find((i) => stem(i).toLowerCase() === n)).find((i) => i);
}

// ---- file names ----

const NUM = "[0-9]{1,4}|[一二三四五六七八九十百]+";
const SEASON = new RegExp(`第\\s*(${NUM})\\s*季|\\bSeason[ ._-]*(\\d{1,2})\\b|(?:^|[ ._\\-\\[(])S(\\d{1,2})(?=$|[ ._\\-\\])E])`, "i");
const SPECIALS = /^(specials?|sp|ova|oad|特别篇|番外篇?)$/i;
const YEAR = /(^|[ ._\-(\[（【])((?:19|20)\d{2})(?=$|[ ._\-)\]）】])/g;
const QUALITY =
  /(^|[ ._\-\[(【])(?:\d{3,4}[pi]|[48]k|uhd|hdr(?:10)?|dovi|blu-?ray|bd(?:rip|remux)|brrip|web-?(?:dl|rip)|hdtv|dvd(?:rip)?|remux|[xh]\.?26[45]|hevc|avc|av1|aac|flac|dts|truehd|atmos|ddp?[25]|10bit|\d{2,3}fps)(?=$|[ ._\-\])】])/i;
const QUALITY_CJK = /(国语|国粤|粤语|双语|中字|中英|内封|内嵌|无字|完整版|未删减|蓝光|超清|高清)/;
// Folders that sort files rather than name a film.
const GENERIC_DIR =
  /^(downloads?|movies?|films?|videos?|media|tv|tv ?shows?|series|anime|shows?|dav|share|public|\d{4}年?|下载|电影|影片|影视|视频|媒体|剧集|电视剧?|连续剧|动漫|动画|番剧|综艺|纪录片|短剧|合集|国产剧?|国剧|美剧|英剧|日剧|韩剧|港剧|台剧|欧美剧?|日韩剧?|华语|欧美|日韩|来自[:：]分享|我的.*|.*网盘|阿里云盘|夸克|本地存储)$/i;

function toNumber(raw: string): number {
  if (/^\d+$/.test(raw)) return Number(raw);
  const digits = "零一二三四五六七八九";
  let total = 0;
  let digit = 0;
  for (const ch of raw) {
    if (ch === "百" || ch === "十") {
      total += (digit || 1) * (ch === "百" ? 100 : 10);
      digit = 0;
    } else {
      digit = digits.indexOf(ch);
    }
  }
  return total + digit;
}

function seasonOf(name: string): number | undefined {
  if (SPECIALS.test(name.trim())) return 0;
  const m = SEASON.exec(name);
  return m ? toNumber(m[1] || m[2] || m[3]) : undefined;
}

function yearOf(name: string): { year: number; at: number } {
  let found = { year: 0, at: -1 };
  for (const m of name.matchAll(YEAR)) {
    const at = m.index! + m[1].length;
    if (at > 0) found = { year: Number(m[2]), at }; // one it begins with is its title, as 1917
  }
  return found;
}

function cleanTitle(raw: string): string {
  let s = raw;
  const quality = QUALITY.exec(s);
  if (quality && quality.index > 0) s = s.slice(0, quality.index);
  const cjk = QUALITY_CJK.exec(s);
  if (cjk && cjk.index > 0) s = s.slice(0, cjk.index);
  const bare = s.replace(/\[[^\]]*\]|【[^】]*】|\([^)]*\)|（[^）]*）/g, " ");
  const groups = s.match(/\[[^\]]*\]|【[^】]*】/g);
  if (/[\p{L}\p{N}]/u.test(bare)) s = bare;
  else if (groups) s = groups[groups.length - 1]; // [group][title]
  s = s.replace(/[._\[\]【】()（）]/g, " ").replace(/\s+/g, " ").replace(/^[\s\-–]+|[\s\-–]+$/g, "");
  // "沙丘2 Dune Part Two" is one name twice; TMDB finds the first.
  const chinese = /^([\u4e00-\u9fff]\S*(?: [\u4e00-\u9fff0-9]\S*)*) [A-Za-z]/.exec(s);
  return chinese ? chinese[1] : s;
}

const EPISODE_MARKS = [
  /S(\d{1,2})[ ._-]*EP?(\d{1,4})/i,
  new RegExp(`()第\\s*(${NUM})\\s*[集话話回期]`),
  /(?:^|[ ._\-\[【(]|(?<=[\u4e00-\u9fff]))()EP?[ ._-]?(\d{1,4})(?=$|[ ._\-\]】)v\u4e00-\u9fff])/i,
  /()\[(\d{1,3})(?:v\d)?(?: ?END)?\]/i,
  / - ()(\d{1,3})(?=$|[ ._\[(v])/i,
];
const LEADING_NUMBER = /^\s*()(\d{1,3})(?=$|[ ._\-\[(、])/;

function episodeMark(name: string, numbered: boolean) {
  for (const re of numbered ? [...EPISODE_MARKS, LEADING_NUMBER] : EPISODE_MARKS) {
    const m = re.exec(name);
    if (!m) continue;
    const before = name.slice(0, m.index);
    return {
      season: m[1] ? Number(m[1]) : seasonOf(before),
      number: toNumber(m[2]),
      before: before.replace(SEASON, " "),
      after: name.slice(m.index + m[0].length),
    };
  }
  return null;
}

// parseFolder reads a folder's videos together: whether a bare number is an
// episode, and whether the folder names one show, take its neighbours to tell.
export function parseFolder(dir: string, names: string[]): Parsed[] {
  const stems = names.map(stem);
  const leading = stems.filter((s) => LEADING_NUMBER.test(s)).length;
  const marks = stems.map((s) => episodeMark(s, leading > 1 || /^0\d/.test(s)));

  // The show's folder is the nearest that is not a season's.
  const levels = dir.split("/").filter((s) => s !== "");
  let dirSeason: number | undefined;
  while (levels.length > 0) {
    const last = levels[levels.length - 1];
    const season = seasonOf(last);
    if (season !== undefined && dirSeason === undefined) dirSeason = season;
    if (season === undefined || cleanTitle(last.replace(SEASON, " ")).replace(SPECIALS, "") !== "") break;
    levels.pop();
  }
  const show = levels[levels.length - 1] || "";
  const showYear = yearOf(show);
  const showTitle = GENERIC_DIR.test(show.trim())
    ? ""
    : cleanTitle((showYear.at > 0 ? show.slice(0, showYear.at) : show).replace(SEASON, " "));

  const titleOf = (raw: string) => {
    const y = yearOf(raw);
    return { title: cleanTitle(y.at > 0 ? raw.slice(0, y.at) : raw), year: y.year };
  };
  const fileTitles = new Set(marks.filter((m) => m).map((m) => titleKey(titleOf(m!.before).title)).filter((t) => t !== ""));
  const oneShow = showTitle !== "" && fileTitles.size < 2;
  const films = marks.filter((m) => !m).length;

  return stems.map((s, i) => {
    // Keep extras separate from the main feature even when both share a title and year.
    if (/(^|[ ._-])(sample|trailer|预告片?)([ ._-]|$)/i.test(s)) return { title: s, year: yearOf(s).year };
    const m = marks[i];
    if (m) {
      const own = titleOf(m.before);
      return {
        title: (oneShow ? showTitle : own.title) || showTitle || s,
        year: (oneShow && showYear.year) || own.year,
        episode: { season: m.season ?? dirSeason ?? 1, number: m.number, name: cleanTitle(m.after.replace(/^[ ._\-\]】]+/, "")) },
      };
    }
    const own = titleOf(s);
    const inOwnFolder = films === 1 && showTitle !== "" && showYear.year > 0;
    return inOwnFolder || own.title === "" || (/^\d{1,3}$/.test(own.title) && !own.year && showTitle)
      ? { title: showTitle || s, year: showYear.year || own.year }
      : { title: own.title, year: own.year };
  });
}

export function titleKey(title: string): string {
  return title.toLowerCase().replace(/[^\p{L}\p{N}]+/gu, "");
}

// ---- scan ----

function skipFolder(name: string): boolean {
  return /^[.@#$]/.test(name) || /^(System Volume Information|CERTIFICATE|lost\+found)$/i.test(name);
}

export function getIndex(srv: Server): Index | null {
  return parseJSON<Index>(host.kvGet("index:" + srv.id));
}

export function needsScan(srv: Server): boolean {
  const index = getIndex(srv);
  return !index || host.nowMillis() - index.at > RESCAN_AFTER_MS || Boolean(host.kvGet("scan:" + srv.id));
}

export function restartScan(srv: Server): void {
  host.kvSet("scan:" + srv.id, JSON.stringify({ queue: srv.roots, dirs: [], seen: 0, files: 0 } as Scan));
}

export function scannedFolders(srv: Server): number {
  return parseJSON<Scan>(host.kvGet("scan:" + srv.id))?.seen || 0;
}

// scanStep reads folders until deadline and keeps where it got to, for the
// next step to go on from. The finished scan takes the place of the index;
// until then the library shows the one before.
export async function scanStep(srv: Server, deadline: number): Promise<boolean> {
  if (!host.kvGet("scan:" + srv.id)) restartScan(srv);
  const scan = parseJSON<Scan>(host.kvGet("scan:" + srv.id))!;
  const before = new Map(getIndex(srv)?.dirs || []);
  let failure: unknown = null;

  while (scan.queue.length > 0 && scan.seen < MAX_FOLDERS && scan.files < MAX_FILES && host.nowMillis() < deadline) {
    const batch = scan.queue.splice(0, SCAN_PARALLEL);
    const lists = await Promise.all(batch.map((path) => listDir(srv, path, true).catch((e: unknown) => ({ path, error: e }))));
    for (let i = 0; i < batch.length; i++) {
      const path = batch[i];
      const list = lists[i];
      if (!Array.isArray(list)) {
        if (!(list.error instanceof DavError) || list.error.status === 401) {
          failure = list.error; // the server is away, not the folder
          scan.queue.unshift(path);
          continue;
        }
        // A drive that answers with an error for now keeps what it had.
        for (const [dir, files] of before) {
          if (dir === path || dir.startsWith(path + "/")) {
            scan.dirs.push([dir, files]);
            scan.files += files.length;
          }
        }
        scan.seen++;
        continue;
      }
      scan.seen++;
      // As for Android's and a NAS's media scanners, .nomedia keeps a folder
      // and those in it out of the library; the folders page shows them (#1856).
      if (list.some((e) => e.name === ".nomedia")) continue;
      const files = videoRows(list);
      if (files.length > 0) scan.dirs.push([path, files]);
      scan.files += files.length;
      for (const e of list) if (e.dir && !skipFolder(e.name)) scan.queue.push(`${path}/${e.name}`);
    }
    if (failure) break;
  }

  const done = !failure && (scan.queue.length === 0 || scan.seen >= MAX_FOLDERS || scan.files >= MAX_FILES);
  const shown = getIndex(srv);
  if (done || !shown || shown.partial) {
    host.kvSet("index:" + srv.id, JSON.stringify({ at: host.nowMillis(), partial: !done, dirs: scan.dirs } as Index));
  }
  host.kvSet("scan:" + srv.id, done ? null : JSON.stringify(scan));
  if (failure) throw failure;
  return done;
}

function videoRows(entries: Entry[]): FileRow[] {
  const images = entries.filter((e) => !e.dir && isImage(e.name)).map((e) => e.name);
  return entries
    .filter((e) => !e.dir && isVideo(e.name))
    .map((e) => [e.name, e.size, Math.round(e.mtime / 1000), coverOf(e.name, images)]);
}

// ---- works ----

export function worksOf(srv: Server): Work[] {
  const index = getIndex(srv);
  if (!index) return [];
  const cacheKey = `works:${srv.id}:${index.at}`;
  const cached = parseJSON<Work[]>(host.cacheGet(cacheKey));
  if (cached) return cached;

  const works = new Map<string, Work>();
  for (const [dir, files] of index.dirs) {
    const parsed = parseFolder(dir, files.map((f) => f[0]));
    for (let i = 0; i < files.length; i++) {
      const [name, size, mtime, cover] = files[i];
      const p = parsed[i];
      const key = p.episode ? "s" + titleKey(p.title) : `m${titleKey(p.title)}:${p.year || ""}`;
      let work = works.get(key);
      if (!work) {
        work = { key, title: p.title, year: p.year, series: Boolean(p.episode), mtime: 0, episodes: [] };
        works.set(key, work);
      }
      work.mtime = Math.max(work.mtime, mtime);
      work.year = work.year || p.year;
      const { season, number, name: epName } = p.episode || { season: 1, number: 1, name: "" };
      let ep = work.episodes.find((e) => e.season === season && e.number === number);
      if (!ep) {
        ep = { season, number, name: epName, files: [], sizes: [] };
        work.episodes.push(ep);
      }
      if (cover) ep.cover ||= `${dir}/${cover}`;
      const at = ep.sizes.findIndex((s) => s < size);
      ep.files.splice(at < 0 ? ep.files.length : at, 0, `${dir}/${name}`);
      ep.sizes.splice(at < 0 ? ep.sizes.length : at, 0, size);
    }
  }
  const out = [...works.values()];
  for (const w of out) {
    // Specials come after the seasons.
    w.episodes.sort((a, b) => (a.season || 1e6) - (b.season || 1e6) || a.number - b.number);
  }
  out.sort((a, b) => b.mtime - a.mtime);
  host.cacheSet(cacheKey, JSON.stringify(out));
  return out;
}
