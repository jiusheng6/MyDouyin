package app

// enTextDyDrama1236: English strings for Douyin creator short-drama tab and enhanced drama browse (#1236).
var enTextDyDrama1236 = map[string]string{
	"短剧：":      "Drama: ",
	"短剧：%s":    "Drama: %s",
	"该作者暂无短剧":  "This creator has no short dramas yet",
	"暂无短剧":     "No short dramas yet",
	"暂无收藏的短剧":  "No saved short dramas yet",
	"更新至 %d 集": "Updated to Ep. %d",
	"小剧场推荐":    "Recommended",
	"我的收藏短剧":   "Saved Dramas",
	"短剧栏目":     "Drama section",
	"%s 播放":    "%s views",
	"从第 1 集播放": "Play Ep. 1",
	"登录后可查看收藏的短剧与合集": "Sign in to view your saved short dramas and series",
}

func init() {
	enText = mergeEnText(enText, enTextDyDrama1236)
}
