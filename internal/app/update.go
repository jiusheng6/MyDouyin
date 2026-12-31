package app

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	mygonetproxy "github.com/egoist/mygo/netproxy"
	"github.com/egoist/mygo/ui"

	"douyin/internal/hub"
	"douyin/internal/netproxy"
)

// MyDouyin updates itself with MyGo's signed updates: mygo build signs each
// release's archive and manifest with the key whose public half mygo.json
// holds, and they go up with the GitHub release. The app reads the latest
// release's manifest at launch and every few hours, unless the settings
// turn that off, and when asked there; a newer version shows as a compact pill
// in the top-right bar, and clicking it opens the release notes and install
// dialog. A build of go build, which has no key, never checks.
//
// Installing leaves the running app as it is: the new version runs once the
// app relaunches. So the download goes on behind the video once the dialog
// is closed, and the app relaunches only when asked, opening what was
// playing again where it was (#131). With 自动下载更新 on, a found version
// downloads that way by itself, leaving only 重启更新 to click (#1015).

// updateEvery is how often the app checks again while it runs.
// updateStaleAfter is how long a cached update check stays fresh before
// reopening the update dialog triggers a background refresh.
const (
	updateEvery      = 6 * time.Hour
	updateStaleAfter = 2 * time.Minute
)

// release is a newer version, its notes, and how to install it.
type release struct {
	Version string
	Notes   string
	install func(ctx context.Context, progress func(done, total int64)) error
}

// updates is where updating is at, on the main thread like the rest of app.
type updates struct {
	check            func(context.Context) (*release, error) // nil while the build cannot update; a nil release when up to date
	auto             bool                                    // checking by itself (the settings)
	source           string                                  // 更新线路, a host of netproxy.ReleaseSources; "" is 自动
	autoDownload     bool                                    // downloading a found version by itself (the settings, #1015)
	autoTried        string                                  // the version a download by itself was started for, once
	checking         bool
	latest           bool   // the last check found nothing newer
	checkErr         string // why the last check asked for in the settings failed
	found            *release
	checkedAt        time.Time
	dialogOpen       bool // the release notes & install dialog is open
	dismissed        bool // user clicked 稍后再说 for the current found version
	busy             bool // downloading and installing found
	ready            bool // found is installed, and runs once the app relaunches
	progress         float64
	err              string // why installing failed
	changelogOpen    bool   // historical changelog viewer open inside Settings (#474)
	changelogQuery   string
	changelogBox     ui.Handle
	changelogVersion string
}

// updateBaseTransport returns the base RoundTripper wrapped by
// netproxy.WithReleaseMirror for updater requests. Tests may replace it to
// inspect real updater HTTP requests without touching the network.
var updateBaseTransport = func() http.RoundTripper {
	return mygonetproxy.Transport().Clone()
}

// watchUpdates checks for a newer version now and every updateEvery, when
// the build can update itself.
func (a *app) watchUpdates() {
	if !mygo.Updater.Enabled() || strings.Contains(appVersion(), "-dev") {
		return
	}
	mygo.Updater.SetHTTPClient(&http.Client{Transport: netproxy.WithReleaseMirror(updateBaseTransport())})
	a.upd.check = func(ctx context.Context) (*release, error) {
		u, err := mygo.Updater.Check(ctx)
		if err != nil || u == nil {
			return nil, err
		}
		return &release{Version: u.Version, Notes: strings.TrimSpace(u.Notes), install: u.Install}, nil
	}
	go func() {
		for {
			a.post(func() {
				if a.upd.auto {
					a.checkUpdate(false)
				}
			})
			time.Sleep(updateEvery)
		}
	}()
}

// checkUpdate asks whether there is a newer version. manual is the settings
// asking, which are told why it failed; the app's own check is quiet, the
// next one comes in updateEvery.
func (a *app) checkUpdate(manual bool) {
	u := &a.upd
	if u.check == nil || u.busy || u.checking {
		return
	}
	check := u.check
	u.checking, u.checkErr = true, ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		r, err := check(ctx)
		a.post(func() {
			u.checking = false
			if u.busy {
				return
			}
			switch {
			case err != nil:
				if manual {
					u.checkErr = "检查失败：" + err.Error()
				}
			case r == nil:
				u.checkedAt = time.Now()
				u.found, u.ready, u.err, u.latest, u.dialogOpen = nil, false, "", true, false
			default:
				u.checkedAt = time.Now()
				prev := ""
				if u.found != nil {
					prev = u.found.Version
				}
				if r.Version != prev {
					u.ready = false
				}
				u.found, u.err, u.latest = r, "", false
				if manual || r.Version != prev {
					u.dismissed = false
				}
				a.autoDownloadUpdate()
			}
		})
	}()
}

