package dy

import "testing"

// 不看 AI (#1756): 标准 goes by Douyin's own notice, 严格 also by a caption that
// says AI made the work; talk of AI stays. Captions are of works read
// 2026-12-28, but for the lessons and news.
func TestAIFilterRejects(t *testing.T) {
	t.Parallel()
	made := func(desc string) Video { return Video{Desc: desc} }
	for _, c := range []struct {
		name             string
		v                Video
		standard, strict bool
	}{
		{"declared", Video{AINotice: "作者声明：内容由 AI 生成"}, true, true},
		{"suspected", Video{AINotice: "疑似使用了 AI 生成技术，请谨慎甄别"}, true, true},
		{"live room", Video{Desc: "#AI短剧", Live: &Live{}}, false, false},
		{"genre", made("鬣狗毫无办法 #搞笑动画 #AI动画 #原创动画"), false, true},
		{"campaign", made("8-10决胜局落后！#乒乓球 #ai创作浪潮计划"), false, true},
		{"即梦 campaign", made("末日来了 #即梦AI创作者成长计划"), false, true},
		{"credit", made("【归墟】 本视频由@即梦AI 创作。\n长期连载中"), false, true},
		{"studio credit", made("一场谎言 全片由即梦短剧制作"), false, true},
		{"aigc", made("科幻 #公珍珠AIGC"), false, true},
		{"plain", made("猫咪 #日常"), false, false},
		{"AI as topic", made("AI正在颠覆笛卡尔？ #思想史 #AI #黎曼猜想"), false, false},
		{"AI worry", made("清华老人 浅谈一下AI焦虑 #vlog"), false, false},
		{"AI on camera", made("给AI 50块！它们会买什么？ #开箱 #AI #评测"), false, false},
		{"豆包 game", made("后室逃离，决战豆包！ #恐怖游戏#豆包"), false, false},
		{"AI lesson", made("懒人电子衣柜 #ai教程分享 #AI视频教程"), false, false},
		{"AI news", made("警惕AI生成视频诈骗，AI绘画会取代画师吗？"), false, false},
		{"latin word", made("Kai制作 #Thai动画"), false, false},
	} {
		if AIFilterOff.Rejects(c.v) || AIFilterStandard.Rejects(c.v) != c.standard || AIFilterStrict.Rejects(c.v) != c.strict {
			t.Errorf("%s: off %t, standard %t, strict %t; want false, %t, %t", c.name,
				AIFilterOff.Rejects(c.v), AIFilterStandard.Rejects(c.v), AIFilterStrict.Rejects(c.v), c.standard, c.strict)
		}
	}
}
