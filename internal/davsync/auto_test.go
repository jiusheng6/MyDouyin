package davsync

import (
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

// A burst of changes makes one sync, a failure waits ever longer but for the
// app coming back, and a server asking to wait gets its time.
func TestAutoPacesSyncs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		var at []time.Duration
		var fail error
		a := NewAuto(func() error { at = append(at, time.Since(start)); return fail })
		ran := func(after time.Duration, want ...time.Duration) {
			t.Helper()
			time.Sleep(after)
			synctest.Wait()
			if len(at) != len(want) {
				t.Fatalf("synced at %v, want %v", at, want)
			}
			for i := range want {
				if at[i] != want[i] {
					t.Fatalf("synced at %v, want %v", at, want)
				}
			}
			start, at = time.Now(), nil
		}
		a.Changed()
		ran(time.Hour) // off
		a.SetOn(true, 0)
		ran(0, 0)
		for range 100 {
			a.Changed()
		}
		ran(autoGap, autoGap)
		ran(autoPoll, autoPoll)

		fail = errors.New("offline")
		ran(autoPoll+autoGap, autoPoll, autoPoll+autoGap)
		a.Resumed()
		ran(time.Second, time.Second)
		fail = &ThrottledError{Wait: 20 * time.Minute}
		a.Resumed()
		ran(time.Second, time.Second)
		a.Resumed()
		a.Changed()
		ran(20*time.Minute - time.Second)
		a.SetOn(false, 0)
		ran(time.Hour)
	})
}
