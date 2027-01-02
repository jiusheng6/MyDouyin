//go:build (amd64 || arm64) && !ios

package media

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"encoding/gob"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	goruntime "runtime"
	"runtime/debug"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/MoeForge/moejs"
	"github.com/MoeForge/moejs/engine"
	"github.com/MoeForge/moejs/eventloop"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"
	"golang.org/x/sys/cpu"
)

const (
	h5eHostString         = "https://tv.cctv.com"
	h5eWasmCacheDirName   = "cctv_h5e_wasm_cache"
	h5eDiscoveryVersion   = 3
	h5eDiscoveryLimit     = 2 * time.Minute
	h5ePageSize           = 65536
	h5eDefaultIdleTimeout = 60 * time.Second
	h5ePlayerJSON         = `{"h5player":{"ver":20190904,"md5":"c7ed5a71dbe4dee1a2ba171f660ee98d","BTime":"2019-09-04-20:25:10"}}`
)

type h5eGlobalVal struct {
	Name string
	Typ  byte
	Bits uint64
}

type h5eHostImportKind string

const (
	h5eImportSetTempRet0    h5eHostImportKind = "setTempRet0"
	h5eImportGetTempRet0    h5eHostImportKind = "getTempRet0"
	h5eImportUnixMilliF64   h5eHostImportKind = "unixMilliF64"
	h5eImportMonoMsF64      h5eHostImportKind = "monoMsF64"
	h5eImportGetTotalMemory h5eHostImportKind = "getTotalMemory"
	h5eImportGetTimeOfDay   h5eHostImportKind = "gettimeofday"
	h5eImportMemcpy         h5eHostImportKind = "memcpy"
)

// h5eDiscoveryCache holds everything dynamically discovered from live.worker.js
// during the one-time moejs pass so subsequent starts run in pure wazero with
// zero hardcoded obfuscated offsets, globals, import names, or export names.
type h5eDiscoveryCache struct {
	Version        int
	ScriptSHA256   string
	WasmBytes      []byte
	MemMin         uint32
	MemMax         uint32
	TblMin         uint32
	TblMax         uint32
	Globals        []h5eGlobalVal
	MemSnapshot    []byte
	TagPtr         uint32
	ExportJsMalloc string
	ExportJsFree   string
	ExportUpdate   string
	ExportLiveDec  [9]string // 0..8 -> _CNTV_jsdecLive0..8
	HostImports    map[string]h5eHostImportKind
}

// WazeroH5E decrypts CCTV H5E live H.264 NAL units in pure Go using wazero,
// executing the WASM module embedded in CCTV's official live.worker.js without
// requiring a browser or system WebView.
//
// On the first run for a given live.worker.js SHA-256, it runs a temporary
// moejs sandbox to dynamically discover the WASM binary, relocated/initialized
// memory snapshot, env globals, export names, and host import bindings, saves
// them to cacheDir, and immediately releases moejs memory. All subsequent
// starts skip moejs entirely and load directly into wazero with an on-disk
// native compilation cache.
type WazeroH5E struct {
	ctx    context.Context // ends at Close, and a download with it
	cancel context.CancelFunc

	cacheDir    string
	scriptURL   string
	httpClient  *http.Client
	idleTimeout time.Duration

	mu        sync.Mutex
	idleTimer *time.Timer
	inst      *wazeroH5EInstance

	// After a failed start, the next one waits until retryAt.
	startErr error
	failures int
	retryAt  time.Time
}

