package core

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"

	"douyin/internal/media"
	"douyin/internal/tvbox"
)

// CastDevice is a television on the LAN that plays what it is sent (DLNA).
type CastDevice struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// CastSession is what a television was sent.
type CastSession struct {
	Device CastDevice `json:"device"`
	Title  string     `json:"title"`
}

type castStatus struct {
	Devices []CastDevice `json:"devices"`
	Casting *CastSession `json:"casting"`
}

type castRequest struct {
	SessionID string `json:"sessionId"`
	DeviceID  string `json:"deviceId"`
	Title     string `json:"title"`
}

// castSource is a stream as its mode opened it, to open again for a television.
type castSource struct {
	url  string
	opts media.StreamOptions
	vod  bool
}

// caster is the core's one DLNA session. It outlives the play session it came
// from, so leaving the player does not stop the television.
type caster struct {
	discover func(context.Context) ([]tvbox.CastDevice, error)

	mu      sync.Mutex
	devices map[string]tvbox.CastDevice // the last scan's, by ID: a client names a device, never an address
	dev     tvbox.CastDevice
	casting *CastSession
	release func()
}

func (c *Core) castDevices(r *http.Request) (any, error) {
	devs, err := c.cast.discover(r.Context())
	if err != nil {
		return nil, ErrUpstream(fmt.Errorf("扫描失败：%w", err))
	}
	c.cast.mu.Lock()
	defer c.cast.mu.Unlock()
	c.cast.devices = make(map[string]tvbox.CastDevice, len(devs))
	out := castStatus{Devices: make([]CastDevice, len(devs)), Casting: c.cast.casting}
	for i, d := range devs {
		c.cast.devices[d.ID] = d
		out.Devices[i] = CastDevice{ID: d.ID, Name: d.Name}
	}
	return out, nil
}

// castPlay sends a play session's stream to a television, through a LAN proxy
// that adds the site's headers.
func (c *Core) castPlay(r *http.Request) (any, error) {
	var req castRequest
	if err := decodeBody(r, &req); err != nil {
		return nil, err
	}
	scope := c.sessionScope(req.SessionID)
	if scope == nil {
		return nil, errNotFound("这次播放已经结束，请重新打开后再投屏")
	}
	src, ok := scope.castSource()
	if !ok {
		return nil, ErrUnsupported("这条内容不支持投屏")
	}
	c.cast.mu.Lock()
	defer c.cast.mu.Unlock()
	dev, ok := c.cast.devices[req.DeviceID]
	if !ok {
		return nil, errNotFound("没有找到这台电视，请重新扫描")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	u, release, err := media.ExposeLANCoreProxy(ctx, src.url, src.opts, src.vod, dev.Host)
	if err != nil {
		return nil, ErrUpstream(fmt.Errorf("打不开这条视频流：%w", err))
	}
	if err := tvbox.CastPlay(ctx, dev, u, req.Title); err != nil {
		release()
		return nil, ErrUpstream(fmt.Errorf("「%s」没有接受投屏：%w", dev.Name, err))
	}
	if c.cast.casting != nil {
		c.cast.release()
		if c.cast.dev.ID != dev.ID {
			go stopRenderer(c.cast.dev)
		}
	}
	c.cast.dev, c.cast.release = dev, release
	c.cast.casting = &CastSession{Device: CastDevice{ID: dev.ID, Name: dev.Name}, Title: req.Title}
	return c.cast.casting, nil
}

func (c *Core) castStop(*http.Request) (any, error) {
	c.cast.stop()
	return map[string]bool{"ok": true}, nil
}

func (ca *caster) stop() {
	ca.mu.Lock()
	defer ca.mu.Unlock()
	if ca.casting == nil {
		return
	}
	stopRenderer(ca.dev)
	ca.release()
	ca.casting, ca.release = nil, nil
}

// stopRenderer is best effort: with the proxy's route gone a television that
// does not answer has nothing left to play.
func stopRenderer(dev tvbox.CastDevice) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = tvbox.CastStop(ctx, dev)
}
