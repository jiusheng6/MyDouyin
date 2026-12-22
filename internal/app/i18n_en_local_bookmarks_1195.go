package app

var enTextLocalBookmarks1195 = map[string]string{
	"本地收藏":                      "Local bookmarks",
	"已本地收藏":                     "Bookmarked",
	"加入本地收藏":                    "Add to local bookmarks",
	"取消本地收藏":                    "Remove local bookmark",
	"本地收藏 %s":                   "Bookmark %s locally",
	"取消本地收藏 %s":                 "Remove %s from local bookmarks",
	"已加入本地收藏":                   "Added to local bookmarks",
	"已取消本地收藏":                   "Removed from local bookmarks",
	"未登录账号，已保存到「本地收藏」":          "Not signed in; saved to Local bookmarks",
	"已从「本地收藏」移除":                "Removed from Local bookmarks",
	"观看记录":                      "Watch history",
	"搜索本地收藏":                    "Search local bookmarks",
	"搜索本地收藏…":                   "Search local bookmarks…",
	"没有匹配的本地收藏":                 "No matching local bookmarks",
	"还没有本地收藏":                   "No local bookmarks yet",
	"在任意模式的播放页、笔记页或观看记录里点星标即可本地收藏，无需登录且不会被历史记录覆盖。": "Click the star in any player, note view, or watch history entry to bookmark locally without signing in. Local bookmarks are never evicted by watch history.",
}

func init() {
	enText = mergeEnText(enText, enTextLocalBookmarks1195)
}
