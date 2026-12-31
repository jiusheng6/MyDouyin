package app

func init() {
	// Window opacity (#485, #1725)
	enText["小窗透明度"] = "Mini player transparency"
	enText["小窗透明度滑块"] = "Mini player transparency slider"
	enText["只调小窗，已打开的立即变化。在小窗里也可按 %s 或右键置顶按钮"] = "For the mini player only, and changes one already open. In the mini player, %s or right-clicking its pin button does the same"
	enText["主窗口透明度"] = "Main window transparency"
	enText["只调主窗口，也可按 %s 或右键置顶按钮"] = "For the main window only; also available via %s or right-clicking the pin button"
	enText["窗口置顶，右键调透明度"] = "Always on top; right-click to adjust transparency"
	enText["取消置顶，右键调透明度"] = "Turn off always on top; right-click to adjust transparency"

	// Douyin/TikTok Ctrl+Wheel / pinch video zoom (#484)
	enText["画面缩放：%d%%"] = "Video Zoom: %d%%"
	enText["重置缩放"] = "Reset Zoom"

	// Bili download quality picker, local playback & portable mode (#479)
	enText["跟随播放"] = "Follow Player"
	enText["1080P高码"] = "1080P High Bitrate"
	enText["选择画质与选项下载…"] = "Download with Quality & Options…"
	enText["下载视频"] = "Download Video"
	enText["立即下载"] = "Download Now"
	enText["本地文件不存在，可能已被移动或删除"] = "Local file not found; it may have been moved or deleted"
	enText["本地字幕"] = "Local Subtitles"
	enText["便携数据模式"] = "Portable Data Mode"
	enText["便携数据模式开关"] = "Portable Data Mode Switch"
	enText["开启后在程序目录创建 data 文件夹存放配置与缓存，重启生效"] = "Store settings and cache in a data folder next to the app; takes effect after restart"
	enText["当前数据目录：%s（重启生效）"] = "Current data folder: %s (restart to apply changes)"
	enText["已开启，重启后将使用：%s"] = "Enabled; will use after restart: %s"
	enText["程序位于只读目录，请先将海雀移至可写文件夹后再开启便携模式"] = "App is in a read-only folder; move Puffin to a writable folder before enabling portable mode"
	enText["无法创建便携数据目录：%s"] = "Failed to create portable data folder: %s"
	enText["无法写入便携模式标记：%s"] = "Failed to write portable mode flag: %s"
	enText["已开启便携数据模式，重启海雀后生效"] = "Portable data mode enabled; restart Puffin to take effect"
	enText["无法关闭便携模式：%s"] = "Failed to disable portable mode: %s"
	enText["已关闭便携数据模式，重启海雀后恢复默认数据目录"] = "Portable data mode disabled; restart Puffin to restore default data folder"
}
