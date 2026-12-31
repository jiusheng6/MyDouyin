//go:build darwin && !ios

package securestore

import (
	"errors"
	"fmt"
	"runtime"
	"unsafe"

	"github.com/ebitengine/purego"
)

func system() Sealer {
	return NewKey(func() ([]byte, error) { return keychainKey(0, "dev.margbug.mydouyin", "local-data-key") })
}

const (
	errSecItemNotFound  = -25300
	errSecDuplicateItem = -25299

	utf8Encoding    = 0x08000100 // kCFStringEncodingUTF8
	genericPassword = 0x67656e70 // kSecGenericPasswordItemClass, 'genp'
	attrService     = 0x73766365 // kSecServiceItemAttr, 'svce'
	attrAccount     = 0x61636374 // kSecAccountItemAttr, 'acct'
	attrLabel       = 7          // kSecLabelItemAttr
)

type keychainAttr struct {
	tag, length uint32
	data        *byte
}

type keychainAttrs struct {
	count uint32
	attr  *keychainAttr
}

// keychainAPI is the file keychain's API: the newer data protection keychain
// needs an app signed with an entitlement, which the release is not.
type keychainAPI struct {
	copyDefault    func(keychain *uintptr) int32
	find           func(keychain uintptr, serviceLen uint32, service string, accountLen uint32, account string, n *uint32, data *unsafe.Pointer, item *uintptr) int32
	freeContent    func(attrs uintptr, data unsafe.Pointer) int32
	create         func(class uint32, attrs *keychainAttrs, n uint32, data *byte, keychain, access uintptr, item *uintptr) int32
	accessCreate   func(name, trusted uintptr, access *uintptr) int32
	accessACLs     func(access, authorization uintptr) uintptr
	aclSetContents func(acl, apps, description uintptr, prompt uint16) int32
	cfString       func(alloc uintptr, s string, encoding uint32) uintptr
	cfCount        func(array uintptr) int
	cfAt           func(array uintptr, i int) uintptr
	cfRelease      func(ref uintptr)
	decrypt        uintptr // kSecACLAuthorizationDecrypt
}

func loadKeychain() (*keychainAPI, error) {
	sec, err := purego.Dlopen("/System/Library/Frameworks/Security.framework/Security", purego.RTLD_GLOBAL|purego.RTLD_NOW)
	if err != nil {
		return nil, err
	}
	cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_GLOBAL|purego.RTLD_NOW)
	if err != nil {
		return nil, err
	}
	var k keychainAPI
	for _, f := range []struct {
		fn   any
		lib  uintptr
		name string
	}{
		{&k.copyDefault, sec, "SecKeychainCopyDefault"},
		{&k.find, sec, "SecKeychainFindGenericPassword"},
		{&k.freeContent, sec, "SecKeychainItemFreeContent"},
		{&k.create, sec, "SecKeychainItemCreateFromContent"},
		{&k.accessCreate, sec, "SecAccessCreate"},
		{&k.accessACLs, sec, "SecAccessCopyMatchingACLList"},
		{&k.aclSetContents, sec, "SecACLSetContents"},
		{&k.cfString, cf, "CFStringCreateWithCString"},
		{&k.cfCount, cf, "CFArrayGetCount"},
		{&k.cfAt, cf, "CFArrayGetValueAtIndex"},
		{&k.cfRelease, cf, "CFRelease"},
	} {
		sym, err := purego.Dlsym(f.lib, f.name)
		if err != nil {
			return nil, err
		}
		purego.RegisterFunc(f.fn, sym)
	}
	sym, err := purego.Dlsym(sec, "kSecACLAuthorizationDecrypt")
	if err != nil {
		return nil, err
	}
	k.decrypt = **(**uintptr)(unsafe.Pointer(&sym))
	return &k, nil
}

func keychainError(op string, status int32) error {
	return fmt.Errorf("keychain: %s: OSStatus %d", op, status)
}

// keychainKey is the key kept in keychain, 0 the user's default one, made
// there the first time.
func keychainKey(keychain uintptr, service, account string) ([]byte, error) {
	k, err := loadKeychain()
	if err != nil {
		return nil, err
	}
	if keychain == 0 {
		// With none, as under another HOME, adding would put up a dialog.
		if s := k.copyDefault(&keychain); s != 0 {
			return nil, keychainError("default", s)
		}
		defer k.cfRelease(keychain)
	}
	key, status := k.read(keychain, service, account)
	if status == errSecItemNotFound {
		fresh := newKey()
		if err := k.add(keychain, service, account, fresh); err != nil {
			return nil, err
		}
		// What is there now, another process's if it came first.
		key, status = k.read(keychain, service, account)
	}
	if status != 0 {
		return nil, keychainError("read", status)
	}
	return key, nil
}

func (k *keychainAPI) read(keychain uintptr, service, account string) ([]byte, int32) {
	var n uint32
	var data unsafe.Pointer
	if s := k.find(keychain, uint32(len(service)), service, uint32(len(account)), account, &n, &data, nil); s != 0 {
		return nil, s
	}
	defer k.freeContent(0, data)
	return append([]byte(nil), unsafe.Slice((*byte)(data), n)...), 0
}

// add keeps key so that any program of this user reads it without a dialog.
// By default only the build that made an item does, told by its signature:
// the release is signed ad hoc, so each update would ask again (#585). This is
// the bound DPAPI has on Windows.
func (k *keychainAPI) add(keychain uintptr, service, account string, key []byte) error {
	name := k.cfString(0, "MyDouyin", utf8Encoding)
	defer k.cfRelease(name)
	var access uintptr
	if s := k.accessCreate(name, 0, &access); s != 0 {
		return keychainError("access", s)
	}
	defer k.cfRelease(access)
	acls := k.accessACLs(access, k.decrypt)
	if acls == 0 {
		return errors.New("keychain: no decrypt ACL")
	}
	defer k.cfRelease(acls)
	for i := range k.cfCount(acls) {
		if s := k.aclSetContents(k.cfAt(acls, i), 0, name, 0); s != 0 {
			return keychainError("set ACL", s)
		}
	}
	label := "MyDouyin"
	attr := []keychainAttr{
		{attrService, uint32(len(service)), unsafe.StringData(service)},
		{attrAccount, uint32(len(account)), unsafe.StringData(account)},
		{attrLabel, uint32(len(label)), unsafe.StringData(label)},
	}
	attrs := &keychainAttrs{uint32(len(attr)), &attr[0]}
	s := k.create(genericPassword, attrs, uint32(len(key)), &key[0], keychain, access, nil)
	runtime.KeepAlive(attr)
	if s != 0 && s != errSecDuplicateItem {
		return keychainError("add", s)
	}
	return nil
}
