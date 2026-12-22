package app

// enTextDyMix1189: English strings for Douyin mix/series collection, update
// reminders, and watched/unwatched brightness contrast (#1189).
var enTextDyMix1189 = map[string]string{
	"收藏合集":        "Save series",
	"已收藏合集":       "Series saved",
	"已取消收藏合集":     "Removed series from favorites",
	"合集收藏":        "Saved Series",
	"暂无收藏的合集":     "No saved series yet",
	"还有 %d 集未看":   "%d unwatched",
	"还有 %d 集未观看":  "%d unwatched",
	"已全部看完":       "All watched",
	"更新 +%d 集":    "+%d new",
	"未看":          "Unwatched",
	"已看":          "Watched",
}

func init() {
	enText = mergeEnText(enText, enTextDyMix1189)
}
