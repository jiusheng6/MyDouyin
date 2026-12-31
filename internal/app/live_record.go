package app

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	livepkg "douyin/internal/live"
	"github.com/egoist/mygo/ui"
)

type liveRecording struct {
	cancel  context.CancelFunc
	done    chan struct{}
	started time.Time
}

func (l *liveApp) stopRecordings() {
	if l != nil {
		for _, cell := range l.cells {
			cell.stopRecording()
		}
	}
}

func (cell *liveCell) stopRecording() {
	if rec := cell.recording; rec != nil {
		rec.cancel()
		<-rec.done
		cell.recording = nil
	}
}

func liveStreamHeaders(plan livepkg.StreamPlan) map[string]string {
	headers := make(map[string]string, len(plan.Headers)+2)
	for k, v := range plan.Headers {
		headers[k] = v
	}
	if plan.Referer != "" && headers["Referer"] == "" {
		headers["Referer"] = plan.Referer
	}
	if headers["User-Agent"] == "" {
		headers["User-Agent"] = livepkg.DesktopUA
	}
	return headers
}

func (a *app) liveRecordButton(c *ui.Context, l *liveApp, cell *liveCell, key string) {
	rec := cell.recording
	label, text, dot := "开始录制", tl("录制"), white
	if rec != nil {
		label, text, dot = "停止录制", "…", ui.RGB(255, 66, 85)
		if !rec.started.IsZero() {
			text = clock(time.Since(rec.started).Truncate(time.Second))
			c.After(time.Second)
		}
	}
	b := ui.ButtonBase(c.Key(key + "-record")).Height(20).PaddingX(7).Radius(5).Background(ui.RGBA(0, 0, 0, 0.72)).Center().Label(tl(label)).Tooltip(tl(label))
	b.Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(5).Children(func() {
			ui.Box(c).Size(7, 7).Radius(4).Background(dot)
			rawText(c, text).FontSize(11).FontWeight(boldWeight(600)).TextColor(white).SingleLine()
		})
	})
	if b.Clicked() {
		if rec != nil {
			rec.cancel()
		} else {
			a.liveStartRecording(l, cell)
		}
	}
}

func (a *app) liveStartRecording(l *liveApp, cell *liveCell) {
	ctx, cancel := context.WithCancel(l.session)
	rec := &liveRecording{cancel: cancel, done: make(chan struct{})}
	cell.recording = rec
	notify := func(msg string) {
		if cell.owner != nil {
			cell.owner.toast = msg
			a.liveInvalidateWindows()
		} else {
			a.toast = msg
		}
	}
	notify("正在连接录制流")
	// Entering a PandaLive room again takes another admission, and with the
	// remote server another player to release: record the one playing.
	dir, follow := a.liveRecordDir, a.liveRecordFollow || cell.platform == livepkg.PlatformPandaLive
	name := hgFileName(string(cell.platform) + "-" + browserTabSnippet(browserFirstNonEmpty(cell.anchor, cell.roomID), 48))
	client, svc := l.streamClient(cell.platform), l.service()
	req := livepkg.StreamRequest{Platform: cell.platform, RoomID: cell.roomID, VideoID: cell.videoID, AutoHighest: true, SupportsHEVC: true}
	plan, src := cell.plan, liveStreamCand{proto: cell.activeProto, url: cell.activeURL}
	go func() {
		defer cancel()
		var err error
		if !follow {
			resolve, stop := context.WithTimeout(ctx, 15*time.Second)
			plan, err = svc.ResolveStream(resolve, req)
			stop()
			if plan.FlvURL != "" {
				src = liveStreamCand{proto: "FLV", url: plan.FlvURL}
			} else if candidates := buildLiveStreamCandidates(plan, 0, false); len(candidates) > 0 {
				src = candidates[0]
			} else if err == nil {
				err = errRecordingStream
			}
		}
		saved := false
		if err == nil {
			err = saveLiveStream(ctx, cmp.Or(plan.MediaClient, client), liveStreamHeaders(plan), src, dir, name, func() {
				saved = true
				a.post(func() {
					if cell.recording == rec {
						rec.started = time.Now()
						notify("已开始录制")
					}
				})
			})
		}
		close(rec.done)
		msg := onOff(saved, "录制已保存", "录制已停止")
		if err != nil && !errors.Is(err, context.Canceled) {
			msg = onOff(saved, "录制中断，已保留已录内容", "录制失败，请检查直播流和保存路径")
		}
		a.post(func() {
			if cell.recording == rec {
				cell.recording = nil
				notify(msg)
			}
		})
	}()
}

