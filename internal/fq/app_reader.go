// Copyright 2026 MyDouyin Authors
// SPDX-License-Identifier: Apache-2.0

package fq

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"
)

// app_reader.go turns /reading/reader/full/v responses into ChapterContent.

type appChapterRaw struct {
	Title          string          `json:"title"`
	Content        string          `json:"content"`
	CryptStatus    int64           `json:"crypt_status"`
	KeyVersion     int64           `json:"key_version"`
	CompressStatus int64           `json:"compress_status"`
	FreeParaNums   flexInt         `json:"free_para_nums"`
	ParagraphsNum  flexInt         `json:"paragraphs_num"`
	NovelData      json.RawMessage `json:"novel_data"`
}

// appNovelData carries the book/chapter metadata the app embeds per chapter.
type appNovelData struct {
	BookID           flexString `json:"book_id"`
	ItemID           flexString `json:"item_id"`
	BookName         string     `json:"book_name"`
	Author           string     `json:"author"`
	Title            string     `json:"title"`
	Order            flexInt    `json:"order"`
	RealChapterOrder flexInt    `json:"real_chapter_order"`
	PreItemID        flexString `json:"pre_item_id"`
	NextItemID       flexString `json:"next_item_id"`
	NeedPay          flexInt    `json:"need_pay"`
	ChapterType      flexString `json:"chapter_type"`
	IsPaidStory      flexBool   `json:"is_paid_story"`
	SaleType         flexString `json:"sale_type"`
	ChapterWordCount flexInt    `json:"chapter_word_number"`
}

// chapterPicturesFormat marks chapters parsed with mixed-<p>, standalone-<img>,
// and web fallback picture extraction (#1104); older disk-cached entries refetch.
const chapterPicturesFormat = 2

var appBlockOrImgRe = regexp.MustCompile(`(?is)<p\b([^>]*)>(.*?)</p>|<img\b[^>]*>`)
var appParaIdxAttrRe = regexp.MustCompile(`(?i)\b(?:p_)?idx=["'](\d+)["']`)
var appTagRe = regexp.MustCompile(`<[^>]+>`)
var appImgRe = regexp.MustCompile(`(?i)<img\b[^>]*>`)
var appAttrRe = regexp.MustCompile(`([A-Za-z_:][-A-Za-z0-9_:.]*)\s*=\s*(?:"([^"]*)"|'([^']*)')`)

// appMarkupToText flattens the decrypted markup into paragraphs, mirroring
// openfanqie's markupToText: <p> blocks first, plain text split as fallback.
func appMarkupToText(markup string) []string {
	paras, _, _ := appMarkupToParagraphs(markup)
	return paras
}

func parsePixelAttr(raw string) float64 {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0
	}
	lower := strings.ToLower(s)
	if strings.HasSuffix(lower, "px") {
		s = strings.TrimSpace(s[:len(s)-2])
	}
	if s == "" || strings.ContainsAny(s, "%a-zA-Z") {
		return 0
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v <= 0 {
		return 0
	}
	return v
}

func normalizeChapterImageURL(raw string) string {
	u := strings.TrimSpace(raw)
	if u == "" {
		return ""
	}
	if strings.HasPrefix(u, "//") {
		u = "https:" + u
	}
	lower := strings.ToLower(u)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		return ""
	}
	return u
}

func chapterImageFromAttrs(attrs map[string]string) (ChapterImage, bool) {
	var u string
	for _, key := range []string{"src", "data-src", "data-original", "data-url"} {
		if cand := normalizeChapterImageURL(attrs[key]); cand != "" {
			u = cand
			break
		}
	}
	if u == "" {
		return ChapterImage{}, false
	}
	pic := ChapterImage{URL: u}
	if r, err := strconv.ParseFloat(strings.TrimSpace(attrs["data-ratio"]), 64); err == nil && r > 0 {
		pic.Ratio = r
		return pic, true
	}
	var wv, hv float64
	for _, key := range []string{"img-width", "width", "data-width", "data-w"} {
		if v := parsePixelAttr(attrs[key]); v > 0 {
			wv = v
			break
		}
	}
	for _, key := range []string{"img-height", "height", "data-height", "data-h"} {
		if v := parsePixelAttr(attrs[key]); v > 0 {
			hv = v
			break
		}
	}
	if wv > 0 && hv > 0 {
		pic.Ratio = hv / wv
	}
	return pic, true
}

