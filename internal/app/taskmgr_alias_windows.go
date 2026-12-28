//go:build windows

package app

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/egoist/mygo"

	"douyin/internal/atomicfile"
)

const (
	winLoadLibraryAsDatafile = 0x00000002
	winRTVersion             = 16
	winVersionResID          = 1
	winIconGroupResID        = 1 // the icon mygo build embeds and its windows load
	winDefaultLangID         = 0x0409
	winCertSectionTypeAny    = 255
)

var (
	taskMgrKernel32              = syscall.NewLazyDLL("kernel32.dll")
	procTaskMgrLoadLibraryExW    = taskMgrKernel32.NewProc("LoadLibraryExW")
	procTaskMgrFreeLibrary       = taskMgrKernel32.NewProc("FreeLibrary")
	procTaskMgrEnumResLanguagesW = taskMgrKernel32.NewProc("EnumResourceLanguagesW")
	procTaskMgrFindResourceExW   = taskMgrKernel32.NewProc("FindResourceExW")
	procTaskMgrLoadResource      = taskMgrKernel32.NewProc("LoadResource")
	procTaskMgrLockResource      = taskMgrKernel32.NewProc("LockResource")
	procTaskMgrSizeofResource    = taskMgrKernel32.NewProc("SizeofResource")
	procTaskMgrBeginUpdateResW   = taskMgrKernel32.NewProc("BeginUpdateResourceW")
	procTaskMgrUpdateResourceW   = taskMgrKernel32.NewProc("UpdateResourceW")
	procTaskMgrEndUpdateResW     = taskMgrKernel32.NewProc("EndUpdateResourceW")

	taskMgrImagehlp                = syscall.NewLazyDLL("imagehlp.dll")
	procTaskMgrImageEnumerateCerts = taskMgrImagehlp.NewProc("ImageEnumerateCertificates")
	procTaskMgrImageRemoveCert     = taskMgrImagehlp.NewProc("ImageRemoveCertificate")

	taskMgrUser32                    = syscall.NewLazyDLL("user32.dll")
	procTaskMgrAllowSetForegroundWin = taskMgrUser32.NewProc("AllowSetForegroundWindow")

	enumResLangCBOnce sync.Once
	enumResLangCB     uintptr

	activeTaskMgrRunningName string
	activeTaskMgrRunningIcon string
	activeTaskMgrSourceExe   string
)

const winASFWAny = ^uintptr(0)

func taskMgrSkipAlias() bool {
	return isDevBuild() ||
		strings.TrimSpace(os.Getenv("MYGO_DEV_RELAUNCH")) != "" ||
		strings.TrimSpace(os.Getenv("MYGO_GENERATE")) != "" ||
		strings.TrimSpace(os.Getenv("DY_LIVE_WRITE")) != ""
}

type peResource struct {
	typ, id uint16
	langID  uint16
	raw     []byte
}

func nativePtr(addr uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&addr))
}

func initTaskMgrResourcePath() {
	curExe, err := portableExecutablePath()
	if err != nil || strings.TrimSpace(curExe) == "" {
		return
	}
	sourceExe := resolveTaskMgrSourceExe(curExe)
	if sourceExe == "" || sameAliasPath(filepath.Dir(curExe), filepath.Dir(sourceExe)) {
		return
	}
	portableSetMygoPath(mygo.PathResources, filepath.Dir(sourceExe))
}

