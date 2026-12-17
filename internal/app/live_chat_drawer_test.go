package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	livepkg "douyin/internal/live"
)

func TestLiveChatNameAndBody(t *testing.T) {
	old := pal
	defer func() { pal = old }()
	for _, dark := range []bool{false, true} {
		pal = paletteFor(dark, modeLive)
		a := &app{mode: modeLive, ml: &liveApp{}}
		cell := newLiveCell(0)
		cell.platform = livepkg.PlatformPandaLive
		user := strings.Repeat("한글_中文", 10)
		body := "[SC] " + strings.Repeat("안녕하세요 ", 6) + "!"
		for _, text := range []string{body, "暂停"} {
			a.liveDeliverDanmakuForCell(cell, livepkg.DanmakuMsg{User: user, Text: text})
		}
		tt := ui.NewTester(func(c *ui.Context) {
			a.liveChatDrawer(c, liveChatDrawerSpec{
				Width: 304, Platform: cell.platform, Connected: true, List: &cell.chatList, Items: cell.messages,
			})
		}, 304, 320)
		tt.Frame()
		if n := strings.Count(strings.Join(tt.Texts(), "\n"), "PandaLive"); n != 1 {
			t.Fatalf("expected platform in header only, got %d: %q", n, tt.Texts())
		}
		name, nameOK := tt.Find(user)
		msg, msgOK := tt.Find(body)
		if !nameOK || !msgOK || msg.Y < name.Y+name.H || name.H > 24 || msg.X != name.X || msg.X+msg.W > 304 || msg.H <= name.H {
			t.Fatalf("expected one-line author and separate wrapped body, got name=%+v body=%+v, %q", name, msg, tt.Texts())
		}
		if !tt.HasText(user + "：暂停") {
			t.Fatal("missing verbatim copy/accessibility label")
		}
	}
}

func TestLiveChatInkContrast(t *testing.T) {
	old := pal
	defer func() { pal = old }()
	for i, dark := range []bool{false, true} {
		pal = paletteFor(dark, modeLive)
		colors := []ui.Color{liveChatRGB(0xffff01, pal.text), liveChatRGB(0x111111, pal.text), liveChatRGB(0x00ff00, pal.text)}
		for _, pair := range liveChatNames {
			colors = append(colors, pair[i])
		}
		for _, c := range colors {
			bg, fg := chatLuminance(pal.raised)+0.05, chatLuminance(c)+0.05
			if max(bg, fg)/min(bg, fg) < 4.5 {
				t.Errorf("unreadable ink %v on %v", c, pal.raised)
			}
		}
	}
}
