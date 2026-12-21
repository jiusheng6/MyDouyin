package app

// enTextHGAuthor1268: English strings for Hongguo drama author and lazy same-author list (#1268).
var enTextHGAuthor1268 = map[string]string{
	"查看同作者剧集":    "View author's dramas",
	"作者：%s":      "Author: %s",
	"同作者其他剧集":    "More by this author",
	"共 %d 部":     "%d dramas",
	"正在加载同作者剧集…": "Loading author's dramas…",
	"加载失败，点击重试":  "Failed to load, tap to retry",
	"暂无该作者的其他剧集": "No other dramas by this author",
}

func init() {
	enText = mergeEnText(enText, enTextHGAuthor1268)
}
