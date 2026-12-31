package app

import (
	"os"
	"path/filepath"
	"testing"
)

// #1838: what WebView2 cached goes once over the limit, in the app's folder and
// a proxied session's, and what holds the logins stays.
func TestClearWebCacheKeepsLogins(t *testing.T) {
	t.Parallel()
	local := t.TempDir()
	own := filepath.Join(redirectedWebViewDir(local), "EBWebView")
	proxied := filepath.Join(filepath.Dir(redirectedWebViewDir(local)), "WebView2Proxy", "s1", "EBWebView")
	cached := []string{
		filepath.Join(own, "GrShaderCache", "data_1"),
		filepath.Join(own, "Default", "Cache", "Cache_Data", "f_000001"),
		filepath.Join(own, "Default", "Service Worker", "CacheStorage", "x", "y"),
		filepath.Join(own, "Crashpad", "reports", "a.dmp"),
		filepath.Join(proxied, "s1", "Code Cache", "js", "b"),
	}
	kept := []string{
		filepath.Join(own, "Local State"),
		filepath.Join(own, "Default", "Network", "Cookies"),
		filepath.Join(own, "Default", "Local Storage", "leveldb", "000003.log"),
		filepath.Join(own, "Default", "IndexedDB", "db", "1"),
		filepath.Join(own, "Default", "Service Worker", "Database", "1"),
		filepath.Join(proxied, "s1", "Network", "Cookies"),
	}
	for _, f := range append(cached, kept...) {
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, make([]byte, 100), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	there := func(files []string, want bool) {
		t.Helper()
		for _, f := range files {
			if onDiskFile(f) != want {
				t.Errorf("%s there = %v, want %v", f, !want, want)
			}
		}
	}
	clearWebCache(local, 500) // 500 bytes cached: not over it
	there(cached, true)
	clearWebCache(local, 499)
	there(cached, false)
	there(kept, true)
}
