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
