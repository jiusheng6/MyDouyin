package aisub

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Only contextual Korean live subtitles use greedy decoding and the model's
// background template. nil is single-line mode; []string{} is a new exchange.
func hyMTPrompt(language string, previous []string, text string) (string, float64) {
	hasHangul := func(r rune) bool { return unicode.Is(unicode.Hangul, r) }
	if previous == nil || (language != "简体中文" && language != "繁体中文") || !strings.ContainsFunc(text, hasHangul) || strings.ContainsAny(text, "〖〗") {
		return "将以下文本翻译为 " + language + "，注意只需要输出翻译后的结果，不要额外解释：\n\n" + text, 0.7
	}
	var history []string
	for i := len(previous) - 1; i >= 0 && i >= len(previous)-2; i-- {
		line := strings.Join(strings.Fields(previous[i]), " ")
		if !strings.ContainsFunc(line, hasHangul) || strings.ContainsAny(line, "〖〗") || utf8.RuneCountInString(line) > 96 {
			break
		}
		if line != text && (len(history) == 0 || history[0] != line) {
			history = append([]string{line}, history...)
		}
	}
	background := "韩语直播，主播在和观众聊天。使用自然的中文口语，保留数量和动作方向，主语不明时省略。"
	last := ""
	if len(history) > 0 {
		last = history[len(history)-1]
	}
	for _, term := range koreanLiveTerms {
		if term.match.MatchString(text) || term.match.MatchString(last) {
			background += term.hint
		}
	}
	if len(history) > 0 {
		background += "\n前文：" + strings.Join(history, " ")
	}
	return "〖背景信息〗\n" + background + "\n请结合背景信息将以下文本翻译为 " + language + "。\n〖待翻译文本〗\n" + koreanGiftNumbers(last, text), 0
}

// Give the model senses to disambiguate, never globally replace words such as
// 쏘다 (send a gift, treat someone to a meal or shoot).
var koreanLiveTerms = []struct {
	match *regexp.Regexp
	hint  string
}{
	{regexp.MustCompile("채금|강퇴|도배"), "聊天室里 채금 是禁言，강퇴 是踢出，도배 是刷屏。"},
	{regexp.MustCompile("방종|합방"), "直播中 방종 指下播，합방 指一起直播。"},
	{regexp.MustCompile("의첸|의상 체인지|환복"), "直播造型中 의첸 是换装的简称，환복 指换衣服。"},
	{regexp.MustCompile("방송국|즐찾|팬가입|팬클럽"), "平台上 즐찾 指收藏，팬가입 指加入粉丝团。"},
	{regexp.MustCompile("구독|팔로우|좋아요 눌"), "平台上 구독 指订阅，팔로우 指关注，좋아요 指点赞。"},
	{regexp.MustCompile("렉 걸|버퍼링|소리 끊"), "播放问题中 렉 或 버퍼링 指卡顿，소리 끊김 指声音断续。"},
	{regexp.MustCompile("매니저"), "聊天室的 매니저 指房管。"},
	{regexp.MustCompile("하트|후원|별풍선|선물"), "送礼时 하트 是爱心，쏘다 指送礼。"},
	{regexp.MustCompile("쏘네|쏘셨|쏴주|쏴 주|몇 개 쏜"), "直播里没提到请客或射击时，쏘다 通常指刷礼物。"},
	{regexp.MustCompile("부럽|부러워|부러우면|눈치|신경 쓰"), "嫉妒或羡慕的语境中 배 아프다 指眼红，신경 쓰지 마 指别在意。"},
	{regexp.MustCompile("밥값|밥을|한턱"), "吃饭时 쏘다 指请客。"},
	{regexp.MustCompile("오징어|생굴"), "聊食物时 갑오징어 是墨鱼，오징어 是鱿鱼，생굴 是生蚝。"},
	{regexp.MustCompile("꿔바로우|탕수육"), "꿔바로우 是锅包肉，탕수육 是韩式糖醋肉。"},
	{regexp.MustCompile("마라탕|샹궈"), "마라탕 是麻辣烫，마라샹궈（简称 샹궈）是麻辣香锅。"},
	{regexp.MustCompile("국밥|감자탕"), "국밥 是汤饭，감자탕 是韩式猪骨汤。"},
	{regexp.MustCompile("비제이|비제님|BJ|방장"), "直播间里 BJ 或 비제이 是主播，방장 是房主。"},
	{regexp.MustCompile("시그니처|시그송|리액션"), "直播打赏语境里 시그니처 是招牌互动，리액션 是主播对打赏的回应。"},
	{regexp.MustCompile("오빠|언니"), "称呼观众时保留昵称，오빠、언니 可称哥、姐。"},
	{regexp.MustCompile("달라(고|고요| 그래| 해)|돌려"), "注意谁向谁索要、谁还给谁。"},
	{regexp.MustCompile(`냐고(요)?[?？]$`), "句尾 냐고? 常在复述对方的问题，保留转述语气。"},
}

// Only normalize counts, leaving the original Korean caption untouched.
// 천사 also means angel and 개 can mean dog. A count needs a boundary on
// both sides and evidence of an exchange before resolving that homophone.
var (
	koreanCount      = regexp.MustCompile(`(^|[^\pL\pN])(?:(천사)|([일이삼사오육칠팔구]?)백\s*(한|두|세|네|다섯|여섯|일곱|여덟|아홉))\s*개([\pL\pN]*)`)
	koreanQuantity   = regexp.MustCompile("하트|별풍선|후원|쏘|쐈|보내|받았|달라|돌려줘")
	koreanShortCount = regexp.MustCompile(`^천사(요|예요|입니다)?[?!.…~ ]*$`)
	koreanHundreds   = map[string]int{"": 100, "일": 100, "이": 200, "삼": 300, "사": 400, "오": 500, "육": 600, "칠": 700, "팔": 800, "구": 900}
	koreanOnes       = map[string]int{"한": 1, "두": 2, "세": 3, "네": 4, "다섯": 5, "여섯": 6, "일곱": 7, "여덟": 8, "아홉": 9}
)

func koreanGiftNumbers(last, text string) string {
	if strings.Contains(strings.ReplaceAll(last, " ", ""), "몇개") && koreanQuantity.MatchString(last) && koreanShortCount.MatchString(text) {
		return "1004개" + strings.TrimPrefix(text, "천사")
	}
	return koreanCount.ReplaceAllStringFunc(text, func(part string) string {
		m := koreanCount.FindStringSubmatch(part)
		prefix, angel, hundreds, ones, suffix := m[1], m[2], m[3], m[4], m[5]
		switch suffix {
		case "", "를", "만", "만요", "가", "씩", "도", "는", "나", "요", "예요", "입니다", "까지", "씩만", "야":
		default:
			return part
		}
		count := 1004
		if angel != "" {
			if !koreanQuantity.MatchString(text) && !koreanQuantity.MatchString(last) {
				return part
			}
		} else {
			count = koreanHundreds[hundreds] + koreanOnes[ones]
		}
		return prefix + strconv.Itoa(count) + "개" + suffix
	})
}
