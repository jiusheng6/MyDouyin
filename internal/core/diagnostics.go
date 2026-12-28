package core

import (
	_ "embed"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

//go:embed diagnostics.html
var diagnosticsHTML []byte

const (
	maxDiagnosticsBytes = 64 << 10
	maxDiagEvents       = 30
	maxDiagSummaryRunes = 200
)

// DiagEvent is one sanitized core error or routing diagnostic recorded for
// 诊断信息 -> 最近错误与恢复 (#864). It never stores raw cookies, tokens,
// passwords, URLs, or user-authored comment bodies.
type DiagEvent struct {
	Time    string `json:"time"`
	Action  string `json:"action"`
	Status  int    `json:"status,omitempty"`
	Code    string `json:"code,omitempty"`
	Summary string `json:"summary"`
}

var (
	diagURLRe    = regexp.MustCompile(`(?i)\b(?:https?|wss?)://\S+`)
	diagSecretRe = regexp.MustCompile(`(?i)\b(authorization|cookie|token|sessionid|sessionid_ss|sid_tt|password|secret|bearer)\b.*`)
	diagSpaceRe  = regexp.MustCompile(`[\s\r\n\t]+`)
)

func sanitizeDiagText(s string) string {
	s = diagSpaceRe.ReplaceAllString(strings.TrimSpace(s), " ")
	s = diagURLRe.ReplaceAllString(s, "[链接已隐藏]")
	s = diagSecretRe.ReplaceAllString(s, "[已隐藏]")
	s = strings.TrimSpace(s)
	runes := []rune(s)
	if len(runes) > maxDiagSummaryRunes {
		s = string(runes[:maxDiagSummaryRunes])
	}
	return s
}

func diagActionForPath(method, path string) string {
	switch {
	case path == "/api/v1/live/comment":
		return "live_comment"
	case strings.HasSuffix(path, "/comments") && method == http.MethodPost:
		return "video_comment"
	case strings.Contains(path, "/qr/"):
		return "qr_fetch"
	case strings.HasPrefix(path, "/api/v1/companion/"):
		return "companion_route"
	case strings.HasPrefix(path, "/api/v1/auth/"):
		return "auth"
	case path == "/api/v1/play":
		return "play_resolve"
	case path == "/api/v1/play/interact":
		return "interact"
	default:
		return strings.ToLower(strings.TrimSpace(method)) + " " + strings.TrimPrefix(path, "/api/v1/")
	}
}

func (c *Core) recordDiag(action string, status int, code, summary string) {
	if c == nil {
		return
	}
	ev := DiagEvent{
		Time:    time.Now().Format("01-02 15:04:05"),
		Action:  sanitizeDiagText(action),
		Status:  status,
		Code:    sanitizeDiagText(code),
		Summary: sanitizeDiagText(summary),
	}
	if ev.Action == "" {
		ev.Action = "core"
	}
	c.diagMu.Lock()
	if len(c.diagEvents) >= maxDiagEvents {
		copy(c.diagEvents, c.diagEvents[1:])
		c.diagEvents[len(c.diagEvents)-1] = ev
	} else {
		c.diagEvents = append(c.diagEvents, ev)
	}
	c.diagMu.Unlock()
}

func (e *env) recordDiag(action string, status int, code, summary string) {
	if e == nil {
		return
	}
	if v, ok := envCores.Load(e); ok {
		v.(*Core).recordDiag(action, status, code, summary)
	}
}

func (c *Core) recentDiagEvents() []DiagEvent {
	if c == nil {
		return nil
	}
	c.diagMu.RLock()
	out := make([]DiagEvent, len(c.diagEvents))
	copy(out, c.diagEvents)
	c.diagMu.RUnlock()
	return out
}

func formatDiagEvent(ev DiagEvent) string {
	var b strings.Builder
	b.WriteString(ev.Time)
	b.WriteString("  ")
	b.WriteString(ev.Action)
	if ev.Status > 0 {
		fmt.Fprintf(&b, " [%d]", ev.Status)
	}
	if ev.Code != "" {
		b.WriteString(" ")
		b.WriteString(ev.Code)
	}
	if ev.Summary != "" {
		b.WriteString(": ")
		b.WriteString(ev.Summary)
	}
	return b.String()
}

func (c *Core) getDiagnosticsEvents(_ *http.Request) (any, error) {
	events := c.recentDiagEvents()
	if events == nil {
		events = []DiagEvent{}
	}
	return map[string]any{"events": events}, nil
}

// DiagnosticsSnapshot is the latest Android/TV diagnostic text pushed over
// loopback and served on the LAN remote diagnostics page for phone QR export.
type DiagnosticsSnapshot struct {
	Report    string `json:"report"`
	Version   string `json:"version,omitempty"`
	Platform  string `json:"platform,omitempty"`
	OSDetail  string `json:"osDetail,omitempty"`
	Mode      string `json:"mode,omitempty"`
	UpdatedAt int64  `json:"updatedAt,omitempty"`
}

func (c *Core) putDiagnosticsSnapshot(r *http.Request) (any, error) {
	var snap DiagnosticsSnapshot
	if err := decodeBody(r, &snap); err != nil {
		return nil, err
	}
	snap.Report = trimUTF8Bytes(strings.TrimSpace(snap.Report), maxDiagnosticsBytes)
	snap.Version = strings.TrimSpace(snap.Version)
	snap.Platform = strings.TrimSpace(snap.Platform)
	snap.OSDetail = strings.TrimSpace(snap.OSDetail)
	snap.Mode = strings.TrimSpace(snap.Mode)
	snap.UpdatedAt = time.Now().UnixMilli()

	c.diagMu.Lock()
	c.diagSnapshot = snap
	c.diagMu.Unlock()
	return map[string]bool{"ok": true}, nil
}

func (c *Core) remoteDiagnostics(_ *http.Request) (any, error) {
	c.diagMu.RLock()
	snap := c.diagSnapshot
	events := append([]DiagEvent(nil), c.diagEvents...)
	c.diagMu.RUnlock()
	if snap.Report == "" {
		var b strings.Builder
		if c.cfg.AppVersion != "" {
			b.WriteString("MyDouyin " + c.cfg.AppVersion + "\n")
		}
		if c.cfg.DeviceName != "" {
			b.WriteString("设备 " + c.cfg.DeviceName + "\n")
		}
		b.WriteString("尚未收到设备端诊断快照，请在电视/手机上打开「设置 → 诊断信息」后刷新。")
		if len(events) > 0 {
			b.WriteString("\n\n最近错误与恢复\n")
			for i, ev := range events {
				if i > 0 {
					b.WriteByte('\n')
				}
				b.WriteString(formatDiagEvent(ev))
			}
		}
		snap.Report = b.String()
		if snap.Version == "" {
			snap.Version = c.cfg.AppVersion
		}
	}
	return snap, nil
}

func (c *Core) serveRemoteDiagnosticsHTML(w http.ResponseWriter, r *http.Request) {
	if !c.remoteAuthorized(r) {
		http.Error(w, "二维码已失效，请在设备上重新打开诊断信息", http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(diagnosticsHTML)
	c.env.events.Emit(EvToast, map[string]string{"message": "手机已打开诊断导出页", "level": "info"})
}

func trimUTF8Bytes(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	b := []byte(s[:maxBytes])
	for len(b) > 0 && !utf8.Valid(b) {
		b = b[:len(b)-1]
	}
	return string(b)
}
