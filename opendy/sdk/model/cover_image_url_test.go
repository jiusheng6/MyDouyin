package model

import (
	"encoding/json"
	"testing"
)

func TestRawVideoPrefersJPEGOverVVCURL(t *testing.T) {
	j := `{"duration":10000,"cover":{"url_list":["https://cdn/x?vvic=1","https://cdn/y?vvic=2","https://cdn/z?se=false"]},"origin_cover":{"url_list":["https://cdn/h1","https://cdn/h2","https://cdn/j?se=false"]}}`
	var rv rawVideo
	if err := json.Unmarshal([]byte(j), &rv); err != nil {
		t.Fatal(err)
	}
	v := rv.toModel()
	if v == nil || v.CoverURL != "https://cdn/z?se=false" || v.OriginCoverURL != "https://cdn/j?se=false" {
		t.Fatalf("CoverURL/OriginCoverURL did not pick JPEG se=false URLs: %+v", v)
	}
	if bestImageURL([]string{"a", "b", "c.jpeg"}) != "c.jpeg" {
		t.Fatal("bestImageURL should fall back to .jpeg suffix")
	}
}
