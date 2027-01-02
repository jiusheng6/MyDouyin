//go:build !windows

package titledrag

// Install does nothing: only Windows holds the thread.
func Install(uintptr) bool { return false }
