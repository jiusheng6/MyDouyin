// chapter.ts — 微信读书 Web reader 章节内容管线：签名参数组装、碎片解密、
// XHTML/TXT 段落提取。移植自 internal/weread/webcrypto.go 与 webapi.go
// （ChapterReadEncrypted / fetchChapterFrag / xhtmlParagraphs / splitLines）。
//
// 管线总览：
//   请求:  POST /web/book/chapter/{e_0..e_3,t_0,t_1}，body 为 chapterContentParams
//   响应:  32-hex MD5 前缀 + 对换 base64 负载；或为 {} / {"errCode":…}
//   epub:  e0+e1+e3 拼接 → decryptDT → XHTML；e2 单独（st=1）→ CSS
//   txt:   t0+t1 拼接 → decryptDT → 纯文本

import {
  encodeE, chapterSign, sortedQS, chkStrip, decryptDT,
} from "./crypto";

// ---------- 签名请求参数 ----------

// chapterContentParams：组装 POST /web/book/chapter/{e,t}_N 的签名 body。
// b=e(bookId) c=e(chapterUid) r st/ct ps/pc=e(String(ct)) sc=0，
// 最后 s = chapterSign(sortedQS(全部字段))。
// 字段顺序与值类型对齐 Go：全部字符串化（r/st/ct/sc 也不例外）。
export function chapterContentParams(
  bookId: string,
  chapterUid: number,
  st: number,
  ct: number,
  r: number,
): Record<string, string> {
  const p: Record<string, string> = {
    b: encodeE(bookId),
    c: encodeE(String(chapterUid)),
    r: String(r),
    st: String(st),
    ct: String(ct),
    ps: encodeE(String(ct)),
    pc: encodeE(String(ct)),
    sc: "0",
  };
  p.s = chapterSign(sortedQS(p));
  return p;
}

// ---------- 碎片响应整理 + 解密 ----------

export interface DecryptedChapter {
  html: string;      // epub: 解密后的 XHTML；txt 为空串
  css: string;       // epub: 解密后的 CSS；txt 为空串
  text: string;      // txt: 解密后的纯文本；epub 为空串
  empty: boolean;    // 全部正文碎片为 {} / 空（锁定或外版章节）
  errCode: number;   // 碎片响应里见到的第一个非零 errCode
}

// 单个碎片响应体整理：空、'{}' → 空碎片；{"errCode":N} → 错误码；
// 其余走 chkStrip。对齐 Go webapi.go fetchChapterFrag 的判定顺序。
function stripFrag(raw: string | undefined): { body: string; errCode: number } {
  const trimmed = (raw || "").replace(/^\s+|\s+$/g, "");
  if (trimmed === "" || trimmed === "{}") return { body: "", errCode: 0 };
  if (trimmed.charAt(0) === "{") {
    try {
      const obj = JSON.parse(trimmed);
      if (obj && typeof obj.errCode === "number" && obj.errCode !== 0) {
        return { body: "", errCode: obj.errCode };
      }
    } catch {
      // fallthrough：非 JSON 按意外体处理
    }
    throw new Error("weread: unexpected fragment body " + trimmed.slice(0, 80));
  }
  return { body: chkStrip(trimmed), errCode: 0 };
}

