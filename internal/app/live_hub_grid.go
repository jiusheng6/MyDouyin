package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
	"douyin/internal/hub"
	livepkg "douyin/internal/live"
	"douyin/internal/live/livehub"
	"douyin/internal/live/pandalive"
	"douyin/internal/media"
	"douyin/internal/yt"
)

var (
	iconLive1x1    = strokeIcon(`<rect x="3" y="5" width="18" height="14" rx="2"/>`)
	iconLive1x2    = strokeIcon(`<rect x="3" y="5" width="8" height="14" rx="1.6"/><rect x="13" y="5" width="8" height="14" rx="1.6"/>`)
	iconLive2x1    = strokeIcon(`<rect x="3" y="4" width="18" height="6.5" rx="1.5"/><rect x="3" y="13.5" width="18" height="6.5" rx="1.5"/>`)
	iconLive1Plus2 = strokeIcon(`<rect x="3" y="4" width="9.5" height="16" rx="1.6"/><rect x="14.5" y="4" width="6.5" height="6.8" rx="1.4"/><rect x="14.5" y="13.2" width="6.5" height="6.8" rx="1.4"/>`)
	iconLive2x2    = strokeIcon(`<rect x="3" y="4" width="8" height="7" rx="1.4"/><rect x="13" y="4" width="8" height="7" rx="1.4"/><rect x="3" y="13" width="8" height="7" rx="1.4"/><rect x="13" y="13" width="8" height="7" rx="1.4"/>`)
	iconLive2x3    = strokeIcon(`<path d="M3 5.5h18v13H3zM9 5.5v13M15 5.5v13M3 12h18"/>`)
	iconLive3x3    = strokeIcon(`<path d="M3.5 3.5h17v17h-17zM9.2 3.5v17M14.8 3.5v17M3.5 9.2h17M3.5 14.8h17"/>`)
	iconSidebar    = strokeIcon(`<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M9 4v16"/>`)
)

func liveLayoutIcon(ly liveGridLayout) *ui.SVG {
	switch ly {
	case liveLayout1x2:
		return iconLive1x2
	case liveLayout2x1:
		return iconLive2x1
	case liveLayout1Plus2:
		return iconLive1Plus2
	case liveLayout2x2:
		return iconLive2x2
	case liveLayout2x3:
		return iconLive2x3
	case liveLayout3x3:
		return iconLive3x3
	default:
		return iconLive1x1
	}
}

func newLiveCell(idx int) *liveCell {
	return &liveCell{idx: idx, volume: 1, muted: idx > 0, videoFit: "contain", danmakuOn: true}
}

// Match a room push to the local row already shown for a send receipt.
type liveChatReceipt struct {
	id  string
	seq uint64
}

// A room moves between a grid slot and an OS window with its callbacks intact.
type liveCell struct {
	pandaKeyBox          ui.Handle
	pandaKey, pandaDraft string
	pandaPrompt          bool
	pandaAdmission       *pandalive.Admission
	pandaConfirming      bool
	pandaGrant           *pandalive.ChatGrant
	idx                  int
	owner                *liveWindow

	channelID  string
	platform   livepkg.Platform
	roomID     string
	videoID    string // Specific YouTube broadcast picked from a link or a search result.
	realRoomID string
	title      string
	anchor     string
	category   string
	coverURL   string
	state      livepkg.LiveState

	recording *liveRecording
	plan      livepkg.StreamPlan
	hasPlan   bool
	qualityID string
	lineID    string

	pl               players
	surface          nativeSurface
	rotation         videoRotation
	videoFit         string      // "contain" or "cover"
	zoom             dyZoomState // Ctrl/Cmd+Wheel or a pinch, panned by a drag (#933)
	activeURL        string
	activeProto      string // "FLV" or "HLS"
	fallbackStage    int    // Bili line attempt index, otherwise primary FLV / H.264 / HLS
	forceFlvFallback bool   // sticky H.264 preference for current room after primary HEVC failure

	loading   bool
	loadGen   int
	cancel    context.CancelFunc
	errMsg    string
	healthyAt time.Time

	autoReconnects  int
	lastReconnectAt time.Time

	volume      float64
	muted       bool
	volumeUntil time.Time

	paused            bool
	pausedAt          time.Time
	pauseSuspended    bool
	occludedSince     time.Time
	occludedSuspended bool

	liveChatFeed
	danmakuOn   bool
	scOpen      bool
	scList      ui.ListState
	delaySec    int
	dmDelay     liveDanmakuDelayQueue
	chatDraft   string
	chatBox     ui.Handle
	chatSending bool
	chatCancel  context.CancelFunc // PandaLive sends belong to the current room subscription.
	echoed      []liveChatReceipt

	chatTranslation *liveChatTranslation
	heldBullets     []liveHeldBullet

	menuOpen string     // "", "quality", "line", "volume", "dmset", "sub"
	hud      hgStageHUD // its bar's auto-hide, as the other players' bars
}

type liveStreamCand struct {
	stage int
	proto string
	url   string
}

func (cell *liveCell) hasRoom() bool {
	return cell != nil && livepkg.IsLivePlatform(cell.platform) && strings.TrimSpace(cell.roomID) != ""
}

func (cell *liveCell) supportsDanmaku() bool {
	return cell != nil && livepkg.SupportsDanmaku(cell.platform)
}

func (cell *liveCell) isCover() bool {
	return cell != nil && cell.videoFit == "cover"
}

func (cell *liveCell) displayTitle() string {
	if cell == nil || !cell.hasRoom() {
		return ""
	}
	a := strings.TrimSpace(cell.anchor)
	t := strings.TrimSpace(cell.title)
	switch {
	case a != "" && t != "" && a != t:
		return a + " · " + t
	case a != "":
		return a
	case t != "":
		return t
	default:
		return livePlatformLabel(cell.platform) + " " + cell.roomID
	}
}

func (cell *liveCell) qualityShown() string {
	if cell == nil {
		return "画质"
	}
	for _, q := range cell.plan.Qualities {
		if q.Active && strings.TrimSpace(cell.qualityLabel(q)) != "" {
			return cell.qualityLabel(q)
		}
	}
	if len(cell.plan.Qualities) > 0 && strings.TrimSpace(cell.plan.Qualities[0].Label) != "" {
		return cell.qualityLabel(cell.plan.Qualities[0])
	}
	if cell.platform == livepkg.PlatformPandaLive {
		return tl("自动")
	}
	return "原画"
}

func (cell *liveCell) qualityLabel(q livepkg.Quality) string {
	if cell.platform == livepkg.PlatformPandaLive && q.ID == "auto" {
		return tl("自动")
	}
	return q.Label
}

// Keep PandaLive quality visible in the title bar. In fullscreen or a
// narrow grid tile, the playback bar has more space for the same control.
// The other platforms' goes by liveCellHeadFit and liveCellBarFit.
func (cell *liveCell) showQuality(inBar, full bool, w float32) bool {
	if cell.platform != livepkg.PlatformPandaLive {
		return false
	}
	if cell.state == livepkg.StateOffline || (cell.plan.HlsURL == "" && len(cell.plan.Qualities) == 0) {
		return false
	}
	return inBar == (full || cell.owner == nil && w < 480)
}

func (cell *liveCell) pandaQualityHint() string {
	if cell.platform != livepkg.PlatformPandaLive {
		return ""
	}
	fixed := 0
	for _, q := range cell.plan.Qualities {
		if q.ID != "auto" {
			fixed++
		}
	}
	switch fixed {
	case 0:
		return "未获取到清晰度列表"
	case 1:
		return "仅有一种画质"
	}
	return ""
}

func (cell *liveCell) lineActive(ln livepkg.Line) bool {
	if cell.platform == livepkg.PlatformBili && cell.activeURL != "" && ln.URL != "" {
		return ln.URL == cell.activeURL
	}
	return ln.Active && cell.fallbackStage == 0
}

func (cell *liveCell) lineShown() string {
	if cell == nil {
		return "线路"
	}
	if cell.platform != livepkg.PlatformBili && cell.fallbackStage == 1 {
		return "H.264 备线"
	}
	if cell.platform != livepkg.PlatformBili && cell.fallbackStage == 2 {
		return "HLS 备线"
	}
	for _, ln := range cell.plan.Lines {
		if cell.lineActive(ln) && strings.TrimSpace(ln.Label) != "" {
			return ln.Label
		}
	}
	if len(cell.plan.Lines) > 0 && strings.TrimSpace(cell.plan.Lines[0].Label) != "" {
		return cell.plan.Lines[0].Label
	}
	return "线路"
}

func (cell *liveCell) releaseStreamOnly() {
	if cell == nil {
		return
	}
	if cell.cancel != nil {
		cell.cancel()
		cell.cancel = nil
	}
	cell.loading = false
	cell.loadGen++
	cell.surface.hide()
	cell.surface.player = nil
	cell.pl.close()
	cell.pl = players{}
	cell.healthyAt = time.Time{}
}

// A remote HLS manifest is valid only while its server-side player exists.
// Keep the quality menu for paused rooms, but re-resolve on the next play.
func (cell *liveCell) releaseRemotePlan() {
	if release := cell.plan.Release; release != nil {
		cell.plan.Release = nil
		cell.plan.HlsURL = ""
		cell.activeURL = ""
		cell.hasPlan = false
		release()
	}
}

func (cell *liveCell) stopDanmaku() {
	if cell == nil {
		return
	}
	cell.liveChatFeed.stopDanmaku()
	if cell.chatCancel != nil {
		cell.chatCancel()
		cell.chatCancel = nil
		cell.chatSending = false
	}
}
func (cell *liveCell) suspendForPause() {
	if cell == nil {
		return
	}
	cell.releaseStreamOnly()
	cell.releaseRemotePlan()
	cell.pauseSuspended = true
}

func (cell *liveCell) suspendForOcclusion() {
	if cell == nil {
		return
	}
	cell.releaseStreamOnly()
	cell.releaseRemotePlan()
	cell.occludedSuspended = true
	cell.clearBullets()
}

func (a *app) liveResumeOccludedCell(cell *liveCell) {
	cell.occludedSuspended = false
	cell.occludedSince = time.Time{}
	if !cell.paused {
		a.liveLoadStreamForCell(cell, false)
	}
	if cell.wsCancel == nil {
		a.liveConnectDanmakuForCell(cell)
	}
}

func (l *liveApp) gridCell(i int) *liveCell {
	if l == nil || i < 0 || i >= len(l.cells) {
		return nil
	}
	return l.cells[i]
}

func (l *liveApp) focusCell(cell *liveCell) {
	if cell.owner == nil {
		l.focusedSlot = cell.idx
	}
}

func (cell *liveCell) clearBullets() {
	cell.liveChatFeed.clearBullets()
	cell.heldBullets = nil
}

func (cell *liveCell) clearPandaAccess() {
	cell.pandaConfirming = false
	cell.pandaAdmission = nil
	cell.pandaKey, cell.pandaDraft, cell.pandaPrompt, cell.pandaGrant = "", "", false, nil
	cell.pandaKeyBox = ui.Handle{}
}
func (cell *liveCell) clearRoom() {
	if cell == nil {
		return
	}
	cell.stopChatTranslation()
	cell.stopRecording()
	cell.releaseStreamOnly()
	cell.releaseRemotePlan()
	cell.stopDanmaku()
	cell.clearPandaAccess()
	cell.channelID = ""
	cell.platform = ""
	cell.roomID = ""
	cell.videoID = ""
	cell.realRoomID = ""
	cell.title = ""
	cell.anchor = ""
	cell.category = ""
	cell.coverURL = ""
	cell.state = ""
	cell.plan = livepkg.StreamPlan{}
	cell.hasPlan = false
	cell.qualityID = ""
	cell.lineID = ""
	cell.activeURL = ""
	cell.activeProto = ""
	cell.fallbackStage = 0
	cell.forceFlvFallback = false
	cell.errMsg = ""
	cell.paused = false
	cell.pausedAt = time.Time{}
	cell.pauseSuspended = false
	cell.occludedSince = time.Time{}
	cell.occludedSuspended = false
	cell.clearBullets()
	cell.sc.Reset()
	cell.scOpen = false
	cell.scList = ui.ListState{}
	cell.delaySec = 0
	cell.dmDelay.reset()
	cell.messages = nil
	cell.chatList = ui.ListState{}
	cell.chatDraft = ""
	cell.chatSending = false
	cell.echoed = nil
	cell.menuOpen = ""
	cell.volumeUntil = time.Time{}
	cell.zoom = dyZoomState{}
	cell.rotation = videoRotation{}
}

const liveMaxVolume = media.MaxVolumeGain

func (cell *liveCell) applyVolume(gain float64, muted bool) {
	if cell == nil {
		return
	}
	effGain := gain
	// A detached window's cell keeps its own sound, but not under 全局静音
	// (#981); the hub's cells have it from a.sound already.
	if muted || cell.owner != nil && cell.owner.app.globalMute {
		effGain = 0
	}
	if cell.pl.live != nil {
		// MyLive streams carry no LoudnessMeta; enabling ScalarLeveler on them
		// applies a static -6 dB headroom cut that halves output volume (#386).
		cell.pl.live.SetLoudnessNorm(false)
		// MyGo holds muted videos under Reduce Motion. Silence the audio
		// with gain alone so visible rooms keep playing (#595).
		cell.pl.live.SetVolume(effGain)
		cell.pl.live.SetMuted(false)
	}
	if cp, ok := cell.pl.vp.(hgClockPlayer); ok {
		cp.SetVolume(effGain)
		cp.SetMuted(false)
	}
}

// --- Split Ratios & Audio Routing ---

func clampLivePct(pct float32) float32 {
	if pct <= 0 || math.IsNaN(float64(pct)) {
		return 50
	}
	return max(20, min(80, pct))
}

func (l *liveApp) colRatio() float32 {
	return clampLivePct(l.colPct) / 100
}

func (l *liveApp) rowRatio() float32 {
	return clampLivePct(l.rowPct) / 100
}

func (l *liveApp) setSplitRatios(colRatio, rowRatio float32) {
	l.colPct = clampLivePct(colRatio * 100)
	l.rowPct = clampLivePct(rowRatio * 100)
}

func (l *liveApp) resetSplitRatios() {
	l.colPct = 50
	l.rowPct = 50
}

func (a *app) liveActiveBrowserTab(l *liveApp) *browserTab {
	if !a.browser.on || l == nil {
		return nil
	}
	t := a.browserActiveTab()
	if t != nil && t.kind == browserTabMode && t.mode == modeLive && (t.ml == l || l == a.ml) {
		return t
	}
	return nil
}

func (a *app) liveEffectiveCellMuted(l *liveApp, slotIdx int) bool {
	if l == nil || slotIdx < 0 || slotIdx >= len(l.cells) {
		return true
	}
	_, paneMuted := a.sound(modeLive)
	if paneMuted || l.globalMuted {
		return true
	}
	if t := a.liveActiveBrowserTab(l); t != nil && t.muted {
		return true
	}
	if l.soloSlot >= 0 {
		return l.soloSlot != slotIdx
	}
	return l.cells[slotIdx].muted
}

func (a *app) liveEffectiveCellGain(l *liveApp, slotIdx int) (float64, bool) {
	if l == nil || slotIdx < 0 || slotIdx >= len(l.cells) {
		return 0, true
	}
	if a.liveEffectiveCellMuted(l, slotIdx) {
		return 0, true
	}
	vol := max(0, min(liveMaxVolume, l.cells[slotIdx].volume))
	if t := a.liveActiveBrowserTab(l); t != nil {
		vol *= browserTabVolumeScale(t)
	} else if a.split.on && a.split.side == modeLive && a.split.sideVolumeSet {
		vol *= a.split.sideVolume
	}
	return min(liveMaxVolume, vol), false
}

func (a *app) liveGainForCell(cell *liveCell) (float64, bool) {
	if cell.owner != nil {
		return cell.volume, cell.muted
	}
	return a.liveEffectiveCellGain(a.ml, cell.idx)
}

func (a *app) livePlayStream(cell *liveCell) {
	cell.pl.vp.Play()
	cell.applyVolume(a.liveGainForCell(cell))
	if cell.pl.live != nil {
		cell.pl.live.Play()
	}
}

func (a *app) liveApplyVolume() {
	l := a.ml
	if l == nil {
		return
	}
	for i := range l.cells {
		gain, muted := a.liveEffectiveCellGain(l, i)
		l.cells[i].applyVolume(gain, muted)
	}
}

func (a *app) liveCellIsOccluded(l *liveApp, slotIdx int) bool {
	if l == nil || slotIdx < 0 || slotIdx >= len(l.cells) {
		return true
	}
	if l.modeSuspended {
		return true
	}
	if a.split.on && a.split.side == modeLive {
		return slotIdx != l.focusedPlaySlot()
	}
	if l.hall.open && !a.enlarged() {
		return true
	}
	vis := l.layout.visibleCount()
	if slotIdx >= vis {
		return true
	}
	if l.maximizedSlot >= 0 && l.maximizedSlot < vis && l.maximizedSlot != slotIdx {
		return true
	}
	return false
}

func (l *liveApp) focusedPlaySlot() int {
	if l == nil {
		return 0
	}
	vis := l.layout.visibleCount()
	if l.focusedSlot >= 0 && l.focusedSlot < vis && l.cells[l.focusedSlot].hasRoom() {
		return l.focusedSlot
	}
	for i := range vis {
		if l.cells[i].hasRoom() {
			return i
		}
	}
	for i := range l.cells {
		if l.cells[i].hasRoom() {
			return i
		}
	}
	return 0
}

func (a *app) livePlaying() bool {
	l := a.ml
	if l == nil {
		return false
	}
	for i := range l.cells {
		if l.cells[i].hasRoom() {
			return true
		}
	}
	return false
}

func (a *app) liveAnyCellPlaying() bool {
	l := a.ml
	if l == nil {
		return false
	}
	for i := range l.cells {
		vp := l.cells[i].pl.vp
		if vp != nil && vp.Playing() {
			return true
		}
	}
	return false
}

// --- Layout, Focus, Solo Audio & Cell Actions ---

func (a *app) liveSetLayout(ly liveGridLayout) {
	l := a.ensureLive()
	if !slices.Contains(allLiveLayouts, ly) {
		return
	}
	l.layout = ly
	l.layoutFixed = ly != liveLayout1x1 // 1x1 still grows and shrinks with the rooms
	l.hall.open = false
	l.maximizedSlot = -1
	l.fullscreenRestoresGrid = false
	vis := ly.visibleCount()
	if l.focusedSlot >= vis {
		l.focusedSlot = vis - 1
	}
	if l.soloSlot >= vis {
		l.soloSlot = -1
	}
	for i := vis; i < len(l.cells); i++ {
		l.cells[i].surface.hide()
		l.cells[i].surface.player = nil
	}
	a.liveApplyVolume()
}

func (a *app) liveToggleMaximize(slotIdx int) {
	l := a.ensureLive()
	vis := l.layout.visibleCount()
	l.fullscreenRestoresGrid = false
	if vis <= 1 || slotIdx < 0 || slotIdx >= vis {
		l.maximizedSlot = -1
		return
	}
	if l.maximizedSlot == slotIdx {
		l.maximizedSlot = -1
	} else {
		l.maximizedSlot = slotIdx
		l.focusedSlot = slotIdx
		for i := range l.cells {
			if i != slotIdx {
				l.cells[i].surface.hide()
				l.cells[i].surface.player = nil
			}
		}
	}
}

func (a *app) liveExitFullScreen() {
	a.setFullScreen(false)
	if l := a.ml; l != nil && l.fullscreenRestoresGrid {
		l.maximizedSlot = -1
		l.fullscreenRestoresGrid = false
	}
}

// liveToggleTheater is the cell bar's 网页全屏.
func (a *app) liveToggleTheater() {
	if a.tookScreen && a.win == nil {
		a.takeScreen(false)
		a.theater = true
	} else {
		a.toggleTheater()
	}
}

func (a *app) liveToggleFullScreen(slotIdx int) {
	l := a.ensureLive()
	if a.videoFull() {
		a.liveExitFullScreen()
		return
	}
	vis := l.layout.visibleCount()
	if slotIdx < 0 || slotIdx >= vis || !l.cells[slotIdx].hasRoom() {
		return
	}
	l.focusedSlot = slotIdx
	if a.pipOn && l.pipSlot == slotIdx {
		a.liveClosePip()
	}
	if vis > 1 && l.maximizedSlot != slotIdx {
		l.maximizedSlot = slotIdx
		l.fullscreenRestoresGrid = true
		for i := range l.cells {
			if i != slotIdx {
				l.cells[i].surface.hide()
				l.cells[i].surface.player = nil
			}
		}
	}
	a.setFullScreen(true)
}

// visibleRoomSlots are the cells on the stage with a room open, in order.
func (l *liveApp) visibleRoomSlots() []int {
	var out []int
	for i := range l.layout.visibleCount() {
		if l.cells[i].hasRoom() {
			out = append(out, i)
		}
	}
	return out
}

// Callbacks keep the same cell and read its current slot on the UI thread.
func (l *liveApp) swapCells(i, j int) {
	l.cells[i], l.cells[j] = l.cells[j], l.cells[i]
	l.cells[i].idx, l.cells[j].idx = i, j
	l.cells[i].menuOpen, l.cells[j].menuOpen = "", ""
	for _, s := range []*int{&l.focusedSlot, &l.soloSlot, &l.pipSlot, &l.maximizedSlot} {
		switch *s {
		case i:
			*s = j
		case j:
			*s = i
		}
	}
}

func (a *app) liveSwapCells(i, j int) {
	l := a.ensureLive()
	if i == j || i < 0 || j < 0 || i >= len(l.cells) || j >= len(l.cells) {
		return
	}
	l.swapCells(i, j)
	l.focusedSlot = i
	a.liveApplyVolume()
}

func (l *liveApp) showsDanmaku(cell *liveCell) bool {
	return cell.supportsDanmaku() && (cell.owner != nil || l.danmakuOn) && cell.danmakuOn
}

// liveToggleCellDanmaku turns a cell's 弹幕 on or off as its 弹 shows it:
// on only with the switch for all on too, which turning one on sets.
func (a *app) liveToggleCellDanmaku(slotIdx int) {
	a.liveToggleDanmakuForCell(a.ensureLive().gridCell(slotIdx))
}

