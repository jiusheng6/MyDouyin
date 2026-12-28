// html.ts — Pure-TS Zhihu HTML to reader paragraphs + ChapterImage + embedded
// video extractor for moejs (erasable TS only).

import { stripZhihuAdBlocksFromHtml } from "./adblock";

export interface ChapterImage {
  index: number;
  url: string;
  ratio?: number;
  inline?: boolean;
}

export interface EmbeddedVideo {
  lensId: string;
  title: string;
  poster?: string;
}

export interface ParsedHtml {
  paragraphs: string[];
  images: ChapterImage[];
  embeddedVideos: EmbeddedVideo[];
}

const NAMED_ENTITIES: Record<string, string> = {
  nbsp: " ",
  amp: "&",
  lt: "<",
  gt: ">",
  quot: '"',
  apos: "'",
  mdash: "—",
  ndash: "–",
  hellip: "…",
  ldquo: "“",
  rdquo: "”",
  lsquo: "‘",
  rsquo: "’",
  middot: "·",
  copy: "©",
  times: "×",
  divide: "÷",
  plusmn: "±",
};

export function decodeHtmlEntities(input: string): string {
  if (!input || input.indexOf("&") < 0) return input;
  return input.replace(/&(#x[0-9a-fA-F]+|#\d+|[a-zA-Z]+);/g, (full, body: string) => {
    if (body.charCodeAt(0) === 35) {
      const isHex = body.charCodeAt(1) === 120 || body.charCodeAt(1) === 88;
      const code = parseInt(isHex ? body.slice(2) : body.slice(1), isHex ? 16 : 10);
      if (!Number.isFinite(code) || code <= 0 || code > 0x10ffff) return full;
      try {
        return String.fromCodePoint(code);
      } catch {
        return full;
      }
    }
    const mapped = NAMED_ENTITIES[body.toLowerCase()];
    return mapped !== undefined ? mapped : full;
  });
}

export function stripHtml(html: string): string {
  if (!html) return "";
  const sanitized = stripZhihuAdBlocksFromHtml(html);
  const cleaned = sanitized
    .replace(/<(script|style|noscript)\b[^>]*>[\s\S]*?<\/\1>/gi, "")
    .replace(/<br\s*\/?>/gi, " ")
    .replace(/<\/(p|div|li|h[1-6]|blockquote|tr)>/gi, " ")
    .replace(/<[^>]+>/g, "");
  return decodeHtmlEntities(cleaned).replace(/\s+/g, " ").trim();
}

function getAttr(tag: string, name: string): string {
  const re = new RegExp(
    "(?:^|\\s)" + name + "\\s*=\\s*(?:\"([^\"]*)\"|'([^']*)'|([^\\s\"'=<>`]+))",
    "i",
  );
  const m = re.exec(tag);
  if (!m) return "";
  return decodeHtmlEntities((m[1] ?? m[2] ?? m[3] ?? "").trim());
}

