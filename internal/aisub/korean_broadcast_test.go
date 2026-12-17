package aisub

import (
	"context"
	"douyin/internal/media"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestPandaSpokenDomain(t *testing.T) {
	for _, tc := range []struct{ src, part string }{
		{"엑셀 방송을 하면서", "랭킹전 방송"},
		{"오늘 엑셀을 좀 많이 나왔다고 해서", "랭킹전 방송을"},
		{"엑셀을 계속", "랭킹전 방송을 계속"},
		{"시그 하나로 역전했어요", "시그니처 선물 하나로 역전"},
		{"식으로 하나로 역전이 됐는데", "시그니처 선물 하나로 역전"},
		{"서로 핑퐁하는 거야", "주고받"},
	} {
		got, _ := hyMTLivePrompt("简体中文", []string{}, tc.src, true)
		if !strings.Contains(got, tc.part) || strings.Contains(got, "방송 방송") {
			t.Errorf("%s -> %s", tc.src, got)
		}
		for _, h := range [][]string{nil, {}} {
			plain, _ := hyMTLivePrompt("简体中文", h, tc.src, h == nil)
			if strings.Contains(plain, tc.part) {
				t.Errorf("leaked into chat or other rooms: %s", plain)
			}
		}
	}
	for _, line := range []string{"엑셀 파일을 열어", "회사에서 엑셀 하면서", "엑셀을 밟아요", "엑셀을 잘해요", "시그널이 약해요", "그런 식으로 역전이 됐어", "탁구공을 서로 핑퐁하는 거예요"} {
		if got := pandaBroadcastTerms(nil, line); got != line {
			t.Errorf("%q -> %q", line, got)
		}
	}
	if got := pandaBroadcastTerms([]string{"파일을 열어요"}, "엑셀 하면서"); got != "엑셀 하면서" {
		t.Error(got)
	}
}
func TestKoreanBroadcastConfusables(t *testing.T) {
	lex := loadKoreanLexicon("")
	if got := lex.correct("다들 차려인 것 같습니다."); got != "다들 차례인 것 같습니다." {
		t.Error(got)
	}
	for _, line := range []string{"정신 차려", "빨리 차려", "차려인님"} {
		if lex.correct(line) != line {
			t.Error(line)
		}
	}
	if got := pandaBroadcastTerms([]string{"점수 차이가 커요"}, "떠나잡고 싶습니다"); got != "따라잡고 싶습니다" {
		t.Error(got)
	}
	if got := pandaBroadcastTerms([]string{"내일 가요"}, "떠나잡고 싶습니다"); got != "떠나잡고 싶습니다" {
		t.Error(got)
	}
}
func TestKoreanLiveBackingVocal(t *testing.T) {
	const tag = "This is the next song"
	for _, tc := range []struct {
		text          string
		speech, music float64
		local, want   bool
	}{
		{tag, .16, .52, true, true}, {tag, .85, .60, true, false}, {tag, .14, .05, true, false},
		{tag, .17, .70, false, false}, {"Thank you!", .1, .68, true, false}, {"노래 같이 불러 줘요", .17, .63, true, false},
		{"다음 영상에서 만나요.", .14, .61, true, true}, {"다음 영상에서 만나요.", .91, .61, true, false},
	} {
		k := &koreanPass{negotiated: tc.local, YamnetFrames: 4, Speech: tc.speech, Music: tc.music, Singing: .05, MDXUsed: true}
		tr := transcription{Language: "ko", Text: tc.text, Segments: []transcriptionSegment{{Text: tc.text, End: 2, AvgLogprob: -.75}}, Korean: k}
		out := tr.cleanKoreanFinal()
		if k.Background != tc.want || (out.Text == "") != tc.want || (len(out.Segments) == 0) != tc.want {
			t.Errorf("%+v -> %+v", tc, out)
		}
	}
}

func TestSeparatedMusicUncertainPhonetics(t *testing.T) {
	k := &koreanPass{negotiated: true, YamnetFrames: 6, Music: .65, Speech: .31, MDXUsed: true}
	r := transcription{Language: "ko", Korean: k, Segments: []transcriptionSegment{{Text: "오 예 렛 미 고", AvgLogprob: -1.1}}}
	if !r.backingVocal() {
		t.Fatal("very weak phonetic lyric leaked")
	}
	r.Segments[0].AvgLogprob = -.31
	if r.backingVocal() {
		t.Fatal("dropped clear host speech")
	}
}
func TestBufferedPandaWindow(t *testing.T) {
	const rate = media.SubtitleSampleRate
	const normal = 2800 * time.Millisecond
	for _, tc := range []struct {
		enabled bool
		lead    time.Duration
		extra   int
		want    time.Duration
	}{
		{true, 2 * time.Second, 8, 4 * time.Second},
		{true, 2 * time.Second, 4, normal},
		{true, 100 * time.Millisecond, 8, normal},
		{false, 2 * time.Second, 8, normal},
	} {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		data := make([]int16, 6*rate)
		for i := range data {
			data[i] = int16(4000 * (1 - 2*(i%2)))
		}
		const step = rate / 5
		q := make(chan aheadBlock, 24)
		for i := 0; i < 14+tc.extra; i++ {
			q <- aheadBlock{pcm: media.SubtitlePCM{Samples: data[i*step : (i+1)*step]}}
		}
		a := &liveAheadAudio{parent: ctx, blocks: q, stop: cancel}
		r := newLiveSpeechAudio(a, "")
		r.preview = func(context.Context, media.SubtitlePCM) {}
		r.adaptive = tc.enabled
		r.playhead = func() time.Duration { return -tc.lead }
		p, err := r.Read(ctx, 0, normal)
		cancel()
		if err != nil || p.End != tc.want || !slices.Equal(p.Samples, data[:int(tc.want/pcmFrame)]) {
			t.Errorf("%+v end=%v err=%v", tc, p.End, err)
		}
	}
}
func TestQuietLeadPreservesFirstWord(t *testing.T) {
	const f = media.SubtitleSampleRate / 25
	buf := make([]int16, 32*f)
	buf[20*f] = 30000
	if quietLead(buf) != 0 {
		t.Fatal("cut on a click")
	}
	for i := 20 * f; i < len(buf); i++ {
		buf[i] = int16((i%2*2 - 1) * 4500)
	}
	if n := quietLead(buf); n != 16*f {
		t.Fatalf("lead=%d", n)
	}
	for i := 0; i < 4*f; i++ {
		buf[i] = int16((i%2*2 - 1) * 2200)
	}
	if quietLead(buf) != 0 {
		t.Fatal("cut inside speech")
	}
}
