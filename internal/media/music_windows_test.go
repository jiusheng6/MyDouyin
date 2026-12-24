//go:build windows

package media

import (
	"context"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"
)

// Inspect the controls queued for the worker without requiring a DLL,
// a sound device, or a video window.
func pausedMusicPlayer() *MPVPlayer {
	return &MPVPlayer{
		wake:   make(chan struct{}, 1),
		want:   mpvControls{paused: true, muted: true, volume: 1, speed: 1},
		status: mpvStatus{ready: true, duration: 10 * time.Second},
	}
}

func TestWindowsMPVMusicLoopRange(t *testing.T) {
	for _, tc := range []struct {
		name                           string
		start, end, wantStart, wantEnd time.Duration
	}{
		{"excerpt", 2, 6, 2, 6},
		{"negative start", -2, 6, 0, 6},
		{"to end", 2, 0, 2, 10},
		{"reversed", 2, 1, 2, 10},
		{"beyond end", 2, 12, 2, 10},
		{"past track", 10, 12, 0, 0},
		{"whole track", 0, 10, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			vp := pausedMusicPlayer()
			opts := StreamOptions{Loudness: NewLoudnessMeta(-14, 0)}
			m := newMPVMusic(vp, opts, true, true, tc.start*time.Second, tc.end*time.Second)
			defer m.Close()
			c := vp.want
			if m.Playing() || c.muted || !c.loop || c.start != tc.wantStart*time.Second || c.end != tc.wantEnd*time.Second {
				t.Fatalf("initial controls: %+v", c)
			}
			if c.seek != c.start || (c.seekID != 0) != (c.start > 0) {
				t.Fatalf("wrong initial seek: %+v", c)
			}
			m.Play()
			if !m.Playing() || !vp.want.loop || vp.want.start != c.start || vp.want.end != c.end {
				t.Fatalf("Play changed the loop: %+v", vp.want)
			}
			m.Pause()
			if m.Playing() {
				t.Fatal("still playing after Pause")
			}
		})
	}
}

func TestWindowsMPVAudioControlsAndClose(t *testing.T) {
	vp := pausedMusicPlayer()
	opts := StreamOptions{Loudness: NewLoudnessMeta(-8, 0), LoudnessNorm: true}
	releases := 0
	m, err := trackMusic(t.Context(), newMPVMusic(vp, opts, true, false, 0, 0), func() { releases++ })
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if m.Playing() || m.Ended() || vp.want.loop || m.Duration() != 10*time.Second {
		t.Fatalf("initial controls: %+v", vp.want)
	}
	m.SetVolume(0.5)
	if !(vp.want.volume > 0 && vp.want.volume < 0.5) {
		t.Fatalf("normalization did not reduce loud audio: %g", vp.want.volume)
	}
	m.SetLoudnessNorm(false)
	m.SetMuted(true)
	m.SetSpeed(1.75)
	m.Play()
	m.SetSpeed(math.NaN())
	if !m.Playing() || !vp.want.muted || vp.want.volume != 0.5 || vp.want.speed != 1.75 {
		t.Fatalf("playback controls: %+v", vp.want)
	}
	m.SetMuted(false)
	m.Seek(3 * time.Second)
	if vp.want.muted || vp.want.volume != 0.5 || vp.want.seek != 3*time.Second {
		t.Fatalf("unmute and seek: %+v", vp.want)
	}
	vp.status.ended = true
	if !m.Ended() || m.Playing() {
		t.Fatal("standalone audio did not report EOF")
	}
	vp.status.err = errors.New("audio output failed")
	if m.Err() != vp.status.err {
		t.Fatal("audio error not forwarded")
	}
	m.Close()
	m.Close()
	m.group.mu.Lock()
	_, active := m.group.active[m]
	m.group.mu.Unlock()
	if active || releases != 1 || !vp.closed {
		t.Fatalf("after close: active=%t releases=%d closed=%t", active, releases, vp.closed)
	}
}

func TestWindowsMPVMusicLateDurationAndShutdown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		isolatePlayback(t)
		vp := pausedMusicPlayer()
		vp.status.duration = 0
		player := newMPVMusic(vp, StreamOptions{}, true, true, 2*time.Second, 0)
		released := false
		m, err := trackMusic(t.Context(), player, func() { released = true })
		if err != nil {
			t.Fatal(err)
		}
		defer m.Close()
		synctest.Wait()
		vp.mu.Lock()
		vp.status.duration = 9 * time.Second
		vp.mu.Unlock()
		time.Sleep(2 * meterEvery)
		synctest.Wait()
		if vp.want.start != 2*time.Second || vp.want.end != 9*time.Second || vp.want.seekID != 1 {
			t.Fatalf("late duration did not complete the loop: %+v", vp.want)
		}
		if !ShutdownPlayback(time.Second) || !released || !vp.closed {
			t.Fatal("shutdown left the audio worker or route alive")
		}
	})
}

func TestWindowsMPVAudioCanceledAfterOpen(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	vp := pausedMusicPlayer()
	player := newMPVMusic(vp, StreamOptions{Loudness: NewLoudnessMeta(-14, 0)}, false, false, 0, 0)
	cancel()
	releases := 0
	m, err := trackMusic(ctx, player, func() { releases++ })
	if m != nil || !errors.Is(err, context.Canceled) || releases != 1 || !vp.closed {
		t.Fatalf("canceled open: player=%v err=%v releases=%d closed=%t", m, err, releases, vp.closed)
	}
}

func TestWindowsMPVAudioProxy(t *testing.T) {
	if !MPVEnabled() {
		t.Skip("requires the bundled libmpv")
	}
	dir := t.TempDir()
	writeFloatWAV(t, filepath.Join(dir, "silent.wav"), make([]float32, 2*testRate))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Referer") != "https://example.test/" {
			http.Error(w, "missing referer", http.StatusForbidden)
			return
		}
		http.ServeFile(w, r, filepath.Join(dir, "silent.wav"))
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	m, err := OpenAudio(ctx, srv.URL+"/silent.wav", StreamOptions{Headers: map[string]string{"Referer": "https://example.test/"}})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if _, ok := m.musicBackend.(*mpvMusic); !ok || m.Playing() {
		t.Fatalf("expected paused libmpv audio, got %T playing=%t", m.musicBackend, m.Playing())
	}
}
