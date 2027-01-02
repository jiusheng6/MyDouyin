package app

import (
	"errors"
	"testing"
)

// #2016: 不感兴趣 is answered in the background, so another account's tab may
// show by then: the failure is told on the tab of the account that sent it.
func TestNotInterestedAnswersItsAccount2016(t *testing.T) {
	a, _ := newTabAccountsApp(t)
	first := a.browser.tabs[0]
	second := openSmallTab(t, a)
	p := stub("推荐", 2)
	p.list[0].v.ID, p.list[1].v.ID = "1", "2"
	a.feed, a.pages, a.signedIn = p, []*page{p}, true
	sent, reply := make(chan string, 1), make(chan error)
	a.markNotInterested = func(id string) error {
		sent <- id
		return <-reply
	}
	a.sendVideoFeedback(p.list[0], feedbackNotInterested)
	if id := <-sent; id != "1" || p.idx != 1 {
		t.Fatalf("sent %q, at video %d", id, p.idx)
	}
	a.activateBrowserTab(first.id)
	a.toast = ""
	reply <- errors.New("请求失败")
	waitTabs(t, a, "小号's answer kept for its tab", func() bool { return len(a.dyAside[second.login].landing) > 0 })
	if a.toast != "" {
		t.Fatalf("大号's tab says %q", a.toast)
	}
	a.activateBrowserTab(second.id)
	waitTabs(t, a, "the failure on 小号's tab", func() bool { return a.toast == "不感兴趣没成功：请求失败" })
	if len(a.videoFeedback) != 0 {
		t.Fatal("the video stays pending")
	}
}
