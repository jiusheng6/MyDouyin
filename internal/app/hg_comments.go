package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
)

const (
	hgDrawerTabEpisodes = 0
	hgDrawerTabComments = 1
	hgDrawerTabDanmaku  = 2
	hgDrawerTabInfo     = 3 // 简介 (#356), drawn second

	hgCommentTabEpisode = 0
	hgCommentTabSeries  = 1
)

// hgReplyThread holds the expanded reply list for one Hongguo comment or review.
type hgReplyThread struct {
	open    bool
	items   []hg.Comment
	seen    map[string]bool
	total   int64
	cursor  string
	hasMore bool
	loaded  bool
	loading bool
	err     string
	gen     int
	auto    autoPager
}

func (th *hgReplyThread) appendUnique(items []hg.Comment) {
	if th.seen == nil {
		th.seen = map[string]bool{}
	}
	for _, it := range items {
		if it.ID != "" {
			if th.seen[it.ID] {
				continue
			}
			th.seen[it.ID] = true
		}
		th.items = append(th.items, it)
	}
}

// hgCommentFeed holds a paginated list of Hongguo episode comments (episodeID != "")
// or whole-series reviews (episodeID == ""), plus per-comment reply threads.
type hgCommentFeed struct {
	seriesID   string
	episodeID  string
	items      []hg.Comment
	seen       map[string]bool
	total      int64
	score      string
	scoreCount int64
	cursor     string
	hasMore    bool
	loaded     bool
	loading    bool
	err        string
	gen        int
	threads    map[string]*hgReplyThread
	list       ui.ListState
	auto       autoPager

	// What is being written under the list.
	draft     string
	box       ui.Handle
	wantFocus bool
	sending   bool
	myScore   int           // of 10, which a review must give
	reply     hgReplyTarget // the comment draft answers, if any
}

// hgReplyTarget is the comment a reply answers: root, or replyID under it.
type hgReplyTarget struct {
	root, replyID, name string
}

func newHGCommentFeed(seriesID, episodeID string) *hgCommentFeed {
	return &hgCommentFeed{
		seriesID:  seriesID,
		episodeID: episodeID,
		seen:      map[string]bool{},
		threads:   map[string]*hgReplyThread{},
	}
}

// showEpisodeComments starts episodeID's comments. What was being written goes
// along, as 连播 turns to the next episode under it.
func (hp *hgPlayer) showEpisodeComments(episodeID string) {
	f := newHGCommentFeed(hp.series.ID, episodeID)
	if old := hp.epComments; old != nil && old.seriesID == f.seriesID && !old.sending {
		f.draft = old.draft
	}
	hp.epComments = f
}

func (f *hgCommentFeed) reset(seriesID, episodeID string) {
	f.gen++
	f.seriesID = seriesID
	f.episodeID = episodeID
	f.items = nil
	f.seen = map[string]bool{}
	f.total = 0
	f.score = ""
	f.scoreCount = 0
	f.cursor = ""
	f.hasMore = false
	f.loaded = false
	f.loading = false
	f.err = ""
	f.threads = map[string]*hgReplyThread{}
	f.list = ui.ListState{}
}

func (f *hgCommentFeed) appendUnique(items []hg.Comment) {
	if f.seen == nil {
		f.seen = map[string]bool{}
	}
	for _, it := range items {
		if it.ID != "" {
			if f.seen[it.ID] {
				continue
			}
			f.seen[it.ID] = true
		}
		f.items = append(f.items, it)
	}
}

func (f *hgCommentFeed) canLoadMore() bool {
	return len(f.items) > 0 && f.hasMore && !f.loading && f.err == ""
}

func (f *hgCommentFeed) isSeries() bool {
	return f == nil || f.episodeID == ""
}

// Identity lookup and signing precede HTTP and may outlive the context.
// Only the deadline or the service result may complete a given request.
func (a *app) hgRequestComments(fetch func(context.Context) (hg.CommentPage, error), apply func(hg.CommentPage, string)) {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	stop := context.AfterFunc(ctx, func() {
		a.post(func() { apply(hg.CommentPage{}, "请求超时") })
	})
	go func() {
		defer cancel()
		page, err := fetch(ctx)
		if !stop() {
			return
		}
		msg := ""
		if errors.Is(err, context.DeadlineExceeded) {
			msg = "请求超时"
		} else if err != nil {
			msg = hgFirstNonEmpty(hg.ClassifyError(err).Message, "评论加载失败，请重试")
		}
		a.post(func() { apply(page, msg) })
	}()
}