func maybeLaunchTaskMgrAlias() (bool, error) {
	curExe, err := portableExecutablePath()
	if err != nil || strings.TrimSpace(curExe) == "" {
		return false, err
	}
	sourceExe := resolveTaskMgrSourceExe(curExe)
	activeTaskMgrSourceExe = sourceExe
	hop, _ := strconv.Atoi(strings.TrimSpace(os.Getenv(taskMgrAliasHopEnv)))

	var (
		sourceExists bool
		sourceSize   int64
		sourceMtime  int64
	)
	if info, serr := os.Stat(sourceExe); serr == nil && !info.IsDir() {
		sourceExists = true
		sourceSize = info.Size()
		sourceMtime = info.ModTime().UnixNano()
	}

	aliasDir := taskMgrAliasDir(sourceExe)
	meta := readTaskMgrAliasMeta(aliasDir)
	configured := readConfiguredTaskMgrName(settingsFile())
	icon, _ := os.ReadFile(taskMgrIconFile(settingsFile()))
	iconID := taskMgrIconID(icon)

	plan := planTaskMgrAlias(taskMgrAliasPlanInput{
		isDev:          taskMgrSkipAlias(),
		inTempDir:      isInTempDir(curExe),
		hop:            hop,
		configuredName: configured,
		iconID:         iconID,
		curExe:         curExe,
		sourceExe:      sourceExe,
		sourceExists:   sourceExists,
		sourceSize:     sourceSize,
		sourceMtime:    sourceMtime,
		aliasDir:       aliasDir,
		meta:           meta,
	})

	switch plan.action {
	case aliasActionRun:
		_ = os.Unsetenv(taskMgrAliasHopEnv)
		activeTaskMgrRunningName, activeTaskMgrRunningIcon = plan.runningName, plan.runningIcon
		if !sameAliasPath(curExe, sourceExe) {
			_ = os.Setenv(taskMgrAliasSourceEnv, sourceExe)
		}
		cleanupAliasArtifacts(aliasDir, curExe, sourceExe, plan.staleExe, configured == "" && iconID == "", true)
		return false, nil

	case aliasActionRelaunchOriginal:
		extra := map[string]string{
			taskMgrAliasHopEnv:     strconv.Itoa(hop + 1),
			taskMgrAliasCleanupEnv: curExe,
		}
		if err := spawnTaskMgrExe(plan.relaunchExe, os.Args[1:], extra, []string{taskMgrAliasSourceEnv}); err != nil {
			return false, err
		}
		return true, nil

	case aliasActionMaterializeAndLaunch:
		alreadyFresh := !sameAliasPath(curExe, plan.targetExe) &&
			onDiskFile(plan.targetExe) &&
			meta != nil &&
			sameAliasPath(meta.SourceExe, sourceExe) &&
			meta.SourceSize == sourceSize &&
			meta.SourceMtime == sourceMtime &&
			meta.ProcessName == plan.processName &&
			meta.IconID == iconID &&
			strings.EqualFold(meta.ExeName, plan.exeName)
		if !alreadyFresh {
			if err := materializeTaskMgrAlias(curExe, sourceExe, sourceSize, sourceMtime, aliasDir, plan.targetExe, plan.exeName, plan.processName, icon); err != nil {
				return false, err
			}
		}
		extra := map[string]string{
			taskMgrAliasSourceEnv: sourceExe,
			taskMgrAliasHopEnv:    strconv.Itoa(hop + 1),
		}
		if !sameAliasPath(curExe, sourceExe) && !sameAliasPath(curExe, plan.targetExe) {
			extra[taskMgrAliasCleanupEnv] = curExe
		}
		if err := spawnTaskMgrExe(plan.targetExe, os.Args[1:], extra, nil); err != nil {
			return false, err
		}
		return true, nil
	}
	return false, nil
}

