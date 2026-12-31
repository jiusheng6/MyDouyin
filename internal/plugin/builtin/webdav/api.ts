// WebDAV client, configured servers and preferences of MyWebDAV.

import { normalizeBaseUrl } from "mydouyin:kit/http";
import { decodeEntities, parseJSON } from "mydouyin:kit/text";

declare const host: {
  kvGet(key: string): string | undefined;
  kvSet(key: string, val: string | null): void;
  secretGet(key: string): string | undefined;
  secretSet(key: string, val: string | null): void;
  secretDelete(key: string): void;
  setConfiguredOrigins(origins: string[]): void;
  setPendingOrigins(origins: string[]): void;
  clearPendingOrigins(): void;
  cacheGet(key: string, lock?: boolean): string;
  cacheSet(key: string, val: string): void;
  sha256Hex(s: string): string;
  nowMillis(): number;
};

export const SEC_TMDB_KEY = "tmdb_key";
const SEC_DRAFT_PASSWORD = "draft_password";
const KV_SERVERS = "servers";
const KV_DRAFT = "draft";
const KV_PREFS = "prefs";

const REQUEST_TIMEOUT_MS = 12_000;
const LISTING_TTL_MS = 60_000;
const THUMBS_TIMEOUT_MS = 3000;
const THUMBS_TTL_MS = 10 * 60_000; // a drive signs their addresses for longer
const THUMBS_RETRY_MS = 10 * 60_000;

// A server's id comes from its address and account, so every device names the
// same file alike and a watch history carried over still opens it.
export interface Server {
  id: string;
  name: string;
  url: string; // the WebDAV root, percent-encoded, without a trailing slash
  origin: string;
  username: string;
  roots: string[]; // decoded paths under url to build the library from, "" for all of it
  enabled: boolean;
}

export interface Draft {
  id?: string; // the server being edited
  name?: string;
  url?: string;
  username?: string;
  roots?: string;
}

export interface Prefs {
  danmuEnabled: boolean;
  danmuApi: string;
  tmdbApiBase: string;
  subLang: string;
}

export interface Entry {
  name: string;
  dir: boolean;
  size: number;
  mtime: number; // ms, 0 when the server does not say
}

export class DavError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

export function getServers(): Server[] {
  return parseJSON<Server[]>(host.kvGet(KV_SERVERS)) || [];
}

export function setServers(servers: Server[]): void {
  host.kvSet(KV_SERVERS, servers.length > 0 ? JSON.stringify(servers) : null);
  syncOrigins();
}

export function enabledServers(): Server[] {
  return getServers().filter((s) => s.enabled);
}

export function findServer(id: string): Server {
  const srv = getServers().find((s) => s.id === id);
  if (!srv) throw new Error("这台服务器已从设置里移除");
  return srv;
}

export function getDraft(): Draft {
  return parseJSON<Draft>(host.kvGet(KV_DRAFT)) || {};
}

export function setDraft(draft: Draft | null): void {
  host.kvSet(KV_DRAFT, draft ? JSON.stringify(draft) : null);
  if (!draft) host.secretDelete(SEC_DRAFT_PASSWORD);
}

// A typed password is for the address typed with it and never goes to another.
export function setDraftUrl(url: string): void {
  const draft = getDraft();
  if (draft.url && originOf(draft.url) !== originOf(url)) host.secretDelete(SEC_DRAFT_PASSWORD);
  setDraft({ ...draft, url });
}

export function setDraftPassword(password: string): void {
  host.secretSet(SEC_DRAFT_PASSWORD, password);
}

export function hasPassword(): boolean {
  return Boolean(host.secretGet(SEC_DRAFT_PASSWORD) || (getDraft().id && host.secretGet("pw:" + getDraft().id)));
}

function originOf(raw: string): string {
  try {
    return normalizeBaseUrl(raw).origin;
  } catch {
    return "";
  }
}