func (a *app) liveToggleDanmakuForCell(cell *liveCell) {
	if !cell.hasRoom() || !cell.supportsDanmaku() {
		return
	}
	l := a.ml
	l.focusCell(cell)
	cell.danmakuOn = !l.showsDanmaku(cell)
	if !cell.danmakuOn {
		cell.clearBullets()
	} else if cell.owner == nil && !l.danmakuOn {
		a.liveSetAllDanmaku(true)
	}
}

// liveSetAllDanmaku is 全部弹幕, every cell's danmaku on or off, kept for
// the next launch and the next MyLive tab (#1193).
func (a *app) liveSetAllDanmaku(on bool) {
	l := a.ensureLive()
	l.danmakuOn = on
	a.liveDanmakuOff = !on
	a.saveSettings()
	if !on {
		for _, cell := range l.cells {
			cell.clearBullets()
		}
	}
}

// liveChatFor is 互动 at a cell's bottom right: it opens the chat on that
// cell, moves an open one to it, and closes it when it is on it already.
func (a *app) liveChatFor(slotIdx int) {
	l := a.ensureLive()
	if l.chatOpen && l.focusedPlaySlot() == slotIdx {
		l.chatOpen = false
		return
	}
	l.focusedSlot = slotIdx
	l.chatOpen = true
}

// liveTogglePip plays a cell in 小窗, as the other players' 小窗 buttons
// do, or brings it back.
func (a *app) liveTogglePip(slotIdx int) {
	l := a.ensureLive()
	if a.pipOn && l.pipSlot == slotIdx {
		a.liveClosePip()
		return
	}
	if slotIdx < 0 || slotIdx >= len(l.cells) || !l.cells[slotIdx].hasRoom() {
		return
	}
	l.focusedSlot = slotIdx
	l.pipSlot = slotIdx
	if a.pipOn {
		a.pipRatio = 0 // reshaped to the new cell's picture
		a.redraw()
		return
	}
	a.setPip(true)
}

// liveStepPip is 小窗's 上一格 and 下一格: the cell before or after its own
// among those on the stage playing, round.
func (a *app) liveStepPip(d int) {
	l := a.ml
	if l == nil {
		return
	}
	rooms := l.visibleRoomSlots()
	if len(rooms) < 2 {
		return
	}
	i := max(0, slices.Index(rooms, l.pipSlot))
	next := rooms[(i+d+len(rooms))%len(rooms)]
	l.pipSlot, l.focusedSlot = next, next
	a.pipRatio = 0 // reshaped to the cell's picture
}

// liveClosePip closes 小窗 if it plays a MyLive cell.
func (a *app) liveClosePip() {
	if a.ml == nil || a.ml.pipSlot < 0 {
		return
	}
	a.ml.pipSlot = -1
	if a.pipOn {
		a.setPip(false)
	}
}

// livePipCell is the cell 小窗 plays, nil when it plays none of MyLive's.
func (a *app) livePipCell() (int, *liveCell) {
	l := a.ml
	if l == nil || !a.pipOn || a.mode != modeLive || l.pipSlot < 0 || l.pipSlot >= len(l.cells) || !l.cells[l.pipSlot].hasRoom() {
		return -1, nil
	}
	return l.pipSlot, l.cells[l.pipSlot]
}

// liveNudgeCellVolume turns a cell's sound up or down by d, as the wheel
// over it and the volume keys do.
func (a *app) liveNudgeCellVolume(slotIdx int, d float64) {
	l := a.ensureLive()
	if slotIdx < 0 || slotIdx >= len(l.cells) || !l.cells[slotIdx].hasRoom() {
		return
	}
	a.liveNudgeVolumeForCell(l.cells[slotIdx], d)
}

func (a *app) liveNudgeVolumeForCell(cell *liveCell, d float64) {
	_, muted := a.liveGainForCell(cell)
	a.liveSetVolumeForCell(cell, onOff(muted, 0, cell.volume)+d)
	cell.volumeUntil = a.clockNow().Add(indicatorFade)
}

func (a *app) liveSetCellVolume(l *liveApp, slotIdx int, volume float64) {
	a.liveSetVolumeForCell(l.cells[slotIdx], volume)
}

// Grid slots remember their own levels. New detached windows share the
// last detached level (-1), but each open window still adjusts independently.
func (a *app) liveInitialVolume(idx int) float64 {
	return a.liveInitialVolumeForPlatform(idx, "")
}

func (a *app) liveSetVolumeForCell(cell *liveCell, volume float64) {
	cell.volume = min(liveMaxVolume, max(0, cleanVolume(volume)))
	if a.liveVolumes == nil {
		a.liveVolumes = make(map[int]float64)
	}
	a.liveVolumes[cell.idx] = cell.volume
	a.rememberPlatformVolume(string(cell.platform), cell.volume)
	if cell.owner != nil {
		if cell.volume > 0 {
			cell.muted = false
		}
		cell.applyVolume(cell.volume, cell.muted)
		return
	}
	l, slotIdx := a.ml, cell.idx
	if cell.volume > 0 {
		cell.muted, l.globalMuted = false, false
		if l.soloSlot >= 0 && l.soloSlot != slotIdx {
			l.soloSlot = -1
		}
	}
	a.liveApplyVolume()
}

// liveAuthTarget is the platform 账号 opens on: the focused cell's, while it
// is not signed in, else the first not signed in (liveOpenAuthDialog's "").
func (a *app) liveAuthTarget(l *liveApp) livepkg.Platform {
	if l.platformFilter == livepkg.PlatformPandaLive {
		return livepkg.PlatformPandaLive
	}
	if cell := l.cells[l.focusedPlaySlot()]; cell.hasRoom() && liveHasAccount(cell.platform) && !a.livePlatformLoggedIn(l, cell.platform) {
		return cell.platform
	}
	return ""
}

func (a *app) liveToggleSolo(slotIdx int) {
	l := a.ensureLive()
	if slotIdx < 0 || slotIdx >= len(l.cells) {
		return
	}
	if l.soloSlot == slotIdx {
		l.soloSlot = -1
	} else {
		l.soloSlot = slotIdx
		l.globalMuted = false
		if l.cells[slotIdx].volume <= 0 {
			l.cells[slotIdx].volume = 1.0
		}
	}
	a.liveApplyVolume()
	// If the newly soloed cell was suspended while occluded+muted, wake it immediately for background audio!
	cell := l.cells[slotIdx]
	if cell.hasRoom() && cell.occludedSuspended && !a.liveEffectiveCellMuted(l, slotIdx) {
		a.liveResumeOccludedCell(cell)
	}
}

func (a *app) liveToggleCellMute(slotIdx int) {
	a.liveToggleMuteForCell(a.ensureLive().gridCell(slotIdx))
}

func (a *app) liveToggleMuteForCell(cell *liveCell) {
	if cell == nil {
		return
	}
	cell.volumeUntil = a.clockNow().Add(indicatorFade)
	if cell.owner != nil {
		cell.muted = !cell.muted && cell.volume > 0
		if cell.volume == 0 {
			cell.volume = 1
		}
		cell.applyVolume(cell.volume, cell.muted)
		return
	}
	l, slotIdx := a.ml, cell.idx
	silent := a.liveEffectiveCellMuted(l, slotIdx) || cell.volume == 0
	l.soloSlot = -1
	cell.muted = !silent
	if silent {
		l.globalMuted = false
		if cell.volume == 0 {
			cell.volume = 1
		}
	}
	a.liveApplyVolume()
	if cell.hasRoom() && cell.occludedSuspended && !a.liveEffectiveCellMuted(l, slotIdx) {
		a.liveResumeOccludedCell(cell)
	}
}

func (a *app) liveToggleFocusedMute() {
	l := a.ensureLive()
	a.liveToggleCellMute(l.focusedSlot)
}

func (a *app) liveToggleCellPlay(slotIdx int) {
	a.liveTogglePlayForCell(a.ensureLive().gridCell(slotIdx))
}

func (a *app) liveTogglePlayForCell(cell *liveCell) {
	if !cell.hasRoom() {
		return
	}
	now := a.clockNow()
	if cell.paused {
		wasPauseSuspended := cell.pauseSuspended
		pausedDur := time.Duration(0)
		if !cell.pausedAt.IsZero() {
			pausedDur = now.Sub(cell.pausedAt)
		}
		cell.paused = false
		cell.pausedAt = time.Time{}
		cell.pauseSuspended = false

		if wasPauseSuspended || cell.pl.vp == nil {
			if pausedDur > livePauseRefreshAfter || !cell.hasPlan {
				a.liveLoadStreamForCell(cell, false)
			} else {
				a.liveOpenPlanForCell(cell, cell.fallbackStage)
			}
			if cell.wsCancel == nil {
				a.liveConnectDanmakuForCell(cell)
			}
			return
		}
		a.livePlayStream(cell)
		return
	}

	cell.paused = true
	cell.pausedAt = now
	if cell.pl.vp != nil {
		cell.pl.vp.Pause()
	}
	if cell.pl.live != nil {
		cell.pl.live.Pause()
	}
}

func (a *app) liveToggleFocusedPlay() {
	l := a.ensureLive()
	a.liveToggleCellPlay(l.focusedPlaySlot())
}

// livePlayToggle pauses every MyLive room that plays, and called again plays
// those on, the rooms the user paused left alone; nil while none plays. A
// grid plays several rooms at once, which the focused room's toggle would
// leave sounding behind a closed window (#1191).
func (a *app) livePlayToggle() func() {
	l := a.ml
	if l == nil || l.modeSuspended {
		return nil
	}
	var playing []*liveCell
	for _, cell := range l.cells {
		if cell != nil && cell.hasRoom() && !cell.paused {
			playing = append(playing, cell)
		}
	}
	if len(playing) == 0 {
		return nil
	}
	paused := false
	return func() {
		paused = !paused
		for _, cell := range playing {
			if cell.hasRoom() && cell.paused != paused {
				a.liveTogglePlayForCell(cell)
			}
		}
	}
}

func (a *app) liveReloadCell(slotIdx int) {
	a.liveReloadForCell(a.ensureLive().gridCell(slotIdx))
}

func (a *app) liveReloadForCell(cell *liveCell) {
	if !cell.hasRoom() {
		return
	}
	cell.paused = false
	cell.pausedAt = time.Time{}
	cell.pauseSuspended = false
	cell.occludedSuspended = false
	cell.occludedSince = time.Time{}
	a.liveLoadStreamForCell(cell, true)
	a.liveConnectDanmakuForCell(cell)
}

// --- Opening Rooms, Stream Fallback & Danmaku Lifecycle ---

func (a *app) livePlayChannelInSlot(slotIdx int, ch livepkg.Channel) {
	l := a.ensureLive()
	a.liveSelectBroadcast(slotIdx, l.channelDrag(ch))
}

func (l *liveApp) channelDrag(ch livepkg.Channel) liveChanDrag {
	st, _ := l.roomStatus(ch)
	room := liveChanDrag{Platform: ch.Platform, RoomID: ch.RoomID, Title: st.Title,
		Name: firstNonEmptyStr(ch.Name, st.Anchor), Cover: st.Cover, ChanID: ch.ID}
	// Account rows describe a particular live broadcast; local follows keep
	// tracking their channel and are free to discover its next broadcast.
	if ch.FromAccount && ch.Platform == livepkg.PlatformYouTube && livepkg.IsYouTubeVideoID(st.RealRoomID) {
		room.VideoID = st.RealRoomID
	}
	return room
}

func (l *liveApp) findOpenRoom(platform livepkg.Platform, roomID string) *liveCell {
	roomID = strings.TrimSpace(roomID)
	if l == nil || roomID == "" {
		return nil
	}
	matches := func(cell *liveCell) bool {
		return cell != nil && cell.platform == platform && livepkg.SameRoomID(platform, cell.roomID, roomID)
	}
	// An explicit drop can put the same room in two panes. Keep the selected one.
	if cell := l.gridCell(l.focusedSlot); matches(cell) {
		return cell
	}
	for _, cell := range l.cells {
		if matches(cell) {
			return cell
		}
	}
	if lw := l.findRoomWindow(platform, roomID); lw != nil {
		return lw.cell
	}
	return nil
}

func (l *liveApp) findOpenBroadcast(room liveChanDrag) *liveCell {
	if l == nil || strings.TrimSpace(room.RoomID) == "" {
		return nil
	}
	if room.Platform == livepkg.PlatformYouTube && room.VideoID != "" {
		if cell := l.gridCell(l.focusedSlot); cell != nil && cell.matchesBroadcast(room) {
			return cell
		}
		for _, cell := range l.cells {
			if cell != nil && cell.matchesBroadcast(room) {
				return cell
			}
		}
		for _, lw := range l.windows {
			if lw != nil && !lw.closed && lw.cell != nil && lw.cell.matchesBroadcast(room) {
				return lw.cell
			}
		}
		return nil
	}
	return l.findOpenRoom(room.Platform, room.RoomID)
}

func (cell *liveCell) needsRoomRetry() bool {
	if cell.loading {
		return false
	}
	if cell.state == livepkg.StateOffline || cell.errMsg != "" {
		return true
	}
	if cell.pl.vp != nil {
		return cell.pl.vp.Err() != nil
	}
	return !cell.paused && !cell.occludedSuspended
}

// A list or search result selects a room wherever it is already open. An
// explicit drop still targets its chosen pane through liveOpenVideoInSlot.
func (a *app) liveSelectBroadcast(slotIdx int, room liveChanDrag) {
	l := a.ensureLive()
	cell := l.findOpenBroadcast(room)
	if cell == nil {
		a.liveOpenVideoInSlot(slotIdx, room)
		return
	}
	if cell.channelID == "" {
		cell.channelID = room.ChanID
	}
	if lw := cell.owner; lw != nil {
		lw.focus()
	} else {
		l.revealSlot(cell.idx)
		if l.maximizedSlot >= 0 {
			l.maximizedSlot = cell.idx
		}
	}
	if cell.needsRoomRetry() {
		a.liveReloadForCell(cell)
	}
}

func (a *app) liveSelectRoom(slotIdx int, platform livepkg.Platform, roomID, title, anchor, cover, channelID string) {
	a.liveSelectBroadcast(slotIdx, liveChanDrag{Platform: platform, RoomID: roomID, Title: title, Name: anchor, Cover: cover, ChanID: channelID})
}

func (a *app) liveOpenRoomInSlot(slotIdx int, platform livepkg.Platform, roomID, title, anchor, cover, channelID string) {
	a.liveOpenVideoInSlot(slotIdx, liveChanDrag{Platform: platform, RoomID: roomID, Title: title, Name: anchor, Cover: cover, ChanID: channelID})
}

func (a *app) liveOpenVideoInSlot(slotIdx int, room liveChanDrag) {
	if !livepkg.IsLivePlatform(room.Platform) || strings.TrimSpace(room.RoomID) == "" {
		return
	}
	l := a.ensureLive()
	if slotIdx < 0 || slotIdx >= len(l.cells) {
		slotIdx = 0
	}
	l.revealSlot(slotIdx)
	a.liveOpenBroadcastForCell(l.cells[slotIdx], room)
}

func (l *liveApp) revealSlot(slotIdx int) {
	if slotIdx >= l.layout.visibleCount() {
		l.layout = liveLayoutFor(slotIdx + 1)
	}
	l.focusedSlot = slotIdx
	l.hall.open = false
}

// The private loopback address contains a per-process capability. It must
// never enter history, backups or a future launch.
func (cell *liveCell) historyCover() string {
	if cell.platform == livepkg.PlatformPandaLive && strings.HasPrefix(cell.coverURL, "http://127.0.0.1:") {
		return ""
	}
	return cell.coverURL
}

func (a *app) liveOpenRoomForCell(cell *liveCell, platform livepkg.Platform, roomID, title, anchor, cover, channelID string) {
	a.liveOpenBroadcastForCell(cell, liveChanDrag{Platform: platform, RoomID: roomID, Title: title, Name: anchor, Cover: cover, ChanID: channelID})
}

func (a *app) liveOpenBroadcastForCell(cell *liveCell, room liveChanDrag) {
	platform, roomID, title, anchor, cover, channelID := room.Platform, room.RoomID, room.Title, room.Name, room.Cover, room.ChanID
	l := a.ml
	sameRoom := cell.platform == platform && livepkg.SameRoomID(platform, cell.roomID, roomID) && cell.videoID == room.VideoID
	if !sameRoom {
		cell.stopRecording()
	}
	cell.releaseStreamOnly()
	cell.releaseRemotePlan()
	cell.stopDanmaku()

	if channelID == "" {
		if sub, ok := l.isChannelSubscribed(platform, roomID); ok {
			channelID = sub.ID
			if anchor == "" {
				anchor = sub.Name
			}
		}
	}

	cell.channelID = channelID
	cell.platform = platform
	if !sameRoom {
		cell.volume = a.liveInitialVolumeForPlatform(cell.idx, platform)
	}
	cell.roomID = strings.TrimSpace(roomID)
	cell.videoID = room.VideoID
	cell.realRoomID = ""
	if title != "" || !sameRoom {
		cell.title = title
	}
	if anchor != "" || !sameRoom {
		cell.anchor = anchor
	}
	if cover != "" || !sameRoom {
		cell.coverURL = cover
	}
	if !sameRoom {
		cell.clearPandaAccess()
		cell.stopChatTranslation()
		cell.zoom = dyZoomState{}
		cell.rotation = videoRotation{}
		cell.category = ""
		cell.state = livepkg.StateUnknown
		cell.plan = livepkg.StreamPlan{}
		cell.hasPlan = false
		cell.qualityID = ""
		cell.lineID = ""
		cell.activeURL = ""
		cell.activeProto = ""
		cell.fallbackStage = 0
		cell.forceFlvFallback = false
		cell.clearBullets()
		cell.sc.Reset()
		cell.scOpen = false
		cell.scList = ui.ListState{}
		cell.dmDelay.reset()
		cell.messages = nil
		cell.chatList = ui.ListState{}
		cell.chatDraft = ""
		cell.chatSending = false
		cell.echoed = nil
	}
	cell.delaySec = a.liveRoomDelaySec(platform, roomID)
	cell.errMsg = ""
	cell.paused = false
	cell.pausedAt = time.Time{}
	cell.pauseSuspended = false
	cell.occludedSince = time.Time{}
	cell.occludedSuspended = false
	cell.startedAt = a.clockNow()
	cell.autoReconnects, cell.lastReconnectAt = 0, time.Time{}
	cell.menuOpen = ""

	a.recordItem(hub.Item{
		Source:    hub.Live,
		ID:        liveEncodeHubID(cell.platform, cell.roomID, cell.videoID),
		Title:     firstNonEmptyStr(cell.title, cell.anchor, livePlatformLabel(cell.platform)+" "+cell.roomID),
		Author:    cell.anchor,
		Cover:     cell.historyCover(),
		Live:      true,
		WatchedAt: a.clockNow(),
	})
	if !sameRoom {
		l.historyList.ScrollTo(0, ui.Start) // 历史记录 shows it, scrolled down or not (#1952)
	}

	a.liveLoadStreamForCell(cell, false)
	a.liveConnectDanmakuForCell(cell)
}

func buildLiveStreamCandidates(plan livepkg.StreamPlan, minStage int, forceFlvFallback bool) []liveStreamCand {
	var out []liveStreamCand
	seen := map[string]bool{}
	add := func(stage int, proto, u string) {
		u = strings.TrimSpace(u)
		if u == "" || stage < minStage || seen[u] {
			return
		}
		seen[u] = true
		out = append(out, liveStreamCand{stage: stage, proto: proto, url: u})
	}
	if plan.Platform == livepkg.PlatformBili && len(plan.Lines) > 0 {
		// Preserve the selected line, then try the remaining formats and CDNs.
		stage := 0
		for _, active := range []bool{true, false} {
			for _, ln := range plan.Lines {
				if ln.Active == active && ln.URL != "" {
					add(stage, strings.ToUpper(ln.Protocol), ln.URL)
					stage++
				}
			}
		}
		if stage > 0 {
			return out
		}
	}
	startPrimary := !forceFlvFallback || strings.TrimSpace(plan.FlvFallbackURL) == ""
	if startPrimary {
		add(0, "FLV", plan.FlvURL)
	}
	add(1, "FLV", plan.FlvFallbackURL)
	// HLS is the primary stream for providers without an FLV source.
	add(onOff(plan.FlvURL == "" && plan.FlvFallbackURL == "", 0, 2), "HLS", plan.HlsURL)
	if len(out) == 0 {
		for _, ln := range plan.Lines {
			if ln.Active && ln.URL != "" {
				proto := "FLV"
				if strings.EqualFold(ln.Protocol, "hls") || strings.Contains(strings.ToLower(ln.URL), ".m3u8") {
					proto = "HLS"
				}
				add(0, proto, ln.URL)
			}
		}
	}
	if ws, ok := plan.DesktopSource.(*yt.WatchSession); ok && plan.Platform == livepkg.PlatformYouTube && ws != nil && ws.ServerABRURL != "" && minStage <= 3 {
		out = append(out, liveStreamCand{stage: 3, proto: "SABR"})
	}
	return out
}

// liveRefreshAddress resolves the room again, on plan's line and quality,
// for a fresh address of cand's kind: a CDN may refuse a signed address it
// served once, so that a stream opened again after a break needs a new one
// (#1092).
func liveRefreshAddress(svc liveService, req livepkg.StreamRequest, plan livepkg.StreamPlan, cand liveStreamCand, forceFallback bool) func(context.Context) (string, error) {
	for _, ln := range plan.Lines {
		if ln.Active {
			req.LineID = ln.ID
		}
	}
	for _, q := range plan.Qualities {
		if q.Active {
			req.QualityID = q.ID
		}
	}
	return func(ctx context.Context) (string, error) {
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		fresh, err := svc.ResolveStream(ctx, req)
		if err != nil {
			return "", err
		}
		for _, c := range buildLiveStreamCandidates(fresh, cand.stage, forceFallback) {
			if c.stage == cand.stage && c.proto == cand.proto {
				return c.url, nil
			}
		}
		return "", errors.New("mylive: the room has no fresh address")
	}
}

func liveSupportsHEVC() bool {
	return runtime.GOOS != "windows" && media.SupportsHEVCHardware()
}

