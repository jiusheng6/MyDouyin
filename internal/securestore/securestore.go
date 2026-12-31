// Package securestore keeps the files that hold logins (cookies, tokens,
// passwords, pairing keys) encrypted on disk, so a copy of the profile folder
// or a scan of it gives no login away (#1743). ReadFile and WriteFile stand in
// for os.ReadFile and an atomic write; IsLogin is the one list of which files
// are sealed, and any other file passes through as it is.
//
// The key is the system's: DPAPI on Windows, the login keychain on macOS, the
// Keystore and the Keychain handed to the core on Android and iOS, a key the
// owner sets on Linux. That stops other users, other machines and tools that
// read files. A program running as the same user can still ask the system for
// the key, or read the app's memory.
package securestore

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"douyin/internal/atomicfile"
)

// magic starts a sealed file: what it is, and the version of the format. No
// JSON starts so, which tells it from a file written before sealing.
const magic = "MyDouyin-sealed/1\n"

// KeySize is the size of a key for NewKey, AES-256's.
const KeySize = 32

// ErrLocked is a sealed file whose key is not here: it came from another
// computer or user, or the system would not give the key.
var ErrLocked = errors.New("登录信息已加密，当前设备或用户无法解开")

// Sealer encrypts for this user on this device.
type Sealer interface {
	Protect(plaintext []byte) ([]byte, error)
	Unprotect(ciphertext []byte) ([]byte, error)
}

var (
	policyMu sync.RWMutex
	sealer   Sealer
	keep     bool // files stay plain; sealer only opens

	files    sync.Mutex // held over the write of a login file
	warnOnce sync.Once
)

// Use has login files sealed with s from now on. Nil, as every process
// starts, writes them as they are.
func Use(s Sealer) { setPolicy(s, false) }

// UsePlain opens what s sealed but writes login files as they are, for a data
// folder that moves between computers, whose keys do not move along.
func UsePlain(s Sealer) { setPolicy(s, true) }

func setPolicy(s Sealer, plain bool) {
	policyMu.Lock()
	defer policyMu.Unlock()
	sealer, keep = s, plain
}

func policy() (s Sealer, seals bool) {
	policyMu.RLock()
	defer policyMu.RUnlock()
	return sealer, sealer != nil && !keep
}

// IsLogin reports whether the file at path holds a login, by its name.
func IsLogin(path string) bool {
	name := filepath.Base(path)
	switch name {
	case "cookies.json", // Douyin's, and TikTok's but on Windows
		"guard.json",                                      // Douyin's signing keys
		"bilibili-accounts.json", "youtube-accounts.json", // every account kept
		"pandalive-login.json", // PandaLive's, but on Windows
		"tvbox-state.json",     // the network drives' cookies and passwords
		"webdav.json",          // the backup folder's password and the accounts' passphrase
		"companion.json",       // pairing keys
		"xtream.json":          // the companion's IPTV password
		return true
	}
	for _, suffix := range []string{"-session.json", "-cookies.json", "-secrets.json"} {
		if strings.HasSuffix(name, suffix) {
			return true
		}
	}
	// A comic source keeps its account in its data.
	if strings.HasPrefix(name, "comic-cookies-") || strings.HasPrefix(name, "comic-data-") {
		return true
	}
	// What a companion last sent, the login files in it: the core's folder, and
	// the desktop's.
	dir := filepath.Base(filepath.Dir(path))
	return dir == "companion-snapshots" || dir == "companion-client-snapshots"
}

// ReadFile is os.ReadFile, decrypting a sealed file. A login file not as the
// policy has it, as one from before sealing, is rewritten on the way. One
// that cannot be opened is ErrLocked.
func ReadFile(path string) ([]byte, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	s, seals := policy()
	plain := raw
	body, sealed := bytes.CutPrefix(raw, []byte(magic))
	if sealed {
		if s == nil {
			return nil, fmt.Errorf("%s: %w", filepath.Base(path), ErrLocked)
		}
		if plain, err = s.Unprotect(body); err != nil {
			return nil, fmt.Errorf("%s: %w: %w", filepath.Base(path), ErrLocked, err)
		}
	}
	if s != nil && len(raw) > 0 && sealed != (seals && IsLogin(path)) {
		convert(path, raw, plain)
	}
	return plain, nil
}

// convert rewrites path, read as raw, as the policy has it. It is best
// effort: the next read tries again.
func convert(path string, raw, plain []byte) {
	files.Lock()
	defer files.Unlock()
	info, err := os.Stat(path)
	if err != nil {
		return
	}
	if now, err := os.ReadFile(path); err != nil || !bytes.Equal(now, raw) {
		return // written meanwhile, and as the policy has it
	}
	data := encode(path, plain)
	if bytes.Equal(data, raw) {
		return // no key to seal with
	}
	if atomicfile.Write(path, data, 0o600) == nil {
		_ = os.Chtimes(path, info.ModTime(), info.ModTime()) // the login is no newer
	}
}

