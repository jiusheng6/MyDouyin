import type {
  BrowsePage,
  BrowseQuery,
  CatalogCard,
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

const USER_AGENT =
  "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36";
const DEFAULT_BASE_URL = "https://api.cntv.cn";

const EPG_TIMEOUT_MS = 6000;
const MASTER_TIMEOUT_MS = 4000;
const AUDIO_PROBE_TIMEOUT_MS = 3000;
const EPG_CACHE_TTL_MS = 5 * 60 * 1000;
const PROBE_CDN_COUNT = 3;
const MAX_VIDEO_LINES = 8;

type Category =
  | "news"
  | "ent"
  | "sports"
  | "doc"
  | "kids"
  | "intl"
  | "uhd"
  | "weishi"
  | "gd"
  | "radio";

type SourceKind = "cntv" | "ysp" | "weishi" | "gdtv" | "gdradio";

interface ChannelDef {
  slug: string;
  name: string;
  num: string;
  cat: Category;
  keywords: string[];
  source?: SourceKind;
  pid?: string;
  streamId?: string;
  gdPk?: number;
  logo?: string;
  group?: string;
}

interface RawYspChannel {
  pid: string;
  channelName: string;
  streamId: string;
  tvLogo: string;
  channelType?: string;
  isVip?: boolean;
}

interface RawGdtvChannel {
  pk: number;
  name: string;
  avatarUrl: string;
  radio: boolean;
  keywords?: string[];
}

const CATEGORY_LABELS: Record<Category, string> = {
  news: "综合新闻",
  ent: "综艺影视",
  sports: "体育",
  doc: "纪实科教",
  kids: "少儿",
  intl: "国际",
  uhd: "超高清",
  weishi: "全国卫视",
  gd: "广东地方台",
  radio: "广东广播",
};

const CHANNELS: ChannelDef[] = [
  { slug: "cctv1", name: "CCTV-1 综合", num: "CCTV-1", cat: "news", keywords: ["综合", "新闻", "1"] },
  { slug: "cctv2", name: "CCTV-2 财经", num: "CCTV-2", cat: "news", keywords: ["财经", "经济", "2"] },
  { slug: "cctv3", name: "CCTV-3 综艺", num: "CCTV-3", cat: "ent", keywords: ["综艺", "3"] },
  { slug: "cctv4", name: "CCTV-4 中文国际（亚）", num: "CCTV-4", cat: "intl", keywords: ["中文国际", "国际", "亚洲", "4"] },
  { slug: "cctv5", name: "CCTV-5 体育", num: "CCTV-5", cat: "sports", keywords: ["体育", "5"] },
  { slug: "cctv5plus", name: "CCTV-5+ 体育赛事", num: "CCTV-5+", cat: "sports", keywords: ["体育赛事", "体育", "5+", "5plus"] },
  { slug: "cctv6", name: "CCTV-6 电影", num: "CCTV-6", cat: "ent", keywords: ["电影", "6"] },
  { slug: "cctv7", name: "CCTV-7 国防军事", num: "CCTV-7", cat: "doc", keywords: ["国防军事", "军事", "国防", "7"] },
  { slug: "cctv8", name: "CCTV-8 电视剧", num: "CCTV-8", cat: "ent", keywords: ["电视剧", "8"] },
  { slug: "cctvjilu", name: "CCTV-9 纪录", num: "CCTV-9", cat: "doc", keywords: ["纪录", "纪录片", "纪实", "9", "jilu"] },
  { slug: "cctv10", name: "CCTV-10 科教", num: "CCTV-10", cat: "doc", keywords: ["科教", "科学", "10"] },
  { slug: "cctv11", name: "CCTV-11 戏曲", num: "CCTV-11", cat: "ent", keywords: ["戏曲", "11"] },
  { slug: "cctv12", name: "CCTV-12 社会与法", num: "CCTV-12", cat: "doc", keywords: ["社会与法", "法治", "12"] },
  { slug: "cctv13", name: "CCTV-13 新闻", num: "CCTV-13", cat: "news", keywords: ["新闻", "13"] },
  { slug: "cctvchild", name: "CCTV-14 少儿", num: "CCTV-14", cat: "kids", keywords: ["少儿", "儿童", "14", "child"] },
  { slug: "cctv15", name: "CCTV-15 音乐", num: "CCTV-15", cat: "ent", keywords: ["音乐", "15"] },
  { slug: "cctv16", name: "CCTV-16 奥林匹克", num: "CCTV-16", cat: "sports", keywords: ["奥林匹克", "奥运", "体育", "16"] },
  { slug: "cctv17", name: "CCTV-17 农业农村", num: "CCTV-17", cat: "doc", keywords: ["农业农村", "农业", "农村", "17"] },
  { slug: "cctveurope", name: "CCTV-4 中文国际（欧）", num: "CCTV-4 欧洲", cat: "intl", keywords: ["中文国际", "国际", "欧洲", "europe"] },
  { slug: "cctvamerica", name: "CCTV-4 中文国际（美）", num: "CCTV-4 美洲", cat: "intl", keywords: ["中文国际", "国际", "美洲", "america"] },
  { slug: "cctv4k", name: "CCTV-4K 超高清", num: "CCTV-4K", cat: "uhd", keywords: ["超高清", "4k", "uhd"] },
];

const CHANNEL_BY_SLUG = new Map<string, ChannelDef>(CHANNELS.map((c) => [c.slug, c]));

// 央视频官方 TV 页非 VIP 频道快照（接口失败时兜底；运行时会拉取官方 page 接口刷新）
const YSP_PID_TO_CNTV_SLUG: Record<string, string> = {
  "600001859": "cctv1",
  "600001800": "cctv2",
  "600001801": "cctv3",
  "600001814": "cctv4",
  "600001818": "cctv5",
  "600001817": "cctv5plus",
  "600001802": "cctv6",
  "600004092": "cctv7",
  "600001803": "cctv8",
  "600004078": "cctvjilu",
  "600001805": "cctv10",
  "600001806": "cctv11",
  "600001807": "cctv12",
  "600001811": "cctv13",
  "600001809": "cctvchild",
  "600001815": "cctv15",
  "600098637": "cctv16",
  "600001810": "cctv17",
  "600002264": "cctv4k"
};

const YSP_CNTV_STREAM_FALLBACK: Record<string, { pid: string; streamId: string }> = {
  cctv1: { pid: "600001859", streamId: "2024078201" },
  cctv2: { pid: "600001800", streamId: "2024075401" },
  cctv3: { pid: "600001801", streamId: "2024068501" },
  cctv4: { pid: "600001814", streamId: "2029797101" },
  cctv5: { pid: "600001818", streamId: "2024078401" },
  cctv5plus: { pid: "600001817", streamId: "2024078001" },
  cctv6: { pid: "600001802", streamId: "2030868901" },
  cctv7: { pid: "600004092", streamId: "2024072001" },
  cctv8: { pid: "600001803", streamId: "2029793001" },
  cctvjilu: { pid: "600004078", streamId: "2024078601" },
  cctv10: { pid: "600001805", streamId: "2024078701" },
  cctv11: { pid: "600001806", streamId: "2027248701" },
  cctv12: { pid: "600001807", streamId: "2027248801" },
  cctv13: { pid: "600001811", streamId: "2029797201" },
  cctvchild: { pid: "600001809", streamId: "2027248901" },
  cctv15: { pid: "600001815", streamId: "2027249001" },
  cctv16: { pid: "600098637", streamId: "2027249101" },
  cctv17: { pid: "600001810", streamId: "2027249401" },
  cctv4k: { pid: "600002264", streamId: "2029810301" },
};

const YSP_EXTRA_META: Record<string, { name: string; num: string; cat: "intl" | "uhd" }> = {
  "600099502": {
    "name": "CCTV-16 4K 超高清",
    "num": "CCTV-16 4K",
    "cat": "uhd"
  },
  "600156816": {
    "name": "CCTV-8K 超高清",
    "num": "CCTV-8K",
    "cat": "uhd"
  },
  "600014550": {
    "name": "CGTN 英语频道",
    "num": "CGTN",
    "cat": "intl"
  },
  "600084704": {
    "name": "CGTN 法语频道",
    "num": "CGTN 法语",
    "cat": "intl"
  },
  "600084758": {
    "name": "CGTN 俄语频道",
    "num": "CGTN 俄语",
    "cat": "intl"
  },
  "600084782": {
    "name": "CGTN 阿拉伯语频道",
    "num": "CGTN 阿语",
    "cat": "intl"
  },
  "600084744": {
    "name": "CGTN 西班牙语频道",
    "num": "CGTN 西语",
    "cat": "intl"
  },
  "600084781": {
    "name": "CGTN 外语纪录频道",
    "num": "CGTN 纪录",
    "cat": "intl"
  }
};

const YSP_RAW_FALLBACK: RawYspChannel[] = [
  {
    "pid": "600099502",
    "channelName": "CCTV16(4K）",
    "streamId": "2027249301",
    "tvLogo": "https://resources.yangshipin.cn/assets/oms/image/202306/53793fa7bacd3a93ff6dc5d2758418985e1f952a316c335d663b572d8bdcd74d.png?imageMogr2/format/webp",
    "channelType": "yangshi",
    "isVip": false
  },
  {
    "pid": "600156816",
    "channelName": "CCTV8K",
    "streamId": "2026774101",
    "tvLogo": "https://resources.yangshipin.cn/assets/oms/image/202503/df543dd2e337be8bf6aa06342d8d790992f7ae47b89403606253436e40409031.png?imageMogr2/format/webp",
    "channelType": "yangshi",
    "isVip": false
  },
  {
    "pid": "600014550",
    "channelName": "CGTN",
    "streamId": "2024181701",
    "tvLogo": "https://resources.yangshipin.cn/assets/oms/image/202306/a72dff758ca1c17cd0ecc8cedc11b893d208f409d5e6302faa0e9d298848abc3.png?imageMogr2/format/webp",
    "channelType": "yangshi",
    "isVip": false
  },
  {
    "pid": "600084704",
    "channelName": "CGTN法语频道",
    "streamId": "2024181801",
    "tvLogo": "https://resources.yangshipin.cn/assets/oms/image/202306/a8d0046a47433d952bf6ed17062deb8bd2184ba9aec0f7781df6bf9487a3ffcf.png?imageMogr2/format/webp",
    "channelType": "yangshi",
    "isVip": false
  },
  {
    "pid": "600084758",
    "channelName": "CGTN俄语频道",
    "streamId": "2024181901",
    "tvLogo": "https://resources.yangshipin.cn/assets/oms/image/202306/bf0a820893cbaf20dd0333e27042e1ef9c8806e5b602b6a8c95af399db0bc77a.png?imageMogr2/format/webp",
    "channelType": "yangshi",
    "isVip": false
  },
  {
    "pid": "600084782",
    "channelName": "CGTN阿拉伯语频道",
    "streamId": "2024182001",
    "tvLogo": "https://resources.yangshipin.cn/assets/oms/image/202306/2e44e2aa3e7a1cedf07fd0ae59fe69e86a60a2632660a006e3e9e7397b2d107e.png?imageMogr2/format/webp",
    "channelType": "yangshi",
    "isVip": false
  },
  {
    "pid": "600084744",
    "channelName": "CGTN西班牙语频道",
    "streamId": "2024182101",
    "tvLogo": "https://resources.yangshipin.cn/assets/oms/image/202309/7c337e3dbe64402ec7e4678a619a4a6d95144e42f35161181ff78e143b7cf67a.png?imageMogr2/format/webp",
    "channelType": "yangshi",
    "isVip": false
  },
  {
    "pid": "600084781",
    "channelName": "CGTN外语纪录频道",
    "streamId": "2024182301",
    "tvLogo": "https://resources.yangshipin.cn/assets/oms/image/202309/74d3ac436a7e374879578de1d87a941fbf566d39d5632b027c5097891ed32bd5.png?imageMogr2/format/webp",
    "channelType": "yangshi",
    "isVip": false
  },
  {
    "pid": "600002309",
    "channelName": "北京卫视",
    "streamId": "2024052703",
    "tvLogo": "https://resources.yangshipin.cn/assets/oms/image/202306/f4f23633c578beea49a3841d88d3490100f029ee349059fa532869db889872c5.png?imageMogr2/format/webp",
    "channelType": "weishi",
    "isVip": false
  },
  {
    "pid": "600002521",
    "channelName": "江苏卫视",
    "streamId": "2024171103",
    "tvLogo": "https://resources.yangshipin.cn/assets/oms/image/202306/380ad685c0c1d5b2c902246b8d2df6d3f9b45e2837abcfe493075bbded597a31.png?imageMogr2/format/webp",
    "channelType": "weishi",
    "isVip": false
  },
  {
    "pid": "600002483",
    "channelName": "东方卫视",
    "streamId": "2024054503",
    "tvLogo": "https://resources.yangshipin.cn/assets/oms/image/202306/9bd372ca292a82ce3aa08772b07efc4af1f85c21d1f268ea33440c49e9a0a488.png?imageMogr2/format/webp",
    "channelType": "weishi",
    "isVip": false
  },
  {
    "pid": "600002520",
    "channelName": "浙江卫视",
    "streamId": "2024054703",
    "tvLogo": "https://resources.yangshipin.cn/assets/oms/image/202306/a66c836bd98ba3e41a2e9a570d4b9c50dedc6839e9de333e2e78212ad505f37e.png?imageMogr2/format/webp",
    "channelType": "weishi",
    "isVip": false
  },
  {
    "pid": "600002475",
    "channelName": "湖南卫视",
    "streamId": "2024054803",
    "tvLogo": "https://resources.yangshipin.cn/assets/oms/image/202306/4120e89d3079d08aa17d382f69a2308ec70839b278367763c34a34666c75cb88.png?imageMogr2/format/webp",
    "channelType": "weishi",
    "isVip": false
  },
  {
    "pid": "600002508",
    "channelName": "湖北卫视",
    "streamId": "2024171203",
    "tvLogo": "https://resources.yangshipin.cn/assets/oms/image/202306/7a6be5a2bb1dc53a945c016ff1f525dc4a84c51db371c15c89aa55404b0ba784.png?imageMogr2/format/webp",
    "channelType": "weishi",
    "isVip": false
  },
  {
    "pid": "600002485",
    "channelName": "广东卫视",
    "streamId": "2024060903",
    "tvLogo": "https://resources.yangshipin.cn/assets/oms/image/202306/28886880a4dc0f06fb7e0a528a1def0591d61a65870e29176ede0cc92033bbfd.png?imageMogr2/format/webp",
    "channelType": "weishi",
    "isVip": false
  },
  {
    "pid": "600002509",
    "channelName": "广西卫视",
    "streamId": "2024060703",
    "tvLogo": "https://resources.yangshipin.cn/assets/oms/image/202306/54b7e97cb816bb223fe05f3fc44da2c7820eb66e8550c19d23100f2c414ecc38.png?imageMogr2/format/webp",
    "channelType": "weishi",
    "isVip": false
  },
  {
    "pid": "610007058",
    "channelName": "吉林卫视",
    "streamId": "2051219401",
    "tvLogo": "https://resources.yangshipin.cn/assets/oms/image/202411/cfe6b0f01c7e381471b774f5a9f615e1bb70b946ad658da9ed6fcae28d752881.png?imageMogr2/format/webp",
    "channelType": "weishi",
    "isVip": false
  },
  {
    "pid": "600002498",
    "channelName": "黑龙江卫视",
    "streamId": "2029797003",
    "tvLogo": "https://resources.yangshipin.cn/assets/oms/image/202306/d8273ae9be698ce2db21f5b886ecac95a73429593f93713c60ed8c12c38bf0d3.png?imageMogr2/format/webp",
    "channelType": "weishi",
    "isVip": false
  },
  {
    "pid": "600002506",
    "channelName": "海南卫视",
    "streamId": "2024055603",
    "tvLogo": "https://resources.yangshipin.cn/assets/oms/image/202306/6e060391fde0469801fc3d84dbf204b4f8d650d251f17d7595a6964c0bb99e81.png?imageMogr2/format/webp",
    "channelType": "weishi",
    "isVip": false
  },
  {
    "pid": "600002531",
    "channelName": "重庆卫视",
    "streamId": "2024061103",
    "tvLogo": "https://resources.yangshipin.cn/assets/oms/image/202306/657651f411de2673d1770d9a78b44c1265704f7468cc41d4be7f51d630768494.png?imageMogr2/format/webp",
    "channelType": "weishi",
    "isVip": false
  },
  {
    "pid": "600002481",
    "channelName": "深圳卫视",
    "streamId": "2024061303",
    "tvLogo": "https://resources.yangshipin.cn/assets/oms/image/202306/d59fec04c902e3581c617136d02d4b9b8c4cbe64272781ddd3525e80c823edb7.png?imageMogr2/format/webp",
    "channelType": "weishi",
    "isVip": false
  },
  {
    "pid": "600002516",
    "channelName": "四川卫视",
    "streamId": "2024061403",
    "tvLogo": "https://resources.yangshipin.cn/assets/oms/image/202306/3276a414ae0eaa0f116f2045cd913367967d0c7c1e978e8621ac3879436c6ed7.png?imageMogr2/format/webp",
    "channelType": "weishi",
    "isVip": false
  },
  {
    "pid": "600002525",
    "channelName": "河南卫视",
    "streamId": "2029797303",
    "tvLogo": "https://resources.yangshipin.cn/assets/oms/image/202306/74925962148a6d31c85808b6cd4e444c2a54bab393d2c5fc85e960b50e22fa86.png?imageMogr2/format/webp",
    "channelType": "weishi",
    "isVip": false
  },
  {
    "pid": "600002484",
    "channelName": "福建东南卫视",
    "streamId": "2024061503",
    "tvLogo": "https://resources.yangshipin.cn/assets/oms/image/202306/3208fe6564a293c21b711333fb3edb05bb5b406cff840573c9a8d839680a1579.png?imageMogr2/format/webp",
    "channelType": "weishi",
    "isVip": false
  },
  {
    "pid": "600190402",
    "channelName": "云南卫视",
    "streamId": "2051121303",
    "tvLogo": "https://resources.yangshipin.cn/assets/oms/image/202411/907600c544719ffdaa6b6fa177d91b530dc9ce38e3dfd43a14ea7c805a7df97d.png?imageMogr2/format/webp",
    "channelType": "weishi",
    "isVip": false
  },
  {
    "pid": "600002490",
    "channelName": "贵州卫视",
    "streamId": "2024061603",
    "tvLogo": "https://resources.yangshipin.cn/assets/oms/image/202306/4eb45f4781d33d872af027dc01c941559aab55667dd99cc5c22bef7037807b13.png?imageMogr2/format/webp",
    "channelType": "weishi",
    "isVip": false
  },
  {
    "pid": "600002503",
    "channelName": "江西卫视",
    "streamId": "2024061703",
    "tvLogo": "https://resources.yangshipin.cn/assets/oms/image/202306/3c760d0d00463855890e8a1864ea4a6b6dd66b90c29b4ac714a4b17c16519871.png?imageMogr2/format/webp",
    "channelType": "weishi",
    "isVip": false
  },
  {
    "pid": "600002505",
    "channelName": "辽宁卫视",
    "streamId": "2024171303",
    "tvLogo": "https://resources.yangshipin.cn/assets/oms/image/202306/ac4ed6058a87c101ae7147ebc38905d0cae047fb73fd277ee5049b84f52bda36.png?imageMogr2/format/webp",
    "channelType": "weishi",
    "isVip": false
  },
  {
    "pid": "600002532",
    "channelName": "安徽卫视",
    "streamId": "2024171403",
    "tvLogo": "https://resources.yangshipin.cn/assets/oms/image/202306/f35fa04b51b1ee4984b03578b65403570868ebca03c6c01e11b097f999a58d9b.png?imageMogr2/format/webp",
    "channelType": "weishi",
    "isVip": false
  },
  {
    "pid": "600002493",
    "channelName": "河北卫视",
    "streamId": "2024171503",
    "tvLogo": "https://resources.yangshipin.cn/assets/oms/image/202306/d545becdc81c60197b08c7f47380705e4665ed3fe55efc8b855e486f6e655378.png?imageMogr2/format/webp",
    "channelType": "weishi",
    "isVip": false
  },
  {
    "pid": "600002513",
    "channelName": "山东卫视",
    "streamId": "2029787903",
    "tvLogo": "https://resources.yangshipin.cn/assets/oms/image/202306/22d403f07a7cf5410b3ad3ddb65a11aa229a32475fac213f5344c9f0ec330ca1.png?imageMogr2/format/webp",
    "channelType": "weishi",
    "isVip": false
  },
  {
    "pid": "600152137",
    "channelName": "天津卫视",
    "streamId": "2019927003",
    "tvLogo": "https://resources.yangshipin.cn/assets/oms/image/202411/2642bf96eaf49fdc6b08db2cf6a3d8a7c30824bbcc199985e70e8b8846c5d14d.png?imageMogr2/format/webp",
    "channelType": "weishi",
    "isVip": false
  },
  {
    "pid": "600171827",
    "channelName": "中国教育电视台1频道",
    "streamId": "2022823801",
    "tvLogo": "https://resources.yangshipin.cn/assets/oms/image/202412/2b9301a4795c7f23b7ec7ed651d8c7df002ce8c608168970485999b03d29f783.png?imageMogr2/format/webp",
    "channelType": "weishi",
    "isVip": false
  },
  {
    "pid": "600152138",
    "channelName": "新疆卫视",
    "streamId": "2050898603",
    "tvLogo": "https://resources.yangshipin.cn/assets/oms/image/202412/005fd504f809ab28ec8cdd5d34d3886f0611ddefa20ebcc0f3f7dc176ad528c7.png?imageMogr2/format/webp",
    "channelType": "weishi",
    "isVip": false
  }
];

const GDTV_RAW_FALLBACK: RawGdtvChannel[] = [
  {
    "pk": 43,
    "name": "广东卫视",
    "avatarUrl": "https://img.gdtv.cn/image/202212/0.922000490569147761fbecf64d4705c1fOSS1670410666.png",
    "radio": false,
    "keywords": [
      "广东卫视",
      "荔枝网"
    ]
  },
  {
    "pk": 44,
    "name": "广东珠江",
    "avatarUrl": "https://img.gdtv.cn/image/202010/0.267579252589195161fbecf64d4705c1fOSS1603767828.png",
    "radio": false,
    "keywords": [
      "珠江"
    ]
  },
  {
    "pk": 45,
    "name": "广东新闻",
    "avatarUrl": "https://img.gdtv.cn/image/202010/0.2667524506857079681fbecf64d4705c1fOSS1603767886.png",
    "radio": false,
    "keywords": [
      "新闻"
    ]
  },
  {
    "pk": 48,
    "name": "广东民生",
    "avatarUrl": "https://img.gdtv.cn/image/202010/0.5965555343297448101fbecf64d4705c1fOSS1603767991.png",
    "radio": false,
    "keywords": [
      "民生"
    ]
  },
  {
    "pk": 47,
    "name": "广东体育",
    "avatarUrl": "https://img.gdtv.cn/image/202010/0.20912682116751147121fbecf64d4705c1fOSS1603768039.png",
    "radio": false,
    "keywords": [
      "体育"
    ]
  },
  {
    "pk": 51,
    "name": "大湾区卫视",
    "avatarUrl": "https://img.gdtv.cn/image/202212/0.04559548741050467651fbecf64d4705c1fOSS1670410624.png",
    "radio": false,
    "keywords": [
      "大湾区"
    ]
  },
  {
    "pk": 46,
    "name": "大湾区卫视（海外版）",
    "avatarUrl": "https://img.gdtv.cn/image/202010/0.23111170517279023101fbecf64d4705c1fOSS1603782647.png",
    "radio": false,
    "keywords": [
      "大湾区",
      "海外"
    ]
  },
  {
    "pk": 53,
    "name": "广东影视",
    "avatarUrl": "https://img.gdtv.cn/image/202010/0.0446282923007013161fbecf64d4705c1fOSS1603782530.png",
    "radio": false,
    "keywords": [
      "影视"
    ]
  },
  {
    "pk": 16,
    "name": "4K超高清",
    "avatarUrl": "https://img.gdtv.cn/image/202010/0.80278120101302281fbecf64d4705c1fOSS1603782584.png",
    "radio": false,
    "keywords": [
      "4k",
      "超高清"
    ]
  },
  {
    "pk": 54,
    "name": "广东少儿",
    "avatarUrl": "https://img.gdtv.cn/image/202010/0.30337141509040366121fbecf64d4705c1fOSS1603782684.png",
    "radio": false,
    "keywords": [
      "少儿"
    ]
  },
  {
    "pk": 66,
    "name": "嘉佳卡通",
    "avatarUrl": "https://img.gdtv.cn/image/202010/0.6444330962711713141fbecf64d4705c1fOSS1603782736.png",
    "radio": false,
    "keywords": [
      "卡通"
    ]
  },
  {
    "pk": 42,
    "name": "南方购物",
    "avatarUrl": "https://img.gdtv.cn/image/202006/0.102422542692707452328338108b1d6285eOSS1592469891.png",
    "radio": false,
    "keywords": [
      "购物"
    ]
  },
  {
    "pk": 15,
    "name": "岭南戏曲",
    "avatarUrl": "https://img.gdtv.cn/image/202006/0.016213818872562682428338108b1d6285eOSS1592469914.png",
    "radio": false,
    "keywords": [
      "戏曲"
    ]
  },
  {
    "pk": 74,
    "name": "广东移动",
    "avatarUrl": "https://img.gdtv.cn/image/202006/0.54017749556451132828338108b1d6285eOSS1592469988.png",
    "radio": false,
    "keywords": [
      "移动"
    ]
  },
  {
    "pk": 100,
    "name": "广东台经典剧",
    "avatarUrl": "https://img.gdtv.cn/image/202202/0.30697027433555623604a2079f14175dOSS1645519639.jpg",
    "radio": false,
    "keywords": [
      "经典剧"
    ]
  },
  {
    "pk": 94,
    "name": "纪录片",
    "avatarUrl": "https://img.gdtv.cn/image/202206/0.822271795481626523604a2079f14175dOSS1655194280.jpg",
    "radio": false,
    "keywords": [
      "纪录"
    ]
  },
  {
    "pk": 99,
    "name": "健康",
    "avatarUrl": "https://img.gdtv.cn/image/202202/0.178045607722976174b9f2d3e76e358bedOSS1645085153.png",
    "radio": false,
    "keywords": [
      "健康"
    ]
  },
  {
    "pk": 102,
    "name": "GRTN生活",
    "avatarUrl": "https://img.gdtv.cn/image/202608/0.29335022560898566d4ccb20274272f64OSS1786593646.jpg",
    "radio": false,
    "keywords": [
      "生活"
    ]
  },
  {
    "pk": 85,
    "name": "广东新闻广播",
    "avatarUrl": "https://img.gdtv.cn/image/202109/0.03748908070393519628f4c932fb282e942OSS1630576729.png",
    "radio": true,
    "keywords": [
      "广东新闻广播",
      "广播",
      "电台"
    ]
  },
  {
    "pk": 86,
    "name": "珠江经济台",
    "avatarUrl": "https://img.gdtv.cn/image/202109/0.986862757622444235b2e2f050a9656a6OSS1630576753.png",
    "radio": true,
    "keywords": [
      "珠江经济台",
      "广播",
      "电台"
    ]
  },
  {
    "pk": 87,
    "name": "音乐之声",
    "avatarUrl": "https://img.gdtv.cn/image/202109/0.070466864478565984968adb1bd6e36150OSS1630576772.png",
    "radio": true,
    "keywords": [
      "音乐之声",
      "广播",
      "电台"
    ]
  },
  {
    "pk": 88,
    "name": "交通之声",
    "avatarUrl": "https://img.gdtv.cn/image/202109/0.341386404726067965bdf60610018fcd28OSS1630576805.png",
    "radio": true,
    "keywords": [
      "交通之声",
      "广播",
      "电台"
    ]
  },
  {
    "pk": 89,
    "name": "南方生活广播",
    "avatarUrl": "https://img.gdtv.cn/image/202109/0.347007050052199346962facdf2fb76b18OSS1630576824.png",
    "radio": true,
    "keywords": [
      "南方生活广播",
      "广播",
      "电台"
    ]
  },
  {
    "pk": 90,
    "name": "城市之声",
    "avatarUrl": "https://img.gdtv.cn/image/202109/0.89328466873512957d2d2703823dd0bf4OSS1630576843.png",
    "radio": true,
    "keywords": [
      "城市之声",
      "广播",
      "电台"
    ]
  },
  {
    "pk": 92,
    "name": "文体广播",
    "avatarUrl": "https://img.gdtv.cn/image/202201/0.4995974945324668277b68d27b6fdba30OSS1641366683.png",
    "radio": true,
    "keywords": [
      "文体广播",
      "广播",
      "电台"
    ]
  },
  {
    "pk": 98,
    "name": "珠江之声",
    "avatarUrl": "https://img.gdtv.cn/image/202207/0.3688465326182399628fecbb57443fd98cOSS1659056772.png",
    "radio": true,
    "keywords": [
      "珠江之声",
      "广播",
      "电台"
    ]
  }
];


const HOT_SLUGS = ["cctv1", "cctv13", "cctv5", "cctv6", "cctv3", "cctv8"];

const SHELF_DEFS: Array<{ id: string; title: string; subtitle: string; slugs: string[] }> = [
  {
    id: "hot",
    title: "热门频道",
    subtitle: "央视旗舰频道正在直播",
    slugs: HOT_SLUGS,
  },
  {
    id: "news",
    title: "综合新闻",
    subtitle: "CCTV-1 / CCTV-2 / CCTV-13 综合与资讯直播",
    slugs: CHANNELS.filter((c) => c.cat === "news").map((c) => c.slug),
  },
  {
    id: "ent",
    title: "综艺影视",
    subtitle: "综艺、电影、电视剧、戏曲与音乐频道",
    slugs: CHANNELS.filter((c) => c.cat === "ent").map((c) => c.slug),
  },
  {
    id: "sports",
    title: "体育",
    subtitle: "CCTV-5 / CCTV-5+ / CCTV-16 赛事直播",
    slugs: CHANNELS.filter((c) => c.cat === "sports").map((c) => c.slug),
  },
  {
    id: "doc",
    title: "纪实科教",
    subtitle: "纪录、科教、国防军事、社会与法、农业农村",
    slugs: CHANNELS.filter((c) => c.cat === "doc").map((c) => c.slug),
  },
  {
    id: "kids_intl_uhd",
    title: "少儿 · 国际 · 超高清",
    subtitle: "CCTV-14 少儿、中文国际欧洲美洲版与 CCTV-4K",
    slugs: CHANNELS.filter((c) => c.cat === "kids" || c.cat === "intl" || c.cat === "uhd").map(
      (c) => c.slug
    ),
  },
];

interface CdnDef {
  id: string;
  name: string;
  host: string;
  hostSuffix: string;
}

const CDN_DEFS: CdnDef[] = [
  { id: "txy", name: "腾讯云", host: "ldncctvwbcdtxy.liveplay.myqcloud.com", hostSuffix: "txy.liveplay.myqcloud.com" },
  { id: "ks", name: "金山云", host: "ldncctvwbcdks.v.kcdnvip.com", hostSuffix: "ks.v.kcdnvip.com" },
  { id: "ali", name: "阿里云", host: "ldncctvwbcdali.v.myalicdn.com", hostSuffix: "ali.v.myalicdn.com" },
  { id: "wsc", name: "网宿", host: "ldncctvwbcdcnc.v.wscdns.com", hostSuffix: "cnc.v.wscdns.com" },
  { id: "byte", name: "火山引擎", host: "ldncctvwbcdbyte.volcfcdn.com", hostSuffix: "byte.volcfcdn.com" },
  { id: "bd", name: "百度云", host: "ldncctvwbcdbd.a.bdydns.com", hostSuffix: "bd.a.bdydns.com" },
];

interface CntvVdnTarget {
  ack: boolean;
  prefix: string;      // e.g. "ldncctvwbcd", "ldocctvwbcd", "ldcctvwbcd"
  streamPath: string;  // e.g. "cdrmldcctveurope_1", "cdrmldcctv9_1"
  preferredCdnId: string;
  hls2Url: string;
  audioUrl: string;
  fetchedAt: number;
}

const CNTV_VDN_TTL_MS = 10 * 60 * 1000;
const cntvVdnCache = new Map<string, CntvVdnTarget>();

async function fetchCntvVdnTarget(slug: string): Promise<CntvVdnTarget | null> {
  if (isTestFixture()) return null;
  const hit = cntvVdnCache.get(slug);
  if (hit && Date.now() - hit.fetchedAt < CNTV_VDN_TTL_MS) return hit;
  try {
    const url = `https://vdn.live.cntv.cn/api2/liveHtml5.do?channel=pw://cctv_p2p_hd${encodeURIComponent(slug)}&client=html5`;
    const resp = await fetchWithTimeout(
      url,
      { method: "GET", headers: { "User-Agent": USER_AGENT, Referer: "https://tv.cctv.com/" } },
      MASTER_TIMEOUT_MS
    );
    if (!resp.ok) return null;
    const txt = await resp.text();
    const s = txt.indexOf("{");
    const e = txt.lastIndexOf("}");
    if (s < 0 || e <= s) return null;
    const data = JSON.parse(txt.slice(s, e + 1));
    const ack = String(data?.ack || "").toLowerCase() === "yes";
    const hls2 = String(data?.hls_url?.hls2 || "").trim();
    const hls6 = String(data?.hls_url?.hls6 || "").trim();
    let prefix = "";
    let streamPath = "";
    let preferredCdnId = "";
    if (hls2) {
      try {
        const u = new URL(hls2);
        const m = /^\/(ld[no]?cctvwbcd)\/(cdrmld[^/]+_1)\/index\.m3u8/i.exec(u.pathname);
        if (m) {
          prefix = m[1].toLowerCase();
          streamPath = m[2];
        }
        const hostLow = u.hostname.toLowerCase();
        for (const cdn of CDN_DEFS) {
          if (hostLow.endsWith(cdn.hostSuffix)) {
            preferredCdnId = cdn.id;
            break;
          }
        }
      } catch {
        // ignore URL parse error
      }
    }
    const target: CntvVdnTarget = {
      ack,
      prefix,
      streamPath,
      preferredCdnId,
      hls2Url: hls2,
      audioUrl: hls6,
      fetchedAt: Date.now(),
    };
    cntvVdnCache.set(slug, target);
    return target;
  } catch {
    return null;
  }
}

const POSTER_HOST = "piccpndali.v.myalicdn.com";
const AUDIO_HOST = "piccpndali.v.myalicdn.com";

interface EpgProgram {
  title: string;
  startTime: number;
  endTime: number;
  showTime: string;
}

interface EpgInfo {
  isLive: string;
  channelName: string;
  list: EpgProgram[];
}

interface EpgCacheEntry {
  info: EpgInfo;
  fetchedAt: number;
}

const epgCache = new Map<string, EpgCacheEntry>();

function isTestFixture(): boolean {
  const base = (host.config().baseUrl || "").trim().replace(/\/+$/, "");
  return base !== "" && base !== DEFAULT_BASE_URL;
}

function apiBase(): string {
  const base = (host.config().baseUrl || "").trim().replace(/\/+$/, "");
  return base !== "" ? base : DEFAULT_BASE_URL;
}

// 测试钩子：host.config().baseUrl 默认是 https://api.cntv.cn（生产）。测试把它指向
// httptest fixture 后，EPG 仍走 <base>/epg/getEpgInfoByChannelNew，而 CDN 播放列表与
// 伴音、海报 URL 全部改写为同一 fixture 源站下的确定性路径：
//   视频 master:  <base>/cdn/<cdnId>/ldncctvwbcd/cdrmld<slug>_1/index.m3u8
//   伴音音频:     <base>/cdn/audio/<slug>_2.m3u8
//   频道海报:     <base>/cdn/pic/<slug>_2.png
// 生产模式下使用各家 CDN 真实域名。
function masterURL(cdn: CdnDef, slug: string, vdn?: CntvVdnTarget | null): string {
  if (isTestFixture()) {
    return `${apiBase()}/cdn/${cdn.id}/ldncctvwbcd/cdrmld${slug}_1/index.m3u8`;
  }
  if (vdn && vdn.prefix && vdn.streamPath) {
    return `https://${vdn.prefix}${cdn.hostSuffix}/${vdn.prefix}/${vdn.streamPath}/index.m3u8?b=200-2100`;
  }
  return `https://${cdn.host}/ldncctvwbcd/cdrmld${slug}_1/index.m3u8?b=200-2100`;
}

function audioURL(slug: string): string {
  if (isTestFixture()) {
    return `${apiBase()}/cdn/audio/${slug}_2.m3u8`;
  }
  return `https://${AUDIO_HOST}/audio/${slug}_2.m3u8`;
}

function posterURL(slug: string): string {
  if (isTestFixture()) {
    return `${apiBase()}/cdn/pic/${slug}_2.png`;
  }
  return `https://${POSTER_HOST}/pic/${slug}_2.png`;
}

function normalizeSlug(raw: string): string {
  return (raw || "").trim().toLowerCase().replace(/[\s\-_]/g, "");
}

function lookupChannel(raw: string): ChannelDef | undefined {
  const norm = normalizeSlug(raw);
  if (!norm) return undefined;
  const direct = CHANNEL_BY_SLUG.get(norm);
  if (direct) return direct;
  // 容忍 “cctv-5+” / “cctv5+” / “14” 之类输入。
  const plusNormalized = norm.replace(/\+/g, "plus");
  const byPlus = CHANNEL_BY_SLUG.get(plusNormalized);
  if (byPlus) return byPlus;
  for (const ch of CHANNELS) {
    if (ch.num.toLowerCase().replace(/[\s\-+]/g, "") === norm.replace(/\+/g, "")) {
      return ch;
    }
  }
  return undefined;
}

function beijingDateString(): string {
  const d = new Date(Date.now() + 8 * 3600 * 1000);
  const y = d.getUTCFullYear();
  const m = String(d.getUTCMonth() + 1).padStart(2, "0");
  const day = String(d.getUTCDate()).padStart(2, "0");
  return `${y}${m}${day}`;
}

async function fetchWithTimeout(
  url: string,
  init: RequestInit,
  timeoutMs: number
): Promise<Response> {
  const ac = new AbortController();
  const timer = setTimeout(() => ac.abort(), timeoutMs);
  try {
    return await fetch(url, { ...init, signal: ac.signal });
  } finally {
    clearTimeout(timer);
  }
}

interface EpgApiChannelData {
  isLive?: string;
  liveSt?: number;
  channelName?: string;
  lvUrl?: string;
  list?: Array<{
    title?: string;
    startTime?: number;
    endTime?: number;
    showTime?: string;
    length?: number;
  }>;
}

interface EpgApiResponse {
  data?: Record<string, EpgApiChannelData>;
}

function parseEpgInfo(raw: EpgApiChannelData | undefined): EpgInfo | null {
  if (!raw || typeof raw !== "object") return null;
  const list: EpgProgram[] = [];
  if (Array.isArray(raw.list)) {
    for (const p of raw.list) {
      if (!p || typeof p !== "object") continue;
      const title = (p.title || "").trim();
      const startTime = Number(p.startTime || 0);
      const endTime = Number(p.endTime || 0);
      if (!title || !(startTime > 0) || !(endTime > startTime)) continue;
      list.push({
        title,
        startTime,
        endTime,
        showTime: (p.showTime || "").trim(),
      });
    }
  }
  return {
    isLive: (raw.isLive || "").trim(),
    channelName: (raw.channelName || "").trim(),
    list,
  };
}

function cacheEpg(slug: string, info: EpgInfo): void {
  epgCache.set(slug, { info, fetchedAt: Date.now() });
}

function cachedEpg(slug: string): EpgInfo | null {
  const hit = epgCache.get(slug);
  if (!hit) return null;
  if (Date.now() - hit.fetchedAt > EPG_CACHE_TTL_MS) {
    epgCache.delete(slug);
    return null;
  }
  return hit.info;
}

// 一次请求批量拉取多个频道的 EPG（c 支持英文逗号拼接），成功项写入缓存。
async function fetchEpgBatch(slugs: string[]): Promise<Map<string, EpgInfo>> {
  const out = new Map<string, EpgInfo>();
  const uniq: string[] = [];
  for (const s of slugs) {
    if (s && !uniq.includes(s)) uniq.push(s);
  }
  if (uniq.length === 0) return out;
  const qs = new URLSearchParams();
  qs.set("c", uniq.join(","));
  qs.set("serviceId", "tvcctv");
  qs.set("d", beijingDateString());
  const url = `${apiBase()}/epg/getEpgInfoByChannelNew?${qs.toString()}`;
  const resp = await fetchWithTimeout(
    url,
    {
      method: "GET",
      headers: {
        "User-Agent": USER_AGENT,
        Accept: "application/json",
        Referer: "https://tv.cctv.com/",
      },
    },
    EPG_TIMEOUT_MS
  );
  if (!resp.ok) {
    throw new Error(`央视节目单接口 HTTP ${resp.status}`);
  }
  const payload = (await resp.json()) as EpgApiResponse;
  if (!payload || typeof payload !== "object" || !payload.data) {
    throw new Error("央视节目单接口返回格式异常");
  }
  for (const slug of uniq) {
    const info = parseEpgInfo(payload.data[slug]);
    if (info) {
      cacheEpg(slug, info);
      out.set(slug, info);
    }
  }
  return out;
}

// 取单个频道 EPG：先查缓存，未命中则单频道请求。失败时返回 null（不抛错），
// 让卡片、搜索与详情都能降级为静态信息。
async function loadEpg(slug: string): Promise<EpgInfo | null> {
  const hit = cachedEpg(slug);
  if (hit) return hit;
  try {
    const batch = await fetchEpgBatch([slug]);
    return batch.get(slug) || null;
  } catch {
    return null;
  }
}

function nowSeconds(): number {
  return Math.floor(Date.now() / 1000);
}

function currentProgram(info: EpgInfo | null): EpgProgram | null {
  if (!info) return null;
  const now = nowSeconds();
  for (const p of info.list) {
    if (p.startTime <= now && now < p.endTime) return p;
  }
  return null;
}

function nextProgram(info: EpgInfo | null): EpgProgram | null {
  if (!info) return null;
  const now = nowSeconds();
  const cur = currentProgram(info);
  if (cur) {
    const idx = info.list.indexOf(cur);
    if (idx >= 0 && idx + 1 < info.list.length) return info.list[idx + 1];
  }
  for (const p of info.list) {
    if (p.startTime >= now) return p;
  }
  return null;
}

function liveProgramTitle(info: EpgInfo | null): string {
  if (!info) return "";
  const cur = currentProgram(info);
  if (cur) return cur.title;
  return info.isLive || "";
}

function displayNameFor(ch: ChannelDef, info: EpgInfo | null): string {
  const live = liveProgramTitle(info);
  return live ? `正在直播 · ${live}` : "正在直播";
}

function channelToCard(ch: ChannelDef, info: EpgInfo | null): CatalogCard {
  const live = liveProgramTitle(info);
  const descParts: string[] = [`${ch.num} · ${CATEGORY_LABELS[ch.cat]}`];
  if (live) {
    descParts.push(`正在播出：${live}`);
    const nxt = nextProgram(info);
    if (nxt) {
      descParts.push(`接下来：${nxt.showTime ? `${nxt.showTime} ` : ""}${nxt.title}`);
    }
  } else {
    descParts.push("央视官方电视直播");
  }
  return {
    id: ch.slug,
    work_id: ch.slug,
    title: ch.name,
    content_kind: "tv_live",
    area: "",
    language: "中文",
    genres: [CATEGORY_LABELS[ch.cat]],
    poster_url: posterURL(ch.slug),
    remarks: live ? `正在播出：${live}` : "直播",
    description: descParts.join(" | "),
    playable: true,
  };
}

// ---------------------------------------------------------------------------
// Extended live sources: 央视频 (全国卫视 / CGTN / 4K / 8K) and 荔枝网广东台/广播.
// Channels and EPG are fetched directly from the official web endpoints; stream
// URLs and CMG slice decryption are provided by the desktop hidden-WebView bridge
// (reachable through fetch on CCTV_LIVE_BRIDGE_BASE). When the bridge is not
// installed (unit tests without mock, non-desktop hosts), the plugin transparently
// falls back to the 21 CNTV channels only.
// ---------------------------------------------------------------------------

const CCTV_LIVE_BRIDGE_BASE = "https://cctv-live-bridge.invalid";
const YSP_API_BASE = "https://capi.yangshipin.cn/api";
const YSP_TV_PAGE_ID = "PG00000004";
const YSP_EPG_TIMEOUT_MS = 6000;
const YSP_LIST_CACHE_TTL_MS = 30 * 60 * 1000;
const GDTV_LIST_CACHE_TTL_MS = 30 * 60 * 1000;
const BRIDGE_HEALTH_POS_TTL_MS = 5 * 60 * 1000;
const BRIDGE_HEALTH_NEG_TTL_MS = 10 * 1000;
const YSP_RESOLVE_TIMEOUT_MS = 60000;
const GDTV_RESOLVE_TIMEOUT_MS = 40000;

let bridgeHealthState: { ok: boolean; at: number } | null = null;
let latestYspRaw: RawYspChannel[] = YSP_RAW_FALLBACK.slice();
let latestGdtvRaw: RawGdtvChannel[] = GDTV_RAW_FALLBACK.slice();
let yspRawFetchedAt = 0;
let gdtvRawFetchedAt = 0;
const channelIndex = new Map<string, ChannelDef>();

function bridgeBase(): string {
  return CCTV_LIVE_BRIDGE_BASE;
}

async function bridgeHealthy(): Promise<boolean> {
  const now = Date.now();
  if (bridgeHealthState) {
    const ttl = bridgeHealthState.ok ? BRIDGE_HEALTH_POS_TTL_MS : BRIDGE_HEALTH_NEG_TTL_MS;
    if (now - bridgeHealthState.at < ttl) return bridgeHealthState.ok;
  }
  let ok = false;
  try {
    const resp = await fetchWithTimeout(
      `${bridgeBase()}/health`,
      { method: "GET", headers: { Accept: "application/json" } },
      2500
    );
    ok = resp.ok;
  } catch {
    ok = false;
  }
  bridgeHealthState = { ok, at: now };
  return ok;
}

async function bridgeFetchJson(path: string, body: unknown, timeoutMs: number): Promise<any> {
  const init: RequestInit = { method: "POST", headers: { "Content-Type": "application/json", Accept: "application/json" } };
  if (body !== undefined && body !== null) init.body = JSON.stringify(body);
  const resp = await fetchWithTimeout(`${bridgeBase()}${path}`, init, timeoutMs);
  const text = await resp.text();
  if (!resp.ok) {
    if (resp.status === 503) {
      throw new Error("该频道直播源暂仅支持桌面端播放");
    }
    let msg = `直播服务接口 HTTP ${resp.status}`;
    try {
      const j = JSON.parse(text);
      if (j && typeof j.error === "string" && j.error.trim()) msg = j.error.trim();
    } catch {
      // keep default message
    }
    throw new Error(msg);
  }
  return JSON.parse(text);
}

// --- Minimal protobuf wire reader (varints and length-delimited fields only) ---

interface ProtoField {
  no: number;
  wt: number;
  num: number;
  bytes: Uint8Array;
}

function readProtoVarint(buf: Uint8Array, pos: { i: number }, end: number): number {
  let val = 0;
  let mul = 1;
  for (let n = 0; n < 8; n++) {
    if (pos.i >= end) throw new Error("truncated varint");
    const b = buf[pos.i++];
    val += (b & 0x7f) * mul;
    if ((b & 0x80) === 0) return val;
    mul *= 128;
  }
  throw new Error("varint too long");
}

function readProtoFields(buf: Uint8Array, start: number, end: number): ProtoField[] {
  const out: ProtoField[] = [];
  const pos = { i: start };
  while (pos.i < end) {
    const tag = readProtoVarint(buf, pos, end);
    const no = Math.floor(tag / 8);
    const wt = tag & 7;
    if (no <= 0) break;
    if (wt === 0) {
      const v = readProtoVarint(buf, pos, end);
      out.push({ no, wt, num: v, bytes: new Uint8Array(0) });
    } else if (wt === 2) {
      const ln = readProtoVarint(buf, pos, end);
      if (ln < 0 || pos.i + ln > end) break;
      out.push({ no, wt, num: 0, bytes: buf.subarray(pos.i, pos.i + ln) });
      pos.i += ln;
    } else if (wt === 5) {
      if (pos.i + 4 > end) break;
      pos.i += 4;
    } else if (wt === 1) {
      if (pos.i + 8 > end) break;
      pos.i += 8;
    } else {
      break;
    }
  }
  return out;
}

const utf8Decoder = new TextDecoder();
function protoString(bytes: Uint8Array): string {
  try {
    return utf8Decoder.decode(bytes).trim();
  } catch {
    return "";
  }
}

function yspHeaders(): Record<string, string> {
  return {
    "User-Agent": USER_AGENT,
    yspappid: "519748109",
    platform: "109",
    "app-platform": "pc",
    "app-version": "1.0.0",
    Origin: "https://www.yangshipin.cn",
    Referer: "https://www.yangshipin.cn/",
    Accept: "*/*",
  };
}

function yspPageListURL(): string {
  const ts5 = String(Math.floor(Date.now() / 5000));
  if (isTestFixture()) {
    return `${apiBase()}/ysp/page/${YSP_TV_PAGE_ID}?${ts5}`;
  }
  return `${YSP_API_BASE}/oms/pc/page/${YSP_TV_PAGE_ID}?${ts5}`;
}

function yspEpgURL(pid: string): string {
  const d = beijingDateString();
  if (isTestFixture()) {
    return `${apiBase()}/ysp/epg/${pid}/${d}`;
  }
  return `${YSP_API_BASE}/yspepg/program/${pid}/${d}`;
}

function parseYspRawChannels(buf: Uint8Array): RawYspChannel[] {
  const out: RawYspChannel[] = [];
  const seen = new Set<string>();
  for (const f1 of readProtoFields(buf, 0, buf.length)) {
    if (f1.no !== 2 || f1.wt !== 2) continue; // Data
    for (const f2 of readProtoFields(f1.bytes, 0, f1.bytes.length)) {
      if (f2.no !== 2 || f2.wt !== 2) continue; // Module
      for (const f15 of readProtoFields(f2.bytes, 0, f2.bytes.length)) {
        if (f15.no !== 15 || f15.wt !== 2) continue; // TvChannelListData
        const rec: Record<number, ProtoField[]> = {};
        for (const pf of readProtoFields(f15.bytes, 0, f15.bytes.length)) {
          (rec[pf.no] || (rec[pf.no] = [])).push(pf);
        }
        const oneStr = (n: number) => {
          const arr = rec[n];
          return arr && arr[0] ? protoString(arr[0].bytes) : "";
        };
        const pid = oneStr(4);
        const name = oneStr(2);
        if (!pid || !name || seen.has(pid)) continue;
        const vipArr = rec[7];
        const isVip = !!(vipArr && vipArr[0] && vipArr[0].num);
        seen.add(pid);
        out.push({
          pid,
          channelName: name,
          streamId: oneStr(6),
          tvLogo: oneStr(5),
          channelType: oneStr(11),
          isVip,
        });
      }
    }
  }
  return out;
}

function buildYspExtraDefs(rawList: RawYspChannel[]): ChannelDef[] {
  const defs: ChannelDef[] = [];
  const seen = new Set<string>();
  for (const raw of rawList) {
    if (!raw || raw.isVip || !raw.pid || !raw.streamId) continue;
    if (YSP_PID_TO_CNTV_SLUG[raw.pid]) continue; // Canonical CCTV-1..17 covered by CNTV cards
    const slug = `ysp-${raw.pid}`;
    if (seen.has(slug)) continue;
    seen.add(slug);
    if (raw.channelType === "weishi") {
      const nm = raw.channelName.trim();
      const short = nm.endsWith("卫视") ? nm.slice(0, nm.length - 2) : nm;
      const kw = [nm, `${short}卫视`, "卫视", "weishi"];
      if (short && kw.indexOf(short) < 0) kw.push(short);
      defs.push({
        slug,
        name: nm,
        num: short,
        cat: "weishi",
        group: "weishi",
        source: "weishi",
        pid: raw.pid,
        streamId: raw.streamId,
        logo: raw.tvLogo,
        keywords: kw,
      });
    } else {
      const meta = YSP_EXTRA_META[raw.pid];
      if (!meta) continue;
      const kw = [raw.channelName, meta.name, meta.num, "央视频", "yangshipin"];
      defs.push({
        slug,
        name: meta.name,
        num: meta.num,
        cat: meta.cat,
        group: "cctv",
        source: "ysp",
        pid: raw.pid,
        streamId: raw.streamId,
        logo: raw.tvLogo,
        keywords: kw,
      });
    }
  }
  return defs;
}

function buildGdtvDefs(rawList: RawGdtvChannel[]): ChannelDef[] {
  const defs: ChannelDef[] = [];
  const seen = new Set<string>();
  for (const raw of rawList) {
    if (!raw || !(raw.pk > 0) || !raw.name) continue;
    const slug = `gd-${raw.pk}`;
    if (seen.has(slug)) continue;
    seen.add(slug);
    const radio = !!raw.radio;
    const kw = raw.keywords && raw.keywords.length ? raw.keywords.slice() : [raw.name];
    kw.push(raw.name, "荔枝网", "广东", radio ? "广播" : "广东台");
    defs.push({
      slug,
      name: raw.name,
      num: radio ? "广播" : "荔枝网",
      cat: radio ? "radio" : "gd",
      group: "gd",
      source: radio ? "gdradio" : "gdtv",
      gdPk: raw.pk,
      logo: raw.avatarUrl,
      keywords: kw,
    });
  }
  return defs;
}

function rebuildChannelIndex(): void {
  channelIndex.clear();
  for (const ch of CHANNELS) channelIndex.set(ch.slug.toLowerCase(), ch);
  for (const ch of buildYspExtraDefs(latestYspRaw)) channelIndex.set(ch.slug.toLowerCase(), ch);
  for (const ch of buildGdtvDefs(latestGdtvRaw)) channelIndex.set(ch.slug.toLowerCase(), ch);
}

rebuildChannelIndex();

async function fetchYspRawListIfNeeded(): Promise<void> {
  if (Date.now() - yspRawFetchedAt < YSP_LIST_CACHE_TTL_MS && yspRawFetchedAt > 0) return;
  try {
    const resp = await fetchWithTimeout(
      yspPageListURL(),
      { method: "GET", headers: yspHeaders() },
      7000
    );
    if (!resp.ok) return;
    const buf = new Uint8Array(await resp.arrayBuffer());
    const parsed = parseYspRawChannels(buf);
    yspRawFetchedAt = Date.now();
    if (parsed.length >= 10) {
      latestYspRaw = parsed.filter((r) => !r.isVip);
      rebuildChannelIndex();
    }
  } catch {
    // Fallback snapshot stays in place.
  }
}

function rawGdtvFromApi(arr: any[], radio: boolean): RawGdtvChannel[] {
  const fallbackKw = new Map<number, string[]>();
  for (const r of GDTV_RAW_FALLBACK) fallbackKw.set(r.pk, r.keywords || []);
  const out: RawGdtvChannel[] = [];
  if (!Array.isArray(arr)) return out;
  for (const it of arr) {
    if (!it || typeof it.pk !== "number" || !it.pk || !it.name) continue;
    out.push({
      pk: it.pk,
      name: String(it.name).trim(),
      avatarUrl: typeof it.avatarUrl === "string" && it.avatarUrl ? it.avatarUrl : typeof it.coverUrl === "string" ? it.coverUrl : "",
      radio,
      keywords: fallbackKw.get(it.pk) || [String(it.name).trim()],
    });
  }
  return out;
}

async function bridgeGetJson(path: string, timeoutMs: number): Promise<any> {
  const resp = await fetchWithTimeout(
    `${bridgeBase()}${path}`,
    { method: "GET", headers: { Accept: "application/json" } },
    timeoutMs
  );
  const text = await resp.text();
  if (!resp.ok) throw new Error(`直播服务接口 HTTP ${resp.status}`);
  return JSON.parse(text);
}

async function refreshExtendedPools(): Promise<boolean> {
  const ok = await bridgeHealthy();
  if (!ok) return false;
  await Promise.all([
    fetchYspRawListIfNeeded(),
    (async () => {
      if (Date.now() - gdtvRawFetchedAt < GDTV_LIST_CACHE_TTL_MS && gdtvRawFetchedAt > 0) return;
      const [c0, c1] = await Promise.all([
        bridgeGetJson("/gdtv/list?category=0", 12000).catch(() => null),
        bridgeGetJson("/gdtv/list?category=1", 12000).catch(() => null),
      ]);
      const next: RawGdtvChannel[] = [];
      const tv = rawGdtvFromApi(c0, false);
      const rd = rawGdtvFromApi(c1, true);
      if (tv.length > 0 || rd.length > 0) {
        gdtvRawFetchedAt = Date.now();
      } else {
        // Retry after 60s rather than poisoning the 30-minute list cache on cold-start failure.
        gdtvRawFetchedAt = Date.now() - GDTV_LIST_CACHE_TTL_MS + 60 * 1000;
      }
      if (tv.length > 0) next.push(...tv);
      else next.push(...GDTV_RAW_FALLBACK.filter((r) => !r.radio));
      if (rd.length > 0) next.push(...rd);
      else next.push(...GDTV_RAW_FALLBACK.filter((r) => r.radio));
      latestGdtvRaw = next;
      rebuildChannelIndex();
    })(),
  ]);
  return true;
}

function allExtendedChannelsSync(): ChannelDef[] {
  return CHANNELS.concat(buildYspExtraDefs(latestYspRaw), buildGdtvDefs(latestGdtvRaw));
}

function sourceTagOf(ch: ChannelDef): SourceKind {
  return ch.source || "cntv";
}

function epgCacheKeyFor(ch: ChannelDef): string {
  const src = sourceTagOf(ch);
  if (src === "ysp" || src === "weishi") return `ysp:${ch.pid}`;
  if (src === "gdtv" || src === "gdradio") return `gd:${ch.gdPk}`;
  return ch.slug;
}

function sourceLabelFor(ch: ChannelDef): string {
  switch (sourceTagOf(ch)) {
    case "weishi":
    case "ysp":
      return "央视频官方直播";
    case "gdtv":
      return "荔枝网官方电视直播";
    case "gdradio":
      return "荔枝网官方广播直播";
    default:
      return "央视官方电视直播";
  }
}

function parseYspEpg(buf: Uint8Array, ch: ChannelDef): EpgInfo {
  const list: EpgProgram[] = [];
  const top = readProtoFields(buf, 0, buf.length);
  for (const f of top) {
    if (f.no !== 2 || f.wt !== 2) continue;
    let name = "";
    let st = 0;
    let et = 0;
    let showTime = "";
    for (const pf of readProtoFields(f.bytes, 0, f.bytes.length)) {
      if (pf.no === 2 && pf.wt === 2) name = protoString(pf.bytes);
      else if (pf.no === 3 && pf.wt === 0) st = pf.num;
      else if (pf.no === 4 && pf.wt === 0) et = pf.num;
      else if (pf.no === 5 && pf.wt === 2) showTime = protoString(pf.bytes);
    }
    if (st > 1e11) st = Math.floor(st / 1000);
    if (et > 1e11) et = Math.floor(et / 1000);
    if (name && st > 0 && et > st) list.push({ title: name, startTime: st, endTime: et, showTime });
  }
  list.sort((a, b) => a.startTime - b.startTime);
  return { isLive: "", channelName: ch.name, list };
}

async function loadYspEpgInfo(ch: ChannelDef): Promise<EpgInfo | null> {
  const key = epgCacheKeyFor(ch);
  const hit = cachedEpg(key);
  if (hit) return hit;
  try {
    const resp = await fetchWithTimeout(yspEpgURL(ch.pid || ""), { method: "GET", headers: yspHeaders() }, YSP_EPG_TIMEOUT_MS);
    if (!resp.ok) return cachedEpg(key);
    const buf = new Uint8Array(await resp.arrayBuffer());
    const info = parseYspEpg(buf, ch);
    cacheEpg(key, info);
    return info;
  } catch {
    return cachedEpg(key);
  }
}

async function loadGdtvEpgBatch(channels: ChannelDef[]): Promise<Map<string, EpgInfo>> {
  const out = new Map<string, EpgInfo>();
  const needPk: number[] = [];
  const chByPk = new Map<number, ChannelDef>();
  for (const ch of channels) {
    const pk = ch.gdPk || 0;
    if (!pk) continue;
    chByPk.set(pk, ch);
    const hit = cachedEpg(epgCacheKeyFor(ch));
    if (hit) out.set(ch.slug, hit);
    else if (needPk.indexOf(pk) < 0) needPk.push(pk);
  }
  if (needPk.length === 0) return out;
  let mapObj: Record<string, any> | null = null;
  try {
    mapObj = await bridgeFetchJson(
      "/gdtv/epg",
      { pks: needPk, begin: beijingYMD(0), end: beijingYMD(1) },
      18000
    );
  } catch {
    return out;
  }
  for (const pk of needPk) {
    const ch = chByPk.get(pk);
    if (!ch) continue;
    const rawList = mapObj && Array.isArray(mapObj[String(pk)]) ? mapObj[String(pk)] : [];
    const list: EpgProgram[] = [];
    for (const p of rawList) {
      const st = Number(p && p.startTime);
      const et = Number(p && p.endTime);
      const title = String((p && p.title) || "").trim();
      if (title && st > 0 && et > st) {
        list.push({ title, startTime: st, endTime: et, showTime: String(p.showTime || "") });
      }
    }
    list.sort((a, b) => a.startTime - b.startTime);
    const info: EpgInfo = { isLive: "", channelName: ch.name, list };
    cacheEpg(epgCacheKeyFor(ch), info);
    out.set(ch.slug, info);
  }
  for (const ch of channels) {
    if (out.has(ch.slug)) continue;
    const hit = cachedEpg(epgCacheKeyFor(ch));
    if (hit) out.set(ch.slug, hit);
  }
  return out;
}

async function mapWithLimit<T>(items: T[], limit: number, fn: (t: T) => Promise<void>): Promise<void> {
  let next = 0;
  async function worker(): Promise<void> {
    while (next < items.length) {
      const idx = next++;
      await fn(items[idx]);
    }
  }
  const ws: Promise<void>[] = [];
  for (let i = 0; i < Math.min(limit, items.length); i++) ws.push(worker());
  await Promise.all(ws);
}

async function loadEpgMapForChannels(channels: ChannelDef[]): Promise<Map<string, EpgInfo>> {
  const result = new Map<string, EpgInfo>();
  const cctvList = channels.filter((c) => sourceTagOf(c) === "cntv");
  const yspList = channels.filter((c) => {
    const s = sourceTagOf(c);
    return s === "ysp" || s === "weishi";
  });
  const gdList = channels.filter((c) => {
    const s = sourceTagOf(c);
    return s === "gdtv" || s === "gdradio";
  });

  const tasks: Promise<void>[] = [];
  if (cctvList.length > 0) {
    tasks.push(
      (async () => {
        try {
          const batch = await fetchEpgBatch(cctvList.map((c) => c.slug));
          for (const [slug, info] of batch) {
            const ch = cctvList.find((c) => c.slug === slug);
            if (ch) result.set(ch.slug, info);
          }
        } catch {
          // Fall back to cache below.
        }
        for (const ch of cctvList) {
          if (!result.has(ch.slug)) {
            const hit = cachedEpg(epgCacheKeyFor(ch));
            if (hit) result.set(ch.slug, hit);
          }
        }
      })()
    );
  }
  if (yspList.length > 0) {
    tasks.push(
      (async () => {
        await mapWithLimit(yspList, 6, async (ch) => {
          const info = await loadYspEpgInfo(ch);
          if (info) result.set(ch.slug, info);
        });
      })()
    );
  }
  if (gdList.length > 0) {
    tasks.push(
      (async () => {
        try {
          const m = await loadGdtvEpgBatch(gdList);
          for (const [slug, info] of m) result.set(slug, info);
        } catch {
          for (const ch of gdList) {
            const hit = cachedEpg(epgCacheKeyFor(ch));
            if (hit) result.set(ch.slug, hit);
          }
        }
      })()
    );
  }
  await Promise.all(tasks);
  return result;
}

function cachedEpgMapForChannels(channels: ChannelDef[]): Map<string, EpgInfo> {
  const m = new Map<string, EpgInfo>();
  for (const ch of channels) {
    const hit = cachedEpg(epgCacheKeyFor(ch));
    if (hit) m.set(ch.slug, hit);
  }
  return m;
}

async function loadEpgMapRaced(channels: ChannelDef[], timeoutMs: number): Promise<Map<string, EpgInfo>> {
  let timer: ReturnType<typeof setTimeout> | null = null;
  const work = loadEpgMapForChannels(channels).then(
    (m) => m,
    () => cachedEpgMapForChannels(channels)
  );
  const timeout = new Promise<Map<string, EpgInfo>>((resolve) => {
    timer = setTimeout(() => resolve(cachedEpgMapForChannels(channels)), timeoutMs);
  });
  const res = await Promise.race([work, timeout]);
  if (timer !== null) clearTimeout(timer);
  return res;
}

async function loadEpgForAnyChannel(ch: ChannelDef): Promise<EpgInfo | null> {
  const src = sourceTagOf(ch);
  if (src === "cntv") return loadEpg(ch.slug);
  const key = epgCacheKeyFor(ch);
  const hit = cachedEpg(key);
  if (hit) return hit;
  try {
    if (src === "ysp" || src === "weishi") return await loadYspEpgInfo(ch);
    const m = await loadGdtvEpgBatch([ch]);
    return m.get(ch.slug) || null;
  } catch {
    return null;
  }
}

function lookupAnyChannel(raw: string): ChannelDef | undefined {
  const trimmed = (raw || "").trim();
  if (!trimmed) return undefined;
  const direct = lookupChannel(trimmed);
  if (direct) return direct;
  const low = trimmed.toLowerCase();
  const tvDetail = /^tvchanneldetail\/(\d+)$/.exec(low);
  if (tvDetail) {
    return channelIndex.get(`gd-${tvDetail[1]}`) || buildGdtvDefs(latestGdtvRaw).find((c) => c.slug === `gd-${tvDetail[1]}`);
  }
  if (channelIndex.has(low)) return channelIndex.get(low);
  if (/^\d+$/.test(low)) {
    const cctvSlug = YSP_PID_TO_CNTV_SLUG[low];
    if (cctvSlug) return CHANNEL_BY_SLUG.get(cctvSlug);
    if (channelIndex.has(`ysp-${low}`)) return channelIndex.get(`ysp-${low}`);
    if (channelIndex.has(`gd-${low}`)) return channelIndex.get(`gd-${low}`);
  }
  return undefined;
}

function requireAnyChannel(raw: string): ChannelDef {
  const ch = lookupAnyChannel(raw);
  if (!ch) {
    throw new Error(`未找到频道 ${(raw || "").trim() || raw}，请从频道列表中选择`);
  }
  return ch;
}

function extraChannelMatchesText(ch: ChannelDef, info: EpgInfo | null, queryText: string): boolean {
  const q = normalizeQueryText(queryText);
  if (!q) return false;
  if (normalizeQueryText(ch.slug) === q) return true;
  if (ch.pid && ch.pid === q) return true;
  if (ch.gdPk && String(ch.gdPk) === q) return true;
  for (const h of [ch.name, ch.num, ...ch.keywords]) {
    const hn = normalizeQueryText(h || "");
    if (hn && hn.length >= 2 && hn.includes(q)) return true;
  }
  const src = sourceTagOf(ch);
  if (src === "weishi" && (q === "卫视" || q === "weishi" || q === "全国卫视")) return true;
  if (src === "gdtv" && (q === "广东" || q === "荔枝网" || q === "gdtv" || q === "广东台")) return true;
  if (src === "gdradio" && (q === "广播" || q === "电台" || q === "radio")) return true;
  const live = liveProgramTitle(info);
  if (live && normalizeQueryText(live).includes(q)) return true;
  return false;
}

function anyChannelMatchesText(ch: ChannelDef, info: EpgInfo | null, queryText: string): boolean {
  if (sourceTagOf(ch) === "cntv") return channelMatchesText(ch, info, queryText);
  return extraChannelMatchesText(ch, info, queryText);
}

function extendedChannelToCard(ch: ChannelDef, info: EpgInfo | null): CatalogCard {
  const live = liveProgramTitle(info);
  const src = sourceTagOf(ch);
  const catLabel = CATEGORY_LABELS[ch.cat];
  const descParts: string[] = [src === "weishi" ? "卫视" : ch.num, catLabel].filter(Boolean) as string[];
  if (live) {
    descParts.push(`正在播出：${live}`);
    const nxt = nextProgram(info);
    if (nxt) descParts.push(`接下来：${nxt.showTime ? `${nxt.showTime} ` : ""}${nxt.title}`);
  } else {
    descParts.push(sourceLabelFor(ch));
  }
  return {
    id: ch.slug,
    work_id: ch.slug,
    title: ch.name,
    content_kind: "tv_live",
    area: "",
    language: "中文",
    genres: [catLabel],
    poster_url: ch.logo || posterURL(ch.slug),
    remarks: live ? `正在播出：${live}` : src === "gdradio" ? "广播直播" : "直播",
    description: descParts.join(" | "),
    playable: true,
  };
}

function cardForChannel(ch: ChannelDef, info: EpgInfo | null): CatalogCard {
  if (sourceTagOf(ch) === "cntv") return channelToCard(ch, info);
  return extendedChannelToCard(ch, info);
}

function displayNameForAny(ch: ChannelDef, info: EpgInfo | null): string {
  if (sourceTagOf(ch) === "cntv") return displayNameFor(ch, info);
  const live = liveProgramTitle(info);
  return live ? `正在直播 · ${live}` : `${ch.name} · 正在直播`;
}

async function buildYspLines(ch: ChannelDef): Promise<LineOption[]> {
  const payload = await bridgeFetchJson(
    "/ysp/resolve",
    { pid: ch.pid || "", streamId: ch.streamId || "", defns: ["fhd", "shd", "hd"] },
    YSP_RESOLVE_TIMEOUT_MS
  );
  const rawLines = payload && Array.isArray(payload.lines) ? payload.lines : [];
  const out: LineOption[] = [];
  const seenUrl = new Set<string>();
  for (let i = 0; i < rawLines.length; i++) {
    const rl = rawLines[i];
    const url = String((rl && rl.url) || "").trim();
    if (!url || seenUrl.has(url.toLowerCase())) continue;
    seenUrl.add(url.toLowerCase());
    const defn = String(rl.defn || "line");
    out.push({
      id: `ysp-${defn}`,
      provider_id: `ysp-${defn}`,
      label: String(rl.label || `央视频 · ${defn}`),
      url,
      url_kind: "live_hls",
      resolve_required: false,
      preference_weight: Math.max(20, 100 - out.length * 10),
      quality: defn === "fhd" ? "蓝光 1080P" : defn === "shd" ? "超清 720P" : defn === "hd" ? "高清 540P" : "自适应",
    });
  }
  return out;
}

async function buildGdtvLines(ch: ChannelDef): Promise<LineOption[]> {
  const radio = sourceTagOf(ch) === "gdradio";
  const payload = await bridgeFetchJson(
    "/gdtv/stream",
    { pk: ch.gdPk || 0, radio },
    GDTV_RESOLVE_TIMEOUT_MS
  );
  const url = String((payload && payload.url) || "").trim();
  if (!url) throw new Error(radio ? "荔枝网广播暂无可用直播流" : "荔枝网该频道暂无可用直播流");
  return [
    {
      id: radio ? "gdradio-live" : "gdtv-live",
      provider_id: radio ? "gdradio-live" : "gdtv-live",
      label: radio ? "荔枝网 · 广播原声" : "荔枝网 · 官方高清源",
      url,
      url_kind: radio ? "live_audio" : "live_hls",
      resolve_required: false,
      preference_weight: 100,
      quality: radio ? "广播原声" : "高清",
    },
  ];
}

function yspPairForCntvSlug(slug: string): { pid: string; streamId: string } | null {
  for (const raw of latestYspRaw) {
    if (!raw || raw.isVip || !raw.pid || !raw.streamId) continue;
    if (YSP_PID_TO_CNTV_SLUG[raw.pid] === slug) {
      return { pid: raw.pid, streamId: raw.streamId };
    }
  }
  return YSP_CNTV_STREAM_FALLBACK[slug] || null;
}

async function buildAnyLines(ch: ChannelDef): Promise<{ lines: LineOption[]; primaryCdnId: string }> {
  const src = sourceTagOf(ch);
  if (src === "cntv") {
    const yspPair = !isTestFixture() ? yspPairForCntvSlug(ch.slug) : null;
    // CCTV-4K has been retired from CNTV VDN (ack=no); resolve via Yangshipin directly when desktop bridge is active.
    if (ch.slug === "cctv4k" && yspPair && (await bridgeHealthy())) {
      try {
        const yspLines = await buildYspLines({ ...ch, pid: yspPair.pid, streamId: yspPair.streamId });
        if (yspLines.length > 0) {
          return { lines: yspLines, primaryCdnId: yspLines[0].id };
        }
      } catch {
        // fall through to CNTV probe
      }
    }
    try {
      const built = await buildChannelLines(ch);
      const hasVideo = built.lines.some((l) => l.url_kind !== "live_audio");
      if (hasVideo || !yspPair || !(await bridgeHealthy())) {
        return { lines: built.lines, primaryCdnId: built.primaryCdnId };
      }
    } catch (err) {
      if (!yspPair || !(await bridgeHealthy())) {
        throw err;
      }
    }
    const yspLines = await buildYspLines({ ...ch, pid: yspPair!.pid, streamId: yspPair!.streamId });
    if (yspLines.length === 0) throw new Error("该频道暂无可用直播流，请稍后重试");
    return { lines: yspLines, primaryCdnId: yspLines[0].id };
  }
  const lines = src === "ysp" || src === "weishi" ? await buildYspLines(ch) : await buildGdtvLines(ch);
  if (lines.length === 0) throw new Error("该频道暂无可用直播流，请稍后重试");
  return { lines, primaryCdnId: lines[0].id };
}

function pickAnyPreferredLine(lines: LineOption[], preferredProviderId: string, primaryCdnId: string): LineOption {
  if (lines.length > 0 && lines[0].id.indexOf("cdn-") === 0) {
    return pickPreferredLine(lines, preferredProviderId, primaryCdnId);
  }
  const pref = (preferredProviderId || "").trim().toLowerCase();
  if (!pref || pref === "auto") return lines[0];
  if (pref === "primary") return lines[0];
  if (pref === "fallback") return lines.length > 1 ? lines[1] : lines[0];
  const exact = lines.find((l) => l.provider_id.toLowerCase() === pref || l.id.toLowerCase() === pref);
  if (exact) return exact;
  return pickPreferredLine(lines, preferredProviderId, primaryCdnId);
}

function headersForChannel(ch: ChannelDef, lineId?: string): Record<string, string> {
  if (lineId && lineId.indexOf("ysp-") === 0) {
    return { "User-Agent": USER_AGENT, Referer: "https://www.yangshipin.cn/", Origin: "https://www.yangshipin.cn" };
  }
  switch (sourceTagOf(ch)) {
    case "ysp":
    case "weishi":
      return { "User-Agent": USER_AGENT, Referer: "https://www.yangshipin.cn/", Origin: "https://www.yangshipin.cn" };
    case "gdtv":
    case "gdradio":
      return { "User-Agent": USER_AGENT, Referer: "https://www.gdtv.cn/" };
    default:
      return { "User-Agent": USER_AGENT, Referer: "https://tv.cctv.com/" };
  }
}

function beijingYMD(offsetDays: number): string {
  const d = new Date(Date.now() + (8 * 3600 + offsetDays * 86400) * 1000);
  const y = d.getUTCFullYear();
  const m = String(d.getUTCMonth() + 1).padStart(2, "0");
  const day = String(d.getUTCDate()).padStart(2, "0");
  return `${y}-${m}-${day}`;
}

function extendedShelfDefs(pool: ChannelDef[]): Array<{ id: string; title: string; subtitle: string; slugs: string[] }> {
  const pick = (pred: (c: ChannelDef) => boolean) => pool.filter(pred).map((c) => c.slug);
  return [
    {
      id: "weishi",
      title: "全国卫视",
      subtitle: "央视频官方源 · 全国各省卫视高清直播与节目单",
      slugs: pick((c) => sourceTagOf(c) === "weishi"),
    },
    {
      id: "gd_tv",
      title: "广东地方台 · 荔枝网",
      subtitle: "荔枝网固定网页源 · 广东卫视、珠江、新闻、体育、大湾区与 4K",
      slugs: pick((c) => sourceTagOf(c) === "gdtv"),
    },
    {
      id: "cgtn_uhd",
      title: "CGTN 与超高清",
      subtitle: "CGTN 多语种频道与 CCTV-16 4K、CCTV-8K 超高清直播",
      slugs: pick((c) => sourceTagOf(c) === "ysp"),
    },
    {
      id: "gd_radio",
      title: "广东广播 · 国内电台",
      subtitle: "荔枝网官方广播频率 · 新闻、珠江经济、音乐、交通与珠江之声",
      slugs: pick((c) => sourceTagOf(c) === "gdradio"),
    },
  ].filter((s) => s.slugs.length > 0);
}


export async function homeFeed(_cursor: string): Promise<HomeFeed> {
  const extended = await refreshExtendedPools().catch(() => false);
  const pool = extended ? allExtendedChannelsSync() : CHANNELS.slice();
  const bySlug = new Map<string, ChannelDef>(pool.map((c) => [c.slug, c]));
  const shelves = extended ? SHELF_DEFS.concat(extendedShelfDefs(pool)) : SHELF_DEFS;

  const shown: ChannelDef[] = [];
  const seenShown = new Set<string>();
  for (const def of shelves) {
    for (const slug of def.slugs) {
      if (seenShown.has(slug)) continue;
      const ch = bySlug.get(slug);
      if (!ch) continue;
      seenShown.add(slug);
      shown.push(ch);
    }
  }
  const epg = await loadEpgMapRaced(shown, 8000);

  const sections: FeedSection[] = [];
  for (const def of shelves) {
    const cards: CatalogCard[] = [];
    for (const slug of def.slugs) {
      const ch = bySlug.get(slug);
      if (!ch) continue;
      cards.push(cardForChannel(ch, epg.get(slug) || cachedEpg(epgCacheKeyFor(ch)) || null));
    }
    if (cards.length === 0) continue;
    sections.push({
      id: def.id,
      type: "tv_shelf",
      title: def.title,
      subtitle: def.subtitle,
      cards,
    });
  }

  return {
    sections,
    has_more: false,
  };
}

function normalizeQueryText(raw: string): string {
  return (raw || "").trim().toLowerCase().replace(/[\s\-_]/g, "");
}

function channelMatchesText(ch: ChannelDef, info: EpgInfo | null, queryText: string): boolean {
  const q = normalizeQueryText(queryText);
  if (!q) return false;
  const slugN = normalizeQueryText(ch.slug);
  if (slugN === q) return true;
  const numN = normalizeQueryText(ch.num).replace(/\+/g, "plus");
  if (numN === q || numN.replace(/plus/g, "+") === q) return true;
  // “cctv13”/“cctv-13”/“13” 都按频道编号匹配。
  const qDigits = q.replace(/^cctv/, "").replace(/plus/g, "+");
  const chDigits = slugN.replace(/^cctv/, "").replace(/plus/g, "+");
  if (/^[0-9]+(\+)?k?$/.test(qDigits) && qDigits === chDigits) return true;
  if (/^[0-9]+k?$/.test(q) && q === chDigits) return true;
  // 名称与关键词只做单向包含，避免单数字查询误伤 cctv15 等编号。
  for (const h of [ch.name, ...ch.keywords]) {
    const hn = normalizeQueryText(h);
    if (hn && hn.includes(q)) return true;
  }
  if (q === "cctv" || q === "央视" || q === "cntv") return true;
  const live = liveProgramTitle(info);
  if (live && normalizeQueryText(live).includes(q)) return true;
  return false;
}

export async function browseCatalog(q: BrowseQuery): Promise<BrowsePage> {
  const extended = await refreshExtendedPools().catch(() => false);
  const page = Math.max(1, Number(q?.page || 1));
  const limit = Math.min(50, Math.max(1, Number(q?.limit || 24)));
  const queryText = (q?.query || "").trim();
  const kind = (q?.kind || "").trim().toLowerCase();
  const filters = q?.filters || {};
  let category = (filters.category || "").trim().toLowerCase();

  let groupFilter = "";
  if (kind === "cctv" || kind === "weishi" || kind === "gd" || kind === "radio") {
    groupFilter = kind;
  } else if (!category && kind && kind !== "all" && kind !== "home") {
    category = kind;
  }

  let pool = extended ? allExtendedChannelsSync() : CHANNELS.slice();
  if (groupFilter === "cctv") {
    pool = pool.filter((c) => (c.group || "cctv") === "cctv");
  } else if (groupFilter === "weishi") {
    pool = pool.filter((c) => sourceTagOf(c) === "weishi");
  } else if (groupFilter === "gd") {
    pool = pool.filter((c) => sourceTagOf(c) === "gdtv" || sourceTagOf(c) === "gdradio");
  } else if (groupFilter === "radio") {
    pool = pool.filter((c) => sourceTagOf(c) === "gdradio");
  }
  if (category) {
    pool = pool.filter((c) => c.cat === category);
  }

  let epgBySlug = new Map<string, EpgInfo>();
  if (queryText) {
    epgBySlug = await loadEpgMapRaced(pool, 8000);
  }

  const matched = queryText
    ? pool.filter((c) => anyChannelMatchesText(c, epgBySlug.get(c.slug) || cachedEpg(epgCacheKeyFor(c)), queryText))
    : pool;

  const offset = (page - 1) * limit;
  const slice = matched.slice(offset, offset + limit);
  if (!queryText && extended && slice.length > 0) {
    const more = await loadEpgMapRaced(slice, 6000);
    for (const [k, v] of more) epgBySlug.set(k, v);
  }

  return {
    cards: slice.map((c) => cardForChannel(c, epgBySlug.get(c.slug) || cachedEpg(epgCacheKeyFor(c)))),
    page,
    has_more: offset + limit < matched.length,
  };
}

const POPULAR_SUGGESTIONS: Suggestion[] = [
  { label: "CCTV-1 综合", subtitle: "央视旗舰综合频道", variant_id: "cctv1", playable: true },
  { label: "CCTV-13 新闻", subtitle: "24 小时新闻直播", variant_id: "cctv13", playable: true },
  { label: "CCTV-5 体育", subtitle: "体育赛事直播", variant_id: "cctv5", playable: true },
  { label: "CCTV-6 电影", subtitle: "电影频道", variant_id: "cctv6", playable: true },
  { label: "CCTV-3 综艺", subtitle: "综艺娱乐", variant_id: "cctv3", playable: true },
  { label: "CCTV-8 电视剧", subtitle: "电视剧场", variant_id: "cctv8", playable: true },
  { label: "CCTV-4K 超高清", subtitle: "4K 超高清频道", variant_id: "cctv4k", playable: true },
  { label: "CCTV-14 少儿", subtitle: "少儿频道", variant_id: "cctvchild", playable: true },
];

export async function suggest(prefix: string): Promise<Suggestion[]> {
  const q = (prefix || "").trim();
  const extended = await refreshExtendedPools().catch(() => false);
  if (!q) {
    if (!extended) return POPULAR_SUGGESTIONS;
    const extraPicks = ["ysp-600002475", "ysp-600002485", "ysp-600002309", "ysp-600002521", "gd-44", "gd-45"];
    const out: Suggestion[] = POPULAR_SUGGESTIONS.slice();
    for (const id of extraPicks) {
      const ch = lookupAnyChannel(id);
      if (!ch) continue;
      out.push({
        label: ch.name,
        subtitle: sourceTagOf(ch) === "weishi" ? "卫视 · 央视频官方直播" : "荔枝网 · 广东地方台",
        variant_id: ch.slug,
        playable: true,
      });
    }
    return out;
  }
  let epgBySlug = new Map<string, EpgInfo>();
  try {
    epgBySlug = await fetchEpgBatch(CHANNELS.map((c) => c.slug));
  } catch {
    epgBySlug = new Map<string, EpgInfo>();
  }
  const out: Suggestion[] = [];
  for (const ch of CHANNELS) {
    const info = epgBySlug.get(ch.slug) || cachedEpg(ch.slug);
    if (!channelMatchesText(ch, info, q)) continue;
    const live = liveProgramTitle(info);
    out.push({
      label: ch.name,
      subtitle: live ? `正在播出：${live}` : `${ch.num} · ${CATEGORY_LABELS[ch.cat]}`,
      variant_id: ch.slug,
      playable: true,
    });
    if (out.length >= 8) return out;
  }
  if (extended) {
    const extraPool = allExtendedChannelsSync().filter((c) => sourceTagOf(c) !== "cntv");
    for (const ch of extraPool) {
      const info = cachedEpg(epgCacheKeyFor(ch));
      if (!extraChannelMatchesText(ch, info, q)) continue;
      const live = liveProgramTitle(info);
      out.push({
        label: ch.name,
        subtitle: live ? `正在播出：${live}` : `${sourceLabelFor(ch)} · ${CATEGORY_LABELS[ch.cat]}`,
        variant_id: ch.slug,
        playable: true,
      });
      if (out.length >= 8) break;
    }
  }
  return out;
}

export async function detail(slugRaw: string): Promise<WorkDetail> {
  const ch = requireAnyChannel(slugRaw);
  const info = await loadEpgForAnyChannel(ch);
  const card = cardForChannel(ch, info);

  const lines: string[] = [`${ch.name}（${ch.num}）· ${CATEGORY_LABELS[ch.cat]}`];
  const live = liveProgramTitle(info);
  if (live) {
    lines.push(`当前节目：${live}`);
  }
  const nxt = nextProgram(info);
  if (nxt) {
    lines.push(`下一节目：${nxt.showTime ? `${nxt.showTime} ` : ""}${nxt.title}`);
  }
  if (info && info.list.length > 0) {
    lines.push("今日节目单：");
    const now = nowSeconds();
    const upcoming = info.list.filter((p) => p.endTime > now);
    const entries = (upcoming.length > 0 ? upcoming : info.list).slice(0, 10);
    for (const p of entries) {
      const marker = p.startTime <= now && now < p.endTime ? "▶ " : "";
      lines.push(`${marker}${p.showTime || ""} ${p.title}`.trim());
    }
  } else {
    lines.push(`${sourceLabelFor(ch)}，节目单信息暂不可用。`);
  }

  return {
    card,
    description: lines.join("\n"),
    current_episode_count: 1,
    total_episode_count: 1,
    episode_progress_text: "正在直播",
  };
}

export async function episodes(
  slugRaw: string,
  offset: number,
  _limit: number
): Promise<EpisodePage> {
  const ch = lookupAnyChannel(slugRaw);
  const id = ch ? ch.slug : (slugRaw || "").trim().toLowerCase();
  if (!id || offset > 0) {
    return { episodes: [], offset: Math.max(0, offset || 0), limit: 1, total_count: id ? 1 : 0, has_more: false };
  }
  const item: EpisodeItem = {
    id,
    number: 1,
    title: "正在直播",
    token: id,
  };
  return {
    episodes: [item],
    offset: 0,
    limit: 1,
    total_count: 1,
    has_more: false,
  };
}

export async function allEpisodes(slugRaw: string): Promise<EpisodeItem[]> {
  const ch = lookupAnyChannel(slugRaw);
  const id = ch ? ch.slug : (slugRaw || "").trim().toLowerCase();
  if (!id) return [];
  return [
    {
      id,
      number: 1,
      title: "正在直播",
      token: id,
    },
  ];
}

interface PlaylistVariant {
  url: string;
  bandwidth: number;
  width: number;
  height: number;
}

interface MasterProbeResult {
  cdn: CdnDef;
  masterUrl: string;
  variants: PlaylistVariant[];
  ok: boolean;
}

function parseMasterPlaylist(body: string, masterUrl: string): PlaylistVariant[] {
  if (!body || !body.includes("#EXTM3U")) return [];
  const variants: PlaylistVariant[] = [];
  const lines = body.split(/\r?\n/);
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i].trim();
    if (!line.startsWith("#EXT-X-STREAM-INF")) continue;
    let bandwidth = 0;
    let width = 0;
    let height = 0;
    const bwMatch = /BANDWIDTH=(\d+)/.exec(line);
    if (bwMatch) bandwidth = parseInt(bwMatch[1], 10) || 0;
    const resMatch = /RESOLUTION=(\d+)x(\d+)/.exec(line);
    if (resMatch) {
      width = parseInt(resMatch[1], 10) || 0;
      height = parseInt(resMatch[2], 10) || 0;
    }
    let variantUrl = "";
    for (let j = i + 1; j < lines.length; j++) {
      const nextLine = lines[j].trim();
      if (!nextLine) continue;
      if (nextLine.startsWith("#")) continue;
      variantUrl = nextLine;
      break;
    }
    if (!variantUrl) continue;
    try {
      variantUrl = new URL(variantUrl, masterUrl).toString();
    } catch {
      continue;
    }
    variants.push({ url: variantUrl, bandwidth, width, height });
  }
  // 码率从高到低排序，去重（同一 URL 只保留一次）。
  variants.sort((a, b) => (b.bandwidth || b.height) - (a.bandwidth || a.height));
  const seen = new Set<string>();
  return variants.filter((v) => {
    if (seen.has(v.url)) return false;
    seen.add(v.url);
    return true;
  });
}

