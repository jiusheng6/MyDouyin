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
	WhisperLiveID     = "whisper-live-large-v3-turbo"
	WhisperLiveFullID = "whisper-live-large-v3"
)

func WhisperLiveModel() LocalModel {
	return LocalModel{ID: WhisperLiveID, Name: "Faster-Whisper Large v3 Turbo", Filename: "model.bin", Size: 1617884929}
}

func WhisperLiveFullModel() LocalModel {
	return LocalModel{ID: WhisperLiveFullID, Name: "Faster-Whisper Large v3", Filename: "model.bin", Size: 3087284237}
}

func (c Config) UsesWhisperLive() bool {
	return c.LocalASR && (c.WhisperModel == WhisperLiveID || c.WhisperModel == WhisperLiveFullID)
}

// Keep the two installations separate even when both use the same Python
// environment. An existing Turbo instance must not handle a full-model request.
type whisperService struct {
	model, port string
}

var (
	whisperTurbo = whisperService{"large-v3-turbo", "8080"}
	whisperFull  = whisperService{"large-v3", "18081"}
)

func (s whisperService) addr() string { return "127.0.0.1:" + s.port }
func (s whisperService) url() string  { return "http://" + s.addr() }

func (c Config) whisperService() whisperService {
	if c.WhisperModel == WhisperLiveFullID {
		return whisperFull
	}
	return whisperTurbo
}

// Validation runs while drawing the player. Do not connect, execute anything
// or repeatedly scan the installation while a settings page is open.
var liveProbeCache struct {
	sync.Mutex
	dir     string
	service whisperService
	at      time.Time
	err     error
}

func (c Config) WhisperLiveStatus() error {
	dir := strings.TrimSpace(c.WhisperLiveDir)
	s := c.whisperService()
	liveProbeCache.Lock()
	defer liveProbeCache.Unlock()
	if dir != liveProbeCache.dir || s != liveProbeCache.service || time.Since(liveProbeCache.at) >= 2*time.Second {
		liveProbeCache.dir, liveProbeCache.service, liveProbeCache.at = dir, s, time.Now()
		liveProbeCache.err = s.checkDir(dir)
	}
	return liveProbeCache.err
}

func (s whisperService) checkDir(dir string) error {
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
		if !present(filepath.Join("models", s.model, f)) {
			return fmt.Errorf("未找到完整的 %s 模型", s.model)
		}
	}
	if s == whisperFull {
		// Older scripts ignore unknown arguments and always launch Turbo.
		// Avoid loading it or competing with its listener on port 8080.
		f, err := os.Open(filepath.Join(dir, "server.py"))
		if err != nil {
			return err
		}
		defer f.Close()
		header, err := io.ReadAll(io.LimitReader(f, 64<<10))
		if err != nil || !strings.Contains(string(header), "--model") || !strings.Contains(string(header), s.port) {
			return errors.New("请先更新 Whisper Live 的 server.py 以支持 large-v3")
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
	KoreanWindow           int `json:"mylive_ko"`
}

var errWhisperPort = errors.New("unexpected Whisper Live service")

func (s whisperService) probe(ctx context.Context) (whisperHealth, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.url()+"/health", nil)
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
		!h.Ready || h.Service != "whisper-live" || h.Model != s.model || h.PID <= 0 {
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
func (s whisperService) start(ctx context.Context, dir string) (whisperHealth, func(), error) {
	if err := s.checkDir(dir); err != nil {
		return whisperHealth{}, nil, err
	}
	conflict := fmt.Errorf("本机 %s 端口已被占用，未连接到 Whisper Live %s", s.port, s.model)
	d := net.Dialer{Timeout: 200 * time.Millisecond}
	if conn, err := d.DialContext(ctx, "tcp4", s.addr()); err == nil {
		conn.Close()
		h, err := s.probe(ctx)
		if err != nil {
			return whisperHealth{}, nil, conflict
		}
		return h, func() {}, nil
	}
	if err := ctx.Err(); err != nil {
		return whisperHealth{}, nil, err
	}
	proc, err := launchWhisperLive(dir, s)
	if err != nil {
		return whisperHealth{}, nil, fmt.Errorf("无法启动本地 Whisper Live：%w", err)
	}
	tick := time.NewTicker(120 * time.Millisecond)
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
			return whisperHealth{}, nil, fmt.Errorf("Whisper Live 启动失败，请检查 CUDA、模型和本机 %s 端口", s.port)
		}
		// A refused loopback connection can spend seconds in the OS retry
		// path on Windows. Bound just the startup poll, not normal requests.
		poll, done := context.WithTimeout(ctx, 240*time.Millisecond)
		h, err := s.probe(poll)
		done()
		if err != nil && !errors.Is(err, errWhisperPort) {
			continue
		}
		if err != nil || !proc.owns(h.PID) {
			proc.close()
			return whisperHealth{}, nil, conflict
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

var (
	sharedWhisper     = whisperPool{name: "Whisper Live", start: whisperTurbo.start, grace: time.Second}
	sharedWhisperFull = whisperPool{name: "Whisper Live", start: whisperFull.start, grace: time.Second}
)

// PrimeLiveModels overlaps a focused room's resolver and decoder startup
// with local initialization. It owns no playback or audio, and only borrows
// leases until the open completes. The normal session acquires its own
// leases, including if the user switches rooms while a model is loading.
func (c Config) PrimeLiveModels(ctx context.Context) {
	if !c.UsesWhisperLive() || ctx.Err() != nil || !c.Ready() {
		return
	}
	c.workers = &localWorkers{}
	go primeLiveLease(ctx, c.acquireWhisperLive)
	if c.UsesHyMT() {
		go primeLiveLease(ctx, func(ctx context.Context) (func(), error) {
			_, release, err := acquireHyMT(ctx, c.HyMTDir)
			return release, err
		})
	}
}

func primeLiveLease(ctx context.Context, acquire func(context.Context) (func(), error)) {
	release, err := acquire(ctx)
	if err != nil {
		return
	}
	defer release()
	<-ctx.Done()
}

func (c Config) acquireWhisperLive(ctx context.Context) (func(), error) {
	pool := &sharedWhisper
	if c.WhisperModel == WhisperLiveFullID {
		pool = &sharedWhisperFull
	}
	h, release, err := pool.acquire(ctx, filepath.Clean(c.WhisperLiveDir))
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