// NewWazeroH5E creates a lazy pure-Go H5E decryptor running the player script
// at scriptURL. It keeps the script, the discovered WASM metadata/snapshot, and
// wazero's native compilation cache inside cacheDir (when non-empty). It
// returns nil where wazero cannot compile: its interpreter is too slow.
func NewWazeroH5E(cacheDir, scriptURL string, client *http.Client) *WazeroH5E {
	if goruntime.GOARCH == "amd64" && !cpu.X86.HasSSE41 {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &WazeroH5E{
		ctx:         ctx,
		cancel:      cancel,
		cacheDir:    strings.TrimSpace(cacheDir),
		scriptURL:   scriptURL,
		httpClient:  client,
		idleTimeout: h5eDefaultIdleTimeout,
	}
}

// Close releases the underlying wazero runtime, idle timer, and WASM instance
// for good.
func (w *WazeroH5E) Close() error {
	w.cancel()
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.idleTimer != nil {
		w.idleTimer.Stop()
		w.idleTimer = nil
	}
	if w.inst != nil {
		err := w.inst.close()
		w.inst = nil
		return err
	}
	return nil
}

func (w *WazeroH5E) resetIdleTimerLocked() {
	if w.idleTimeout <= 0 {
		return
	}
	if w.idleTimer != nil {
		w.idleTimer.Stop()
	}
	w.idleTimer = time.AfterFunc(w.idleTimeout, w.releaseOnIdle)
}

func (w *WazeroH5E) releaseOnIdle() {
	w.mu.Lock()
	inst := w.inst
	w.inst = nil
	w.idleTimer = nil
	w.mu.Unlock()
	if inst != nil {
		_ = inst.close()
		debug.FreeOSMemory()
	}
}

// DecryptNALs decrypts a slice of H.264 NAL units for one CCTV H5E TS segment.
func (w *WazeroH5E) DecryptNALs(nals [][]byte) ([][]byte, error) {
	if len(nals) == 0 {
		return nil, nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.ctx.Err(); err != nil {
		return nil, fmt.Errorf("cctv h5e wazero: closed: %w", err)
	}
	if w.inst == nil {
		if err := w.initLocked(); err != nil {
			return nil, fmt.Errorf("cctv h5e wazero: %w", err)
		}
	}
	w.resetIdleTimerLocked()
	out, err := w.inst.decryptNALs(nals)
	if err != nil {
		// A trap leaves the module's globals as they were mid-call, which the
		// memory snapshot does not restore. The next segment starts afresh.
		_ = w.inst.close()
		w.inst = nil
		return nil, fmt.Errorf("cctv h5e wazero: %w", err)
	}
	return out, nil
}

// initLocked starts the module, or answers the last failure while its wait
// lasts: a segment comes every few seconds, and the script is 4.9 MB.
func (w *WazeroH5E) initLocked() error {
	if w.startErr != nil && time.Now().Before(w.retryAt) {
		return w.startErr
	}
	err := w.openLocked()
	w.startErr = err
	if err == nil {
		w.failures = 0
		return nil
	}
	w.retryAt = time.Now().Add(min(h5eBackoff<<min(w.failures, 16), h5eBackoffMax))
	w.failures++
	return err
}

// openLocked starts the cached script, or downloads it when it is missing, no
// longer runs, or was last checked long ago. Only a script that ran is kept.
func (w *WazeroH5E) openLocked() error {
	cached, meta := w.cachedScript()
	if cached != nil && !meta.due() {
		err := w.startLocked(cached, meta.SHA256)
		if err == nil {
			return nil
		}
		log.Printf("cctv h5e wazero: cached script dropped, downloading it again: %v", err)
		w.dropScript()
		cached, meta = nil, h5eScriptMeta{}
	}
	js, fresh, err := w.fetchScript(meta)
	if err != nil {
		err = fmt.Errorf("load script: %w", err)
	} else if js != nil {
		if err = w.startLocked(js, fresh.SHA256); err == nil {
			w.saveScript(js, fresh)
			return nil
		}
	}
	if cached == nil {
		return err
	}
	// It is still the newest, or the newer one is of no use for now.
	meta.CheckedAt = time.Now()
	if err != nil {
		log.Printf("cctv h5e wazero: staying on the cached script: %v", err)
		meta.CheckedAt = meta.CheckedAt.Add(h5eScriptRetry - h5eScriptRecheck)
	}
	if cerr := w.startLocked(cached, meta.SHA256); cerr != nil {
		w.dropScript()
		return errors.Join(err, cerr)
	}
	w.saveScriptMeta(meta)
	return nil
}

// startLocked runs the script's module, from what an earlier discovery in the
// same script saved when that still works.
func (w *WazeroH5E) startLocked(js []byte, shaHex string) error {
	art, hit := w.loadDiscoveryCache(shaHex)
	if hit {
		err := w.startArtLocked(art)
		if err == nil {
			log.Printf("cctv h5e wazero: started from cache (%s/%s)", goruntime.GOOS, goruntime.GOARCH)
			return nil
		}
		log.Printf("cctv h5e wazero: discovery cache dropped: %v", err)
		_ = os.Remove(w.discoveryCachePath(shaHex))
		_ = os.RemoveAll(filepath.Join(w.cacheDir, h5eWasmCacheDirName))
	}
	limit, cancel := context.WithTimeout(w.ctx, h5eDiscoveryLimit)
	art, err := discoverH5EWithMoeJS(limit, js, shaHex, w.openWasmCompCache())
	cancel()
	// The script's compiled JavaScript and its heap are garbage now, tens of
	// megabytes that a 1 GB box needs back before the module starts.
	debug.FreeOSMemory()
	if err != nil {
		return fmt.Errorf("moejs discovery: %w", err)
	}
	if err := w.startArtLocked(art); err != nil {
		return err
	}
	w.saveDiscoveryCache(art)
	log.Printf("cctv h5e wazero: started from the player script (%s/%s)", goruntime.GOOS, goruntime.GOARCH)
	return nil
}

// h5eRecover makes a panic the error of the call it is deferred in. What the
// script holds is CCTV's to change, and the WASM helpers below and wazero's
// compiler panic on what they cannot read or map.
func h5eRecover(err *error) {
	if r := recover(); r != nil {
		*err = fmt.Errorf("panic: %v", r)
	}
}

func (w *WazeroH5E) startArtLocked(art *h5eDiscoveryCache) (err error) {
	defer h5eRecover(&err)
	inst, err := newWazeroH5EInstanceFromCache(art, w.openWasmCompCache())
	if err != nil {
		return fmt.Errorf("init: %w", err)
	}
	w.inst = inst
	return nil
}

func (w *WazeroH5E) openWasmCompCache() wazero.CompilationCache {
	if w.cacheDir == "" {
		return nil
	}
	dir := filepath.Join(w.cacheDir, h5eWasmCacheDirName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil
	}
	cc, err := wazero.NewCompilationCacheWithDir(dir)
	if err != nil {
		return nil
	}
	return cc
}

func (w *WazeroH5E) discoveryCachePath(shaHex string) string {
	if w.cacheDir == "" {
		return ""
	}
	return filepath.Join(w.cacheDir, fmt.Sprintf("cctv_h5e_cache_%.16s.gob.gz", shaHex))
}

func (w *WazeroH5E) loadDiscoveryCache(shaHex string) (*h5eDiscoveryCache, bool) {
	path := w.discoveryCachePath(shaHex)
	if path == "" {
		return nil, false
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	gr, err := gzip.NewReader(f)
	if err != nil {
		return nil, false
	}
	defer gr.Close()
	var art h5eDiscoveryCache
	if err := gob.NewDecoder(gr).Decode(&art); err != nil {
		return nil, false
	}
	if art.Version != h5eDiscoveryVersion || art.ScriptSHA256 != shaHex || len(art.WasmBytes) == 0 || len(art.MemSnapshot) == 0 {
		return nil, false
	}
	if art.ExportJsMalloc == "" || art.ExportJsFree == "" || art.ExportUpdate == "" || art.ExportLiveDec[0] == "" || art.ExportLiveDec[8] == "" {
		return nil, false
	}
	return &art, true
}

func (w *WazeroH5E) saveDiscoveryCache(art *h5eDiscoveryCache) {
	path := w.discoveryCachePath(art.ScriptSHA256)
	if path == "" {
		return
	}
	var buf bytes.Buffer
	gw, err := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
	if err != nil {
		return
	}
	if err := gob.NewEncoder(gw).Encode(art); err != nil {
		_ = gw.Close()
		return
	}
	if err := gw.Close(); err != nil {
		return
	}
	_ = h5eWriteFile(path, buf.Bytes())
}

// ---------- Stage 1: one-time moejs dynamic discovery ----------

type h5eSharedMem struct {
	buf     []byte
	backing unsafe.Pointer
}

func (m *h5eSharedMem) Reallocate(size uint64) []byte {
	if size > uint64(cap(m.buf)) {
		return nil
	}
	m.buf = m.buf[:size]
	return m.buf
}
func (m *h5eSharedMem) Free() {}

type h5eJSMem struct {
	sm  *h5eSharedMem
	buf moejs.Value
}

type h5eImportMeta struct {
	name    string
	params  []api.ValueType
	results []api.ValueType
	jsFn    moejs.Value
	called  int
}

type h5eDiscoverySandbox struct {
	rt         *moejs.Runtime
	realm      *engine.Realm
	wrt        wazero.Runtime
	mems       []*h5eJSMem
	activeMem  *h5eJSMem
	inst       api.Module
	wasmBytes  []byte
	memMin     uint32
	memMax     uint32
	tblMin     uint32
	tblMax     uint32
	globals    []h5eGlobalVal
	imports    map[string]*h5eImportMeta
	lastExport string
	memSnap    []byte
	tagPtr     uint32
}

func jsNum(v moejs.Value) float64 {
	if v.IsNumber() {
		return v.AsNumber()
	}
	return math.NaN()
}

func (s *h5eDiscoverySandbox) getProp(v moejs.Value, key string) moejs.Value {
	r, err := s.realm.GetV(v, s.realm.KeyFromGoString(key))
	if err != nil {
		return moejs.Undefined()
	}
	return r
}

func (s *h5eDiscoverySandbox) newMemory(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
	initial := int(jsNum(moejs.Arg(args, 0)))
	if initial <= 0 {
		initial = 256
	}
	// Allocate only initial pages (16 MB) rather than maximum (96 MB);
	// CNTVModule never grows past its initial 16 MB linear memory.
	backing := make([]byte, initial*h5ePageSize)
	sm := &h5eSharedMem{buf: backing, backing: unsafe.Pointer(unsafe.SliceData(backing))}
	ab, err := s.realm.NewArrayBuffer(sm.buf)
	if err != nil {
		return moejs.Undefined(), err
	}
	jm := &h5eJSMem{sm: sm, buf: engine.ObjectValue(ab)}
	s.mems = append(s.mems, jm)
	arr := s.realm.NewArray(moejs.Int(int64(len(s.mems)-1)), engine.ObjectValue(ab))
	return engine.ObjectValue(arr), nil
}

func (s *h5eDiscoverySandbox) readFile(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
	u := moejs.Arg(args, 0).String()
	if strings.Contains(u, "H5player.json") {
		return s.realm.FromGo([]byte(h5ePlayerJSON))
	}
	return moejs.Undefined(), nil
}

func (s *h5eDiscoverySandbox) instantiate(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
	src := moejs.Arg(args, 0)
	flat := moejs.Arg(args, 1)
	if !src.IsObject() {
		return moejs.Undefined(), errors.New("instantiate: source is not an object")
	}
	data, ok := src.AsObject().BufferData()
	if !ok {
		return moejs.Undefined(), errors.New("instantiate: source is not a buffer")
	}
	wasmBytes := append([]byte(nil), data...)
	s.wasmBytes = wasmBytes

	type imp struct {
		mod, name string
		v         moejs.Value
	}
	var imps []imp
	n, _ := s.getProp(flat, "length").IsInt32()
	for i := int32(0); i+2 < n+1 && i < n; i += 3 {
		a, _ := s.realm.GetV(flat, engine.IndexKey(uint32(i)))
		b, _ := s.realm.GetV(flat, engine.IndexKey(uint32(i+1)))
		c, _ := s.realm.GetV(flat, engine.IndexKey(uint32(i+2)))
		imps = append(imps, imp{a.String(), b.String(), c})
	}
	find := func(mod, name string) (moejs.Value, bool) {
		for _, im := range imps {
			if im.mod == mod && im.name == name {
				return im.v, true
			}
		}
		return moejs.Undefined(), false
	}

	ctx := context.Background()
	cm, err := s.wrt.CompileModule(ctx, wasmBytes)
	if err != nil {
		return moejs.Undefined(), fmt.Errorf("compile wasm: %w", err)
	}

	var globals []h5eGlobalVal
	for _, gd := range wasmImportedGlobals(wasmBytes) {
		v, ok := find(gd.mod, gd.name)
		if !ok {
			return moejs.Undefined(), fmt.Errorf("missing global import %s.%s", gd.mod, gd.name)
		}
		if v.IsObject() {
			v = s.getProp(v, "value")
		}
		f := jsNum(v)
		gv := h5eGlobalVal{Name: gd.name, Typ: gd.typ}
		switch gd.typ {
		case api.ValueTypeI32:
			gv.Bits = uint64(uint32(int32(f)))
		case api.ValueTypeF64:
			gv.Bits = math.Float64bits(f)
		case api.ValueTypeF32:
			gv.Bits = uint64(math.Float32bits(float32(f)))
		default:
			gv.Bits = uint64(int64(f))
		}
		globals = append(globals, gv)
	}
	s.globals = globals

	var jm *h5eJSMem
	for _, md := range cm.ImportedMemories() {
		mod, name, _ := md.Import()
		v, ok := find(mod, name)
		if !ok || !v.IsObject() {
			return moejs.Undefined(), fmt.Errorf("missing memory import %s.%s", mod, name)
		}
		id, ok := s.getProp(v, "__id").IsInt32()
		if !ok || int(id) < 0 || int(id) >= len(s.mems) {
			return moejs.Undefined(), errors.New("memory import is not a sandbox Memory")
		}
		jm = s.mems[id]
	}
	s.activeMem = jm

	memMin, memMax, tblMin, tblMax := wasmImportLimits(wasmBytes)
	if jm != nil {
		cur := uint32(len(jm.sm.buf) / h5ePageSize)
		if cur > memMin {
			memMin = cur
		}
		// Keep memMax at least memMin and no larger than backing cap during discovery.
		if mx := uint32(cap(jm.sm.buf) / h5ePageSize); memMax == 0 || mx < memMax {
			memMax = mx
		}
	}
	if tblMin == 0 {
		tblMin = 1
	}
	s.memMin, s.memMax, s.tblMin, s.tblMax = memMin, memMax, tblMin, tblMax

	hb := s.wrt.NewHostModuleBuilder("host")
	for _, f := range cm.ImportedFunctions() {
		mod, name, _ := f.Import()
		jv, ok := find(mod, name)
		if !ok {
			return moejs.Undefined(), fmt.Errorf("missing function import %s.%s", mod, name)
		}
		params, results := f.ParamTypes(), f.ResultTypes()
		meta := &h5eImportMeta{
			name:    name,
			params:  append([]api.ValueType(nil), params...),
			results: append([]api.ValueType(nil), results...),
			jsFn:    jv,
		}
		s.imports[name] = meta
		fname := mod + "." + name
		hb.NewFunctionBuilder().WithGoModuleFunction(api.GoModuleFunc(func(ctx context.Context, m api.Module, stack []uint64) {
			meta.called++
			jsargs := make([]moejs.Value, len(params))
			for i, p := range params {
				switch p {
				case api.ValueTypeI32:
					jsargs[i] = moejs.Int(int64(int32(stack[i])))
				case api.ValueTypeF64:
					jsargs[i] = moejs.Number(math.Float64frombits(stack[i]))
				case api.ValueTypeF32:
					jsargs[i] = moejs.Number(float64(math.Float32frombits(uint32(stack[i]))))
				default:
					jsargs[i] = moejs.Number(float64(int64(stack[i])))
				}
			}
			var res moejs.Value
			var err error
			if jv.IsObject() && jv.AsObject().IsCallable() {
				res, err = s.realm.Call(jv, moejs.Undefined(), jsargs)
			}
			if err != nil {
				panic(fmt.Sprintf("import %s threw: %v", fname, err))
			}
			if len(results) > 0 {
				switch results[0] {
				case api.ValueTypeI32:
					x := jsNum(res)
					if math.IsNaN(x) {
						x = 0
					}
					stack[0] = uint64(uint32(int64(x)))
					if res.IsBool() {
						if res.IsTrue() {
							stack[0] = 1
						} else {
							stack[0] = 0
						}
					}
				case api.ValueTypeF64:
					stack[0] = math.Float64bits(jsNum(res))
				case api.ValueTypeF32:
					stack[0] = uint64(math.Float32bits(float32(jsNum(res))))
				default:
					stack[0] = uint64(int64(jsNum(res)))
				}
			}
		}), params, results).Export(name)
	}
	if _, err := hb.Instantiate(ctx); err != nil {
		return moejs.Undefined(), fmt.Errorf("host module: %w", err)
	}

	envBytes := buildEnvWasm(cm, globals, memMin, memMax, tblMin, tblMax)
	mctx := ctx
	if jm != nil {
		sm := jm.sm
		mctx = experimental.WithMemoryAllocator(ctx, experimental.MemoryAllocatorFunc(func(c, m uint64) experimental.LinearMemory {
			return sm
		}))
	}
	if _, err := s.wrt.InstantiateWithConfig(mctx, envBytes, wazero.NewModuleConfig().WithName("env")); err != nil {
		return moejs.Undefined(), fmt.Errorf("env module: %w", err)
	}
	inst, err := s.wrt.InstantiateModule(ctx, cm, wazero.NewModuleConfig().WithName("cntv"))
	if err != nil {
		return moejs.Undefined(), fmt.Errorf("instantiate cntv: %w", err)
	}
	s.inst = inst

	exports := s.realm.NewObject()
	for name, def := range inst.ExportedFunctionDefinitions() {
		fn := inst.ExportedFunction(name)
		params, results := def.ParamTypes(), def.ResultTypes()
		nm := name
		jsfn := s.rt.Function(nm, len(params), func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
			s.lastExport = nm
			call := make([]uint64, len(params))
			for i, p := range params {
				x := jsNum(moejs.Arg(a, i))
				switch p {
				case api.ValueTypeI32:
					if math.IsNaN(x) {
						x = 0
					}
					call[i] = uint64(uint32(int64(x)))
				case api.ValueTypeF64:
					call[i] = math.Float64bits(x)
				case api.ValueTypeF32:
					call[i] = uint64(math.Float32bits(float32(x)))
				default:
					call[i] = uint64(int64(x))
				}
			}
			out, err := fn.Call(context.Background(), call...)
			if err != nil {
				return moejs.Undefined(), err
			}
			if len(results) == 0 {
				return moejs.Undefined(), nil
			}
			switch results[0] {
			case api.ValueTypeI32:
				return moejs.Int(int64(int32(out[0]))), nil
			case api.ValueTypeF64:
				return moejs.Number(math.Float64frombits(out[0])), nil
			case api.ValueTypeF32:
				return moejs.Number(float64(math.Float32frombits(uint32(out[0])))), nil
			default:
				return moejs.Number(float64(int64(out[0]))), nil
			}
		})
		if err := exports.SetProp(s.realm, s.realm.KeyFromGoString(nm), jsfn); err != nil {
			return moejs.Undefined(), err
		}
	}
	instance := s.realm.NewObject()
	_ = instance.SetProp(s.realm, s.realm.KeyFromGoString("exports"), engine.ObjectValue(exports))
	res := s.realm.NewObject()
	_ = res.SetProp(s.realm, s.realm.KeyFromGoString("instance"), engine.ObjectValue(instance))
	return engine.ObjectValue(res), nil
}

func (s *h5eDiscoverySandbox) classifyRuntimeImports(tmpPtr uint32) map[string]h5eHostImportKind {
	kinds := make(map[string]h5eHostImportKind, 8)
	var setCands, getCands, f64Cands, gtodCands, memcpyCands []*h5eImportMeta
	for _, m := range s.imports {
		if !m.jsFn.IsObject() || !m.jsFn.AsObject().IsCallable() {
			continue
		}
		if len(m.params) == 1 && m.params[0] == api.ValueTypeI32 && len(m.results) == 0 {
			setCands = append(setCands, m)
		} else if len(m.params) == 0 && len(m.results) == 1 && m.results[0] == api.ValueTypeI32 {
			getCands = append(getCands, m)
		} else if len(m.params) == 0 && len(m.results) == 1 && m.results[0] == api.ValueTypeF64 {
			f64Cands = append(f64Cands, m)
		} else if len(m.params) == 2 && m.params[0] == api.ValueTypeI32 && m.params[1] == api.ValueTypeI32 && len(m.results) == 1 && m.results[0] == api.ValueTypeI32 {
			gtodCands = append(gtodCands, m)
		} else if len(m.params) == 3 && m.params[0] == api.ValueTypeI32 && m.params[1] == api.ValueTypeI32 && m.params[2] == api.ValueTypeI32 && len(m.results) == 1 && m.results[0] == api.ValueTypeI32 {
			memcpyCands = append(memcpyCands, m)
		}
	}

	// 1. Identify (setTempRet0, getTempRet0) pair via two-value round-trip probe.
	const probe1 = int64(0x13572468)
	const probe2 = int64(0x24681357)
	foundTempRet := false
	for _, sc := range setCands {
		if sc.called == 0 {
			continue
		}
		if _, err := s.realm.Call(sc.jsFn, moejs.Undefined(), []moejs.Value{moejs.Int(probe1)}); err != nil {
			continue
		}
		for _, gc := range getCands {
			if gc.called == 0 {
				continue
			}
			r1, err := s.realm.Call(gc.jsFn, moejs.Undefined(), nil)
			if err != nil || int64(int32(jsNum(r1))) != probe1 {
				continue
			}
			if _, err := s.realm.Call(sc.jsFn, moejs.Undefined(), []moejs.Value{moejs.Int(probe2)}); err != nil {
				continue
			}
			r2, err := s.realm.Call(gc.jsFn, moejs.Undefined(), nil)
			if err == nil && int64(int32(jsNum(r2))) == probe2 {
				kinds[sc.name] = h5eImportSetTempRet0
				kinds[gc.name] = h5eImportGetTempRet0
				foundTempRet = true
				break
			}
		}
		if foundTempRet {
			break
		}
	}

	// 2. Identify getTotalMemory() -> i32.
	memSize := 0
	if s.activeMem != nil {
		memSize = len(s.activeMem.sm.buf)
	}
	for _, gc := range getCands {
		if _, ok := kinds[gc.name]; ok || gc.called == 0 {
			continue
		}
		r, err := s.realm.Call(gc.jsFn, moejs.Undefined(), nil)
		if err == nil && int(int32(jsNum(r))) == memSize && memSize > 0 {
			kinds[gc.name] = h5eImportGetTotalMemory
		}
	}

	// 3. Identify unixMilliF64 / monoMsF64 () -> f64.
	nowMs := float64(time.Now().UnixMilli())
	for _, fc := range f64Cands {
		if fc.called == 0 {
			continue
		}
		r, err := s.realm.Call(fc.jsFn, moejs.Undefined(), nil)
		if err != nil {
			continue
		}
		v := jsNum(r)
		if math.Abs(v-nowMs) < 60000 {
			kinds[fc.name] = h5eImportUnixMilliF64
		} else if v >= 0 && v < 3600*1000 {
			kinds[fc.name] = h5eImportMonoMsF64
		}
	}

	// 4. Identify gettimeofday(tv, tz) -> i32.
	if tmpPtr != 0 && s.activeMem != nil && int(tmpPtr)+32 <= len(s.activeMem.sm.buf) {
		nowSec := time.Now().Unix()
		for _, mc := range gtodCands {
			if mc.called == 0 {
				continue
			}
			clear(s.activeMem.sm.buf[tmpPtr : tmpPtr+16])
			r, err := s.realm.Call(mc.jsFn, moejs.Undefined(), []moejs.Value{moejs.Int(int64(tmpPtr)), moejs.Int(0)})
			if err != nil || int32(jsNum(r)) != 0 {
				continue
			}
			sec := int64(binary.LittleEndian.Uint32(s.activeMem.sm.buf[tmpPtr : tmpPtr+4]))
			if sec >= nowSec-5 && sec <= nowSec+5 {
				kinds[mc.name] = h5eImportGetTimeOfDay
			}
		}

		// 5. Identify memcpy(dst, src, n) -> dst.
		for _, mc := range memcpyCands {
			if mc.called == 0 {
				continue
			}
			clear(s.activeMem.sm.buf[tmpPtr : tmpPtr+16])
			copy(s.activeMem.sm.buf[tmpPtr+8:tmpPtr+12], []byte{0xDE, 0xAD, 0xBE, 0xEF})
			r, err := s.realm.Call(mc.jsFn, moejs.Undefined(), []moejs.Value{
				moejs.Int(int64(tmpPtr)),
				moejs.Int(int64(tmpPtr + 8)),
				moejs.Int(4),
			})
			if err == nil && uint32(int32(jsNum(r))) == tmpPtr && bytes.Equal(s.activeMem.sm.buf[tmpPtr:tmpPtr+4], []byte{0xDE, 0xAD, 0xBE, 0xEF}) {
				kinds[mc.name] = h5eImportMemcpy
			}
		}
	}

	return kinds
}

// discoverH5EWithMoeJS takes over compCache, which may be nil.
func discoverH5EWithMoeJS(limit context.Context, jsBytes []byte, shaHex string, compCache wazero.CompilationCache) (_ *h5eDiscoveryCache, err error) {
	defer h5eRecover(&err)
	ctx := context.Background()
	rcfg := wazero.NewRuntimeConfigCompiler()
	if compCache != nil {
		rcfg = rcfg.WithCompilationCache(compCache)
		defer compCache.Close(ctx)
	}
	wrt := wazero.NewRuntimeWithConfig(ctx, rcfg)
	defer wrt.Close(ctx)

	bootSc, err := moejs.CompileScript("bootstrap.js", h5eBootstrapJS)
	if err != nil {
		return nil, fmt.Errorf("compile bootstrap: %w", err)
	}
	wrappedWorker := "(function(TextDecoder, Error){\n" + string(jsBytes) + "\n;globalThis.CNTVModule = CNTVModule;\n})(__TD, __Err)"
	workerSc, err := moejs.CompileScript("live.worker.js", wrappedWorker)
	wrappedWorker = "" // release copy early
	if err != nil {
		return nil, fmt.Errorf("compile worker: %w", err)
	}

	rt := moejs.NewRuntime(moejs.Options{})
	s := &h5eDiscoverySandbox{
		rt:      rt,
		realm:   rt.Realm(),
		wrt:     wrt,
		imports: make(map[string]*h5eImportMeta, 64),
	}

	var loopErr error
	loop, err := eventloop.New(rt, eventloop.Options{
		OnError: func(e error) {
			if loopErr == nil {
				loopErr = e
			}
		},
	})
	if err != nil {
		return nil, fmt.Errorf("moejs eventloop: %w", err)
	}
	defer loop.Terminate()
	defer context.AfterFunc(limit, func() { loop.Interrupt(limit.Err()) })()

	runJS := func(name, src string) (moejs.Value, error) {
		sc, err := moejs.CompileScript(name, src)
		if err != nil {
			return moejs.Undefined(), err
		}
		return rt.RunScript(sc)
	}

	var exportJsMalloc, exportJsFree, exportUpdate string
	var exportLiveDec [9]string
	var hostImports map[string]h5eHostImportKind

	err = loop.Run(func(rt *moejs.Runtime) error {
		must := func(name string, fn moejs.NativeFunc) {
			if err := rt.SetGlobal(name, fn); err != nil {
				panic(err)
			}
		}
		must("__log", func(_ *moejs.Realm, _ moejs.Value, _ []moejs.Value) (moejs.Value, error) {
			return moejs.Undefined(), nil
		})
		must("__readFile", s.readFile)
		must("__wasmNewMemory", s.newMemory)
		must("__wasmInstantiate", s.instantiate)
		must("__snapshotMemory", func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			s.tagPtr = uint32(int32(jsNum(moejs.Arg(args, 0))))
			if s.activeMem == nil {
				return moejs.Undefined(), errors.New("no active wasm memory")
			}
			s.memSnap = append([]byte(nil), s.activeMem.sm.buf...)
			return moejs.Undefined(), nil
		})
		must("__getLastExport", func(_ *moejs.Realm, _ moejs.Value, _ []moejs.Value) (moejs.Value, error) {
			return s.realm.FromGo(s.lastExport)
		})
		must("__resetLastExport", func(_ *moejs.Realm, _ moejs.Value, _ []moejs.Value) (moejs.Value, error) {
			s.lastExport = ""
			return moejs.Undefined(), nil
		})
		must("__recordExportsAndProbe", func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			exportJsMalloc = moejs.Arg(args, 0).String()
			exportJsFree = moejs.Arg(args, 1).String()
			exportUpdate = moejs.Arg(args, 2).String()
			for i := 0; i <= 8; i++ {
				exportLiveDec[i] = moejs.Arg(args, 3+i).String()
			}
			tmpPtr := uint32(int32(jsNum(moejs.Arg(args, 12))))
			hostImports = s.classifyRuntimeImports(tmpPtr)
			return moejs.Undefined(), nil
		})

		if _, err := rt.RunScript(bootSc); err != nil {
			return fmt.Errorf("bootstrap: %w", err)
		}
		if _, err := runJS("tdshim.js", h5eTDShimJS); err != nil {
			return fmt.Errorf("tdshim: %w", err)
		}
		if _, err := rt.RunScript(workerSc); err != nil {
			return fmt.Errorf("live.worker.js: %w", err)
		}
		workerSc = nil // allow GC of compiled JS once evaluated

		driver := fmt.Sprintf(`
globalThis.__state = 'pending';
(async () => {
  const m = CNTVModule();
  await new Promise((res, rej) => {
    m.onRuntimeInitialized = res;
    globalThis.__to = setTimeout(() => rej(new Error('init timeout')), 20000);
  });
  clearTimeout(globalThis.__to);
  const tag = %q;
  const tp = m._jsmalloc(64);
  for (let i = 0; i < tag.length; i++) m.HEAP8[tp + i] = tag.charCodeAt(i);
  for (let i = tag.length; i < 64; i++) m.HEAP8[tp + i] = 0;
  m._CNTV_InitPlayer(tp);

  // Capture clean post-InitPlayer WASM linear memory snapshot BEFORE probing.
  __snapshotMemory(tp);

  // Dynamically discover WASM export names by invoking public CNTVModule wrappers.
  __resetLastExport();
  const p = m._jsmalloc(64);
  const expMalloc = __getLastExport();

  __resetLastExport();
  m._CNTV_UpdatePlayer(tp);
  const expUpdate = __getLastExport();

  const liveDec = [];
  for (let i = 0; i <= 8; i++) {
    for (let j = 0; j < 64; j++) m.HEAP8[p + j] = 0;
    __resetLastExport();
    m['_CNTV_jsdecLive' + i](tp, p, 16, 0);
    liveDec.push(__getLastExport());
  }

  __resetLastExport();
  m._jsfree(p);
  const expFree = __getLastExport();

  const probePtr = m._jsmalloc(64);
  __recordExportsAndProbe(
    expMalloc, expFree, expUpdate,
    liveDec[0], liveDec[1], liveDec[2], liveDec[3],
    liveDec[4], liveDec[5], liveDec[6], liveDec[7], liveDec[8],
    probePtr
  );
  m._jsfree(probePtr);
  return 'ok';
})().then(
  v => { globalThis.__state = 'ok'; },
  e => { globalThis.__state = 'err:' + (e && e.stack || e); }
);
globalThis.__poll = setInterval(() => {
  if (globalThis.__state !== 'pending') clearInterval(globalThis.__poll);
}, 5);
`, H5EMediaTag)

		if _, err := runJS("driver.js", driver); err != nil {
			return fmt.Errorf("driver: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if loopErr != nil {
		return nil, loopErr
	}

	stVal, err := runJS("state.js", "String(globalThis.__state)")
	if err != nil {
		return nil, err
	}
	if st := stVal.String(); st != "ok" {
		return nil, fmt.Errorf("discovery failed: %s", st)
	}
	if len(s.wasmBytes) == 0 || len(s.memSnap) == 0 {
		return nil, errors.New("discovery produced empty wasm or memory snapshot")
	}
	if exportJsMalloc == "" || exportJsFree == "" || exportUpdate == "" || exportLiveDec[0] == "" || exportLiveDec[8] == "" {
		return nil, fmt.Errorf("discovery missed required exports (malloc=%q free=%q update=%q dec0=%q dec8=%q)",
			exportJsMalloc, exportJsFree, exportUpdate, exportLiveDec[0], exportLiveDec[8])
	}

	return &h5eDiscoveryCache{
		Version:        h5eDiscoveryVersion,
		ScriptSHA256:   shaHex,
		WasmBytes:      s.wasmBytes,
		MemMin:         s.memMin,
		MemMax:         s.memMax,
		TblMin:         s.tblMin,
		TblMax:         s.tblMax,
		Globals:        s.globals,
		MemSnapshot:    s.memSnap,
		TagPtr:         s.tagPtr,
		ExportJsMalloc: exportJsMalloc,
		ExportJsFree:   exportJsFree,
		ExportUpdate:   exportUpdate,
		ExportLiveDec:  exportLiveDec,
		HostImports:    hostImports,
	}, nil
}

// ---------- Stage 2: pure wazero runtime from cached discovery ----------

type wazeroH5EInstance struct {
	rt         wazero.Runtime
	compCache  wazero.CompilationCache
	mod        api.Module
	fnJsMalloc api.Function
	fnJsFree   api.Function
	fnUpdate   api.Function
	fnLiveDec  [9]api.Function // 0..8
	tagPtr     uint32
	tempRet0   uint32
	startTime  time.Time
	memSnap    []byte
	scratch    []byte
}

// newWazeroH5EInstanceFromCache takes over compCache, which may be nil.
func newWazeroH5EInstanceFromCache(art *h5eDiscoveryCache, compCache wazero.CompilationCache) (*wazeroH5EInstance, error) {
	ctx := context.Background()
	// Named outright: wazero's own choice is its interpreter on Android, which
	// is missing from its list though the compiler runs there as on Linux.
	rcfg := wazero.NewRuntimeConfigCompiler()
	if compCache != nil {
		rcfg = rcfg.WithCompilationCache(compCache)
	}
	rt := wazero.NewRuntimeWithConfig(ctx, rcfg)
	cleanup := true
	defer func() {
		if cleanup {
			_ = rt.Close(ctx)
			if compCache != nil {
				_ = compCache.Close(ctx)
			}
		}
	}()

	cm, err := rt.CompileModule(ctx, art.WasmBytes)
	if err != nil {
		return nil, fmt.Errorf("compile wasm: %w", err)
	}

	h := &wazeroH5EInstance{
		rt:        rt,
		compCache: compCache,
		tagPtr:    art.TagPtr,
		startTime: time.Now(),
	}

	hb := rt.NewHostModuleBuilder("host")
	for _, f := range cm.ImportedFunctions() {
		_, n, _ := f.Import()
		kind := art.HostImports[n]
		resTypes := f.ResultTypes()
		hb.NewFunctionBuilder().WithGoModuleFunction(api.GoModuleFunc(func(ctx context.Context, mod api.Module, stack []uint64) {
			switch kind {
			case h5eImportSetTempRet0:
				h.tempRet0 = uint32(stack[0])
			case h5eImportGetTempRet0:
				stack[0] = uint64(h.tempRet0)
			case h5eImportUnixMilliF64:
				stack[0] = math.Float64bits(float64(time.Now().UnixMilli()))
			case h5eImportMonoMsF64:
				stack[0] = math.Float64bits(float64(time.Since(h.startTime).Microseconds()) / 1000.0)
			case h5eImportGetTotalMemory:
				stack[0] = uint64(h.mod.Memory().Size())
			case h5eImportGetTimeOfDay:
				p := uint32(stack[0])
				now := time.Now().UnixMilli()
				h.mod.Memory().WriteUint32Le(p, uint32(now/1000))
				h.mod.Memory().WriteUint32Le(p+4, uint32(now%1000)*1000)
				stack[0] = 0
			case h5eImportMemcpy:
				d, src, sz := uint32(stack[0]), uint32(stack[1]), uint32(stack[2])
				b, _ := h.mod.Memory().Read(src, sz)
				cp := append([]byte(nil), b...)
				h.mod.Memory().Write(d, cp)
				stack[0] = uint64(d)
			default:
				if len(resTypes) > 0 {
					stack[0] = 0
				}
			}
		}), f.ParamTypes(), resTypes).Export(n)
	}
	if _, err := hb.Instantiate(ctx); err != nil {
		return nil, fmt.Errorf("instantiate host: %w", err)
	}

	// Only allocate MemMin pages (16 MB) — MemMax is kept capped to MemMin so
	// wazero does not reserve unused heap.
	memMax := art.MemMax
	if memMax < art.MemMin {
		memMax = art.MemMin
	}
	envBytes := buildEnvWasm(cm, art.Globals, art.MemMin, memMax, art.TblMin, art.TblMax)
	if _, err := rt.InstantiateWithConfig(ctx, envBytes, wazero.NewModuleConfig().WithName("env")); err != nil {
		return nil, fmt.Errorf("instantiate env: %w", err)
	}
	mod, err := rt.InstantiateModule(ctx, cm, wazero.NewModuleConfig().WithName("cntv"))
	if err != nil {
		return nil, fmt.Errorf("instantiate cntv: %w", err)
	}
	h.mod = mod

	h.fnJsMalloc = mod.ExportedFunction(art.ExportJsMalloc)
	h.fnJsFree = mod.ExportedFunction(art.ExportJsFree)
	h.fnUpdate = mod.ExportedFunction(art.ExportUpdate)
	for i := 0; i <= 8; i++ {
		if art.ExportLiveDec[i] != "" {
			h.fnLiveDec[i] = mod.ExportedFunction(art.ExportLiveDec[i])
		}
	}
	if h.fnJsMalloc == nil || h.fnJsFree == nil || h.fnUpdate == nil || h.fnLiveDec[0] == nil || h.fnLiveDec[8] == nil {
		return nil, errors.New("required CNTV WASM exports missing")
	}

	// Retain a clean post-CNTV_InitPlayer linear memory snapshot and restore it
	// before each segment to prevent multi-segment CNTVModule state drift.
	// Most of its 16 MB are the zeros after the heap, which need no keeping.
	h.memSnap = append([]byte(nil), bytes.TrimRight(art.MemSnapshot, "\x00")...)
	if uint64(len(h.memSnap)) > uint64(mod.Memory().Size()) {
		return nil, fmt.Errorf("wasm memory snapshot of %d bytes does not fit", len(h.memSnap))
	}

	cleanup = false
	return h, nil
}

func (h *wazeroH5EInstance) close() error {
	ctx := context.Background()
	var err error
	if h.rt != nil {
		err = h.rt.Close(ctx)
		h.rt = nil
	}
	if h.compCache != nil {
		_ = h.compCache.Close(ctx)
		h.compCache = nil
	}
	return err
}

func (h *wazeroH5EInstance) decryptNALs(nals [][]byte) ([][]byte, error) {
	ctx := context.Background()
	mem := h.mod.Memory()
	// Restore clean post-CNTV_InitPlayer state at the start of every segment to
	// avoid CNTVModule's internal state drift across consecutive HLS segments.
	all, _ := mem.Read(0, mem.Size())
	clear(all[copy(all, h.memSnap):])
	out := make([][]byte, 0, len(nals))
	hostLen := uint32(len(h5eHostString))

	for _, nal := range nals {
		length := uint32(len(nal))
		// CNTV_jsdecLive8 traps with out-of-bounds memory access on certain slices
		// when given only 64 bytes of trailing padding; 64 KB avoids the trap.
		need := int(length) + len(h5eHostString) + 65536
		dp, err := h.fnJsMalloc.Call(ctx, uint64(need))
		if err != nil || dp[0] == 0 {
			return nil, fmt.Errorf("jsmalloc(%d) failed: %v", need, err)
		}
		d := uint32(dp[0])

		if cap(h.scratch) < need {
			h.scratch = make([]byte, need)
		}
		buf := h.scratch[:need]
		copy(buf, nal)
		copy(buf[length:], h5eHostString)
		clear(buf[int(length)+len(h5eHostString):])
		if !mem.Write(d, buf) {
			return nil, fmt.Errorf("jsmalloc(%d) answered %#x, outside the memory", need, d)
		}

		tv, err := h.fnUpdate.Call(ctx, uint64(h.tagPtr))
		if err != nil {
			_, _ = h.fnJsFree.Call(ctx, uint64(d))
			return nil, err
		}
		mask := uint32(tv[0])
		for i := 0; i < 8; i++ {
			nib := (mask >> uint(28-4*i)) & 0xF
			if nib <= 6 {
				if fn := h.fnLiveDec[7-i]; fn != nil {
					if _, err := fn.Call(ctx, uint64(h.tagPtr), uint64(d), uint64(length), uint64(hostLen)); err != nil {
						_, _ = h.fnJsFree.Call(ctx, uint64(d))
						return nil, err
					}
				}
			}
		}
		rr, err := h.fnLiveDec[8].Call(ctx, uint64(h.tagPtr), uint64(d), uint64(length), uint64(hostLen))
		if err != nil {
			_, _ = h.fnJsFree.Call(ctx, uint64(d))
			return nil, err
		}
		ret := int32(rr[0])
		if ret < 0 || ret > int32(length) {
			ret = int32(length)
		}
		b, _ := mem.Read(d, uint32(ret))
		cp := make([]byte, len(b))
		copy(cp, b)
		out = append(out, cp)
		_, _ = h.fnJsFree.Call(ctx, uint64(d))
	}
	return out, nil
}

// ---------- WASM binary section helpers ----------

type wasmBuf struct{ b []byte }

func (w *wasmBuf) uleb(v uint32) {
	for {
		c := byte(v & 0x7f)
		v >>= 7
		if v != 0 {
			w.b = append(w.b, c|0x80)
		} else {
			w.b = append(w.b, c)
			return
		}
	}
}

func (w *wasmBuf) sleb(v int64) {
	for {
		c := byte(v & 0x7f)
		v >>= 7
		if (v == 0 && c&0x40 == 0) || (v == -1 && c&0x40 != 0) {
			w.b = append(w.b, c)
			return
		}
		w.b = append(w.b, c|0x80)
	}
}

func (w *wasmBuf) name(s string) {
	w.uleb(uint32(len(s)))
	w.b = append(w.b, s...)
}

func (w *wasmBuf) section(id byte, body []byte) {
	w.b = append(w.b, id)
	w.uleb(uint32(len(body)))
	w.b = append(w.b, body...)
}

func ulebAt(b []byte, pos int) (uint32, int) {
	var v uint32
	var sh uint
	for {
		c := b[pos]
		pos++
		v |= uint32(c&0x7f) << sh
		if c&0x80 == 0 {
			return v, pos
		}
		sh += 7
	}
}

func wasmLimits(b []byte, pos int) (min, max uint32, next int) {
	flag := b[pos]
	pos++
	min, pos = ulebAt(b, pos)
	if flag&1 != 0 {
		max, pos = ulebAt(b, pos)
	}
	return min, max, pos
}

type wasmGlobalImport struct {
	mod, name string
	typ       api.ValueType
}

func wasmImportedGlobals(b []byte) []wasmGlobalImport {
	var out []wasmGlobalImport
	pos := 8
	for pos < len(b) {
		id := b[pos]
		pos++
		sz, p := ulebAt(b, pos)
		pos = p
		end := pos + int(sz)
		if id == 2 {
			cnt, p := ulebAt(b, pos)
			for i := uint32(0); i < cnt; i++ {
				ml, q := ulebAt(b, p)
				mod := string(b[q : q+int(ml)])
				q += int(ml)
				nl, q := ulebAt(b, q)
				name := string(b[q : q+int(nl)])
				q += int(nl)
				kind := b[q]
				q++
				switch kind {
				case 0:
					_, q = ulebAt(b, q)
				case 1:
					q++
					_, _, q = wasmLimits(b, q)
				case 2:
					_, _, q = wasmLimits(b, q)
				case 3:
					out = append(out, wasmGlobalImport{mod, name, b[q]})
					q += 2
				}
				p = q
			}
			return out
		}
		pos = end
	}
	return out
}

func wasmImportLimits(b []byte) (memMin, memMax, tblMin, tblMax uint32) {
	pos := 8
	for pos < len(b) {
		id := b[pos]
		pos++
		sz, p := ulebAt(b, pos)
		pos = p
		end := pos + int(sz)
		if id == 2 {
			cnt, p := ulebAt(b, pos)
			for i := uint32(0); i < cnt; i++ {
				ml, q := ulebAt(b, p)
				q += int(ml)
				nl, q := ulebAt(b, q)
				q += int(nl)
				kind := b[q]
				q++
				switch kind {
				case 0:
					_, q = ulebAt(b, q)
				case 1:
					q++
					tblMin, tblMax, q = wasmLimits(b, q)
				case 2:
					memMin, memMax, q = wasmLimits(b, q)
				case 3:
					q += 2
				}
				p = q
			}
			return
		}
		pos = end
	}
	return
}

// buildEnvWasm builds the synthetic "env" WASM module that supplies linear
// memory, indirect function table, Emscripten globals, and re-exports every
// host function imported by the guest WASM module.
func buildEnvWasm(cm wazero.CompiledModule, globals []h5eGlobalVal, memMin, memMax, tblMin, tblMax uint32) []byte {
	w := &wasmBuf{b: []byte{0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00}}
	type ft struct{ p, r []api.ValueType }
	var types []ft
	var ftypes []int
	var fnames []string
	for _, f := range cm.ImportedFunctions() {
		_, n, _ := f.Import()
		p, r := f.ParamTypes(), f.ResultTypes()
		ti := -1
		for i, t := range types {
			if bytes.Equal(t.p, p) && bytes.Equal(t.r, r) {
				ti = i
			}
		}
		if ti < 0 {
			types = append(types, ft{p, r})
			ti = len(types) - 1
		}
		fnames = append(fnames, n)
		ftypes = append(ftypes, ti)
	}
	tb := &wasmBuf{}
	tb.uleb(uint32(len(types)))
	for _, t := range types {
		tb.b = append(tb.b, 0x60)
		tb.uleb(uint32(len(t.p)))
		tb.b = append(tb.b, t.p...)
		tb.uleb(uint32(len(t.r)))
		tb.b = append(tb.b, t.r...)
	}
	w.section(1, tb.b)
	ib := &wasmBuf{}
	ib.uleb(uint32(len(fnames)))
	for i, n := range fnames {
		ib.name("host")
		ib.name(n)
		ib.b = append(ib.b, 0x00)
		ib.uleb(uint32(ftypes[i]))
	}
	w.section(2, ib.b)
	lim := func(b *wasmBuf, min, max uint32) {
		if max == 0 {
			b.b = append(b.b, 0)
			b.uleb(min)
		} else {
			b.b = append(b.b, 1)
			b.uleb(min)
			b.uleb(max)
		}
	}
	t := &wasmBuf{}
	t.uleb(1)
	t.b = append(t.b, 0x70)
	lim(t, tblMin, tblMax)
	w.section(4, t.b)
	m := &wasmBuf{}
	m.uleb(1)
	lim(m, memMin, memMax)
	w.section(5, m.b)
	g := &wasmBuf{}
	g.uleb(uint32(len(globals)))
	for _, gv := range globals {
		g.b = append(g.b, gv.Typ, 0x00)
		switch gv.Typ {
		case api.ValueTypeI32:
			g.b = append(g.b, 0x41)
			g.sleb(int64(int32(gv.Bits)))
		case api.ValueTypeI64:
			g.b = append(g.b, 0x42)
			g.sleb(int64(gv.Bits))
		case api.ValueTypeF32:
			g.b = append(g.b, 0x43)
			var b [4]byte
			binary.LittleEndian.PutUint32(b[:], uint32(gv.Bits))
			g.b = append(g.b, b[:]...)
		default:
			g.b = append(g.b, 0x44)
			var b [8]byte
			binary.LittleEndian.PutUint64(b[:], gv.Bits)
			g.b = append(g.b, b[:]...)
		}
		g.b = append(g.b, 0x0b)
	}
	w.section(6, g.b)
	ex := &wasmBuf{}
	ex.uleb(uint32(2 + len(globals) + len(fnames)))
	ex.name("memory")
	ex.b = append(ex.b, 2, 0)
	ex.name("table")
	ex.b = append(ex.b, 1, 0)
	for i, gv := range globals {
		ex.name(gv.Name)
		ex.b = append(ex.b, 3)
		ex.uleb(uint32(i))
	}
	for i, n := range fnames {
		ex.name(n)
		ex.b = append(ex.b, 0)
		ex.uleb(uint32(i))
	}
	w.section(7, ex.b)
	return w.b
}

// ---------- Minimal Web Worker bootstrap & moejs shims ----------

const h5eTDShimJS = `
globalThis.__TD = (function () {
  var TD = TextDecoder;
  var W = function (label, opts) { try { return new TD(label, opts); } catch (e) { return new TD('utf-8', opts); } };
  W.prototype = TD.prototype;
  return W;
})();
delete Error.prototype.stack;
globalThis.__Err = (function () {
  var E = Error;
  var W = function (...a) {
    var e = Reflect.construct(E, a, new.target || W);
    try { delete e.stack; } catch (x) {}
    return e;
  };
  W.prototype = E.prototype;
  Object.setPrototypeOf(W, E);
  for (const k of ['captureStackTrace', 'stackTraceLimit', 'prepareStackTrace']) if (k in E) W[k] = E[k];
  return W;
})();
`

const h5eBootstrapJS = `
(function () {
  var g = globalThis;
  g.self = g;
  g.window = g;
  var noop = function () {};
  g.console = { log: noop, debug: noop, info: noop, warn: noop, error: noop, trace: noop };
  g.location = {
    href: 'https://tv.cctv.com/live/cctv1/',
    host: 'tv.cctv.com',
    hostname: 'tv.cctv.com',
    protocol: 'https:',
    origin: 'https://tv.cctv.com',
    pathname: '/live/cctv1/'
  };
  g.document = {
    currentScript: { src: 'https://js.player.cntv.cn/creator/live.worker.js' },
    location: g.location,
    cookie: '',
    URL: g.location.href
  };
  g.navigator = { userAgent: 'Mozilla/5.0 Chrome/131.0.0.0 Safari/537.36', languages: ['zh-CN'] };

  var B64 = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/';
  g.btoa = function (s) {
    s = String(s);
    var out = '';
    for (var i = 0; i < s.length; i += 3) {
      var a = s.charCodeAt(i), b = i + 1 < s.length ? s.charCodeAt(i + 1) : NaN, c = i + 2 < s.length ? s.charCodeAt(i + 2) : NaN;
      if (a > 255 || b > 255 || c > 255) throw new Error('InvalidCharacterError');
      var n = (a << 16) | ((b || 0) << 8) | (c || 0);
      out += B64[(n >> 18) & 63] + B64[(n >> 12) & 63] + (isNaN(b) ? '=' : B64[(n >> 6) & 63]) + (isNaN(c) ? '=' : B64[n & 63]);
    }
    return out;
  };
  g.atob = function (s) {
    s = String(s).replace(/[\t\n\f\r ]/g, '');
    if (s.length % 4 === 0) s = s.replace(/==?$/, '');
    if (s.length % 4 === 1) throw new Error('InvalidCharacterError');
    var out = '', bits = 0, acc = 0;
    for (var i = 0; i < s.length; i++) {
      var v = B64.indexOf(s[i]);
      if (v < 0) throw new Error('InvalidCharacterError');
      acc = (acc << 6) | v; bits += 6;
      if (bits >= 8) { bits -= 8; out += String.fromCharCode((acc >> bits) & 255); }
    }
    return out;
  };

  var store = new Map();
  var db = {
    objectStoreNames: { contains: function () { return true; } },
    createObjectStore: function () { return {}; },
    transaction: function () {
      return { objectStore: function () {
        return {
          get: function (k) { var r = {}; setTimeout(function () { r.result = store.get(k); r.onsuccess && r.onsuccess({ target: r }); }, 0); return r; },
          put: function (v, k) { store.set(k, v); var r = {}; setTimeout(function () { r.onsuccess && r.onsuccess({ target: r }); }, 0); return r; },
          delete: function (k) { store.delete(k); var r = {}; setTimeout(function () { r.onsuccess && r.onsuccess({ target: r }); }, 0); return r; },
        };
      } };
    },
  };
  g.indexedDB = { open: function () { var req = {}; setTimeout(function () { req.result = db; req.onsuccess && req.onsuccess({ target: req }); }, 0); return req; } };

  g.XMLHttpRequest = class {
    constructor() { this.headers = {}; this.readyState = 0; this.status = 0; }
    open(m, u, async) { this.method = m; this.url = u; this.async = async; }
    setRequestHeader(k, v) {}
    overrideMimeType() {}
    send(body) {
      var self = this;
      var done = function () {
        var buf = __readFile(String(self.url));
        self.status = buf ? 200 : 404; self.readyState = 4; self.statusText = buf ? 'OK' : 'Not Found';
        self.response = buf || new ArrayBuffer(0);
        self.responseText = '';
        self.onload && self.onload({});
      };
      if (this.async === false) done(); else setTimeout(done, 0);
    }
  };

  class Memory {
    constructor(desc) {
      desc = desc || {};
      var r = __wasmNewMemory(desc.initial | 0, desc.maximum === undefined ? -1 : (desc.maximum | 0));
      this.__id = r[0];
      this.buffer = r[1];
    }
    grow(n) { throw new Error('Memory.grow not supported in sandbox'); }
  }
  class Table {
    constructor(desc) { this.__desc = desc || {}; this.length = (desc && desc.initial) | 0; }
    get(i) { throw new Error('Table.get not supported'); }
    set(i, v) { throw new Error('Table.set not supported'); }
  }
  function instantiate(src, imports) {
    try {
      var flat = [];
      imports = imports || {};
      for (var mod of Object.keys(imports)) {
        var o = imports[mod];
        for (var name of Object.keys(o)) flat.push(mod, name, o[name]);
      }
      var res = __wasmInstantiate(src, flat);
      return Promise.resolve(res);
    } catch (e) {
      return Promise.reject(e);
    }
  }
  g.WebAssembly = { Memory: Memory, Table: Table, instantiate: instantiate };
})();
`
