package app

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
	"douyin/internal/fq"
	"douyin/internal/hg"
	livepkg "douyin/internal/live"
	"douyin/internal/plugin"
	"douyin/internal/rr"
	"douyin/internal/tvbox"
	"douyin/internal/xm"
	"douyin/internal/yt"
)

// appMode selects which top-level product surface is active in the window.
type appMode uint16

// modeTikTok shows TikTok on MyDouyin's short-video surface: the same pages
// and player, with TikTok's state swapped in (swapVideoState).
// modePlugin is the base index for dynamic plugins registered in plugin.Registry
// ("dongpian" is interned at modePlugin, with external plugins assigned modePlugin+1…).
const (
	modeDouyin appMode = iota
	modeHongguo
	modeTikTok
	modeBili
	modeYouTube
	modeRenren
	modeTVBox
	modeFanqie
	modeLive
	modeXimalaya
	modePlugin
)

var builtinModes = []appMode{
	modeDouyin,
	modeHongguo,
	modeTikTok,
	modeBili,
	modeYouTube,
	modeRenren,
	modeTVBox,
	modeFanqie,
	modeLive,
	modeXimalaya,
}

func (m appMode) String() string {
	if m.isPlugin() {
		if id := m.pluginID(); id != "" {
			return id
		}
		return "dongpian"
	}
	switch m {
	case modeHongguo:
		return "hongguo"
	case modeTikTok:
		return "tiktok"
	case modeBili:
		return "bilibili"
	case modeYouTube:
		return "youtube"
	case modeRenren:
		return "renren"
	case modeTVBox:
		return "tvbox"
	case modeFanqie:
		return "fanqie"
	case modeLive:
		return "live"
	case modeXimalaya:
		return "ximalaya"
	}
	return "douyin"
}

func parseBuiltinAppMode(s string) (appMode, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "douyin", "dy", "mydouyin":
		return modeDouyin, true
	case "hongguo":
		return modeHongguo, true
	case "tiktok":
		return modeTikTok, true
	case "bilibili", "bili":
		return modeBili, true
	case "youtube", "yt":
		return modeYouTube, true
	case "renren", "rrtv", "rrsp":
		return modeRenren, true
	case "tvbox", "tv", "mytv":
		return modeTVBox, true
	case "fanqie", "fq", "novel", "myfanqie":
		return modeFanqie, true
	case "live", "mylive", "livehub":
		return modeLive, true
	case "ximalaya", "xmly", "xm", "myximalaya":
		return modeXimalaya, true
	}
	return modeDouyin, false
}

// legacyModeNames maps names that settings saved for former built-in modes
// to the plugin that replaced them.
var legacyModeNames = map[string]string{
	"myweread": "weread", // MyWXRead's desktop face, now only the weread plugin
}

func parseModeWith(s string, reg *plugin.Registry) appMode {
	if m, ok := parseBuiltinAppMode(s); ok {
		return m
	}
	s = legacyModeName(s)
	if reg != nil {
		if pm, ok := reg.FindByAlias(s); ok {
			internPluginManifest(pm)
			return pluginMode(pm.ID)
		}
		return modeDouyin
	}
	if defaultPluginReg != nil {
		if pm, ok := defaultPluginReg.FindByAlias(s); ok {
			internPluginManifest(pm)
			return pluginMode(pm.ID)
		}
	}
	pluginModesMu.RLock()
	for _, pm := range pluginKnownManifests {
		if pm.MatchesAlias(s) {
			id := pm.ID
			pluginModesMu.RUnlock()
			return pluginMode(id)
		}
	}
	pluginModesMu.RUnlock()
	return modeDouyin
}

func parseAppMode(s string) appMode {
	return parseModeWith(s, defaultPluginReg)
}

func (a *app) parseMode(s string) appMode {
	return parseModeWith(s, a.ensurePluginRegistry())
}

// isShortVideo reports whether the shared Douyin/TikTok short-video surface
// owns the active window state.
func (a *app) isShortVideo() bool {
	return a.mode == modeDouyin || a.mode == modeTikTok
}

func (a *app) windowTitle() string { return a.modeTitle(a.mode) }

func (a *app) desktopTitle() string {
	return tl("海雀") + " · " + tl(a.modeAboutOf(a.mode).short)
}

func (a *app) brandLogo() *ui.Bitmap { return a.modeLogo(a.mode) }

// modeTitle is m's name, as the window's title and the brand say it.
func modeTitle(m appMode) string {
	if m.isPlugin() {
		id := m.pluginID()
		if pm, ok := knownPluginManifest(id); ok {
			return pluginDisplayTitle(pm)
		}
		if id != "" {
			return id
		}
		return "MyDongpian"
	}
	switch m {
	case modeHongguo:
		return "MyHongguo"
	case modeTikTok:
		return "MyTikTok"
	case modeBili:
		return "MyBili"
	case modeYouTube:
		return "MyYouTube"
	case modeRenren:
		return "MyRenren"
	case modeTVBox:
		return "MyTV"
	case modeFanqie:
		return "MyFanqie"
	case modeLive:
		return "MyLive"
	case modeXimalaya:
		return "MyXimalaya"
	}
	return "MyDouyin"
}

func (a *app) modeTitle(m appMode) string {
	if m.isPlugin() {
		id := a.resolvePluginID(m)
		if pm, ok := a.lookupPluginManifest(id); ok {
			return pluginDisplayTitle(pm)
		}
	}
	return modeTitle(m)
}

func modeLogo(m appMode) *ui.Bitmap {
	if m.isPlugin() {
		return defaultPluginLogo(m.pluginID())
	}
	switch m {
	case modeHongguo:
		return hongguoLogo
	case modeTikTok:
		return tiktokLogo
	case modeBili:
		return biliLogo
	case modeYouTube:
		return youtubeLogo
	case modeRenren:
		return renrenLogo
	case modeTVBox:
		return tvboxLogo
	case modeFanqie:
		return fanqieLogo
	case modeLive:
		return liveLogo
	case modeXimalaya:
		return ximalayaLogo
	}
	return logo
}

func (a *app) modeLogo(m appMode) *ui.Bitmap {
	if m.isPlugin() {
		return a.pluginLogo(a.resolvePluginID(m))
	}
	return modeLogo(m)
}

// hgDir returns the persistent directory for Hongguo profile and history files,
// or "" when running without a settings file (such as in tests).
func (a *app) hgDir() string {
	if a.settingsFile == "" {
		return ""
	}
	return filepath.Dir(a.settingsFile)
}

func (a *app) hgConfig() hg.Config {
	return hg.Config{
		ProfileDir:  a.hgDir(),
		SignerURL:   strings.TrimSpace(a.hgSignerURL),
		SignerToken: strings.TrimSpace(a.hgSignerToken),
		Direct:      a.hgDirect,
	}
}

// ensureHG lazily creates the MyHongguo service and its stores on first entry
// into MyHongguo mode, or for a timed check of reservations still to come
// (hgReleaseTick). Staying in MyDouyin mode without them never calls this.
func (a *app) ensureHG() *hgApp {
	if a.hg != nil {
		return a.hg
	}
	if a.host != nil {
		a.hg = a.browserNewHGInstance()
		return a.hg
	}
	cfg := a.hgConfig()
	h := newHGApp(cfg)
	a.startInstance(h)
	newSvc := a.newHGService
	if newSvc == nil {
		newSvc = func(c hg.Config) (hg.Service, error) {
			return hg.New(c)
		}
	}
	svc, err := newSvc(cfg)
	if err != nil {
		h.err = err.Error()
	} else {
		h.svc = svc
		h.initImages(a)
	}
	histPath := ""
	if dir := a.hgDir(); dir != "" {
		histPath = filepath.Join(dir, "hongguo-history.json")
	}
	hist, herr := hg.NewHistoryStore(histPath)
	if herr != nil {
		if h.err == "" {
			h.err = herr.Error()
		}
		hist, _ = hg.NewHistoryStore("")
	}
	h.hist = hist
	resPath := ""
	if dir := a.hgDir(); dir != "" {
		resPath = filepath.Join(dir, hgReservationsFile)
	}
	res, rerr := hg.NewReservationStore(resPath)
	if rerr != nil {
		if h.err == "" {
			h.err = rerr.Error()
		}
		res, _ = hg.NewReservationStore("")
	}
	h.res = res
	h.producers = hg.NewProducerStore(a.hgDir())
	a.hg = h
	a.hgTakeSyncedHistory() // what a paired device synced before MyHongguo opened
	// Split view can load Discover before the main window checks cloud data.
	if api := a.hgAccount(); api == nil || !api.LoggedIn() {
		for _, ch := range hgDiscoverChannels {
			a.loadHGDiscoverCache(h, ch)
		}
		a.hgPrefetchOrbitCovers(h)
		a.hgPrefetchDiscoverCovers(h, hgDiscoverChannels[0])
	}
	return h
}

// reconfigureHG applies updated Hongguo settings when the service is already
// initialized, leaving pure Douyin sessions untouched.
func (a *app) reconfigureHG() {
	if a.hg == nil {
		return
	}
	cfg := a.hgConfig()
	if a.hg.svc != nil {
		if err := a.hg.svc.Reconfigure(cfg); err != nil {
			a.hg.err = err.Error()
			a.toast = "红果配置应用失败：" + err.Error()
			return
		}
		a.hg.cfg = cfg
		a.hg.err = ""
		if api := a.hg.auth.api; api != nil {
			api.Reconfigure(cfg)
		}
		a.hg.initImages(a)
		a.hgRetryIfErrored()
		return
	}
	newSvc := a.newHGService
	if newSvc == nil {
		newSvc = func(c hg.Config) (hg.Service, error) {
			return hg.New(c)
		}
	}
	svc, err := newSvc(cfg)
	if err != nil {
		a.hg.err = err.Error()
		a.toast = "红果配置应用失败：" + err.Error()
		return
	}
	a.hg.svc, a.hg.cfg, a.hg.err = svc, cfg, ""
	a.hgAccount()
	a.hg.initImages(a)
	a.hgRetryIfErrored()
}

// resetHGDevice resets the anonymous Hongguo device identity asynchronously.
func (a *app) resetHGDevice() {
	if a.hgResetBusy {
		return
	}
	h := a.ensureHG()
	if h.svc == nil {
		a.toast = "红果服务未就绪：" + h.err
		return
	}
	a.hgResetBusy = true
	svc := h.svc
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		err := svc.ResetDevice(ctx)
		cancel()
		a.post(func() {
			a.hgResetBusy = false
			if err != nil {
				a.toast = "重置匿名设备失败：" + err.Error()
				return
			}
			a.toast = "已重置红果匿名设备"
			a.hgRetryIfErrored()
		})
	}()
}

// hgSuspend checkpoints active Hongguo episode progress and releases media
// playback when leaving MyHongguo mode, while keeping hgPagePlayer on the stack
// so returning to MyHongguo resumes at the saved position.
func (a *app) hgSuspend() {
	if a.hg != nil {
		a.hgCloseAuthDialogs()
		a.hg.closeStackPrefetch()
		if a.hg.player != nil {
			hp := a.hg.player
			a.hgCheckpoint(true)
			if hp.pl.vp != nil && !hp.finished {
				hp.resume = hp.currentPos()
			}
			hp.releasePlayer()
			hp.closePrefetch()
		}
		a.hgFlushDeferredUploads(a.hg, a.hg.auth.gen)
		a.hg.img.clear()
	}
	a.dropPicture(modeHongguo)
}

