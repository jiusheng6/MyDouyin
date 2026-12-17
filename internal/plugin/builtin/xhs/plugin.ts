// plugin.ts — 小红书（XHS）插件入口。
// 实现 MyDouyin 插件契约：homeFeed/browseCatalog/suggest/detail/episodes/
// resolveEpisode/resolvePlayable/authStatus/importCookie/logout/qrStart/qrPoll。
// 签名与协议细节见 crypto.ts / sign.ts / api.ts 与 docs/xhs-web-signing-spec.md。

import {
  EDITH, SO, WWW, UA, IMAGE_REFERER,
  signedRequest, ensureSession, authStatus as apiAuthStatus,
  importCookie as apiImportCookie, logoutSession, currentA1, ApiError,
  qrCreate, qrUserinfo, qrFinalize, debugProbe,
} from "./api";
import {
  Bytes, utf8, randBytes, bytesToHex, x25519PublicKey,
} from "./crypto";
import { LOGIN_ENV, buildXs, buildXsCommon, buildTraceHeaders, mnsSign } from "./sign";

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

// ---------- 契约类型（与 internal/plugin/types.go 对齐） ----------

export interface CatalogCard {
  id: string;
  work_id?: string;
  title: string;
  content_kind?: string;
  year?: number;
  area?: string;
  language?: string;
  genres?: string[];
  actors?: string[];
  directors?: string[];
  poster_url?: string;
  backdrop_url?: string;
  remarks?: string;
  description?: string;
  heat_value?: number;
  score?: string;
  playable?: boolean;
}

export interface FeedSection {
  id: string;
  type?: string;
  title: string;
  subtitle?: string;
  cards: CatalogCard[];
}

export interface HomeFeed {
  sections: FeedSection[];
  next_cursor?: string;
  has_more?: boolean;
}

export interface BrowseQuery {
  query?: string;
  kind?: string;
  genre?: string;
  area?: string;
  year?: string;
  sort?: string;
  page?: number;
  limit?: number;
  filters?: Record<string, string>;
}

export interface BrowsePage {
  cards: CatalogCard[];
  page: number;
  has_more: boolean;
}

export interface Suggestion {
  label: string;
  subtitle?: string;
  variant_id?: string;
  playable?: boolean;
}

export interface GalleryImage {
  url: string;
  mime?: string;
  width?: number;
  height?: number;
}

export interface WorkDetail {
  card: CatalogCard;
  description?: string;
  current_episode_count?: number;
  total_episode_count?: number;
  episode_progress_text?: string;
  images?: GalleryImage[];
  variants?: Array<{ id: string; title: string; remarks?: string }>;
}

export interface EpisodeItem {
  id: string;
  number: number;
  track?: string;
  key?: string;
  title: string;
  token: string;
  playback_count?: number;
}

export interface EpisodePage {
  episodes: EpisodeItem[];
  offset: number;
  limit: number;
  total_count: number;
  has_more: boolean;
}

export interface LineOption {
  id: string;
  provider_id: string;
  label: string;
  url: string;
  url_kind: string;
  resolve_required?: boolean;
  preference_weight?: number;
  quality?: string;
}

export interface EpisodeResolve {
  episode_id: string;
  episode_token: string;
  display_name?: string;
  episode_number?: number;
  prev_episode_token?: string;
  next_episode_token?: string;
  lines: LineOption[];
}

export interface ResolvedStream {
  stream_url: string;
  url_kind: string;
  provider_id?: string;
  label?: string;
  headers?: Record<string, string>;
}

export interface ShortDramaItem {
  card: CatalogCard;
  playback_entry: {
    episode_id: string;
    token: string;
    display_name?: string;
    episode_number?: number;
    provider_id?: string;
    play_from?: string;
    resolve_required?: boolean;
  };
}

export interface ShortDramaFeed {
  items: ShortDramaItem[];
  next_cursor?: string;
  has_more?: boolean;
}

export interface AuthInfo {
  authenticated?: boolean;
  user_id?: string;
  nickname?: string;
  avatar_url?: string;
  summary?: string;
}

// ---------- 常量 ----------

const IMAGE_FORMATS = ["jpg", "webp", "avif"];
const CURSOR_PREFIX = "cursor:";

const HOME_CATEGORIES: Record<string, { title: string; category: string }> = {
  home:      { title: "推荐", category: "homefeed_recommend" },
  fashion:   { title: "穿搭", category: "homefeed.fashion_v3" },
  food:      { title: "美食", category: "homefeed.food_v3" },
  cosmetics: { title: "美妆", category: "homefeed.cosmetics_v3" },
  travel:    { title: "旅行", category: "homefeed.travel_v3" },
  fitness:   { title: "健身", category: "homefeed.fitness_v3" },
  career:    { title: "职场", category: "homefeed.career_v3" },
  tech:      { title: "数码", category: "homefeed.tech_v3" },
  pets:      { title: "宠物", category: "homefeed.pets_v3" },
  live:      { title: "直播", category: "homefeed.live_stream_v3" },
};

