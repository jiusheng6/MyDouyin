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
	background := "韩语直播，主播在和观众聊天。用自然的中文口语，只译当前句。保留数量、动作方向、否定和反问语气，主语不明时省略。"
	last := ""
	if len(history) > 0 {
		last = history[len(history)-1]
	}
	background += koreanShotHint(last, text)
	for _, term := range koreanLiveTerms {
		if term.match.MatchString(text) {
			background += term.hint
		}
	}
	if len(history) > 0 {
		background += "\n前文：" + strings.Join(history, " ")
	}
	return "〖背景信息〗\n" + background + "\n请结合背景信息将以下文本翻译为 " + language + "。\n〖待翻译文本〗\n" + koreanGiftNumbers(last, text), 0
}

// A new object takes precedence over the previous line. For a bare 쏠게
// ("I'll ..."), borrow the object only if the previous context is unambiguous.
var (
	koreanShot  = regexp.MustCompile(`(^|[^\pL])(?:쏘(?:[고자지네는더셨십실신면세려다거나냐시]|[^\pL]|$)|쐈|쏴|쏠(?:게|까|래|거|줄|수|텐|[^\pL]|$)|쏜(?:다|거|대|적|[^\pL]|$)|쏩니)`)
	koreanGift  = regexp.MustCompile(`하트|별풍|후원|선물|도네이션`)
	koreanTreat = regexp.MustCompile(`밥값|밥을|밥은|밥\s|한턱|한\s*잔|점심|저녁|커피|술값|치킨|회식`)
	koreanShoot = regexp.MustCompile(`총알|총기|권총|소총|저격|사격|화살|탄창|헤드샷|(^|[^\pL])총(이|을|으로|[^\pL]|$)`)
)

func koreanShotHint(last, text string) string {
	if !koreanShot.MatchString(text) {
		return ""
	}
	for _, line := range []string{text, last} {
		gift, meal, shot := koreanGift.MatchString(line), koreanTreat.MatchString(line), koreanShoot.MatchString(line)
		switch {
		case gift && !meal && !shot:
			return "送礼时 쏘다 指刷礼物。"
		case meal && !gift && !shot:
			return "吃饭时 쏘다 指请客。"
		case shot && !gift && !meal:
			return "射击时 쏘다 指开枪或射箭。"
		case gift || meal || shot:
			return ""
		}
	}
	return ""
}

