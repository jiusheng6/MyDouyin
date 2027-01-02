package core

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"douyin/internal/media"
)

const (
	// The module only decrypts for a page of this site.
	cctvH5EPage = "https://tv.cctv.com/"
	// The script the official live player loads CNTVModule from.
	cctvH5EScript = "https://js.player.cntv.cn/creator/live.worker.js"
	// The first segment waits for that script, 4.9 MB, as well.
	cctvH5ETimeout = 40 * time.Second
)

// cctvH5EMissesMax is how many times in a row the WebView fails to run the
// module before it is given up on.
const cctvH5EMissesMax = 3

// webviewFault is what an error of the WebView says about the next segment.
type webviewFault int

const (
	webviewHiccup    webviewFault = iota // a timeout, a lost page or download: says nothing
	webviewSuspect                       // the module did not run, which a half-loaded script causes too
	webviewIncapable                     // no later try can succeed
)

// webviewFaultOf reads the error texts of the apps' NativeReverseBridge (Kotlin
// and Swift), of media.H5EInstall, and of the page's JavaScript engine.
func webviewFaultOf(err error) webviewFault {
	has := func(texts ...string) bool {
		return slices.ContainsFunc(texts, func(t string) bool { return strings.Contains(err.Error(), t) })
	}
	switch {
	case has("WebView 版本过低", "WebAssembly is not defined", "Can't find variable: WebAssembly", "unsupported method"):
		return webviewIncapable
	case has("没有可用的 WebView", "CNTVModule missing", "runtime init timeout", "CompileError", "LinkError", "Unexpected token", "is not a function", "is not a constructor", "is not defined"):
		return webviewSuspect
	}
	return webviewHiccup
}

// decryptH5E decrypts the slices of CCTV's live streams in the app's WebView,
// which follows whatever CCTV changes in its player, and in Go when there is no
// WebView or it fails. A WebView that cannot run the module, such as Android
// 7's Chrome 52, is not asked again until the next start.
func (c *Core) decryptH5E(nals [][]byte) ([][]byte, error) {
	e := c.env
	if e.h5e == nil {
		return e.bridge.decryptH5E(nals)
	}
	if e.webviewH5EFailed.Load() || !e.bridge.Connected() {
		return e.h5e.DecryptNALs(nals)
	}
	out, err := e.bridge.decryptH5E(nals)
	if err == nil {
		e.webviewH5EMisses.Store(0)
		return out, nil
	}
	fault := webviewFaultOf(err)
	if fault == webviewHiccup {
		e.webviewH5EMisses.Store(0)
	} else if e.webviewH5EMisses.Add(1) >= cctvH5EMissesMax || fault == webviewIncapable {
		e.webviewH5EFailed.Store(true)
	}
	log.Printf("cctv h5e: webview failed, decrypting in Go (for good: %v): %v", e.webviewH5EFailed.Load(), err)
	out, goErr := e.h5e.DecryptNALs(nals)
	if goErr != nil {
		return nil, errors.Join(err, goErr)
	}
	return out, nil
}

// decryptH5E decrypts the slices of CCTV's live streams in the app's WebView.
// Without it Android's decoders draw the encrypted picture as smeared
// colours, on every channel and line (#1877).
func (b *bridge) decryptH5E(nals [][]byte) ([][]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), cctvH5ETimeout)
	defer cancel()
	// A page another site's script took the WebView from starts over.
	js := fmt.Sprintf(`if (typeof window.__h5eDec !== 'function') {
  await new Promise((resolve, reject) => {
    const s = document.createElement('script');
    s.src = %q;
    s.onload = resolve;
    s.onerror = () => { s.remove(); reject(new Error('cctv h5e: player script did not load')); };
    document.head.appendChild(s);
  });
  await %s;
}
return JSON.parse(await window.__h5eDec(%q));`, cctvH5EScript, media.H5EInstall, media.H5EPayload(nals))
	r, err := bridgeEval(ctx, b, cctvH5EPage, js, true)
	if err != nil {
		return nil, err
	}
	return media.ParseH5EReply(r.Value, len(nals))
}
