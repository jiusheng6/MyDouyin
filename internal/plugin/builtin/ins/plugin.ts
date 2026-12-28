import {
  HOME_EMPTY_META_VER,
  IMAGE_REFERER,
  InsApiError,
  K_HOME_EMPTY,
  K_HOME_EMPTY_AT,
  K_HOME_FORYOU_IDS,
  K_SSR_HOME_AT,
  K_SSR_HOME_CONN,
  NormalizedComment,
  NormalizedMedia,
  apiAuthStatus,
  apiImportCookie,
  apiLogout,
  clearMediaCache,
  extractMediasFromPayload,
  extractNamedSSRData,
  extractPreloadedExplorePayload,
  fetchMediaDetail,
  getCachedMedia,
  getCookie,
  hasSessionCookie,
  igBootstrapPage,
  igFetchExploreHTML,
  igRelayQuery,
  igRequestJSON,
  isDigits,
  isPostReference,
  kvGet,
  kvSet,
  parseProfileQuery,
  parseWorkID,
  putCachedMedia,
  readPersistedMeta,
  toInt,
  toNum,
  trimStr,
  updateCachedNickname,
  writePersistedMeta,
} from "./api";

export interface CardBadge {
  text?: string;
  icon?: string;
  position?: string;
  color?: string;
}

export interface CardAuthorView {
  handle?: string;
  ring_colors?: string[];
  verified_kind?: string;
}

export interface CardAction {
  id: string;
  label?: string;
  icon?: string;
  count?: number;
  active?: boolean;
  active_color?: string;
}

export interface CatalogCard {
  id: string;
  work_id?: string;
  title: string;
  content_kind?: string;
  genres?: string[];
  actors?: string[];
  area?: string;
  score?: string;
  poster_url?: string;
  remarks?: string;
  description?: string;
  heat_value?: number;
  playable?: boolean;
  poster_aspect?: number;
  avatar_url?: string;
  author_id?: string;
  author_token?: string;
  read_at?: number;
  badges?: CardBadge[];
  author_view?: CardAuthorView;
  meta_items?: string[];
  actions?: CardAction[];
}

export interface FeedSection {
  id: string;
  type?: string;
  title: string;
  subtitle?: string;
  cards: CatalogCard[];
}

export interface HomeFeed {
  sections: FeedSection[];
  next_cursor?: string;
  has_more?: boolean;
}

export interface BrowseQuery {
  query?: string;
  kind?: string;
  genre?: string;
  area?: string;
  year?: string;
  sort?: string;
  page?: number;
  limit?: number;
  filters?: Record<string, string>;
}

export interface BrowsePage {
  cards: CatalogCard[];
  page: number;
  has_more: boolean;
}

export interface Suggestion {
  label: string;
  subtitle?: string;
  variant_id?: string;
  playable?: boolean;
}

export interface GalleryImage {
  url: string;
  width?: number;
  height?: number;
}

export interface NoteUser {
  id: string;
  name: string;
  token?: string;
}

export interface NoteSocial {
  author_id?: string;
  author_name?: string;
  author_avatar?: string;
  author_token?: string;
  at_users?: NoteUser[];
  time_text?: string;
  location?: string;
  tags?: string[];
  likes?: number;
  collects?: number;
  comments?: number;
  shares?: number;
  liked?: boolean;
  collected?: boolean;
  following?: boolean;
}

export interface WorkDetail {
  card: CatalogCard;
  description?: string;
  current_episode_count?: number;
  total_episode_count?: number;
  episode_progress_text?: string;
  images?: GalleryImage[];
  variants?: Array<{ id: string; title: string; remarks?: string }>;
  social?: NoteSocial;
}

export interface EpisodeItem {
  id: string;
  number: number;
  track?: string;
  key?: string;
  title: string;
  token: string;
}

export interface EpisodePage {
  episodes: EpisodeItem[];
  offset: number;
  limit: number;
  total_count: number;
  has_more: boolean;
}

export interface LineOption {
  id: string;
  provider_id: string;
  label: string;
  url: string;
  url_kind: string;
  backup_urls?: string[];
  resolve_required?: boolean;
  preference_weight?: number;
  quality?: string;
}

export interface EpisodeResolve {
  episode_id: string;
  episode_token: string;
  display_name?: string;
  episode_number?: number;
  prev_episode_token?: string;
  next_episode_token?: string;
  lines: LineOption[];
}

export interface ResolvedStream {
  stream_url: string;
  url_kind: string;
  lines: LineOption[];
  provider_id?: string;
  label?: string;
  headers?: Record<string, string>;
}

export interface ShortDramaItem {
  card: CatalogCard;
  playback_entry: {
    episode_id: string;
    token: string;
    display_name?: string;
    episode_number?: number;
    provider_id?: string;
    play_from?: string;
    resolve_required?: boolean;
  };
}

export interface ShortDramaFeed {
  items: ShortDramaItem[];
  next_cursor?: string;
  has_more?: boolean;
}

export interface UserProfile {
  id: string;
  name: string;
  avatar?: string;
  red_id?: string;
  location?: string;
  desc?: string;
  posts?: number;
  follows?: number;
  fans?: number;
  liked?: number;
  following?: boolean;
}

export interface CommentItem {
  id: string;
  author: string;
  avatar?: string;
  text: string;
  time_text?: string;
  location?: string;
  like_count?: number;
  liked?: boolean;
  reply_count?: number;
  pinned?: boolean;
  is_author?: boolean;
  images?: string[];
  author_id?: string;
  author_token?: string;
  at_users?: NoteUser[];
  replies?: CommentReplyItem[];
  reply_cursor?: string;
  reply_has_more?: boolean;
}

export interface CommentReplyItem extends CommentItem {
  reply_to?: string;
}

export interface CommentsPage {
  comments: CommentItem[];
  cursor?: string;
  has_more?: boolean;
  root_id?: string;
  replies?: CommentReplyItem[];
  reply_cursor?: string;
  reply_has_more?: boolean;
}

export interface AuthInfo {
  signed_in: boolean;
  is_guest?: boolean;
  user_id?: string;
  nickname?: string;
}

const HOME_CHANNEL = {
  id: "home",
  title: "首页",
  kind: "grid",
  icon: "icons/home.svg",
  view: "masonry",
  viewOptions: {
    cardStyle: "social_home",
  },
  filters: [
    {
      key: "feed",
      label: "动态",
      options: [
        { value: "for_you", label: "为你推荐" },
        { value: "following", label: "已关注" },
      ],
    },
  ],
};

const EXPLORE_CHANNEL = {
  id: "explore",
  title: "探索",
  kind: "grid",
  view: "masonry",
  viewOptions: {
    cardStyle: "social",
  },
  filters: [
    {
      key: "category",
      label: "频道",
      options: [
        { value: "recommend", label: "推荐" },
        { value: "following", label: "关注" },
        { value: "photography", label: "摄影" },
        { value: "travel", label: "旅行" },
        { value: "nature", label: "自然" },
        { value: "sports", label: "运动" },
        { value: "art", label: "艺术" },
        { value: "tech", label: "科技" },
      ],
    },
  ],
};

const VIDEO_CHANNEL = {
  id: "video",
  title: "Reels",
  kind: "short_feed",
  icon: "icons/reels.svg",
  view: "masonry",
  viewOptions: {
    cardStyle: "reels",
    minAspect: 0.56,
    maxAspect: 0.78,
    defaultAspect: 0.5625,
  },
};

const ME_CHANNEL = {
  id: "me",
  title: "主页",
  kind: "grid",
  view: "profile",
  viewOptions: {
    cardStyle: "social",
  },
  filters: [
    {
      key: "tab",
      label: "栏目",
      options: [
        { value: "posts", label: "帖子" },
        { value: "saved", label: "收藏夹" },
        { value: "liked", label: "赞过" },
      ],
    },
  ],
};

const CATEGORY_TAGS: Record<string, string> = {
  photography: "photography",
  travel: "travel",
  nature: "nature",
  sports: "sports",
  art: "art",
  tech: "technology",
};

const SEARCH_CATEGORY_MAP: Record<string, string> = {
  travel: "travel",
  "旅行": "travel",
  "旅游": "travel",
  photography: "photography",
  photo: "photography",
  "摄影": "photography",
  nature: "nature",
  "自然": "nature",
  "风景": "nature",
  sports: "sports",
  sport: "sports",
  "运动": "sports",
  "体育": "sports",
  art: "art",
  design: "art",
  "艺术": "art",
  "设计": "art",
  tech: "tech",
  technology: "tech",
  "科技": "tech",
  "数码": "tech",
};

const CURATED_ACCOUNTS: Record<string, string[]> = {
  recommend: ["instagram", "natgeo", "nasa", "9gag", "ted", "bbcnews"],
  photography: ["natgeo", "natgeotravel", "magnumphotos", "leica_camera", "sonyalpha"],
  travel: ["natgeotravel", "beautifuldestinations", "lonelyplanet", "earthpix", "wonderful_places"],
  nature: ["natgeowild", "nasa", "earth", "bbcearth", "discoverearth"],
  sports: ["nba", "espn", "f1", "nike", "redbull"],
  art: ["moma", "museelouvre", "art", "designboom", "archdigest"],
  tech: ["apple", "google", "spacex", "verge", "mkbhd"],
  reels: ["instagram", "9gag", "nba", "natgeo", "redbull", "nasa"],
};

function extractHashtags(text: string): string[] {
  if (!text) return [];
  const re = /#([A-Za-z0-9_\u00C0-\u024F\u4E00-\u9FFF\u3040-\u30FF\uAC00-\uD7AF]+)/g;
  const seen = new Set<string>();
  const out: string[] = [];
  let m: RegExpExecArray | null;
  while ((m = re.exec(text)) !== null) {
    const tag = m[1];
    const key = tag.toLowerCase();
    if (!seen.has(key)) {
      seen.add(key);
      out.push(tag);
    }
  }
  return out;
}

function extractMentions(text: string): NoteUser[] {
  if (!text) return [];
  const re = /(?:^|[^\w.])@([A-Za-z0-9._]{1,30})/g;
  const seen = new Set<string>();
  const out: NoteUser[] = [];
  let m: RegExpExecArray | null;
  while ((m = re.exec(text)) !== null) {
    const handle = m[1].replace(/\.+$/, "");
    if (!handle) continue;
    const key = handle.toLowerCase();
    if (!seen.has(key)) {
      seen.add(key);
      out.push({ id: handle, name: handle, token: handle });
    }
  }
  return out;
}

function fmtRelativeTime(sec: number): string {
  if (!sec || sec <= 0) return "";
  const ms = sec > 1e12 ? sec : sec * 1000;
  const d = new Date(ms);
  const diffDays = Math.floor((Date.now() - ms) / 86400000);
  if (diffDays <= 0) {
    const hh = String(d.getHours()).padStart(2, "0");
    const mi = String(d.getMinutes()).padStart(2, "0");
    return `${hh}:${mi}`;
  }
  if (diffDays < 7) return `${diffDays} 天前`;
  const yyyy = d.getFullYear();
  const mm = String(d.getMonth() + 1).padStart(2, "0");
  const dd = String(d.getDate()).padStart(2, "0");
  return `${yyyy}-${mm}-${dd}`;
}

function fmtDuration(sec: number): string {
  const total = Math.max(0, Math.round(sec));
  const mm = Math.floor(total / 60);
  const ss = total % 60;
  return `${mm}:${String(ss).padStart(2, "0")}`;
}

function mediaToCard(m: NormalizedMedia): CatalogCard {
  const w = m.cover?.width || 0;
  const h = m.cover?.height || 0;
  const aspect = w > 0 && h > 0 ? Math.round((w / h) * 1000) / 1000 : undefined;
  const actors = m.user.username
    ? (m.user.fullName && m.user.fullName !== m.user.username
      ? [m.user.username, m.user.fullName]
      : [m.user.username])
    : (m.user.fullName ? [m.user.fullName] : undefined);
  const authorId = m.user.username || m.user.pk || undefined;
  const authorToken = m.user.pk || m.user.username || undefined;
  const remarks = m.hasVideo
    ? (m.slides.length > 1 ? "视频合集" : "视频")
    : (m.slides.length > 1 ? `${m.slides.length} 图` : "图文");
  const handle = m.user.username || m.user.fullName || authorId || "";
  const badges: CardBadge[] = [];
  if (m.slides.length > 1) {
    badges.push({ icon: "images", text: remarks, position: "top_right" });
  } else if (m.hasVideo) {
    badges.push({ icon: "reels", text: "Reels", position: "top_right" });
  }
  const metaItems: string[] = [];
  if (m.takenAtSec > 0) {
    const rel = fmtRelativeTime(m.takenAtSec);
    if (rel) metaItems.push(rel);
  }
  if (m.location) {
    metaItems.push(m.location);
  }

  return {
    id: m.canonicalId,
    title: m.title,
    content_kind: m.hasVideo ? "video" : "gallery",
    playable: m.hasVideo,
    poster_url: m.cover?.url || undefined,
    poster_aspect: aspect,
    avatar_url: m.user.avatarUrl || undefined,
    actors,
    area: m.location || undefined,
    score: m.commentCount > 0 ? String(m.commentCount) : undefined,
    author_id: authorId,
    author_token: authorToken,
    heat_value: m.likeCount || undefined,
    description: m.caption || undefined,
    remarks,
    read_at: m.takenAtSec > 0 ? m.takenAtSec * 1000 : undefined,
    badges: badges.length > 0 ? badges : undefined,
    author_view: handle ? { handle, ring_colors: ["#FEDA75", "#D62976"] } : undefined,
    meta_items: metaItems.length > 0 ? metaItems : undefined,
  };
}

