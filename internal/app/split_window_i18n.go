package app

var splitWindowEnText = map[string]string{
	"海雀副屏窗口":  "Puffin Secondary Window",
	"%s 副屏窗口": "%s Secondary Window",

	"副屏窗口":        "Secondary Window",
	"副屏独立窗口":      "Secondary Window",
	"副窗":          "2nd Win",
	"弹出副窗":        "Pop Out Window",
	"弹出独立窗口":      "Pop Out Window",
	"收回分屏":        "Dock to Split",
	"与主屏互换":       "Swap with Main",
	"切换内容":        "Switch Content",
	"聚焦副屏窗口":      "Focus Secondary Window",
	"发送到副屏窗口":     "Send to Secondary Window",
	"关闭副窗":        "Close Secondary Window",
	"放到副屏窗口 · %s": "Send to Secondary Window · %s",

	"弹出到独立窗口（可拖到副屏全屏观看）":                 "Pop out to an independent window (drag to Monitor 2 for fullscreen)",
	"弹出到副屏独立窗口（主窗口可全屏刷抖音 / B站）":          "Pop out to secondary window (keep main window full-width for Douyin / Bilibili)",
	"副屏独立窗口运行中 · 点击管理（聚焦 / 收回分屏 / 关闭副窗）": "Secondary window active · Click to manage (Focus / Dock / Close)",
	"在副屏窗口搜索或切换内容":                       "Search or switch content in secondary window",
	"切换副屏窗口频道":                           "Switch channel in secondary window",
	"交换主窗口与副屏窗口的内容和音量":                   "Swap content and volume between main and secondary windows",
	"收回主窗口并排分屏（播放不中断）":                   "Dock back into main window split view without interrupting playback",
	"置顶":                 "Pin on Top",
	"取消置顶":               "Unpin",
	"置顶副屏窗口":             "Keep secondary window on top",
	"取消副屏窗口置顶":           "Unpin secondary window",
	"副屏窗口已置顶":            "Secondary window pinned on top",
	"已取消副屏窗口置顶":          "Secondary window unpinned",
	"全屏":                 "Fullscreen",
	"退出全屏":               "Exit Fullscreen",
	"副屏窗口全屏 (F / 双击画面)":  "Fullscreen secondary window (F / double-click video)",
	"退出副屏窗口全屏 (F / Esc)": "Exit secondary window fullscreen (F / Esc)",

	"在独立副窗看直播、长视频或小说，主屏保持 100% 宽度":   "Watch live streams, videos, or novels in a secondary window while keeping the main window at 100% width",
	"把当前频道弹出到副屏独立窗口，主屏切换看其他内容":       "Pop out the current channel to a secondary window and switch the main window to other content",
	"把副栏弹出到独立副窗，主屏恢复 100% 宽度":        "Pop out the side pane into an independent window and restore 100% main window width",
	"把当前频道移入副屏独立窗口，主屏回到上一频道":         "Send the current channel to the secondary window and return the main window to the previous channel",
	"把副屏独立窗口收回主窗口并排显示":               "Dock the secondary window back into side-by-side split view",
	"关闭副屏独立窗口并停止副屏播放":                "Close the secondary window and stop secondary playback",
	"在副屏窗口播放 · 点这里换到主屏":              "Playing in secondary window · Click to bring to main window",
	"%s 仅支持在主窗口使用":                   "%s can only be used in the main window",
	"%s 只能放主窗口：选好内容后点「弹出副窗」即可放回副屏窗口": "%s stays in the main window: pick content here, then click Pop Out Window to send it back",
	"%s 需要指定模式或插件名称":                 "%s requires a mode or plugin name",
}

func init() {
	for k, v := range splitWindowEnText {
		if _, exists := enText[k]; !exists {
			enText[k] = v
		}
	}
}