func (a *app) openLiveStreamDefault(ctx context.Context, rawURL string, opts media.StreamOptions, native bool) (players, error) {
	var pl players
	var err error
	// Live streams have no LoudnessMeta; keep loudness levelling off at open so
	// ScalarLeveler never starts playback with a -6 dB attenuation (#386).
	opts.LoudnessNorm = false
	if native {
		pl.live, err = media.OpenNativeWithOptions(ctx, rawURL, opts, false)
	} else {
		pl.live, err = media.OpenLiveWithOptions(ctx, rawURL, opts)
	}
	if err != nil {
		return players{}, err
	}
	stream := pl.live
	stop := context.AfterFunc(ctx, func() { stream.Close() })
	newPlayer := newStreamPlayer
	if native {
		newPlayer = newNativePlayer
	}
	vp, err := newPlayer(stream, false)
	stop()
	if err == nil && vp != nil {
		vp.room = true
		pl.vp = vp
		err = ctx.Err()
	} else if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		pl.close()
		return players{}, err
	}
	return pl, nil
}

func (a *app) liveLoadCellStream(slotIdx int, resetFallback bool) {
	a.liveLoadStreamForCell(a.ensureLive().gridCell(slotIdx), resetFallback)
}

func (a *app) liveLoadStreamForCell(cell *liveCell, resetFallback bool) {
	if !cell.hasRoom() || a.ml.service() == nil {
		return
	}
	if resetFallback {
		cell.autoReconnects, cell.lastReconnectAt = 0, time.Time{}
		cell.forceFlvFallback = false
		cell.fallbackStage = 0
	}
	a.liveStartStream(cell, nil, "")
}

// liveOpenCellPlanStream opens an already-resolved StreamPlan starting from minStage
// (used for fast pause<=60s resume and runtime HEVC->H.264->HLS decoder error fallback).
func (a *app) liveOpenCellPlanStream(slotIdx int, minStage int) bool {
	return a.liveOpenPlanForCell(a.ml.gridCell(slotIdx), minStage)
}

func (a *app) liveOpenPlanForCell(cell *liveCell, minStage int) bool {
	if !cell.hasRoom() || !cell.hasPlan {
		return false
	}
	cands := buildLiveStreamCandidates(cell.plan, minStage, cell.forceFlvFallback)
	if len(cands) == 0 {
		return false
	}
	a.liveStartStream(cell, cands, "")
	return true
}

// A nil candidate list requests a fresh plan. Cached retries share the same
// cancellation, error reporting and playback setup with the first attempt.
func (a *app) liveStartStream(cell *liveCell, cands []liveStreamCand, confirm string) {
	l := a.ml
	svc, plan := l.service(), cell.plan
	resolve := cands == nil
	cell.releaseStreamOnly()
	if resolve {
		cell.releaseRemotePlan()
	}
	ctx, cancel := context.WithCancel(context.Background())
	cell.cancel = cancel
	if a.liveSubtitleCell(l) == cell && a.aiSub.wantsAI(liveAISubKeyPrefix+string(cell.platform)+":"+cell.roomID, false) {
		a.aiSub.cancelLivePrime()
		prime, stop := context.WithCancel(ctx)
		a.aiSub.stopLivePrime = stop
		go a.aiSub.engineConfig().PrimeLiveModels(prime)
	}
	cell.loading = true
	cell.errMsg = ""
	cell.dmDelay.reset()
	cell.pandaConfirming = confirm != ""
	liveDelay := time.Duration(cell.delaySec) * time.Second

	gen := cell.loadGen
	req := livepkg.StreamRequest{
		Platform:     cell.platform,
		RoomID:       cell.roomID,
		VideoID:      cell.videoID,
		QualityID:    cell.qualityID,
		LineID:       cell.lineID,
		AutoHighest:  cell.qualityID == "" && l.autoHighest,
		SupportsHEVC: !cell.forceFlvFallback && liveSupportsHEVC(),
	}
	var grant *pandalive.ChatGrant
	if resolve && cell.platform == livepkg.PlatformPandaLive {
		cell.pandaAdmission = nil
		cell.pandaPrompt = false
		grant = new(pandalive.ChatGrant)
		ctx = pandalive.WithChatGrant(pandalive.WithRoomPassword(ctx, req.RoomID, cell.pandaKey), grant)
	}
	forceFallback := cell.forceFlvFallback
	hc := l.streamClient(cell.platform)
	native := a.win != nil && media.NativeAvailable
	openFn := a.openLiveStream
	if openFn == nil {
		openFn = a.openLiveStreamDefault
	}
	ytSvc := l.ytSvc

	go func() {
		var err error
		if resolve {
			timeout := 15 * time.Second
			if confirm != "" {
				timeout = 40 * time.Second
			}
			rctx, rcancel := context.WithTimeout(ctx, timeout)
			if req.Platform == livepkg.PlatformPandaLive {
				rctx = pandalive.WithAdmission(rctx, "desktop", confirm)
			}
			plan, err = svc.ResolveStream(rctx, req)
			rcancel()
			cands = buildLiveStreamCandidates(plan, 0, forceFallback)
		}
		var pl players
		var picked liveStreamCand
		if err == nil && plan.State != livepkg.StateOffline {
			headers := liveStreamHeaders(plan)
			opts := media.StreamOptions{
				Headers:   headers,
				Client:    cmp.Or(plan.MediaClient, hc),
				RelayLive: req.Platform == livepkg.PlatformPandaLive && plan.Release != nil,
				LiveDelay: liveDelay,
			}
			err = fmt.Errorf("当前房间暂无可用直播流")
			if req.Platform == livepkg.PlatformYouTube && len(cands) == 0 {
				err = livepkg.ErrExternalPlayback
			}
			for i, cand := range cands {
				if ctx.Err() != nil {
					err = ctx.Err()
					break
				}
				attemptCtx := ctx
				var attemptCancel context.CancelFunc
				if i < len(cands)-1 {
					attemptCtx, attemptCancel = context.WithTimeout(ctx, 10*time.Second)
				}
				candidateOpts := opts
				candidateOpts.RefreshLive = liveRefreshAddress(svc, req, plan, cand, forceFallback)
				var perr error
				if cand.proto == "SABR" {
					ws, _ := plan.DesktopSource.(*yt.WatchSession)
					qualityID := "auto"
					for _, q := range plan.Qualities {
						if q.Active {
							qualityID = q.ID
							break
						}
					}
					candidateOpts, perr = a.liveYouTubeSABROptions(attemptCtx, ytSvc, ws, qualityID)
					candidateOpts.LiveDelay = liveDelay
				}
				var p players
				if perr == nil {
					p, perr = openFn(attemptCtx, cand.url, candidateOpts, native)
				}
				if attemptCancel != nil {
					attemptCancel()
				}
				if perr == nil {
					pl = p
					picked = cand
					err = nil
					break
				}
				if plan.Release != nil {
					// The decoder error can include the signed loopback URL.
					perr = errors.New("服务器直播流打开失败，请刷新直播间")
				}
				if req.Platform == livepkg.PlatformYouTube {
					// The raw player error can contain a signed media URL.
					if ctx.Err() != nil {
						perr = ctx.Err()
					} else if errors.Is(perr, context.DeadlineExceeded) {
						perr = context.DeadlineExceeded
					} else if errors.Is(perr, context.Canceled) {
						perr = context.Canceled
					} else {
						perr = errLiveNativePlayback
					}
				} else if ctx.Err() == nil {
					log.Printf("mylive: open %s:%s stage %d (%s) failed: %v", req.Platform, req.RoomID, cand.stage, cand.proto, perr)
				}
				err = perr
			}
		}

		a.post(func() {
			if a.ml != l || cell.loadGen != gen {
				pl.close()
				if resolve && plan.Release != nil {
					plan.Release()
				}
				cancel()
				return
			}
			if ctx.Err() != nil {
				err = ctx.Err()
				pl.close()
				pl = players{}
				plan.State = livepkg.StateUnknown
			}
			cell.loading = false
			cell.cancel = nil
			cell.pandaConfirming = false
			cancel()

			if resolve {
				a.liveUpdatePlan(cell, plan)
			}
			var quote *pandalive.Admission
			if cell.platform == livepkg.PlatformPandaLive && errors.As(err, &quote) && quote.ValidFor(cell.roomID) {
				pl.close()
				cell.stopDanmaku()
				cell.pandaGrant = nil
				cell.state = livepkg.StateUnknown
				cell.plan, cell.hasPlan = livepkg.StreamPlan{}, false
				cell.autoReconnects = 0
				cell.pandaAdmission = quote
				return
			}
			if cell.platform == livepkg.PlatformPandaLive && (errors.Is(err, pandalive.ErrPasswordRequired) || errors.Is(err, pandalive.ErrPasswordRejected)) {
				pl.close()
				cell.stopDanmaku()
				cell.clearPandaAccess()
				cell.state = livepkg.StateUnknown
				cell.plan, cell.hasPlan = livepkg.StreamPlan{}, false
				cell.autoReconnects = 0
				cell.pandaPrompt = true
				cell.errMsg = err.Error()
				return
			}
			if plan.State == livepkg.StateOffline {
				cell.clearPandaAccess()
				pl.close()
				cell.releaseRemotePlan()
				cell.errMsg = ""
				return
			}
			if err != nil {
				pl.close()
				cell.releaseRemotePlan()
				cell.errMsg = err.Error()
				if req.Platform == livepkg.PlatformYouTube {
					cell.errMsg = liveYouTubeError(err)
					if cell.state == livepkg.StateOffline {
						cell.state = livepkg.StateUnknown
					}
				}
				return
			}

			if resolve && grant != nil {
				if grant.Matches(cell.roomID) {
					cell.pandaGrant = grant
				} else {
					cell.clearPandaAccess()
				}
				a.liveConnectDanmakuForCell(cell)
			}
			cell.pl = pl
			cell.activeURL = picked.url
			cell.activeProto = picked.proto
			cell.fallbackStage = picked.stage
			if plan.Platform != livepkg.PlatformBili && picked.stage >= 1 && strings.TrimSpace(plan.FlvURL) != "" {
				cell.forceFlvFallback = true
			}
			cell.errMsg = ""
			cell.healthyAt = time.Time{}

			if cell.paused {
				cell.pl.pause()
				return
			}
			a.livePlayStream(cell)
		})
	}()
}

func (a *app) liveUpdatePlan(cell *liveCell, plan livepkg.StreamPlan) {
	l := a.ml
	cell.releaseRemotePlan()
	previousVideo := cell.realRoomID
	cell.plan = plan
	cell.hasPlan = true
	if plan.RealRoomID != "" {
		cell.realRoomID = plan.RealRoomID
	}
	if plan.Title != "" {
		cell.title = plan.Title
	}
	if plan.Anchor != "" {
		cell.anchor = plan.Anchor
	}
	if plan.Release != nil && plan.Cover != "" {
		cell.coverURL = plan.Cover
	}
	if plan.Category != "" {
		cell.category = plan.Category
	}
	if plan.State != "" {
		cell.state = plan.State
	}
	// Opening a channel may skip an unplayable broadcast. Follow the exact
	// broadcast selected by playback rather than retaining the first chat.
	if cell.platform == livepkg.PlatformYouTube && !livepkg.IsYouTubeVideoID(cell.videoID) &&
		livepkg.IsYouTubeVideoID(cell.realRoomID) && previousVideo != cell.realRoomID {
		cell.messages = nil
		cell.clearBullets()
		cell.dmDelay.reset()
		a.liveConnectDanmakuForCell(cell)
	}

	if l.statuses != nil && cell.channelID != "" {
		prev := l.statuses[cell.channelID]
		if plan.Title != "" {
			prev.Title = plan.Title
		}
		if plan.Anchor != "" {
			prev.Anchor = plan.Anchor
		}
		if plan.Category != "" {
			prev.Category = plan.Category
		}
		if plan.State != "" {
			prev.State = plan.State
			prev.IsAdult = plan.IsAdult
		}
		prev.Platform = cell.platform
		prev.RoomID = cell.roomID
		prev.CheckedAt = a.clockNow()
		l.statuses[cell.channelID] = prev
	}

	a.recordItem(hub.Item{
		Source:    hub.Live,
		ID:        liveEncodeHubID(cell.platform, cell.roomID, cell.videoID),
		Title:     firstNonEmptyStr(cell.title, cell.anchor, livePlatformLabel(cell.platform)+" "+cell.roomID),
		Author:    cell.anchor,
		Cover:     cell.historyCover(),
		Live:      true,
		WatchedAt: a.clockNow(),
	})
	if lw := cell.owner; lw != nil && lw.win != nil {
		lw.win.SetTitle(a.osWindowTitle(cell.displayTitle()))
	}
}

// A maximized video can hide a different room whose chat is still on screen.
func (a *app) liveChatSelected(slotIdx int) bool {
	return a.mode == modeLive && a.ml.chatOpen && a.ml.focusedPlaySlot() == slotIdx
}

func (a *app) liveConnectCellDanmaku(slotIdx int) {
	a.liveConnectDanmakuForCell(a.ml.gridCell(slotIdx))
}

const pandaAwaitingChatStatus = "已连接服务器"

func (a *app) liveConnectDanmakuForCell(cell *liveCell) {
	l := a.ml
	svc := l.service()
	if cell == nil || svc == nil {
		return
	}
	cell.stopDanmaku()
	if cell.pandaPrompt || cell.pandaAdmission != nil || (cell.platform == livepkg.PlatformPandaLive && cell.loading) {
		return
	}
	if !cell.hasRoom() || !cell.supportsDanmaku() || (cell.owner == nil && (l.modeSuspended || cell.occludedSuspended && !a.liveChatSelected(cell.idx))) {
		return
	}
	grant := cell.pandaGrant
	plat, rid := cell.platform, cell.roomID
	if plat == livepkg.PlatformYouTube {
		for _, id := range []string{cell.videoID, cell.realRoomID} {
			if livepkg.IsYouTubeVideoID(id) {
				rid = id
				break
			}
		}
	}
	a.connectLiveChat(&cell.liveChatFeed, plat, rid, func(ctx context.Context, onMsg func(livepkg.DanmakuMsg)) error {
		return svc.ConnectDanmaku(pandalive.WithChatGrant(ctx, grant), plat, rid, onMsg)
	}, func(msg livepkg.DanmakuMsg) {
		if a.ml == l {
			a.liveHandleDanmakuForCell(cell, msg)
		}
	})
}

// liveReconnectDouyin connects the open Douyin rooms of the window's MyLive
// tabs again, as 无痕模式 has the account leave them or join them (#1622).
func (a *app) liveReconnectDouyin() {
	current := a.ml
	defer func() { a.ml = current }()
	open := map[*liveApp]bool{current: true}
	for _, tab := range a.browser.tabs {
		open[tab.ml] = true
	}
	delete(open, nil)
	for l := range open {
		a.ml = l
		cells := slices.Clone(l.cells[:])
		for _, lw := range l.windows {
			cells = append(cells, lw.cell)
		}
		for _, cell := range cells {
			if cell != nil && cell.wsCancel != nil && cell.platform == livepkg.PlatformDouyin {
				a.liveConnectDanmakuForCell(cell)
			}
		}
	}
}

func (a *app) liveHandleCellDanmaku(slotIdx int, msg livepkg.DanmakuMsg) {
	a.liveHandleDanmakuForCell(a.ml.gridCell(slotIdx), msg)
}

func (a *app) liveHandleDanmakuForCell(cell *liveCell, msg livepkg.DanmakuMsg) {
	if cell == nil {
		return
	}
	if cell.platform != livepkg.PlatformPandaLive && msg.ID != "" {
		if i := slices.IndexFunc(cell.echoed, func(r liveChatReceipt) bool { return r.id == msg.ID }); i >= 0 {
			// Douyin supplies the avatar and medals in the push only. Keep
			// the local row's key and never queue a second bullet.
			if msg.Author != nil {
				for j := len(cell.messages) - 1; j >= 0; j-- {
					if cell.messages[j].Key == cell.echoed[i].seq {
						cell.messages[j].Author = msg.Author
						break
					}
				}
			}
			cell.echoed = slices.Delete(cell.echoed, i, i+1)
			return
		}
	}
	if cell.delaySec > 0 {
		cell.dmDelay.enqueue(msg, time.Duration(cell.delaySec)*time.Second, a.clockNow())
		return
	}
	a.liveDeliverDanmakuForCell(cell, msg)
}

func (a *app) liveDeliverDanmakuForCell(cell *liveCell, msg livepkg.DanmakuMsg) {
	if cell == nil {
		return
	}
	var fly func(dmBullet, string)
	if a.ml.showsDanmaku(cell) && !cell.occludedSuspended {
		fly = func(b dmBullet, source string) { a.liveQueueBullet(cell, b, source) }
	}
	a.deliverLiveChat(&cell.liveChatFeed, cell.platform, msg, fly)
}

func (a *app) liveCellFly(cell *liveCell, w, h float32, late time.Duration, pt dmPointer) ([]dmFlying, time.Duration) {
	if cell == nil || a.ml == nil || !a.ml.showsDanmaku(cell) {
		return nil, -1
	}
	return a.liveChatFly(&cell.liveChatFeed, w, h, late, pt)
}

func (a *app) liveSendCellDanmaku(slotIdx int) {
	a.liveSendDanmakuForCell(a.ml.gridCell(slotIdx))
}

// The composer and its submit handler must agree. On PandaLive, permission
// for one subscription does not authorize the other rooms in a grid.
func (l *liveApp) canSendChat(cell *liveCell) bool {
	svc := l.service()
	if svc == nil || !cell.hasRoom() || !cell.supportsDanmaku() || cell.platform == livepkg.PlatformYouTube {
		return false
	}
	if cell.platform == livepkg.PlatformPandaLive {
		if !cell.wsOnline || cell.state == livepkg.StateOffline || l.pandaChecking() || l.pandaAccount() == "" {
			return false
		}
		if scoped, ok := svc.(interface {
			CanSendDanmakuTo(livepkg.Platform, string) bool
		}); ok {
			return scoped.CanSendDanmakuTo(cell.platform, cell.roomID)
		}
	}
	return svc.CanSendDanmaku(cell.platform)
}

func (a *app) liveSendDanmakuForCell(cell *liveCell) {
	l := a.ml
	if a.liveAnonymous || !l.canSendChat(cell) || cell.chatSending {
		return
	}
	draft := cell.chatDraft
	txt := strings.TrimSpace(draft)
	if txt == "" || cell.platform == livepkg.PlatformYouTube {
		return
	}
	svc := l.service()
	plat, rid, gen := cell.platform, cell.roomID, cell.wsGen
	showError := func(err error) {
		if cell.owner != nil {
			cell.owner.toast = liveChatSendError(plat, err)
		} else {
			a.toast = liveChatSendError(plat, err)
		}
	}
	if plat == livepkg.PlatformPandaLive {
		if err := pandalive.ValidateChatText(draft); err != nil {
			showError(err)
			return
		}
	}
	cell.chatSending = true
	// Douyin may first load its signed-in room page (livePageTimeout) to
	// sign the send, which then has 12 s of its own.
	ctx, cancel := context.WithTimeout(l.session, 45*time.Second)
	ctx = context.WithValue(ctx, liveDouyinChat{}, livehub.DouyinChatSender(func(ctx context.Context, webRID, text string) (dy.LiveMessage, error) {
		return a.liveSendDouyinChat(ctx, l, webRID, text)
	}))
	if plat == livepkg.PlatformPandaLive {
		cell.chatCancel = cancel
	}

	go func() {
		sent, err := svc.SendDanmaku(ctx, plat, rid, txt)
		cancel()
		a.post(func() {
			if a.ml != l || cell.platform != plat || cell.roomID != rid || (plat == livepkg.PlatformPandaLive && cell.wsGen != gen) {
				return
			}
			cell.chatSending = false
			cell.chatCancel = nil
			if err != nil {
				showError(err)
				return
			}
			if cell.chatDraft == draft {
				cell.chatDraft = ""
			}
			if plat == livepkg.PlatformPandaLive {
				// Only a room push confirms what appeared, even if the
				// connection dropped while waiting for the send response.
				return
			}
			// A receipt without the push's ID can't be matched to the push:
			// while the room's push is connected, it alone shows the message.
			if sent.ID == "" && cell.wsOnline {
				return
			}
			sent.Platform, sent.User, sent.Color, sent.At = plat, firstNonEmptyStr(sent.User, "我"), 0x10b981, a.clockNow()
			sent.Text = firstNonEmptyStr(sent.Text, txt)
			a.liveDeliverDanmakuForCell(cell, sent)
			if sent.ID != "" {
				cell.echoed = append(cell.echoed, liveChatReceipt{id: sent.ID, seq: cell.msgSeq})
				if len(cell.echoed) > 16 {
					cell.echoed = cell.echoed[1:]
				}
			}
		})
	}()
}

// --- Frame Lifecycle Tick (Polling, Pause>10s Suspend, Occluded+Muted>8s Suspend, Fallback) ---

func (a *app) liveTick(c *ui.Context) {
	l := a.ml
	if l == nil {
		return
	}
	now := a.clockNow()

	// 1. Background 90s polling of the subscriptions and the signed-in
	// accounts' followed rooms while active.
	if !l.modeSuspended && !l.checking && a.liveWantsStatusPoll(l) {
		if l.lastCheckAt.IsZero() {
			l.lastCheckAt = now
		}
		elapsed := now.Sub(l.lastCheckAt)
		if elapsed >= liveStatusPollEvery {
			a.liveRefreshStatuses()
		} else if c != nil {
			c.After(liveStatusPollEvery - elapsed)
		}
	}

	for _, cell := range l.cells {
		if cell.hasRoom() {
			a.liveTickCell(c, cell, now)
		}
	}
}

func (a *app) liveTickCell(c *ui.Context, cell *liveCell, now time.Time) {
	if s, ok := cell.pl.vp.(*streamPlayer); ok {
		s.update()
	}
	ready, nextWait := cell.dmDelay.drainDue(now, cell.paused)
	for _, msg := range ready {
		a.liveDeliverDanmakuForCell(cell, msg)
	}
	if nextWait > 0 && c != nil {
		c.After(nextWait)
	}
	a.liveCheckCell(c, cell, now)
}

const liveMaxReconnects = 3

