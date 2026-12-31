package app

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hub"
	"douyin/internal/netproxy"
	"douyin/internal/plugin"
)

var pluginMarketFilterOpts = []struct {
	code  string
	label string
}{
	{"all", "全部"},
	{"installed", "已安装"},
	{plugin.GroupVODDrama, "影视剧集"},
	{plugin.GroupShortVideo, "短视频"},
	{"other", "其他"},
}

func (a *app) updatablePluginItems() []plugin.MarketItem {
	if a == nil || len(a.pluginMarketItems) == 0 {
		return nil
	}
	reg := a.ensurePluginRegistry()
	if reg == nil {
		return nil
	}
	var out []plugin.MarketItem
	for _, it := range a.pluginMarketItems {
		id := strings.TrimSpace(it.ID)
		if id == "" || strings.TrimSpace(it.Version) == "" {
			continue
		}
		if !it.Official && (it.ReplacesOfficial || plugin.IsOfficialID(id)) {
			continue // only the official market updates an official plugin
		}
		inst, ok := reg.Manifest(id)
		if !ok || strings.TrimSpace(inst.Version) == "" {
			continue
		}
		if _, lacks := it.HostGap(); !lacks && plugin.CompareVersions(it.Version, inst.Version) > 0 {
			out = append(out, it)
		}
	}
	return out
}

func (a *app) pluginUpdateCount() int {
	return len(a.updatablePluginItems())
}

func (a *app) watchPluginUpdates() {
	if a == nil || testing.Testing() {
		return
	}
	go func() {
		for {
			a.post(func() {
				a.checkPluginUpdates()
			})
			time.Sleep(updateEvery)
		}
	}()
}

func (a *app) checkPluginUpdates() {
	if a == nil {
		return
	}
	a.ensurePluginRegistry()
	a.refreshPluginMarket(false)
}

func (a *app) ensurePluginMarketLoaded() {
	if a.pluginMarketSeeded {
		return
	}
	a.pluginMarketSeeded = true
	if len(a.pluginMarketItems) == 0 {
		a.pluginMarketItems = plugin.SeedMarketItems()
	}
	a.refreshPluginMarket(false)
}

func (a *app) refreshPluginMarket(showToast bool) {
	if a.pluginMarketLoading {
		return
	}
	a.pluginMarketLoading = true
	if showToast {
		netproxy.InvalidateReleaseIndex()
	}
	sources := slices.Clone(a.pluginMarketURLs)
	proxyURL := strings.TrimSpace(a.proxyURL)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		hc := plugin.NewMarketHTTPClient(proxyURL)
		items, err := plugin.FetchMarket(ctx, hc, sources)
		a.post(func() {
			a.pluginMarketLoading = false
			if len(items) > 0 {
				a.pluginMarketItems = items
				a.pluginMarketSeeded = true
			}
			if a.pluginAutoUpdate {
				a.autoInstallUpdatablePlugins()
			}
			if showToast {
				if err != nil {
					a.toast = formatMarketRefreshError(err)
				} else {
					a.toast = fmt.Sprintf("插件市场已刷新（共 %d 款插件）", len(a.pluginMarketItems))
				}
			}
		})
	}()
}

func formatMarketRefreshError(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	if strings.Contains(strings.ToLower(msg), "proxyconnect") {
		return "刷新市场失败：代理连接失败，请检查设置 -> 网络 -> 海外网络代理"
	}
	return "刷新市场源失败（仅显示本地列表）：" + netproxy.FormatReleaseError(err)
}

func marketItemLabel(it plugin.MarketItem) string {
	if uiEnglish.Load() {
		if s := strings.TrimSpace(it.LabelEn); s != "" {
			return s
		}
		if s := strings.TrimSpace(it.Name); s != "" && !hasHan(s) {
			return s
		}
		return it.ID
	}
	return pluginFirstNonEmpty(it.Label, it.Name, it.ID)
}

func marketItemDesc(it plugin.MarketItem) string {
	if uiEnglish.Load() {
		if s := strings.TrimSpace(it.DescriptionEn); s != "" {
			return s
		}
		if !hasHan(it.Description) && strings.TrimSpace(it.Description) != "" {
			return it.Description
		}
		return "One-click moejs streaming platform plugin"
	}
	if s := strings.TrimSpace(it.Description); s != "" {
		return s
	}
	return "基于 moejs 运行时的流媒体平台扩展插件"
}

func marketItemTags(it plugin.MarketItem) []string {
	if uiEnglish.Load() {
		if len(it.TagsEn) > 0 {
			return it.TagsEn
		}
		var out []string
		for _, t := range it.Tags {
			tr := tl(t)
			if !hasHan(tr) {
				out = append(out, tr)
			}
		}
		return out
	}
	if len(it.Tags) > 0 {
		return it.Tags
	}
	var out []string
	for _, capName := range it.Capabilities {
		switch capName {
		case plugin.CapAISearch:
			out = append(out, "AI 找片")
		case plugin.CapShortDrama:
			out = append(out, "竖屏短剧")
		case plugin.CapCalendar:
			out = append(out, "追剧周表")
		case plugin.CapDanmaku:
			out = append(out, "弹幕")
		case plugin.CapSettings:
			out = append(out, "插件设置")
		case plugin.CapPlayProgress:
			out = append(out, "进度同步")
		}
	}
	return out
}

