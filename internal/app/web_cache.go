package app

import (
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime"

	"github.com/egoist/mygo/ui"
)

func init() {
	enText["网页组件缓存"] = "Web component cache"
	enText["登录和网页用的 WebView2 缓存，超过 200 MB 时启动自动清理，不影响登录"] = "WebView2's cache for sign-in and web pages; cleared at launch once over 200 MB, sign-ins stay"
	enText["已占用 %s，超过 200 MB 时启动自动清理，不影响登录"] = "Uses %s; cleared at launch once over 200 MB, sign-ins stay"
	enText["将在下次启动时清理，不影响登录"] = "Will be cleared at the next launch; sign-ins stay"
	enText["下次启动时清理"] = "Clear at next launch"
	enText["取消清理"] = "Don't clear"
}

// webCacheLimit is how much WebView2 may cache before a launch clears it.
const webCacheLimit = 200 << 20

// webCacheNames are what WebView2 keeps in its folder, and in each profile's,
// only to be faster, or for crash reports and metrics. Cookies, Local Storage,
// IndexedDB and the rest, which hold the logins, are not among them.
var webCacheNames = []string{
	"Cache", "Code Cache", "GPUCache", "ShaderCache", "GrShaderCache", "GraphiteDawnCache",
	"DawnCache", "DawnGraphiteCache", "DawnWebGPUCache", "BrowserMetrics",
	filepath.Join("Service Worker", "CacheStorage"), filepath.Join("Crashpad", "reports"),
}

// webCache is what WebView2 cached (#1838).
type webCache struct {
	clearNext bool // the next launch clears it, however little
	measured  bool
	size      int64
}

// webViewDirs are the EBWebView folders under local, %LOCALAPPDATA%: the app's
// own, and those of its sessions behind a proxy.
func webViewDirs(local string) []string {
	own := redirectedWebViewDir(local)
	dirs := []string{filepath.Join(own, "EBWebView")}
	proxied := filepath.Join(filepath.Dir(own), "WebView2Proxy")
	entries, _ := os.ReadDir(proxied)
	for _, e := range entries {
		dirs = append(dirs, filepath.Join(proxied, e.Name(), "EBWebView"))
	}
	return dirs
}

// webCacheDirs are the cache folders there are under local, and their size.
func webCacheDirs(local string) (dirs []string, size int64) {
	for _, root := range webViewDirs(local) {
		in := []string{root}
		entries, _ := os.ReadDir(root)
		for _, e := range entries {
			in = append(in, filepath.Join(root, e.Name()))
		}
		for _, dir := range in {
			for _, name := range webCacheNames {
				if d := filepath.Join(dir, name); isDir(d) {
					dirs = append(dirs, d)
					size += dirSize(d)
				}
			}
		}
	}
	return dirs, size
}

func dirSize(dir string) (size int64) {
	filepath.WalkDir(dir, func(_ string, e fs.DirEntry, err error) error {
		if err == nil && !e.IsDir() {
			if info, err := e.Info(); err == nil {
				size += info.Size()
			}
		}
		return nil
	})
	return size
}

// clearWebCache moves what WebView2 cached under local out of its way, once
// over limit, and returns the folder to delete. It runs before the first web
// view: WebView2 holds its files open from then on. A folder still held, by a
// browser left of an earlier run, does not move and stays whole.
func clearWebCache(local string, limit int64) (trash string) {
	trash = filepath.Join(filepath.Dir(redirectedWebViewDir(local)), "WebView2Trash")
	dirs, size := webCacheDirs(local)
	if len(dirs) == 0 || size <= limit {
		return trash // with what an earlier run had no time to delete
	}
	if err := os.MkdirAll(trash, 0o755); err != nil {
		log.Printf("web cache: %v", err)
		return trash
	}
	into, err := os.MkdirTemp(trash, "")
	if err != nil {
		log.Printf("web cache: %v", err)
		return trash
	}
	for i, d := range dirs {
		if err := os.Rename(d, filepath.Join(into, fmt.Sprint(i))); err != nil {
			log.Printf("web cache: %v", err)
		}
	}
	log.Printf("web cache: cleared %s", fqBytesLabel(size))
	return trash
}

// startWebCache clears WebView2's cache at launch, when asked to or too big.
func (a *app) startWebCache() {
	if runtime.GOOS != "windows" {
		return
	}
	trash := clearWebCache(os.Getenv("LOCALAPPDATA"), onOff[int64](a.webCache.clearNext, 0, webCacheLimit))
	a.webCache.clearNext = false
	go os.RemoveAll(trash)
}

func (a *app) webCacheRow(c *ui.Context, row func(string, string, func())) {
	w := &a.webCache
	if !w.measured {
		w.measured = true
		go func() {
			_, size := webCacheDirs(os.Getenv("LOCALAPPDATA"))
			a.post(func() { w.size = size })
		}()
	}
	sub := "登录和网页用的 WebView2 缓存，超过 200 MB 时启动自动清理，不影响登录"
	switch {
	case w.clearNext:
		sub = "将在下次启动时清理，不影响登录"
	case w.size > 0:
		sub = fmt.Sprintf("已占用 %s，超过 200 MB 时启动自动清理，不影响登录", fqBytesLabel(w.size))
	}
	row("网页组件缓存", sub, func() {
		if ui.Button(c.Key("web-cache-clear"), tl(onOff(w.clearNext, "取消清理", "下次启动时清理"))).Clicked() {
			w.clearNext = !w.clearNext
		}
	})
}
