package app

import (
	"strconv"

	"douyin/internal/tiktok"
	"github.com/egoist/mygo/ui"
)

// A challenge on the remote browser is independent of the local WebView.
// Offer the original video and the existing consent flow, never auto-open
// either from a prefetch or silently replace the server's session.
func (a *app) tikTokCommentNotice(c *ui.Context, id string, retry func()) {
	ui.Text(c, tl("服务器暂时无法加载评论")).FontWeight(boldWeight(600)).FontSize(13).TextColor(pal.text)
	ui.Text(c, tl("TikTok 可能需要人工验证。可检查账号授权后重试，或在本机打开官网查看评论。本机验证不会同步到服务器。")).FontSize(12).TextColor(pal.muted)
	ui.Row(c.Key("tt-comment-help")).Wrap().Gap(6).Children(func() {
		if target := tikTokCommentURL(id); target != "" && ui.Button(c.Key("official"), tl("在官网查看")).Clicked() {
			a.openTikTokCommentPage(id)
		}
		if ui.Button(c.Key("access"), tl("账号授权")).Clicked() {
			a.openTikTokAuthorizationSettings()
		}
		if retry != nil && ui.Button(c.Key("retry"), tl("重试")).Clicked() {
			retry()
		}
	})
}

func tikTokCommentURL(id string) string {
	n, err := strconv.ParseUint(id, 10, 64)
	if err != nil || n == 0 || strconv.FormatUint(n, 10) != id {
		return ""
	}
	return tiktok.BaseURL + "/@/video/" + id
}

func (a *app) openTikTokCommentPage(id string) {
	w := &a.ttWeb
	target := tikTokCommentURL(id)
	if _, remote := a.tt.(*serverTT); !remote || !a.isTikTok() || target == "" || w.layout || a.quitting {
		return
	}
	w.a = a
	if err := w.open(target); err != nil {
		a.toast = "TikTok 验证页打不开：" + err.Error()
		return
	}
	w.dialogID++
	w.title = "TikTok 官网 · 本机查看，关闭后返回远程播放"
	w.localAuth, w.importOpen, w.login, w.layout = false, false, false, true
}
