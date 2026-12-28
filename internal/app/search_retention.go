package app

import (
	"fmt"
	"time"

	"douyin/internal/hub"
	"github.com/egoist/mygo/ui"
)

type searchRetentionChoice struct {
	days  int
	label string
}

var searchRetentionChoices = []searchRetentionChoice{
	{days: 30, label: "30 天"},
	{days: 90, label: "90 天"},
	{days: 180, label: "180 天"},
	{days: hub.DefaultSearchRetentionDays, label: "1 年"},
	{days: hub.SearchRetentionUnlimited, label: "长期保存"},
}

type searchPruneChoice struct {
	key   string
	days  int
	label string
}

var searchPruneChoices = []searchPruneChoice{
	{key: "7d", days: 7, label: "7 天前"},
	{key: "30d", days: 30, label: "30 天前"},
	{key: "90d", days: 90, label: "3 个月前"},
	{key: "365d", days: 365, label: "1 年前"},
}

func normalizeSearchRetentionDays(days int) int {
	if days < 0 {
		return hub.SearchRetentionUnlimited
	}
	if days == 0 {
		return hub.DefaultSearchRetentionDays
	}
	for _, opt := range searchRetentionChoices {
		if opt.days == days {
			return days
		}
	}
	return days
}

func searchRetentionLabel(days int) string {
	days = normalizeSearchRetentionDays(days)
	for _, opt := range searchRetentionChoices {
		if opt.days == days {
			return opt.label
		}
	}
	return "1 年"
}

func (a *app) effectiveSearchRetentionDays() int {
	return normalizeSearchRetentionDays(a.searchRetentionDays)
}

func (a *app) setSearchRetentionDays(days int) {
	days = normalizeSearchRetentionDays(days)
	a.searchRetentionDays = days
	if a.hub != nil {
		a.hub.SetSearchRetentionDays(days)
	}
}

func (a *app) pruneSearchesBeforeDays(days int, label string) int {
	if a.hub == nil || days <= 0 {
		return 0
	}
	cutoff := time.Now().AddDate(0, 0, -days)
	removed := a.hub.ForgetSearchesOlderThan(cutoff)
	if removed > 0 {
		a.toast = fmt.Sprintf("已删除 %d 条搜索记录（%s）", removed, label)
	} else {
		a.toast = fmt.Sprintf("没有 %s 的搜索记录", label)
	}
	return removed
}

func (a *app) settingsSearchRetentionRows(s *settingsUI) {
	c := s.c
	s.row("搜索历史保留时长", "超出保留时长的搜索记录会自动清理，默认保存 1 年", func() {
		opts := make([]string, len(searchRetentionChoices))
		for i, opt := range searchRetentionChoices {
			opts[i] = opt.label
		}
		s.seg("searchRetention", "搜索历史保留时长", searchRetentionLabel(a.effectiveSearchRetentionDays()), opts, func(pick string) {
			for _, opt := range searchRetentionChoices {
				if opt.label == pick {
					a.setSearchRetentionDays(opt.days)
					break
				}
			}
		})
	})
	s.row("清理旧搜索历史", "按时间范围删除指定时间之前的搜索记录", func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			for _, opt := range searchPruneChoices {
				if ui.Button(c.Key("search-prune:"+opt.key), tl("删除 "+opt.label)).Clicked() {
					a.pruneSearchesBeforeDays(opt.days, opt.label)
				}
			}
		})
	})
}
