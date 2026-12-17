// api.ts — 微信读书 Web API 客户端。
// 端点与加密流程逆向自 weread.qq.com web reader（webpack chunk 模块 0x65a/0x9c），
// 算法实现见 crypto.ts / chapter.ts。

import {
  chapterContentParams, decryptFragments, xhtmlParagraphs, splitLines,
} from "./chapter";

declare const host: {
  config(): { baseUrl: string; proxyUrl: string; direct: boolean };
  md5Hex(message: string): string;
  randomHex(numBytes: number): string;
  nowMillis(): number;
  kvGet(key: string): string | undefined;
  kvSet(key: string, value: string | null | undefined): void;
  getCookieHeader(rawUrl: string): string;
  importCookie(rawCookie: string, targetUrl?: string): void;
  clearCookies(): void;
};

export const WR = "https://weread.qq.com";
export const UA =
  "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/155.0.0.0 Safari/537.36";

// 测试 mock：非默认 baseUrl 全量接管
export function apiBase(): string {
  const b = (host.config().baseUrl || "").trim().replace(/\/+$/, "");
  if (!b || b === WR) return WR;
  return b;
}

export class ApiError extends Error {
  code: number;
  constructor(code: number, message: string) {
    super(message);
    this.code = code;
  }
}

export function cookieHeader(url: string): string {
  return host.getCookieHeader(url) || "";
}

export function signedIn(): boolean {
  return /wr_skey=/.test(cookieHeader(apiBase() + "/web/user")) &&
    /wr_vid=/.test(cookieHeader(apiBase() + "/web/user"));
}

function cookieValue(header: string, key: string): string {
  const parts = header.split(";");
  for (const part of parts) {
    const p = part.trim();
    if (p.indexOf(key + "=") === 0) return p.slice(key.length + 1);
  }
  return "";
}

export function userVid(): string {
  return cookieValue(cookieHeader(apiBase() + "/web/user"), "wr_vid");
}

async function rawRequest(
  method: string,
  url: string,
  body?: unknown,
  extraHeaders?: Record<string, string>,
): Promise<{ status: number; text: string }> {
  const headers: Record<string, string> = {
    "User-Agent": UA,
    "Accept": "application/json, text/plain, */*",
    "Accept-Language": "zh-CN,zh;q=0.9",
    "Cookie": cookieHeader(url),
    "Origin": WR,
  };
  if (extraHeaders) {
    for (const k of Object.keys(extraHeaders)) headers[k] = extraHeaders[k];
  }
  const init: any = { method, headers, redirect: "follow" };
  if (body !== undefined) {
    headers["Content-Type"] = "application/json;charset=UTF-8";
    init.body = JSON.stringify(body);
  }
  const resp = await fetch(url, init);
  const text = await resp.text();
  return { status: resp.status, text };
}

function qs(params: Record<string, string | number>): string {
  const parts: string[] = [];
  for (const k of Object.keys(params)) {
    parts.push(encodeURIComponent(k) + "=" + encodeURIComponent(String(params[k])));
  }
  return parts.join("&");
}

async function webGet(path: string, params: Record<string, string | number>): Promise<any> {
  const url = apiBase() + path + (params ? "?" + qs(params) : "");
  const r = await rawRequest("GET", url);
  let out: any;
  try {
    out = JSON.parse(r.text);
  } catch (e) {
    throw new ApiError(-1, "响应不是 JSON: " + r.text.slice(0, 80));
  }
  if (typeof out.errCode === "number" && out.errCode !== 0) {
    throw new ApiError(out.errCode, out.errMsg || ("errCode " + out.errCode));
  }
  return out;
}

async function webPost(path: string, body: unknown): Promise<any> {
  const r = await rawRequest("POST", apiBase() + path, body);
  let out: any;
  try {
    out = JSON.parse(r.text);
  } catch (e) {
    throw new ApiError(-1, "响应不是 JSON: " + r.text.slice(0, 80));
  }
  if (typeof out.errCode === "number" && out.errCode !== 0) {
    throw new ApiError(out.errCode, out.errMsg || ("errCode " + out.errCode));
  }
  return out;
}

// ---------- 账号 ----------

export interface WebUser {
  userVid: number;
  name: string;
  avatar: string;
  isPaying?: number;
}

export async function fetchUser(): Promise<WebUser> {
  const vid = userVid();
  if (!vid) throw new ApiError(-2012, "缺少 wr_vid，未登录");
  return webGet("/web/user", { userVid: vid });
}

export async function authStatus(): Promise<{ signedIn: boolean; account: string; vid: string }> {
  if (!signedIn()) return { signedIn: false, account: "", vid: "" };
  try {
    const u = await fetchUser();
    return { signedIn: true, account: u.name || "", vid: String(u.userVid || userVid()) };
  } catch (e) {
    return { signedIn: false, account: "", vid: "" };
  }
}

// ---------- 书架 ----------

export interface ShelfBook {
  bookId: string;
  title: string;
  author: string;
  cover: string;
  format: string;
  finished: number;
  readProgress: number;
}

