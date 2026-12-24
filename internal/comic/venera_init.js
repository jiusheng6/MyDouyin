// Pure-JS Venera / Venera-Next / VeneraX ComicSource runtime preamble.
// Backed by Go host function globalThis.sendMessage(msg).

function __toUint8Array(val) {
  if (val == null) return new Uint8Array(0);
  if (val instanceof Uint8Array) return val;
  if (val instanceof ArrayBuffer) return new Uint8Array(val);
  if (ArrayBuffer.isView(val)) {
    return new Uint8Array(val.buffer, val.byteOffset, val.byteLength);
  }
  if (Array.isArray(val)) return new Uint8Array(val);
  if (typeof val === "string") {
    const ab = sendMessage({ method: "convert", type: "utf8", value: val, isEncode: true });
    return ab instanceof Uint8Array ? ab : new Uint8Array(ab);
  }
  return new Uint8Array(0);
}

function __wrapBytes(res) {
  let u8;
  if (res == null) u8 = new Uint8Array(0);
  else if (res instanceof Uint8Array) u8 = res;
  else if (res instanceof ArrayBuffer) return res;
  else if (ArrayBuffer.isView(res)) {
    u8 = new Uint8Array(res.buffer, res.byteOffset, res.byteLength);
  } else if (Array.isArray(res)) {
    u8 = new Uint8Array(res);
  } else {
    u8 = new Uint8Array(0);
  }
  return u8.buffer.slice(u8.byteOffset, u8.byteOffset + u8.byteLength);
}

class Cookie {
  constructor({ name, value, domain, path } = {}) {
    this.name = name != null ? String(name) : "";
    this.value = value != null ? String(value) : "";
    this.domain = domain != null ? String(domain) : "";
    this.path = path != null ? String(path) : "/";
  }
}

class Comic {
  constructor({
    id,
    title,
    subTitle,
    subtitle,
    cover,
    tags,
    description,
    maxPage,
    language,
    stars,
    favoriteId,
  } = {}) {
    this.id = id != null ? String(id) : "";
    this.title = title != null ? String(title) : "";
    this.subTitle = subTitle != null ? String(subTitle) : (subtitle != null ? String(subtitle) : "");
    this.subtitle = this.subTitle;
    this.cover = cover != null ? String(cover) : "";
    this.tags = Array.isArray(tags) ? tags.map((t) => String(t)) : [];
    this.description = description != null ? String(description) : "";
    this.maxPage = maxPage != null ? Number(maxPage) : 0;
    this.language = language != null ? String(language) : "";
    this.stars = stars != null ? Number(stars) : 0;
    this.favoriteId = favoriteId != null ? String(favoriteId) : "";
  }
}

class ComicDetails {
  constructor({
    id,
    title,
    subtitle,
    subTitle,
    cover,
    description,
    tags,
    chapters,
    isFavorite,
    subId,
    thumbnails,
    recommend,
    commentCount,
    likesCount,
    isLiked,
    uploader,
    updateTime,
    uploadTime,
    url,
    stars,
    maxPage,
    language,
  } = {}) {
    this.id = id != null ? String(id) : "";
    this.title = title != null ? String(title) : "";
    this.subtitle = subtitle != null ? String(subtitle) : (subTitle != null ? String(subTitle) : "");
    this.subTitle = this.subtitle;
    this.cover = cover != null ? String(cover) : "";
    this.description = description != null ? String(description) : "";
    this.tags = tags != null ? tags : {};
    this.chapters = chapters !== undefined ? chapters : null;
    this.isFavorite = Boolean(isFavorite);
    this.subId = subId != null ? String(subId) : "";
    this.thumbnails = Array.isArray(thumbnails) ? thumbnails : [];
    this.recommend = Array.isArray(recommend) ? recommend : [];
    this.commentCount = commentCount != null ? Number(commentCount) : 0;
    this.likesCount = likesCount != null ? Number(likesCount) : 0;
    this.isLiked = Boolean(isLiked);
    this.uploader = uploader != null ? String(uploader) : "";
    this.updateTime = updateTime != null ? String(updateTime) : "";
    this.uploadTime = uploadTime != null ? String(uploadTime) : "";
    this.url = url != null ? String(url) : "";
    this.stars = stars != null ? Number(stars) : 0;
    this.maxPage = maxPage != null ? Number(maxPage) : 0;
    this.language = language != null ? String(language) : "";
  }
}

class Comment {
  constructor({ userName, avatar, content, time, replyCount, id, isLiked, score, voteStatus } = {}) {
    this.userName = userName != null ? String(userName) : "";
    this.avatar = avatar != null ? String(avatar) : "";
    this.content = content != null ? String(content) : "";
    this.time = time != null ? String(time) : "";
    this.replyCount = replyCount != null ? Number(replyCount) : 0;
    this.id = id != null ? String(id) : "";
    this.isLiked = Boolean(isLiked);
    this.score = score != null ? Number(score) : 0;
    this.voteStatus = voteStatus != null ? Number(voteStatus) : 0;
  }
}

class ImageLoadingConfig {
  constructor(opts = {}) {
    Object.assign(this, opts);
  }
}

const APP = {
  version: "1.6.0",
  locale: "zh_CN",
  platform: "desktop",
};

function log(level, title, content) {
  try {
    sendMessage({
      method: "log",
      level: level != null ? String(level) : "info",
      title: title != null ? String(title) : "",
      content: content != null ? String(content) : "",
    });
  } catch (_) {}
}

const console = {
  log(...args) {
    log("info", "console", args.map(__formatConsoleArg).join(" "));
  },
  info(...args) {
    log("info", "console", args.map(__formatConsoleArg).join(" "));
  },
  warn(...args) {
    log("warning", "console", args.map(__formatConsoleArg).join(" "));
  },
  error(...args) {
    log("error", "console", args.map(__formatConsoleArg).join(" "));
  },
  debug(...args) {
    log("debug", "console", args.map(__formatConsoleArg).join(" "));
  },
};

function __formatConsoleArg(a) {
  if (typeof a === "string") return a;
  if (a instanceof Error) return a.stack || a.message || String(a);
  try {
    return JSON.stringify(a);
  } catch (_) {
    return String(a);
  }
}

function __encodePromptImageBase64(image) {
  if (image == null) return "";
  if (typeof image === "string") return image;
  const u8 = __toUint8Array(image);
  if (u8.byteLength === 0) return "";
  return Convert.encodeBase64(u8);
}

