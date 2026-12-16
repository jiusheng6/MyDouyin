package app

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"douyin/internal/media"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// The Windows implementation can ask before restoring any player or window.
var promptSoftwarePlayback func() bool

type playbackGuard struct {
	dir, marker string
	drained     bool
	writer      *playbackWriter
}

// No playback identifiers, URLs, titles or account data are needed for recovery.
// Only the instance holding the application lock can own this marker.
func (a *app) beginPlaybackGuard(dir string, confirm func() bool) {
	if dir == "" || os.MkdirAll(dir, 0o755) != nil {
		return
	}
	g := &playbackGuard{dir: dir}
	a.playbackGuard = g
	path := filepath.Join(dir, "player-running")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	switch {
	case err == nil:
		f.Close()
		g.marker = path
	case errors.Is(err, os.ErrExist):
		if fi, e := os.Lstat(path); e == nil && fi.Mode().IsRegular() && fi.Size() == 0 {
			g.marker = path
			if !a.mpvDisabled && !a.mpvSoftware && confirm() {
				a.mpvSafeOnce = true
				a.setMPVDisabled(false)
			}
		}
	default:
		log.Printf("player recovery: %v", err)
	}
	a.setPlaybackLog(!a.mpvLogOff)
}

func (a *app) finishPlaybackGuard(clean bool) {
	g := a.playbackGuard
	if g == nil {
		return
	}
	active, closing := media.MPVSessionCounts()
	if g.writer != nil {
		media.SetMPVDiagnosticSink(nil)
		g.writer.record(fmt.Sprintf("shutdown clean=%t drained=%t active=%d closing=%d", clean, g.drained, active, closing))
		g.writer.close()
	}
	if clean && g.drained && active == 0 && g.marker != "" {
		if err := os.Remove(g.marker); err != nil {
			log.Printf("player recovery: %v", err)
		}
	}
	a.playbackGuard = nil
}

// Writes happen off the playback and UI threads. A slow disk can drop
// samples, but must never pause playback or block the window on exit.
type playbackWriter struct {
	lines      chan string
	stop, done chan struct{}
}

func (w *playbackWriter) record(line string) {
	select {
	case w.lines <- time.Now().Format("2006/01/02 15:04:05.000 ") + line + "\n":
	default:
	}
}

func (w *playbackWriter) run(file *logFile) {
	defer close(w.done)
	defer func() {
		if file.f != nil {
			file.f.Close()
		}
	}()
	for {
		select {
		case line := <-w.lines:
			file.Write([]byte(line))
		case <-w.stop:
			// A callback may still be in flight. Never close the data channel.
			for range len(w.lines) {
				file.Write([]byte(<-w.lines))
			}
			return
		}
	}
}

func (w *playbackWriter) close() {
	close(w.stop)
	select {
	case <-w.done:
	case <-time.After(300 * time.Millisecond):
		log.Print("player diagnostics: flush timeout")
	}
}

func (a *app) setPlaybackLog(on bool) {
	a.mpvLogOff = !on
	g := a.playbackGuard
	if g == nil || (g.writer != nil) == on {
		return
	}
	if !on {
		media.SetMPVDiagnosticSink(nil)
		g.writer.close()
		g.writer = nil
		return
	}
	file := &logFile{path: filepath.Join(g.dir, "playback.log")}
	if err := file.open(); err != nil {
		log.Printf("player diagnostics: %v", err)
		return
	}
	w := &playbackWriter{lines: make(chan string, 128), stop: make(chan struct{}), done: make(chan struct{})}
	g.writer = w
	go w.run(file)
	w.record(fmt.Sprintf("diagnostics enabled system=%t software=%t temporary=%t", a.mpvDisabled, a.mpvSoftware, a.mpvSafeOnce))
	media.SetMPVDiagnosticSink(w.record)
}

func (a *app) playbackSettingsRows(s *settingsUI) {
	note := "新打开的视频优先使用显卡解码，不支持时自动改用 CPU"
	cur := "自动硬解"
	if a.mpvSafeOnce {
		note = "本次启动临时使用 CPU 解码，下次启动恢复自动硬解"
		cur = "本次软解"
	} else if a.mpvSoftware {
		note = "新打开的视频仅使用 CPU 解码，界面绘制仍可能使用显卡"
		cur = "强制软解"
	}
	s.row("视频解码", note, func() {
		opts := []string{"自动硬解", "强制软解"}
		if a.mpvSafeOnce {
			opts = append(opts, "本次软解")
		}
		s.seg("mpvDecode", "视频解码方式", cur, opts, func(v string) {
			a.mpvSafeOnce = false
			a.mpvSoftware = v == "强制软解"
			a.setMPVDisabled(false)
		})
	})
	c := s.c
	desc := "在本机 playback.log 记录解码器、缓存、掉帧和资源释放情况"
	if a.playbackGuard != nil && !a.mpvLogOff && a.playbackGuard.writer == nil {
		desc = "无法写入播放日志，请检查日志目录的写入权限"
	}
	s.row("播放诊断", desc, func() {
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			active, closing := media.MPVSessionCounts()
			ui.Text(c, tl(fmt.Sprintf("使用中 %d · 释放中 %d", active-closing, closing))).FontSize(12).TextColor(pal.muted)
			c.After(time.Second)
			if ui.Button(c.Key("playback-folder"), tl("打开日志目录")).Clicked() {
				if err := mygo.Shell.OpenPath(logDir()); err != nil {
					a.toast = "打不开日志文件夹：" + err.Error()
				}
			}
			on := !a.mpvLogOff
			if ui.Switch(c.Key("playbackLog"), &on).Label(tl("播放诊断开关")).Changed() {
				a.setPlaybackLog(on)
			}
		})
	})
}