// hgClose cleans up Hongguo resources on window close.
func (a *app) hgClose() {
	a.hgSuspend()
	if a.hg != nil {
		a.hgFlushSyncUploads(hgCloseFlushTimeout)
		a.hg.discardStack()
		if a.hg.hist != nil {
			_ = a.hg.hist.Flush()
		}
	}
	a.hg = nil
}

func (a *app) biliDir() string {
	if a.settingsFile == "" {
		return ""
	}
	return filepath.Dir(a.settingsFile)
}

func (a *app) biliConfig() bili.Config {
	return bili.Config{
		ProfileDir: a.biliDir(),
		Direct:     true,
		// mygo draws Windows video into 8-bit BGRA (mf_windows.go), so an HDR
		// tier only tone-maps to a darker SDR picture than 4K; the web player
		// hides it on SDR screens too.
		SDROnly: runtime.GOOS == "windows",
	}
}

// ensureBili lazily creates the MyBili state and pure-Go Bilibili client on
// first entry into MyBili mode.
func (a *app) ensureBili() *biliApp {
	if a.bili != nil {
		return a.bili
	}
	if a.host != nil {
		a.bili = a.browserNewBiliInstance()
		return a.bili
	}
	cfg := a.biliConfig()
	b := newBiliApp(cfg)
	b.root = a.biliStartRoot()
	newSvc := a.newBiliService
	if newSvc == nil {
		newSvc = func(c bili.Config) bili.Service {
			return bili.New(c)
		}
	}
	b.svc = newSvc(cfg)
	b.initImages(a)
	a.bili = b
	return b
}

// biliSuspend releases active Bilibili media playback when leaving MyBili mode,
// keeping the player page on the stack so returning resumes cleanly.
func (a *app) biliSuspend() {
	if a.bili != nil {
		a.bili.stopPreview()
		a.biliCloseLogin()
		a.bili.accountOpen = false
		if a.bili.player != nil {
			bp := a.bili.player
			if bp.pl.vp != nil && !bp.finished {
				bp.resume = bp.currentPos()
				a.biliReportProgress(bp, bp.resume, true)
			}
			bp.releasePlayer()
		}
		if a.bili.live != nil {
			a.bili.live.closeAll()
		}
		if !a.biliHasWindows() {
			a.bili.img.clear()
		}
	}
	a.dropPicture(modeBili)
}

// biliClose cleans up Bilibili resources on window close.
func (a *app) biliClose() {
	if a.biliCDN.cancel != nil {
		a.biliCDN.cancel()
	}
	a.biliCloseAllWindows()
	a.biliSuspend()
	a.bili = nil
}

func (a *app) ytDir() string {
	if a.settingsFile == "" {
		return ""
	}
	return filepath.Dir(a.settingsFile)
}

func (a *app) ytConfig() yt.Config {
	return yt.Config{
		ProfileDir:        a.ytDir(),
		ProxyURL:          strings.TrimSpace(a.proxyURL),
		AllowAV1:          ytSupportsAV1Hardware(),
		PreferH264:        !ytSupportsAV1Hardware(),
		WebCookies:        a.ytWebSignIn,
		RequireWebConsent: true,

		AnonymousFirst: a.ytAnonymous.Load,
		Locale:         a.ytContentLocale,
	}
}

func (a *app) ytContentLocale() (language, region string) {
	if l := a.ytLocale.Load(); l != nil {
		return l[0], l[1]
	}
	return "", ""
}

// ytSetLocale stores what the settings picked, 自动 for codes not offered.
func (a *app) ytSetLocale(language, region string) {
	if !yt.HasLocale(yt.Languages, language) {
		language = ""
	}
	if !yt.HasLocale(yt.Regions, region) {
		region = ""
	}
	a.ytLocale.Store(&[2]string{language, region})
}

// ensureYT lazily creates the MyYouTube state and pure-Go YouTube client on
// first entry into MyYouTube mode.
func (a *app) ensureYT() *ytApp {
	if a.yt != nil {
		return a.yt
	}
	if a.host != nil {
		a.yt = a.browserNewYTInstance()
		a.ytWeb.seedSigning(a.yt.svc)
		return a.yt
	}
	cfg := a.ytConfig()
	y := newYTApp(cfg)
	a.startInstance(y)
	if api := a.nativeTransport(remoteYouTube); api != nil {
		y.cfg.ProfileDir, y.cfg.ProxyURL, y.cfg.WebCookies = "", "", nil
		y.svc = &serverYT{serverVideoClient{api: api, mode: "youtube"}}
		y.initImages(a)
		a.yt = y
		return y
	}
	cfg.OnSessionExpired = func() {
		a.post(func() {
			if a.yt == y && !y.logoutBusy && !y.svc.HasSession() {
				a.ytSyncSession()
			}
		})
	}
	newSvc := a.newYTService
	if newSvc == nil {
		newSvc = func(c yt.Config) yt.Service {
			return yt.New(c)
		}
	}
	y.svc = newSvc(cfg)
	if a.ytWeb.a == nil {
		a.ytWeb.a = a
	}
	a.ytWeb.seedSigning(y.svc)
	y.initImages(a)
	y.loadDownloads()
	a.yt = y
	return y
}

// ytSuspend releases active YouTube media playback when leaving MyYouTube mode,
// keeping the player page on the stack so returning resumes cleanly.
func (a *app) ytSuspend() {
	if a.yt != nil {
		a.yt.prefetch.close()
		a.ytCloseLogin()
		a.ytCloseVerify()
		a.yt.accountOpen = false
		a.yt.downloadsOpen, a.yt.downloadOptionsOpen = false, false
		a.yt.downloadOptions = nil
		a.ytCheckpoint()
		if a.yt.player != nil {
			yp := a.yt.player
			if yp.pl.vp != nil && !yp.finished {
				yp.resume = yp.at()
			}
			yp.releasePlayer()
			yp.chat.stopDanmaku()
		}
		a.yt.img.clear()
	}
	a.dropPicture(modeYouTube)
}

// ytClose cleans up YouTube resources on window close.
func (a *app) ytClose() {
	a.ytSuspend()
	if a.yt != nil {
		for _, job := range a.yt.downloads {
			if job.cancel != nil {
				job.cancel()
			}
		}
	}
	a.yt = nil
}

func (a *app) rrDir() string {
	if a.settingsFile == "" {
		return ""
	}
	return filepath.Dir(a.settingsFile)
}

func (a *app) rrConfig() rr.Config {
	return rr.Config{
		ProfileDir:   a.rrDir(),
		Direct:       true,
		AllowHEVC:    false,
		PreferAliCDN: true,
	}
}

// ensureRR lazily creates the MyRenren state and pure-Go Renren Video client on
// first entry into MyRenren mode.
func (a *app) ensureRR() *rrApp {
	if a.rr != nil {
		return a.rr
	}
	if a.host != nil {
		a.rr = a.browserNewRRInstance()
		return a.rr
	}
	cfg := a.rrConfig()
	r := newRRApp(cfg)
	a.startInstance(r)
	newSvc := a.newRRService
	if newSvc == nil {
		newSvc = func(c rr.Config) rr.Service {
			return rr.New(c)
		}
	}
	r.svc = newSvc(cfg)
	r.initImages(a)
	a.rr = r
	return r
}

// rrSuspend checkpoints active Renren Video episode progress and releases media
// playback when leaving MyRenren mode, keeping the player page on the stack so
// returning resumes cleanly.
func (a *app) rrSuspend() {
	if a.rr != nil {
		a.rrCloseLogin()
		a.rr.accountOpen = false
		a.rrCheckpoint(true)
		if a.rr.player != nil {
			rp := a.rr.player
			if rp.pl.vp != nil && !rp.finished {
				rp.resume = rp.currentPos()
			}
			rp.releasePlayer()
		}
		a.rr.img.clear()
	}
	a.dropPicture(modeRenren)
}

// rrClose cleans up Renren Video resources on window close.
func (a *app) rrClose() {
	a.rrSuspend()
	a.rr = nil
}

func (a *app) tvDir() string {
	if a.settingsFile == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(a.settingsFile), "tvbox")
}

func (a *app) tvConfig() tvbox.Config {
	return tvbox.Config{
		ProfileDir: a.tvDir(),
		ProxyURL:   strings.TrimSpace(a.proxyURL),
	}
}

// ensureTV lazily creates the MyTV state, pure-Go TVBox client and local
// subscription/history store on first entry into MyTV mode.
func (a *app) ensureTV() *tvApp {
	if a.tv != nil {
		return a.tv
	}
	if a.host != nil {
		a.tv = a.browserNewTVInstance()
		return a.tv
	}
	cfg := a.tvConfig()
	newSvc := a.newTVService
	if newSvc == nil {
		newSvc = func(c tvbox.Config) tvbox.Service { return tvbox.New(c) }
	}
	t := newTVApp(cfg, newSvc(cfg), tvbox.NewStore(cfg.ProfileDir))
	a.startInstance(t)
	t.initImages(a)
	a.tv = t
	return t
}

// tvSuspend checkpoints VOD progress and releases media playback when leaving
// MyTV mode, keeping the player page on the stack so returning resumes.
func (a *app) tvSuspend() {
	if a.tv != nil {
		a.tvClosePanLogin()
		a.tv.subDialogOpen = false
		a.tv.siteMenuOpen = false
		a.tvCheckpoint(true)
		if tp := a.tv.player; tp != nil {
			if tp.pl.vp != nil && !tp.finished {
				tp.resume = tp.currentPos()
			}
			tp.releasePlayer()
		}
		a.tv.img.clear()
	}
	a.dropPicture(modeTVBox)
}

// tvClose cleans up MyTV resources on window close.
func (a *app) tvClose() {
	a.tvSuspend()
	if a.tv != nil {
		if a.tv.compUICancel != nil {
			a.tv.compUICancel() // the dialog poller, which would outlive this MyTV
		}
		a.tv.releaseExtProxy()
		if a.tv.store != nil {
			_ = a.tv.store.Flush()
		}
		if cs := a.tv.companion(); cs != nil {
			_ = cs.Close() // reaps the local Java T3 engine
		}
	}
	a.tv = nil
}

func (a *app) fqDir() string {
	if a.settingsFile == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(a.settingsFile), "fanqie")
}

func (a *app) fqConfig() fq.Config {
	cfg := fq.DefaultConfig(a.fqDir())
	cfg.CacheLimitMB = a.fqCacheLimitMBValue()
	cfg.Secrets = a.fqNewSecretStore()
	cfg.Paused = func(sourceID string) bool { return a.hub.Pause().For(fqHubSource(sourceID)) }
	cfg.Sidecar = fq.SidecarConfig{
		BaseURL:     strings.TrimSpace(a.fqSidecarURL),
		AllowRemote: a.fqSidecarAllowRemote,
		ChapterPath: strings.TrimSpace(a.fqSidecarChapterPath),
	}
	return cfg
}