const UI = {
  showMessage(message) {
    const text = message != null ? String(message) : "";
    log("info", "UI.showMessage", text);
    try {
      sendMessage({ method: "ui", action: "message", message: text });
    } catch (_) {}
  },
  showDialog(title, content, actions) {
    const t = title != null ? String(title) : "";
    const c = content != null ? String(content) : "";
    log("info", "UI.showDialog", `${t}: ${c}`);
    try {
      sendMessage({ method: "ui", action: "dialog", title: t, message: c });
    } catch (_) {}
  },
  launchUrl(url) {
    log("info", "UI.launchUrl", url != null ? String(url) : "");
  },
  showLoading(onCancel) {
    return 0;
  },
  cancelLoading(id) {},
  async showInputDialog(title, validator, image) {
    const titleStr = title != null ? String(title) : "";
    const imageBase64 = __encodePromptImageBase64(image);
    let message = "";
    const maxRetries = 3;
    for (let attempt = 0; attempt <= maxRetries; attempt++) {
      const res = await sendMessage({
        method: "ui",
        action: "input",
        title: titleStr,
        message,
        imageBase64,
      });
      if (!res || res.cancelled) {
        return null;
      }
      const value = res.value != null ? String(res.value) : "";
      if (typeof validator === "function") {
        const check = await validator(value);
        if (typeof check === "string" && check.length > 0) {
          message = check;
          continue;
        }
      }
      return value;
    }
    return null;
  },
  async showSelectDialog(title, options, initialIndex) {
    const opts = Array.isArray(options) ? options.map((o) => String(o ?? "")) : [];
    const initIdx = initialIndex != null && Number.isFinite(Number(initialIndex)) ? Math.trunc(Number(initialIndex)) : 0;
    const res = await sendMessage({
      method: "ui",
      action: "select",
      title: title != null ? String(title) : "",
      options: opts,
      initialIndex: initIdx,
    });
    if (!res || res.cancelled) {
      return null;
    }
    const idx = typeof res.index === "number" ? res.index : Number(res.index);
    return Number.isFinite(idx) ? Math.trunc(idx) : 0;
  },
};

function createUuid() {
  return sendMessage({ method: "uuid" });
}

function randomInt(min, max) {
  min = Math.ceil(Number(min) || 0);
  max = Math.floor(Number(max) || 0);
  if (max < min) {
    const t = min;
    min = max;
    max = t;
  }
  return Math.floor(Math.random() * (max - min + 1)) + min;
}

function randomDouble(min, max) {
  min = Number(min) || 0;
  max = Number(max) || 1;
  return Math.random() * (max - min) + min;
}

async function compute(func, ...args) {
  if (typeof func === "string") {
    const fn = (0, eval)(func);
    if (typeof fn !== "function") {
      throw new Error("compute: code string did not evaluate to a function");
    }
    return await fn(...args);
  }
  if (typeof func === "function") {
    return await func(...args);
  }
  throw new Error("compute: first argument must be a function or code string");
}

const Convert = {
  encodeUtf8(str) {
    return __wrapBytes(sendMessage({ method: "convert", type: "utf8", value: String(str ?? ""), isEncode: true }));
  },
  decodeUtf8(bytes) {
    return sendMessage({ method: "convert", type: "utf8", value: __toUint8Array(bytes), isEncode: false });
  },
  encodeGbk(str) {
    return __wrapBytes(sendMessage({ method: "convert", type: "gbk", value: String(str ?? ""), isEncode: true }));
  },
  decodeGbk(bytes) {
    return sendMessage({ method: "convert", type: "gbk", value: __toUint8Array(bytes), isEncode: false });
  },
  encodeBase64(bytes) {
    return sendMessage({ method: "convert", type: "base64", value: __toUint8Array(bytes), isEncode: true });
  },
  decodeBase64(str) {
    return __wrapBytes(sendMessage({ method: "convert", type: "base64", value: String(str ?? ""), isEncode: false }));
  },
  hexEncode(bytes) {
    return sendMessage({ method: "convert", type: "hex", value: __toUint8Array(bytes) });
  },
  md5(bytes) {
    return __wrapBytes(sendMessage({ method: "convert", type: "md5", value: __toUint8Array(bytes) }));
  },
  sha1(bytes) {
    return __wrapBytes(sendMessage({ method: "convert", type: "sha1", value: __toUint8Array(bytes) }));
  },
  sha256(bytes) {
    return __wrapBytes(sendMessage({ method: "convert", type: "sha256", value: __toUint8Array(bytes) }));
  },
  sha512(bytes) {
    return __wrapBytes(sendMessage({ method: "convert", type: "sha512", value: __toUint8Array(bytes) }));
  },
  hmac(key, value, hash) {
    return __wrapBytes(sendMessage({
      method: "convert",
      type: "hmac",
      key: __toUint8Array(key),
      value: __toUint8Array(value),
      hash: String(hash || "sha256"),
      isString: false,
    }));
  },
  hmacString(key, value, hash) {
    return sendMessage({
      method: "convert",
      type: "hmac",
      key: __toUint8Array(key),
      value: __toUint8Array(value),
      hash: String(hash || "sha256"),
      isString: true,
    });
  },
  encryptAesEcb(value, key) {
    return __wrapBytes(sendMessage({
      method: "convert",
      type: "aes-ecb",
      value: __toUint8Array(value),
      key: __toUint8Array(key),
      isEncode: true,
    }));
  },
  decryptAesEcb(value, key) {
    return __wrapBytes(sendMessage({
      method: "convert",
      type: "aes-ecb",
      value: __toUint8Array(value),
      key: __toUint8Array(key),
      isEncode: false,
    }));
  },
  encryptAesCbc(value, key, iv) {
    return __wrapBytes(sendMessage({
      method: "convert",
      type: "aes-cbc",
      value: __toUint8Array(value),
      key: __toUint8Array(key),
      iv: __toUint8Array(iv),
      isEncode: true,
    }));
  },
  decryptAesCbc(value, key, iv) {
    return __wrapBytes(sendMessage({
      method: "convert",
      type: "aes-cbc",
      value: __toUint8Array(value),
      key: __toUint8Array(key),
      iv: __toUint8Array(iv),
      isEncode: false,
    }));
  },
  encryptAesCfb(value, key, iv, blockSize) {
    return __wrapBytes(sendMessage({
      method: "convert",
      type: "aes-cfb",
      value: __toUint8Array(value),
      key: __toUint8Array(key),
      iv: __toUint8Array(iv),
      blockSize: blockSize != null ? Number(blockSize) : 16,
      isEncode: true,
    }));
  },
  decryptAesCfb(value, key, iv, blockSize) {
    return __wrapBytes(sendMessage({
      method: "convert",
      type: "aes-cfb",
      value: __toUint8Array(value),
      key: __toUint8Array(key),
      iv: __toUint8Array(iv),
      blockSize: blockSize != null ? Number(blockSize) : 16,
      isEncode: false,
    }));
  },
  encryptAesOfb(value, key, iv, blockSize) {
    return __wrapBytes(sendMessage({
      method: "convert",
      type: "aes-ofb",
      value: __toUint8Array(value),
      key: __toUint8Array(key),
      iv: __toUint8Array(iv),
      blockSize: blockSize != null ? Number(blockSize) : 16,
      isEncode: true,
    }));
  },
  decryptAesOfb(value, key, iv, blockSize) {
    return __wrapBytes(sendMessage({
      method: "convert",
      type: "aes-ofb",
      value: __toUint8Array(value),
      key: __toUint8Array(key),
      iv: __toUint8Array(iv),
      blockSize: blockSize != null ? Number(blockSize) : 16,
      isEncode: false,
    }));
  },
  decryptRsa(value, key) {
    return __wrapBytes(sendMessage({
      method: "convert",
      type: "rsa",
      value: __toUint8Array(value),
      key: String(key ?? ""),
      isEncode: false,
    }));
  },
};

