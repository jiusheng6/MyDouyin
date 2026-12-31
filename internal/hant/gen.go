//go:build ignore

// gen writes chars.txt and phrases.txt from OpenCC's dictionaries:
//
//	go run gen.go DIR
//
// DIR has STCharacters.txt, STPhrases.txt and TWVariants.txt of
// https://github.com/BYVoid/OpenCC/tree/ver.1.1.9/data/dictionary.
//
// Of the 49,000 phrases only those are kept that the characters and the
// shorter phrases get wrong, as 头发, and those that keep one of them from
// starting inside: 恢复 in 恢复视频, or 复视 would be 複視.
package main

import (
	"cmp"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

// ours comes before OpenCC's: 讚 and 台 as most write them, and phrases that
// run into the next word in what the window shows.
var ours = [][2]string{
	{"赞", "讚"}, {"点赞", "點讚"}, {"台", "台"},
	{"干杯", "乾杯"}, {"只影响", "只影響"}, {"并包含", "並包含"}, {"画面点", "畫面點"},
	{"返回文", "返回文"}, {"网格里", "網格裡"},
	{"新发布", "新發佈"}, {"卡布局", "卡佈局"}, {"请求签名", "請求簽名"}, {"评论赞", "評論讚"},
}

func main() {
	read := func(name string) [][2]string {
		b, err := os.ReadFile(filepath.Join(os.Args[1], name))
		if err != nil {
			log.Fatal(err)
		}
		var out [][2]string
		for line := range strings.Lines(string(b)) {
			from, to, ok := strings.Cut(strings.TrimSpace(line), "\t")
			if ok {
				to, _, _ = strings.Cut(to, " ")
				out = append(out, [2]string{from, to})
			}
		}
		return out
	}
	taiwan := map[rune]string{}
	for _, v := range read("TWVariants.txt") {
		r, _ := utf8.DecodeRuneInString(v[0])
		taiwan[r] = v[1]
	}
	local := func(s string) string {
		var b strings.Builder
		for _, r := range s {
			if to, ok := taiwan[r]; ok {
				b.WriteString(to)
			} else {
				b.WriteRune(r)
			}
		}
		return strings.ReplaceAll(b.String(), "臺", "台")
	}

	table := map[string]string{}
	var chars, phrases strings.Builder
	mine := map[string]string{}
	for _, v := range ours {
		mine[v[0]] = v[1]
	}
	st := read("STCharacters.txt")
	for from, to := range taiwan {
		if !slices.ContainsFunc(st, func(v [2]string) bool { return v[0] == string(from) }) {
			st = append(st, [2]string{string(from), to})
		}
	}
	slices.SortFunc(st, func(a, b [2]string) int { return strings.Compare(a[0], b[0]) })
	for _, v := range st {
		// Three bytes each: the rare ones past U+FFFF are in few fonts.
		if to := cmp.Or(mine[v[0]], local(v[1])); to != v[0] && len(to) == 3 && len(v[0]) == 3 {
			table[v[0]] = to
			chars.WriteString(v[0] + to)
		}
	}
	convert := func(s string) string {
		var b strings.Builder
		for rs := []rune(s); len(rs) > 0; {
			n := len(rs)
			for ; n > 1 && table[string(rs[:n])] == ""; n-- {
			}
			if to := table[string(rs[:n])]; to != "" {
				b.WriteString(to)
			} else {
				b.WriteString(string(rs[:n]))
			}
			rs = rs[n:]
		}
		return b.String()
	}
	st = append(slices.DeleteFunc(read("STPhrases.txt"), func(v [2]string) bool { return mine[v[0]] != "" }), ours...)
	slices.SortStableFunc(st, func(a, b [2]string) int { return len(a[0]) - len(b[0]) })
	starts := map[string]map[string]bool{} // what kept phrases start with, and turn it into
	// A phrase kept can turn up another to keep, until none does.
	for kept := true; kept; {
		kept = false
		for _, guards := range []bool{false, true} {
			for _, v := range st {
				from, to := v[0], local(v[1])
				if len(from) == 3 || len(to) != len(from) || table[from] != "" {
					continue
				}
				keep := convert(from) != to
				for i := 3; guards && i < len(from); i += 3 {
					into := starts[from[i:]]
					keep = keep || len(into) > 1 || len(into) == 1 && !into[to[i:]]
				}
				if !keep {
					continue
				}
				kept = true
				table[from] = to
				phrases.WriteString(from + to + "\n")
				for i := 3; i < len(from); i += 3 {
					if starts[from[:i]] == nil {
						starts[from[:i]] = map[string]bool{}
					}
					starts[from[:i]][to[:i]] = true
				}
			}
		}
	}
	for name, s := range map[string]string{"chars.txt": chars.String(), "phrases.txt": phrases.String()} {
		if err := os.WriteFile(name, []byte(s), 0o644); err != nil {
			log.Fatal(err)
		}
	}
}
