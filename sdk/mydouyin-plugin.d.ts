// MyDouyin 插件接口（apiVersion 2）的类型定义。
// 由 internal/plugin/sdkgen.go 从主程序代码生成，请勿手改。更新命令：
//   go test ./internal/plugin -run TestPluginSDKArtifactsInSync -update-sdk

export type HostPlatform = "desktop" | "android" | "android_tv" | "ios" | "web";

/** host.supports() 认识的能力，各端支持情况见 compat-matrix.json。 */
export type HostFeature = "player.v2" | "work.related.v1" | "media_transform.v1" | "poster_transform.v1" | "to_simplified.v1" | "chapter_markdown.v1" | "episode_locked.v1" | "chapter_notes.v1" | "auth.web_sign.v1" | "network.user_agent.v1" | "home_preload.v1" | "ui_slots.v1" | "kit.v1" | "media.h5e";

export type PluginCapability = "reader" | "qr_login" | "comments" | "comment_post" | "interact" | "chapter_notes" | "settings" | "comic" | "transcript" | "home" | "catalog" | "search" | "detail" | "short_drama" | "calendar" | "suggest" | "danmaku" | "ai_search" | "play_progress" | "cookie_auth" | "web_login" | "audio" | "comic_sources";

export type InteractAction = "like" | "collect" | "follow" | "repost" | "watched";

export interface Manifest {
  /** 给编辑器用的 JSON Schema 地址，主程序不读。 */
  $schema?: string;
  /** 唯一标识，也是安装目录名。 */
  id: string;
  version?: string;
  /** 编写时依据的接口版本，不写按 1 处理。 */
  apiVersion?: number;
  /** 缺了就不能运行的能力，不支持的端会拒绝安装。 */
  requires?: HostFeature[];
  /** 有更好、没有也能运行的能力，运行时用 host.supports() 判断。 */
  optionalFeatures?: HostFeature[];
  name: string;
  label: string;
  aliases?: string[];
  group?: "short_video" | "hongguo" | "video_community" | "vod_drama" | "live_hub" | "read_listen";
  accentColor?: string;
  isVertical?: boolean;
  /** 能力 home_preload.v1，桌面 0.3.22 起，仅桌面端。其他端滚动到页尾才加载下一页，homeFeed 仍要正常分页。 */
  homePreload?: boolean;
  layout?: "waterfall" | "feed" | "timeline" | "video";
  /** 能力 player.v2，桌面 0.3.40 起，仅桌面端、安卓手机、安卓电视、iOS。网页版按普通方式播放。 */
  player?: PlayerSpec;
  /** layout 为 timeline 时的界面选项，不写就是微博客的样子。 */
  timeline?: TimelineSpec;
  /** layout 为 waterfall 时用户主页的文字。 */
  profile?: ProfileSpec;
  /** 封面宽高比，如 16:9、3:4、portrait。 */
  cardAspect?: string;
  /** 入口脚本，默认依次找 plugin.ts、plugin.js、index.ts、index.js。 */
  entry?: string;
  icon?: string;
  /** 128×128、圆角外透明的 PNG。 */
  iconPng?: string;
  network?: NetworkPolicy;
  capabilities?: PluginCapability[];
  channels?: ChannelSpec[];
  routes?: RouteSpec[];
  catalogFilters?: FilterGroup[];
  shortSortOptions?: FilterOption[];
  calendarKinds?: FilterOption[];
  aiExamplePrompts?: string[];
  searchHint?: string;
  open?: OpenMatcher;
  auth?: AuthSpec;
  /** 由主程序设置，插件写了不起作用。 */
  builtin?: boolean;
}

export interface ChannelSpec {
  id: string;
  title: string;
  kind: "shelves" | "grid" | "short_feed" | "calendar" | "live";
  /** 能力 ui_slots.v1，桌面 0.3.30 起，仅桌面端。其他端忽略频道的 view、viewOptions 和图标，按 kind 显示。 */
  icon?: string;
  /** 能力 ui_slots.v1，桌面 0.3.30 起，仅桌面端。其他端忽略频道的 view、viewOptions 和图标，按 kind 显示。 */
  activeIcon?: string;
  /** 能力 ui_slots.v1，桌面 0.3.30 起，仅桌面端。其他端忽略频道的 view、viewOptions 和图标，按 kind 显示。 */
  view?: "shelves" | "grid" | "masonry" | "stream" | "split_reader" | "profile" | "short_feed";
  cardAspect?: string;
  /** 能力 ui_slots.v1，桌面 0.3.30 起，仅桌面端。其他端忽略频道的 view、viewOptions 和图标，按 kind 显示。 */
  viewOptions?: ChannelViewOptions;
  filters?: FilterGroup[];
}

export interface HomeFeed {
  sections: FeedSection[];
  /** has_more 为 true 时必填。 */
  next_cursor?: string;
  has_more?: boolean;
}

export interface BrowsePage {
  cards: CatalogCard[];
  page: number;
  has_more: boolean;
  card_aspect?: string;
  aspect?: string;
}

export interface BrowseQuery {
  query?: string;
  /** 频道列表里是频道 id，否则是用户选的分类。 */
  kind?: string;
  genre?: string;
  area?: string;
  year?: string;
  sort?: string;
  /** 从 1 开始。 */
  page?: number;
  limit?: number;
  /** 其他筛选项。list 是分区「查看全部」或 content_kind 为 list 的卡片打开的列表。 */
  filters?: Record<string, string>;
}