function cacheAndMapCards(medias: NormalizedMedia[]): CatalogCard[] {
  const cards: CatalogCard[] = [];
  for (const m of medias) {
    putCachedMedia(m, false);
    cards.push(mediaToCard(m));
  }
  return cards;
}

function filterCardsByMediaType(cards: CatalogCard[], mediaType: string): CatalogCard[] {
  if (mediaType === "video") {
    return cards.filter((c) => c.content_kind === "video" || c.playable === true);
  }
  if (mediaType === "image") {
    return cards.filter((c) => c.content_kind === "gallery");
  }
  return cards;
}

function filterMediasByMediaType(medias: NormalizedMedia[], mediaType: string): NormalizedMedia[] {
  if (mediaType === "video") return medias.filter((m) => m.hasVideo);
  if (mediaType === "image") return medias.filter((m) => !m.hasVideo);
  return medias;
}

function buildEpisodes(m: NormalizedMedia): EpisodeItem[] {
  const videoSlides = m.slides.filter((s) => s.isVideo);
  return videoSlides.map((slide, idx) => ({
    id: `${m.canonicalId}:${slide.index}`,
    number: idx + 1,
    title: videoSlides.length > 1 ? `视频 ${idx + 1}` : (m.title || "播放"),
    token: `${m.canonicalId}:${slide.index}`,
  }));
}

function buildLineOptions(m: NormalizedMedia, slideIndex: number): LineOption[] {
  const slide = m.slides.find((s) => s.index === slideIndex && s.isVideo)
    || m.slides.find((s) => s.isVideo);
  if (!slide || !slide.videos.length) return [];

  const byQuality = new Map<string, LineOption>();
  const lines: LineOption[] = [];
  for (const v of slide.videos) {
    const existing = byQuality.get(v.quality);
    if (existing) {
      if (!existing.backup_urls) existing.backup_urls = [];
      if (existing.url !== v.url && !existing.backup_urls.includes(v.url)) {
        existing.backup_urls.push(v.url);
      }
      continue;
    }
    const line: LineOption = {
      id: `ig_${v.quality}`,
      provider_id: "ig_cdn",
      label: v.label,
      url: v.url,
      url_kind: "mp4",
      quality: v.quality,
      preference_weight: 100 - lines.length,
    };
    byQuality.set(v.quality, line);
    lines.push(line);
  }
  return lines;
}

function mapNormalizedComment(c: NormalizedComment, includeReplies = true): CommentItem {
  const atUsers = extractMentions(c.text);
  const item: CommentItem = {
    id: c.id,
    author: c.authorName || c.authorUsername || "Instagram 用户",
    avatar: c.authorAvatar || undefined,
    text: c.text,
    time_text: fmtRelativeTime(c.createdAtSec) || undefined,
    like_count: c.likeCount || undefined,
    liked: c.liked || undefined,
    reply_count: c.replyCount || undefined,
    author_id: c.authorUsername || c.authorPk || undefined,
    author_token: c.authorPk || c.authorUsername || undefined,
    at_users: atUsers.length ? atUsers : undefined,
  };
  if (includeReplies && c.previewReplies.length > 0) {
    item.replies = c.previewReplies.map((r) => ({
      ...mapNormalizedComment(r, false),
    }));
    item.reply_has_more = c.replyCount > c.previewReplies.length || undefined;
  }
  return item;
}

function mapRawRestComment(raw: any): CommentItem | null {
  if (!raw || typeof raw !== "object") return null;
  const id = trimStr(String(raw.pk ?? raw.id ?? ""));
  const text = trimStr(raw.text);
  if (!id && !text) return null;
  const u = raw.user || raw.from || raw.owner || {};
  const username = trimStr(u.username);
  const authorName = trimStr(u.full_name) || username || "Instagram 用户";
  const authorPk = trimStr(String(u.pk ?? u.id ?? ""));
  const avatar = trimStr(u.profile_pic_url || u.profile_picture);
  const atUsers = extractMentions(text);

  const item: CommentItem = {
    id: id || "c_" + Date.now(),
    author: authorName,
    avatar: avatar || undefined,
    text,
    time_text: fmtRelativeTime(toInt(raw.created_at_utc ?? raw.created_at ?? raw.created_time)) || undefined,
    like_count: toInt(raw.comment_like_count ?? raw.like_count) || undefined,
    liked: raw.has_liked_comment === true || undefined,
    reply_count: toInt(raw.child_comment_count) || undefined,
    author_id: username || authorPk || undefined,
    author_token: authorPk || username || undefined,
    at_users: atUsers.length ? atUsers : undefined,
  };

  if (Array.isArray(raw.preview_child_comments) && raw.preview_child_comments.length > 0) {
    const replies: CommentReplyItem[] = [];
    for (const child of raw.preview_child_comments) {
      const mapped = mapRawRestComment(child);
      if (mapped) replies.push({ ...mapped });
    }
    if (replies.length) {
      item.replies = replies;
      item.reply_cursor = trimStr(raw.next_max_child_cursor || raw.next_min_child_cursor) || undefined;
      item.reply_has_more =
        raw.has_more_tail_child_comments === true ||
        raw.has_more_head_child_comments === true ||
        (toInt(raw.child_comment_count) > replies.length) ||
        undefined;
    }
  }
  return item;
}

async function fetchRelayUserPosts(
  username: string,
  cursor: string,
): Promise<{ medias: NormalizedMedia[]; nextCursor: string; hasMore: boolean }> {
  const data = await igRelayQuery(
    "29449724954648667",
    "PolarisProfilePostsTabContentQuery_connection",
    {
      after: cursor || null,
      before: null,
      data: {
        count: 12,
        include_relationship_info: true,
        latest_besties_reel_media: true,
        latest_reel_media: true,
      },
      first: 12,
      include_multi_captions: false,
      last: null,
      pass_links_in_media_enabled: false,
      pass_product_tag_indicator_enabled: false,
      username,
      __relay_internal__pv__PolarisProductTagIndicatorEnabledrelayprovider: false,
      __relay_internal__pv__PolarisLinksInMediaEnabledrelayprovider: false,
      __relay_internal__pv__PolarisMultiCaptionCarouselEnabledrelayprovider: false,
      __relay_internal__pv__PolarisShortDramaEnabledrelayprovider: false,
      __relay_internal__pv__PolarisFeaturesViewCountEnabledrelayprovider: false,
      __relay_internal__pv__PolarisSEOIsCrawlerrelayprovider: false,
      __relay_internal__pv__PolarisThreadsStyleCommentsEnabledrelayprovider: false,
      __relay_internal__pv__PolarisReelsRecoDebugOverlayEnabledrelayprovider: false,
    },
  );
  const viewerUname = trimStr(data?.data?.xdt_viewer?.user?.username);
  if (viewerUname) {
    updateCachedNickname(viewerUname);
  }
  const medias = extractMediasFromPayload(data);
  const next = nextCursorOf(data);
  return { medias, nextCursor: next.cursor, hasMore: next.hasMore };
}

async function fetchPublicAccountMedias(username: string): Promise<{ medias: NormalizedMedia[]; nextCursor: string; hasMore: boolean }> {
  const tryRestWebProfile = async (): Promise<{ medias: NormalizedMedia[]; nextCursor: string; hasMore: boolean }> => {
    const data = await igRequestJSON("/api/v1/users/web_profile_info/", {
      query: { username },
    });
    const medias = extractMediasFromPayload(data);
    const pageInfo = data?.data?.user?.edge_owner_to_timeline_media?.page_info || {};
    const nextCursor = trimStr(pageInfo.end_cursor);
    const hasMore = pageInfo.has_next_page === true && Boolean(nextCursor);
    return { medias, nextCursor, hasMore };
  };

  if (hasSessionCookie()) {
    let relayErr: unknown = null;
    try {
      return await fetchRelayUserPosts(username, "");
    } catch (e) {
      if (e instanceof InsApiError && e.loginRequired) throw e;
      relayErr = e;
    }
    try {
      return await tryRestWebProfile();
    } catch (e) {
      throw relayErr || e;
    }
  }

  return tryRestWebProfile();
}

function mergeTopsearchPayloads(a: any, b: any): any {
  const users = [
    ...(Array.isArray(a?.users) ? a.users : []),
    ...(Array.isArray(b?.users) ? b.users : []),
  ];
  const hashtags = [
    ...(Array.isArray(a?.hashtags) ? a.hashtags : []),
    ...(Array.isArray(b?.hashtags) ? b.hashtags : []),
  ];
  const seeMoreList = [
    ...(Array.isArray(a?.see_more?.list) ? a.see_more.list : []),
    ...(Array.isArray(b?.see_more?.list) ? b.see_more.list : []),
  ];
  return {
    users,
    hashtags,
    see_more: { list: seeMoreList },
  };
}

async function fetchTopsearchRelay(kw: string): Promise<any> {
  let primary: any = null;
  let relayErr: unknown = null;
  try {
    const res = await igRelayQuery("40560838120170065", "PolarisAPITopsearchQuery", {
      data: {
        context: "blended",
        include_reel: "true",
        query: kw,
        rank_token: "",
        search_surface: "web_top_search",
      },
    });
    primary = res?.data?.xdt_api__v1__fbsearch__topsearch_connection || res?.data || res;
    if (extractTopsearchEntities(primary).users.length > 0) {
      return primary;
    }
  } catch (e) {
    if (e instanceof InsApiError && e.loginRequired) throw e;
    relayErr = e;
  }

  let secondary: any = null;
  try {
    const res = await igRelayQuery("27706427925724183", "PolarisSearchBoxRefetchableQuery", {
      data: {
        context: "blended",
        include_reel: "true",
        query: kw,
        rank_token: "",
        search_surface: "web_top_search",
      },
      hasQuery: true,
    });
    secondary =
      res?.data?.xdt_api__v1__fbsearch__topsearch_connection ||
      res?.data?.xdt_api__v1__web__search__topsearch ||
      res?.data ||
      res;
  } catch (e) {
    if (e instanceof InsApiError && e.loginRequired) throw e;
    if (!relayErr) relayErr = e;
  }

  if (primary || secondary) {
    return mergeTopsearchPayloads(primary, secondary);
  }
  throw relayErr;
}

async function fetchTopsearchRest(kw: string): Promise<any> {
  const data = await igRequestJSON("/api/v1/web/search/topsearch/", {
    query: { context: "blended", query: kw },
  });
  if (
    (Array.isArray(data?.users) && data.users.length > 0) ||
    (Array.isArray(data?.hashtags) && data.hashtags.length > 0) ||
    (Array.isArray(data?.see_more?.list) && data.see_more.list.length > 0)
  ) {
    return data;
  }
  return null;
}

async function fetchTopsearch(kw: string): Promise<any> {
  if (hasSessionCookie()) {
    let relayErr: unknown = null;
    try {
      return await fetchTopsearchRelay(kw);
    } catch (e) {
      if (e instanceof InsApiError && e.loginRequired) throw e;
      relayErr = e;
    }
    try {
      const rest = await fetchTopsearchRest(kw);
      if (rest) return rest;
    } catch (e) {
      if (e instanceof InsApiError && e.loginRequired) throw e;
      throw relayErr || e;
    }
    throw relayErr;
  }

  let restErr: unknown = null;
  try {
    const rest = await fetchTopsearchRest(kw);
    if (rest) return rest;
  } catch (e) {
    if (e instanceof InsApiError && e.loginRequired) throw e;
    restErr = e;
  }

  try {
    return await fetchTopsearchRelay(kw);
  } catch (e) {
    throw restErr || e;
  }
}

function extractTopsearchEntities(data: any): {
  users: Array<{ username: string; fullName: string; pk: string }>;
  hashtags: Array<{ name: string; subtitle: string }>;
} {
  const users: Array<{ username: string; fullName: string; pk: string }> = [];
  const hashtags: Array<{ name: string; subtitle: string }> = [];
  const seenUsers = new Set<string>();
  const seenTags = new Set<string>();

  const pushUser = (raw: any) => {
    const u = raw?.user && typeof raw.user === "object" ? raw.user : raw;
    const username = trimStr(u?.username);
    if (!username) return;
    const key = username.toLowerCase();
    if (seenUsers.has(key)) return;
    seenUsers.add(key);
    users.push({
      username,
      fullName: trimStr(u?.full_name),
      pk: trimStr(String(u?.pk ?? u?.id ?? "")),
    });
  };

  const pushTag = (raw: any) => {
    const h = raw?.hashtag && typeof raw.hashtag === "object" ? raw.hashtag : raw;
    const name = trimStr(h?.name);
    if (!name) return;
    const key = name.toLowerCase();
    if (seenTags.has(key)) return;
    seenTags.add(key);
    hashtags.push({
      name,
      subtitle: trimStr(h?.search_result_subtitle),
    });
  };

  if (Array.isArray(data?.users)) {
    for (const item of data.users) pushUser(item);
  }
  if (Array.isArray(data?.hashtags)) {
    for (const item of data.hashtags) pushTag(item);
  }
  if (Array.isArray(data?.see_more?.list)) {
    for (const item of data.see_more.list) {
      if (item?.user || item?.username) pushUser(item);
      if (item?.hashtag) pushTag(item);
    }
  }

  return { users, hashtags };
}

