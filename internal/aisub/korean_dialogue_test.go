package aisub

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestKoreanLexicon(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "korean_terms.tsv")
	if err := os.WriteFile(p, []byte("\ufeff올방\t올밤\r\n# comment\n꿔바로우\t대체\n음악\t〖배경〗\n방\t다른\n가짜\t공백 포함\n"), 0600); err != nil {
		t.Fatal(err)
	}
	lex := loadKoreanLexicon(dir)
	for _, sample := range [][2]string{
		{"오늘은 꼬바로우랑 마라상궈!", "오늘은 꿔바로우랑 마라샹궈!"},
		{"올방이랑 리엑션도", "올밤이랑 리액션도"},
		{"a꼬바로우 123꼬바로우 꺼바로우님 팬리엑션", "a꼬바로우 123꼬바로우 꺼바로우님 팬리엑션"},
		{"우리 방 음악 가짜", "우리 방 음악 가짜"},
		{"방역목에 써 줘. 방역 방역목록", "방명록에 써 줘. 방역 방역목록"},
		{"바람이 불어오면 좋아", "바람이 불어오면 좋아"},
		{"불어오면 지는 거야!", "부러우면 지는 거야!"},
	} {
		if got := lex.correct(sample[0]); got != sample[1] {
			t.Errorf("correct(%q) = %q, want %q", sample[0], got, sample[1])
		}
	}
	if loadKoreanLexicon("").correct("올방") != "올방" {
		t.Error("dictionary escaped its session")
	}
}

func TestKoreanReportedClauseAfterBreath(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		ms   int
		join bool
	}{
		{"비가 와서 좀 더", "춥대", 0, true},
		{"비가 와서 좀 더", "근데 다들", 0, false},
		{"레오빠는", "덥대", 500, true},
		{"지수님은", "나중에 온대요", 500, false},
		{"지수님은", "갔대요?", 500, false},
		{"레오빠는", "덥대", 580, false},
		{"오늘은", "덥대", 500, false},
		{"하고", "싶어", 500, false},
	} {
		if got := koreanJoinText(tc.a, tc.b, time.Duration(tc.ms)*time.Millisecond); got != tc.join {
			t.Errorf("%+v got %v", tc, got)
		}
	}
}

func TestKoreanDialogueBoundaries(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		ok   bool
	}{
		{"친구랑", "영화를 봤어요.", true},
		{"오늘 방송은", "여기까지입니다", true},
		{"점심을 먹고", "같이 갈래?", true},
		{"영화 봤어요?", "방금 봤어요", false},
		{"밥을 먹고", "네", false},
		{"밥을 먹고", "근데 어디야?", false},
		{"하긴 해 나는", "내일 다시", false},
		{"오늘은", "hello", false},
		{"친구랑", "친구랑", false},
	} {
		a := Cue{Start: time.Second, End: 2 * time.Second, Text: tc.a}
		b := Cue{Start: 2 * time.Second, End: 4 * time.Second, Text: tc.b}
		if got := koreanContinuation(a, b); got != tc.ok {
			t.Errorf("%q / %q: got %t", tc.a, tc.b, got)
		}
		b.Start += 300 * time.Millisecond
		if koreanContinuation(a, b) {
			t.Fatal("joined across silence")
		}
		b.Start = a.End
		b.End = 8 * time.Second
		if koreanContinuation(a, b) {
			t.Fatal("long sentence held together")
		}
	}
}

func TestKoreanJoinFutureOnly(t *testing.T) {
	a := Cue{Start: time.Second, End: 2 * time.Second, Text: "친구랑"}
	b := Cue{Start: 2 * time.Second, End: 4 * time.Second, Text: "영화를 봤어요."}
	for _, tt := range []struct {
		at               time.Duration
		contiguous, join bool
	}{
		{0, true, true}, {0, false, false}, {800 * time.Millisecond, true, false}, {time.Second, true, false},
	} {
		store := NewCueStore()
		store.Append(a)
		store.SetTranslation(a.Start, a.Text, "和朋友")
		batch, n := store.appendKorean([]Cue{b}, tt.at, tt.contiguous)
		if n != 1 || len(batch) != 1 {
			t.Fatal(batch, n)
		}
		if !tt.join {
			if all := store.Cues(); len(all) != 2 || all[0].Translated != "和朋友" {
				t.Fatal(all)
			}
			continue
		}
		if store.SetTranslation(a.Start, a.Text, "late") {
			t.Fatal("obsolete translation accepted")
		}
		c := batch[0]
		if c.Text != "친구랑 영화를 봤어요." || c.Start != a.Start || c.End != b.End || c.Translated != "" {
			t.Fatal(c)
		}
		if !store.SetTranslation(c.Start, c.Text, "和朋友看了电影。") {
			t.Fatal("missing joined cue")
		}
		if active, ok := store.Active(3 * time.Second); !ok || active.Translated != "和朋友看了电影。" {
			t.Fatal(active)
		}
	}
	store := NewCueStore()
	if batch, n := store.appendKorean([]Cue{a, b}, 0, false); len(batch) != 1 || n != 1 {
		t.Fatal(batch, n)
	}
}

