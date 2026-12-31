declare const host: {
  config(): { baseUrl: string; proxyUrl: string; direct: boolean };
  randomHex(numBytes: number): string;
  nowMillis(): number;
  kvGet(key: string): string | undefined;
  kvSet(key: string, value: string | null | undefined): void;
  cacheGet?(key: string, reserve?: boolean): string;
  cacheSet?(key: string, value: string): void;
  getCookieHeader(rawUrl: string): string;
  importCookie(rawCookie: string, targetUrl?: string): void;
  clearCookies(): void;
};

export const DEFAULT_BASE_URL = "https://www.instagram.com";
export const IMAGE_REFERER = "https://www.instagram.com/";
export const IG_APP_ID = "936619743392459";
export const IG_ASBD_ID = "129477";
export const UA =
  "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/133.0.0.0 Safari/537.36";

const SHORTCODE_ALPHABET =
  "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_";

const LOCAL_META_URL = "https://local-cache.ins.internal/";
const LOCAL_META_COOKIE = "__ins_meta";

const K_WWW_CLAIM = "ins_www_claim";
const K_LSD = "ins_lsd";
const K_FB_DTSG = "ins_fb_dtsg";
const K_CACHE_EPOCH = "ins_cache_epoch";
const K_AUTH_USER_ID = "ins_auth_user_id";
const K_AUTH_NICKNAME = "ins_auth_nickname";
const K_AUTH_SESSION_FP = "ins_auth_session_fp";
const K_AUTH_CHECKED_AT = "ins_auth_checked_at";
export const K_SSR_HOME_CONN = "ins_ssr_home_conn";
export const K_SSR_HOME_AT = "ins_ssr_home_at";
export const K_HOME_EMPTY = "ins_home_empty";
export const K_HOME_EMPTY_AT = "ins_home_empty_at";
export const K_HOME_FORYOU_IDS = "ins_home_foryou_ids";

const MEDIA_CACHE_TTL_MS = 5 * 60 * 1000;
const AUTH_CACHE_TTL_MS = 15 * 60 * 1000;
const PERSISTED_META_TTL_MS = 6 * 3600 * 1000;

export const HOME_EMPTY_META_VER = 2;

export interface PersistedMeta {
  fp?: string;
  uid?: string;
  nick?: string;
  lsd?: string;
  fbDtsg?: string;
  homeEmpty?: boolean;
  homeEmptyVer?: number;
  authAt?: number;
  tokenAt?: number;
  homeEmptyAt?: number;
}

const RESERVED_PROFILE_SEGMENTS = new Set([
  "p", "reel", "reels", "tv", "explore", "accounts", "stories", "direct",
  "api", "graphql", "about", "developer", "legal", "privacy", "session",
  "challenge", "web", "tags", "locations", "static", "rsrc.php",
]);

export interface ImageCandidate {
  url: string;
  width: number;
  height: number;
}

export interface VideoVariant {
  url: string;
  width: number;
  height: number;
  quality: string;
  label: string;
}

export interface MediaSlide {
  index: number;
  isVideo: boolean;
  image?: ImageCandidate;
  videos: VideoVariant[];
  durationSec?: number;
}

export interface NormalizedUser {
  pk: string;
  username: string;
  fullName: string;
  avatarUrl: string;
  following?: boolean;
}

export interface NormalizedComment {
  id: string;
  text: string;
  createdAtSec: number;
  likeCount: number;
  liked: boolean;
  replyCount: number;
  authorPk: string;
  authorUsername: string;
  authorName: string;
  authorAvatar: string;
  previewReplies: NormalizedComment[];
}

export interface NormalizedMedia {
  pk: string;
  shortcode: string;
  canonicalId: string;
  caption: string;
  title: string;
  takenAtSec: number;
  location: string;
  likeCount: number;
  commentCount: number;
  liked: boolean;
  saved: boolean;
  user: NormalizedUser;
  slides: MediaSlide[];
  hasVideo: boolean;
  cover?: ImageCandidate;
  durationSec?: number;
  trackingToken?: string;
  previewComments: NormalizedComment[];
  previewCommentsCursor?: string;
  previewCommentsHasMore?: boolean;
}

export interface ParsedWorkID {
  shortcode: string;
  pk: string;
  slideIndex?: number;
}

export interface AuthSnapshot {
  signed_in: boolean;
  user_id?: string;
  nickname?: string;
}

export interface BootstrapPageResult {
  status: number;
  url: string;
  html: string;
  lsd: string;
  fbDtsg: string;
  viewerUser: { id: string; username: string } | null;
  explicitLoggedOut: boolean;
}

export class InsApiError extends Error {
  status: number;
  loginRequired: boolean;
  challengeRequired: boolean;
  rateLimited: boolean;

  constructor(
    message: string,
    status = 0,
    opts?: { loginRequired?: boolean; challengeRequired?: boolean; rateLimited?: boolean },
  ) {
    super(message);
    this.name = "InsApiError";
    this.status = status;
    this.loginRequired = Boolean(opts?.loginRequired);
    this.challengeRequired = Boolean(opts?.challengeRequired);
    this.rateLimited = Boolean(opts?.rateLimited);
  }
}

export function trimStr(v: unknown): string {
  return typeof v === "string" ? v.trim() : "";
}

export function toInt(v: unknown): number {
  if (typeof v === "number") return Number.isFinite(v) ? Math.trunc(v) : 0;
  if (typeof v === "string") {
    const n = parseInt(v.trim(), 10);
    return Number.isFinite(n) ? n : 0;
  }
  return 0;
}

export function toNum(v: unknown): number {
  if (typeof v === "number") return Number.isFinite(v) ? v : 0;
  if (typeof v === "string") {
    const n = parseFloat(v.trim());
    return Number.isFinite(n) ? n : 0;
  }
  return 0;
}

export function kvGet(key: string): string {
  return host.kvGet(key) || "";
}

export function kvSet(key: string, val: string | null | undefined): void {
  host.kvSet(key, val);
}

export function baseUrl(): string {
  const raw = (host.config().baseUrl || DEFAULT_BASE_URL).trim().replace(/\/+$/, "");
  return raw || DEFAULT_BASE_URL;
}

export function isDigits(s: string): boolean {
  return /^\d+$/.test(s);
}

function safeJSON(text: string): any {
  const cleaned = text.trimStart().replace(/^for\s*\(;;\);\s*/, "");
  if (!cleaned) return null;
  try {
    return JSON.parse(cleaned);
  } catch {
    const nl = cleaned.indexOf("\n");
    if (nl > 0 && cleaned.startsWith("{")) {
      try {
        return JSON.parse(cleaned.slice(0, nl).trim());
      } catch {
        return null;
      }
    }
    return null;
  }
}

