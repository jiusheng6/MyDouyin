package app

import (
	"os"
	"runtime"
	"testing"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo"
)

func init() { runtime.LockOSThread() }

// AVPlayer needs the main thread's run loop even when a Tester draws the UI.
func TestMain(m *testing.M) {
	if dir := os.Getenv("MYDOUYIN_WEBKIT_TEST_DIR"); dir != "" {
		mygo.App.SetName("MyDouyinWebKitTest")
		mygo.App.SetPath(mygo.PathUserData, dir)
		mygo.App.SetActivationPolicy(mygo.ActivationPolicyProhibited)
		mygo.App.WhenReady(func() { go func() { os.Exit(m.Run()) }() })
		if err := mygo.App.Run(); err != nil {
			panic(err)
		}
		return
	}
	h, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		panic(err)
	}
	var run func()
	purego.RegisterLibFunc(&run, h, "CFRunLoopRun")
	// The tests keep out of the developer's own logins (#1743). One that
	// relaunches this binary shares its folder, to read what the child left.
	home := ""
	if os.Getenv("MYDOUYIN_APP_TEST_PROFILE") == "" {
		if home, err = os.MkdirTemp("", "mydouyin-app-test-"); err != nil {
			panic(err)
		}
		for _, k := range []string{"HOME", "MYDOUYIN_APP_TEST_PROFILE"} {
			if err := os.Setenv(k, home); err != nil {
				panic(err)
			}
		}
	}
	go func() {
		code := m.Run()
		if home != "" {
			_ = os.RemoveAll(home)
		}
		os.Exit(code)
	}()
	run()
}