const SEARCH_SORTS: Record<string, string> = {
  general: "general",
  latest: "time_descending",
  hot: "popularity_descending",
  comments: "comment_descending",
  collects: "collect_descending",
};

// ---------- 工具 ----------

function trimStr(v: unknown): string {
  return typeof v === "string" ? v.trim() : "";
}

function parseFlexibleInt(v: unknown): number {
  const n = typeof v === "number" ? v : typeof v === "string" ? parseInt(v, 10) : NaN;
  return Number.isFinite(n) ? Math.trunc(n) : 0;
}

function parseCount(v: unknown): number {
  if (typeof v === "number") return Math.trunc(v);
  const s = trimStr(v);
  if (!s) return 0;
  const m = /^(\d+(?:\.\d+)?)\s*([wW万千kKmM亿]?)/.exec(s);
  if (!m) return parseInt(s, 10) || 0;
  const n = parseFloat(m[1]);
  const unit = m[2];
  const mult = unit === "w" || unit === "万" ? 1e4
    : unit === "k" ? 1e3
    : unit === "m" || unit === "M" ? 1e6
    : unit === "亿" ? 1e8
    : 1;
  return Math.trunc(n * mult);
}

function kvGet(k: string): string {
  return host.kvGet(k) || "";
}
function kvSet(k: string, v: string): void {
  host.kvSet(k, v);
}

// xhs 作品 id 编码：xhs:<noteID>:<xsecToken>（token 可含 base64 字符）
export function encodeNoteID(noteID: string, xsecToken?: string): string {
  const base = "xhs:" + noteID;
  return xsecToken ? base + ":" + encodeURIComponent(xsecToken) : base;
}

export function decodeNoteID(id: string): { noteID: string; xsecToken?: string } {
  const s = trimStr(id);
  if (!s.startsWith("xhs:")) return { noteID: s };
  const rest = s.slice(4);
  const i = rest.indexOf(":");
  if (i < 0) return { noteID: rest };
  const noteID = rest.slice(0, i);
  let token = rest.slice(i + 1);
  try { token = decodeURIComponent(token); } catch { /* keep */ }
  return { noteID, xsecToken: token };
}

// ---------- note → card ----------

function firstStreamURL(obj: any): string {
  if (!obj || typeof obj !== "object") return "";
  const stream = obj.stream || {};
  for (const key of Object.keys(stream)) {
    const arr = stream[key];
    if (Array.isArray(arr)) {
      for (const item of arr) {
        if (item && typeof item === "object") {
          const u = trimStr(item.masterUrl || item.master_url || item.url);
          if (u) return u;
        }
      }
    }
  }
  return "";
}

// imageTraceToken 提取 ci.xiaohongshu.com 无签名原图 token 路径。
// 与上游 Spider_XHS get_note_no_water_img 对齐：
//   notes_pre_post/<id>!spec → notes_pre_post/<id>（保留目录段）
//   spectrum/<hash>/<id>     → <hash>/<id>（保留最后两段）
//   其他                     → 文件名（去 !spec 与 ?query）
function imageTraceToken(rawURL: string): string {
  const url = trimStr(rawURL);
  if (!url) return "";
  const cut = (s: string): string => s.split("!")[0].split("?")[0];
  if (url.includes("notes_pre_post/")) {
    const rest = url.split("notes_pre_post/")[1] || "";
    const id = cut(rest);
    return id ? "notes_pre_post/" + id : "";
  }
  if (url.includes("/spectrum/")) {
    const segs = url.split("?")[0].split("!")[0].split("/");
    if (segs.length >= 2) {
      const tail = cut(segs[segs.length - 1]);
      const pre = segs[segs.length - 2];
      if (pre && tail) return pre + "/" + tail;
    }
  }
  if (url.includes(".jpg")) {
    const segs = url.split("?")[0].split("!")[0].split("/");
    if (segs.length >= 3) {
      const tail = segs.slice(-3).join("/");
      return cut(tail);
    }
  }
  const segs = url.split("/");
  const last = cut(segs[segs.length - 1] || "");
  return last.includes(".") || last.length > 8 ? last : "";
}

function noteToCard(idRaw: unknown, item: any): CatalogCard | null {
  if (!item || typeof item !== "object") return null;
  const noteID = trimStr(item.id || item.note_id || idRaw);
  if (!noteID) return null;
  const xsec = trimStr(item.xsec_token);
  const nc = item.note_card || item.noteCard || item;
  const type = trimStr(nc.type || item.model_type); // video | normal
  const isVideo = type === "video";
  const title = trimStr(nc.title) || trimStr(nc.desc).slice(0, 48) || "小红书笔记";
  const desc = trimStr(nc.desc);
  const user = nc.user || {};
  const author = trimStr(user.nickname || user.nick_name);
  const interact = nc.interact_info || {};
  const liked = parseCount(interact.liked_count);

  let poster = "";
  const cover = nc.cover || {};
  if (isVideo) {
    poster = firstStreamURL(nc.video || item.video) || trimStr(cover.url_default || cover.url);
  } else {
    const img = (nc.image_list || [])[0];
    poster = trimStr(img?.url_default || img?.url) || trimStr(cover.url_default || cover.url);
  }

  const card: CatalogCard = {
    id: encodeNoteID(noteID, xsec),
    title,
    description: desc || undefined,
    poster_url: poster || undefined,
    heat_value: liked || undefined,
    actors: author ? [author] : undefined,
    remarks: isVideo ? "视频" : "图文",
    playable: true,
  };
  if (!isVideo) card.content_kind = "gallery";
  return card;
}

