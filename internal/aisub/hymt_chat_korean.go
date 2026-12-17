package aisub

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// These are complete comments, never substitutions inside a name or sentence.
// No previous viewer's message can supply a missing unit or gift.
const (
	chatNumber = `(?:[0-9]{1,3}(?:,[0-9]{3})+|[0-9]+)`
	chatCheer  = `(?:화이팅|파이팅|홧팅|팟팅|ㅎㅇㅌ|ㅍㅇㅌ)`
	chatAction = `(?:추천|즐겨찾기|즐찾|구독|좋아요|알림설정|팔로우|팬가입)`
)

var (
	chatAddress  = regexp.MustCompile(`^(?:[@＠][\pL\pN_.-]{1,32}|[\pL\pN_]{1,20}님)(?:\s*[:,：，]\s*|\s+)`)
	chatTail     = regexp.MustCompile(`[\s.!?~！？。…～\p{So}\p{Sk}\x{200d}\x{fe0f}ㅋㅎㅠㅜ]+$`)
	chatLaugh    = strings.NewReplacer("ㅋ", "哈", "ㅎ", "嘿", "ㅠ", "呜", "ㅜ", "呜")
	chatGift     = regexp.MustCompile(`^(하트|별풍선|별풍|선물)?\s*(` + chatNumber + `|[가-힣 ]+)\s*개(씩)?\s*(감사합니다|감사해요|고마워요?|보내\s*주세요|쏴\s*주세요)?$`)
	chatScore    = regexp.MustCompile(`^(현재\s*)?(?:(스코어|점수)(?:는)?\s*[:：]?\s*)?([0-9]+)\s*(대|[:：])\s*([0-9]+)(?:입니다|이에요|예요)?$`)
	chatTally    = regexp.MustCompile(`^(?:([0-9]+)\s*(?:등|위)\s*[:：]?\s*)?(` + chatNumber + `)\s*(점|포인트|표)(?:\s*(차이?|차이입니다|입니다|이요))?$`)
	chatRank     = regexp.MustCompile(`^([0-9]+)\s*(?:등|위)(?:입니다|예요|이에요)?$`)
	chatEntry    = regexp.MustCompile(`^([0-9]+)\s*번\s*(후보|선수|참가자)?\s*`)
	chatVote     = regexp.MustCompile(`^(에게|한테)?투표(?:해주세요|부탁드립니다|부탁드려요)$`)
	chatCheers   = regexp.MustCompile(`^(?:` + chatCheer + `)+$`)
	chatCheering = regexp.MustCompile(chatCheer)
	chatPromo    = regexp.MustCompile(`^(?:다들|여러분)?(` + chatAction + `(?:(?:과|와|하고|랑|이랑|[,，+&·/])?` + chatAction + `){0,3})(?:을|를)?(?:한번씩|한번)?(?:부탁드려요|부탁드립니다|부탁해요|눌러주세요|해주세요)$`)
	chatActions  = regexp.MustCompile(chatAction)
)

var chatPhrases = map[string]string{
	"안녕하세요": "你好", "안녕하세용": "你好呀", "안녕하십니까": "您好", "여러분안녕하세요": "大家好",
	"어서오세요": "欢迎光临", "어서와요": "欢迎呀", "어서와": "欢迎", "반갑습니다": "很高兴见到你",
	"반가워요": "很高兴见到你", "수고하셨습니다": "辛苦了", "고생하셨어요": "辛苦了",
	"감사합니다": "谢谢", "감사해요": "谢谢", "고마워요": "谢谢", "축하합니다": "恭喜",
	"후원감사합니다": "谢谢打赏", "선물감사합니다": "谢谢送的礼物", "하트감사합니다": "谢谢送的爱心",
	"방송시작합니다": "开播啦", "방송보러오세요": "欢迎来看直播", "많은시청부탁드립니다": "欢迎大家收看",
	"가즈아": "冲啊", "가보자": "冲吧", "우승가즈아": "冲冠军吧", "힘내세요": "加油",
	"응원합니다": "支持你", "응원할게요": "我会为你加油", "다들화이팅": "大家加油", "다들파이팅": "大家加油",
	"몇대몇": "几比几", "몇대몇이에요": "现在几比几", "몇점차": "差几分",
}

