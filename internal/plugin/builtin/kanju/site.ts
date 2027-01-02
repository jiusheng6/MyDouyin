import { parseJSON } from "mydouyin:kit/text";

// Sister domains checked on 2026-12-31 to serve the same API. Other kanjuN.com
// belong to strangers, so a line must be listed here and in the manifest's
// allowedHosts: the number alone proves nothing.
const LINES = [
  "kanju43.com",
  "kanju93.com",
  "kanju1.com",
  "kanju42.com",
  "kanju45.com",
  "kanju50.com",
  "kanju90.com",
];

const KV_LINE = "line";
const KV_SECRET = "hmacSecret";
const USER_AGENT =
  "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36";
const REQUEST_TIMEOUT_MS = 8000;
const LINE_TIMEOUT_MS = 5000;

/** An error the site itself answered with, on a line that works. */
export class SiteError extends Error {
  readonly status: number;
  readonly code: string;

  constructor(status: number, code: string, message: string) {
    super(message);
    this.status = status;
    this.code = code;
  }
}

interface Reply {
  status: number;
  data: any;
  origin: string;
}

export function trimStr(v: unknown): string {
  return typeof v === "string" ? v.trim() : "";
}

function entryOrigin(): string {
  return new URL(host.config().baseUrl).origin;
}

function allOrigins(): string[] {
  const { protocol } = new URL(entryOrigin());
  return [entryOrigin(), ...LINES.map((line) => `${protocol}//${line}`)];
}

function currentOrigin(): string {
  const saved = trimStr(host.kvGet(KV_LINE));
  return allOrigins().includes(saved) ? saved : entryOrigin();
}

function useOrigin(origin: string): void {
  if (origin === currentOrigin() || !allOrigins().includes(origin)) return;
  host.kvSet(KV_LINE, origin === entryOrigin() ? null : origin);
}

function currentSecret(): string {
  return trimStr(host.kvGet(KV_SECRET));
}

function signedHeaders(method: string, url: URL, secret: string): Record<string, string> {
  const timestamp = String(host.nowMillis());
  const nonce = host.randomHex(16);
  const signature = host.hmacSHA256Hex(secret, `${method}\n${url.pathname}${url.search}\n${timestamp}\n${nonce}`);
  return {
    "User-Agent": USER_AGENT,
    Accept: "application/json",
    Referer: url.origin + "/",
    "Sec-Fetch-Site": "same-origin",
    "Sec-Fetch-Mode": "cors",
    "Sec-Fetch-Dest": "empty",
    "X-AI-Movie-Site-Host": url.host,
    "x-ai-movie-timestamp": timestamp,
    "x-ai-movie-nonce": nonce,
    "x-ai-movie-signature": signature,
    "x-ai-movie-client-name": "dianyingtiantang-frontend",
    "x-ai-movie-client-version": "1.0.0",
    "x-ai-movie-protocol-version": "2026-07-05.library-v2.playback-v1",
  };
}

// Calendar columns start together and share the initial configuration request.
const pending = new Map<string, Promise<string>>();
function signingSecret(origin: string, signal: AbortSignal): Promise<string> {
  const cached = currentSecret();
  if (cached) return Promise.resolve(cached);
  const active = pending.get(origin);
  if (active) return active;
  const request = readSecret(origin, signal).finally(() => pending.delete(origin));
  pending.set(origin, request);
  return request;
}

// send asks one line. It throws when the line is down, blocked or shows a page
// of its own in place of the API, all of which another line may not.
async function send(origin: string, method: string, path: string, body: string | undefined, signal: AbortSignal): Promise<Reply> {
  const url = new URL(origin + path);
  const secret = await signingSecret(origin, signal);
  const headers = signedHeaders(method, url, secret);
  // The host cookie jar is domain-scoped. Only forward the session to a selected
  // mirror, never to parallel probes or to danmaku/media hosts.
  if (origin !== entryOrigin() && LINES.includes(url.hostname) && path !== "/v1/sites/home-address") {
    const session = host.getCookieHeader(entryOrigin() + "/v1/").split(/;\s*/).find((c) => c.startsWith("ai_movie_session="));
    if (session) headers.Cookie = session;
  }
  if (body !== undefined) headers["Content-Type"] = "application/json";
  const resp = await fetch(url.href, { method, headers, body, signal });
  const data = parseJSON(await resp.text());
  if (resp.status >= 500 || !data || typeof data !== "object") throw new Error(`${url.host} 返回 HTTP ${resp.status}`);
  if (resp.ok && !currentSecret()) host.kvSet(KV_SECRET, secret);
  return { status: resp.status, data, origin: new URL(resp.url || url.href).origin };
}