func marketMatchesGroupFilter(group, filterCode string, installed bool) bool {
	switch filterCode {
	case "", "all":
		return true
	case "installed":
		return installed
	case plugin.GroupVODDrama:
		return group == "" || group == plugin.GroupVODDrama
	case plugin.GroupShortVideo:
		return group == plugin.GroupShortVideo || group == plugin.GroupHongguo
	case "other":
		return group != "" && group != plugin.GroupVODDrama && group != plugin.GroupShortVideo && group != plugin.GroupHongguo
	default:
		return group == filterCode
	}
}

func (a *app) settingsPluginsBody(s *settingsUI) {
	c := s.c
	a.ensurePluginMarketLoaded()

	installedMap := map[string]plugin.Manifest{}
	for _, m := range a.pluginManifests() {
		installedMap[m.ID] = m
	}

	if s.searching() {
		s.group("插件市场", func() {
			s.row("自动静默更新", "后台检测到新版插件时自动下载并热更新，不打断正在播放的视频", func() {
				if ui.Switch(c.Key("plg-auto-upd-srch"), &a.pluginAutoUpdate).Label(tl("自动静默更新开关")).Changed() && a.pluginAutoUpdate {
					a.autoInstallUpdatablePlugins()
				}
			})
			for _, it := range a.mergedMarketItems(installedMap) {
				it := it
				inst, isInstalled := installedMap[it.ID]
				a.renderMarketSearchRow(s, it, inst, isInstalled)
				a.pluginConsentPanel(c, it.ID)
			}
		})
		return
	}

	// 1. What the list shows, and where more plugins come from.
	curFilter := cmp.Or(a.pluginMarketFilter, "all")
	curLabel := pluginMarketFilterOpts[0].label
	var filterLabels []string
	for _, f := range pluginMarketFilterOpts {
		filterLabels = append(filterLabels, f.label)
		if f.code == curFilter {
			curLabel = f.label
		}
	}
	ui.Row(c.Key("plg-mkt-bar")).AlignItems(ui.Center).Gap(8).Children(func() {
		s.seg("plg-mkt-filter", "插件分类筛选", curLabel, filterLabels, func(picked string) {
			for _, f := range pluginMarketFilterOpts {
				if f.label == picked {
					a.pluginMarketFilter = f.code
					break
				}
			}
		})
		ui.Spacer(c)
		open := a.pluginSourcesOpen
		b := ui.ButtonBase(c.Key("plg-mkt-sources-toggle")).Row().Height(32).PaddingX(10).Gap(6).Radius(8).Shrink(0).
			AlignItems(ui.Center).FocusRing(false).Expanded(open).Label(tl("来源与更新"))
		if open || b.Hovered() || b.FocusVisible() {
			b.Background(pal.hover)
		}
		b.Children(func() {
			ui.Text(c, tl("来源与更新")).FontSize(12).FontWeight(500).TextColor(onOff(open, pal.strong, pal.muted)).SingleLine()
			ui.Icon(c, onOff(open, iconChevronUp, iconChevronDown)).Size(13, 13).TextColor(pal.muted)
		})
		if b.Clicked() {
			a.pluginSourcesOpen = !open
		}
	})
	if a.pluginSourcesOpen {
		a.pluginSourcesPanel(c)
	}
	a.pluginConsentPanel(c, "")

	// 2. Updates waiting, only while there are some.
	if updatable := a.updatablePluginItems(); len(updatable) > 0 {
		updating := slices.ContainsFunc(updatable, func(it plugin.MarketItem) bool {
			return a.pluginInstalling[strings.TrimSpace(it.ID)]
		})
		ui.Row(c.Key("plg-mkt-updates")).Margin(12, 0, 0, 0).Padding(8, 8, 8, 16).Gap(8).Radius(10).AlignItems(ui.Center).
			Background(pal.accent.Alpha(0.1)).Children(func() {
			ui.Text(c, tl(fmt.Sprintf("有 %d 款可更新", len(updatable)))).FontSize(12.5).FontWeight(boldWeight(600)).
				TextColor(pal.strong).Grow(1).Shrink(1).MinWidth(0).SingleLine()
			if pluginActionButton(c, "plg-mkt-upd-all", onOff(updating, "更新中…", "全部更新"), "", true, !updating) {
				a.updateAllPlugins(false)
			}
		})
	}

	// 3. The plugins: those installed, then those there are to install.
	var installed, available []plugin.MarketItem
	for _, it := range a.mergedMarketItems(installedMap) {
		_, isInstalled := installedMap[it.ID]
		if !marketMatchesGroupFilter(it.Group, a.pluginMarketFilter, isInstalled) {
			continue
		}
		if isInstalled {
			installed = append(installed, it)
		} else {
			available = append(available, it)
		}
	}
	if len(a.pluginMarketURLs) > 0 { // what the user's own sources add comes first
		slices.SortStableFunc(available, func(x, y plugin.MarketItem) int {
			return onOff(x.Official, 1, 0) - onOff(y.Official, 1, 0)
		})
	}
	if len(installed)+len(available) == 0 {
		ui.Column(c.Key("plg-mkt-empty")).Margin(14, 0, 0, 0).Padding(28, 16, 28, 16).Radius(12).AlignItems(ui.Center).
			Background(pal.hover).Border(1, pal.hairline).Children(func() {
			ui.Text(c, tl("暂无匹配的插件")).FontSize(13).TextColor(pal.muted)
		})
		return
	}
	section := func(key, title string, items []plugin.MarketItem) {
		if len(items) == 0 {
			return
		}
		ui.Text(c, tl(fmt.Sprintf(title, len(items)))).FontSize(12).FontWeight(boldWeight(600)).TextColor(pal.muted).Margin(16, 4, 8, 4)
		ui.Column(c.Key(key)).Radius(12).Background(pal.hover).Border(1, pal.hairline).Clip().Children(func() {
			for i, it := range items {
				if i > 0 {
					ui.Box(c.Key("plg-line-"+it.ID)).Height(1).Margin(0, 16, 0, 68).Background(pal.hairline)
				}
				inst, isInstalled := installedMap[it.ID]
				a.renderMarketCard(c, it, inst, isInstalled)
				a.pluginConsentPanel(c, it.ID)
			}
		})
	}
	section("plg-mkt-installed", "已安装 %d 款", installed)
	section("plg-mkt-available", "可安装 %d 款", available)
}

