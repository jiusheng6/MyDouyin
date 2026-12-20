package app

import (
	"context"
	"strings"
	"time"
	"unicode"

	"douyin/internal/yt"
)

// YouTube comments' 翻译 (#1125): a comment, or a reply, not in the window's
// language offers 翻译 on its meta line. It goes to the custom translator
// when one is set up, else to the free chain YouTube's subtitles use, over
// YouTube's own proxy. The translation stays with the comment, so 原文 and
// 翻译 switch back and forth without asking again; a failure says so on the
// button, which tries again.

type ytCommentTrans struct {
	text       string
	show, busy bool
	failed     bool
}

// ytCommentTarget is the language comments translate into: the window's.
func (a *app) ytCommentTarget() string {
	if uiLang() == langEnglish {
		return "en"
	}
	return a.subtitleTranslateTarget()
}

// ytCommentNeedsTranslation is whether text is worth translating into
// target: not already Chinese for Chinese, not plain ASCII for English.
func ytCommentNeedsTranslation(text, target string) bool {
	text = strings.TrimSpace(text)
	if text == "" {
		return false
	}
	if strings.HasPrefix(target, "zh") {
		return !yt.IsChinese(text)
	}
	for _, r := range text {
		if r > unicode.MaxASCII && unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

// ytCommentShown is cm's text as it shows: its translation once asked for.
func ytCommentShown(yp *ytPlayer, cm yt.Comment) string {
	if t := yp.comments.trans[cm.ID]; t != nil && t.show && t.text != "" {
		return t.text
	}
	return cm.Text
}

// ytCommentTranslateLabel is what cm's button says, "" for none.
func (a *app) ytCommentTranslateLabel(yp *ytPlayer, cm yt.Comment) string {
	t := yp.comments.trans[cm.ID]
	switch {
	case t != nil && t.busy:
		return "翻译中…"
	case t != nil && t.show:
		return "原文"
	case t != nil && t.failed:
		return "翻译失败，重试"
	case t != nil && t.text != "":
		return "翻译"
	case !ytCommentNeedsTranslation(cm.Text, a.ytCommentTarget()):
		return ""
	}
	return "翻译"
}

// ytToggleCommentTranslation translates cm, or switches between its
// translation and the original once it has come.
func (a *app) ytToggleCommentTranslation(yp *ytPlayer, cm yt.Comment) {
	y := a.yt
	cf := yp.comments
	t := cf.trans[cm.ID]
	switch {
	case t != nil && t.busy:
		return
	case t != nil && t.text != "":
		t.show = !t.show
		return
	case y == nil || y.svc == nil:
		return
	}
	if cf.trans == nil {
		cf.trans = map[string]*ytCommentTrans{}
	}
	t = &ytCommentTrans{busy: true}
	cf.trans[cm.ID] = t
	svc, target := y.svc, a.ytCommentTarget()
	custom, useCustom := a.customTranslation()
	cues := []yt.SubtitleCue{{Text: cm.Text}}
	go func() {
		var out []yt.SubtitleCue
		var err error
		if useCustom {
			out = ytCustomTranslate(svc, custom, cues, target)
		} else {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			out, err = svc.TranslateSubtitles(ctx, cues, target)
			cancel()
		}
		text := ""
		if err == nil && len(out) == 1 {
			text = strings.TrimSpace(out[0].Translated)
		}
		a.post(func() {
			t.busy, t.failed = false, text == ""
			t.text, t.show = text, text != ""
		})
	}()
}