// The background player loop also calls this after advancing the stream.
func (a *app) liveCheckCell(c *ui.Context, cell *liveCell, now time.Time) {
	reconnect := false
	if cell.pl.vp != nil {
		if verr := cell.pl.vp.Err(); verr != nil && !cell.loading {
			msg := verr.Error()
			if cell.plan.Release != nil {
				msg = "服务器直播流播放中断"
			} else if cell.platform == livepkg.PlatformYouTube {
				msg = liveYouTubeError(errLiveNativePlayback)
			}
			if cell.errMsg != msg {
				log.Printf("mylive: %s:%s stage %d (%s) playback error: %s", cell.platform, cell.roomID, cell.fallbackStage, cell.activeProto, msg)
			}
			// Bili has alternate CDNs even after startup. Other platforms
			// use these stages for initial codec negotiation only.
			if cell.platform == livepkg.PlatformBili || cell.healthyAt.IsZero() || now.Sub(cell.healthyAt) < 8*time.Second {
				if cell.platform != livepkg.PlatformBili && cell.fallbackStage == 0 {
					cell.forceFlvFallback = true
				}
				if a.liveOpenPlanForCell(cell, cell.fallbackStage+1) {
					return
				}
				reconnect = cell.autoReconnects > 0
			} else {
				reconnect = true
			}
			cell.errMsg = msg
		} else if !cell.paused && cell.pl.vp.Playing() && videoPictureReady(cell.pl.vp) {
			if cell.healthyAt.IsZero() {
				cell.healthyAt = now
			} else if cell.autoReconnects > 0 && now.Sub(cell.healthyAt) >= 15*time.Second {
				cell.autoReconnects, cell.lastReconnectAt = 0, time.Time{}
			}
		} else {
			cell.healthyAt = time.Time{}
		}
	} else if cell.autoReconnects > 0 && cell.errMsg != "" && !cell.loading {
		// A failed resolve or open leaves no player to report the error.
		reconnect = true
	}
	if reconnect && !cell.paused && !cell.occludedSuspended && cell.autoReconnects < liveMaxReconnects {
		if wait := 3*time.Second - now.Sub(cell.lastReconnectAt); wait <= 0 {
			cell.autoReconnects++
			cell.lastReconnectAt = now
			log.Printf("mylive: reconnect %s:%s attempt %d: %v", cell.platform, cell.roomID, cell.autoReconnects, cell.errMsg)
			cell.forceFlvFallback = false
			cell.fallbackStage = 0
			a.liveLoadStreamForCell(cell, false)
			return
		} else if c != nil {
			c.After(wait)
		}
	}

	// Manual pause > 10s -> release stream to drop bandwidth/GPU to 0.
	if cell.paused && !cell.pauseSuspended && (cell.pl.vp != nil || cell.loading) {
		if cell.pausedAt.IsZero() {
			cell.pausedAt = now
		}
		wait := livePauseSuspendAfter - now.Sub(cell.pausedAt)
		if wait <= 0 {
			cell.suspendForPause()
		} else if c != nil {
			c.After(wait)
		}
	}

	if cell.owner != nil {
		return
	}
	l, i := a.ml, cell.idx
	// A hidden, muted stream can sleep even while its chat is selected.
	occluded := a.liveCellIsOccluded(l, i)
	effMuted := a.liveEffectiveCellMuted(l, i)
	if occluded {
		cell.surface.hide()
		cell.surface.player = nil
	}
	if occluded && effMuted && !cell.paused {
		if !cell.occludedSuspended {
			if cell.occludedSince.IsZero() {
				cell.occludedSince = now
			}
			wait := liveOccludeGrace - now.Sub(cell.occludedSince)
			if wait <= 0 {
				cell.suspendForOcclusion()
			} else if c != nil {
				c.After(wait)
			}
		}
		if cell.occludedSuspended {
			selected := a.liveChatSelected(i)
			if selected && cell.supportsDanmaku() && cell.wsCancel == nil {
				a.liveConnectCellDanmaku(i)
			} else if !selected && cell.wsCancel != nil {
				cell.stopDanmaku()
			}
		}
	} else if cell.occludedSuspended {
		a.liveResumeOccludedCell(cell)
	} else {
		cell.occludedSince = time.Time{}
	}
}

// --- Main MyLive View & Multi-Pane Grid ---

func (a *app) liveTopRight(c *ui.Context) {
	l := a.ml
	if l == nil {
		return
	}
	if a.liveAnonymous {
		if ui.Button(c.Key("live-guest"), tl("匿名观看")).Clicked() {
			a.openModeSettings(modeLive)
		}
		return
	}
	loggedCnt := a.liveLoggedInCount(l)
	btn := ui.ButtonBase(c.Key("live-top-auth")).Height(32).PaddingX(11).Gap(6).Radius(16).
		AlignItems(ui.Center).FocusRing(false).Label(tl("直播账号"))
	on := l.auth.open
	btn.Background(onOff(on || btn.Hovered(), pal.pillHoverBg, pal.pillBg)).
		Border(1, onOff(on || loggedCnt > 0, pal.accent.Alpha(0.5), pal.pillBorder)).Children(func() {
		ui.Icon(c, iconUser).Size(14, 14).TextColor(onOff(loggedCnt > 0, pal.accent, pal.text))
		label := onOff(loggedCnt > 0 || l.platformFilter != livepkg.PlatformPandaLive, fmt.Sprintf("账号 %d/%d", loggedCnt, len(liveAccountPlatforms)), "直播账号")
		if w, _ := a.roomSize(c); w < 1100 {
			label = fmt.Sprintf("%d/%d", loggedCnt, len(liveAccountPlatforms))
		}
		ui.Text(c, tl(label)).FontSize(12.5).FontWeight(500).TextColor(pal.text).SingleLine()
	})
	if btn.Clicked() {
		a.liveOpenAuthDialog(a.liveAuthTarget(l))
	}
}

func (a *app) liveView(c *ui.Context) {
	l := a.ensureLive()
	a.liveSyncPlatforms(l)
	a.liveEnsureActiveLoaded()

	// Begin/end each cell's independent nativeSurface for this frame.
	// AVPlayerLayer sits below MyGo's UI canvas and only above WebKit WebViews,
	// so pure UI overlays (brandMenu, drag drop-zones, QR auth card) render
	// cleanly over live video without blanking any playing cell.
	modalBlock := a.settingsOpen || a.upd.dialogOpen || a.hubUI.open ||
		a.picViewer.open || a.liveAuthShowsWebView() || (a.dragTrack.on && !a.split.on)
	for i, cell := range l.cells {
		cell.surface.begin(a.win)
		cell.surface.off = modalBlock || a.liveCellIsOccluded(l, i) || cell.paused && cell.pauseSuspended
	}
	defer func() {
		for i := range l.cells {
			l.cells[i].surface.end()
		}
	}()

	a.liveTick(c)

	hasNativeHole := false
	for i := range l.cells {
		if !l.cells[i].surface.off && nativePlayer(l.cells[i].pl.vp) {
			hasNativeHole = true
			break
		}
	}

	if l.fullscreenRestoresGrid && !a.videoFull() {
		l.maximizedSlot = -1
		l.fullscreenRestoresGrid = false
	}

	a.syncMyLiveDouyin(l)
	root := ui.Box(c.Key("live-root")).Fill()
	l.drag.watch(root)
	if !hasNativeHole {
		root.Background(pal.bg)
	}
	root.Children(func() {
		if wp := l.dyChat; wp != nil && wp.view != nil {
			ui.WebView(c.Key("mylive-dy-chat-web"), wp.view).Absolute().Top(0).Left(0).Size(4, 4).ZIndex(-3)
		}
		if a.enlarged() && a.livePlaying() {
			a.liveStageRow(c, l) // its cells' top bars move the window, as the top bar would
			return
		}
		a.topRight(c)
		ui.Column(c.Key("live-shell")).Fill().Children(func() {
			a.liveTopBar(c, l)
			ui.Box(c).Height(1).Background(pal.hairline)
			ui.Row(c.Key("live-body")).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
				if !l.sidebarCollapsed {
					a.liveSidebar(c, l)
					ui.Box(c).Width(1).Background(pal.hairline)
				}
				a.liveStageRow(c, l)
			})
		})
	})
	if l.drag.settle() {
		c.Invalidate()
	}
}

func (a *app) liveTopBar(c *ui.Context, l *liveApp) {
	// The buttons at the right (topRight: 账号, the theme, 置顶, 设置) float over
	// the bar: it ends before them, and in a narrow window the layouts show
	// their icons alone.
	w, _ := a.roomSize(c)
	right := float32(8)
	if a.topRightX > 0 {
		right = max(right, w-a.topRightX+8)
	}
	reset := l.layout != liveLayout1x1 && l.layout.cols() < 3 && (math.Abs(float64(l.colPct-50)) > 0.5 || math.Abs(float64(l.rowPct-50)) > 0.5)
	// Reserve space for the brand, refresh, layouts, danmaku and mute before showing labels.
	labelWidth := float32(959) + onOff(reset, float32(80), 0) + onOff(l.soloSlot >= 0, float32(90), 0)
	iconWidth := float32(601) + onOff(reset, float32(30), 0) + onOff(l.soloSlot >= 0, float32(44), 0)
	if uiEnglish.Load() {
		labelWidth += 120
		iconWidth += 25
	}
	room := w - right - brandBarLeft()
	labels := room >= labelWidth
	layoutPad := onOff(labels, float32(8), 4)
	if uiEnglish.Load() && !labels {
		layoutPad = 2
	}
	ui.Row(c.Key("live-topbar")).Height(topBarHeight).Padding(0, right, 0, brandBarLeft()).Gap(onOff(labels, float32(8), onOff(room < iconWidth, float32(2), 4))).Clip().
		AlignItems(ui.Center).Background(pal.bg).DragWindow().Children(func() {
		// Search lives in the sidebar. Do not cap these controls to make room for a search field.
		ui.Row(c.Key("live-top-left")).Gap(4).AlignItems(ui.Center).Shrink(0).Children(func() {
			a.brandSwitcher(c)

			sbLbl := onOff(l.sidebarCollapsed, "展开订阅栏", "收起订阅栏")
			sbBtn := ui.ButtonBase(c.Key("live-toggle-sidebar")).Size(30, 30).Radius(8).Center().
				FocusRing(false).Label(tl(sbLbl)).Tooltip(tl(sbLbl))
			if !l.sidebarCollapsed || sbBtn.Hovered() {
				sbBtn.Background(onOff(sbBtn.Hovered(), pal.hover, pal.pillBg))
			}
			sbBtn.Children(func() {
				ui.Icon(c, iconSidebar).Size(15, 15).TextColor(onOff(!l.sidebarCollapsed, pal.accent, pal.muted))
			})
			if sbBtn.Clicked() {
				l.sidebarCollapsed = !l.sidebarCollapsed
				l.bookmarks.menu = nil
			}
		})

		a.liveHallButton(c, l, labels)

		if room < iconWidth {
			a.liveLayoutMenu(c, l)
		} else {
			a.liveLayoutStrip(c, l, labels, layoutPad)
		}

		if reset {
			rstBtn := ui.ButtonBase(c.Key("live-ratio-reset")).Height(28).PaddingX(onOff(labels, float32(9), 6)).Radius(7).Center().
				FocusRing(false).Background(pal.pillBg).Border(1, pal.pillBorder).
				Label(tl("均分比例")).Tooltip(tl("还原分屏比例为 50% (也可双击分隔条)"))
			rstBtn.Children(func() {
				if labels {
					ui.Text(c, tl("均分比例")).FontSize(11.5).TextColor(pal.text).SingleLine()
				} else {
					ui.Icon(c, iconRefresh).Size(14, 14).TextColor(pal.text)
				}
			})
			if rstBtn.Clicked() {
				l.resetSplitRatios()
			}
		}

		if l.soloSlot >= 0 {
			soloPill := ui.ButtonBase(c.Key("live-solo-clear")).Row().Height(28).PaddingX(onOff(labels, float32(10), 6)).Gap(5).Radius(14).
				AlignItems(ui.Center).FocusRing(false).
				Background(pal.accent.Alpha(0.18)).Border(1, pal.accent.Alpha(0.55)).
				Label(tl("退出独听"))
			soloPill.Children(func() {
				ui.Icon(c, iconHeadphones).Size(13, 13).TextColor(pal.accent)
				label := onOff(labels, fmt.Sprintf("独听 #%d", l.soloSlot+1), strconv.Itoa(l.soloSlot+1))
				ui.Text(c, tl(label)).FontSize(11.5).FontWeight(boldWeight(700)).TextColor(pal.accent).SingleLine()
			})
			if soloPill.Clicked() {
				l.soloSlot = -1
				a.liveApplyVolume()
			}
		}

		ui.Row(c.Key("live-dm-controls")).Height(32).PaddingX(2).Radius(9).AlignItems(ui.Center).Background(pal.pillBg).Border(1, pal.pillBorder).Children(func() {
			toggle := ui.ButtonBase(c.Key("live-dm-all")).Row().Height(24).Radius(6).PaddingX(onOff(labels, float32(7), 4)).Gap(5).AlignItems(ui.Center).
				Role(ui.RoleSwitch).Checked(l.danmakuOn).Label(tl("全部弹幕")).Tooltip(tl("全部弹幕"))
			if l.danmakuOn {
				toggle.Background(liveSelectedSurface())
			} else if toggle.Hovered() {
				toggle.Background(pal.hover)
			}
			toggle.Children(func() {
				if labels {
					ui.Box(c).Width(23).Height(13).Radius(7).Background(onOff(l.danmakuOn, ui.Hex("#008560"), pal.faint)).Children(func() {
						ui.Box(c).Absolute().Top(2).Left(onOff(l.danmakuOn, float32(12), 2)).Size(9, 9).Radius(5).Background(white)
					})
				}
				ui.Text(c, tl(onOff(labels, "全部弹幕", onOff(uiEnglish.Load(), "DM", "弹")))).FontSize(11.5).FontWeight(boldWeight(600)).TextColor(onOff(l.danmakuOn, liveRailInk(), pal.muted)).SingleLine()
			})
			if toggle.Clicked() {
				a.liveSetAllDanmaku(!l.danmakuOn)
			}
			settings := iconButton(c.Key("live-top-dm-set"), iconSettings, 14, onOff(l.dmSettingsOpen, liveRailInk(), pal.muted), "弹幕设置").Tooltip(tl("弹幕设置"))
			if settings.Clicked() {
				l.dmSettingsOpen = !l.dmSettingsOpen
			}
			a.barMenu(c, "live-top-dm-set-menu", settings, &l.dmSettingsOpen, 268, func() { a.danmakuSettingsPanel(c, "live-top-dm-set", &l.dmSettingsOpen) })
		})

		gmLbl := onOff(l.globalMuted, "取消全局静音", "全局静音")
		gmBtn := ui.ButtonBase(c.Key("live-global-mute")).Size(30, 30).Radius(8).Center().FocusRing(false).
			Background(onOff(l.globalMuted, douyinAccent.Alpha(0.18), pal.pillBg)).
			Border(1, onOff(l.globalMuted, douyinAccent.Alpha(0.5), pal.pillBorder)).
			Label(tl(gmLbl)).Tooltip(tl(gmLbl))
		gmBtn.Children(func() {
			ui.Icon(c, onOff(l.globalMuted, iconMuted, iconVolume)).Size(14, 14).
				TextColor(onOff(l.globalMuted, douyinAccent, pal.text))
		})
		if gmBtn.Clicked() {
			l.globalMuted = !l.globalMuted
			a.liveApplyVolume()
		}
	})
}

func (a *app) liveLayoutStrip(c *ui.Context, l *liveApp, labels bool, layoutPad float32) {
	ui.Row(c.Key("live-layout-group")).Height(32).Padding(3).Gap(2).Radius(9).AlignItems(ui.Center).
		Background(pal.pillBg).Border(1, pal.pillBorder).Children(func() {
		for _, ly := range allLiveLayouts {
			mode := ly
			active := l.layout == mode
			btn := ui.ButtonBase(c.Key("live-ly:" + string(mode))).Row().Height(24).PaddingX(layoutPad).Gap(4).Radius(6).
				AlignItems(ui.Center).FocusRing(false).Label(tl(string(mode))).Tooltip(tl(string(mode) + " · " + mode.description()))
			switch {
			case active:
				btn.Background(liveSelectedSurface())
			case btn.Hovered():
				btn.Background(pal.hover)
			}
			btn.Children(func() {
				ui.Icon(c, liveLayoutIcon(mode)).Size(14, 14).TextColor(onOff(active, liveRailInk(), pal.muted))
				if labels {
					ui.Text(c, tl(string(mode))).FontSize(11.5).FontWeight(boldWeight(onOff(active, 700, 500))).
						TextColor(onOff(active, liveRailInk(), pal.text)).SingleLine()
				}
			})
			if btn.Clicked() {
				a.liveSetLayout(mode)
			}
		}
	})
}

// liveLayoutMenu is the layouts in a window too narrow for their strip.
func (a *app) liveLayoutMenu(c *ui.Context, l *liveApp) {
	btn := ui.ButtonBase(c.Key("live-layout-menu")).Row().Height(30).PaddingX(8).Gap(4).Radius(8).AlignItems(ui.Center).
		FocusRing(false).Border(1, pal.pillBorder).Label(tl("选择宫格")).Tooltip(tl("选择宫格"))
	btn.Background(onOff(btn.Hovered(), pal.pillHoverBg, pal.pillBg)).Children(func() {
		ui.Icon(c, liveLayoutIcon(l.layout)).Size(14, 14).TextColor(liveRailInk())
		ui.Icon(c, iconChevronDown).Size(10, 10).TextColor(pal.muted)
	})
	btn.PopoverMenuButton(func(m *ui.Menu) {
		for _, ly := range allLiveLayouts {
			if m.Item(tl(ly.description())).Radio(l.layout == ly).Chosen() {
				a.liveSetLayout(ly)
			}
		}
	})
}

func (a *app) liveStageRow(c *ui.Context, l *liveApp) {
	immersive := a.enlarged() && a.livePlaying()
	pad := onOff(immersive, float32(0), 6)
	gap := onOff(immersive && !l.chatOpen, float32(0), 6)
	ui.Row(c.Key("live-stage-row")).Grow(1).MinWidth(0).MinHeight(0).Padding(pad).Gap(gap).AlignItems(ui.Stretch).Children(func() {
		wrap := ui.Box(c.Key("live-grid-wrap")).Grow(1).MinWidth(0).MinHeight(0)
		wrap.Children(func() {
			if l.hall.open && !immersive {
				a.liveHallView(c, l)
			} else {
				a.liveGridStage(c, l)
			}
			if l.drag.on {
				a.liveStageDropZones(c, l)
			}
			if immersive {
				a.liveSwitchDrawer(c, l, wrap)
			} else {
				l.drawer.open = false
			}
		})

		if l.chatOpen {
			a.liveCellChat(c, l, l.cells[l.focusedPlaySlot()], func() { l.chatOpen = false })
		}
	})
}

func (a *app) liveCellChat(c *ui.Context, l *liveApp, cell *liveCell, closeChat func()) {
	slotIdx := cell.idx
	canSend := !a.liveAnonymous && l.canSendChat(cell)
	readOnly := "当前未打开直播间"
	status, empty, waiting, placeholder := cell.wsStatusTxt, "", "", ""
	var signIn func()
	actionLabel := "去登录"
	var translateCell *liveCell
	if cell.hasRoom() && !cell.supportsDanmaku() {
		// The drawer can stay open when focus moves from another pane.
		status, empty, readOnly = "弹幕不可用", "此平台暂不支持弹幕", ""
	} else if cell.hasRoom() {
		translateCell = cell
		if !canSend {
			readOnly, signIn = a.liveChatReadOnly(l, cell)
		}
		if a.liveAnonymous {
			readOnly, signIn = "匿名观看时弹幕只读", nil
		} else if cell.platform == livepkg.PlatformYouTube {
			readOnly = "YouTube 聊天只读，可实时接收消息"
			signIn = func() { a.liveOpenBrowser(cell) }
			actionLabel = "在浏览器中观看"
			if cell.wsStatusTxt == "此直播未开放聊天" || cell.wsStatusTxt == "YouTube 聊天暂不可用" {
				empty = cell.wsStatusTxt
			}
		} else if cell.platform == livepkg.PlatformPandaLive {
			placeholder = fmt.Sprintf("普通文字，最多 %d 字", pandalive.MaxChatRunes)
			waiting = "已订阅，等待直播间发言…"
			if cell.plan.PandaReplay {
				waiting = "当前是录播，仅显示本次加入后的实时发言"
			} else if pandalive.ReplayHint(cell.title) != "" {
				waiting = "疑似录播，仅显示本次加入后的实时发言"
			}
			if status == pandaAwaitingChatStatus {
				empty = "等待 PandaLive 确认订阅或推送弹幕…"
			}
		}
	}
	title := "直播互动"
	if cell.owner == nil && cell.hasRoom() {
		title = fmt.Sprintf("#%d %s", slotIdx+1, firstNonEmptyStr(cell.anchor, cell.displayTitle()))
	}
	// #1–#9 put the chat on another cell, where more than one plays.
	var tabs func()
	if rooms := l.visibleRoomSlots(); cell.owner == nil && len(rooms) > 1 {
		tabs = func() {
			ui.Row(c.Key("mylive-chat-tabs")).Height(34).PaddingX(12).Gap(6).AlignItems(ui.Center).Children(func() {
				for _, i := range rooms {
					on := i == slotIdx
					t := ui.ButtonBase(c.Key(fmt.Sprintf("mylive-chat-tab-%d", i))).Row().Height(24).PaddingX(8).Gap(5).Radius(12).
						AlignItems(ui.Center).FocusRing(false).Shrink(1).MinWidth(0).
						Background(onOff(on, pal.accent.Alpha(0.18), pal.pillBg)).Border(1, onOff(on, pal.accent.Alpha(0.55), pal.pillBorder)).
						Label(tl(fmt.Sprintf("互动切到画面 %d", i+1))).Tooltip(rawStr(l.cells[i].displayTitle()))
					t.Children(func() {
						if len(rooms) <= 5 { // more fit by their number alone
							livePlatformBadge(c, l.cells[i].platform, 14)
						}
						ui.Text(c, strconv.Itoa(i+1)).FontSize(11.5).FontWeight(boldWeight(700)).TextColor(onOff(on, pal.accent, pal.text)).SingleLine()
					})
					if t.Clicked() {
						l.focusedSlot = i
					}
				}
			})
		}
	}
	a.liveChatDrawer(c, liveChatDrawerSpec{
		SubHeader: tabs, Images: l.img,
		TranslateCell:       translateCell,
		ReadOnlyAction:      signIn,
		ReadOnlyActionLabel: actionLabel,
		Key:                 fmt.Sprintf("mylive-chat-%d", slotIdx),
		Width:               304,
		Platform:            cell.platform,
		Title:               title,
		Connected:           cell.wsOnline,
		StatusText:          status,
		EmptyConnectingText: empty,
		EmptyOnlineText:     waiting,
		OnClose:             closeChat,
		List:                &cell.chatList,
		Items:               cell.messages,
		CanSend:             func() bool { return canSend },
		OnSend:              func() { a.liveSendDanmakuForCell(cell) },
		Draft:               &cell.chatDraft,
		Input:               &cell.chatBox,
		Sending:             cell.chatSending,
		Placeholder:         placeholder,
		ReadOnlyHint:        readOnly,
	})
}

