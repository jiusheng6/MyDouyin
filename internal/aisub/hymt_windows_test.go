package aisub

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// Exercise the actual hidden Windows job and sanitized environment using a
// test child. This requires neither a CUDA device nor a model download.
func TestHyMTWindowsJob(t *testing.T) {
	const child = "X_MYDOUYIN_HYMT_TEST_CHILD"
	if os.Getenv(child) == "1" {
		if os.Getenv("HF_TOKEN") != "" {
			t.Fatal("inherited credential")
		}
		if err := os.WriteFile("child.pid", []byte(strconv.Itoa(os.Getpid())), 0600); err != nil {
			t.Fatal(err)
		}
		time.Sleep(15 * time.Second)
		return
	}
	t.Setenv("HF_TOKEN", "private-fixture")
	dir := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	proc, err := launchSubtitleJob(dir, []string{exe, "-test.run=^TestHyMTWindowsJob$"}, append(hyMTEnv(), child+"=1"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if proc != nil {
			proc.close()
		}
	}()
	var pid int
	for deadline := time.Now().Add(5 * time.Second); proc.alive() && time.Now().Before(deadline); {
		data, _ := os.ReadFile(filepath.Join(dir, "child.pid"))
		if pid, _ = strconv.Atoi(string(data)); pid > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if pid == 0 || !proc.owns(pid) || proc.owns(os.Getpid()) {
		t.Fatal("private job did not isolate the service")
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	proc.close()
	proc = nil
	if status, err := windows.WaitForSingleObject(h, 2000); err != nil || status != windows.WAIT_OBJECT_0 {
		t.Fatalf("service outlived the job: %d %v", status, err)
	}
}
