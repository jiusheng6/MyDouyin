import type {
  AuthInfo,
  PlayProgressEvent,
  WatchRecord,
  BrowsePage,
  BrowseQuery,
  CalendarDay,
  CatalogCard,
  DanmakuItem,
  EpisodeItem,
  EpisodePage,
  EpisodeResolve,
  FeedSection,
  HomeFeed,
  LineOption,
  ResolvedStream,
  SeasonVariant,
  ShortDramaFeed,
  Suggestion,
  WorkDetail,
} from "../../../../sdk/mydouyin-plugin";
import { siteDanmaku } from "./danmu.ts";
import { api, SiteError, trimStr } from "./site.ts";

const PAGE_SIZE = 24;
const EPISODE_PAGE_SIZE = 200; // the most the site gives at once
const MAX_EPISODES = 2000;
const CALENDAR_PAGE_SIZE = 50; // likewise
const CALENDAR_PAGES = 2; // all series, anime and variety of a day, the hottest 100 of its films
const CALENDAR_CONCURRENCY = 4;
const CALENDAR_KINDS = ["series", "anime", "variety", "movie"];
const MAX_TICKET_FAILURES = 3;
const HISTORY_PAGE_SIZE = 100;
const HISTORY_PAGES = 3;

function list(v: unknown): any[] {
  return Array.isArray(v) ? v : [];
}

function firstText(...vals: unknown[]): string {
  return vals.map(trimStr).find((s) => s !== "") || "";
}

function toInt(v: unknown): number {
  const n = Math.trunc(Number(v));
  return Number.isFinite(n) && n > 0 ? n : 0;
}

function texts(v: unknown): string[] {
  return list(v).map(trimStr).filter(Boolean);
}

function query(params: Record<string, string | number>): string {
  const q = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) {
    if (value !== "") q.set(key, String(value));
  }
  return q.toString();
}

function toCard(w: any): CatalogCard {
  return {
    id: firstText(w?.variant_id, w?.selected_variant_id, w?.default_variant_id, w?.id),
    work_id: trimStr(w?.work_id),
    title: trimStr(w?.title),
    content_kind: trimStr(w?.content_kind),
    year: toInt(w?.year),
    area: trimStr(w?.area),
    language: trimStr(w?.language),
    genres: texts(w?.genres),
    actors: texts(w?.actors),
    directors: texts(w?.directors),
    poster_url: trimStr(w?.poster_url),
    backdrop_url: firstText(w?.backdrop_url, w?.carousel_url),
    remarks: firstText(w?.latest_episode_label, w?.remarks, w?.episode_progress_text),
    description: firstText(w?.description, w?.summary),
    heat_value: Number(w?.heat_value ?? w?.heat_score) || 0,
    playable: w?.availability?.playable !== false,
  };
}

function toCards(v: unknown): CatalogCard[] {
  return list(v)
    .map(toCard)
    .filter((c) => c.id !== "");
}

export async function homeFeed(cursor: string): Promise<HomeFeed> {
  const raw = await api(
    "GET",
    "/v1/feed/home?" + query({ scope: "public", mode: cursor ? "page" : "preview", sections: 6, cards: 12, cursor }),
  );
  const sections: FeedSection[] = list(raw?.sections)
    .map((s) => ({ id: trimStr(s?.id), title: trimStr(s?.title), cards: toCards(s?.cards) }))
    .filter((s) => s.cards.length > 0);
  const next = firstText(raw?.next_cursor, raw?.meta?.next_cursor);
  return { sections, next_cursor: next, has_more: next !== "" && next !== cursor };
}

