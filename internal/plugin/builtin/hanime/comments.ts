import { asset, attr, checkID, clean, decode } from "./parse";
import { getPage } from "./request";

const positive = /^[1-9][0-9]{0,14}$/;
const unreadable = "HAnime1 评论数据无法识别，请检查官网访问状态";

function plain(html: string) {
  return decode(html.replace(/<br\b[^>]*>/gi, "\n").replace(/<[^>]*>/g, ""))
    .replace(/[^\S\n]+/g, " ").trim();
}

function count(label: string) {
  const value = label.match(/\d[\d,]*/)?.[0].replace(/,/g, "") || "";
  return positive.test(value) ? Number(value) : 0;
}

function parseItem(block: string, reply: boolean) {
  const fields = /<div\b[^>]*\sclass=["'][^"']*\bcomment-index-text\b[^"']*["'][^>]*>([\s\S]*?)<\/div>/gi;
  const first = fields.exec(block);
  if (!first) return null;
  const header = first[1];
  const body = plain(fields.exec(block)?.[1] || "");
  if (!body) return null;

  const report = block.match(/<span\b[^>]*\sdata-reportable-id=[^>]*>/i)?.[0] || "";
  const foreign = block.match(/<input\b[^>]*\s(?:name|id)=["']foreign_id["'][^>]*>/i)?.[0] || "";
  const id = (!reply && attr(block.split(">", 1)[0], "data-comment-id")) ||
    attr(report, "data-reportable-id") || attr(foreign, "value") ||
    block.match(/\sid=["']reply-section-wrapper-(\d+)["']/i)?.[1] || "";
  if (!positive.test(id)) return null;

  const name = header.match(/<a\b[^>]*>([\s\S]*?)<\/a>/i)?.[1] || "";
  const time = header.match(/<span\b[^>]*>([\s\S]*?)<\/span>/i)?.[1] || "";
  const avatar = block.slice(0, first.index).match(/<img\b[^>]*>/i)?.[0] || "";
  const likes = block.match(/<input\b[^>]*\sname=["']comment-likes-sum["'][^>]*>/i)?.[0] || "";
  const visible = block.match(/thumb_up\s*<\/span>\s*(?:<\/a>\s*)?<span\b[^>]*>([\d,\s]+)<\/span>/i);
  const button = block.match(/<div\b[^>]*\sclass=["'][^"']*\bload-replies-btn\b[^"']*["'][^>]*>([\s\S]*?)<\/div>/i);
  const mention = reply ? body.match(/^@(\S+)\s+/) : null;
  return {
    id, author: plain(name.replace(/<span\b[^>]*>[\s\S]*?<\/span>/gi, "")) || "HAnime1 用户",
    avatar: asset(attr(avatar, "src")), time_text: plain(time),
    text: mention ? body.slice(mention[0].length) : body, reply_to: mention?.[1],
    like_count: count(attr(likes, "value") || visible?.[1] || ""),
    reply_count: !reply && button ? count(plain(button[1])) : 0,
  };
}

// Current root comments have a complete outer block. Replies and older
// comments put the text and the like form in adjacent sibling elements.
function parseItems(html: string, reply: boolean) {
  const container = reply ? /\sid=["']reply-start(?:-\d+)?["']/i : /\sid=["']comment-start["']/i;
  const startTag = container.exec(html);
  if (startTag) html = html.slice(startTag.index);
  const roots = /<div\b[^>]*\sclass=["'][^"']*\bcomment-item-block\b[^"']*["'][^>]*>/gi;
  const reports = /<div\b[^>]*\sclass=["'][^"']*\breport-btn-wrapper\b[^"']*["'][^>]*>/gi;
  const avatars = /<img\b[^>]*\sclass=["'][^"']*\bimg-circle\b[^"']*["'][^>]*>/gi;
  let boundary = reports;
  if (!reply && roots.test(html)) boundary = roots;
  else if (!reply && avatars.test(html)) boundary = avatars;
  boundary.lastIndex = 0;
  const items = [];
  const seen = new Set<string>();
  let start = boundary.exec(html);
  while (start) {
    const next = boundary.exec(html);
    const item = parseItem(html.slice(start.index, next?.index), reply);
    if (item && !seen.has(item.id)) {
      seen.add(item.id);
      items.push(item);
    }
    start = next;
  }
  if (!items.length && html.trim() && (!startTag || /comment-index-text|comment-item-block/i.test(html))) {
    throw new Error(unreadable);
  }
  return items;
}

export async function comments(workID: string, cursor: string, rootCommentID: string, replyCursor: string) {
  checkID(workID);
  if ((cursor && !positive.test(cursor)) || (rootCommentID && !positive.test(rootCommentID)) || replyCursor) {
    throw new Error("HAnime1 评论编号或分页参数无效");
  }
  const path = rootCommentID ? "/loadReplies?id=" + rootCommentID :
    "/loadComment?type=video&id=" + workID + (cursor ? "&offset=" + cursor : "");
  const body = await getPage(path, true);
  let data;
  try {
    data = JSON.parse(body);
  } catch {
    throw new Error(unreadable);
  }
  if (rootCommentID) {
    if (typeof data?.replies !== "string" || (data.comment_id != null && String(data.comment_id) !== rootCommentID)) {
      throw new Error(unreadable);
    }
    return {comments: [], root_id: rootCommentID, replies: parseItems(clean(data.replies), true), reply_has_more: false};
  }

  // Only the first response embeds pagination in a scroll sentinel. Later
  // responses carry just the additional blocks and a JSON offset.
  const raw = cursor ? data?.items_html : data?.comments;
  if (typeof raw !== "string") throw new Error(unreadable);
  const html = clean(raw);
  const items = parseItems(html, false);
  const sentinel = html.match(/<[^>]*\sid=["']comment-scroll-sentinel["'][^>]*>/i)?.[0] || "";
  const more = cursor ? data.has_more === true : attr(sentinel, "data-has-more") === "1";
  const next = cursor ? String(data.next_offset) : attr(sentinel, "data-next-offset");
  const hasMore = items.length > 0 && more && positive.test(next) && Number(next) > Number(cursor || 0);
  return {comments: items, has_more: hasMore, cursor: hasMore ? next : ""};
}