export function getPrefs(): Prefs {
  return {
    danmuEnabled: true,
    danmuApi: "",
    tmdbApiBase: "",
    subLang: "zh-Hans",
    ...(parseJSON<Partial<Prefs>>(host.kvGet(KV_PREFS)) || {}),
  };
}

export function setPrefs(prefs: Prefs): void {
  host.kvSet(KV_PREFS, JSON.stringify(prefs));
  syncOrigins();
}

function syncOrigins(): void {
  const prefs = getPrefs();
  const origins = [...getServers().map((s) => s.origin), originOf(prefs.danmuApi), originOf(prefs.tmdbApiBase)];
  host.setConfiguredOrigins([...new Set(origins.filter((o) => o !== ""))]);
}

function base64Utf8(s: string): string {
  const abc = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
  const bytes: number[] = [];
  const enc = encodeURIComponent(s);
  for (let i = 0; i < enc.length; i++) {
    if (enc[i] === "%") {
      bytes.push(parseInt(enc.slice(i + 1, i + 3), 16));
      i += 2;
    } else {
      bytes.push(enc.charCodeAt(i));
    }
  }
  let out = "";
  for (let i = 0; i < bytes.length; i += 3) {
    const n = (bytes[i] << 16) | ((bytes[i + 1] || 0) << 8) | (bytes[i + 2] || 0);
    out += abc[(n >> 18) & 63] + abc[(n >> 12) & 63];
    out += i + 1 < bytes.length ? abc[(n >> 6) & 63] : "=";
    out += i + 2 < bytes.length ? abc[n & 63] : "=";
  }
  return out;
}

function basicAuth(username: string, password: string): Record<string, string> {
  return username || password ? { Authorization: "Basic " + base64Utf8(`${username}:${password}`) } : {};
}

// The player sends these with every range it reads. They stay with the
// server: a 302 to a drive's CDN is followed without them.
export function mediaHeaders(srv: Server): Record<string, string> {
  return basicAuth(srv.username, host.secretGet("pw:" + srv.id) || "");
}

export function fileUrl(srv: Server, path: string): string {
  return srv.url + path.split("/").map(encodeURIComponent).join("/");
}

function xmlText(s: string): string {
  return decodeEntities(s.replace(/<!\[CDATA\[([\s\S]*?)\]\]>/g, "$1")).trim();
}

function xmlTag(xml: string, tag: string): string {
  const m = new RegExp(`<(?:[\\w-]+:)?${tag}\\b[^>]*>([\\s\\S]*?)</(?:[\\w-]+:)?${tag}\\s*>`, "i").exec(xml);
  return m ? xmlText(m[1]) : "";
}