// autoDownloadUpdate starts downloading the found version behind the video
// when the settings ask for it, so all that is left is 重启更新 (#1015). It
// tries a version once: a failed download waits in the pill for a retry.
func (a *app) autoDownloadUpdate() {
	u := &a.upd
	r := u.found
	if !u.autoDownload || r == nil || r.install == nil || u.busy || u.ready || u.autoTried == r.Version {
		return
	}
	u.autoTried = r.Version
	a.downloadUpdate(true)
}

func (a *app) setReleaseSource(host string) {
	netproxy.SetReleaseSource(host)
	a.upd.source = netproxy.ReleaseSource()
}

func releaseSourceLabel(host string) string {
	switch host {
	case "":
		return "自动"
	case "github.com":
		return "GitHub 直连"
	}
	return host
}

// installerName is the file a user on this system installs version from, ""
// where a release has none.
func installerName(goos, arch, version string) string {
	switch {
	case version == "":
		return ""
	case goos == "windows":
		return "mydouyin-setup-" + version + "-" + arch + ".exe"
	case goos == "darwin":
		return "mydouyin-" + version + "-" + arch + ".dmg"
	case goos == "linux" && arch == "amd64":
		return "mydouyin_" + version + "_amd64.deb"
	}
	return ""
}

// manualUpdateButtons are the way out of a failed update: the download page,
// and the installer's address at a mirror for a browser or a download tool.
func (a *app) manualUpdateButtons(c *ui.Context) {
	ui.Row(c.Key("manual-update")).Gap(8).AlignItems(ui.Center).Children(func() {
		if ui.Button(c.Key("open-page"), tl("打开下载页")).Clicked() {
			a.openInBrowser(netproxy.ReleasePage)
		}
		version := ""
		if a.upd.found != nil {
			version = a.upd.found.Version
		}
		name := installerName(runtime.GOOS, runtime.GOARCH, version)
		if name != "" && ui.Button(c.Key("copy-link"), tl("复制下载链接")).Clicked() {
			writeClipboardText(netproxy.MirrorURL(name))
			a.toast = "已复制安装包的下载链接，可粘贴到浏览器下载"
		}
	})
}

func (a *app) openUpdateDialog() {
	u := &a.upd
	u.dialogOpen = true
	if !u.busy && !u.checking && (u.checkedAt.IsZero() || time.Since(u.checkedAt) > updateStaleAfter) {
		a.checkUpdate(false)
	}
}

// percent is a share from 0 to 1 as people read it.
func percent(f float64) string { return fmt.Sprintf("%d%%", int(f*100)) }

// installUpdate re-checks the update feed so clicking update always jumps
// straight to the newest release instead of installing a stale cached version,
// then downloads and stages it in place.
func (a *app) installUpdate() { a.downloadUpdate(false) }

