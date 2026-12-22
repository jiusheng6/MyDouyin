package app

// enTextComicReader1300: English strings for desktop comic reader strip width margins (#1300).
var enTextComicReader1300 = map[string]string{
	"条漫宽度":     "Strip width",
	"宽度 %d%%":  "Width %d%%",
	"条漫排版宽度":   "Strip reading width",
	"留白 %d%%":  "Margin %d%%",
	"收窄条漫宽度":   "Narrow strip width",
	"加宽条漫宽度":   "Widen strip width",
	"条漫阅读宽度滑块": "Strip reading width slider",
}

func init() {
	enText = mergeEnText(enText, enTextComicReader1300)
}
