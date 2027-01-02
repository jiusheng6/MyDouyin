//go:build windows

package media

import (
	"testing"
	"time"
)

// #2033: B 站's 仅音频 seeks the sound to where the picture was as soon as it
// opens. It plays from there at once, however far that is.
func TestWindowsAudioOnlyPlaysFromWhereTheVideoWas2033(t *testing.T) {
	cdn := newSoundCDN(t, synthSoundFile(60), true)
	m, err := OpenAudio(t.Context(), cdn.URL+"/a.m4s", StreamOptions{Client: cdn.Client()})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	const from = 250 * time.Second
	start := time.Now()
	m.Seek(from)
	m.Play()
	for m.Position() < from+200*time.Millisecond {
		if time.Since(start) > 3*time.Second {
			t.Fatalf("silent for 3 s after the seek: at %v, %d requests to the CDN", m.Position(), len(cdn.asked()))
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Logf("sound %v after the seek, %d requests to the CDN", time.Since(start).Round(time.Millisecond), len(cdn.asked()))
	if d := m.Duration(); d < 307*time.Second || d > 308*time.Second {
		t.Fatalf("duration %v, want 307.2 s", d)
	}
}
