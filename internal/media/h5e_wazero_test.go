//go:build (amd64 || arm64) && !ios

package media

import (
	"bytes"
	"fmt"
	"go/build"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// h5eTestWasm is a stand-in for the module in CCTV's script, with the same
// calls under short export names. InitPlayer leaves the key in memory, and
// each slice also takes in how many came before it, so a wrong memory snapshot
// or one not restored shows in the output.
func h5eTestWasm(key byte) []byte {
	const (
		heapTop, keyAt, countAt = 16, 24, 20 // cells in memory
		heap                    = 1024
	)
	op := func(parts ...any) []byte { // opcodes as ints, constants as int32
		w := &wasmBuf{}
		for _, p := range parts {
			switch p := p.(type) {
			case int:
				w.b = append(w.b, byte(p))
			case int32:
				w.b = append(w.b, 0x41)
				w.sleb(int64(p))
			}
		}
		return append(w.b, 0x0b)
	}
	const get, add, sub, xor, drop, call = 0x20, 0x6a, 0x6b, 0x73, 0x1a, 0x10
	load := []any{0x28, 2, 0}
	store := []any{0x36, 2, 0}
	seq := func(parts ...any) []any {
		var out []any
		for _, p := range parts {
			if s, ok := p.([]any); ok {
				out = append(out, s...)
			} else {
				out = append(out, p)
			}
		}
		return out
	}
	nop := op(int32(-1))
	funcs := []struct {
		name string
		typ  uint32
		body []byte
	}{
		// malloc: top += n, and free: top = p - heap
		{"a", 1, op(seq(int32(heapTop), load, int32(heap), add,
			int32(heapTop), int32(heapTop), load, get, 0, add, store)...)},
		{"b", 2, op(seq(int32(heapTop), get, 0, int32(heap), sub, store)...)},
		// update: reads the clock, and asks for jsdecLive0 alone
		{"c", 1, op(call, 0, drop, int32(-16))},
		// init
		{"d", 2, op(seq(int32(keyAt), int32(key), store)...)},
		// jsdecLive0: data[1] ^= key ^ count++
		{"e0", 3, op(seq(int32(countAt), int32(countAt), load, int32(1), add, store,
			get, 1, get, 1, []any{0x2d, 0, 1}, int32(keyAt), load, xor, int32(countAt), load, xor, []any{0x3a, 0, 1}, int32(0))...)},
		{"e1", 3, nop}, {"e2", 3, nop}, {"e3", 3, nop}, {"e4", 3, nop}, {"e5", 3, nop}, {"e6", 3, nop}, {"e7", 3, nop},
		// jsdecLive8: shortens the slice by a byte
		{"e8", 3, op(get, 2, int32(1), sub)},
	}
	w := &wasmBuf{b: []byte("\x00asm\x01\x00\x00\x00")}
	w.section(1, []byte{4,
		0x60, 0, 1, 0x7c, // () f64
		0x60, 1, 0x7f, 1, 0x7f, // (i32) i32
		0x60, 1, 0x7f, 0, // (i32)
		0x60, 4, 0x7f, 0x7f, 0x7f, 0x7f, 1, 0x7f, // (tag, data, len, host) i32
	})
	imports := &wasmBuf{b: []byte{2}}
	imports.name("env")
	imports.name("memory")
	imports.b = append(imports.b, 2, 0, 4)
	imports.name("env")
	imports.name("now")
	imports.b = append(imports.b, 0, 0)
	w.section(2, imports.b)
	decl, exports, code := &wasmBuf{}, &wasmBuf{}, &wasmBuf{}
	for _, b := range []*wasmBuf{decl, exports, code} {
		b.uleb(uint32(len(funcs)))
	}
	for i, f := range funcs {
		decl.uleb(f.typ)
		exports.name(f.name)
		exports.b = append(exports.b, 0)
		exports.uleb(uint32(i + 1)) // after the import
		code.uleb(uint32(len(f.body) + 1))
		code.b = append(append(code.b, 0), f.body...) // no locals
	}
	w.section(3, decl.b)
	w.section(7, exports.b)
	w.section(10, code.b)
	return w.b
}

// h5eTestScript stands in for live.worker.js, as large as an old cached file
// had to be to count as one.
func h5eTestScript(key byte) string {
	list := strings.Trim(strings.Join(strings.Fields(fmt.Sprint(h5eTestWasm(key))), ","), "[]")
	return `var CNTVModule = function () {
  var mem = new WebAssembly.Memory({ initial: 4, maximum: 4 });
  var m = { HEAP8: new Int8Array(mem.buffer), HEAPU8: new Uint8Array(mem.buffer) };
  WebAssembly.instantiate(new Uint8Array([` + list + `]), { env: { memory: mem, now: function () { return Date.now(); } } }).then(function (r) {
    var e = r.instance.exports;
    m._jsmalloc = e.a; m._jsfree = e.b; m._CNTV_UpdatePlayer = e.c; m._CNTV_InitPlayer = e.d;
    for (var i = 0; i <= 8; i++) m['_CNTV_jsdecLive' + i] = e['e' + i];
    m.onRuntimeInitialized();
  });
  return m;
};
//` + strings.Repeat("x", 110<<10)
}

const h5eTestKey = 0x55

// h5eTestSite serves the script as CCTV does, with an ETag.
type h5eTestSite struct {
	*httptest.Server
	body      atomic.Pointer[string]
	downloads atomic.Int32 // whole scripts sent
	unchanged atomic.Int32 // 304s
}

func newH5ETestSite(t *testing.T, body string) *h5eTestSite {
	s := &h5eTestSite{}
	s.body.Store(&body)
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b := *s.body.Load()
		tag := fmt.Sprintf("%q", h5eSHA([]byte(b)))
		w.Header().Set("ETag", tag)
		if r.Header.Get("If-None-Match") == tag {
			s.unchanged.Add(1)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		s.downloads.Add(1)
		_, _ = w.Write([]byte(b))
	}))
	t.Cleanup(s.Close)
	return s
}

