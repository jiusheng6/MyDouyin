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
	return hyMTLivePrompt(language, previous, text, false)
}

func hyMTLivePrompt(language string, previous []string, text string, pandaLive bool) (string, float64) {
	hasHangul := func(r rune) bool { return unicode.Is(unicode.Hangul, r) }
	if previous == nil || (language != "简体中文" && language != "繁体中文") || !strings.ContainsFunc(text, hasHangul) || strings.ContainsAny(text, "〖〗") {
		return "将以下文本翻译为 " + language + "，注意只需要输出翻译后的结果，不要额外解释：\n\n" + text, 0.7
	}
	// The most recent topic boundary wins. A standalone greeting or thanks
	// should not inherit a different viewer's nickname or donation amount.
	viewer := koreanWelcomeName(text)
	if viewer != "" || koreanNewTopic.MatchString(text) || koreanCourtesy.MatchString(text) {
		previous = nil
	}
	announcement := koreanAnnouncement(text)
	var history []string
	for i := len(previous) - 1; i >= 0 && i >= len(previous)-2; i-- {
		line := strings.Join(strings.Fields(previous[i]), " ")
		if line == text || !strings.ContainsFunc(line, hasHangul) || strings.ContainsAny(line, "〖〗") || utf8.RuneCountInString(line) > 96 {
			break
		}
		// Don't borrow a previous result for a new announcement, or a
		// viewer name like 하트 (heart) as evidence of a gift.
		if koreanWelcomeName(line) != "" || announcement && koreanTally.MatchString(line) {
			break
		}
		if len(history) == 0 || history[0] != line {
			history = append([]string{line}, history...)
		}
		if koreanNewTopic.MatchString(line) || koreanCourtesy.MatchString(line) {
			break
		}
	}
	background := "韩语直播，主播在和观众聊天。用自然的中文口语，只译当前句。保留数量、动作方向、否定和原句语气。省略不明的主语，不从前文照搬人名和数字。"
	last := ""
	if len(history) > 0 {
		last = history[len(history)-1]
	}
	// A hesitation can split a question and its reply. Look past that one
	// pause for a referent, but never skip a new statement or an objection.
	topic := last
	if len(history) == 2 && koreanHesitation.MatchString(last) {
		topic = history[0]
	}
	// Repair only the model input. The raw transcript stays intact in the
	// UI and in the history used to recognize the next boundary.
	text = koreanSpokenCount(koreanSpokenInput(last, text))
	if viewer != "" {
		background += "主播在欢迎刚进直播间的观众。昵称原样保留为 " + viewer + "，어서 와 表示欢迎。"
	} else {
		if pandaLive {
			text = pandaBroadcastTerms(history, text)
			if strings.Contains(text, "랭킹전 방송") {
				background += "랭킹전 방송 译为打榜直播，나오다 表示上节目、参加直播。"
			}
			if strings.Contains(text, "식대전") || strings.Contains(text, "식사대전") {
				background += "节目里 식사대전、식대전 指用餐大赛。"
			}
			if strings.Contains(text, "시그니처 선물") {
				background += "시그니처 선물 是招牌礼物，역전 指比分反超。"
			}
		}
		background += koreanDialogueHint(last, text) + koreanShotHint(topic, text) + koreanSpokenHint(last, text) + koreanCounterHint(last, text)
		// A unit can be omitted while reading the next rows of a prize
		// table. Never propagate it across topics or convert bare numbers.
		if koreanPrizeRow.MatchString(text) && (koreanPrizeUnit.MatchString(last) ||
			koreanPrizeRow.MatchString(last) && len(history) == 2 && koreanPrizeUnit.MatchString(history[0])) {
			background += "接着宣读同一张奖金表，名次后的数字单位沿用万韩元，金额按当前句。"
		}
		if koreanPlug.MatchString(text) && koreanDevice.MatchString(strings.Join(history, " ")) {
			background += "说到用电器时，꼽는 可能是 꽂는 的口语说法，表示插上。"
		}
		for _, term := range koreanLiveTerms {
			if term.match.MatchString(text) {
				background += term.hint
			}
		}
		if pandaLive {
			background += pandaBroadcastHint(topic, text)
		}
	}
	if len(history) > 0 {
		background += "\n前文：" + strings.Join(history, " ")
	}
	return "〖背景信息〗\n" + background + "\n请结合背景信息将以下文本翻译为 " + language + "。\n〖待翻译文本〗\n" + koreanGiftNumbers(topic, text), 0
}