function normalizeImageUrl(raw: string): string {
  let u = raw.trim();
  if (!u || /^data:/i.test(u)) return "";
  if (u.startsWith("//")) u = "https:" + u;
  if (/^https?:\/\/link\.zhihu\.com\//i.test(u)) {
    const m = /[?&]target=([^&]+)/i.exec(u);
    if (m && m[1]) {
      try {
        u = decodeURIComponent(m[1]).trim();
      } catch {
        u = m[1].trim();
      }
      if (u.startsWith("//")) u = "https:" + u;
    }
  }
  if (/^https?:\/\//i.test(u)) return u;
  return "";
}

function pickImageFromTag(imgTag: string): { url: string; ratio?: number; alt?: string } | null {
  const candidates = [
    getAttr(imgTag, "data-original"),
    getAttr(imgTag, "data-actualsrc"),
    getAttr(imgTag, "data-default-watermark-src"),
    getAttr(imgTag, "data-lazy-src"),
    getAttr(imgTag, "data-src"),
    getAttr(imgTag, "src"),
  ];
  let url = "";
  for (const c of candidates) {
    const norm = normalizeImageUrl(c);
    if (norm) {
      url = norm;
      break;
    }
  }
  if (!url) return null;
  const rawW = parseFloat(getAttr(imgTag, "data-rawwidth") || getAttr(imgTag, "width") || "0");
  const rawH = parseFloat(getAttr(imgTag, "data-rawheight") || getAttr(imgTag, "height") || "0");
  const ratio = rawW > 0 && rawH > 0 ? Math.round((rawH / rawW) * 10000) / 10000 : undefined;
  const alt = getAttr(imgTag, "alt");
  return { url, ratio, alt: alt || undefined };
}

function cleanInlineText(fragment: string): string {
  const text = fragment
    .replace(/<br\s*\/?>/gi, "\n")
    .replace(/<[^>]+>/g, "");
  return decodeHtmlEntities(text);
}

interface PlaceholderToken {
  kind: "image" | "video" | "pre" | "heading" | "quote" | "li" | "hr";
  text?: string;
  url?: string;
  ratio?: number;
  caption?: string;
  video?: EmbeddedVideo;
}

export function htmlToChapter(html: string): ParsedHtml {
  const paragraphs: string[] = [];
  const images: ChapterImage[] = [];
  const embeddedVideos: EmbeddedVideo[] = [];

  if (!html || !html.trim()) {
    return { paragraphs, images, embeddedVideos };
  }

  // Strip Zhihu MCN/Edu/affiliate ad cards and adjacent CTA paragraphs first.
  const sanitized = stripZhihuAdBlocksFromHtml(html);

  // Strip scripts and styles first; preserve <noscript> fallback images only
  // when an adjacent lazy <img> has no resolvable URL of its own.
  let work = sanitized
    .replace(/<(script|style)\b[^>]*>[\s\S]*?<\/\1>/gi, "")
    .replace(
      /<noscript\b[^>]*>([\s\S]*?)<\/noscript>(\s*<img\b[^>]*>)?/gi,
      (_full, inner: string, nextImg?: string) => {
        if (nextImg && pickImageFromTag(nextImg)) {
          return nextImg;
        }
        const innerImg = /<img\b[^>]*>/i.exec(inner);
        if (innerImg && pickImageFromTag(innerImg[0])) {
          return innerImg[0];
        }
        return nextImg || "";
      },
    )
    .replace(/\r\n?/g, "\n");

  const tokens: PlaceholderToken[] = [];
  const stash = (tok: PlaceholderToken): string => {
    const idx = tokens.length;
    tokens.push(tok);
    return "\n\uE000ZH" + idx + "\uE001\n";
  };

  // 1. Embedded Zhihu video boxes: <a class="video-box" data-lens-id="...">...</a>
  work = work.replace(/<a\b[^>]*\bvideo-box\b[^>]*>[\s\S]*?<\/a>/gi, (full) => {
    const openMatch = /^<a\b[^>]*>/i.exec(full);
    const openTag = openMatch ? openMatch[0] : full;
    let lensId = getAttr(openTag, "data-lens-id");
    if (!lensId) {
      const href = getAttr(openTag, "href");
      const m = /\/video\/(\d+)/.exec(href) || /\/zvideo\/(\d+)/.exec(href);
      if (m) lensId = m[1];
    }
    const poster = normalizeImageUrl(getAttr(openTag, "data-poster"));
    let title = getAttr(openTag, "data-name");
    if (!title) {
      const titleMatch = /class=["'][^"']*video-box-title[^"']*["'][^>]*>([\s\S]*?)<\/span>/i.exec(full);
      if (titleMatch) title = stripHtml(titleMatch[1]);
    }
    if (!title) title = stripHtml(full);
    if (!lensId) {
      return title ? "\n" + title + "\n" : "";
    }
    return stash({
      kind: "video",
      video: { lensId, title: title || "知乎视频", poster: poster || undefined },
    });
  });

  // 2. <figure>...</figure> blocks (contain one or more <img> and optional <figcaption>)
  work = work.replace(/<figure\b[^>]*>[\s\S]*?<\/figure>/gi, (full) => {
    const capMatch = /<figcaption\b[^>]*>([\s\S]*?)<\/figcaption>/i.exec(full);
    const caption = capMatch ? stripHtml(capMatch[1]) : "";
    const imgRe = /<img\b[^>]*>/gi;
    const found: Array<{ url: string; ratio?: number }> = [];
    let imMatch: RegExpExecArray | null;
    while ((imMatch = imgRe.exec(full)) !== null) {
      const img = pickImageFromTag(imMatch[0]);
      if (img) found.push({ url: img.url, ratio: img.ratio });
    }
    if (found.length > 0) {
      let out = "";
      for (let i = 0; i < found.length; i++) {
        out += stash({
          kind: "image",
          url: found[i].url,
          ratio: found[i].ratio,
          caption: i === found.length - 1 ? caption : "",
        });
      }
      return out;
    }
    return caption ? "\n" + caption + "\n" : "";
  });

  // 3. Standalone <img> outside <figure>
  work = work.replace(/<img\b[^>]*>/gi, (imgTag) => {
    const img = pickImageFromTag(imgTag);
    if (!img) return "";
    return stash({ kind: "image", url: img.url, ratio: img.ratio });
  });

  // 4. <pre> code blocks
  work = work.replace(/<pre\b[^>]*>([\s\S]*?)<\/pre>/gi, (_full, inner: string) => {
    const codeText = decodeHtmlEntities(inner.replace(/<br\s*\/?>/gi, "\n").replace(/<[^>]+>/g, ""));
    const lines = codeText.split("\n").map((l) => l.replace(/\s+$/g, ""));
    while (lines.length && !lines[0].trim()) lines.shift();
    while (lines.length && !lines[lines.length - 1].trim()) lines.pop();
    if (!lines.length) return "";
    return stash({ kind: "pre", text: lines.join("\n") });
  });

  // 5. Headings <h1>-<h6>
  work = work.replace(/<h([1-6])\b[^>]*>([\s\S]*?)<\/h\1>/gi, (_full, _lvl: string, inner: string) => {
    const t = stripHtml(inner);
    if (!t) return "";
    return stash({ kind: "heading", text: t });
  });

  // 6. Blockquotes
  work = work.replace(/<blockquote\b[^>]*>([\s\S]*?)<\/blockquote>/gi, (_full, inner: string) => {
    const rawLines = inner
      .replace(/<\/(p|div|li)>/gi, "\n")
      .replace(/<br\s*\/?>/gi, "\n")
      .replace(/<[^>]+>/g, "");
    const lines = decodeHtmlEntities(rawLines)
      .split("\n")
      .map((l) => l.trim())
      .filter(Boolean);
    if (!lines.length) return "";
    return stash({ kind: "quote", text: lines.join("\n") });
  });

  // 7. List items <li>
  work = work.replace(/<li\b[^>]*>([\s\S]*?)<\/li>/gi, (_full, inner: string) => {
    const t = stripHtml(inner);
    if (!t) return "";
    return stash({ kind: "li", text: t });
  });

  // 8. Horizontal rules <hr>
  work = work.replace(/<hr\b[^>]*\/?>/gi, () => stash({ kind: "hr" }));

  // 9. Split remaining paragraphs on block boundaries & <br>
  work = work
    .replace(/<br\s*\/?>/gi, "\n")
    .replace(/<\/(p|div|section|article|header|footer|ul|ol|table|tr|dl|dt|dd)>/gi, "\n")
    .replace(/<(p|div|section|article|header|footer|ul|ol|table|tr|dl|dt|dd)\b[^>]*>/gi, "\n")
    .replace(/<[^>]+>/g, "");

  const tokenRe = /\uE000ZH(\d+)\uE001/g;

  const pushTextBlock = (rawBlock: string): void => {
    const decoded = decodeHtmlEntities(rawBlock);
    for (const line of decoded.split("\n")) {
      const trimmed = line.replace(/[ \t\f\v]+/g, " ").trim();
      if (trimmed) paragraphs.push(trimmed);
    }
  };

  let cursor = 0;
  let m: RegExpExecArray | null;
  while ((m = tokenRe.exec(work)) !== null) {
    if (m.index > cursor) {
      pushTextBlock(work.slice(cursor, m.index));
    }
    const tok = tokens[parseInt(m[1], 10)];
    if (tok) {
      switch (tok.kind) {
        case "image":
          if (tok.url) {
            const imgIdx = paragraphs.length;
            paragraphs.push("");
            const entry: ChapterImage = { index: imgIdx, url: tok.url };
            if (tok.ratio && tok.ratio > 0) entry.ratio = tok.ratio;
            images.push(entry);
            if (tok.caption) paragraphs.push(tok.caption);
          }
          break;
        case "video":
          if (tok.video) {
            embeddedVideos.push(tok.video);
            paragraphs.push("[视频] " + tok.video.title + " (video:" + tok.video.lensId + ")");
            if (tok.video.poster) {
              const imgIdx = paragraphs.length;
              paragraphs.push("");
              images.push({ index: imgIdx, url: tok.video.poster });
            }
          }
          break;
        case "pre":
          if (tok.text) {
            for (const line of tok.text.split("\n")) {
              paragraphs.push(line ? "    " + line : " ");
            }
          }
          break;
        case "heading":
          if (tok.text) paragraphs.push("【" + tok.text + "】");
          break;
        case "quote":
          if (tok.text) {
            for (const line of tok.text.split("\n")) {
              paragraphs.push("「" + line + "」");
            }
          }
          break;
        case "li":
          if (tok.text) paragraphs.push("• " + tok.text);
          break;
        case "hr":
          paragraphs.push("────────");
          break;
      }
    }
    cursor = m.index + m[0].length;
  }
  if (cursor < work.length) {
    pushTextBlock(work.slice(cursor));
  }

  return { paragraphs, images, embeddedVideos };
}

export function cleanInlineHtml(fragment: string): string {
  return cleanInlineText(fragment).trim();
}