// ---------- 请求封装（带会话引导与错误映射） ----------

async function signedJSON(
  method: string,
  api: string,
  opts: Parameters<typeof signedRequest>[2] = {},
): Promise<any> {
  await ensureSession();
  return signedRequest(method, api, opts);
}

function mapErr(e: unknown): Error {
  if (e instanceof ApiError) {
    if (e.verify) {
      return new Error("xhs: 触发人机验证，请在浏览器或手机 App 完成验证后重试，或导入登录态 Cookie");
    }
    if (e.code === -406) return new Error("xhs: 签名版本过旧，请升级插件");
    if (e.code === -104) return new Error("xhs: 搜索需要登录，请导入登录态 Cookie");
    return e;
  }
  return e instanceof Error ? e : new Error(String(e));
}

// ---------- 首页推荐（grid） ----------

function homefeedBody(category: string, cursor: string): Record<string, unknown> {
  // 上游 get_homefeed_recommend 浏览器实抓体（键序固定）
  return {
    category,
    cursor_score: cursor || "",
    num: 20,
    refresh_type: cursor ? 3 : 1,
    note_index: 0,
    unread_begin_note_id: "",
    unread_end_note_id: "",
    unread_note_count: 0,
    image_formats: IMAGE_FORMATS,
    search_key: "",
    need_num: 18,
    need_filter_image: false,
  };
}

export async function homeFeed(cursor: string): Promise<HomeFeed> {
  const chan = "home";
  const category = HOME_CATEGORIES[chan].category;
  const raw = await signedJSON("POST", "/api/sns/web/v1/homefeed", {
    data: homefeedBody(category, cursor),
  }).catch((e) => { throw mapErr(e); });
  const items: any[] = Array.isArray(raw?.items) ? raw.items : [];
  const cards: CatalogCard[] = [];
  for (const it of items) {
    const c = noteToCard(it.id, it);
    if (c) cards.push(c);
  }
  return {
    sections: cards.length ? [{ id: "home", title: "推荐", cards }] : [],
    next_cursor: trimStr(raw?.cursor_score) || undefined,
    has_more: raw?.has_more !== false,
  };
}

// ---------- 短 feed（视频流） ----------

const SHORT_CURSOR_KEY = "xhs_short_cursor";

export async function shortDramaFeed(_sort: string, cursor: string, limit: number): Promise<ShortDramaFeed> {
  const raw = await signedJSON("POST", "/api/sns/web/v1/homefeed", {
    data: homefeedBody("homefeed_recommend", cursor),
    userId: undefined,
  }).catch((e) => { throw mapErr(e); });
  const items: any[] = Array.isArray(raw?.items) ? raw.items : [];
  const out: ShortDramaItem[] = [];
  for (const it of items) {
    const type = trimStr(it.model_type || it?.note_card?.type);
    if (type !== "video") continue;
    const c = noteToCard(it.id, it);
    if (!c) continue;
    out.push({
      card: c,
      playback_entry: {
        episode_id: c.id,
        token: c.id,
        display_name: c.title,
        episode_number: 1,
      },
    });
  }
  return {
    items: out.slice(0, Math.max(1, limit)),
    next_cursor: trimStr(raw?.cursor_score) || undefined,
    has_more: raw?.has_more !== false,
  };
}

// ---------- 搜索/目录 ----------

const SORT_MAP: Record<string, string> = {
  "": "general",
  general: "general",
  latest: "time_descending",
  hot: "popularity_descending",
  comments: "comment_descending",
  collects: "collect_descending",
};

function searchBody(q: BrowseQuery): Record<string, unknown> {
  const page = Math.max(1, q.page || 1);
  const noteType = q.filters?.note_type === "video" ? 1
    : q.filters?.note_type === "image" ? 2
    : 0;
  const sort = SORT_MAP[q.sort || "general"] || "general";
  return {
    keyword: q.query || "",
    page,
    page_size: Math.min(50, Math.max(10, q.limit || 20)),
    search_id: searchID(),
    sort,
    note_type: noteType,
    ext_flags: [],
    geo: "",
    image_formats: IMAGE_FORMATS,
    session_id: host.kvGet("xhs_session_uuid") || newSessionUUID(),
  };
}