func (a *app) hgLoadCommentFeed(f *hgCommentFeed, reset bool) {
	h := a.hg
	if h == nil || h.svc == nil || f == nil || f.seriesID == "" {
		return
	}
	if reset {
		f.reset(f.seriesID, f.episodeID)
	} else if f.loading || (f.loaded && !f.hasMore) {
		return
	}
	a.ensureEmojis()
	f.loading = true
	f.err = ""
	gen := f.gen
	seriesID, episodeID, cursor := f.seriesID, f.episodeID, f.cursor
	svc := h.svc

	a.hgRequestComments(func(ctx context.Context) (hg.CommentPage, error) {
		if episodeID != "" {
			return svc.ListEpisodeComments(ctx, seriesID, episodeID, cursor)
		}
		return svc.ListSeriesComments(ctx, seriesID, cursor)
	}, func(page hg.CommentPage, msg string) {
		if f.gen != gen {
			return
		}
		f.loading = false
		f.err = msg
		if msg != "" {
			return
		}
		f.loaded = true
		f.appendUnique(page.Items)
		if page.Total > f.total {
			f.total = page.Total
		}
		if int64(len(f.items)) > f.total {
			f.total = int64(len(f.items))
		}
		if cursor == "" && page.Score != "" {
			f.score = page.Score
			f.scoreCount = page.ScoreCount
		}
		f.hasMore = page.HasMore && page.Cursor != "" && page.Cursor != cursor
		f.cursor = page.Cursor
	})
}

func (a *app) hgToggleCommentReplies(f *hgCommentFeed, cm hg.Comment) {
	if f == nil || cm.ID == "" {
		return
	}
	if f.threads == nil {
		f.threads = map[string]*hgReplyThread{}
	}
	th := f.threads[cm.ID]
	if th == nil {
		th = &hgReplyThread{seen: map[string]bool{}}
		f.threads[cm.ID] = th
	}
	if th.open {
		th.open = false
		return
	}
	th.open = true
	if !th.loaded && !th.loading {
		a.hgLoadCommentReplies(f, cm.ID, false)
	}
}

func (a *app) hgLoadCommentReplies(f *hgCommentFeed, commentID string, reset bool) {
	h := a.hg
	if h == nil || h.svc == nil || f == nil || f.seriesID == "" || commentID == "" {
		return
	}
	if f.threads == nil {
		f.threads = map[string]*hgReplyThread{}
	}
	th := f.threads[commentID]
	if th == nil {
		th = &hgReplyThread{open: true, seen: map[string]bool{}}
		f.threads[commentID] = th
	}
	if reset {
		th.gen++
		th.items = nil
		th.seen = map[string]bool{}
		th.cursor = ""
		th.hasMore = false
		th.loaded = false
		th.err = ""
	} else if th.loading || (th.loaded && !th.hasMore) {
		return
	}
	a.ensureEmojis()
	th.open = true
	th.loading = true
	th.err = ""
	feedGen, thGen := f.gen, th.gen
	seriesID, episodeID, cursor := f.seriesID, f.episodeID, th.cursor
	svc := h.svc

	a.hgRequestComments(func(ctx context.Context) (hg.CommentPage, error) {
		if episodeID != "" {
			return svc.ListEpisodeReplies(ctx, seriesID, episodeID, commentID, cursor)
		}
		return svc.ListSeriesReplies(ctx, seriesID, commentID, cursor)
	}, func(page hg.CommentPage, msg string) {
		if f.gen != feedGen || th.gen != thGen {
			return
		}
		th.loading = false
		th.err = msg
		if msg != "" {
			return
		}
		th.loaded = true
		th.appendUnique(page.Items)
		if page.Total > th.total {
			th.total = page.Total
		}
		th.hasMore = page.HasMore && page.Cursor != "" && page.Cursor != cursor
		th.cursor = page.Cursor
	})
}

