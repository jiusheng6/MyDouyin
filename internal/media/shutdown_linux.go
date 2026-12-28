//go:build linux && !android && !mydouyin_web

package media

import (
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
)

// closing counts the players whose pipelines are still being taken down.
var closing sync.WaitGroup

// closePlayer silences vp and takes it from the UI at once, then takes its
// GStreamer pipeline down in the background, which can hold the caller for a
// moment. Call it on the main thread, as vp's other methods.
func closePlayer(vp *ui.VideoPlayer) {
	vp.Pause()
	if closeEngine := vp.Detach(); closeEngine != nil {
		closing.Go(closeEngine)
	}
}

// ShutdownPlayback waits up to timeout for the players closed before the
// process exits, and reports whether all of them were done.
func ShutdownPlayback(timeout time.Duration) bool {
	done := make(chan struct{})
	go func() {
		closing.Wait()
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-time.After(timeout):
		return false
	}
}