// ensureFQ lazily creates the MyFanqie state and pure-Go Fanqie novel service
// on first entry into MyFanqie mode.
func (a *app) ensureFQ() *fqApp {
	if a.fq != nil {
		return a.fq
	}
	if a.host != nil {
		a.fq = a.browserNewFQInstance()
		return a.fq
	}
	cfg := a.fqConfig()
	f := newFQApp(cfg)
	a.startInstance(f)
	// Publish a.fq before newSvc(cfg) because reading OS secrets via
	// mygo.Secrets pumps the native event loop on the main thread and may
	// trigger a reentrant fqView() frame before newSvc returns.
	a.fq = f
	newSvc := a.newFQService
	if newSvc == nil {
		newSvc = fq.NewService
	}
	svc, err := newSvc(cfg)
	if err != nil {
		f.err = err.Error()
	} else {
		f.svc = svc
		f.initImages(a)
		f.reloadLocal()
		if moved := svc.RecoveredFiles(); len(moved) > 0 {
			a.toast = fmt.Sprintf("番茄本地数据已损坏，已重置并备份为 %s", filepath.Base(moved[0]))
		}
	}
	return f
}

// fqSuspend checkpoints reading progress and releases decoded cover bitmaps
// when leaving MyFanqie mode, keeping the page stack intact to resume cleanly.
func (a *app) fqSuspend() {
	a.fqSuspendKeepTTS(false)
}

func (a *app) fqSuspendKeepTTS(keep bool) {
	if a.fqReaderPip() {
		a.dismissPip()
	}
	if a.fq != nil {
		if keep {
			a.fq.tts.toneMenuOpen, a.fq.tts.volumeOpen = false, false
		} else {
			a.fqTTSStop()
		}
		a.fqCloseDialogs()
		a.fqReaderCheckpoint()
		a.fq.img.clear()
	}
	a.dropPicture(modeFanqie)
}

// fqClose cleans up MyFanqie resources on window close.
func (a *app) fqClose() {
	a.fqSuspend()
	if a.fq != nil {
		a.fqCancelBatchCache()
		if a.fq.imgHTTP != nil {
			a.fq.imgHTTP.CloseIdleConnections()
		}
		if a.fq.svc != nil {
			_ = a.fq.svc.Close()
		}
	}
	a.fq = nil
}

func (a *app) xmConfig() xm.Config {
	return xm.Config{
		ProfileDir: a.hgDir(),
	}
}

func (a *app) ensureXM() *xmApp {
	if a.xm != nil {
		return a.xm
	}
	if a.host != nil {
		a.xm = a.browserNewXMInstance()
		return a.xm
	}
	cfg := a.xmConfig()
	newSvc := a.newXMService
	if newSvc == nil {
		newSvc = func(c xm.Config) xm.Service { return xm.New(c) }
	}
	x := newXMApp(cfg, newSvc(cfg))
	a.startInstance(x)
	x.initImages(a)
	a.xm = x
	return x
}

// modeAutoPlaysOnEnter reports whether entering m immediately starts playing
// feed video/audio without the user picking a card first.
func modeAutoPlaysOnEnter(m appMode) bool {
	return m == modeDouyin || m == modeTikTok
}

func (a *app) xmSuspend() {
	a.xmSuspendKeepAudio(a.xmBgActive())
}

func (a *app) xmSuspendKeepAudio(keepAudio bool) {
	if a.xm != nil {
		a.xmCloseLogin()
		a.xm.accountOpen = false
		a.xm.manuscriptOpen = false
		a.xm.commentsOpen = false
		a.xmCheckpoint(true)
		if !keepAudio {
			a.xmSuspendAudio()
			a.syncNowPlaying()
		}
		if a.xm.img != nil {
			a.xm.img.clear()
		}
		if a.xm.svc != nil {
			a.xm.svc.Trim()
		}
	}
	a.dropPicture(modeXimalaya)
}

func (a *app) xmClose() {
	a.xmSuspendKeepAudio(false)
	if a.xm != nil && a.xm.svc != nil {
		_ = a.xm.svc.Close()
	}
	a.xm = nil
}

// refreshesOnEnter is whether 进入时刷新 has m load anew as it is switched to
// (#1154): the root's videos for 抖音 and TikTok, another drama for 红果.
func refreshesOnEnter(m appMode) bool {
	return m == modeDouyin || m == modeTikTok || m == modeHongguo
}

// switchMode transitions cleanly between built-in modes and registered plugins,
// releasing active media from the outgoing mode and lazily initializing the target mode.
func (a *app) switchMode(next appMode) {
	returningToBili := next == modeBili && a.mode != modeBili
	a.changeMainMode(next, true)
	if returningToBili && a.biliMultiWindow() && !a.settingsSave.biliFocusMainOnReturn {
		if bw := a.bili.recentWindow(); bw != nil {
			focusBiliOSWindow(bw)
		}
	}
}

// Explicit navigation (browse, search, downloads) keeps the main window in front.
func (a *app) switchMainMode(next appMode) {
	a.changeMainMode(next, false)
}

func (a *app) changeMainMode(next appMode, returning bool) {
	a.stopHoverPreview()
	a.brandMenuOpen = false
	if a.browserHandleModeSwitch(next, returning) {
		return
	}
	if next == a.mode && (!next.isPlugin() || a.resolvePluginID(next) == a.activePluginID) {
		if !returning {
			a.applyModeStage(modeMemory{})
		}
		return
	}
	if next == modeTikTok && a.ensureTikTokClient() == nil {
		return
	}
	a.closeAISubSession()
	a.sheet, a.notes, a.dms = nil, nil, nil
	a.cancelSuggestions()
	a.ttWeb.layout = false
	a.shareOpen, a.moreOpen, a.qualityOpen, a.speedOpen, a.volumeOpen, a.dmSettingsOpen = false, false, false, false, false, false
	a.orbit.hotOpen = false
	a.group.open, a.cmShare = false, nil
	a.picViewer.open = false
	if a.liveChat != nil {
		a.liveChat.gifts.open = false
	}
	a.rememberModeStage()

	out := a.mode
	if a.split.on && next == a.split.side { // 分屏: the side's mode comes here, this one goes beside it
		a.moveMainToSide(next)
		a.muted, a.split.sideMuted = a.split.sideMuted, a.muted // each pane's sound goes with what it plays
		a.volume, a.split.sideVolume, a.split.sideVolumeSet = a.sideVolume(), a.volume, true
	}
	if !a.split.on || out != a.split.side {
		if out == modeFanqie {
			a.fqSuspendKeepTTS(a.fqTTSGoing())
		} else {
			a.suspendMode(out)
		}
	} else if out == modeLive {
		a.liveDetachCellSurfaces()
	}
	if a.split.on { // the players changed panes: each surface places its own afresh
		if a.split.detached {
			a.mainVideo.hide()
			a.splitVideo.hide()
		}
		a.mainVideo.player, a.splitVideo.player = nil, nil
	}
	a.clearDanmakuCanvases()

	if (a.mode == modeTikTok) != (next == modeTikTok) {
		a.swapVideoState(next == modeTikTok)
	}
	leftYouTube := a.mode == modeYouTube && next != modeYouTube && !(a.split.on && a.split.side == modeYouTube)
	a.recordGroupMode(out)
	a.split.prev = a.mode
	a.mode = next
	a.restorePlatformVolume(next)
	if next.isPlugin() {
		a.activePluginID = a.resolvePluginID(next)
	} else {
		a.activePluginID = ""
	}
	a.syncThemeSource()
	a.recordGroupMode(next)
	if leftYouTube {
		a.ytWeb.touch() // shorten idle timeout after leaving YouTube
	}
	if a.win != nil {
		a.win.SetTitle(a.osWindowTitle(a.desktopTitle()))
	}
	a.syncSplitWindowTitle()
	fresh := a.refreshOnEnter && refreshesOnEnter(next)
	if fresh && next == modeHongguo {
		a.hgFreshEntry()
	}
	a.resumeMainMode(next, returning)
	if a.isShortVideo() && len(a.pages) > 0 {
		a.paused = a.cur().paused
		switch {
		case len(a.pages) > 1: // an author's or a search's page goes on where it was left
		case fresh:
			a.refreshKey()
		default: // back on a root's covers kept from long ago (#1010)
			a.refreshStale(a.cur())
		}
		a.fill()
	}
	if a.mode != modeXimalaya && a.xmBgActive() {
		if a.bookYields(modeXimalaya) {
			a.xmSetPaused(true)
		} else {
			a.xmSyncBgLoop()
		}
	} else if a.mode == modeXimalaya {
		a.xmSyncBgLoop()
	}
	if a.fqTTSBehind() && a.fqTTSGoing() && a.bookYields(modeFanqie) {
		a.fqTTSPause()
	}
	a.applyRate() // a.pages may now be the other short mode's, at its own speed (#217)
	if a.split.on {
		a.setVolume(a.volume, a.muted) // each player to the mute of the pane it is in now
		a.redrawerMode(next)
	}
	a.saveSettings()
	a.scheduleHeapTrim()
	a.syncNowPlaying() // the media keys go to what the new mode plays (#786)
	a.redraw()
}

// releaseIdleWebViews destroys background WebViews that have no active eval,
// login modal, or pinned layout so hidden windows do not keep WebContent alive.
func (a *app) releaseIdleWebViews() {
	if a.dyWeb().warmIdle() && !a.commentsOnPage() {
		a.dyWeb().destroy()
	}
	if a.ttWeb.warmIdle() {
		a.ttWeb.destroy()
	}
	if a.ytWeb.warmIdle() {
		a.ytWeb.destroy()
	}
	a.destroyGuestLiveSignerIfIdle()
	cctvH5E.destroyIfIdle()
	cctvYSP.destroyIfIdle()
	cctvGDTv.destroyIfIdle()
}

// scheduleHeapTrim coalesces an asynchronous FreeOSMemory pass after dropping
// an outgoing mode's bitmaps or hiding the window to the tray. Headless unit
// tests skip OS scavenging unless heapTrimFn is explicitly set.
func (a *app) scheduleHeapTrim() {
	fn := a.heapTrimFn
	if fn == nil {
		if a.win == nil {
			return
		}
		fn = debug.FreeOSMemory
	}
	if !a.heapTrimBusy.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer a.heapTrimBusy.Store(false)
		fn()
	}()
}

const modeCount = int(modePlugin) + 1

// modeGroupID identifies one of the top-level mode groups: the 6 of the
// built-in modes, and 插件, which holds every plugin whatever its kind, so that
// plugins added one after another never crowd a built-in group.
type modeGroupID uint8

const (
	modeGroupShort modeGroupID = iota
	modeGroupHongguo
	modeGroupVideo
	modeGroupVOD
	modeGroupLive
	modeGroupRead
	modeGroupPlugin
	modeGroupCount
)

func (id modeGroupID) String() string {
	switch id {
	case modeGroupHongguo:
		return "hongguo"
	case modeGroupVideo:
		return "video"
	case modeGroupVOD:
		return "vod"
	case modeGroupLive:
		return "live"
	case modeGroupRead:
		return "read"
	case modeGroupPlugin:
		return "plugin"
	}
	return "short"
}

type modeGroupDef struct {
	id    modeGroupID
	name  string
	short string
	modes []appMode
}

var modeGroupDefs = [modeGroupCount]modeGroupDef{
	modeGroupShort:   {modeGroupShort, "短视频", "短视频", []appMode{modeDouyin, modeTikTok}},
	modeGroupHongguo: {modeGroupHongguo, "红果", "红果", []appMode{modeHongguo}},
	modeGroupVideo:   {modeGroupVideo, "视频社区", "长视频", []appMode{modeBili, modeYouTube}},
	modeGroupVOD:     {modeGroupVOD, "影视剧集", "影视", []appMode{modeRenren, modeTVBox}},
	modeGroupLive:    {modeGroupLive, "聚合直播", "聚合直播", []appMode{modeLive}},
	modeGroupRead:    {modeGroupRead, "阅读听书", "读听", []appMode{modeFanqie, modeXimalaya}},
	modeGroupPlugin:  {modeGroupPlugin, "插件", "插件", nil},
}