// hgPostComment posts what is written under f: a comment on the episode, a
// reply to one, or a review with its score. It needs the 红果 account; refused,
// the text stays in the box.
func (a *app) hgPostComment(f *hgCommentFeed) {
	h := a.hg
	text := strings.TrimSpace(f.draft)
	if h == nil || text == "" || f.sending || f.isSeries() && f.myScore == 0 {
		return
	}
	api := a.hgAccount()
	if api == nil || !h.auth.signedIn {
		a.toast = "登录红果账号后才能发表评论"
		a.hgOpenLogin()
		return
	}
	f.sending = true
	me, to, score := h.auth.account, f.reply, f.myScore
	seriesID, episodeID := f.seriesID, f.episodeID
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), hgRequestTimeout)
		defer cancel()
		var cm hg.Comment
		var err error
		switch {
		case episodeID == "":
			cm, err = api.PostSeriesReview(ctx, seriesID, score, text)
		case to.root != "":
			cm, err = api.ReplyEpisodeComment(ctx, seriesID, episodeID, to.root, to.replyID, text)
		default:
			cm, err = api.PostEpisodeComment(ctx, seriesID, episodeID, text)
		}
		a.postTab(h, func() {
			f.sending = false
			if err != nil {
				a.toast = "评论没发出去：" + onOff(errors.Is(err, context.DeadlineExceeded), "请求超时", err.Error())
				return
			}
			// The answer may hold little more than the new id.
			if cm.Author == "" || cm.Author == "红果用户" {
				cm.Author = hgFirstNonEmpty(me.Name, "红果用户")
			}
			cm.AvatarURL = hgFirstNonEmpty(cm.AvatarURL, me.AvatarURL)
			if strings.TrimSpace(f.draft) == text {
				f.draft = ""
			}
			f.myScore = 0
			if to.root == "" {
				f.addOwn(cm)
			} else {
				cm.ReplyTo = onOff(to.replyID != "", to.name, "")
				if f.reply == to {
					f.reply = hgReplyTarget{}
				}
				if th := f.addOwnReply(to.root, cm); !th.loaded {
					a.hgLoadCommentReplies(f, to.root, false)
				}
			}
			a.toast = "评论已发布"
		})
	}()
}

// addOwn puts the comment just posted first and shows it.
func (f *hgCommentFeed) addOwn(cm hg.Comment) {
	rest := f.items
	f.items = nil
	f.appendUnique([]hg.Comment{cm})
	f.items = append(f.items, rest...)
	f.total++
	f.list.ScrollTo(0, ui.Start)
}

// addOwnReply opens root's replies with the one just posted.
func (f *hgCommentFeed) addOwnReply(root string, cm hg.Comment) *hgReplyThread {
	th := f.threads[root]
	if th == nil {
		th = &hgReplyThread{}
		f.threads[root] = th
	}
	th.open = true
	th.appendUnique([]hg.Comment{cm})
	for i := range f.items {
		if f.items[i].ID == root {
			f.items[i].ReplyCount++
		}
	}
	return th
}

// hgEnsureActiveComments ensures the active sub-tab feed in the player drawer has started loading.
func (a *app) hgEnsureActiveComments(hp *hgPlayer) {
	if hp == nil {
		return
	}
	if hp.commentTab == hgCommentTabSeries {
		if hp.seriesComments == nil || hp.seriesComments.seriesID != hp.series.ID {
			hp.seriesComments = newHGCommentFeed(hp.series.ID, "")
		}
		if !hp.seriesComments.loaded && !hp.seriesComments.loading && hp.seriesComments.err == "" {
			a.hgLoadCommentFeed(hp.seriesComments, false)
		}
		return
	}
	ep, ok := hp.currentEpisode()
	if !ok {
		return
	}
	if hp.epComments == nil || hp.epComments.seriesID != hp.series.ID || hp.epComments.episodeID != ep.ID {
		hp.showEpisodeComments(ep.ID)
	}
	if !hp.epComments.loaded && !hp.epComments.loading && hp.epComments.err == "" {
		a.hgLoadCommentFeed(hp.epComments, false)
	}
}

type hgCommentRowKind uint8

const (
	hgRowComment hgCommentRowKind = iota
	hgRowReply
	hgRowReplyActions
	hgRowFooter
)

type hgCommentRow struct {
	kind hgCommentRowKind
	ci   int
	ri   int
}

