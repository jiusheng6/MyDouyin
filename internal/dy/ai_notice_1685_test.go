package dy

import (
	"encoding/binary"
	"encoding/json"
	"net/http"
	"slices"
	"testing"
)

// #1685: risk_infos holds the notice under the caption, as read 2026-12-27;
// only one about AI is taken.
func TestVideosAINotice(t *testing.T) {
	t.Parallel()
	const play = `"video":{"play_addr":{"url_list":["https://www.douyin.com/aweme/v1/play/?video_id=v"]}}`
	var r awemeList
	if err := json.Unmarshal([]byte(`{"status_code":0,"aweme_list":[
		{"aweme_id":"1","risk_infos":{"type":44,"warn":true,"content":"作者声明：内容由 AI 生成"},`+play+`},
		{"aweme_id":"2","risk_infos":{"type":47,"warn":true,"content":"疑似使用了 AI 生成技术，请谨慎甄别"},`+play+`},
		{"aweme_id":"3","risk_infos":{"type":45,"warn":true,"content":"作者声明：虚构演绎，仅供娱乐"},`+play+`},
		{"aweme_id":"4","risk_infos":{"type":0,"warn":false,"content":""},`+play+`},
		{"aweme_id":"5","risk_infos":null,`+play+`}]}`), &r); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, v := range videos(r.List) {
		got = append(got, v.AINotice)
	}
	if want := []string{"作者声明：内容由 AI 生成", "疑似使用了 AI 生成技术，请谨慎甄别", "", "", ""}; !slices.Equal(got, want) {
		t.Fatalf("%q, want %q", got, want)
	}
}

// The App's entries have it as field 37: vote, warn, risk_sink, type, content.
func TestAppRecommendCarriesAINotice(t *testing.T) {
	t.Parallel()
	num := func(field, v int) []byte {
		return binary.AppendUvarint(binary.AppendUvarint(nil, uint64(field)<<3), uint64(v))
	}
	risk := slices.Concat(num(1, 0), num(2, 1), num(3, 0), num(4, 44), appField(5, []byte("作者声明：内容由 AI 生成")))
	c := appClient(t, func(*http.Request, int) (int, []byte) {
		video := appField(7, appField(1, appField(2, []byte(appPlay+"v"))))
		return 200, appField(5, slices.Concat(appField(1, []byte("7")), video, appField(37, risk)))
	})
	vs, err := c.AppRecommend()()
	if err != nil || len(vs) != 1 || vs[0].AINotice != "作者声明：内容由 AI 生成" {
		t.Fatalf("page: %+v, %v", vs, err)
	}
}