// decryptFragments：epub 传 {e0,e1,e2,e3}、txt 传 {t0,t1} 的原始响应体
// （含 MD5 前缀的密文、'{}' 或 errCode JSON），输出解密后的内容对象。
// 解密失败（非法 base64 等）按 lenient 语义尽量产出，不抛错；
// 只有响应体为无法识别的 JSON 外形时才抛错（对齐 Go 的 unexpected body error）。
export function decryptFragments(
  fragBodies: { [frag: string]: string },
  format: string,
): DecryptedChapter {
  const out: DecryptedChapter = { html: "", css: "", text: "", empty: false, errCode: 0 };
  const frags: Record<string, string> = {};
  let firstErr = 0;
  const keys = ["e0", "e1", "e2", "e3", "t0", "t1"];
  for (let i = 0; i < keys.length; i++) {
    const k = keys[i];
    if (fragBodies[k] === undefined) continue;
    const f = stripFrag(fragBodies[k]);
    frags[k] = f.body;
    if (firstErr === 0 && f.errCode !== 0) firstErr = f.errCode;
  }
  out.errCode = firstErr;
  if (firstErr !== 0) return out;

  if (format === "txt") {
    const t0 = frags.t0 || "";
    const t1 = frags.t1 || "";
    if (t0 === "" && t1 === "") {
      out.empty = true;
      return out;
    }
    out.text = decryptDT(t0 + t1);
    return out;
  }

  // epub（默认分支）
  const e0 = frags.e0 || "";
  const e1 = frags.e1 || "";
  const e2 = frags.e2 || "";
  const e3 = frags.e3 || "";
  if (e0 === "" && e1 === "" && e3 === "") {
    out.empty = true;
    return out;
  }
  out.css = decryptDT(e2);
  out.html = decryptDT(e0 + e1 + e3);
  return out;
}

// ---------- XHTML → 段落 ----------

// 块级标签集合：块元素边界切段，内联元素（em/span/a/br…）不切断。
// 对齐 Go webcrypto.go isBlockTag —— 注意 br 不在其中（嵌在段落内部）。
const BLOCK_TAGS: Record<string, boolean> = {
  p: true, div: true, h1: true, h2: true, h3: true, h4: true, h5: true,
  h6: true, li: true, blockquote: true, section: true, article: true,
  pre: true, td: true, th: true, caption: true, dt: true, dd: true,
};

// HTML 空元素：无闭合标签，不进栈
const VOID_TAGS: Record<string, boolean> = {
  br: true, img: true, hr: true, link: true, meta: true, input: true,
  area: true, base: true, col: true, embed: true, source: true,
  track: true, wbr: true, param: true,
};

interface XmlNode {
  tag: string;          // 元素标签（小写）；text 节点为 ""
  text: string;         // text 节点的实体解码后内容
  children: XmlNode[];
}

// decodeEntities：&amp; &lt; &gt; &quot; &#xNN; &#NN; &nbsp;，未知实体原样保留。
function decodeEntities(s: string): string {
  return s.replace(/&(#x[0-9a-fA-F]+|#[0-9]+|amp|lt|gt|quot|nbsp);/g, (m, ent: string) => {
    if (ent === "amp") return "&";
    if (ent === "lt") return "<";
    if (ent === "gt") return ">";
    if (ent === "quot") return "\"";
    if (ent === "nbsp") return " ";
    if (ent.charAt(0) === "#") {
      const cp = ent.charAt(1) === "x" || ent.charAt(1) === "X"
        ? parseInt(ent.slice(2), 16)
        : parseInt(ent.slice(1), 10);
      if (!isNaN(cp)) {
        if (cp <= 0xffff) return String.fromCharCode(cp);
        const c = cp - 0x10000;
        return String.fromCharCode(0xd800 + (c >> 10), 0xdc00 + (c & 0x3ff));
      }
    }
    return m;
  });
}