if (typeof globalThis.btoa !== "function") {
  globalThis.btoa = (str) => Convert.encodeBase64(Convert.encodeUtf8(String(str)));
}
if (typeof globalThis.atob !== "function") {
  globalThis.atob = (str) => Convert.decodeUtf8(Convert.decodeBase64(String(str)));
}

function __normalizeHeaders(headers) {
  const out = {};
  if (!headers) return out;
  if (typeof headers.forEach === "function") {
    headers.forEach((v, k) => {
      out[String(k)] = String(v);
    });
    return out;
  }
  for (const k of Object.keys(headers)) {
    if (headers[k] != null) out[k] = String(headers[k]);
  }
  return out;
}

const Network = {
  async sendRequest(method, url, headers, data) {
    return await sendMessage({
      method: "http",
      http_method: String(method || "GET").toUpperCase(),
      url: String(url || ""),
      headers: __normalizeHeaders(headers),
      data: data === undefined ? null : data,
    });
  },
  async get(url, headers) {
    return await this.sendRequest("GET", url, headers, null);
  },
  async post(url, headers, data) {
    return await this.sendRequest("POST", url, headers, data);
  },
  async put(url, headers, data) {
    return await this.sendRequest("PUT", url, headers, data);
  },
  async patch(url, headers, data) {
    return await this.sendRequest("PATCH", url, headers, data);
  },
  async delete(url, headers) {
    return await this.sendRequest("DELETE", url, headers, null);
  },
  async fetchBytes(method, url, headers, data) {
    let m = method;
    let u = url;
    let h = headers;
    let d = data;
    if (typeof method === "string" && /^https?:\/\//i.test(method)) {
      m = "GET";
      u = method;
      h = url;
      d = headers;
    }
    const res = await sendMessage({
      method: "http_bytes",
      http_method: String(m || "GET").toUpperCase(),
      url: String(u || ""),
      headers: __normalizeHeaders(h),
      data: d === undefined ? null : d,
    });
    const wrapped = __wrapBytes(res.bytes);
    return {
      status: res.status,
      headers: res.headers || {},
      body: wrapped,
      bytes: wrapped,
    };
  },
  setCookies(url, cookies) {
    const list = Array.isArray(cookies)
      ? cookies.map((c) => ({
          name: c && c.name != null ? String(c.name) : "",
          value: c && c.value != null ? String(c.value) : "",
          domain: c && c.domain != null ? String(c.domain) : "",
          path: c && c.path != null ? String(c.path) : "/",
        }))
      : [];
    return sendMessage({ method: "cookie", function: "set", url: String(url || ""), cookies: list });
  },
  getCookies(url) {
    const res = sendMessage({ method: "cookie", function: "get", url: String(url || "") });
    if (!Array.isArray(res)) return [];
    return res.map((c) => new Cookie(c));
  },
  deleteCookies(url) {
    return sendMessage({ method: "cookie", function: "delete", url: String(url || "") });
  },
};

async function fetch(input, init) {
  let url = "";
  let method = "GET";
  let headers = {};
  let body = null;
  if (typeof input === "string") {
    url = input;
  } else if (input && typeof input === "object") {
    url = String(input.url || input.href || input);
    if (input.method) method = input.method;
    if (input.headers) headers = __normalizeHeaders(input.headers);
    if (input.body !== undefined) body = input.body;
  }
  if (init && typeof init === "object") {
    if (init.method) method = init.method;
    if (init.headers) headers = Object.assign(headers, __normalizeHeaders(init.headers));
    if (init.body !== undefined) body = init.body;
  }
  const res = await Network.fetchBytes(method, url, headers, body);
  const rawHeaders = res.headers || {};
  // Plain object with direct lowercase header properties (Venera JS spec) plus
  // non-enumerable Fetch Headers helper methods.
  const headersObj = Object.assign({}, rawHeaders);
  Object.defineProperties(headersObj, {
    get: {
      value(name) {
        const k = String(name || "").toLowerCase();
        return Object.prototype.hasOwnProperty.call(rawHeaders, k) ? rawHeaders[k] : null;
      },
    },
    has: {
      value(name) {
        return Object.prototype.hasOwnProperty.call(rawHeaders, String(name || "").toLowerCase());
      },
    },
    forEach: {
      value(cb) {
        for (const k of Object.keys(rawHeaders)) cb(rawHeaders[k], k, headersObj);
      },
    },
    entries: {
      value() {
        return Object.entries(rawHeaders)[Symbol.iterator]();
      },
    },
  });
  const bytes = __toUint8Array(res.bytes);
  return {
    status: res.status,
    ok: res.status >= 200 && res.status < 300,
    statusText: "",
    url,
    headers: headersObj,
    async bytes() {
      return bytes;
    },
    async arrayBuffer() {
      return bytes.buffer.slice(bytes.byteOffset, bytes.byteOffset + bytes.byteLength);
    },
    async text() {
      return Convert.decodeUtf8(bytes);
    },
    async json() {
      return JSON.parse(Convert.decodeUtf8(bytes));
    },
  };
}

class HtmlNode {
  constructor(key) {
    this.key = key;
  }
  get text() {
    return sendMessage({ method: "html", function: "node_text", key: this.key });
  }
  get type() {
    return sendMessage({ method: "html", function: "node_type", key: this.key });
  }
  toElement() {
    const k = sendMessage({ method: "html", function: "node_toElement", key: this.key });
    return k != null && k > 0 ? new HtmlElement(k) : null;
  }
}

