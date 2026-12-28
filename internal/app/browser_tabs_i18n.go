package app

func init() {
	for zh, en := range map[string]string{
		"新标签页":           "New Tab",
		"新建标签页":          "New Tab",
		"开启标签页模式":        "Enable Browser Tab Mode",
		"退出标签页模式":        "Exit Browser Tab Mode",
		"顶部水平标签栏":        "Top Horizontal Tab Bar",
		"左侧竖向标签栏":        "Left Vertical Tab Bar",
		"输入关键词搜索或粘贴视频链接": "Search keywords or paste a video URL",
		"地址与搜索栏":         "Address and search bar",
	} {
		if _, exists := enText[zh]; !exists {
			enText[zh] = en
		}
	}
}
