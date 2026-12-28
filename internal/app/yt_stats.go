package app

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"douyin/internal/media"
	"douyin/internal/yt"
	"github.com/egoist/mygo/ui"
)

var ytStatsIcon = strokeIcon(`<path d="M3 3v17h18M8 15v-5m5 5V4m5 11V8" />`)

type ytPlaybackStats struct {
	open     bool
	openedIn time.Duration
	next     time.Time
	sample   media.PlaybackStats
}

func (yp *ytPlayer) playbackIdentityLabel() string {
	if yp.session == nil {
		return "—"
	}
	switch yp.session.Identity {
	case yt.PlaybackGuest:
		return tl("游客播放")
	case yt.PlaybackWeb:
		return tl("网页已登录 · 会员未确认")
	case yt.PlaybackPremium:
		return tl("网页已登录 · Premium")
	default:
		return tl("网页登录未确认")
	}
}

func (yp *ytPlayer) statsButton(c *ui.Context) {
	btn := iconButton(c.Key("yt-stats-btn"), ytStatsIcon, 16, white, "详细统计信息").
		Tooltip(tl("详细统计信息")).AccessSelected(yp.stats.open)
	if yp.stats.open {
		btn.Background(pal.accent.Alpha(0.85)).Radius(7)
	}
	if btn.Clicked() {
		yp.stats.open = !yp.stats.open
		yp.stats.next = time.Time{}
		yp.audioOpen, yp.qualityOpen, yp.speedOpen, yp.volumeOpen, yp.subtitleOpen = false, false, false, false, false
	}
}

func ytStatsCodec(codec string) string {
	codec = strings.TrimSpace(codec)
	prefix, _, _ := strings.Cut(strings.ToLower(codec), ".")
	switch prefix {
	case "avc1", "avc3", "h264":
		return "H.264"
	case "hev1", "hvc1", "hevc", "h265":
		return "HEVC"
	case "av01", "av1":
		return "AV1"
	case "vp09", "vp9":
		return "VP9"
	case "vp08", "vp8":
		return "VP8"
	}
	return ytFirstNonEmpty(codec, "—")
}

// Supplement decoded metadata only from the selected track. A preference
// like 2160p can be quite different from what YouTube actually offered.
func (yp *ytPlayer) readStats() media.PlaybackStats {
	s := media.ReadPlaybackStats(yp.pl.live)
	if src := yp.stream.opts.SABR; src != nil {
		if s.Width <= 0 || s.Height <= 0 {
			s.Width, s.Height = src.Video.Width, src.Video.Height
		}
		if s.Codec == "" {
			s.Codec = src.Video.Codecs
		}
	}
	if (s.Width <= 0 || s.Height <= 0) && yp.pl.vp != nil {
		s.Width, s.Height = yp.pl.vp.Size()
	}
	return s
}

func ytStatsRate(bps float64) string {
	switch {
	case bps >= 1e9:
		return fmt.Sprintf("%.2f GB/s", bps/1e9)
	case bps >= 1e6:
		return fmt.Sprintf("%.2f MB/s", bps/1e6)
	case bps >= 1e3:
		return fmt.Sprintf("%.0f KB/s", bps/1e3)
	default:
		return fmt.Sprintf("%.0f B/s", bps)
	}
}

