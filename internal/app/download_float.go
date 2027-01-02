package app

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"
)

// The download dock: the top bar's 下载列表 button carries how many jobs are
// under way, and, pressed, shows the jobs below it as a popover — the
// running ones with a progress bar, how far they are and the time left, each
// cancellable there, and a way to the full 下载列表. Where the video takes
// the top bar's room, in 全屏 and 网页全屏, neither shows.

// dlReading is one progress report of a download on its way: done of total,
// in bytes, or in HLS segments when unit is dlUnitSegments.
type dlReading struct {
	done, total int64
	unit        string
}

// dlUnitSegments is the unit of a reading that counts HLS segments fetched.
const dlUnitSegments = "seg"

// dlUnitSeconds is the unit of a reading that counts the milliseconds of
// video got (Bilibili's DASH download reports how much of the duration is
// done).
const dlUnitSeconds = "s"

// showDownload tells how a save goes: the line the job's status shows, and,
// while it runs, a measured reading of how much is done (nil when there is
// none to report).
type showDownload func(status string, reading *dlReading)

// dlProgress is a job's latest reading as the download dock shows it: how
// far it is (bytes, or HLS segments when Unit is dlUnitSegments), how fast
// and the time left.
type dlProgress struct {
	Done, Total int64
	Unit        string
	Speed       float64       // bytes or segments a second
	ETA         time.Duration // 0 when not known yet
}

// known reports whether p has a share of a known total to show.
func (p dlProgress) known() bool { return p.Total > 0 }

// percent is how far p is, 0..100.
func (p dlProgress) percent() int {
	if p.Total <= 0 || p.Done <= 0 {
		return 0
	}
	return int(min(100, p.Done*100/p.Total))
}

// dlMeter turns the readings one download reports into the speed and time
// left the download dock shows. Fed on the UI thread only, as the job's
// status is updated.
type dlMeter struct {
	first     time.Time
	firstDone int64
	lastDone  int64
	unit      string
	total     int64
	speed     float64
	eta       time.Duration
}

// read takes r at now and answers the job's progress with it: the speed is
// how much was got since the first reading, over the time since it (what the
// first reading already held came before its clock started), and the time
// left is that speed over what is still missing. A different unit or total,
// or progress going back (a backup line starting over), resets the meter.
func (m *dlMeter) read(r dlReading, now time.Time) dlProgress {
	if m.first.IsZero() || r.unit != m.unit || r.total > 0 && r.total != m.total || r.done < m.lastDone {
		*m = dlMeter{first: now, firstDone: r.done, lastDone: r.done, unit: r.unit, total: r.total}
	}
	m.lastDone = r.done
	m.eta = 0
	if el := now.Sub(m.first); el > 0 {
		if got := r.done - m.firstDone; got > 0 {
			m.speed = float64(got) / el.Seconds()
			if r.total > r.done {
				m.eta = time.Duration(float64(r.total-r.done) / m.speed * float64(time.Second))
			}
		}
	}
	return dlProgress{Done: r.done, Total: r.total, Unit: r.unit, Speed: m.speed, ETA: m.eta}
}

// reportProgress records a reading of j saving; the meter turns it into how
// far, how fast and how long is left.
func (j *dyDownloadJob) reportProgress(r dlReading) {
	j.prog = j.meter.read(r, time.Now())
}

// resetProgress starts j's meter over, as it starts or starts over.
func (j *dyDownloadJob) resetProgress() {
	j.meter, j.prog = dlMeter{}, dlProgress{}
}

// activeDownloadCount is how many of jobs are under way: saving or queued.
func activeDownloadCount(jobs []*dyDownloadJob) int {
	n := 0
	for _, j := range jobs {
		if j.cancel != nil || j.queued {
			n++
		}
	}
	return n
}

// toggleDownloads opens or folds the download panel below the top bar's
// 下载列表 button. YouTube keeps its own 下载列表 dialog.
func (a *app) toggleDownloads() {
	if a.mode == modeYouTube && a.yt != nil {
		a.openDownloadsList()
		return
	}
	a.dl.floatOpen = !a.dl.floatOpen
}