// pluginSourcesPanel is 来源与更新: a plugin or a market source by its link,
// the sources added so, and whether updates install themselves.
func (a *app) pluginSourcesPanel(c *ui.Context) {
	ui.Column(c.Key("plg-mkt-sources")).Margin(10, 0, 0, 0).Padding(14, 16, 14, 16).Gap(12).Radius(12).
		Background(pal.hover).Border(1, pal.hairline).Children(func() {
		ui.Row(c.Key("plg-mkt-url-row")).Gap(8).AlignItems(ui.Center).Children(func() {
			focused := c.Focused(a.pluginMarketURLBox)
			ui.Row(c.Key("plg-mkt-url-wrap")).Grow(1).MinWidth(0).Height(34).PaddingX(10).Gap(6).Radius(8).AlignItems(ui.Center).
				Background(pal.searchTint).Border(1, onOff(focused, pal.focusBorder, pal.searchBorder)).Children(func() {
				ui.Icon(c, iconSettingsNetwork).Size(14, 14).TextColor(pal.muted)
				in := ui.TextInputBase(c.Key("plg-mkt-url-in"), &a.pluginMarketDraft).Bind(&a.pluginMarketURLBox).
					Grow(1).MinWidth(0).Placeholder(tl("输入插件链接、GitHub 仓库地址或市场源 JSON…")).
					FontSize(12.5).Label(tl("插件链接或市场源地址"))
				if a.pluginMarketDraft != "" {
					if iconButton(c.Key("plg-mkt-url-clear"), iconClose, 11, pal.muted, "清空输入").Clicked() {
						a.pluginMarketDraft = ""
					}
				}
				if in.Submitted() && strings.TrimSpace(a.pluginMarketDraft) != "" && !a.pluginURLPulling {
					a.pullFromURLInput(a.pluginMarketDraft)
				}
			})

			canPull := strings.TrimSpace(a.pluginMarketDraft) != "" && !a.pluginURLPulling
			pullLabel := onOff(a.pluginURLPulling, "拉取中…", "拉取安装")
			pullBtn := ui.ButtonBase(c.Key("plg-mkt-url-btn")).Height(34).PaddingX(14).Radius(8).Center().FocusRing(false).
				Disabled(!canPull).Label(tl(pullLabel))
			if canPull {
				pullBtn.Background(onOff(pullBtn.Hovered() || pullBtn.FocusVisible(), pal.accent.Alpha(0.88), pal.accent))
			} else {
				pullBtn.Background(pal.press).Border(1, pal.hairline)
			}
			pullBtn.Children(func() {
				ui.Text(c, tl(pullLabel)).FontSize(12.5).FontWeight(boldWeight(600)).
					TextColor(onOff(canPull, ui.Hex("#ffffff"), pal.muted)).SingleLine()
			})
			if pullBtn.Clicked() && canPull {
				a.pullFromURLInput(a.pluginMarketDraft)
			}
		})
		for _, srcURL := range a.pluginMarketURLs {
			ui.Row(c.Key("plg-mkt-src-" + srcURL)).Gap(10).AlignItems(ui.Center).Children(func() {
				rawText(c, srcURL).FontSize(12).TextColor(pal.text).Grow(1).Shrink(1).MinWidth(0).SingleLine()
				if ui.Button(c.Key("plg-mkt-src-rm-"+srcURL), tl("移除源")).Clicked() {
					a.pluginMarketURLs = slices.DeleteFunc(slices.Clone(a.pluginMarketURLs), func(u string) bool { return u == srcURL })
					a.refreshPluginMarket(true)
				}
			})
		}

		ui.Box(c).Height(1).Background(pal.hairline)
		ui.Row(c.Key("plg-mkt-auto-upd-row")).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Gap(2).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				ui.Text(c, tl("自动静默更新")).FontSize(12.5).FontWeight(500).TextColor(pal.text).SingleLine()
				ui.Text(c, tl("后台检测到新版插件时自动下载并热更新，不打断正在播放的视频")).FontSize(11.5).TextColor(pal.muted)
			})
			if ui.Switch(c.Key("plg-auto-upd"), &a.pluginAutoUpdate).Label(tl("自动静默更新开关")).Changed() && a.pluginAutoUpdate {
				a.autoInstallUpdatablePlugins()
			}
		})
	})
}

