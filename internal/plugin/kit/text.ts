// Text a site or server sends, made ready to show or to read.

const ENTITIES: Record<string, string> = { amp: "&", lt: "<", gt: ">", quot: '"', apos: "'", nbsp: " " };

/** 解析 JSON，内容为空或格式不对时返回 null，不抛错。 */
export function parseJSON<T>(raw: string | undefined | null): T | null {
  if (!raw) return null;
  try {
    return JSON.parse(raw) as T;
  } catch {
    return null;
  }
}

/** 还原 HTML/XML 实体，只还原一层；不认识的原样保留。 */
export function decodeEntities(s: string): string {
  return s.replace(/&(?:#x([0-9a-f]+)|#(\d+)|(\w+));/gi, (all, hex, dec, name) => {
    if (name) return ENTITIES[name] || all;
    const code = hex ? parseInt(hex, 16) : parseInt(dec, 10);
    return code <= 0x10ffff ? String.fromCodePoint(code) : all;
  });
}

/** 把 HTML 片段变成纯文本：换行和段落变成换行符，其余标签去掉，实体还原。 */
export function htmlToText(html: string): string {
  return decodeEntities(
    html.replace(/<br\s*\/?>\n?|<\/p>\s*/gi, "\n").replace(/<\/?[a-z][^<>]*>/gi, ""),
  ).trim();
}
