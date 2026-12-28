package live

import "testing"

func TestParseSOOPInputs(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		room string
	}{
		{"soop:khm11903", "khm11903"},
		{"afreeca:Leesh2148", "leesh2148"},
		{"https://play.sooplive.co.kr/khm11903", "khm11903"},
		{"https://ch.sooplive.co.kr/leesh2148/", "leesh2148"},
		{"https://www.sooplive.co.kr/townboy", "townboy"},
		{"https://play.afreecatv.com/khm11903", "khm11903"},
		{"https://bj.afreecatv.com/leesh2148", "leesh2148"},
	} {
		got := ParseInput(tc.raw, "")
		if !got.OK || got.Platform != PlatformSOOP || got.RoomID != tc.room || got.URL != CanonicalURL(PlatformSOOP, tc.room) {
			t.Errorf("ParseInput(%q) = %+v", tc.raw, got)
		}
		if !IsDirectLinkOrCommand(tc.raw) {
			t.Errorf("%q was not recognized as direct input", tc.raw)
		}
	}
	if !IsLivePlatform(PlatformSOOP) || !Overseas(PlatformSOOP) {
		t.Fatal("SOOP platform flags are incomplete")
	}
	for _, host := range []string{"liveimg.sooplive.com", "res.sooplive.com", "profile.img.sooplive.com"} {
		if !OverseasImageHost(host) {
			t.Errorf("image host %q was not recognized", host)
		}
	}
}
