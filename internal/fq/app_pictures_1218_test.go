package fq

import (
	"slices"
	"testing"
)

// A publication's pictures stand in empty paragraphs of their own, where the
// reader draws them, rather than being dropped with the tags (#1218).
func TestAppMarkupKeepsPictures1218(t *testing.T) {
	const pic = "http://p9-novel-sign.byteimg.com/novel-pic/69df~tplv-snk2bdmkp8-31.image?lk3s=8d963091&amp;x-expires=1829318869"
	markup := `<html><body><h1 idx="10000">一、水浒传</h1>` +
		`<p class="bodyPic" idx="20000"><img src="` + pic + `" img-width="1223" img-height="389" p_idx="20000"/></p>` +
		`<p class="bodyContent" idx="0"><blk>提起中国古典文学</blk></p></body></html>`
	paras, idxs, images := appMarkupToParagraphs(markup)
	if !slices.Equal(paras, []string{"", "提起中国古典文学"}) || !slices.Equal(idxs, []int{20000, 0}) {
		t.Fatalf("paragraphs %q at %v", paras, idxs)
	}
	im, ok := images[0]
	if !ok || len(images) != 1 || im.URL != "http://p9-novel-sign.byteimg.com/novel-pic/69df~tplv-snk2bdmkp8-31.image?lk3s=8d963091&x-expires=1829318869" ||
		im.Ratio < 0.318 || im.Ratio > 0.319 {
		t.Fatalf("images %+v", images)
	}
}