func (a *app) mergedMarketItems(installedMap map[string]plugin.Manifest) []plugin.MarketItem {
	items := slices.Clone(a.pluginMarketItems)
	if len(items) == 0 {
		items = plugin.SeedMarketItems()
	}
	seen := make(map[string]bool, len(items))
	for _, it := range items {
		seen[it.ID] = true
	}
	// Append any locally or URL-installed plugins not present in market index.
	for _, m := range a.pluginManifests() {
		if seen[m.ID] {
			continue
		}
		seen[m.ID] = true
		items = append(items, plugin.MarketItem{
			ID:           m.ID,
			Name:         m.Name,
			Label:        m.Label,
			Version:      pluginFirstNonEmpty(m.Version, "1.0.0"),
			Group:        m.EffectiveGroup(),
			AccentColor:  m.EffectiveAccent(),
			Capabilities: slices.Clone(m.Capabilities),
			IconPNG:      m.PNGBytes,
		})
	}
	return items
}

func (a *app) renderMarketSearchRow(s *settingsUI, it plugin.MarketItem, inst plugin.Manifest, isInstalled bool) {
	c := s.c
	label := marketItemLabel(it)
	desc := marketItemDesc(it)
	if host := marketSourceHost(it); host != "" {
		desc = host + " · " + desc
	}
	pulling := a.pluginInstalling != nil && a.pluginInstalling[it.ID]
	asking := a.pluginConsentFor(it.ID) != nil
	hasUpdate := isInstalled && it.Version != "" && inst.Version != "" && plugin.CompareVersions(it.Version, inst.Version) > 0
	install := "一键安装"
	if gap, lacks := it.HostGap(); lacks && (!isInstalled || hasUpdate) {
		install, hasUpdate = marketGapLabel(gap), false
		desc = tl(marketGapHint(gap, it.Version, isInstalled)) + " · " + desc
	}
	s.row(label, desc, func() {
		ui.Row(c.Key("plg-srch-act-" + it.ID)).Gap(8).AlignItems(ui.Center).Children(func() {
			if !isInstalled {
				btnLbl := pluginInstallLabel(pulling, asking, install)
				if ui.Button(c.Key("plg-srch-inst-"+it.ID), tl(btnLbl)).Disabled(pulling || asking).Clicked() {
					a.pullAndInstallMarketItem(it)
				}
			} else {
				if hasUpdate {
					updLbl := pluginInstallLabel(pulling, asking, "更新")
					if ui.Button(c.Key("plg-srch-upd-"+it.ID), tl(updLbl)).Disabled(pulling || asking).Clicked() {
						a.pullAndInstallMarketItem(it)
					}
				}
				if ui.Button(c.Key("plg-srch-open-"+it.ID), tl("打开")).Clicked() {
					a.settingsOpen = false
					a.switchMode(pluginMode(it.ID))
				}
				if ui.Button(c.Key("plg-srch-rm-"+it.ID), tl("卸载")).Disabled(pulling).Clicked() {
					a.uninstallPlugin(it.ID)
				}
			}
		})
	})
}

// renderMarketCard is a plugin's row in 插件市场. One installed is a line with
// 打开, its 播放偏好 folded below it and the rest under ⋯; one to install says
// more of what it is.
func (a *app) renderMarketCard(c *ui.Context, it plugin.MarketItem, inst plugin.Manifest, isInstalled bool) {
	accent := parsePluginAccent(cmp.Or(strings.TrimSpace(it.AccentColor), "#6366F1"))
	label := marketItemLabel(it)
	desc := marketItemDesc(it)
	pulling := a.pluginInstalling[it.ID]
	asking := a.pluginConsentFor(it.ID) != nil
	verifying := a.pluginVerifying[it.ID]
	prefsOpen := isInstalled && a.pluginPrefsOpen == it.ID

	verText := strings.TrimSpace(it.Version)
	if isInstalled && strings.TrimSpace(inst.Version) != "" {
		verText = strings.TrimSpace(inst.Version)
	}
	if verText != "" && !strings.HasPrefix(verText, "v") {
		verText = "v" + verText
	}
	hasUpdate := isInstalled && it.Version != "" && inst.Version != "" && plugin.CompareVersions(it.Version, inst.Version) > 0
	install, gapHint := "一键安装", ""
	if gap, lacks := it.HostGap(); lacks && (!isInstalled || hasUpdate) {
		install, gapHint, hasUpdate = marketGapLabel(gap), marketGapHint(gap, it.Version, isInstalled), false
	}

	ui.Row(c.Key("plg-card-"+it.ID)).Padding(12, 14, 12, 16).Gap(12).AlignItems(ui.Center).Children(func() {
		iconBytes := it.IconPNG
		if isInstalled && len(inst.PNGBytes) > 0 {
			iconBytes = inst.PNGBytes
		}
		if bmp := decodePluginLogoBitmap(iconBytes); bmp != nil {
			ui.Image(c, bmp).Size(40, 40).Radius(10).Shrink(0)
		} else {
			firstCh := "P"
			if r, _ := utf8.DecodeRuneInString(label); r != utf8.RuneError {
				firstCh = strings.ToUpper(string(r))
			}
			ui.Box(c).Size(40, 40).Radius(10).Shrink(0).Center().Background(accent.Alpha(0.18)).Children(func() {
				rawText(c, firstCh).FontSize(16).FontWeight(boldWeight(700)).TextColor(accent)
			})
		}

		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(7).Children(func() {
				rawText(c, label).FontSize(13.5).FontWeight(boldWeight(600)).TextColor(pal.strong).Shrink(1).MinWidth(0).SingleLine()
				if verText != "" {
					rawText(c, verText).FontSize(11.5).TextColor(pal.muted).Shrink(0).SingleLine()
				}
				if hasUpdate {
					marketPill(c, "有更新", pal.accent.Alpha(0.14), pal.accent)
				}
				if !it.Official {
					marketPill(c, "第三方", pal.press, pal.muted)
				}
				if host := marketSourceHost(it); host != "" {
					rawText(c, host).FontSize(11.5).TextColor(pal.muted).Shrink(1).MinWidth(0).SingleLine().Tooltip(rawStr(host))
				}
				if verifying {
					ui.Text(c, tl("校验中…")).FontSize(11.5).TextColor(pal.muted).SingleLine()
				}
			})
			if gapHint != "" {
				ui.Text(c, tl(gapHint)).FontSize(12).TextColor(pal.accent)
			}
			if isInstalled {
				rawText(c, desc).FontSize(12).TextColor(pal.muted).SingleLine().Tooltip(rawStr(desc))
				return
			}
			rawText(c, desc).FontSize(12).TextColor(pal.muted).MaxLines(2)
			tags := slices.DeleteFunc(slices.Clone(marketItemTags(it)), func(tag string) bool {
				return strings.EqualFold(tag, "官方精选") || strings.EqualFold(tag, "Official")
			})
			if len(tags) > 0 {
				rawText(c, strings.Join(tags, " · ")).FontSize(11).TextColor(pal.faint).SingleLine()
			}
		})

		ui.Row(c.Key("plg-act-" + it.ID)).Gap(4).AlignItems(ui.Center).Shrink(0).Children(func() {
			if !isInstalled {
				if pluginActionButton(c, "plg-install-"+it.ID, pluginInstallLabel(pulling, asking, install), label, false, !pulling && !asking) {
					a.pullAndInstallMarketItem(it)
				}
				return
			}
			if hasUpdate && pluginActionButton(c, "plg-upd-"+it.ID, pluginInstallLabel(pulling, asking, "更新"), "", true, !pulling && !asking) {
				a.pullAndInstallMarketItem(it)
			}
			if ui.Button(c.Key("plg-open-"+it.ID), tl("打开")).Clicked() {
				a.settingsOpen = false
				a.switchMode(pluginMode(it.ID))
			}
			changed := a.pluginInputPref(it.ID) != pluginInputPrefs{}
			prefs := iconButton(c.Key("plg-prefs-"+it.ID), iconSliders, 15, onOff(prefsOpen || changed, pal.accent, pal.muted), "播放偏好").
				Expanded(prefsOpen).Tooltip(tl("播放偏好"))
			if prefs.Clicked() {
				a.pluginPrefsOpen = onOff(prefsOpen, "", it.ID)
			}
			a.pluginCardMenu(c, it.ID, pulling, verifying)
		})
	})
	if prefsOpen {
		ui.Box(c.Key("plg-prefs-box-"+it.ID)).Padding(0, 16, 14, 68).Children(func() {
			a.pluginInputControlRow(c, "plg-in-"+it.ID, it.ID)
		})
	}
}