async function resolveUserPkByUsername(username: string): Promise<string> {
  const clean = trimStr(username).replace(/^@/, "");
  if (!clean) return "";
  if (isDigits(clean)) return clean;

  const cacheKey = "ins_pk_of:" + clean.toLowerCase();
  const cached = kvGet(cacheKey);
  if (cached && isDigits(cached)) return cached;

  let firstCandidatePk = "";
  try {
    const top = await fetchTopsearch(clean);
    const { users } = extractTopsearchEntities(top);
    const exact = users.find((u) => u.username.toLowerCase() === clean.toLowerCase() && isDigits(u.pk));
    if (exact) {
      kvSet(cacheKey, exact.pk);
      return exact.pk;
    }
    const first = users.find((u) => isDigits(u.pk));
    if (first) firstCandidatePk = first.pk;
  } catch {
  }

  try {
    const boot = await igBootstrapPage(`/${encodeURIComponent(clean)}/`);
    const m = /"profile_id":"(\d+)"|"page_id":"profilePage_(\d+)"|"target_id":"(\d+)"/.exec(boot.html);
    const hit = m?.[1] || m?.[2] || m?.[3] || "";
    if (hit && isDigits(hit)) {
      kvSet(cacheKey, hit);
      return hit;
    }
  } catch {
  }

  return firstCandidatePk;
}

const CURATED_ACCOUNTS_PER_PAGE = 3;

async function fetchCuratedCategoryMedias(
  category: string,
  page: number,
  videoOnly = false,
  isRefresh = false,
): Promise<{ medias: NormalizedMedia[]; hasMore: boolean }> {
  const handles = CURATED_ACCOUNTS[category] || CURATED_ACCOUNTS.recommend;
  const step = Math.min(handles.length, CURATED_ACCOUNTS_PER_PAGE);
  if (step <= 0) {
    return { medias: [], hasMore: false };
  }
  const startIdx = (page - 1) * step;
  if (startIdx < 0 || startIdx >= handles.length) {
    return { medias: [], hasMore: false };
  }

  const rotKey = `ins_cat_rot:${category}`;
  let rot = toInt(kvGet(rotKey));
  if (page === 1 && isRefresh && handles.length > 0) {
    rot = (rot + step) % handles.length;
    kvSet(rotKey, String(rot));
  }

  let lastErr: unknown = null;
  const collected: NormalizedMedia[] = [];
  const seen = new Set<string>();

  const endIdx = Math.min(handles.length, startIdx + step);
  const slice: string[] = [];
  for (let i = startIdx; i < endIdx; i++) {
    slice.push(handles[(i + rot) % handles.length]);
  }
  const results = await Promise.all(
    slice.map(async (handle) => {
      try {
        return { ok: true as const, res: await fetchPublicAccountMedias(handle) };
      } catch (e) {
        return { ok: false as const, err: e };
      }
    }),
  );

  const buckets: NormalizedMedia[][] = [];
  for (const r of results) {
    if (!r.ok) {
      lastErr = r.err;
      continue;
    }
    const list = videoOnly ? r.res.medias.filter((m) => m.hasVideo) : r.res.medias;
    if (list.length > 0) buckets.push(list);
  }

  let maxLen = 0;
  for (const b of buckets) {
    if (b.length > maxLen) maxLen = b.length;
  }
  for (let i = 0; i < maxLen; i++) {
    for (const b of buckets) {
      const m = b[i];
      if (!m || seen.has(m.canonicalId)) continue;
      seen.add(m.canonicalId);
      collected.push(m);
    }
  }

  if (!collected.length && lastErr) {
    if (lastErr instanceof InsApiError && (lastErr.loginRequired || lastErr.rateLimited)) {
      throw new Error("ins: Instagram 访客接口受限，请导入浏览器 Cookie 登录后继续浏览");
    }
    throw lastErr;
  }

  return {
    medias: collected,
    hasMore: endIdx < handles.length,
  };
}

function nonZeroCursor(v: unknown): string {
  if (v === null || v === undefined || v === 0) return "";
  const s = typeof v === "number" ? String(v) : trimStr(v);
  if (!s || s === "0") return "";
  return s;
}

function nextCursorOf(data: any): { cursor: string; hasMore: boolean } {
  const relayPageInfos = [
    data?.page_info,
    data?.xdt_api__v1__feed__timeline__connection?.page_info,
    data?.data?.xdt_api__v1__feed__timeline__connection?.page_info,
    data?.xdt_api__v1__clips__home__connection_v2?.page_info,
    data?.data?.xdt_api__v1__clips__home__connection_v2?.page_info,
    data?.xdt_api__v1__feed__user_timeline_graphql_connection?.page_info,
    data?.data?.xdt_api__v1__feed__user_timeline_graphql_connection?.page_info,
    data?.xdt_api__v1__explore__grid_connection?.page_info,
    data?.data?.xdt_api__v1__explore__grid_connection?.page_info,
    data?.xdt_api__v1__discover__web__explore_grid__connection?.page_info,
    data?.data?.xdt_api__v1__discover__web__explore_grid__connection?.page_info,
    data?.data?.user?.edge_owner_to_timeline_media?.page_info,
  ];
  for (const pi of relayPageInfos) {
    if (!pi || typeof pi !== "object") continue;
    const endCursor = trimStr(pi.end_cursor);
    if (pi.has_next_page === true && endCursor) {
      return { cursor: endCursor, hasMore: true };
    }
    if (pi.has_next_page === false) {
      return { cursor: "", hasMore: false };
    }
  }

  const paging = data?.paging_info || data?.media_grid || {};
  const cursor =
    nonZeroCursor(data?.next_max_id) ||
    nonZeroCursor(data?.max_id) ||
    nonZeroCursor(paging?.max_id) ||
    nonZeroCursor(paging?.next_max_id);
  const moreFlag =
    data?.more_available === true ||
    paging?.more_available === true ||
    paging?.has_more === true ||
    data?.has_more === true;
  return { cursor, hasMore: Boolean(cursor) && moreFlag };
}

const SSR_HOME_CONN_TTL_MS = 90_000;
const HOME_EMPTY_TTL_MS = 30 * 60 * 1000;
const DEAD_ENDPOINT_TTL_MS = 30 * 60 * 1000;
const MAX_EXPLORE_SSR_PAGES = 15;

function isEndpointDead(name: string): boolean {
  const at = toNum(kvGet("ins_dead_ep:" + name));
  return at > 0 && Date.now() - at < DEAD_ENDPOINT_TTL_MS;
}

function markEndpointDeadIfHtmlOrMissing(name: string, err: unknown): void {
  if (
    err instanceof InsApiError &&
    !err.loginRequired &&
    !err.rateLimited &&
    !err.challengeRequired &&
    (err.status === 200 || err.status === 404 || err.status === 410)
  ) {
    kvSet("ins_dead_ep:" + name, String(Date.now()));
  }
}

function isHomeTimelineKnownEmpty(): boolean {
  const kvAt = toNum(kvGet(K_HOME_EMPTY_AT));
  if (kvGet(K_HOME_EMPTY) === "1" && kvAt > 0 && Date.now() - kvAt < HOME_EMPTY_TTL_MS) {
    return true;
  }
  const meta = readPersistedMeta();
  if (
    meta?.homeEmpty &&
    meta.homeEmptyVer === HOME_EMPTY_META_VER &&
    Date.now() - toNum(meta.homeEmptyAt) < HOME_EMPTY_TTL_MS
  ) {
    kvSet(K_HOME_EMPTY, "1");
    kvSet(K_HOME_EMPTY_AT, String(toNum(meta.homeEmptyAt)));
    return true;
  }
  return false;
}

function readSeenIdSet(key: string): Set<string> {
  const out = new Set<string>();
  const raw = kvGet(key);
  if (!raw) return out;
  try {
    const parsed = JSON.parse(raw);
    if (Array.isArray(parsed)) {
      for (const id of parsed) {
        if (typeof id === "string" && id) out.add(id);
      }
    }
  } catch {
  }
  return out;
}

function writeSeenIdSet(key: string, ids: Set<string>): void {
  const list = Array.from(ids);
  const trimmed = list.length > 300 ? list.slice(list.length - 300) : list;
  kvSet(key, JSON.stringify(trimmed));
}

async function fetchExploreSSRPage(): Promise<{
  medias: NormalizedMedia[];
  nextCursor: string;
  hasMore: boolean;
}> {
  const res = await igFetchExploreHTML();
  if (res.explicitLoggedOut) {
    throw new InsApiError("ins: 请先登录 Instagram", 401, { loginRequired: true });
  }
  if (!res.html) {
    return { medias: [], nextCursor: "", hasMore: false };
  }
  const payload = extractPreloadedExplorePayload(res.html);
  if (!payload) {
    return { medias: [], nextCursor: "", hasMore: false };
  }
  const medias = extractMediasFromPayload(payload);
  return {
    medias,
    nextCursor: medias.length > 0 ? "ssr" : "",
    hasMore: medias.length > 0,
  };
}

async function fetchTopicalExploreCursorPage(
  cursorSpec: string,
  nonPersonalized: boolean,
): Promise<{ medias: NormalizedMedia[]; nextCursor: string; hasMore: boolean }> {
  const sep = cursorSpec.indexOf("|");
  const maxId = sep >= 0 ? cursorSpec.slice(0, sep) : cursorSpec;
  const pagingToken = sep >= 0 ? cursorSpec.slice(sep + 1) : "";

  const data = await igRequestJSON("/api/v1/discover/topical_explore/", {
    query: {
      is_nonpersonalized_explore: nonPersonalized ? "true" : undefined,
      is_prefetch: "false",
      omit_cover_media: "false",
      module: "explore_popular",
      use_sectional_payload: "true",
      include_fixed_destinations: "true",
      max_id: maxId || undefined,
      session_paging_token: pagingToken || undefined,
    },
  });

  const more =
    data?.more_available === true ||
    data?.paging_info?.more_available === true ||
    data?.has_more === true;

  const rawCandidates = [
    data?.next_max_id,
    data?.paging_info?.next_max_id,
    data?.paging_info?.max_id,
    data?.max_id,
  ];
  let s = "";
  for (const cand of rawCandidates) {
    const nz = nonZeroCursor(cand);
    if (nz) {
      s = nz;
      break;
    }
  }
  if (!s) {
    for (const cand of rawCandidates) {
      if (cand !== null && cand !== undefined) {
        const t = typeof cand === "number" ? String(cand) : trimStr(cand);
        if (t) {
          s = t;
          break;
        }
      }
    }
  }

  let nextMax = "";
  if (more) {
    if (s === "0" && maxId === "") {
      nextMax = "1";
    } else if (s && isDigits(s) && s === maxId) {
      nextMax = String(parseInt(s, 10) + 1);
    } else {
      nextMax = s;
    }
  }

  const tok = trimStr(data?.session_paging_token ?? data?.paging_info?.session_paging_token);
  const nextCursor = nextMax ? (tok ? `${nextMax}|${tok}` : nextMax) : "";
  return {
    medias: extractMediasFromPayload(data),
    nextCursor,
    hasMore: Boolean(nextCursor) && more,
  };
}

