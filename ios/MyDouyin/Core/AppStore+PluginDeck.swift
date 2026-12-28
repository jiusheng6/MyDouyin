import Foundation

/// Helpers separating the 6 built-in platform groups from installed plugins for
/// platform switchers (Mode Deck sheet, iPad sidebar, and ⌘1–⌘7 shortcuts) without
/// changing `AppStore.visibleModes(in:)` or `AppStore.visibleGroups`.
@MainActor
extension AppStore {

    /// Built-in modes of `group` that are not hidden in settings.
    func visibleBuiltInModes(in group: ModeGroup) -> [ModeID] {
        group.modes.filter { !$0.isPlugin && !settings.hiddenModes.contains($0) }
    }

    /// Built-in platform groups that still have at least one visible built-in mode.
    var visibleBuiltInGroups: [ModeGroup] {
        ModeGroup.allCases.filter { !visibleBuiltInModes(in: $0).isEmpty }
    }

    /// Preferred built-in mode for `group`, honoring the remembered mode only when
    /// it belongs to that group's visible built-in modes.
    func primaryBuiltInMode(for group: ModeGroup) -> ModeID {
        let visible = visibleBuiltInModes(in: group)
        if let current = rememberedModes[group], visible.contains(current) {
            return current
        }
        return visible.first
            ?? ModeID.builtins.first(where: { $0.group == group })
            ?? .douyin
    }

    /// Installed plugins that are not hidden in settings, in registry order.
    var visiblePluginModes: [ModeID] {
        ModeRegistry.shared.allModes.filter { $0.isPlugin && !settings.hiddenModes.contains($0) }
    }

    /// True only when the active mode is a built-in member of `group`.
    /// When a plugin is active, no built-in group card should appear selected.
    func isBuiltInGroupActive(_ group: ModeGroup) -> Bool {
        !activeMode.isPlugin && activeMode.group == group
    }

    /// Enters `group`'s primary built-in mode, or cycles its visible built-in modes
    /// when a built-in member of `group` is already active.
    func selectOrCycleBuiltInGroup(_ group: ModeGroup) {
        let visible = visibleBuiltInModes(in: group)
        guard !visible.isEmpty else { return }
        if isBuiltInGroupActive(group), visible.count > 1, let idx = visible.firstIndex(of: activeMode) {
            selectMode(visible[(idx + 1) % visible.count])
        } else {
            selectMode(primaryBuiltInMode(for: group))
        }
    }

    /// Enters the first visible plugin, or cycles visible plugins when a plugin is already active (⌘7).
    func selectOrCyclePlugins() {
        let plugins = visiblePluginModes
        guard !plugins.isEmpty else { return }
        if activeMode.isPlugin, let idx = plugins.firstIndex(of: activeMode) {
            selectMode(plugins[(idx + 1) % plugins.count])
        } else {
            selectMode(plugins[0])
        }
    }
}