// downloadDock shows the download jobs below anchor, the top bar's 下载列表
// button, while a.dl.floatOpen: the latest first, each running one with its
// bar, its share and the time left, and a close button to cancel it. It folds
// itself when a press lands outside it, Escape, 收起 or 打开下载列表, and
// view folds it as the top bar goes.
func (a *app) downloadDock(c *ui.Context, anchor ui.Element) {
	w, _ := c.Size()
	ui.PopoverBase(c.Key("dl-float"), anchor, &a.dl.floatOpen, func(panel ui.Element) {
		panel.AttachTo(anchor, ui.AnchorBottomRight, ui.AnchorTopRight).MarginTop(8).
			Width(min(360, max(260, w-48))).Padding(12).Gap(8).Radius(12).
			Background(pal.popover).Border(1, pal.popoverBd).
			Shadow(0, 12, 28, -6, pal.cardShadow).
			Label(tl("下载任务")).Children(func() {
			ui.Row(c.Key("dl-float-head")).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, tl("下载任务")).FontSize(13.5).FontWeight(boldWeight(700)).TextColor(pal.strong).SingleLine().Grow(1).MinWidth(0)
				if ui.Button(c.Key("dl-float-all"), tl("打开下载列表")).Clicked() {
					a.dl.floatOpen, a.dl.open = false, true
				}
				if iconButton(c.Key("dl-float-fold"), iconChevronUp, 14, pal.muted, "收起").Clicked() {
					a.dl.floatOpen = false
				}
			})
			jobs := a.dls().jobs
			if len(jobs) == 0 {
				ui.Text(c, tl("还没有下载任务")).TextColor(pal.muted).FontSize(12.5)
				return
			}
			ui.Scroll(c.Key("dl-float-jobs")).MaxHeight(300).Gap(10).Children(func() {
				for i := len(jobs) - 1; i >= 0; i-- {
					a.downloadFloatJob(c, jobs[i])
				}
			})
		})
	})
}

// downloadFloatJob is one job of the download dock's panel.
func (a *app) downloadFloatJob(c *ui.Context, j *dyDownloadJob) {
	key := "dl-float-job:" + j.Platform + ":" + j.ID
	ui.Column(c.Key(key)).Gap(4).Children(func() {
		ui.Row(c.Key(key + ":title")).AlignItems(ui.Center).Gap(6).Children(func() {
			rawText(c, ytFirstNonEmpty(j.Title, j.Author, j.ID)).FontSize(12.5).TextColor(pal.strong).
				SingleLine().Grow(1).MinWidth(0)
			if j.cancel != nil || j.queued {
				if iconButton(c.Key(key+":cancel"), iconClose, 12, pal.muted, "取消下载").Clicked() {
					if j.cancel != nil {
						j.cancel()
					} else if j.queued {
						j.queued = false
						a.persistDownloads()
					}
				}
			}
		})
		if j.cancel != nil && j.prog.known() {
			f := float32(j.prog.percent()) / 100
			ui.Box(c.Key(key + ":bar")).Height(4).FillWidth().Radius(2).Draw(func(p *ui.Painter, r ui.Rect) {
				p.Fill(r, pal.hairline, r.H/2)
				p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W * f, H: r.H}, pal.accent, r.H/2)
			})
		}
		ui.Text(c, tl(a.downloadFloatLine(j))).FontSize(11.5).TextColor(pal.muted).SingleLine()
	})
}

// downloadFloatLine is what a job's row says under its name: its share and
// the time left while it saves with a known total, else how it is going or
// went.
func (a *app) downloadFloatLine(j *dyDownloadJob) string {
	switch {
	case j.cancel != nil:
		if p := j.prog; p.known() {
			if p.ETA > 0 {
				return tl(fmt.Sprintf("%d%% · 剩余 %s", p.percent(), clock(p.ETA)))
			}
			return fmt.Sprintf("%d%%", p.percent())
		}
		return tl(ytFirstNonEmpty(j.status, "下载中…"))
	case j.queued:
		return tl("等待中")
	default:
		return tl(j.state())
	}
}
