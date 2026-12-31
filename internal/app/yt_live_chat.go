package app

import (
	"context"

	"github.com/egoist/mygo/ui"

	livepkg "douyin/internal/live"
	"douyin/internal/live/youtube"
)

// ytStartChat follows the chat of the broadcast yp plays, the way MyLive
// does, unless it is connected. The chat sends its latest lines afresh on
// connecting, so the ones shown go.
func (a *app) ytStartChat(yp *ytPlayer) {
	if !yp.isLive() || yp.chat.wsOnline {
		return
	}
	if yp.chat.wsGen == 0 && yp.drawerTab == ytDrawerTabRelated {
		yp.drawerTab = ytDrawerTabComments
	}
	yp.chat.messages = nil
	yp.chat.clearBullets()
	provider, id := youtube.New(a.yt.svc), yp.video.ID
	a.connectLiveChat(&yp.chat, livepkg.PlatformYouTube, id, func(ctx context.Context, onMsg func(livepkg.DanmakuMsg)) error {
		return provider.ConnectDanmaku(ctx, id, onMsg)
	}, func(msg livepkg.DanmakuMsg) {
		var fly func(dmBullet, string)
		if !yp.paused && !a.dmHidden(modeYouTube) {
			fly = func(b dmBullet, _ string) { a.liveAppendBullet(&yp.chat, b) }
		}
		a.deliverLiveChat(&yp.chat, livepkg.PlatformYouTube, msg, fly)
	})
}

// ytDrawerChat is a broadcast's chat in the side panel, MyLive's own list.
func (a *app) ytDrawerChat(c *ui.Context, yp *ytPlayer) {
	f := &yp.chat
	a.liveChatBody(c, "yt-live-chat", liveChatDrawerSpec{
		Images:              a.yt.img,
		Platform:            livepkg.PlatformYouTube,
		Connected:           f.wsOnline,
		EmptyConnectingText: f.wsStatusTxt,
		List:                &f.chatList,
		Items:               f.messages,
		ReadOnlyHint:        onOff(f.wsOnline, "YouTube 聊天只读，可实时接收消息", f.wsStatusTxt),
	})
}