function decodeHtmlEntities(s: string): string {
  return s
    .replace(/&amp;/g, "&")
    .replace(/&quot;/g, '"')
    .replace(/&#x27;|&#39;/g, "'")
    .replace(/&lt;/g, "<")
    .replace(/&gt;/g, ">")
    .replace(/&#x([0-9a-fA-F]+);/g, (_, hex) => String.fromCodePoint(parseInt(hex, 16)))
    .replace(/&#(\d+);/g, (_, dec) => String.fromCodePoint(parseInt(dec, 10)));
}

export function shortcodeToPk(rawCode: string): string {
  const code = trimStr(rawCode);
  if (!code) return "";
  let id = BigInt(0);
  const shift = BigInt(6);
  for (let i = 0; i < code.length; i++) {
    const idx = SHORTCODE_ALPHABET.indexOf(code[i]);
    if (idx < 0) return "";
    id = (id << shift) + BigInt(idx);
  }
  return id.toString(10);
}

export function pkToShortcode(rawPk: string): string {
  const digits = trimStr(rawPk).split("_")[0];
  if (!digits || !isDigits(digits)) return "";
  let n = BigInt(digits);
  if (n === BigInt(0)) return SHORTCODE_ALPHABET[0];
  const base = BigInt(64);
  let out = "";
  while (n > BigInt(0)) {
    const rem = Number(n % base);
    out = SHORTCODE_ALPHABET[rem] + out;
    n = n / base;
  }
  return out;
}

export function parseWorkID(raw: string): ParsedWorkID {
  const s = trimStr(raw);
  if (!s) return { shortcode: "", pk: "" };

  if (s.startsWith("ins:pk:")) {
    const rest = s.slice(7);
    const parts = rest.split(":");
    const pk = trimStr(parts[0]).split("_")[0];
    const slideIndex = parts.length > 1 && isDigits(parts[1]) ? parseInt(parts[1], 10) : undefined;
    const shortcode = isDigits(pk) ? pkToShortcode(pk) : "";
    return { shortcode, pk: isDigits(pk) ? pk : "", slideIndex };
  }

  if (s.startsWith("ins:")) {
    const rest = s.slice(4);
    const parts = rest.split(":");
    const shortcode = trimStr(parts[0]);
    const slideIndex = parts.length > 1 && isDigits(parts[1]) ? parseInt(parts[1], 10) : undefined;
    const pk = shortcodeToPk(shortcode);
    return { shortcode, pk, slideIndex };
  }

  const pathMatch = /(?:^|\/)(?:p|reel|reels|tv)\/([A-Za-z0-9_-]{5,64})(?:\/|\?|#|$)/.exec(s);
  if (pathMatch) {
    const shortcode = pathMatch[1];
    return { shortcode, pk: shortcodeToPk(shortcode) };
  }

  if (/^https?:\/\//i.test(s)) {
    const qMatch = /[?&](?:shortcode|code|id)=([A-Za-z0-9_-]{5,64})(?:&|#|$)/.exec(s);
    if (qMatch) {
      const val = qMatch[1];
      if (isDigits(val) && val.length >= 15) {
        return { shortcode: pkToShortcode(val), pk: val };
      }
      return { shortcode: val, pk: shortcodeToPk(val) };
    }
    return { shortcode: "", pk: "" };
  }

  if (/^\d+_\d+$/.test(s)) {
    const pkCandidate = s.split("_")[0];
    return { shortcode: pkToShortcode(pkCandidate), pk: pkCandidate };
  }
  if (isDigits(s) && s.length >= 15) {
    return { shortcode: pkToShortcode(s), pk: s };
  }

  if (/^[A-Za-z0-9_-]{5,64}$/.test(s)) {
    return { shortcode: s, pk: shortcodeToPk(s) };
  }

  return { shortcode: "", pk: "" };
}

export function parseProfileQuery(raw: string): string {
  const s = trimStr(raw);
  if (!s) return "";
  const atMatch = /^@([A-Za-z0-9._]{1,30})$/.exec(s);
  if (atMatch) return atMatch[1];
  const urlMatch = /^https?:\/\/(?:www\.|m\.)?(?:instagram\.com|instagr\.am)\/([A-Za-z0-9._]{1,30})\/?(?:\?.*)?(?:#.*)?$/i.exec(s);
  if (urlMatch && !RESERVED_PROFILE_SEGMENTS.has(urlMatch[1].toLowerCase())) {
    return urlMatch[1];
  }
  return "";
}

export function isPostReference(raw: string): boolean {
  const s = trimStr(raw);
  if (!s) return false;
  if (s.startsWith("ins:")) return true;
  if (/(?:^|\/)(?:p|reel|reels|tv)\/[A-Za-z0-9_-]{5,64}(?:\/|\?|#|$)/.test(s)) return true;
  if (/^https?:\/\/(?:www\.|m\.)?(?:instagram\.com|instagr\.am)\//i.test(s) && parseWorkID(s).shortcode !== "") {
    return true;
  }
  return false;
}

export function getCookie(name: string): string {
  const hdr = host.getCookieHeader(baseUrl()) || "";
  for (const seg of hdr.split(";")) {
    const i = seg.indexOf("=");
    if (i <= 0) continue;
    if (seg.slice(0, i).trim() === name) {
      return seg.slice(i + 1).trim();
    }
  }
  return "";
}

export function hasSessionCookie(): boolean {
  return Boolean(getCookie("sessionid"));
}

export function parseCookieInput(raw: string): { header: string; map: Record<string, string> } {
  const map: Record<string, string> = {};
  let s = (raw || "").trim();
  if (!s) return { header: "", map };

  const addPair = (kRaw: string, vRaw: string) => {
    const k = kRaw.trim();
    const v = vRaw.trim().replace(/^"(.*)"$/, "$1");
    if (!k || !v || /[\r\n]/.test(k) || /[\r\n]/.test(v)) return;
    const lower = k.toLowerCase();
    if (
      lower === "path" || lower === "domain" || lower === "expires" ||
      lower === "max-age" || lower === "samesite" || lower === "httponly" ||
      lower === "secure" || lower === "priority"
    ) {
      return;
    }
    map[k] = v;
  };

  const parsePairString = (str: string) => {
    const cleaned = str.replace(/^cookie:\s*/i, "").replace(/[\r\n]+/g, "; ");
    for (const seg of cleaned.split(";")) {
      const i = seg.indexOf("=");
      if (i > 0) addPair(seg.slice(0, i), seg.slice(i + 1));
    }
  };

  if (/^curl(?:\.exe)?\s/i.test(s)) {
    let flat = s;
    if (/\^\r?\n/.test(flat)) {
      flat = flat.replace(/\^\r?\n/g, " ").replace(/\^(.)/g, "$1");
    }
    flat = flat.replace(/\\\r?\n/g, " ");
    const m =
      /(?:-b|--cookie)\s+(['"])(.*?)\1/i.exec(flat) ||
      /(?:-H|--header)\s+(['"])cookie:\s*(.*?)\1/i.exec(flat) ||
      /(?:-b|--cookie)\s+([^\s]+)/i.exec(flat);
    if (m) parsePairString(m[2] ?? m[1]);
  } else if (s.startsWith("[") || s.startsWith("{")) {
    const j = safeJSON(s);
    const list = Array.isArray(j) ? j : Array.isArray(j?.cookies) ? j.cookies : null;
    if (list) {
      for (const item of list) {
        if (item && typeof item.name === "string" && item.value !== undefined && item.value !== null) {
          addPair(item.name, String(item.value));
        }
      }
    } else if (typeof j?.cookie === "string") {
      parsePairString(j.cookie);
    } else if (j && typeof j === "object") {
      for (const [k, v] of Object.entries(j)) {
        if (typeof v === "string" || typeof v === "number") addPair(k, String(v));
      }
    }
  } else if (s.includes("\t") && s.split(/\r?\n/).some((line) => line.split("\t").length >= 7)) {
    for (const rawLine of s.split(/\r?\n/)) {
      let line = rawLine.trim();
      if (!line) continue;
      if (line.startsWith("#HttpOnly_")) {
        line = line.slice("#HttpOnly_".length);
      } else if (line.startsWith("#")) {
        continue;
      }
      const cols = line.split("\t");
      if (cols.length >= 7) {
        addPair(cols[5], cols[6]);
      }
    }
  } else {
    parsePairString(s);
  }

  const header = Object.entries(map)
    .map(([k, v]) => `${k}=${v}`)
    .join("; ");
  return { header, map };
}

function cacheEpoch(): string {
  let ep = kvGet(K_CACHE_EPOCH);
  if (!ep) {
    ep = host.randomHex(8);
    kvSet(K_CACHE_EPOCH, ep);
  }
  return ep;
}

export function clearMediaCache(): void {
  kvSet(K_CACHE_EPOCH, host.randomHex(8));
  kvSet(K_HOME_FORYOU_IDS, null);
  if (host.cacheSet) host.cacheSet("", "");
}

function cacheKeyOf(shortcode: string, pk: string): string {
  return shortcode ? "ins:" + shortcode : pk ? "ins:pk:" + pk : "";
}

export function getCachedMedia(
  shortcode: string,
  pk: string,
  requireFull = false,
  reserve = false,
): NormalizedMedia | null {
  if (!host.cacheGet) return null;
  const key = cacheKeyOf(shortcode, pk);
  if (!key) return null;
  const raw = host.cacheGet(key, reserve);
  if (!raw) return null;
  const hit = safeJSON(raw);
  if (!hit || hit.epoch !== cacheEpoch()) return null;
  if (Date.now() - toNum(hit.at) >= MEDIA_CACHE_TTL_MS) return null;
  if (requireFull && !hit.full) return null;
  return (hit.media as NormalizedMedia) || null;
}

export function putCachedMedia(media: NormalizedMedia, full = false): void {
  if (!host.cacheSet || !media) return;
  const key = cacheKeyOf(media.shortcode, media.pk);
  if (!key) return;
  const payload = JSON.stringify({
    epoch: cacheEpoch(),
    at: Date.now(),
    full,
    media,
  });
  host.cacheSet(key, payload);
}

export interface FetchJSONOptions {
  method?: string;
  query?: Record<string, string | number | boolean | undefined>;
  form?: Record<string, string | number | boolean | undefined>;
  jsonBody?: unknown;
  extraHeaders?: Record<string, string>;
}

function buildUrl(path: string, query?: Record<string, string | number | boolean | undefined>): string {
  const base = baseUrl();
  const fullPath = path.startsWith("http://") || path.startsWith("https://")
    ? path
    : base + (path.startsWith("/") ? path : "/" + path);
  if (!query) return fullPath;
  const parts: string[] = [];
  for (const [k, v] of Object.entries(query)) {
    if (v === undefined || v === "") continue;
    parts.push(`${encodeURIComponent(k)}=${encodeURIComponent(String(v))}`);
  }
  if (!parts.length) return fullPath;
  return fullPath + (fullPath.includes("?") ? "&" : "?") + parts.join("&");
}

function encodeForm(form: Record<string, string | number | boolean | undefined>): string {
  const parts: string[] = [];
  for (const [k, v] of Object.entries(form)) {
    if (v === undefined) continue;
    parts.push(`${encodeURIComponent(k)}=${encodeURIComponent(String(v))}`);
  }
  return parts.join("&");
}

function buildApiHeaders(method: string, contentType?: string, extra?: Record<string, string>): Record<string, string> {
  const base = baseUrl();
  const headers: Record<string, string> = {
    "User-Agent": UA,
    "Accept": "*/*",
    "Accept-Language": "en-US,en;q=0.9,zh-CN;q=0.8",
    "Sec-Fetch-Dest": "empty",
    "Sec-Fetch-Mode": "cors",
    "Sec-Fetch-Site": "same-origin",
    "X-IG-App-ID": IG_APP_ID,
    "X-ASBD-ID": IG_ASBD_ID,
    "X-Requested-With": "XMLHttpRequest",
    "Referer": base + "/",
    "X-IG-WWW-Claim": kvGet(K_WWW_CLAIM) || "0",
  };
  const csrf = getCookie("csrftoken");
  if (csrf) {
    headers["X-CSRFToken"] = csrf;
  }
  if (method.toUpperCase() !== "GET") {
    headers["Origin"] = base;
  }
  if (contentType) {
    headers["Content-Type"] = contentType;
  }
  if (extra) {
    for (const [k, v] of Object.entries(extra)) {
      if (v !== undefined && v !== "") headers[k] = v;
    }
  }
  return headers;
}

function captureClaimHeader(headers: Headers): void {
  const claim = trimStr(headers.get("x-ig-set-www-claim"));
  if (claim) {
    kvSet(K_WWW_CLAIM, claim);
  }
}

export async function igRequestJSON(path: string, opts: FetchJSONOptions = {}): Promise<any> {
  const method = (opts.method || "GET").toUpperCase();
  const url = buildUrl(path, opts.query);
  let body: string | undefined;
  let contentType: string | undefined;
  if (opts.form) {
    body = encodeForm(opts.form);
    contentType = "application/x-www-form-urlencoded";
  } else if (opts.jsonBody !== undefined) {
    body = JSON.stringify(opts.jsonBody);
    contentType = "application/json";
  }

  const headers = buildApiHeaders(method, contentType, opts.extraHeaders);
  const resp = await fetch(url, { method, headers, body });
  captureClaimHeader(resp.headers);
  const text = await resp.text();

  if (resp.status === 429) {
    throw new InsApiError("ins: 请求过于频繁 (HTTP 429)，请稍后重试", 429, { rateLimited: true });
  }

  const parsed = text ? safeJSON(text) : null;
  if (!parsed || typeof parsed !== "object") {
    const loginRequired =
      resp.status === 401 ||
      (resp.url || "").includes("/accounts/login/") ||
      /"xdt_viewer"\s*:\s*\{\s*"user"\s*:\s*null\s*\}/.test(text);
    if (loginRequired) {
      throw new InsApiError("ins: 请先登录 Instagram", resp.status || 401, { loginRequired: true });
    }
    if (!text.trim() && resp.status < 400) {
      return {};
    }
    throw new InsApiError(`ins: 接口不可用 (HTTP ${resp.status})`, resp.status);
  }

  const msg = trimStr(parsed.message || parsed.error_message || parsed.feedback_message);
  if (parsed.require_login === true || msg === "login_required" || resp.status === 401) {
    throw new InsApiError("ins: 请先导入 Instagram Cookie 登录", resp.status || 401, { loginRequired: true });
  }
  if (
    msg === "challenge_required" ||
    msg === "checkpoint_required" ||
    parsed.checkpoint_url ||
    parsed.challenge
  ) {
    throw new InsApiError(
      "ins: 账号触发安全验证，请在浏览器完成验证后重新导入 Cookie",
      resp.status || 400,
      { challengeRequired: true },
    );
  }
  if (parsed.status === "fail" || resp.status >= 400) {
    throw new InsApiError(
      `ins: ${msg || "HTTP " + resp.status}`,
      resp.status,
      { loginRequired: resp.status === 403, rateLimited: resp.status === 429 },
    );
  }
  return parsed;
}

const inflightBootstraps = new Map<string, Promise<BootstrapPageResult>>();

async function igBootstrapPageUncached(path: string): Promise<BootstrapPageResult> {
  const base = baseUrl();
  const url = buildUrl(path);
  const resp = await fetch(url, {
    method: "GET",
    headers: {
      "User-Agent": UA,
      "Accept": "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8",
      "Accept-Language": "zh-CN,zh;q=0.9,en;q=0.8",
      "Sec-Fetch-Dest": "document",
      "Sec-Fetch-Mode": "navigate",
      "Sec-Fetch-Site": "none",
      "Referer": base + "/",
    },
  });
  captureClaimHeader(resp.headers);
  const html = await resp.text();
  const finalUrl = resp.url || url;

  const lsd = trimStr(/"LSD",\[\],\{"token":"([^"]+)"\}/.exec(html)?.[1]);
  const fbDtsg = trimStr(/"DTSGInitialData",\[\],\{"token":"([^"]+)"\}/.exec(html)?.[1]);
  if (lsd) kvSet(K_LSD, lsd);
  if (fbDtsg) kvSet(K_FB_DTSG, fbDtsg);

  const viewer = findNamedJSONObject(html, "xdt_viewer");
  let viewerUser: { id: string; username: string } | null = null;
  if (viewer?.user && typeof viewer.user === "object") {
    viewerUser = {
      id: trimStr(String(viewer.user.id || viewer.user.pk || "")),
      username: trimStr(viewer.user.username),
    };
  }
  const explicitLoggedOut = Boolean(
    (viewer && viewer.user === null) || finalUrl.includes("/accounts/login/"),
  );

  const now = Date.now();
  const metaPatch: Partial<PersistedMeta> = {};
  if (lsd) {
    metaPatch.lsd = lsd;
    metaPatch.tokenAt = now;
  }
  if (fbDtsg) {
    metaPatch.fbDtsg = fbDtsg;
    metaPatch.tokenAt = now;
  }
  if (viewerUser && (viewerUser.id || viewerUser.username)) {
    const uid = getCookie("ds_user_id") || viewerUser.id;
    if (uid) metaPatch.uid = uid;
    if (viewerUser.username) metaPatch.nick = viewerUser.username;
    metaPatch.authAt = now;
  }

  if (path === "/" && !explicitLoggedOut) {
    const conn = findNamedJSONObject(html, "xdt_api__v1__feed__timeline__connection");
    if (conn && typeof conn === "object") {
      kvSet(K_SSR_HOME_CONN, JSON.stringify(conn));
      kvSet(K_SSR_HOME_AT, String(now));
      if (Array.isArray(conn.edges) && conn.edges.length === 0 && conn.page_info?.has_next_page !== true) {
        kvSet(K_HOME_EMPTY, "1");
        kvSet(K_HOME_EMPTY_AT, String(now));
        metaPatch.homeEmpty = true;
        metaPatch.homeEmptyVer = HOME_EMPTY_META_VER;
        metaPatch.homeEmptyAt = now;
      } else if (Array.isArray(conn.edges) && conn.edges.length > 0) {
        kvSet(K_HOME_EMPTY, null);
        kvSet(K_HOME_EMPTY_AT, null);
        metaPatch.homeEmpty = false;
        metaPatch.homeEmptyVer = HOME_EMPTY_META_VER;
      }
    }
  }

  if (hasSessionCookie() && Object.keys(metaPatch).length > 0) {
    writePersistedMeta(metaPatch);
  }

  return {
    status: resp.status,
    url: finalUrl,
    html,
    lsd,
    fbDtsg,
    viewerUser,
    explicitLoggedOut,
  };
}

export function igBootstrapPage(path = "/"): Promise<BootstrapPageResult> {
  const existing = inflightBootstraps.get(path);
  if (existing) return existing;
  let settled = false;
  let tracked: Promise<BootstrapPageResult> | undefined;
  const p: Promise<BootstrapPageResult> = (async () => {
    try {
      return await igBootstrapPageUncached(path);
    } finally {
      settled = true;
      if (tracked && inflightBootstraps.get(path) === tracked) {
        inflightBootstraps.delete(path);
      }
    }
  })();
  tracked = p;
  if (!settled) {
    inflightBootstraps.set(path, p);
  }
  return p;
}

async function igEnsureRelayTokens(forceRefresh = false): Promise<{ lsd: string; fbDtsg: string }> {
  const signedIn = hasSessionCookie();
  if (forceRefresh) {
    kvSet(K_LSD, null);
    kvSet(K_FB_DTSG, null);
  }

  let lsd = kvGet(K_LSD);
  let fbDtsg = kvGet(K_FB_DTSG);

  if (!forceRefresh && (!lsd || (signedIn && !fbDtsg))) {
    const meta = readPersistedMeta();
    if (meta && Date.now() - toNum(meta.tokenAt) < PERSISTED_META_TTL_MS) {
      if (!lsd && meta.lsd) {
        lsd = meta.lsd;
        kvSet(K_LSD, lsd);
      }
      if (signedIn && !fbDtsg && meta.fbDtsg) {
        fbDtsg = meta.fbDtsg;
        kvSet(K_FB_DTSG, fbDtsg);
      }
    }
  }

  if (!lsd || (signedIn && !fbDtsg)) {
    await igBootstrapPage("/accounts/onetap/").catch(() => null);
    lsd = kvGet(K_LSD);
    fbDtsg = kvGet(K_FB_DTSG);
    if (!lsd || (signedIn && !fbDtsg)) {
      await igBootstrapPage("/").catch(() => null);
      lsd = kvGet(K_LSD);
      fbDtsg = kvGet(K_FB_DTSG);
    }
  }

  return { lsd, fbDtsg };
}

export async function igRelayQuery(
  docId: string,
  friendlyName: string,
  variables: Record<string, unknown>,
): Promise<any> {
  const signedIn = hasSessionCookie();
  let { lsd, fbDtsg } = await igEnsureRelayTokens(false);

  const send = async (curLsd: string, curDtsg: string): Promise<any> => {
    return igRequestJSON("/graphql/query", {
      method: "POST",
      form: {
        av: getCookie("ds_user_id") || "0",
        __d: "www",
        __user: "0",
        __a: "1",
        __req: "1",
        lsd: curLsd,
        fb_dtsg: signedIn ? curDtsg : "",
        fb_api_caller_class: "RelayModern",
        fb_api_req_friendly_name: friendlyName,
        variables: JSON.stringify(variables),
        server_timestamps: "true",
        doc_id: docId,
      },
      extraHeaders: {
        "X-FB-LSD": curLsd,
        "X-FB-Friendly-Name": friendlyName,
        "X-IG-D": "www",
      },
    });
  };

  let parsed = await send(lsd, fbDtsg);
  if (parsed?.__ar === 1 && parsed?.error === 1357054) {
    ({ lsd, fbDtsg } = await igEnsureRelayTokens(true));
    parsed = await send(lsd, fbDtsg);
  }

  if (parsed?.__ar === 1 && parsed?.error) {
    const errText = trimStr(parsed.errorDescription || parsed.errorSummary) || `error ${parsed.error}`;
    throw new InsApiError(`ins: ${errText}`, 0);
  }

  if (Array.isArray(parsed?.errors) && parsed.errors.length > 0 && !parsed?.data) {
    const errText = parsed.errors
      .map((e: any) => trimStr(e?.message || e?.summary || e?.description))
      .filter(Boolean)
      .join("; ");
    const loginRequired = /login_required|not logged in/i.test(errText);
    const rateLimited = /rate limit/i.test(errText);
    throw new InsApiError(`ins: ${errText || "GraphQL 请求失败"}`, 0, {
      loginRequired,
      rateLimited,
    });
  }

  const viewerUname = trimStr(parsed?.data?.xdt_viewer?.user?.username);
  if (viewerUname) {
    updateCachedNickname(viewerUname);
  }

  return parsed;
}

export async function igRelayUserByPk(pk: string): Promise<any> {
  const res = await igRelayQuery(
    "29442174885450179",
    "PolarisProfilePageContentQuery",
    {
      enable_integrity_filters: true,
      id: pk,
      render_surface: "PROFILE",
      __relay_internal__pv__PolarisCannesGuardianExperienceEnabledrelayprovider: false,
      __relay_internal__pv__PolarisCASB976ProfileEnabledrelayprovider: false,
      __relay_internal__pv__PolarisProfileInformTreatmentBannerEnabledrelayprovider: false,
      __relay_internal__pv__PolarisWebSchoolsEnabledrelayprovider: false,
      __relay_internal__pv__PolarisProfileRingsGradientEnabledrelayprovider: false,
      __relay_internal__pv__PolarisLegalReportEnabledrelayprovider: false,
      __relay_internal__pv__PolarisRepostsConsumptionEnabledrelayprovider: false,
      __relay_internal__pv__PolarisShortDramaEnabledrelayprovider: false,
    },
  );
  return res?.data?.user || null;
}

export async function igRestUserByPk(pk: string): Promise<any> {
  const res = await igRequestJSON(`/api/v1/users/${pk}/info/`);
  return res?.user || null;
}

async function usernameByPk(pk: string): Promise<string> {
  if (!isDigits(pk)) return "";
  for (const lookup of [igRelayUserByPk, igRestUserByPk]) {
    try {
      const username = trimStr((await lookup(pk))?.username);
      if (username) return username;
    } catch {
    }
  }
  return "";
}

export async function igFetchExploreHTML(): Promise<{
  status: number;
  html: string;
  explicitLoggedOut: boolean;
}> {
  const base = baseUrl();
  const url = buildUrl("/explore/");
  const resp = await fetch(url, {
    method: "GET",
    headers: {
      "User-Agent": UA,
      "Accept": "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8",
      "Accept-Language": "zh-CN,zh;q=0.9,en;q=0.8",
      "Sec-Fetch-Dest": "document",
      "Sec-Fetch-Mode": "navigate",
      "Sec-Fetch-Site": "same-origin",
      "Sec-Fetch-User": "?1",
      "Upgrade-Insecure-Requests": "1",
      "Referer": base + "/",
    },
  });
  captureClaimHeader(resp.headers);
  const finalUrl = resp.url || url;
  if (resp.status >= 400) {
    return { status: resp.status, html: "", explicitLoggedOut: finalUrl.includes("/accounts/login/") };
  }
  const html = await resp.text();
  return {
    status: resp.status,
    html,
    explicitLoggedOut: finalUrl.includes("/accounts/login/"),
  };
}

export async function igFetchText(path: string): Promise<{ status: number; text: string; url: string }> {
  const base = baseUrl();
  const url = buildUrl(path);
  const resp = await fetch(url, {
    method: "GET",
    headers: {
      "User-Agent": UA,
      "Accept": "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8",
      "Accept-Language": "en-US,en;q=0.9",
      "Referer": base + "/",
    },
  });
  captureClaimHeader(resp.headers);
  const text = await resp.text();
  return { status: resp.status, text, url: resp.url || url };
}

function collectImageCandidates(node: any): ImageCandidate[] {
  const candidates: ImageCandidate[] = [];

  const restCands = node?.image_versions2?.candidates;
  if (Array.isArray(restCands)) {
    for (const c of restCands) {
      const url = trimStr(c?.url);
      if (url) {
        candidates.push({ url, width: toInt(c?.width), height: toInt(c?.height) });
      }
    }
  }

  const gqlRes = node?.display_resources;
  if (Array.isArray(gqlRes)) {
    for (const r of gqlRes) {
      const url = trimStr(r?.src || r?.url);
      if (url) {
        candidates.push({
          url,
          width: toInt(r?.config_width ?? r?.width),
          height: toInt(r?.config_height ?? r?.height),
        });
      }
    }
  }

  const displayUrl = trimStr(node?.display_url || node?.thumbnail_src);
  if (displayUrl) {
    candidates.push({
      url: displayUrl,
      width: toInt(node?.dimensions?.width ?? node?.original_width),
      height: toInt(node?.dimensions?.height ?? node?.original_height),
    });
  }

  return candidates;
}

function pickBestImage(node: any): ImageCandidate | undefined {
  const candidates = collectImageCandidates(node);
  if (!candidates.length) return undefined;
  candidates.sort((a, b) => (b.width * b.height) - (a.width * a.height) || b.width - a.width);
  return candidates[0];
}

function pickCoverImage(node: any): ImageCandidate | undefined {
  const candidates = collectImageCandidates(node);
  if (!candidates.length) return undefined;

  const inRange: ImageCandidate[] = [];
  const aboveRange: ImageCandidate[] = [];
  for (const c of candidates) {
    const longEdge = Math.max(c.width, c.height);
    if (longEdge >= 360 && longEdge <= 800) {
      inRange.push(c);
    } else if (longEdge > 800) {
      aboveRange.push(c);
    }
  }

  if (inRange.length > 0) {
    inRange.sort((a, b) => (b.width * b.height) - (a.width * a.height) || b.width - a.width);
    return inRange[0];
  }
  if (aboveRange.length > 0) {
    aboveRange.sort((a, b) => (a.width * a.height) - (b.width * b.height) || a.width - b.width);
    return aboveRange[0];
  }
  candidates.sort((a, b) => (b.width * b.height) - (a.width * a.height) || b.width - a.width);
  return candidates[0];
}

function qualityName(width: number, height: number): { quality: string; label: string } {
  const shortEdge = width > 0 && height > 0 ? Math.min(width, height) : (height || width);
  if (shortEdge <= 0) return { quality: "auto", label: "原画" };
  let bucket = shortEdge;
  if (shortEdge >= 2100) bucket = 2160;
  else if (shortEdge >= 1400) bucket = 1440;
  else if (shortEdge >= 1000) bucket = 1080;
  else if (shortEdge >= 700) bucket = 720;
  else if (shortEdge >= 460) bucket = 480;
  else if (shortEdge >= 340) bucket = 360;
  return { quality: `${bucket}p`, label: `${bucket}P` };
}

function extractVideoVariants(node: any): VideoVariant[] {
  const rawList: Array<{ url: string; width: number; height: number }> = [];
  const versions = node?.video_versions;
  if (Array.isArray(versions)) {
    for (const v of versions) {
      const url = trimStr(v?.url);
      if (!url) continue;
      rawList.push({
        url,
        width: toInt(v?.width),
        height: toInt(v?.height),
      });
    }
  }
  const singleUrl = trimStr(node?.video_url);
  if (singleUrl) {
    rawList.push({
      url: singleUrl,
      width: toInt(node?.dimensions?.width ?? node?.original_width),
      height: toInt(node?.dimensions?.height ?? node?.original_height),
    });
  }
  if (!rawList.length) return [];

  rawList.sort((a, b) => b.height - a.height || b.width - a.width);
  const seen = new Set<string>();
  const out: VideoVariant[] = [];
  for (const item of rawList) {
    if (seen.has(item.url)) continue;
    seen.add(item.url);
    const q = qualityName(item.width, item.height);
    out.push({
      url: item.url,
      width: item.width,
      height: item.height,
      quality: q.quality,
      label: q.label,
    });
  }
  return out;
}

function isVideoNode(node: any, videos: VideoVariant[]): boolean {
  if (videos.length > 0) return true;
  if (node?.is_video === true) return true;
  if (toInt(node?.media_type) === 2) return true;
  const tn = trimStr(node?.__typename);
  if (tn === "GraphVideo" || tn === "XDTGraphVideo") return true;
  return false;
}

function normalizeCommentNode(raw: any): NormalizedComment | null {
  if (!raw || typeof raw !== "object") return null;
  const node = raw.node && typeof raw.node === "object" ? raw.node : raw;
  const id = trimStr(String(node.pk || node.id || ""));
  const text = trimStr(node.text);
  if (!id && !text) return null;
  const u = node.user || node.owner || node.from || {};
  const authorUsername = trimStr(u.username);
  const authorName = trimStr(u.full_name) || authorUsername || "Instagram 用户";
  const authorPk = trimStr(String(u.pk || u.id || ""));
  const authorAvatar = trimStr(u.profile_pic_url);

  const previewReplies: NormalizedComment[] = [];
  const restReplies = Array.isArray(node.preview_child_comments) ? node.preview_child_comments : [];
  for (const r of restReplies) {
    const m = normalizeCommentNode(r);
    if (m) previewReplies.push(m);
  }
  const gqlReplies = Array.isArray(node.edge_threaded_comments?.edges)
    ? node.edge_threaded_comments.edges
    : [];
  for (const e of gqlReplies) {
    const m = normalizeCommentNode(e);
    if (m) previewReplies.push(m);
  }

  return {
    id: id || "c_" + Math.abs(toInt(node.created_at || node.created_at_utc)),
    text,
    createdAtSec: toInt(node.created_at_utc ?? node.created_at ?? node.created_time),
    likeCount: toInt(node.comment_like_count ?? node.edge_liked_by?.count ?? node.like_count),
    liked: node.has_liked_comment === true || node.viewer_has_liked === true,
    replyCount: toInt(
      node.child_comment_count ?? node.edge_threaded_comments?.count ?? previewReplies.length,
    ),
    authorPk,
    authorUsername,
    authorName,
    authorAvatar,
    previewReplies,
  };
}

function captionTitleOf(caption: string, username: string): string {
  const lines = caption.split(/\r?\n/).map((l) => l.trim()).filter(Boolean);
  if (lines.length > 0) {
    const first = lines[0];
    return first.length > 80 ? first.slice(0, 79) + "…" : first;
  }
  return username ? `@${username} 的帖子` : "Instagram 帖子";
}

export function normalizeMedia(input: any): NormalizedMedia | null {
  if (!input || typeof input !== "object") return null;

  let raw = input;
  if (raw.xdt_shortcode_media && typeof raw.xdt_shortcode_media === "object") {
    raw = raw.xdt_shortcode_media;
  } else if (raw.shortcode_media && typeof raw.shortcode_media === "object") {
    raw = raw.shortcode_media;
  } else if (raw.media_or_ad && typeof raw.media_or_ad === "object") {
    raw = raw.media_or_ad;
  } else if (raw.media && typeof raw.media === "object" && !raw.image_versions2 && !raw.display_url) {
    raw = raw.media;
  } else if (raw.node && typeof raw.node === "object" && !raw.image_versions2 && !raw.display_url) {
    raw = raw.node;
  }

  let pk = trimStr(String(raw.pk ?? raw.id ?? "")).split("_")[0];
  if (pk && !isDigits(pk)) pk = "";
  let shortcode = trimStr(raw.code || raw.shortcode);
  if (!pk && shortcode) pk = shortcodeToPk(shortcode);
  if (!shortcode && pk) shortcode = pkToShortcode(pk);
  if (!pk && !shortcode) return null;

  const canonicalId = shortcode ? `ins:${shortcode}` : `ins:pk:${pk}`;

  const u = raw.user || raw.owner || {};
  const userPk = trimStr(String(u.pk ?? u.id ?? ""));
  const username = trimStr(u.username);
  if (username && isDigits(userPk)) {
    kvSet("ins_pk_of:" + username.toLowerCase(), userPk);
  }
  const fullName = trimStr(u.full_name) || username || "Instagram 用户";
  const avatarUrl = trimStr(u.profile_pic_url || u.hd_profile_pic_url_info?.url);
  const following =
    u.friendship_status?.following === true || u.followed_by_viewer === true
      ? true
      : undefined;

  let caption = "";
  if (typeof raw.caption === "string") {
    caption = raw.caption.trim();
  } else if (raw.caption && typeof raw.caption.text === "string") {
    caption = raw.caption.text.trim();
  } else if (Array.isArray(raw.edge_media_to_caption?.edges) && raw.edge_media_to_caption.edges.length > 0) {
    caption = trimStr(raw.edge_media_to_caption.edges[0]?.node?.text);
  }

  const slides: MediaSlide[] = [];
  const restCarousel = Array.isArray(raw.carousel_media) && raw.carousel_media.length > 0
    ? raw.carousel_media
    : null;
  const gqlCarousel = Array.isArray(raw.edge_sidecar_to_children?.edges) && raw.edge_sidecar_to_children.edges.length > 0
    ? raw.edge_sidecar_to_children.edges.map((e: any) => e?.node).filter(Boolean)
    : null;

  const children = restCarousel || gqlCarousel;
  if (children && children.length > 0) {
    for (let i = 0; i < children.length; i++) {
      const child = children[i];
      const image = pickBestImage(child);
      const videos = extractVideoVariants(child);
      const isVideo = isVideoNode(child, videos);
      const dur = toNum(child?.video_duration);
      slides.push({
        index: i,
        isVideo,
        image,
        videos,
        durationSec: dur > 0 ? dur : undefined,
      });
    }
  } else {
    const image = pickBestImage(raw);
    const videos = extractVideoVariants(raw);
    const isVideo = isVideoNode(raw, videos);
    const dur = toNum(raw?.video_duration);
    slides.push({
      index: 0,
      isVideo,
      image,
      videos,
      durationSec: dur > 0 ? dur : undefined,
    });
  }

  const cover = pickCoverImage(raw) || slides[0]?.image;
  const hasVideo = slides.some((s) => s.isVideo);
  const topDuration = toNum(raw.video_duration);
  const firstVideoDur = slides.find((s) => s.isVideo && s.durationSec)?.durationSec;
  const durationSec = topDuration > 0 ? topDuration : firstVideoDur;

  const previewComments: NormalizedComment[] = [];
  const gqlParent = raw.edge_media_to_parent_comment || raw.edge_media_to_comment;
  if (Array.isArray(gqlParent?.edges)) {
    for (const e of gqlParent.edges) {
      const c = normalizeCommentNode(e);
      if (c) previewComments.push(c);
    }
  } else if (Array.isArray(raw.preview_comments)) {
    for (const item of raw.preview_comments) {
      const c = normalizeCommentNode(item);
      if (c) previewComments.push(c);
    }
  }

  const likeCount = toInt(
    raw.like_count ?? raw.edge_media_preview_like?.count ?? raw.edge_liked_by?.count,
  );
  const commentCount = toInt(
    raw.comment_count ??
    raw.edge_media_to_parent_comment?.count ??
    raw.edge_media_to_comment?.count ??
    previewComments.length,
  );

  return {
    pk,
    shortcode,
    canonicalId,
    caption,
    title: captionTitleOf(caption, username),
    takenAtSec: toInt(raw.taken_at ?? raw.taken_at_timestamp),
    location: trimStr(raw.location?.name || raw.location?.short_name),
    likeCount,
    commentCount,
    liked: raw.has_liked === true || raw.viewer_has_liked === true,
    saved: raw.has_viewer_saved === true || raw.viewer_has_saved === true,
    user: { pk: userPk, username, fullName, avatarUrl, following },
    slides,
    hasVideo,
    cover,
    durationSec,
    trackingToken: trimStr(raw.organic_tracking_token || raw.logging_info_token) || undefined,
    previewComments,
    previewCommentsCursor: trimStr(gqlParent?.page_info?.end_cursor) || undefined,
    previewCommentsHasMore: gqlParent?.page_info?.has_next_page === true || undefined,
  };
}

export function extractMediasFromPayload(payload: any): NormalizedMedia[] {
  if (!payload || typeof payload !== "object") return [];
  const rawItems: any[] = [];

  const pushSectionList = (sections: any) => {
    if (!Array.isArray(sections)) return;
    for (const sec of sections) {
      const lc = sec?.layout_content;
      if (!lc || typeof lc !== "object") continue;
      if (Array.isArray(lc.medias)) {
        for (const m of lc.medias) rawItems.push(m?.media ?? m);
      }
      if (Array.isArray(lc.fill_items)) {
        for (const m of lc.fill_items) rawItems.push(m?.media ?? m);
      }
      if (lc.two_by_two_item?.media) {
        rawItems.push(lc.two_by_two_item.media);
      }
      if (lc.one_by_two_item?.media) {
        rawItems.push(lc.one_by_two_item.media);
      }
      if (lc.two_by_two_item?.channel?.media) {
        rawItems.push(lc.two_by_two_item.channel.media);
      }
      if (lc.two_by_two_item?.clips?.items && Array.isArray(lc.two_by_two_item.clips.items)) {
        for (const c of lc.two_by_two_item.clips.items) rawItems.push(c?.media ?? c);
      }
      if (lc.one_by_two_item?.clips?.items && Array.isArray(lc.one_by_two_item.clips.items)) {
        for (const c of lc.one_by_two_item.clips.items) rawItems.push(c?.media ?? c);
      }
    }
  };

  if (Array.isArray(payload.items)) {
    for (const it of payload.items) rawItems.push(it?.media ?? it?.media_or_ad ?? it);
  }
  if (Array.isArray(payload.feed_items)) {
    for (const it of payload.feed_items) {
      const m =
        it?.media_or_ad ??
        it?.media ??
        it?.explore_story?.media_or_ad ??
        it?.explore_story?.media;
      if (m && !m.ad_id && !m.injected?.ad_id) rawItems.push(m);
    }
  }
  pushSectionList(payload.sectional_items);
  pushSectionList(payload.sections);
  pushSectionList(payload.media_grid?.sections);
  pushSectionList(payload.data?.recent?.sections);
  pushSectionList(payload.data?.top?.sections);
  pushSectionList(payload.recent?.sections);
  pushSectionList(payload.top?.sections);

  const pushRelayEdges = (edges: any) => {
    if (!Array.isArray(edges)) return;
    for (const e of edges) {
      const node = e?.node ?? e;
      if (!node || typeof node !== "object") continue;
      if (node.layout_content) {
        pushSectionList([node]);
        continue;
      }
      const rawExplore =
        node.explore_story && typeof node.explore_story === "object"
          ? node.explore_story
          : null;
      const candidate =
        (node.media && typeof node.media === "object" ? node.media : null) ||
        (rawExplore?.media && typeof rawExplore.media === "object" ? rawExplore.media : null) ||
        (rawExplore?.media_or_ad && typeof rawExplore.media_or_ad === "object" ? rawExplore.media_or_ad : null) ||
        node;
      if (
        node.ad_id ||
        node.ad ||
        rawExplore?.ad_id ||
        rawExplore?.ad ||
        candidate.ad_id ||
        candidate.injected?.ad_id ||
        node.media_or_ad?.ad_id
      ) {
        continue;
      }
      if (
        !candidate.code &&
        !candidate.shortcode &&
        !candidate.image_versions2 &&
        !candidate.display_url &&
        !candidate.thumbnail_src &&
        !candidate.display_resources &&
        !candidate.carousel_media &&
        !candidate.video_versions &&
        !candidate.video_url &&
        !candidate.media_or_ad
      ) {
        continue;
      }
      rawItems.push(candidate);
    }
  };

  if (Array.isArray(payload.edges)) {
    pushRelayEdges(payload.edges);
  }

  const timelineConn =
    payload.xdt_api__v1__feed__timeline__connection ||
    payload.data?.xdt_api__v1__feed__timeline__connection;
  pushRelayEdges(timelineConn?.edges);

  const clipsConn =
    payload.xdt_api__v1__clips__home__connection_v2 ||
    payload.data?.xdt_api__v1__clips__home__connection_v2;
  pushRelayEdges(clipsConn?.edges);

  const userTimelineConn =
    payload.xdt_api__v1__feed__user_timeline_graphql_connection ||
    payload.data?.xdt_api__v1__feed__user_timeline_graphql_connection;
  pushRelayEdges(userTimelineConn?.edges);

  const shortcodeInfo =
    payload.xdt_api__v1__media__shortcode__web_info ||
    payload.data?.xdt_api__v1__media__shortcode__web_info;
  if (Array.isArray(shortcodeInfo?.items)) {
    for (const it of shortcodeInfo.items) rawItems.push(it?.media ?? it);
  }

  for (const exploreConn of [
    payload.xdt_api__v1__explore__grid_connection,
    payload.data?.xdt_api__v1__explore__grid_connection,
    payload.xdt_api__v1__discover__web__explore_grid__connection,
    payload.data?.xdt_api__v1__discover__web__explore_grid__connection,
  ]) {
    if (!exploreConn || typeof exploreConn !== "object") continue;
    pushRelayEdges(exploreConn.edges);
    pushSectionList(exploreConn.sectional_items);
    pushSectionList(exploreConn.sections);
  }

  const edgesSources = [
    payload.data?.user?.edge_owner_to_timeline_media?.edges,
    payload.user?.edge_owner_to_timeline_media?.edges,
    payload.graphql?.user?.edge_owner_to_timeline_media?.edges,
    payload.data?.hashtag?.edge_hashtag_to_media?.edges,
    payload.data?.hashtag?.edge_hashtag_to_top_posts?.edges,
  ];
  for (const edges of edgesSources) {
    if (Array.isArray(edges)) {
      for (const e of edges) rawItems.push(e?.node ?? e);
    }
  }

  const seen = new Set<string>();
  const out: NormalizedMedia[] = [];
  for (const raw of rawItems) {
    const m = normalizeMedia(raw);
    if (!m || seen.has(m.canonicalId)) continue;
    seen.add(m.canonicalId);
    out.push(m);
  }
  return out;
}

function extractBalancedJSON(text: string, startIdx: number): string {
  const open = text[startIdx];
  if (open !== "{" && open !== "[") return "";
  const close = open === "{" ? "}" : "]";
  let depth = 0;
  let inStr = false;
  let esc = false;
  for (let i = startIdx; i < text.length; i++) {
    const ch = text[i];
    if (inStr) {
      if (esc) {
        esc = false;
      } else if (ch === "\\") {
        esc = true;
      } else if (ch === '"') {
        inStr = false;
      }
      continue;
    }
    if (ch === '"') {
      inStr = true;
    } else if (ch === open) {
      depth++;
    } else if (ch === close) {
      depth--;
      if (depth === 0) return text.slice(startIdx, i + 1);
    }
  }
  return "";
}

function findNamedJSONObject(html: string, key: string): any {
  const needle = `"${key}":`;
  let pos = 0;
  while (pos < html.length) {
    const idx = html.indexOf(needle, pos);
    if (idx < 0) return null;
    let j = idx + needle.length;
    while (j < html.length && /\s/.test(html[j])) j++;
    if (html[j] === "{") {
      const slice = extractBalancedJSON(html, j);
      if (slice) {
        const parsed = safeJSON(slice);
        if (parsed && typeof parsed === "object") return parsed;
      }
    }
    pos = idx + needle.length;
  }
  return null;
}

export function extractNamedSSRData(html: string, key: string): any {
  if (!html || !key) return null;
  return findNamedJSONObject(html, key);
}

export function extractPreloadedExplorePayload(html: string): any {
  if (!html) return null;

  let searchFrom = 0;
  while (searchFrom < html.length) {
    const hit = html.indexOf('\\"sectional_items\\"', searchFrom);
    if (hit < 0) break;
    const respIdx = html.lastIndexOf('"response":"', hit);
    if (respIdx >= 0 && hit - respIdx < 50000) {
      const strStart = respIdx + '"response":'.length;
      let strEnd = -1;
      const fastMarker = html.indexOf('","status_code":', hit);
      if (fastMarker > strStart) {
        strEnd = fastMarker;
      } else {
        let i = strStart + 1;
        let esc = false;
        while (i < html.length) {
          const ch = html[i];
          if (esc) {
            esc = false;
          } else if (ch === "\\") {
            esc = true;
          } else if (ch === '"') {
            strEnd = i;
            break;
          }
          i++;
        }
      }
      if (strEnd > strStart) {
        const outer = safeJSON(html.slice(strStart, strEnd + 1));
        if (typeof outer === "string") {
          const inner = safeJSON(outer);
          if (inner && typeof inner === "object" && Array.isArray(inner.sectional_items)) {
            return inner;
          }
        }
      }
    }
    searchFrom = hit + 20;
  }

  return (
    findNamedJSONObject(html, "xdt_api__v1__discover__web__explore_grid__connection") ||
    findNamedJSONObject(html, "xdt_api__v1__explore__grid_connection")
  );
}

export function extractEmbedMedia(html: string, fallbackShortcode: string): NormalizedMedia | null {
  if (!html) return null;

  const addMatch = /window\.__additionalDataLoaded\s*\(\s*['"][^'"]*['"]\s*,\s*(\{)/.exec(html);
  if (addMatch && addMatch.index !== undefined) {
    const bracePos = addMatch.index + addMatch[0].length - 1;
    const obj = safeJSON(extractBalancedJSON(html, bracePos));
    const media = normalizeMedia(obj?.shortcode_media || obj?.xdt_shortcode_media || obj);
    if (media) return media;
  }

  const ctxMatch = /"contextJSON"\s*:\s*"((?:[^"\\]|\\.)+)"/.exec(html);
  if (ctxMatch) {
    const unescaped = safeJSON(`"${ctxMatch[1]}"`);
    if (typeof unescaped === "string") {
      const ctxObj = safeJSON(unescaped);
      const gql = ctxObj?.gql_data || ctxObj?.context?.gql_data || ctxObj;
      const media = normalizeMedia(gql?.shortcode_media || gql?.xdt_shortcode_media || gql);
      if (media) return media;
    }
  }

  for (const key of ["xdt_shortcode_media", "shortcode_media", "gql_data"]) {
    const obj = findNamedJSONObject(html, key);
    if (obj) {
      const media = normalizeMedia(obj.shortcode_media || obj.xdt_shortcode_media || obj);
      if (media) return media;
    }
  }

  const imgMatch =
    /<img[^>]+class="[^"]*EmbeddedMediaImage[^"]*"[^>]+src="([^"]+)"/i.exec(html) ||
    /<img[^>]+src="([^"]+)"[^>]+class="[^"]*EmbeddedMediaImage[^"]*"/i.exec(html) ||
    /<meta[^>]+property="og:image"[^>]+content="([^"]+)"/i.exec(html);
  const videoMatch =
    /<video[^>]+src="([^"]+)"/i.exec(html) ||
    /<meta[^>]+property="og:video"[^>]+content="([^"]+)"/i.exec(html);
  const imgUrl = imgMatch ? decodeHtmlEntities(imgMatch[1]) : "";
  const videoUrl = videoMatch ? decodeHtmlEntities(videoMatch[1]) : "";
  if (!imgUrl && !videoUrl) return null;

  const userMatch = /class="[^"]*UsernameText[^"]*"[^>]*>([^<]+)</i.exec(html);
  const capMatch = /class="[^"]*Caption[^"]*"[^>]*>([\s\S]*?)<\/div>/i.exec(html);
  const username = userMatch ? decodeHtmlEntities(userMatch[1]).trim().replace(/^@/, "") : "";
  const caption = capMatch
    ? decodeHtmlEntities(capMatch[1].replace(/<[^>]+>/g, " ").replace(/\s+/g, " ")).trim()
    : "";

  return normalizeMedia({
    shortcode: fallbackShortcode,
    display_url: imgUrl || undefined,
    video_url: videoUrl || undefined,
    is_video: Boolean(videoUrl),
    owner: { username },
    caption,
  });
}

export async function fetchMediaDetail(
  shortcode: string,
  pk: string,
  opts?: { allowPreviewCache?: boolean },
): Promise<NormalizedMedia> {
  const effectivePk = pk || shortcodeToPk(shortcode);
  const effectiveCode = shortcode || pkToShortcode(effectivePk);
  if (!effectiveCode && !effectivePk) {
    throw new Error("ins: 无效的帖子 ID");
  }

  const cachedFull = getCachedMedia(effectiveCode, effectivePk, true);
  if (cachedFull) return cachedFull;

  if (opts?.allowPreviewCache) {
    const cachedPreview = getCachedMedia(effectiveCode, effectivePk, false);
    if (cachedPreview && (!cachedPreview.hasVideo || cachedPreview.slides.some((s) => s.videos.length > 0))) {
      return cachedPreview;
    }
  }

  let lastErr: unknown = null;

  if (hasSessionCookie() && effectivePk) {
    try {
      const data = await igRequestJSON(`/api/v1/media/${effectivePk}/info/`);
      const first = Array.isArray(data?.items) ? data.items[0] : data?.item || data;
      const m = normalizeMedia(first);
      if (m) {
        putCachedMedia(m, true);
        return m;
      }
    } catch (e) {
      lastErr = e;
    }
  }

  if (hasSessionCookie() && effectiveCode) {
    try {
      const data = await igRelayQuery(
        "29484480264496033",
        "PolarisPostActionLoadPostQueryShortcodeQuery",
        {
          shortcode: effectiveCode,
          include_relay_post: true,
          __relay_internal__pv__PolarisLinksInMediaEnabledrelayprovider: false,
          __relay_internal__pv__PolarisMultiCaptionCarouselEnabledrelayprovider: false,
          __relay_internal__pv__PolarisShortDramaEnabledrelayprovider: false,
          __relay_internal__pv__PolarisProductTagIndicatorEnabledrelayprovider: false,
          __relay_internal__pv__PolarisLegalReportEnabledrelayprovider: false,
          __relay_internal__pv__PolarisAdDebugToolEnabledrelayprovider: false,
          __relay_internal__pv__PolarisThreadsStyleCommentsEnabledrelayprovider: false,
          __relay_internal__pv__PolarisFeaturesViewCountEnabledrelayprovider: false,
        },
      );
      const first = data?.data?.xdt_api__v1__media__shortcode__web_info?.items?.[0];
      const m = normalizeMedia(first);
      if (m) {
        putCachedMedia(m, true);
        return m;
      }
    } catch (e) {
      lastErr = e;
    }
  }

  if (effectiveCode) {
    try {
      const data = await igRequestJSON("/graphql/query", {
        query: {
          doc_id: "8845758582119845",
          variables: JSON.stringify({ shortcode: effectiveCode }),
        },
      });
      const node = data?.data?.xdt_shortcode_media || data?.data?.shortcode_media || data?.shortcode_media;
      const m = normalizeMedia(node);
      if (m) {
        putCachedMedia(m, true);
        return m;
      }
    } catch (e) {
      lastErr = e;
    }
  }

  if (effectiveCode) {
    try {
      const boot = await igBootstrapPage(`/p/${encodeURIComponent(effectiveCode)}/`);
      if (boot.status >= 200 && boot.status < 400) {
        const ssr = extractNamedSSRData(boot.html, "xdt_api__v1__media__shortcode__web_info");
        const m = normalizeMedia(ssr?.items?.[0]);
        if (m) {
          putCachedMedia(m, true);
          return m;
        }
      }
    } catch (e) {
      lastErr = e;
    }

    try {
      const page = await igFetchText(`/p/${encodeURIComponent(effectiveCode)}/embed/captioned/`);
      if (page.status >= 200 && page.status < 400) {
        const m = extractEmbedMedia(page.text, effectiveCode);
        if (m) {
          putCachedMedia(m, true);
          return m;
        }
      }
    } catch (e) {
      lastErr = e;
    }
  }

  const previewFallback = getCachedMedia(effectiveCode, effectivePk, false);
  if (previewFallback) return previewFallback;

  if (lastErr instanceof InsApiError) {
    if (lastErr.loginRequired) {
      throw new Error("ins: 无法获取该帖子详情，请先导入 Instagram Cookie 登录");
    }
    throw lastErr;
  }
  throw new Error("ins: 帖子不存在或暂时无法访问");
}

// The leading "u1" is the version of what is cached under it: before it, the
// account's display name could be cached as its username (#1764).
function sessionFingerprint(): string {
  const sid = getCookie("sessionid");
  if (!sid) return "";
  let h1 = 0x811c9dc5;
  let h2 = 0x01000193;
  for (let i = 0; i < sid.length; i++) {
    const ch = sid.charCodeAt(i);
    h1 = Math.imul(h1 ^ ch, 0x01000193) >>> 0;
    h2 = Math.imul(h2 ^ (ch + i), 0x85ebca6b) >>> 0;
  }
  return `u1:${sid.length}:${h1.toString(16)}:${h2.toString(16)}`;
}

export function readPersistedMeta(): PersistedMeta | null {
  if (!hasSessionCookie()) return null;
  const fp = sessionFingerprint();
  if (!fp) return null;
  const hdr = host.getCookieHeader(LOCAL_META_URL) || "";
  for (const seg of hdr.split(";")) {
    const i = seg.indexOf("=");
    if (i <= 0) continue;
    if (seg.slice(0, i).trim() !== LOCAL_META_COOKIE) continue;
    const rawVal = seg.slice(i + 1).trim();
    if (!rawVal) return null;
    try {
      const meta = safeJSON(decodeURIComponent(rawVal));
      if (!meta || typeof meta !== "object" || meta.fp !== fp) return null;
      return meta as PersistedMeta;
    } catch {
      return null;
    }
  }
  return null;
}

export function writePersistedMeta(patch: Partial<PersistedMeta>): void {
  if (!hasSessionCookie()) return;
  const fp = sessionFingerprint();
  if (!fp) return;
  const prev = readPersistedMeta() || {};
  const merged: PersistedMeta = { ...prev, ...patch, fp };
  try {
    host.importCookie(
      `${LOCAL_META_COOKIE}=${encodeURIComponent(JSON.stringify(merged))}`,
      LOCAL_META_URL,
    );
  } catch {
  }
}

export function updateCachedNickname(username: string): void {
  const clean = trimStr(username);
  if (!clean || !hasSessionCookie()) return;
  if (kvGet(K_AUTH_NICKNAME) !== clean) {
    kvSet(K_AUTH_NICKNAME, clean);
    writePersistedMeta({ nick: clean });
  }
}

export async function apiAuthStatus(): Promise<AuthSnapshot> {
  if (!hasSessionCookie()) {
    return { signed_in: false };
  }
  const fp = sessionFingerprint();
  if (!fp) {
    return { signed_in: false };
  }

  const cachedAt = toNum(kvGet(K_AUTH_CHECKED_AT));
  if (
    kvGet(K_AUTH_SESSION_FP) === fp &&
    cachedAt > 0 &&
    Date.now() - cachedAt < AUTH_CACHE_TTL_MS &&
    kvGet(K_AUTH_USER_ID)
  ) {
    return {
      signed_in: true,
      user_id: kvGet(K_AUTH_USER_ID) || undefined,
      nickname: kvGet(K_AUTH_NICKNAME) || undefined,
    };
  }

  const meta = readPersistedMeta();
  if (meta && meta.uid && meta.nick && Date.now() - toNum(meta.authAt) < PERSISTED_META_TTL_MS) {
    kvSet(K_AUTH_USER_ID, meta.uid);
    kvSet(K_AUTH_NICKNAME, meta.nick);
    kvSet(K_AUTH_SESSION_FP, fp);
    kvSet(K_AUTH_CHECKED_AT, String(Date.now()));
    if (Date.now() - toNum(meta.tokenAt) < PERSISTED_META_TTL_MS) {
      if (meta.lsd && !kvGet(K_LSD)) kvSet(K_LSD, meta.lsd);
      if (meta.fbDtsg && !kvGet(K_FB_DTSG)) kvSet(K_FB_DTSG, meta.fbDtsg);
    }
    return {
      signed_in: true,
      user_id: meta.uid,
      nickname: meta.nick,
    };
  }

  const dsUserId = getCookie("ds_user_id");
  // nickname is the username or nothing, never the display name: that can be
  // someone else's username (#1764). An answer without one is asked by the ID.
  const cacheAndReturn = async (viewerId: string, username: string): Promise<AuthSnapshot> => {
    const uid = dsUserId || viewerId;
    const nick = username || (await usernameByPk(uid));
    const now = Date.now();
    if (uid) kvSet(K_AUTH_USER_ID, uid);
    kvSet(K_AUTH_NICKNAME, nick || null);
    kvSet(K_AUTH_SESSION_FP, fp);
    kvSet(K_AUTH_CHECKED_AT, String(now));
    writePersistedMeta({
      uid: uid || undefined,
      nick: nick || undefined,
      authAt: now,
    });
    return {
      signed_in: true,
      user_id: uid || undefined,
      nickname: nick || undefined,
    };
  };

  try {
    const res = await igRequestJSON("/api/v1/accounts/edit/web_form_data/");
    if (res?.form_data && typeof res.form_data === "object") {
      return await cacheAndReturn("", trimStr(res.form_data.username));
    }
  } catch (e) {
    if (e instanceof InsApiError && e.loginRequired) {
      kvSet(K_AUTH_CHECKED_AT, null);
      return { signed_in: false };
    }
  }

  try {
    const res = await igRequestJSON("/api/v1/accounts/current_user/", {
      query: { edit: "true" },
    });
    if (res?.user && typeof res.user === "object") {
      return await cacheAndReturn(trimStr(String(res.user.pk || res.user.id || "")), trimStr(res.user.username));
    }
  } catch (e) {
    if (e instanceof InsApiError && e.loginRequired) {
      kvSet(K_AUTH_CHECKED_AT, null);
      return { signed_in: false };
    }
  }

  const boot = await igBootstrapPage("/").catch(() => null);
  if (boot?.viewerUser && (boot.viewerUser.id || boot.viewerUser.username)) {
    return cacheAndReturn(boot.viewerUser.id, boot.viewerUser.username);
  }
  if (boot?.explicitLoggedOut) {
    kvSet(K_AUTH_CHECKED_AT, null);
    return { signed_in: false };
  }

  try {
    const res = await igRequestJSON("/api/v1/feed/saved/posts/", {
      query: { count: 1 },
    });
    if (res?.status === "ok" || Array.isArray(res?.items)) {
      return await cacheAndReturn("", "");
    }
  } catch (e) {
    if (e instanceof InsApiError && e.loginRequired) {
      kvSet(K_AUTH_CHECKED_AT, null);
      return { signed_in: false };
    }
  }

  kvSet(K_AUTH_CHECKED_AT, null);
  return { signed_in: false };
}

export function apiImportCookie(raw: string): void {
  const { header, map } = parseCookieInput(raw);
  if (!trimStr(map.sessionid)) {
    throw new Error("ins: Cookie 中缺少 sessionid，请在已登录的 Instagram 网页复制 Cookie、cURL 或 JSON");
  }
  host.importCookie(header, baseUrl());
  for (const k of [
    K_WWW_CLAIM,
    K_LSD,
    K_FB_DTSG,
    K_AUTH_SESSION_FP,
    K_AUTH_CHECKED_AT,
    K_AUTH_NICKNAME,
    K_SSR_HOME_CONN,
    K_SSR_HOME_AT,
    K_HOME_EMPTY,
    K_HOME_EMPTY_AT,
    K_HOME_FORYOU_IDS,
  ]) {
    kvSet(k, null);
  }
  kvSet(K_AUTH_USER_ID, map.ds_user_id || null);
  clearMediaCache();
}

export function apiLogout(): void {
  for (const k of [
    K_WWW_CLAIM,
    K_LSD,
    K_FB_DTSG,
    K_AUTH_USER_ID,
    K_AUTH_NICKNAME,
    K_AUTH_SESSION_FP,
    K_AUTH_CHECKED_AT,
    K_SSR_HOME_CONN,
    K_SSR_HOME_AT,
    K_HOME_EMPTY,
    K_HOME_EMPTY_AT,
    K_HOME_FORYOU_IDS,
  ]) {
    kvSet(k, null);
  }
  host.clearCookies();
  clearMediaCache();
}
