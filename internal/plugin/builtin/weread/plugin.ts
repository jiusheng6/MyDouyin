// plugin.ts — 微信读书（MyWXRead）插件入口。
// 实现 MyDouyin 插件契约：homeFeed/browseCatalog/suggest/detail/episodes/
// readChapter/saveChapterProgress/authStatus/importCookie/logout。
// 正文解密链（encodeE/rollhash/chkStrip/dT）见 crypto.ts/chapter.ts，
// 端点与协议见 api.ts。

import {
  authStatus as apiAuthStatus, fetchShelf, searchBooks, fetchBookInfo,
  fetchChapterInfos, readChapterText, uploadProgress,
  importCookie as apiImportCookie, logout as apiLogout,
} from "./api";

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

interface CatalogCard {
  id: string;
  work_id?: string;
  title: string;
  content_kind?: string;
  poster_url?: string;
  remarks?: string;
  description?: string;
  actors?: string[];
  score?: string;
  playable?: boolean;
}

interface FeedSection {
  id: string;
  type?: string;
  title: string;
  subtitle?: string;
  cards: CatalogCard[];
}

interface EpisodeItem {
  id: string;
  number: number;
  title: string;
  token: string;
}

function cardOf(b: { bookId: string; title: string; author: string; cover: string }, remarks?: string): CatalogCard {
  return {
    id: b.bookId,
    work_id: b.bookId,
    title: b.title,
    content_kind: "book",
    poster_url: b.cover,
    remarks: remarks || "",
    actors: b.author ? [b.author] : [],
    playable: true,
  };
}

// ---------- 首页：书架 ----------

// homeFeed 的入参是翻页 cursor；书架是单页，直接忽略。
export async function homeFeed(_cursor: string): Promise<any> {
  const auth = await apiAuthStatus();
  if (!auth.signedIn) {
    return { sections: [], has_more: false };
  }
  const books = await fetchShelf();
  const reading = books.filter((b) => b.readProgress > 0 && b.readProgress < 100);
  const rest = books.filter((b) => !(b.readProgress > 0 && b.readProgress < 100));
  const sections: FeedSection[] = [];
  if (reading.length) {
    sections.push({
      id: "reading", title: "在读",
      cards: reading.map((b) => cardOf(b, "已读 " + b.readProgress + "%")),
    });
  }
  sections.push({
    id: "shelf", title: "书架",
    cards: rest.map((b) => cardOf(b, b.finished ? "已完结" : "")),
  });
  return { sections, has_more: false };
}

// ---------- 搜索 ----------

export async function browseCatalog(q: any): Promise<any> {
  const query = (q && (q.query || (q.filters && q.filters.query))) || "";
  if (!query) return { cards: [], page: 1, has_more: false };
  const page = q.page || 1;
  const limit = q.limit || 20;
  const books = await searchBooks(query, limit, (page - 1) * limit);
  return {
    cards: books.map((b) => cardOf(b, b.category || "")),
    page,
    has_more: books.length >= limit,
  };
}

export async function suggest(prefix: string): Promise<any[]> {
  if (!prefix || prefix.length < 2) return [];
  try {
    const books = await searchBooks(prefix, 5, 0);
    return books.map((b) => ({
      label: b.title,
      subtitle: b.author,
      variant_id: b.bookId,
      playable: true,
    }));
  } catch (e) {
    return [];
  }
}

// ---------- 详情与目录 ----------

// kv 缓存目录，readChapter 反查 uid↔index 用
function tocKey(bookId: string): string {
  return "toc_" + bookId;
}

function saveToc(bookId: string, chapters: any[]): void {
  try {
    host.kvSet(tocKey(bookId), JSON.stringify(chapters));
  } catch (e) { /* 目录过大时降级，readChapter 会重新拉 */ }
}

function loadToc(bookId: string): any[] | null {
  const raw = host.kvGet(tocKey(bookId));
  if (!raw) return null;
  try {
    return JSON.parse(raw);
  } catch (e) {
    return null;
  }
}

export async function detail(variantId: string): Promise<any> {
  const info = await fetchBookInfo(variantId);
  const chapters = await fetchChapterInfos(variantId);
  saveToc(variantId, chapters);
  return {
    card: {
      ...cardOf(info, info.format === "txt" ? "TXT" : "EPUB"),
      description: info.intro || "",
    },
    description: info.intro || "",
    current_episode_count: chapters.length,
    total_episode_count: chapters.length,
    episode_progress_text: chapters.length + " 章",
  };
}

export async function episodes(variantId: string, offset: number, limit: number): Promise<any> {
  let chapters = loadToc(variantId);
  if (!chapters) {
    chapters = await fetchChapterInfos(variantId);
    saveToc(variantId, chapters);
  }
  const slice = chapters.slice(offset, offset + (limit || chapters.length));
  return {
    episodes: slice.map((ch, i) => ({
      id: String(ch.chapterUid),
      number: offset + i + 1,
      title: ch.title || ("第 " + (offset + i + 1) + " 章"),
      token: variantId + ":" + ch.chapterUid,
    })),
    offset,
    limit: limit || chapters.length,
    total_count: chapters.length,
    has_more: offset + slice.length < chapters.length,
  };
}

export async function allEpisodes(variantId: string): Promise<any[]> {
  const page = await episodes(variantId, 0, 100000);
  return page.episodes;
}

// ---------- 章节阅读（reader 能力） ----------

export async function readChapter(bookId: string, itemId: string): Promise<any> {
  let chapters = loadToc(bookId);
  if (!chapters) {
    chapters = await fetchChapterInfos(bookId);
    saveToc(bookId, chapters);
  }
  let idx = 0;
  if (itemId) {
    idx = -1;
    for (let i = 0; i < chapters.length; i++) {
      if (String(chapters[i].chapterUid) === String(itemId)) {
        idx = i;
        break;
      }
    }
    if (idx < 0) throw new Error("目录里没有这一章");
  }
  const meta = chapters[idx];
  const info = await fetchBookInfo(bookId);
  const out: any = {
    book_id: bookId,
    item_id: String(meta.chapterUid),
    title: meta.title || "",
    index: idx,
    total: chapters.length,
  };
  if (idx > 0) out.prev_id = String(chapters[idx - 1].chapterUid);
  if (idx + 1 < chapters.length) out.next_id = String(chapters[idx + 1].chapterUid);
  const ct = await readChapterText(bookId, meta.chapterUid, info.format || "epub");
  if (ct.empty || !ct.paragraphs.length) {
    out.locked = true;
    out.notice = "这一章需要在微信读书里购买或开通会员后才能读";
  } else {
    out.paragraphs = ct.paragraphs;
  }
  return out;
}

export async function saveChapterProgress(
  bookId: string, itemId: string, paragraph: number, offset: number,
): Promise<void> {
  const uid = parseInt(itemId, 10);
  if (!uid) return;
  await uploadProgress(bookId, uid, uid, Math.min(99, Math.max(1, paragraph)));
}

// ---------- 登录 ----------

export async function authStatus(): Promise<any> {
  const a = await apiAuthStatus();
  return {
    authenticated: a.signedIn,
    user_id: a.vid,
    nickname: a.account,
  };
}

export function importCookie(raw: string): void {
  apiImportCookie(raw);
}

export async function logout(): Promise<void> {
  apiLogout();
}