// modeGroup is one place in the lists of modes: a built-in group, 插件, a group
// of the user's own, or a mode standing by itself (#1737).
type modeGroup struct {
	key   string // modeGroupID.String of a built-in group, else "group:"+name or "mode:"+the mode
	name  string // "" for a mode by itself
	short string
	own   bool // the user's, by name
	modes []appMode
}

// inGrid is whether the brand menu shows g as a grid of tiles, for a group
// that may hold any number of modes.
func (g modeGroup) inGrid() bool { return g.own || g.key == modeGroupPlugin.String() }

func modeGroupOf(m appMode) modeGroupID {
	if m.isPlugin() {
		return modeGroupPlugin
	}
	for _, def := range modeGroupDefs {
		if slices.Contains(def.modes, m) {
			return def.id
		}
	}
	return modeGroupShort
}

func (l modeLayout) manifests() []plugin.Manifest {
	if l.reg != nil {
		ms := l.reg.Manifests()
		for _, m := range ms {
			internPluginManifest(m)
		}
		return ms
	}
	if defaultPluginReg != nil {
		return defaultPluginReg.Manifests()
	}
	return nil
}

func (l modeLayout) availableModes() []appMode {
	pms := l.manifests()
	out := make([]appMode, 0, len(builtinModes)+len(pms))
	out = append(out, builtinModes...)
	for _, pm := range pms {
		id := strings.TrimSpace(pm.ID)
		if id == "" {
			continue
		}
		m := pluginMode(id)
		if !slices.Contains(out, m) {
			out = append(out, m)
		}
	}
	return out
}

func (l modeLayout) groupModes(gid modeGroupID) []appMode {
	out := slices.Clone(modeGroupDefs[gid].modes)
	if gid != modeGroupPlugin {
		return out
	}
	for _, pm := range l.manifests() {
		if id := strings.TrimSpace(pm.ID); id != "" {
			m := pluginMode(id)
			if !slices.Contains(out, m) {
				out = append(out, m)
			}
		}
	}
	return out
}

func (a *app) groupModes(gid modeGroupID) []appMode {
	a.ensurePluginRegistry()
	return a.modes.groupModes(gid)
}

// groupOf is the group m is listed in, without its modes: the one the user put
// it in, itself where taken out of any, else its built-in one or 插件.
func (l modeLayout) groupOf(m appMode) modeGroup {
	name, placed := l.placed[m.String()]
	switch {
	case !placed:
		def := modeGroupDefs[modeGroupOf(m)]
		return modeGroup{key: def.id.String(), name: def.name, short: def.short}
	case name == "":
		return modeGroup{key: "mode:" + m.String()}
	}
	return modeGroup{key: "group:" + name, name: name, short: name, own: true}
}

// groups is the shown modes in their groups, each group where its first mode is.
func (l modeLayout) groups() []modeGroup { return l.grouped(l.shown()) }

// entries is groups with the hidden modes too.
func (l modeLayout) entries() []modeGroup { return l.grouped(l.ordered()) }

func (l modeLayout) grouped(ms []appMode) []modeGroup {
	// 番茄, 聚合直播, 喜马拉雅 is appMode's order, and that of the settings saved
	// before #1737, where 聚合直播 has ⌘5 and 阅读听书 ⌘6. arrange keeps a group's
	// modes together, so an order it made is never taken for that one.
	ord := l.ordered()
	read := modeGroupRead.String()
	if ord[7] == modeFanqie && ord[8] == modeLive && slices.Index(ord, modeXimalaya) > 8 &&
		l.groupOf(modeFanqie).key == read && l.groupOf(modeXimalaya).key == read {
		if i := slices.Index(ms, modeFanqie); i >= 0 && i+1 < len(ms) && ms[i+1] == modeLive {
			ms[i], ms[i+1] = ms[i+1], ms[i]
		}
	}
	var out []modeGroup
	at := map[string]int{}
	for _, m := range ms {
		g := l.groupOf(m)
		i, ok := at[g.key]
		if !ok {
			i = len(out)
			at[g.key] = i
			out = append(out, g)
		}
		out[i].modes = append(out[i].modes, m)
	}
	return out
}

func (a *app) visibleModeGroups() []modeGroup {
	a.ensurePluginRegistry()
	return a.modes.groups()
}

func (a *app) visibleModeGroupOf(m appMode) (modeGroup, bool) {
	for _, g := range a.visibleModeGroups() {
		if slices.Contains(g.modes, m) {
			return g, true
		}
	}
	return modeGroup{}, false
}

// modeGroupName is what the lists call g: a mode by itself has its own name.
func (a *app) modeGroupName(g modeGroup) string {
	if g.name == "" && len(g.modes) > 0 {
		return a.modeAboutOf(g.modes[0]).short
	}
	return g.name
}

func (a *app) recordGroupMode(m appMode) {
	if m == modeNone {
		return
	}
	if a.groupLast == nil {
		a.groupLast = map[string]appMode{}
	}
	a.groupLast[a.modes.groupOf(m).key] = m
}

func (a *app) groupPrimary(g modeGroup) appMode {
	if len(g.modes) == 0 {
		return a.mode
	}
	if slices.Contains(g.modes, a.mode) {
		a.recordGroupMode(a.mode)
		return a.mode
	}
	if last, ok := a.groupLast[g.key]; ok && slices.Contains(g.modes, last) {
		return last
	}
	return g.modes[0]
}

// triggerModeGroupKey handles ⌘1..⌘9: when already inside group idx and the
// group has siblings, flip to the next visible mode in the group; otherwise
// enter the group's remembered primary mode.
func (a *app) triggerModeGroupKey(idx int) {
	groups := a.visibleModeGroups()
	if idx < 0 || idx >= len(groups) {
		return
	}
	g := groups[idx]
	if len(g.modes) == 0 {
		return
	}
	if cur := slices.Index(g.modes, a.mode); cur >= 0 {
		if len(g.modes) > 1 {
			a.switchMode(g.modes[(cur+1)%len(g.modes)])
		}
		return
	}
	a.switchMode(a.groupPrimary(g))
}

// modeLayout is the order the modes are listed in and the ones the lists
// leave out (#197), which the brand menu, the edge dock and 循环切换模式 go
// by alike. Modes and plugins are stored by string ID so any built-in or
// external plugin can be reordered and hidden/unhidden.
type modeLayout struct {
	reg    *plugin.Registry
	order  []string
	hidden map[string]bool
	placed map[string]string // the group the user put a mode in, "" for by itself (#1737)
}

// ordered is every mode in the order the lists have them.
func (l modeLayout) ordered() []appMode {
	avail := l.availableModes()
	if len(l.order) == 0 {
		return avail
	}
	byID := make(map[string]appMode, len(avail))
	for _, m := range avail {
		byID[m.String()] = m
	}
	out := make([]appMode, 0, len(avail))
	seen := make(map[appMode]bool, len(avail))
	for _, id := range l.order {
		if m, ok := byID[id]; ok && !seen[m] {
			seen[m] = true
			out = append(out, m)
		}
	}
	for _, m := range avail {
		if !seen[m] {
			out = append(out, m)
		}
	}
	return out
}

func (l modeLayout) isHidden(m appMode) bool {
	if len(l.hidden) == 0 || !l.hidden[m.String()] {
		return false
	}
	ord := l.ordered()
	for _, x := range ord {
		if !l.hidden[x.String()] {
			return true
		}
	}
	// When every available mode was marked hidden, the first ordered mode stays visible.
	return len(ord) > 0 && ord[0] != m
}

// shown is the modes the lists show, in their order.
func (l modeLayout) shown() []appMode {
	ord := l.ordered()
	return slices.DeleteFunc(ord, func(m appMode) bool { return l.isHidden(m) })
}

// arrange has the lists follow gs, the modes of a group one after another.
func (l *modeLayout) arrange(gs []modeGroup) {
	names := func(gs []modeGroup) (ids []string) {
		for _, g := range gs {
			for _, m := range g.modes {
				ids = append(ids, m.String())
			}
		}
		return ids
	}
	l.order = names(gs)
	if slices.Equal(l.order, names(modeLayout{reg: l.reg, placed: l.placed}.entries())) {
		l.order = nil
	}
}

func (l *modeLayout) place(m appMode, group string) {
	l.placed = maps.Clone(l.placed)
	if l.placed == nil {
		l.placed = map[string]string{}
	}
	l.placed[m.String()] = group
}

// move takes m one step up (d -1) or down (1): past a mode of its group, from
// the group's end out of it to stand by itself, and by itself past whole groups.
func (l *modeLayout) move(m appMode, d int) {
	gs := l.entries()
	i := slices.IndexFunc(gs, func(g modeGroup) bool { return slices.Contains(g.modes, m) })
	if i < 0 {
		return
	}
	ms := gs[i].modes
	j := slices.Index(ms, m)
	switch k := j + d; {
	case len(ms) == 1:
		if i+d < 0 || i+d >= len(gs) {
			return
		}
		if gs[i].key == modeGroupPlugin.String() { // the next plugin installed starts 插件 anew, not here
			l.place(m, "")
		}
		gs[i], gs[i+d] = gs[i+d], gs[i]
	case k >= 0 && k < len(ms):
		ms[j], ms[k] = ms[k], ms[j]
	default:
		l.place(m, "")
		gs[i].modes = slices.Delete(ms, j, j+1)
		gs = slices.Insert(gs, i+max(d, 0), modeGroup{modes: []appMode{m}})
	}
	l.arrange(gs)
}

// moveGroup trades the group with key's place with the one d places from it.
func (l *modeLayout) moveGroup(key string, d int) {
	gs := l.entries()
	i := slices.IndexFunc(gs, func(g modeGroup) bool { return g.key == key })
	if j := i + d; i >= 0 && j >= 0 && j < len(gs) {
		gs[i], gs[j] = gs[j], gs[i]
		l.arrange(gs)
	}
}

// regroup puts m at the end of the user's group named, by itself for "", or
// back in its built-in group for nil. Where that has no other mode, m stays put.
func (l *modeLayout) regroup(m appMode, group *string) {
	l.arrange(l.entries())
	ms := l.ordered()
	from := slices.Index(ms, m)
	if from < 0 {
		return
	}
	if group != nil {
		l.place(m, *group)
	} else {
		l.placed = maps.Clone(l.placed)
		delete(l.placed, m.String())
	}
	ms = slices.Delete(ms, from, from+1)
	to, key := from, l.groupOf(m).key
	for i, x := range ms {
		if l.groupOf(x).key == key {
			to = i + 1
		}
	}
	l.arrange(l.grouped(slices.Insert(ms, to, m)))
}

// renameGroup renames the user's group from, into one that has the name to.
func (l *modeLayout) renameGroup(from, to string) {
	l.placed = maps.Clone(l.placed)
	for id, name := range l.placed {
		if name == from {
			l.placed[id] = to
		}
	}
	l.arrange(l.entries())
}

// hide leaves m out of the lists, or puts it back; the last mode shown
// stays, so that the lists always offer one.
func (l *modeLayout) hide(m appMode, hidden bool) {
	ord := l.ordered()
	if l.hidden == nil {
		if !hidden {
			return
		}
		l.hidden = map[string]bool{}
	}
	// Materialize effective visibility before mutating so an auto-unhidden first mode stays accurate.
	allRawHidden := len(ord) > 0
	for _, x := range ord {
		if !l.hidden[x.String()] {
			allRawHidden = false
			break
		}
	}
	if allRawHidden {
		delete(l.hidden, ord[0].String())
	}
	if hidden && !l.isHidden(m) && len(l.shown()) <= 1 {
		return
	}
	if hidden {
		l.hidden[m.String()] = true
	} else {
		delete(l.hidden, m.String())
	}
}

