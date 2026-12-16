package aisub

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestWhisperLiveRequiresExplicitServiceDirectory(t *testing.T) {
	if !LocalSupported() {
		t.Skip("Windows desktop only")
	}
	dir := t.TempDir()
	cfg := Config{LocalASR: true, WhisperModel: WhisperLiveID, DownloadDir: dir, TranslateMode: TranslateOff}
	for _, name := range []string{"server.py", ".venv/Scripts/python.exe", "diagnostics/sample.wav", "models/large-v3-turbo/config.json", "models/large-v3-turbo/tokenizer.json", "models/large-v3-turbo/model.bin"} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if cfg.Ready() {
		t.Fatal("a download folder cannot authorize a service executable")
	}
	cfg.WhisperLiveDir = dir
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := cfg.LocalModel(false).Install(t.Context(), nil); err == nil {
		t.Fatal("service must not be downloadable")
	}
	cfg.WhisperLiveDir = filepath.Join(dir, "models")
	if cfg.Ready() {
		t.Fatal("the weights folder is not a service installation")
	}
}

func TestWhisperLiveSelectsFullWeightsAndCompatibleService(t *testing.T) {
	full := Config{LocalASR: true, WhisperModel: WhisperLiveFullID, WhisperLiveDir: t.TempDir(), TranslateMode: TranslateOff}.Normalized()
	if !full.UsesWhisperLive() || full.LocalModel(false) != WhisperLiveFullModel() {
		t.Fatal("full model resolved to another backend")
	}
	if !LocalSupported() {
		t.Skip("Windows desktop only")
	}
	dir := full.WhisperLiveDir
	write := func(name, contents string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"server.py", ".venv/Scripts/python.exe", "diagnostics/sample.wav", "models/large-v3-turbo/config.json", "models/large-v3-turbo/tokenizer.json", "models/large-v3-turbo/model.bin"} {
		write(name, "fixture")
	}
	turbo := full
	turbo.WhisperModel = WhisperLiveID
	if !turbo.Ready() || full.Ready() {
		t.Fatal("Turbo-only installation must not satisfy a full-model probe")
	}
	for _, name := range []string{"model.bin", "config.json", "tokenizer.json"} {
		write("models/large-v3/"+name, "fixture")
	}
	if err := whisperFull.checkDir(dir); err == nil || !strings.Contains(err.Error(), "server.py") {
		t.Fatal("legacy script would start Turbo instead of Large-v3")
	}
	write("server.py", "--model 18081")
	if !turbo.Ready() || !full.Ready() {
		t.Fatal("both models should be available after switching selection")
	}
}

func TestWhisperLiveSharesAndReleases(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		starts, stops := 0, 0
		p := whisperPool{grace: time.Second, start: func(context.Context, string) (whisperHealth, func(), error) {
			starts++
			return whisperHealth{PID: starts}, func() { stops++ }, nil
		}}
		lease := func() func() {
			t.Helper()
			_, release, err := p.acquire(t.Context(), "dir")
			if err != nil {
				t.Fatal(err)
			}
			return release
		}
		main, test := lease(), lease()
		if _, _, err := p.acquire(t.Context(), "different"); err == nil {
			t.Fatal("mixed installations")
		}
		main()
		main()
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if starts != 1 || stops != 0 {
			t.Fatal("closed while still busy")
		}
		test()
		time.Sleep(500 * time.Millisecond)
		next := lease()
		time.Sleep(time.Second)
		synctest.Wait()
		if starts != 1 || stops != 0 {
			t.Fatal("reloaded during a quick stream switch")
		}
		next()
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if stops != 1 || p.current != nil {
			t.Fatal("service outlived last session")
		}
	})
}

func TestWhisperLiveCancelColdStartAndRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := whisperPool{grace: time.Second, start: func(ctx context.Context, _ string) (whisperHealth, func(), error) {
			<-ctx.Done()
			return whisperHealth{}, nil, ctx.Err()
		}}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { _, _, err := p.acquire(ctx, "dir"); done <- err }()
		synctest.Wait()
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if p.current != nil {
			t.Fatal("cancelled start still active")
		}
		failure := errors.New("failed self-test")
		p.start = func(context.Context, string) (whisperHealth, func(), error) { return whisperHealth{}, nil, failure }
		for range 2 {
			if _, _, err := p.acquire(t.Context(), "dir"); !errors.Is(err, failure) {
				t.Fatal(err)
			}
			synctest.Wait()
			if p.current != nil {
				t.Fatal("failed launch prevented retry")
			}
		}
	})
}

func TestWhisperLiveAudioStaysOnLoopback(t *testing.T) {
	for _, tc := range []struct{ id, addr, model, wrong string }{
		{WhisperLiveID, "127.0.0.1:8080", "large-v3-turbo", "large-v3"},
		{WhisperLiveFullID, "127.0.0.1:18081", "large-v3", "large-v3-turbo"},
	} {
		t.Run(tc.model, func(t *testing.T) {
			old := whisperLiveHTTP
			t.Cleanup(func() { whisperLiveHTTP = old })
			reply := func(model string) string {
				return fmt.Sprintf(`{"ready":true,"pid":42,"service":"whisper-live","model":%q}`, model)
			}
			health := reply(tc.model)
			posts := 0
			whisperLiveHTTP = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.URL.Host != tc.addr || r.Header.Get("Authorization") != "" {
					t.Fatal("unexpected destination or auth")
				}
				payload := health
				switch r.URL.Path {
				case "/health":
				case "/v1/audio/transcriptions":
					posts++
					if r.FormValue("model") != tc.model || r.FormValue("language") != "ja" || r.FormValue("response_format") != "verbose_json" {
						t.Fatal("unexpected transcription options")
					}
					payload = `{"language":"ja","segments":[{"start":0.1,"end":0.8,"text":"test"}]}`
				default:
					t.Fatal(r.URL.Path)
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(payload))}, nil
			})}
			cfg := Config{LocalASR: true, WhisperModel: tc.id, BaseURL: "https://example.invalid", APIKey: "not-for-local", Language: "ja", workers: &localWorkers{livePID: 42}}
			got, err := transcribe(t.Context(), nil, cfg, make([]int16, 16000))
			if err != nil || len(got.Segments) != 1 {
				t.Fatalf("transcribe: %+v %v", got, err)
			}
			for _, health = range []string{`{}`, reply(tc.wrong), strings.Replace(health, "42", "43", 1), strings.Replace(health, "whisper-live", "other", 1)} {
				if _, err := transcribe(t.Context(), nil, cfg, nil); err == nil {
					t.Fatal("accepted changed service")
				}
			}
			if posts != 1 {
				t.Fatal("sent audio without verifying service")
			}
		})
	}
}
