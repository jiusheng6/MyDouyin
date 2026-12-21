package app

// Register English translations for MyHongguo multi-season grouping and
// waterfall layout controls (#509) without modifying i18n_en.go.
func init() {
	entries := map[string]string{
		"列表视图":                "List view",
		"瀑布流":                 "Waterfall",
		"瀑布流视图":               "Waterfall view",
		"共 %d 季":              "%d seasons",
		"共 %d 季 · 合计 %d 集":    "%d seasons · %d episodes in all",
		"展开 %d 季":             "Expand %d seasons",
		"已上线 %d 季":            "%d online",
		"待上线 %d 季":            "%d upcoming",
		"已上线 %d 季 / 待上线 %d 季": "%d online / %d upcoming",
		"第%d部":                "Part %d",
		"第%d期":                "Volume %d",
		"第%d辑":                "Series %d",
	}
	for zh, en := range entries {
		if _, exists := enText[zh]; !exists {
			enText[zh] = en
		}
	}
}
