package securestore

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const login = `[{"name":"sessionid","value":"top-secret"}]`

func use(t *testing.T, fill byte) {
	t.Helper()
	Use(NewKey(func() ([]byte, error) { return bytes.Repeat([]byte{fill}, KeySize), nil }))
	t.Cleanup(func() { Use(nil) })
}

func onDisk(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func wantRead(t *testing.T, path, want string) {
	t.Helper()
	if b, err := ReadFile(path); err != nil || string(b) != want {
		t.Fatalf("ReadFile = %q, %v; want %q", b, err, want)
	}
}

// A profile from before sealing keeps its login, and the first read seals it.
func TestReadSealsAnOldLoginFile(t *testing.T) {
	use(t, 1)
	path := filepath.Join(t.TempDir(), "cookies.json")
	if err := os.WriteFile(path, []byte(login), 0o644); err != nil {
		t.Fatal(err)
	}
	made := time.Now().Add(-48 * time.Hour).Truncate(time.Second)
	if err := os.Chtimes(path, made, made); err != nil {
		t.Fatal(err)
	}
	wantRead(t, path, login)
	if got := onDisk(t, path); !strings.HasPrefix(got, magic) || strings.Contains(got, "top-secret") {
		t.Fatalf("still readable on disk: %q", got)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !info.ModTime().Equal(made) {
		t.Fatalf("mod time = %v, want %v: the login is no newer", info.ModTime(), made)
	}
	wantRead(t, path, login)
}

func TestOtherFilesStayPlain(t *testing.T) {
	use(t, 1)
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := WriteFile(path, []byte("{}")); err != nil {
		t.Fatal(err)
	}
	wantRead(t, path, "{}")
	if got := onDisk(t, path); got != "{}" {
		t.Fatalf("settings.json = %q", got)
	}
}

// A portable folder goes to a computer without the key, so its files are
// opened up while the key is still here.
func TestUsePlainOpensUpSealedFiles(t *testing.T) {
	use(t, 1)
	path := filepath.Join(t.TempDir(), "bilibili-session.json")
	if err := WriteFile(path, []byte(login)); err != nil {
		t.Fatal(err)
	}
	s, _ := policy()
	UsePlain(s)
	wantRead(t, path, login)
	if got := onDisk(t, path); got != login {
		t.Fatalf("on disk = %q, want it plain", got)
	}
}

// Without its key a login file reads as an error, never as garbage, and
// signing in again keeps the old one aside.
func TestLockedFileIsKeptAside(t *testing.T) {
	use(t, 1)
	path := filepath.Join(t.TempDir(), "x-session.json")
	if err := WriteFile(path, []byte(login)); err != nil {
		t.Fatal(err)
	}
	sealed := onDisk(t, path)
	use(t, 2)
	if _, err := ReadFile(path); !errors.Is(err, ErrLocked) {
		t.Fatalf("ReadFile with another key = %v, want ErrLocked", err)
	}
	if got := onDisk(t, path); got != sealed {
		t.Fatal("a failed read changed the file")
	}
	if err := WriteFile(path, []byte("{}")); err != nil {
		t.Fatal(err)
	}
	wantRead(t, path, "{}")
	if got := onDisk(t, path+".locked"); got != sealed {
		t.Fatal("the locked file was not kept")
	}
}

// A keychain that refuses must not cost the login just made.
func TestWithoutAKeyLoginsAreStillKept(t *testing.T) {
	Use(NewKey(func() ([]byte, error) { return nil, errors.New("refused") }))
	t.Cleanup(func() { Use(nil) })
	path := filepath.Join(t.TempDir(), "cookies.json")
	if err := WriteFile(path, []byte(login)); err != nil {
		t.Fatal(err)
	}
	wantRead(t, path, login)
}

func TestDefaultTakesTheKeyOfTheEnvironment(t *testing.T) {
	file := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(file, []byte(strings.Repeat("ab", KeySize)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(envKeyFile, file)
	fromFile, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := fromFile.Protect([]byte(login))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(envKeyFile, "")
	t.Setenv(envKey, strings.Repeat("ab", KeySize))
	fromVar, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	if got, err := fromVar.Unprotect(sealed); err != nil || string(got) != login {
		t.Fatalf("the same key does not open it: %q, %v", got, err)
	}
	t.Setenv(envKey, "short")
	if _, err := Default(); err == nil {
		t.Fatal("a bad key went unnoticed")
	}
}