function searchID(): string {
  const b36 = "0123456789abcdefghijklmnopqrstuvwxyz";
  const t = (Date.now() * 65536 + Math.floor(Math.random() * 65536)).toString(36);
  let pad = "";
  while (t.length + pad.length < 18) {
    pad += b36[Math.floor(Math.random() * 36)];
  }
  return "2" + (t + pad).slice(0, 18);
}

function newSessionUUID(): string {
  const b = randBytes(16);
  b[6] = (b[6] & 0x0f) | 0x40;
  b[8] = (b[8] & 0x3f) | 0x80;
  const h = bytesToHex(b);
  const u = `${h.slice(0, 8)}-${h.slice(8, 12)}-${h.slice(12, 16)}-${h.slice(16, 20)}-${h.slice(20)}`;
  host.kvSet("xhs_session_uuid", u);
  return u;
}

export async function browseCatalog(q: BrowseQuery): Promise<BrowsePage> {
  const query = trimStr(q.query);
  const page = Math.max(1, q.page || 1);
  if (!query) {
    // 无关键词：用首页 feed 做浏览
    const raw = await signedJSON("POST", "/api/sns/web/v1/homefeed", {
      data: homefeedBody("homefeed_recommend", ""),
    }).catch((e) => { throw mapErr(e); });
    const cards = (Array.isArray(raw?.items) ? raw.items : [])
      .map((it: any) => noteToCard(it.id, it))
      .filter((c: CatalogCard | null): c is CatalogCard => !!c);
    return { cards, page, has_more: raw?.has_more !== false };
  }
  const data = await signedJSON("POST", "/api/sns/web/v2/search/notes", {
    host: SO,
    data: searchBody(q),
  }).catch((e) => { throw mapErr(e); });
  const items: any[] = Array.isArray(data?.items) ? data.items : [];
  const cards: CatalogCard[] = [];
  for (const it of items) {
    const c = noteToCard(it.id, it);
    if (c) cards.push(c);
  }
  return {
    cards,
    page,
    has_more: data?.has_more !== false && cards.length > 0,
  };
}

export async function suggest(prefix: string): Promise<Suggestion[]> {
  const kw = trimStr(prefix);
  if (!kw) return [];
  // 上游实抓：搜索关键词建议走 edith /api/sns/web/v1/search/recommend?keyword=
  const data = await signedJSON("GET", "/api/sns/web/v1/search/recommend", {
    query: { keyword: kw },
  }).catch(() => null);
  const root = data?.data || data || {};
  const list: any[] = Array.isArray(root.sug_items) ? root.sug_items
    : Array.isArray(root.suggestions) ? root.suggestions
    : [];
  return list.slice(0, 12).map((s: any) => ({
    label: trimStr(s.text || s.name || s.label || s.value || s),
    playable: true,
  })).filter((s: Suggestion) => s.label);
}

// ---------- 详情 ----------

async function fetchNoteCard(noteID: string, xsecToken?: string): Promise<any> {
  const body: Record<string, unknown> = {
    source_note_id: noteID,
    image_formats: IMAGE_FORMATS,
    extra: { need_body_topic: "1" },
    xsec_source: "pc_search",
  };
  if (xsecToken) body.xsec_token = xsecToken;
  const data = await signedJSON("POST", "/api/sns/web/v1/feed", { data: body })
    .catch((e) => { throw mapErr(e); });
  const item = Array.isArray(data?.items) ? data.items[0] : null;
  return item?.note_card || item || null;
}

function imageListOf(nc: any): GalleryImage[] {
  const out: GalleryImage[] = [];
  const list: any[] = Array.isArray(nc?.image_list) ? nc.image_list : [];
  for (const img of list) {
    let url = trimStr(img?.url_default || img?.url);
    const stream = firstStreamURL(img); // live 图（实况照片）
    if (!url && img?.info_list) {
      for (const info of img.info_list) {
        const u = trimStr(info?.url);
        if (u) { url = u; break; }
      }
    }
    // 已知形状重建为 ci.xiaohongshu.com 无水印永久链（notes_pre_post/spectrum/.jpg 三段）；
    // 其他形状直接保留原始 url_default（浏览器同款签名 webp），避免裸 token 重建 404。
    const srcURL = url || trimStr(img?.info_list?.[0]?.url);
    const rebuildable = /notes_pre_post\/|\/spectrum\/|\.jpg/.test(srcURL);
    if (rebuildable) {
      const token = imageTraceToken(srcURL);
      if (token) {
        url = `https://ci.xiaohongshu.com/${token}?imageView2/format/jpeg`;
      }
    }
    if (!url && stream) url = stream;
    if (!url) continue;
    out.push({
      url,
      width: img?.width ? parseFlexibleInt(img.width) : undefined,
      height: img?.height ? parseFlexibleInt(img.height) : undefined,
    });
  }
  return out;
}

function noteDate(nc: any): number | undefined {
  const t = parseFlexibleInt(nc?.time || nc?.last_update_time);
  if (!t) return undefined;
  return new Date(t).getFullYear();
}

