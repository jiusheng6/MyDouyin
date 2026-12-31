package app

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hub"
	"douyin/internal/plugin"
)

const envPluginDevVar = "MYDOUYIN_PLUGIN_DEV"

func envPluginDevDirs() []string {
	raw := strings.TrimSpace(os.Getenv(envPluginDevVar))
	if raw == "" {
		return nil
	}
	return normalizeAppDevDirs(filepath.SplitList(raw))
}

func collectPluginDevDirs(cliDirs []string) []string {
	merged := make([]string, 0, len(cliDirs)+2)
	merged = append(merged, cliDirs...)
	merged = append(merged, envPluginDevDirs()...)
	return normalizeAppDevDirs(merged)
}

func normalizeAppDevDirs(dirs []string) []string {
	if len(dirs) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(dirs))
	out := make([]string, 0, len(dirs))
	for _, raw := range dirs {
		d := strings.TrimSpace(raw)
		if d == "" {
			continue
		}
		if abs, err := filepath.Abs(d); err == nil {
			d = filepath.Clean(abs)
		} else {
			d = filepath.Clean(d)
		}
		if seen[d] {
			continue
		}
		seen[d] = true
		out = append(out, d)
	}
	return out
}

func readDevManifestQuick(dir string) (plugin.Manifest, bool) {
	raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return plugin.Manifest{}, false
	}
	var m plugin.Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return plugin.Manifest{}, false
	}
	m.ID = strings.TrimSpace(m.ID)
	if m.ID == "" {
		return plugin.Manifest{}, false
	}
	m.SourceDir = dir
	return m, true
}

func findManifestInDevDirs(devDirs []string, token string) (plugin.Manifest, bool) {
	for _, dir := range normalizeAppDevDirs(devDirs) {
		m, ok := readDevManifestQuick(dir)
		if ok && m.MatchesAlias(token) {
			return m, true
		}
	}
	return plugin.Manifest{}, false
}

func firstDevPluginID(reg *plugin.Registry, devDirs []string) string {
	clean := normalizeAppDevDirs(devDirs)
	for _, dir := range clean {
		if m, ok := readDevManifestQuick(dir); ok {
			return m.ID
		}
	}
	if reg != nil {
		dirSet := make(map[string]bool, len(clean))
		for _, dir := range clean {
			dirSet[dir] = true
		}
		for _, m := range reg.Manifests() {
			if dirSet[m.SourceDir] {
				return m.ID
			}
		}
	}
	return ""
}

func (a *app) effectivePluginDevDirs() []string {
	if a == nil {
		return envPluginDevDirs()
	}
	return collectPluginDevDirs(a.pluginDevDirs)
}

func (a *app) attachPluginDevDirs(dirs []string) {
	if a == nil {
		return
	}
	clean := collectPluginDevDirs(dirs)
	if len(clean) == 0 {
		return
	}
	a.pluginDevDirs = clean
	reg := a.ensurePluginRegistry()
	if reg != nil {
		if !slices.Equal(reg.DevDirs(), clean) {
			if err := reg.SetDevDirs(clean); err != nil {
				log.Printf("plugin-dev: set dev dirs failed: %v", err)
			}
		}
		for _, m := range reg.Manifests() {
			internPluginManifest(m)
		}
		a.modes.reg = reg
	}
	a.startPluginDevWatch()
}

func (a *app) switchToFirstDevPlugin(dirs []string) {
	if a == nil {
		return
	}
	reg := a.ensurePluginRegistry()
	id := firstDevPluginID(reg, dirs)
	if id == "" {
		return
	}
	if reg != nil {
		if m, ok := reg.Manifest(id); ok {
			internPluginManifest(m)
		}
	}
	a.switchMode(pluginMode(id))
	a.redraw()
}

func (a *app) startPluginDevWatch() {
	if a == nil {
		return
	}
	dirs := a.effectivePluginDevDirs()
	a.stopPluginDevWatch()
	if len(dirs) == 0 {
		return
	}
	reg := a.ensurePluginRegistry()
	if reg == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.pluginDevCancel = cancel
	interval := a.pluginDevInterval
	go plugin.WatchDevDirs(ctx, dirs, interval, func(dir string) {
		a.handlePluginDevDirChange(reg, dir)
	})
}

func (a *app) stopPluginDevWatch() {
	if a == nil || a.pluginDevCancel == nil {
		return
	}
	a.pluginDevCancel()
	a.pluginDevCancel = nil
}

func (a *app) handlePluginDevDirChange(reg *plugin.Registry, dir string) {
	if a == nil || reg == nil {
		return
	}
	m, err := reg.ReloadPluginDir(dir)
	if err != nil {
		log.Printf("plugin-dev: reload %s failed: %v", dir, err)
		errMsg := err.Error()
		a.post(func() {
			a.toast = fmt.Sprintf("插件热重载失败：%s", errMsg)
			a.redraw()
		})
		return
	}
	internPluginManifest(m)
	inst, openErr := reg.Open(m.ID)
	a.post(func() {
		a.applyPluginDevReload(m, inst, openErr)
	})
}

