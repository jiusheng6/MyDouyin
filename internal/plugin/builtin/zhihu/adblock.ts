// adblock.ts — Multi-layer Zhihu Q&A Ad & Soft-Promo Blocker for moejs
// (erasable TypeScript only: no enum, no namespace, no constructor parameter properties).

declare const host: {
  kvGet?(key: string): string | undefined;
  kvSet?(key: string, value: string | null | undefined): void;
  getCookieHeader?(rawUrl: string): string;
  importCookie?(rawCookie: string, targetUrl?: string): void;
};

export type ShillAnswerMode = "drop_answer" | "strip_cards" | "off";

export interface ZhihuAdblockConfig {
  block_hard_ads: boolean;
  shill_answer_mode: ShillAnswerMode;
  block_salt_paywall: boolean;
  blocked_keywords: string;
}

export interface ZhihuAdblockStats {
  blockedCount: number;
}

export interface AdblockDecision {
  blocked: boolean;
  reason: string;
}

const KV_ADBLOCK_CONFIG = "zh_adblock_config_v1";
const KV_ADBLOCK_STATS = "zh_adblock_stats_v1";
const KV_ADBLOCK_REV = "zh_adblock_rev_v1";
const PREFS_COOKIE_ORIGIN = "https://prefs.zhihu.local";
const PREFS_COOKIE_NAME = "zh_adblock_cfg";

const DEFAULT_CONFIG: ZhihuAdblockConfig = {
  block_hard_ads: true,
  shill_answer_mode: "drop_answer",
  block_salt_paywall: false,
  blocked_keywords: "",
};

const memStore: Record<string, string> = {};

function kvRead(key: string): string {
  try {
    if (typeof host !== "undefined" && typeof host.kvGet === "function") {
      const v = host.kvGet(key);
      if (typeof v === "string") {
        memStore[key] = v;
        return v;
      }
      if (v === undefined && key in memStore) {
        delete memStore[key];
      }
      return "";
    }
  } catch {
    // fall back to in-memory store
  }
  return memStore[key] || "";
}

function kvWrite(key: string, value: string): void {
  memStore[key] = value;
  try {
    if (typeof host !== "undefined" && typeof host.kvSet === "function") {
      host.kvSet(key, value);
    }
  } catch {
    // ignore storage errors; memStore still holds value
  }
}

function normalizeShillMode(raw: unknown): ShillAnswerMode {
  const s = typeof raw === "string" ? raw.trim().toLowerCase() : "";
  if (s === "strip_cards" || s === "off" || s === "drop_answer") {
    return s;
  }
  return DEFAULT_CONFIG.shill_answer_mode;
}

function readConfigCookie(): string {
  try {
    if (typeof host === "undefined" || typeof host.getCookieHeader !== "function") {
      return "";
    }
    const hdr = host.getCookieHeader(PREFS_COOKIE_ORIGIN) || "";
    if (!hdr) return "";
    const parts = hdr.split(";");
    for (let i = 0; i < parts.length; i++) {
      const part = parts[i].trim();
      const eq = part.indexOf("=");
      if (eq <= 0) continue;
      if (part.slice(0, eq).trim() === PREFS_COOKIE_NAME) {
        let raw = part.slice(eq + 1).trim();
        if (raw.length >= 2 && raw.startsWith('"') && raw.endsWith('"')) {
          raw = raw.slice(1, -1);
        }
        if (!raw) return "";
        try {
          return decodeURIComponent(raw);
        } catch {
          return raw;
        }
      }
    }
  } catch {
    // ignore cookie read errors
  }
  return "";
}

function writeConfigCookie(json: string): void {
  try {
    if (typeof host !== "undefined" && typeof host.importCookie === "function") {
      host.importCookie(
        PREFS_COOKIE_NAME + "=" + encodeURIComponent(json),
        PREFS_COOKIE_ORIGIN,
      );
    }
  } catch {
    // ignore cookie write errors (e.g. webLogin mode)
  }
}

export function getAdblockConfig(): ZhihuAdblockConfig {
  let raw = kvRead(KV_ADBLOCK_CONFIG);
  if (!raw) {
    raw = readConfigCookie();
    if (raw) {
      kvWrite(KV_ADBLOCK_CONFIG, raw);
    }
  }
  if (!raw) return { ...DEFAULT_CONFIG };
  try {
    const parsed = JSON.parse(raw);
    if (!parsed || typeof parsed !== "object") return { ...DEFAULT_CONFIG };
    return {
      block_hard_ads:
        typeof parsed.block_hard_ads === "boolean"
          ? parsed.block_hard_ads
          : DEFAULT_CONFIG.block_hard_ads,
      shill_answer_mode: normalizeShillMode(parsed.shill_answer_mode),
      block_salt_paywall:
        typeof parsed.block_salt_paywall === "boolean"
          ? parsed.block_salt_paywall
          : DEFAULT_CONFIG.block_salt_paywall,
      blocked_keywords:
        typeof parsed.blocked_keywords === "string" ? parsed.blocked_keywords : "",
    };
  } catch {
    return { ...DEFAULT_CONFIG };
  }
}

function saveAdblockConfig(cfg: ZhihuAdblockConfig): void {
  const json = JSON.stringify(cfg);
  kvWrite(KV_ADBLOCK_CONFIG, json);
  writeConfigCookie(json);
}

export function getAdblockStats(): ZhihuAdblockStats {
  const raw = kvRead(KV_ADBLOCK_STATS);
  if (!raw) return { blockedCount: 0 };
  try {
    const parsed = JSON.parse(raw);
    const n = Number(parsed?.blockedCount);
    return { blockedCount: Number.isFinite(n) && n > 0 ? Math.floor(n) : 0 };
  } catch {
    return { blockedCount: 0 };
  }
}

