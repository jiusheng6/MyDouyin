package app

func init() {
	enText = mergeEnText(enText, map[string]string{
		"连播从后往前播，点击改为顺序播放":  "Autoplay goes from last to first. Click to play in order",
		"连播从前往后播，点击改为倒序播放":  "Autoplay goes from first to last. Click to play in reverse",
		"已改为倒序播放，打开「连播」后生效": "Playing in reverse once Autoplay is on",
		"已改为顺序播放，打开「连播」后生效": "Playing in order once Autoplay is on",
	})
}