class HtmlElement {
  constructor(key) {
    this.key = key;
  }
  get text() {
    return sendMessage({ method: "html", function: "getText", key: this.key });
  }
  get attributes() {
    return sendMessage({ method: "html", function: "getAttributes", key: this.key }) || {};
  }
  get children() {
    const keys = sendMessage({ method: "html", function: "getChildren", key: this.key }) || [];
    return keys.map((k) => new HtmlElement(k));
  }
  get nodes() {
    const keys = sendMessage({ method: "html", function: "getNodes", key: this.key }) || [];
    return keys.map((k) => new HtmlNode(k));
  }
  get innerHTML() {
    return sendMessage({ method: "html", function: "getInnerHTML", key: this.key });
  }
  get parent() {
    const k = sendMessage({ method: "html", function: "getParent", key: this.key });
    return k != null && k > 0 ? new HtmlElement(k) : null;
  }
  get classNames() {
    return sendMessage({ method: "html", function: "getClassNames", key: this.key }) || [];
  }
  get id() {
    return sendMessage({ method: "html", function: "getId", key: this.key }) || "";
  }
  get localName() {
    return sendMessage({ method: "html", function: "getLocalName", key: this.key }) || "";
  }
  get previousElementSibling() {
    const k = sendMessage({ method: "html", function: "getPreviousSibling", key: this.key });
    return k != null && k > 0 ? new HtmlElement(k) : null;
  }
  get nextElementSibling() {
    const k = sendMessage({ method: "html", function: "getNextSibling", key: this.key });
    return k != null && k > 0 ? new HtmlElement(k) : null;
  }
  querySelector(query) {
    const k = sendMessage({ method: "html", function: "dom_querySelector", key: this.key, data: String(query || "") });
    return k != null && k > 0 ? new HtmlElement(k) : null;
  }
  querySelectorAll(query) {
    const keys = sendMessage({ method: "html", function: "dom_querySelectorAll", key: this.key, data: String(query || "") }) || [];
    return keys.map((k) => new HtmlElement(k));
  }
  dispose() {
    sendMessage({ method: "html", function: "dispose", key: this.key });
  }
}

class HtmlDocument {
  constructor(html) {
    this.key = sendMessage({ method: "html", function: "parse", data: String(html ?? "") });
  }
  querySelector(query) {
    const k = sendMessage({ method: "html", function: "querySelector", key: this.key, data: String(query || "") });
    return k != null && k > 0 ? new HtmlElement(k) : null;
  }
  querySelectorAll(query) {
    const keys = sendMessage({ method: "html", function: "querySelectorAll", key: this.key, data: String(query || "") }) || [];
    return keys.map((k) => new HtmlElement(k));
  }
  getElementById(id) {
    const k = sendMessage({ method: "html", function: "getElementById", key: this.key, data: String(id || "") });
    return k != null && k > 0 ? new HtmlElement(k) : null;
  }
  dispose() {
    sendMessage({ method: "html", function: "dispose", key: this.key });
  }
}

class ComicSource {
  name = "";
  key = "";
  version = "";
  minAppVersion = "";
  url = "";
  description = "";

  constructor() {
    globalThis.__veneraLastInstance = this;
  }

  init() {}

  loadSetting(key) {
    const val = sendMessage({ method: "load_setting", key: String(key) });
    if (val !== null && val !== undefined) return val;
    if (this.settings && this.settings[key] && this.settings[key].default !== undefined) {
      return this.settings[key].default;
    }
    return null;
  }

  saveSetting(key, value) {
    sendMessage({ method: "save_setting", key: String(key), value });
  }

  loadData(key) {
    return sendMessage({ method: "load_data", key: String(key) });
  }

  saveData(key, data) {
    sendMessage({ method: "save_data", key: String(key), data });
  }

  deleteData(key) {
    sendMessage({ method: "delete_data", key: String(key) });
  }

  translate(key) {
    if (this.translation && typeof this.translation === "object") {
      const loc = this.translation[APP.locale] || this.translation["zh_CN"] || this.translation["en_US"];
      if (loc && loc[key] !== undefined) return String(loc[key]);
    }
    return String(key ?? "");
  }

  get isLogged() {
    return Boolean(sendMessage({ method: "is_logged" }));
  }
}

// Source registration & bridge
globalThis.__veneraSource = null;
globalThis.__veneraLastInstance = null;
globalThis.__veneraImgCallbacks = Object.create(null);
globalThis.__veneraImgSeq = 1;

function __veneraRegisterSource(cls) {
  if (globalThis.__veneraSource instanceof ComicSource) {
    return globalThis.__veneraSource;
  }
  if (typeof cls === "function") {
    globalThis.__veneraSource = new cls();
    return globalThis.__veneraSource;
  }
  if (globalThis.__veneraLastInstance instanceof ComicSource) {
    globalThis.__veneraSource = globalThis.__veneraLastInstance;
    return globalThis.__veneraSource;
  }
  for (const k of Object.keys(globalThis)) {
    try {
      const v = globalThis[k];
      if (v instanceof ComicSource) {
        globalThis.__veneraSource = v;
        return v;
      }
      if (typeof v === "function" && v !== ComicSource && v.prototype instanceof ComicSource) {
        globalThis.__veneraSource = new v();
        return globalThis.__veneraSource;
      }
    } catch (_) {}
  }
  throw new Error("venera: no ComicSource subclass found in script");
}

function __requireSource() {
  const s = globalThis.__veneraSource;
  if (!s) throw new Error("venera: source not registered");
  return s;
}

function __normalizeComic(c) {
  if (!c || typeof c !== "object") return null;
  return {
    id: c.id != null ? String(c.id) : "",
    title: c.title != null ? String(c.title) : "",
    subtitle: c.subTitle != null ? String(c.subTitle) : (c.subtitle != null ? String(c.subtitle) : ""),
    cover: c.cover != null ? String(c.cover) : "",
    tags: Array.isArray(c.tags) ? c.tags.map((t) => String(t)) : [],
    description: c.description != null ? String(c.description) : "",
    language: c.language != null ? String(c.language) : "",
    stars: c.stars != null ? Number(c.stars) : 0,
    maxPage: c.maxPage != null ? Number(c.maxPage) : 0,
    favoriteId: c.favoriteId != null ? String(c.favoriteId) : "",
  };
}

function __normalizeComicList(list) {
  if (!Array.isArray(list)) return [];
  const out = [];
  for (const item of list) {
    const n = __normalizeComic(item);
    if (n) out.push(n);
  }
  return out;
}

function __normalizeTagGroups(tags) {
  const out = {};
  if (!tags) return out;
  if (tags instanceof Map) {
    for (const [k, v] of tags.entries()) {
      out[String(k)] = Array.isArray(v) ? v.map(String) : [String(v)];
    }
    return out;
  }
  if (Array.isArray(tags)) {
    out["tags"] = tags.map(String);
    return out;
  }
  if (typeof tags === "object") {
    for (const k of Object.keys(tags)) {
      const v = tags[k];
      out[String(k)] = Array.isArray(v) ? v.map(String) : (v != null ? [String(v)] : []);
    }
  }
  return out;
}

function __entriesOf(obj) {
  if (obj instanceof Map) return Array.from(obj.entries());
  if (obj && typeof obj === "object") return Object.entries(obj);
  return [];
}