async function loadTimelineMedias(
  cursorKey: (p: number) => string,
  page: number,
  variant: "home" | "following" = "home",
  isRefresh = false,
): Promise<{ medias: NormalizedMedia[]; hasMore: boolean }> {
  const cursor = page > 1 ? kvGet(cursorKey(page)) : "";
  if (page > 1 && !cursor) return { medias: [], hasMore: false };

  const refreshCursorKey = cursorKey(0) + ":refresh";
  const paginationSourceKey = cursorKey(0) + ":pgsrc";
  const savePaginationSource = (payload: any) => {
    const src = trimStr(
      payload?.pagination_source ??
      payload?.xdt_api__v1__feed__timeline__connection?.pagination_source ??
      payload?.data?.xdt_api__v1__feed__timeline__connection?.pagination_source,
    );
    if (src) kvSet(paginationSourceKey, src);
  };
  // 刷新接着翻到最远的那一页往后取（#1295）：刷新游标以前只记第一页的下一页，
  // 往下翻过再刷新，拿到的正是翻过的第二页，每次刷新十二条里重复十条。
  const saveLaterCursor = (next: { cursor: string; hasMore: boolean }) => {
    if (!next.cursor) return;
    kvSet(cursorKey(page + 1), next.cursor);
    if (next.hasMore) kvSet(refreshCursorKey, next.cursor);
  };
  const savePage1Cursors = (next: { cursor: string; hasMore: boolean }, hasMedias: boolean) => {
    if (next.cursor) kvSet(cursorKey(2), next.cursor);
    if (hasMedias && next.hasMore && next.cursor) {
      kvSet(refreshCursorKey, next.cursor);
    } else {
      kvSet(refreshCursorKey, null);
    }
  };

  const timelineVars = (afterCursor: string | null) => {
    const dataObj: Record<string, string> = {
      device_id: getCookie("ig_did") || "",
      is_async_ads_double_request: "0",
      is_async_ads_in_headload_enabled: "0",
      is_async_ads_rti: "0",
      rti_delivery_backend: "0",
    };
    if (afterCursor) {
      const pgSrc = kvGet(paginationSourceKey);
      if (pgSrc) dataObj.pagination_source = pgSrc;
    } else if (variant === "following") {
      // 不带 pagination_source 时 Instagram 不理 variant，已关注的第一页回的是
      // 推荐流：没关注任何人的账号也看到十条陌生人的帖子，网页却是空的。
      dataObj.pagination_source = "following";
    }
    return {
      after: afterCursor,
      before: null,
      first: 12,
      last: null,
      variant,
      data: dataObj,
      __relay_internal__pv__PolarisShortDramaEnabledrelayprovider: false,
      __relay_internal__pv__PolarisProductTagIndicatorEnabledrelayprovider: false,
      __relay_internal__pv__PolarisLinksInMediaEnabledrelayprovider: false,
      __relay_internal__pv__PolarisMultiCaptionCarouselEnabledrelayprovider: false,
      __relay_internal__pv__PolarisFeaturesViewCountEnabledrelayprovider: false,
      __relay_internal__pv__PolarisThreadsStyleCommentsEnabledrelayprovider: false,
      __relay_internal__pv__PolarisReelsRecoDebugOverlayEnabledrelayprovider: false,
      __relay_internal__pv__PolarisLegalReportEnabledrelayprovider: false,
      __relay_internal__pv__PolarisAdDebugToolEnabledrelayprovider: false,
      __relay_internal__pv__PolarisSuggestedUserFeedUnitCardsEnabledrelayprovider: false,
    };
  };

  if (isRefresh) {
    kvSet(K_SSR_HOME_CONN, null);
    kvSet(K_SSR_HOME_AT, null);
  }

  if (page === 1 && isRefresh) {
    const savedRefresh = kvGet(refreshCursorKey);
    if (savedRefresh) {
      try {
        const data = await igRelayQuery(
          "41037008622611514",
          "PolarisFeedRootPaginationCachedQuery_subscribe",
          timelineVars(savedRefresh),
        );
        savePaginationSource(data);
        const medias = extractMediasFromPayload(data);
        const next = nextCursorOf(data);
        if (medias.length > 0) {
          savePage1Cursors(next, true);
          return { medias, hasMore: next.hasMore };
        }
      } catch (e) {
        if (e instanceof InsApiError && e.loginRequired) throw e;
      }
      kvSet(refreshCursorKey, null);
    }
  }

  if (page === 1 && variant === "home" && !isRefresh) {
    const ssrRaw = kvGet(K_SSR_HOME_CONN);
    const ssrAt = toNum(kvGet(K_SSR_HOME_AT));
    if (ssrRaw && ssrAt > 0 && Date.now() - ssrAt < SSR_HOME_CONN_TTL_MS) {
      try {
        const conn = JSON.parse(ssrRaw);
        if (conn && typeof conn === "object") {
          savePaginationSource(conn);
          const medias = extractMediasFromPayload(conn);
          const next = nextCursorOf(conn);
          if (medias.length > 0) {
            savePage1Cursors(next, true);
            return { medias, hasMore: next.hasMore };
          }
          if (next.cursor) kvSet(cursorKey(2), next.cursor);
          if (Array.isArray(conn.edges) && conn.edges.length === 0) {
            return { medias: [], hasMore: false };
          }
        }
      } catch {
      }
    }
  }

  let lastErr: unknown = null;
  let sawCleanEmpty = false;

  try {
    const docId = cursor ? "41037008622611514" : "30166795733008947";
    const friendly = cursor
      ? "PolarisFeedRootPaginationCachedQuery_subscribe"
      : "PolarisFeedTimelineRootV2Query";
    const data = await igRelayQuery(docId, friendly, timelineVars(cursor || null));
    savePaginationSource(data);
    const medias = extractMediasFromPayload(data);
    const next = nextCursorOf(data);
    if (page === 1) {
      savePage1Cursors(next, medias.length > 0);
    } else {
      saveLaterCursor(next);
    }
    if (medias.length > 0) {
      if (variant === "home" && page === 1) {
        kvSet(K_HOME_EMPTY, null);
        kvSet(K_HOME_EMPTY_AT, null);
        writePersistedMeta({ homeEmpty: false, homeEmptyAt: 0, homeEmptyVer: HOME_EMPTY_META_VER });
      }
      return { medias, hasMore: next.hasMore };
    }
    const conn = data?.data?.xdt_api__v1__feed__timeline__connection;
    const isConfirmedEmptyConn =
      conn &&
      typeof conn === "object" &&
      Array.isArray(conn.edges) &&
      conn.edges.length === 0 &&
      conn.page_info?.has_next_page !== true;
    if (isConfirmedEmptyConn) {
      if (variant === "home" && page === 1) {
        const now = Date.now();
        kvSet(K_HOME_EMPTY, "1");
        kvSet(K_HOME_EMPTY_AT, String(now));
        writePersistedMeta({ homeEmpty: true, homeEmptyAt: now, homeEmptyVer: HOME_EMPTY_META_VER });
      }
      return { medias: [], hasMore: false };
    }
  } catch (e) {
    if (e instanceof InsApiError && e.loginRequired) throw e;
    lastErr = e;
  }

  if (page === 1) {
    try {
      const boot = await igBootstrapPage(variant === "following" ? "/?variant=following" : "/");
      if (boot.explicitLoggedOut) {
        throw new InsApiError("ins: 请先登录 Instagram", 401, { loginRequired: true });
      }
      const conn = extractNamedSSRData(boot.html, "xdt_api__v1__feed__timeline__connection");
      if (conn) {
        savePaginationSource(conn);
        const medias = extractMediasFromPayload(conn);
        const next = nextCursorOf(conn);
        if (medias.length > 0) {
          savePage1Cursors(next, true);
          return { medias, hasMore: next.hasMore };
        }
        if (next.cursor) kvSet(cursorKey(2), next.cursor);
        sawCleanEmpty = true;
      }
    } catch (e) {
      if (e instanceof InsApiError && e.loginRequired) throw e;
      lastErr = e;
    }
  }

  if (sawCleanEmpty) {
    return { medias: [], hasMore: false };
  }

  if (isEndpointDead("feed_timeline_rest")) {
    if (lastErr) throw lastErr;
    return { medias: [], hasMore: false };
  }

  try {
    const form: Record<string, string> = {
      is_async_ads_rti: "0",
      is_async_ads_double_request: "0",
      rti_delivery_backend: "0",
      is_async_ads_in_headload_enabled: "0",
    };
    if (cursor) form.max_id = cursor;
    const data = await igRequestJSON("/api/v1/feed/timeline/", { method: "POST", form });
    const medias = extractMediasFromPayload(data);
    const next = nextCursorOf(data);
    if (page === 1) {
      savePage1Cursors(next, medias.length > 0);
    } else {
      saveLaterCursor(next);
    }
    if (medias.length > 0) {
      return { medias, hasMore: next.hasMore };
    }
    if (Array.isArray(data?.feed_items)) {
      return { medias: [], hasMore: false };
    }
    return { medias: [], hasMore: false };
  } catch (e) {
    if (e instanceof InsApiError && e.loginRequired) throw e;
    markEndpointDeadIfHtmlOrMissing("feed_timeline_rest", e);
    throw lastErr || e;
  }
}

async function fetchWebExploreGridPage(
  cursor: string,
): Promise<{ medias: NormalizedMedia[]; nextCursor: string; hasMore: boolean }> {
  const data = await igRequestJSON("/api/v1/discover/web/explore_grid/", {
    query: {
      is_prefetch: "false",
      omit_cover_media: "false",
      module: "explore_popular",
      use_sectional_payload: "true",
      cluster_id: "explore_all:0",
      include_fixed_destinations: "true",
      max_id: cursor || undefined,
    },
  });
  const medias = extractMediasFromPayload(data);
  const next = nextCursorOf(data);
  return { medias, nextCursor: next.cursor, hasMore: next.hasMore };
}

async function loadHomeForYouFallback(
  page: number,
  isRefresh = false,
): Promise<{ medias: NormalizedMedia[]; hasMore: boolean }> {
  const cursorKey = (p: number) => `ins_home_fy_cursor:${p}`;
  const refreshKey = "ins_home_fy_refresh_cursor";
  const sourceKey = "ins_home_fy_source";
  const ssrSeenKey = "ins_home_ssr_seen";

  const encodeCursor = (kind: "topical" | "grid" | "ssr", raw: string): string | null =>
    raw ? `${kind}:${raw}` : null;
  const decodeCursor = (raw: string): { kind: "topical" | "grid" | "ssr"; value: string } => {
    if (raw.startsWith("ssr:")) return { kind: "ssr", value: raw.slice(4) };
    if (raw.startsWith("grid:")) return { kind: "grid", value: raw.slice(5) };
    if (raw.startsWith("topical:")) return { kind: "topical", value: raw.slice(8) };
    return { kind: "topical", value: raw };
  };
  const finishExplorePage1 = (
    kind: "topical" | "grid" | "ssr",
    res: { medias: NormalizedMedia[]; nextCursor: string; hasMore: boolean },
  ): { medias: NormalizedMedia[]; hasMore: boolean } => {
    const enc = encodeCursor(kind, res.nextCursor);
    kvSet(sourceKey, "explore");
    kvSet(cursorKey(2), enc);
    kvSet(refreshKey, kind !== "ssr" && res.hasMore && enc ? enc : null);
    if (kind === "ssr") {
      writeSeenIdSet(ssrSeenKey, new Set(res.medias.map((m) => m.canonicalId)));
    }
    kvSet(K_HOME_FORYOU_IDS, JSON.stringify(res.medias.map((m) => m.canonicalId)));
    return { medias: res.medias, hasMore: res.hasMore };
  };

  if (hasSessionCookie()) {
    if (page === 1) {
      const savedRefresh = isRefresh ? kvGet(refreshKey) : "";
      if (savedRefresh) {
        const dec = decodeCursor(savedRefresh);
        if (
          (dec.kind === "topical" && !isEndpointDead("topical_explore")) ||
          (dec.kind === "grid" && !isEndpointDead("explore_grid"))
        ) {
          try {
            const res =
              dec.kind === "grid"
                ? await fetchWebExploreGridPage(dec.value)
                : await fetchTopicalExploreCursorPage(dec.value, false);
            if (res.medias.length > 0) {
              return finishExplorePage1(dec.kind, res);
            }
          } catch (e) {
            markEndpointDeadIfHtmlOrMissing(
              dec.kind === "grid" ? "explore_grid" : "topical_explore",
              e,
            );
          }
        }
        kvSet(refreshKey, null);
      }

      try {
        const ssrRes = await fetchExploreSSRPage();
        if (ssrRes.medias.length > 0) {
          return finishExplorePage1("ssr", ssrRes);
        }
      } catch (e) {
        if (e instanceof InsApiError && e.loginRequired) throw e;
      }

      if (!isEndpointDead("topical_explore")) {
        try {
          const res = await fetchTopicalExploreCursorPage("", false);
          if (res.medias.length > 0) {
            return finishExplorePage1("topical", res);
          }
        } catch (e) {
          markEndpointDeadIfHtmlOrMissing("topical_explore", e);
        }
      }

      if (!isEndpointDead("explore_grid")) {
        try {
          const res = await fetchWebExploreGridPage("");
          if (res.medias.length > 0) {
            return finishExplorePage1("grid", res);
          }
        } catch (e) {
          markEndpointDeadIfHtmlOrMissing("explore_grid", e);
        }
      }
    } else if (kvGet(sourceKey) !== "curated") {
      const rawCursor = kvGet(cursorKey(page));
      if (!rawCursor) {
        return { medias: [], hasMore: false };
      }
      const dec = decodeCursor(rawCursor);
      if (dec.kind === "ssr") {
        if (page > MAX_EXPLORE_SSR_PAGES) {
          return { medias: [], hasMore: false };
        }
        try {
          const res = await fetchExploreSSRPage();
          const seen = readSeenIdSet(ssrSeenKey);
          const fresh = res.medias.filter((m) => !seen.has(m.canonicalId));
          for (const m of fresh) seen.add(m.canonicalId);
          writeSeenIdSet(ssrSeenKey, seen);
          const hasMore = fresh.length > 0 && page < MAX_EXPLORE_SSR_PAGES;
          kvSet(cursorKey(page + 1), hasMore ? encodeCursor("ssr", "ssr") : null);
          return { medias: fresh, hasMore };
        } catch {
          return { medias: [], hasMore: false };
        }
      }
      try {
        const res =
          dec.kind === "grid"
            ? await fetchWebExploreGridPage(dec.value)
            : await fetchTopicalExploreCursorPage(dec.value, false);
        const enc = encodeCursor(dec.kind, res.nextCursor);
        kvSet(cursorKey(page + 1), enc);
        if (res.hasMore && enc) kvSet(refreshKey, enc); // 刷新接着最远的一页（#1295）
        return { medias: res.medias, hasMore: res.hasMore };
      } catch (e) {
        markEndpointDeadIfHtmlOrMissing(
          dec.kind === "grid" ? "explore_grid" : "topical_explore",
          e,
        );
        return { medias: [], hasMore: false };
      }
    }
  }

  if (page === 1) {
    kvSet(sourceKey, "curated");
  }
  const curated = await fetchCuratedCategoryMedias("recommend", page, false, isRefresh);
  if (page === 1 && curated.medias.length > 0) {
    kvSet(K_HOME_FORYOU_IDS, JSON.stringify(curated.medias.map((m) => m.canonicalId)));
  }
  return curated;
}

