package app

func init() {
	for zh, en := range map[string]string{
		"评论区查找":      "Find in comments",
		"查找评论或用户名":   "Find comment or username",
		"上一个匹配":      "Previous match",
		"下一个匹配":      "Next match",
		"关闭评论查找":     "Close comment search",
		"加载更多评论继续查找": "Load more comments to continue searching",
	} {
		if _, ok := enText[zh]; !ok {
			enText[zh] = en
		}
	}
}