function __isChapterContainer(v) {
  return v != null && (v instanceof Map || Array.isArray(v) || typeof v === "object");
}

function __normalizeChapterItems(raw, groupTitle) {
  const out = [];
  if (!raw) return out;
  if (Array.isArray(raw)) {
    for (const item of raw) {
      if (item && typeof item === "object") {
        out.push({
          id: item.id != null ? String(item.id) : "",
          title: item.title != null ? String(item.title) : "",
          group: groupTitle,
        });
      }
    }
    return out;
  }
  for (const [k, v] of __entriesOf(raw)) {
    out.push({
      id: String(k),
      title: v != null ? String(v) : String(k),
      group: groupTitle,
    });
  }
  return out;
}

function __normalizeChapters(chapters) {
  if (chapters == null) return [];
  // Array forms: [{id, title}] OR [{title, chapters: [...]}]
  if (Array.isArray(chapters)) {
    if (chapters.length === 0) return [];
    const first = chapters[0];
    if (first && typeof first === "object" && "chapters" in first) {
      return chapters.map((g) => {
        const title = g && g.title != null ? String(g.title) : "";
        return {
          title,
          chapters: __normalizeChapterItems(g ? g.chapters : null, title),
        };
      });
    }
    return [{ title: "", chapters: __normalizeChapterItems(chapters, "") }];
  }
  // Map or plain object: either {id: title} OR {groupTitle: {id: title} | Map | Array}
  const entries = __entriesOf(chapters);
  if (entries.length === 0) return [];
  const firstVal = entries[0][1];
  if (__isChapterContainer(firstVal)) {
    return entries.map(([gTitle, gVal]) => {
      const title = String(gTitle);
      return {
        title,
        chapters: __normalizeChapterItems(gVal, title),
      };
    });
  }
  return [{
    title: "",
    chapters: entries.map(([id, title]) => ({
      id: String(id),
      title: title != null ? String(title) : String(id),
      group: "",
    })),
  }];
}

function __parseOptionToken(opt) {
  if (opt && typeof opt === "object") {
    const val = opt.value != null ? String(opt.value) : "";
    const text = opt.text != null ? String(opt.text) : val;
    return { value: val, text };
  }
  const s = String(opt ?? "");
  // Split on the LAST hyphen so both "-全部" (value "", text "全部") and
  // "-id-最新上架" (value "-id", text "最新上架") parse per Venera convention.
  const dash = s.lastIndexOf("-");
  if (dash >= 0) {
    return { value: s.slice(0, dash), text: s.slice(dash + 1) };
  }
  return { value: s, text: s };
}

function __optionVisibleForCategory(item, category) {
  if (!item || typeof item !== "object") return false;
  if (category == null || category === "") return true;
  const cat = String(category);
  if (Array.isArray(item.showWhen) && item.showWhen.length > 0) {
    if (!item.showWhen.map(String).includes(cat)) return false;
  }
  if (Array.isArray(item.notShowWhen) && item.notShowWhen.length > 0) {
    if (item.notShowWhen.map(String).includes(cat)) return false;
  }
  return true;
}

function __defaultOptionsFor(optionList, provided, category) {
  const hasProvided = Array.isArray(provided) && provided.length > 0;
  const visible = Array.isArray(optionList)
    ? optionList.filter((item) => __optionVisibleForCategory(item, category))
    : [];
  const out = [];
  for (let i = 0; i < visible.length; i++) {
    if (hasProvided && provided[i] !== undefined) {
      out.push(provided[i] === null ? null : String(provided[i]));
      continue;
    }
    const item = visible[i];
    if (item && item.default !== undefined) {
      if (item.default === null) {
        out.push(null);
      } else if (Array.isArray(item.default)) {
        out.push(JSON.stringify(item.default));
      } else {
        out.push(String(item.default));
      }
      continue;
    }
    const opts = item && Array.isArray(item.options) ? item.options : [];
    if (opts.length > 0) {
      out.push(__parseOptionToken(opts[0]).value);
    } else {
      out.push("");
    }
  }
  return out;
}

function __normalizeCategoryEntry(item, fallbackParam, fallbackAction) {
  const actionFallback = fallbackAction || "category";
  if (typeof item === "string") {
    return {
      label: item,
      category: item,
      param: fallbackParam != null ? String(fallbackParam) : "",
      action: actionFallback,
    };
  }
  if (!item || typeof item !== "object") return null;
  const label = item.label != null ? String(item.label) : String(item.category || "");
  let category = item.category != null ? String(item.category) : label;
  let param = item.param != null ? String(item.param) : (fallbackParam != null ? String(fallbackParam) : "");
  let action = item.action != null ? String(item.action) : actionFallback;

  const target = item.target;
  if (target && typeof target === "object") {
    if (target.page != null) action = String(target.page);
    else if (target.action != null) action = String(target.action);
    const attrs = target.attributes && typeof target.attributes === "object" ? target.attributes : null;
    if (attrs) {
      if (attrs.category != null) category = String(attrs.category);
      else if (attrs.text != null) category = String(attrs.text);
      if (attrs.param != null) param = String(attrs.param);
    }
    if (target.keyword != null && (!attrs || attrs.category == null)) {
      category = String(target.keyword);
    }
    if (target.param != null && (!attrs || attrs.param == null)) {
      param = String(target.param);
    }
  }
  return { label: label || category, category: category || label, param, action };
}

