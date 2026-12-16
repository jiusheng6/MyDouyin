package dy

import "testing"

func TestIMCardVariants(t *testing.T) {
	for _, tc := range []struct {
		body, id, title string
		album           bool
	}{
		{"{\"itemId\":7199000000000000011,\"content_title\":\"猫\"}", "7199000000000000011", "[视频] 猫", false},
		{"{\"card\":{\"aweme_info\":{\"aweme_id\":\"234\",\"aweme_type\":68,\"desc\":\"图集\"}}}", "234", "[图文] 图集", true},
		{"{\"data\":\"{\\\"item_id\\\":\\\"901\\\"}\",\"title\":\"视频分享\"}", "901", "[视频] 视频分享", false},
		{"{\"jump_url\":\"https://www.douyin.com/note/123?x=y\",\"title\":\"春天\"}", "123", "[图文] 春天", true},
		{"{\"schema\":\"snssdk1128://aweme/789\",\"comment_text\":\"赞\"}", "789", "[评论] 赞", false},
		{"{\"itemId\":\"1&x=2\",\"url\":\"https://www.douyin.com.example.org/video/22\",\"title\":\"链接\"}", "", "[分享] 链接", false},
		{"{\"url\":\"file:///x\",\"id\":\"123\"}", "", unknownIMCard, false},
	} {
		s, msg := imCard(8, []byte(tc.body), "")
		if s.ID != tc.id || msg != tc.title || s.Album != tc.album {
			t.Errorf("share=%+v text=%q for %s", s, msg, tc.body)
		}
	}
	s, _ := imCard(8, []byte("{\"itemId\":\"234\",\"cover_url\":\"https://p.douyinpic.com.invalid/foo\"}"), "")
	if s.Cover != "" {
		t.Fatal("accepted a foreign poster")
	}
}

func TestIMCardGroupNotice(t *testing.T) {
	info := pb(groupConv(83, "群", "", true, nil)).bytes(51, pb(nil).bytes(9, pb(nil).str(1, "is_mute").str(2, "1")))
	tip := pb(nil).uint(6, 70).str(8, "{\"actions\":{\"tips\":\"{{0}} 邀请你加入群聊\",\"template\":[{\"key\":0,\"name\":\"甲\"}]}}")
	ch, err := chat(pb(nil).bytes(1, info).bytes(2, tip), "me")
	if err != nil || !ch.Muted || len(ch.Msgs) != 1 || !ch.Msgs[0].Tip || ch.Msgs[0].Text != "甲 邀请你加入群聊" {
		t.Fatalf("group: %+v %v", ch, err)
	}
}
func TestPrepareDirectMessage(t *testing.T) {
	w := &fakeWeb{}
	c := &Client{web: w, configDir: t.TempDir()}
	c.login.Store(&login{cookie: "sessionid=test"})
	ch := Chat{ID: "conv", ShortID: 42}
	c.PrepareDirectMessage(ch)
	if len(w.loads) > 0 {
		t.Fatal("warmed a different account")
	}
	ch.ownerSession = imSession(c.cookies())
	c.PrepareDirectMessage(ch)
	if len(w.loads) != 1 || w.loads[0].url != LoginURL || len(w.scripts) != 0 {
		t.Fatal("warm-up should only prepare the signed-in page")
	}
}
