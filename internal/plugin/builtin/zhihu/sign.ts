// sign.ts — Pure-TS Zhihu x-zse-96 (101_3_3.0 / 2.0_*) signer, zsEncrypt body
// encryptor, and 64-bit integer safe JSON parser for moejs (erasable TS only).

declare const host: {
  md5Hex(message: string): string;
};

export const ZSE93_VERSION = "101_3_3.0";

const SBOX: number[] = [
  20, 223, 245, 7, 248, 2, 194, 209, 87, 6, 227, 253, 240, 128, 222, 91,
  237, 9, 125, 157, 230, 93, 252, 205, 90, 79, 144, 199, 159, 197, 186, 167,
  39, 37, 156, 198, 38, 42, 43, 168, 217, 153, 15, 103, 80, 189, 71, 191,
  97, 84, 247, 95, 36, 69, 14, 35, 12, 171, 28, 114, 178, 148, 86, 182,
  32, 83, 158, 109, 22, 255, 94, 238, 151, 85, 77, 124, 254, 18, 4, 26,
  123, 176, 232, 193, 131, 172, 143, 142, 150, 30, 10, 146, 162, 62, 224, 218,
  196, 229, 1, 192, 213, 27, 110, 56, 231, 180, 138, 107, 242, 187, 54, 120,
  19, 44, 117, 228, 215, 203, 53, 239, 251, 127, 81, 11, 133, 96, 204, 132,
  41, 115, 73, 55, 249, 147, 102, 48, 122, 145, 106, 118, 74, 190, 29, 16,
  174, 5, 177, 129, 63, 113, 99, 31, 161, 76, 246, 34, 211, 13, 60, 68,
  207, 160, 65, 111, 82, 165, 67, 169, 225, 57, 112, 244, 155, 51, 236, 200,
  233, 58, 61, 47, 100, 137, 185, 64, 17, 70, 234, 163, 219, 108, 170, 166,
  59, 149, 52, 105, 24, 212, 78, 173, 45, 0, 116, 226, 119, 136, 206, 135,
  175, 195, 25, 92, 121, 208, 126, 139, 3, 75, 141, 21, 130, 98, 241, 40,
  154, 66, 184, 49, 181, 46, 243, 88, 101, 183, 8, 23, 72, 188, 104, 179,
  210, 134, 250, 201, 164, 89, 216, 202, 220, 50, 221, 152, 140, 33, 235, 214,
];

const RK: number[] = [
  1170614578, 1024848638, 1413669199, -343334464, -766094290, -1373058082,
  -143119608, -297228157, 1933479194, -971186181, -406453910, 460404854,
  -547427574, -1891326262, -1679095901, 2119585428, -2029270069, 2035090028,
  -1521520070, -5587175, -77751101, -2094365853, -1243052806, 1579901135,
  1321810770, 456816404, -1391643889, -229302305, 330002838, -788960546,
  363569021, -1947871109,
];

const IV0: number[] = [30, 31, 19, 26, 31, 25, 76, 29, 78, 27, 31, 79, 26, 27, 78, 29];
const ALPHA = "6fpLRqJO8M/c3jnYxFkUVC4ZIG12SiH=5v0mXDazWBTsuw7QetbKdoPyAl+hN9rgE";

function rotl32(v: number, n: number): number {
  return ((v & 0xffffffff) << n) | (v >>> (32 - n));
}

function readU32(buf: number[], off: number): number {
  return (
    ((buf[off] & 255) << 24) |
    ((buf[off + 1] & 255) << 16) |
    ((buf[off + 2] & 255) << 8) |
    (buf[off + 3] & 255)
  );
}

function writeU32(v: number, buf: number[], off: number): void {
  buf[off] = (v >>> 24) & 255;
  buf[off + 1] = (v >>> 16) & 255;
  buf[off + 2] = (v >>> 8) & 255;
  buf[off + 3] = v & 255;
}

function sm4T(x: number): number {
  const b0 = SBOX[(x >>> 24) & 255];
  const b1 = SBOX[(x >>> 16) & 255];
  const b2 = SBOX[(x >>> 8) & 255];
  const b3 = SBOX[x & 255];
  const u = (b0 << 24) | (b1 << 16) | (b2 << 8) | b3;
  return u ^ rotl32(u, 2) ^ rotl32(u, 10) ^ rotl32(u, 18) ^ rotl32(u, 24);
}

function sm4Block(blk: number[]): number[] {
  const x: number[] = new Array(36);
  x[0] = readU32(blk, 0);
  x[1] = readU32(blk, 4);
  x[2] = readU32(blk, 8);
  x[3] = readU32(blk, 12);
  for (let i = 0; i < 32; i++) {
    x[i + 4] = x[i] ^ sm4T(x[i + 1] ^ x[i + 2] ^ x[i + 3] ^ RK[i]);
  }
  const out: number[] = new Array(16);
  writeU32(x[35], out, 0);
  writeU32(x[34], out, 4);
  writeU32(x[33], out, 8);
  writeU32(x[32], out, 12);
  return out;
}

