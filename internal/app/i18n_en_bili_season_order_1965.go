package app

var enTextBiliSeasonOrder1965 = map[string]string{
	"检测到本合集顺序与发布时间不一致，是否按发布时间重排？":          "This collection is not in order of publish time. Sort it by publish time?",
	"只在本机按从早到晚重排，连播也按新顺序；之后可在「选集」里随时切回原序。": "Sorted oldest first on this device only, and autoplay follows. You can switch back any time in the episode list.",
	"否，保持原序":      "No, keep the order",
	"是，重排":        "Yes, sort",
	"合集按发布时间排列":   "Collection by publish time",
	"合集按 B 站原序排列": "Collection in Bilibili's order",
	"恢复原序":        "Original order",
	"按发布时间":       "By publish time",
	"现在按发布时间从早到晚排列，点击恢复 B 站的顺序": "Sorted by publish time, oldest first. Click for Bilibili's order",
	"现在是 B 站的顺序，点击按发布时间从早到晚排列":  "In Bilibili's order. Click to sort by publish time, oldest first",
}

func init() { enText = mergeEnText(enText, enTextBiliSeasonOrder1965) }
