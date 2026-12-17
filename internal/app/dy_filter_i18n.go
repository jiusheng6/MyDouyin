package app

// English for 跳过广告带货's 增强过滤 (#909) and 推荐流过滤与屏蔽 (#908).
func init() {
	entries := map[string]string{
		"连续过滤条数过多，已暂停自动跳过，请检查推荐流过滤规则": "Too many videos in a row were filtered, so auto-skipping paused. Check your For You filter rules",
		"已屏蔽作者：%s": "Blocked creator: %s",
		"屏蔽该作者":    "Block this creator",
		"不限":       "Any",
		"1 万":      "10K",
		"10 万":     "100K",
		"5 秒":      "5 s",
		"10 秒":     "10 s",
		"30 秒":     "30 s",
		"1 分钟":     "1 min",
		"3 分钟":     "3 min",
		"10 分钟":    "10 min",
		"广告过滤强度":   "Ad filter strength",
		"仅硬广只跳过抖音标为广告的视频，增强过滤还跳过挂车带货与星图商单": "Ads only skips what Douyin marks an ad. Enhanced also skips shopping-cart and sponsored (Star Atlas) videos",
		"广告过滤强度选择":    "Ad filter strength choice",
		"增强过滤":        "Enhanced",
		"仅硬广":         "Ads only",
		"同时作用于精选页":    "Also apply to Featured",
		"精选页也跳过广告带货":  "Skip ads and shopping in Featured too",
		"广告过滤作用于精选开关": "Ad filter in Featured toggle",
		"已开启 %d 项":    "%d on",
		"推荐流过滤与屏蔽":    "For You filters and blocking",
		"按点赞、时长、关键词与作者过滤推荐，仅保存在本机": "Filter For You by likes, length, keywords and creators. Kept on this computer only",
		"点赞数下限":             "Minimum likes",
		"跳过点赞少于此数的视频":       "Skip videos with fewer likes than this",
		"点赞数下限选择":           "Minimum likes choice",
		"最短时长":              "Shortest length",
		"跳过短于此长度的视频，图文不受影响": "Skip videos shorter than this. Photo posts are not affected",
		"最短时长选择":            "Shortest length choice",
		"最长时长":              "Longest length",
		"跳过长于此长度的视频":        "Skip videos longer than this",
		"最长时长选择":            "Longest length choice",
		"屏蔽关键词":             "Blocked keywords",
		"标题或 #话题 含这些词的视频不出现，不区分大小写": "Hide videos whose caption or #hashtags contain these words, ignoring case",
		"添加推荐屏蔽词":    "Add blocked keyword",
		"已屏蔽作者 (%d)": "Blocked creators (%d)",
		"在视频的「更多」里屏蔽作者，点名字移除": "Block a creator from a video's More menu. Click a name to remove it",
		"清空推荐流过滤规则":           "Clear For You filter rules",
		"关闭以上全部规则并清空屏蔽词与作者":   "Turn off all the rules above and clear blocked keywords and creators",
		"全部清空":  "Clear all",
		"移除 %s": "Remove %s",
	}
	for zh, en := range entries {
		if _, exists := enText[zh]; !exists {
			enText[zh] = en
		}
	}
}