export async function browseCatalog(q: BrowseQuery): Promise<BrowsePage> {
  const filters = q.filters || {};
  const page = toInt(q.page) || 1;
  const search = trimStr(q.query);
  const sort = firstText(q.sort, filters.sort) || (search ? "" : "heat_desc");
  const raw = await api(
    "GET",
    "/v1/browse/catalog?" +
      query({
        page,
        limit: toInt(q.limit) || PAGE_SIZE,
        q: search,
        query_mode: search ? "fast_v3" : "",
        search_fields: search ? "all" : "",
        kind: firstText(q.kind, filters.kind),
        genre: firstText(q.genre, filters.genre),
        area: firstText(q.area, filters.area),
        year: firstText(q.year, filters.year),
        sort,
        window: sort === "trending" ? "week" : "",
      }),
  );
  return { cards: toCards(raw?.cards), page, has_more: raw?.pagination?.has_more === true };
}

export async function suggest(prefix: string): Promise<Suggestion[]> {
  const raw = await api("GET", "/v1/suggest?" + query({ q: trimStr(prefix), mode: "home", scope: "public" }));
  return list(raw?.suggestions)
    .filter((s) => s?.type === "title")
    .map((s) => ({
      label: firstText(s.label, s.target?.title),
      subtitle: trimStr(s.subtitle),
      variant_id: firstText(s.variant_id, s.target?.variant_id),
      playable: true,
    }))
    .filter((s) => s.label !== "");
}

export async function shortDramaFeed(sort: string, cursor: string, limit: number): Promise<ShortDramaFeed> {
  const raw = await api("GET", "/v1/short-drama/feed?" + query({ sort: sort || "latest", limit: toInt(limit) || 12, cursor }));
  const items = list(raw?.items)
    .map((item) => ({
      card: toCard(item),
      playback_entry: {
        episode_id: trimStr(item?.playback_entry?.episode_id),
        token: trimStr(item?.playback_entry?.token),
        display_name: trimStr(item?.playback_entry?.display_name),
        episode_number: toInt(item?.playback_entry?.episode_number),
      },
    }))
    .filter((item) => item.card.id !== "" && item.playback_entry.token !== "");
  const next = trimStr(raw?.next_cursor);
  return { items, next_cursor: next, has_more: next !== "" && next !== cursor };
}

function calendarDay(day: any, cards: CatalogCard[]): CalendarDay {
  // The calendar sometimes omits the artwork on a second cut of the same release.
  for (const card of cards) {
    if (card.poster_url || !card.title || !card.year) continue;
    const sibling = cards.find((c) => c.poster_url && c.title === card.title && c.year === card.year &&
      c.content_kind === card.content_kind && c.remarks === card.remarks);
    if (sibling) card.poster_url = sibling.poster_url;
  }
  const date = trimStr(day?.date);
  if (!/^\d{4}-\d{2}-\d{2}$/.test(date)) throw new Error("看剧AI 的追剧表缺少日期");
  const [, month, dayOfMonth] = date.split("-").map(Number);
  const today = new Date(host.nowMillis() + 8 * 60 * 60 * 1000).toISOString().slice(0, 10); // the site's days are Beijing's
  const weekday = trimStr(day?.weekday_label);
  return {
    day: weekday,
    label: `${weekday} · ${month}月${dayOfMonth}日${date === today ? " · 今天" : ""}`,
    cards,
  };
}

/** One kind's titles of one weekday. */
async function calendarColumn(kind: string, weekday: number): Promise<CalendarDay> {
  let path = "/v1/watch-calendar?" + query({ week: "current", sort: "heat", kind, weekday, limit: CALENDAR_PAGE_SIZE });
  const cards: CatalogCard[] = [];
  const seen = new Set<string>();
  let day: any;
  for (let page = 0; page < CALENDAR_PAGES && path.startsWith("/v1/watch-calendar?"); page++) {
    const raw = await api("GET", path);
    day = list(raw?.days).find((d) => d?.weekday === weekday) || day;
    const group = day?.groups?.[kind];
    for (const card of toCards(group?.preview)) {
      if (!seen.has(card.id)) cards.push(card);
      seen.add(card.id);
    }
    path = trimStr(group?.more_url);
  }
  return calendarDay(day, cards);
}