func (yp *ytPlayer) statsPanel(c *ui.Context, stage ui.Rect, theater bool) bool {
	st := &yp.stats
	if !st.open || yp.pl.vp == nil || stage.W <= 0 {
		return false
	}
	now := c.Now()
	if !now.Before(st.next) {
		st.sample = yp.readStats()
		st.next = now.Add(500 * time.Millisecond)
	}
	c.After(st.next.Sub(now))

	s := st.sample
	speed, buffer, drops, startup, resolution := "—", "—", "—", "—", "—"
	if s.SpeedKnown {
		speed = ytStatsRate(s.BytesPerSec)
	}
	if s.BufferKnown {
		buffer = fmt.Sprintf("%.1f s", s.Buffered.Seconds())
	}
	if s.DropsKnown {
		drops = strconv.FormatInt(s.Dropped, 10)
	}
	if st.openedIn > 0 {
		startup = fmt.Sprintf("%d ms", max(1, st.openedIn.Round(time.Millisecond).Milliseconds()))
	}
	if s.Width > 0 && s.Height > 0 {
		resolution = fmt.Sprintf("%d × %d", s.Width, s.Height)
		if yp.curFPS > 0 {
			resolution += fmt.Sprintf(" · %d fps", yp.curFPS)
		}
	}

	width := min(float32(326), stage.W-20)
	// Leave room for the two-line control bar, including its stats toggle.
	compact := stage.H < onOff(theater, float32(420), 380) || width < 300
	short := stage.H < onOff(theater, float32(350), 310)
	gap := onOff(compact, float32(1), 6)
	top := onOff(theater, float32(48), 10)
	muted := ui.RGB(187, 197, 213)
	blue := ui.RGB(120, 205, 255)
	mint := ui.RGB(99, 225, 184)
	line := ui.RGBA(255, 255, 255, 0.12)
	p := ui.Column(c.Key("yt-stats")).Absolute().Left(10).Top(top).Width(width).Padding(6, 12, 10, 12).
		AlignItems(ui.Stretch).Gap(gap).Radius(12).Clip().ZIndex(17).
		Background(ui.RGBA(17, 22, 32, 0.94)).Border(1, line)
	if short {
		gap = 0
		p.Top(onOff(theater, float32(41), 6)).Padding(0, 10).Gap(0)
	} else if compact {
		p.Padding(3, 12)
	}
	p.Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(7).Children(func() {
			if width >= 300 {
				ui.Icon(c, ytStatsIcon).Size(15, 15).TextColor(blue)
			}
			ui.Text(c, tl("详细统计信息")).FontSize(13).FontWeight(boldWeight(600)).TextColor(white).SingleLine()
			ui.Box(c).Grow(1)
			ui.Text(c, rawStr(ytFirstNonEmpty(s.Engine, "—"))).FontSize(11).FontWeight(500).
				TextColor(muted).Padding(3, 6).Radius(5).Background(ui.RGBA(255, 255, 255, 0.09)).
				SingleLine().Shrink(1).MinWidth(0)
			if iconButton(c.Key("yt-stats-close"), iconClose, 12, muted, "关闭统计信息").Height(onOff(short, float32(23), 28)).Clicked() {
				st.open = false
			}
		})
		ui.Box(c).Height(1).Background(line)
		ui.Row(c).AlignItems(ui.Center).PaddingY(gap).Children(func() {
			metric := func(label, value string, color ui.Color) {
				ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(onOff(short, float32(0), 2)).Children(func() {
					ui.Text(c, tl(label)).FontSize(11.5).TextColor(muted).SingleLine()
					ui.Text(c, rawStr(value)).FontSize(onOff(compact, float32(15), 17)).FontWeight(boldWeight(600)).
						TextColor(onOff(value == "—", muted, color)).SingleLine()
				})
			}
			metric("下载速度 · 近 4 秒", speed, blue)
			ui.Box(c).Size(1, 30).Background(line)
			ui.Box(c).Width(12)
			metric("缓存剩余", buffer, mint)
		})
		ui.Box(c).Height(1).Background(line)
		row := func(left, value string) {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tl(left)).FontSize(12).TextColor(muted).SingleLine()
				ui.Box(c).Grow(1)
				ui.Text(c, rawStr(value)).FontSize(12).FontWeight(500).TextColor(white).SingleLine().Shrink(1).MinWidth(0)
			})
		}
		row("播放身份", yp.playbackIdentityLabel())
		if s.Engine == "libmpv" {
			row("视频解码", decoderLabel(s.Decoder))
		}
		if short {
			row(resolution, ytStatsCodec(s.Codec))
			row(tl("掉帧")+"  "+drops, tl("起播耗时")+"  "+startup)
			return
		}
		row("分辨率", resolution)
		row("视频编码", ytStatsCodec(s.Codec))
		row("掉帧", drops)
		row("起播耗时", startup)
	})
	return p.Hovered()
}