func TestKoreanPredicateBoundaries(t *testing.T) {
	for _, tc := range []struct {
		a, b  string
		gapMS int
		join  bool
	}{
		{"나 너 받아줄 기운 오늘 없어", "그래", 120, true},
		{"그럴 힘도 없어", "그래요.", 120, true},
		{"기운이 없어서", "그래", 200, true},
		{"일찍 일어나서", "그래", 0, true},
		{"밤 8시 30분인가 일어났기", "때문에 잠도 솔직히 안 왔었어.", 10, true},
		{"좀 자는 게", "훨씬 나아.", 320, true},
		{"그럴 수", "없어요", 300, true},
		{"방송을 켤 거", "같아요.", 10, true},
		{"저녁 먹고", "싶어?", 260, true},
		{"절대 만지지", "마!", 20, true},
		{"그렇게 생각하지", "않아요", 10, true},
		{"방송 꺼도", "돼?", 20, true},
		{"네 오빠 119", "그리고 하나만 주면 안 돼?", 10, true},
		{"점심을 먹고,", "같이 갈래?", 120, true},
		{"나는", "몰라", 20, true},
		{"기운 오늘 없어", "그래", 160, false},
		{"기운 오늘 없어.", "그래", 0, false},
		{"기운 오늘 없어", "그래?", 0, false},
		{"친구랑", "그래", 0, false},
		{"오늘은", "맞아요", 20, false},
		{"그런데", "고마워요!", 20, false},
		{"오늘 방송은", "그나저나 밥 먹었어?", 20, false},
		{"오늘 방송은", "정말 감사해요!", 20, false},
		{"나는", "아니요", 20, false},
		{"몰랐지", "마이크 좀 봐", 20, false},
		{"다 끝났지?", "맞아", 20, false},
		{"그럴 수", "없어", 400, false},
		{"그럴 수", "없어", -1, false},
		{"그럴 수", "없어\n이제", 0, false},
		{"다 했기", "때문에 I know", 0, false},
	} {
		if got := koreanJoinText(tc.a, tc.b, time.Duration(tc.gapMS)*time.Millisecond); got != tc.join {
			t.Errorf("join(%q, %q, %dms) = %v", tc.a, tc.b, tc.gapMS, got)
		}
	}
}

func TestKoreanBoundaryAcrossWindows(t *testing.T) {
	// Live audio sample. Keep both ASR strings untouched for source display.
	// A translator reply for the earlier isolated cue must not replace the join.
	a := Cue{Start: 46192 * time.Millisecond, End: 47870 * time.Millisecond, Text: "나 너 받아줄 기운 오늘 없어"}
	b := Cue{Start: 47990 * time.Millisecond, End: 48250 * time.Millisecond, Text: "그래"}
	for _, tc := range []struct {
		at               time.Duration
		continuous, join bool
	}{
		{44 * time.Second, true, true},
		{44 * time.Second, false, false}, // speaker change
		{46 * time.Second, true, false},  // too little time to retranslate
		{47 * time.Second, true, false},  // already on screen
	} {
		store := NewCueStore()
		store.appendKorean([]Cue{a}, tc.at, false)
		batch, n := store.appendKorean([]Cue{b}, tc.at, tc.continuous)
		if n != 1 || len(batch) != 1 {
			t.Fatal(batch, n)
		}
		if !tc.join {
			if batch[0] != b || len(store.Cues()) != 2 {
				t.Fatal("changed a protected cue", store.Cues())
			}
			continue
		}
		want := Cue{Start: a.Start, End: b.End, Text: a.Text + " " + b.Text}
		if batch[0] != want || store.SetTranslation(a.Start, a.Text, "旧译文") ||
			!store.SetTranslation(want.Start, want.Text, "是因为我今天没力气应付你了。") {
			t.Fatal("wrong translation key", batch)
		}
		if c, ok := store.Active(b.Start); !ok || c.Translated != "是因为我今天没力气应付你了。" {
			t.Fatal("displayed isolated answer", c)
		}
	}
}

func TestKoreanSameWindowReply(t *testing.T) {
	r := transcription{Language: "ko", Segments: []transcriptionSegment{
		{Start: 0, End: 1, Text: "오늘은"},
		{Start: 1.01, End: 1.3, Text: "네."},
	}}
	if got := r.cleanKoreanSpeech(); len(got.Segments) != 2 {
		t.Fatal("reply merged before context processing", got)
	}
}

func TestKoreanJoinDoesNotAdvanceNextClause(t *testing.T) {
	const first = "오늘 방송은"
	const second = "여기까지입니다"
	r := transcription{Language: "ko", Segments: []transcriptionSegment{
		{Start: 0, End: 1.7, Text: first},
		{Start: 1.76, End: 2.9, Text: second},
	}}
	if got := r.cleanKoreanSpeech(); len(got.Segments) != 2 {
		t.Fatal("joined a long lead-in before cue scheduling", got)
	}
	a := Cue{Start: time.Second, End: 2700 * time.Millisecond, Text: first}
	b := Cue{Start: 2760 * time.Millisecond, End: 3900 * time.Millisecond, Text: second}
	for _, split := range []bool{false, true} {
		store := NewCueStore()
		if split {
			store.appendKorean([]Cue{a}, 0, false)
			store.appendKorean([]Cue{b}, 0, true)
		} else {
			store.appendKorean([]Cue{a, b}, 0, false)
		}
		if cue, ok := store.Active(a.Start); !ok || cue != a {
			t.Fatalf("future clause exposed early: split=%v cue=%+v", split, cue)
		}
		if cue, ok := store.Active(b.Start); !ok || cue != b {
			t.Fatalf("second clause lost its own time: split=%v cue=%+v", split, cue)
		}
	}
}
