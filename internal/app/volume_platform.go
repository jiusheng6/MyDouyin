package app

import livepkg "douyin/internal/live"

// platformVolumeKey returns the stable key used by per-platform startup volume.
// MyLive uses the platform name of the focused room. Other players use their
// app mode name, which also keeps Douyin and TikTok separate.
func (a *app) platformVolumeKey() string {
	if a.mode == modeLive && a.ml != nil {
		if cell := a.ml.gridCell(a.ml.focusedPlaySlot()); cell != nil && cell.platform != "" {
			return string(cell.platform)
		}
	}
	return platformVolumeKeyForMode(a.mode)
}

func platformVolumeKeyForMode(m appMode) string {
	if m == modeLive {
		return ""
	}
	return m.String()
}

func (a *app) rememberPlatformVolume(key string, volume float64) {
	if !a.platformVolumeMemory || key == "" {
		return
	}
	if a.platformVolumes == nil {
		a.platformVolumes = make(map[string]float64)
	}
	a.platformVolumes[key] = max(0, min(a.maxVolume(), cleanVolume(volume)))
}

func (a *app) setVolumeManually(v float64, muted bool) {
	a.setVolume(v, muted)
	if !muted {
		a.rememberPlatformVolume(a.platformVolumeKey(), a.volume)
	}
}

func (a *app) restorePlatformVolume(mode appMode) {
	if !a.platformVolumeMemory || a.tabsOwnVolume() || a.startupVolPct > 0 {
		return
	}
	if v, ok := a.platformVolumes[platformVolumeKeyForMode(mode)]; ok {
		a.setVolume(v, a.muted)
	}
}

func (a *app) initialPlatformVolume(mode appMode, fallback float64) float64 {
	if a.startupVolPct > 0 {
		return float64(a.startupVolPct) / 100
	}
	if a.platformVolumeMemory {
		if v, ok := a.platformVolumes[platformVolumeKeyForMode(mode)]; ok {
			return max(0, min(a.maxVolume(), cleanVolume(v)))
		}
	}
	return max(0, min(a.maxVolume(), cleanVolume(fallback)))
}

func (a *app) liveInitialVolumeForPlatform(idx int, platform livepkg.Platform) float64 {
	if a.startupVolPct > 0 {
		return float64(a.startupVolPct) / 100
	}
	if a.platformVolumeMemory && platform != "" {
		if v, ok := a.platformVolumes[string(platform)]; ok {
			return max(0, min(liveMaxVolume, cleanVolume(v)))
		}
	}
	if v, ok := a.liveVolumes[idx]; ok {
		return max(0, min(liveMaxVolume, v))
	}
	return 1
}