func parseHTMLChapterImage(tag string) (ChapterImage, bool) {
	attrs := make(map[string]string)
	for _, m := range appAttrRe.FindAllStringSubmatch(tag, -1) {
		key := strings.ToLower(m[1])
		val := m[2]
		if val == "" && m[3] != "" {
			val = m[3]
		}
		if _, exists := attrs[key]; !exists {
			attrs[key] = html.UnescapeString(val)
		}
	}
	return chapterImageFromAttrs(attrs)
}

func appMarkupToParagraphs(markup string) ([]string, []int, map[int]ChapterImage) {
	var paragraphs []string
	var indices []int
	var images map[int]ChapterImage
	hasExplicitIdx := false
	seq := 0

	emitText := func(raw string, idx int) {
		text := strings.TrimSpace(html.UnescapeString(appTagRe.ReplaceAllString(raw, "")))
		if text == "" {
			return
		}
		paragraphs = append(paragraphs, text)
		indices = append(indices, idx)
	}
	emitPic := func(pic ChapterImage, idx int) {
		if images == nil {
			images = map[int]ChapterImage{}
		}
		images[len(paragraphs)] = pic
		paragraphs = append(paragraphs, "")
		indices = append(indices, idx)
	}

	for _, m := range appBlockOrImgRe.FindAllStringSubmatch(markup, -1) {
		idx := seq
		seq++
		// Standalone <img> outside <p> (e.g. inside <div> / <figure> or bare <img>).
		if strings.HasPrefix(strings.ToLower(m[0]), "<img") {
			if sub := appParaIdxAttrRe.FindStringSubmatch(m[0]); len(sub) == 2 {
				if n, err := strconv.Atoi(sub[1]); err == nil && n >= 0 {
					idx = n
					hasExplicitIdx = true
				}
			}
			if pic, ok := parseHTMLChapterImage(m[0]); ok {
				emitPic(pic, idx)
			}
			continue
		}
		if sub := appParaIdxAttrRe.FindStringSubmatch(m[1]); len(sub) == 2 {
			if n, err := strconv.Atoi(sub[1]); err == nil && n >= 0 {
				idx = n
				hasExplicitIdx = true
			}
		}
		body := m[2]
		imgLocs := appImgRe.FindAllStringIndex(body, -1)
		if len(imgLocs) == 0 {
			emitText(body, idx)
			continue
		}
		var textBuf strings.Builder
		pos := 0
		for _, loc := range imgLocs {
			textBuf.WriteString(body[pos:loc[0]])
			pos = loc[1]
			if pic, ok := parseHTMLChapterImage(body[loc[0]:loc[1]]); ok {
				emitText(textBuf.String(), idx)
				textBuf.Reset()
				emitPic(pic, idx)
			}
		}
		textBuf.WriteString(body[pos:])
		emitText(textBuf.String(), idx)
	}
	if len(paragraphs) == 0 {
		text := strings.TrimSpace(html.UnescapeString(appTagRe.ReplaceAllString(markup, "")))
		for _, line := range strings.Split(text, "\n") {
			line = strings.TrimSpace(line)
			if line != "" {
				paragraphs = append(paragraphs, line)
			}
		}
		return paragraphs, nil, nil
	}
	if !hasExplicitIdx {
		return paragraphs, nil, images
	}
	return paragraphs, indices, images
}