export function encryptZse96Payload(str: string, randByteOverride?: number): string {
  const enc = encodeURIComponent(str);
  const randByte = typeof randByteOverride === "number"
    ? (randByteOverride & 127)
    : Math.floor(Math.random() * 127);
  const raw: number[] = [4 ^ randByte, 10];
  for (let i = 0; i < enc.length; i++) {
    raw.push(enc.charCodeAt(i) & 255);
  }
  const padLen = 16 - (raw.length % 16);
  for (let i = 0; i < padLen; i++) {
    raw.push(padLen);
  }

  let iv = IV0;
  const ct: number[] = [];
  for (let off = 0; off < raw.length; off += 16) {
    const blk: number[] = new Array(16);
    for (let j = 0; j < 16; j++) {
      blk[j] = raw[off + j] ^ iv[j];
    }
    iv = sm4Block(blk);
    for (let j = 0; j < 16; j++) {
      ct.push(iv[j]);
    }
  }

  const padded = ct.slice();
  while (padded.length % 3 !== 0) {
    padded.push(0);
  }
  const rev = padded.reverse();
  for (let i = 0; i < rev.length; i += 4) {
    rev[i] ^= 58;
  }

  let out = "";
  for (let i = 0; i < rev.length; i += 3) {
    const b0 = rev[i] || 0;
    const b1 = rev[i + 1] || 0;
    const b2 = rev[i + 2] || 0;
    const w = b0 | (b1 << 8) | (b2 << 16);
    out +=
      ALPHA.charAt(w & 63) +
      ALPHA.charAt((w >>> 6) & 63) +
      ALPHA.charAt((w >>> 12) & 63) +
      ALPHA.charAt((w >>> 18) & 63);
  }
  return out;
}

export function buildZse96Headers(
  pathAndQuery: string,
  dc0: string,
  bodyStr?: string,
  xZst81?: string,
): Record<string, string> {
  const parts: string[] = [ZSE93_VERSION, pathAndQuery];
  if (dc0) parts.push(dc0);
  if (bodyStr && bodyStr.length <= 4096) parts.push(bodyStr);
  if (xZst81) parts.push(xZst81);
  const md5 = host.md5Hex(parts.join("+")).toLowerCase();
  const sig = encryptZse96Payload(md5);
  return {
    "x-zse-93": ZSE93_VERSION,
    "x-zse-96": "2.0_" + sig,
  };
}

export function encryptZhihuBody(payload: unknown): {
  body: string;
  headers: Record<string, string>;
} {
  const jsonText = typeof payload === "string" ? payload : JSON.stringify(payload);
  return {
    body: encryptZse96Payload(jsonText),
    headers: {
      "x-zse-93": ZSE93_VERSION,
      "x-frontend-encrypt": "1",
    },
  };
}

function isDigit(code: number): boolean {
  return code >= 48 && code <= 57;
}

function isWs(code: number): boolean {
  return code === 32 || code === 9 || code === 10 || code === 13;
}

// Single-pass JSON string-aware 64-bit integer quoter: wraps bare integers of
// 16+ digits outside JSON string literals in quotes before JSON.parse so
// 19-digit Zhihu snowflake IDs are never rounded by IEEE-754 doubles.
export function quoteBigJSONInts(raw: string): string {
  if (!raw || raw.length < 16) return raw;
  let out = "";
  let lastChunk = 0;
  let i = 0;
  const n = raw.length;
  let lastSig = 0; // last non-whitespace char code outside strings

  while (i < n) {
    const ch = raw.charCodeAt(i);
    if (ch === 34) {
      // '"' string literal: scan to unescaped closing quote
      i++;
      while (i < n) {
        const sc = raw.charCodeAt(i);
        if (sc === 92) {
          i += 2;
          continue;
        }
        if (sc === 34) {
          i++;
          break;
        }
        i++;
      }
      lastSig = 34;
      continue;
    }

    if (isWs(ch)) {
      i++;
      continue;
    }

    // Bare positive integer value right after ':', '[', or ','
    if (isDigit(ch) && (lastSig === 58 || lastSig === 91 || lastSig === 44)) {
      const start = i;
      while (i < n && isDigit(raw.charCodeAt(i))) {
        i++;
      }
      const len = i - start;
      let isFloat = false;
      if (i < n) {
        const next = raw.charCodeAt(i);
        if (next === 46 || next === 101 || next === 69) {
          // '.', 'e', 'E' -> floating point number
          isFloat = true;
        }
      }
      if (!isFloat && len >= 16) {
        let j = i;
        while (j < n && isWs(raw.charCodeAt(j))) j++;
        const after = j < n ? raw.charCodeAt(j) : 0;
        if (j === n || after === 44 || after === 125 || after === 93) {
          out += raw.slice(lastChunk, start) + '"' + raw.slice(start, i) + '"';
          lastChunk = i;
        }
      }
      lastSig = 48;
      continue;
    }

    lastSig = ch;
    i++;
  }

  if (lastChunk === 0) return raw;
  return out + raw.slice(lastChunk);
}

export function parseZhihuJSON<T = any>(raw: string): T {
  return JSON.parse(quoteBigJSONInts(raw)) as T;
}
