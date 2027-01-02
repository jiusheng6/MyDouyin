package app

func init() {
	enText = mergeEnText(enText, map[string]string{
		"按应用设置主题": "Theme by app",
		"让某个应用固定用浅色或深色，或换一种主题色，切到它时自动生效，其余跟随上面的主题模式。插件的主题在它自己的设置里": "Keep an app light or dark, or give it another accent. It applies when you switch to that app; the rest follow the theme above. A plugin's theme is in its own settings",
		"%s主题选择":   "%s theme",
		"%s主题色：%s": "%s accent: %s",
	})
}
