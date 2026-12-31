package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"douyin/internal/media"
	"douyin/internal/plugin"
)

// cctvLiveBridgeCtxTimeout bounds a single bridge operation when the caller's
// request context has no deadline of its own.
const cctvLiveBridgeDefaultTimeout = 45 * time.Second

var installCMGHookOnce sync.Once

func (a *app) installCCTVLiveSources() {
	cctvYSP.bindApp(a)
	cctvGDTv.bindApp(a)
	installCMGHookOnce.Do(func() {
		media.SetCMGDecryptNals(cctvYSP.decrypt)
	})
	plugin.SetCCTVLiveBridgeHandler(a.handleCCTVLiveBridge)
}

func bridgeJSON(v any) ([]byte, error) {
	return json.Marshal(v)
}

func isNumericToken(s string, maxLen int) bool {
	if s == "" || len(s) > maxLen {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func validBridgeDate(s string) bool {
	if len(s) != 10 || s[4] != '-' || s[7] != '-' {
		return false
	}
	for i := 0; i < len(s); i++ {
		if i == 4 || i == 7 {
			continue
		}
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func beijingDateOffset(days int) string {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		loc = time.FixedZone("CST", 8*3600)
	}
	return time.Now().In(loc).AddDate(0, 0, days).Format("2006-01-02")
}

func (a *app) handleCCTVLiveBridge(ctx context.Context, method, rawURL string, body []byte) (int, []byte, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return http.StatusBadRequest, nil, errors.New("invalid bridge URL")
	}
	bctx := ctx
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		bctx, cancel = context.WithTimeout(ctx, cctvLiveBridgeDefaultTimeout)
		defer cancel()
	}

	switch u.Path {
	case "/health":
		out, _ := bridgeJSON(map[string]bool{"ok": true})
		return http.StatusOK, out, nil

	case "/ysp/resolve":
		if method != http.MethodPost {
			return http.StatusMethodNotAllowed, nil, errors.New("method not allowed")
		}
		var req struct {
			PID      string   `json:"pid"`
			StreamID string   `json:"streamId"`
			Defns    []string `json:"defns"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			return http.StatusBadRequest, nil, errors.New("invalid request body")
		}
		if !isNumericToken(req.PID, 20) || !isNumericToken(req.StreamID, 20) {
			return http.StatusBadRequest, nil, errors.New("invalid pid or streamId")
		}
		if len(req.Defns) == 0 {
			req.Defns = []string{"fhd", "shd", "hd"}
		}
		lines, err := cctvYSP.resolveLines(bctx, req.PID, req.StreamID, req.Defns)
		if err != nil {
			return 0, nil, err
		}
		out, err := bridgeJSON(map[string]any{"lines": lines})
		return http.StatusOK, out, err

	case "/gdtv/list":
		cat, _ := strconv.Atoi(u.Query().Get("category"))
		if cat < 0 || cat > 10 {
			return http.StatusBadRequest, nil, errors.New("invalid category")
		}
		raw, err := cctvGDTv.list(bctx, cat)
		if err != nil {
			return 0, nil, err
		}
		return http.StatusOK, []byte(raw), nil

	case "/gdtv/epg":
		if method != http.MethodPost {
			return http.StatusMethodNotAllowed, nil, errors.New("method not allowed")
		}
		var req struct {
			PKs   []int  `json:"pks"`
			Begin string `json:"begin"`
			End   string `json:"end"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			return http.StatusBadRequest, nil, errors.New("invalid request body")
		}
		if len(req.PKs) == 0 {
			return http.StatusOK, []byte(`{}`), nil
		}
		if len(req.PKs) > 40 {
			req.PKs = req.PKs[:40]
		}
		cleanPKs := make([]int, 0, len(req.PKs))
		for _, pk := range req.PKs {
			if pk > 0 {
				cleanPKs = append(cleanPKs, pk)
			}
		}
		if !validBridgeDate(req.Begin) || !validBridgeDate(req.End) {
			req.Begin = beijingDateOffset(0)
			req.End = beijingDateOffset(1)
		}
		raw, err := cctvGDTv.epgBatch(bctx, cleanPKs, strings.TrimSpace(req.Begin), strings.TrimSpace(req.End))
		if err != nil {
			return 0, nil, err
		}
		return http.StatusOK, []byte(raw), nil

	case "/gdtv/stream":
		if method != http.MethodPost {
			return http.StatusMethodNotAllowed, nil, errors.New("method not allowed")
		}
		var req struct {
			PK    int  `json:"pk"`
			Radio bool `json:"radio"`
		}
		if err := json.Unmarshal(body, &req); err != nil || req.PK <= 0 {
			return http.StatusBadRequest, nil, errors.New("invalid pk")
		}
		var streamURL string
		if req.Radio {
			streamURL, err = cctvGDTv.resolveRadio(bctx, req.PK)
		} else {
			streamURL, err = cctvGDTv.resolveStream(bctx, req.PK)
		}
		if err != nil {
			return 0, nil, err
		}
		out, err := bridgeJSON(map[string]string{"url": streamURL})
		return http.StatusOK, out, err
	}

	return http.StatusNotFound, nil, errors.New("unknown bridge endpoint")
}
