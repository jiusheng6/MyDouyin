package aisub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	WhisperLiveID      = "whisper-live-large-v3-turbo"
	whisperLiveModelID = "large-v3-turbo"
	whisperLiveAddr    = "127.0.0.1:8080"
	whisperLiveURL     = "http://" + whisperLiveAddr
)

func WhisperLiveModel() LocalModel {
	return LocalModel{ID: WhisperLiveID, Name: "Faster-Whisper Large v3 Turbo", Filename: "model.bin", Size: 1617884929}
}

func (c Config) UsesWhisperLive() bool {
	return c.LocalASR && c.WhisperModel == WhisperLiveID
}

// Validation runs while drawing the player. Do not connect, execute anything
// or repeatedly scan the installation while a settings page is open.
var liveProbeCache struct {
	sync.Mutex
	dir string
	at  time.Time
	err error
}

func (c Config) WhisperLiveStatus() error {
	dir := strings.TrimSpace(c.WhisperLiveDir)
	liveProbeCache.Lock()
	defer liveProbeCache.Unlock()
	if dir != liveProbeCache.dir || time.Since(liveProbeCache.at) >= 2*time.Second {
		liveProbeCache.dir, liveProbeCache.at = dir, time.Now()
		liveProbeCache.err = checkWhisperLiveDir(dir)
	}
	return liveProbeCache.err
}

func checkWhisperLiveDir(dir string) error {
	if !LocalSupported() {
		return errors.New("本地字幕模型暂仅支持 Windows x64")
	}
	// The service folder contains executable code, unlike DownloadDir.
	if !filepath.IsAbs(dir) || len(filepath.VolumeName(dir)) != 2 || !whisperLiveLocalDrive(filepath.VolumeName(dir)+string(filepath.Separator)) {
		return errors.New("请选择本机可信的 Whisper Live 服务目录")
	}
	present := func(path string) bool {
		info, err := os.Stat(filepath.Join(dir, path))
		return err == nil && info.Mode().IsRegular() && info.Size() > 0
	}
	for _, f := range []string{".venv/Scripts/python.exe", "server.py", "diagnostics/sample.wav"} {
		if !present(f) {
			return errors.New("服务目录缺少 server.py、Python 虚拟环境或自检样音")
		}
	}
	for _, f := range []string{"model.bin", "config.json", "tokenizer.json"} {
		if !present(filepath.Join("models", whisperLiveModelID, f)) {
			return errors.New("未找到完整的 large-v3-turbo 模型")
		}
	}
	return nil
}

var whisperLiveHTTP = &http.Client{
	Transport:     &http.Transport{IdleConnTimeout: 10 * time.Second},
	CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
}

type whisperHealth struct {
	Service, Model, Device string
	PID                    int
	Ready                  bool
}

var errWhisperPort = errors.New("本机 8080 端口已被占用，未连接到 Whisper Live large-v3-turbo")

func probeWhisperLive(ctx context.Context) (whisperHealth, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, whisperLiveURL+"/health", nil)
	if err != nil {
		return whisperHealth{}, err
	}
	resp, err := whisperLiveHTTP.Do(req)
	if err != nil {
		return whisperHealth{}, err
	}
	defer resp.Body.Close()
	var h whisperHealth
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&h) != nil ||
		!h.Ready || h.Service != "whisper-live" || h.Model != whisperLiveModelID || h.PID <= 0 {
		return whisperHealth{}, errWhisperPort
	}
	return h, nil
}

type whisperProcess interface {
	alive() bool
	owns(pid int) bool
	close()
}

