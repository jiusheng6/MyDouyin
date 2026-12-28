package app

import (
	"cmp"
	"fmt"
	"log"
	"os"
	"runtime"
	"strings"

	"github.com/egoist/mygo/ui"
)

const (
	taskMgrNameMaxRunes    = 64
	taskMgrExeStemMaxRunes = 48
)

// taskMgrDisguise holds the user-configured Windows Task Manager names:
// ProcessName drives the alias executable filename, PE FileDescription and
// tray tooltip; BranchName overrides top-level OS window titles shown under
// the expanded process row.
type taskMgrDisguise struct {
	ProcessName string
	BranchName  string
}

func normalizeTaskMgrName(raw string) string {
	cleaned := strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, raw)
	cleaned = strings.TrimSpace(cleaned)
	runes := []rune(cleaned)
	if len(runes) > taskMgrNameMaxRunes {
		cleaned = strings.TrimSpace(string(runes[:taskMgrNameMaxRunes]))
	}
	return cleaned
}

func normalizeTaskMgrDisguise(proc, branch string) taskMgrDisguise {
	return taskMgrDisguise{
		ProcessName: normalizeTaskMgrName(proc),
		BranchName:  normalizeTaskMgrName(branch),
	}
}

func (d taskMgrDisguise) active() bool {
	return d.ProcessName != "" || d.BranchName != ""
}

func (d taskMgrDisguise) windowTitle(fallback string) string {
	if d.BranchName != "" {
		return d.BranchName
	}
	if d.ProcessName != "" {
		return d.ProcessName
	}
	return fallback
}

func (d taskMgrDisguise) trayName() string {
	if d.ProcessName != "" {
		return d.ProcessName
	}
	if d.BranchName != "" {
		return d.BranchName
	}
	return tl("海雀")
}

func isWindowsReservedDeviceName(stem string) bool {
	base, _, _ := strings.Cut(stem, ".")
	switch strings.ToUpper(strings.TrimSpace(base)) {
	case "CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return true
	}
	return false
}

func (d taskMgrDisguise) exeFilename(sourceBase string) string {
	stem := normalizeTaskMgrName(cmp.Or(d.ProcessName, sourceBase)) // an icon alone keeps the app's name
	for len(stem) >= 4 && strings.EqualFold(stem[len(stem)-4:], ".exe") {
		stem = strings.TrimSpace(stem[:len(stem)-4])
	}
	stem = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, stem)
	stem = strings.TrimSpace(stem)
	stem = strings.TrimRight(stem, ". ")
	stem = strings.TrimSpace(stem)
	runes := []rune(stem)
	if len(runes) > taskMgrExeStemMaxRunes {
		stem = strings.TrimRight(string(runes[:taskMgrExeStemMaxRunes]), ". ")
		stem = strings.TrimSpace(stem)
	}
	if stem == "" {
		stem = "AppHost"
	}
	if isWindowsReservedDeviceName(stem) {
		stem += "_app"
	}
	exeName := stem + ".exe"
	if sourceBase != "" && strings.EqualFold(exeName, sourceBase) {
		return stem + "_host.exe"
	}
	return exeName
}

// prepareTaskMgrAliasFn pre-materializes the Windows alias executable before
// relaunchApp quits; tests may replace it to observe calls and inject errors.
var prepareTaskMgrAliasFn = prepareTaskMgrAliasForRestart

func (a *app) taskMgrDisguise() taskMgrDisguise {
	h := a.hostApp()
	return normalizeTaskMgrDisguise(h.taskMgrName, h.taskMgrBranchName)
}

func (a *app) osWindowTitle(fallback string) string {
	return a.taskMgrDisguise().windowTitle(fallback)
}

func (a *app) trayToolTipBase() string {
	return a.taskMgrDisguise().trayName()
}

// syncAllWindows gives every window and the tray the title and icon in use.
func (a *app) syncAllWindows() {
	h := a.hostApp()
	setIcon := func(w interface{ SetIcon([]byte) error }) {
		if err := w.SetIcon(h.windowIcon()); err != nil {
			log.Printf("douyin: window icon: %v", err)
		}
	}
	seenBili := map[*biliWindow]struct{}{}
	seenLive := map[*liveWindow]struct{}{}
	syncBili := func(wins []*biliWindow) {
		for _, bw := range wins {
			if bw == nil {
				continue
			}
			if _, ok := seenBili[bw]; ok {
				continue
			}
			seenBili[bw] = struct{}{}
			bw.syncTitle()
			if bw.win != nil {
				setIcon(bw.win)
			}
		}
	}
	syncLive := func(owner *app, wins []*liveWindow) {
		for _, lw := range wins {
			if lw == nil || lw.win == nil {
				continue
			}
			if _, ok := seenLive[lw]; ok {
				continue
			}
			seenLive[lw] = struct{}{}
			lw.win.SetTitle(owner.osWindowTitle(lw.cell.displayTitle()))
			setIcon(lw.win)
		}
	}

	for _, w := range h.allWindows() {
		if w.win != nil {
			w.win.SetTitle(w.osWindowTitle(tl(w.windowTitle())))
			setIcon(w.win)
		}
		if w.splitWin != nil {
			w.syncSplitWindowTitle()
			setIcon(w.splitWin)
		}
		for _, pw := range w.pipWins {
			if st, ok := pw.(interface {
				SetTitle(string)
				SetIcon([]byte) error
			}); ok {
				st.SetTitle(w.osWindowTitle(tl("海雀小窗")))
				setIcon(st)
			}
		}
		if w.bili != nil {
			syncBili(w.bili.windows)
		}
		if w.ml != nil {
			syncLive(w, w.ml.windows)
		}
		for _, t := range w.browser.tabs {
			if t == nil {
				continue
			}
			if t.bili != nil {
				syncBili(t.bili.windows)
			}
			if t.ml != nil {
				syncLive(w, t.ml.windows)
			}
		}
	}
	h.syncDockIcon()
	h.refreshTrayMenu()
}

