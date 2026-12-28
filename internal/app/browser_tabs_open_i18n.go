package app

func init() {
	for zh, en := range map[string]string{
		"在后台新标签页打开": "Open in New Background Tab",
		"在新标签页打开":   "Open in New Tab",
		"快速预览":      "Quick Preview",
		"小红书":       "Xiaohongshu",
		"已打开的标签页":   "Open Tabs",
		"切换到标签页":    "Switch to Tab",
		"最近历史":      "Recent History",
		"历史搜索":      "Recent Searches",
		"从剪贴板打开链接":  "Open Link from Clipboard",
		"忽略剪贴板链接":   "Dismiss Clipboard Link",
	} {
		if _, exists := enText[zh]; !exists {
			enText[zh] = en
		}
	}
}