// downloadUpdate is installUpdate; silent is a download the app started by
// itself, which leaves the relaunch to 重启更新 even with the dialog open.
func (a *app) downloadUpdate(silent bool) {
	u := &a.upd
	r := u.found
	if r == nil || u.busy {
		return
	}
	check := u.check
	u.busy, u.progress, u.err, u.dismissed = true, 0, "", false
	go func() {
		if check != nil {
			checkCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			latest, err := check(checkCtx)
			cancel()
			if err != nil {
				a.post(func() {
					u.busy = false
					u.err = "更新没装上：" + err.Error()
				})
				return
			}
			if latest == nil {
				a.post(func() {
					u.busy, u.found, u.ready, u.latest, u.err, u.dialogOpen = false, nil, false, true, "", false
					u.checkedAt = time.Now()
					a.toast = "已是最新版本"
				})
				return
			}
			changed := latest.Version != r.Version || latest.Notes != r.Notes
			r = latest
			if changed {
				a.post(func() {
					u.found = latest
					u.ready = false
					u.checkedAt = time.Now()
				})
			}
		}
		// No deadline over the whole install: on a slow network a download
		// that keeps arriving may take longer than any fixed one (#286).
		// mygo gives up on headers that do not come and on a body that stops.
		shown := -1
		err := r.install(context.Background(), func(done, total int64) {
			if total <= 0 {
				return
			}
			if pct := int(done * 100 / total); pct != shown { // a frame a percent, not a chunk
				shown = pct
				a.post(func() { u.progress = float64(pct) / 100 })
			}
		})
		a.post(func() {
			u.busy = false
			if err != nil {
				u.err = "更新没装上：" + err.Error()
				return
			}
			u.found = r
			u.checkedAt = time.Now()
			u.ready = true
			if u.dialogOpen && !silent { // waited for in the dialog
				a.relaunch()
				return
			}
			a.toast = "v" + r.Version + " 已下载好，点右上角「重启更新」完成更新"
		})
	}()
}

// resumeFlag is the argument that has a relaunched app open an item of the
// hub's timeline, by its Key, at where it stopped.
const resumeFlag = "--resume="

// relaunchApp starts the app anew; tests may replace it to observe
// pre-relaunch flushing without spawning a subprocess.
var relaunchApp = mygo.App.Relaunch

const relaunchNote = "画面卡住、花屏或绿屏时可用，重启后回到正在看的长视频和进度"

// relaunch restarts the app, into the update if one is installed, and opens
// the video the window plays again (#1869). Flush pending debounced settings
// before relaunching so a quick exit or stopGrace timeout cannot drop recent
// changes (#504).
func (a *app) relaunch() {
	if err := a.flushSettings(); err != nil {
		log.Printf("settings: flush before relaunch: %v", err)
	}
	relaunchApp(a.resumeArgs(os.Args[1:])...)
}

// resumeArgs are the arguments args become for a relaunch: with resumeFlag
// naming the video the window plays, a long video's player, whose position
// the hub keeps. A short-video feed or a live room comes back as its mode only.
func (a *app) resumeArgs(args []string) []string {
	args = slices.DeleteFunc(slices.Clone(args), func(s string) bool { return strings.HasPrefix(s, resumeFlag) })
	if !a.isShortVideo() && a.showsPlayer() && !a.biliLivePlaying() && !a.tvLivePlaying() {
		a.hubCheckpointActive()
		if it := a.hubLast; it.ID != "" && !it.Live && it.Source == a.currentHubSource() {
			args = append(args, resumeFlag+it.Key())
		}
	}
	if a.hub != nil {
		_ = a.hub.Flush()
	}
	return args
}

// resumeLaunch opens the item that args name with resumeFlag, as a relaunch
// for an update passes it, where the hub's timeline has it.
func (a *app) resumeLaunch(args []string) {
	for _, arg := range args {
		key, ok := strings.CutPrefix(arg, resumeFlag)
		src, id, ok2 := strings.Cut(key, ":")
		if !ok || !ok2 || a.hub == nil {
			continue
		}
		if it, found := a.hub.Get(hub.Source(src), id); found {
			a.hubOpenItem(it)
		}
		return
	}
}

const (
	sponsorURL    = "https://afdian.com/a/margbug01"
	githubRepoURL = netproxy.PuffinHome
)

