package app

// English translations for the secondary-pane MyTV menu and live search (#508),
// registered without modifying i18n_en.go.
func init() {
	entries := map[string]string{
		"点播":            "VOD",
		"搜索影片或直播频道":     "Search movies or live channels",
		"直播频道":          "Live Channels",
		"点播结果":          "VOD Results",
		"没有匹配的频道":       "No matching channels",
		"正在载入订阅…":       "Loading subscription…",
		"先在 MyTV 里添加订阅": "Add a subscription in MyTV first",
		"添加带 M3U / TXT 直播源的订阅后即可在这里直接看直播": "Add a subscription with an M3U / TXT live source to watch live TV here",
	}
	for zh, en := range entries {
		if _, exists := enText[zh]; !exists {
			enText[zh] = en
		}
	}
}
