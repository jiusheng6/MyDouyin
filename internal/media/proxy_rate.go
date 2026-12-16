package media

import (
	"sync"
	"time"
)

// Use a short rolling window so opening the panel does not reset the speed.
// Only upstream response bytes count, never loopback reads or cache hits.
const rateBucket = 250 * time.Millisecond

type transferMeter struct {
	start   time.Time
	mu      sync.Mutex
	samples [16]struct {
		slot  int64
		bytes int64
	}
}

func (m *transferMeter) add(now time.Time, n int) {
	if n <= 0 {
		return
	}
	slot := int64(now.Sub(m.start) / rateBucket)
	if slot < 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s := &m.samples[slot%int64(len(m.samples))]
	if s.slot != slot {
		s.slot, s.bytes = slot, 0
	}
	s.bytes += int64(n)
}

func (m *transferMeter) rate(now time.Time) (float64, bool) {
	elapsed := now.Sub(m.start)
	if elapsed < rateBucket {
		return 0, false
	}
	slot := int64(elapsed / rateBucket)
	oldest := max(0, slot-int64(len(m.samples))+1)
	m.mu.Lock()
	defer m.mu.Unlock()
	var total int64
	for _, s := range m.samples {
		if s.slot >= oldest && s.slot <= slot {
			total += s.bytes
		}
	}
	return float64(total) / (elapsed - time.Duration(oldest)*rateBucket).Seconds(), true
}
