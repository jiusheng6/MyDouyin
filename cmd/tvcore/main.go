//go:build android

// Android 6 has a nonempty system CA store that predates modern roots.
//go:debug x509usefallbackroots=1

// Command tvcore is libmydouyin_core.so, the Android TV app's Go core: three
// JNI functions of dev.margbug.mydouyin.tv.core.CoreBridge start, stop and
// trim internal/core in the app's process. Build it with
// scripts/build-android-tv-core.sh (-buildmode=c-shared).
package main

/*
#include <jni.h>
#include <stdlib.h>
#include <string.h>

static char* tv_jstring(JNIEnv* env, jstring s) {
	if (s == NULL) return strdup("");
	const char* c = (*env)->GetStringUTFChars(env, s, NULL);
	if (c == NULL) return strdup("");
	char* out = strdup(c);
	(*env)->ReleaseStringUTFChars(env, s, c);
	return out;
}

static jstring tv_newstring(JNIEnv* env, const char* s) {
	return (*env)->NewStringUTF(env, s);
}
*/
import "C"

import (
	"crypto/x509"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"unsafe"

	"douyin/internal/core"

	"golang.org/x/crypto/x509roots/fallback/bundle"
)

var (
	mu      sync.Mutex
	running *core.Core
)

// The bundled CAs, plus those the user installed in Android's settings, which
// network_security_config.xml has the app trust (#1772).
func init() {
	roots := x509.NewCertPool()
	for c := range bundle.Roots() {
		cert, err := x509.ParseCertificate(c.Certificate)
		if err != nil {
			panic(err)
		}
		if c.Constraint == nil {
			roots.AddCert(cert)
		} else {
			roots.AddCertWithConstraint(cert, c.Constraint)
		}
	}
	// Each Android user has 100000 uids.
	files, _ := filepath.Glob(fmt.Sprintf("/data/misc/user/%d/cacerts-added/*", os.Getuid()/100000))
	for _, f := range files {
		raw, _ := os.ReadFile(f)
		if cert, err := x509.ParseCertificate(raw); err == nil {
			roots.AddCert(cert)
		} else {
			roots.AppendCertsFromPEM(raw)
		}
	}
	x509.SetFallbackRoots(roots)
}

func goString(env *C.JNIEnv, s C.jstring) string {
	c := C.tv_jstring(env, s)
	defer C.free(unsafe.Pointer(c))
	return C.GoString(c)
}

// javaString makes a Java string of s. NewStringUTF takes modified UTF-8,
// which differs from UTF-8 past the BMP, so everything not ASCII goes as a
// JSON \u escape (startCore only returns JSON).
func javaString(env *C.JNIEnv, s string) C.jstring {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r < 0x80:
			b.WriteRune(r)
		case r < 0x10000:
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			r -= 0x10000
			fmt.Fprintf(&b, `\u%04x\u%04x`, 0xd800+(r>>10), 0xdc00+(r&0x3ff))
		}
	}
	cs := C.CString(b.String())
	defer C.free(unsafe.Pointer(cs))
	return C.tv_newstring(env, cs)
}

func infoJSON(info core.Info) string {
	b, _ := json.Marshal(info)
	return string(b)
}

//export Java_dev_margbug_mydouyin_tv_core_CoreBridge_startCore
func Java_dev_margbug_mydouyin_tv_core_CoreBridge_startCore(env *C.JNIEnv, this C.jobject, dataDir, cacheDir, configJSON C.jstring) C.jstring {
	return javaString(env, startCore(goString(env, dataDir), goString(env, cacheDir), goString(env, configJSON)))
}

func startCore(dataDir, cacheDir, configJSON string) (out string) {
	defer func() {
		if r := recover(); r != nil {
			out = infoJSON(core.Info{Error: fmt.Sprint("core panic: ", r)})
		}
	}()
	mu.Lock()
	defer mu.Unlock()
	if running != nil {
		return infoJSON(running.Info())
	}
	// A panic in any goroutine or a fatal signal kills the app's process,
	// past the recover above: the app shows this file on its next start (#224).
	if f, err := os.OpenFile(filepath.Join(dataDir, "crash.log"), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600); err == nil {
		_ = debug.SetCrashOutput(f, debug.CrashOptions{})
		f.Close() // SetCrashOutput keeps its own descriptor
		// Without it the library's report is the panic line alone, no stack.
		debug.SetTraceback("all")
	}
	var cfg core.Config
	if strings.TrimSpace(configJSON) != "" {
		if err := json.Unmarshal([]byte(configJSON), &cfg); err != nil {
			return infoJSON(core.Info{Error: "configJson: " + err.Error()})
		}
	}
	// A TV box has 1.5 to 2 GB for everything: the core keeps its heap
	// near 96 MiB and collects early, beside the decoder and the posters.
	debug.SetGCPercent(25)
	debug.SetMemoryLimit(96 << 20)
	c, err := core.Start(dataDir, cacheDir, cfg)
	if err != nil {
		return infoJSON(core.Info{Error: err.Error()})
	}
	running = c
	return infoJSON(c.Info())
}

//export Java_dev_margbug_mydouyin_tv_core_CoreBridge_stopCore
func Java_dev_margbug_mydouyin_tv_core_CoreBridge_stopCore(env *C.JNIEnv, this C.jobject) {
	mu.Lock()
	defer mu.Unlock()
	if running != nil {
		running.Stop()
		running = nil
	}
}

//export Java_dev_margbug_mydouyin_tv_core_CoreBridge_trimMemory
func Java_dev_margbug_mydouyin_tv_core_CoreBridge_trimMemory(env *C.JNIEnv, this C.jobject, level C.jint) {
	mu.Lock()
	c := running
	mu.Unlock()
	if c != nil {
		c.Trim(int(level))
	} else {
		debug.FreeOSMemory()
	}
}

func main() {}
