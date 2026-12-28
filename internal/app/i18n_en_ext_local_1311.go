package app

// enTextExtLocal1311 registers English translations for opening Desktop Local
// Videos directly in the configured external player by default (#1311).
var enTextExtLocal1311 = map[string]string{
	"本地视频默认使用外部播放器打开":                                     "Open local videos in external player by default",
	"在本地页点击视频卡片或「开始刷播」时直接交给外部播放器，不再先启动内置播放":               "Hand local video cards and \"Start browsing\" directly to the external player without starting built-in playback first",
	"本地视频默认使用外部播放器打开开关":                                   "Open local videos in external player by default toggle",
	"未找到外部播放器，已回退内置播放":                                    "No external player found, fell back to built-in player",
	"启动外部播放器失败，已回退内置播放：%s":                                "Failed to launch external player, fell back to built-in player: %s",
	"本地视频与 MyTV 默认外部打开、mpv 超分 / 画面增强 / 60·90·120 补帧与启动参数": "Local video & MyTV default external player, mpv super resolution / picture enhancement / 60/90/120fps interpolation, and launch options",
}

func init() {
	enText = mergeEnText(enText, enTextExtLocal1311)
}
