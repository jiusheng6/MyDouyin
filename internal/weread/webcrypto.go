// Copyright 2026 MyDouyin Authors
// SPDX-License-Identifier: Apache-2.0

package weread

import (
	"golang.org/x/net/html"

	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// This file ports the web reader's content-crypto pipeline, recovered from the
// weread web app bundles (module 0x9c param encoding, module 0x65a fragment
// decryption, chunk 9 request signing):
//
//	request:  b=e(bookId) c=e(chapterUid) r=random^2 st/ct/ps/pc/sc + s=rollhash(sortedqs)
//	response: 32-hex MD5 prefix + shuffled-base64 payload
//	          chk() strips the prefix (verified against md5(payload))
//	          dT()  = drop first char → position-unshuffle → base64 decode
//
//	epub chapters: e_0+e_1+e_3 → html,  e_2 (st=1) → css styles
//	txt  chapters: t_0+t_1     → plain text

// encodeE ports module 0x9c 'e': md5-framed hex encoding of a numeric or
// string identifier. Numeric input is chunked into 9-digit groups encoded as
// hex; other input is charCode-hex encoded.
func encodeE(input string) string {
	sum := md5hex(input)
	out := sum[:3]
	var kind byte
	var parts []string
	if isAllDigits(input) {
		kind = '3'
		for i := 0; i < len(input); i += 9 {
			end := i + 9
			if end > len(input) {
				end = len(input)
			}
			n, err := strconv.ParseInt(input[i:end], 10, 64)
			if err != nil {
				n = 0
			}
			parts = append(parts, strconv.FormatInt(n, 16))
		}
	} else {
		kind = '4'
		var b strings.Builder
		for i := 0; i < len(input); i++ {
			b.WriteString(strconv.FormatInt(int64(input[i]), 16))
		}
		parts = []string{b.String()}
	}
	out += string(kind) + "2" + sum[len(sum)-2:]
	for i, p := range parts {
		lh := strconv.FormatInt(int64(len(p)), 16)
		if len(lh) == 1 {
			lh = "0" + lh
		}
		out += lh + p
		if i < len(parts)-1 {
			out += "g"
		}
	}
	if len(out) < 0x14 {
		out += sum[:0x14-len(out)]
	}
	out += md5hex(out)[:3]
	return out
}

// decodeD ports module 0x9c 'd': inverse of encodeE (verification/testing).
func decodeD(s string) string {
	if len(s) <= 3 {
		return ""
	}
	kind := s[3]
	start := 5 + int(s[4]-'0')
	end := len(s) - 3
	pos := start
	var out strings.Builder
	for pos < end && (pos == start || s[pos] == 'g') {
		if pos != start {
			pos++
		}
		if pos+2 > end {
			return ""
		}
		ln, err := strconv.ParseInt(s[pos:pos+2], 16, 32)
		if err != nil {
			return ""
		}
		if pos+2+int(ln) > end {
			return ""
		}
		data := s[pos+2 : pos+2+int(ln)]
		if kind == '3' {
			n, err := strconv.ParseInt(data, 16, 64)
			if err != nil {
				return ""
			}
			out.WriteString(strconv.FormatInt(n, 10))
		} else {
			for i := 0; i+1 < len(data); i += 2 {
				v, err := strconv.ParseInt(data[i:i+2], 16, 32)
				if err != nil {
					return ""
				}
				out.WriteByte(byte(v))
			}
		}
		pos += 2 + int(ln)
	}
	return out.String()
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func md5hex(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

// chapterSign ports chunk-9 _0x3ad8b0: rolling hash over the sorted
// querystring, output as lowercase hex of the combined sums.
func chapterSign(qs string) string {
	h1, h2 := 0x15051505, 0x15051505
	n := len(qs)
	for i := n - 1; i > 0; i -= 2 {
		h1 = 0x7fffffff & (h1 ^ (int(qs[i]) << ((n - i) % 30)))
		h2 = 0x7fffffff & (h2 ^ (int(qs[i-1]) << (i % 30)))
	}
	return strconv.FormatInt(int64(h1+h2), 16)
}

// sortedQS ports chunk-9 _0x519f4d: key-sorted k=encodeURIComponent(v)& chain.
func sortedQS(params map[string]string) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for i, k := range keys {
		if i > 0 {
			b.WriteByte('&')
		}
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(url.QueryEscape(params[k]))
	}
	return b.String()
}

// csDecode ports module 0x65a cs: base-21 pair decoding (endpoint names).
func csDecode(s string) string {
	var b strings.Builder
	for i := 0; i+1 < len(s); i += 2 {
		v, err := strconv.ParseUint(s[i:i+2], 21, 8)
		if err != nil {
			continue
		}
		b.WriteByte(byte(v))
	}
	return b.String()
}

// chkStrip ports module 0x65a chk: verifies the leading 32-char uppercase MD5
// of the remainder and returns the remainder, or "" on mismatch.
func chkStrip(d string) string {
	if len(d) <= 32 {
		return d
	}
	head, rest := d[:32], d[32:]
	if strings.EqualFold(head, md5hex(rest)) {
		return rest
	}
	return ""
}

// dtPositions ports the position vector derivation inside module 0x65a's dT.
// Note the original uses Math.min(4, ceil(len/10)) — empirically verified
// byte-exact against the live reader output.
func dtPositions(s string) []int {
	n := len(s)
	if n < 4 {
		return nil
	}
	if n < 11 {
		return []int{0, 2}
	}
	cnt := int(math.Min(4, math.Ceil(float64(n)/10)))
	var digits strings.Builder
	for i := n - 1; i > n-1-cnt; i-- {
		// parseInt(charCode.toString(2), 4): binary digits reinterpreted base-4
		bin := strconv.FormatInt(int64(s[i]), 2)
		v, err := strconv.ParseInt(bin, 4, 32)
		if err != nil {
			v = 0
		}
		digits.WriteString(strconv.FormatInt(v, 10))
	}
	limit := n - cnt - 2
	if limit <= 0 {
		return nil
	}
	w := len(strconv.Itoa(limit))
	ds := digits.String()
	out := make([]int, 0, 10)
	for off := 0; len(out) < 10 && off+w < len(ds); off += w {
		v, err := strconv.Atoi(ds[off : off+w])
		if err != nil {
			v = 0
		}
		out = append(out, v%limit)
		end := off + 1 + w
		if end > len(ds) {
			end = len(ds)
		}
		if off+1 < len(ds) {
			v2, err := strconv.Atoi(ds[off+1 : end])
			if err != nil {
				v2 = 0
			}
			out = append(out, v2%limit)
		}
	}
	return out
}

// decryptDT ports module 0x65a dT/dH/dS (all identical): drop first byte,
// reverse the position-pair swaps, base64 decode.
func decryptDT(input string) (string, error) {
	if input == "" {
		return "", nil
	}
	s := input[1:]
	pos := dtPositions(s)
	arr := []byte(s)
	for i := len(pos) - 1; i >= 1; i -= 2 {
		for j := 1; j >= 0; j-- {
			a, b := pos[i]+j, pos[i-1]+j
			if a < len(arr) && b < len(arr) {
				arr[a], arr[b] = arr[b], arr[a]
			}
		}
	}
	raw, err := base64.StdEncoding.DecodeString(string(arr))
	if err != nil {
		// tolerate missing padding the way atob does
		if r2, err2 := base64.RawStdEncoding.DecodeString(strings.TrimRight(string(arr), "=")); err2 == nil {
			raw = r2
		} else {
			return "", fmt.Errorf("weread: dT base64: %w", err)
		}
	}
	return string(raw), nil
}

// chapterContentParams builds the signed POST body for /web/book/chapter/{e,t}_N.
func chapterContentParams(bookID string, chapterUID int, st, ct int64, r int) map[string]string {
	p := map[string]string{
		"b":  encodeE(bookID),
		"c":  encodeE(strconv.Itoa(chapterUID)),
		"r":  strconv.Itoa(r),
		"st": strconv.FormatInt(st, 10),
		"ct": strconv.FormatInt(ct, 10),
		"ps": encodeE(strconv.FormatInt(ct, 10)),
		"pc": encodeE(strconv.FormatInt(ct, 10)),
		"sc": "0",
	}
	p["s"] = chapterSign(sortedQS(p))
	return p
}

// xhtmlParagraphs flattens decrypted epub XHTML into plain text paragraphs.
// Block-level elements become paragraph boundaries; inline tags are dropped.
func xhtmlParagraphs(xhtml string) []string {
	doc, err := html.Parse(strings.NewReader(xhtml))
	if err != nil {
		return splitLines(xhtml)
	}
	var paras []string
	flush := func(text string) {
		if t := strings.TrimSpace(text); t != "" {
			paras = append(paras, t)
		}
	}
	var collect func(n *html.Node, b *strings.Builder)
	collect = func(n *html.Node, b *strings.Builder) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			collect(c, b)
		}
	}
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode && isBlockTag(c.Data) {
				var b strings.Builder
				collect(c, &b)
				flush(b.String())
				continue
			}
			walk(c)
		}
	}
	walk(doc)
	return paras
}

func isBlockTag(tag string) bool {
	switch tag {
	case "p", "div", "h1", "h2", "h3", "h4", "h5", "h6", "li", "blockquote",
		"section", "article", "pre", "td", "th", "caption", "dt", "dd":
		return true
	}
	return false
}

func splitLines(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if t := strings.TrimSpace(line); t != "" {
			out = append(out, t)
		}
	}
	return out
}
