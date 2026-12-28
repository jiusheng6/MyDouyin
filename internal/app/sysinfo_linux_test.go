//go:build linux && !android

package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestDRMGPUNames(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	for card, uevent := range map[string]string{
		"card0":      "DRIVER=amdgpu\nPCI_CLASS=30000\nPCI_ID=1002:15BF\n",
		"card0-DP-1": "MAJOR=226\nMINOR=0\nDEVNAME=dri/card0\nDEVTYPE=drm_minor\n",
		"card1":      "DRIVER=panfrost\n",
	} {
		dir := filepath.Join(root, card, "device")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "uevent"), []byte(uevent), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := drmGPUNames(root), []string{"amdgpu (1002:15BF)", "panfrost"}; !slices.Equal(got, want) {
		t.Fatalf("drmGPUNames = %q, want %q", got, want)
	}
}