export async function detail(workID: string): Promise<WorkDetail> {
  const { noteID, xsecToken } = decodeNoteID(workID);
  const nc = await fetchNoteCard(noteID, xsecToken);
  if (!nc) throw new Error("xhs: 笔记不存在或已删除");
  const isVideo = trimStr(nc.type) === "video";
  const card = noteToCard({ note_id: noteID }, { note_card: nc, model_type: nc.type, id: noteID, xsec_token: xsecToken });
  if (!card) throw new Error("xhs: 笔记解析失败");
  card.id = encodeNoteID(noteID, xsecToken || trimStr(nc?.share_info?.xsec_token));

  const desc = trimStr(nc.desc);
  const tags: any[] = Array.isArray(nc.tag_list) ? nc.tag_list : [];
  const tagNames = tags.map((t: any) => trimStr(t.name)).filter(Boolean);
  const user = nc.user || {};
  const interact = nc.interact_info || {};

  const detail: WorkDetail = {
    card: { ...card, title: trimStr(nc.title) || card.title, description: desc || card.description },
    description: desc || undefined,
  };
  if (isVideo) {
    detail.current_episode_count = 1;
    detail.total_episode_count = 1;
    const dur = parseFlexibleInt(nc?.video?.duration);
    if (dur > 0) {
      const mm = Math.floor(dur / 60);
      const ss = dur % 60;
      detail.episode_progress_text = `${mm}:${String(ss).padStart(2, "0")}`;
    }
    detail.variants = [{ id: "video", title: "视频", remarks: "原画" }];
  } else {
    detail.images = imageListOf(nc);
    if (!detail.images.length) {
      const c = trimStr(nc?.cover?.url_default || nc?.cover?.url);
      if (c) detail.images = [{ url: c }];
    }
  }
  if (tagNames.length) {
    detail.card.genres = tagNames.slice(0, 8);
  }
  const like = parseCount(interact.liked_count);
  const cm = parseCount(interact.comment_count);
  const fav = parseCount(interact.collected_count);
  const share = parseCount(interact.share_count);
  if (like || cm || fav) {
    const parts = [`${fmtCount(like)} 赞`, `${fmtCount(cm)} 评论`, `${fmtCount(fav)} 收藏`];
    if (share) parts.push(`${fmtCount(share)} 转发`);
    detail.card.remarks = parts.join(" · ");
  }
  return detail;
}

function fmtCount(n: number): string {
  if (n >= 1e4) return (n / 1e4).toFixed(1).replace(/\.0$/, "") + "万";
  return String(n);
}

export async function episodes(workID: string, offset: number, limit: number): Promise<EpisodePage> {
  const { noteID } = decodeNoteID(workID);
  return {
    episodes: offset === 0 ? [{
      id: workID,
      number: 1,
      title: "播放",
      token: workID,
    }] : [],
    offset,
    limit,
    total_count: 1,
    has_more: false,
  };
}

export async function allEpisodes(workID: string): Promise<EpisodeItem[]> {
  return [{
    id: workID,
    number: 1,
    title: "播放",
    token: workID,
  }];
}

// ---------- 播放 ----------

// 线上 stream 键为 EF4..EF7（编码档位：EF4≈h264，EF5..EF7=hevc/av1 高档位）；
// 旧字段集仍按 h264/h265/av1/avc/hevc 尝试。
const EF_CODEC_LABEL: Record<string, string> = {
  EF4: "H264", EF5: "HEVC", EF6: "AV1", EF7: "AV1+",
};

function videoStreamLines(nc: any): LineOption[] {
  const lines: LineOption[] = [];
  const video = nc?.video || {};
  const streams = video.media?.stream || video.stream || {};
  let weight = 100;
  const seen = new Set<string>();
  const codecKeys = new Set<string>();
  for (const k of Object.keys(streams)) codecKeys.add(k);
  for (const legacy of ["h264", "h265", "av1", "avc", "hevc"]) codecKeys.add(legacy);
  for (const codec of codecKeys) {
    const arr: any[] = Array.isArray(streams[codec]) ? streams[codec] : [];
    for (const s of arr) {
      const candidates: string[] = [];
      const mu = trimStr(s.master_url || s.masterUrl || s.url);
      if (mu) candidates.push(mu);
      const backups: any[] = Array.isArray(s.backup_urls) ? s.backup_urls
        : Array.isArray(s.backupUrls) ? s.backupUrls : [];
      for (const b of backups) {
        const u = trimStr(typeof b === "string" ? b : b?.url);
        if (u) candidates.push(u);
      }
      for (const url of candidates) {
        if (!url || seen.has(url)) continue;
        seen.add(url);
        const h = parseFlexibleInt(s.height);
        const br = parseFlexibleInt(s.video_bitrate || s.avg_bitrate || s.bitrate);
        const label = EF_CODEC_LABEL[codec] || codec.toUpperCase();
        lines.push({
          id: `${codec}-${h || "auto"}-${lines.length}`,
          provider_id: codec,
          label: `${label}${h ? ` ${h}p` : ""}${br ? ` ${(br / 1e6).toFixed(1)}Mbps` : ""}`,
          url,
          url_kind: "mp4",
          preference_weight: weight,
          quality: h ? `${h}p` : undefined,
        });
        weight -= 10;
      }
    }
  }
  // 兜底：video.consumer.origin_video_key → sns-video CDN
  if (!lines.length) {
    const key = trimStr(video.consumer?.origin_video_key || video.origin_video_key);
    if (key) {
      lines.push({
        id: "origin",
        provider_id: "h264",
        label: "原画",
        url: `https://sns-video-qc.xhscdn.com/${key}`,
        url_kind: "mp4",
        preference_weight: 10,
      });
    }
  }
  return lines;
}