var chatGiftUnits = map[string]string{"": "个", "하트": "颗爱心", "별풍선": "个星气球", "별풍": "个星气球", "선물": "份礼物"}
var chatScoreUnits = map[string]string{"점": "分", "포인트": "积分", "표": "票"}
var chatEntryTypes = map[string]string{"후보": "候选人", "선수": "选手", "참가자": "参赛者"}

var chatPromoZH = map[string]string{
	"추천": "点推荐", "즐겨찾기": "收藏", "즐찾": "收藏", "구독": "订阅",
	"좋아요": "点赞", "알림설정": "开启通知", "팔로우": "关注", "팬가입": "加入粉丝团",
}

func koreanChatTranslation(text string) string {
	if !strings.ContainsFunc(text, func(r rune) bool { return unicode.Is(unicode.Hangul, r) }) {
		return ""
	}
	prefix := chatAddress.FindString(text)
	body := text[len(prefix):]
	tail := chatTail.FindString(body)
	zh := koreanChatPhrase(strings.TrimSpace(body[:len(body)-len(tail)]))
	if zh == "" {
		return ""
	}
	return prefix + zh + chatLaugh.Replace(tail)
}

func koreanChatPhrase(text string) string {
	if m := chatGift.FindStringSubmatch(text); m != nil {
		n := m[2]
		// Keep punctuation and leading zeros in typed counts.
		if n[0] < '0' || n[0] > '9' {
			count := koreanCountValue(strings.ReplaceAll(n, " ", ""))
			if m[1] == "" || count == 0 {
				return ""
			}
			n = strconv.Itoa(count)
		}
		gift := n + chatGiftUnits[m[1]]
		switch strings.ReplaceAll(m[4], " ", "") {
		case "":
			if m[3] != "" {
				return "各" + gift
			}
			return gift
		case "보내주세요", "쏴주세요":
			if m[3] != "" {
				return "请各送" + gift
			}
			return "请送" + gift
		default:
			if m[3] != "" {
				return "谢谢大家各送的" + gift
			}
			return "谢谢送的" + gift
		}
	}
	if m := chatScore.FindStringSubmatch(text); m != nil {
		// A plain clock time or 1대1 (one-on-one) need not be a score.
		if m[2] == "" && (m[4] != "대" || m[1] == "" && m[3] == "1" && m[5] == "1") {
			return ""
		}
		score := m[3] + "比" + m[5]
		if m[1] != "" {
			return "当前比分" + score
		}
		return score
	}
	if m := chatTally.FindStringSubmatch(text); m != nil {
		score := m[2] + chatScoreUnits[m[3]]
		if strings.HasPrefix(m[4], "차") {
			score = "差" + score
		}
		if m[1] != "" {
			return "第" + m[1] + "名，" + score
		}
		return score
	}
	if m := chatRank.FindStringSubmatch(text); m != nil {
		return "第" + m[1] + "名"
	}
	if m := chatEntry.FindStringSubmatch(text); m != nil {
		entry := m[1] + "号" + chatEntryTypes[m[2]]
		rest := strings.Join(strings.Fields(text[len(m[0]):]), "")
		vote := chatVote.FindStringSubmatch(rest)
		switch {
		case rest == "" && m[2] != "":
			return entry
		case chatCheers.MatchString(rest):
			return entry + chatCheering.ReplaceAllString(rest, "加油")
		case rest == "응원합니다":
			return "支持" + entry
		case vote != nil && (m[2] != "" || vote[1] != ""):
			return "请投给" + entry
		}
		// 번 alone can also count repetitions.
		return ""
	}
	// Only remove spacing after matching digits. "1 2" must not become 12.
	compact := strings.Join(strings.Fields(text), "")
	if chatCheers.MatchString(compact) {
		return chatCheering.ReplaceAllString(compact, "加油")
	}
	if m := chatPromo.FindStringSubmatch(compact); m != nil {
		actions := chatActions.FindAllString(m[1], -1)
		for i, word := range actions {
			actions[i] = chatPromoZH[word]
		}
		return "请大家" + strings.Join(actions, "、")
	}
	return chatPhrases[compact]
}