// liveChatReadOnly is what the chat drawer says while a room's chat can't
// send, and the sign-in it offers for it.
func (a *app) liveChatReadOnly(l *liveApp, cell *liveCell) (string, func()) {
	name := livePlatformLabel(cell.platform)
	signIn := func() { a.liveCellLogin(cell) }
	switch {
	case cell.platform == livepkg.PlatformTwitch:
		return "Twitch 弹幕只能查看，暂不支持发送", nil
	case cell.platform == livepkg.PlatformPandaLive:
		switch {
		case l.pandaChecking():
			return "正在检查 PandaLive 账号…", nil
		case l.pandaRemote.enabled && l.pandaRemote.failed:
			return "请检查服务器账号", signIn
		case !a.livePlatformLoggedIn(l, cell.platform):
			if l.pandaRemote.enabled {
				return "请在服务器授权 PandaLive", signIn
			}
			return "登录 PandaLive 后可发言", signIn
		case cell.state == livepkg.StateOffline:
			return "开播后可发言", nil
		case !cell.wsOnline && cell.wsStatusTxt != pandaAwaitingChatStatus:
			return "等待弹幕连接后发言", nil
		case l.pandaRemote.enabled:
			return "仅可查看，请检查服务器版本或发言权限", nil
		default:
			return "当前直播间暂不允许发言", nil
		}
	case cell.platform == livepkg.PlatformKick:
		return "Kick 弹幕只能查看，暂不支持发送", nil
	case cell.platform == livepkg.PlatformSOOP:
		return "SOOP 弹幕只能查看，暂不支持发送", nil
	case !a.livePlatformLoggedIn(l, cell.platform):
		return "登录" + name + "账号后可直接发送弹幕", signIn
	default: // signed in, without what its chat needs
		return "当前" + name + "登录缺少发言凭证，重新登录后可发送弹幕", signIn
	}
}

// liveChatSendError words why a send failed, as the toast says it.
func liveChatSendError(p livepkg.Platform, err error) string {
	name := livePlatformLabel(p)
	var rej *livepkg.ChatRejected
	switch {
	case errors.Is(err, livepkg.ErrChatSignedOut):
		return "请先登录" + name + "账号再发送弹幕"
	case errors.Is(err, livepkg.ErrChatLoginExpired):
		return name + "登录已失效，请重新登录后再发送"
	case errors.Is(err, livepkg.ErrChatNoReceipt):
		return name + "没有确认这条弹幕，可能未发出"
	case errors.As(err, &rej) && rej.Msg != "":
		return name + "未发出这条弹幕：" + rej.Msg
	case errors.As(err, &rej):
		return fmt.Sprintf("%s未发出这条弹幕（代码 %d），可能被禁言或发言太快", name, rej.Code)
	case errors.Is(err, context.DeadlineExceeded):
		return "发送弹幕超时，请检查网络后重试"
	}
	return "发送弹幕失败：" + err.Error()
}

func (a *app) liveCellLogin(cell *liveCell) {
	if cell.platform == livepkg.PlatformYouTube {
		a.liveOpenBrowser(cell)
		return
	}
	if cell.owner != nil {
		a.switchMode(modeLive)
		a.showMain()
	}
	a.liveOpenAuthDialog(cell.platform)
}

func (a *app) liveGridStage(c *ui.Context, l *liveApp) {
	a.liveSettleCellMove(l)
	a.liveSettleAISub(l)
	if l.layout == liveLayout1x1 && !l.cells[0].hasRoom() && l.platformFilter == livepkg.PlatformPandaLive {
		a.livePandaGallery(c, l)
		return
	}
	vis := l.layout.visibleCount()
	l.colPct = clampLivePct(l.colPct)
	l.rowPct = clampLivePct(l.rowPct)

	if l.maximizedSlot >= 0 && l.maximizedSlot < vis {
		a.liveCellPane(c, l, l.maximizedSlot)
		return
	}

	roomW, roomH := a.roomSize(c)
	stageW := max(300, roomW-onOff(l.sidebarCollapsed, float32(0), 289)-onOff(l.chatOpen, float32(314), 0))
	stageH := max(240, roomH-topBarHeight)
	colLimits := ui.SplitLimits{FirstMin: stageW * 0.2, SecondMin: stageW * 0.2}
	rowLimits := ui.SplitLimits{FirstMin: stageH * 0.2, SecondMin: stageH * 0.2}

	cellFn := func(idx int) func() {
		return func() { a.liveCellPane(c, l, idx) }
	}

	switch l.layout {
	case liveLayout1x2:
		ui.SplitPercent(c.Key("live-split-1x2"), &l.colPct, cellFn(0), cellFn(1)).
			SplitReset(50).SplitLimits(colLimits).Label(tl("左右分屏分隔条")).Fill()
		l.colPct = clampLivePct(l.colPct)

	case liveLayout2x1:
		ui.SplitVerticalPercent(c.Key("live-split-2x1"), &l.rowPct, cellFn(0), cellFn(1)).
			SplitReset(50).SplitLimits(rowLimits).Label(tl("上下分屏分隔条")).Fill()
		l.rowPct = clampLivePct(l.rowPct)

	case liveLayout1Plus2:
		rightStack := func() {
			ui.SplitVerticalPercent(c.Key("live-split-1p2-row"), &l.rowPct, cellFn(1), cellFn(2)).
				SplitReset(50).SplitLimits(rowLimits).Label(tl("副屏上下分隔条")).Fill()
		}
		ui.SplitPercent(c.Key("live-split-1p2-col"), &l.colPct, cellFn(0), rightStack).
			SplitReset(50).SplitLimits(colLimits).Label(tl("主副屏左右分隔条")).Fill()
		l.colPct = clampLivePct(l.colPct)
		l.rowPct = clampLivePct(l.rowPct)

	case liveLayout2x2:
		topRow := func() {
			ui.SplitPercent(c.Key("live-split-2x2-top"), &l.colPct, cellFn(0), cellFn(1)).
				SplitReset(50).SplitLimits(colLimits).Label(tl("上方左右分隔条")).Fill()
		}
		botRow := func() {
			ui.SplitPercent(c.Key("live-split-2x2-bot"), &l.colPct, cellFn(2), cellFn(3)).
				SplitReset(50).SplitLimits(colLimits).Label(tl("下方左右分隔条")).Fill()
		}
		ui.SplitVerticalPercent(c.Key("live-split-2x2-row"), &l.rowPct, topRow, botRow).
			SplitReset(50).SplitLimits(rowLimits).Label(tl("上下行分隔条")).Fill()
		l.colPct = clampLivePct(l.colPct)
		l.rowPct = clampLivePct(l.rowPct)

	case liveLayout2x3, liveLayout3x3:
		cols := l.layout.cols()
		ui.Column(c.Key("live-grid-" + string(l.layout))).Fill().Gap(4).AlignItems(ui.Stretch).Children(func() {
			for first := 0; first < vis; first += cols {
				ui.Row(c.Key(fmt.Sprintf("live-grid-row-%d", first))).Height(0).Grow(1).Gap(4).AlignItems(ui.Stretch).Children(func() {
					for i := first; i < first+cols; i++ {
						ui.Box(c.Key(fmt.Sprintf("live-grid-cell-%d", i))).Width(0).Grow(1).Children(cellFn(i))
					}
				})
			}
		})

	default:
		a.liveCellPane(c, l, 0)
	}
}

// liveCellDrag is a room dragged by its picture to another pane (#1915).
type liveCellDrag struct{ cell *liveCell }

// liveCellDragLayer is the picture of a pane: a click on it focuses the pane,
// a drag, in a grid of several, takes its room to another.
func (a *app) liveCellDragLayer(c *ui.Context, l *liveApp, cell *liveCell, paneKey string, input func(ui.InputEvent) bool) {
	movable := l.layout.visibleCount() > 1 && l.maximizedSlot < 0 && !cell.zoom.zoomed()
	layer := ui.Box(c.Key(paneKey + "-picture")).Absolute().Top(0).Left(0).Right(0).Bottom(0)
	if !movable {
		layer.HandleInput(input)
		return
	}
	press := ui.Local(layer, "press", func() livePress { return livePress{} })
	layer.Drag(liveCellDrag{cell}).HandleInput(func(ev ui.InputEvent) bool {
		if ev.Kind == ui.InputPointerDown && press.dragged {
			press.dragged, ev.Clicks = false, 1 // no second click of the drag
		}
		if ev.Button == 0 && ev.Clicks < 2 {
			switch ev.Kind {
			case ui.InputPointerDown:
				// The release focuses the pane: a drag brings none.
				press.x, press.y = ev.X, ev.Y
				return true
			case ui.InputPointerUp:
				if !ev.Canceled {
					l.focusCell(cell)
				}
				return true
			}
		}
		return input(ev)
	})
	if !layer.Dragging() {
		return
	}
	press.dragged = true
	layer.Cursor(ui.CursorGrabbing)
	name := firstNonEmptyStr(cell.anchor, cell.title, cell.roomID)
	layer.Children(func() { // follows the pointer
		ui.Row(c.Key(paneKey + "-drag-chip")).Absolute().Left(press.x + 14).Top(press.y + 12).Height(30).MaxWidth(220).PaddingX(10).Gap(6).
			Radius(8).AlignItems(ui.Center).Background(pal.accent).Children(func() {
			ui.Icon(c, iconSwap).Size(13, 13).TextColor(white)
			rawText(c, fmt.Sprintf("#%d %s", cell.idx+1, name)).FontSize(12.5).FontWeight(boldWeight(600)).TextColor(white).SingleLine().Shrink(1).MinWidth(0)
		})
	})
	ui.Column(c.Key(paneKey + "-drag-from")).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().PassThrough().ZIndex(5).
		Background(ui.RGBA(8, 10, 16, 0.97)).Children(func() {
		ui.Text(c, tl("拖到另一格互换位置")).FontSize(12.5).TextColor(ui.RGBA(255, 255, 255, 0.72)).PassThrough()
	})
}

// liveCellDropTarget has a pane take a room dragged by its picture. The swap
// waits for the next frame: this one may have drawn the other pane already.
func (a *app) liveCellDropTarget(c *ui.Context, l *liveApp, pane ui.Element, slotIdx int) (over bool) {
	d, over := ui.DragOver[liveCellDrag](pane)
	if got, ok := ui.Drop[liveCellDrag](pane); ok && got.cell.idx != slotIdx {
		l.moveCell, l.moveTo = got.cell, slotIdx
		c.Invalidate()
	}
	return over && d.cell.idx != slotIdx
}

// liveSettleCellMove puts the room dropped on a pane there, and what that pane
// held in the one it came from. Players, chats and recordings go on.
func (a *app) liveSettleCellMove(l *liveApp) {
	cell := l.moveCell
	l.moveCell = nil
	if cell == nil || cell.owner != nil || !cell.hasRoom() || l.gridCell(cell.idx) != cell {
		return
	}
	l.swapCells(cell.idx, l.moveTo)
	a.liveApplyVolume()
}

func (a *app) liveCellPane(c *ui.Context, l *liveApp, slotIdx int) {
	cell := l.cells[slotIdx]
	vis := l.layout.visibleCount()
	focused := l.focusedSlot == slotIdx
	isMax := l.maximizedSlot == slotIdx
	hasRoom := cell.hasRoom()
	full := a.videoFull()
	inFullScreen := full && hasRoom
	edgeToEdge := (full || a.theater) && (vis == 1 || isMax)

	paneKey := fmt.Sprintf("live-cell-%d", slotIdx)
	pane := ui.Column(c.Key(paneKey)).Fill().Radius(onOff(edgeToEdge, float32(0), 10)).Clip()
	dropHere := a.liveCellDropTarget(c, l, pane, slotIdx)
	if !edgeToEdge {
		if focused && vis > 1 && !isMax { // which cell the keys, 互动 and the list's clicks go to
			pane.Border(1.5, pal.accent.Alpha(0.75))
		} else {
			pane.Border(1, pal.hairline)
		}
	}
	if cell.surface.off || !nativePlayer(cell.pl.vp) {
		pane.Background(pal.raised)
	}

	pane.Children(func() {
		// 1. Cell Header Bar (docked above video normally; floating inside stage in OS fullscreen)
		if !inFullScreen && (hasRoom || vis > 1 || a.theater) {
			head := ui.Row(c.Key(paneKey + "-head")).Height(liveHeadH).PaddingX(8).Gap(liveHeadGap).AlignItems(ui.Center).
				Background(pal.raised).Cursor(ui.CursorPointer)
			if a.theater && !full { // 网页全屏 draws no top bar to move the window by
				head.DragWindow()
				// The window's buttons sit over the cells at its top corners.
				padL, padR := a.windowButtonsInset(c, 8)
				atLeft := slotIdx == 0 || isMax
				atRight := isMax || slotIdx == l.layout.cols()-1
				head.Padding(0, onOff(atRight, padR, 8), 0, onOff(atLeft, padL, 8))
			}
			head.HandleInput(func(ev ui.InputEvent) bool {
				if ev.Kind == ui.InputPointerDown && ev.Button == 0 {
					l.focusedSlot = slotIdx
					if ev.Clicks == 2 && vis > 1 {
						a.liveToggleMaximize(slotIdx)
						return true
					}
				}
				return false
			})
			head.Children(func() {
				a.liveCellHeaderContent(c, l, slotIdx, paneKey, false, head.Bounds().W)
			})

			ui.Box(c).Height(1).Background(pal.hairline)
		}

		if cell.owner == nil && l.cells[slotIdx] == cell {
			a.liveCellStage(c, l, cell, paneKey)
		}
		if dropHere {
			label := fmt.Sprintf("移到 #%d", slotIdx+1)
			if hasRoom {
				label = fmt.Sprintf("与 #%d 互换", slotIdx+1)
			}
			ui.Column(c.Key(paneKey+"-drop")).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Gap(8).PassThrough().ZIndex(20).
				Radius(10).Border(3, pal.accent).Background(pal.accent.Alpha(0.28)).Children(func() {
				ui.Row(c).Height(36).PaddingX(14).Gap(8).Radius(18).AlignItems(ui.Center).Background(ui.RGBA(8, 10, 16, 0.82)).PassThrough().Children(func() {
					ui.Icon(c, iconSwap).Size(15, 15).TextColor(white).PassThrough()
					ui.Text(c, tl(label)).FontSize(14).FontWeight(boldWeight(700)).TextColor(white).SingleLine().PassThrough()
				})
			})
		}
	})
}