func prepareTaskMgrAliasForRestart(processName string, icon []byte) error {
	processName = normalizeTaskMgrName(processName)
	if taskMgrSkipAlias() {
		return nil
	}
	curExe, err := portableExecutablePath()
	if err != nil || strings.TrimSpace(curExe) == "" {
		return err
	}
	if isInTempDir(curExe) {
		return nil
	}
	sourceExe := activeTaskMgrSourceExe
	if sourceExe == "" {
		sourceExe = resolveTaskMgrSourceExe(curExe)
	}
	info, err := os.Stat(sourceExe)
	if err != nil {
		return err
	}
	aliasDir := taskMgrAliasDir(sourceExe)
	if aliasDir == "" {
		return errors.New("alias directory is not writable")
	}
	exeName := taskMgrDisguise{ProcessName: processName}.exeFilename(aliasPathBase(sourceExe))
	targetExe := filepath.Join(aliasDir, exeName)
	if sameAliasPath(curExe, targetExe) {
		return nil
	}
	if !sameAliasPath(curExe, sourceExe) {
		_ = os.Setenv(taskMgrAliasSourceEnv, sourceExe)
	}
	return materializeTaskMgrAlias(curExe, sourceExe, info.Size(), info.ModTime().UnixNano(), aliasDir, targetExe, exeName, processName, icon)
}

func materializeTaskMgrAlias(curExe, sourceExe string, sourceSize, sourceMtime int64, aliasDir, targetExe, exeName, processName string, icon []byte) error {
	if err := os.MkdirAll(aliasDir, 0o755); err != nil {
		return err
	}
	tmpFile, err := os.CreateTemp(aliasDir, ".mydouyin-alias-tmp-*.exe")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	keepTmp := false
	defer func() {
		if !keepTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	srcFile, err := os.Open(sourceExe)
	if err != nil {
		_ = tmpFile.Close()
		return err
	}
	_, copyErr := io.Copy(tmpFile, srcFile)
	_ = srcFile.Close()
	closeErr := tmpFile.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}

	stripAuthenticodeCerts(tmpPath)

	resources, err := taskMgrAliasResources(sourceExe, processName, exeName, icon)
	if err != nil {
		return err
	}
	if err := updatePEResources(tmpPath, resources); err != nil {
		return err
	}

	var asidePath string
	if sameAliasPath(curExe, targetExe) {
		asidePath = filepath.Join(aliasDir, "."+filepath.Base(curExe)+".mydouyin-alias-old-"+strconv.Itoa(os.Getpid()))
		if err := os.Rename(curExe, asidePath); err != nil {
			return err
		}
	} else if onDiskFile(targetExe) {
		if err := os.Remove(targetExe); err != nil {
			asidePath = filepath.Join(aliasDir, "."+filepath.Base(targetExe)+".mydouyin-alias-old-"+strconv.Itoa(os.Getpid()))
			if rerr := os.Rename(targetExe, asidePath); rerr != nil {
				return err
			}
		}
	}

	if err := atomicfile.Rename(tmpPath, targetExe); err != nil {
		if asidePath != "" {
			_ = atomicfile.Rename(asidePath, targetExe)
		}
		return err
	}
	keepTmp = true

	oldMeta := readTaskMgrAliasMeta(aliasDir)
	meta := taskMgrAliasMeta{
		SourceExe:   sourceExe,
		SourceSize:  sourceSize,
		SourceMtime: sourceMtime,
		ProcessName: processName,
		IconID:      taskMgrIconID(icon),
		ExeName:     exeName,
		PrevExes:    mergePrevAliasExes(oldMeta, exeName),
	}
	if err := writeTaskMgrAliasMeta(aliasDir, meta); err != nil {
		return err
	}
	return nil
}

func stripAuthenticodeCerts(exePath string) {
	if procTaskMgrImageEnumerateCerts.Find() != nil || procTaskMgrImageRemoveCert.Find() != nil {
		return
	}
	f, err := os.OpenFile(exePath, os.O_RDWR, 0)
	if err != nil {
		return
	}
	defer f.Close()
	var count uint32
	r, _, _ := procTaskMgrImageEnumerateCerts.Call(
		f.Fd(),
		winCertSectionTypeAny,
		uintptr(unsafe.Pointer(&count)),
		0,
		0,
	)
	if r == 0 || count == 0 {
		return
	}
	for i := int(count) - 1; i >= 0; i-- {
		_, _, _ = procTaskMgrImageRemoveCert.Call(f.Fd(), uintptr(i))
	}
}

