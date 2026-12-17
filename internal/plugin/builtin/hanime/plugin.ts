import { checkID, hasNext, origin, parseAccount, parseCards, parseWatch } from "./parse";

declare const host: {
  config(): { baseUrl: string; direct: boolean; proxyUrl: string };
  nowMillis(): number;
  kvGet(key: string): string | undefined;
  kvSet(key: string, value: string | null): void;
  sha256Hex(value: string): string;
};

async function getPage(path: string) {
  const response = await fetch(host.config().baseUrl + path, {headers: {Accept: "text/html"}});
  const html = await response.text();
  if (response.status === 451 || /not available in your (country|region)|geo.?block|所在地區無法|所在地区无法/i.test(html)) {
    throw new Error("HAnime1 在当前网络所在地区不可用");
  }
  if (/cf_chl_opt|cf-chl-|<title[^>]*>\s*(?:Just a moment|Attention Required)|<form\b[^>]*id=["']challenge-form/i.test(html)) {
    throw new Error("HAnime1 要求在当前访问设备上完成官网验证，本机验证无法代替远程服务器验证");
  }
  if (response.status === 401 || response.status === 403) {
    throw new Error("HAnime1 拒绝访问，请检查地区限制或官网登录状态（HTTP " + response.status + "）");
  }
  if (response.status === 429) throw new Error("HAnime1 请求过多，请稍后重试");
  if (!response.ok) throw new Error("HAnime1 响应异常（HTTP " + response.status + "）");
  if (!html.trim()) throw new Error("HAnime1 返回空页面");
  return html;
}

export async function authStatus() {
  // A successfully completed site challenge alone does not identify a user.
  return parseAccount(await getPage("/"));
}

export async function homeFeed() {
  const cards = parseCards(await getPage("/"));
  if (!cards.length) throw new Error("HAnime1 首页没有可识别的作品，请检查官网访问状态");
  return {sections: [{id: "home", title: "首页推荐", cards}], has_more: false};
}

export async function browseCatalog(q: {query?: string; page?: number}) {
  const page = Math.max(1, Math.trunc(q.page || 1));
  const query = (q.query || "").trim();
  const html = await getPage("/search?page=" + page + (query ? "&query=" + encodeURIComponent(query) : ""));
  const cards = parseCards(html);
  if (!cards.length && !/content-padding-new|home-rows-videos-wrapper|沒有(?:找到|符合)|查無|找不到|no results/i.test(html)) {
    throw new Error("HAnime1 片库页面无法识别，请检查官网访问状态");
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
