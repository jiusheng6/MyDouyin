import { checkID, hasNext, origin, parseAccount, parseCards, parseWatch } from "./parse";
import { getPage } from "./request";
export { comments } from "./comments";

declare const host: {
  config(): { baseUrl: string; direct: boolean; proxyUrl: string };
  nowMillis(): number;
  kvGet(key: string): string | undefined;
  kvSet(key: string, value: string | null): void;
  sha256Hex(value: string): string;
};

export async function authStatus() {
  // A successfully completed site challenge alone does not identify a user.
  return parseAccount(await getPage("/"));
}

export async function homeFeed() {
  const cards = parseCards(await getPage("/"));
  if (!cards.length) throw new Error("HAnime1 首页没有可识别的作品，请检查官网访问状态");
  return {sections: [{id: "home", title: "首页推荐", cards}], has_more: false};
}

// The site uses these exact search keys, independent of the localized labels.
// Ignore unsupported filters, including the host's generic "trending" sort.
const genres = ["裏番", "泡麵番", "Motion Anime", "3DCG", "2.5D", "2D動畫", "AI生成", "MMD", "Cosplay", "新番預告"];
const sorts = ["最新上市", "最新上傳", "本日排行", "本週排行", "本月排行", "觀看次數", "讚好比例", "他們在看", "時長最長"];

export async function browseCatalog(q: {
  query?: string; page?: number; genre?: string; sort?: string; filters?: Record<string, string>;
}) {
  const page = Math.max(1, Math.trunc(q.page || 1));
  const query = (q.query || "").trim();
  const genre = q.genre || q.filters?.genre || "";
  const sort = q.sort || q.filters?.sort || "";
  let path = "/search?page=" + page;
  if (query) path += "&query=" + encodeURIComponent(query);
  if (genres.includes(genre)) path += "&genre=" + encodeURIComponent(genre);
  if (sorts.includes(sort)) path += "&sort=" + encodeURIComponent(sort);
  const html = await getPage(path);
  const cards = parseCards(html);
  if (!cards.length && !/content-padding-new|home-rows-videos-wrapper|沒有(?:找到|符合)|查無|找不到|no results/i.test(html)) {
    throw new Error("HAnime1 分类或搜索页面无法识别，请检查官网访问状态");
  }
  return {cards, page, has_more: cards.length > 0 && hasNext(html, page)};
}

// The host requests detail and playback separately. Keep only the last parsed
// detail for a few seconds in this instance's memory, never on disk or across
// network changes. A new playback request always gets fresh links.
const cacheKey = "hanime-watch";
async function watch(id: string, play: boolean) {
  checkID(id);
  const { baseUrl, direct, proxyUrl } = host.config();
  const routeKey = host.sha256Hex(JSON.stringify([baseUrl, direct, proxyUrl, id]));
  const cached = JSON.parse(host.kvGet(cacheKey) || "null");
  if (play) host.kvSet(cacheKey, null);
  if (play && cached && cached.key === routeKey && cached.expires > host.nowMillis()) return cached.data;
  const data = parseWatch(await getPage("/watch?v=" + id), id);
  if (!play) host.kvSet(cacheKey, JSON.stringify({key: routeKey, expires: host.nowMillis() + 12000, data}));
  return data;
}

export async function detail(id: string) {
  const {card, description} = await watch(id, false);
  return {card, description, current_episode_count: 1, total_episode_count: 1};
}

export function allEpisodes(id: string) {
  return [{id: checkID(id), number: 1, token: id, title: "正片"}];
}

export function episodes(id: string, offset: number, limit: number) {
  const items = allEpisodes(id);
  return {episodes: offset > 0 ? [] : items, offset, limit, total_count: 1, has_more: false};
}

export async function resolveEpisode(id: string) {
  const {card, lines} = await watch(id, true);
  return {episode_id: id, episode_token: id, display_name: card.title, episode_number: 1, lines};
}

export async function resolvePlayable(id: string, preferred: string) {
  const data = await resolveEpisode(id);
  const line = data.lines.find(l => l.provider_id === preferred) || data.lines[0];
  return {...data, stream_url: line.url, url_kind: line.url_kind, provider_id: line.provider_id,
    label: line.label, headers: {Referer: origin + "/"}};
}
