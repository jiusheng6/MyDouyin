package app

var enTextBiliBar1961 = map[string]string{
	"播放页底栏": "Player control bar",
	"选择播放页底栏显示哪些按钮并调整顺序；隐藏后快捷键仍可用，「播放 / 暂停」始终在最左": "Choose which buttons the player's bar shows and in what order. Shortcuts keep working for hidden ones, and Play / Pause always comes first",
	"已自定义": "Customized",
	"重置底栏": "Reset bar",
	"恢复播放页底栏的默认顺序并显示所有按钮": "Restore the default order of the player's bar and show every button",
	"上一集 / 下一集":         "Previous / next episode",
	"有上一集或下一集可切时显示":     "Shown when there is a previous or next one",
	"播放时间":              "Time",
	"画面下方没有发弹幕的一栏时显示":   "Shown when there is no danmaku row under the picture",
	"视频带章节时显示":          "Shown for videos with chapters",
	"左右分界":              "Left / right divider",
	"排在它上面的靠左，下面的靠右":    "Items above it sit at the left, those below at the right",
	"合集、分 P 视频和番剧播放时显示": "Shown for collections, multi-part videos and bangumi",
	"设置了空降助手服务器时显示":     "Shown once a skip-segment server is set",
	"视频有多档音质时显示":        "Shown for videos with more than one audio quality",
	"窗口能贴合视频比例时显示":      "Shown when the window can take the video's shape",
	"侧栏开关":              "Side panel toggle",
	"沉浸布局、网页全屏和全屏时显示":   "Shown in the immersive layout, theater and full screen",
	"分 P":   "Parts",
	"选集：%s": "Episodes: %s",
	"选集列表":  "Episode list",
	"音质":    "Audio quality",
}

func init() { enText = mergeEnText(enText, enTextBiliBar1961) }