func flattenHGCommentRows(f *hgCommentFeed) []hgCommentRow {
	rows := make([]hgCommentRow, 0, len(f.items)*2+1)
	for i, cm := range f.items {
		rows = append(rows, hgCommentRow{kind: hgRowComment, ci: i})
		th := f.threads[cm.ID]
		if th != nil && th.open {
			for j := range th.items {
				rows = append(rows, hgCommentRow{kind: hgRowReply, ci: i, ri: j})
			}
		}
		if cm.ReplyCount > 0 || (th != nil && (th.open || len(th.items) > 0)) {
			rows = append(rows, hgCommentRow{kind: hgRowReplyActions, ci: i})
		}
	}
	rows = append(rows, hgCommentRow{kind: hgRowFooter})
	return rows
}

func (a *app) hgCommentsDrawerBody(c *ui.Context, h *hgApp, hp *hgPlayer) {
	a.hgEnsureActiveComments(hp)

	epLabel := "本集评论"
	if hp.epComments != nil && hp.epComments.total > 0 {
		epLabel = fmt.Sprintf("本集评论 %s", count(int(hp.epComments.total)))
	}
	srLabel := "剧评"
	if hp.seriesComments != nil && hp.seriesComments.total > 0 {
		srLabel = fmt.Sprintf("剧评 %s", count(int(hp.seriesComments.total)))
	}

	ui.Row(c.Key("hg-cm-subtabs")).Padding(10, 14, 6, 14).Gap(8).AlignItems(ui.Center).Children(func() {
		if a.hgPill(c, "cmtab:ep", epLabel, hp.commentTab == hgCommentTabEpisode) {
			hp.commentTab = hgCommentTabEpisode
			a.hgEnsureActiveComments(hp)
		}
		if a.hgPill(c, "cmtab:series", srLabel, hp.commentTab == hgCommentTabSeries) {
			hp.commentTab = hgCommentTabSeries
			a.hgEnsureActiveComments(hp)
		}
	})

	feed := hp.epComments
	emptyText := "本集暂无评论"
	if hp.commentTab == hgCommentTabSeries {
		feed = hp.seriesComments
		emptyText = "暂无剧评"
	}
	if feed == nil {
		ui.Column(c.Key("hg-cm-nil")).Grow(1).Center().Padding(20).Children(func() {
			ui.Text(c, tl(emptyText)).FontSize(12.5).TextColor(pal.faint)
		})
		return
	}

	if feed.isSeries() && feed.score != "" {
		ui.Row(c.Key("hg-cm-scorebar")).Padding(2, 14, 8, 14).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Row(c).Height(22).PaddingX(8).Radius(11).AlignItems(ui.Center).Background(pal.accent.Alpha(0.14)).Children(func() {
				ui.Text(c, tl(feed.score+" 分")).FontSize(11.5).FontWeight(boldWeight(700)).TextColor(pal.accent).SingleLine()
			})
			if feed.scoreCount > 0 {
				ui.Text(c, tl(fmt.Sprintf("%s 人评分", count(int(feed.scoreCount))))).FontSize(11.5).TextColor(pal.faint).SingleLine()
			}
		})
	}

	rows := flattenHGCommentRows(feed)
	// Rows keep their identity as replies and pages come between them, as
	// the ends autoPager watches must. The place stays by offset: the footer,
	// alone while the first page loads, would take the list to its end (#1666).
	feed.list.KeepOffset = true
	feed.list.Key = func(row int) any {
		r := rows[row]
		switch r.kind {
		case hgRowFooter:
			return "foot"
		case hgRowReply:
			cm := feed.items[r.ci]
			if th := feed.threads[cm.ID]; cm.ID != "" && th != nil && r.ri < len(th.items) && th.items[r.ri].ID != "" {
				return "r:" + cm.ID + ":" + th.items[r.ri].ID
			}
			return fmt.Sprintf("r:%d:%d", r.ci, r.ri)
		default:
			prefix := onOff(r.kind == hgRowComment, "c:", "a:")
			if id := feed.items[r.ci].ID; id != "" {
				return prefix + id
			}
			return fmt.Sprint(prefix, r.ci)
		}
	}
	loadOnListEnd(&feed.list, feed.canLoadMore(), func() { a.hgLoadCommentFeed(feed, false) })
	a.scrollables.addList(&feed.list)
	ui.List(c.Key(fmt.Sprintf("hg-cm-list:%s:%s:%d", feed.seriesID, feed.episodeID, hp.commentTab)), &feed.list, len(rows), func(row int) {
		r := rows[row]
		switch r.kind {
		case hgRowComment:
			cm := feed.items[r.ci]
			topPad := float32(14)
			if r.ci == 0 {
				topPad = 6
			}
			ui.Row(c.Key("hgcm:"+cm.ID)).Padding(topPad, cmPadX, 6, cmPadX).Gap(cmGap).AlignItems(ui.Start).Children(func() {
				a.hgAvatar(c, h, cm.AvatarURL, cm.Author, cmAvatar)
				ui.Column(c).Gap(6).Grow(1).Shrink(1).MinWidth(0).Children(func() {
					a.hgCommentContent(c, cm, cmText, false)
					a.hgReplyLink(c, feed, hgReplyTarget{root: cm.ID, name: cm.Author})
				})
			})
		case hgRowReply:
			cm := feed.items[r.ci]
			th := feed.threads[cm.ID]
			if th == nil || r.ri >= len(th.items) {
				return
			}
			rep := th.items[r.ri]
			ui.Row(c.Key("hgrep:"+rep.ID)).Padding(8, cmPadX, 2, cmReplyIndent).Gap(10).AlignItems(ui.Start).Children(func() {
				a.hgAvatar(c, h, rep.AvatarURL, rep.Author, cmReplyAvatar)
				ui.Column(c).Gap(4).Grow(1).Shrink(1).MinWidth(0).Children(func() {
					a.hgCommentContent(c, rep, cmReplyText, true)
					a.hgReplyLink(c, feed, hgReplyTarget{root: cm.ID, replyID: rep.ID, name: rep.Author})
				})
			})
		case hgRowReplyActions:
			cm := feed.items[r.ci]
			ui.Column(c.Key("hgrepa:"+cm.ID)).Padding(4, cmPadX, 12, cmReplyIndent).Gap(3).Children(func() {
				a.hgReplyActions(c, feed, cm)
			})
		case hgRowFooter:
			foot := ui.Row(c.Key("hg-cm-foot")).Padding(12, 14, 18, 14).Justify(ui.Center).Children(func() {
				switch {
				case feed.loading:
					ui.Text(c, tl("正在加载评论…")).FontSize(12).TextColor(pal.faint)
				case feed.err != "":
					ui.Column(c).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Text(c, tl(feed.err)).FontSize(12).TextColor(pal.faint)
						if ui.Button(c.Key("hg-cm-retry"), tl("重试")).Clicked() {
							a.hgLoadCommentFeed(feed, len(feed.items) == 0)
						}
					})
				case feed.hasMore:
					if ui.Button(c.Key("hg-cm-more"), tl("加载更多评论")).Clicked() {
						a.hgLoadCommentFeed(feed, false)
					}
				case len(feed.items) == 0:
					ui.Text(c, tl(emptyText)).FontSize(12.5).TextColor(pal.faint)
				default:
					ui.Text(c, tl("已经到底了")).FontSize(11.5).TextColor(pal.faint)
				}
			})
			feed.auto.load(c, foot, len(feed.items), feed.canLoadMore(), func() { a.hgLoadCommentFeed(feed, false) })
		}
	}).Grow(1)
	if a.hgAccount() != nil {
		ui.Box(c).FillWidth().Height(1).Background(pal.hairline)
		ui.Column(c.Key("hg-cm-composer")).Padding(10, 14, 12, 14).Children(func() {
			a.hgCommentComposer(c, feed)
		})
	}
}

