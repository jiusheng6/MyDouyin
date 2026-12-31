// Package hant writes Simplified Chinese in Traditional characters, as
// Taiwan writes them. Wording stays: 视频 is 視頻, not 影片.
//
// chars.txt and phrases.txt come from OpenCC (Apache License 2.0, see
// NOTICE), by gen.go.
package hant

import (
	"cmp"
	_ "embed"
	"strings"
	"sync"
	"unicode/utf8"
)

//go:embed chars.txt
var charsTxt string // pairs of characters: 万萬与與…

//go:embed phrases.txt
var phrasesTxt string // a line each, the phrase and as much again: 头发頭髮

type tables struct {
	chars   map[rune]rune
	phrases map[string]string
	longest map[rune]int // by a phrase's first character, in bytes
	back    map[rune]rune
}

var load = sync.OnceValue(func() *tables {
	t := &tables{map[rune]rune{}, map[string]string{}, map[rune]int{}, map[rune]rune{}}
	var from rune
	for i, r := range charsTxt {
		if i%6 == 0 {
			from = r
		} else {
			t.chars[from], t.back[r] = r, from
		}
	}
	for line := range strings.Lines(phrasesTxt) {
		n := len(line) / 2 // the line's end is the odd byte
		first, _ := utf8.DecodeRuneInString(line)
		t.phrases[line[:n]] = line[n : 2*n]
		t.longest[first] = max(t.longest[first], n)
		to := []rune(line[n : 2*n])
		for i, from := range []rune(line[:n]) {
			if from != to[i] {
				t.back[to[i]] = from
			}
		}
	}
	return t
})

// Simplify is s in Simplified characters, one by one, to look for what was
// typed in Traditional ones.
func Simplify(s string) string {
	back := load().back
	return strings.Map(func(r rune) rune { return cmp.Or(back[r], r) }, s)
}

// Convert is s in Traditional characters: the longest phrase at each place,
// else its character. What is no Simplified Chinese stays, and so does the
// length in bytes.
func Convert(s string) string {
	t := load()
	var b []byte // nil until something changes
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r < 0x3400 {
			i += size
			continue
		}
		to := ""
		for n := min(t.longest[r], (len(s)-i)/3*3); n > 3; n -= 3 {
			if p, ok := t.phrases[s[i:i+n]]; ok {
				to = p
				break
			}
		}
		if to == "" {
			c, ok := t.chars[r]
			if !ok {
				i += size
				continue
			}
			to = string(c)
		}
		if b == nil {
			b = []byte(s)
		}
		i += copy(b[i:], to)
	}
	if b == nil {
		return s
	}
	return string(b)
}
