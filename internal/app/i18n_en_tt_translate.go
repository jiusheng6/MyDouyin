package app

// enTextTTTranslate: English strings for TikTok automatic caption and comment translation (#1190).
var enTextTTTranslate = map[string]string{
	"标题与评论自动翻译": "Auto-translate captions and comments",
	"在 TikTok 视频标题栏与评论区直接显示外语内容的译文，无需逐条点击翻译": "Automatically show translations for foreign captions and comments in TikTok without clicking each one",
	"TikTok 标题与评论自动翻译开关":                     "TikTok auto-translate captions and comments switch",
	"自动翻译标题与评论":                              "Auto-translate captions & comments",
	"自动翻译中…":                                 "Auto-translating…",
	"自动翻译：开":                                 "Auto-translate: On",
	"自动翻译：关":                                 "Auto-translate: Off",
	"隐藏译文":                                   "Hide translation",
	"显示译文":                                   "Show translation",
}

func init() {
	enText = mergeEnText(enText, enTextTTTranslate)
}