// hgReplyLink is 回复 under an episode's comment. Reviews take none: 红果's
// reply endpoint here answers episode comments only.
func (a *app) hgReplyLink(c *ui.Context, f *hgCommentFeed, to hgReplyTarget) {
	if f.isSeries() || to.root == "" || a.hgAccount() == nil {
		return
	}
	ui.Row(c).Children(func() {
		if hgCommentLink(c, "reply:"+to.root+":"+to.replyID, "回复") {
			to.name = hgFirstNonEmpty(to.name, "红果用户")
			f.reply, f.wantFocus = to, true
		}
	})
}

// hgCommentComposer is the box a comment, a reply or a review is written in.
// A review's stars share its line, and go above it where that is too narrow.
func (a *app) hgCommentComposer(c *ui.Context, f *hgCommentFeed) {
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		if f.reply.root != "" {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tl("回复 @"+f.reply.name)).FontSize(11).FontWeight(boldWeight(600)).TextColor(pal.accent).SingleLine().Grow(1)
				if iconButton(c.Key("hg-cm-reply-cancel"), iconClose, 11, pal.muted, "取消回复").Clicked() {
					f.reply = hgReplyTarget{}
				}
			})
		}
		ui.Row(c).FillWidth().Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
			if f.isSeries() {
				f.scoreStars(c)
			}
			ui.Row(c.Key("hg-cm-line")).Grow(1).Shrink(1).MinWidth(240).Gap(8).AlignItems(ui.Center).Children(func() {
				a.hgCommentLine(c, f)
			})
		})
	})
}

