// Only consume links and player metadata rendered by the site. No JavaScript
// from a page, ad iframe, playlist ticket or external search URL is executed.
export const origin = "https://hanime1.me";
const siteHost = /^(?:www\.)?hanime1\.me$/i;
const mediaHost = /^(?:[a-z0-9-]+\.)*(?:hanime1\.me|hembed\.com)$/i;

export function checkID(id: string) {
  if (!/^[1-9][0-9]{0,14}$/.test(id)) throw new Error("HAnime1 作品编号无效");
  return id;
}

export function decode(value: string) {
  return value.replace(/&(amp|quot|apos|lt|gt|nbsp|#\d{1,7}|#x[0-9a-f]{1,6});/gi, (_, token: string) => {
    const key = token.toLowerCase();
    if (key.startsWith("#")) {
      const cp = key[1] === "x" ? parseInt(key.slice(2), 16) : parseInt(key.slice(1), 10);
      return cp > 0 && cp <= 0x10ffff && !(cp >= 0xd800 && cp <= 0xdfff) ? String.fromCodePoint(cp) : "";
    }
    return ({amp: "&", quot: '"', apos: "'", lt: "<", gt: ">", nbsp: " "})[key];
  });
}

function text(html: string) {
  return decode(html.replace(/<[^>]*>/g, " ")).replace(/\s+/g, " ").trim();
}

export function attr(tag: string, key: string) {
  const match = new RegExp("\\s" + key + "\\s*=\\s*(?:\"([^\"]*)\"|'([^']*)'|([^\\s>]+))", "i").exec(tag);
  return match ? decode(match[1] || match[2] || match[3] || "").trim() : "";
}