// pluginCardMenu is an installed plugin's ⋯: what is seldom done to it.
func (a *app) pluginCardMenu(c *ui.Context, id string, pulling, verifying bool) {
	open := a.pluginMenuOpen == id
	more := iconButton(c.Key("plg-more-"+id), iconMore, 15, pal.muted, "更多操作").Expanded(open)
	if more.Clicked() {
		open = !open
		a.pluginMenuOpen = onOff(open, id, "")
	}
	if !open {
		return
	}
	ui.PopoverBase(c.Key("plg-menu-"+id), more, &open, func(panel ui.Element) {
		panel.AttachTo(more, ui.AnchorBottomRight, ui.AnchorTopRight).MarginTop(4).Width(132).Padding(5).Gap(1).Radius(10).
			Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 10, 28, -6, pal.cardShadow).
			Role(ui.RoleMenu).FocusGroup(ui.Vertical).Label(tl("更多操作"))
		item := func(ic *ui.SVG, label string, ink ui.Color, busy bool) bool {
			b := ui.ButtonBase(c.Key(label)).Role(ui.RoleMenuItem).Row().Height(32).PaddingX(9).Gap(9).Radius(7).
				AlignItems(ui.Center).Justify(ui.Start).FocusRing(false).Disabled(busy).Label(tl(label))
			if b.Hovered() || b.FocusVisible() {
				b.Background(pal.hover)
			}
			b.Children(func() {
				ui.Icon(c, ic).Size(14, 14).TextColor(ink)
				ui.Text(c, tl(label)).FontSize(12.5).TextColor(ink).SingleLine()
			})
			return b.Clicked()
		}
		if item(iconCheck, onOff(verifying, "校验中…", "自检"), pal.text, verifying) {
			open = false
			a.verifyPluginAsync(id)
		}
		if item(iconTrash, "卸载", pal.accent, pulling) {
			open = false
			a.uninstallPlugin(id)
		}
	})
	if !open && a.pluginMenuOpen == id {
		a.pluginMenuOpen = ""
	}
}

// pluginActionButton is a main action of 插件市场, reporting a click: solid
// for an update, tinted for an install, of which there is a whole list. Not
// live, it shows what is under way.
// pluginActionButton names the plugin it acts on, if any, to a screen reader.
func pluginActionButton(c *ui.Context, key, label, plugin string, solid, live bool) bool {
	b := ui.ButtonBase(c.Key(key)).Height(30).PaddingX(12).Radius(8).Shrink(0).Center().FocusRing(false).Disabled(!live).Label(rawStr(strings.TrimSpace(tl(label) + " " + plugin)))
	hot := b.Hovered() || b.FocusVisible()
	bg, ink := pal.accent.Alpha(onOff[float32](hot, 0.2, 0.12)), pal.accent
	switch {
	case !live:
		bg, ink = pal.press, pal.muted
	case solid:
		bg, ink = pal.accent.Alpha(onOff[float32](hot, 0.88, 1)), white
	}
	b.Background(bg).Children(func() {
		ui.Text(c, tl(label)).FontSize(12).FontWeight(boldWeight(600)).TextColor(ink).SingleLine()
	})
	return b.Clicked() && live
}