function saveAdblockStats(stats: ZhihuAdblockStats): void {
  kvWrite(KV_ADBLOCK_STATS, JSON.stringify({ blockedCount: Math.max(0, Math.floor(stats.blockedCount)) }));
}

export function recordBlockedItems(count: number): void {
  const delta = Math.floor(count);
  if (!Number.isFinite(delta) || delta <= 0) return;
  const stats = getAdblockStats();
  stats.blockedCount += delta;
  saveAdblockStats(stats);
}

export function adblockRevision(): number {
  const raw = kvRead(KV_ADBLOCK_REV);
  const n = parseInt(raw, 10);
  return Number.isFinite(n) && n > 0 ? n : 0;
}

function bumpAdblockRevision(): number {
  const next = adblockRevision() + 1;
  kvWrite(KV_ADBLOCK_REV, String(next));
  return next;
}

// ---------- Generic Value & URL Helpers ----------

function strVal(v: unknown): string {
  if (typeof v === "string") return v.trim();
  if (typeof v === "number" && Number.isFinite(v)) return String(v);
  return "";
}

function hasNonEmptyPayload(v: unknown): boolean {
  if (v === null || v === undefined || v === false || v === 0) return false;
  if (v === true) return true;
  if (typeof v === "number") return Number.isFinite(v) && v !== 0;
  if (typeof v === "string") {
    const s = v.trim();
    if (!s || s === "{}" || s === "[]" || s === "null" || s === "false" || s === "0") {
      return false;
    }
    return true;
  }
  if (Array.isArray(v)) return v.length > 0;
  if (typeof v === "object") {
    return Object.keys(v as Record<string, unknown>).length > 0;
  }
  return false;
}