function hrefSegments(href: string): string[] {
  const path = href.replace(/^[a-z][a-z0-9+.-]*:\/\/[^/]*/i, "").replace(/[?#].*$/, "");
  return path
    .split("/")
    .filter((s) => s !== "")
    .map((s) => {
      try {
        return decodeURIComponent(s);
      } catch {
        return s; // a server that sends names as they are, with a bare %
      }
    });
}

// Only the last level of an href is read: behind a reverse proxy the levels
// above it are often not those the request went through.
export function parseMultistatus(xml: string): Entry[] {
  const found: Array<Entry & { depth: number }> = [];
  for (const m of xml.matchAll(/<(?:[\w-]+:)?response\b[^>]*>([\s\S]*?)<\/(?:[\w-]+:)?response\s*>/gi)) {
    const segs = hrefSegments(xmlTag(m[1], "href"));
    found.push({
      depth: segs.length,
      name: segs[segs.length - 1] || "",
      dir: /<(?:[\w-]+:)?collection\b/i.test(m[1]),
      size: Number(xmlTag(m[1], "getcontentlength")) || 0,
      mtime: Date.parse(xmlTag(m[1], "getlastmodified")) || 0,
    });
  }
  // The folder itself answers too, one level above what it holds.
  const depth = Math.max(...found.map((e) => e.depth));
  const children = found.length > 1 ? found.filter((e) => e.depth === depth) : [];
  return children.map(({ name, dir, size, mtime }) => ({ name, dir, size, mtime }));
}

const PROPFIND_BODY =
  '<?xml version="1.0" encoding="utf-8"?><d:propfind xmlns:d="DAV:"><d:prop>' +
  "<d:resourcetype/><d:getcontentlength/><d:getlastmodified/></d:prop></d:propfind>";

async function propfind(url: string, headers: Record<string, string>): Promise<Entry[]> {
  const resp = await fetch(url + "/", {
    method: "PROPFIND",
    headers: { ...headers, Depth: "1", "Content-Type": "application/xml; charset=utf-8" },
    body: PROPFIND_BODY,
    signal: AbortSignal.timeout(REQUEST_TIMEOUT_MS),
  });
  const body = await resp.text();
  if (resp.status === 401) throw new DavError(401, "用户名或密码不对");
  if (resp.status === 403) throw new DavError(403, "这个账号没有读取权限，Alist 里要给用户开「WebDAV 读取」");
  if (resp.status === 404) throw new DavError(404, "文件夹不存在");
  if (!resp.ok || !/<(?:[\w-]+:)?multistatus\b/i.test(body)) {
    throw new DavError(resp.status, `没有返回 WebDAV 目录（HTTP ${resp.status}）`);
  }
  return parseMultistatus(body);
}

export async function listDir(srv: Server, path: string, fresh?: boolean): Promise<Entry[]> {
  const key = `ls:${srv.id}:${path}`;
  const cached = fresh ? null : parseJSON<{ at: number; entries: Entry[] }>(host.cacheGet(key));
  if (cached && host.nowMillis() - cached.at < LISTING_TTL_MS) return cached.entries;
  const entries = await propfind(srv.url + path.split("/").map(encodeURIComponent).join("/"), mediaHeaders(srv));
  if (!fresh) host.cacheSet(key, JSON.stringify({ at: host.nowMillis(), entries }));
  return entries;
}

async function alistPost<T>(url: string, body: unknown, token: string): Promise<T> {
  const resp = await fetch(url, {
    method: "POST",
    headers: { "Content-Type": "application/json", ...(token ? { Authorization: token } : {}) },
    body: JSON.stringify(body),
    signal: AbortSignal.timeout(THUMBS_TIMEOUT_MS),
  });
  const r = (await resp.json()) as { code: number; message: string; data: T };
  if (r.code !== 200) throw new DavError(r.code, r.message);
  return r.data;
}

// listThumbs are the thumbnails, by file name, that a folder's drive makes of
// its pictures and videos. WebDAV has no word for them; Alist and OpenList tell
// them through their own API. A server without it is not asked again for a while.
// All of a server's are one entry of the host's cache, which holds few.
export async function listThumbs(srv: Server, path: string): Promise<Record<string, string>> {
  const dav = /^(.*)\/dav(\/.*)?$/.exec(srv.url);
  if (!dav || host.nowMillis() < Number(host.cacheGet("nothumbs:" + srv.id))) return {};
  const kept = keptThumbs(srv)[path];
  if (kept) return kept.thumbs;
  const thumbs: Record<string, string> = {};
  let signedIn = false;
  try {
    let token = host.cacheGet("alist:" + srv.id);
    if (!token && srv.username) {
      const login = { username: srv.username, password: host.secretGet("pw:" + srv.id) || "" };
      token = (await alistPost<{ token: string }>(dav[1] + "/api/auth/login", login, "")).token;
      host.cacheSet("alist:" + srv.id, token);
    }
    signedIn = true;
    const folder = decodeURIComponent(dav[2] || "") + path || "/";
    const list = await alistPost<{ content: Array<{ name: string; thumb: string }> | null }>(dav[1] + "/api/fs/list", { path: folder }, token);
    for (const f of list.content || []) if (f.thumb) thumbs[f.name] = new URL(f.thumb, dav[1] + "/").href;
  } catch (e) {
    // One folder Alist will not list leaves the others theirs.
    if (!signedIn || !(e instanceof DavError) || e.status === 401) {
      host.cacheSet("alist:" + srv.id, "");
      host.cacheSet("nothumbs:" + srv.id, String(host.nowMillis() + THUMBS_RETRY_MS));
    }
  }
  host.cacheSet("thumbs:" + srv.id, JSON.stringify({ ...keptThumbs(srv), [path]: { at: host.nowMillis(), thumbs } }));
  return thumbs;
}

type FolderThumbs = { at: number; thumbs: Record<string, string> };

function keptThumbs(srv: Server): Record<string, FolderThumbs> {
  const all = parseJSON<Record<string, FolderThumbs>>(host.cacheGet("thumbs:" + srv.id)) || {};
  return Object.fromEntries(Object.entries(all).filter(([, f]) => host.nowMillis() - f.at < THUMBS_TTL_MS));
}

export interface SaveInput {
  name?: string;
  server_url?: string;
  username?: string;
  password?: string;
  roots?: string;
}

// testAndSave keeps a server only once it has listed its root and every
// library folder.
export async function testAndSave(input: SaveInput): Promise<Server> {
  const draft = getDraft();
  const typed = normalizeBaseUrl(input.server_url ?? draft.url ?? "");
  const username = (input.username ?? draft.username ?? "").trim();
  const roots = parseRoots(input.roots ?? draft.roots ?? "");
  const servers = getServers();
  const edited = servers.find((s) => s.id === draft.id);
  let password = input.password || "";
  if (!password && originOf(draft.url || "") === typed.origin) password = host.secretGet(SEC_DRAFT_PASSWORD) || "";
  if (!password) {
    const same = servers.find((s) => s.origin === typed.origin && s.username === username);
    if (same) password = host.secretGet("pw:" + same.id) || "";
  }

  const headers = basicAuth(username, password);
  host.setPendingOrigins([typed.origin]);
  try {
    // Alist's own address answers with its web page; its WebDAV is under /dav.
    let url = typed.baseUrl;
    try {
      await propfind(url, headers);
    } catch (e) {
      if ((e instanceof DavError && (e.status === 401 || e.status === 403)) || url.endsWith("/dav")) throw e;
      url += "/dav";
      await propfind(url, headers).catch((e2) => {
        throw e2 instanceof DavError && (e2.status === 401 || e2.status === 403) ? e2 : e;
      });
    }
    const id = host.sha256Hex(`${url}\n${username}`).slice(0, 10);
    const srv: Server = {
      id,
      name: (input.name ?? draft.name ?? "").trim() || new URL(url).hostname,
      url,
      origin: typed.origin,
      username,
      roots,
      enabled: true,
    };
    for (const root of roots) {
      if (root === "") continue;
      await propfind(fileUrl(srv, root), headers).catch((e) => {
        throw new Error(`影视目录「${root}」读不出来：${e instanceof Error ? e.message : e}`);
      });
    }
    host.secretSet("pw:" + id, password || null);
    if (edited && edited.id !== id) forgetServer(edited.id);
    const rest = servers.filter((s) => s.id !== id && s.id !== edited?.id);
    setServers([...rest, srv]);
    setDraft(null);
    return srv;
  } finally {
    host.clearPendingOrigins();
  }
}

export function parseRoots(raw: string): string[] {
  const roots = raw
    .split(/[\n;；,，]/)
    .map((p) => "/" + p.trim().split(/[\/\\]/).filter((s) => s !== "" && s !== ".").join("/"))
    .filter((p) => p !== "/");
  if (roots.some((p) => p.split("/").includes(".."))) throw new Error("影视目录里不能有 ..");
  // A folder inside another one listed would be read twice.
  const top = roots.filter((p) => !roots.some((o) => o !== p && p.startsWith(o + "/")));
  return top.length > 0 ? [...new Set(top)] : [""];
}

function forgetServer(id: string): void {
  host.secretDelete("pw:" + id);
  host.kvSet("index:" + id, null);
  host.kvSet("scan:" + id, null);
}

export function removeServer(id: string): void {
  forgetServer(id);
  setServers(getServers().filter((s) => s.id !== id));
}
