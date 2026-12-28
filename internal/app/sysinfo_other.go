//go:build !windows && !darwin

package app

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// osVersion is the distribution's name from os-release, as Linux reports
// it.
func osVersion() string {
	b, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return runtime.GOOS
	}
	for _, l := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(l, "PRETTY_NAME="); ok {
			return strings.Trim(v, `"`)
		}
	}
	return runtime.GOOS
}

// gpuNames is the driver and PCI ID of each GPU, "amdgpu (1002:15BF)", as
// Linux's DRM reports them.
func gpuNames() []string { return drmGPUNames("/sys/class/drm") }

func drmGPUNames(root string) []string {
	// A connector's, card0-DP-1, has no driver of its own.
	files, _ := filepath.Glob(filepath.Join(root, "card*", "device", "uevent"))
	var names []string
	for _, file := range files {
		b, _ := os.ReadFile(file)
		var driver, id string
		for line := range strings.Lines(string(b)) {
			switch k, v, _ := strings.Cut(strings.TrimSpace(line), "="); k {
			case "DRIVER":
				driver = v
			case "PCI_ID":
				id = " (" + v + ")"
			}
		}
		if driver != "" {
			names = append(names, driver+id)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

func gpuIDs() []string { return nil }

func processResources() string { return goAndPlayerResources() }

func displayDiagnostics() []string { return nil }
