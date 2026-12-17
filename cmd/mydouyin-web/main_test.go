package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"douyin/internal/core"
	"douyin/internal/webclient"
)

func TestPairCommand(t *testing.T) {
	if os.Getenv("MYDOUYIN_TEST_PAIR_CHILD") == "1" {
		os.Args = []string{"mydouyin-web", "--pair"}
		main()
		os.Exit(0)
	}
	data := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for _, password := range []string{"", "test-password"} {
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestPairCommand$")
		cmd.Env = append(os.Environ(), "MYDOUYIN_TEST_PAIR_CHILD=1", "MYDOUYIN_WEB_ADDR=invalid",
			"MYDOUYIN_DATA_DIR="+data, "MYDOUYIN_WEB_PASSWORD="+password)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if password == "" {
			if err == nil || len(out) != 0 {
				t.Fatal("unprotected gateway generated a code")
			}
			continue
		}
		if err != nil || stderr.Len() != 0 || !regexp.MustCompile(`^[A-Z2-7]{16}\r?\n$`).Match(out) {
			t.Fatal("expected only a code on stdout", err)
		}
		entries, err := os.ReadDir(data)
		if err != nil || len(entries) != 1 || entries[0].Name() != ".web-gateway" {
			t.Fatal("pairing command touched core data")
		}
	}
}

// Start the actual command in isolation: core.Start changes HOME and the
// process-wide proxy. No platform account or external service is needed.
func TestWebCommand(t *testing.T) {
	if os.Getenv("MYDOUYIN_TEST_WEB_CHILD") == "1" {
		main()
		return
	}
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	data := t.TempDir()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestWebCommand$")
	cmd.Env = append(os.Environ(), "MYDOUYIN_TEST_WEB_CHILD=1", "MYDOUYIN_WEB_ADDR=127.0.0.1:0",
		"MYDOUYIN_DATA_DIR="+data, "MYDOUYIN_WEB_PASSWORD=", "MYDOUYIN_PROXY=",
		"MYDOUYIN_WEB_CHROMIUM=", "MYDOUYIN_PANDA_KEY_FILE=")
	logs, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cmd.ProcessState == nil {
			cmd.Process.Kill()
			cmd.Wait()
		}
	}()
	var base string
	for s := bufio.NewScanner(logs); s.Scan(); {
		if _, addr, ok := strings.Cut(s.Text(), "MyDouyin Web listening on "); ok {
			base = "http://" + addr
			break
		}
	}
	if base == "" {
		t.Fatal("command failed to start")
	}
	go io.Copy(io.Discard, logs)
	get := func(path string) string {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, "GET", base+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		b, err := io.ReadAll(r.Body)
		if err != nil || r.StatusCode != 200 || len(b) == 0 {
			t.Fatalf("GET %s: %s, %v", path, r.Status, err)
		}
		if (strings.HasSuffix(path, ".js") || strings.HasSuffix(path, ".mjs")) && !strings.Contains(r.Header.Get("Content-Type"), "javascript") {
			t.Fatalf("bad module MIME type for %s: %s", path, r.Header.Get("Content-Type"))
		}
		return string(b)
	}
	get("/healthz")
	html := get("/")
	if !strings.Contains(html, "<title>海雀</title>") || !strings.Contains(html, "app.js") {
		t.Fatal("missing browser client")
	}
	// Check the server's own references before a local content filter can
	// inject scripts into the response. Still fetch every asset over HTTP.
	rec := httptest.NewRecorder()
	webclient.New(core.Info{APIBaseURL: base, MediaBaseURL: base}, "").ServeHTTP(rec, httptest.NewRequest("GET", base+"/", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "app.js") {
		t.Fatal("missing embedded application")
	}
	for _, m := range regexp.MustCompile(`(?:src|href)="([^"]+)"`).FindAllStringSubmatch(rec.Body.String(), -1) {
		if strings.HasPrefix(m[1], "#") {
			continue
		}
		if !strings.HasPrefix(m[1], "/") || strings.HasPrefix(m[1], "//") {
			t.Fatalf("external asset %q", m[1])
		}
		get(m[1])
	}
	external := regexp.MustCompile(`(?:from\s*|import\s*\(?\s*)["'](?:https?:)?//`)
	for _, path := range []string{"/app.js", "/ui.js", "/player.js", "/media.js", "/reader.js", "/login.js", "/settings.js", "/hls.min.mjs"} {
		if external.MatchString(get(path)) {
			t.Fatalf("external import in %s", path)
		}
	}
	var result struct {
		Modes []struct {
			ID string `json:"id"`
		} `json:"modes"`
	}
	if err := json.Unmarshal([]byte(get("/api/v1/modes")), &result); err != nil || len(result.Modes) < 10 {
		t.Fatalf("modes: %d, %v", len(result.Modes), err)
	}
	get("/api/v1/modes/bili/channels")
	body := strings.NewReader(`{"source":"tvbox","id":"smoke-item","positionSec":25,"durationSec":90}`)
	req, err := http.NewRequestWithContext(ctx, "POST", base+"/api/v1/play/progress", body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatal(res.Status)
	}
	if runtime.GOOS != "windows" {
		if err := cmd.Process.Signal(os.Interrupt); err != nil {
			t.Fatal(err)
		}
		if err := cmd.Wait(); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(data, "hub.json"))
		if err != nil || !strings.Contains(string(b), "smoke-item") {
			t.Fatalf("progress not flushed on shutdown: %v", err)
		}
	}
}

