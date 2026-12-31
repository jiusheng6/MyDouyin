package app

var enTextWatchBar1724 = map[string]string{
	"观看进度条颜色": "Watch bar color",
	"视频封面底边那条进度的颜色，默认跟随各模式的主题色。可选一种颜色，或输入 #RRGGBB": "The bar on a cover that shows how far you watched. It follows each mode's accent, or pick a color or type #RRGGBB",
	"跟随主题":      "Accent",
	"进度条颜色跟随主题": "Watch bars follow the accent",
	"进度条颜色：%s":  "Watch bar color: %s",
	"自定义进度条颜色":  "Custom watch bar color",
	"红色":        "Red",
	"黄色":        "Yellow",
}

func init() { enText = mergeEnText(enText, enTextWatchBar1724) }