function isValidPlaylistBody(body: string): boolean {
  return !!body && body.includes("#EXTM3U");
}

async function probeMaster(cdn: CdnDef, slug: string, vdn?: CntvVdnTarget | null): Promise<MasterProbeResult> {
  const url = masterURL(cdn, slug, vdn);
  for (let attempt = 0; attempt < 2; attempt++) {
    try {
      const resp = await fetchWithTimeout(
        url,
        {
          method: "GET",
          headers: {
            "User-Agent": USER_AGENT,
            Referer: "https://tv.cctv.com/",
          },
        },
        MASTER_TIMEOUT_MS
      );
      if (!resp.ok) continue;
      const body = await resp.text();
      if (!isValidPlaylistBody(body)) continue;
      const variants = parseMasterPlaylist(body, url);
      // In production, verify the top media sub-playlist is actually live (#EXTINF) so
      // stale CDN edge masters pointing to 404 sub-playlists are never chosen first.
      if (!isTestFixture() && variants.length > 0) {
        const subResp = await fetchWithTimeout(
          variants[0].url,
          {
            method: "GET",
            headers: {
              "User-Agent": USER_AGENT,
              Referer: "https://tv.cctv.com/",
            },
          },
          MASTER_TIMEOUT_MS
        );
        if (!subResp.ok) continue;
        const subBody = await subResp.text();
        if (!subBody.includes("#EXTINF")) continue;
      }
      return { cdn, masterUrl: url, variants, ok: true };
    } catch {
      // 重试一次后放弃该 CDN。
    }
  }
  return { cdn, masterUrl: url, variants: [], ok: false };
}

