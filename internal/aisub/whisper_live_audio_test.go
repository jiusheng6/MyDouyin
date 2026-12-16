package aisub

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"douyin/internal/media"
)

func TestWhisperLiveAudioBoundary(t *testing.T) {
	for _, path := range []string{
		"https://example.invalid/music.ogg", "http://127.0.0.1/audio.mp3", "file://server/share/a.ogg",
		"C:audio.ogg", "a.opus", "C:/list.m3u8", "C:/list.ffconcat", "C:/clip:stream.ogg",
		"C:/NUL.ogg", "C:/../track.mp3", "//host/share/a.webm", "//?/C:/a.ogg", "//./pipe/a.mp3",
	} {
		if format := whisperLiveDemuxer(path); format != "" {
			t.Errorf("unexpected demuxer %q for %q", format, path)
		}
	}
	if LocalSupported() {
		for path, want := range map[string]string{
			"C:/音频/声音.OGG": "ogg", "D:/a.opus": "ogg", "C:/a.webm": "matroska", "C:/a.m4a": "mov",
		} {
			if format := whisperLiveDemuxer(path); format != want {
				t.Errorf("demuxer for %q = %q, want %q", path, format, want)
			}
		}
	}
	pcm := make(whisperLivePCM, 0, 4)
	if n, err := pcm.Write([]byte{1, 2}); n != 2 || err != nil {
		t.Fatal(n, err)
	}
	if _, err := pcm.Write([]byte{3, 4, 5}); !errors.Is(err, io.ErrShortWrite) || len(pcm) != 2 {
		t.Fatal("decoder exceeded requested sample count")
	}
}

func TestWhisperLiveAudioExcludesLiveAndEncryptedSources(t *testing.T) {
	cfg := Config{LocalASR: true, WhisperModel: WhisperLiveID, WhisperLiveDir: t.TempDir()}
	native := &media.SubtitleAudio{}
	for _, src := range []StreamSource{{Live: true}, {DecryptKey: []byte{1}}} {
		if wrapWhisperLiveAudio(native, cfg, src) != native {
			t.Fatal("changed playback source")
		}
	}
	cfg.LocalASR = false
	if wrapWhisperLiveAudio(native, cfg, StreamSource{}) != native {
		t.Fatal("used a Python decoder for unrelated ASR")
	}
}

// Optional real decoder test with a local speech sample longer than five seconds.
// No model loads and no network requests are required.
func TestWhisperLiveAudioLocalFile(t *testing.T) {
	dir, path := os.Getenv("AISUB_TEST_WHISPER_LIVE_DIR"), os.Getenv("AISUB_TEST_WHISPER_LIVE_AUDIO")
	if !LocalSupported() || dir == "" || path == "" {
		t.Skip("requires a local Whisper Live venv and an audio sample")
	}
	if whisperLiveDemuxer(path) == "" || !filepath.IsAbs(dir) {
		t.Fatal("expected local paths")
	}
	cfg := Config{LocalASR: true, WhisperModel: WhisperLiveID, WhisperLiveDir: dir}
	ctx := t.Context()
	native, err := media.OpenSubtitleAudio(ctx, nil, path, media.StreamOptions{}, false)
	if err != nil {
		t.Fatal(err)
	}
	audio := wrapWhisperLiveAudio(native, cfg, StreamSource{URL: path}).(*whisperLiveAudio)
	t.Cleanup(audio.Close)
	for _, at := range []time.Duration{0, 3 * time.Second, time.Second} {
		chunk, err := audio.Read(ctx, at, 2*time.Second)
		if err != nil || chunk.Start != at || chunk.End != at+2*time.Second ||
			len(chunk.Samples) != 2*media.SubtitleSampleRate || !hasSpeechEnergy(chunk.Samples) {
			t.Fatalf("read at %v got %v..%v, %d samples, %v", at, chunk.Start, chunk.End, len(chunk.Samples), err)
		}
	}
	t.Logf("fallback format: %q", audio.format)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := audio.Read(cancelled, 0, time.Second); !errors.Is(err, context.Canceled) {
		t.Fatal("decoder did not honor cancellation", err)
	}
}
