package app

import (
	"log"
	"time"

	"douyin/internal/media"
	"golang.org/x/sys/windows"
)

func init() {
	promptSoftwarePlayback = func() bool {
		title, _ := windows.UTF16PtrFromString(tl("播放器恢复"))
		text, _ := windows.UTF16PtrFromString(tl("上次应用未正常退出或播放器未能及时关闭。仅这次启动使用软件解码吗？\n\n选“是”将临时使用 CPU 解码，选“否”继续自动硬解。已保存的设置不会改变。"))
		answer, err := windows.MessageBox(0, text, title, windows.MB_YESNO|windows.MB_ICONQUESTION|windows.MB_SETFOREGROUND)
		const idYes = 6
		return err == nil && answer == idYes
	}
	shutdownPlayback = func() bool {
		if !media.ShutdownPlayback(2 * time.Second) {
			log.Print("media: timed out waiting for playback shutdown")
			return false
		}
		return true
	}
}