function variantQualityLabel(v: PlaylistVariant, index: number): string {
  if (v.height >= 2000) return `超高清 ${v.height}P`;
  if (v.height >= 1000) return `全高清 ${v.height}P`;
  if (v.height >= 700) return `超清 ${v.height}P`;
  if (v.height >= 540) return `高清 ${v.height}P`;
  if (v.height >= 450) return `标清 ${v.height}P`;
  if (v.height > 0) return `流畅 ${v.height}P`;
  if (v.bandwidth > 0) return `${Math.round(v.bandwidth / 1000)}kbps`;
  return `码率 ${index + 1}`;
}

async function probeAudioPlaylist(slug: string): Promise<string> {
  const url = audioURL(slug);
  try {
    const resp = await fetchWithTimeout(
      url,
      {
        method: "GET",
        headers: {
          "User-Agent": USER_AGENT,
          Referer: "https://tv.cctv.com/",
        },
      },
      AUDIO_PROBE_TIMEOUT_MS
    );
    if (!resp.ok) return "";
    const body = await resp.text();
    if (!isValidPlaylistBody(body)) return "";
    return url;
  } catch {
    return "";
  }
}

interface BuiltLines {
  lines: LineOption[];
  primaryCdnId: string;
}

async function buildChannelLines(ch: ChannelDef): Promise<BuiltLines> {
  const vdn = await fetchCntvVdnTarget(ch.slug);
  if (vdn && !vdn.ack) {
    throw new Error("该频道暂无可用直播流，请稍后重试");
  }
  // Put VDN's recommended CDN first when available so the healthiest edge is probed first.
  const orderedCdns = CDN_DEFS.slice();
  if (vdn && vdn.preferredCdnId) {
    const idx = orderedCdns.findIndex((c) => c.id === vdn.preferredCdnId);
    if (idx > 0) {
      const [pref] = orderedCdns.splice(idx, 1);
      orderedCdns.unshift(pref);
    }
  }
  const probeCdns = orderedCdns.slice(0, PROBE_CDN_COUNT);
  const probed = await Promise.all(probeCdns.map((cdn) => probeMaster(cdn, ch.slug, vdn)));
  const usable = probed.filter((p) => p.ok);
  if (usable.length === 0) {
    // Also try remaining CDNs before failing in case the top 3 edges were degraded.
    const restCdns = orderedCdns.slice(PROBE_CDN_COUNT);
    const restProbed = await Promise.all(restCdns.map((cdn) => probeMaster(cdn, ch.slug, vdn)));
    usable.push(...restProbed.filter((p) => p.ok));
  }
  if (usable.length === 0) {
    throw new Error("该频道暂无可用直播流，请稍后重试");
  }
  const primary = usable[0];
  const backups = usable.slice(1);

  const lines: LineOption[] = [];
  const seenUrl = new Set<string>();
  const pushLine = (line: LineOption) => {
    const key = line.url.toLowerCase();
    if (!line.url || seenUrl.has(key)) return;
    seenUrl.add(key);
    lines.push(line);
  };
  const weightAt = (idx: number) => Math.max(10, 100 - idx * 8);

  // 主 CDN：自适应线路 + 最多两条最高码率变体。
  pushLine({
    id: `cdn-${primary.cdn.id}`,
    provider_id: `cdn-${primary.cdn.id}`,
    label: `${primary.cdn.name} · 自适应`,
    url: primary.masterUrl,
    url_kind: "live_hls",
    resolve_required: false,
    preference_weight: weightAt(lines.length),
    quality: "自适应",
  });
  for (let vi = 0; vi < Math.min(2, primary.variants.length); vi++) {
    const v = primary.variants[vi];
    const ql = variantQualityLabel(v, vi);
    pushLine({
      id: `cdn-${primary.cdn.id}-v${vi}`,
      provider_id: `cdn-${primary.cdn.id}-v${vi}`,
      label: `${primary.cdn.name} · ${ql}`,
      url: v.url,
      url_kind: "live_hls",
      resolve_required: false,
      preference_weight: weightAt(lines.length),
      quality: ql,
    });
  }

  // 备用 CDN：自适应线路（实测可达，排在未探测线路之前）。
  for (const backup of backups) {
    if (lines.length >= MAX_VIDEO_LINES) break;
    pushLine({
      id: `cdn-${backup.cdn.id}`,
      provider_id: `cdn-${backup.cdn.id}`,
      label: `${backup.cdn.name} · 自适应`,
      url: backup.masterUrl,
      url_kind: "live_hls",
      resolve_required: false,
      preference_weight: weightAt(lines.length),
      quality: "自适应",
    });
  }

  // 未探测的 CDN 作为兜底线路（主机端打开失败时会逐条尝试）。
  for (const cdn of orderedCdns) {
    if (lines.length >= MAX_VIDEO_LINES) break;
    if (probeCdns.some((p) => p.id === cdn.id)) continue;
    pushLine({
      id: `cdn-${cdn.id}`,
      provider_id: `cdn-${cdn.id}`,
      label: `${cdn.name} · 自适应`,
      url: masterURL(cdn, ch.slug, vdn),
      url_kind: "live_hls",
      resolve_required: false,
      preference_weight: weightAt(lines.length),
      quality: "自适应",
    });
  }

  // 伴音线路：只有部分频道存在，先探测再加。
  const audio = (vdn && vdn.audioUrl) || (await probeAudioPlaylist(ch.slug));
  if (audio) {
    pushLine({
      id: "audio",
      provider_id: "audio",
      label: "伴音 · 仅声音",
      url: audio,
      url_kind: "live_audio",
      resolve_required: false,
      preference_weight: 5,
      quality: "伴音",
    });
  }

  return { lines, primaryCdnId: primary.cdn.id };
}

