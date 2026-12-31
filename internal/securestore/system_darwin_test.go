//go:build darwin && !ios

package securestore

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/ebitengine/purego"
)

// The key is made once and read back, in a keychain file of the test's own.
// Dialogs are off for the process, so one that would come up is an error.
func TestKeychainKeyIsMadeOnce(t *testing.T) {
	sec, err := purego.Dlopen("/System/Library/Frameworks/Security.framework/Security", purego.RTLD_GLOBAL|purego.RTLD_NOW)
	if err != nil {
		t.Fatal(err)
	}
	var allowUI func(allowed bool) int32
	var create func(path string, n uint32, password string, prompt bool, access uintptr, keychain *uintptr) int32
	var remove func(keychain uintptr) int32
	purego.RegisterLibFunc(&allowUI, sec, "SecKeychainSetUserInteractionAllowed")
	purego.RegisterLibFunc(&create, sec, "SecKeychainCreate")
	purego.RegisterLibFunc(&remove, sec, "SecKeychainDelete")
	allowUI(false)
	t.Cleanup(func() { allowUI(true) })
	var keychain uintptr
	if s := create(filepath.Join(t.TempDir(), "test.keychain-db"), 2, "pw", false, 0, &keychain); s != 0 {
		t.Skipf("no keychain here: OSStatus %d", s)
	}
	t.Cleanup(func() { remove(keychain) })
	first, err := keychainKey(keychain, "mydouyin-test", "key")
	if err != nil {
		t.Fatal(err)
	}
	again, err := keychainKey(keychain, "mydouyin-test", "key")
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != KeySize || !bytes.Equal(first, again) {
		t.Fatalf("keys of %d and %d bytes, want the same %d", len(first), len(again), KeySize)
	}
}