func (l *modeLayout) reset() {
	l.order = nil
	l.hidden = nil
	l.placed = nil
}

func (l modeLayout) equal(other modeLayout) bool {
	o1, h1 := l.names()
	o2, h2 := other.names()
	return slices.Equal(o1, o2) && slices.Equal(h1, h2) && maps.Equal(l.placed, other.placed)
}

// names is l as the settings keep it, by appMode.String: nil for the
// order and the hidden of the zero layout.
func (l modeLayout) names() (order, hidden []string) {
	avail := l.availableModes()
	ms := l.ordered()
	if !slices.Equal(ms, avail) {
		order = make([]string, len(ms))
		for i, m := range ms {
			order[i] = m.String()
		}
	}
	for _, m := range ms {
		if l.isHidden(m) {
			hidden = append(hidden, m.String())
		}
	}
	return order, hidden
}

// legacyModeName trims a saved mode name and renames a former built-in mode
// to its plugin, so saved order and hiding carry over.
func legacyModeName(raw string) string {
	s := strings.TrimSpace(raw)
	if id, ok := legacyModeNames[strings.ToLower(s)]; ok {
		return id
	}
	return s
}

// parseModeLayout reads a layout as names writes it. Modes it does not
// list come after those it does, as one added in an update; a name it
// does not know is left out; and with every mode hidden, the first shows.
func parseModeLayout(order, hidden []string, placed map[string]string, reg *plugin.Registry) modeLayout {
	l := modeLayout{reg: reg}
	for raw, group := range placed {
		if s := legacyModeName(raw); s != "" {
			if l.placed == nil {
				l.placed = map[string]string{}
			}
			l.placed[s] = cleanModeGroupName(group)
		}
	}
	seenOrder := map[string]bool{}
	for _, raw := range order {
		s := legacyModeName(raw)
		if s != "" && !seenOrder[s] {
			seenOrder[s] = true
			l.order = append(l.order, s)
		}
	}
	for _, raw := range hidden {
		s := legacyModeName(raw)
		if s != "" {
			if l.hidden == nil {
				l.hidden = map[string]bool{}
			}
			l.hidden[s] = true
		}
	}
	return l
}

// cycleMode switches to the mode after this one in the lists (#194), past
// the one 分屏 plays beside it and any that cannot open now, as TikTok
// without its client; from a mode they leave out, to their first.
func (a *app) cycleMode() {
	a.ensurePluginRegistry()
	ms := a.modes.shown()
	i := slices.Index(ms, a.mode)
	for n := 1; n <= len(ms); n++ {
		next := ms[(i+n)%len(ms)]
		if a.split.on && next == a.split.side {
			continue
		}
		if a.switchMode(next); a.mode == next {
			return
		}
	}
}

// suspendMode lets m's players and streams go as it leaves the window,
// keeping where each got to for when it comes back.
func (a *app) suspendMode(m appMode) {
	switch m {
	case modeDouyin, modeTikTok:
		if len(a.pages) > 0 {
			a.cur().paused = a.paused
		}
		a.setPip(false)
		a.preload.close()
		a.clipPreload.close()
		a.closeLiveRoom()
		if a.held != nil {
			a.release(a.held)
		}
		for _, p := range a.pages {
			for _, s := range p.list {
				a.release(s)
			}
		}
		a.img.clear()
		a.photos.clear()
		a.mainVideo.hide()
		a.mainVideo.player = nil
	case modeHongguo:
		if m == a.mode { // 小窗 shows the main pane's episode, not the side's
			a.setPip(false)
		}
		a.hgSuspend()
	case modeBili:
		if m == a.mode { // as 红果's: 小窗 shows the main pane's video (#297)
			a.setPip(false)
		}
		a.biliSuspend()
	case modeYouTube:
		a.ytSuspend()
	case modeRenren:
		a.rrSuspend()
	case modeTVBox:
		a.tvSuspend()
	case modeFanqie:
		a.fqSuspend()
	case modeLive:
		a.liveSuspend()
	case modeXimalaya:
		a.xmSuspend()
	default:
		if m.isPlugin() {
			if m == a.mode { // as 红果's
				a.setPip(false)
			}
			a.pluginSuspend(a.resolvePluginID(m))
		}
	}
}

// enterMode makes m ready to show: its service made once, what it shows
// loaded, its player opened again where it was left.
func (a *app) enterMode(m appMode) {
	switch m {
	case modeHongguo:
		a.ensureHG()
		a.hgEnsureActiveLoaded()
	case modeBili:
		a.ensureBili()
		a.biliEnsureActiveLoaded()
		if lp := a.bili.live; a.biliLivePlaying() && lp != nil && lp.pl.vp == nil && !lp.loading {
			a.biliLoadLiveStream(lp)
			a.biliConnectLiveWS(lp)
		}
	case modeYouTube:
		a.ensureYT()
		a.ytRefreshStale()
		a.ytEnsureActiveLoaded()
		a.ytPrewarm()
	case modeRenren:
		a.ensureRR()
		a.rrEnsureActiveLoaded()
	case modeTVBox:
		a.ensureTV()
		a.tvEnsureActiveLoaded()
	case modeFanqie:
		a.ensureFQ()
		a.fqEnsureActiveLoaded()
	case modeLive:
		a.ensureLive()
		a.liveEnsureActiveLoaded()
	case modeXimalaya:
		a.ensureXM()
		a.xmEnsureActiveLoaded()
	case modeTikTok:
		if a.win != nil && (!a.signedIn || a.me.ID == "") {
			a.startTikTokLogin()
		}
	default:
		if m.isPlugin() {
			id := a.resolvePluginID(m)
			a.activePluginID = id
			a.ensurePlugin(id)
			a.pluginEnsureActiveLoaded()
		} else {
			a.startDouyinServices()
		}
	}
}

func brandBarLeftFor(goos string) float32 {
	if goos == "windows" || goos == "linux" {
		return 20
	}
	return contentLeft + 8
}

func brandBarLeft() float32 {
	return brandBarLeftFor(runtime.GOOS)
}

// windowButtonsInset is how far in from the left and right edges a strip
// along a player's top edge keeps, pad clear of the window's own buttons:
// macOS's traffic lights on the left, Windows' on the right. Only 网页全屏
// puts the player under them, unless MyBili's top bar stays over it (#1957);
// full screen hides them, and TitleBar is zero.
func (a *app) windowButtonsInset(c *ui.Context, pad float32) (left, right float32) {
	if !a.theater || a.biliKeepsTopBar() {
		return pad, pad
	}
	bar := c.TitleBar()
	rightInset := bar.Right
	if a.splitHorizontal() {
		rightInset = 0
	}
	return bar.Left + pad, rightInset + pad
}

func (a *app) brandMenuLeft() float32 {
	return brandBarLeft()
}

const brandHoverLinger = 220 * time.Millisecond

// brandSwitcher renders direct actions for one visible mode, or the top-left
// mode switcher with sibling tabs on hover for multiple visible modes.
func (a *app) brandSwitcher(c *ui.Context) {
	// The logo alone where the bar has no room for the longest name and a
	// button beside it, which would run under the search field (#1879).
	compact := a.topLeftMax(c) < 200
	groups := a.visibleModeGroups()
	// Let the mode label give up space to fixed controls (including
	// the browser tab toggle) before the refresh icon reaches search.
	cluster := ui.Row(c.Key("brand-cluster")).Height(34).Gap(4).AlignItems(ui.Center).Shrink(1).MinWidth(0)
	if len(groups) == 1 && len(groups[0].modes) == 1 {
		a.brandQuickOpen = false
		cluster.Children(func() {
			a.brandActions(c, true)
			a.pageRefreshButton(c)
			if a.split.on && a.split.detached {
				a.brandSplitWindowBadge(c)
			}
		})
		return
	}

	var sibs []appMode
	for _, g := range groups {
		if !slices.Contains(g.modes, a.mode) {
			continue
		}
		for _, m := range g.modes {
			if m != a.mode {
				sibs = append(sibs, m)
			}
		}
		break
	}

	cluster.Children(func() {
		b := ui.ButtonBase(c.Key("brand-switcher")).Row().Height(34).Shrink(1).MinWidth(0).Padding(0, onOff[float32](compact, 6, 10), 0, 6).Gap(onOff[float32](compact, 4, 7)).Radius(10).
			AlignItems(ui.Center).FocusRing(false).Label(tl("切换模式"))
		switch {
		case a.brandMenuOpen:
			b.Background(pal.press).Border(1, pal.hairline)
		case b.Hovered():
			b.Background(pal.hover)
		}
		b.Children(func() {
			ui.Image(c, puffinLogo).Size(23, 23).Shrink(0)
			if !compact {
				ui.Text(c, tl("海雀")).FontSize(16).FontWeight(boldWeight(700)).TextColor(pal.strong).SingleLine()
				ui.Box(c).Size(1, 14).Background(pal.hairline)
				ui.Text(c, tl(a.modeAboutOf(a.mode).short)).FontSize(13).FontWeight(500).TextColor(pal.muted).MaxWidth(96).Shrink(1).MinWidth(0).SingleLine()
			}
			ui.Icon(c, iconChevronDown).Size(13, 13).TextColor(onOff(a.brandMenuOpen || b.Hovered(), pal.text, pal.muted))
		})
		if a.keyHint.shown {
			keyBadgeText(c, b, "modes", modeKeysName)
		}
		if b.Clicked() {
			a.brandMenuOpen = !a.brandMenuOpen
			if a.brandMenuOpen {
				a.brandFolder = nil
			}
			a.brandQuickOpen = false
		} else if !a.brandMenuOpen && len(sibs) > 0 {
			a.brandQuickModes(c, b, sibs)
		} else {
			a.brandQuickOpen = false
		}

		a.pageRefreshButton(c)
		if a.mode == modeLive && !(a.split.on && a.split.detached && a.split.side == modeLive) {
			pb := iconButton(c.Key("brand-live-popout"), iconExternalWindow, 16, pal.accent, "弹出副窗").
				Shrink(0).Tooltip(tl("弹出到副屏独立窗口（主窗口可全屏刷抖音 / B站）"))
			if pb.Clicked() {
				a.openSplitWindow(modeLive)
			}
		}

		if a.split.on && a.split.detached {
			a.brandSplitWindowBadge(c)
		}
		a.backgroundBookBadge(c)
	})
}

