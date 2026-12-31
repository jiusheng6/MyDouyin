package app

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hub"
	"douyin/internal/yt"
)

// 收藏 on a YouTube watch page (#1740): which of the account's playlists hold
// the video, ticked as YouTube's own 保存到播放列表 does, each tick saved at
// once.

const ytPlaylistNameMax = 150 // YouTube's own limit

// ytSaveState is the dialog of one player.
type ytSaveState struct {
	open     bool
	loading  bool
	creating bool
	lists    []yt.OwnPlaylist
	busy     map[string]bool // the playlists being changed, by ID
	name     string          // the new playlist's
	err      string
}

// saved reports whether a playlist besides 稍后观看, which has a button of its
// own, is known to hold the video.
func (s *ytSaveState) saved() bool {
	return slices.ContainsFunc(s.lists, func(p yt.OwnPlaylist) bool { return p.Contains && p.ID != yt.WatchLaterID })
}

// playlistChanged has 我的 load playlist id anew when next shown.
func (y *ytApp) playlistChanged(id string) {
	if l := y.mineLists["VL"+id]; l != nil {
		l.reset()
	}
}

func (a *app) ytOpenSave(yp *ytPlayer) {
	y := a.yt
	pl, ok := y.svc.(ytOwnPlaylists)
	if !ok {
		return
	}
	if !y.signedIn {
		a.ytOpenLogin()
		return
	}
	s := &yp.save
	s.open = true
	if s.loading {
		return
	}
	s.loading, s.err = true, ""
	vid := yp.video.ID
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), ytRequestTimeout)
		lists, err := pl.Playlists(ctx, vid)
		cancel()
		a.post(func() {
			s.loading = false
			if err != nil {
				s.err = "载入播放列表失败：" + err.Error()
				return
			}
			s.lists = lists
		})
	}()
}

func (a *app) ytSetSaved(yp *ytPlayer, id string, in bool) {
	y, s := a.yt, &yp.save
	pl := y.svc.(ytOwnPlaylists)
	if s.busy == nil {
		s.busy = map[string]bool{}
	}
	s.busy[id], s.err = true, ""
	vid := yp.video.ID
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), ytRequestTimeout)
		err := pl.SetInPlaylist(ctx, id, vid, in)
		cancel()
		a.post(func() {
			delete(s.busy, id)
			if err != nil {
				s.err = "收藏失败：" + err.Error()
				return
			}
			if i := slices.IndexFunc(s.lists, func(p yt.OwnPlaylist) bool { return p.ID == id }); i >= 0 {
				s.lists[i].Contains = in
			}
			y.playlistChanged(id)
		})
	}()
}

// ytCreateSaved makes a private playlist of the name typed, holding the video.
func (a *app) ytCreateSaved(yp *ytPlayer) {
	y, s := a.yt, &yp.save
	name := strings.TrimSpace(s.name)
	if name == "" || s.creating {
		return
	}
	pl := y.svc.(ytOwnPlaylists)
	s.creating, s.err = true, ""
	vid := yp.video.ID
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), ytRequestTimeout)
		made, err := pl.CreatePlaylist(ctx, name, true, vid)
		cancel()
		a.post(func() {
			s.creating = false
			if err != nil {
				s.err = "新建播放列表失败：" + err.Error()
				return
			}
			s.name = ""
			s.lists = append(s.lists, made)
			if y.playlists.gen > 0 { // else 我的 has yet to list them, this one too
				y.playlists.lists = append(y.playlists.lists, made)
			}
		})
	}()
}

func (a *app) ytSaveDialog(c *ui.Context) {
	if a.yt == nil || a.yt.player == nil || !a.yt.player.save.open {
		return
	}
	yp := a.yt.player
	s := &yp.save
	ui.DialogBase(c.Key("yt-save"), &s.open, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.5))
		panel.Width(340).MaxHeight(460).Padding(18, 20).Gap(12).Radius(16).
			AlignItems(ui.Stretch).Background(pal.popover).Border(1, pal.popoverBd).
			Shadow(0, 18, 44, -10, pal.cardShadow).Label(tl("收藏到播放列表"))
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl("收藏到播放列表")).FontSize(15).FontWeight(boldWeight(700)).TextColor(pal.strong).Grow(1)
			if iconButton(c.Key("yt-save-close"), iconClose, 16, pal.muted, "关闭").Clicked() {
				s.open = false
			}
		})
		rawText(c, ytFirstNonEmpty(yp.detail.Title, yp.video.Title)).FontSize(12.5).TextColor(pal.muted).SingleLine()
		ui.Box(c).Height(1).Background(pal.hairline)
		if s.loading {
			ui.Column(c).Height(120).Center().Children(func() {
				ui.Text(c, tl("载入中…")).FontSize(12.5).TextColor(pal.faint)
			})
		} else {
			ui.Scroll(c.Key("yt-save-list")).MaxHeight(230).Gap(6).Children(func() {
				for _, p := range s.lists {
					name := onOff(p.ID == yt.WatchLaterID, tl("稍后观看"), p.Title)
					if folderRow(c, "yt-save:"+p.ID, name, onOff(p.Private, tl("私享"), ""), p.Contains).Disabled(s.busy[p.ID]).Clicked() {
						a.ytSetSaved(yp, p.ID, !p.Contains)
					}
				}
			})
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			in := folderNameInput(c, "yt-save-name", &s.name, "播放列表名称", ytPlaylistNameMax)
			create := ui.Button(c.Key("yt-save-create"), tl("新建")).Disabled(s.loading || s.creating || strings.TrimSpace(s.name) == "").Clicked()
			if in.Submitted() || create {
				a.ytCreateSaved(yp)
			}
		})
		if s.err != "" {
			ui.Text(c, tl(s.err)).FontSize(12).TextColor(pal.accent).MaxLines(3)
		}
		ui.Text(c, tl("新建的播放列表只有自己能看到。收藏的视频在「我的」里查看")).FontSize(12).TextColor(pal.faint)
	})
}

// hubItem is what yp plays, at pos, as the timeline and 本地收藏 keep it.
func (yp *ytPlayer) hubItem(pos time.Duration) hub.Item {
	it := hub.Item{
		Source: hub.YouTube, ID: yp.video.ID, Title: yp.video.Title,
		Author: yp.video.Author, Cover: ytFirstNonEmpty(yp.video.Cover, yp.detail.Cover),
	}
	if yp.isLive() {
		it.Live = true
	} else {
		it.Duration, it.Progress = yp.duration(), pos
	}
	return it
}

func init() {
	enText["收藏到播放列表"] = "Save to playlist"
	enText["播放列表名称"] = "Playlist name"
	enText["私享"] = "Private"
	enText["载入播放列表失败：%s"] = "Couldn't load playlists: %s"
	enText["新建播放列表失败：%s"] = "Couldn't create the playlist: %s"
	enText["新建的播放列表只有自己能看到。收藏的视频在「我的」里查看"] = "New playlists are private. Find what you save under Mine"
}