func (a *app) liveCellStage(c *ui.Context, l *liveApp, cell *liveCell, paneKey string) {
	slotIdx, hasRoom, lw := cell.idx, cell.hasRoom(), cell.owner
	cell.rotation.show(rotationTarget{item: cell}, cell.pl.vp)
	cell.surface.rotation = &cell.rotation
	inFullScreen := lw == nil && a.videoFull() && hasRoom
	// A bar floats over the picture's top: a cell's in 全屏, a window's title bar (#1874).
	floatHead := inFullScreen || lw != nil && !lw.fullScreen()
	stage := ui.Box(c.Key(paneKey + "-stage")).Grow(1).MinHeight(0).Clip()
	bounds := stage.Bounds()
	// A click focuses the cell, not pausing it; a double click toggles
	// fullscreen (1x1 or already fullscreen) or maximizes in multi-cell
	// grid; the wheel turns its sound. Ctrl/Cmd+Wheel and a pinch zoom the
	// picture, as on Douyin's stage, and zoomed in, a drag moves it (#933).
	zoom := &cell.zoom
	input := func(ev ui.InputEvent) bool {
		if a.windowWheel(ev) {
			return true
		}
		if z := zoom.level(); hasRoom {
			if next, ok := wheelZoom(ev, z); ok {
				if next != z {
					zoom.zoomTo(next)
					a.toast = zoomToast(zoom.level())
				}
				return true
			}
		}
		// A room's own window is its picture alone: it has no 网页全屏.
		var theater func()
		if lw == nil {
			theater = func() {
				l.focusCell(cell)
				a.liveToggleTheater()
			}
		}
		if overPicture := ev.Y < bounds.H-liveCellBarHeight && !(floatHead && ev.Y <= 48); hasRoom && overPicture &&
			a.pictureClickInput(ev, func() {
				if lw != nil {
					lw.toggleFullScreen()
				} else {
					a.liveToggleFullScreen(slotIdx)
				}
			}, theater) {
			return true
		}
		if ev.Kind == ui.InputPointerDown && ev.Button == 0 {
			l.focusCell(cell)
			// A second click on a control belongs to that button.
			if ev.Clicks == 2 && hasRoom && ev.Y < bounds.H-liveCellBarHeight && (lw == nil || !floatHead || ev.Y > 48) {
				zoom.dragging = false
				if lw != nil {
					lw.toggleFullScreen()
				} else if a.videoFull() || l.layout.visibleCount() == 1 {
					a.liveToggleFullScreen(slotIdx)
				} else {
					a.liveToggleMaximize(slotIdx)
				}
				return true
			}
			overControls := ev.Y >= bounds.H-liveCellBarHeight || floatHead && ev.Y <= 48
			if hasRoom && zoom.zoomed() && !overControls {
				zoom.dragX, zoom.dragY, zoom.dragging = ev.X, ev.Y, true
				return true
			}
		}
		if zoom.dragging && ev.Button == 0 {
			switch ev.Kind {
			case ui.InputPointerMove, ui.InputPointerUp:
				if !ev.Canceled {
					zoom.pan(ev.X-zoom.dragX, ev.Y-zoom.dragY)
				}
				zoom.dragX, zoom.dragY = ev.X, ev.Y
				zoom.dragging = ev.Kind == ui.InputPointerMove
				return true
			}
		}
		if d, ok := a.wheelVolume(ev); ok && hasRoom {
			a.liveNudgeVolumeForCell(cell, d)
			return true
		}
		return false
	}
	stage.HandleInput(input)
	if hasRoom && zoom.zoomed() {
		stage.Cursor(onOff(zoom.dragging, ui.CursorGrabbing, ui.CursorGrab))
	}
	if lw != nil {
		stage.ContextMenu(lw.menu)
	} else if hasRoom {
		stage.ContextMenu(func(m *ui.Menu) { a.liveCellMenu(m, slotIdx) })
	}
	if cell.owner != lw || cell.idx != slotIdx || hasRoom && !cell.hasRoom() {
		return // The menu moved or closed this room.
	}
	px, py, over := stage.PointerPosition()
	overTop := over && bounds.H > 0 && py <= 48
	overBar := over && bounds.H > 0 && py >= bounds.H-52
	saveOpen := l.bookmarks.menu != nil && l.bookmarks.menu.key == pandaSaveKey(paneKey, cell.roomID)
	pinned := cell.paused || cell.menuOpen != "" || saveOpen || overBar || (floatHead && overTop) || cell.state == livepkg.StateOffline
	wantControls, hideIn := cell.hud.want(c.Now(), px, py, over, pinned)
	if hideIn > 0 {
		c.After(hideIn)
	}
	alpha := stage.AnimateTo("live-ctrl-alpha", onOff(wantControls, float32(1), float32(0)), ui.Animation{Duration: 200 * time.Millisecond})
	headShown := floatHead && (alpha > 0.01 || wantControls)
	if lw != nil {
		lw.syncButtons(wantControls)
	}
	pipSlot, _ := a.livePipCell()
	inPip := lw == nil && hasRoom && pipSlot == slotIdx

	stageBg := pal.bg
	if hasRoom {
		stageBg = ui.RGB(10, 12, 18)
	}
	stage.Children(func() {
		cell.surface.background(c, stageBg)

		if !hasRoom {
			a.liveEmptyCellStage(c, l, slotIdx, bounds.W, bounds.H)
			return
		}

		if inPip { // playing in 小窗: its cover here, and a way back
			var cover *ui.Bitmap
			if cell.coverURL != "" && l.img != nil {
				cover = l.img.getSized(cell.coverURL, coverEdge)
			}
			a.inPip(c, cover)
			return
		}
		if cell.pl.vp != nil {
			fit := onOff(cell.isCover(), ui.Cover, ui.Contain)
			if zoom.zoomed() {
				renderScaledVideoWithPan(c, &cell.surface, cell.pl.vp, fit, zoom.zoom, &zoom.panX, &zoom.panY, stage, 0)
			} else {
				cell.surface.video(c, cell.pl.vp, cell.isCover(), stage, 0).Fill().Fit(fit)
			}
		} else if cell.state == livepkg.StateLive && !cell.loading && cell.errMsg == "" && !cell.paused {
			// Rich broadcast stage backdrop when live plan succeeded without an attached OS decoder (e.g. headless render).
			pCol := livePlatformColor(cell.platform)
			ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).
				Gradient(pCol.Alpha(0.22), ui.RGBA(8, 10, 16, 0.92), 145)
		}
		ready := videoPictureReady(cell.pl.vp)
		showCover := !ready || cell.pauseSuspended || cell.state == livepkg.StateOffline
		if showCover && cell.coverURL != "" && l.img != nil {
			if bmp := l.img.getSized(cell.coverURL, coverEdge); bmp != nil {
				alpha := float32(0.55)
				if cell.pl.vp != nil && !cell.paused && !cell.loading && cell.state == livepkg.StateLive {
					alpha = 0.94
				}
				ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).Opacity(alpha)
			}
		}
		// The picture under every control: a press here is on none of them, so
		// a drag of it can move the window (#1914) or the room to another
		// pane (#1915).
		if lw == nil {
			a.liveCellDragLayer(c, l, cell, paneKey, input)
		} else {
			ui.Box(c.Key(paneKey + "-picture")).Absolute().Top(0).Left(0).Right(0).Bottom(0).HandleInput(func(ev ui.InputEvent) bool {
				if ev.Kind == ui.InputPointerDown && ev.Clicks == 2 && lw.press.dragged {
					ev.Clicks = 1 // the press before moved the window
				}
				return input(ev) || lw.pictureDrag(ev)
			})
		}
		waitingPicture := cell.pl.vp != nil && !cell.paused && cell.errMsg == "" && cell.state != livepkg.StateOffline && !ready
		// Flying colored danmaku overlay
		if l.showsDanmaku(cell) && cell.state != livepkg.StateOffline && !cell.paused {
			// Leave the first lane below the LIVE badge and fullscreen header,
			// keeping it steady as the controls fade in and out.
			inset := onOff(inFullScreen, float32(58), 20)
			if len(cell.sc.Visible(a.clockNow())) > 0 {
				inset += 32 // 26px Super Chat preview plus separation
			}
			layer := ui.Box(c.Key(paneKey + "-dm-wrap")).Absolute().Top(inset).Left(0).Right(0).Bottom(0).PassThrough()
			a.liveTranslateBullets(c, layer, cell)
			layer.Children(func() {
				a.danmakuLayer(c, paneKey+"-dm", true, func(w, h float32, late time.Duration, pt dmPointer) ([]dmFlying, time.Duration) {
					return a.liveCellFly(cell, w, h, late, pt)
				})
			})
		}

		// Top-left LIVE status & category overlay pill: a paused or
		// offline one stays, LIVE goes with the bar.
		badgeTop, badgeLeft := onOff(headShown, float32(46), 8), float32(8)
		if lw != nil && headShown {
			badgeTop = liveWindowBarH + 4
		} else if lw != nil {
			badgeLeft += c.TitleBar().Left // macOS keeps its window buttons there
		}
		badge := ui.Row(c.Key(paneKey + "-badge")).Absolute().Top(badgeTop).Left(badgeLeft).Gap(6).AlignItems(ui.Center).ZIndex(1)
		if cell.recording == nil && cell.state != livepkg.StateOffline && !cell.paused {
			badge.Opacity(alpha)
		}
		badge.Children(func() {
			if cell.recording != nil || (wantControls && cell.state != livepkg.StateOffline && cell.activeURL != "") {
				a.liveRecordButton(c, l, cell, paneKey)
				if !wantControls {
					return
				}
			}
			if cell.platform == livepkg.PlatformPandaLive && (cell.pandaPrompt || cell.pandaAdmission != nil || cell.loading) {
				return
			}
			switch {
			case cell.state == livepkg.StateOffline:
				ui.Row(c).Height(20).PaddingX(7).Radius(4).AlignItems(ui.Center).Background(ui.RGBA(0, 0, 0, 0.68)).Children(func() {
					ui.Text(c, tl("未开播")).FontSize(10.5).FontWeight(boldWeight(600)).TextColor(ui.RGBA(255, 255, 255, 0.8)).SingleLine()
				})
			case cell.paused:
				ui.Row(c).Height(20).PaddingX(7).Radius(4).AlignItems(ui.Center).Background(ui.RGBA(0, 0, 0, 0.68)).Children(func() {
					txt := onOff(cell.pauseSuspended, "已暂停 · 省流待机", "已暂停")
					ui.Text(c, tl(txt)).FontSize(10.5).FontWeight(boldWeight(600)).TextColor(white).SingleLine()
				})
			default:
				liveTxt := "LIVE"
				if cell.platform == livepkg.PlatformPandaLive {
					if cell.plan.PandaReplay {
						liveTxt = tl("录播")
					} else if pandalive.ReplayHint(cell.title) != "" {
						liveTxt = tl("疑似录播")
					}
				}
				if cell.platform != livepkg.PlatformBili && cell.fallbackStage == 1 {
					liveTxt += " · H.264"
				} else if cell.activeProto != "" {
					liveTxt += " · " + cell.activeProto
				}
				ui.Row(c).Height(20).PaddingX(7).Gap(4).Radius(4).AlignItems(ui.Center).Background(livePlatformColor(cell.platform)).Children(func() {
					ui.Box(c).Size(5, 5).Radius(2.5).Background(white)
					rawText(c, liveTxt).FontSize(9.5).FontWeight(boldWeight(800)).TextColor(white).SingleLine()
				})
			}
			if lw != nil && lw.fullScreen() && cell.plan.IsAdult {
				pandaAgeBadge(c)
			}
			if cell.delaySec > 0 && cell.state != livepkg.StateOffline {
				delayLabel := fmt.Sprintf("+%ds", cell.delaySec)
				if s, ok := cell.pl.vp.(*streamPlayer); ok && s.isDelayBuffering() {
					delayLabel = tl(fmt.Sprintf("延迟缓冲 +%ds", cell.delaySec))
				}
				ui.Row(c).Height(20).PaddingX(7).Radius(4).AlignItems(ui.Center).Background(pal.accent.Alpha(0.82)).Children(func() {
					rawText(c, delayLabel).FontSize(10.5).FontWeight(boldWeight(700)).TextColor(white).SingleLine()
				})
			}
			// Small tiles still have the full decoder name on the play button.
			if alpha > 0.01 && ready && !cell.paused && !cell.loading && cell.state == livepkg.StateLive && bounds.W >= 340 {
				if decoder := playerDecoder(cell.pl.vp); decoder != "" {
					ui.Row(c).Height(20).PaddingX(7).Radius(4).AlignItems(ui.Center).Background(ui.RGBA(0, 0, 0, 0.68)).Children(func() {
						rawText(c, decoderLabel(decoder)).FontSize(10.5).FontWeight(500).TextColor(white).SingleLine()
					})
				}
			}
			if cell.category != "" {
				ui.Row(c).Height(20).PaddingX(7).Radius(4).AlignItems(ui.Center).Background(ui.RGBA(0, 0, 0, 0.55)).Children(func() {
					rawText(c, cell.category).FontSize(10.5).TextColor(ui.RGBA(255, 255, 255, 0.9)).SingleLine()
				})
			}
		})

		// Floating SuperChat overlay pill / expandable card panel (hidden when 0 active SCs).
		a.liveCellSuperChatOverlay(c, l, cell, paneKey, headShown, bounds.W, bounds.H)

		// Center state overlays: Loading / Offline / Error / Paused Resume Button
		switch {
		case cell.loading || waitingPicture:
			msg := onOff(cell.loading, "正在连接纯净直连流…", "正在缓冲直播画面…")
			if cell.pandaConfirming {
				msg = "正在确认入场，请勿重复操作…"
			}
			ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Gap(8).PassThrough().Children(func() {
				ui.Spinner(c).Size(24, 24).TextColor(white).Label(tl("正在连接直播流"))
				ui.Text(c, tl(msg)).FontSize(12).TextColor(ui.RGBA(255, 255, 255, 0.86))
			})
		case cell.pandaAdmission != nil:
			a.livePandaAdmissionForm(c, l, cell, paneKey)
		case cell.pandaPrompt:
			a.livePandaPasswordForm(c, l, cell, paneKey)
		case cell.state == livepkg.StateOffline:
			ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Gap(8).Padding(16).PassThrough().Children(func() {
				ui.Text(c, tl("主播当前未开播")).FontSize(14).FontWeight(boldWeight(600)).TextColor(white).PassThrough()
				if cell.platform == livepkg.PlatformYouTube && ui.Button(c.Key(paneKey+"-offline-browser"), tl("在浏览器中观看")).Clicked() {
					a.liveOpenBrowser(cell)
				}
				if ui.Button(c.Key(paneKey+"-check-again"), tl("重新检测")).Clicked() {
					l.focusCell(cell)
					a.liveReloadForCell(cell)
				}
			})
		case cell.errMsg != "":
			ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Gap(8).Padding(16).PassThrough().Children(func() {
				ui.Text(c, tl("直播流连接失败")).FontSize(13.5).FontWeight(boldWeight(600)).TextColor(white).PassThrough()
				rawText(c, cell.errMsg).FontSize(11.5).TextColor(ui.RGBA(255, 255, 255, 0.78)).TextAlign(ui.Center).MaxLines(3).PassThrough()
				ui.Row(c).Gap(8).Children(func() {
					if ui.Button(c.Key(paneKey+"-retry"), tl("重试连接")).Clicked() {
						l.focusCell(cell)
						a.liveReloadForCell(cell)
					}
					if cell.platform == livepkg.PlatformYouTube {
						if ui.Button(c.Key(paneKey+"-browser"), tl("在浏览器中观看")).Clicked() {
							a.liveOpenBrowser(cell)
						}
					} else if !a.liveAnonymous && liveHasAccount(cell.platform) && !a.livePlatformLoggedIn(l, cell.platform) {
						if ui.Button(c.Key(paneKey+"-err-login"), tl("账号登录")).Clicked() {
							a.liveCellLogin(cell)
						}
					}
				})
			})
		case cell.paused:
			ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().PassThrough().Children(func() {
				playBtn := ui.ButtonBase(c.Key(paneKey+"-center-play")).Size(52, 52).Radius(26).Center().
					FocusRing(false).Background(ui.RGBA(0, 0, 0, 0.62)).Border(1, ui.RGBA(255, 255, 255, 0.25)).
					Label(tl("继续播放"))
				playBtn.Children(func() {
					ui.Icon(c, iconPlay).Size(22, 22).TextColor(white)
				})
				if playBtn.Clicked() {
					l.focusCell(cell)
					a.liveTogglePlayForCell(cell)
				}
			})
		}

		if lw == nil {
			a.liveCellAISub(c, l, cell, paneKey, alpha > 0.01 || wantControls, bounds.H)
		}

		// Floating cell header in OS fullscreen: auto-hides with the HUD so
		// it never permanently eats vertical video space, and stays pinned
		// when hovering near the top edge or while a menu is open.
		if inFullScreen && (alpha > 0.01 || wantControls) {
			head := ui.Row(c.Key(paneKey+"-head")).Absolute().Top(0).Left(0).Right(0).Height(40).PaddingX(12).Gap(6).
				AlignItems(ui.Center).Opacity(alpha).Gradient(ui.RGBA(0, 0, 0, 0.72), ui.RGBA(0, 0, 0, 0), 180)
			if !wantControls {
				head.PassThrough()
			}
			head.Children(func() {
				a.liveCellHeaderContent(c, l, slotIdx, paneKey, true, head.Bounds().W)
			})
		}
		if inFullScreen || slotIdx == l.focusedSlot { // one clock for the grid, on the room in focus
			a.drawStageClock(c, inFullScreen, alpha)
		}

		// The bar, as the other players': at the bottom, gone 2.5 s after
		// the pointer stops. 弹幕 and 互动 are at its right, 互动 last, at
		// the cell's bottom right, where the hand already is.
		if alpha > 0.01 || wantControls {
			a.liveCellBar(c, l, cell, paneKey, bounds.W, alpha, wantControls)
		}
		a.liveVolumeIndicator(c, cell, paneKey, bounds)
		if lw != nil && headShown {
			lw.topBar(c, alpha, wantControls)
		}
	})
}

// A cell's header is as small as the bar of a room in its own window (#1950).
const (
	liveHeadH      = 30
	liveHeadGap    = 3
	liveHeadBtn    = 24
	liveHeadTitleW = 56 // the title keeps this much: the button that would take it goes
)

func liveHeadButton(c *ui.Context, key string, icon *ui.SVG, color ui.Color, label string) ui.Element {
	return iconButton(c.Key(key), icon, 12, color, label).Size(liveHeadBtn, liveHeadBtn).Shrink(0)
}

// What a cell's header shows as long as it has room, the first kept longest.
// The number, the title, 放大 and 关闭 always show.
const (
	liveHeadFull = iota
	liveHeadReload
	liveHeadSubscribe
	liveHeadPopOut
	liveHeadWebsite
	liveHeadSwap
	liveHeadQuality
	liveHeadLine
	liveHeadItems
)

// liveCellHeadFit is which of them fit a header w wide. The right-click menu
// has what is left out.
func (a *app) liveCellHeadFit(c *ui.Context, l *liveApp, cell *liveCell, w float32, subbed bool) []bool {
	isMax, full := l.maximizedSlot == cell.idx, a.videoFull()
	grid := l.layout.visibleCount() > 1
	chip := func(label string, size float32, weight int) float32 {
		tw, _ := c.MeasureText(0, ui.Span{Text: label, Size: size, Weight: weight})
		return tw + 12 + liveHeadGap
	}
	const button = liveHeadBtn + liveHeadGap
	base := float32(16+20+liveHeadGap+14+liveHeadGap+liveHeadTitleW) + button
	if l.soloSlot == cell.idx {
		base += 12
	}
	if grid && !full {
		base += button
	}
	panda, pandaQuality := cell.platform == livepkg.PlatformPandaLive, cell.showQuality(false, full, w)
	if panda {
		base += 26 + liveHeadGap // its save button
	}
	if pandaQuality { // its picker has a caption and a chevron
		base += chip(tl("画质"), 11, 500) + chip(rawStr(cell.qualityShown()), 12, boldWeight(700)) + 12
	}
	if cell.plan.IsAdult {
		base += 30 + liveHeadGap
	}
	var need [liveHeadItems]float32
	want := func(item int, on bool, width float32) {
		if on {
			need[item] = width
		}
	}
	want(liveHeadFull, true, button)
	want(liveHeadReload, true, button)
	want(liveHeadSubscribe, !subbed && !panda, chip(tl("订阅"), 10, boldWeight(600)))
	want(liveHeadPopOut, !full, button)
	want(liveHeadWebsite, cell.platform == livepkg.PlatformYouTube, button)
	want(liveHeadSwap, grid && cell.idx > 0 && !isMax && !full, button)
	want(liveHeadQuality, !panda && len(cell.plan.Qualities) > 0, chip(rawStr(cell.qualityShown()), 10.5, 500))
	want(liveHeadLine, len(cell.plan.Lines) > 1 && (!grid || isMax || full), chip(rawStr(cell.lineShown()), 10.5, 500))
	show := fitBar(w, base, need[:])
	for i, width := range need {
		show[i] = show[i] && width > 0
	}
	show[liveHeadQuality] = show[liveHeadQuality] || pandaQuality
	return show
}

func (a *app) liveCellHeaderContent(c *ui.Context, l *liveApp, slotIdx int, paneKey string, floating bool, w float32) {
	cell := l.cells[slotIdx]
	vis := l.layout.visibleCount()
	focused := l.focusedSlot == slotIdx
	isSolo := l.soloSlot == slotIdx
	isMax := l.maximizedSlot == slotIdx
	hasRoom := cell.hasRoom()
	full := a.videoFull()

	titleCol := onOff(floating, white, pal.strong)
	iconCol := onOff(floating, white, pal.muted)

	// Slot number badge (click toggles solo audio!)
	if !floating || vis > 1 {
		numBtn := ui.ButtonBase(c.Key(paneKey+"-solo")).Height(18).PaddingX(5).Gap(3).Radius(5).
			AlignItems(ui.Center).FocusRing(false).
			Background(onOff(isSolo, pal.accent, onOff(floating, ui.RGBA(255, 255, 255, 0.16), pal.pillBg))).
			Border(1, onOff(isSolo, pal.accent, onOff(floating, ui.RGBA(255, 255, 255, 0.22), pal.pillBorder))).
			Label(tl(fmt.Sprintf("独听画面 %d", slotIdx+1))).
			Tooltip(tl(fmt.Sprintf("独听 #%d（快捷键 %d）", slotIdx+1, slotIdx+1)))
		numBtn.Children(func() {
			if isSolo {
				ui.Icon(c, iconHeadphones).Size(9, 9).TextColor(white)
			}
			ui.Text(c, strconv.Itoa(slotIdx+1)).FontSize(10).FontWeight(boldWeight(700)).
				TextColor(onOff(isSolo, white, onOff(floating, white, onOff(focused, pal.accent, pal.muted)))).SingleLine()
		})
		if numBtn.Clicked() {
			l.focusedSlot = slotIdx
			a.liveToggleSolo(slotIdx)
		}
	}

	if !hasRoom {
		ui.Text(c, tl("空闲画面")).FontSize(11).TextColor(pal.muted).SingleLine().Grow(1)
		if vis > 1 {
			maxLbl := onOff(isMax, "还原网格", "放大画面")
			if liveHeadButton(c, paneKey+"-max-empty", onOff(isMax, iconGrid, iconFillWindow), pal.muted, maxLbl).Clicked() {
				a.liveToggleMaximize(slotIdx)
			}
		}
		return
	}

	livePlatformBadge(c, cell.platform, 14).Tooltip(tl(livePlatformLabel(cell.platform)))
	if cell.plan.IsAdult {
		pandaAgeBadge(c)
	}

	isPanda := cell.platform == livepkg.PlatformPandaLive
	_, subbed := l.isChannelSubscribed(cell.platform, cell.roomID)
	show := a.liveCellHeadFit(c, l, cell, w, subbed)
	if isPanda {
		pandaReplayBadge(c, cell.title, cell.plan.PandaReplay)
		profile := ui.ButtonBase(c.Key(paneKey + "-profile")).Row().AlignItems(ui.Center).Justify(ui.Start).Gap(5).MinWidth(32).Grow(1).Shrink(1).FocusRing(false).Label(tl("查看主播资料")).Tooltip(tl("查看主播资料"))
		profile.Children(func() {
			if cell.plan.Avatar != "" && w >= 450 {
				l.pandaAvatar(c, cell.plan.Avatar, "", 20)
			}
			rawText(c, cell.displayTitle()).FontSize(11).FontWeight(500).TextColor(onOff(profile.Hovered(), pal.accent, titleCol)).SingleLine().MinWidth(0).Shrink(1)
		})
		if profile.Clicked() {
			a.openPandaProfile(l, cell.roomID)
		}
	} else {
		rawText(c, cell.displayTitle()).FontSize(11).FontWeight(500).TextColor(titleCol).
			SingleLine().Grow(1).Shrink(1).MinWidth(32)
	}
	if show[liveHeadWebsite] {
		if liveHeadButton(c, paneKey+"-website", iconLink, iconCol, "在浏览器中观看").Tooltip(tl("在浏览器中观看")).Clicked() {
			a.liveOpenBrowser(cell)
		}
	}
	if isPanda {
		a.pandaPlayerSave(c, l, cell, paneKey)
	}

	// Subscribe quick button if not yet in follows
	if show[liveHeadSubscribe] {
		subBtn := ui.ButtonBase(c.Key(paneKey+"-sub")).Height(18).PaddingX(5).Radius(5).Center().
			FocusRing(false).Background(pal.accent.Alpha(onOff(floating, float32(0.28), 0.16))).Border(1, pal.accent.Alpha(0.5)).
			Label(tl("订阅"))
		subBtn.Children(func() {
			ui.Text(c, tl("订阅")).FontSize(10).FontWeight(boldWeight(600)).TextColor(onOff(floating, white, pal.accent)).SingleLine()
		})
		if subBtn.Clicked() {
			l.focusedSlot = slotIdx
			a.liveSubscribeCell(slotIdx)
		}
	}

	if show[liveHeadQuality] {
		a.liveCellQualityMenu(c, l, cell, paneKey, false, w)
	}

	// Line menu trigger (shown directly in single-pane / maximized / fullscreen header)
	if show[liveHeadLine] {
		a.liveCellLineMenu(c, l, cell, paneKey, false)
	}

	// A side cell to the main one's place, the main one to its place
	if show[liveHeadSwap] {
		if liveHeadButton(c, paneKey+"-swap", iconSwap, iconCol, "与主画面互换").
			Tooltip(tl("与 #1 主画面互换位置，不重新缓冲")).Clicked() {
			a.liveSwapCells(0, slotIdx)
		}
	}

	if show[liveHeadPopOut] && liveHeadButton(c, paneKey+"-pop", iconExternalWindow, iconCol, "独立窗口播放").Tooltip(tl("独立窗口播放")).Clicked() {
		a.livePopOutCell(slotIdx)
		return
	}
	// Reload stream
	if show[liveHeadReload] && liveHeadButton(c, paneKey+"-reload", iconRefresh, iconCol, "刷新画面").
		Tooltip(tl("重新连接直播流 (R)")).Clicked() {
		l.focusedSlot = slotIdx
		a.liveReloadCell(slotIdx)
	}

	// Maximize / Restore inside multi-cell grid
	if vis > 1 && !full {
		maxLbl := onOff(isMax, "还原网格", "放大画面")
		if liveHeadButton(c, paneKey+"-max", onOff(isMax, iconGrid, iconFillWindow), iconCol, maxLbl).
			Tooltip(tl(maxLbl)).Clicked() {
			a.liveToggleMaximize(slotIdx)
		}
	}

	// Fullscreen / Exit Fullscreen
	fsLbl := onOff(full, "退出全屏", "全屏")
	if show[liveHeadFull] && liveHeadButton(c, paneKey+"-fs", onOff(full, iconShrink, iconExpand), iconCol, fsLbl).
		Tooltip(tl(onOff(full, "退出全屏 (F)", "全屏播放 (F)"))).Clicked() {
		a.liveToggleFullScreen(slotIdx)
	}

	// Clear slot
	if liveHeadButton(c, paneKey+"-close", iconClose, iconCol, "关闭画面").
		Tooltip(tl("关闭该画面直播")).Clicked() {
		a.liveCloseCell(slotIdx)
	}
}

const liveCellBarHeight = 44

// What a cell's bar shows as long as it has room, the first kept longest.
// 播放, 弹, the volume, 全屏 and 互动 always show.
const (
	liveBarZoom = iota
	liveBarDelay
	liveBarTheater
	liveBarPip
	liveBarSubtitle
	liveBarQuality
	liveBarRefresh
	liveBarDanmakuSet
	liveBarFit
	liveBarLine
	liveBarRotate
	liveBarChatLabel
	liveBarItems
)

