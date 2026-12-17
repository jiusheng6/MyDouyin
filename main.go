package main

import (
	"fmt"
	"log"
	"os"
	"runtime"
	"runtime/debug"

	"github.com/egoist/mygo"

	"douyin/internal/app"
)

func main() {
	// Windows derives the default WebView2 folder from the PE display name.
	// Keep existing profiles when updating the display name. Branded builds
	// with their own data root can set their profile name before main.
	if runtime.GOOS == "windows" && mygo.App.Name() == "海雀" {
		mygo.App.SetName("MyDouyin")
	}
	// The heap is mostly reused video frames, so GC is rare (0.02% CPU measured
	// at 25); the default 100 let idle garbage add ~50 MB to the footprint, and
	// the soft limit nudges the scavenger after bursty cover or JSON decodes.
	debug.SetGCPercent(25)
	debug.SetMemoryLimit(256 << 20)
	app.InitRuntimePaths()
	if code, handled := app.RunCLI(os.Args[1:], os.Stdout, os.Stderr); handled {
		os.Exit(code)
	}
	if err := app.Run(); err != nil {
		log.Printf("douyin: fatal: %v", err)
		showStartupError(formatStartupError(err, app.LogFile()))
		os.Exit(1)
	}
}

func formatStartupError(err error, logPath string) string {
	if logPath == "" {
		return fmt.Sprintf("海雀启动失败：\n%v", err)
	}
	return fmt.Sprintf("海雀启动失败：\n%v\n\n日志文件：%s", err, logPath)
}
