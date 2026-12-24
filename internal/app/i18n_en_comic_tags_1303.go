package app

// enTextComicTags1303: English strings for clickable comic detail tags (#1303).
var enTextComicTags1303 = map[string]string{
	"标签分类": "Tag Category",
}

func init() {
	enText = mergeEnText(enText, enTextComicTags1303)
}
