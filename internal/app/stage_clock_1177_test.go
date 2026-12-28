package app

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStageClockFormatCombinations(t *testing.T) {
	t.Parallel()
	ts := time.Date(2026, 7, 15, 9, 5, 42, 0, time.UTC)
	cases := []struct {
		showDate, hideYear, showSeconds bool
		want                            string
	}{
		{false, false, false, "09:05"},
		{false, false, true, "09:05:42"},
		{false, true, false, "09:05"},
		{true, false, false, "2026-07-15 09:05"},
		{true, false, true, "2026-07-15 09:05:42"},
		{true, true, false, "07-15 09:05"},
		{true, true, true, "07-15 09:05:42"},
	}
	for _, tc := range cases {
		if got := stageClockFormat(ts, tc.showDate, tc.hideYear, tc.showSeconds); got != tc.want {
			t.Errorf("format(date=%v, hideYear=%v, sec=%v) = %q, want %q", tc.showDate, tc.hideYear, tc.showSeconds, got, tc.want)
		}
	}
}

func TestStageClockTimezoneConversionAndWindowsFallback(t *testing.T) {
	// Fixed winter instant (2026-01-15 12:30:45 UTC) so DST offsets are standard.
	base := time.Date(2026, 1, 15, 12, 30, 45, 0, time.UTC)

	if parseStageClockTZ("") != "Asia/Shanghai" || parseStageClockTZ("unknown/tz") != "Asia/Shanghai" {
		t.Fatalf("default TZ = %q", parseStageClockTZ(""))
	}
	if got := base.In(resolveStageClockLocation("Asia/Shanghai")).Format("15:04:05"); got != "20:30:45" {
		t.Fatalf("Beijing time = %q, want 20:30:45", got)
	}
	if got := base.In(resolveStageClockLocation("Asia/Tokyo")).Format("15:04:05"); got != "21:30:45" {
		t.Fatalf("Tokyo time = %q, want 21:30:45", got)
	}
	if got := base.In(resolveStageClockLocation("America/New_York")).Format("15:04:05"); got != "07:30:45" {
		t.Fatalf("New York time = %q, want 07:30:45", got)
	}
	if resolveStageClockLocation(stageClockTZLocal) != time.Local {
		t.Fatal("local timezone did not resolve to time.Local")
	}

	// Simulate Windows environment where LoadLocation fails (missing tzdata).
	origLoad := stageClockLoadLocFn
	stageClockLocMu.Lock()
	origCache := stageClockLocCache
	stageClockLocCache = map[string]*time.Location{}
	stageClockLocMu.Unlock()
	stageClockLoadLocFn = func(string) (*time.Location, error) { return nil, errors.New("tzdata missing") }
	t.Cleanup(func() {
		stageClockLoadLocFn = origLoad
		stageClockLocMu.Lock()
		stageClockLocCache = origCache
		stageClockLocMu.Unlock()
	})

	if got := base.In(resolveStageClockLocation("Asia/Shanghai")).Format("15:04"); got != "20:30" {
		t.Fatalf("fallback Beijing = %q, want 20:30", got)
	}
	if got := base.In(resolveStageClockLocation("Asia/Tokyo")).Format("15:04"); got != "21:30" {
		t.Fatalf("fallback Tokyo = %q, want 21:30", got)
	}
	if got := base.In(resolveStageClockLocation("America/New_York")).Format("15:04"); got != "07:30" {
		t.Fatalf("fallback New York = %q, want 07:30", got)
	}
}

func TestStageClockTickIntervalAndOverlaySeconds(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 7, 15, 9, 5, 12, 250_000_000, time.UTC)
	if d := stageClockNextTick(now, false); d != 47*time.Second+750*time.Millisecond {
		t.Fatalf("minute tick = %v, want 47.75s", d)
	}
	if d := stageClockNextTick(now, true); d != 750*time.Millisecond {
		t.Fatalf("second tick = %v, want 750ms", d)
	}

	// Render overlay with seconds + date + hideYear + Tokyo TZ and verify 1s cadence updates text.
	a := withRoots(&app{
		pages:              []*page{stub("推荐", 2)},
		stageClock:         stageClockAlways,
		stageClockSeconds:  true,
		stageClockDate:     true,
		stageClockHideYear: true,
		stageClockTZ:       "Asia/Tokyo",
	})
	tt := newTester(a)
	tt.Frame()
	want1 := tt.Now().In(resolveStageClockLocation("Asia/Tokyo")).Format("01-02 15:04:05")
	if !tt.HasText(want1) {
		t.Fatalf("expected %q in overlay, got %q", want1, tt.Texts())
	}
	tt.Advance(time.Second)
	tt.Frame()
	want2 := tt.Now().In(resolveStageClockLocation("Asia/Tokyo")).Format("01-02 15:04:05")
	if want2 == want1 || !tt.HasText(want2) {
		t.Fatalf("after 1s expected %q (was %q), got %q", want2, want1, tt.Texts())
	}
}

func TestStageClockEnhancedSettingsPersistAndSubOptions(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.loadSettings(file)
	if a.stageClockTZ != stageClockTZDefault {
		t.Fatalf("fresh loadSettings stageClockTZ = %q, want %q", a.stageClockTZ, stageClockTZDefault)
	}
	tt := newTester(a)
	a.openSettings(settingsWatch)
	tt.Frame()
	if tt.HasText("精确到秒") || tt.HasText("显示日期") || tt.HasText("地区 / 时区") {
		t.Fatal("clock sub-options must stay hidden when stageClock is off")
	}

	tvClickScrolled(t, a, tt, "始终显示")
	tt.Frame()
	if !tt.HasText("精确到秒") || !tt.HasText("显示日期") || !tt.HasText("地区 / 时区") {
		t.Fatalf("clock sub-options missing when enabled: %q", tt.Texts())
	}
	if tt.HasText("隐藏年份") {
		t.Fatal("隐藏年份 should stay hidden while 显示日期 is off")
	}

	tvClickScrolled(t, a, tt, "精确到秒开关")
	tvClickScrolled(t, a, tt, "显示日期开关")
	tt.Frame()
	if !a.stageClockSeconds || !a.stageClockDate || !tt.HasText("隐藏年份") {
		t.Fatalf("toggles failed: sec=%v date=%v texts=%q", a.stageClockSeconds, a.stageClockDate, tt.Texts())
	}
	tvClickScrolled(t, a, tt, "隐藏年份开关")
	a.stageClockTZ = "Asia/Tokyo"
	tt.Frame()

	flushTestSettings(t, a)
	raw, err := os.ReadFile(file)
	var saved settings
	if err != nil || json.Unmarshal(raw, &saved) != nil {
		t.Fatalf("read saved settings: %v", err)
	}
	if !saved.StageClockSeconds || !saved.StageClockDate || !saved.StageClockHideYear || saved.StageClockTZ != "Asia/Tokyo" {
		t.Fatalf("saved = %+v", saved)
	}

	next := &app{}
	next.loadSettings(file)
	if !next.stageClockSeconds || !next.stageClockDate || !next.stageClockHideYear || next.stageClockTZ != "Asia/Tokyo" {
		t.Fatalf("reloaded = sec:%v date:%v hideYear:%v tz:%q", next.stageClockSeconds, next.stageClockDate, next.stageClockHideYear, next.stageClockTZ)
	}
}