function parseXhtml(xhtml: string): XmlNode {
  const root: XmlNode = { tag: "#doc", text: "", children: [] };
  const stack: XmlNode[] = [root];
  let i = 0;
  const n = xhtml.length;
  while (i < n) {
    const lt = xhtml.indexOf("<", i);
    if (lt < 0) {
      pushText(stack, decodeEntities(xhtml.slice(i)));
      break;
    }
    if (lt > i) pushText(stack, decodeEntities(xhtml.slice(i, lt)));
    if (xhtml.startsWith("<!--", lt)) {
      const end = xhtml.indexOf("-->", lt + 4);
      i = end < 0 ? n : end + 3;
      continue;
    }
    if (xhtml.startsWith("<!", lt) || xhtml.startsWith("<?", lt)) {
      // DOCTYPE / CDATA / xml decl：跳到下一个 '>'
      const end = xhtml.indexOf(">", lt);
      i = end < 0 ? n : end + 1;
      continue;
    }
    const gt = scanTagEnd(xhtml, lt + 1);
    if (gt < 0) {
      i = n;
      break;
    }
    const inner = xhtml.slice(lt + 1, gt);
    if (inner.charAt(0) === "/") {
      // 闭合标签：弹栈到匹配元素为止
      const name = inner.slice(1).replace(/^\s+|\s+$/g, "").toLowerCase();
      let idx = -1;
      for (let k = stack.length - 1; k >= 1; k--) {
        if (stack[k].tag === name) {
          idx = k;
          break;
        }
      }
      if (idx >= 0) stack.length = idx;
    } else {
      // 开标签：解析名字与自闭合
      let j = 0;
      while (j < inner.length && !/[\s\/]/.test(inner.charAt(j))) j++;
      const name = inner.slice(0, j).toLowerCase();
      let selfClose = false;
      for (let k = inner.length - 1; k >= j; k--) {
        const c = inner.charAt(k);
        if (c === "/") {
          selfClose = true;
          break;
        }
        if (!/\s/.test(c)) break;
      }
      if (name) {
        const node: XmlNode = { tag: name, text: "", children: [] };
        stack[stack.length - 1].children.push(node);
        if (!selfClose && !VOID_TAGS[name]) stack.push(node);
      }
    }
    i = gt + 1;
  }
  return root;
}

function pushText(stack: XmlNode[], s: string): void {
  if (!s) return;
  const top = stack[stack.length - 1];
  top.children.push({ tag: "", text: s, children: [] });
}

// 引号感知的 '>' 扫描：属性值里的 '>' 不算结束
function scanTagEnd(s: string, from: number): number {
  let quote = "";
  for (let i = from; i < s.length; i++) {
    const c = s.charAt(i);
    if (quote) {
      if (c === quote) quote = "";
      continue;
    }
    if (c === "\"" || c === "'") {
      quote = c;
      continue;
    }
    if (c === ">") return i;
  }
  return -1;
}

// collect：与 Go 版一致——收集节点全部后代文本（内联标签不切断），
// 即使内部嵌套块级元素也并入本段。
function collectText(node: XmlNode, out: string[]): void {
  for (let i = 0; i < node.children.length; i++) {
    const c = node.children[i];
    if (c.tag === "") {
      out.push(c.text);
    } else {
      collectText(c, out);
    }
  }
}

// xhtmlParagraphs：解密 XHTML → 纯文本段落数组。
// 沙箱无 DOM parser，使用引号感知的容错标签扫描建树后按 Go 语义走：
// 对每个块级元素收集其后代文本为一段（trim、去空），非块级子树内的
// 裸文本（如 <title>、行间游离文本）不产出段落。
export function xhtmlParagraphs(xhtml: string): string[] {
  // HTML 规范：CR/CRLF 归一化为 LF（与 Go net/html 行为一致）
  xhtml = xhtml.replace(/\r\n/g, "\n").replace(/\r/g, "\n");
  const doc = parseXhtml(xhtml);
  const paras: string[] = [];
  const walk = (node: XmlNode): void => {
    for (let i = 0; i < node.children.length; i++) {
      const c = node.children[i];
      if (c.tag !== "" && BLOCK_TAGS[c.tag]) {
        const parts: string[] = [];
        collectText(c, parts);
        const t = parts.join("").replace(/^\s+|\s+$/g, "");
        if (t !== "") paras.push(t);
        continue;
      }
      walk(c);
    }
  };
  walk(doc);
  return paras;
}

// ---------- TXT → 段落 ----------

// splitLines：按 \n 切，trim 后丢弃空行（连续空行自然合并）。
export function splitLines(text: string): string[] {
  const out: string[] = [];
  const lines = text.split("\n");
  for (let i = 0; i < lines.length; i++) {
    const t = lines[i].replace(/^\s+|\s+$/g, "");
    if (t !== "") out.push(t);
  }
  return out;
}