const __veneraBridge = {
  async init() {
    const s = __requireSource();
    if (typeof s.init === "function") {
      await s.init();
    }
    return true;
  },

  meta() {
    const s = __requireSource();
    const settingsSchema = [];
    if (s.settings && typeof s.settings === "object") {
      for (const key of Object.keys(s.settings)) {
        const def = s.settings[key];
        if (!def || typeof def !== "object") continue;
        const field = {
          key,
          title: def.title != null ? String(def.title) : key,
          type: def.type != null ? String(def.type) : "input",
          default: def.default !== undefined ? def.default : null,
        };
        if (Array.isArray(def.options)) {
          field.options = def.options.map((o) => {
            if (o && typeof o === "object") {
              return {
                value: o.value != null ? String(o.value) : "",
                text: o.text != null ? String(o.text) : (o.value != null ? String(o.value) : ""),
              };
            }
            const sv = String(o ?? "");
            return { value: sv, text: sv };
          });
        }
        settingsSchema.push(field);
      }
    }
    const exploreTabs = [];
    if (Array.isArray(s.explore)) {
      for (let i = 0; i < s.explore.length; i++) {
        const e = s.explore[i];
        if (!e) continue;
        exploreTabs.push({
          index: i,
          title: e.title != null ? String(e.title) : `Tab ${i + 1}`,
          type: e.type != null ? String(e.type) : "multiPageComicList",
        });
      }
    }
    const acc = s.account || null;
    const siteCandidates = [];
    const pushCand = (v) => {
      if (typeof v === "string" && v.trim() !== "") {
        siteCandidates.push(v.trim());
      } else if (Array.isArray(v)) {
        for (const item of v) {
          if (typeof item === "string" && item.trim() !== "") {
            siteCandidates.push(item.trim());
          }
        }
      }
    };
    const candProps = [
      "baseUrl",
      "baseURL",
      "siteUrl",
      "siteURL",
      "webUrl",
      "webURL",
      "homeUrl",
      "homeURL",
      "domain",
      "domains",
      "host",
      "apiUrl",
      "apiURL",
      "api",
      "url",
    ];
    for (const prop of candProps) {
      try {
        pushCand(s[prop]);
      } catch (_) {}
    }
    return {
      key: s.key != null ? String(s.key) : "",
      name: s.name != null ? String(s.name) : "",
      version: s.version != null ? String(s.version) : "",
      minAppVersion: s.minAppVersion != null ? String(s.minAppVersion) : "",
      url: s.url != null ? String(s.url) : "",
      description: s.description != null ? String(s.description) : "",
      settingsSchema,
      hasAccount: Boolean(acc),
      hasAccountLogin: Boolean(acc && typeof acc.login === "function"),
      hasCookieLogin: Boolean(acc && acc.loginWithCookies && typeof acc.loginWithCookies.validate === "function"),
      hasWebLogin: Boolean(acc && acc.loginWithWebview && acc.loginWithWebview.url),
      webLoginUrl: acc && acc.loginWithWebview && acc.loginWithWebview.url ? String(acc.loginWithWebview.url) : "",
      hasFavorites: Boolean(s.favorites),
      hasExplore: exploreTabs.length > 0,
      hasCategory: Boolean(s.category && s.categoryComics),
      hasSearch: Boolean(s.search && (typeof s.search.load === "function" || typeof s.search.loadNext === "function")),
      exploreTabs,
      siteCandidates,
    };
  },

  async explore(tabIdx, page, next) {
    const s = __requireSource();
    if (!Array.isArray(s.explore) || tabIdx < 0 || tabIdx >= s.explore.length) {
      throw new Error(`venera: explore tab ${tabIdx} out of range`);
    }
    const tab = s.explore[tabIdx];
    const type = tab.type || "multiPageComicList";
    const pageNum = page > 0 ? page : 1;

    if (type === "multiPartPage") {
      const res = await tab.load(pageNum);
      const shelves = [];
      if (Array.isArray(res)) {
        for (const part of res) {
          if (!part) continue;
          shelves.push({
            title: part.title != null ? String(part.title) : "",
            items: __normalizeComicList(part.comics),
          });
        }
      }
      return { shelves, items: [], nextCursor: "", hasMore: false, maxPage: 1 };
    }

    if (type === "singlePageWithMultiPart") {
      const res = await tab.load();
      const shelves = [];
      if (res && typeof res === "object") {
        for (const [title, comics] of __entriesOf(res)) {
          shelves.push({
            title: String(title),
            items: __normalizeComicList(comics),
          });
        }
      }
      return { shelves, items: [], nextCursor: "", hasMore: false, maxPage: 1 };
    }

    if (type === "mixed") {
      // Venera mixed explore passes 0-based index (0, 1, 2...).
      const res = await tab.load(pageNum - 1);
      const data = res && Array.isArray(res.data) ? res.data : [];
      const shelves = [];
      const items = [];
      for (const entry of data) {
        if (!entry) continue;
        if (Array.isArray(entry)) {
          for (const c of __normalizeComicList(entry)) items.push(c);
        } else if (Array.isArray(entry.comics)) {
          shelves.push({
            title: entry.title != null ? String(entry.title) : "",
            items: __normalizeComicList(entry.comics),
          });
        } else {
          const c = __normalizeComic(entry);
          if (c) items.push(c);
        }
      }
      const maxPage = res && res.maxPage != null ? Number(res.maxPage) : 0;
      return {
        shelves,
        items,
        nextCursor: "",
        hasMore: maxPage > 0 ? pageNum < maxPage : false,
        maxPage,
      };
    }

    // Default: multiPageComicList (per Venera spec, load takes precedence over loadNext).
    if (typeof tab.load === "function") {
      const res = await tab.load(pageNum);
      const items = __normalizeComicList(res && res.comics);
      const maxPage = res && res.maxPage != null ? Number(res.maxPage) : 0;
      const hasMore = maxPage > 0 ? pageNum < maxPage : items.length > 0;
      return {
        shelves: [],
        items,
        nextCursor: "",
        hasMore,
        maxPage,
      };
    }
    if (typeof tab.loadNext === "function") {
      const res = await tab.loadNext(next || null);
      const items = __normalizeComicList(res && res.comics);
      const nextCursor = res && res.next != null ? String(res.next) : "";
      return {
        shelves: [],
        items,
        nextCursor,
        hasMore: nextCursor !== "",
        maxPage: 0,
      };
    }
    return { shelves: [], items: [], nextCursor: "", hasMore: false, maxPage: 0 };
  },

  async categories() {
    const s = __requireSource();
    if (!s.category) {
      return { title: "", parts: [], filters: [] };
    }
    const parts = [];
    if (Array.isArray(s.category.parts)) {
      for (const part of s.category.parts) {
        if (!part) continue;
        const cats = [];
        const action = part.itemType != null ? String(part.itemType) : "category";
        if (part.type === "dynamic" && typeof part.loader === "function") {
          const loaded = await part.loader();
          if (Array.isArray(loaded)) {
            for (const item of loaded) {
              const norm = __normalizeCategoryEntry(item, "", action);
              if (norm) cats.push(norm);
            }
          }
        } else if (Array.isArray(part.categories)) {
          const params = Array.isArray(part.categoryParams) ? part.categoryParams : [];
          for (let i = 0; i < part.categories.length; i++) {
            const p = i < params.length && params[i] != null ? String(params[i]) : "";
            const norm = __normalizeCategoryEntry(part.categories[i], p, action);
            if (norm) cats.push(norm);
          }
        }
        parts.push({
          name: part.name != null ? String(part.name) : "",
          categories: cats,
        });
      }
    }
    const filters = [];
    const optList = s.categoryComics && Array.isArray(s.categoryComics.optionList) ? s.categoryComics.optionList : [];
    for (const f of optList) {
      if (!f || !Array.isArray(f.options)) continue;
      const entry = {
        label: f.label != null ? String(f.label) : "",
        options: f.options.map(__parseOptionToken),
      };
      if (f.default !== undefined && f.default !== null && !Array.isArray(f.default)) {
        entry.default = String(f.default);
      }
      if (Array.isArray(f.showWhen) && f.showWhen.length > 0) {
        entry.showWhen = f.showWhen.map(String);
      }
      if (Array.isArray(f.notShowWhen) && f.notShowWhen.length > 0) {
        entry.notShowWhen = f.notShowWhen.map(String);
      }
      filters.push(entry);
    }
    return {
      title: s.category.title != null ? String(s.category.title) : "",
      parts,
      filters,
    };
  },

  async categoryComics(cat, param, options, page) {
    const s = __requireSource();
    if (!s.categoryComics || typeof s.categoryComics.load !== "function") {
      throw new Error("venera: source does not support categoryComics");
    }
    const catStr = String(cat || "");
    const paramVal = param != null && param !== "" ? String(param) : null;
    const pageNum = page > 0 ? page : 1;
    let optList = Array.isArray(s.categoryComics.optionList) ? s.categoryComics.optionList : [];
    if (typeof s.categoryComics.optionLoader === "function") {
      try {
        const dynamicOpts = await s.categoryComics.optionLoader(catStr, paramVal);
        if (Array.isArray(dynamicOpts)) optList = dynamicOpts;
      } catch (_) {}
    }
    const opts = __defaultOptionsFor(optList, options, catStr);
    const res = await s.categoryComics.load(catStr, paramVal, opts, pageNum);
    const items = __normalizeComicList(res && res.comics);
    const maxPage = res && res.maxPage != null ? Number(res.maxPage) : 0;
    return {
      items,
      nextCursor: "",
      hasMore: maxPage > 0 ? pageNum < maxPage : items.length > 0,
      maxPage,
    };
  },

  async search(keyword, options, page, next) {
    const s = __requireSource();
    if (!s.search) {
      throw new Error("venera: source does not support search");
    }
    const pageNum = page > 0 ? page : 1;
    const opts = __defaultOptionsFor(s.search.optionList, options, null);
    // Per Venera spec, page-based search.load takes precedence over loadNext.
    if (typeof s.search.load === "function") {
      const res = await s.search.load(String(keyword || ""), opts, pageNum);
      const items = __normalizeComicList(res && res.comics);
      const maxPage = res && res.maxPage != null ? Number(res.maxPage) : 0;
      return {
        items,
        nextCursor: "",
        hasMore: maxPage > 0 ? pageNum < maxPage : items.length > 0,
        maxPage,
      };
    }
    if (typeof s.search.loadNext === "function") {
      const res = await s.search.loadNext(String(keyword || ""), opts, next || null);
      const items = __normalizeComicList(res && res.comics);
      const nextCursor = res && res.next != null ? String(res.next) : "";
      return {
        items,
        nextCursor,
        hasMore: nextCursor !== "",
        maxPage: 0,
      };
    }
    throw new Error("venera: source search.load is not a function");
  },

  async runSettingCallback(key) {
    const s = __requireSource();
    const def = s.settings && s.settings[String(key || "")];
    if (!def || typeof def.callback !== "function") {
      throw new Error("venera: setting has no callback");
    }
    await def.callback();
    return true;
  },

  async loadInfo(id) {
    const s = __requireSource();
    if (!s.comic || typeof s.comic.loadInfo !== "function") {
      throw new Error("venera: source does not support comic.loadInfo");
    }
    const d = await s.comic.loadInfo(String(id || ""));
    if (!d || typeof d !== "object") {
      throw new Error("venera: comic.loadInfo returned empty result");
    }
    const tagGroups = __normalizeTagGroups(d.tags);
    const flatTags = [];
    const tagLinks = [];
    const onClickTag = s.comic && typeof s.comic.onClickTag === "function" ? s.comic.onClickTag.bind(s.comic) : null;
    for (const k of Object.keys(tagGroups)) {
      for (const t of tagGroups[k]) {
        if (!t) continue;
        flatTags.push(t);
        const link = { label: t, namespace: k };
        if (onClickTag) {
          try {
            const res = onClickTag(k, t);
            if (res && typeof res === "object") {
              const act = res.action != null ? String(res.action).trim().toLowerCase() : "";
              if (act) link.action = act;
              const kw = res.keyword != null ? String(res.keyword) : (res.query != null ? String(res.query) : "");
              if (act === "category") {
                if (res.category != null && String(res.category) !== "") {
                  link.category = String(res.category);
                } else if (res.param && typeof res.param === "object" && res.param.category != null) {
                  link.category = String(res.param.category);
                } else if (kw !== "") {
                  link.category = kw;
                }
                if (res.param != null) {
                  if (typeof res.param === "object") {
                    if (res.param.param != null) link.param = String(res.param.param);
                  } else {
                    link.param = String(res.param);
                  }
                }
              } else if (kw !== "") {
                link.query = kw;
              }
              if (res.url != null && String(res.url) !== "") {
                link.url = String(res.url);
              }
            }
          } catch (_) {}
        }
        tagLinks.push(link);
      }
    }
    return {
      id: d.id ? String(d.id) : String(id || ""),
      title: d.title != null ? String(d.title) : "",
      subtitle: d.subtitle != null ? String(d.subtitle) : (d.subTitle != null ? String(d.subTitle) : ""),
      cover: d.cover != null ? String(d.cover) : "",
      tags: flatTags,
      tagGroups,
      tagLinks,
      description: d.description != null ? String(d.description) : "",
      language: d.language != null ? String(d.language) : "",
      stars: d.stars != null ? Number(d.stars) : 0,
      maxPage: d.maxPage != null ? Number(d.maxPage) : 0,
      chapters: __normalizeChapters(d.chapters),
      updateTime: d.updateTime != null ? String(d.updateTime) : "",
      uploadTime: d.uploadTime != null ? String(d.uploadTime) : "",
      uploader: d.uploader != null ? String(d.uploader) : "",
      url: d.url != null ? String(d.url) : "",
      recommend: __normalizeComicList(d.recommend),
      isFavorite: Boolean(d.isFavorite),
      isLiked: Boolean(d.isLiked),
      likesCount: d.likesCount != null ? Number(d.likesCount) : 0,
      commentCount: d.commentCount != null ? Number(d.commentCount) : 0,
      subId: d.subId != null ? String(d.subId) : "",
    };
  },

  async loadEp(comicId, epId) {
    const s = __requireSource();
    if (!s.comic || typeof s.comic.loadEp !== "function") {
      throw new Error("venera: source does not support comic.loadEp");
    }
    const res = await s.comic.loadEp(String(comicId || ""), epId != null && epId !== "" ? String(epId) : null);
    if (Array.isArray(res)) {
      return { images: res.map(String) };
    }
    if (res && Array.isArray(res.images)) {
      return { images: res.images.map(String) };
    }
    return { images: [] };
  },

  imageHooks() {
    const s = __requireSource();
    return {
      hasImageLoad: Boolean(s.comic && typeof s.comic.onImageLoad === "function"),
      hasThumbnailLoad: Boolean(s.comic && typeof s.comic.onThumbnailLoad === "function"),
    };
  },

  async imageConfig(imageKey, comicId, epId, isThumb) {
    const s = __requireSource();
    let cfg = null;
    if (isThumb && s.comic && typeof s.comic.onThumbnailLoad === "function") {
      cfg = await s.comic.onThumbnailLoad(String(imageKey || ""));
    } else if (!isThumb && s.comic && typeof s.comic.onImageLoad === "function") {
      cfg = await s.comic.onImageLoad(String(imageKey || ""), String(comicId || ""), String(epId || ""));
    }
    return __packImageConfig(cfg, String(imageKey || ""));
  },

  async imageOnResponse(imageKey, comicId, epId, isThumb, base64Bytes, cfgId) {
    let entry = cfgId ? globalThis.__veneraImgCallbacks[cfgId] : null;
    if (!entry || typeof entry.onResponse !== "function") {
      const s = __requireSource();
      let cfg = null;
      if (isThumb && s.comic && typeof s.comic.onThumbnailLoad === "function") {
        cfg = await s.comic.onThumbnailLoad(String(imageKey || ""));
      } else if (!isThumb && s.comic && typeof s.comic.onImageLoad === "function") {
        cfg = await s.comic.onImageLoad(String(imageKey || ""), String(comicId || ""), String(epId || ""));
      }
      entry = cfg;
    }
    const input = typeof base64Bytes === "string" ? Convert.decodeBase64(base64Bytes) : __wrapBytes(base64Bytes);
    if (!entry || typeof entry.onResponse !== "function") {
      return __toUint8Array(input);
    }
    const out = await entry.onResponse(input);
    if (out == null) return __toUint8Array(input);
    if (out && typeof out === "object" && "data" in out && !(out instanceof Uint8Array) && !(out instanceof ArrayBuffer)) {
      return __toUint8Array(out.data);
    }
    if (typeof out === "string") return __toUint8Array(Convert.decodeBase64(out));
    return __toUint8Array(out);
  },

  async imageOnLoadFailed(imageKey, comicId, epId, isThumb, attempt, cfgId) {
    let entry = cfgId ? globalThis.__veneraImgCallbacks[cfgId] : null;
    if (!entry || typeof entry.onLoadFailed !== "function") {
      const s = __requireSource();
      let cfg = null;
      if (isThumb && s.comic && typeof s.comic.onThumbnailLoad === "function") {
        cfg = await s.comic.onThumbnailLoad(String(imageKey || ""));
      } else if (!isThumb && s.comic && typeof s.comic.onImageLoad === "function") {
        cfg = await s.comic.onImageLoad(String(imageKey || ""), String(comicId || ""), String(epId || ""));
      }
      entry = cfg;
    }
    if (!entry || typeof entry.onLoadFailed !== "function") {
      return null;
    }
    const nextCfg = await entry.onLoadFailed(attempt);
    if (!nextCfg) return null;
    if (typeof nextCfg === "string") {
      return __packImageConfig({ url: nextCfg }, String(imageKey || ""));
    }
    return __packImageConfig(nextCfg, String(imageKey || ""));
  },

  clearImageCallback(cfgId) {
    if (cfgId) delete globalThis.__veneraImgCallbacks[cfgId];
  },

  async login(account, pwd) {
    const s = __requireSource();
    if (!s.account || typeof s.account.login !== "function") {
      throw new Error("venera: source does not support account.login");
    }
    await s.account.login(String(account || ""), String(pwd || ""));
    return true;
  },

  async logout() {
    const s = __requireSource();
    if (s.account && typeof s.account.logout === "function") {
      await s.account.logout();
    }
    return true;
  },

  async validateCookies(values) {
    const s = __requireSource();
    if (!s.account || !s.account.loginWithCookies || typeof s.account.loginWithCookies.validate !== "function") {
      return true;
    }
    const ok = await s.account.loginWithCookies.validate(values);
    return Boolean(ok);
  },

  async checkWebCookies(pageUrl, values, cookieMap) {
    const s = __requireSource();
    const acc = s.account;
    if (!acc || typeof acc !== "object") {
      return { checked: false, valid: true, kind: "none" };
    }
    if (acc.loginWithWebview && typeof acc.loginWithWebview.checkStatus === "function") {
      const ok = await acc.loginWithWebview.checkStatus(String(pageUrl || ""), "");
      return { checked: true, valid: Boolean(ok), kind: "webview" };
    }
    if (typeof acc.validate === "function") {
      const ok = await acc.validate();
      return { checked: true, valid: Boolean(ok), kind: "validate" };
    }
    if (acc.loginWithCookies && typeof acc.loginWithCookies.validate === "function") {
      let argValues = Array.isArray(values) ? values : [];
      if (Array.isArray(acc.loginWithCookies.fields) && cookieMap && typeof cookieMap === "object") {
        const mapped = acc.loginWithCookies.fields.map((f) => {
          const k = String(f || "");
          return Object.prototype.hasOwnProperty.call(cookieMap, k) ? String(cookieMap[k]) : "";
        });
        if (mapped.some((v) => v !== "")) {
          argValues = mapped;
        }
      }
      const ok = await acc.loginWithCookies.validate(argValues);
      return { checked: true, valid: Boolean(ok), kind: "cookies" };
    }
    return { checked: false, valid: true, kind: "none" };
  },
};

