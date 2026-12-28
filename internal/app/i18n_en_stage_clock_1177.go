package app

// enTextStageClock1177: English strings for enhanced stage clock overlay options (#1177).
var enTextStageClock1177 = map[string]string{
	"中国 · 北京 (UTC+8)":    "China · Beijing (UTC+8)",
	"日本 · 东京 (UTC+9)":    "Japan · Tokyo (UTC+9)",
	"韩国 · 首尔 (UTC+9)":    "Korea · Seoul (UTC+9)",
	"新加坡 (UTC+8)":        "Singapore (UTC+8)",
	"英国 · 伦敦 (UTC+0)":    "UK · London (UTC+0)",
	"法国 · 巴黎 (UTC+1)":    "France · Paris (UTC+1)",
	"美国 · 纽约 (UTC-5)":    "US · New York (UTC-5)",
	"美国 · 洛杉矶 (UTC-8)":   "US · Los Angeles (UTC-8)",
	"澳大利亚 · 悉尼 (UTC+10)": "Australia · Sydney (UTC+10)",
	"精确到秒":               "Show seconds",
	"精确到秒开关":             "Show seconds toggle",
	"显示时:分:秒；关闭时每分钟刷新以降低空闲开销": "Show HH:MM:SS; refreshes once per minute when off to save idle CPU",
	"显示日期":   "Show date",
	"显示日期开关": "Show date toggle",
	"在时间前显示年月日（YYYY-MM-DD）": "Show date (YYYY-MM-DD) before the time",
	"隐藏年份":          "Hide year",
	"隐藏年份开关":        "Hide year toggle",
	"仅显示月-日（MM-DD）": "Show month and day only (MM-DD)",
	"地区 / 时区":       "Region / Timezone",
	"默认东八区北京时间，可切换其他常见时区或跟随系统": "Defaults to Beijing Time (UTC+8); switch to another timezone or follow system",
	"时间显示时区选择": "Stage clock timezone",
}

func init() {
	enText = mergeEnText(enText, enTextStageClock1177)
}