function pickPreferredLine(lines: LineOption[], preferredProviderId: string, primaryCdnId: string): LineOption {
  const pref = (preferredProviderId || "").trim().toLowerCase();
  if (!pref) return lines[0];
  if (pref === "primary") {
    const hit = lines.find((l) => l.id === `cdn-${primaryCdnId}`);
    if (hit) return hit;
  }
  if (pref === "fallback") {
    // 备用线路 = 第一条非主 CDN 的自适应线路（变体线路 id 形如 cdn-txy-v0，需排除）。
    const hit = lines.find(
      (l) =>
        l.id.startsWith("cdn-") &&
        !l.id.startsWith(`cdn-${primaryCdnId}-`) &&
        l.id !== `cdn-${primaryCdnId}`
    );
    if (hit) return hit;
  }
  const exact = lines.find(
    (l) => l.provider_id.toLowerCase() === pref || l.id.toLowerCase() === pref
  );
  if (exact) return exact;
  return lines[0];
}

export async function resolveEpisode(episodeToken: string): Promise<EpisodeResolve> {
  const ch = requireAnyChannel(episodeToken);
  const [built, info] = await Promise.all([buildAnyLines(ch), loadEpgForAnyChannel(ch)]);
  return {
    episode_id: ch.slug,
    episode_token: ch.slug,
    display_name: displayNameForAny(ch, info),
    episode_number: 1,
    lines: built.lines,
  };
}

export async function resolvePlayable(
  episodeToken: string,
  preferredProviderId: string
): Promise<ResolvedStream> {
  const ch = requireAnyChannel(episodeToken);
  const [built, info] = await Promise.all([buildAnyLines(ch), loadEpgForAnyChannel(ch)]);
  if (built.lines.length === 0) {
    throw new Error("该频道暂无可用直播流，请稍后重试");
  }
  const chosen = pickAnyPreferredLine(built.lines, preferredProviderId, built.primaryCdnId);
  return {
    stream_url: chosen.url,
    url_kind: chosen.url_kind,
    is_live: true,
    provider_id: chosen.provider_id,
    label: chosen.label,
    headers: headersForChannel(ch, chosen.id),
    episode_id: ch.slug,
    episode_token: ch.slug,
    display_name: displayNameForAny(ch, info),
    lines: built.lines,
  };
}