// encode is what goes on the disk at path for plain. Without a key it is
// plain itself: a login that is not kept is worse than one kept as before.
func encode(path string, plain []byte) []byte {
	s, seals := policy()
	if !seals || !IsLogin(path) {
		return plain
	}
	body, err := s.Protect(plain)
	if err != nil {
		warnOnce.Do(func() { log.Printf("securestore: login files stay unencrypted: %v", err) })
		return plain
	}
	return append([]byte(magic), body...)
}

// WriteFile replaces the file at path whole, readable by this user only and
// sealed if it holds a login. A file there that cannot be opened is kept
// beside it as <name>.locked, in case its key comes back.
func WriteFile(path string, plain []byte) error { return writeFile(path, plain, atomicfile.Write) }

// WriteFileNoSync is WriteFile for a login a site renews with every answer:
// see atomicfile.WriteNoSync.
func WriteFileNoSync(path string, plain []byte) error {
	return writeFile(path, plain, atomicfile.WriteNoSync)
}

func writeFile(path string, plain []byte, write func(string, []byte, os.FileMode) error) error {
	if !IsLogin(path) {
		return write(path, plain, 0o600)
	}
	files.Lock()
	defer files.Unlock()
	if old, err := os.ReadFile(path); err == nil {
		if body, sealed := bytes.CutPrefix(old, []byte(magic)); sealed {
			s, _ := policy()
			if s == nil {
				err = ErrLocked
			} else {
				_, err = s.Unprotect(body)
			}
			if err != nil {
				_ = atomicfile.Rename(path, path+".locked")
			}
		}
	}
	return write(path, encode(path, plain), 0o600)
}

// keySealer is AES-256-GCM with a key fetched once, on first use, so a system
// that asks its user for the key asks once.
type keySealer struct {
	aead func() (cipher.AEAD, error)
}

// NewKey seals with the KeySize bytes key returns.
func NewKey(key func() ([]byte, error)) Sealer {
	return keySealer{sync.OnceValues(func() (cipher.AEAD, error) {
		k, err := key()
		if err != nil {
			return nil, err
		}
		if len(k) != KeySize {
			return nil, fmt.Errorf("securestore: key of %d bytes, want %d", len(k), KeySize)
		}
		block, err := aes.NewCipher(k)
		if err != nil {
			return nil, err
		}
		return cipher.NewGCMWithRandomNonce(block)
	})}
}

func (k keySealer) Protect(plain []byte) ([]byte, error) {
	aead, err := k.aead()
	if err != nil {
		return nil, err
	}
	return aead.Seal(nil, nil, plain, []byte(magic)), nil
}

func (k keySealer) Unprotect(sealed []byte) ([]byte, error) {
	aead, err := k.aead()
	if err != nil {
		return nil, err
	}
	return aead.Open(nil, nil, sealed, []byte(magic))
}

// The key of a machine without a system key store: 32 bytes in hex or
// base64, in the variable itself or in the file it names, as a Docker secret.
const (
	envKey     = "MYDOUYIN_SECRET_KEY"
	envKeyFile = "MYDOUYIN_SECRET_KEY_FILE"
)

// Default is the sealer of this machine: the key the environment sets, else
// the system's, else nil, as on Linux. A key set but unusable is an error.
func Default() (Sealer, error) {
	text, from := os.Getenv(envKey), envKey
	if file := strings.TrimSpace(os.Getenv(envKeyFile)); file != "" {
		b, err := os.ReadFile(file)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", envKeyFile, err)
		}
		text, from = string(b), envKeyFile
	} else if strings.TrimSpace(text) == "" {
		return system(), nil
	}
	key, err := parseKey(text)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", from, err)
	}
	return NewKey(func() ([]byte, error) { return key, nil }), nil
}

func parseKey(text string) ([]byte, error) {
	text = strings.TrimSpace(text)
	for _, decode := range []func(string) ([]byte, error){hex.DecodeString, base64.StdEncoding.DecodeString} {
		if key, err := decode(text); err == nil && len(key) == KeySize {
			return key, nil
		}
	}
	return nil, errors.New("需要 32 字节密钥的十六进制或 base64（可用 openssl rand -hex 32 生成）")
}

func newKey() []byte {
	key := make([]byte, KeySize)
	rand.Read(key)
	return key
}