func (a *app) brandQuickModes(c *ui.Context, button ui.Element, sibs []appMode) {
	now := c.Now()
	if button.Hovered() {
		a.brandQuickOpen = true
	}
	if !a.brandQuickOpen {
		return
	}
	w, h := c.Size()
	const gap, padding, maxCell = 6, 8, 112
	const inset = 2 * (padding + 1) // panel padding and border
	available := max(1, w-a.brandMenuLeft()-inset-10)
	cols := min(len(sibs), 4, max(1, int((available+gap)/(maxCell+gap))))
	cell := min(float32(maxCell), (available+gap)/float32(cols)-gap)
	ui.Overlay(c, func() {
		panel := ui.Scroll(c.Key("brand-quick")).AttachTo(button, ui.AnchorBottomLeft, ui.AnchorTopLeft)
		if _, _, over := panel.PointerPosition(); over || button.Hovered() {
			a.brandQuickCloseAt = time.Time{}
		} else {
			if a.brandQuickCloseAt.IsZero() {
				a.brandQuickCloseAt = now.Add(brandHoverLinger)
			}
			if !now.Before(a.brandQuickCloseAt) {
				a.brandQuickOpen = false
				return
			}
			c.After(a.brandQuickCloseAt.Sub(now))
		}
		panel.Margin(8, 0, 0, 0).Width(float32(cols)*(cell+gap)+inset-gap).MaxHeight(max(48, h-68)).Padding(padding).Radius(14).
			Background(pal.popover.Alpha(1)).Border(1, pal.popoverBd).Shadow(0, 10, 26, -6, pal.cardShadow)
		panel.Children(func() {
			ui.Row(c).Wrap().Gap(gap).Children(func() {
				for _, sib := range sibs {
					sb := ui.ButtonBase(c.Key("brand-sib:"+sib.String())).Row().Width(cell).Height(32).Padding(0, 8).Gap(5).Radius(8).
						AlignItems(ui.Center).FocusRing(false).Label(tl("切换到 "+a.modeTitle(sib))).Border(1, pal.hairline)
					sb.Background(onOff(sb.Hovered(), pal.press, pal.hover))
					sb.Children(func() {
						ui.Image(c, a.modeLogo(sib)).Size(16, 16)
						ui.Text(c, tl(a.modeAboutOf(sib).short)).FontSize(12.5).FontWeight(boldWeight(600)).
							TextColor(onOff(sb.Hovered(), pal.strong, pal.text)).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
					})

					if sb.Clicked() {
						a.brandQuickOpen = false
						a.switchMode(sib)
					}
				}
			})
		})
	})
}

func (a *app) brandSplitWindowBadge(c *ui.Context) {
	side := a.split.side
	badge := ui.ButtonBase(c.Key("brand-split-win")).Row().Height(30).Padding(0, 8, 0, 6).Gap(5).Radius(8).
		AlignItems(ui.Center).FocusRing(false).Label(tl("副屏窗口")).
		Tooltip(tl("副屏独立窗口运行中 · 点击管理（聚焦 / 收回分屏 / 关闭副窗）")).
		Border(1, pal.accent.Alpha(0.45))
	badge.Background(pal.accent.Alpha(onOff(badge.Hovered() || a.split.badgeMenu, float32(0.2), 0.12)))
	badge.Children(func() {
		if side != modeNone {
			ui.Image(c, a.modeLogo(side)).Size(15, 15)
		} else {
			ui.Icon(c, iconExternalWindow).Size(13, 13).TextColor(pal.accent)
		}
		ui.Text(c, tl("副窗")).FontSize(12).FontWeight(boldWeight(700)).TextColor(pal.accent).SingleLine()
	})
	if badge.Clicked() {
		a.focusSplitWindow()
		a.split.badgeMenu = !a.split.badgeMenu
	}
	ui.PopoverBase(c.Key("brand-split-win-menu"), badge, &a.split.badgeMenu, func(panel ui.Element) {
		panel.AttachTo(badge, ui.AnchorBottomLeft, ui.AnchorTopLeft).Margin(6, 0, 0, 0).Padding(5).Gap(2).Width(176).Radius(11).
			Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 12, 28, -6, pal.cardShadow).
			Role(ui.RoleMenu).FocusGroup(ui.Vertical).Label(tl("副屏窗口"))
		item := func(key string, icon *ui.SVG, text string) bool {
			b := ui.ButtonBase(c.Key(key)).Role(ui.RoleMenuItem).Row().Height(32).PaddingX(9).Gap(8).Radius(7).
				AlignItems(ui.Center).FocusRing(false).Label(tl(text))
			if b.Hovered() || b.FocusVisible() {
				b.Background(pal.popoverHover)
			}
			b.Children(func() {
				ui.Icon(c, icon).Size(14, 14).TextColor(pal.text)
				ui.Text(c, tl(text)).FontSize(12.5).FontWeight(boldWeight(600)).TextColor(pal.text).SingleLine()
			})
			return b.Clicked()
		}
		if item("badge-split-focus", iconExternalWindow, "聚焦副屏窗口") {
			a.split.badgeMenu = false
			a.focusSplitWindow()
		}
		if side != modeNone && item("badge-split-swap", iconSwap, "与主屏互换") {
			a.split.badgeMenu = false
			a.splitSwap()
		}
		if item("badge-split-dock", iconPipBack, "收回分屏") {
			a.split.badgeMenu = false
			a.dockSplitWindow()
		}
		if item("badge-split-close", iconClose, "关闭副窗") {
			a.split.badgeMenu = false
			a.splitClose()
		}
	})
}

type modeAboutInfo struct {
	short, sub string
}

// builtinModeAbout is what the brand menu says under each built-in mode's name,
// and the short name the edge dock gives it.
var builtinModeAbout = [int(modePlugin)]modeAboutInfo{
	modeDouyin:   {"抖音", "刷抖音 · 直播 · 精选"},
	modeHongguo:  {"红果", "免费短剧 · 漫剧 · 榜单"},
	modeTikTok:   {"TikTok", "For You · 字幕翻译 · 直播"},
	modeBili:     {"B站", "B站首页 · 热门 · 弹幕"},
	modeYouTube:  {"YouTube", "YouTube · 双语字幕 · 订阅"},
	modeRenren:   {"人人", "人人视频 · 美剧韩剧 · 弹幕"},
	modeTVBox:    {"MyTV", "TVBox 订阅 · T4 / CMS · 直播"},
	modeFanqie:   {"番茄", "番茄小说 · 书架 · 阅读"},
	modeLive:     {"聚合直播", "聚合直播 · 虎牙 · 斗鱼 · B站 · 抖音 · PandaLive · Twitch · Kick · SOOP"},
	modeXimalaya: {"喜马拉雅", "喜马拉雅 · 有声书 · 播客 · 榜单"},
}

func modeAboutOf(m appMode) modeAboutInfo {
	if m.isPlugin() {
		if pm, ok := knownPluginManifest(m.pluginID()); ok {
			return modeAboutInfo{short: pluginDisplayLabel(pm), sub: pluginSubtitle(pm)}
		}
		return modeAboutInfo{short: "懂片帝", sub: "懂片帝 · AI 找片 · 影视 · 短剧"}
	}
	if int(m) >= 0 && int(m) < len(builtinModeAbout) {
		return builtinModeAbout[m]
	}
	return builtinModeAbout[modeDouyin]
}

func (a *app) modeAboutOf(m appMode) modeAboutInfo {
	if m.isPlugin() {
		if pm, ok := a.lookupPluginManifest(a.resolvePluginID(m)); ok {
			return modeAboutInfo{short: pluginDisplayLabel(pm), sub: pluginSubtitle(pm)}
		}
	}
	return modeAboutOf(m)
}

func modeGroupKeyName(idx int) string {
	if idx < 0 || idx >= 9 {
		return ""
	}
	return onOff(runtime.GOOS == "darwin", "⌘", "Ctrl+") + strconv.Itoa(idx+1)
}

// keyNote is a shortcut's name in brackets, for a tooltip's end; from the
// tenth group on there is none.
func keyNote(key string) string {
	if key == "" {
		return ""
	}
	return "（" + key + "）"
}

func (l modeLayout) modeKeyName(m appMode) string {
	for i, g := range l.groups() {
		if slices.Contains(g.modes, m) {
			return modeGroupKeyName(i)
		}
	}
	return ""
}

func (a *app) modeKeyName(m appMode) string {
	a.ensurePluginRegistry()
	for i, g := range a.modes.groups() {
		if slices.Contains(g.modes, m) {
			if i < len(modeGroupActionIDs) {
				if combos := a.bound(modeGroupActionIDs[i]).combos; !slices.Equal(combos, keyActions[modeGroupActionIDs[i]].keys) {
					if len(combos) == 0 {
						return ""
					}
					return combos[0].label()
				}
			}
			return modeGroupKeyName(i)
		}
	}
	return ""
}

func modeKeyName(m appMode) string {
	return (modeLayout{}).modeKeyName(m)
}

// modeLogoWithBadge renders primary's logo with a small circular sibling badge
// tucked into its bottom-right corner so dual-source entries are recognizable.
func (a *app) modeLogoWithBadge(c *ui.Context, primary, sibling appMode, size, badgeSize float32) {
	ui.Box(c).Size(size, size).Shrink(0).Children(func() {
		ui.Image(c, a.modeLogo(primary)).Size(size, size)
		ui.Box(c).Absolute().Right(-2).Bottom(-2).Size(badgeSize+2, badgeSize+2).Radius((badgeSize + 2) / 2).
			Background(pal.popover).Center().Children(func() {
			ui.Image(c, a.modeLogo(sibling)).Size(badgeSize, badgeSize)
		})
	})
}

const brandMenuTop = 50

// brandMenu renders the floating glass mode-switcher popover and an outside
// click-catcher backdrop while a.brandMenuOpen is true.
func (a *app) brandMenu(c *ui.Context, x float32) {
	var groups []modeGroup
	if a.brandMenuOpen {
		groups = a.visibleModeGroups()
	}
	if !a.brandMenuOpen || len(groups) == 1 && len(groups[0].modes) == 1 {
		a.brandMenuOpen = false
		a.brandFolder = nil
		return
	}
	ui.Box(c.Key("brand-menu-backdrop")).Absolute().Top(0).Left(0).Right(0).Bottom(0).ZIndex(70).
		HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind == ui.InputPointerDown {
				a.brandMenuOpen = false
				return true
			}
			return false
		})

	// Reserve the bottom actions while the group list scrolls on small screens.
	w, h := a.roomSize(c)
	width := min(onOff(uiEnglish.Load(), float32(484), float32(432)), max(0, w-x-8))
	cols := max(1, min(3, int((width-onOff(uiEnglish.Load(), float32(142), float32(94)))/108)))
	ui.Column(c.Key("brand-menu")).Absolute().Top(brandMenuTop).Left(x).Width(width).Padding(8).Gap(5).Radius(14).
		Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 14, 34, -6, pal.cardShadow).ZIndex(75).Children(func() {
		if f := a.brandFolder; f != nil {
			for _, group := range groups {
				if group.key == f.key {
					a.renderPlatformFolder(c, group, f, width, h)
					return
				}
			}
			a.brandFolder = nil
		}
		ui.Row(c.Key("mode-tools")).Height(32).PaddingX(6).Gap(4).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl("切换平台")).FontSize(14).FontWeight(boldWeight(700)).TextColor(pal.strong).Grow(1).Shrink(1).SingleLine()
			tool := func(key string, icon *ui.SVG, label string, page settingsPage) {
				b := ui.ButtonBase(c.Key(key)).Row().Height(28).PaddingX(7).Gap(5).Radius(7).
					AlignItems(ui.Center).Label(tl(label)).Tooltip(tl(label))
				if b.Hovered() {
					b.Background(pal.hover)
				}
				b.Children(func() {
					ui.Icon(c, icon).Size(14, 14).TextColor(pal.muted)
					if width >= onOff(uiEnglish.Load(), float32(410), float32(310)) {
						ui.Text(c, tl(label)).FontSize(12).FontWeight(500).TextColor(pal.text).SingleLine()
					}
				})
				if b.Clicked() {
					a.brandMenuOpen = false
					a.openSettings(page)
				}
			}
			if runtime.GOOS == "windows" {
				tool("remote-settings", iconGlobe, "远程服务器", settingsNetwork)
			}
			tool("plugins", iconSettingsPlugins, "插件市场", settingsPlugins)
		})
		ui.Box(c).Height(1).MarginX(6).Background(pal.hairline)
		reserved := float32(242)
		if a.split.on {
			reserved += 39
		}
		ui.Scroll(c.Key("mode-list")).MaxHeight(max(48, h-reserved)).FillWidth().Gap(2).Children(func() {
			for idx, g := range groups {
				a.brandMenuGroupRow(c, g, idx, cols)
			}
		})
		ui.Box(c).Height(1).MarginX(6).Background(pal.hairline)
		a.brandActions(c, false)
	})
}

