package core

import (
	"sync"
	"time"
)

// pluginAuthGrace keeps a plugin's last successful sign-in probe across a
// probe that failed with an error. Cloudflare clearance depends on the
// visitor's device and on ongoing behaviour checks (Precursor), so a probe
// that could not be answered does not mean the imported cookies stopped
// working. An explicit signed_in:false answer clears it at once, as does an
// explicit logout; generation keeps a probe that started before the logout
// from writing its old answer back.
const pluginAuthGraceWindow = 2 * time.Minute

type pluginAuthGrace struct {
	mu    sync.Mutex
	gen   uint64
	until time.Time
}

// snapshot is the generation a probe starts in.
func (g *pluginAuthGrace) snapshot() uint64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.gen
}

// cache records a successful probe if no logout or explicit sign-out happened
// since it started.
func (g *pluginAuthGrace) cache(gen uint64, now time.Time) {
	g.mu.Lock()
	if gen == g.gen {
		g.until = now.Add(pluginAuthGraceWindow)
	}
	g.mu.Unlock()
}

// invalidate clears the grace after an explicit signed_in:false answer, and
// makes probes already in flight unable to write an older answer back.
func (g *pluginAuthGrace) invalidate(gen uint64) {
	g.mu.Lock()
	if gen == g.gen {
		g.gen++
		g.until = time.Time{}
	}
	g.mu.Unlock()
}

// active reports whether a successful sign-in from this generation still
// stands, for a probe that could not answer.
func (g *pluginAuthGrace) active(gen uint64, now time.Time) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return gen == g.gen && now.Before(g.until)
}

// clear drops the grace at an explicit logout, in flight probes included.
func (g *pluginAuthGrace) clear() {
	g.mu.Lock()
	g.gen++
	g.until = time.Time{}
	g.mu.Unlock()
}
