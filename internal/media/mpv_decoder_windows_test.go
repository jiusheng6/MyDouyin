package media

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"
	"unsafe"
)

func TestMPVDecoderPolicy(t *testing.T) {
	for _, software := range []bool{true, false} {
		source := mpvSource{softwareOnly: software}
		want := "auto-copy"
		if software {
			want = "no"
		}
		if got := source.options(false)["hwdec"]; got != want {
			t.Errorf("software=%t: hwdec=%q, want %q", software, got, want)
		}
		if opts := source.options(true); opts["vid"] != "no" || opts["hwdec"] != "" {
			t.Errorf("changed audio options: %v", opts)
		}
	}
}

func TestMPVDecoderObservation(t *testing.T) {
	s := &mpvSession{}
	for _, tc := range []struct{ sent, want string }{
		{"d3d11va-copy", "d3d11va-copy"},
		{"no", "no"}, // automatic fallback to software
		{"", ""},     // MPV_FORMAT_NONE clears the previous result
		{"nvdec-copy", "nvdec-copy"},
		{"https://example.invalid/file", ""},
		{"invalid\nfield", ""},
	} {
		var prop mpvProperty
		buf := append([]byte(tc.sent), 0)
		if tc.sent != "" {
			name := &buf[0]
			prop = mpvProperty{format: mpvString, data: unsafe.Pointer(&name)}
		}
		if err := s.handle(&mpvEvent{id: 22, tag: mpvHWDec, data: unsafe.Pointer(&prop)}); err != nil {
			t.Fatal(err)
		}
		buf[0] = 'x' // the event's storage belongs to libmpv
		p := &MPVPlayer{status: s.state}
		var stats PlaybackStats
		p.fillStats(&stats)
		if stats.Decoder != tc.want || p.Decoder() != tc.want {
			t.Errorf("event %q: stats=%q decoder=%q", tc.sent, stats.Decoder, p.Decoder())
		}
	}
}

// Exercise the real worker with a fake native context, including a blocked
// destroy. No driver, media file, browser, or network connection is involved.
func TestMPVWorkerRelease(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		oldAPI, group, sink := mpvLibrary, playback, mpvDiagnosticSink.Load()
		defer func() {
			mpvLibrary, playback = oldAPI, group
			mpvDiagnosticSink.Store(sink)
		}()
		playback = newPlaybackGroup()
		defer SetMPVSoftwareOnly(MPVSoftwareOnly())
		SetMPVSoftwareOnly(true)
		var log strings.Builder
		SetMPVDiagnosticSink(func(v string) { log.WriteString(v + "\n") })
		release := make(chan struct{})
		events := []mpvEvent{{id: 8}, {id: 21}}
		var hwdec string
		var observed, freed, destroying bool
		api := &mpvAPI{
			create:  func() uintptr { return 1 },
			init:    func(uintptr) int32 { return 0 },
			destroy: func(uintptr) { destroying = freed; <-release },
			option: func(_ uintptr, k, v string) int32 {
				if k == "hwdec" {
					hwdec = v
				}
				return 0
			},
			observe: func(_ uintptr, id uint64, k string, kind int32) int32 {
				if id == mpvHWDec && k == "hwdec-current" && kind == mpvString {
					observed = true
				}
				return 0
			},
			command:      func(uintptr, uint64, **byte) int32 { return 0 },
			renderCreate: func(p *uintptr, _ uintptr, _ *mpvParam) int32 { *p = 2; return 0 },
			renderFree:   func(uintptr) { freed = true },
			renderUpdate: func(uintptr) uint64 { return 1 },
			renderFrame:  func(uintptr, *mpvParam) int32 { return 0 },
			get:          func(_ uintptr, _ string, _ int32, p unsafe.Pointer) int32 { *(*int64)(p) = 2; return 0 },
			event: func(uintptr, float64) *mpvEvent {
				if len(events) == 0 {
					return nil
				}
				ev := &events[0]
				events = events[1:]
				return ev
			},
		}
		mpvLibrary = func() *mpvAPI { return api }
		initial, closing := MPVSessionCounts()
		check := func(a, c int) {
			t.Helper()
			if x, y := MPVSessionCounts(); x != initial+a || y != closing+c {
				t.Errorf("sessions=%d/%d, expected %d/%d", x, y, initial+a, closing+c)
			}
		}
		p, err := openMPV(t.Context(), "private-path", false, mpvSource{})
		if err != nil {
			close(release)
			t.Fatal(err)
		}
		SetMPVSoftwareOnly(false)
		check(1, 0)
		if hwdec != "no" || !observed || !p.SoftwareOnly() || p.Decoder() != "" {
			t.Error("did not capture policy, observe backend or preserve unknown status")
		}
		p.Seek(time.Second)
		synctest.Wait()
		time.Sleep(31 * time.Second)
		p.Close()
		p.Close()
		synctest.Wait()
		check(1, 1)
		if !destroying || p.next != nil || p.CurrentImage() != nil || p.spare != nil || p.bitmap != nil {
			t.Error("expected released frames and native destroy still in progress")
		}
		time.Sleep(2 * mpvSlowClose)
		synctest.Wait()
		check(1, 1)
		close(release)
		<-p.done
		check(0, 0)
		if p.life.watch != nil || strings.Contains(log.String(), "private-path") {
			t.Error("retained watchdog or leaked path")
		}
		for _, event := range []string{" open ", " first_frame ", " sample ", " seek ", " release_pending ", " released "} {
			if strings.Count(log.String(), event) != 1 {
				t.Errorf("expected one %q, got %s", event, log.String())
			}
		}
		// A decoder can fail on its own. Publish that error immediately,
		// before destroy returns, and cancel the watchdog on a quick exit.
		log.Reset()
		release = make(chan struct{})
		events = []mpvEvent{{id: 8}, {id: 21}}
		p, err = openMPV(t.Context(), "private-path", false, mpvSource{})
		if err != nil {
			close(release)
			t.Fatal(err)
		}
		synctest.Wait()
		backend := []byte("nvdec-copy\x00")
		name := &backend[0]
		prop := mpvProperty{format: mpvString, data: unsafe.Pointer(&name)}
		events = []mpvEvent{{id: 22, tag: mpvHWDec, data: unsafe.Pointer(&prop)}}
		time.Sleep(time.Second)
		synctest.Wait()
		if hwdec != "auto-copy" || p.SoftwareOnly() || p.Decoder() != "nvdec-copy" || !strings.Contains(log.String(), " decoder_change ") {
			t.Errorf("missing hardware observation: %s", log.String())
		}
		events = []mpvEvent{{id: 1}}
		time.Sleep(time.Second)
		synctest.Wait()
		check(1, 1)
		if p.Err() == nil || p.Ready() || p.Decoder() != "" || p.next != nil {
			t.Error("decoder failure was not published before cleanup")
		}
		close(release)
		<-p.done
		p.Close()
		time.Sleep(2 * mpvSlowClose)
		synctest.Wait()
		if p.life.watch != nil || strings.Contains(log.String(), " release_pending ") {
			t.Error("watchdog fired after cleanup")
		}
		check(0, 0)
		api.create = func() uintptr { return 0 }
		if _, err := openMPV(t.Context(), "private-path", false, mpvSource{}); err == nil {
			t.Error("expected creation failure")
		}
		synctest.Wait()
		check(0, 0)
	})
}