func (a *app) brandActions(c *ui.Context, compact bool) {
	action := func(key string, icon *ui.SVG, title, sub, keys string) bool {
		if compact {
			button := iconButton(c.Key(key), icon, 16, pal.muted, title)
			if width, _ := a.roomSize(c); width < 1100 {
				button.Size(32, 32)
			}
			return button.Shrink(0).Tooltip(tl(title)).Clicked()
		}
		button := ui.ButtonBase(c.Key(key)).Row().Height(33).PaddingX(10).Gap(10).Radius(8).
			AlignItems(ui.Center).Label(tl(title)).Tooltip(tl(sub))
		if button.Hovered() {
			button.Background(pal.hover)
		}
		button.Children(func() {
			ui.Icon(c, icon).Size(16, 16).TextColor(pal.muted)
			ui.Text(c, tl(title)).Grow(1).Shrink(1).FontSize(13).FontWeight(500).TextColor(pal.text).SingleLine()
			if keys != "" {
				ui.Text(c, tl(keys)).FontSize(11).TextColor(pal.muted).SingleLine()
			}
		})
		if button.Clicked() {
			a.brandMenuOpen = false
			return true
		}
		return false
	}
	_, playing := a.playback(a.mode)
	splitKey, pinKey, closeKey := a.splitKeyName(), "", ""
	if sideable(a.mode) && playing {
		pinKey = splitKey
	} else {
		closeKey = splitKey
	}
	if !a.split.on {
		sub := "副栏接着播上次的长视频，主栏照常用"
		if playing {
			sub = "这里在播的挪到副栏，主栏回到上一个模式"
		}
		if action("split-open", iconLayers, "分屏", sub, splitKey) {
			a.splitOpen()
		}
		winSub := "在独立副窗看直播、长视频或小说，主屏保持 100% 宽度"
		if sideable(a.mode) {
			winSub = "把当前频道弹出到副屏独立窗口，主屏切换看其他内容"
		}
		if action("split-window-open", iconExternalWindow, "副屏独立窗口", winSub, "") {
			a.openSplitWindow(onOff(sideable(a.mode), a.mode, modeNone))
		}
	} else if !a.split.detached {
		if action("split-close", iconClose, "退出分屏", "副栏停止播放，只留主栏", closeKey) {
			a.splitClose()
		}
		if action("split-window-detach", iconExternalWindow, "弹出独立窗口", "把副栏弹出到独立副窗，主屏恢复 100% 宽度", "") {
			a.detachSplitWindow()
		}
		if sideable(a.mode) && action("split-pin", iconPin, "固定到分屏", "把这里在播的挪到副栏", pinKey) {
			a.splitPin()
		}
	} else {
		if action("split-close", iconClose, "关闭副窗", "关闭副屏独立窗口并停止副屏播放", closeKey) {
			a.splitClose()
		}
		if sideable(a.mode) && action("split-window-send", iconExternalWindow, "发送到副屏窗口", "把当前频道移入副屏独立窗口，主屏回到上一频道", pinKey) {
			a.openSplitWindow(a.mode)
		}
		if action("split-window-dock", iconPipBack, "收回分屏", "把副屏独立窗口收回主窗口并排显示", "") {
			a.dockSplitWindow()
		}
	}
	if action("quit", iconLogout, "退出海雀", "关闭窗口并退出程序", "") {
		if compact {
			a.quitConfirmOpen = true
		} else {
			a.quit()
		}
	}
}

func (a *app) quitConfirmDialog(c *ui.Context) {
	width, _ := c.Size()
	ui.DialogBase(c.Key("quit-confirm"), &a.quitConfirmOpen, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.5))
		panel.Width(min(360, width-32)).Radius(16).Padding(20).Gap(12).Background(pal.popover).Label(tl("确定退出海雀？"))
		ui.Text(c, tl("确定退出海雀？")).FontSize(17).FontWeight(boldWeight(700)).TextColor(pal.strong)
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c.Key("cancel"), tl("取消")).Clicked() {
				a.quitConfirmOpen = false
			}
			if ui.Button(c.Key("confirm"), tl("退出")).Clicked() && a.quitConfirmOpen {
				a.quitConfirmOpen = false
				a.quit()
			}
		})
	})
}

// Keep platform targets in layout order even on hover. The group shortcut
// still cycles its modes; a room filter is not another keyboard destination.
func (a *app) brandMenuGroupRow(c *ui.Context, g modeGroup, groupIdx, cols int) {
	if g.inGrid() {
		a.brandMenuPluginGrid(c, g, modeGroupKeyName(groupIdx))
		return
	}
	showPanda := runtime.GOOS == "windows" && slices.Contains(g.modes, modeLive)
	count := len(g.modes)
	if showPanda {
		count++
	}
	pandaSelected := showPanda && a.mode == modeLive && a.ml != nil && a.ml.discoverOpen && a.ml.platformFilter == livepkg.PlatformPandaLive
	ui.Row(c.Key("mode-group:"+g.key)).Gap(6).Padding(2, 4).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Width(onOff(uiEnglish.Load(), float32(116), float32(68))).Shrink(0).Gap(2).PaddingX(4).Children(func() {
			name := a.modeGroupName(g)
			if count == 1 && len(modeGroupDefs[modeGroupOf(g.modes[0])].modes) > 1 {
				name = a.modeAboutOf(g.modes[0]).short
			}
			ui.Text(c, tl(name)).FontSize(12).FontWeight(boldWeight(600)).TextColor(pal.muted).SingleLine()
			if key := modeGroupKeyName(groupIdx); key != "" {
				ui.Text(c, tl(key)).FontSize(11).TextColor(pal.muted).SingleLine()
			}
		})
		ui.Row(c.Key("mode-strip:" + g.key)).Grow(1).Shrink(1).MinWidth(0).Gap(4).Children(func() {
			quick := g.modes
			if count > cols {
				quick = shortlistModes(g.modes, a.groupPrimary(g), max(1, cols-1))
			}
			for _, m := range quick {
				panda := m == modeLive && pandaSelected && count > cols
				a.brandMenuTile(c, m, panda, a.mode == m && (!pandaSelected || panda), count == 1 && cols >= 3)
			}
			if count > cols {
				a.platformMore(c, g, 40, count-len(quick))
			} else if showPanda {
				a.brandMenuTile(c, modeLive, true, pandaSelected, false)
			}
		})
	})
}

func (a *app) brandMenuTile(c *ui.Context, m appMode, panda, active, solo bool) {
	title, info, logo := a.modeTitle(m), a.modeAboutOf(m), a.modeLogo(m)
	key, name := "mode:"+m.String(), info.short
	var remote remoteTarget
	switch {
	case panda:
		key, title, name, remote = "remote-PandaLive", "PandaLive", "PandaLive", remotePanda
		logo = livePlatformLogo(livepkg.PlatformPandaLive)
		info.sub = "打开 PandaLive 直播"
	case m == modeLive || solo:
		name = title
	}
	if m == modeYouTube {
		remote = remoteYouTube
	}
	if m == modeTikTok {
		remote = remoteTikTok
	}
	if m.isPlugin() && m.pluginID() == plugin.HanimeID {
		remote = remoteHanime
	}
	side := a.split.on && m == a.split.side && !panda
	tip := title + " · " + tl(info.sub)
	if side {
		tip = title + " · " + tl(onOff(a.split.detached, "在副屏窗口播放", "在副栏播放"))
	}
	viaServer := remote != "" && a.remoteEnabled(remote)
	if viaServer {
		tip += " · " + tl("远程服务器")
	}
	b := ui.ButtonBase(c.Key(key)).Row().Width(0).Grow(1).MinWidth(0).Height(40).PaddingX(6).Gap(5).Radius(9).
		AlignItems(ui.Center).Label(tl("切换到 " + title)).Tooltip(tl(tip))
	if !panda {
		b.Drag(modeDrag{mode: m})
	}
	switch {
	case active:
		b.Background(pal.accent.Alpha(0.12)).Border(1, pal.accent.Alpha(0.34))
	case b.Hovered():
		b.Background(pal.press)
	default:
		b.Background(pal.hover)
	}
	b.Children(func() {
		ui.Image(c, logo).Size(20, 20).Shrink(0)
		ui.Text(c, tl(name)).FontSize(12.5).FontWeight(boldWeight(onOff(active, 700, 550))).
			TextColor(onOff(active, pal.strong, pal.text)).Shrink(1).MinWidth(0).SingleLine()
		if solo && !side {
			ui.Text(c, tl(info.sub)).FontSize(11).TextColor(pal.muted).Shrink(2).MinWidth(0).SingleLine()
		}
		if viaServer {
			ui.Icon(c, iconGlobe).Size(11, 11).TextColor(pal.muted).Shrink(0)
		}
		if active || side {
			if active {
				ui.Icon(c, iconCheck).Size(12, 12).TextColor(pal.accent).Shrink(0)
			} else {
				ui.Text(c, tl("副")).FontSize(11).TextColor(pal.muted).SingleLine()
			}
		}
	})
	if b.Clicked() {
		if panda && !active {
			a.openPlatform(remotePanda)
		} else {
			a.switchMode(m)
		}
	}
	if b.Dragging() {
		a.brandMenuOpen = false
	}
}

// pluginGridColumns is how many plugins a row of the brand menu's 插件 holds.
const pluginGridColumns = 4

// brandMenuPluginGrid is 插件 in the brand menu, or a group of the user's own.
// Keep the shortcuts one row high. The searchable folder holds the full grid.
func (a *app) brandMenuPluginGrid(c *ui.Context, g modeGroup, keyText string) {
	groupActive := slices.Contains(g.modes, a.mode)
	ui.Column(c.Key("mode-group:"+g.key)).Padding(6, 6, 6, 6).Gap(4).Radius(10).
		Background(onOff(groupActive, pal.press, ui.RGBA(0, 0, 0, 0))).Children(func() {
		ui.Row(c).Height(20).Padding(0, 4, 0, 4).Gap(4).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl(g.name)).FontSize(11.5).FontWeight(boldWeight(600)).TextColor(pal.muted).SingleLine()
			ui.Box(c).Grow(1)
			if keyText != "" {
				ui.Text(c, tl(keyText)).FontSize(11).TextColor(pal.faint).SingleLine()
			}
			ui.Box(c).Size(14, 14)
		})
		row := g.modes
		if len(row) > pluginGridColumns {
			row = shortlistModes(row, a.groupPrimary(g), pluginGridColumns-1)
		}
		ui.Row(c).Gap(4).Children(func() {
			for _, m := range row {
				a.brandMenuPluginTile(c, m)
			}
			if len(row) < len(g.modes) {
				a.platformMore(c, g, 62, len(g.modes)-len(row))
			} else {
				for range pluginGridColumns - len(row) {
					ui.Box(c).Grow(1).Shrink(1).MinWidth(0)
				}
			}
		})
	})
}