func marketPill(c *ui.Context, key string, bg, fg ui.Color) {
	ui.Box(c).Height(18).PaddingX(6).Radius(5).Center().Background(bg).Children(func() {
		ui.Text(c, tl(key)).FontSize(10.5).FontWeight(boldWeight(600)).TextColor(fg).SingleLine()
	})
}

// marketSourceHost is the host of the subscription it came from, empty for the
// official market's plugins and those installed from a link or a file.
func marketSourceHost(it plugin.MarketItem) string {
	u, err := url.Parse(it.Source)
	if err != nil {
		return ""
	}
	return u.Host
}

// marketGapLabel is on the button of a plugin this app cannot run, in place
// of 一键安装: a click tells why (pullAndInstallMarketItem).
func marketGapLabel(gap plugin.HostGap) string {
	return onOff(len(gap.Platforms) > 0, "不支持", "需升级")
}

// marketGapHint is why this app cannot run version of a plugin. Of an update,
// it says so: the version installed goes on working.
func marketGapHint(gap plugin.HostGap, version string, update bool) string {
	hint := fmt.Sprintf("需要更高版本客户端（缺少能力 %s）", gap.Feature)
	switch {
	case len(gap.Platforms) > 0:
		hint = fmt.Sprintf("当前设备不支持（缺少能力 %s）", gap.Feature)
	case gap.MinVersion != "":
		hint = fmt.Sprintf("需要更高版本客户端（缺少能力 %s，需要 v%s+）", gap.Feature, gap.MinVersion)
	}
	if update {
		return fmt.Sprintf("新版 v%s：%s", strings.TrimPrefix(version, "v"), hint)
	}
	return hint
}

func pluginInstallLabel(pulling, asking bool, idle string) string {
	if asking {
		return "等待确认"
	}
	return onOff(pulling, "安装中…", idle)
}

// pluginConsent is a downloaded plugin that is not official, waiting for
// 确认安装. What is confirmed is this very bundle: nothing is fetched again.
type pluginConsent struct {
	itemID   string // its card in 插件市场, "" for one pulled by link or path
	source   string
	bundle   plugin.Bundle
	manifest plugin.Manifest
	perms    plugin.Permissions
}

// pluginConsents are those waiting in each window, one per itemID.
var pluginConsents = struct {
	sync.Mutex
	of map[*app]map[string]*pluginConsent
}{of: map[*app]map[string]*pluginConsent{}}

func (a *app) pluginConsentFor(itemID string) *pluginConsent {
	pluginConsents.Lock()
	defer pluginConsents.Unlock()
	return pluginConsents.of[a][itemID]
}

// takePluginConsent ends the wait on itemID's plugin and returns it.
func (a *app) takePluginConsent(itemID string) *pluginConsent {
	pluginConsents.Lock()
	defer pluginConsents.Unlock()
	p := pluginConsents.of[a][itemID]
	delete(pluginConsents.of[a], itemID)
	if len(pluginConsents.of[a]) == 0 {
		delete(pluginConsents.of, a)
	}
	return p
}

// askPluginInstall shows what bundle may reach and installs nothing until
// 确认安装 is pressed.
func (a *app) askPluginInstall(itemID, source string, bundle plugin.Bundle) error {
	perms, err := plugin.BundlePermissions(bundle)
	if err != nil {
		return err
	}
	p := &pluginConsent{itemID: itemID, source: source, bundle: bundle, perms: perms}
	if err := json.Unmarshal(bundle.ManifestJSON, &p.manifest); err != nil {
		return err
	}
	if u, err := url.Parse(source); err == nil && u.User != nil {
		p.source = u.Redacted()
	}
	pluginConsents.Lock()
	defer pluginConsents.Unlock()
	if pluginConsents.of[a] == nil {
		pluginConsents.of[a] = map[string]*pluginConsent{}
	}
	pluginConsents.of[a][itemID] = p
	return nil
}

func (a *app) confirmPluginInstall(itemID string) {
	p := a.takePluginConsent(itemID)
	if p == nil {
		return
	}
	m, err := a.applyInstalledBundle(p.bundle)
	if err != nil {
		a.toast = "安装插件失败：" + err.Error()
		return
	}
	if itemID == "" {
		a.pluginMarketDraft = ""
		a.toast = fmt.Sprintf("已拉取并安装：%s", pluginDisplayLabel(m))
	}
}