// Restrict glosses to the current cue. The model still sees the original
// history, without carrying a previous topic's terminology into a new one.
var koreanLiveTerms = []struct {
	match *regexp.Regexp
	hint  string
}{
	{regexp.MustCompile("채금|강퇴|도배"), "聊天室里 채금 是禁言，강퇴 是踢出，도배 是刷屏。"},
	{regexp.MustCompile("방종|합방"), "直播中 방종 指下播，합방 指一起直播。"},
	{regexp.MustCompile("의첸|의상 체인지|환복"), "直播造型中 의첸 是换装的简称，환복 指换衣服。"},
	{regexp.MustCompile("방명록"), "방명록 指个人主页的留言板。"},
	{regexp.MustCompile("방송국|즐찾|팬가입|팬클럽"), "平台上 즐찾 指收藏，팬가입 指加入粉丝团。"},
	{regexp.MustCompile(`구독|팔로우|좋아요(를)?\s*(눌|부탁)`), "平台上 구독 指订阅，팔로우 指关注，좋아요 指点赞。"},
	{regexp.MustCompile("채팅창|눈팅|고정 댓글|댓글 고정"), "直播中 채팅창 是公屏，눈팅 指潜水，고정 댓글 指置顶评论。"},
	{regexp.MustCompile(`시참|시청자\s*참여|친추|귓말|귓속말`), "组队时 시참 指观众参与，친추 是加好友，귓말 是私聊。"},
	{regexp.MustCompile(`연승|[0-9일이삼사오육칠팔구십몇]\s*연\s+승|연속\s*(승리|이겼|이긴|이기)`), "比赛中 연승 指连胜，保留连胜场数和是否中断。"},
	{regexp.MustCompile("연패"), "연패 在连输时指连败，连续夺冠时指蝉联冠军。"},
	{regexp.MustCompile("랭겜|랭크전|솔랭|듀오|일겜"), "游戏里 랭겜 是排位，솔랭 是单排，듀오 是双排，일겜 是普通匹配。"},
	{regexp.MustCompile(`(^|[^\pL])[렉랙](이|은|도|만)?\s*((계속|자꾸|좀|너무|엄청|많이)\s*)?(걸|먹|심|있|없)|버퍼링|버벅|화면.{0,8}끊`), "播放或游戏中 렉、버퍼링、버벅이다 指卡顿，화면 끊김 是画面卡顿。"},
	{regexp.MustCompile(`(소리|음성|오디오|마이크|사운드).{0,12}(끊[기겨겼김긴깁길]|끊어[지져졌]|잘리|잘려|뚝뚝)`), "音频问题中 소리가 끊기다 指声音断断续续，잘리다 指声音被截断。"},
	{regexp.MustCompile(`음소거|(소리|음성|오디오|마이크).{0,10}안\s*(들|나)`), "区分 음소거 静音、안 들리다 听不见和 소리가 안 나다 没声音。"},
	{regexp.MustCompile(`싱크.{0,6}(안\s*맞|밀|어긋)|입\s*모양.{0,12}안\s*맞`), "直播中音画 싱크 不对是指声音和画面不同步。"},
	{regexp.MustCompile("매니저"), "聊天室的 매니저 是房管，매니저를 맡다 指当房管。"},
	{regexp.MustCompile(`뉴[페패]이스|뉴[페패]\s*(소개|방송|첫방)`), "直播中 뉴페 是新面孔、新人，介绍新人时 뉴패 也是同一简称。"},
	{regexp.MustCompile(`건빵\s*(이?\s*되|됐|이신|이야|입니다|으로)`), "直播间身份变化时 건빵 指没有粉丝牌的普通观众。"},
	{regexp.MustCompile(`(왜|혼자).{0,10}긁[혔혀]|긁혀서\s*그래`), "聊天中因被说中而 긁히다 是破防、被戳中痛处。"},
	{regexp.MustCompile(`방제(를|가|는|에|도|\s|$)|캡[처쳐]\s*보드`), "直播中 방제 是直播间标题，캡처보드 是采集卡。"},
	{regexp.MustCompile(`신청곡|노래.{0,6}신청|곡.{0,4}신청`), "直播里 신청곡 是观众点的歌，신청하다 是点歌。"},
	{regexp.MustCompile(`포탑|강타.{0,6}없|서폿.{0,10}미드|정글러`), "游戏中的 포탑 是防御塔，빠지다 是撤退，강타 是惩戒，서폿 是辅助，미드 是中路。"},
	{koreanGift, "直播中 하트 是爱心，별풍선 是星气球，후원 是打赏。注意送出和收到的区别。"},
	{regexp.MustCompile("부럽|부러워|부러우면|배가? 아프"), "배 아프다 通常指肚子疼，明确表达嫉妒时指眼红。"},
	{regexp.MustCompile(`눈치\s*(보|봐)|신경\s*쓰지\s*마`), "눈치 보다 是看人脸色，신경 쓰지 마 是别在意。"},
	{regexp.MustCompile(`^아니[,， ]+\s*(근데|그게|그러니까|왜)`), "开头的 아니 也可能只是搭话或转折。"},
	{regexp.MustCompile(`\s뻔했|하마터면`), "表示险些发生时，保留“差点”的语气。"},
	{regexp.MustCompile(`어쩐지|왠지`), "恍然大悟的 어쩐지 是难怪，왠지 是不知怎么。"},
	{regexp.MustCompile(`실화냐|실화야|말이\s*돼|말도\s*안\s*돼`), "惊讶时 실화냐 可译为真的假的，말이 돼 是这合理吗，말도 안 돼 是不可能。"},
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

// First collect the entire candidate, including spaced or mixed numerals,
// so an invalid number cannot be partially converted (한 두 개, 2천 개).
const (
	koreanDigit      = `[일이삼사오육칠팔구]`
	koreanNativeTens = `열|스무|스물|서른|마흔|쉰|예순|일흔|여든|아흔`
	koreanNativeOnes = `한|두|세|네|다섯|여섯|일곱|여덟|아홉`
)

var (
	koreanCount        = regexp.MustCompile(`(^|[^\pL\pN_])((?:(?:[0-9만천백십]|` + koreanDigit + `|` + koreanNativeTens + `|` + koreanNativeOnes + `)\s*)+)개([\pL\pN_]*)`)
	koreanNumberParts  = regexp.MustCompile(`^(` + koreanDigit + `?만)?(` + koreanDigit + `?천)?(` + koreanDigit + `?백)?(?:(` + koreanDigit + `?십)?(` + koreanDigit + `)?|(` + koreanNativeTens + `)?(` + koreanNativeOnes + `)?)$`)
	koreanHundredCount = regexp.MustCompile(`^` + koreanDigit + `?백(?:` + koreanNativeOnes + `)$`)
	koreanExchange     = regexp.MustCompile(`달라(고|\s|$)|돌려\s*줘|보내\s*줘|쐈|쏴\s*줘`)
	koreanDog          = regexp.MustCompile(`강아지|반려견|멍멍|짖|개가\s*물었`)
	koreanShortCount   = regexp.MustCompile(`^천사(요|예요|입니다)?[?!.…~ ]*$`)
	koreanDigits       = map[string]int{"일": 1, "이": 2, "삼": 3, "사": 4, "오": 5, "육": 6, "칠": 7, "팔": 8, "구": 9}
	koreanTens         = map[string]int{"열": 10, "스무": 20, "스물": 20, "서른": 30, "마흔": 40, "쉰": 50, "예순": 60, "일흔": 70, "여든": 80, "아흔": 90}
	koreanOnes         = map[string]int{"한": 1, "두": 2, "세": 3, "네": 4, "다섯": 5, "여섯": 6, "일곱": 7, "여덟": 8, "아홉": 9}
)

// Accept Sino-Korean place values followed by either Sino-Korean or
// native tens and ones, e.g. 이백십삼 and 이백 열세.
func koreanCountValue(number string) int {
	p := koreanNumberParts.FindStringSubmatch(number)
	if p == nil || (p[6] == "스무" && p[7] != "") {
		return 0
	}
	total := koreanDigits[p[5]] + koreanTens[p[6]] + koreanOnes[p[7]]
	for i, unit := range []int{10000, 1000, 100, 10} {
		if place := p[i+1]; place != "" {
			first, _ := utf8.DecodeRuneInString(place)
			total += max(1, koreanDigits[string(first)]) * unit
		}
	}
	return total
}

// Normalize only the model input. 천사 also means angel, 만개 means full
// bloom, and 개 can mean dog. Don't infer a gift just from the preceding topic
// unless the entire answer is a count.
func koreanGiftNumbers(last, text string) string {
	if koreanDog.MatchString(text) {
		return text
	}
	priorGift := koreanGift.MatchString(last)
	if priorGift && strings.Contains(strings.ReplaceAll(last, " ", ""), "몇개") && koreanShortCount.MatchString(text) {
		return "1004개" + strings.TrimPrefix(text, "천사")
	}
	gift := koreanGift.MatchString(text)
	return koreanCount.ReplaceAllStringFunc(text, func(part string) string {
		m := koreanCount.FindStringSubmatch(part)
		prefix, raw, suffix := m[1], m[2], m[3]
		switch suffix {
		case "", "를", "만", "만요", "가", "씩", "도", "는", "나", "요", "예요", "입니다", "까지", "씩만", "야", "밖에", "씩이나", "라도", "씩요", "인데", "라고", "랑", "하고", "씩은":
		default:
			return part
		}
		number := strings.Join(strings.Fields(raw), "")
		count := koreanCountValue(number)
		if count == 0 || raw == "만" || koreanDigits[number] != 0 {
			return part
		}
		reply := priorGift && prefix == "" && strings.TrimRight(text, "?!.…~ ") == part
		exchange := count == 1004 && koreanExchange.MatchString(text)
		if !gift && !reply && !exchange && !koreanHundredCount.MatchString(number) {
			return part
		}
		return prefix + strconv.Itoa(count) + "개" + suffix
	})
}