async function loadReelsMedias(
  page: number,
  isRefresh = false,
): Promise<{ medias: NormalizedMedia[]; hasMore: boolean }> {
  const cursorKey = (p: number) => `ins_reels_cursor:${p}`;
  const refreshKey = "ins_reels_refresh_cursor";
  const cursor = page > 1 ? kvGet(cursorKey(page)) : "";

  const clipsVars = (afterCursor: string | null) => ({
    after: afterCursor,
    before: null,
    data: { container_module: "clips_tab_desktop_page" },
    first: 10,
    last: null,
    __relay_internal__pv__PolarisReelsRecoDebugOverlayEnabledrelayprovider: false,
    __relay_internal__pv__PolarisShortDramaEnabledrelayprovider: false,
    __relay_internal__pv__PolarisLinksInMediaEnabledrelayprovider: false,
    __relay_internal__pv__PolarisProductTagIndicatorEnabledrelayprovider: false,
    __relay_internal__pv__PolarisThreadsStyleCommentsEnabledrelayprovider: false,
  });

  if (hasSessionCookie()) {
    if (page === 1 && isRefresh) {
      const savedRefresh = kvGet(refreshKey);
      if (savedRefresh) {
        try {
          const data = await igRelayQuery(
            "28847797918230734",
            "PolarisClipsTabRootPaginationQuery",
            clipsVars(savedRefresh),
          );
          const medias = extractMediasFromPayload(data).filter((m) => m.hasVideo);
          const next = nextCursorOf(data);
          if (medias.length > 0) {
            kvSet(cursorKey(2), next.cursor || null);
            kvSet(refreshKey, next.hasMore && next.cursor ? next.cursor : null);
            return { medias, hasMore: next.hasMore };
          }
        } catch {
        }
        kvSet(refreshKey, null);
      }
    }

    if (page === 1 || cursor) {
      try {
        const data = await igRelayQuery(
          page > 1 ? "28847797918230734" : "30141411642117599",
          page > 1 ? "PolarisClipsTabRootPaginationQuery" : "PolarisClipsHomeRootQuery",
          clipsVars(cursor || null),
        );
        const medias = extractMediasFromPayload(data).filter((m) => m.hasVideo);
        const next = nextCursorOf(data);
        if (page === 1) {
          if (medias.length > 0) {
            kvSet(cursorKey(2), next.cursor || null);
            kvSet(refreshKey, next.hasMore && next.cursor ? next.cursor : null);
          }
        } else if (next.cursor) {
          kvSet(cursorKey(page + 1), next.cursor);
          if (next.hasMore) kvSet(refreshKey, next.cursor); // 刷新接着最远的一页（#1295）
        }
        if (medias.length > 0 || page > 1) {
          return { medias, hasMore: next.hasMore };
        }
      } catch {
      }

      try {
        const form: Record<string, string | number | boolean> = {
          target_user_id: "",
          page_size: 12,
          include_feed_video: "true",
        };
        if (cursor) form.max_id = cursor;
        const data = await igRequestJSON("/api/v1/clips/home/", { method: "POST", form });
        const medias = extractMediasFromPayload(data).filter((m) => m.hasVideo);
        const next = nextCursorOf(data);
        if (next.cursor) kvSet(cursorKey(page + 1), next.cursor);
        if (medias.length > 0) {
          return { medias, hasMore: next.hasMore };
        }
      } catch {
      }
    }

    if (page === 1) {
      try {
        const boot = await igBootstrapPage("/reels/");
        const conn = extractNamedSSRData(boot.html, "xdt_api__v1__clips__home__connection_v2");
        if (conn) {
          const medias = extractMediasFromPayload(conn).filter((m) => m.hasVideo);
          const next = nextCursorOf(conn);
          if (medias.length > 0) {
            kvSet(cursorKey(2), next.cursor || null);
            kvSet(refreshKey, next.hasMore && next.cursor ? next.cursor : null);
            return { medias, hasMore: next.hasMore };
          }
        }
      } catch {
      }
    }

    try {
      const timeline = await loadTimelineMedias((p) => `ins_reels_tl_cursor:${p}`, 1, "home", isRefresh);
      const medias = timeline.medias.filter((m) => m.hasVideo);
      if (medias.length > 0) {
        return { medias, hasMore: false };
      }
    } catch {
    }
  }

  return fetchCuratedCategoryMedias("reels", page, true, isRefresh);
}

async function loadExploreMedias(
  category: string,
  page: number,
  isRefresh = false,
): Promise<{ medias: NormalizedMedia[]; hasMore: boolean }> {
  const cat = category || "recommend";

  if (cat === "following") {
    if (!hasSessionCookie()) {
      throw new Error("ins: 请先导入 Instagram Cookie 登录以查看关注动态");
    }
    return loadTimelineMedias((p) => `ins_following_cursor:${p}`, page, "following", isRefresh);
  }

  if (hasSessionCookie()) {
    const cursorKey = (p: number) => `ins_explore_cursor:${cat}:${p}`;
    const refreshKey = "ins_explore_rec_refresh_cursor";
    const cursor = page > 1 ? kvGet(cursorKey(page)) : "";

    if (cat === "recommend") {
      const ssrSeenKey = "ins_explore_ssr_seen";
      const homeIds = new Set<string>();
      const rawHomeIds = kvGet(K_HOME_FORYOU_IDS);
      if (rawHomeIds) {
        try {
          const parsed = JSON.parse(rawHomeIds);
          if (Array.isArray(parsed)) {
            for (const id of parsed) {
              if (typeof id === "string" && id) homeIds.add(id);
            }
          }
        } catch {
        }
      }

      const excludeHomeOverlap = (medias: NormalizedMedia[]): NormalizedMedia[] => {
        if (homeIds.size === 0) return medias;
        const filtered = medias.filter((m) => !homeIds.has(m.canonicalId));
        return filtered.length >= 4 ? filtered : medias;
      };

      const finishExploreSSRPage1 = (res: { medias: NormalizedMedia[]; hasMore: boolean }) => {
        const filtered = excludeHomeOverlap(res.medias);
        writeSeenIdSet(ssrSeenKey, new Set(filtered.map((m) => m.canonicalId)));
        kvSet(cursorKey(2), filtered.length > 0 ? "ssr" : null);
        kvSet(refreshKey, null);
        return { medias: filtered, hasMore: filtered.length > 0 };
      };

      if (page === 1) {
        const nonPers = homeIds.size > 0;
        const savedRefresh = isRefresh ? kvGet(refreshKey) : "";
        if (savedRefresh && !isEndpointDead("topical_explore")) {
          try {
            const res = await fetchTopicalExploreCursorPage(savedRefresh, nonPers);
            if (res.medias.length > 0) {
              kvSet(cursorKey(2), res.nextCursor || null);
              kvSet(refreshKey, res.hasMore && res.nextCursor ? res.nextCursor : null);
              return { medias: excludeHomeOverlap(res.medias), hasMore: res.hasMore };
            }
          } catch (e) {
            markEndpointDeadIfHtmlOrMissing("topical_explore", e);
          }
          kvSet(refreshKey, null);
        }

        try {
          const ssrRes = await fetchExploreSSRPage();
          if (ssrRes.medias.length > 0) {
            return finishExploreSSRPage1(ssrRes);
          }
        } catch (e) {
          if (e instanceof InsApiError && e.loginRequired) throw e;
        }

        if (!isEndpointDead("topical_explore")) {
          if (homeIds.size > 0) {
            try {
              const res = await fetchTopicalExploreCursorPage("1", true);
              if (res.medias.length > 0) {
                kvSet(cursorKey(2), res.nextCursor || null);
                kvSet(refreshKey, res.hasMore && res.nextCursor ? res.nextCursor : null);
                return { medias: excludeHomeOverlap(res.medias), hasMore: res.hasMore };
              }
            } catch (e) {
              markEndpointDeadIfHtmlOrMissing("topical_explore", e);
            }
          }
          if (!isEndpointDead("topical_explore")) {
            try {
              const res = await fetchTopicalExploreCursorPage("", false);
              if (res.medias.length > 0) {
                kvSet(cursorKey(2), res.nextCursor || null);
                kvSet(refreshKey, res.hasMore && res.nextCursor ? res.nextCursor : null);
                return { medias: excludeHomeOverlap(res.medias), hasMore: res.hasMore };
              }
            } catch (e) {
              markEndpointDeadIfHtmlOrMissing("topical_explore", e);
            }
          }
        }
      } else if (cursor === "ssr") {
        if (page > MAX_EXPLORE_SSR_PAGES) {
          return { medias: [], hasMore: false };
        }
        try {
          const res = await fetchExploreSSRPage();
          const seen = readSeenIdSet(ssrSeenKey);
          const fresh = excludeHomeOverlap(res.medias).filter((m) => !seen.has(m.canonicalId));
          for (const m of fresh) seen.add(m.canonicalId);
          writeSeenIdSet(ssrSeenKey, seen);
          const hasMore = fresh.length > 0 && page < MAX_EXPLORE_SSR_PAGES;
          kvSet(cursorKey(page + 1), hasMore ? "ssr" : null);
          return { medias: fresh, hasMore };
        } catch {
          return { medias: [], hasMore: false };
        }
      } else if (cursor && !isEndpointDead("topical_explore")) {
        try {
          const res = await fetchTopicalExploreCursorPage(cursor, homeIds.size > 0);
          if (res.nextCursor) kvSet(cursorKey(page + 1), res.nextCursor);
          if (res.hasMore && res.nextCursor) kvSet(refreshKey, res.nextCursor); // 刷新接着最远的一页（#1295）
          return { medias: excludeHomeOverlap(res.medias), hasMore: res.hasMore };
        } catch (e) {
          markEndpointDeadIfHtmlOrMissing("topical_explore", e);
        }
      }

      if ((page === 1 || (cursor && cursor !== "ssr")) && !isEndpointDead("explore_grid")) {
        try {
          const res = await fetchWebExploreGridPage(cursor);
          if (res.nextCursor) kvSet(cursorKey(page + 1), res.nextCursor);
          if (res.medias.length > 0 || page > 1) {
            return { medias: excludeHomeOverlap(res.medias), hasMore: res.hasMore };
          }
        } catch (e) {
          markEndpointDeadIfHtmlOrMissing("explore_grid", e);
        }
      }

      if (!isHomeTimelineKnownEmpty()) {
        try {
          const tl = await loadTimelineMedias(cursorKey, page, "home", isRefresh);
          if (tl.medias.length > 0) return tl;
        } catch {
        }
      }
    } else {
      try {
        const curated = await fetchCuratedCategoryMedias(cat, page, false, isRefresh);
        if (curated.medias.length > 0) {
          return curated;
        }
      } catch {
      }

      const tag = CATEGORY_TAGS[cat] || cat;
      try {
        const data = await igRequestJSON("/api/v1/tags/web_info/", {
          query: { tag_name: tag },
        });
        const medias = extractMediasFromPayload(data);
        if (medias.length > 0) {
          return { medias, hasMore: false };
        }
      } catch {
      }
      try {
        const data = await igRequestJSON("/api/v1/fbsearch/web/top_serp/", {
          query: {
            enable_metadata: "true",
            query: tag,
            next_max_id: cursor || undefined,
          },
        });
        const medias = extractMediasFromPayload(data);
        const next = nextCursorOf(data);
        if (next.cursor) kvSet(cursorKey(page + 1), next.cursor);
        if (medias.length > 0) return { medias, hasMore: next.hasMore };
      } catch {
      }
      return { medias: [], hasMore: false };
    }
  }

  return fetchCuratedCategoryMedias(cat, page, false, isRefresh);
}