// fetchChapterRaw performs one reader/full round trip including key
// negotiation; it does not retry on throttling.
func (c *appClient) fetchChapterRaw(ctx context.Context, bookID, itemID string) (*appChapterRaw, string, error) {
	pairs := [][2]string{{"book_id", bookID}, {"item_id", itemID}}
	var raw appChapterRaw
	data, err := c.get(ctx, "/reading/reader/full/v", pairs)
	if err != nil {
		return nil, "", err
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, "", fmt.Errorf("fq: parse reader/full: %w", err)
	}
	// Key registration comes first, as in the real app: crypt_status=2 with an
	// "Invalid" placeholder otherwise, and the retry then refetches.
	if raw.CryptStatus == 2 {
		if _, err := c.ensureContentKey(ctx, raw.KeyVersion); err != nil {
			return nil, "", err
		}
		data, err = c.get(ctx, "/reading/reader/full/v", pairs)
		if err != nil {
			return nil, "", err
		}
		if err := json.Unmarshal(data, &raw); err != nil {
			return nil, "", fmt.Errorf("fq: parse reader/full: %w", err)
		}
	}
	if raw.Content == "" {
		return nil, "", errEmptyResponse
	}
	if raw.Content == "Invalid" {
		return nil, "", fmt.Errorf("fq: chapter content placeholder (crypt key negotiation failed)")
	}
	key, err := c.ensureContentKey(ctx, raw.KeyVersion)
	if err != nil {
		return nil, "", err
	}
	markup, err := decryptChapterContent(raw.Content, key, int(raw.CompressStatus))
	if err != nil {
		return nil, "", err
	}
	return &raw, string(markup), nil
}

// Chapter reads one chapter through the anonymous app channel, retrying once
// with a fresh device when the server throttles into empty responses or rejects
// a stale device/install registration.
func (c *appClient) Chapter(ctx context.Context, bookID, itemID string) (*ChapterContent, error) {
	raw, markup, err := c.fetchChapterRaw(ctx, bookID, itemID)
	if errors.Is(err, errEmptyResponse) || isAppDeviceRejected(err) {
		c.resetDevice()
		raw, markup, err = c.fetchChapterRaw(ctx, bookID, itemID)
	}
	if err != nil {
		return nil, err
	}

	var nd appNovelData
	if len(raw.NovelData) > 0 {
		_ = json.Unmarshal(raw.NovelData, &nd)
	}
	needPay := nd.NeedPay.Int()
	paras, paraIndices, images := appMarkupToParagraphs(markup)

	// 匿名设备读付费章节时服务端只发试读段：按 web 通道同一套锁分类走。
	paidStory := nd.IsPaidStory.Bool()
	paidPublication := strings.EqualFold(nd.SaleType.String(), "paid_publication") ||
		strings.EqualFold(nd.SaleType.String(), "publication")
	freeNums := raw.FreeParaNums.Int()
	totalNums := raw.ParagraphsNum.Int()
	locked := needPay != 0 || paidStory || paidPublication
	// 试读段之外的段落服务端根本不下发，无需裁剪；保留注释说明语义。
	_ = totalNums
	_ = freeNums
	_, lockReason := classifyChapterLock(locked, needPay, paidPublication, paidStory)

	return &ChapterContent{
		BookID:           firstNonEmpty(nd.BookID.String(), bookID),
		ItemID:           firstNonEmpty(nd.ItemID.String(), itemID),
		SourceID:         BuiltinSourceID,
		Title:            firstNonEmpty(strings.TrimSpace(raw.Title), strings.TrimSpace(nd.Title)),
		BookName:         nd.BookName,
		Author:           nd.Author,
		Order:            nd.Order.Int(),
		RealOrder:        nd.RealChapterOrder.Int(),
		PrevItemID:       strings.TrimSpace(nd.PreItemID.String()),
		NextItemID:       strings.TrimSpace(nd.NextItemID.String()),
		Paragraphs:       paras,
		ParagraphIndices: paraIndices,
		Images:           images,
		Format:           chapterPicturesFormat,
		Locked:           locked,
		NeedPay:          needPay,
		PaidPublication:  paidPublication,
		PaidStory:        paidStory,
		LockReason:       lockReason,
		SourceName:       SourceApp,
		FetchedAt:        c.now().UTC(),
	}, nil
}
