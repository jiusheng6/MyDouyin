package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"douyin/internal/plugin"
)

type qrStartFails struct{ plugin.Instance }

func (qrStartFails) QRSessionStart(context.Context) (plugin.QRSessionStart, error) {
	return plugin.QRSessionStart{}, errors.New("edith.xiaohongshu.com 没有响应")
}

func (qrStartFails) QRSessionPoll(context.Context, string) (plugin.QRSessionPoll, error) {
	return plugin.QRSessionPoll{}, nil
}

// #1098: the sign-in dialog said only 获取二维码失败, so neither the user nor
// the issue said why the code never came.
func TestPluginQRDialogSaysWhyTheCodeFailed(t *testing.T) {
	a := newPluginTestEnv(t).a
	p := newPluginApp("xhs", plugin.Manifest{ID: "xhs", Label: "小红书"}, qrStartFails{}, nil, "")
	a.plugins = map[string]*pluginApp{"xhs": p}
	p.authOpen = true
	a.pluginStartQR(p)
	drainPostedUntil(t, a, 5*time.Second, func() bool { return !p.qr.loading })
	if p.qr.status != qrFailed || !strings.Contains(p.qr.msg, "edith.xiaohongshu.com 没有响应") {
		t.Fatalf("status=%q msg=%q", p.qr.status, p.qr.msg)
	}
}
