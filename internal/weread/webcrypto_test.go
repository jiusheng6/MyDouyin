// Copyright 2026 MyDouyin Authors
// SPDX-License-Identifier: Apache-2.0

package weread

import (
	"os"
	"strings"
	"testing"
)

func TestEncodeEGoldenVectors(t *testing.T) {
	// Captured from live reader traffic: e(bookId) is the reader hash itself.
	cases := map[string]string{
		"25802407": "832322d07189b6a783291eb",
		"53":       "d8232f00235d82c8d161fb2",
		"54":       "a6832360236a684eceeee20",
	}
	for in, want := range cases {
		if got := encodeE(in); got != want {
			t.Errorf("encodeE(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDecodeDRoundTrips(t *testing.T) {
	for in := range map[string]string{"25802407": "", "53": "", "54": ""} {
		if got := decodeD(encodeE(in)); got != in {
			t.Errorf("decodeD(encodeE(%q)) = %q", in, got)
		}
	}
}

func TestChapterSignGolden(t *testing.T) {
	// Live capture: this exact querystring signed to a6287e40.
	p := map[string]string{
		"b": "832322d07189b6a783291eb", "c": "d8232f00235d82c8d161fb2",
		"r": "90345025", "st": "1", "ct": "1797435085",
		"ps": "9d2320107ab6ab14g01486c", "pc": "26732f707ab6ab14g01516c", "sc": "0",
	}
	if got := chapterSign(sortedQS(p)); got != "a6287e40" {
		t.Errorf("chapterSign = %q, want a6287e40", got)
	}
}

func TestCsDecodeEndpoints(t *testing.T) {
	cases := map[string]string{
		"255e4h4e254e565652254f4k4d575b4h59254h4b26": "/web/book/chapter/e_0",
		"255e4h4e254e565652254f4k4d575b4h59254h4b29": "/web/book/chapter/e_3",
		"255e4h4e254e565652254f4k4d575b4h59255b4b26": "/web/book/chapter/t_0",
	}
	for in, want := range cases {
		if got := csDecode(in); got != want {
			t.Errorf("csDecode(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDecryptDTGoldenCaptured(t *testing.T) {
	// Real traffic: concatenated chk-stripped e_0+e_1+e_3 of chapter 5 of
	// book 25802407, and the exact plaintext the live reader produced.
	input, err := os.ReadFile("testdata/chapter5_input.bin")
	if err != nil {
		t.Skip("golden capture missing:", err)
	}
	want, err := os.ReadFile("testdata/chapter5_html.txt")
	if err != nil {
		t.Skip("golden html missing:", err)
	}
	got, err := decryptDT(string(input))
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Fatalf("decryptDT mismatch:\n got  %.120q\nwant %.120q", got, string(want))
	}
	if !strings.HasPrefix(got, "<?xml") {
		t.Fatalf("output not xhtml: %.60q", got)
	}
}

func TestChkStripVerifiesMD5(t *testing.T) {
	body := "Pabc123"
	good := strings.ToUpper(md5hex(body)) + body
	if got := chkStrip(good); got != body {
		t.Errorf("chkStrip(valid) = %q", got)
	}
	if got := chkStrip("00000000000000000000000000000000" + body); got != "" {
		t.Errorf("chkStrip(invalid) = %q, want empty", got)
	}
}

func TestXhtmlParagraphsBlocks(t *testing.T) {
	in := `<html><body><h1>标题</h1><p class="content">第一段<em>强调</em>尾巴</p><p>第二段</p><div>分节<span>内联</span></div></body></html>`
	paras := xhtmlParagraphs(in)
	if len(paras) != 4 {
		t.Fatalf("paras = %v", paras)
	}
	if paras[0] != "标题" || paras[1] != "第一段强调尾巴" || paras[3] != "分节内联" {
		t.Fatalf("paras = %v", paras)
	}
}