export async function watchCalendar(kind: string): Promise<CalendarDay[]> {
  if (!CALENDAR_KINDS.includes(kind)) {
    const raw = await api("GET", "/v1/watch-calendar?" + query({ week: "current", sort: "heat", kind: "all" }));
    return list(raw?.days).map((day) =>
      calendarDay(
        day,
        CALENDAR_KINDS.flatMap((k) => toCards(day?.groups?.[k]?.preview)),
      ),
    );
  }
  const days: CalendarDay[] = new Array(7);
  let next = 0;
  const worker = async () => {
    while (next < days.length) {
      const i = next++;
      days[i] = await calendarColumn(kind, i + 1);
    }
  };
  await Promise.all(Array.from({ length: CALENDAR_CONCURRENCY }, worker));
  return days;
}

function toVariants(raw: any[]): SeasonVariant[] {
  const labels = raw.map((v) => firstText(v?.season, v?.season_label, v?.title));
  return raw
    .map((v, i) => ({
      id: firstText(v?.variant_id, v?.id),
      title: trimStr(v?.title),
      // Two cuts of a season, such as its Cantonese one, share a season label.
      season: labels.indexOf(labels[i]) === labels.lastIndexOf(labels[i]) ? labels[i] : firstText(v?.title, labels[i]),
      remarks: trimStr(v?.remarks),
    }))
    .filter((v) => v.id !== "");
}

export async function detail(id: string): Promise<WorkDetail> {
  const raw = await api("GET", `/v1/catalog/${encodeURIComponent(id)}/detail`);
  const card = toCard(raw);
  return {
    card: { ...card, id: card.id || id },
    description: card.description,
    current_episode_count: toInt(raw?.current_episode_count),
    total_episode_count: toInt(raw?.total_episode_count),
    episode_progress_text: firstText(raw?.episode_progress_text, raw?.remarks),
    variants: toVariants(list(raw?.variants)),
  };
}

export async function episodes(id: string, offset: number, limit: number): Promise<EpisodePage> {
  const from = toInt(offset);
  const size = Math.min(toInt(limit) || EPISODE_PAGE_SIZE, EPISODE_PAGE_SIZE);
  const raw = await api(
    "GET",
    `/v1/catalog/${encodeURIComponent(id)}/episodes?` + query({ limit: size, offset: from, fallback: "default" }),
  );
  const items: EpisodeItem[] = list(raw?.episodes).map((ep, i) => ({
    id: trimStr(ep?.id),
    number: toInt(ep?.number) || from + i + 1, // a film's has none
    title: trimStr(ep?.title),
    token: trimStr(ep?.token),
  }));
  return {
    episodes: items,
    offset: from,
    limit: size,
    total_count: toInt(raw?.episode_pagination?.total_count) || from + items.length,
    has_more: raw?.episode_pagination?.has_more === true && items.length > 0,
  };
}

export async function allEpisodes(id: string): Promise<EpisodeItem[]> {
  const all: EpisodeItem[] = [];
  for (let more = true; more && all.length < MAX_EPISODES; ) {
    const page = await episodes(id, all.length, EPISODE_PAGE_SIZE);
    all.push(...page.episodes);
    more = page.has_more;
  }
  return all;
}

function qualityOf(label: string): string {
  if (/4K/i.test(label)) return "4K";
  return /\d{3,4}P/i.exec(label)?.[0].toUpperCase() || "";
}

function toLine(w: any): LineOption {
  const url = trimStr(w?.url);
  const ticket = w?.resolve_required === true || url.startsWith("resolve://");
  const label = firstText(w?.label, w?.provider_id);
  let kind = trimStr(w?.url_kind);
  if (!ticket && kind !== "m3u8" && kind !== "mp4") kind = /\.m3u8(\?|$)/i.test(url) ? "m3u8" : "mp4";
  return {
    id: trimStr(w?.id),
    provider_id: trimStr(w?.provider_id),
    label,
    url,
    url_kind: kind,
    resolve_required: ticket,
    preference_weight: toInt(w?.preference_weight),
    quality: qualityOf(label),
  };
}