// scoreStars are the five stars a review is scored with, two points each.
func (f *hgCommentFeed) scoreStars(c *ui.Context) {
	ui.Row(c.Key("hg-cm-stars")).Height(34).Shrink(0).AlignItems(ui.Center).Children(func() {
		ui.Text(c, tl("评分")).FontSize(12.5).FontWeight(boldWeight(600)).TextColor(pal.text).SingleLine().Margin(0, 6, 0, 0)
		for s := 2; s <= 10; s += 2 {
			b := ui.ButtonBase(c.Key(fmt.Sprint("hg-cm-star", s))).Size(24, 28).Center().FocusRing(false).Cursor(ui.CursorPointer).Label(tl(fmt.Sprintf("%d 分", s)))
			b.Children(func() {
				ui.Icon(c, iconStar).Size(17, 17).TextColor(onOff(s <= f.myScore, pal.accent, pal.faint.Alpha(onOff[float32](b.Hovered(), 0.8, 0.4))))
			})
			if b.Clicked() {
				f.myScore = s
			}
		}
		// As wide without a score as with one, for the box beside it to stay.
		ui.Row(c).Width(42).PaddingStart(6).Children(func() {
			ui.Text(c, tl(onOff(f.myScore > 0, fmt.Sprintf("%d 分", f.myScore), "未评"))).FontSize(12).FontWeight(boldWeight(600)).TextColor(onOff(f.myScore > 0, pal.accent, pal.faint)).SingleLine()
		})
	})
}

func (a *app) hgCommentLine(c *ui.Context, f *hgCommentFeed) {
	ph := "发一条友善的评论…"
	switch {
	case f.isSeries():
		ph = "写下你对这部剧的评价…"
	case f.reply.root != "":
		ph = "写下回复内容…"
	}
	in := ui.TextInputBase(c.Key("hg-cm-input"), &f.draft).Bind(&f.box).Grow(1).Shrink(1).MinWidth(0).Height(34).PaddingX(12).Radius(10).
		Background(pal.pillBg).Border(1, onOff(c.Focused(f.box), pal.accent.Alpha(0.6), pal.hairline)).
		Placeholder(tl(ph)).PlaceholderColor(pal.faint).TextColor(pal.text).FontSize(13).Label(tl("评论输入框"))
	if f.wantFocus {
		in.Focus()
		f.wantFocus = false
	}
	ready := !f.sending && strings.TrimSpace(f.draft) != "" && (!f.isSeries() || f.myScore > 0)
	send := ui.ButtonBase(c.Key("hg-cm-send")).Height(34).PaddingX(16).Radius(10).Center().FocusRing(false).Disabled(!ready).Label(tl("发布"))
	send.Background(onOff(ready, onOff(send.Hovered(), pal.accent.Alpha(0.9), pal.accent), pal.pillBg)).Children(func() {
		ui.Text(c, tl(onOff(f.sending, "…", "发布"))).FontSize(13).FontWeight(boldWeight(600)).TextColor(onOff(ready, white, pal.faint)).SingleLine()
	})
	if in.Submitted() || send.Clicked() {
		a.hgPostComment(f)
	}
}

// hgCommentLink is a quiet text button among the comments.
func hgCommentLink(c *ui.Context, key, label string) bool {
	b := ui.ButtonBase(c.Key(key)).Padding(2, 4).Radius(4).FocusRing(false).Cursor(ui.CursorPointer).Label(tl(label))
	b.Children(func() {
		ui.Text(c, tl(label)).FontSize(cmLink).FontWeight(boldWeight(600)).TextColor(onOff(b.Hovered(), pal.accent, pal.muted)).SingleLine()
	})
	return b.Clicked()
}