func TestWebPasswordRequiredForOptionalBackends(t *testing.T) {
	t.Setenv("MYDOUYIN_WEB_PASSWORD", "  ")
	t.Setenv("MYDOUYIN_WEB_CHROMIUM", "")
	t.Setenv("MYDOUYIN_PANDA_KEY_FILE", "")
	t.Setenv("MYDOUYIN_WEB_ADDR", "invalid")
	for _, variable := range []string{"MYDOUYIN_WEB_CHROMIUM", "MYDOUYIN_PANDA_KEY_FILE"} {
		t.Run(variable, func(t *testing.T) {
			t.Setenv(variable, "enabled")
			if err := run(t.Context()); err == nil || !strings.Contains(err.Error(), "MYDOUYIN_WEB_PASSWORD") {
				t.Fatalf("missing password should be rejected before connecting: %v", err)
			}
		})
	}
}

// Without a password the service would hand its accounts to anyone on the
// network, so it only starts that way on loopback or when told explicitly.
func TestWebCommandRefusesOpenAddressWithoutPassword(t *testing.T) {
	t.Setenv("MYDOUYIN_WEB_PASSWORD", "")
	t.Setenv("MYDOUYIN_WEB_ALLOW_NO_PASSWORD", "")
	t.Setenv("MYDOUYIN_WEB_CHROMIUM", "")
	t.Setenv("MYDOUYIN_PANDA_KEY_FILE", "")
	t.Setenv("MYDOUYIN_PROXY", "")
	t.Setenv("MYDOUYIN_DATA_DIR", t.TempDir())
	for _, addr := range []string{"0.0.0.0:0", ":0", "[::]:0", "192.168.1.5:0", "example.com:0"} {
		t.Setenv("MYDOUYIN_WEB_ADDR", addr)
		err := run(t.Context())
		if err == nil || !strings.Contains(err.Error(), "MYDOUYIN_WEB_PASSWORD must be set") {
			t.Fatalf("%s: run = %v, want a missing password error", addr, err)
		}
	}
	for _, addr := range []string{"127.0.0.1:0", "localhost:0", "[::1]:0", "127.0.0.2:0"} {
		if !loopbackOnly(addr) {
			t.Errorf("%s should count as loopback", addr)
		}
	}
}