// open is the decryptor of an app started on the cache dir.
func (s *h5eTestSite) open(t *testing.T, dir string) *WazeroH5E {
	w := NewWazeroH5E(dir, s.URL, s.Client())
	t.Cleanup(func() { _ = w.Close() })
	return w
}

// wantH5EDecrypted decrypts two slices and checks them against the key.
func wantH5EDecrypted(t *testing.T, w *WazeroH5E, key byte) {
	t.Helper()
	got, err := w.DecryptNALs([][]byte{{0x65, 0x10, 0x20, 0x30}, {0x41, 0x10, 0x20, 0x30}})
	if err != nil {
		t.Fatal(err)
	}
	want := [][]byte{{0x65, 0x10 ^ key ^ 1, 0x20}, {0x41, 0x10 ^ key ^ 2, 0x20}}
	if len(got) != 2 || !bytes.Equal(got[0], want[0]) || !bytes.Equal(got[1], want[1]) {
		t.Fatalf("decrypted %x, want %x", got, want)
	}
}

// ageH5EScript makes the cached script last checked d ago.
func ageH5EScript(t *testing.T, w *WazeroH5E, d time.Duration) {
	t.Helper()
	js, meta := w.cachedScript()
	if js == nil {
		t.Fatal("no script cached")
	}
	meta.CheckedAt = time.Now().Add(-d)
	w.saveScriptMeta(meta)
}

func TestWazeroH5EOnlyWhereItCompiles(t *testing.T) {
	for _, c := range []struct {
		goos, goarch string
		want         bool
	}{
		{"android", "arm64", true}, {"linux", "amd64", true}, {"linux", "arm64", true},
		{"windows", "amd64", true}, {"windows", "arm64", true}, {"darwin", "arm64", true},
		{"ios", "arm64", false}, {"android", "arm", false}, {"linux", "arm", false}, {"linux", "386", false},
	} {
		ctx := build.Default
		ctx.GOOS, ctx.GOARCH = c.goos, c.goarch
		got, err := ctx.MatchFile(".", "h5e_wazero.go")
		if err != nil {
			t.Fatal(err)
		}
		if got != c.want {
			t.Errorf("%s/%s runs wazero: %v, want %v", c.goos, c.goarch, got, c.want)
		}
	}
}

func TestWazeroH5EDecryptsColdWarmAndAfterIdle(t *testing.T) {
	site, dir := newH5ETestSite(t, h5eTestScript(h5eTestKey)), t.TempDir()
	cold := site.open(t, dir)
	wantH5EDecrypted(t, cold, h5eTestKey)
	wantH5EDecrypted(t, cold, h5eTestKey) // the next segment starts from the same state
	_ = cold.Close()
	if _, err := cold.DecryptNALs([][]byte{{0x65, 1, 2}}); err == nil {
		t.Fatal("decrypted after Close")
	}

	warm := site.open(t, dir)
	warm.idleTimeout = 20 * time.Millisecond
	wantH5EDecrypted(t, warm, h5eTestKey)
	for deadline := time.Now().Add(3 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		warm.mu.Lock()
		released := warm.inst == nil
		warm.mu.Unlock()
		if released {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the idle module keeps its memory")
		}
	}
	wantH5EDecrypted(t, warm, h5eTestKey)
	if n := site.downloads.Load(); n != 1 {
		t.Fatalf("downloaded the script %d times, want once", n)
	}
}