export interface Suggestion {
  label: string;
  subtitle?: string;
  variant_id?: string;
  playable?: boolean;
}

export interface ShortDramaFeed {
  items: ShortDramaItem[];
  next_cursor?: string;
  has_more?: boolean;
}

export interface CalendarDay {
  day: string;
  label: string;
  cards: CatalogCard[];
}

export interface WorkDetail {
  card: CatalogCard;
  images?: GalleryImage[];
  description?: string;
  question_desc?: string;
  question_images?: GalleryImage[];
  follower_count?: number;
  translation?: PostTranslation;
  current_episode_count?: number;
  total_episode_count?: number;
  episode_progress_text?: string;
  variants?: SeasonVariant[];
  tags?: TagLink[];
  /** 能力 work.related.v1，桌面 0.3.40 起，仅桌面端、安卓手机、安卓电视、iOS。网页版不显示相关推荐。 */
  related?: CatalogCard[];
  social?: NoteSocial;
}

export interface EpisodePage {
  episodes: EpisodeItem[];
  offset: number;
  limit: number;
  total_count: number;
  has_more: boolean;
}

export interface EpisodeItem {
  id: string;
  number: number;
  track?: string;
  key?: string;
  title: string;
  /** 传给 resolveEpisode() 和 resolvePlayable()。 */
  token: string;
  playback_count?: number;
  duration_sec?: number;
  position_sec?: number;
  progress_percent?: number;
  watched?: boolean;
  locked?: boolean;
  note?: string;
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

export interface LineOption {
  id: string;
  provider_id: string;
  label: string;
  url: string;
  /** 如 mp4、hls、audio、live_hls、live_audio。 */
  url_kind: string;
  transcoded?: boolean;
  backup_urls?: string[];
  /** 播放前要先经 resolveLine() 解析。 */
  resolve_required?: boolean;
  preference_weight?: number;
  quality?: string;
  media_source_id?: string;
  play_session_id?: string;
  subtitles?: SubtitleTrack[];
  audio_tracks?: AudioTrack[];
  /** 能力 media_transform.v1，桌面 0.3.41 起。 */
  media_transform?: ResponseTransform;
  preview_sprites?: string | (string | PreviewFrame)[] | PreviewSprites;
  storyboard?: string | (string | PreviewFrame)[] | PreviewSprites;
  thumbnails?: string | (string | PreviewFrame)[] | PreviewSprites;
}

export interface ResolvedStream {
  stream_url: string;
  /** 如 mp4、hls、audio、live_hls、live_audio。 */
  url_kind: string;
  is_live?: boolean;
  transcoded?: boolean;
  provider_id?: string;
  label?: string;
  /** 主程序取流时带的请求头。 */
  headers?: Record<string, string>;
  sniff_container_magic?: boolean;
  /** 能力 media_transform.v1，桌面 0.3.41 起。 */
  media_transform?: ResponseTransform;
  episode_id?: string;
  episode_token?: string;
  display_name?: string;
  next_episode_token?: string;
  lines?: LineOption[];
  subtitles?: SubtitleTrack[];
  subtitle_lang?: string;
  audio_tracks?: AudioTrack[];
  resume_position_sec?: number;
  duration_sec?: number;
  play_session_id?: string;
  media_source_id?: string;
  preview_sprites?: string | (string | PreviewFrame)[] | PreviewSprites;
  storyboard?: string | (string | PreviewFrame)[] | PreviewSprites;
  thumbnails?: string | (string | PreviewFrame)[] | PreviewSprites;
}

export interface Transcript {
  segments: TranscriptSegment[];
  vendor?: string;
}

export interface DanmakuItem {
  time_ms: number;
  text: string;
  /** 十进制的 0xRRGGBB。 */
  color: number;
  mode: number;
}

export interface DanmakuRequest {
  episode_id: string;
  title?: string;
  content_kind?: string;
  episode_number?: number;
}

export interface AISearchResult {
  answer: string;
  cards: CatalogCard[];
}

export interface AuthInfo {
  signed_in: boolean;
  is_guest?: boolean;
  user_id?: string;
  nickname?: string;
  avatar?: string;
  quota_used?: number;
  quota_max?: number;
}

export interface QRSessionStart {
  session_id: string;
  qr_url: string;
  expires_in_sec: number;
  poll_interval_sec?: number;
  hint?: string;
}

export interface QRSessionPoll {
  status: "waiting" | "scanned" | "confirmed" | "expired" | "failed";
  message?: string;
  account?: string;
}

export interface ChapterContent {
  book_id: string;
  item_id: string;
  title: string;
  /** 纯文本段落。写了 markdown 也要填，其他端只读它。 */
  paragraphs?: string[];
  locked?: boolean;
  notice?: string;
  index: number;
  total: number;
  prev_id?: string;
  next_id?: string;
  /** 上次读到的段落。 */
  paragraph?: number;
  /** Unix 毫秒。 */
  progress_at?: number;
  images?: ChapterImage[];
  /** 能力 chapter_markdown.v1，桌面 0.3.44 起，仅桌面端。其他端只显示 paragraphs，两种都要填。 */
  format?: "markdown";
  /** 能力 chapter_markdown.v1，桌面 0.3.44 起，仅桌面端。其他端只显示 paragraphs，两种都要填。 */
  markdown?: string;
}

export interface ChapterNote {
  id: string;
  thought?: boolean;
  paragraph: number;
  text: string;
  note?: string;
  /** Unix 秒。 */
  created_at?: number;
}

export interface ComicChapter {
  book_id: string;
  book_title?: string;
  chapter_id: string;
  title: string;
  index: number;
  total: number;
  prev_id?: string;
  next_id?: string;
  page_index?: number;
  pages?: ComicPage[];
}

export interface ComicProgress {
  book_id: string;
  chapter_id: string;
  chapter_title?: string;
  chapter_index?: number;
  page_index?: number;
  total_pages?: number;
  scroll_fraction?: number;
}

export interface CommentsPage {
  comments: CommentItem[];
  cursor?: string;
  has_more?: boolean;
  root_id?: string;
  replies?: CommentReplyItem[];
  reply_cursor?: string;
  reply_has_more?: boolean;
  avatars_cursor?: string;
  avatars?: Record<string, string>;
}

export interface CommentItem {
  id: string;
  author: string;
  author_handle?: string;
  author_verified?: string;
  author_avatar_square?: boolean;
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
  translation?: PostTranslation;
  translatable?: boolean;
  card?: CatalogCard;
  replies?: CommentReplyItem[];
  reply_cursor?: string;
  reply_has_more?: boolean;
}

export interface CollectionBoard {
  id: string;
  name: string;
  count?: number;
  private?: boolean;
}

export interface UserProfile {
  id: string;
  name: string;
  avatar?: string;
  banner?: string;
  red_id?: string;
  verified?: string;
  avatar_square?: boolean;
  location?: string;
  desc?: string;
  bio_translation?: PostTranslation;
  bio_translatable?: boolean;
  follows?: number;
  fans?: number;
  liked?: number;
  posts?: number;
  following?: boolean;
}

export interface PostTranslation {
  text?: string;
  source_lang?: string;
  provider?: string;
}

export interface SettingsSchema {
  title?: string;
  status?: string;
  status_tone?: string;
  sections: SettingsSection[];
}

export interface ActionResult {
  message?: string;
  reload?: boolean;
  schema?: SettingsSchema;
}

export interface PlayProgressEvent {
  event: "start" | "progress" | "pause" | "stop";
  work_id?: string;
  episode_id?: string;
  episode_token?: string;
  position_sec?: number;
  duration_sec?: number;
  paused?: boolean;
  play_session_id?: string;
  media_source_id?: string;
}

export interface WatchRecord {
  card: CatalogCard;
  episode_id?: string;
  episode_token?: string;
  episode_number?: number;
  episode_title?: string;
  position_sec?: number;
  duration_sec?: number;
  /** Unix 毫秒。 */
  watched_at: number;
}

/** 阅读位置。saveChapterProgress() 收到的是逐个传入的参数，不是这个对象。 */
export interface ChapterProgress {
  book_id: string;
  item_id: string;
  paragraph?: number;
  offset?: number;
}

export interface PlayerSpec {
  flow?: "vertical";
  fit?: "contain" | "cover";
  title?: "wrap" | "hidden";
}

export interface TimelineSpec {
  /** 用户名前缀，默认 @，论坛可写 u/。 */
  handlePrefix?: string;
  /** 正文没有重复标题时单独显示标题，默认 true。帖子没有标题的站点写 false。 */
  showDistinctTitle?: boolean;
  /** 登录后在 id 为 home 的频道显示发帖框，默认 true，需要 comment_post。 */
  composer?: boolean;
  /** 探索频道的图标，search 是放大镜，默认指南针。 */
  exploreIcon?: string;
  /** 右侧话题栏的标题，默认「探索频道」。 */
  exploreHeading?: string;
  /** 右侧话题栏的条目，value 是探索频道的筛选值。默认用探索频道自己的筛选项。 */
  exploreTiles?: FilterOption[];
  /** 深色主题下文字和图标用的强调色，如 #FF7849。 */
  darkAccentColor?: string;
  /** 帖子属于社区（卡片的 area）时写它的前缀，如 r/。社区可以加入。 */
  communityPrefix?: string;
  /** 帖子网址，可用 {id}、{handle}、{community}，取第一个能填全的。不写就没有「复制帖子链接」。 */
  postUrls?: string[];
  /** 填 {id} 前要去掉的前缀。 */
  postIdPrefixes?: string[];
  /** 帖子下面用赞同票，不用点赞和转发。 */
  voteBar?: boolean;
  /** 回复可以收起，点开不当作帖子。 */
  threadReplies?: boolean;
  /** 评论排序，value 是 comments() 首次收到的 cursor，默认排序写空字符串。 */
  commentSorts?: FilterOption[];
  /** 展开正文里的链接。 */
  embedLinks?: boolean;
  /** 用户主页的数字，value 是 fans、follows、posts、liked，第一项也显示在标题栏。 */
  profileStats?: FilterOption[];
  /** 站点没有自己的翻译，由主程序翻译。 */
  hostTranslate?: boolean;
}

export interface ProfileSpec {
  /** 账号前面的文字，默认「账号：」。以 @ 开头的账号不加。 */
  idLabel?: string;
  /** 地点前面的文字，默认没有。 */
  locationLabel?: string;
}

export interface NetworkPolicy {
  loginUrl?: string;
  baseUrl?: string;
  proxyPolicy?: "direct" | "proxy" | "system";
  /** 脚本可以访问的域名，支持 *.example.com，不带协议和路径。 */
  allowedHosts?: string[];
  /** 允许访问用户自己填写的服务器地址。 */
  allowConfiguredOrigins?: boolean;
  imageReferer?: string;
  /** 能力 network.user_agent.v1，桌面 0.3.38 起。 */
  userAgent?: string;
  forbidsRegions?: boolean;
}

export interface RouteSpec {
  id: string;
  name: string;
  providerId?: string;
}

export interface FilterGroup {
  key: string;
  label: string;
  options: FilterOption[];
}

export interface FilterOption {
  value: string;
  label: string;
  cardAspect?: string;
}

export interface OpenMatcher {
  urlHosts?: string[];
  idPattern?: string;
  idQueryParams?: string[];
  searchQueryParams?: string[];
}

export interface AuthSpec {
  /** 能力 auth.web_sign.v1，桌面 0.3.30 起，仅桌面端、安卓手机、安卓电视、iOS。网页版没有内置网页登录，靠 cookie_auth 导入 Cookie；手机和电视端还要声明 cookie_auth，并用 auth.sessionCookies 或 requiredCookies 写明登录后的 Cookie 才能自动识别登录。 */
  webSign?: boolean;
  preferWebQR?: boolean;
  /** 登录网页，不写用 network.loginUrl。内置网页登录要求它和 network.baseUrl 是同一站点的 https 地址。 */
  loginUrl?: string;
  warmupUrl?: string;
  /** 登录后 Cookie 还可能落在的其他站点。 */
  cookieDomains?: string[];
  clearCookies?: string[];
  volatileCookies?: string[];
  /** 网页登录可以跳转的第三方登录域名。 */
  popupHosts?: string[];
  /** 登录后才有的 Cookie 名，有其中一个就算已登录。 */
  sessionCookies?: string[];
  /** 必须全部都有才算登录完成的 Cookie 名。 */
  requiredCookies?: string[];
  /** 没登录的访客也会拿到 sessionCookies 时写 true。 */
  visitorSession?: boolean;
  /** 登录页使用系统默认浏览器 UA（例如 Google 登录）。 */
  nativeUserAgent?: boolean;
}

export interface ChannelViewOptions {
  minColWidth?: number;
  maxCols?: number;
  minAspect?: number;
  maxAspect?: number;
  defaultAspect?: number;
  cardAspect?: string;
  /** 如 social、social_home、note、poster、reels。有频道写 social_home 时，搜索、用户主页和帖子详情也用图片社区的样式。 */
  cardStyle?: string;
}

export interface FeedSection {
  id: string;
  type?: string;
  title: string;
  subtitle?: string;
  /** 「查看全部」打开的列表，经 browseCatalog 的 filters.list 传入。 */
  more?: string;
  card_aspect?: string;
  aspect?: string;
  cards: CatalogCard[];
}

export interface CatalogCard {
  /** 传给 detail() 的标识，不能为空。 */
  id: string;
  work_id?: string;
  title: string;
  tooltip?: string;
  /** gallery 按图集打开，list 打开一个列表，episode 是单独一集；其余按作品打开。 */
  content_kind?: string;
  kind_label?: string;
  year?: number;
  area?: string;
  language?: string;
  genres?: string[];
  actors?: string[];
  directors?: string[];
  /** 必须以 http:// 或 https:// 开头。 */
  poster_url?: string;
  backdrop_url?: string;
  remarks?: string;
  description?: string;
  heat_value?: number;
  score?: string;
  playable?: boolean;
  /** 能力 poster_transform.v1，桌面 0.3.36 起。 */
  poster_transform?: PosterTransform;
  /** 封面宽除以高。 */
  poster_aspect?: number;
  cover_aspect?: string;
  aspect?: string;
  width?: number;
  height?: number;
  avatar_url?: string;
  author_id?: string;
  author_token?: string;
  author_handle?: string;
  author_verified?: string;
  author_avatar_square?: boolean;
  reposted_by?: string;
  reply_to?: string;
  reply_to_id?: string;
  pinned?: boolean;
  link_card?: LinkCard;
  time_text?: string;
  media?: GalleryImage[];
  social?: NoteSocial;
  quoted?: QuotedPost;
  translation?: PostTranslation;
  translatable?: boolean;
  /** Unix 毫秒。 */
  read_at?: number;
  progress_percent?: number;
  position_sec?: number;
  duration_sec?: number;
  watched?: boolean;
  badges?: CardBadge[];
  author_view?: CardAuthorView;
  meta_items?: string[];
  actions?: CardAction[];
  preview_url?: string;
  preview_url_kind?: string;
  preview_headers?: Record<string, string>;
  preview_images?: string[];
  preview_video?: string | PreviewVideo;
  preview_sprites?: string | (string | PreviewFrame)[] | PreviewSprites;
}

export interface ShortDramaItem {
  card: CatalogCard;
  playback_entry: PlaybackEntry;
}

export interface GalleryImage {
  url: string;
  width?: number;
  height?: number;
}

export interface SeasonVariant {
  id: string;
  title: string;
  season?: string;
  remarks?: string;
  poster_url?: string;
}

export interface TagLink {
  label: string;
  namespace?: string;
  action?: string;
  query?: string;
  category?: string;
  param?: string;
  source_key?: string;
  list?: string;
  url?: string;
}

export interface NoteSocial {
  author_id?: string;
  author_name?: string;
  author_handle?: string;
  author_avatar?: string;
  author_verified?: string;
  author_avatar_square?: boolean;
  time_text?: string;
  location?: string;
  tags?: string[];
  likes?: number;
  collects?: number;
  comments?: number;
  shares?: number;
  views?: number;
  liked?: boolean;
  collected?: boolean;
  reposted?: boolean;
  following?: boolean;
  author_token?: string;
  at_users?: NoteUser[];
}

export interface SubtitleTrack {
  id: string;
  label: string;
  lang?: string;
  format?: string;
  url: string;
  headers?: Record<string, string>;
  default?: boolean;
  forced?: boolean;
}

export interface AudioTrack {
  id: string;
  index?: number;
  label: string;
  lang?: string;
  codec?: string;
  channels?: number;
  stream_url?: string;
  default?: boolean;
  transcoded?: boolean;
}

export interface ResponseTransform {
  manifest?: ResponseBodyTransform;
  segment?: ResponseBodyTransform;
}

export interface PreviewSprites {
  url?: string;
  urls?: string[];
  count?: number;
  cols?: number;
  rows?: number;
  width?: number;
  height?: number;
  interval_sec?: number;
  interval_ms?: number;
  times_sec?: number[];
  spec?: string;
  frames?: (string | PreviewFrame)[];
  headers?: Record<string, string>;
}

export interface TranscriptSegment {
  start_ms: number;
  end_ms?: number;
  text: string;
}

export interface ChapterImage {
  /** 图片占用的空段落在 paragraphs 里的位置。 */
  index: number;
  url: string;
  /** 高除以宽，未知为 0。 */
  ratio?: number;
  inline?: boolean;
}

export interface ComicPage {
  index: number;
  url: string;
  width?: number;
  height?: number;
  image_key?: string;
}

export interface CommentReplyItem extends CommentItem {
  reply_to?: string;
}

export interface NoteUser {
  id: string;
  name: string;
  token?: string;
}

export interface SettingsSection {
  id?: string;
  title: string;
  description?: string;
  fields: SettingField[];
}

export interface PosterTransform {
  type: "aes-cbc";
  key: string;
  iv: string;
  padding?: "pkcs7" | "zero" | "nopadding" | "none";
}

export interface LinkCard {
  kind?: string;
  url?: string;
  domain?: string;
  title?: string;
  description?: string;
  image_url?: string;
  image_aspect?: number;
}

export interface QuotedPost {
  id: string;
  author_id?: string;
  author_token?: string;
  author_name?: string;
  author_handle?: string;
  author_avatar?: string;
  author_verified?: string;
  author_avatar_square?: boolean;
  time_text?: string;
  text?: string;
  poster_url?: string;
  poster_aspect?: number;
  media?: GalleryImage[];
  playable?: boolean;
  translation?: PostTranslation;
  translatable?: boolean;
}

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

export interface PreviewVideo {
  url?: string;
  url_kind?: string;
  headers?: Record<string, string>;
  duration_sec?: number;
}

export interface PlaybackEntry {
  episode_id: string;
  token: string;
  display_name?: string;
  episode_number?: number;
  provider_id?: string;
  play_from?: string;
  resolve_required?: boolean;
}

export interface ResponseBodyTransform {
  encoding?: "identity" | "base64" | "gzip";
  content_type?: string;
  /** base64。 */
  strip_prefix?: string;
  /** base64。 */
  strip_suffix?: string;
}

export interface PreviewFrame {
  url: string;
  time_sec?: number;
  width?: number;
  height?: number;
}

export interface SettingField {
  key: string;
  kind: "toggle" | "select" | "text" | "password" | "button" | "list";
  label: string;
  description?: string;
  placeholder?: string;
  value?: string;
  has_secret?: boolean;
  badge?: string;
  bool_value?: boolean;
  options?: FilterOption[];
  action_id?: string;
  button_label?: string;
  items?: SettingListItem[];
}

export interface SettingListItem {
  id: string;
  title: string;
  subtitle?: string;
  badge?: string;
  enabled?: boolean;
  has_toggle?: boolean;
  removable?: boolean;
}

/** Hook 可以同步返回，也可以返回 Promise。 */
export type Awaitable<T> = T | Promise<T>;

/** 脚本可以导出的全部 Hook，写成 export function，或放在 export default 的对象里。按 capabilities 导出需要的即可。 */
export interface PluginHooks {
  /** 频道随登录态等变化时才需要，不导出就用 manifest.json 的 channels。 */
  channels?(): Awaitable<ChannelSpec[]>;
  /**
   * 首页。首次 cursor 为空，之后是上次返回的 next_cursor。
   * 需要在 capabilities 声明 home。
   */
  homeFeed?(cursor: string): Awaitable<HomeFeed>;
  /**
   * 频道列表、分类筛选和搜索。
   * 需要在 capabilities 声明 catalog 或 search。
   */
  browseCatalog?(query: BrowseQuery): Awaitable<BrowsePage>;
  /**
   * 搜索联想。
   * 需要在 capabilities 声明 suggest。
   */
  suggest?(prefix: string): Awaitable<Suggestion[]>;
  /**
   * 竖屏连播列表，kind 为 short_feed 的频道也用它。
   * 需要在 capabilities 声明 short_drama。
   */
  shortDramaFeed?(sort: string, cursor: string, limit: number): Awaitable<ShortDramaFeed>;
  /**
   * 追剧日历。
   * 需要在 capabilities 声明 calendar。
   */
  watchCalendar?(kind: string): Awaitable<CalendarDay[]>;
  /**
   * 作品详情，variantId 是卡片的 id。
   * 需要在 capabilities 声明 detail。
   */
  detail?(variantId: string): Awaitable<WorkDetail>;
  /** 分页选集，也是阅读器和漫画的目录。 */
  episodes?(variantId: string, offset: number, limit: number): Awaitable<EpisodePage>;
  /** 一次返回全部选集，不导出时主程序用 episodes 翻页取全。 */
  allEpisodes?(variantId: string): Awaitable<EpisodeItem[]>;
  /** 列出一集的线路。 */
  resolveEpisode?(episodeToken: string): Awaitable<EpisodeResolve>;
  /** 解析 resolve_required 的线路。 */
  resolveLine?(ticket: string): Awaitable<LineOption>;
  /** 返回可以直接播放的地址。 */
  resolvePlayable?(episodeToken: string, preferredProviderId: string): Awaitable<ResolvedStream>;
  /**
   * 播客或音频节目的文字稿。
   * 需要在 capabilities 声明 transcript。
   */
  transcript?(episodeToken: string): Awaitable<Transcript>;
  /**
   * 弹幕。可以多次调用 emitBatch 先送出一部分；最后返回空数组时，以送出的为准。
   * 需要在 capabilities 声明 danmaku。
   */
  danmaku?(episodeId: string, emitBatch: (batch: DanmakuItem[]) => boolean | undefined, request: DanmakuRequest): Awaitable<DanmakuItem[]>;
  /**
   * AI 找片，emitDelta 逐段送出回答。
   * 需要在 capabilities 声明 ai_search。
   */
  aiSearch?(prompt: string, emitDelta: (text: string) => void): Awaitable<AISearchResult>;
  /** 当前登录状态。 */
  authStatus?(): Awaitable<AuthInfo>;
  /**
   * 用户粘贴的 Cookie。
   * 需要在 capabilities 声明 cookie_auth。
   */
  importCookie?(raw: string): Awaitable<void>;
  /** 退出登录。 */
  logout?(): Awaitable<void>;
  /**
   * 创建登录二维码。
   * 需要在 capabilities 声明 qr_login。
   */
  qrStart?(): Awaitable<QRSessionStart>;
  /**
   * 查询扫码状态。
   * 需要在 capabilities 声明 qr_login。
   */
  qrPoll?(sessionId: string): Awaitable<QRSessionPoll>;
  /**
   * 正文。itemId 为空时从上次读到的章节开始。
   * 需要在 capabilities 声明 reader。
   */
  readChapter?(bookId: string, itemId: string): Awaitable<ChapterContent>;
  /**
   * 保存阅读位置，参数逐个传入。
   * 需要在 capabilities 声明 reader。
   */
  saveChapterProgress?(bookId: string, itemId: string, paragraph: number, offset: number): Awaitable<void>;
  /**
   * 一章里的划线和想法。
   * 需要在 capabilities 声明 chapter_notes。
   * 能力 chapter_notes.v1，桌面 0.3.44 起，仅桌面端。其他端没有划线和想法入口，正文要能单独阅读。
   */
  chapterNotes?(bookId: string, itemId: string): Awaitable<ChapterNote[]>;
  /**
   * note 为空是划线，否则是想法。
   * 需要在 capabilities 声明 chapter_notes。
   * 能力 chapter_notes.v1，桌面 0.3.44 起，仅桌面端。其他端没有划线和想法入口，正文要能单独阅读。
   */
  addChapterNote?(bookId: string, itemId: string, paragraph: number, note: string): Awaitable<void>;
  /**
   * 删除划线或想法。
   * 需要在 capabilities 声明 chapter_notes。
   * 能力 chapter_notes.v1，桌面 0.3.44 起，仅桌面端。其他端没有划线和想法入口，正文要能单独阅读。
   */
  removeChapterNote?(noteId: string, thought: boolean): Awaitable<void>;
  /**
   * 一话漫画的全部图片。
   * 需要在 capabilities 声明 comic。
   */
  comicChapter?(bookId: string, chapterId: string): Awaitable<ComicChapter>;
  /**
   * 保存漫画阅读位置。
   * 需要在 capabilities 声明 comic。
   */
  saveComicProgress?(progress: ComicProgress): Awaitable<void>;
  /**
   * 评论。rootCommentId 不为空时返回这条评论的回复，放在 replies。avatarsLater 为 true 时可以先不带头像，用 avatars_cursor 补。
   * 需要在 capabilities 声明 comments。
   */
  comments?(workId: string, cursor: string, rootCommentId: string, replyCursor: string, avatarsLater: boolean): Awaitable<CommentsPage>;
  /**
   * 发表评论，targetCommentId 不为空时是回复。
   * 需要在 capabilities 声明 comment_post。
   */
  postComment?(workId: string, text: string, targetCommentId: string): Awaitable<CommentItem>;
  /**
   * 点赞、收藏、关注等，on 为 false 是取消。
   * 需要在 capabilities 声明 interact。
   */
  interact?(workId: string, action: InteractAction, on: boolean): Awaitable<void>;
  /** 用户的收藏夹，要和 collectToBoard 一起导出。 */
  collectionBoards?(): Awaitable<CollectionBoard[]>;
  /** 收藏到指定收藏夹。 */
  collectToBoard?(workId: string, boardId: string): Awaitable<void>;
  /** 返回拉取自建服务器图片所需的请求头（仅限用户配置的服务器来源）。 */
  imageHeaders?(rawUrl: string): Awaitable<Record<string, string>>;
  /** 站内表情：名字对应图片地址。 */
  emojis?(): Awaitable<Record<string, string>>;
  /** 用户主页的头部资料。 */
  userProfile?(userId: string): Awaitable<UserProfile>;
  /** 翻译帖子或评论，用户简介的 targetId 是 profile:<id>。 */
  translate?(targetId: string, destLang: string): Awaitable<PostTranslation>;
  /**
   * 插件设置页。
   * 需要在 capabilities 声明 settings。
   */
  settingsSchema?(): Awaitable<SettingsSchema>;
  /**
   * 设置页里的按钮和开关。
   * 需要在 capabilities 声明 settings。
   */
  callAction?(actionId: string, payload: Record<string, string>): Awaitable<ActionResult>;
  /**
   * 播放开始、进度、暂停和停止。
   * 需要在 capabilities 声明 play_progress。
   */
  reportPlayProgress?(event: PlayProgressEvent): Awaitable<void>;
  /**
   * 登录账号在站点上的观看记录，最近的在前。登录后和回到插件时并入本机的「继续观看」。
   * 需要在 capabilities 声明 play_progress。
   */
  watchHistory?(): Awaitable<WatchRecord[]>;
}

export interface HostConfig {
  baseUrl: string;
  proxyUrl: string;
  direct: boolean;
  /** manifest.json 里写了 network.userAgent 才有。 */
  userAgent?: string;
  hevcAudioProbe?: boolean;
  /** 能力 media.h5e，桌面 0.3.19 起，仅桌面端。其他端请改用不加密的线路。 */
  cctvH5E?: boolean;
}

export interface HostEnv {
  /** 主程序支持的接口版本，目前是 2。 */
  apiVersion: number;
  /** 应用版本，开发版可能为空。 */
  hostVersion: string;
  platform: HostPlatform;
  /** 当前平台支持的能力，按名字排序。 */
  features: HostFeature[];
}

/** 脚本里的全局对象 host。这些函数都是同步的。 */
export interface HostAPI {
  /** 当前网络配置。 */
  config(): HostConfig;
  /** 主程序的版本、平台和支持的能力。 */
  env(): HostEnv;
  /** 当前主程序是否支持某个能力，不认识的名字返回 false。 */
  supports(feature: HostFeature | (string & {})): boolean;
  hmacSHA256Hex(secret: string, message: string): string;
  sha256Hex(message: string): string;
  md5Hex(message: string): string;
  /**
   * 繁体转简体，不联网。
   * 能力 to_simplified.v1，桌面 0.3.41 起。
   */
  toSimplifiedChinese(text: string): string;
  /** 随机字节的十六进制，默认 16 字节，最多 4096。 */
  randomHex(bytes?: number): string;
  /** 各端统一的分集名，season 小于 0 表示未知。 */
  episodeLabel(season: number, number: number, name: string): string;
  /** 当前 Unix 毫秒。 */
  nowMillis(): number;
  /** 同步等待，最多 5 秒。 */
  sleepMillis(ms: number): void;
  /** 读取保存在本机的数据。 */
  kvGet(key: string): string | undefined;
  /** 保存到本机，null 或 undefined 是删除。 */
  kvSet(key: string, value: string | null | undefined): void;
  /** 读取内存缓存，没有时返回空字符串。load 为 true 时由本次调用负责加载，同时请求这个键的其他调用会等它结束；一次 Hook 只能用一回。 */
  cacheGet(key: string, load?: boolean): string;
  /** 写入内存缓存，最多 40 条；键为空时清空。 */
  cacheSet(key: string, value: string): void;
  /** 读取密码、令牌等。 */
  secretGet(key: string): string | undefined;
  /** 保存密码、令牌等，null 或 undefined 是删除。 */
  secretSet(key: string, value: string | null | undefined): void;
  secretDelete(key: string): void;
  /** 用户填写并已保存的服务器地址。 */
  configuredOrigins(): string[];
  /** 保存用户填写的服务器地址，需要 network.allowConfiguredOrigins。 */
  setConfiguredOrigins(origins: string[]): void;
  /** 临时放行待验证的地址，需要 network.allowConfiguredOrigins。 */
  setPendingOrigins(origins: string[]): void;
  clearPendingOrigins(): void;
  /** 发往该地址的 Cookie 请求头；网页登录的会话读不到，返回空字符串。 */
  getCookieHeader(url: string): string;
  /** 把 Cookie 存进插件会话，默认用于 network.baseUrl。 */
  importCookie(raw: string, targetUrl?: string): void;
  /** 清空插件会话的 Cookie。 */
  clearCookies(): void;
}

declare global {
  const host: HostAPI;
}

// 主程序内置的工具模块，直接 import，不用打进插件包。
// 本文件是模块，下面的声明要和一个同名的空声明合并才生效：在插件目录放一个
// 没有 import、export 的 kit.d.ts，每个用到的模块写一行，例如
//   declare module "mydouyin:kit/text" {}

declare module "mydouyin:kit/danmu" {
  export interface DanmakuItem {
    time_ms: number;
    text: string;
    color: number;
    mode: number;
  }
  export interface DanmakuTarget {
    title: string;
    /** 不写表示电影。 */
    episode?: { season: number; number: number };
    tmdbId?: string;
    /** 第二季起先按「片名 第N季」搜索。 */
    seasonInTitle?: boolean;
  }
  /** Emby 和 Jellyfin 条目里用来匹配弹幕的字段。 */
  export interface DanmakuMediaItem {
    Type?: string;
    Name?: string;
    SeriesName?: string;
    ParentIndexNumber?: number;
    IndexNumber?: number;
    ProviderIds?: Record<string, string>;
  }
  /** 按片名和集数匹配弹幕，找不到或接口出错时返回空数组。apiBase 为空时用弹弹play，也可以是自建 danmu_api 的地址；域名要在 network.allowedHosts 或用户填写的地址里。 */
  export function fetchDanmaku(apiBase: string, target: DanmakuTarget): Promise<DanmakuItem[]>;
  /** 同 fetchDanmaku，直接传 Emby 或 Jellyfin 的条目。 */
  export function fetchMediaItemDanmaku(apiBase: string, item: DanmakuMediaItem): Promise<DanmakuItem[]>;
}

declare module "mydouyin:kit/http" {
  export interface RetryOptions {
    /** 最多请求几次，默认 3。 */
    attempts?: number;
    /** 第一次重试前等多久，之后每次翻倍，默认 300 毫秒，单次最多 5 秒。 */
    delayMs?: number;
  }
  /** 同 fetch，遇到网络错误或 408、429、502、503、504 时等一会儿再试。init.signal 管全部尝试，超时或取消后不再重试。会重复发送请求，只用于读取。 */
  export function fetchWithRetry(url: string, init?: RequestInit, options?: RetryOptions): Promise<Response>;
  /** 整理用户填写的服务器地址：补上 http://，去掉末尾的斜杠。不能用的地址会抛出可以直接给用户看的错误。 */
  export function normalizeBaseUrl(raw: string): { baseUrl: string; origin: string };
  /** 整理后的地址，没填或不能用时返回 fallback。 */
  export function baseUrlOr(raw: string | undefined, fallback: string): string;
}

declare module "mydouyin:kit/text" {
  /** 解析 JSON，内容为空或格式不对时返回 null，不抛错。 */
  export function parseJSON<T>(raw: string | undefined | null): T | null;
  /** 还原 HTML/XML 实体，只还原一层；不认识的原样保留。 */
  export function decodeEntities(s: string): string;
  /** 把 HTML 片段变成纯文本：换行和段落变成换行符，其余标签去掉，实体还原。 */
  export function htmlToText(html: string): string;
}

declare module "mydouyin:kit/tmdb" {
  export interface TmdbConfig {
    /** v3 的 API Key 或 v4 的访问令牌。 */
    apiKey: string;
    /** 接口地址，为空时用官方的。 */
    apiBase?: string;
    timeoutMs?: number;
  }
  export interface TmdbItem {
    id: number;
    title?: string;
    name?: string;
    release_date?: string;
    first_air_date?: string;
    poster_path?: string;
    backdrop_path?: string;
    overview?: string;
    vote_average?: number;
    genres?: Array<{ name: string }>;
    production_countries?: Array<{ name: string }>;
    created_by?: Array<{ name: string }>;
    credits?: { cast?: Array<{ name: string }>; crew?: Array<{ name: string; job?: string }> };
  }
  export interface TmdbEnrichment {
    backdropUrl?: string;
    overview?: string;
    communityRating?: number;
    directors: string[];
    actors: string[];
  }
  /** Emby 和 Jellyfin 条目里决定要不要补全的字段。 */
  export interface TmdbMediaItem {
    Type?: string;
    Overview?: string;
    CommunityRating?: number;
    People?: unknown[];
    ProviderIds?: Record<string, string>;
    BackdropImageTags?: string[];
    ParentBackdropImageTags?: string[];
  }
  /** 请求 TMDB v3 接口，path 如 search/movie，默认要中文资料。HTTP 出错时抛错。 */
  export function tmdbGet<T>(cfg: TmdbConfig, path: string, params: Record<string, string>): Promise<T>;
  /** 影片或剧集的资料和演职员，保存在内存缓存里。没有密钥或请求失败时返回 null。 */
  export function tmdbDetail(cfg: TmdbConfig, kind: "movie" | "tv", id: string | number): Promise<TmdbItem | null>;
  /** 图片地址，size 如 w500、w1280。 */
  export function tmdbImage(path: string | undefined, size: string): string | undefined;
  /** 保留一位小数的评分，没有评分时是 undefined。 */
  export function tmdbScore(item: TmdbItem): number | undefined;
  /** 名字列表，去掉空的和重复的。 */
  export function tmdbNames(list: Array<{ name: string }> | undefined): string[];
  /** 导演和前 12 位演员，剧集没有导演时用主创。 */
  export function tmdbPeople(item: TmdbItem): { directors: string[]; actors: string[] };
  /** 给缺少背景图、简介、评分或演职员的 Emby、Jellyfin 条目查 TMDB 资料。资料齐全、条目没有 TMDB 编号或查不到时返回 null。 */
  export function enrichMediaItem(cfg: TmdbConfig, item: TmdbMediaItem): Promise<TmdbEnrichment | null>;
}
