package app

// enTextSearchRetention1252: English strings for search history retention and time-range pruning (#1252).
var enTextSearchRetention1252 = map[string]string{
	"搜索历史保留时长": "Search history retention",
	"超出保留时长的搜索记录会自动清理，默认保存 1 年": "Older search records are cleaned up automatically; defaults to 1 year",
	"30 天":    "30 days",
	"90 天":    "90 days",
	"180 天":   "180 days",
	"1 年":     "1 year",
	"长期保存":    "Keep forever",
	"清理旧搜索历史": "Prune old search history",
	"按时间范围删除指定时间之前的搜索记录": "Delete search records older than a chosen time window",
	"7 天前":             "7 days ago",
	"30 天前":            "30 days ago",
	"3 个月前":            "3 months ago",
	"1 年前":             "1 year ago",
	"删除 7 天前":          "Older than 7d",
	"删除 30 天前":         "Older than 30d",
	"删除 3 个月前":         "Older than 3m",
	"删除 1 年前":          "Older than 1y",
	"已删除 %d 条搜索记录（%s）": "Deleted %d search records (%s)",
	"没有 %s 的搜索记录":      "No search records from %s",
}

func init() {
	enText = mergeEnText(enText, enTextSearchRetention1252)
}