function link(raw: string, allowed: RegExp) {
  if (!raw || raw.length > 8192 || /[\s\\<>"\x00-\x1f]/.test(raw)) return null;
  try {
    const u = new URL(raw, origin + "/");
    if (u.protocol !== "https:" || u.username || u.password || u.port || !allowed.test(u.hostname)) return null;
    return u;
  } catch {
    return null;
  }
}

export function asset(raw: string) {
  const u = link(raw, mediaHost);
  return u ? u.toString() : "";
}

function watchID(href: string) {
  const u = link(href, siteHost);
  if (!u || u.pathname !== "/watch") return "";
  const id = u.searchParams.get("v") || "";
  return /^[1-9][0-9]{0,14}$/.test(id) ? id : "";
}

export function clean(html: string) {
  return html.replace(/<!--[\s\S]*?-->|<script\b[^>]*>[\s\S]*?<\/script>|<style\b[^>]*>[\s\S]*?<\/style>/gi, "");
}

interface Card {
  id: string;
  title: string;
  poster_url: string;
  remarks: string;
  content_kind: string;
  playable: boolean;
}

// The homepage and compact search cards use one enclosing link. The normal
// search results put the title, thumbnail and link in sibling elements.
export function parseCards(html: string) {
  html = clean(html);
  const cards: Card[] = [];
  const seen = new Set<string>();
  function add(id: string, block: string, label: string) {
    if (!id || seen.has(id) || cards.length >= 200) return;
    const image = block.match(/<img\b[^>]*>/i)?.[0] || "";
    const name = block.match(/<(?:div|h4)\b[^>]*\sclass=["'](?:home-rows-videos-title|video-title|title)(?:\s[^"']*)?["'][^>]*>([\s\S]*?)<\/(?:div|h4)>/i);
    const title = (name ? text(name[1]) : "") || attr(image, "alt") || label;
    if (!title) return;
    const duration = block.match(/\b\d{1,3}:\d{2}(?::\d{2})?\b/);
    const cover = asset(attr(image, "data-src")) || asset(attr(image, "src"));
    cards.push({id, title: title.slice(0, 250), poster_url: cover,
      content_kind: "anime", remarks: duration?.[0] || "", playable: true});
    seen.add(id);
  }
  const blocks = html.split(/<div\b[^>]*\sclass=["']horizontal-card(?:\s[^"']*)?["'][^>]*>/i);
  for (let i = 1; i < blocks.length; i++) {
    const block = blocks[i].slice(0, 18000);
    const a = block.match(/<a\b[^>]*\shref=["'][^"']*\/watch\?[^>]*>/i)?.[0] || "";
    add(watchID(attr(a, "href")), block, attr(a, "title"));
  }
  const anchors = /<a\b([^>]*\shref\s*=\s*["'][^"']*\/watch\?[^>]+)>([\s\S]*?)<\/a>/gi;
  let m: RegExpExecArray | null;
  while ((m = anchors.exec(html)) && cards.length < 200) {
    const id = watchID(attr(m[1], "href"));
    if (id && !seen.has(id)) add(id, m[2], attr(m[1], "title") || text(m[2]));
  }
  return cards;
}

export function hasNext(html: string, page: number) {
  const links = /<a\b[^>]*\shref=["'][^"']*\bpage=\d+[^>]*>/gi;
  let m: RegExpExecArray | null;
  while ((m = links.exec(html))) {
    const u = link(attr(m[0], "href"), siteHost);
    if (u && u.pathname === "/search" && Number(u.searchParams.get("page")) > page) return true;
  }
  return false;
}

export function parseAccount(html: string) {
  html = clean(html);
  const trigger = html.match(/<a\b[^>]*\sid=["']user-modal-trigger["'][^>]*>/i)?.[0] || "";
  const user = link(attr(trigger, "href"), siteHost)?.pathname.match(/^\/user\/([1-9][0-9]{0,18})\/?$/);
  const name = text(html.match(/<[^>]*\sid=["']user-modal-name["'][^>]*>([^<]*)/i)?.[1] || "");
  if (user && name) return {signed_in: true, is_guest: false, user_id: user[1], nickname: name.slice(0, 80)};
  return {signed_in: false, is_guest: true};
}

interface Line {
  id: string;
  provider_id: string;
  label: string;
  url: string;
  url_kind: string;
  quality: string;
  preference_weight: number;
}

function playerLines(player: string, inline: string) {
  const lines: Line[] = [];
  function add(raw: string, quality: string, type: string) {
    const url = asset(raw);
    if (!url || lines.some(l => l.url === url)) return;
    const path = url.split(/[?#]/)[0];
    const kind = /\.m3u8$/i.test(path) || /mpegurl/i.test(type) ? "m3u8" : "mp4";
    if (kind === "mp4" && !/\.mp4$/i.test(path) && !/^video\/mp4/i.test(type)) return;
    const weight = Number(quality.match(/^\d{3,4}/)?.[0] || 0);
    const label = weight ? weight + "p" : kind === "m3u8" ? "HLS" : "MP4";
    const provider = weight ? label : "source";
    const id = lines.some(l => l.id === provider) ? provider + "-" + lines.length : provider;
    lines.push({id, provider_id: id, label, quality: label, url, url_kind: kind, preference_weight: weight});
  }
  for (const tag of player.match(/<(?:video|source)\b[^>]*>/gi) || []) {
    add(attr(tag, "src"), attr(tag, "size") || attr(tag, "label"), attr(tag, "type"));
  }
  if (!lines.length && inline) add(inline, "", "");
  return lines.sort((a, b) => b.preference_weight - a.preference_weight);
}

export function parseWatch(html: string, id: string) {
  // Some public HLS players publish a literal URL instead of <source>. Read
  // only that literal from the player's own block, never evaluate the script.
  const wrapper = html.match(/<div\b[^>]*\sid=["']player-div-wrapper["'][^>]*>/i);
  const script = wrapper ? html.slice(wrapper.index, wrapper.index + 24000) : "";
  const inline = script.match(/\bconst\s+source\s*=\s*["'](https:[^"']{1,8192})["']\s*(?:;|\n|<\/script>)/)?.[1] || "";
  html = clean(html);
  const player = html.match(/<video\b[^>]*\sid=["']player["'][^>]*>[\s\S]*?<\/video>/i)?.[0] || "";
  const head = html.match(/<[^>]*\sid=["']shareBtn-title["'][^>]*>([^<]+)/i)?.[1] || "";
  const meta = (key: string) => attr(html.match(new RegExp("<meta\\b[^>]*\\sproperty=[\"']og:" + key + "[\"'][^>]*>", "i"))?.[0] || "", "content");
  const title = text(head) || meta("title") || text(html.match(/<title>([^<]+)/i)?.[1] || "");
  const poster = attr(player.split(">")[0], "poster") || meta("image");
  const caption = html.match(/<div\b[^>]*\sclass=["']video-caption-text[^"']*["'][^>]*>([\s\S]*?)<\/div>/i);
  const description = (caption ? text(caption[1]) : meta("description")).slice(0, 3000);
  const lines = playerLines(player, inline.replace(/\\\//g, "/"));
  if (!title || !lines.length) throw new Error("HAnime1 未提供可用的公开播放地址，请在官网检查访问条件");
  const card = {id, title: title.slice(0, 250), poster_url: asset(poster), content_kind: "anime", playable: true};
  return {card, description, lines};
}