func (a *app) applyPluginDevReload(m plugin.Manifest, inst plugin.Instance, openErr error) {
	if a == nil {
		return
	}
	internPluginManifest(m)
	hub.RegisterSource(hub.Source(m.ID), pluginDisplayLabel(m))
	if a.pluginLogos != nil {
		delete(a.pluginLogos, m.ID)
	}
	a.modes.reg = a.pluginReg

	if openErr != nil {
		a.toast = fmt.Sprintf("插件热重载失败：%s", openErr.Error())
		a.redraw()
		return
	}

	if a.plugins != nil {
		if p := a.plugins[m.ID]; p != nil {
			p.manifest = m
			if inst != nil {
				p.inst = inst
				if inst.History() != nil {
					p.hist = inst.History()
				}
			}
			a.pluginReloadContent(p)
			if p.settings.open {
				a.pluginLoadSettingsSchema(p)
			}
		}
	} else if a.mode == pluginMode(m.ID) {
		if p := a.ensureActivePlugin(); p != nil {
			a.pluginReloadContent(p)
		}
	}
	a.toast = fmt.Sprintf("插件已热重载：%s", pluginDisplayLabel(m))
	a.redraw()
}

// pluginReloadContent clears cached channels, home shelves, catalog, waterfall,
// and feed state for p and immediately reloads the currently visible view.
func (a *app) pluginReloadContent(p *pluginApp) {
	if a == nil || p == nil {
		return
	}
	p.homeGen++
	p.homeLoaded = false
	p.homeLoading = false
	p.homeErr = ""
	p.homeSections = nil
	p.homeSecIndex = map[string]int{}
	p.homeBatch = nil
	p.homeExpand = nil
	p.homeCursor = ""
	p.homeHasMore = false
	p.homeScroll = ui.ScrollState{}
	p.homeAuto = autoPager{}
	p.homePreload = pluginHomePreload{}
	p.readSync = pluginReadSync{}

	if p.catalog != nil {
		p.catalog.reset()
	}
	p.video.lists = nil

	p.dynChannels = nil
	p.dynChannelsLoaded = false
	p.dynChannelsLoading = false
	p.dynChannelsGen++
	if !pluginIsFeed(p) && !pluginIsSocialFeed(p) && p.manifest.EffectiveGroup() == plugin.GroupVODDrama {
		a.pluginLoadChannelsFor(p, true)
	}

	p.shortGen++
	p.shortItems = nil
	p.shortSeen = map[string]bool{}
	p.shortCursor = ""
	p.shortHasMore = false
	p.shortLoaded = false
	p.shortLoading = false
	p.shortErr = ""

	p.calGen++
	p.calDays = nil
	p.calLoaded = false
	p.calLoading = false
	p.calErr = ""

	// Reset waterfall / timeline channels and lists.
	p.wf.chans = nil
	p.wf.chansAuth = 0
	p.wf.chansBusy = false
	for _, l := range p.wf.lists {
		if l != nil {
			l.reset()
		}
	}
	p.wf.lists = nil
	p.wf.scroll = ui.ScrollState{}
	p.wf.notes = nil
	p.wf.emojis = nil
	p.wf.emojisAsked = false

	// Reset feed channels and lists.
	p.feed.chans = nil
	p.feed.chansAuth = 0
	p.feed.chansBusy = false
	for _, l := range p.feed.lists {
		if l != nil {
			l.reset()
		}
	}
	p.feed.lists = nil
	p.feed.scroll = ui.ScrollState{}
	p.feed.expanded = nil
	p.feed.qStates = nil
	p.feed.hotSearchLoaded = false
	p.feed.hotSearchLoading = false

	if !slices.Contains(p.availableRoots(), p.root) {
		p.root = p.defaultRoot()
	}

	if top := p.top(); top != nil {
		if top.kind == pluginPageSearch && top.search != nil {
			top.search.reset()
			a.pluginLoadSearchPage(p, top, false)
		}
		if !pluginIsFeed(p) && !pluginIsSocialFeed(p) && p.hasCap(plugin.CapHome) {
			a.pluginLoadHomeFor(p, false)
		}
		return
	}

	if pluginIsFeed(p) {
		a.pluginFeedEnsure(p)
		return
	}
	if pluginIsSocialFeed(p) {
		a.pluginWaterfallEnsure(p)
		return
	}
	switch p.root {
	case pluginRootCatalog:
		if p.hasCap(plugin.CapCatalog) {
			a.pluginLoadCatalogFor(p, false)
		}
	case pluginRootShortDrama:
		if p.hasCap(plugin.CapShortDrama) {
			a.pluginLoadShortDramaFor(p, false)
		}
	case pluginRootCalendar:
		if p.hasCap(plugin.CapCalendar) {
			a.pluginLoadCalendarFor(p, true)
		}
	default:
		if p.hasCap(plugin.CapHome) {
			a.pluginLoadHomeFor(p, false)
		}
	}
}
