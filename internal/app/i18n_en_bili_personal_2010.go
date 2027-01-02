package app

func init() {
	enText = mergeEnText(enText, map[string]string{
		"个人":    "Personal",
		"空间":    "Space",
		"个人空间":  "My space",
		"我的收藏夹": "My favorites",
		"动态、收藏、历史和个人空间": "Feed, favorites, history and my space",
	})
}
