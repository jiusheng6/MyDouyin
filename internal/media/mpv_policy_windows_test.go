package media

import (
	"context"
	"errors"
	"testing"
)

func TestMPVSoftwareRejectsSystemRoute(t *testing.T) {
	released := 0
	_, err := openVideoRoute(t.Context(), "", "", func() { released++ }, true, StreamOptions{}, false, true)
	if released != 1 || !errors.Is(err, errSoftwareDecoderUnavailable) {
		t.Fatalf("missing runtime: released %d, err %v", released, err)
	}

	prev := mpvLibrary
	mpvLibrary = func() *mpvAPI { return nil }
	defer func() { mpvLibrary = prev }()
	released = 0
	_, err = openVideoRoute(t.Context(), "", "", func() { released++ }, true, StreamOptions{}, true, true)
	if released != 1 || err == nil {
		t.Fatalf("open failure: released %d, err %v", released, err)
	}

	defer SetMPVSoftwareOnly(MPVSoftwareOnly())
	SetMPVSoftwareOnly(true)
	_, err = OpenVideoWithOptions(context.Background(), "https://example.invalid/test.mp4", StreamOptions{SourceReader: true})
	if !errors.Is(err, errSoftwareDecoderUnavailable) {
		t.Fatalf("SourceReader retry ignored software-only preference: %v", err)
	}
}

func TestMPVRedrawOnlyDroppedFirstFrame(t *testing.T) {
	pending := uint64(0)
	s := &mpvSession{
		mpvAPI: &mpvAPI{renderUpdate: func(uintptr) uint64 { return pending }},
		p:      &MPVPlayer{life: &mpvLifetime{}},
	}
	s.loaded, s.restarted = true, true
	s.state.width, s.state.height = 3840, 2160
	if s.needsFrame() {
		t.Fatal("cannot synthesize a frame before the VO has presented one")
	}
	s.state.voDrops = 2
	s.restarted = false
	if s.needsFrame() {
		t.Fatal("decoding has not started")
	}
	s.restarted = true
	if !s.needsFrame() {
		t.Fatal("paused startup would wait forever after dropping its first frame")
	}
	s.state.pictures++
	if s.needsFrame() {
		t.Fatal("do not repeatedly redraw a paused picture")
	}
	pending = 1
	if !s.needsFrame() {
		t.Fatal("normal frame notification ignored")
	}
}