// taskMgrNeedsRestart is whether this process shows another name or icon in
// Task Manager than it would after a restart.
func (a *app) taskMgrNeedsRestart(proc string) bool {
	h := a.hostApp()
	return proc != h.taskMgrRunningName || taskMgrIconID(h.taskMgrIconPNG()) != h.taskMgrRunningIcon
}

func (a *app) applyTaskMgrDisguise(proc, branch string) {
	h := a.hostApp()
	d := normalizeTaskMgrDisguise(proc, branch)
	needsRestart := a.taskMgrNeedsRestart(d.ProcessName)
	if needsRestart && (d.ProcessName != "" || h.taskMgrIcon != nil) {
		if err := prepareTaskMgrAliasFn(d.ProcessName, h.taskMgrIconPNG()); err != nil {
			a.toast = fmt.Sprintf(tl("应用任务管理器名称失败：%s"), err.Error())
			a.redraw()
			return
		}
	}
	h.taskMgrName = d.ProcessName
	h.taskMgrBranchName = d.BranchName
	h.taskMgrNameDraft = d.ProcessName
	h.taskMgrBranchDraft = d.BranchName
	if err := h.flushSettings(); err != nil {
		log.Printf("settings: flush taskmgr: %v", err)
	}
	h.syncAllWindows()
	if needsRestart {
		relaunchApp(h.resumeArgs(os.Args[1:])...)
		return
	}
	if !d.active() {
		a.toast = tl("已恢复默认显示名称")
	} else {
		a.toast = tl("已更新任务管理器分支名称")
	}
	a.redraw()
}

func (a *app) resetTaskMgrDisguise() {
	if err := a.setTaskMgrIcon(nil); err != nil {
		a.toast = fmt.Sprintf(tl("更换图标失败：%s"), err.Error())
		return
	}
	a.applyTaskMgrDisguise("", "")
}

func (a *app) showTaskMgrSettings() bool {
	return runtime.GOOS == "windows" || a.hostApp().taskMgrSettingsForce
}

func (a *app) taskMgrSettingsSection(s *settingsUI) {
	c := s.c
	d := a.taskMgrDisguise()
	on := d.active() || a.hostApp().taskMgrIcon != nil
	s.disclosure("taskmgr", "任务管理器名称与图标", "自定义任务管理器、任务栏、窗口和托盘里显示的名称与图标，仅保存在本机", onOff(on, "已启用", "默认"), on, &a.settingsTaskMgrOpen, func() {
		draftProc := normalizeTaskMgrName(a.taskMgrNameDraft)
		draftBranch := normalizeTaskMgrName(a.taskMgrBranchDraft)
		needsRestart := a.taskMgrNeedsRestart(draftProc)
		hasAny := on || draftProc != "" || draftBranch != ""

		procNote := "显示在任务管理器进程列表主行及托盘提示，修改后需重启生效"
		if draftProc != "" {
			procNote = fmt.Sprintf(tl("应用后将自动重启；进程文件名将显示为 %s"), taskMgrDisguise{ProcessName: draftProc}.exeFilename("MyDouyin.exe"))
		}
		s.row("任务管理器名称", procNote, func() {
			in := ui.TextInput(c.Key("taskMgrName"), &a.taskMgrNameDraft).Bind(&a.taskMgrNameBox).Width(200).Height(28).
				Placeholder(tl("例如 Windows 服务宿主")).Label(tl("任务管理器名称"))
			if in.Submitted() {
				a.applyTaskMgrDisguise(a.taskMgrNameDraft, a.taskMgrBranchDraft)
			}
		})
		s.row("分支名称（窗口标题）", "显示在任务管理器展开后的子项以及各窗口标题，应用后立即生效无需重启", func() {
			in := ui.TextInput(c.Key("taskMgrBranch"), &a.taskMgrBranchDraft).Bind(&a.taskMgrBranchBox).Width(200).Height(28).
				Placeholder(tl("留空则跟随任务管理器名称")).Label(tl("分支名称（窗口标题）"))
			if in.Submitted() {
				a.applyTaskMgrDisguise(a.taskMgrNameDraft, a.taskMgrBranchDraft)
			}
		})
		a.taskMgrIconRow(s)
		applyLabel := onOff(needsRestart, "应用并重启", "应用")
		actionNote := onOff(needsRestart, "修改进程主名称或图标后，需要重启应用才能更新任务管理器显示", "仅修改分支名称会立即更新所有窗口标题，无需重启")
		s.row("应用名称与图标", actionNote, func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				if ui.Button(c.Key("taskMgrApply"), tl(applyLabel)).Clicked() {
					a.applyTaskMgrDisguise(a.taskMgrNameDraft, a.taskMgrBranchDraft)
				}
				if hasAny {
					if ui.Button(c.Key("taskMgrReset"), tl("恢复默认")).Clicked() {
						a.resetTaskMgrDisguise()
					}
				}
			})
		})
	})
}