export async function resolveEpisode(episodeToken: string): Promise<EpisodeResolve> {
  const { noteID, xsecToken } = decodeNoteID(episodeToken);
  const nc = await fetchNoteCard(noteID, xsecToken);
  if (!nc) throw new Error("xhs: 笔记不存在或已删除");
  const lines = videoStreamLines(nc);
  if (!lines.length) throw new Error("xhs: 未找到可播放的视频流");
  return {
    episode_id: episodeToken,
    episode_token: episodeToken,
    display_name: trimStr(nc.title) || "小红书视频",
    episode_number: 1,
    lines,
  };
}

export async function resolveLine(ticket: string): Promise<LineOption> {
  // 返回「当前最优线路」（resolvePlayable 已做了完整线路列表）
  const { noteID, xsecToken } = decodeNoteID(ticket);
  const nc = await fetchNoteCard(noteID, xsecToken);
  const lines = videoStreamLines(nc || {});
  if (!lines.length) throw new Error("xhs: 未找到可播放的视频流");
  return lines[0];
}

export async function resolvePlayable(episodeToken: string, providerID: string): Promise<ResolvedStream> {
  const ep = await resolveEpisode(episodeToken);
  const pick = (providerID && ep.lines.find((l) => l.provider_id === providerID)) || ep.lines[0];
  if (!pick?.url) throw new Error("xhs: 未解析到播放地址");
  return {
    stream_url: pick.url,
    url_kind: pick.url_kind || "mp4",
    provider_id: pick.provider_id,
    label: pick.label,
    headers: {
      Referer: IMAGE_REFERER,
      "User-Agent": UA,
    },
  };
}

// ---------- 会话 ----------

export async function authStatus(): Promise<AuthInfo> {
  const s = await apiAuthStatus();
  return {
    authenticated: s.authenticated,
    user_id: s.userId,
    nickname: s.nickname,
    avatar_url: s.avatar,
  };
}

export function importCookie(raw: string): void {
  apiImportCookie(raw);
}

export function logout(): void {
  logoutSession();
}

// ---------- 扫码登录（qr_login 契约） ----------

// qrStart/qrPoll 走签名 API：创建二维码 → 轮询 codeStatus → 登录落地 cookie。
export interface QRSession {
  qrId: string;
  code: string;
}

let activeQR: { id: string; qrId: string; code: string; expiresAt: number } | null = null;

export async function qrStart(): Promise<{ session_id: string; qr_url: string; expires_in_sec: number; hint: string }> {
  await ensureSession();
  const qr = await qrCreate().catch((e) => { throw mapErr(e); });
  const sessionID = "xhs-qr-" + host.randomHex(8);
  activeQR = { id: sessionID, qrId: qr.qrId, code: qr.code, expiresAt: Date.now() + 180000 };
  return {
    session_id: sessionID,
    qr_url: qr.url || qr.code, // 上游 qr_url=data.url（xhslink.com/… 短链）
    expires_in_sec: 180,
    hint: "打开小红书 App，点左上角的「扫一扫」",
  };
}

export async function qrPoll(sessionID: string): Promise<{ status: string; message?: string; account?: string }> {
  if (!activeQR || activeQR.id !== sessionID || Date.now() > activeQR.expiresAt) {
    return { status: "expired", message: "二维码已过期，请刷新" };
  }
  const { qrId, code } = activeQR;
  const codeStatus = await qrUserinfo(qrId, code).catch(() => -1);
  if (codeStatus === 2) {
    // 已确认：走正式 status GET 换 session（带 X25519 公钥）
    const ok = await qrFinalize(qrId, code).catch(() => false);
    activeQR = null;
    if (!ok) {
      return { status: "failed", message: "登录确认后换 session 失败，请重试或改用 Cookie 导入" };
    }
    const a = await apiAuthStatus();
    return { status: "confirmed", account: a.nickname || a.userId || "已登录" };
  }
  if (codeStatus === 3) {
    activeQR = null;
    return { status: "expired", message: "二维码已过期，请刷新" };
  }
  if (codeStatus === 1) {
    return { status: "scanned", message: "已扫码，请在手机上确认" };
  }
  if (codeStatus < 0) {
    return { status: "waiting", message: "轮询失败（可能人机验证），重试中…" };
  }
  return { status: "waiting", message: "等待扫码…" };
}