const (
	liveBarGap     = 2
	liveBarLineMin = 44 // the line's name shortens to this
)

// liveCellBarFit is which of them fit a bar w wide, by the width each takes
// in the language on screen, so that none pushes 互动 or 全屏 out of the cell
// (#1915). The right-click menu has what is left out.
func (a *app) liveCellBarFit(c *ui.Context, l *liveApp, cell *liveCell, w float32, inPip bool) []bool {
	lw, live, narrow := cell.owner, cell.state != livepkg.StateOffline, w < 440
	text := func(s string, size float32, weight int) float32 {
		tw, _ := c.MeasureText(0, ui.Span{Text: s, Size: size, Weight: weight})
		return tw
	}
	chipW := func(label string) float32 { return text(tl(label), 12.5, boldWeight(600)) + 20 + liveBarGap }
	picker := func(label string) float32 { return text(rawStr(label), 10.5, 500) + 12 + liveBarGap }
	const icon = 31 + liveBarGap
	base := float32(16 + 27) // the padding and 互动's icon
	if live {
		base += icon + chipW(onOff(uiEnglish.Load() && w < 300, "DM", "弹")) + 33 + liveBarGap + icon
	}
	base += liveBarGap // the empty middle's
	var need [liveBarItems]float32
	want := func(item int, on bool, width float32) {
		if live && on {
			need[item] = width
		}
	}
	want(liveBarZoom, cell.zoom.zoomed() && !inPip, chipW("400%"))
	want(liveBarDelay, !inPip && (w >= 340 || cell.menuOpen == "delay"), chipW(cell.delayLabel()))
	want(liveBarTheater, lw == nil && w >= 295, icon)
	want(liveBarPip, lw == nil && w >= 260, icon)
	want(liveBarSubtitle, lw == nil && !inPip && w >= 300, chipW("字幕"))
	want(liveBarQuality, cell.platform != livepkg.PlatformPandaLive && lw != nil && w >= 360 && len(cell.plan.Qualities) > 0, picker(cell.qualityShown()))
	want(liveBarRefresh, lw != nil && w >= 320, icon)
	want(liveBarDanmakuSet, !narrow, 30+liveBarGap)
	want(liveBarFit, !narrow && !inPip, chipW(onOff(cell.isCover(), "铺满", "适应")))
	inGrid := lw == nil && !inPip && w >= 350 && l.layout.visibleCount() > 1 && l.maximizedSlot != cell.idx && !a.videoFull()
	want(liveBarLine, len(cell.plan.Lines) > 1 && (inGrid || lw != nil && w >= 480), min(picker(cell.lineShown()), liveBarLineMin+liveBarGap))
	want(liveBarRotate, !inPip, rotationButtonSize+liveBarGap)
	if !narrow {
		need[liveBarChatLabel] = text(tl("互动"), 12, boldWeight(600)) + 5 + 6 // its gap, and wider padding
	}
	show := fitBar(w, base, need[:])
	for i, width := range need {
		show[i] = show[i] && width > 0
	}
	return show
}

// Volume precedes fit and window controls on the right, as on the Bili player.
func (a *app) liveCellBar(c *ui.Context, l *liveApp, cell *liveCell, paneKey string, w, alpha float32, want bool) {
	slotIdx, lw := cell.idx, cell.owner
	live := cell.state != livepkg.StateOffline
	full := a.videoFull()
	if lw != nil {
		full = lw.fullScreen()
	}
	pandaQuality := live && cell.showQuality(true, full, w)
	controlsW := w
	if pandaQuality {
		// Leave room for the fixed-width rendition picker next to chat.
		controlsW -= 96
	}
	pipSlot, _ := a.livePipCell()
	inPip := lw == nil && pipSlot == slotIdx
	show := a.liveCellBarFit(c, l, cell, controlsW, inPip)
	bar := ui.Row(c.Key(paneKey+"-hud")).Absolute().Left(0).Right(0).Bottom(0).Height(liveCellBarHeight).PaddingX(8).Gap(2).
		AlignItems(ui.Center).Opacity(alpha).Gradient(ui.RGBA(0, 0, 0, 0), ui.RGBA(0, 0, 0, 0.68), 180)
	if controlsW < 190 {
		bar.PaddingX(2).Gap(1)
	}
	if !want {
		bar.PassThrough()
	}
	bar.Children(func() {
		if live {
			if playbackButton(c.Key(paneKey+"-pp"), onOff(cell.paused, iconPlay, iconPause), 15, white, onOff(cell.paused, "继续播放", "暂停播放"), cell.pl.vp).Clicked() {
				l.focusCell(cell)
				a.liveTogglePlayForCell(cell)
			}
		}
		if live && cell.supportsDanmaku() {
			dmOn := l.showsDanmaku(cell)
			if chip(c.Key(paneKey+"-dm-tog"), onOff(uiEnglish.Load() && w < 300, "DM", "弹"), dmOn).Label(tl(onOff(dmOn, "关闭本窗弹幕", "开启本窗弹幕"))).
				Tooltip(tl(onOff(dmOn, "关闭本窗弹幕 (B)", "开启本窗弹幕 (B)"))).Clicked() {
				a.liveToggleDanmakuForCell(cell)
			}
			if show[liveBarDanmakuSet] {
				open := cell.menuOpen == "dmset"
				a.danmakuSettingsButton(c, paneKey+"-dm-set", &open, func() { l.focusCell(cell) })
				cell.showMenu("dmset", open)
			}
			if show[liveBarSubtitle] {
				a.liveCellSubtitleMenu(c, l, cell, paneKey)
			}
			if show[liveBarDelay] {
				a.liveCellDelayMenu(c, l, cell, paneKey)
			}
		}
		ui.Box(c).Grow(1)
		if pandaQuality || show[liveBarQuality] {
			a.liveCellQualityMenu(c, l, cell, paneKey, true, w)
		}
		if show[liveBarLine] {
			a.liveCellLineMenu(c, l, cell, paneKey+onOff(lw == nil, "-hud", ""), true)
		}
		if live {
			if show[liveBarRefresh] && iconButton(c.Key(paneKey+"-refresh"), iconRefresh, 15, white, "刷新画面").Tooltip(tl("重新连接直播流 (R)")).Clicked() {
				a.liveReloadForCell(cell)
			}
			a.liveCellVolumeControl(c, l, cell, paneKey)
			if z := cell.zoom.level(); show[liveBarZoom] &&
				chip(c.Key(paneKey+"-zoom"), fmt.Sprintf("%.0f%%", z*100), true).Label(tl("重置缩放")).Tooltip(tl("重置缩放")).Clicked() {
				l.focusCell(cell)
				cell.zoom.zoomTo(dyZoomMin)
			}
			if show[liveBarFit] {
				fitLbl := onOff(cell.isCover(), "适应画面", "铺满去黑边")
				if chip(c.Key(paneKey+"-fit"), onOff(cell.isCover(), "铺满", "适应"), cell.isCover()).Label(tl(fitLbl)).Tooltip(tl(fitLbl)).Clicked() {
					l.focusCell(cell)
					cell.videoFit = onOff(cell.isCover(), "contain", "cover")
				}
			}
			cell.rotation.button(c, rotateBarButton{
				key:      paneKey + "-rotate",
				hint:     " · " + liveRotateKey.label(),
				onChange: func() { l.focusCell(cell) },
			}, show[liveBarRotate])
			if show[liveBarPip] && iconButton(c.Key(paneKey+"-pip"), iconPip, 15, onOff(inPip, vid.accent, white), onOff(inPip, "关闭小窗", "小窗 (P)")).Clicked() {
				a.liveTogglePip(slotIdx)
			}
			theater := a.theater && !a.fullScreen()
			if show[liveBarTheater] && iconButton(c.Key(paneKey+"-theater"), onOff(theater, iconUnfill, iconFillWindow), 15, white, onOff(theater, "退出网页全屏 (Y)", "网页全屏 (Y)")).Clicked() {
				l.focusCell(cell)
				a.liveToggleTheater()
			}
			if iconButton(c.Key(paneKey+"-fs-bar"), onOff(full, iconShrink, iconExpand), 15, white, onOff(full, "退出全屏", "全屏播放")).
				Tooltip(tl(onOff(full, "退出全屏 (F)", "全屏播放 (F)"))).Clicked() {
				if lw != nil {
					lw.toggleFullScreen()
				} else {
					a.liveToggleFullScreen(slotIdx)
				}
			}
		}
		if !cell.supportsDanmaku() {
			return
		}
		chatHere := l.chatOpen && l.focusedPlaySlot() == slotIdx
		if lw != nil {
			chatHere = lw.chatOpen
		}
		chatLbl := onOff(chatHere, "收起互动栏 (X)", "互动：看弹幕、发弹幕 (X)")
		if !chatHere && (cell.platform == livepkg.PlatformTwitch || cell.platform == livepkg.PlatformPandaLive) {
			chatLbl = "互动：看弹幕 (X)"
		}
		b := ui.ButtonBase(c.Key(paneKey + "-chat")).Row().Height(26).PaddingX(onOff(show[liveBarChatLabel], float32(10), 7)).Gap(5).Radius(13).
			AlignItems(ui.Center).FocusRing(false).Label(tl(onOff(chatHere, "收起互动栏", "互动"))).Tooltip(tl(chatLbl))
		switch {
		case chatHere:
			b.Background(pal.accent)
		case b.Hovered():
			b.Background(ui.RGBA(255, 255, 255, 0.24))
		default:
			b.Background(ui.RGBA(255, 255, 255, 0.14))
		}
		b.Children(func() {
			ui.Icon(c, iconComment).Size(13, 13).TextColor(white)
			if show[liveBarChatLabel] {
				ui.Text(c, tl("互动")).FontSize(12).FontWeight(boldWeight(600)).TextColor(white).SingleLine()
			}
		})
		if b.Clicked() {
			if lw != nil {
				lw.chatOpen = !lw.chatOpen
			} else {
				a.liveChatFor(slotIdx)
			}
		}
	})
}

// liveCellMenu is a cell's right-click menu: what its bars do, and what
// they have no room for (画质, 线路, 互换, 复制链接).
func (a *app) liveCellMenu(m *ui.Menu, slotIdx int) {
	l := a.ensureLive()
	cell := l.cells[slotIdx]
	if !cell.hasRoom() {
		return
	}
	vis := l.layout.visibleCount()
	isMax := l.maximizedSlot == slotIdx
	pipSlot, _ := a.livePipCell()
	if m.Item(tl(onOff(cell.paused, "继续播放", "暂停播放"))).Chosen() {
		l.focusedSlot = slotIdx
		a.liveToggleCellPlay(slotIdx)
	}
	if m.Item(tl("刷新画面")).Shortcut(0, ui.KeyR).Chosen() {
		l.focusedSlot = slotIdx
		a.liveReloadCell(slotIdx)
	}
	m.Separator()
	if m.Item(tl("独听这一格")).Checked(l.soloSlot == slotIdx).Chosen() {
		l.focusedSlot = slotIdx
		a.liveToggleSolo(slotIdx)
	}
	if cell.supportsDanmaku() && m.Item(tl("本窗弹幕")).Checked(l.showsDanmaku(cell)).Shortcut(0, ui.KeyB).Chosen() {
		a.liveToggleCellDanmaku(slotIdx)
	}
	if m.Item(tl("全部弹幕")).Checked(l.danmakuOn).Chosen() {
		a.liveSetAllDanmaku(!l.danmakuOn)
	}
	// Subtitles follow the focused cell: choosing another cell moves them there.
	subHere := a.aiSub.on && a.liveSubtitleCell(l) == cell
	if m.Item(tl("AI 实时字幕")).Checked(subHere).Chosen() {
		l.focusedSlot = slotIdx
		if subHere || !a.aiSub.on {
			a.setAISubEnabled(!subHere)
		}
	}
	if cell.supportsDanmaku() && m.Item(tl("互动")).Checked(l.chatOpen && l.focusedPlaySlot() == slotIdx).Shortcut(0, ui.KeyX).Chosen() {
		a.liveChatFor(slotIdx)
	}
	if m.Item(tl("小窗播放")).Checked(pipSlot == slotIdx).Shortcut(0, ui.KeyP).Chosen() {
		a.liveTogglePip(slotIdx)
	}
	if m.Item(tl("独立窗口播放")).Chosen() {
		a.livePopOutCell(slotIdx)
		return
	}
	a.liveStreamMenu(m, cell)
	a.liveDelaySubmenu(m, cell)
	liveOrientationSubmenu(m, cell)
	m.Separator()
	full := a.videoFull()
	if m.Item(tl(onOff(full, "退出全屏", "全屏播放"))).Shortcut(0, ui.KeyF).Chosen() {
		a.liveToggleFullScreen(slotIdx)
	}
	if vis > 1 && !full && slotIdx > 0 && !isMax && m.Item(tl("与 #1 主画面互换")).Chosen() {
		a.liveSwapCells(0, slotIdx)
	}
	if vis > 1 && !full && m.Item(tl(onOff(isMax, "还原网格", "放大画面"))).Chosen() {
		a.liveToggleMaximize(slotIdx)
	}
	if m.Item(tl("复制直播间链接")).Chosen() {
		a.biliCopy(cell.liveWatchURL(), "已复制直播间链接")
	}
	if m.Item(tl("关闭画面")).Danger().Chosen() {
		a.liveCloseCell(slotIdx)
	}
}

func (a *app) liveStreamMenu(m *ui.Menu, cell *liveCell) {
	if cell.platform == livepkg.PlatformYouTube && m.Item(tl("在浏览器中观看")).Chosen() {
		a.liveOpenBrowser(cell)
	}
	if len(cell.plan.Qualities) > 1 {
		m.Submenu(tl("画质"), func(m *ui.Menu) {
			for _, q := range cell.plan.Qualities {
				label := cell.qualityLabel(q)
				if q.Locked {
					label += " · 扫码解锁"
				}
				if m.Item(rawStr(label)).Radio(q.Active).Chosen() {
					a.livePickQualityForCell(cell, q)
				}
			}
		})
	}
	if len(cell.plan.Lines) > 1 {
		m.Submenu(tl("线路"), func(m *ui.Menu) {
			for _, ln := range cell.plan.Lines {
				if m.Item(rawStr(ln.Label)).Radio(cell.lineActive(ln)).Chosen() {
					cell.lineID = ln.ID
					a.liveLoadStreamForCell(cell, true)
				}
			}
		})
	}
}

// MyLive uses R to reload a stream, so its rotation keys shift to the
// Shift layer: Shift+R matches the bar button's one-click 90°, Alt+Shift+R
// resets, mirroring the main player's R / Shift+R pair.
var (
	liveRotateKey        = keyCombo{ui.Shift, ui.KeyR}
	liveResetRotationKey = keyCombo{ui.Alt | ui.Shift, ui.KeyR}
)

func (a *app) liveRotateCell(cell *liveCell) {
	if cell == nil {
		return
	}
	cell.rotation.change(func(o *orientation) { o.turn(1) })
	a.ml.focusCell(cell)
}

func (a *app) liveResetCellRotation(cell *liveCell) {
	if cell == nil {
		return
	}
	cell.rotation.change((*orientation).reset)
	a.ml.focusCell(cell)
}

func liveOrientationSubmenu(m *ui.Menu, cell *liveCell) {
	if cell == nil || !cell.hasRoom() {
		return
	}
	m.Submenu(tl("镜像与旋转"), func(m *ui.Menu) {
		for _, o := range orientChoices {
			item := m.Item(tl(o.label))
			switch o.label {
			case "顺时针旋转 90°":
				item.Shortcut(liveRotateKey.mods, liveRotateKey.key)
			case "恢复默认方向":
				item.Shortcut(liveResetRotationKey.mods, liveResetRotationKey.key)
			}
			if item.Chosen() {
				cell.rotation.show(rotationTarget{item: cell}, cell.pl.vp)
				o.do(&cell.rotation.orientation)
			}
		}
	})
}

// livePickQuality plays a cell at quality q; one locked behind signing in
// opens that platform's 扫码 instead.
func (a *app) livePickQuality(slotIdx int, q livepkg.Quality) {
	a.livePickQualityForCell(a.ensureLive().cells[slotIdx], q)
}

func (a *app) livePickQualityForCell(cell *liveCell, q livepkg.Quality) {
	cell.menuOpen = ""
	if q.Locked {
		a.liveCellLogin(cell)
		return
	}
	if cell.platform == livepkg.PlatformPandaLive && q.Active && !cell.loading && cell.errMsg == "" {
		return
	}
	cell.qualityID = q.ID
	a.liveLoadStreamForCell(cell, false)
}

func (a *app) liveCloseCell(slotIdx int) {
	l := a.ensureLive()
	if !l.cells[slotIdx].hasRoom() {
		return
	}
	if l.pipSlot == slotIdx {
		a.liveClosePip()
	}
	l.cells[slotIdx].clearRoom()
	a.liveSlotEmptied(slotIdx)
}

func (a *app) liveSlotEmptied(slotIdx int) {
	l := a.ml
	if l.maximizedSlot == slotIdx {
		l.maximizedSlot = -1
		l.fullscreenRestoresGrid = false
		if a.videoFull() {
			a.setFullScreen(false)
		}
	}
	if a.mode == modeLive && !a.livePlaying() && a.enlarged() {
		a.liveExitFullScreen()
	}
	if l.soloSlot == slotIdx {
		l.soloSlot = -1
	}
	if l.layout != liveLayout1x1 && !l.layoutFixed {
		l.compactGrid()
	}
	a.liveApplyVolume()
	a.redraw()
}

// Closing or popping out a room shrinks a grid that grew as rooms opened; one
// the user picked keeps its shape (layoutFixed).
func (l *liveApp) compactGrid() {
	n := 0
	for i, cell := range l.cells {
		if !cell.hasRoom() {
			continue
		}
		if i != n {
			l.swapCells(n, i)
		}
		n++
	}
	if n != 2 || l.layout != liveLayout2x1 {
		l.layout = liveLayoutFor(n)
	}
	if n <= 1 {
		l.maximizedSlot, l.fullscreenRestoresGrid = -1, false
	}
	l.focusedSlot = l.focusedPlaySlot()
}

// An idle stage suggests the multi-pane layout without adding another set
// of controls. Use the same theme colors as the pane and channel selection.
func liveStartArtwork(c *ui.Context) {
	ui.Box(c).Size(152, 82).Children(func() {
		for _, x := range []float32{0, 88} {
			ui.Box(c).Absolute().Left(x).Top(18).Size(64, 44).Radius(9).Background(pal.raised).Border(1, pal.cardBorder).Children(func() {
				ui.Box(c).Absolute().Top(8).Left(9).Right(9).Height(20).Radius(4).Background(pal.muted.Alpha(0.10))
				ui.Box(c).Absolute().Top(33).Left(9).Right(9).Height(3).Radius(1.5).Background(pal.muted.Alpha(0.20))
			})
		}
		ui.Box(c).Absolute().Left(31).Top(6).Size(90, 66).Radius(13).Center().Border(1, liveRailInk().Alpha(.20)).Background(liveSelectedSurface()).Children(func() {
			ui.Box(c).Size(32, 32).Radius(16).Center().Background(liveRailInk()).Children(func() {
				ui.Icon(c, iconPlay).Size(17, 17).TextColor(liveSelectedSurface())
			})
		})
	})
}

func (a *app) liveEmptyCellStage(c *ui.Context, l *liveApp, slotIdx int, width, height float32) {
	// In multi-view each empty pane is a drop target. Keep the channel
	// shortcuts on the single-pane start screen, scoped to the visible list.
	multi := l.layout.visibleCount() > 1
	var quick []livepkg.Channel
	if !multi && l.sidebarCollapsed && !l.discoverOpen && width >= 330 && height >= 300 {
		for _, ch := range l.filteredChannels() {
			if st, ok := l.roomStatus(ch); ok && st.State == livepkg.StateLive && !l.isChannelPlaying(ch) {
				quick = append(quick, ch)
				if len(quick) >= min(4, int((height-173)/54)) {
					break
				}
			}
		}
	}
	ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Gap(10).Padding(10).Children(func() {
		if multi {
			// Use the pane itself as a target. The number and maximize control
			// already live in its header.
			b := ui.ButtonBase(c.Key(fmt.Sprintf("pick-pane-%d", slotIdx))).Size(36, 36).Radius(10).Center().
				Label(tl(fmt.Sprintf("选择画面 %d", slotIdx+1))).Tooltip(tl("点击选择画面，再从左侧打开直播间"))
			b.Background(onOff(b.Hovered() || slotIdx == l.focusedSlot, liveSelectedSurface(), pal.raised)).Border(1, pal.cardBorder).Children(func() {
				ui.Icon(c, iconPlus).Size(17, 17).TextColor(onOff(b.Hovered() || slotIdx == l.focusedSlot, liveRailInk(), pal.muted))
			})
			if b.Clicked() {
				l.focusedSlot = slotIdx
				l.sidebarCollapsed = false
				l.focusSearch = true
			}
			return
		}
		if len(quick) == 0 {
			if height > 185 && width > 220 {
				liveStartArtwork(c)
			}
			ui.Text(c, tl("选择直播间")).FontSize(18).FontWeight(boldWeight(650)).TextColor(pal.strong).SingleLine()
			if height > 145 && !l.sidebarCollapsed {
				ui.Text(c, tl("选择左侧直播间，或拖到画面分屏观看")).FontSize(12.5).TextColor(pal.muted).TextAlign(ui.Center).MaxLines(2)
			}
			if liveRailAction(c, "slot-search", onOff(l.sidebarCollapsed, "展开订阅栏", "搜索直播间"), true, false, false) {
				l.focusedSlot = slotIdx
				l.sidebarCollapsed = false
				l.focusSearch = true
			}
			if height > 145 {
				ui.Row(c).Gap(8).Children(func() {
					if liveRailAction(c, "empty-hall", "打开直播大厅", false, false, false) {
						l.focusedSlot = slotIdx
						a.liveToggleHall()
					}
					if l.shelf != liveDockHot && liveRailAction(c, "empty-hot", "逛逛热门直播", false, false, false) {
						l.focusedSlot = slotIdx
						a.liveOpenHot()
					}
				})
			}
			return
		}
		ui.Text(c, tl("正在开播")).FontSize(19).FontWeight(boldWeight(700)).TextColor(pal.strong)
		ui.Column(c).Width(min(width-42, 414)).Margin(8, 0, 0, 0).Padding(4).Background(pal.raised).Radius(14).Border(1, pal.cardBorder).Children(func() {
			for _, ch := range quick {
				st, _ := l.roomStatus(ch)
				b := ui.ButtonBase(c.Key("empty-quick-" + ch.ID)).Row().PaddingX(13).Height(54).Gap(12).Radius(10).AlignItems(ui.Center).
					Label(rawStr(ch.Name)).Tooltip(tl("观看直播"))
				openInTab := a.liveRoomTabOpener(l, l.channelDrag(ch), st.PandaRoomType, st.PasswordRequired, false)
				a.browserCardGesture(b, openInTab)
				if b.Hovered() {
					b.Background(liveSelectedSurface())
				}
				b.Children(func() {
					livePlatformBadge(c, ch.Platform, 26)
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
							rawText(c, ch.Name).SingleLine().FontSize(13.5).FontWeight(boldWeight(650)).TextColor(pal.strong).Shrink(1).MinWidth(0)
							if st.IsAdult {
								liveRailAge(c)
							}
						})
						rawText(c, firstNonEmptyStr(st.Title, tl(livePlatformLabel(ch.Platform)))).FontSize(11.5).SingleLine().TextColor(pal.muted)
					})
					ui.Box(c).Size(26, 26).Radius(13).Center().Background(onOff(b.Hovered(), pal.raised, liveRailSurface())).Children(func() {
						ui.Icon(c, iconPlay).Size(13, 13).TextColor(liveRailInk())
					})
				})
				if b.Clicked() && !a.browserHandleCardClick(b, openInTab) && !a.livePandaGate(l, st.PandaRoomType, st.PasswordRequired) {
					a.livePlayChannelInSlot(slotIdx, ch)
				}
			}
		})
	})
}

