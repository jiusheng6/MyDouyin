package app

// enTextBiliSummary1297: English translations for the MyBili AI Video Summary tab (#1297).
var enTextBiliSummary1297 = map[string]string{
	"总结":            "Summary",
	"AI 视频总结":       "AI Summary",
	"字幕与章节脉络":       "Chapters & Subtitles",
	"视频总结":          "Video Summary",
	"复制总结":          "Copy summary",
	"已复制视频总结":       "Video summary copied",
	"正在获取视频总结…":     "Loading video summary…",
	"该视频暂无 AI 总结与可用字幕": "No AI summary or subtitles available for this video",
	"内容摘要":          "Overview",
	"分段要点":          "Key Moments",
	"字幕要点":          "Subtitle Highlights",
	"展开分段":          "Expand section",
	"收起分段":          "Collapse section",
	"跳转至 %s":        "Jump to %s",
}

func init() {
	enText = mergeEnText(enText, enTextBiliSummary1297)
}
