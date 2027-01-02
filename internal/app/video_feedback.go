package app

import (
	"errors"
	"log"
	"slices"
	"time"

	"douyin/internal/dy"
	"github.com/egoist/mygo/ui"
)

type videoFeedbackAction uint8

const (
	feedbackRecommend videoFeedbackAction = iota
	feedbackNotInterested
)

type videoFeedbackState struct {
	pending     bool
	recommended *bool
}

const videoFeedbackNoticeTime = 2 * time.Second

type videoFeedbackNotice struct {
	page  *page
	text  string
	until time.Time // zero while waiting for Douyin
}

func (a *app) videoRecommended(s *slot) bool {
	if !a.signedIn {
		return false
	}
	if state := a.videoFeedback[s.v.ID]; state != nil && state.recommended != nil {
		return *state.recommended
	}
	return s.v.Recommended
}

func (a *app) canMarkNotInterested(s *slot) bool {
	return a.mode == modeDouyin && s != nil && s.v.ID != "" && s.v.Live == nil &&
		a.markNotInterested != nil && a.isFeed(a.cur())
}

func (a *app) canRecommend(s *slot) bool {
	return a.mode == modeDouyin && s != nil && s.v.ID != "" && s.v.Live == nil && a.setRecommended != nil
}

// sendVideoFeedback tells Douyin 推荐给朋友 or 不感兴趣 for s, the video
// shown. 不感兴趣 goes on to the next video at once, and only a failure is
// told when Douyin answers (#2016).
func (a *app) sendVideoFeedback(s *slot, action videoFeedbackAction) {
	if a.mode != modeDouyin || s == nil || a.shownVideo() != s || s.v.ID == "" || s.v.Live != nil {
		return
	}
	p := a.cur()
	id := s.v.ID
	want := !a.videoRecommended(s)
	label := onOff(want, "推荐给朋友", "取消推荐")
	var send func() error
	if action == feedbackNotInterested {
		if !a.canMarkNotInterested(s) {
			return
		}
		mark := a.markNotInterested
		send = func() error { return mark(id) }
		label = "不感兴趣"
	} else {
		if !a.canRecommend(s) {
			return
		}
		set := a.setRecommended
		send = func() error { return set(id, want) }
	}
	if !a.signedIn {
		a.openActiveLogin()
		return
	}
	state := a.videoFeedback[id]
	if state == nil {
		if a.videoFeedback == nil {
			a.videoFeedback = make(map[string]*videoFeedbackState)
		}
		state = &videoFeedbackState{}
		a.videoFeedback[id] = state
	}
	if state.pending {
		return
	}
	state.pending = true
	a.moreOpen = false
	notice := &videoFeedbackNotice{page: p, text: onOff(want, "正在推荐…", "正在取消推荐…")}
	if action == feedbackNotInterested {
		notice.text, notice.until = "已标记不感兴趣", a.clockNow().Add(videoFeedbackNoticeTime)
	}
	a.feedbackNotice = notice
	var done func(err error)
	done = func(err error) {
		state.pending = false
		if err == nil && action == feedbackRecommend {
			state.recommended = &want
		}
		if state.recommended == nil {
			delete(a.videoFeedback, id)
		}
		result := onOff(want, "已推荐给朋友", "已取消推荐")
		if err != nil {
			result = label + "没成功：" + err.Error()
			log.Print(result)
		}
		if action == feedbackRecommend {
			notice.text, notice.until = result, a.clockNow().Add(videoFeedbackNoticeTime)
		} else if err != nil {
			a.toast = result // over whatever plays by now
		}
		if a.mode != modeDouyin {
			return
		}
		if errors.Is(err, dy.ErrNeedLogin) {
			a.recheckLogin(label)
		}
		a.verifyPassport(err, func([]byte) {
			if a.videoFeedback == nil {
				a.videoFeedback = make(map[string]*videoFeedbackState)
			}
			a.videoFeedback[id] = state
			if action == feedbackRecommend {
				a.feedbackNotice = notice
			} else {
				a.toast = "已标记不感兴趣"
			}
			done(nil)
		})
	}
	post := a.accountPost()
	go func() {
		err := send()
		post(func() {
			if a.videoFeedback[id] == state {
				done(err)
			}
		})
	}()
	if action == feedbackNotInterested {
		if !slices.Contains(a.shownInFeed(), id) {
			a.keepShownInFeed([]string{id}) // 推荐 does not bring it again
		}
		a.moveVideo(p, p.idx+1, 1, time.Now())
	}
}

func (a *app) drawVideoFeedback(c *ui.Context, p *page) {
	notice := a.feedbackNotice
	if notice == nil || a.mode != modeDouyin || notice.page != p {
		return
	}
	if !notice.until.IsZero() {
		left := notice.until.Sub(a.clockNow())
		if left <= 0 {
			a.feedbackNotice = nil
			return
		}
		c.After(left)
	}
	ui.Box(c.Key("video-feedback")).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().ZIndex(22).PassThrough().Children(func() {
		ui.Box(c).Center().MaxWidth(380).Padding(8, 15).Radius(10).PassThrough().
			Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 5, 18, -4, pal.cardShadow).Children(func() {
			ui.Text(c, tl(notice.text)).FontSize(13).FontWeight(boldWeight(600)).TextColor(pal.text).MaxLines(3).TextAlign(ui.Center).Role(ui.RoleStatus).PassThrough()
		})
	})
}