// taskMgrAliasResources are what the alias has in place of the source's
// resources: the name in its version info and the icon, each when set.
func taskMgrAliasResources(sourceExe, processName, exeName string, icon []byte) ([]peResource, error) {
	var out []peResource
	if processName != "" {
		versions, _ := readPEResources(sourceExe, winRTVersion, winVersionResID)
		if len(versions) == 0 {
			versions = []peResource{{typ: winRTVersion, id: winVersionResID, langID: winDefaultLangID}}
		}
		for _, v := range versions {
			raw, err := patchVersionInfo(v.raw, processName, exeName)
			if err != nil {
				return nil, err
			}
			v.raw = raw
			out = append(out, v)
		}
	}
	if icon == nil {
		return out, nil
	}
	group, images, err := peIconResources(icon)
	if err != nil {
		return nil, err
	}
	groups, _ := readPEResources(sourceExe, winRTGroupIcon, winIconGroupResID)
	if len(groups) == 0 {
		groups = []peResource{{typ: winRTGroupIcon, id: winIconGroupResID, langID: winDefaultLangID}}
	}
	for _, g := range groups {
		for i, img := range images {
			out = append(out, peResource{typ: winRTIcon, id: uint16(i + 1), langID: g.langID, raw: img})
		}
		g.raw = group
		out = append(out, g)
	}
	return out, nil
}

// readPEResources reads resource id of typ in each of its languages.
func readPEResources(exePath string, typ, id uint16) ([]peResource, error) {
	pathPtr, err := syscall.UTF16PtrFromString(exePath)
	if err != nil {
		return nil, err
	}
	hMod, _, callErr := procTaskMgrLoadLibraryExW.Call(uintptr(unsafe.Pointer(pathPtr)), 0, winLoadLibraryAsDatafile)
	runtime.KeepAlive(pathPtr)
	if hMod == 0 {
		return nil, callErr
	}
	defer procTaskMgrFreeLibrary.Call(hMod)

	var langs []uint16
	enumResLangCBOnce.Do(func() {
		enumResLangCB = syscall.NewCallback(func(_, _, _, wLang, lParam uintptr) uintptr {
			if lParam != 0 {
				dst := (*[]uint16)(nativePtr(lParam))
				*dst = append(*dst, uint16(wLang))
			}
			return 1
		})
	})
	_, _, _ = procTaskMgrEnumResLanguagesW.Call(hMod, uintptr(typ), uintptr(id), enumResLangCB, uintptr(unsafe.Pointer(&langs)))
	runtime.KeepAlive(&langs)
	if len(langs) == 0 {
		langs = []uint16{winDefaultLangID}
	}

	var out []peResource
	for _, langID := range langs {
		hRes, _, _ := procTaskMgrFindResourceExW.Call(hMod, uintptr(typ), uintptr(id), uintptr(langID))
		if hRes == 0 {
			continue
		}
		size, _, _ := procTaskMgrSizeofResource.Call(hMod, hRes)
		if size == 0 {
			continue
		}
		hData, _, _ := procTaskMgrLoadResource.Call(hMod, hRes)
		if hData == 0 {
			continue
		}
		ptr, _, _ := procTaskMgrLockResource.Call(hData)
		if ptr == 0 {
			continue
		}
		raw := slices.Clone(unsafe.Slice((*byte)(nativePtr(ptr)), int(size)))
		out = append(out, peResource{typ: typ, id: id, langID: langID, raw: raw})
	}
	return out, nil
}

