import type {
  BrowsePage,
  BrowseQuery,
  CatalogCard,
  CommentItem,
  CommentsPage,
  DanmakuItem,
  EpisodeItem,
  EpisodePage,
  EpisodeResolve,
  FeedSection,
  HomeFeed,
  LineOption,
  ResolvedStream,
  Suggestion,
  WorkDetail,
} from "../../types/mydouyin-plugin";

declare const host: {
  config(): { baseUrl: string };
  getCookieHeader(rawUrl: string): string;
  randomHex(numBytes: number): string;
};

type JsonObject = Record<string, unknown>;

interface VideoData {
  dougaId: string;
  currentVideoId: string;
  title: string;
  description: string;
  coverUrl: string;
  durationMillis: number;
  danmakuCount: number;
  commentCount: number;
  channelName: string;
  userName: string;
  userAvatar: string;
  currentVideoInfo: JsonObject;
}

interface Representation {
  id: string;
  url: string;
  backupUrls: string[];
  qualityType: string;
  qualityLabel: string;
  width: number;
  height: number;
}

interface LiveRoom {
  authorId: string;
  liveId: string;
  title: string;
  onlineCount: number;
  formatOnlineCount: string;
  coverUrls: string[];
  userName: string;
  userAvatar: string;
  typeName: string;
}

interface LivePage {
  rooms: LiveRoom[];
  nextCursor: string;
}

interface VisitorAuth {
  base: string;
  userId: string;
  visitorST: string;
}

const USER_AGENT =
  "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36";
const DEFAULT_BASE_URL = "https://www.acfun.cn";
const LIVE_BASE_URL = "https://live.acfun.cn";
let visitorDid = "";
let visitorDidBase = "";
let visitorAuth: VisitorAuth | null = null;
const CHANNELS: Record<string, { id: string; title: string; channelId: string }> = {
  home: { id: "", title: "推荐", channelId: "" },
  anime: { id: "anime", title: "番剧动画", channelId: "1" },
  game: { id: "game", title: "游戏", channelId: "59" },
  music: { id: "music", title: "音乐", channelId: "58" },
  technology: { id: "technology", title: "科技", channelId: "70" },
  life: { id: "life", title: "生活", channelId: "201" },
  fishpond: { id: "fishpond", title: "鱼塘", channelId: "125" },
  live: { id: "live", title: "直播", channelId: "__live" },
};

function apiBase(): string {
  const base = (host.config().baseUrl || "").trim().replace(/\/+$/, "");
  return base || DEFAULT_BASE_URL;
}

function isTestFixture(): boolean {
  const base = (host.config().baseUrl || "").trim().replace(/\/+$/, "");
  return base !== "" && base !== DEFAULT_BASE_URL;
}

function liveURL(path: string): string {
  return `${isTestFixture() ? apiBase() : LIVE_BASE_URL}${path}`;
}

function visitorURL(path: string): string {
  return `${isTestFixture() ? apiBase() : "https://id.app.acfun.cn"}${path}`;
}

function playURL(path: string): string {
  return `${isTestFixture() ? apiBase() : "https://api.kuaishouzt.com"}${path}`;
}