var errRecordingStream = errors.New("invalid live recording stream")

func saveLiveStream(ctx context.Context, client *http.Client, headers map[string]string, src liveStreamCand, dir, name string, started func()) error {
	if dir == "" {
		root, err := downloadsDir()
		if err != nil {
			return err
		}
		dir = filepath.Join(root, "MyLive")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	ext := onOff(src.proto == "HLS", ".ts", ".flv")
	f, err := os.CreateTemp(dir, name+time.Now().Format("-20060102-150405-")+"*"+ext)
	if err != nil {
		return err
	}
	// Only commit complete FLV tags or TS segments. A cancelled read leaves the previous boundary intact.
	var written int64
	stream, cancel := context.WithCancel(ctx)
	defer cancel()
	idle := time.AfterFunc(45*time.Second, cancel)
	defer idle.Stop()
	write := func(data []byte) error {
		idle.Reset(45 * time.Second)
		if _, err := f.Write(data); err != nil {
			_ = f.Truncate(written)
			return err
		}
		if written == 0 {
			started()
		}
		written += int64(len(data))
		return nil
	}
	switch src.proto {
	case "FLV":
		err = recordFLV(stream, client, headers, src.url, write)
	case "HLS":
		err = recordHLS(stream, client, headers, src.url, write)
	default:
		err = errRecordingStream
	}
	closeErr := f.Close()
	if written == 0 {
		_ = os.Remove(f.Name())
	}
	if closeErr != nil {
		return closeErr
	}
	if errors.Is(err, context.Canceled) && ctx.Err() == nil {
		return context.DeadlineExceeded
	}
	return err
}

func recordFLV(ctx context.Context, client *http.Client, headers map[string]string, src string, write func([]byte) error) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src, nil)
	if err != nil {
		return err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errRecordingStream
	}
	r := bufio.NewReader(resp.Body)
	var block bytes.Buffer
	if _, err = io.CopyN(&block, r, 9); err != nil {
		return err
	}
	h := block.Bytes()
	offset := binary.BigEndian.Uint32(h[5:])
	if string(h[:3]) != "FLV" || offset < 9 || offset > 1<<20 {
		return errRecordingStream
	}
	if _, err = io.CopyN(&block, r, int64(offset)-9+4); err != nil {
		return err
	}
	for {
		tag, err := r.Peek(11)
		if err == io.EOF && r.Buffered() == 0 && block.Len() == 0 {
			return nil
		}
		if err != nil {
			return err
		}
		size := int64(binary.BigEndian.Uint32(tag[:4]) & 0xffffff)
		if _, err = io.CopyN(&block, r, 11+size+4); err != nil {
			return err
		}
		if err = write(block.Bytes()); err != nil {
			return err
		}
		block.Reset()
	}
}

func recordHLS(ctx context.Context, client *http.Client, headers map[string]string, src string, write func([]byte) error) error {
	var next int64
	for {
		body, base, err := hlsPlaylist(ctx, client, headers, src)
		if err != nil {
			return err
		}
		src = base.String()
		segs, ended, err := hlsParseSegments(body, base)
		if err != nil {
			return err
		}
		if next == 0 && !ended && len(segs) > 3 {
			segs = segs[len(segs)-3:]
		}
		for _, seg := range segs {
			if seg.seq < next {
				continue
			}
			if seg.init != "" || seg.key != "" {
				return errRecordingStream
			}
			data, err := hlsFetch(ctx, client, headers, seg.url, 64<<20)
			if err != nil {
				return err
			}
			if len(data) == 0 || data[0] != 0x47 || len(data)%188 != 0 {
				return errRecordingStream
			}
			if err = write(data); err != nil {
				return err
			}
			next = seg.seq + 1
		}
		if ended {
			if next == 0 {
				return errRecordingStream
			}
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}
