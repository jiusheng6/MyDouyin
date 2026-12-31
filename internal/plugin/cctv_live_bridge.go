package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
)

// CCTVLiveBridgeHost is the reserved HTTPS host the built-in MyCCTV plugin uses
// to reach desktop live helpers that need the official site scripts (央视频
// stream auth / CMG WASM module, 荔枝网 TCDN-token pages). Requests to this host
// never touch DNS, a proxy, or the network; they are dispatched in-process to
// the handler the desktop app registers. Reserved ".invalid" guarantees the
// name can never collide with a real site.
const (
	CCTVLiveBridgeHost    = "cctv-live-bridge.invalid"
	CCTVLiveBridgeBaseURL = "https://" + CCTVLiveBridgeHost
)

// CCTVLiveBridgeHandler serves one bridge request and returns HTTP status and
// response bytes. Returning an error produces a 502 JSON response.
type CCTVLiveBridgeHandler func(ctx context.Context, method, rawURL string, body []byte) (status int, respBody []byte, err error)

type cctvLiveBridgeHolder struct {
	fn CCTVLiveBridgeHandler
}

var cctvLiveBridge atomic.Pointer[cctvLiveBridgeHolder]

// SetCCTVLiveBridgeHandler installs (or clears, with nil) the process bridge
// handler. Only the built-in cctv plugin can address the bridge host.
func SetCCTVLiveBridgeHandler(fn CCTVLiveBridgeHandler) {
	if fn == nil {
		cctvLiveBridge.Store(nil)
		return
	}
	cctvLiveBridge.Store(&cctvLiveBridgeHolder{fn: fn})
}

// CCTVLiveBridgeAvailable reports whether a desktop bridge handler is installed.
func CCTVLiveBridgeAvailable() bool {
	p := cctvLiveBridge.Load()
	return p != nil && p.fn != nil
}

func isCCTVLiveBridgeRequest(m Manifest, req *http.Request) bool {
	return m.ID == "cctv" && req != nil && req.URL != nil &&
		strings.EqualFold(req.URL.Scheme, "https") &&
		strings.EqualFold(req.URL.Hostname(), CCTVLiveBridgeHost)
}

func cctvLiveBridgeHTTPResponse(req *http.Request, status int, data []byte) *http.Response {
	if status <= 0 {
		status = http.StatusOK
	}
	hdr := http.Header{}
	hdr.Set("Content-Type", "application/json; charset=utf-8")
	hdr.Set("Cache-Control", "no-store")
	return &http.Response{
		StatusCode:    status,
		Status:        http.StatusText(status),
		Header:        hdr,
		Body:          io.NopCloser(bytes.NewReader(data)),
		ContentLength: int64(len(data)),
		Request:       req,
	}
}

func serveCCTVLiveBridge(req *http.Request) (*http.Response, error) {
	var body []byte
	if req.Body != nil {
		b, err := io.ReadAll(io.LimitReader(req.Body, 64<<20))
		_ = req.Body.Close()
		if err != nil {
			data, _ := json.Marshal(map[string]string{"error": "failed to read bridge request body"})
			return cctvLiveBridgeHTTPResponse(req, http.StatusBadRequest, data), nil
		}
		body = b
	}
	holder := cctvLiveBridge.Load()
	if holder == nil || holder.fn == nil {
		data, _ := json.Marshal(map[string]string{"error": "cctv live bridge unavailable"})
		return cctvLiveBridgeHTTPResponse(req, http.StatusServiceUnavailable, data), nil
	}
	status, out, err := holder.fn(req.Context(), req.Method, req.URL.String(), body)
	if err != nil {
		if status < 400 {
			status = http.StatusBadGateway
		}
		data, _ := json.Marshal(map[string]string{"error": err.Error()})
		return cctvLiveBridgeHTTPResponse(req, status, data), nil
	}
	return cctvLiveBridgeHTTPResponse(req, status, out), nil
}