export async function fetchShelf(): Promise<ShelfBook[]> {
  const out = await webGet("/web/shelf/sync", { synckey: 0, teenmode: 0, lm: 0, lecture: 0 });
  const prog: Record<string, number> = {};
  for (const p of out.bookProgress || []) prog[p.bookId] = p.progress || 0;
  const books: ShelfBook[] = [];
  for (const b of out.books || []) {
    books.push({
      bookId: b.bookId, title: b.title || "", author: b.author || "",
      cover: b.cover || "", format: b.format || "epub",
      finished: b.finished || 0, readProgress: prog[b.bookId] || 0,
    });
  }
  return books;
}

// ---------- 搜索 ----------

export interface SearchBook {
  bookId: string;
  title: string;
  author: string;
  cover: string;
  intro?: string;
  category?: string;
}

export async function searchBooks(keyword: string, count: number, offset: number): Promise<SearchBook[]> {
  const out = await webGet("/web/search/global", {
    query: keyword, maxIdx: offset, fragmentSize: 120, count,
  });
  const books: SearchBook[] = [];
  for (const item of out.books || []) {
    const b = item.bookInfo || item;
    books.push({
      bookId: b.bookId || "", title: b.title || "", author: b.author || "",
      cover: (b.cover || "").replace("s:", "t6:"), intro: b.intro || "", category: b.category || "",
    });
  }
  return books;
}

// ---------- 详情与目录 ----------

export interface BookInfo {
  bookId: string;
  title: string;
  author: string;
  cover: string;
  intro: string;
  format: string;
  category?: string;
  publisher?: string;
  finished?: number;
}

export async function fetchBookInfo(bookId: string): Promise<BookInfo> {
  const out = await webGet("/web/book/info", { bookId });
  const b = out.bookId ? out : (out.bookInfo || out);
  return {
    bookId: b.bookId || bookId, title: b.title || "", author: b.author || "",
    cover: (b.cover || "").replace("s:", "t6:"), intro: b.intro || "",
    format: b.format || "epub", category: b.category, publisher: b.publisher,
    finished: b.finished,
  };
}

export interface ChapterMeta {
  chapterUid: number;
  chapterIdx?: number;
  title: string;
  level?: number;
  paid?: number;
  price?: number;
  wordCount?: number;
}

export async function fetchChapterInfos(bookId: string): Promise<ChapterMeta[]> {
  const out = await webPost("/web/book/chapterInfos", {
    bookIds: [bookId], synckeys: [0], teenmode: 0,
  });
  for (const d of out.data || []) {
    if (d.bookId === bookId) return d.updated || [];
  }
  return (out.data && out.data[0] && out.data[0].updated) || [];
}

// ---------- 章节正文（加密链） ----------

// fetchOneFragment posts one chapter fragment and returns the chk-stripped
// body, or "" for the empty/locked `{}` response.
async function fetchOneFragment(
  ep: string, bookId: string, chapterUid: number, st: number,
): Promise<string> {
  const ct = Math.floor(host.nowMillis() / 1000);
  const rnd = Math.floor(Math.random() * 10000);
  const params = chapterContentParams(bookId, chapterUid, st, ct, rnd * rnd);
  const r = await rawRequest("POST", apiBase() + "/web/book/chapter/" + ep, params, {
    "Referer": WR + "/web/reader/" + params.b,
  });
  // 原文返回（含 MD5 前缀 / '{}' / errCode JSON），剥离统一在 chapter.stripFrag
  return (r.text || "").trim();
}

export interface ChapterText {
  paragraphs: string[];
  empty: boolean;
}

// readChapterText fetches all fragments of one chapter concurrently and
// decrypts them into plain paragraphs. epub: e0+e1+e3 concatenated as one
// ciphertext stream; txt: t0+t1.
export async function readChapterText(bookId: string, chapterUid: number, format: string): Promise<ChapterText> {
  const isTxt = format === "txt";
  const eps = isTxt ? ["t_0", "t_1"] : ["e_0", "e_1", "e_2", "e_3"];
  const jobs = eps.map((ep) => {
    const st = ep === "e_2" ? 1 : 0;
    return fetchOneFragment(ep, bookId, chapterUid, st);
  });
  const bodies = await Promise.all(jobs);
  const keys = isTxt ? ["t0", "t1"] : ["e0", "e1", "e2", "e3"];
  const fragBodies: { [frag: string]: string } = {};
  for (let i = 0; i < keys.length; i++) {
    fragBodies[keys[i]] = bodies[i] || "";
  }
  const plain = decryptFragments(fragBodies, isTxt ? "txt" : "epub");
  if (isTxt) {
    return { paragraphs: splitLines(plain.text), empty: plain.empty || !plain.text };
  }
  return { paragraphs: xhtmlParagraphs(plain.html), empty: plain.empty || !plain.html };
}

// ---------- 进度上报 ----------

export async function uploadProgress(
  bookId: string, chapterUid: number, chapterIdx: number, progress: number,
): Promise<void> {
  const now = Math.floor(host.nowMillis() / 1000);
  await webPost("/web/book/read", {
    bookId, chapterUid, chapterIdx,
    readingTime: 0, progress,
    appId: "web", ct: now, pc: "", ps: "",
    ts: host.nowMillis(), sig: "", rn: Math.floor(Math.random() * 1000),
  });
}

// ---------- 登录导入 ----------

export function importCookie(raw: string): void {
  // weread 的 cookie 全部钉在 weread.qq.com 域
  host.importCookie(raw, WR + "/");
}

export function logout(): void {
  host.clearCookies();
}