// findLine is the first other line to answer, asked all at once: one by one,
// dead lines would use up the time a hook has.
async function findLine(dead: string): Promise<string> {
  const ctl = new AbortController();
  const signal = AbortSignal.any([ctl.signal, AbortSignal.timeout(LINE_TIMEOUT_MS)]);
  try {
    return await Promise.any(
      allOrigins()
        .filter((origin) => origin !== dead)
        .map(async (origin) => {
          const probe = await send(origin, "GET", "/v1/sites/home-address", undefined, signal);
          if (probe.status !== 200 || probe.data.object !== "home_address.assignment" || !allOrigins().includes(probe.origin)) {
            throw new Error("线路响应无效");
          }
          return probe.origin;
        }),
    );
  } finally {
    ctl.abort();
  }
}

async function sendAnyLine(method: string, path: string, body: string | undefined, quick: boolean): Promise<Reply> {
  const origin = currentOrigin();
  if (quick) {
    return send(origin, method, path, body, AbortSignal.timeout(1500));
  }
  let cause: any;
  try {
    return await send(origin, method, path, body, AbortSignal.timeout(REQUEST_TIMEOUT_MS));
  } catch (e) {
    cause = e;
  }
  let line: string;
  try {
    line = await findLine(origin);
  } catch {
    const reason = cause?.cause?.message || cause?.message || cause;
    throw new Error(`看剧AI 的入口和备用线路都连不上，请检查网络或代理后重试（${reason}）`);
  }
  return send(line, method, path, body, AbortSignal.timeout(REQUEST_TIMEOUT_MS));
}

async function fetchPage(url: string, signal: AbortSignal): Promise<string> {
  const resp = await fetch(url, { headers: { "User-Agent": USER_AGENT }, signal });
  return resp.ok ? resp.text() : "";
}

// Read the public frontend's transport configuration on first use and on rotation.
async function readSecret(origin: string, signal: AbortSignal): Promise<string> {
  const html = await fetchPage(origin + "/", signal);
  const names = new Set([...html.matchAll(/\/assets\/([\w.-]+\.js)/g)].map((m) => m[1]));
  for (const name of [...names].sort((a, b) => Number(b.includes("transport")) - Number(a.includes("transport")))) {
    const js = await fetchPage(`${origin}/assets/${name}`, signal);
    if (!js.includes("x-ai-movie-signature")) continue;
    const candidates = new Set([...js.matchAll(/["'`]([0-9a-f]{64})["'`]/gi)].map((m) => m[1]));
    if (candidates.size === 1) return [...candidates][0];
  }
  throw new Error("看剧AI 的前端签名配置不可用");
}

function siteError(reply: Reply): SiteError {
  const env = reply.data;
  const err = env?.error && typeof env.error === "object" ? env.error : env;
  const code = trimStr(err?.code);
  return new SiteError(reply.status, code, `看剧AI：${trimStr(err?.message) || code || `HTTP ${reply.status}`}`);
}

/**
 * The site's JSON answer to path, from whichever line works. quick is for what
 * only enriches a login or playback that already succeeded: it gives up early
 * and looks for no other line.
 */
export async function api(method: "GET" | "POST", path: string, payload?: unknown, quick = false): Promise<any> {
  const body = payload === undefined ? undefined : JSON.stringify(payload);
  const secret = currentSecret();
  let reply = await sendAnyLine(method, path, body, quick);
  if (reply.status === 401 && siteError(reply).code === "invalid_request_signature") {
    if (currentSecret() === secret) host.kvSet(KV_SECRET, null);
    reply = await sendAnyLine(method, path, body, quick);
  }
  if (reply.status < 200 || reply.status >= 300) throw siteError(reply);
  useOrigin(reply.origin);
  return reply.data;
}