func updatePEResources(exePath string, resources []peResource) error {
	pathPtr, err := syscall.UTF16PtrFromString(exePath)
	if err != nil {
		return err
	}
	hUpdate, _, callErr := procTaskMgrBeginUpdateResW.Call(uintptr(unsafe.Pointer(pathPtr)), 0)
	runtime.KeepAlive(pathPtr)
	if hUpdate == 0 {
		return fmt.Errorf("BeginUpdateResourceW: %w", callErr)
	}
	committed := false
	defer func() {
		if !committed {
			_, _, _ = procTaskMgrEndUpdateResW.Call(hUpdate, 1)
		}
	}()

	for _, res := range resources {
		r, _, uerr := procTaskMgrUpdateResourceW.Call(
			hUpdate,
			uintptr(res.typ),
			uintptr(res.id),
			uintptr(res.langID),
			uintptr(unsafe.Pointer(&res.raw[0])),
			uintptr(len(res.raw)),
		)
		runtime.KeepAlive(res.raw)
		if r == 0 {
			return fmt.Errorf("UpdateResourceW(type=%d id=%d lang=%#x): %w", res.typ, res.id, res.langID, uerr)
		}
	}

	r, _, eerr := procTaskMgrEndUpdateResW.Call(hUpdate, 0)
	if r == 0 {
		return fmt.Errorf("EndUpdateResourceW: %w", eerr)
	}
	committed = true
	return nil
}

func spawnTaskMgrExe(exePath string, args []string, setEnv map[string]string, unsetEnv []string) error {
	if procTaskMgrAllowSetForegroundWin.Find() == nil {
		_, _, _ = procTaskMgrAllowSetForegroundWin.Call(winASFWAny)
	}
	cmd := exec.Command(exePath, args...)
	cmd.Env = buildChildEnv(os.Environ(), setEnv, unsetEnv)
	if err := cmd.Start(); err != nil {
		return err
	}
	_ = cmd.Process.Release()
	return nil
}

func cleanupAliasArtifacts(aliasDir, curExe, sourceExe, staleExe string, removeMetaIfClean, allowRetry bool) {
	pendingRetry := false
	tryRemove := func(p string) bool {
		if p == "" || sameAliasPath(p, curExe) || sameAliasPath(p, sourceExe) {
			return true
		}
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			pendingRetry = true
			return false
		}
		return true
	}

	envCleanup := strings.TrimSpace(os.Getenv(taskMgrAliasCleanupEnv))
	if envCleanup != "" {
		_ = os.Unsetenv(taskMgrAliasCleanupEnv)
		tryRemove(envCleanup)
	}
	staleRemoved := tryRemove(staleExe)

	var remainingPrev []string
	meta := readTaskMgrAliasMeta(aliasDir)
	if meta != nil && len(meta.PrevExes) > 0 && aliasDir != "" {
		for _, prevName := range meta.PrevExes {
			p := filepath.Join(aliasDir, prevName)
			if !tryRemove(p) {
				remainingPrev = append(remainingPrev, prevName)
			}
		}
		if !removeMetaIfClean && len(remainingPrev) != len(meta.PrevExes) {
			meta.PrevExes = remainingPrev
			_ = writeTaskMgrAliasMeta(aliasDir, *meta)
		}
	}

	if aliasDir != "" {
		if entries, err := os.ReadDir(aliasDir); err == nil {
			for _, e := range entries {
				if e.IsDir() {
					continue
				}
				name := e.Name()
				if strings.Contains(name, ".mydouyin-alias-old-") || strings.HasPrefix(name, ".mydouyin-alias-tmp-") {
					tryRemove(filepath.Join(aliasDir, name))
				}
			}
		}
	}

	if removeMetaIfClean && staleRemoved && len(remainingPrev) == 0 {
		_ = os.Remove(filepath.Join(aliasDir, taskMgrAliasMetaFile))
	}
	if pendingRetry && allowRetry {
		retryEnv := envCleanup
		time.AfterFunc(1500*time.Millisecond, func() {
			if retryEnv != "" {
				tryRemove(retryEnv)
			}
			cleanupAliasArtifacts(aliasDir, curExe, sourceExe, staleExe, removeMetaIfClean, false)
		})
	}
}
