// Package testutil provides assertions shared by the Go tests.
package testutil

import (
	"os"
	"runtime"
	"testing"
)

// RequireMode checks the type and permissions of the entry itself, rejecting
// symlinks. On Windows Stat synthesizes group and other permissions from the
// read-only attribute. Only test the type and owner bits there, not ACLs.
func RequireMode(t testing.TB, path string, want os.FileMode) {
	t.Helper()
	fi, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	mask := os.ModeType | os.ModePerm
	if runtime.GOOS == "windows" {
		mask &^= 0o077
	}
	if got := fi.Mode() & mask; got != want&mask {
		t.Fatalf("%s mode = %v, want %v (mask %o)", path, got, want&mask, mask)
	}
}