// A service found running before the first lease is borrowed, never stopped.
// Only a process in our Windows job may receive a shutdown request.
func startWhisperLive(ctx context.Context, dir string) (whisperHealth, func(), error) {
	if err := checkWhisperLiveDir(dir); err != nil {
		return whisperHealth{}, nil, err
	}
	d := net.Dialer{Timeout: time.Second}
	if conn, err := d.DialContext(ctx, "tcp4", whisperLiveAddr); err == nil {
		conn.Close()
		h, err := probeWhisperLive(ctx)
		if err != nil {
			return whisperHealth{}, nil, errWhisperPort
		}
		return h, func() {}, nil
	}
	if err := ctx.Err(); err != nil {
		return whisperHealth{}, nil, err
	}
	proc, err := launchWhisperLive(dir)
	if err != nil {
		return whisperHealth{}, nil, fmt.Errorf("无法启动本地 Whisper Live：%w", err)
	}
	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			proc.close()
			return whisperHealth{}, nil, ctx.Err()
		case <-tick.C:
		}
		if !proc.alive() {
			proc.close()
			return whisperHealth{}, nil, errors.New("Whisper Live 启动失败，请检查 CUDA、模型和本机 8080 端口")
		}
		h, err := probeWhisperLive(ctx)
		if err != nil && !errors.Is(err, errWhisperPort) {
			continue
		}
		if err != nil || !proc.owns(h.PID) {
			proc.close()
			return whisperHealth{}, nil, errWhisperPort
		}
		return h, func() {
			defer proc.close()
			if !proc.owns(h.PID) {
				return
			}
			flag := filepath.Join(dir, "diagnostics", fmt.Sprintf("stop-%d", h.PID))
			f, err := os.OpenFile(flag, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if err != nil {
				return
			}
			f.Close()
			defer os.Remove(flag)
			deadline := time.Now().Add(4 * time.Second)
			for proc.alive() && time.Now().Before(deadline) {
				time.Sleep(80 * time.Millisecond)
			}
		}, nil
	}
}

// Sessions in the main window, MyLive and the settings test share one
// model. A short idle grace absorbs a close/open pair when switching videos.
type modelPool[T any] struct {
	mu      sync.Mutex
	current *modelRun[T]
	name    string
	start   func(context.Context, string) (T, func(), error)
	grace   time.Duration
}

type modelRun[T any] struct {
	dir         string
	refs        int
	ready, done chan struct{}
	ctx         context.Context
	cancel      context.CancelFunc
	value       T
	err         error
	idle        *time.Timer
}

type whisperPool = modelPool[whisperHealth]

var sharedWhisper = whisperPool{name: "Whisper Live", start: startWhisperLive, grace: time.Second}

func (c Config) acquireWhisperLive(ctx context.Context) (func(), error) {
	h, release, err := sharedWhisper.acquire(ctx, filepath.Clean(c.WhisperLiveDir))
	if err != nil {
		return nil, err
	}
	c.workers.livePID = h.PID
	c.workers.speech.device = "Whisper Live " + strings.ToUpper(h.Device)
	return release, nil
}

func (p *modelPool[T]) acquire(ctx context.Context, dir string) (T, func(), error) {
	var zero T
	for {
		if err := ctx.Err(); err != nil {
			return zero, nil, err
		}
		p.mu.Lock()
		r := p.current
		if r != nil && (r.ctx.Err() != nil || !strings.EqualFold(dir, r.dir)) {
			if r.refs > 0 && r.ctx.Err() == nil {
				p.mu.Unlock()
				return zero, nil, fmt.Errorf("另一字幕会话正在使用不同的 %s 目录", p.name)
			}
			r.cancel()
			p.mu.Unlock()
			select {
			case <-ctx.Done():
				return zero, nil, ctx.Err()
			case <-r.done:
				continue
			}
		}
		if r == nil {
			r = &modelRun[T]{dir: dir, ready: make(chan struct{}), done: make(chan struct{})}
			r.ctx, r.cancel = context.WithCancel(context.Background())
			p.current = r
			go p.run(r)
		}
		if r.idle != nil {
			r.idle.Stop()
			r.idle = nil
		}
		r.refs++
		p.mu.Unlock()
		release := sync.OnceFunc(func() { p.release(r) })
		select {
		case <-ctx.Done():
			release()
			return zero, nil, ctx.Err()
		case <-r.ready:
			if r.err != nil {
				release()
				return zero, nil, r.err
			}
			return r.value, release, nil
		}
	}
}

func (p *modelPool[T]) run(r *modelRun[T]) {
	ctx, cancel := context.WithTimeout(r.ctx, 120*time.Second)
	h, stop, err := p.start(ctx, r.dir)
	cancel()
	if errors.Is(err, context.DeadlineExceeded) {
		err = fmt.Errorf("%s 启动超时，请检查显存和模型", p.name)
	}
	r.value, r.err = h, err
	if err != nil {
		r.cancel()
	}
	close(r.ready)
	if stop != nil {
		<-r.ctx.Done()
		stop()
	}
	p.mu.Lock()
	p.current = nil
	close(r.done)
	p.mu.Unlock()
}

func (p *modelPool[T]) release(r *modelRun[T]) {
	p.mu.Lock()
	defer p.mu.Unlock()
	r.refs--
	if r.refs == 0 && r.ctx.Err() == nil {
		r.idle = time.AfterFunc(p.grace, func() {
			p.mu.Lock()
			defer p.mu.Unlock()
			if r.refs == 0 {
				r.cancel()
			}
		})
	}
}
