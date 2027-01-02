package media

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
)

// H5EInstall is evaluated in a page on https://tv.cctv.com once the official
// player's script has loaded CNTVModule, in the desktop's hidden WebView and the
// phone app's. It defines window.__h5eDec(payload).
// The payload is a sequence of little-endian length-prefixed H.264 NALs. The
// reply is a JSON array of base64 decrypted NALs in the same order.
const H5EInstall = `(async () => {
  for (let i = 0; i < 600; i++) {
    if (typeof CNTVModule === 'function') break;
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
  if (typeof CNTVModule !== 'function') throw new Error('cctv h5e: CNTVModule missing');
  const init = async () => {
    const m = CNTVModule();
    await new Promise((resolve, reject) => {
      m.onRuntimeInitialized = resolve;
      setTimeout(() => reject(new Error('cctv h5e: runtime init timeout')), 20000);
    });
    const tag = '` + H5EMediaTag + `';
    const tp = m._jsmalloc(64);
    if (!tp) throw new Error('cctv h5e: jsmalloc failed');
    for (let i = 0; i < tag.length; i++) m.HEAP8[tp + i] = tag.charCodeAt(i);
    for (let i = tag.length; i < 64; i++) m.HEAP8[tp + i] = 0;
    m._CNTV_InitPlayer(tp);
    return { mod: m, tagPtr: tp };
  };
  window.__h5eDec = async function (payloadB64) {
    if (!window.__h5eModule) window.__h5eModule = init();
    let s;
    try {
      s = await window.__h5eModule;
    } catch (e) {
      window.__h5eModule = null;
      throw e;
    }
    const mod = s.mod;
    const tagPtr = s.tagPtr;
    const bin = atob(payloadB64);
    const src = new Uint8Array(bin.length);
    for (let i = 0; i < bin.length; i++) src[i] = bin.charCodeAt(i);
    const dv = new DataView(src.buffer);
    const nals = [];
    let off = 0;
    while (off + 4 <= src.length) {
      const n = dv.getUint32(off, true);
      off += 4;
      if (off + n > src.length) throw new Error('cctv h5e: bad payload');
      nals.push(src.subarray(off, off + n));
      off += n;
    }
    const outs = [];
    const host = 'https://tv.cctv.com';
    for (const nal of nals) {
      const len = nal.length;
      const d = mod._jsmalloc(len + host.length + 65536);
      if (!d) throw new Error('cctv h5e: jsmalloc failed');
      mod.HEAPU8.set(nal, d);
      for (let i = 0; i < host.length; i++) mod.HEAPU8[d + len + i] = host.charCodeAt(i);
      for (let i = len + host.length; i < len + host.length + 65536; i++) mod.HEAPU8[d + i] = 0;
      const tagv = mod._CNTV_UpdatePlayer(tagPtr) >>> 0;
      const hex = tagv.toString(16).padStart(8, '0');
      for (let i = 0; i < hex.length; i++) {
        if ('0123456'.includes(hex[i])) {
          const fn = mod['_CNTV_jsdecLive' + (7 - i)];
          if (fn) fn(tagPtr, d, len, host.length);
        }
      }
      let ret = mod._CNTV_jsdecLive8(tagPtr, d, len, host.length);
      if (ret < 0 || ret > len) ret = len;
      let s = '';
      for (let i = 0; i < ret; i += 0x8000) {
        s += String.fromCharCode.apply(null, mod.HEAPU8.subarray(d + i, Math.min(d + ret, d + i + 0x8000)));
      }
      outs.push(btoa(s));
      mod._jsfree(d);
    }
    return JSON.stringify(outs);
  };
  return 'ok';
})()`

// H5EPayload is the argument of window.__h5eDec for nals.
func H5EPayload(nals [][]byte) string {
	var b []byte
	for _, n := range nals {
		b = binary.LittleEndian.AppendUint32(b, uint32(len(n)))
		b = append(b, n...)
	}
	return base64.StdEncoding.EncodeToString(b)
}

// ParseH5EReply reads what window.__h5eDec answered for count NALs.
func ParseH5EReply(reply []byte, count int) ([][]byte, error) {
	var out [][]byte // encoding/json reads base64 into []byte
	if err := json.Unmarshal(reply, &out); err != nil {
		return nil, fmt.Errorf("cctv h5e: %w", err)
	}
	if len(out) != count {
		return nil, errors.New("cctv h5e: wrong NAL count")
	}
	return out, nil
}