// ---------- 评论 ----------

export interface CommentItem {
  id: string;
  author: string;
  avatar?: string;
  text: string;
  time_text?: string;
  location?: string;
  like_count?: number;
  liked?: boolean;
  reply_count?: number;
  pinned?: boolean;
  is_author?: boolean;
  images?: string[];
}

export interface CommentReplyItem extends CommentItem {
  reply_to?: string;
}

export interface CommentsPage {
  comments: CommentItem[];
  cursor?: string;
  has_more?: boolean;
  root_id?: string;
  replies?: CommentReplyItem[];
  reply_cursor?: string;
  reply_has_more?: boolean;
}

function fmtCommentTime(ms: number): string {
  if (!ms) return "";
  const sec = ms > 1e12 ? ms / 1000 : ms;
  const d = new Date(sec * 1000);
  const now = Date.now();
  const diffDays = Math.floor((now - d.getTime()) / 86400000);
  const yyyy = d.getFullYear(), mm = String(d.getMonth() + 1).padStart(2, "0"), dd = String(d.getDate()).padStart(2, "0");
  if (diffDays <= 0) {
    const hh = String(d.getHours()).padStart(2, "0"), mi = String(d.getMinutes()).padStart(2, "0");
    return `${hh}:${mi}`;
  }
  if (diffDays < 7) return `${diffDays} 天前`;
  return `${yyyy}-${mm}-${dd}`;
}

function commentImagesOf(c: any): string[] | undefined {
  const out: string[] = [];
  const pics: any[] = Array.isArray(c?.pictures) ? c.pictures : [];
  for (const p of pics) {
    const u = trimStr(p?.url_default || p?.url || p?.info_list?.[0]?.url);
    if (!u) continue;
    const src = u;
    if (/notes_pre_post\/|\/spectrum\/|\.jpg/.test(src)) {
      const token = imageTraceToken(src);
      if (token) {
        out.push(`https://ci.xiaohongshu.com/${token}?imageView2/format/jpeg`);
        continue;
      }
    }
    out.push(u);
  }
  return out.length ? out : undefined;
}

function mapComment(c: any): CommentItem | null {
  if (!c || typeof c !== "object") return null;
  const id = trimStr(c.id);
  if (!id) return null;
  const ui = c.user_info || {};
  const out: CommentItem = {
    id,
    author: trimStr(ui.nickname) || "小红书用户",
    avatar: trimStr(ui.avatar || ui.image) || undefined,
    text: trimStr(c.content),
    time_text: fmtCommentTime(parseFlexibleInt(c.create_time)),
    location: trimStr(c.ip_location) || undefined,
    like_count: parseCount(c.like_count) || undefined,
    liked: c.liked === true || undefined,
    reply_count: parseCount(c.sub_comment_count) || undefined,
    pinned: c.sticky === true || undefined,
    is_author: false,
    images: commentImagesOf(c),
  };
  return out;
}

// comments：rootCommentID 为空取一级评论分页；非空取该楼中楼分页。
export async function comments(
  workID: string, cursor: string, rootCommentID: string, replyCursor: string,
): Promise<CommentsPage> {
  const { noteID, xsecToken } = decodeNoteID(workID);
  const formats = IMAGE_FORMATS.join(",");
  if (rootCommentID) {
    const data = await signedJSON("GET", "/api/sns/web/v2/comment/sub/page", {
      query: {
        note_id: noteID,
        root_comment_id: rootCommentID,
        num: "10",
        cursor: replyCursor || "",
        image_formats: formats,
        top_comment_id: "",
        xsec_token: xsecToken || "",
      },
    }).catch((e) => { throw mapErr(e); });
    const list: any[] = Array.isArray(data?.comments) ? data.comments : [];
    const replies: CommentReplyItem[] = [];
    for (const c of list) {
      const m = mapComment(c);
      if (!m) continue;
      const target = c.target_comment?.user_info?.nickname;
      replies.push({ ...m, reply_to: trimStr(target) || undefined });
    }
    return {
      comments: [],
      root_id: rootCommentID,
      replies,
      reply_cursor: trimStr(data?.cursor) || undefined,
      reply_has_more: data?.has_more === true,
    };
  }
  const data = await signedJSON("GET", "/api/sns/web/v2/comment/page", {
    query: {
      note_id: noteID,
      cursor: cursor || "",
      top_comment_id: "",
      image_formats: formats,
      xsec_token: xsecToken || "",
    },
  }).catch((e) => { throw mapErr(e); });
  const list: any[] = Array.isArray(data?.comments) ? data.comments : [];
  const items: CommentItem[] = [];
  for (const c of list) {
    const m = mapComment(c);
    if (m) items.push(m);
  }
  return {
    comments: items,
    cursor: trimStr(data?.cursor) || undefined,
    has_more: data?.has_more === true,
  };
}