export async function resolveEpisode(token: string): Promise<EpisodeResolve> {
  const raw = await api("GET", `/v1/playback/resolve/${encodeURIComponent(token)}?view=compact`);
  const episode = raw?.current_episode;
  return {
    episode_id: trimStr(episode?.id),
    episode_token: firstText(episode?.token, raw?.token, token),
    display_name: trimStr(episode?.display_name),
    episode_number: toInt(episode?.episode_number),
    prev_episode_token: trimStr(episode?.previous_episode_token),
    next_episode_token: trimStr(episode?.next_episode_token),
    lines: list(raw?.line_options)
      .map(toLine)
      .filter((line) => line.resolve_required ? !!line.url : /^https?:\/\//i.test(line.url))
      .sort((a, b) => (b.preference_weight || 0) - (a.preference_weight || 0)),
  };
}

function needsAccount(e: unknown): e is SiteError {
  return e instanceof SiteError && e.status === 401 && e.code === "playback_user_session_required";
}

/** The session the site's own page gives a visitor: its official lines play for no one without one (#1949). */
async function startVisitorSession(): Promise<void> {
  let id = trimStr(host.kvGet("anonymousId"));
  if (!id) {
    id = "web_" + host.randomHex(16);
    host.kvSet("anonymousId", id);
  }
  await api("POST", "/v1/users/anonymous", { anonymous_id: id });
}

export async function resolveLine(ticket: string): Promise<LineOption> {
  const ask = () => api("POST", "/v1/playback/resolve-line?view=compact", { ticket: ticket.replace(/^resolve:\/\//, "") });
  let raw: any;
  try {
    raw = await ask().catch(async (e) => {
      // An account's session that ran out is the user's to renew, not to replace with a visitor's.
      if (!needsAccount(e) || host.kvGet("__session_authenticated") === "true") throw e;
      await startVisitorSession().catch(() => { throw e; });
      return ask();
    });
  } catch (e) {
    if (needsAccount(e)) {
      throw new SiteError(e.status, e.code, "这条官方线路要登录看剧AI 才能播放，请换一条线路");
    }
    throw e;
  }
  const line = toLine(raw?.line);
  if (!/^https?:\/\//.test(line.url)) throw new Error("看剧AI 没有给出这条线路的播放地址，请换一条线路");
  return line;
}

export function logout(): void {
  host.kvSet("accountScope", null);
  host.clearCookies();
}

export function importCookie(raw: string): void {
  if (!raw.includes("=")) throw new Error("请粘贴看剧AI 的完整 Cookie");
  logout();
  host.importCookie(raw, host.config().baseUrl);
}

export async function authStatus(): Promise<AuthInfo> {
  const guest = { signed_in: false, is_guest: true };
  if (host.kvGet("__session_authenticated") !== "true") return guest;
  let me;
  try {
    me = await api("GET", "/v1/users/me");
  } catch (e) {
    if (!(e instanceof SiteError && e.status === 401)) throw e;
  }
  if (me?.authenticated !== true || !trimStr(me.id)) {
    host.kvSet("accountScope", null);
    return guest;
  }
  if (!host.kvGet("accountScope")) host.kvSet("accountScope", host.randomHex(16));
  const quota = await api("GET", "/v1/users/me/quota?view=summary", undefined, true).catch(() => null);
  return {
    signed_in: true, user_id: me.id, nickname: firstText(me.display_name, me.id),
    quota_used: toInt(quota?.used_tokens), quota_max: toInt(quota?.limit_tokens),
  };
}

async function resumeSeconds(episode: EpisodeResolve): Promise<number> {
  const history = await api("GET", "/v1/users/me/history?limit=24&update_view=text", undefined, true);
  const item = list(history?.items).find((h) =>
    episode.episode_id && h.episode_id ? h.episode_id === episode.episode_id : h.resume?.episode_token === episode.episode_token,
  );
  return toInt(item?.position_seconds);
}

function toWatchRecord(h: any): WatchRecord {
  const card = toCard({ ...h?.card, ...h });
  return {
    card: { ...card, poster_url: firstText(h?.poster_url, h?.card?.poster_url) },
    episode_id: firstText(h?.episode_id, h?.resume?.episode_id),
    episode_token: trimStr(h?.resume?.episode_token),
    episode_number: toInt(h?.episode_number) || toInt(h?.resume?.episode_number),
    episode_title: firstText(h?.episode_label, h?.resume?.episode_label),
    position_sec: toInt(h?.position_seconds),
    duration_sec: toInt(h?.duration_seconds),
    watched_at: Date.parse(firstText(h?.watched_at, h?.updated_at)) || 0,
  };
}

export async function watchHistory(): Promise<WatchRecord[]> {
  const records: WatchRecord[] = [];
  let cursor = "";
  for (let page = 0; page < HISTORY_PAGES; page++) {
    const raw = await api("GET", "/v1/users/me/history?" + query({ limit: HISTORY_PAGE_SIZE, update_view: "text", cursor }));
    records.push(...list(raw?.items).map(toWatchRecord).filter((r) => r.card.id !== "" && r.watched_at > 0));
    const next = firstText(raw?.next_cursor, raw?.meta?.next_cursor);
    if (!next || next === cursor) break;
    cursor = next;
  }
  return records;
}

export async function reportPlayProgress(ev: PlayProgressEvent): Promise<void> {
  const position = Math.trunc(ev.position_sec || 0);
  if (!ev.work_id || !ev.episode_id || position <= 0 || ev.event === "start") return;
  const scope = host.kvGet("accountScope");
  if (!scope || ev.play_session_id !== scope) return;
  const op = {
    op_id: host.randomHex(16), type: "history_upsert",
    payload: {
      variant_id: ev.work_id, episode_id: ev.episode_id, episode_token: ev.episode_token,
      position_seconds: position, duration_seconds: ev.duration_sec ? Math.trunc(ev.duration_sec) : undefined,
      watched_at: new Date(host.nowMillis()).toISOString(),
    },
  };
  const result = await api("POST", "/v1/users/me/library/sync", { ops: [op] });
  if (!list(result?.accepted_op_ids).includes(op.op_id)) throw new Error("看剧AI 未接受观看进度");
}

export async function resolvePlayable(token: string, preferred: string): Promise<ResolvedStream> {
  const episode = await resolveEpisode(token);
  const want = trimStr(preferred).toLowerCase();
  const wanted = (l: LineOption) => want !== "" && [l.provider_id, l.label, l.id].some((s) => s.toLowerCase() === want);
  const first = episode.lines.filter(wanted);
  const tickets = episode.lines.filter((l) => !wanted(l) && l.resolve_required);
  const direct = episode.lines.filter((l) => !wanted(l) && !l.resolve_required);

  let failures = 0;
  let failure: unknown;
  for (const candidate of want === "direct" ? [...first, ...direct, ...tickets] : [...first, ...tickets, ...direct]) {
    let line = candidate;
    if (candidate.resolve_required) {
      if (failures >= MAX_TICKET_FAILURES) continue;
      try {
        line = await resolveLine(candidate.url);
      } catch (e) {
        failure = e;
        failures = needsAccount(e) ? MAX_TICKET_FAILURES : failures + 1; // an account is asked for by all tickets alike
        continue;
      }
    }
    const scope = trimStr(host.kvGet("accountScope"));
    return {
      play_session_id: scope,
      resume_position_sec: scope ? await resumeSeconds(episode).catch(() => 0) : 0,
      stream_url: line.url,
      url_kind: line.url_kind,
      provider_id: candidate.provider_id,
      label: candidate.label,
      sniff_container_magic: true, // some MP4s are served as image/jpeg
      episode_id: episode.episode_id,
      episode_token: episode.episode_token,
      display_name: episode.display_name,
      next_episode_token: episode.next_episode_token,
      lines: episode.lines,
    };
  }
  throw failure || new Error("这一集暂时没有可用线路");
}

export function danmaku(
  episodeId: string,
  emitBatch: (batch: DanmakuItem[]) => boolean | undefined,
): Promise<DanmakuItem[]> {
  return siteDanmaku(episodeId, emitBatch);
}