func (a *app) liveCellQualityMenu(c *ui.Context, l *liveApp, cell *liveCell, paneKey string, inBar bool, w float32) {
	panda := cell.platform == livepkg.PlatformPandaLive
	open := cell.menuOpen == "quality"
	btn := ui.ButtonBase(c.Key(paneKey+"-qbtn")).Height(20).PaddingX(6).Radius(5).Center().
		FocusRing(false).Background(pal.pillBg).Border(1, pal.pillBorder).Label(tl("切换画质"))
	if panda {
		ink := pal.strong
		btn.Row().Height(25).PaddingX(8).Gap(4).Radius(7).Shrink(0).Tooltip(tl("切换画质"))
		if inBar {
			ink = white
			btn.Background(ui.RGBA(0, 0, 0, 0.6)).Border(1, white.Alpha(0.45))
		} else {
			btn.Background(pal.accent.Alpha(0.11)).Border(1, pal.accent.Alpha(0.4))
		}
		if open || btn.Hovered() {
			ink = white
			btn.Background(pal.accent).Border(1, pal.accent)
		}
		btn.Children(func() {
			if !inBar || w >= 290 {
				ui.Text(c, tl("画质")).FontSize(11).FontWeight(500).TextColor(ink).SingleLine()
			}
			rawText(c, cell.qualityShown()).FontSize(12).FontWeight(boldWeight(700)).TextColor(ink).SingleLine()
			ui.Icon(c, onOff(inBar != open, iconChevronUp, iconChevronDown)).Size(12, 12).TextColor(ink)
		})
	} else {
		btn.Children(func() {
			rawText(c, cell.qualityShown()).FontSize(10.5).FontWeight(500).TextColor(pal.text).SingleLine()
		})
	}
	if btn.Clicked() {
		l.focusCell(cell)
	}
	a.liveCellPicker(c, cell, paneKey+"-qmenu", btn, &open, 156, func() {
		for i, q := range cell.plan.Qualities {
			opt := q
			label := cell.qualityLabel(opt)
			// A locked one is no dead end: it opens the platform's 扫码.
			item := ui.ButtonBase(c.Key(paneKey + "-q:" + opt.ID)).Row().Height(28).PaddingX(8).Gap(6).Radius(6).
				AlignItems(ui.Center).FocusRing(false).Label(rawStr(label))
			if opt.Active {
				item.Background(pal.accent.Alpha(0.14))
			} else if item.Hovered() {
				item.Background(pal.popoverHover)
			}
			item.Children(func() {
				rawText(c, label).FontSize(12).FontWeight(boldWeight(onOff(opt.Active, 700, 500))).
					TextColor(onOff(opt.Active, pal.accent, onOff(opt.Locked, pal.muted, pal.text))).Grow(1).SingleLine()
				if opt.Locked {
					ui.Text(c, tl("扫码解锁")).FontSize(10.5).FontWeight(boldWeight(600)).TextColor(pal.accent).SingleLine()
				} else if panda && i == 0 && opt.ID != "auto" {
					ui.Text(c, tl("最高")).FontSize(10.5).FontWeight(boldWeight(600)).TextColor(pal.muted).SingleLine()
				}
				if opt.Active {
					ui.Icon(c, iconCheck).Size(12, 12).TextColor(pal.accent)
				}
			})
			if item.Clicked() {
				open = false
				a.livePickQualityForCell(cell, opt)
			}
		}
		if hint := cell.pandaQualityHint(); hint != "" {
			ui.Text(c, tl(hint)).FontSize(11).TextColor(pal.muted).TextAlign(ui.Center).Margin(5, 2)
			if ui.Button(c.Key(paneKey+"-q-retry"), tl("重新检测")).Clicked() {
				open = false
				a.liveLoadStreamForCell(cell, true)
			}
		}
	})
	cell.showMenu("quality", open)
}

func (a *app) liveCellLineMenu(c *ui.Context, l *liveApp, cell *liveCell, paneKey string, shrinks bool) {
	btn := ui.ButtonBase(c.Key(paneKey+"-lbtn")).Height(20).PaddingX(6).Radius(5).Center().
		FocusRing(false).Background(pal.pillBg).Border(1, pal.pillBorder).Label(tl("切换线路"))
	if shrinks {
		btn.Shrink(1).MinWidth(0).Tooltip(rawStr(cell.lineShown()))
	}
	btn.Children(func() {
		rawText(c, cell.lineShown()).FontSize(10.5).FontWeight(500).TextColor(pal.text).SingleLine().Shrink(1).MinWidth(0)
	})
	if btn.Clicked() {
		l.focusCell(cell)
	}
	open := cell.menuOpen == "line"
	a.liveCellPicker(c, cell, paneKey+"-lmenu", btn, &open, 172, func() {
		for _, ln := range cell.plan.Lines {
			opt := ln
			opt.Active = cell.lineActive(ln)
			item := ui.ButtonBase(c.Key(paneKey + "-ln:" + opt.ID)).Row().Height(28).PaddingX(8).Gap(6).Radius(6).
				AlignItems(ui.Center).FocusRing(false).Label(rawStr(opt.Label))
			if opt.Active {
				item.Background(pal.accent.Alpha(0.14))
			} else if item.Hovered() {
				item.Background(pal.popoverHover)
			}
			item.Children(func() {
				rawText(c, opt.Label).FontSize(12).FontWeight(boldWeight(onOff(opt.Active, 700, 500))).
					TextColor(onOff(opt.Active, pal.accent, pal.text)).Grow(1).SingleLine()
				if opt.Active {
					ui.Icon(c, iconCheck).Size(12, 12).TextColor(pal.accent)
				}
			})
			if item.Clicked() {
				cell.lineID = opt.ID
				open = false
				a.liveLoadStreamForCell(cell, true)
			}
		}
	})
	cell.showMenu("line", open)
}

// liveCellPicker is a picker of a cell's bar, width wide, rising from btn
// or, in a window of its own, dropping from it, as hoverOpen opens it.
func (a *app) liveCellPicker(c *ui.Context, cell *liveCell, key string, btn ui.Element, open *bool, width float32, items func()) {
	rect := a.hoverOpen(c, key, btn, open)
	a.barPopover(c, key, open, func() ui.Element {
		return ui.PopoverBase(c.Key(key), btn, open, func(panel ui.Element) {
			if cell.owner != nil {
				panel.AttachTo(btn, ui.AnchorTopRight, ui.AnchorBottomRight).Margin(0, 0, 4, 0)
			} else {
				panel.AttachTo(btn, ui.AnchorBottomRight, ui.AnchorTopRight).Margin(4, 0, 0, 0)
			}
			panel.Padding(5).Gap(2).
				Width(width).Radius(10).Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 10, 24, -6, pal.cardShadow)
			if rect != nil && panel.Bounds().W > 0 {
				*rect = panel.Bounds()
			}
			panel.Children(items)
		})
	})
}

// showMenu has the cell's open menu be kind while open, or none once kind
// closed.
func (cell *liveCell) showMenu(kind string, open bool) {
	switch {
	case open:
		cell.menuOpen = kind
	case cell.menuOpen == kind:
		cell.menuOpen = ""
	}
}

// --- Cross-Mode Split Side Pane Integration (split.go & split_picker.go) ---

func (a *app) liveSidePlayback() (sidePlay, bool) {
	l := a.ml
	if l == nil {
		return sidePlay{}, false
	}
	idx := l.focusedPlaySlot()
	cell := l.cells[idx]
	if !cell.hasRoom() {
		return sidePlay{}, false
	}
	errMsg := cell.errMsg
	if errMsg == "" && cell.pl.vp != nil && cell.pl.vp.Err() != nil {
		errMsg = cell.pl.vp.Err().Error()
		if cell.platform == livepkg.PlatformYouTube {
			errMsg = liveYouTubeError(errLiveNativePlayback)
		}
	}
	var qualities func() []sideOption
	if len(cell.plan.Qualities) > 1 {
		qs := append([]livepkg.Quality(nil), cell.plan.Qualities...)
		labels := make([]string, len(qs))
		cur := 0
		for i, q := range qs {
			labels[i] = cell.qualityLabel(q)
			if q.Active {
				cur = i
			}
		}
		slotIdx := idx
		qualities = func() []sideOption {
			return sideOptions(labels, cur, func(pick int) {
				if pick >= 0 && pick < len(qs) {
					l.cells[slotIdx].qualityID = qs[pick].ID
					a.liveLoadCellStream(slotIdx, false)
				}
			})
		}
	}
	slotIdx := idx
	return sidePlay{
		vp:        cell.pl.vp,
		target:    rotationTarget{item: cell},
		title:     cell.displayTitle(),
		artist:    cell.anchor,
		err:       errMsg,
		paused:    cell.paused,
		loading:   cell.loading,
		toggle:    func() { a.liveToggleCellPlay(slotIdx) },
		tick:      func() { a.liveTick(nil) },
		live:      true,
		quality:   cell.qualityShown(),
		qualities: qualities,
		dmFly: func(w, h float32, late time.Duration, pt dmPointer) ([]dmFlying, time.Duration) {
			return a.liveCellFly(cell, w, h, late, pt)
		},
	}, true
}

func (a *app) liveSplitFeed() ([]hub.Item, bool, string) {
	l := a.ensureLive()
	if !l.initialLoaded {
		a.liveEnsureActiveLoaded()
	}
	channels := l.filteredChannels()
	items := make([]hub.Item, 0, len(channels))
	for _, ch := range channels {
		room := l.channelDrag(ch)
		items = append(items, hub.Item{
			Source: hub.Live,
			ID:     liveEncodeHubID(ch.Platform, ch.RoomID, room.VideoID),
			Title:  firstNonEmptyStr(room.Title, ch.Name),
			Author: ch.Name,
			Cover:  room.Cover,
			Live:   true,
		})
	}
	return items, l.checking, l.err
}

// --- Drag-to-Partition Spatial Drop Overlay ---

type liveDropKind uint8

const (
	liveDropSlot0 liveDropKind = iota // up to liveMaxCells-1, a pane by its index
	liveDropSlot1
	liveDropSlot2
	liveDropSlot3
)

const (
	liveDropSplitLeft  liveDropKind = liveMaxCells + iota // 1x1 -> 1x2, move existing #1 to #2, open dragged in #1
	liveDropSplitRight                                    // 1x1 -> 1x2, keep #1, open dragged in #2
	liveDropSub1Plus2                                     // expand to 1+2, open dragged in #3 (or #2 if empty)
	liveDropQuad4                                         // expand to 2x2, open dragged in #4 (or #3 if empty)
)

func (a *app) liveApplyDrop(kind liveDropKind, d liveChanDrag) {
	if !livepkg.IsLivePlatform(d.Platform) || strings.TrimSpace(d.RoomID) == "" {
		return
	}
	l := a.ensureLive()
	l.maximizedSlot = -1
	l.fullscreenRestoresGrid = false

	if kind < liveMaxCells {
		a.liveOpenVideoInSlot(int(kind), d)
		return
	}
	switch kind {
	case liveDropSplitLeft:
		// Move the room's direction but leave each slot's sound settings in place.
		c0 := l.cells[0]
		l.layout = liveLayout1x2
		if c0.hasRoom() && !c0.matchesBroadcast(d) {
			old := liveChanDrag{Platform: c0.platform, RoomID: c0.roomID, VideoID: c0.videoID, Title: c0.title, Name: c0.anchor, Cover: c0.coverURL, ChanID: c0.channelID}
			a.liveOpenVideoInSlot(1, old)
			c1 := l.cells[1]
			c1.rotation.show(rotationTarget{item: c1}, c1.pl.vp)
			c1.rotation.orientation = c0.rotation.orientation
		}
		a.liveOpenVideoInSlot(0, d)

	case liveDropSplitRight:
		l.layout = liveLayout1x2
		a.liveOpenVideoInSlot(1, d)

	case liveDropSub1Plus2:
		l.layout = liveLayout1Plus2
		target := 2
		if !l.cells[1].hasRoom() {
			target = 1
		}
		a.liveOpenVideoInSlot(target, d)

	case liveDropQuad4:
		l.layout = liveLayout2x2
		target := 3
		for _, idx := range []int{1, 2, 3} {
			if !l.cells[idx].hasRoom() {
				target = idx
				break
			}
		}
		a.liveOpenVideoInSlot(target, d)
	}
}

func (a *app) liveDropZoneCard(c *ui.Context, l *liveApp, key string, kind liveDropKind, icon *ui.SVG, title, subtitle string) ui.Element {
	zone := ui.Column(c.Key(key)).Center().Gap(6).Padding(12).Radius(12)
	v, over := ui.DragOver[liveChanDrag](zone)
	l.drag.see(v, over)
	if dropped, ok := ui.Drop[liveChanDrag](zone); ok {
		a.liveApplyDrop(kind, dropped)
	}
	pCol := livePlatformColor(l.drag.cur.Platform)
	if !livepkg.IsLivePlatform(l.drag.cur.Platform) {
		pCol = pal.accent
	}
	bgAlpha := float32(0.76)
	bdCol := pal.hairline
	bdW := float32(1)
	if over {
		bgAlpha = 0.92
		bdCol = pal.accent
		bdW = 2
	}
	zone.Background(pal.bg.Alpha(bgAlpha)).Border(bdW, bdCol)
	zone.Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			if icon != nil {
				ui.Icon(c, icon).Size(16, 16).TextColor(onOff(over, pal.accent, pal.muted))
			}
			ui.Text(c, tl(title)).FontSize(13.5).FontWeight(boldWeight(600)).TextColor(onOff(over, pal.strong, pal.text)).SingleLine()
		})
		if subtitle != "" {
			rawText(c, subtitle).FontSize(11.5).TextColor(onOff(over, pCol, pal.faint)).SingleLine()
		}
	})
	return zone
}

func (a *app) liveSlotDropSubtitle(l *liveApp, slotIdx int) string {
	if slotIdx >= 0 && slotIdx < len(l.cells) && l.cells[slotIdx].hasRoom() {
		return firstNonEmptyStr(l.cells[slotIdx].anchor, l.cells[slotIdx].title)
	}
	return "空闲分区"
}

func (a *app) liveStageDropZones(c *ui.Context, l *liveApp) {
	overlay := ui.Column(c.Key("live-drop-overlay")).Absolute().Top(0).Left(0).Right(0).Bottom(0).
		Padding(10).Gap(10).ZIndex(60).Background(ui.RGBA(6, 8, 14, 0.42))

	overlay.Children(func() {
		switch {
		case l.layout == liveLayout1x1 && !l.cells[0].hasRoom():
			a.liveDropZoneCard(c, l, "drop-main-empty", liveDropSlot0, iconLive1x1,
				"放入主画面播放", firstNonEmptyStr(l.drag.cur.Name, l.drag.cur.RoomID)).Fill()

		case l.layout == liveLayout1x1:
			// Smart 4-zone spatial partitioner on 1x1: Left split | Center replace | Right split + 1+2 sub-pane!
			ui.Row(c).Grow(1).Gap(10).AlignItems(ui.Stretch).Children(func() {
				a.liveDropZoneCard(c, l, "drop-1x1-left", liveDropSplitLeft, iconLive1x2,
					"左半屏分屏", "自动开启 1x2 左右双屏").Grow(3)
				a.liveDropZoneCard(c, l, "drop-1x1-replace", liveDropSlot0, iconLive1x1,
					"替换主画面 #1", a.liveSlotDropSubtitle(l, 0)).Grow(4)
				ui.Column(c).Grow(3).Gap(10).AlignItems(ui.Stretch).Children(func() {
					a.liveDropZoneCard(c, l, "drop-1x1-right", liveDropSplitRight, iconLive1x2,
						"右半屏分屏", "开启 1x2 双屏同看").Grow(1)
					a.liveDropZoneCard(c, l, "drop-1x1-sub", liveDropSub1Plus2, iconLive1Plus2,
						"主副三屏 (1+2)", "开启右侧副屏分区").Grow(1)
				})
			})

		case l.layout == liveLayout1x2:
			ui.Row(c).Grow(1).Gap(10).AlignItems(ui.Stretch).Children(func() {
				a.liveDropZoneCard(c, l, "drop-1x2-0", liveDropSlot0, iconLive1x2,
					"放入左画面 #1", a.liveSlotDropSubtitle(l, 0)).Grow(1)
				a.liveDropZoneCard(c, l, "drop-1x2-1", liveDropSlot1, iconLive1x2,
					"放入右画面 #2", a.liveSlotDropSubtitle(l, 1)).Grow(1)
			})
			ui.Row(c).Height(74).Gap(10).AlignItems(ui.Stretch).Children(func() {
				a.liveDropZoneCard(c, l, "drop-1x2-to1p2", liveDropSub1Plus2, iconLive1Plus2,
					"扩展为主副三屏 (1+2)", "放入第 3 分区").Grow(1)
				a.liveDropZoneCard(c, l, "drop-1x2-to2x2", liveDropQuad4, iconLive2x2,
					"扩展为四宫格 (2x2)", "开启四分屏同看").Grow(1)
			})

		case l.layout == liveLayout2x1:
			a.liveDropZoneCard(c, l, "drop-2x1-0", liveDropSlot0, iconLive2x1,
				"放入上画面 #1", a.liveSlotDropSubtitle(l, 0)).Grow(1)
			a.liveDropZoneCard(c, l, "drop-2x1-1", liveDropSlot1, iconLive2x1,
				"放入下画面 #2", a.liveSlotDropSubtitle(l, 1)).Grow(1)
			a.liveDropZoneCard(c, l, "drop-2x1-to2x2", liveDropQuad4, iconLive2x2,
				"扩展为四宫格 (2x2)", "放入新分区").Height(68)

		case l.layout == liveLayout1Plus2:
			ui.Row(c).Grow(1).Gap(10).AlignItems(ui.Stretch).Children(func() {
				a.liveDropZoneCard(c, l, "drop-1p2-0", liveDropSlot0, iconLive1Plus2,
					"放入主画面 #1", a.liveSlotDropSubtitle(l, 0)).Grow(1)
				ui.Column(c).Grow(1).Gap(10).AlignItems(ui.Stretch).Children(func() {
					a.liveDropZoneCard(c, l, "drop-1p2-1", liveDropSlot1, iconLive1Plus2,
						"放入右上副屏 #2", a.liveSlotDropSubtitle(l, 1)).Grow(1)
					a.liveDropZoneCard(c, l, "drop-1p2-2", liveDropSlot2, iconLive1Plus2,
						"放入右下副屏 #3", a.liveSlotDropSubtitle(l, 2)).Grow(1)
				})
			})
			a.liveDropZoneCard(c, l, "drop-1p2-to2x2", liveDropSlot3, iconLive2x2,
				"扩展为四宫格 (2x2) · 放入画面 #4", "自动切换四分屏").Height(68)

		case l.layout.cols() == 3:
			cols := l.layout.cols()
			for first := 0; first < l.layout.visibleCount(); first += cols {
				ui.Row(c).Grow(1).Gap(10).AlignItems(ui.Stretch).Children(func() {
					for i := first; i < first+cols; i++ {
						a.liveDropZoneCard(c, l, fmt.Sprintf("drop-grid-%d", i), liveDropSlot0+liveDropKind(i), liveLayoutIcon(l.layout),
							fmt.Sprintf("画面 #%d", i+1), a.liveSlotDropSubtitle(l, i)).Width(0).Grow(1)
					}
				})
			}

		default: // 2x2 quad grid
			ui.Row(c).Grow(1).Gap(10).AlignItems(ui.Stretch).Children(func() {
				a.liveDropZoneCard(c, l, "drop-2x2-0", liveDropSlot0, iconLive2x2,
					"画面 #1（左上）", a.liveSlotDropSubtitle(l, 0)).Grow(1)
				a.liveDropZoneCard(c, l, "drop-2x2-1", liveDropSlot1, iconLive2x2,
					"画面 #2（右上）", a.liveSlotDropSubtitle(l, 1)).Grow(1)
			})
			ui.Row(c).Grow(1).Gap(10).AlignItems(ui.Stretch).Children(func() {
				a.liveDropZoneCard(c, l, "drop-2x2-2", liveDropSlot2, iconLive2x2,
					"画面 #3（左下）", a.liveSlotDropSubtitle(l, 2)).Grow(1)
				a.liveDropZoneCard(c, l, "drop-2x2-3", liveDropSlot3, iconLive2x2,
					"画面 #4（右下）", a.liveSlotDropSubtitle(l, 3)).Grow(1)
			})
		}
	})
}
