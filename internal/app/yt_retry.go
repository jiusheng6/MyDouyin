package app

import (
	"context"
	"log"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/yt"
)

const (
	// ytDetailFirstTry is how long the first request for the comments and
	// related videos may take: they come in 1 to 2 s, so one that hangs is
	// asked again rather than waited out.
	ytDetailFirstTry = 10 * time.Second

	// A video that stands still shows the spinner, then 重新加载. The stream
	// opens in 1 to 10 s, so its own wait offers it later.
	ytStallSpinner = 3 * time.Second
	ytStallOffer   = 8 * time.Second
	ytLoadOffer    = 12 * time.Second
)

// ytDetailLoad is the request for what the stream does without: comments,
// related videos and the account's part. It outlives a stream opened again.
type ytDetailLoad struct {
	loading bool
	err     string
	gen     int
	stop    context.CancelFunc
}

func (d *ytDetailLoad) cancel() {
	if d.stop != nil {
		d.stop()
		d.stop = nil
	}
	d.gen++
	d.loading = false
}

// ytLoadDetail asks for yp's details, a second time when the first fails.
func (a *app) ytLoadDetail(yp *ytPlayer, needPage, needAccount bool) {
	y := a.yt
	if y == nil || y.svc == nil || y.player != yp {
		return
	}
	d := &yp.details
	d.cancel()
	ctx, stop := context.WithCancel(context.Background())
	d.stop, d.loading, d.err = stop, true, ""
	gen, svc := d.gen, y.svc
	id, channel, list := yp.video.ID, yp.detail.ChannelID, yp.video.PlaylistID
	ask := func(limit time.Duration) (yt.VideoDetail, error) {
		tctx, cancel := context.WithTimeout(ctx, limit)
		defer cancel()
		if lists, ok := svc.(yt.PlaylistDetailer); ok && list != "" {
			return lists.WatchDetailInPlaylist(tctx, id, channel, list)
		}
		return svc.WatchDetail(tctx, id, channel, needPage)
	}
	go func() {
		defer stop()
		det, err := ask(ytDetailFirstTry)
		if err != nil && ctx.Err() == nil {
			log.Printf("youtube: details of %s, asking again: %v", id, err)
			det, err = ask(ytRequestTimeout)
		}
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			log.Printf("youtube: details of %s: %v", id, err)
		}
		a.postTab(y, func() {
			if a.yt != y || y.player != yp || d.gen != gen {
				return
			}
			d.loading = false
			if err != nil {
				d.err = err.Error()
			}
			mergeYTWatchDetail(yp, det, needAccount && (err == nil || det.ID != ""))
			if list != "" {
				yp.mergePlaylist(det.Playlist)
			}
			if yp.finished && a.ytAutoAdvance(yp) {
				return
			}
			a.ytStartComments(yp)
		})
	}()
}

// ytStartComments loads the first comments once yp's details tell where they
// are, unless they are there or on their way.
func (a *app) ytStartComments(yp *ytPlayer) {
	cf := yp.comments
	if tok := yp.detail.CommentsToken; tok != "" && len(cf.items) == 0 && !cf.loading {
		cf.token = tok
		a.ytLoadComments(yp, true)
	}
}

// ytDrawerEmpty stands where yp's comments or related videos would, with none
// there: on their way, failed with err, or none, the last two with a way to
// ask again.
func (a *app) ytDrawerEmpty(c *ui.Context, yp *ytPlayer, coming bool, loading, none, err string, again func()) {
	ui.Column(c.Key("yt-drawer-empty")).AlignItems(ui.Center).Gap(8).Children(func() {
		// Before the watch answer nothing tells that there are none.
		if coming || yp.details.loading || yp.loading && yp.session == nil {
			ui.Text(c, tl(loading)).FontSize(12.5).TextColor(pal.faint)
			return
		}
		text, label := none, "重新加载"
		if err != "" {
			text, label = "载入失败："+err, "重试"
		}
		ui.Text(c, tl(text)).FontSize(12.5).TextColor(pal.faint).TextAlign(ui.Center).MaxLines(4)
		if ui.Button(c.Key("yt-drawer-again"), tl(label)).Clicked() {
			again()
		}
	})
}

// ytStall times how long a video that should play, or a stream that should
// open, has not moved on.
type ytStall struct {
	loading bool
	gen     int
	at      time.Duration
	since   time.Time
}

// stalledFor is how long yp, at at, has stood still, 0 when it is not to
// move: paused, over, failed, or held back by the server, which counts down.
func (yp *ytPlayer) stalledFor(c *ui.Context, at time.Duration) time.Duration {
	s, now := &yp.stall, c.Now()
	held := yp.serverWait > 0 && (yp.serverWaitFrom.IsZero() || now.Sub(yp.serverWaitFrom) < yp.serverWait)
	still := yp.errMsg == "" && !held && (yp.loading || yp.pl.vp != nil && !yp.paused && !yp.finished)
	if next := (ytStall{yp.loading, yp.loadGen, at, s.since}); !still || s.since.IsZero() || next != *s {
		next.since = now
		*s = next
	}
	if still {
		c.After(500 * time.Millisecond)
	}
	return now.Sub(s.since)
}

// ytStallOverlay covers a stage standing still: the spinner, and once the
// wait is long, 重新加载 where the video got to.
func (a *app) ytStallOverlay(c *ui.Context, yp *ytPlayer, stalled time.Duration) {
	seekSpinner(c, "yt-stall")
	if stalled < ytStallOffer {
		return
	}
	ui.Column(c.Key("yt-stall-offer")).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().PaddingTop(110).PassThrough().ZIndex(14).Children(func() {
		a.ytReloadButton(c, yp)
	})
}

func (a *app) ytReloadButton(c *ui.Context, yp *ytPlayer) {
	if ui.Button(c.Key("yt-reload"), tl("重新加载")).Clicked() {
		log.Printf("youtube: %s opened again by hand at %v", yp.video.ID, yp.resume.Round(time.Second))
		a.ytLoadWatchAndPlay(yp, yp.resume)
	}
}
