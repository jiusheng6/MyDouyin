//go:build !windows

package app

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestPandaLoginStorageUnsupported(t *testing.T) {
	path := filepath.Join(t.TempDir(), "panda.bin")
	if pandaLoginStorageAvailable() {
		t.Fatal("login storage must be unavailable without DPAPI")
	}
	err := savePandaLogin(path, []*http.Cookie{{Name: "session", Value: "mock", Domain: ".pandalive.co.kr"}})
	if !errors.Is(err, errors.ErrUnsupported) {
		t.Fatalf("save: %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unsupported storage must not write a file")
	}
	if _, err := loadPandaLogin(path); !errors.Is(err, errors.ErrUnsupported) {
		t.Fatalf("load: %v", err)
	}
	if err := removePandaLogin(path); !errors.Is(err, errors.ErrUnsupported) {
		t.Fatalf("remove: %v", err)
	}
}
