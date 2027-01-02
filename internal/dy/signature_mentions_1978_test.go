package dy

import (
	"encoding/json"
	"testing"
)

// #1978: a profile's signature_extra names the @某人 of its signature, by
// UTF-16 offsets as a caption's text_extra does, a nickname's brackets and all.
func TestProfileSignatureMentions1978(t *testing.T) {
	t.Parallel()
	var p profile
	if err := json.Unmarshal([]byte(`{
		"sec_uid":"s0","nickname":"甲",
		"signature":"🍊你好\n恩师@小臭鱼香rose（恩师SHUE） 恋人@不可思议达尔文",
		"signature_extra":[
			{"start":7,"end":24,"type":0,"sec_uid":"s1","user_id":"1","hashtag_id":"","hashtag_name":"","is_commerce":false},
			{"start":27,"end":35,"type":0,"sec_uid":"s2","user_id":"2"},
			{"start":27,"end":35,"type":0,"sec_uid":"","user_id":"3"}
		]
	}`), &p); err != nil {
		t.Fatal(err)
	}
	u := p.user()
	want := []struct{ text, id string }{{"@小臭鱼香rose（恩师SHUE）", "s1"}, {"@不可思议达尔文", "s2"}}
	if len(u.SignatureMentions) != len(want) {
		t.Fatalf("mentions = %+v", u.SignatureMentions)
	}
	for i, w := range want {
		m := u.SignatureMentions[i]
		if got := u.Signature[m.Start:m.End]; got != w.text || m.SecUID != w.id {
			t.Errorf("mention %d = %q %s, want %q %s", i, got, m.SecUID, w.text, w.id)
		}
	}
	if err := json.Unmarshal([]byte(`{"sec_uid":"s0","signature":"@甲","signature_extra":null}`), &p); err != nil || len(p.user().SignatureMentions) != 0 {
		t.Errorf("null signature_extra: %v, %+v", err, p.user().SignatureMentions)
	}
}