// postComment：发表一级评论或回复（需登录态）。
export async function postComment(workID: string, text: string, targetCommentID: string): Promise<CommentItem> {
  const { noteID, xsecToken } = decodeNoteID(workID);
  const body: Record<string, unknown> = {
    note_id: noteID,
    content: trimStr(text),
    at_users: [],
  };
  if (targetCommentID) body.target_comment_id = targetCommentID;
  if (xsecToken) {
    // post 接口的 xsec_token 走 query
  }
  const data = await signedJSON("POST", "/api/sns/web/v1/comment/post", {
    data: body,
    query: xsecToken ? { xsec_token: xsecToken } : undefined,
  }).catch((e) => { throw mapErr(e); });
  const c = data?.comment || data;
  const m = mapComment(c);
  if (m) return m;
  return { id: trimStr(c?.id) || "", author: "我", text: trimStr(text) };
}

// ---------- 测试导出（供 Go 测试通过 moejs Hook 调；线上无调用方） ----------

export { mnsSign, packPlaintext, dsf, generateA1, webIdOf, buildB1, buildRapParam, buildXyw, LOGIN_ENV } from "./sign";
export {
  utf8, b64WithAlphabet, b64Std, b64StdDecode, b58Custom,
  crc32, crc32Str, gens9, xxHash32, xxHash32Str, murmur3_32,
  sha1Bytes, rc4, xxteaEncrypt, toWordsLE, fromWordsLE, mns0201Key,
  aes128EcbEncrypt, aes256GcmDecrypt, x25519, x25519PublicKey,
  gzipStore, uuid4, encodeGzip, desEcbEncryptZeroPad, atobLatin1, btoaLatin1,
} from "./crypto";
export { B64_XS, B64_MNS, B58_MNS0101, RAP_SBOX, AES_SBOX_STD } from "./crypto";
export { EDITH, SO, AS, WWW, UA, IMAGE_REFERER, signHeaders, ensureSession, debugProbe } from "./api";

// 与上游 sign.js signFull 同一输入的字节级对比（诊断 hook，防 keystream/pack 漂移回归）
export function cmpUpstream(): { x3: string; xs: string; xsc: string } {
  const a1 = "1a27f94e3b8kn7b3hn73orqwbq6q5knc1dvt3i29x50000924622";
  const api = "/api/sns/web/v1/login/activate";
  const data = { client_public_key_base64: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=" };
  const dataStr = JSON.stringify(data);
  const tail: number[] = [];
  const hex = "f9526767c9b581635e0744fa8415";
  for (let i = 0; i + 1 < hex.length; i += 2) tail.push(parseInt(hex.slice(i, i + 2), 16));
  const x3 = mnsSign({
    api, dataStr, a1,
    ts: 1797437500000, loadts: 1797437109487, seq: 7,
    version: 0x12345678,
    tier: "0101", envConst: 1335, envFpTail: tail,
    deviceTag: "nop",
  });
  const s = buildXs(api, data, a1, 1797437109487, 7, {
    tier: "0101", envConst: 1335, envFpTail: tail,
    deviceTag: "nop", ts: 1797437500000, version: 0x12345678,
  });
  const xsc = buildXsCommon({
    a1, webBuild: "6.64.0", b1: null, signCount: 3,
    dslPair: "null;1797230378931",
  });
  return { x3, xs: s.xS, xsc };
}

// selfTest 用固定输入跑签名，返回 {xS, xT, common}（seed 固定到秒级时间戳，xT 运行时实时）。
// 固定 version=0x12345678、ts=1792233154833、loadts=1792233150645、seq=1、envConst=1352。
export function selfTest(): { xS: string; xT: string; x3: string; common: string } {
  const api = "/api/sns/web/v1/user_posted";
  const data = { num: "30", cursor: "", user_id: "123" };
  const a1 = "1a149563c3bkarx5s4qh1a1tf5714a90ogzxleel750000223438";
  const s = buildXs(api, data, a1, 1792233150645, 1, {
    tier: "0301", envConst: 1352,
    envFpTail: [0xf9, 0x41, 0x67, 0x67, 0xc9, 0xb5, 0x81, 0x63, 0x5e, 0x07, 0x44, 0xfa, 0x84, 0x15],
    deviceTag: "a3", ts: 1792233154833, version: 0x12345678,
  });
  const common = buildXsCommon({
    a1, webBuild: "6.57.6", b1: null, signCount: 1,
    dsllt: 1792233154833, dsl: "+AbCdef0123456789ExampleDsl",
  });
  const x3 = mnsSign({
    api, dataStr: JSON.stringify(data), a1, loadts: 1792233150645, seq: 1,
    tier: "0301", envConst: 1352,
    envFpTail: [0xf9, 0x41, 0x67, 0x67, 0xc9, 0xb5, 0x81, 0x63, 0x5e, 0x07, 0x44, 0xfa, 0x84, 0x15],
    deviceTag: "a3", ts: 1792233154833, version: 0x12345678,
  });
  return { xS: s.xS, xT: s.xT, x3, common };
}

export { buildXs, buildXsCommon };