var (
	koreanNewTopic   = regexp.MustCompile(`^(?:그나저나|그건\s*그렇고|(?:다른|딴)\s*(?:이야|얘)(?:기인데|기지만|긴데)|화제를?\s*바꿔서)(?:[^\pL]|$)`)
	koreanCourtesy   = regexp.MustCompile(`^(?:아[ ,]+)?(?:정말 |진짜 |너무 )?(?:고마워요?|감사합니다|감사해요|어서\s*(?:와요?|오세요)|반갑습니다|잘\s*자요?)[.!！。~… ]*$`)
	koreanHesitation = regexp.MustCompile(`^(?:음+|어+|잠깐만요?|잠시만요?|글쎄요?)[.,…~ ]*$`)
	koreanRequest    = regexp.MustCompile(`면\s*안\s*(?:돼요?|될까(?:요)?|되나(?:요)?|되겠니)[?？]+$`)
	koreanQuestion   = regexp.MustCompile(`^안\s*돼요?[?？]+$`)
	koreanPlug       = regexp.MustCompile(`^꼽는\s*(?:거|것|게)(?:도|이|은)?\s*귀찮`)
	koreanDevice     = regexp.MustCompile(`틀어\s*볼|전기|플러그|콘센트|충전기|전원|멀티탭|난로|온풍기|히터`)
	koreanWelcome    = regexp.MustCompile(`^(@?[가-힣A-Za-z0-9_]{1,20}?)(?:\s*(님|씨|오빠|언니|누나|형님|형))?[ ,，]+어서\s*(?:와[요용유욤]?|오세요|오셔요|오십쇼|오십시오)[.!！。~…ㅋㅎ ]*$`)
	koreanAudience   = regexp.MustCompile(`^(?:다들|모두|여러분들?|친구들?|형|언니|누나|오빠|엄마|아빠|손님|선생|회장|방장|사장|매니저|너|얘들아|안녕|어서|아|와|네|응|어머)님?$`)
	koreanDirection  = regexp.MustCompile(`(?:에|로|리|히|게|서|좀|빨랑|얼른|당장|지금|먼저|같이|다시|여기|저기|후딱)$`)
	// Shared with the cue joiner. Whisper sometimes drops the unstressed
	// 서 in 기운이 없어서 그래. Infer it only inside an already joined cue.
	koreanClippedReason = regexp.MustCompile(`(?:기운|힘|체력|여유|정신).{0,8}없어$`)
	koreanReasonEnding  = regexp.MustCompile(`(?:[아어여워해돼라져려나러빠와줘]서|때문에|느라|려고)$`)
)

// Only take a name from an isolated chat welcome. A direction, adverb,
// kinship term or general greeting should still translate in its own right.
func koreanWelcomeName(text string) string {
	m := koreanWelcome.FindStringSubmatch(text)
	if m == nil || koreanAudience.MatchString(m[1]+m[2]) || (m[2] == "" && !strings.HasPrefix(m[1], "@") && koreanDirection.MatchString(m[1])) {
		return ""
	}
	return m[1]
}