function isObject(value: unknown): value is JsonObject {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function stringValue(value: unknown): string {
  if (typeof value === "string") return value.trim();
  if (typeof value === "number" && Number.isFinite(value)) return String(value);
  return "";
}

function numberValue(value: unknown): number {
  return typeof value === "number" && Number.isFinite(value) ? value : 0;
}

function objectValue(value: unknown): JsonObject {
  return isObject(value) ? value : {};
}

function arrayValue(value: unknown): unknown[] {
  return Array.isArray(value) ? value : [];
}

function firstImage(value: unknown): string {
  const list = arrayValue(value);
  const first = list[0];
  return isObject(first) ? stringValue(first.url) : stringValue(first);
}

async function requestAt(url: string, init: RequestInit, referer: string): Promise<Response> {
  const response = await fetch(url, {
    ...init,
    headers: {
      Accept: "application/json, text/plain, */*",
      "User-Agent": USER_AGENT,
      Referer: referer,
      ...(init.headers || {}),
    },
  });
  if (!response.ok) throw new Error(`AcFun 请求失败：HTTP ${response.status}`);
  return response;
}

async function request(path: string, init: RequestInit = {}): Promise<unknown> {
  return (await requestAt(apiBase() + path, init, `${DEFAULT_BASE_URL}/`)).json();
}

async function liveRequest(path: string, init: RequestInit = {}): Promise<unknown> {
  return (await requestAt(liveURL(path), init, `${LIVE_BASE_URL}/`)).json();
}

async function requestText(path: string): Promise<string> {
  const response = await requestAt(apiBase() + path, {}, `${DEFAULT_BASE_URL}/`);
  return response.text();
}

function queryString(values: Record<string, string>): string {
  const q = new URLSearchParams();
  for (const [key, value] of Object.entries(values)) {
    if (value) q.set(key, value);
  }
  return q.toString();
}

function parseLiveRoom(raw: unknown): LiveRoom | null {
  const item = objectValue(raw);
  const authorId = stringValue(item.authorId);
  if (!authorId) return null;
  const user = objectValue(item.user);
  const type = objectValue(item.type);
  return {
    authorId,
    liveId: stringValue(item.liveId),
    title: stringValue(item.title) || "AcFun 直播",
    onlineCount: numberValue(item.onlineCount),
    formatOnlineCount: stringValue(item.formatOnlineCount),
    coverUrls: arrayValue(item.coverUrls).map(stringValue).filter(Boolean),
    userName: stringValue(user.name),
    userAvatar: stringValue(user.headUrl),
    typeName: stringValue(type.name),
  };
}

async function fetchLiveList(cursor: string): Promise<LivePage> {
  const raw = objectValue(await liveRequest(`/api/channel/list?${queryString({ count: "24", pcursor: cursor })}`));
  const data = objectValue(raw.channelListData);
  const rooms: LiveRoom[] = [];
  for (const item of arrayValue(data.liveList)) {
    const room = parseLiveRoom(item);
    if (room) rooms.push(room);
  }
  return {
    rooms,
    nextCursor: stringValue(raw.pcursor || data.pcursor),
  };
}

async function livePage(page: number, limit: number): Promise<CardPage> {
  const current = await fetchLiveList(page > 1 ? String(page - 1) : "");
  const cards = current.rooms.slice(0, limit).map(liveCard);
  return { cards, hasMore: Boolean(current.nextCursor && current.nextCursor !== "no_more") };
}

async function fetchLiveRoom(authorId: string): Promise<LiveRoom | null> {
  const raw = objectValue(await liveRequest(`/api/live/info?${queryString({ authorId })}`));
  return parseLiveRoom(raw);
}

function liveCard(room: LiveRoom): CatalogCard {
  const cover = room.coverUrls.find((url) => !/(?:imageView2|\/w\/198\b)/i.test(url)) || room.coverUrls[0] || "";
  const popularity = room.formatOnlineCount || (room.onlineCount > 0 ? String(room.onlineCount) : "");
  return {
    id: `live:${room.authorId}`,
    work_id: `live:${room.authorId}`,
    title: room.title,
    content_kind: "live",
    kind_label: room.typeName || "直播",
    poster_url: cover,
    remarks: popularity ? `${popularity} 人气` : undefined,
    avatar_url: room.userAvatar,
    author_id: room.authorId,
    playable: true,
  };
}

function liveAuthorID(raw: string): string {
  const value = (raw || "").trim();
  const match = /^(?:live:|\/live\/)(\d+)$/i.exec(value);
  return match ? match[1] : "";
}

function videoID(raw: string): string {
  const value = (raw || "").trim().replace(/^ac/i, "");
  if (!/^\d+$/.test(value)) throw new Error("AcFun 视频 ID 无效");
  return value;
}

async function visitorLogin(force = false): Promise<VisitorAuth> {
  const base = liveURL("/");
  if (!force && visitorAuth?.base === base) return visitorAuth;
  if (visitorDidBase !== base) {
    visitorDidBase = base;
    visitorDid = "";
    visitorAuth = null;
  }
  const cookie = host.getCookieHeader(`${LIVE_BASE_URL}/`);
  const didMatch = /(?:^|;\s*)_did=([^;]+)/.exec(cookie);
  visitorDid = didMatch ? decodeURIComponent(didMatch[1]) : visitorDid || `web_${host.randomHex(8).toUpperCase()}`;
  const raw = objectValue(await (await requestAt(visitorURL("/rest/app/visitor/login"), {
    method: "POST",
    headers: {
      "Content-Type": "application/x-www-form-urlencoded",
      Origin: LIVE_BASE_URL,
      Cookie: `_did=${visitorDid}`,
    },
    body: "sid=acfun.api.visitor",
  }, `${LIVE_BASE_URL}/`)).json());
  if (numberValue(raw.result) !== 0) throw new Error("AcFun 访客登录失败");
  const userId = stringValue(raw.userId);
  const visitorST = stringValue(raw["acfun.api.visitor_st"]);
  if (!userId || !visitorST) throw new Error("AcFun 访客登录响应缺少凭据");
  visitorAuth = { base, userId, visitorST };
  return visitorAuth;
}

async function startLivePlay(authorId: string, auth: VisitorAuth): Promise<JsonObject> {
  const url = playURL(`/rest/zt/live/web/startPlay?${queryString({
    subBiz: "mainApp",
    kpn: "ACFUN_APP",
    kpf: "PC_WEB",
    userId: auth.userId,
    did: visitorDid,
    "acfun.api.visitor_st": auth.visitorST,
  })}`);
  const response = await requestAt(url, {
    method: "POST",
    headers: { "Content-Type": "application/x-www-form-urlencoded" },
    body: `authorId=${encodeURIComponent(authorId)}&pullStreamType=FLV`,
  }, `${LIVE_BASE_URL}/`);
  return objectValue(await response.json());
}

interface LiveRepresentation {
  id: string;
  level: string;
  name: string;
  url: string;
  bitrate: number;
}

function parseLiveRepresentations(raw: JsonObject): LiveRepresentation[] {
  const data = objectValue(raw.data);
  const videoPlayRes = stringValue(data.videoPlayRes);
  const manifest = objectValue(JSON.parse(videoPlayRes)).liveAdaptiveManifest;
  const firstManifest = objectValue(arrayValue(manifest)[0]);
  const adaptationSet = objectValue(arrayValue(firstManifest.adaptationSet)[0] || firstManifest.adaptationSet);
  const out: LiveRepresentation[] = [];
  for (const item of arrayValue(adaptationSet.representation)) {
    const rep = objectValue(item);
    const url = stringValue(rep.url);
    if (!url) continue;
    out.push({
      id: stringValue(rep.id),
      level: stringValue(rep.level),
      name: stringValue(rep.name),
      url,
      bitrate: numberValue(rep.bitrate) || numberValue(rep.level),
    });
  }
  out.sort((a, b) => b.bitrate - a.bitrate);
  if (out.length === 0) throw new Error("该主播当前未开播");
  return out;
}

function liveLineFor(rep: LiveRepresentation, index: number): LineOption {
  const quality = rep.name || rep.level || `线路 ${index + 1}`;
  const provider = `live_${rep.level || rep.id || index + 1}`;
  return {
    id: provider,
    provider_id: provider,
    label: quality,
    url: rep.url,
    url_kind: "live",
    resolve_required: false,
    preference_weight: rep.bitrate,
    quality,
  };
}

async function liveLines(authorId: string, preferredProviderID: string): Promise<{ chosen: LineOption; lines: LineOption[] }> {
  let auth = await visitorLogin();
  let response = await startLivePlay(authorId, auth);
  if (numberValue(response.result) !== 1) {
    auth = await visitorLogin(true);
    response = await startLivePlay(authorId, auth);
  }
  if (numberValue(response.result) !== 1) throw new Error("该主播当前未开播");
  const lines = parseLiveRepresentations(response).map(liveLineFor);
  const preferred = (preferredProviderID || "").trim().toLowerCase();
  const chosen = lines.find((line) =>
    [line.provider_id, line.id, line.quality, line.label].some((value) => value.toLowerCase() === preferred)
  ) || lines[0];
  return { chosen, lines };
}

function parseCard(raw: unknown, fallbackChannel = ""): CatalogCard | null {
  const item = objectValue(raw);
  const rawID = stringValue(item.contentId || item.dougaId || item.videoId || item.id);
  const id = rawID.replace(/^ac/i, "");
  const title = stringValue(item.contentTitle || item.title || item.emTitle).replace(/<[^>]+>/g, "");
  if (!id || !title) return null;
  const cover = stringValue(item.videoCover || item.coverUrl);
  const user = objectValue(item.user);
  const channel = stringValue(item.channelName || objectValue(item.channel).name || fallbackChannel);
  const count = numberValue(item.viewCount || item.viewCountValue);
  const durationMillis = numberValue(item.durationMillis);
  return {
    id: `ac${id}`,
    work_id: `ac${id}`,
    title,
    content_kind: "video",
    kind_label: channel || "视频",
    genres: channel ? [channel] : undefined,
    poster_url: cover,
    description: stringValue(item.description || item.decr),
    remarks: count > 0 ? `${count} 次播放` : stringValue(item.playDuration || item.duration),
    heat_value: count,
    duration_sec: durationMillis > 0 ? durationMillis / 1000 : undefined,
    avatar_url: stringValue(user.headUrl || item.userImg),
    playable: true,
  };
}

function parseRankCards(raw: unknown, channel = ""): CatalogCard[] {
  const root = objectValue(raw);
  const source = arrayValue(root.rankList);
  const out: CatalogCard[] = [];
  for (const item of source) {
    const card = parseCard(item, channel);
    if (card) out.push(card);
  }
  return out;
}

interface CardPage {
  cards: CatalogCard[];
  hasMore: boolean;
}

async function rankCards(channelId: string): Promise<CatalogCard[]> {
  const raw = await request(`/rest/pc-direct/rank/channel?${queryString({
    channelId,
    subChannelId: "",
    rankLimit: "30",
    rankPeriod: "WEEK",
    pCursor: "1",
  })}`);
  return parseRankCards(raw, channelId ? `分区 ${channelId}` : "推荐");
}

async function searchCards(keyword: string, page: number, limit: number): Promise<CardPage> {
  const raw = await request(`/rest/pc-direct/search/video?${queryString({
    keyword,
    pCursor: String(Math.max(1, page)),
  })}`);
  const root = objectValue(raw);
  const cards: CatalogCard[] = [];
  for (const item of arrayValue(root.videoList)) {
    const card = parseCard(item);
    if (card) cards.push(card);
    if (cards.length >= limit) break;
  }
  const pageNum = numberValue(root.pageNum) || page;
  const pageSize = numberValue(root.pageSize) || arrayValue(root.videoList).length;
  const totalNum = numberValue(root.totalNum);
  return { cards, hasMore: totalNum > 0 ? pageNum * pageSize < totalNum : cards.length >= limit };
}

function categoryForQuery(q: BrowseQuery): { title: string; channelId: string } {
  const raw = (q.filters?.channel || q.kind || "home").trim().toLowerCase();
  if (CHANNELS[raw]) return CHANNELS[raw];
  for (const item of Object.values(CHANNELS)) {
    if (item.channelId === raw) return item;
  }
  return CHANNELS.home;
}

function extractAssignedObject(html: string, marker: string): JsonObject {
  const start = html.indexOf(marker);
  if (start < 0) throw new Error("AcFun 视频页缺少 videoInfo");
  const objectStart = html.indexOf("{", start + marker.length);
  if (objectStart < 0) throw new Error("AcFun 视频页 videoInfo 格式异常");
  let depth = 0;
  let quoted = false;
  let escaped = false;
  for (let i = objectStart; i < html.length; i++) {
    const ch = html[i];
    if (quoted) {
      if (escaped) escaped = false;
      else if (ch === "\\") escaped = true;
      else if (ch === '"') quoted = false;
      continue;
    }
    if (ch === '"') {
      quoted = true;
      continue;
    }
    if (ch === "{") depth++;
    if (ch === "}") {
      depth--;
      if (depth === 0) {
        const parsed: unknown = JSON.parse(html.slice(objectStart, i + 1));
        return objectValue(parsed);
      }
    }
  }
  throw new Error("AcFun 视频页 videoInfo 未闭合");
}

function parseVideoInfo(raw: JsonObject): VideoData {
  const channel = objectValue(raw.channel);
  const user = objectValue(raw.user);
  const current = objectValue(raw.currentVideoInfo);
  const dougaId = stringValue(raw.dougaId);
  const currentVideoId = stringValue(raw.currentVideoId || current.id);
  if (!dougaId || !currentVideoId) throw new Error("AcFun 视频详情缺少视频 ID");
  return {
    dougaId,
    currentVideoId,
    title: stringValue(raw.title) || `AcFun 视频 ${dougaId}`,
    description: stringValue(raw.description),
    coverUrl: stringValue(raw.coverUrl),
    durationMillis: numberValue(current.durationMillis || raw.durationMillis),
    danmakuCount: numberValue(raw.danmakuCount || current.danmakuCount),
    commentCount: numberValue(raw.commentCountRealValue || raw.commentCount),
    channelName: stringValue(channel.name),
    userName: stringValue(user.name),
    userAvatar: stringValue(user.headUrl),
    currentVideoInfo: current,
  };
}

async function video(id: string): Promise<VideoData> {
  const normalized = videoID(id);
  const html = await requestText(`/v/ac${normalized}`);
  return parseVideoInfo(extractAssignedObject(html, "window.videoInfo"));
}

function parseRepresentations(info: VideoData): Representation[] {
  const raw = stringValue(info.currentVideoInfo.ksPlayJson);
  if (!raw) throw new Error("AcFun 视频没有可用播放清单");
  const parsed: unknown = JSON.parse(raw);
  const root = objectValue(parsed);
  const sets = arrayValue(root.adaptationSet);
  const first = objectValue(sets[0]);
  const out: Representation[] = [];
  for (const item of arrayValue(first.representation)) {
    const representation = objectValue(item);
    const url = stringValue(representation.url);
    if (!url) continue;
    const backupUrls = Array.isArray(representation.backupUrl)
      ? representation.backupUrl.map(stringValue).filter(Boolean)
      : [stringValue(representation.backupUrl)].filter(Boolean);
    out.push({
      id: stringValue(representation.id),
      url,
      backupUrls,
      qualityType: stringValue(representation.qualityType),
      qualityLabel: stringValue(representation.qualityLabel),
      width: numberValue(representation.width),
      height: numberValue(representation.height),
    });
  }
  if (out.length === 0) throw new Error("AcFun 视频没有可用播放清晰度");
  return out;
}

function episodeID(raw: string): string {
  const value = (raw || "").trim();
  return /^ac/i.test(value) ? `ac${value.slice(2)}` : `ac${value}`;
}

function cardFromVideo(info: VideoData): CatalogCard {
  return {
    id: episodeID(info.dougaId),
    work_id: episodeID(info.dougaId),
    title: info.title,
    content_kind: "video",
    kind_label: info.channelName || "AcFun 视频",
    genres: info.channelName ? [info.channelName] : undefined,
    poster_url: info.coverUrl,
    description: info.description,
    remarks: info.danmakuCount > 0 ? `${info.danmakuCount} 条弹幕` : undefined,
    avatar_url: info.userAvatar,
    playable: true,
  };
}

export async function homeFeed(_cursor: string): Promise<HomeFeed> {
  const channels = [CHANNELS.home, CHANNELS.anime, CHANNELS.game, CHANNELS.music];
  const results = await Promise.all([
    ...channels.map((channel) => rankCards(channel.channelId)),
    livePage(1, 30).then((page) => page.cards),
  ]);
  const sections: FeedSection[] = [];
  channels.forEach((channel, index) => {
    const cards = results[index];
    if (cards.length > 0) sections.push({ id: channel.id || "home", title: channel.title, type: "grid", cards });
  });
  const liveCards = results[channels.length];
  if (liveCards.length > 0) sections.push({ id: "live", title: "正在直播", type: "grid", cards: liveCards });
  return { sections, has_more: false };
}

export async function browseCatalog(q: BrowseQuery): Promise<BrowsePage> {
  const page = Math.max(1, q.page || 1);
  const limit = Math.min(30, Math.max(1, q.limit || 24));
  if (q.query?.trim()) {
    const result = await searchCards(q.query.trim(), page, limit);
    return { cards: result.cards, page, has_more: result.hasMore };
  }
  const category = categoryForQuery(q);
  if (category.id === "live") {
    const result = await livePage(page, limit);
    return { cards: result.cards, page, has_more: result.hasMore };
  }
  if (page > 1) return { cards: [], page, has_more: false };
  const cards = (await rankCards(category.channelId)).slice(0, limit);
  return { cards, page, has_more: false };
}

export async function suggest(prefix: string): Promise<Suggestion[]> {
  const keyword = (prefix || "").trim();
  if (!keyword) {
    return Object.values(CHANNELS).map((channel) => ({
      label: channel.title,
      subtitle: channel.id === "live" ? "正在直播" : channel.channelId ? `分区 ${channel.channelId}` : "全站推荐",
      variant_id: channel.id || "home",
      playable: false,
    }));
  }
  const cards = (await searchCards(keyword, 1, 6)).cards;
  return cards.map((card) => ({
    label: card.title,
    subtitle: card.remarks,
    variant_id: card.id,
    playable: true,
  }));
}

export async function detail(variantID: string): Promise<WorkDetail> {
  const authorId = liveAuthorID(variantID);
  if (authorId) {
    const room = await fetchLiveRoom(authorId);
    const card = room ? liveCard(room) : {
      id: `live:${authorId}`,
      work_id: `live:${authorId}`,
      title: `AcFun 直播 ${authorId}`,
      content_kind: "live",
      kind_label: "直播",
      playable: true,
    };
    return {
      card,
      description: room ? `${room.userName || "AcFun 用户"} · ${room.typeName || "直播"}` : "AcFun 直播间",
      current_episode_count: 1,
      total_episode_count: 1,
      episode_progress_text: room && !room.liveId ? "当前未开播" : "正在直播",
    };
  }
  const info = await video(variantID);
  return {
    card: cardFromVideo(info),
    description: [info.description, info.channelName, `${info.commentCount} 条评论`, `${info.danmakuCount} 条弹幕`]
      .filter(Boolean)
      .join("\n"),
    current_episode_count: 1,
    total_episode_count: 1,
    episode_progress_text: "单集视频",
  };
}

export async function episodes(variantID: string, offset: number, _limit: number): Promise<EpisodePage> {
  const liveID = liveAuthorID(variantID);
  if (liveID) {
    if (offset > 0) return { episodes: [], offset, limit: 1, total_count: 1, has_more: false };
    return { episodes: [{ id: `live:${liveID}`, number: 1, title: "正在直播", token: `live:${liveID}` }], offset: 0, limit: 1, total_count: 1, has_more: false };
  }
  if (offset > 0) return { episodes: [], offset, limit: 1, total_count: 1, has_more: false };
  const id = episodeID(variantID);
  return { episodes: [{ id, number: 1, title: "正片", token: id }], offset: 0, limit: 1, total_count: 1, has_more: false };
}

export async function allEpisodes(variantID: string): Promise<EpisodeItem[]> {
  const liveID = liveAuthorID(variantID);
  if (liveID) return [{ id: `live:${liveID}`, number: 1, title: "正在直播", token: `live:${liveID}` }];
  const id = episodeID(variantID);
  return [{ id, number: 1, title: "正片", token: id }];
}

function lineFor(representation: Representation): LineOption {
  const quality = representation.qualityLabel || representation.qualityType || `${representation.height}P`;
  return {
    id: representation.id || quality,
    provider_id: representation.qualityType || representation.id || quality,
    label: quality,
    url: representation.url,
    backup_urls: representation.backupUrls.length > 0 ? representation.backupUrls : undefined,
    url_kind: "hls",
    resolve_required: false,
    preference_weight: representation.height,
    quality,
  };
}

export async function resolveEpisode(episodeToken: string): Promise<EpisodeResolve> {
  const authorId = liveAuthorID(episodeToken);
  if (authorId) {
    const lines = (await liveLines(authorId, "")).lines;
    return {
      episode_id: `live:${authorId}`,
      episode_token: `live:${authorId}`,
      display_name: "正在直播",
      episode_number: 1,
      lines,
    };
  }
  const info = await video(episodeToken);
  const lines = parseRepresentations(info).map(lineFor);
  return {
    episode_id: episodeID(info.dougaId),
    episode_token: episodeID(info.dougaId),
    display_name: info.title,
    episode_number: 1,
    lines,
  };
}

export async function resolvePlayable(episodeToken: string, preferredProviderID: string): Promise<ResolvedStream> {
  const authorId = liveAuthorID(episodeToken);
  if (authorId) {
    const live = await liveLines(authorId, preferredProviderID);
    return {
      stream_url: live.chosen.url,
      url_kind: "live",
      is_live: true,
      provider_id: live.chosen.provider_id,
      label: live.chosen.label,
      headers: { Referer: `${LIVE_BASE_URL}/`, "User-Agent": USER_AGENT },
      episode_id: `live:${authorId}`,
      episode_token: `live:${authorId}`,
      display_name: "正在直播",
      lines: live.lines,
    };
  }
  const info = await video(episodeToken);
  const representations = parseRepresentations(info);
  const preferred = representations.find((item) =>
    [item.qualityType, item.qualityLabel, item.id].some((value) => value === preferredProviderID)
  );
  const chosen = preferred || representations[0];
  const chosenLine = lineFor(chosen);
  const lines = representations.map(lineFor);
  return {
    stream_url: chosen.url,
    url_kind: "hls",
    provider_id: chosenLine.provider_id,
    label: chosenLine.label,
    headers: { Referer: `https://www.acfun.cn/v/ac${info.dougaId}`, "User-Agent": USER_AGENT },
    episode_id: episodeID(info.dougaId),
    episode_token: episodeID(info.dougaId),
    display_name: info.title,
    lines,
  };
}

function mapComment(raw: unknown): CommentItem | null {
  const item = objectValue(raw);
  const id = stringValue(item.commentId);
  const text = stringValue(item.content);
  if (!id || !text) return null;
  return {
    id,
    author: stringValue(item.userName) || "AcFun 用户",
    avatar: firstImage(item.headUrl) || stringValue(item.avatarImage),
    text,
    time_text: stringValue(item.postDate),
    location: stringValue(item.ipLocation),
    like_count: numberValue(item.likeCount),
    liked: item.isLiked === true,
    reply_count: numberValue(item.subCommentCount),
    pinned: item.isSticky === true,
    author_id: stringValue(item.userId),
  };
}

function commentPage(raw: JsonObject): { cursor?: string; hasMore: boolean } {
  const current = numberValue(raw.curPage);
  const total = numberValue(raw.totalPage);
  if (current > 0 && total > 0) {
    return current < total ? { cursor: String(current + 1), hasMore: true } : { hasMore: false };
  }
  const cursor = stringValue(raw.pcursor);
  return cursor && cursor !== "no_more" ? { cursor, hasMore: true } : { hasMore: false };
}

export async function comments(
  workID: string,
  cursor: string,
  rootCommentID: string,
  replyCursor: string,
  _avatarsLater: boolean,
): Promise<CommentsPage> {
  if (liveAuthorID(workID)) {
    return rootCommentID ? { comments: [], root_id: rootCommentID, replies: [], reply_has_more: false } : { comments: [], has_more: false };
  }
  const sourceId = videoID(workID);
  const page = cursor || replyCursor || "1";
  const path = rootCommentID
    ? `/rest/pc-direct/comment/sublist?${queryString({
        sourceId,
        sourceType: "3",
        rootCommentId: rootCommentID,
        page,
        t: String(Date.now()),
      })}`
    : `/rest/pc-direct/comment/list?${queryString({
        sourceId,
        sourceType: "3",
        page,
        pivotCommentId: "0",
        t: String(Date.now()),
        supportZtEmot: "true",
      })}`;
  const raw = objectValue(await request(path));
  const source = rootCommentID ? arrayValue(raw.subComments) : arrayValue(raw.rootComments);
  const mapped: CommentItem[] = [];
  for (const item of source) {
    const comment = mapComment(item);
    if (comment) mapped.push(comment);
  }
  const pagination = commentPage(raw);
  if (rootCommentID) {
    return {
      comments: [],
      root_id: rootCommentID,
      replies: mapped,
      reply_cursor: pagination.cursor,
      reply_has_more: pagination.hasMore,
    };
  }
  return {
    comments: mapped,
    cursor: pagination.cursor,
    has_more: pagination.hasMore,
  };
}

export async function danmaku(episodeIDRaw: string): Promise<DanmakuItem[]> {
  if (liveAuthorID(episodeIDRaw)) return [];
  const info = await video(episodeIDRaw);
  const response = await request("/rest/pc-direct/new-danmaku/list", {
    method: "POST",
    headers: { "Content-Type": "application/x-www-form-urlencoded" },
    body: new URLSearchParams({
      resourceId: info.currentVideoId,
      resourceType: "9",
      enableAdvanced: "true",
      pcursor: "1",
      count: "200",
      sortType: "2",
      asc: "true",
    }).toString(),
  });
  const root = objectValue(response);
  const out: DanmakuItem[] = [];
  for (const item of arrayValue(root.danmakus)) {
    const dm = objectValue(item);
    const text = stringValue(dm.body);
    if (!text) continue;
    out.push({
      time_ms: numberValue(dm.position),
      text,
      color: numberValue(dm.color) || 0xffffff,
      mode: numberValue(dm.mode) || 1,
    });
  }
  return out;
}