// pluginConsentPanel is where a plugin that is not official says where it is
// from and what it may reach, with 确认安装 and 取消; nothing when none waits.
func (a *app) pluginConsentPanel(c *ui.Context, itemID string) {
	p := a.pluginConsentFor(itemID)
	if p == nil {
		return
	}
	id := strings.TrimSpace(p.manifest.ID)
	ui.Column(c.Key("plg-consent-"+itemID)).Margin(8, 14, 12, 14).Padding(12, 14, 12, 14).Gap(7).Radius(10).
		Background(pal.accent.Alpha(0.08)).Border(1, pal.accent.Alpha(0.35)).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, tl("安装前请确认权限")).FontSize(13).FontWeight(boldWeight(600)).TextColor(pal.strong).SingleLine()
			if p.perms.HasHighRisk {
				marketPill(c, "高风险权限", pal.accent.Alpha(0.14), pal.accent)
			}
		})
		name := pluginFirstNonEmpty(p.manifest.Label, p.manifest.Name, id) + " (" + id + ")"
		if v := strings.TrimSpace(p.manifest.Version); v != "" {
			name += " v" + strings.TrimPrefix(v, "v")
		}
		rawText(c, name).FontSize(12.5).TextColor(pal.text)
		ui.Row(c).Gap(8).Children(func() {
			ui.Text(c, tl("插件来源")).FontSize(12).TextColor(pal.muted).Shrink(0).SingleLine()
			rawText(c, p.source).FontSize(12).TextColor(pal.text).Grow(1).Shrink(1).MinWidth(0)
		})
		if plugin.IsOfficialID(id) {
			ui.Text(c, tl("它和官方插件用同一个 ID，安装后会替换官方插件")).FontSize(12).FontWeight(boldWeight(600)).TextColor(pal.accent)
		}
		for _, line := range p.perms.Summary() {
			ui.Text(c, tl(line)).FontSize(12).TextColor(pal.text)
		}
		ui.Row(c).Margin(4, 0, 0, 0).Gap(8).Justify(ui.End).AlignItems(ui.Center).Children(func() {
			if ui.Button(c.Key("plg-consent-no-"+itemID), tl("取消")).Clicked() {
				a.takePluginConsent(itemID)
			}
			if pluginActionButton(c, "plg-consent-yes-"+itemID, "确认安装", "", true, true) {
				a.confirmPluginInstall(itemID)
			}
		})
	})
}

// installPulledItem installs the bundle downloaded for it at once when it is
// official, and asks first when it is not.
func (a *app) installPulledItem(it plugin.MarketItem, bundle plugin.Bundle, silent bool) error {
	id := strings.TrimSpace(it.ID)
	var m plugin.Manifest
	if err := json.Unmarshal(bundle.ManifestJSON, &m); err != nil {
		return err
	}
	if strings.TrimSpace(m.ID) != id {
		return fmt.Errorf("市场里的 %s 下载到的插件包是 %q", id, m.ID)
	}
	if !it.Official {
		return a.askPluginInstall(id, cmp.Or(it.Source, it.DownloadURL), bundle)
	}
	_, err := a.applyInstalledBundleOpts(bundle, silent)
	return err
}

func (a *app) pullAndInstallMarketItem(it plugin.MarketItem) {
	id := strings.TrimSpace(it.ID)
	if id == "" || a.pluginConsentFor(id) != nil {
		return
	}
	if err := it.CheckHost(); err != nil {
		a.toast = err.Error()
		return
	}
	if a.pluginInstalling == nil {
		a.pluginInstalling = map[string]bool{}
	}
	if a.pluginInstalling[id] {
		return
	}
	a.pluginInstalling[id] = true
	proxyURL := strings.TrimSpace(a.proxyURL)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		hc := plugin.NewMarketHTTPClient(proxyURL)
		bundle, err := plugin.PullMarketItem(ctx, hc, it)
		a.post(func() {
			if a.pluginInstalling != nil {
				delete(a.pluginInstalling, id)
			}
			if err != nil {
				a.toast = "拉取插件失败：" + err.Error()
				return
			}
			if ierr := a.installPulledItem(it, bundle, false); ierr != nil {
				a.toast = "安装插件失败：" + ierr.Error()
			}
		})
	}()
}

func (a *app) pullFromURLInput(rawInput string) {
	target := strings.TrimSpace(rawInput)
	if target == "" || a.pluginURLPulling {
		return
	}
	a.pluginURLPulling = true
	proxyURL := strings.TrimSpace(a.proxyURL)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		hc := plugin.NewMarketHTTPClient(proxyURL)

		// 1. Check if URL is a MarketIndex subscription JSON (contains "plugins": [...]).
		if strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") {
			if idx, merr := plugin.FetchMarketIndex(ctx, hc, target); merr == nil && len(idx.Plugins) > 0 {
				a.post(func() {
					a.pluginURLPulling = false
					a.pluginMarketDraft = ""
					if !slices.Contains(a.pluginMarketURLs, target) {
						a.pluginMarketURLs = append(a.pluginMarketURLs, target)
					}
					a.refreshPluginMarket(false)
					a.toast = fmt.Sprintf("已添加插件市场源（发现 %d 款插件）", len(idx.Plugins))
				})
				return
			}
		}

		// 2. Otherwise pull as a direct plugin URL (GitHub repo/tree, .zip/.mdp, or manifest.json) or local path.
		var (
			bundle plugin.Bundle
			err    error
		)
		if strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") {
			bundle, err = plugin.PullBundleFromURL(ctx, hc, target)
		} else {
			bundle, err = plugin.BundleFromPath(target)
		}
		a.post(func() {
			a.pluginURLPulling = false
			if err != nil {
				a.toast = "拉取安装失败：" + err.Error()
				return
			}
			if ierr := a.askPluginInstall("", target, bundle); ierr != nil {
				a.toast = "安装插件失败：" + ierr.Error()
			}
		})
	}()
}

func (a *app) autoInstallUpdatablePlugins() {
	a.updateAllPlugins(true)
}