func (a *app) brandMenuPluginTile(c *ui.Context, m appMode) {
	active := a.mode == m
	name := a.modeAboutOf(m).short
	title := a.modeTitle(m)
	b := ui.ButtonBase(c.Key("mode:"+m.String())).Column().Grow(1).Shrink(1).MinWidth(0).Height(62).
		Padding(8, 4, 6, 4).Gap(5).Radius(9).AlignItems(ui.Center).FocusRing(false).
		Label(tl("切换到 " + title)).Tooltip(tl(title)).Drag(modeDrag{mode: m})
	switch {
	case b.Hovered() || b.FocusVisible():
		b.Background(pal.hover).Border(1, pal.hairline)
	case active:
		b.Background(pal.raised).Border(1, pal.accent)
	case a.split.on && m == a.split.side: // playing in the side pane
		b.Border(1, pal.accent.Alpha(0.5))
	}
	b.Children(func() {
		ui.Image(c, a.modeLogo(m)).Size(28, 28)
		ui.Text(c, tl(name)).FontSize(11.5).FontWeight(boldWeight(onOff(active, 700, 500))).
			TextColor(onOff(active, pal.strong, pal.text)).SingleLine().MaxWidth(60)
	})
	if b.Clicked() {
		a.switchMode(m)
	}
	if b.Dragging() { // the menu and its backdrop go, for the drop targets under them
		a.brandMenuOpen = false
	}
}

// modeDock slides out after dockDwell at the window's left edge and
// retracts after dockLinger away from it.
type modeDock struct {
	edgeAt      time.Time // when the pointer came to the edge; zero away from it
	awayAt      time.Time // when the pointer left the dock out; zero near it
	open        bool
	hoverOn     bool      // whether a multi-mode group's sibling flyout pill is showing
	hoverGroup  string    // the key of the group in the flyout
	hoverY      float32   // vertical center of the hovered multi-mode tile
	flyoutRect  ui.Rect   // last laid-out bounds of the flyout pill
	hoverAwayAt time.Time // grace period before hiding flyout after pointer leaves corridor
}

const (
	dockEdge         = 6   // how near the left edge the pointer brings the dock out
	dockReach        = 96  // how near it the pointer keeps the dock out: its width and a margin
	dockFlyoutReach  = 360 // widened reach while a sibling flyout pill is open
	dockDwell        = 150 * time.Millisecond
	dockLinger       = 400 * time.Millisecond
	dockFlyoutLinger = 180 * time.Millisecond
)

var dockMotion = ui.ElementTransition{
	Duration: 160 * time.Millisecond,
	Ease:     smoothstep,
	Enter:    &ui.Motion{X: -12},
	Exit:     &ui.Motion{X: -12},
}

// edgeDock brings the dock out, or puts it away, by where the pointer is
// in the window (px, py, over), and draws it while it is out. offered is true
// when leftEdge grants the window's left edge to the cross-mode switcher.
func (a *app) edgeDock(c *ui.Context, px, py float32, over, offered bool) {
	d := &a.edge
	if !offered || a.dockOff {
		*d = modeDock{}
		return
	}
	now := c.Now()
	wait := func(since *time.Time, dur time.Duration) bool {
		if since.IsZero() {
			*since = now
		}
		left := dur - now.Sub(*since)
		if left > 0 {
			c.After(left)
		}
		return left > 0
	}
	reach := float32(dockReach)
	if d.hoverOn {
		reach = max(float32(dockFlyoutReach), d.flyoutRect.X+d.flyoutRect.W+24)
	}
	switch {
	case !d.open && over && px <= dockEdge:
		if !wait(&d.edgeAt, dockDwell) {
			*d = modeDock{open: true}
		}
	case !d.open:
		d.edgeAt = time.Time{}
	case over && px <= reach:
		d.awayAt = time.Time{}
	case !wait(&d.awayAt, dockLinger):
		*d = modeDock{}
	}
	dockWidth, h := c.Size()
	groups := a.visibleModeGroups()
	var hoveredAny, hoveredMulti bool
	var hoveredGroup string
	var hoveredY float32
	ui.Column(c.Key("mode-dock-rail")).Absolute().Top(0).Bottom(0).Left(8).Justify(ui.Center).ZIndex(65).
		HitTest(func(float32, float32, ui.Rect) bool { return false }).Children(func() {
		if !d.open {
			return
		}
		ui.Scroll(c.Key("mode-dock")).MaxHeight(h-16).Padding(6).Gap(4).Radius(14).
			Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 10, 28, -8, pal.cardShadow).
			Transition(dockMotion).Label(tl("切换模式")).Children(func() {
			for idx, g := range groups {
				if y, ok := a.dockItem(c, g, idx); ok {
					hoveredAny = true
					if len(g.modes) > 1 {
						hoveredMulti = true
						hoveredGroup = g.key
						hoveredY = y
					}
				}
			}
		})
	})
	if !d.open {
		return
	}

	switch {
	case hoveredMulti:
		d.hoverOn = true
		d.hoverGroup = hoveredGroup
		d.hoverAwayAt = time.Time{}
		if hoveredY > 0 {
			d.hoverY = hoveredY
		} else if py > 0 {
			d.hoverY = py
		}
	case hoveredAny:
		d.hoverOn = false
		d.flyoutRect = ui.Rect{}
		d.hoverAwayAt = time.Time{}
	case d.hoverOn:
		dy := py - d.hoverY
		if dy < 0 {
			dy = -dy
		}
		inFlyout := over && ((d.flyoutRect.W > 0 && nearby(d.flyoutRect, px, py, 14)) || (px <= max(350, d.flyoutRect.X+d.flyoutRect.W+14) && d.hoverY > 0 && dy <= 36))
		if inFlyout {
			d.hoverAwayAt = time.Time{}
		} else if !wait(&d.hoverAwayAt, dockFlyoutLinger) {
			d.hoverOn = false
			d.flyoutRect = ui.Rect{}
			d.hoverAwayAt = time.Time{}
		}
	}
	if !d.hoverOn {
		return
	}

	var flyGroup modeGroup
	for _, g := range groups {
		if g.key == d.hoverGroup && len(g.modes) > 1 {
			flyGroup = g
			break
		}
	}
	if len(flyGroup.modes) < 2 {
		d.hoverOn = false
		d.flyoutRect = ui.Rect{}
		return
	}

	top := d.hoverY - 22
	if maxTop := max(float32(8), h-52); top > maxTop {
		top = maxTop
	}
	if top < 8 {
		top = 8
	}
	flyout := ui.Row(c.Key("mode-dock-flyout")).Absolute().Left(76).Top(top).ZIndex(66).
		Padding(5).Gap(4).Radius(12).AlignItems(ui.Center).
		Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 10, 28, -8, pal.cardShadow)
	if r := flyout.Bounds(); r.W > 0 {
		d.flyoutRect = r
	}
	flyout.Children(func() {
		limit := max(1, min(3, int((dockWidth-165)/119)))
		for _, m := range shortlistModes(flyGroup.modes, a.groupPrimary(flyGroup), limit) {
			active := m == a.mode
			info := a.modeAboutOf(m)
			name := info.short
			about := info.sub
			if a.split.on && m == a.split.side {
				name, about = name+"·副", "在副栏播放 · 点这里换到主栏"
			}
			tb := ui.ButtonBase(c.Key("dock-tab:"+m.String())).Row().Height(34).Padding(0, 10).Gap(6).Radius(8).
				AlignItems(ui.Center).FocusRing(false).Label(tl("切换到 " + a.modeTitle(m))).
				Tooltip(tl(a.modeTitle(m) + " · " + about + keyNote(a.modeKeyName(m)))).
				Drag(modeDrag{mode: m})
			switch {
			case tb.Hovered():
				tb.Background(pal.hover)
			case active:
				tb.Background(pal.press)
			}
			tb.Children(func() {
				ui.Image(c, a.modeLogo(m)).Size(20, 20)
				ui.Text(c, tl(name)).FontSize(12.5).FontWeight(boldWeight(onOff(active, 600, 500))).
					TextColor(onOff(active, pal.strong, pal.text)).SingleLine()
			})
			if tb.Clicked() {
				a.edge = modeDock{}
				a.switchMode(m)
			}
			if tb.Dragging() {
				a.edge = modeDock{}
			}
		}
		if len(flyGroup.modes) > limit {
			a.platformMore(c, flyGroup, 34, len(flyGroup.modes)-limit)
		}
	})
}

// dockItem is g in the edge dock: its primary logo (with a corner sibling badge
// for multi-mode groups) and short name, returning its vertical center and
// whether the pointer is over it.
func (a *app) dockItem(c *ui.Context, g modeGroup, groupIdx int) (centerY float32, hovered bool) {
	primary := a.groupPrimary(g)
	active := slices.Contains(g.modes, a.mode)
	multi := len(g.modes) > 1
	pInfo := a.modeAboutOf(primary)
	name := pInfo.short
	if multi {
		name = g.short
	}
	about := pInfo.sub
	if a.split.on && primary == a.split.side {
		name, about = pInfo.short+"·副", "在副栏播放 · 点这里换到主栏"
	} else if a.split.on && slices.Contains(g.modes, a.split.side) {
		name = g.short + "·副"
	}
	b := ui.ButtonBase(c.Key("dock:" + primary.String())).Column().Width(60).PaddingY(7).Gap(4).Radius(10).
		AlignItems(ui.Center).Label(tl("切换到 " + a.modeTitle(primary))).Tooltip(tl(a.modeTitle(primary) + " · " + about + keyNote(modeGroupKeyName(groupIdx)))).
		Drag(modeDrag{mode: primary})
	_, _, tileOver := b.PointerPosition()
	hovered = b.Hovered() || tileOver
	if r := b.Bounds(); r.H > 0 {
		centerY = r.Y + r.H/2
	}
	switch {
	case hovered || (multi && a.edge.hoverOn && a.edge.hoverGroup == g.key):
		b.Background(pal.hover)
	case active:
		b.Background(pal.press)
	}
	b.Children(func() {
		if multi {
			sib := g.modes[0]
			if sib == primary {
				sib = g.modes[1]
			}
			a.modeLogoWithBadge(c, primary, sib, 26, 13)
		} else {
			ui.Image(c, a.modeLogo(primary)).Size(26, 26)
		}
		ui.Text(c, tl(name)).FontSize(11).FontWeight(boldWeight(onOff(active, 600, 400))).TextColor(onOff(active, pal.strong, pal.text)).SingleLine().MaxWidth(58)
	})
	if b.Clicked() {
		a.edge = modeDock{}
		a.switchMode(primary)
	}
	if b.Dragging() {
		a.edge = modeDock{}
	}
	return centerY, hovered
}

// edgeDockRow is 设置 → 外观与窗口's switch for the mode dock at the window's
// left edge (#197, #1465).
func (a *app) edgeDockRow(s *settingsUI) {
	s.row("左边缘弹出平台菜单", "鼠标停在窗口最左边时，弹出抖音、红果、长视频等平台图标。关闭后不再弹出，仍可用左上角的平台菜单或快捷键切换", func() {
		on := !a.dockOff
		if ui.Switch(s.c.Key("edgeDock"), &on).Label(tl("左边缘弹出平台菜单开关")).Changed() {
			a.dockOff = !on
		}
	})
}