async function userPostsPage(list: string, page: number, mediaType: string): Promise<BrowsePage> {
  const parts = list.split(":");
  const idPart = trimStr(parts[1]);
  const tokenPart = trimStr(parts[2]);
  if (!idPart && !tokenPart) return { cards: [], page, has_more: false };

  let username = "";
  let pk = "";
  if (isDigits(idPart)) {
    pk = idPart;
    if (tokenPart && !isDigits(tokenPart)) username = tokenPart;
  } else {
    username = idPart.replace(/^@/, "");
    if (tokenPart && isDigits(tokenPart)) pk = tokenPart;
  }

  const keyId = username || pk;
  const cursorKey = (p: number) => `ins_user_cursor:${keyId}:${p}`;
  const cursor = page > 1 ? kvGet(cursorKey(page)) : "";
  if (page > 1 && !cursor) return { cards: [], page, has_more: false };

  let lastErr: unknown = null;

  const tryRestFeed = async (): Promise<BrowsePage | null> => {
    const endpoints: string[] = [];
    if (username) endpoints.push(`/api/v1/feed/user/${encodeURIComponent(username)}/username/`);
    if (pk) endpoints.push(`/api/v1/feed/user/${pk}/`);
    for (const ep of endpoints) {
      try {
        const data = await igRequestJSON(ep, {
          query: { count: 12, max_id: cursor || undefined },
        });
        const medias = extractMediasFromPayload(data);
        const next = nextCursorOf(data);
        if (next.cursor) kvSet(cursorKey(page + 1), next.cursor);
        return {
          cards: filterCardsByMediaType(cacheAndMapCards(medias), mediaType),
          page,
          has_more: next.hasMore,
        };
      } catch (e) {
        lastErr = e;
      }
    }
    return null;
  };

  if (hasSessionCookie()) {
    if (!username && pk) {
      const prof = await userProfile(pk).catch(() => null);
      const fromRedId = trimStr(prof?.red_id).replace(/^@/, "");
      const fromId = prof?.id && !isDigits(prof.id) ? trimStr(prof.id) : "";
      username = fromRedId || fromId;
    }

    if (username) {
      try {
        const relay = await fetchRelayUserPosts(username, cursor);
        if (relay.nextCursor) kvSet(cursorKey(page + 1), relay.nextCursor);
        return {
          cards: filterCardsByMediaType(cacheAndMapCards(relay.medias), mediaType),
          page,
          has_more: relay.hasMore,
        };
      } catch (e) {
        if (e instanceof InsApiError && e.loginRequired) throw e;
        lastErr = e;
      }
    }

    const res = await tryRestFeed();
    if (res) return res;

    if (page === 1 && username) {
      try {
        const data = await igRequestJSON("/api/v1/users/web_profile_info/", {
          query: { username },
        });
        const medias = extractMediasFromPayload(data);
        const pageInfo = data?.data?.user?.edge_owner_to_timeline_media?.page_info || {};
        const nextCursor = trimStr(pageInfo.end_cursor);
        if (nextCursor) kvSet(cursorKey(2), nextCursor);
        return {
          cards: filterCardsByMediaType(cacheAndMapCards(medias), mediaType),
          page,
          has_more: pageInfo.has_next_page === true && Boolean(nextCursor),
        };
      } catch (e) {
        lastErr = e;
      }
    }
  } else {
    if (page === 1 && username) {
      try {
        const res = await fetchPublicAccountMedias(username);
        if (res.nextCursor) kvSet(cursorKey(2), res.nextCursor);
        return {
          cards: filterCardsByMediaType(cacheAndMapCards(res.medias), mediaType),
          page,
          has_more: res.hasMore,
        };
      } catch (e) {
        lastErr = e;
      }
    }

    const res = await tryRestFeed();
    if (res) return res;
  }

  if (lastErr instanceof InsApiError && lastErr.loginRequired) {
    throw new Error("ins: 获取博主帖子需要登录，请导入 Instagram Cookie");
  }
  if (lastErr) throw lastErr;
  return { cards: [], page, has_more: false };
}

async function mePage(tabRaw: string, page: number, mediaType: string): Promise<BrowsePage> {
  if (!hasSessionCookie()) {
    throw new Error("ins: 请先导入 Instagram Cookie 登录以查看个人内容");
  }
  const tab = tabRaw || "posts";
  const cursorKey = (p: number) => `ins_me_cursor:${tab}:${p}`;
  const cursor = page > 1 ? kvGet(cursorKey(page)) : "";
  if (page > 1 && !cursor) return { cards: [], page, has_more: false };

  if (tab === "saved" || tab === "liked") {
    const endpoint = tab === "saved" ? "/api/v1/feed/saved/posts/" : "/api/v1/feed/liked/";
    const data = await igRequestJSON(endpoint, {
      query: { count: 12, max_id: cursor || undefined },
    });
    const medias = extractMediasFromPayload(data);
    const next = nextCursorOf(data);
    if (next.cursor) kvSet(cursorKey(page + 1), next.cursor);
    return {
      cards: filterCardsByMediaType(cacheAndMapCards(medias), mediaType),
      page,
      has_more: next.hasMore,
    };
  }

  let uid = getCookie("ds_user_id") || kvGet("ins_auth_user_id");
  let username = kvGet("ins_auth_nickname");
  if (!uid || !username) {
    const auth = await apiAuthStatus();
    if (!uid) uid = auth.user_id || "";
    if (!username) username = auth.nickname || "";
  }

  if ((!username || !/^[A-Za-z0-9._]{1,30}$/.test(username)) && uid) {
    const prof = await userProfile(uid).catch(() => null);
    const fromRedId = trimStr(prof?.red_id).replace(/^@/, "");
    const fromId = prof?.id && !isDigits(prof.id) ? trimStr(prof.id) : "";
    if (fromRedId || fromId) username = fromRedId || fromId;
  }

  let relayErr: unknown = null;
  if (username) {
    try {
      const relay = await fetchRelayUserPosts(username, cursor);
      if (relay.nextCursor) kvSet(cursorKey(page + 1), relay.nextCursor);
      return {
        cards: filterCardsByMediaType(cacheAndMapCards(relay.medias), mediaType),
        page,
        has_more: relay.hasMore,
      };
    } catch (e) {
      if (e instanceof InsApiError && e.loginRequired) throw e;
      relayErr = e;
    }
  }

  if (uid) {
    try {
      const data = await igRequestJSON(`/api/v1/feed/user/${uid}/`, {
        query: { count: 12, max_id: cursor || undefined },
      });
      const medias = extractMediasFromPayload(data);
      const next = nextCursorOf(data);
      if (next.cursor) kvSet(cursorKey(page + 1), next.cursor);
      return {
        cards: filterCardsByMediaType(cacheAndMapCards(medias), mediaType),
        page,
        has_more: next.hasMore,
      };
    } catch (e) {
      if (e instanceof InsApiError && e.loginRequired) throw e;
      throw relayErr || e;
    }
  }

  if (relayErr) throw relayErr;
  throw new Error("ins: 无法识别当前账号 ID，请重新导入完整 Cookie");
}

