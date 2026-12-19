package app

import "github.com/egoist/mygo/ui"

// The player owns both the edit buffer and the submitted password. Neither
// follows a subscription, account change or remote-server switch.
func (a *app) livePandaPasswordForm(c *ui.Context, l *liveApp, cell *liveCell, key string) {
	ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Gap(10).Padding(12).Children(func() {
		ui.Text(c, tl("PandaLive 密码房")).FontSize(15).FontWeight(650).TextColor(white)
		ui.Text(c, tl(cell.errMsg)).FontSize(12).TextColor(ui.RGBA(255, 255, 255, 0.82)).TextAlign(ui.Center).MaxLines(2)
		in := ui.TextInput(c.Key(key+"-room-key"), &cell.pandaDraft).Bind(&cell.pandaKeyBox).Password().Label(tl("房间密码")).Placeholder(tl("房间密码")).Width(224).Height(34)
		ui.Text(c, tl(onOff(l.pandaRemote.enabled, "通过已配置的远程服务器验证", "仅用于本次观看"))).FontSize(11).TextColor(ui.RGBA(255, 255, 255, 0.72))
		ui.Row(c).Center().Gap(8).Children(func() {
			if ui.Button(c.Key(key+"-cancel-key"), tl("取消")).Clicked() {
				cell.clearPandaAccess()
				if cell.owner != nil {
					cell.owner.close()
				} else {
					a.liveCloseCell(cell.idx)
				}
				return
			}
			submit := ui.Button(c.Key(key+"-enter-room"), tl("进入直播间")).Disabled(cell.pandaDraft == "")
			if (in.Submitted() || submit.Clicked()) && cell.pandaDraft != "" && !cell.loading {
				l.focusCell(cell)
				cell.pandaKey, cell.pandaDraft, cell.pandaPrompt = cell.pandaDraft, "", false
				a.liveLoadStreamForCell(cell, true)
			}
		})
	})
}
