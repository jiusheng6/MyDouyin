package dy

import (
	"regexp"
	"slices"
	"strings"
)

// AIFilter is how far 不看 AI goes (#1756). A settings file keeps it by value.
type AIFilter string

const (
	AIFilterOff AIFilter = ""
	// AIFilterStandard leaves out what Douyin itself says AI made or may have
	// (Video.AINotice). Nothing else in a list tells: read 2026-12-28 over 511
	// works, 128 with the notice, aigc_info was null and is_aigc_media false on
	// each of the 478 that had them.
	AIFilterStandard AIFilter = "standard"
	// AIFilterStrict also leaves out a work whose caption says so (saysAIMade).
	AIFilterStrict AIFilter = "strict"
)

// Known is f, or AIFilterOff for a value a settings file was edited to.
func (f AIFilter) Known() AIFilter {
	if f == AIFilterStandard || f == AIFilterStrict {
		return f
	}
	return AIFilterOff
}

// Rejects reports whether f leaves v out. A live room is never one.
func (f AIFilter) Rejects(v Video) bool {
	if f.Known() == AIFilterOff || v.Live != nil {
		return false
	}
	return v.AINotice != "" || f == AIFilterStrict && saysAIMade(v.Desc)
}

// aiMadeRe is a phrase or #话题 that says AI made the work: a kind of AI work
// (AI短剧, AIGC动画), a credit (由@即梦AI 制作), or one of Douyin's campaigns for
// them (AI创作浪潮计划, 即梦AI创作者成长计划). AI on its own is a topic, not a claim.
var aiMadeRe = regexp.MustCompile(`(?:^|[^a-z0-9])ai(?:gc)? ?(?:创作|生成|制作|短剧|漫剧|剧情|剧集|动画|动漫|视频|短片|电影|绘画|作品)` +
	`|aigc$|由[ @]*(?:即梦|可灵|ai).{0,10}(?:制作|生成|创作)|即梦(?:ai)?(?:创作者|未来荧幕)`)

// aiTopicRe is what a phrase about AI works says, rather than one of a work: a
// lesson, a review, news.
var aiTopicRe = regexp.MustCompile(`教程|教学|课程|工具|软件|测评|评测|怎么|如何|取代|替代|识别|辨别|诈骗|骗局|监管|新规|行业`)

// saysAIMade reports whether a phrase of caption says AI made the work. Of 899
// works without Douyin's notice read 2026-12-28 it took 3: two #AI动画 and one
// #ai创作浪潮计划. AI lessons, news and 豆包 games stayed.
func saysAIMade(caption string) bool {
	phrases := strings.FieldsFunc(strings.ToLower(caption), func(r rune) bool { return strings.ContainsRune("#，。！？；,!?;\n", r) })
	return slices.ContainsFunc(phrases, func(p string) bool {
		p = strings.TrimSpace(p)
		return aiMadeRe.MatchString(p) && !aiTopicRe.MatchString(p)
	})
}