func (a *app) hgCommentContent(c *ui.Context, cm hg.Comment, size float32, isReply bool) {
	nameSize := size - 2
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		who := hgFirstNonEmpty(cm.Author, "红果用户")
		if isReply && cm.ReplyTo != "" {
			who += " ▸ " + cm.ReplyTo
		}
		ui.Text(c, tl(who)).FontSize(nameSize).FontWeight(boldWeight(600)).TextColor(pal.muted).SingleLine().Shrink(1).MinWidth(0)
		if cm.Score != "" {
			ui.Row(c).Height(18).PaddingX(6).Radius(9).AlignItems(ui.Center).Background(pal.accent.Alpha(0.14)).Children(func() {
				ui.Text(c, tl(cm.Score+"分")).FontSize(11).FontWeight(boldWeight(700)).TextColor(pal.accent).SingleLine()
			})
		}
	})

	if cm.Text != "" {
		spans, pics := a.emojiSpans(cm.Text, size, 0)
		if len(pics) == 0 {
			ui.Text(c, tl(cm.Text)).FontSize(size).LineHeight(cmLineHeight).TextColor(pal.text).Selectable()
		} else {
			ui.RichText(c, spans...).FontSize(size).LineHeight(cmLineHeight).TextColor(pal.text).Label(tl(cm.Text)).DrawObjects(pics.draw).Selectable()
		}
	}

	ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
		when := ago(cm.CreatedAt, time.Now())
		if when != "" {
			ui.Text(c, tl(when)).FontSize(cmSmall).TextColor(pal.faint).SingleLine().Grow(1)
		} else {
			ui.Spacer(c)
		}
		if cm.Likes > 0 {
			ui.Row(c).Gap(3).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, iconHeart).Size(13, 13).TextColor(pal.faint)
				ui.Text(c, tl(count(int(cm.Likes)))).FontSize(cmSmall).TextColor(pal.faint).SingleLine()
			})
		}
	})
}

func (a *app) hgReplyActions(c *ui.Context, f *hgCommentFeed, cm hg.Comment) {
	th := f.threads[cm.ID]
	open := th != nil && th.open
	if open && th.err != "" {
		ui.Text(c, tl(th.err)).FontSize(cmLink).TextColor(pal.faint)
	}
	link := func(key, label string) bool { return hgCommentLink(c, key, label) }
	row := ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
		switch {
		case !open:
			total := cm.ReplyCount
			if th != nil && th.total > total {
				total = th.total
			}
			label := "展开回复"
			if total > 0 {
				label = fmt.Sprintf("展开 %s 条回复", count(int(total)))
			}
			if link("exp:"+cm.ID, label) {
				a.hgToggleCommentReplies(f, cm)
			}
		case th.loading:
			ui.Text(c, tl("载入回复中…")).FontSize(11.5).TextColor(pal.faint)
		default:
			if th.err != "" {
				if link("rretry:"+cm.ID, "重试") {
					a.hgLoadCommentReplies(f, cm.ID, len(th.items) == 0)
				}
			} else if th.hasMore {
				if link("rmore:"+cm.ID, "展开更多回复") {
					a.hgLoadCommentReplies(f, cm.ID, false)
				}
			}
			if link("rclose:"+cm.ID, "收起") {
				th.open = false
			}
		}
	})
	if open {
		a.autoLoadReplies(c, &th.auto, row, len(th.items), th.hasMore && !th.loading && th.err == "", func() { a.hgLoadCommentReplies(f, cm.ID, false) })
	}
}

