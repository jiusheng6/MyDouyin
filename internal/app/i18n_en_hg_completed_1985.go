package app

var enTextHGCompleted1985 = map[string]string{
	"%s 已看完":       "Watched %s",
	"点击记录看完时间":     "Click to keep when you finished it",
	"看完于 %s，右键可清除": "Finished %s. Right-click to clear",
	"已记录看完时间：%s":   "Finish time kept: %s",
	"已清除看完时间":      "Finish time cleared",
	"清除看完时间":       "Clear finish time",
}

func init() { enText = mergeEnText(enText, enTextHGCompleted1985) }
