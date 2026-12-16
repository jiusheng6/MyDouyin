//go:build windows || (darwin && !ios) || (linux && !android && !mydouyin_web)

package media

import (
	"fmt"
	"sync/atomic"
)

var mpvDiagnosticSink atomic.Pointer[func(string)]

// SetMPVDiagnosticSink installs a nonblocking receiver for technical events.
// Pass nil to disable it. Never include a source path, URL or header.
func SetMPVDiagnosticSink(sink func(string)) {
	if sink == nil {
		mpvDiagnosticSink.Store(nil)
		return
	}
	mpvDiagnosticSink.Store(&sink)
}

func mpvDiagf(format string, args ...any) {
	if fn := mpvDiagnosticSink.Load(); fn != nil {
		(*fn)(fmt.Sprintf(format, args...))
	}
}
