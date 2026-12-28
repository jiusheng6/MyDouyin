package plugin

import (
	"sync"

	"github.com/MoeForge/moejs"
)

var warmSharedIntrinsicsOnce sync.Once

// WarmSharedIntrinsics pre-materializes moejs's deferred shared-template
// intrinsic groups while the process-wide shared shape count is near zero.
// Workaround for https://github.com/MoeForge/moejs/issues/35 where triggering
// buildLateGroup after sharedShapeCount reaches maxSharedShapes causes
// (*Shape).addProperty -> (*Realm).localize infinite recursion.
func WarmSharedIntrinsics() {
	warmSharedIntrinsicsOnce.Do(func() {
		sc, err := moejs.CompileScript("moejs_warmup.js", `void [
			Symbol, Map, Set, WeakMap, WeakSet, WeakRef, AggregateError,
			structuredClone, BigInt, Promise, queueMicrotask, Proxy,
			ArrayBuffer, SharedArrayBuffer, DataView,
			Int8Array, Uint8Array, Uint8ClampedArray,
			Int16Array, Uint16Array, Int32Array, Uint32Array,
			Float16Array, Float32Array, Float64Array,
			BigInt64Array, BigUint64Array, Atomics,
			TextEncoder, TextDecoder, eval, Intl
		];`)
		if err != nil {
			return
		}
		rt := moejs.NewRuntime(moejs.Options{})
		_, _ = rt.RunScript(sc)
	})
}