// updateAllPlugins updates what has a newer version. A plugin that is not
// official asks first, so a silent update leaves it to the user.
func (a *app) updateAllPlugins(silent bool) {
	items := a.updatablePluginItems()
	if len(items) == 0 {
		return
	}
	if a.pluginInstalling == nil {
		a.pluginInstalling = map[string]bool{}
	}
	proxyURL := strings.TrimSpace(a.proxyURL)
	for _, it := range items {
		it := it
		id := strings.TrimSpace(it.ID)
		if id == "" || a.pluginInstalling[id] || silent && !it.Official || a.pluginConsentFor(id) != nil {
			continue
		}
		a.pluginInstalling[id] = true
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
			defer cancel()
			hc := plugin.NewMarketHTTPClient(proxyURL)
			bundle, err := plugin.PullMarketItem(ctx, hc, it)
			a.post(func() {
				if a.pluginInstalling != nil {
					delete(a.pluginInstalling, id)
				}
				if err != nil {
					if !silent {
						a.toast = "拉取插件失败：" + err.Error()
					}
					return
				}
				if reg := a.ensurePluginRegistry(); reg != nil {
					if cur, ok := reg.Manifest(id); ok && cur.Version != "" {
						if it.Version != "" && plugin.CompareVersions(it.Version, cur.Version) <= 0 {
							return
						}
						var bm plugin.Manifest
						if json.Unmarshal(bundle.ManifestJSON, &bm) == nil && bm.Version != "" && plugin.CompareVersions(bm.Version, cur.Version) <= 0 {
							return
						}
					}
				}
				if ierr := a.installPulledItem(it, bundle, silent); ierr != nil && !silent {
					a.toast = "安装插件失败：" + ierr.Error()
				}
			})
		}()
	}
}

func (a *app) applyInstalledBundle(bundle plugin.Bundle) (plugin.Manifest, error) {
	return a.applyInstalledBundleOpts(bundle, false)
}

func (a *app) applyInstalledBundleOpts(bundle plugin.Bundle, silent bool) (plugin.Manifest, error) {
	reg := a.ensurePluginRegistry()
	if reg == nil {
		return plugin.Manifest{}, fmt.Errorf("插件注册表未就绪")
	}
	if silent && a.plugins != nil {
		if prev := a.plugins[strings.TrimSpace(bundle.ID)]; prev != nil && prev.hist != nil {
			_ = prev.hist.Flush()
		}
	}
	m, err := reg.Install(bundle)
	if err != nil {
		return plugin.Manifest{}, err
	}
	internPluginManifest(m)
	hub.RegisterSource(hub.Source(m.ID), pluginDisplayLabel(m))
	if a.plugins != nil {
		if prev := a.plugins[m.ID]; prev != nil {
			if silent && prev.player != nil {
				if prev.hist != nil {
					_ = prev.hist.Flush()
				}
				a.ensurePlugin(m.ID)
			} else {
				a.pluginSuspend(m.ID)
				if prev.hist != nil {
					_ = prev.hist.Flush()
				}
				delete(a.plugins, m.ID)
			}
		}
	}
	if a.pluginLogos != nil {
		delete(a.pluginLogos, m.ID)
	}
	a.modes.reg = reg
	if !silent {
		a.toast = fmt.Sprintf("已安装插件：%s", pluginDisplayLabel(m))
	}
	return m, nil
}

func (a *app) verifyPluginAsync(id string) {
	id = strings.TrimSpace(id)
	if id == "" {
		return
	}
	if a.pluginVerifying == nil {
		a.pluginVerifying = map[string]bool{}
	}
	if a.pluginVerifying[id] {
		return
	}
	a.pluginVerifying[id] = true
	reg := a.ensurePluginRegistry()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		var msg string
		inst, err := reg.Open(id)
		if err != nil {
			msg = fmt.Sprintf("校验 %s 失败：%v", id, err)
		} else {
			rep := plugin.Verify(ctx, inst, true)
			if rep.OK {
				msg = fmt.Sprintf("校验通过：%s（%d 项检查通过）", pluginDisplayLabel(inst.Manifest()), len(rep.Steps))
			} else {
				var reason string
				for _, st := range rep.Steps {
					if !st.OK {
						reason = st.Name + ": " + st.Error
						break
					}
				}
				msg = fmt.Sprintf("校验未通过：%s（%s）", id, reason)
			}
		}
		a.post(func() {
			if a.pluginVerifying != nil {
				delete(a.pluginVerifying, id)
			}
			a.toast = msg
		})
	}()
}

func (a *app) uninstallPlugin(id string) {
	id = strings.TrimSpace(id)
	if id == "" {
		return
	}
	reg := a.ensurePluginRegistry()
	if reg == nil {
		return
	}
	prevManifest, _ := reg.Manifest(id)
	if err := reg.Uninstall(id); err != nil {
		a.toast = "卸载插件失败：" + err.Error()
		return
	}
	if a.plugins != nil {
		if p := a.plugins[id]; p != nil {
			a.pluginSuspend(id)
			if p.hist != nil {
				_ = p.hist.Flush()
			}
		}
		delete(a.plugins, id)
	}
	if a.pluginLogos != nil {
		delete(a.pluginLogos, id)
	}
	hub.UnregisterSource(hub.Source(id))
	if a.mode == pluginMode(id) {
		a.switchMode(modeDouyin)
	}
	if a.split.side == pluginMode(id) {
		a.splitClose()
	}
	a.toast = fmt.Sprintf("已卸载插件：%s", pluginDisplayLabel(prevManifest))
}