function __packImageConfig(cfg, fallbackUrl) {
  if (!cfg || typeof cfg !== "object") {
    return {
      cfgId: 0,
      url: fallbackUrl,
      method: "GET",
      headers: {},
      data: null,
      modifyImage: "",
      hasOnResponse: false,
      hasOnLoadFailed: false,
    };
  }
  const hasOnResponse = typeof cfg.onResponse === "function";
  const hasOnLoadFailed = typeof cfg.onLoadFailed === "function";
  let cfgId = 0;
  if (hasOnResponse || hasOnLoadFailed) {
    cfgId = globalThis.__veneraImgSeq++;
    globalThis.__veneraImgCallbacks[cfgId] = cfg;
  }
  let modifyImage = "";
  if (typeof cfg.modifyImage === "string") {
    modifyImage = cfg.modifyImage;
  } else if (typeof cfg.modifyImage === "function") {
    modifyImage = cfg.modifyImage.toString();
  }
  return {
    cfgId,
    url: cfg.url ? String(cfg.url) : fallbackUrl,
    method: cfg.method ? String(cfg.method).toUpperCase() : "GET",
    headers: __normalizeHeaders(cfg.headers),
    data: cfg.data !== undefined ? cfg.data : null,
    modifyImage,
    hasOnResponse,
    hasOnLoadFailed,
  };
}