function decodeBasicEntities(s: string): string {
  if (!s || s.indexOf("&") < 0) return s;
  return s
    .replace(/&amp;/gi, "&")
    .replace(/&quot;/gi, '"')
    .replace(/&#39;|&apos;/gi, "'")
    .replace(/&lt;/gi, "<")
    .replace(/&gt;/gi, ">")
    .replace(/&nbsp;/gi, " ");
}

function quickStripTags(html: string): string {
  if (!html) return "";
  return decodeBasicEntities(html.replace(/<[^>]+>/g, " "))
    .replace(/\s+/g, " ")
    .trim();
}

export function unwrapZhihuRedirectUrl(rawUrl: string): string {
  let u = decodeBasicEntities(strVal(rawUrl));
  if (!u) return "";
  if (u.startsWith("//")) u = "https:" + u;
  for (let i = 0; i < 2; i++) {
    if (!/^https?:\/\/link\.zhihu\.com\//i.test(u)) break;
    const m = /[?&]target=([^&#]+)/i.exec(u);
    if (!m || !m[1]) break;
    let decoded = m[1];
    try {
      decoded = decodeURIComponent(decoded);
    } catch {
      // keep raw
    }
    decoded = decodeBasicEntities(decoded).trim();
    if (!decoded) break;
    if (decoded.startsWith("//")) decoded = "https:" + decoded;
    u = decoded;
  }
  return u;
}

function extractTagAttr(tag: string, name: string): string {
  const re = new RegExp(
    "(?:^|\\s)" + name + "\\s*=\\s*(?:\"([^\"]*)\"|'([^']*)'|([^\\s\"'=<>`]+))",
    "i",
  );
  const m = re.exec(tag);
  if (!m) return "";
  return decodeBasicEntities((m[1] ?? m[2] ?? m[3] ?? "").trim());
}

function extractHrefUrlsFromHtml(html: string): string[] {
  const urls: string[] = [];
  if (!html || html.indexOf("href") < 0 && html.indexOf("http") < 0) return urls;
  const re = /\b(?:href|data-url|data-href)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'=<>`]+))/gi;
  let m: RegExpExecArray | null;
  while ((m = re.exec(html)) !== null) {
    const raw = (m[1] ?? m[2] ?? m[3] ?? "").trim();
    if (!raw) continue;
    const unwrapped = unwrapZhihuRedirectUrl(raw);
    if (unwrapped) urls.push(unwrapped);
    if (raw !== unwrapped) urls.push(decodeBasicEntities(raw));
  }
  return urls;
}

// ---------- URL Classification (CPS Affiliate & Zhixuetang Course Funnel) ----------

const AFFILIATE_HOST_PATTERNS: RegExp[] = [
  /^https?:\/\/(?:[\w-]+\.)?xg\.zhihu\.com(?:[/?#]|$)/i,
  /^https?:\/\/(?:www\.)?zhihu\.com\/xen\/market\/(?:ecom|goods|mcn)(?:[/?#]|$)/i,
  /^https?:\/\/(?:[\w-]+\.)?u\.jd\.com(?:[/?#]|$)/i,
  /^https?:\/\/(?:[\w-]+\.)?union-click\.jd\.com(?:[/?#]|$)/i,
  /^https?:\/\/(?:[\w-]+\.)?cps\.jd\.com(?:[/?#]|$)/i,
  /^https?:\/\/(?:[\w-]+\.)?s\.click\.taobao\.com(?:[/?#]|$)/i,
  /^https?:\/\/(?:[\w-]+\.)?uland\.taobao\.com(?:[/?#]|$)/i,
  /^https?:\/\/(?:[\w-]+\.)?click\.simba\.taobao\.com(?:[/?#]|$)/i,
  /^https?:\/\/(?:[\w-]+\.)?s\.click\.tmall\.com(?:[/?#]|$)/i,
  /^https?:\/\/(?:[\w-]+\.)?m\.tb\.cn(?:[/?#]|$)/i,
  /^https?:\/\/(?:p|jinbao|u|cps)\.pinduoduo\.com(?:[/?#]|$)/i,
  /^https?:\/\/(?:p|jinbao|u|cps)\.yangkeduo\.com(?:[/?#]|$)/i,
  /^https?:\/\/(?:t|click|cps|union)\.vip\.com(?:[/?#]|$)/i,
];

const CPS_QUERY_HOST_RE = /^https?:\/\/(?:[\w-]+\.)?(?:yangkeduo\.com|pinduoduo\.com|vip\.com)(?:[/?#]|$)/i;
const CPS_QUERY_SIGNAL_RE = /(?:[?&](?:pid|cps|duoduo_type|goods_sign|chan|tra_from|aff_id|union_id|_oc_cps|cps_source|source_type|click_id)=|\/duo_cms_mall|\/cps\/|\/union\/)/i;

export function isAffiliateProductUrl(rawUrl: string): boolean {
  const u = unwrapZhihuRedirectUrl(rawUrl);
  if (!u) return false;
  for (const re of AFFILIATE_HOST_PATTERNS) {
    if (re.test(u)) return true;
  }
  if (CPS_QUERY_HOST_RE.test(u) && CPS_QUERY_SIGNAL_RE.test(u)) {
    return true;
  }
  return false;
}

const EDU_COURSE_URL_PATTERNS: RegExp[] = [
  /^https?:\/\/(?:www\.)?zhihu\.com\/education(?:[/?#]|$)/i,
  /^https?:\/\/(?:[\w-]+\.)?edu\.zhihu\.com(?:[/?#]|$)/i,
  /^https?:\/\/(?:[\w-]+\.)?training\.zhihu\.com(?:[/?#]|$)/i,
  /^https?:\/\/(?:www\.)?zhihu\.com\/(?:xen\/)?market\/(?:training|edu|course)(?:[/?#]|$)/i,
  /^https?:\/\/(?:www\.)?zhihu\.com\/pin\/special\//i,
];

export function isEduCoursePromoUrl(rawUrl: string): boolean {
  const u = unwrapZhihuRedirectUrl(rawUrl);
  if (!u) return false;
  for (const re of EDU_COURSE_URL_PATTERNS) {
    if (re.test(u)) return true;
  }
  return false;
}

// ---------- Layer 1: Hard-Ad Detection ----------

const HARD_AD_ENVELOPE_TYPES: Record<string, boolean> = {
  feed_advert: true,
  advert: true,
  search_advert: true,
  commercial: true,
  promotion: true,
  brand_card: true,
  ecom_recommend: true,
  km_sku: true,
  ad: true,
  zvideo_ad: true,
  ad_card: true,
  pin_advert: true,
  hot_advert: true,
};

const HARD_AD_TARGET_TYPES: Record<string, boolean> = {
  advert: true,
  promotion: true,
  km_sku: true,
  paid_column_ad: true,
  ecom_product: true,
  feed_advert: true,
  search_advert: true,
  commercial: true,
  brand_card: true,
  ecom_recommend: true,
  ad: true,
  zvideo_ad: true,
};

const HARD_AD_BADGE_LABELS = ["广告", "商业推广", "品牌特约", "热推", "品牌广告"];

function collectBadgeTexts(val: unknown, out: string[], depth = 0): void {
  if (!val || depth > 4 || out.length > 32) return;
  if (typeof val === "string") {
    const s = val.trim();
    if (s) out.push(s);
    return;
  }
  if (Array.isArray(val)) {
    for (const item of val) {
      collectBadgeTexts(item, out, depth + 1);
    }
    return;
  }
  if (typeof val === "object") {
    const obj = val as Record<string, unknown>;
    const keys = [
      "text",
      "title",
      "label",
      "name",
      "panel_text",
      "description",
      "content",
      "elements",
      "badge",
      "badges",
      "label_info",
      "type",
    ];
    for (const k of keys) {
      if (obj[k] !== undefined) {
        collectBadgeTexts(obj[k], out, depth + 1);
      }
    }
  }
}

function hasExplicitAdBadge(raw: any, target: any): boolean {
  const texts: string[] = [];
  const sources = [
    raw?.brief,
    raw?.footline,
    raw?.badge,
    raw?.badges,
    raw?.label_info,
    raw?.label,
    raw?.common_card?.footline,
    raw?.common_card?.feed_content?.badge,
    target?.badge,
    target?.badges,
    target?.label_info,
    target?.label,
    target?.tag_area,
  ];
  for (const src of sources) {
    collectBadgeTexts(src, texts, 0);
  }
  for (const t of texts) {
    const trimmed = t.trim();
    if (!trimmed) continue;
    // Brief can sometimes be JSON metadata carrying ad flags.
    if (trimmed.startsWith("{") && /"(?:is_ad|ad_json|advert)"\s*:\s*(?:true|"[^"]+")/i.test(trimmed)) {
      return true;
    }
    if (trimmed.length > 60) continue;
    for (const lbl of HARD_AD_BADGE_LABELS) {
      if (trimmed.indexOf(lbl) >= 0) return true;
    }
  }
  return false;
}

export function isHardAdItem(raw: any): boolean {
  if (!raw || typeof raw !== "object") return false;
  const target = raw.target || raw.object || null;

  const rawType = strVal(raw.type).toLowerCase();
  if (rawType && HARD_AD_ENVELOPE_TYPES[rawType]) return true;

  const targetType = strVal(target?.type).toLowerCase();
  if (targetType && HARD_AD_TARGET_TYPES[targetType]) return true;

  if (
    hasNonEmptyPayload(raw.ad_json) ||
    hasNonEmptyPayload(raw.ad_info) ||
    hasNonEmptyPayload(raw.ad) ||
    hasNonEmptyPayload(raw.promotion) ||
    hasNonEmptyPayload(raw.promotion_extra) ||
    hasNonEmptyPayload(raw.commercial_info) ||
    hasNonEmptyPayload(raw.brand_info) ||
    hasNonEmptyPayload(raw.common_card?.feed_content?.ad) ||
    raw.feed_specific?.is_ad === true ||
    raw.is_ad === true
  ) {
    return true;
  }

  if (target && typeof target === "object") {
    if (
      hasNonEmptyPayload(target.ad_json) ||
      hasNonEmptyPayload(target.ad_info) ||
      hasNonEmptyPayload(target.ad) ||
      hasNonEmptyPayload(target.promotion) ||
      hasNonEmptyPayload(target.promotion_extra) ||
      hasNonEmptyPayload(target.commercial_info) ||
      hasNonEmptyPayload(target.commercial_report_info) ||
      hasNonEmptyPayload(target.brand_info) ||
      target.is_ad === true ||
      target.author?.is_advertiser === true
    ) {
      return true;
    }
  }

  if (hasExplicitAdBadge(raw, target)) {
    return true;
  }

  return false;
}

const REAL_ZHIHU_CONTENT_URL_RE =
  /^https?:\/\/(?:www\.|zhuanlan\.)?zhihu\.com\/(?:question|p|zvideo|video|pin)\/\d+/i;

export function isHotListHardAd(raw: any): boolean {
  if (!raw || typeof raw !== "object") return false;
  if (isHardAdItem(raw)) return true;

  const cardId = strVal(raw.card_id);
  if (/^(?:A_|AD_|ADVERT_|COMMERCIAL_)/i.test(cardId)) return true;

  const target = raw.target || {};
  const linkUrl = unwrapZhihuRedirectUrl(
    strVal(target?.link?.url || raw?.link?.url || target?.url),
  );
  if (linkUrl) {
    if (
      isAffiliateProductUrl(linkUrl) ||
      isEduCoursePromoUrl(linkUrl) ||
      /zhihu\.com\/(?:commercial|ad|promotion|special\/ad)/i.test(linkUrl)
    ) {
      return true;
    }
    const hasRealQuestionCardId = /^Q_\d+$/i.test(cardId);
    const targetType = strVal(target.type).toLowerCase();
    const hasRealTargetObj =
      (targetType === "question" ||
        targetType === "article" ||
        targetType === "zvideo" ||
        targetType === "pin" ||
        targetType === "answer") &&
      /^\d+$/.test(strVal(target.id));
    const hasRealZhihuUrl = REAL_ZHIHU_CONTENT_URL_RE.test(linkUrl);

    if (!hasRealQuestionCardId && !hasRealTargetObj && !hasRealZhihuUrl) {
      return true;
    }
  }

  return false;
}

// ---------- Layer 2: Disguised Q&A Affiliate Goods & Zhixuetang Course Shill Detection ----------

const MCN_ATTACHMENT_TYPES: Record<string, boolean> = {
  ecommerce: true,
  mcn: true,
  goods: true,
  ad_card: true,
  ecom: true,
};

const EDU_ATTACHMENT_TYPES: Record<string, boolean> = {
  edu: true,
  training: true,
  course: true,
  zhixuetang: true,
  education: true,
};

const MCN_DOM_MARKER_RE =
  /\b(?:MCNLinkCard|RichText-ADLinkCardContainer|RichText-Ecommerce|RichText-GoodBox|RichText-MCNLinkCard|ecommerce-card|AdLinkCard|GoodsCard)\b|data-mcn-id\s*=|data-za-detail-view-path-module\s*=\s*["'](?:MCNLinkCard|GoodsCard|AdLinkCard)["']|data-draft-type\s*=\s*["'](?:mcn-link-card|ad-link-card)["']/i;

const EDU_DOM_MARKER_RE =
  /\b(?:RichText-EduCard|EduCard|edu-card|zhixuetang-card)\b|data-za-detail-view-path-module\s*=\s*["']EduCard["']|data-draft-type\s*=\s*["']edu-card["']/i;

const LINK_CARD_MARKER_RE =
  /\b(?:RichText-LinkCardContainer|LinkCard)\b|data-draft-type\s*=\s*["']link-card["']/i;

const SHILL_CALLOUT_COMBO_RE =
  /(?:0\s*元|免费领|限时免费|训练营|体验课|名额有限|点击下方卡片|点击卡片免费|点击卡片|知乎知学堂|知学堂|戳下方卡片|戳下方链接|领课|试听课|限时特惠|领券购买|满减券|好物推荐)/i;

function hasLinkCardShillCombo(html: string): boolean {
  if (!html || !LINK_CARD_MARKER_RE.test(html)) return false;
  // Inspect each LinkCard occurrence along with its immediate surrounding window.
  const re =
    /<(?:div|a)\b[^>]*(?:\b(?:RichText-LinkCardContainer|LinkCard)\b|data-draft-type\s*=\s*["']link-card["'])[^>]*>/gi;
  let m: RegExpExecArray | null;
  while ((m = re.exec(html)) !== null) {
    const start = m.index;
    const tagName = m[0].charAt(1).toLowerCase() === "a" ? "a" : "div";
    const end = findBalancedTagEnd(html, start, tagName);
    const cardHtml = html.slice(start, end);
    const cardUrls = extractHrefUrlsFromHtml(cardHtml);
    for (const u of cardUrls) {
      if (isAffiliateProductUrl(u) || isEduCoursePromoUrl(u)) return true;
    }
    const cardTitle = extractTagAttr(m[0], "data-text") + " " + quickStripTags(cardHtml);
    if (SHILL_CALLOUT_COMBO_RE.test(cardTitle)) return true;

    const beforeText = quickStripTags(html.slice(Math.max(0, start - 220), start)).slice(-120);
    const afterText = quickStripTags(html.slice(end, Math.min(html.length, end + 220))).slice(0, 120);
    if (SHILL_CALLOUT_COMBO_RE.test(beforeText) || SHILL_CALLOUT_COMBO_RE.test(afterText)) {
      return true;
    }
  }
  return false;
}

export function isShillHtml(html: string): boolean {
  if (!html) return false;
  if (MCN_DOM_MARKER_RE.test(html)) return true;
  if (EDU_DOM_MARKER_RE.test(html)) return true;

  const urls = extractHrefUrlsFromHtml(html);
  for (const u of urls) {
    if (isAffiliateProductUrl(u) || isEduCoursePromoUrl(u)) return true;
  }

  if (hasLinkCardShillCombo(html)) return true;
  return false;
}

export function isShillAnswerItem(raw: any): boolean {
  if (!raw || typeof raw !== "object") return false;
  const target = raw.target || raw.object || raw;
  if (!target || typeof target !== "object") return false;

  // JSON MCN / CPS signals
  if (
    hasNonEmptyPayload(target.mcn_info) ||
    hasNonEmptyPayload(raw.mcn_info) ||
    (Array.isArray(target.mcn_link_cards) && target.mcn_link_cards.length > 0) ||
    (Array.isArray(target.ad_link_cards) && target.ad_link_cards.length > 0) ||
    (Array.isArray(raw.mcn_link_cards) && raw.mcn_link_cards.length > 0) ||
    (Array.isArray(raw.ad_link_cards) && raw.ad_link_cards.length > 0)
  ) {
    return true;
  }

  // JSON attachment / edu signals
  const attachments = [target.attachment, raw.attachment];
  for (const att of attachments) {
    if (!att || typeof att !== "object") continue;
    const attType = strVal(att.type).toLowerCase();
    if (MCN_ATTACHMENT_TYPES[attType] || EDU_ATTACHMENT_TYPES[attType]) {
      return true;
    }
    const attUrls = [att.url, att.target_url, att.link_url, att.redirect_url];
    for (const au of attUrls) {
      const s = strVal(au);
      if (s && (isAffiliateProductUrl(s) || isEduCoursePromoUrl(s))) {
        return true;
      }
    }
  }

  if (
    hasNonEmptyPayload(target.edu_info) ||
    hasNonEmptyPayload(target.training_info) ||
    hasNonEmptyPayload(raw.edu_info)
  ) {
    return true;
  }

  // HTML content signals
  const htmlCandidates: string[] = [];
  if (typeof target.content === "string" && target.content) htmlCandidates.push(target.content);
  if (typeof target.content_html === "string" && target.content_html) htmlCandidates.push(target.content_html);
  if (raw !== target && typeof raw.content === "string" && raw.content) htmlCandidates.push(raw.content);

  for (const h of htmlCandidates) {
    if (isShillHtml(h)) return true;
  }

  return false;
}

// ---------- Layer 3: Balanced HTML Ad-Card & CTA Sanitizer ----------

const AD_STRIPPED_SENTINEL = "\uE002ZH_AD_STRIPPED\uE003";

const CTA_PARAGRAPH_RE =
  /(?:点击下方|戳下方|下方卡片|下方链接|点击卡片|戳卡片|点下方|点击这里领取|0\s*元领|免费领|限时免费|领课|体验课|训练营|即可购买|同款链接|同款卡片|购买链接|下单链接|领券购买|👇|⬇)/i;

function findBalancedTagEnd(html: string, startIdx: number, tagName: string): number {
  const openTagEnd = html.indexOf(">", startIdx);
  if (openTagEnd < 0) return html.length;
  if (html.charCodeAt(openTagEnd - 1) === 47) {
    // self-closing tag like <div .../>
    return openTagEnd + 1;
  }
  const tagRe = new RegExp("<(/?)" + tagName + "(?=[\\s/>])[^>]*>", "gi");
  tagRe.lastIndex = openTagEnd + 1;
  let depth = 1;
  let m: RegExpExecArray | null;
  while ((m = tagRe.exec(html)) !== null) {
    const isClose = m[1] === "/";
    const selfClose = !isClose && m[0].endsWith("/>");
    if (isClose) {
      depth--;
      if (depth === 0) return m.index + m[0].length;
    } else if (!selfClose) {
      depth++;
    }
  }
  return openTagEnd + 1;
}

function isAdOpenTag(openTag: string): boolean {
  return MCN_DOM_MARKER_RE.test(openTag) || EDU_DOM_MARKER_RE.test(openTag);
}

function removeBalancedAdBlocks(
  html: string,
  tagName: "div" | "section" | "figure" | "a",
  shouldStrip: (openTag: string, blockHtml: string, fullHtml: string, start: number, end: number) => boolean,
): string {
  const openRe = new RegExp("<" + tagName + "(?=[\\s>])[^>]*>", "gi");
  let out = "";
  let cursor = 0;
  let m: RegExpExecArray | null;
  while ((m = openRe.exec(html)) !== null) {
    const start = m.index;
    if (start < cursor) continue;
    const openTag = m[0];
    const end = findBalancedTagEnd(html, start, tagName);
    const blockHtml = html.slice(start, end);
    if (shouldStrip(openTag, blockHtml, html, start, end)) {
      out += html.slice(cursor, start) + AD_STRIPPED_SENTINEL;
      cursor = end;
      openRe.lastIndex = end;
    }
  }
  if (cursor === 0) return html;
  return out + html.slice(cursor);
}

function isStandaloneCtaParagraph(pInnerHtml: string): boolean {
  if (!pInnerHtml) return false;
  if (/<(?:img|figure|video|pre)\b/i.test(pInnerHtml)) return false;
  if (/\bvideo-box\b/i.test(pInnerHtml)) return false;
  const plain = quickStripTags(pInnerHtml);
  if (!plain || plain.length > 90) return false;
  return CTA_PARAGRAPH_RE.test(plain);
}

function isOnlyWhitespaceOrBr(s: string): boolean {
  if (!s) return true;
  return /^(?:\s|<br\s*\/?>)*$/i.test(s);
}

function stripAdjacentCtaParagraphs(html: string): string {
  let work = html;
  for (let pass = 0; pass < 2; pass++) {
    let changed = false;
    const openRe = /<p(?=[\s>])[^>]*>/gi;
    let out = "";
    let cursor = 0;
    let m: RegExpExecArray | null;
    while ((m = openRe.exec(work)) !== null) {
      const start = m.index;
      if (start < cursor) continue;
      const openEnd = start + m[0].length;
      const end = findBalancedTagEnd(work, start, "p");
      if (end <= openEnd) continue;
      const closeIdx = work.lastIndexOf("</", end);
      const inner = closeIdx >= openEnd ? work.slice(openEnd, closeIdx) : "";

      // Check whether a stripped-ad sentinel is immediately before or after this <p>
      let adjacentToAd = false;
      const prevSentIdx = work.lastIndexOf(AD_STRIPPED_SENTINEL, start);
      if (prevSentIdx >= 0) {
        const between = work.slice(prevSentIdx + AD_STRIPPED_SENTINEL.length, start);
        if (isOnlyWhitespaceOrBr(between)) adjacentToAd = true;
      }
      if (!adjacentToAd) {
        const nextSentIdx = work.indexOf(AD_STRIPPED_SENTINEL, end);
        if (nextSentIdx >= 0) {
          const between = work.slice(end, nextSentIdx);
          if (isOnlyWhitespaceOrBr(between)) adjacentToAd = true;
        }
      }

      if (adjacentToAd && isStandaloneCtaParagraph(inner)) {
        out += work.slice(cursor, start);
        cursor = end;
        openRe.lastIndex = end;
        changed = true;
      }
    }
    if (changed) {
      work = out + work.slice(cursor);
    } else {
      break;
    }
  }
  return work;
}

export function stripZhihuAdBlocksFromHtml(html: string): string {
  if (!html || html.indexOf("<") < 0) return html;
  if (getAdblockConfig().shill_answer_mode === "off") return html;

  let work = html;

  // 1. Remove ad / MCN / Edu / Ecommerce container <div> and <section> blocks (balanced nested tags)
  const containerPredicate = (
    openTag: string,
    blockHtml: string,
    fullHtml: string,
    start: number,
    end: number,
  ): boolean => {
    if (isAdOpenTag(openTag)) return true;
    if (LINK_CARD_MARKER_RE.test(openTag)) {
      if (MCN_DOM_MARKER_RE.test(blockHtml) || EDU_DOM_MARKER_RE.test(blockHtml)) return true;
      const urls = extractHrefUrlsFromHtml(blockHtml);
      for (const u of urls) {
        if (isAffiliateProductUrl(u) || isEduCoursePromoUrl(u)) return true;
      }
      const cardText = extractTagAttr(openTag, "data-text") + " " + quickStripTags(blockHtml);
      if (SHILL_CALLOUT_COMBO_RE.test(cardText)) return true;
      const beforeText = quickStripTags(fullHtml.slice(Math.max(0, start - 220), start)).slice(-120);
      const afterText = quickStripTags(fullHtml.slice(end, Math.min(fullHtml.length, end + 220))).slice(0, 120);
      if (SHILL_CALLOUT_COMBO_RE.test(beforeText) || SHILL_CALLOUT_COMBO_RE.test(afterText)) {
        return true;
      }
    }
    return false;
  };

  work = removeBalancedAdBlocks(work, "div", containerPredicate);
  work = removeBalancedAdBlocks(work, "section", containerPredicate);

  // 2. Remove <figure> blocks belonging to ad / MCN / Edu cards so product images never leak
  work = removeBalancedAdBlocks(work, "figure", (openTag, blockHtml) => {
    if (isAdOpenTag(openTag) || MCN_DOM_MARKER_RE.test(blockHtml) || EDU_DOM_MARKER_RE.test(blockHtml)) {
      return true;
    }
    const urls = extractHrefUrlsFromHtml(blockHtml);
    for (const u of urls) {
      if (isAffiliateProductUrl(u) || isEduCoursePromoUrl(u)) return true;
    }
    return false;
  });

  // 3. Remove ad / MCN / Edu / affiliate / shill LinkCard <a> tags
  work = removeBalancedAdBlocks(work, "a", (openTag, blockHtml, fullHtml, start, end) => {
    if (isAdOpenTag(openTag)) return true;
    const href = extractTagAttr(openTag, "href");
    if (href && (isAffiliateProductUrl(href) || isEduCoursePromoUrl(href))) {
      return true;
    }
    if (LINK_CARD_MARKER_RE.test(openTag)) {
      const cardText = extractTagAttr(openTag, "data-text") + " " + quickStripTags(blockHtml);
      if (SHILL_CALLOUT_COMBO_RE.test(cardText)) return true;
      const beforeText = quickStripTags(fullHtml.slice(Math.max(0, start - 220), start)).slice(-120);
      const afterText = quickStripTags(fullHtml.slice(end, Math.min(fullHtml.length, end + 220))).slice(0, 120);
      if (SHILL_CALLOUT_COMBO_RE.test(beforeText) || SHILL_CALLOUT_COMBO_RE.test(afterText)) {
        return true;
      }
    }
    return false;
  });

  if (work.indexOf(AD_STRIPPED_SENTINEL) < 0) {
    return work;
  }

  // 4. Unwrap empty <p> / <div> wrappers that only contain stripped sentinels
  work = work.replace(
    /<(p|div)\b[^>]*>(?:\s|<br\s*\/?>|\uE002ZH_AD_STRIPPED\uE003)+<\/\1>/gi,
    (full) => (full.indexOf(AD_STRIPPED_SENTINEL) >= 0 ? AD_STRIPPED_SENTINEL : full),
  );

  // 5. Strip standalone shill CTA <p> immediately preceding or following a stripped card
  work = stripAdjacentCtaParagraphs(work);

  // 6. Clean up all sentinels
  return work.split(AD_STRIPPED_SENTINEL).join("");
}

// ---------- Layer 4: Salt-Selection Paywall & Custom Keywords ----------

const SALT_PAYWALL_DOM_RE = /\b(?:KMPaidCard|km-paid-card|RichText-PaidCard|SaltClubCard)\b/i;

export function isSaltPaywallItem(raw: any): boolean {
  if (!raw || typeof raw !== "object") return false;
  const target = raw.target || raw.object || raw;
  if (!target || typeof target !== "object") return false;

  if (
    target.is_locked === true ||
    raw.is_locked === true ||
    target.need_pay === true ||
    raw.need_pay === true ||
    strVal(target.payment_status).toLowerCase() === "unpaid"
  ) {
    return true;
  }

  const paidInfos = [target.paid_info, raw.paid_info];
  for (const pi of paidInfos) {
    if (!hasNonEmptyPayload(pi)) continue;
    if (typeof pi === "object" && pi !== null) {
      const obj = pi as Record<string, unknown>;
      if (obj.has_purchased === true || obj.is_unlocked === true) {
        continue;
      }
      if (obj.is_locked === true || obj.need_pay === true || obj.is_paid === false) {
        return true;
      }
    }
    return true;
  }

  const contentMark = strVal(target.content_mark || raw.content_mark);
  if (contentMark && (contentMark.indexOf("盐选") >= 0 || contentMark.indexOf("付费") >= 0)) {
    return true;
  }

  const labels: string[] = [];
  collectBadgeTexts(target.label_info, labels);
  collectBadgeTexts(raw.label_info, labels);
  collectBadgeTexts(target.badge, labels);
  collectBadgeTexts(raw.badge, labels);
  for (const lbl of labels) {
    if (lbl.indexOf("盐选") >= 0 || lbl.indexOf("付费咨询") >= 0) {
      return true;
    }
  }

  const html = typeof target.content === "string" ? target.content : "";
  if (html && SALT_PAYWALL_DOM_RE.test(html)) {
    return true;
  }

  return false;
}

export function parseBlockedKeywords(raw: string): string[] {
  if (!raw) return [];
  return raw
    .split(/[,，;；\r\n]+/)
    .map((s) => s.trim().toLowerCase())
    .filter(Boolean);
}

export function matchesBlockedKeywords(raw: any, keywords: string[]): boolean {
  if (!keywords.length || !raw || typeof raw !== "object") return false;
  const target = raw.target || raw.object || raw;
  const parts: string[] = [
    strVal(raw.highlight?.title),
    strVal(raw.highlight?.description),
    strVal(raw.actors?.[0]?.name),
    strVal(target?.title),
    strVal(target?.question?.title),
    strVal(target?.title_area?.text),
    strVal(target?.excerpt),
    strVal(target?.excerpt_new),
    strVal(target?.excerpt_area?.text),
    strVal(target?.excerpt_title),
    strVal(target?.intro),
    strVal(target?.description),
    strVal(target?.author?.name),
    strVal(target?.author?.headline),
    strVal(target?.author?.url_token),
  ];
  const haystack = quickStripTags(parts.filter(Boolean).join(" ")).toLowerCase();
  if (!haystack) return false;
  for (const kw of keywords) {
    if (haystack.indexOf(kw) >= 0) return true;
  }
  return false;
}

// ---------- Combined Feed & Hot-List Decisions ----------

export function shouldBlockFeedItem(raw: any): AdblockDecision {
  const cfg = getAdblockConfig();
  if (cfg.block_hard_ads && isHardAdItem(raw)) {
    return { blocked: true, reason: "hard_ad" };
  }
  if (cfg.shill_answer_mode === "drop_answer" && isShillAnswerItem(raw)) {
    return { blocked: true, reason: "shill_answer" };
  }
  if (cfg.block_salt_paywall && isSaltPaywallItem(raw)) {
    return { blocked: true, reason: "salt_paywall" };
  }
  if (cfg.blocked_keywords) {
    const kws = parseBlockedKeywords(cfg.blocked_keywords);
    if (kws.length > 0 && matchesBlockedKeywords(raw, kws)) {
      return { blocked: true, reason: "keyword" };
    }
  }
  return { blocked: false, reason: "" };
}

export function shouldBlockHotListItem(raw: any): AdblockDecision {
  const cfg = getAdblockConfig();
  if (cfg.block_hard_ads && isHotListHardAd(raw)) {
    return { blocked: true, reason: "hot_hard_ad" };
  }
  if (cfg.block_salt_paywall && isSaltPaywallItem(raw)) {
    return { blocked: true, reason: "salt_paywall" };
  }
  if (cfg.blocked_keywords) {
    const kws = parseBlockedKeywords(cfg.blocked_keywords);
    if (kws.length > 0 && matchesBlockedKeywords(raw, kws)) {
      return { blocked: true, reason: "keyword" };
    }
  }
  return { blocked: false, reason: "" };
}

// ---------- Declarative Settings Schema & CallAction (CapSettings) ----------

function buildShieldDescription(cfg: ZhihuAdblockConfig, stats: ZhihuAdblockStats): string {
  const parts: string[] = [];
  if (cfg.block_hard_ads) parts.push("问答硬广");
  if (cfg.shill_answer_mode === "drop_answer") parts.push("带货/卖课软广整条屏蔽");
  else if (cfg.shill_answer_mode === "strip_cards") parts.push("回答内商品与卖课卡片剥离");
  if (cfg.block_salt_paywall) parts.push("未解锁盐选付费内容");
  const kws = parseBlockedKeywords(cfg.blocked_keywords);
  if (kws.length > 0) parts.push(kws.length + " 个自定义屏蔽词");

  const prefix =
    parts.length > 0
      ? "当前已启用" + parts.join("、") + "拦截"
      : "当前所有广告与软广过滤均已关闭";
  return prefix + "（已累计过滤 " + stats.blockedCount + " 条推广内容）";
}

export function zhihuSettingsSchema(): any {
  const cfg = getAdblockConfig();
  const stats = getAdblockStats();
  const active =
    cfg.block_hard_ads ||
    cfg.shill_answer_mode !== "off" ||
    cfg.block_salt_paywall ||
    parseBlockedKeywords(cfg.blocked_keywords).length > 0;

  return {
    title: "知乎净化与去广告设置",
    status: active ? "已开启 · 累计过滤 " + stats.blockedCount + " 条" : "已关闭",
    status_tone: active ? "ok" : "muted",
    sections: [
      {
        id: "adblock",
        title: "问答去广告与软广拦截",
        description: buildShieldDescription(cfg, stats),
        fields: [
          {
            key: "block_hard_ads",
            kind: "toggle",
            label: "拦截信息流、热榜与搜索硬广",
            description: "过滤 feed_advert、ad_json、商业推广、品牌特约与热榜商业占位",
            bool_value: cfg.block_hard_ads,
            action_id: "block_hard_ads",
          },
          {
            key: "shill_answer_mode",
            kind: "select",
            label: "问答带货与知学堂卖课软广",
            description: "识别 MCN 商品卡、返佣外链及知学堂 0 元训练营软广",
            value: cfg.shill_answer_mode,
            action_id: "shill_answer_mode",
            options: [
              { value: "drop_answer", label: "整条屏蔽软广回答（推荐）" },
              { value: "strip_cards", label: "仅剥离回答内商品与卖课卡片" },
              { value: "off", label: "关闭" },
            ],
          },
          {
            key: "block_salt_paywall",
            kind: "toggle",
            label: "屏蔽未解锁的盐选付费故事",
            description: "隐藏信息流与问题回答中的未购买盐选专栏/付费内容",
            bool_value: cfg.block_salt_paywall,
            action_id: "block_salt_paywall",
          },
          {
            key: "blocked_keywords",
            kind: "text",
            label: "自定义屏蔽词 / 答主（逗号分隔）",
            description: "按标题、摘要与答主名称过滤，支持中英文逗号或换行分隔",
            placeholder: "例如：某某MCN, 副业变现, 某推广号",
            value: cfg.blocked_keywords,
            action_id: "blocked_keywords",
            button_label: "保存",
          },
          {
            key: "reset_stats",
            kind: "button",
            label: "重置拦截计数",
            description: "当前已累计过滤 " + stats.blockedCount + " 条推广内容",
            button_label: "清零计数",
            action_id: "reset_stats",
          },
        ],
      },
    ],
  };
}

function parseBoolPayload(val: unknown): boolean {
  if (typeof val === "boolean") return val;
  const s = strVal(val).toLowerCase();
  return s === "true" || s === "1" || s === "yes" || s === "on";
}

export function zhihuCallAction(
  actionId: string,
  payload?: Record<string, string>,
): { message: string; reload: boolean; schema: any } {
  const p = payload || {};
  const act = strVal(actionId || p.key).toLowerCase();
  const cfg = getAdblockConfig();

  if (act === "block_hard_ads" || act === "toggle_block_hard_ads" || act === "set_block_hard_ads") {
    cfg.block_hard_ads = parseBoolPayload(p.value);
    saveAdblockConfig(cfg);
    bumpAdblockRevision();
    return {
      reload: true,
      schema: zhihuSettingsSchema(),
      message: cfg.block_hard_ads ? "已开启硬广拦截" : "已关闭硬广拦截",
    };
  }

  if (act === "shill_answer_mode" || act === "set_shill_answer_mode") {
    cfg.shill_answer_mode = normalizeShillMode(p.value);
    saveAdblockConfig(cfg);
    bumpAdblockRevision();
    const modeLabel =
      cfg.shill_answer_mode === "drop_answer"
        ? "整条屏蔽软广回答"
        : cfg.shill_answer_mode === "strip_cards"
          ? "仅剥离回答内商品与卖课卡片"
          : "关闭";
    return {
      reload: true,
      schema: zhihuSettingsSchema(),
      message: "软广拦截模式已切换为：" + modeLabel,
    };
  }

  if (
    act === "block_salt_paywall" ||
    act === "toggle_block_salt_paywall" ||
    act === "set_block_salt_paywall"
  ) {
    cfg.block_salt_paywall = parseBoolPayload(p.value);
    saveAdblockConfig(cfg);
    bumpAdblockRevision();
    return {
      reload: true,
      schema: zhihuSettingsSchema(),
      message: cfg.block_salt_paywall ? "已开启未解锁盐选付费内容过滤" : "已关闭盐选付费内容过滤",
    };
  }

  if (act === "blocked_keywords" || act === "set_blocked_keywords" || act === "save_blocked_keywords") {
    cfg.blocked_keywords = typeof p.value === "string" ? p.value.trim() : "";
    saveAdblockConfig(cfg);
    bumpAdblockRevision();
    const kws = parseBlockedKeywords(cfg.blocked_keywords);
    return {
      reload: true,
      schema: zhihuSettingsSchema(),
      message: kws.length > 0 ? "已保存 " + kws.length + " 个自定义屏蔽词" : "已清空自定义屏蔽词",
    };
  }

  if (act === "reset_stats") {
    saveAdblockStats({ blockedCount: 0 });
    return {
      reload: false,
      schema: zhihuSettingsSchema(),
      message: "已重置拦截计数",
    };
  }

  return {
    reload: false,
    schema: zhihuSettingsSchema(),
    message: "未识别的设置操作: " + actionId,
  };
}
