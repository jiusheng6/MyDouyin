// Requests that outlive a moment's trouble, and the addresses users type.

declare const host: { sleepMillis(ms: number): void };

const RETRY_STATUS = [408, 429, 502, 503, 504];

export interface RetryOptions {
  /** 最多请求几次，默认 3。 */
  attempts?: number;
  /** 第一次重试前等多久，之后每次翻倍，默认 300 毫秒，单次最多 5 秒。 */
  delayMs?: number;
}

/** 同 fetch，遇到网络错误或 408、429、502、503、504 时等一会儿再试。init.signal 管全部尝试，超时或取消后不再重试。会重复发送请求，只用于读取。 */
export async function fetchWithRetry(url: string, init?: RequestInit, options?: RetryOptions): Promise<Response> {
  const attempts = options?.attempts ?? 3;
  let delay = options?.delayMs ?? 300;
  for (let left = attempts - 1; ; left--) {
    try {
      const resp = await fetch(url, init);
      if (left <= 0 || !RETRY_STATUS.includes(resp.status)) return resp;
    } catch (e) {
      if (left <= 0 || init?.signal?.aborted) throw e;
    }
    host.sleepMillis(delay); // throws once the hook is cancelled
    init?.signal?.throwIfAborted();
    delay *= 2;
  }
}

/** 整理用户填写的服务器地址：补上 http://，去掉末尾的斜杠。不能用的地址会抛出可以直接给用户看的错误。 */
export function normalizeBaseUrl(raw: string): { baseUrl: string; origin: string } {
  let s = (raw || "").trim();
  if (!s) throw new Error("请输入服务器地址");
  if (!/^[a-zA-Z][a-zA-Z0-9+.-]*:\/\//.test(s)) s = "http://" + s;
  let u: URL;
  try {
    u = new URL(s);
  } catch {
    throw new Error(`服务器地址格式无效：${raw}`);
  }
  if (u.protocol !== "http:" && u.protocol !== "https:") {
    throw new Error(`仅支持 HTTP/HTTPS 地址（收到 ${u.protocol}）`);
  }
  if (u.username || u.password) throw new Error("服务器地址不能包含内嵌用户名或密码，请在下方表单填写");
  return { baseUrl: u.origin + u.pathname.replace(/\/+$/, ""), origin: u.origin };
}

/** 整理后的地址，没填或不能用时返回 fallback。 */
export function baseUrlOr(raw: string | undefined, fallback: string): string {
  try {
    return raw ? normalizeBaseUrl(raw).baseUrl : fallback;
  } catch {
    return fallback;
  }
}