// Keep the original speech in the translation field. A clipped ending can
// be a continuation (피곤해서 / 그래) or a new reply (같이 갈래? / 그래).
func koreanDialogueHint(last, text string) string {
	line := strings.TrimRight(text, ".。!！~… ")
	if stem, ok := strings.CutSuffix(strings.TrimSuffix(line, "요"), "그래"); ok {
		if stem == "" && koreanReasonEnding.MatchString(last) {
			return "这句承接前文解释原因，只译收尾语气。"
		}
		stem = strings.TrimSpace(stem)
		if koreanReasonEnding.MatchString(stem) || koreanClippedReason.MatchString(stem) {
			return "句尾的 그래 和前半句一起解释原因，按“是因为……”理解。"
		}
	}
	if koreanQuestion.MatchString(text) && koreanRequest.MatchString(last) {
		return "承接前一句请求，追问对方是否同意。"
	}
	if koreanRequest.MatchString(text) {
		return "表示请求或征求许可时，保留“就不能……吗”的问句语气。"
	}
	return ""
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
	{regexp.MustCompile(`(?:조정실|화면|자막|표를|자료|영상).{0,24}띄(?:워|우|웠)|^([아어네][, ]*)?띄워졌`), "在节目里 조정실 是导播间，要求 띄우다 表示把内容显示到屏幕上。"},
	{regexp.MustCompile(`(?:되|받|잃|놓치|굶|쫓겨나|잘리|망하|넘어가|먹|죽)게\s*생(?:겼|기겠|긴|길)`), "动词后 게 생겼다 表示眼看就要发生，되게 생겼어 是快要变成，不描述长相。"},
	{regexp.MustCompile(`[가-힣](?:다|라|자|냐)매(?:요|[,.?!~ ]|$)`), "口语 다매 是 다며 的缩略，反问对方“你不是说……吗”。"},
	{regexp.MustCompile(`[가-힣]지\s*뭐[.。!！~ ]*$`), "口语句尾 지 뭐 表示接受或无奈，保留动作，用“那就……呗”的语气。"},
	{regexp.MustCompile(`좀\s*[가-힣]+고\s*살(?:아|자|라고|면)`), "劝人 평소에 좀 하고 살다 是说平时多做点这件事。"},
	{regexp.MustCompile(`끝날\s*때까지\s*끝(?:난|나는)\s*게\s*아니`), "比赛口语，没到最后一刻就还没结束。"},
	{regexp.MustCompile(`(?:지면|졌|패배).{0,18}연패|연패.{0,18}(?:지면|졌|패배)`), "输掉比赛时 연패 表示连败，保留次数。"},
	{regexp.MustCompile(`강철\s*멘탈`), "강철 멘탈 表示心理素质过硬，未说完时保留停顿。"},
	{regexp.MustCompile(`팬더\s*클래스`), "节目名称 팬더클래스 保留为 Panda Class。"},
	{regexp.MustCompile(`이니셜.{0,16}(?:모으|모아|모았|수집|완성)`), "收集 이니셜 是集齐各字母。"},
	{regexp.MustCompile(`(?:^|\s)오빠들(?:[은한이만도에 ,.!?]|$)`), "招呼多位观众时，오빠들 可称“各位哥哥”。"},
	{regexp.MustCompile(`놀다\s*가(?:세|요|라|셔|렴)|놀다\s*가[.!~ ]*$`), "邀观众留下时，놀다 가세요 是“留下来玩一会儿吧”。"},
	{regexp.MustCompile(`반가[-…]+$|반갑습니다|반가워요`), "반갑다 指见到对方很高兴，未说 오랜만 时不暗示久别。"},
	{regexp.MustCompile(`(?:방송|시간|선물).{0,15}단축|단축.{0,16}(?:시간|선물)|단축을 (?:[가-힣]+ ){0,2}주[는셨실세]`), "단축 是缩短时长，直播中 단축을 주다 可指送缩时礼物。"},
	{regexp.MustCompile(`기(?:가|는)?\s*무(?:섭(?:노|네|다|지|잖|습)|서[워웠운])`), "动作后接 기 무섭다 译成“不敢做……”，动作尚未发生。"},
	{regexp.MustCompile(`(?:^| )닉네임`), "自报昵称时原样保留。"},
	{regexp.MustCompile(`윷놀이`), "韩国传统游戏 윷놀이 是尤茨棋，掷木棒走棋。"},
	{regexp.MustCompile(`(?:^| )팔(?:도|이|이랑|과|[, ])[^.!?]{0,10}다리`), "和双腿并列时，팔 指胳膊。"},
	{regexp.MustCompile(`(?:지|진) 말고(?: |$|[.,!?])`), "지 말고、진 말고 表示先别做前面的动作。"},
	{regexp.MustCompile(`갔다\s*오면|다녀\s*오면`), "对话中 갔다 오면 是等对方回来时。"},
	{regexp.MustCompile("걷기 운동|걷기운동"), "걷기 운동 指走路锻炼。"},
	{regexp.MustCompile("즉석복권|복권|로또"), "即开型彩票译作刮刮乐，区分买票花费和中奖金额。"},
	{regexp.MustCompile("채금|강퇴|도배"), "聊天室里 채금 是禁言，강퇴 是踢出，도배 是刷屏。"},
	{regexp.MustCompile(`듣방|운전.{0,8}뒷방`), "直播中 듣방 是只听不看，开车时说的 뒷방 可能是听音直播。"},
	{regexp.MustCompile(`^들어가세요[.!~ ]*(?:감사합니다)?[.!~ ]*$`), "直播间向观众道别时，들어가세요 表示慢走。"},
	{regexp.MustCompile("방종|합방"), "直播中 방종 指下播，합방 指一起直播。"},
	{regexp.MustCompile("의첸|의상 체인지|환복"), "直播造型中 의첸 是换装的简称，환복 指换衣服。"},
	{regexp.MustCompile("방명록"), "방명록 指个人主页的留言板。"},
	{regexp.MustCompile(`방송국|즐찾|팬\s*가입|팬클럽`), "平台上 즐찾 指收藏，팬 가입 指加入粉丝团。"},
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
	{koreanGift, "注意礼物的数量，区分送出和收到。"},
	{regexp.MustCompile("하트"), "直播中 하트 是爱心。"},
	{regexp.MustCompile("별풍"), "별풍선 是星气球。"},
	{regexp.MustCompile("후원|도네이션"), "直播中赞助指打赏。"},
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
	{regexp.MustCompile(`보일러.{0,6}(?:틀|켜|켰|꺼|끄|돌리)`), "居家时说 보일러 틀다 常指开暖气。"},
	{regexp.MustCompile("비제이|비제님|BJ|방장"), "直播间里 BJ 或 비제이 是主播，방장 是房主。"},
	{regexp.MustCompile("시그니처|시그송|리액션"), "直播打赏语境里 시그니처 是招牌互动，리액션 是主播对打赏的回应。"},
	{regexp.MustCompile("오빠|언니|오라버니"), "称呼观众时保留昵称，오빠、오라버니 可称哥，언니 可称姐。"},
	{regexp.MustCompile(`받아\s*줄\s*(?:기운|힘|여유|체력|정신)`), "说没精力时，받아주다 指应付对方、陪对方闹。"},
	{regexp.MustCompile(`^(?:그래\s*가지고|그래서|그니까|그러니까|왜냐하면)(?:\s*(?:그냥|그|이제|막|진짜))?[ ,…]*$`), "这是没说完的过渡语，保留停顿。"},
	{regexp.MustCompile(`[0-9]+\s*(?:시|분|살|명|개|시간|원)인가(?:\s|$)`), "数量后的 인가 有时表示不确定，可用“大概”“左右”。"},
	{regexp.MustCompile(`(?:^|[ ,])한 +두세 *(?:번|명|개|시간|곡|판|장|마리|잔|달)(?:만|씩|은|을|가|이|도|에|정도)?(?:[ ,.?!~…]|$)`), "두세 表示两三，前面的 한 表示大约。"},
	{regexp.MustCompile(`[0-9]+\s*(?:그리고\s*)?(?:하나만|한\s*개만|개만|만\s*주|도?\s*받|주면)`), "数字照写，原句没有说明单位或物品时不补。"},
	{regexp.MustCompile(`다고요(?:[\s,.!。！]|$)`), "重复或纠正时 다고요 表示强调刚才的话。"},
	{regexp.MustCompile(`다고(?:\s*(?:오빠|언니|형|누나))?[?？]+$`), "转述对方的话时，保留惊讶或确认的语气。"},
	{regexp.MustCompile(`달라(?:고| 그래| 해)|돌려\s*받|(?:돈|선물|하트)(?:을|를)?\s*(?:다시\s*)?돌려\s*(?:줘|주)`), "注意谁向谁索要、谁还给谁。"},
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
