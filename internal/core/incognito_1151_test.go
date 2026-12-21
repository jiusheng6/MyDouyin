package core

import (
	"testing"
)

// 无痕模式 (#1151): plays leave no record and 继续观看 lists nothing, across a
// restart too; turned off, what was there before comes back untouched.
func TestIncognitoStopsAndHidesHistoryUntilTurnedOff(t *testing.T) {
	data, cache := t.TempDir(), t.TempDir()
	start := func() *Core {
		c, err := Start(data, cache, Config{})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	history := func(c *Core) []MediaCard {
		var h struct{ Items []MediaCard }
		call(t, c, "GET", "/api/v1/hub/history", nil, &h)
		return h.Items
	}
	before := MediaCard{Source: ModeBili, ID: "BV1before", Title: "开无痕前"}
	during := MediaCard{Source: ModeBili, ID: "BV1during", Title: "无痕时看的"}

	c := start()
	call(t, c, "POST", "/api/v1/play/progress", ProgressReport{Card: before, PositionSec: 100, DurationSec: 600}, nil)
	var s settingsResponse
	if status := call(t, c, "PUT", "/api/v1/settings", map[string]bool{"incognito": true}, &s); status != 200 || !s.Incognito {
		t.Fatalf("PUT incognito: HTTP %d, %+v", status, s.Settings)
	}
	if status := call(t, c, "POST", "/api/v1/play/progress", ProgressReport{Card: during, PositionSec: 50, DurationSec: 600}, nil); status != 200 {
		t.Fatalf("progress while incognito: HTTP %d", status)
	}
	call(t, c, "POST", "/api/v1/play/progress", ProgressReport{Card: before, PositionSec: 300, DurationSec: 600}, nil)
	if got := history(c); len(got) != 0 {
		t.Fatalf("继续观看 while incognito = %+v", got)
	}
	c.Stop()

	c = start()
	defer c.Stop()
	if got := history(c); len(got) != 0 {
		t.Fatalf("继续观看 after a restart while incognito = %+v", got)
	}
	call(t, c, "PUT", "/api/v1/settings", map[string]bool{"incognito": false}, nil)
	got := history(c)
	if len(got) != 1 || got[0].ID != before.ID || got[0].ProgressSec != 100 {
		t.Fatalf("继续观看 after incognito = %+v, want only %s at 100s", got, before.ID)
	}
	call(t, c, "POST", "/api/v1/play/progress", ProgressReport{Card: during, PositionSec: 50, DurationSec: 600}, nil)
	if got := history(c); len(got) != 2 || got[0].ID != during.ID {
		t.Fatalf("继续观看 records again after incognito: %+v", got)
	}
}