// iconAfdian is the Afdian mascot in its brand purple; draw it with ui.Image
// so ui.Icon does not flatten it to one text color.
var iconAfdian = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="#946CE6" d="M9 14.234a.567.567 0 1 0 0 1.134.567.567 0 0 0 0-1.134m5.351 1.705a.567.567 0 1 0 0 1.135.567.567 0 0 0 0-1.135m8.401 1.436c-.189.095-.461.1-.713.013-.169-.06-.352-.116-.534-.172-.339-.104-.904-.276-1.011-.407a.533.533 0 1 0-.853.643c.059.08.139.146.22.209-.816 1.131-4.398 3.382-9.464 2.273-2.283-.5-3.819-1.413-4.444-2.639-.451-.885-.348-1.797-.133-2.293.62-1.29 5.097-4.261 7.955-5.943a.537.537 0 0 0 .188-.733c-.149-.254-.49-.356-.73-.189-.231.135-1.015.601-2.015 1.236-.338-.227-.923-.508-1.86-.6-1.486-.148-4.92-.805-6.029-1.275C2.535 7.162.731 6.27 1.131 5.267c.092-.234.527-.613 1.47-.974a8.5 8.5 0 0 1 1.995-.492l-.212.103c-.642.312-1.343.662-1.813 1.075-.034-.022-.07-.044-.094-.069a.527.527 0 0 0-.754-.017.533.533 0 0 0-.017.756c.19.2.471.35.829.465l.039.014c1.245.383 3.458.336 6.578.211 1.345-.052 2.615-.102 3.674-.082 3.512.07 6.152 1.469 8.07 4.279 1.178 1.725.753 3.426.079 4.903a1.4 1.4 0 0 1-.231-.222.54.54 0 0 0-.75-.085.535.535 0 0 0-.086.751c.109.137.665.778 1.355.724l.037-.002c.021-.003.042.001.064-.003.472-.086.768-.063 1.045.111.367.232.547.37.511.485-.021.073-.076.125-.168.177M8.19 11.418l-.315.231a1.6 1.6 0 0 1-.243-.32c.123-.038.33.007.558.089m14.733 4.356a1.9 1.9 0 0 0-.81-.27c.632-1.544 1.034-3.565-.336-5.572-2.096-3.072-5.101-4.668-8.93-4.744-1.091-.022-2.377.029-3.737.083-1.58.063-3.683.145-5.112.027.285-.155.588-.304.851-.431 1.006-.49 1.797-.872 1.535-1.548-.137-.396-.547-.603-1.219-.618C3.748 2.669.688 3.489.138 4.872c-.31.779-.361 2.282 2.775 3.61 1.29.548 4.934 1.216 6.341 1.355.397.039.701.119.931.205a75 75 0 0 0-.986.664c-.577-.329-1.521-.718-2.226-.237a.94.94 0 0 0-.435.768c-.01.385.224.763.486 1.066-1.038.83-1.877 1.634-2.175 2.253-.332.762-.467 2.008.153 3.224.786 1.544 2.524 2.62 5.166 3.199 3.454.755 6.437.075 8.411-.966 1.099-.579 1.878-1.27 2.257-1.887l.356.113c.169.051.338.103.496.159.522.181 1.1.157 1.545-.068l.025-.013c.336-.177.577-.46.683-.803.285-.922-.528-1.432-1.018-1.74"/></svg>`))

var iconGitHub = fillIcon(`<path d="M12 .5C5.65.5.5 5.65.5 12c0 5.08 3.29 9.39 7.86 10.91.57.1.78-.25.78-.55v-2.16c-3.2.7-3.87-1.36-3.87-1.36-.52-1.33-1.28-1.68-1.28-1.68-1.05-.72.08-.7.08-.7 1.16.08 1.77 1.19 1.77 1.19 1.03 1.76 2.7 1.25 3.36.96.1-.75.4-1.25.73-1.54-2.55-.29-5.23-1.28-5.23-5.68 0-1.25.45-2.28 1.18-3.08-.12-.29-.51-1.46.11-3.04 0 0 .97-.31 3.16 1.18a10.9 10.9 0 0 1 5.76 0c2.19-1.49 3.16-1.18 3.16-1.18.62 1.58.23 2.75.11 3.04.74.8 1.18 1.83 1.18 3.08 0 4.41-2.69 5.38-5.25 5.67.42.36.79 1.07.79 2.15v3.19c0 .31.21.66.79.55A11.51 11.51 0 0 0 23.5 12C23.5 5.65 18.35.5 12 .5z"/>`)

func (a *app) showUpdatePill() bool {
	u := &a.upd
	return u.found != nil && (!u.dismissed || u.busy || u.ready || u.err != "")
}

// updatePill sits in the top-right title bar when a newer version is available
// so it never overlaps the video player or its bottom controls.
func (a *app) updatePill(c *ui.Context) {
	if !a.showUpdatePill() {
		return
	}
	u := &a.upd
	w, _ := c.Size()
	compact := w > 0 && w < 1200
	text := "新版本 v" + u.found.Version
	if compact {
		text = "新版本"
	}
	switch {
	case u.busy && u.progress < 1:
		text = "下载 " + percent(u.progress)
	case u.busy:
		text = "安装中…"
	case u.ready:
		text = "重启更新"
	case u.err != "":
		text = "更新失败"
	}

	b := ui.ButtonBase(c.Key("update-pill")).Height(32).Padding(0, 11, 0, 9).Gap(6).Radius(16).
		AlignItems(ui.Center).FocusRing(false).Label(tl("有新版本 v" + u.found.Version))
	bg := onOff(b.Hovered() || u.dialogOpen, pal.pillHoverBg, pal.pillBg)
	bd := pal.accent.Alpha(onOff(b.Hovered() || u.dialogOpen, float32(0.75), float32(0.45)))
	b.Background(bg).Border(1, bd).Children(func() {
		ui.Box(c).Size(7, 7).Radius(4).Background(pal.accent)
		ui.Text(c, tl(text)).FontSize(12).FontWeight(boldWeight(600)).TextColor(pal.strong).SingleLine()
	})
	if b.Clicked() {
		if u.dialogOpen {
			u.dialogOpen = false
		} else {
			a.openUpdateDialog()
		}
	}
}

// updateDialog shows the found release's version, release notes, download
// progress, and install / dismiss controls over the window.
func (a *app) updateDialog(c *ui.Context) {
	u := &a.upd
	if !u.dialogOpen || u.found == nil {
		u.dialogOpen = false
		return
	}
	r := u.found
	ui.DialogBase(c.Key("update-dialog"), &u.dialogOpen, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.45))
		panel.Width(400).Padding(18, 20, 20, 20).Gap(12).Radius(14).Background(pal.popover).
			Border(1, pal.popoverBd).Shadow(0, 10, 30, -6, pal.cardShadow).Label(tl("发现新版本"))

		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(9, 9).Radius(5).Background(pal.accent)
			title := "发现新版本 v" + r.Version
			switch {
			case u.busy && u.progress < 1:
				title = "正在下载 v" + r.Version
			case u.busy:
				title = "正在安装 v" + r.Version
			case u.ready:
				title = "v" + r.Version + " 已下载好"
			}
			ui.Text(c, tl(title)).FontSize(16).FontWeight(boldWeight(700)).TextColor(pal.strong).Grow(1)
			if cur := mygo.App.Version(); cur != "" {
				ui.Text(c, tl("当前 v"+cur)).FontSize(11.5).TextColor(pal.faint)
			}
			if iconButton(c.Key("close-update"), iconClose, 16, pal.muted, "关闭更新窗口").Clicked() {
				u.dialogOpen = false
			}
		})

		lines := parseReleaseNotes(r.Notes)
		if len(lines) > 0 {
			ui.Column(c).Gap(6).Padding(10, 12).Radius(10).Background(pal.hover).Children(func() {
				ui.Text(c, tl("更新内容")).FontSize(12).FontWeight(boldWeight(600)).TextColor(pal.muted)
				ui.Scroll(c.Key("update-notes")).MaxHeight(180).Gap(6).Children(func() {
					for i, line := range lines {
						ui.Row(c.Key(i)).Gap(8).AlignItems(ui.Start).Children(func() {
							ui.Box(c).Size(5, 5).Radius(3).Background(pal.accent).Margin(6, 0, 0, 0)
							ui.Text(c, tl(line)).FontSize(12.5).TextColor(pal.text).Grow(1).Shrink(1).MinWidth(0)
						})
					}
				})
			})
		} else {
			ui.Text(c, tl("包含最新功能改进与问题修复，点击下方按钮下载并重启应用。")).FontSize(13).TextColor(pal.muted)
		}

		if u.ready {
			ui.Text(c, tl("重启后生效，正在播的长视频会从当前位置接着播；不重启就在下次打开时生效。")).FontSize(12).TextColor(pal.muted)
		} else if u.busy {
			ui.Column(c).Gap(6).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Children(func() {
					status := "正在下载更新，可以放到后台继续看视频"
					right := percent(u.progress)
					if u.progress >= 1 {
						status = "正在安装更新"
						right = ""
					}
					ui.Text(c, tl(status)).FontSize(12).TextColor(pal.muted).Grow(1)
					if right != "" {
						ui.Text(c, tl(right)).FontSize(12).FontWeight(boldWeight(600)).TextColor(pal.strong)
					}
				})
				const trackW = float32(360)
				fillW := max(float32(0), min(trackW, trackW*float32(u.progress)))
				ui.Box(c).Width(trackW).Height(6).Radius(3).Clip().Background(pal.hover).Children(func() {
					if fillW > 0 {
						ui.Box(c).Width(fillW).Height(6).Radius(3).Background(pal.accent)
					}
				})
			})
		} else if u.err != "" {
			ui.Text(c, tl(u.err)).FontSize(12).TextColor(pal.accent).MaxLines(3)
			a.manualUpdateButtons(c)
		}

		ui.Row(c).Gap(8).Justify(ui.End).AlignItems(ui.Center).Margin(4, 0, 0, 0).Children(func() {
			if len(embeddedChangelogReleases()) > 0 {
				histBtn := ui.ButtonBase(c.Key("update-changelog")).Height(32).PaddingX(10).Radius(8).Center().FocusRing(false).Label(tl("历史更新日志"))
				histBtn.Background(onOff(histBtn.Hovered(), pal.hover, ui.Color{})).Children(func() {
					ui.Text(c, tl("历史日志")).FontSize(12.5).TextColor(pal.muted)
				})
				if histBtn.Clicked() {
					a.openChangelog()
				}
			}
			sponsorBtn := ui.ButtonBase(c.Key("update-sponsor")).Height(32).PaddingX(10).Gap(4).Radius(8).Center().FocusRing(false).Label(tl("在爱发电赞助上游作者"))
			sponsorBtn.Background(onOff(sponsorBtn.Hovered(), pal.hover, ui.Color{})).Children(func() {
				ui.Image(c, iconAfdian).Size(14, 14)
				ui.Text(c, tl("赞助上游")).FontSize(12.5).TextColor(pal.muted)
			})
			if sponsorBtn.Clicked() {
				a.openInBrowser(sponsorURL)
			}
			ui.Spacer(c)
			// The second button: put off, or sent behind the video while it downloads.
			laterText := "稍后再说"
			switch {
			case u.busy:
				laterText = "后台下载"
			case u.ready:
				laterText = "稍后重启"
			}
			later := ui.ButtonBase(c.Key("update-later")).Height(32).PaddingX(14).Radius(8).Center().FocusRing(false).Label(tl(laterText))
			later.Background(onOff(later.Hovered(), pal.hover, ui.Color{})).Children(func() {
				ui.Text(c, tl(laterText)).FontSize(13).TextColor(pal.muted)
			})
			if later.Clicked() {
				u.dialogOpen = false
				u.dismissed = !u.busy && !u.ready
			}
			btnText := "更新并重启"
			switch {
			case u.busy && u.progress < 1:
				btnText = "下载中…"
			case u.busy:
				btnText = "安装中…"
			case u.ready:
				btnText = "立即重启"
			case u.err != "":
				btnText = "重试更新"
			}
			primary := ui.ButtonBase(c.Key("update-install")).Height(32).PaddingX(16).Radius(8).Center().FocusRing(false).
				Label(tl(btnText)).Disabled(u.busy)
			primary.Background(onOff(u.busy, pal.hover, onOff(primary.Hovered(), pal.accent.Alpha(0.9), pal.accent))).Children(func() {
				ui.Text(c, tl(btnText)).FontSize(13).FontWeight(boldWeight(600)).TextColor(onOff(u.busy, pal.faint, white))
			})
			if primary.Clicked() {
				if u.ready {
					a.relaunch()
				} else {
					a.installUpdate()
				}
			}
		})
	})
}

func parseReleaseNotes(raw string) []string {
	var out []string
	for _, line := range strings.Split(raw, "\n") {
		s := strings.TrimSpace(line)
		if s == "" || strings.HasPrefix(s, "#") {
			continue
		}
		s = strings.TrimLeft(s, "-*• ")
		s = strings.TrimSpace(s)
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}