async function searchPage(query: string, page: number, mediaType: string): Promise<BrowsePage> {
  const cleanQuery = query.replace(/^#+/, "").trim();
  if (!cleanQuery) return { cards: [], page, has_more: false };

  const matchedCat = SEARCH_CATEGORY_MAP[cleanQuery.toLowerCase()] || "";
  const cursorKey = (p: number) => `ins_search_cursor:${cleanQuery}:${p}`;
  const accountsKey = `ins_search_accounts:${cleanQuery}`;
  const cursor = page > 1 ? kvGet(cursorKey(page)) : "";
  const signedIn = hasSessionCookie();
  let lastErr: unknown = null;
  let triedTopSerp = false;

  const tryTopSerp = async (): Promise<BrowsePage | null> => {
    triedTopSerp = true;
    try {
      const data = await igRequestJSON("/api/v1/fbsearch/web/top_serp/", {
        query: {
          enable_metadata: "true",
          query: cleanQuery,
          next_max_id: cursor || undefined,
        },
      });
      const medias = extractMediasFromPayload(data);
      const next = nextCursorOf(data);
      if (next.cursor) kvSet(cursorKey(page + 1), next.cursor);
      if (medias.length > 0 || cursor) {
        return {
          cards: filterCardsByMediaType(cacheAndMapCards(medias), mediaType),
          page,
          has_more: next.hasMore,
        };
      }
    } catch (e) {
      if (!(lastErr instanceof InsApiError && lastErr.loginRequired)) {
        lastErr = e;
      }
    }
    return null;
  };

  if ((!signedIn && page === 1) || cursor) {
    const serp = await tryTopSerp();
    if (serp) return serp;
  }

  if (matchedCat && !cursor) {
    try {
      const curated = await fetchCuratedCategoryMedias(matchedCat, page, mediaType === "video");
      if (curated.medias.length > 0) {
        return {
          cards: filterCardsByMediaType(cacheAndMapCards(curated.medias), mediaType),
          page,
          has_more: curated.hasMore,
        };
      }
    } catch (e) {
      lastErr = e;
    }
  }

  const collected: NormalizedMedia[] = [];
  const seen = new Set<string>();
  const pushMedias = (list: NormalizedMedia[]) => {
    for (const m of list) {
      if (!seen.has(m.canonicalId)) {
        seen.add(m.canonicalId);
        collected.push(m);
      }
    }
  };

  let usernames: string[] = [];
  if (page === 1) {
    try {
      const top = await fetchTopsearch(cleanQuery);
      const { users } = extractTopsearchEntities(top);
      usernames = users.map((u) => u.username);
      kvSet(accountsKey, usernames.length > 0 ? JSON.stringify(usernames) : null);
    } catch (e) {
      lastErr = e;
    }
  } else {
    const rawList = kvGet(accountsKey);
    if (rawList) {
      try {
        const parsed = JSON.parse(rawList);
        if (Array.isArray(parsed)) {
          usernames = parsed.filter((x): x is string => typeof x === "string" && x.length > 0);
        }
      } catch {
      }
    }
  }

  let hasMore = false;
  const pageSize = 3;
  const startIdx = (page - 1) * pageSize;
  const sliceHandles = usernames.slice(startIdx, startIdx + pageSize);
  if (sliceHandles.length > 0) {
    const settled = await Promise.all(
      sliceHandles.map(async (uname) => {
        try {
          return { uname, res: await fetchPublicAccountMedias(uname) };
        } catch {
          return { uname, res: null };
        }
      }),
    );
    for (const { uname, res } of settled) {
      if (!res) continue;
      pushMedias(res.medias);
      if (res.nextCursor) {
        kvSet(`ins_search_acct_cursor:${cleanQuery}:${uname}:${page + 1}`, res.nextCursor);
        if (signedIn) hasMore = true;
      }
    }
    if (startIdx + pageSize < usernames.length) {
      hasMore = true;
    }
  } else if (page > 1 && usernames.length > 0 && signedIn) {
    const cursorTargets = usernames
      .slice(0, pageSize)
      .map((uname) => ({ uname, acctCursor: kvGet(`ins_search_acct_cursor:${cleanQuery}:${uname}:${page}`) }))
      .filter((t) => Boolean(t.acctCursor));
    const settled = await Promise.all(
      cursorTargets.map(async ({ uname, acctCursor }) => {
        try {
          return { uname, relay: await fetchRelayUserPosts(uname, acctCursor) };
        } catch {
          return { uname, relay: null };
        }
      }),
    );
    for (const { uname, relay } of settled) {
      if (!relay) continue;
      pushMedias(relay.medias);
      if (relay.nextCursor) {
        kvSet(`ins_search_acct_cursor:${cleanQuery}:${uname}:${page + 1}`, relay.nextCursor);
        if (relay.hasMore) hasMore = true;
      }
    }
  }

  if (page === 1 && collected.length === 0 && /^[A-Za-z0-9._]{2,30}$/.test(cleanQuery)) {
    try {
      const res = await fetchPublicAccountMedias(cleanQuery);
      pushMedias(res.medias);
    } catch (e) {
      lastErr = e;
    }
  }

  if (page === 1 && collected.length === 0 && !triedTopSerp) {
    const serp = await tryTopSerp();
    if (serp) return serp;
  }

  if (matchedCat && (collected.length === 0 || page > 1)) {
    try {
      const curated = await fetchCuratedCategoryMedias(matchedCat, page, mediaType === "video");
      pushMedias(curated.medias);
      if (curated.hasMore) hasMore = true;
    } catch (e) {
      if (collected.length === 0) lastErr = e;
    }
  } else if (matchedCat && page === 1 && collected.length > 0) {
    const handles = CURATED_ACCOUNTS[matchedCat] || [];
    if (handles.length > CURATED_ACCOUNTS_PER_PAGE) {
      hasMore = true;
    }
  }

  if (collected.length > 0) {
    return {
      cards: filterCardsByMediaType(cacheAndMapCards(collected), mediaType),
      page,
      has_more: hasMore,
    };
  }

  if (lastErr instanceof InsApiError && lastErr.loginRequired) {
    throw new Error("ins: 搜索需要登录，请导入 Instagram Cookie 或直接输入 @博主 / 帖子链接");
  }
  return { cards: [], page, has_more: false };
}

export async function channels(): Promise<any[]> {
  const auth = await apiAuthStatus();
  return auth.signed_in
    ? [HOME_CHANNEL, EXPLORE_CHANNEL, VIDEO_CHANNEL, ME_CHANNEL]
    : [HOME_CHANNEL, EXPLORE_CHANNEL, VIDEO_CHANNEL];
}

export async function homeFeed(cursor: string): Promise<HomeFeed> {
  const c = trimStr(cursor);
  const page = c.startsWith("p:") ? Math.max(1, toInt(c.slice(2)) || 1) : Math.max(1, toInt(c) || 1);
  const res = await loadExploreMedias("recommend", page);
  const cards = cacheAndMapCards(res.medias);
  const sections: FeedSection[] = [];
  if (cards.length > 0) {
    sections.push({ id: "recommend", title: "推荐", cards });
  }
  let reelCards = cards.filter((card) => card.content_kind === "video");
  if (!reelCards.length && page === 1) {
    const reels = await loadReelsMedias(1).catch(() => ({ medias: [] as NormalizedMedia[], hasMore: false }));
    reelCards = cacheAndMapCards(reels.medias);
  }
  if (reelCards.length > 0) {
    sections.push({ id: "reels", title: "Reels", cards: reelCards });
  }
  return {
    sections,
    next_cursor: res.hasMore ? `p:${page + 1}` : undefined,
    has_more: res.hasMore,
  };
}

export async function browseCatalog(q: BrowseQuery): Promise<BrowsePage> {
  const page = Math.max(1, toInt(q?.page) || 1);
  const query = trimStr(q?.query);
  const list = trimStr(q?.filters?.list);
  const mediaType = trimStr(q?.filters?.media_type);
  const isRefresh = trimStr(q?.filters?.refresh) === "1";

  if (!query && list.startsWith("user:")) {
    return userPostsPage(list, page, mediaType);
  }
  if (!query && q?.kind === "home") {
    const feed = trimStr(q?.filters?.feed) || "for_you";
    if (feed === "following") {
      if (!hasSessionCookie()) {
        throw new Error("ins: 请先登录 Instagram 以查看已关注动态");
      }
      const res = await loadTimelineMedias((p) => `ins_home_following_cursor:${p}`, page, "following", isRefresh);
      const filtered = filterMediasByMediaType(res.medias, mediaType);
      return {
        cards: cacheAndMapCards(filtered),
        page,
        has_more: res.hasMore,
      };
    }
    const fallbackKey = `ins_home_foryou_fallback:${getCookie("ds_user_id") || "me"}`;
    const skipTimeline = isHomeTimelineKnownEmpty();
    if (hasSessionCookie() && !skipTimeline && !(page > 1 && kvGet(fallbackKey) === "1")) {
      try {
        const res = await loadTimelineMedias((p) => `ins_home_foryou_cursor:${p}`, page, "home", isRefresh);
        if (res.medias.length > 0) {
          if (page === 1) {
            kvSet(fallbackKey, null);
            kvSet(K_HOME_FORYOU_IDS, null);
          }
          const filtered = filterMediasByMediaType(res.medias, mediaType);
          return {
            cards: cacheAndMapCards(filtered),
            page,
            has_more: res.hasMore,
          };
        }
      } catch (e) {
        if (e instanceof InsApiError && e.loginRequired) throw e;
      }
      if (page === 1) kvSet(fallbackKey, "1");
    } else if (skipTimeline && page === 1) {
      kvSet(fallbackKey, "1");
    }
    const fallback = await loadHomeForYouFallback(page, isRefresh);
    const filtered = filterMediasByMediaType(fallback.medias, mediaType);
    return {
      cards: cacheAndMapCards(filtered),
      page,
      has_more: fallback.hasMore,
    };
  }
  if (!query && q?.kind === "me") {
    return mePage(trimStr(q?.filters?.tab), page, mediaType);
  }
  if (!query && q?.kind === "video") {
    const res = await loadReelsMedias(page, isRefresh);
    return {
      cards: cacheAndMapCards(res.medias),
      page,
      has_more: res.hasMore,
    };
  }
  if (query) {
    if (isPostReference(query)) {
      if (page > 1) return { cards: [], page, has_more: false };
      const { shortcode, pk } = parseWorkID(query);
      const media = await fetchMediaDetail(shortcode, pk, { allowPreviewCache: true });
      putCachedMedia(media, true);
      return {
        cards: filterCardsByMediaType([mediaToCard(media)], mediaType),
        page: 1,
        has_more: false,
      };
    }
    const profileHandle = parseProfileQuery(query);
    if (profileHandle) {
      return userPostsPage(`user:${profileHandle}:`, page, mediaType);
    }
    return searchPage(query, page, mediaType);
  }

  const category = trimStr(q?.filters?.category) || "recommend";
  const res = await loadExploreMedias(category, page, isRefresh);
  const filtered = filterMediasByMediaType(res.medias, mediaType);
  return {
    cards: cacheAndMapCards(filtered),
    page,
    has_more: res.hasMore,
  };
}

export async function shortDramaFeed(_sort: string, cursor: string, limit: number): Promise<ShortDramaFeed> {
  const page = Math.max(1, toInt(cursor) || 1);
  const cap = Math.max(1, toInt(limit) || 12);
  const res = await loadReelsMedias(page);
  const items: ShortDramaItem[] = [];
  for (const m of res.medias) {
    putCachedMedia(m, false);
    const firstVideo = m.slides.find((s) => s.isVideo);
    if (!firstVideo) continue;
    const token = `${m.canonicalId}:${firstVideo.index}`;
    items.push({
      card: mediaToCard(m),
      playback_entry: {
        episode_id: token,
        token,
        display_name: m.title,
        episode_number: 1,
        provider_id: "ig_cdn",
        resolve_required: false,
      },
    });
    if (items.length >= cap) break;
  }
  return {
    items,
    next_cursor: res.hasMore ? String(page + 1) : undefined,
    has_more: res.hasMore,
  };
}

export async function suggest(prefix: string): Promise<Suggestion[]> {
  const kw = trimStr(prefix);
  if (!kw) return [];
  try {
    const data = await fetchTopsearch(kw);
    const { users, hashtags } = extractTopsearchEntities(data);
    const out: Suggestion[] = [];
    for (const u of users) {
      out.push({
        label: "@" + u.username,
        subtitle: u.fullName || undefined,
        playable: true,
      });
      if (out.length >= 12) return out;
    }
    for (const h of hashtags) {
      out.push({
        label: "#" + h.name,
        subtitle: h.subtitle || undefined,
        playable: true,
      });
      if (out.length >= 12) return out;
    }
    return out;
  } catch {
    return [];
  }
}

export async function detail(variantID: string): Promise<WorkDetail> {
  const { shortcode, pk } = parseWorkID(variantID);
  const media = await fetchMediaDetail(shortcode, pk);
  const card = mediaToCard(media);
  const tags = extractHashtags(media.caption);
  const atUsers = extractMentions(media.caption);
  if (tags.length > 0) {
    card.genres = tags.slice(0, 8);
  }

  const imageSlides: GalleryImage[] = [];
  for (const s of media.slides) {
    if (!s.isVideo && s.image?.url) {
      imageSlides.push({
        url: s.image.url,
        width: s.image.width || undefined,
        height: s.image.height || undefined,
      });
    }
  }
  if (!media.hasVideo && !imageSlides.length && media.cover?.url) {
    imageSlides.push({
      url: media.cover.url,
      width: media.cover.width || undefined,
      height: media.cover.height || undefined,
    });
  }

  const out: WorkDetail = {
    card,
    description: media.caption || undefined,
    images: imageSlides.length > 0 ? imageSlides : undefined,
    social: {
      author_id: media.user.username || media.user.pk || undefined,
      author_name: media.user.fullName || media.user.username || undefined,
      author_avatar: media.user.avatarUrl || undefined,
      author_token: media.user.pk || media.user.username || undefined,
      time_text: fmtRelativeTime(media.takenAtSec) || undefined,
      location: media.location || undefined,
      tags: tags.length ? tags : undefined,
      at_users: atUsers.length ? atUsers : undefined,
      likes: media.likeCount || undefined,
      comments: media.commentCount || undefined,
      liked: media.liked || undefined,
      collected: media.saved || undefined,
      following: media.user.following || undefined,
    },
  };

  if (media.hasVideo) {
    const videoSlides = media.slides.filter((s) => s.isVideo);
    out.current_episode_count = videoSlides.length;
    out.total_episode_count = videoSlides.length;
    if (videoSlides.length === 1 && media.durationSec) {
      out.episode_progress_text = fmtDuration(media.durationSec);
    } else if (videoSlides.length > 1) {
      out.episode_progress_text = `${videoSlides.length} 个视频`;
    }
    out.variants = [{ id: "video", title: "视频", remarks: "原画" }];
  }

  return out;
}

export async function episodes(variantID: string, offset: number, limit: number): Promise<EpisodePage> {
  const { shortcode, pk } = parseWorkID(variantID);
  const media = await fetchMediaDetail(shortcode, pk, { allowPreviewCache: true });
  const all = buildEpisodes(media);
  const start = Math.max(0, toInt(offset));
  const lim = Math.max(1, toInt(limit) || 50);
  const slice = all.slice(start, start + lim);
  return {
    episodes: slice,
    offset: start,
    limit: lim,
    total_count: all.length,
    has_more: start + slice.length < all.length,
  };
}

export async function allEpisodes(variantID: string): Promise<EpisodeItem[]> {
  const { shortcode, pk } = parseWorkID(variantID);
  const media = await fetchMediaDetail(shortcode, pk, { allowPreviewCache: true });
  return buildEpisodes(media);
}

export async function resolveEpisode(episodeToken: string): Promise<EpisodeResolve> {
  const { shortcode, pk, slideIndex } = parseWorkID(episodeToken);
  const media = await fetchMediaDetail(shortcode, pk, { allowPreviewCache: true });
  const videoSlides = media.slides.filter((s) => s.isVideo);
  if (!videoSlides.length) {
    throw new Error("ins: 该帖子不包含可播放的视频");
  }

  let videoIdx = 0;
  if (slideIndex !== undefined) {
    const found = videoSlides.findIndex((s) => s.index === slideIndex);
    if (found >= 0) videoIdx = found;
  }
  const targetSlide = videoSlides[videoIdx];
  const lines = buildLineOptions(media, targetSlide.index);
  if (!lines.length) {
    throw new Error("ins: 未解析到可播放的视频流地址");
  }

  const token = `${media.canonicalId}:${targetSlide.index}`;
  const prevSlide = videoIdx > 0 ? videoSlides[videoIdx - 1] : undefined;
  const nextSlide = videoIdx + 1 < videoSlides.length ? videoSlides[videoIdx + 1] : undefined;

  return {
    episode_id: token,
    episode_token: token,
    display_name: videoSlides.length > 1 ? `${media.title} (${videoIdx + 1}/${videoSlides.length})` : media.title,
    episode_number: videoIdx + 1,
    prev_episode_token: prevSlide ? `${media.canonicalId}:${prevSlide.index}` : undefined,
    next_episode_token: nextSlide ? `${media.canonicalId}:${nextSlide.index}` : undefined,
    lines,
  };
}

export async function resolveLine(ticket: string): Promise<LineOption> {
  const ep = await resolveEpisode(ticket);
  if (!ep.lines.length) throw new Error("ins: 未解析到视频线路");
  return ep.lines[0];
}

export async function resolvePlayable(episodeToken: string, preferredProviderID: string): Promise<ResolvedStream> {
  const ep = await resolveEpisode(episodeToken);
  const pref = trimStr(preferredProviderID);
  const pick =
    (pref && ep.lines.find((l) => l.id === pref || l.provider_id === pref || l.quality === pref)) ||
    ep.lines[0];
  if (!pick?.url) {
    throw new Error("ins: 未解析到播放地址");
  }
  return {
    stream_url: pick.url,
    url_kind: pick.url_kind || "mp4",
    lines: ep.lines,
    provider_id: pick.provider_id,
    label: pick.label,
    headers: {
      Referer: IMAGE_REFERER,
    },
  };
}

export async function userProfile(userID: string): Promise<UserProfile> {
  let raw = trimStr(userID);
  if (raw.startsWith("user:")) {
    raw = trimStr(raw.slice(5).split(":")[0]);
  }
  raw = raw.replace(/^@/, "");
  if (raw.toLowerCase() === "me") {
    let resolved = getCookie("ds_user_id") || kvGet("ins_auth_user_id") || kvGet("ins_auth_nickname");
    if (!resolved) {
      const auth = await apiAuthStatus();
      resolved = auth.user_id || auth.nickname || "";
    }
    raw = trimStr(resolved);
  }
  if (!raw) throw new Error("ins: 无效的用户 ID");

  let u: any = null;
  let lastErr: unknown = null;

  const tryRelayProfile = async (): Promise<any> => {
    const targetId = isDigits(raw) ? raw : await resolveUserPkByUsername(raw);
    if (!targetId) return null;
    const res = await igRelayQuery(
      "29442174885450179",
      "PolarisProfilePageContentQuery",
      {
        enable_integrity_filters: true,
        id: targetId,
        render_surface: "PROFILE",
        __relay_internal__pv__PolarisCannesGuardianExperienceEnabledrelayprovider: false,
        __relay_internal__pv__PolarisCASB976ProfileEnabledrelayprovider: false,
        __relay_internal__pv__PolarisProfileInformTreatmentBannerEnabledrelayprovider: false,
        __relay_internal__pv__PolarisWebSchoolsEnabledrelayprovider: false,
        __relay_internal__pv__PolarisProfileRingsGradientEnabledrelayprovider: false,
        __relay_internal__pv__PolarisLegalReportEnabledrelayprovider: false,
        __relay_internal__pv__PolarisRepostsConsumptionEnabledrelayprovider: false,
        __relay_internal__pv__PolarisShortDramaEnabledrelayprovider: false,
      },
    );
    return res?.data?.user || null;
  };

  const tryRestProfile = async (): Promise<any> => {
    if (isDigits(raw)) {
      const res = await igRequestJSON(`/api/v1/users/${raw}/info/`);
      return res?.user || null;
    }
    const res = await igRequestJSON("/api/v1/users/web_profile_info/", {
      query: { username: raw },
    });
    return res?.data?.user || res?.user || null;
  };

  if (hasSessionCookie()) {
    try {
      u = await tryRelayProfile();
    } catch (e) {
      lastErr = e;
    }
    if (!u || typeof u !== "object") {
      try {
        u = await tryRestProfile();
      } catch (e) {
        lastErr = e;
      }
    }
  } else {
    try {
      u = await tryRestProfile();
    } catch (e) {
      lastErr = e;
    }
    if (!u || typeof u !== "object") {
      try {
        u = await tryRelayProfile();
      } catch (e) {
        lastErr = e;
      }
    }
  }

  if (!u || typeof u !== "object") {
    if (lastErr instanceof InsApiError && lastErr.loginRequired) throw lastErr;
    throw new Error("ins: 未找到该 Instagram 用户");
  }

  const username = trimStr(u.username);
  const pk = trimStr(String(u.pk ?? u.id ?? ""));
  if (username && isDigits(pk)) {
    kvSet("ins_pk_of:" + username.toLowerCase(), pk);
  }
  const dsUid = getCookie("ds_user_id");
  if (dsUid && username && (pk === dsUid || (isDigits(raw) && raw === dsUid))) {
    updateCachedNickname(username);
  }
  const name = trimStr(u.full_name) || username || raw;
  const avatar = trimStr(
    u.profile_pic_url_hd || u.hd_profile_pic_url_info?.url || u.profile_pic_url,
  );
  const posts = toInt(u.media_count ?? u.edge_owner_to_timeline_media?.count);
  const follows = toInt(u.following_count ?? u.edge_follow?.count);
  const fans = toInt(u.follower_count ?? u.edge_followed_by?.count);
  const following = u.friendship_status?.following === true || u.followed_by_viewer === true;

  return {
    id: username || pk || raw,
    name,
    avatar: avatar || undefined,
    red_id: username ? `@${username}` : undefined,
    desc: trimStr(u.biography) || undefined,
    posts: posts || undefined,
    follows: follows || undefined,
    fans: fans || undefined,
    following: following || undefined,
  };
}

export async function comments(
  workID: string,
  cursor: string,
  rootCommentID: string,
  replyCursor: string,
): Promise<CommentsPage> {
  const { shortcode, pk } = parseWorkID(workID);
  if (!pk && !shortcode) {
    return { comments: [], has_more: false };
  }

  if (rootCommentID) {
    try {
      if (!pk) throw new Error("missing pk");
      const data = await igRequestJSON(
        `/api/v1/media/${pk}/comments/${encodeURIComponent(rootCommentID)}/child_comments/`,
        { query: { max_id: trimStr(replyCursor) || undefined } },
      );
      const list: any[] = Array.isArray(data?.child_comments) ? data.child_comments : [];
      const replies: CommentReplyItem[] = [];
      for (const c of list) {
        const mapped = mapRawRestComment(c);
        if (mapped) replies.push({ ...mapped });
      }
      const nextCursor = trimStr(data?.next_max_child_cursor || data?.next_min_child_cursor);
      const hasMore =
        Boolean(nextCursor) &&
        (data?.has_more_tail_child_comments === true || data?.has_more_head_child_comments === true);
      return {
        comments: [],
        root_id: rootCommentID,
        replies,
        reply_cursor: nextCursor || undefined,
        reply_has_more: hasMore,
      };
    } catch {
      const cached = getCachedMedia(shortcode, pk, false);
      const parent = cached?.previewComments.find((c) => c.id === rootCommentID);
      if (parent && parent.previewReplies.length > 0) {
        return {
          comments: [],
          root_id: rootCommentID,
          replies: parent.previewReplies.map((r) => ({ ...mapNormalizedComment(r, false) })),
          reply_has_more: false,
        };
      }
      return { comments: [], root_id: rootCommentID, replies: [], reply_has_more: false };
    }
  }

  try {
    if (!pk) throw new Error("missing pk");
    const data = await igRequestJSON(`/api/v1/media/${pk}/comments/`, {
      query: {
        can_support_threading: "true",
        permalink_enabled: "false",
        min_id: trimStr(cursor) || undefined,
      },
    });
    const list: any[] = Array.isArray(data?.comments) ? data.comments : [];
    const items: CommentItem[] = [];
    for (const c of list) {
      const mapped = mapRawRestComment(c);
      if (mapped) items.push(mapped);
    }
    const nextCursor = trimStr(data?.next_min_id || data?.next_max_id);
    const hasMore =
      Boolean(nextCursor) &&
      data?.has_more_comments !== false &&
      data?.has_more_headload_comments !== false;
    return {
      comments: items,
      cursor: nextCursor || undefined,
      has_more: hasMore,
    };
  } catch (e) {
    let cached = getCachedMedia(shortcode, pk, false);
    if (!cached) {
      cached = await fetchMediaDetail(shortcode, pk).catch(() => null);
    }
    if (cached && cached.previewComments.length > 0) {
      return {
        comments: cached.previewComments.map((c) => mapNormalizedComment(c, true)),
        cursor: cached.previewCommentsCursor,
        has_more: false,
      };
    }
    if (!hasSessionCookie()) {
      return { comments: [], has_more: false };
    }
    throw e;
  }
}

export async function postComment(
  workID: string,
  text: string,
  targetCommentID: string,
): Promise<CommentItem> {
  if (!hasSessionCookie()) {
    throw new Error("ins: 请先导入 Instagram Cookie 登录以发表评论");
  }
  const commentText = trimStr(text);
  if (!commentText) {
    throw new Error("ins: 评论内容不能为空");
  }
  const { shortcode, pk } = parseWorkID(workID);
  if (!pk) {
    throw new Error("ins: 无效的帖子 ID");
  }

  const cached = getCachedMedia(shortcode, pk, false);
  const trackingToken = cached?.trackingToken;
  const replyTo = trimStr(targetCommentID);
  const isReply = Boolean(replyTo);
  const connId =
    "client:POLARIS_" +
    pk +
    ':__PolarisPostComments__comments_connection(input:{"sort_order":"popular"})';
  const dataPayload: Record<string, unknown> = {
    comment_text: commentText,
    media_id: pk,
  };
  if (isReply) {
    dataPayload.replied_to_comment_fbid = replyTo;
  }
  if (trackingToken) {
    dataPayload.tracking_token = trackingToken;
  }

  const mapCommentCreateError = (code: string): Error => {
    if (code.includes("COMMENTS_DISABLED")) {
      return new Error("ins: 该帖子已关闭评论");
    }
    if (code.includes("COMMENT_RATE_LIMIT")) {
      return new Error("ins: 评论过于频繁，请稍后再试");
    }
    if (code.includes("DUPLICATE")) {
      return new Error("ins: 请勿发送重复评论");
    }
    if (code.includes("NOT_IN_COMMENT_AUDIENCE")) {
      return new Error("ins: 仅作者允许的用户可评论");
    }
    if (code.includes("NON_MENTIONABLE_USERS")) {
      return new Error("ins: 评论中包含不可提及的用户");
    }
    return new Error("ins: 评论发送被拦截，请检查账号验证状态或稍后再试");
  };

  let relayResult: CommentItem | null = null;
  let relayError: Error | null = null;
  try {
    const res = await igRelayQuery("39617891021192323", "usePolarisCommentCreateMutation", {
      data: dataPayload,
      root_connections: isReply ? [] : [connId],
    });
    if (res && typeof res === "object" && res.data && "xig_comment_create" in res.data) {
      const created = res.data.xig_comment_create?.comment;
      if (created && typeof created === "object") {
        const mapped = mapRawRestComment(created);
        if (mapped) {
          if (!mapped.time_text) mapped.time_text = "刚刚";
          const hasAuthor = Boolean(
            trimStr(
              created?.user?.full_name ||
                created?.user?.username ||
                created?.from?.username ||
                created?.owner?.username,
            ),
          );
          if (!mapped.author || !hasAuthor) {
            mapped.author = kvGet("ins_auth_nickname") || "我";
          }
          clearMediaCache();
          relayResult = mapped;
        }
      }
      if (!relayResult) {
        const code = trimStr(res?.errors?.[0]?.extensions?.code || res?.errors?.[0]?.message);
        relayError = mapCommentCreateError(code);
      }
    }
  } catch (e) {
    if (e instanceof InsApiError) {
      if (e.loginRequired || e.challengeRequired || e.rateLimited) throw e;
      if (e.status === 0) {
        relayError = mapCommentCreateError(e.message);
      }
    }
  }

  if (relayResult) return relayResult;
  if (relayError) throw relayError;

  const form: Record<string, string> = { comment_text: commentText };
  if (replyTo) {
    form.replied_to_comment_id = replyTo;
  }

  const data = await igRequestJSON(`/api/v1/web/comments/${pk}/add/`, {
    method: "POST",
    form,
  });
  const mapped = mapRawRestComment(data?.comment || data);
  if (mapped) return mapped;
  return {
    id: trimStr(String(data?.id || data?.pk || "")) || "c_" + Date.now(),
    author: kvGet("ins_auth_nickname") || "我",
    text: commentText,
  };
}

export async function interact(workID: string, action: string, on: boolean): Promise<void> {
  if (!hasSessionCookie()) {
    throw new Error("ins: 请先导入 Instagram Cookie 登录以进行互动");
  }
  switch (action) {
    case "like": {
      const { pk } = parseWorkID(workID);
      if (!pk) throw new Error("ins: 无效的帖子 ID");
      try {
        await igRequestJSON(`/api/v1/web/likes/${pk}/${on ? "like" : "unlike"}/`, {
          method: "POST",
        });
      } catch (e) {
        if (e instanceof InsApiError && e.loginRequired) throw e;
        await igRelayQuery(
          on ? "29239450962377927" : "29985658267787028",
          on ? "usePolarisLikeMediaXIGLikeMutation" : "usePolarisLikeMediaXIGUnlikeMutation",
          {
            include_hidden_likes_string_variant: false,
            input: { media_id: pk },
          },
        );
      }
      break;
    }
    case "collect": {
      const { pk } = parseWorkID(workID);
      if (!pk) throw new Error("ins: 无效的帖子 ID");
      try {
        await igRequestJSON(`/api/v1/web/save/${pk}/${on ? "save" : "unsave"}/`, {
          method: "POST",
        });
      } catch (e) {
        if (e instanceof InsApiError && e.loginRequired) throw e;
        await igRelayQuery(
          on ? "27365486596441074" : "27371251859134880",
          on ? "usePolarisSaveMediaSaveMutation" : "usePolarisSaveMediaUnsaveMutation",
          {
            input: { collection_id: null, media_id: pk },
          },
        );
      }
      break;
    }
    case "follow": {
      const lookupAuthorPk = async (username: string): Promise<string> => {
        const clean = trimStr(username).replace(/^@/, "");
        if (!clean) return "";
        try {
          const prof = await igRequestJSON("/api/v1/users/web_profile_info/", {
            query: { username: clean },
          });
          const hit = trimStr(String(prof?.data?.user?.id ?? prof?.user?.pk ?? ""));
          if (hit && isDigits(hit)) return hit;
        } catch {
        }
        return resolveUserPkByUsername(clean);
      };

      let authorPk = "";
      if (workID.startsWith("user:")) {
        const parts = workID.slice(5).split(":");
        const p0 = trimStr(parts[0]);
        const p1 = trimStr(parts[1]);
        if (isDigits(p0)) {
          authorPk = p0;
        } else if (isDigits(p1)) {
          authorPk = p1;
        } else if (p0) {
          authorPk = await lookupAuthorPk(p0);
        }
      } else {
        const { shortcode, pk } = parseWorkID(workID);
        const media = await fetchMediaDetail(shortcode, pk, { allowPreviewCache: true });
        authorPk = media.user.pk;
        if (!authorPk && media.user.username) {
          authorPk = await lookupAuthorPk(media.user.username);
        }
      }
      if (!authorPk || !isDigits(authorPk)) {
        throw new Error("ins: 找不到作者 ID");
      }
      try {
        await igRequestJSON(`/api/v1/friendships/${on ? "create" : "destroy"}/${authorPk}/`, {
          method: "POST",
          form: {
            container_module: "profile",
            user_id: authorPk,
          },
        });
      } catch (e) {
        if (e instanceof InsApiError && e.loginRequired) throw e;
        await igRelayQuery(
          on ? "26508036048874888" : "27789106940691111",
          on ? "usePolarisFollowMutation" : "usePolarisUnfollowMutation",
          {
            container_module: "profile",
            nav_chain: "",
            target_user_id: authorPk,
          },
        );
      }
      break;
    }
    default:
      throw new Error(`ins: 不支持的互动操作 ${action}`);
  }
  clearMediaCache();
}

export async function authStatus(): Promise<AuthInfo> {
  const s = await apiAuthStatus();
  return {
    signed_in: s.signed_in,
    user_id: s.user_id,
    nickname: s.nickname,
  };
}

function clearRefreshCursors(): void {
  for (const k of [
    "ins_home_fy_refresh_cursor",
    "ins_home_fy_source",
    "ins_home_ssr_seen",
    "ins_explore_ssr_seen",
    "ins_explore_rec_refresh_cursor",
    "ins_reels_refresh_cursor",
    "ins_home_foryou_cursor:0:refresh",
    "ins_home_foryou_cursor:0:pgsrc",
    "ins_home_following_cursor:0:refresh",
    "ins_home_following_cursor:0:pgsrc",
    "ins_following_cursor:0:refresh",
    "ins_following_cursor:0:pgsrc",
    "ins_dead_ep:topical_explore",
    "ins_dead_ep:explore_grid",
    "ins_dead_ep:feed_timeline_rest",
  ]) {
    kvSet(k, null);
  }
}

export function importCookie(raw: string): void {
  apiImportCookie(raw);
  clearRefreshCursors();
}

export function logout(): void {
  apiLogout();
  clearRefreshCursors();
}