func TestWazeroH5ERecoversFromABadCachedScript(t *testing.T) {
	bad := "<html>" + strings.Repeat("502 Bad Gateway ", 10<<10)
	for name, plant := range map[string]func(w *WazeroH5E){
		"error page in the script's place": func(w *WazeroH5E) {
			if err := h5eWriteFile(filepath.Join(w.cacheDir, "cctv_h5e_live.worker.js"), []byte(bad)); err != nil {
				t.Fatal(err)
			}
		},
		"recorded as good": func(w *WazeroH5E) {
			w.saveScript([]byte(bad), h5eScriptMeta{SHA256: h5eSHA([]byte(bad)), CheckedAt: time.Now()})
		},
	} {
		t.Run(name, func(t *testing.T) {
			site, dir := newH5ETestSite(t, h5eTestScript(h5eTestKey)), t.TempDir()
			w := site.open(t, dir)
			plant(w)
			wantH5EDecrypted(t, w, h5eTestKey)
			wantH5EDecrypted(t, site.open(t, dir), h5eTestKey)
			if n := site.downloads.Load(); n != 1 {
				t.Fatalf("downloaded the script %d times, want once", n)
			}
		})
	}
}

func TestWazeroH5ERecoversFromABadDiscoveryCache(t *testing.T) {
	site, dir := newH5ETestSite(t, h5eTestScript(h5eTestKey)), t.TempDir()
	w := site.open(t, dir)
	wantH5EDecrypted(t, w, h5eTestKey)
	_ = w.Close()
	art, ok := w.loadDiscoveryCache(h5eSHA([]byte(h5eTestScript(h5eTestKey))))
	if !ok {
		t.Fatal("no discovery cached")
	}
	art.WasmBytes = art.WasmBytes[:len(art.WasmBytes)/2]
	w.saveDiscoveryCache(art)
	wantH5EDecrypted(t, site.open(t, dir), h5eTestKey)
}

// A panic that got past startArtLocked would leave the cache behind it in
// place, to fail every start after.
func TestWazeroH5EPanicIsAFailedStart(t *testing.T) {
	w := NewWazeroH5E("", "", nil)
	if err := w.startArtLocked(nil); err == nil {
		t.Fatal("started from nothing")
	}
}

func TestWazeroH5EFollowsScriptUpdates(t *testing.T) {
	site, dir := newH5ETestSite(t, h5eTestScript(h5eTestKey)), t.TempDir()
	w := site.open(t, dir)
	wantH5EDecrypted(t, w, h5eTestKey)

	// Unchanged after a day: asked once, and not again on the next start.
	ageH5EScript(t, w, h5eScriptRecheck)
	wantH5EDecrypted(t, site.open(t, dir), h5eTestKey)
	wantH5EDecrypted(t, site.open(t, dir), h5eTestKey)
	if d, u := site.downloads.Load(), site.unchanged.Load(); d != 1 || u != 1 {
		t.Fatalf("%d downloads and %d unchanged answers, want 1 and 1", d, u)
	}

	// An update that does not run leaves the script at hand in use.
	broken := strings.Repeat("not a script ", 10<<10)
	site.body.Store(&broken)
	ageH5EScript(t, w, h5eScriptRecheck)
	wantH5EDecrypted(t, site.open(t, dir), h5eTestKey)
	wantH5EDecrypted(t, site.open(t, dir), h5eTestKey)
	if n := site.downloads.Load(); n != 2 {
		t.Fatalf("%d downloads, want the broken update fetched once", n)
	}

	// The next one runs, and what was discovered in the old script goes.
	next := h5eTestScript(0x33)
	site.body.Store(&next)
	ageH5EScript(t, w, h5eScriptRecheck)
	wantH5EDecrypted(t, site.open(t, dir), 0x33)
	if left, _ := filepath.Glob(filepath.Join(dir, "cctv_h5e_cache_*")); len(left) != 1 {
		t.Fatalf("discovery caches left: %v", left)
	}

	// Offline, a script due for a check still serves.
	site.Close()
	ageH5EScript(t, w, h5eScriptRecheck)
	wantH5EDecrypted(t, site.open(t, dir), 0x33)
}

func TestWazeroH5EWaitsBetweenFailedDownloads(t *testing.T) {
	site, dir := newH5ETestSite(t, "<html>captive portal</html>"), t.TempDir()
	w := site.open(t, dir)
	for range 5 { // segments
		if _, err := w.DecryptNALs([][]byte{{0x65, 1, 2}}); err == nil {
			t.Fatal("decrypted without a script")
		}
	}
	if n := site.downloads.Load(); n != 1 {
		t.Fatalf("asked CCTV %d times in a row, want once", n)
	}
	if _, err := os.Stat(w.scriptPath()); err == nil {
		t.Fatal("kept a script that does not run")
	}
	good := h5eTestScript(h5eTestKey)
	site.body.Store(&good)
	w.mu.Lock()
	w.retryAt = time.Now()
	w.mu.Unlock()
	wantH5EDecrypted(t, w, h5eTestKey)
}