// hgDetailReviewsSection renders whole-series reviews on the Series Detail page.
func (a *app) hgDetailReviewsSection(c *ui.Context, h *hgApp, p *hgPage) {
	if p == nil || p.reviews == nil {
		return
	}
	f := p.reviews
	if p.detailScroll.reachedEnd() && f.canLoadMore() {
		a.hgLoadCommentFeed(f, false)
	}
	ui.Column(c.Key("hg-detail-reviews:" + p.seriesID)).Gap(12).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl("剧评")).FontSize(15).FontWeight(boldWeight(700)).TextColor(pal.strong)
			if f.score != "" {
				ui.Row(c).Height(22).PaddingX(8).Radius(11).AlignItems(ui.Center).Background(pal.accent.Alpha(0.14)).Children(func() {
					ui.Text(c, tl(f.score+" 分")).FontSize(11.5).FontWeight(boldWeight(700)).TextColor(pal.accent).SingleLine()
				})
			}
			var meta []string
			if f.scoreCount > 0 {
				meta = append(meta, fmt.Sprintf("%s 人评分", count(int(f.scoreCount))))
			}
			if f.total > 0 {
				meta = append(meta, fmt.Sprintf("%s 条剧评", count(int(f.total))))
			}
			if len(meta) > 0 {
				ui.Text(c, tl(strings.Join(meta, " · "))).FontSize(12).TextColor(pal.muted).SingleLine()
			}
		})
		if a.hgAccount() != nil {
			ui.Column(c.Key("hg-rev-composer")).FillWidth().Padding(12, 14).Radius(12).Background(pal.raised).Border(1, pal.hairline).Children(func() {
				a.hgCommentComposer(c, f)
			})
		}

		if f.err != "" && len(f.items) == 0 {
			ui.Row(c).Gap(10).AlignItems(ui.Center).Padding(12).Radius(12).Background(pal.raised).Border(1, pal.hairline).Children(func() {
				ui.Text(c, tl(f.err)).FontSize(12.5).TextColor(pal.muted).Grow(1)
				if ui.Button(c.Key("hg-rev-retry"), tl("重试")).Clicked() {
					a.hgLoadCommentFeed(f, true)
				}
			})
			return
		}
		if f.loading && len(f.items) == 0 {
			ui.Text(c, tl("正在加载剧评…")).FontSize(12.5).TextColor(pal.faint)
			return
		}
		if len(f.items) == 0 {
			ui.Text(c, tl("暂无剧评")).FontSize(12.5).TextColor(pal.faint)
			return
		}

		ui.Column(c.Key("hg-rev-cards")).Gap(10).Children(func() {
			for _, cm := range f.items {
				ui.Column(c.Key("hgrev:"+cm.ID)).FillWidth().Padding(14).Gap(8).Radius(12).
					Background(pal.raised).Border(1, pal.hairline).Children(func() {
					ui.Row(c).Gap(10).AlignItems(ui.Start).Children(func() {
						a.hgAvatar(c, h, cm.AvatarURL, cm.Author, 32)
						ui.Column(c).Gap(4).Grow(1).Shrink(1).MinWidth(0).Children(func() {
							a.hgCommentContent(c, cm, 13, false)
						})
					})
					th := f.threads[cm.ID]
					if th != nil && th.open && len(th.items) > 0 {
						ui.Column(c).Padding(6, 0, 2, 42).Gap(8).Children(func() {
							for _, rep := range th.items {
								ui.Row(c.Key("hgrevrep:" + rep.ID)).Gap(8).AlignItems(ui.Start).Children(func() {
									a.hgAvatar(c, h, rep.AvatarURL, rep.Author, 22)
									ui.Column(c).Gap(3).Grow(1).Shrink(1).MinWidth(0).Children(func() {
										a.hgCommentContent(c, rep, 12.5, true)
									})
								})
							}
						})
					}
					if cm.ReplyCount > 0 || (th != nil && (th.open || len(th.items) > 0)) {
						ui.Column(c).Padding(0, 0, 0, 42).Children(func() {
							a.hgReplyActions(c, f, cm)
						})
					}
				})
			}
		})

		if f.loading {
			ui.Text(c, tl("正在加载更多剧评…")).FontSize(12).TextColor(pal.faint)
		} else if f.hasMore {
			if f.err != "" {
				ui.Text(c, tl(f.err)).FontSize(12).TextColor(pal.muted)
			}
			more := ui.Row(c.Key("hg-rev-foot")).Children(func() {
				if ui.Button(c.Key("hg-rev-more"), tl(onOff(f.err != "", "重试", "查看更多剧评"))).Clicked() {
					a.hgLoadCommentFeed(f, false)
				}
			})
			f.auto.load(c, more, len(f.items), f.canLoadMore(), func() { a.hgLoadCommentFeed(f, false) })
		}
	})
}
