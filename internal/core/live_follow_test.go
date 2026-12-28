package core

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"douyin/internal/netproxy"
)

// #1111: the phone follows a room from a pasted link, as the desktop does.
func TestLiveFollowByLink(t *testing.T) {
	swap(t, &newLiveHTTPClient, func(*netproxy.Resolver) *http.Client {
		return &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			if u := req.URL.String(); strings.HasPrefix(u, "https://mp.huya.com/cache.php?") && strings.Contains(u, "id=660000") {
				return huyaMobileRoomJSON("ON", "TheShy", "上单教学", "英雄联盟", "https://huyaimg.msstatic.com/theshy.jpg"), nil
			}
			return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader(""))}, nil
		})}
	})
	c := startCore(t, Config{})

	var got LiveFollowResult
	if code := call(t, c, "POST", "/api/v1/live/follows", LiveFollowRequest{Input: "https://www.huya.com/660000"}, &got); code != http.StatusOK {
		t.Fatalf("follow by link: HTTP %d", code)
	}
	if !got.Added || got.Card.ID != "huya:660000" || got.Card.Author != "TheShy" || !got.Card.IsLive {
		t.Fatalf("follow by link = %+v", got)
	}
	if call(t, c, "POST", "/api/v1/live/follows", LiveFollowRequest{Input: "hy:660000"}, &got); got.Added {
		t.Fatal("following the same room again added it twice")
	}
	var bad map[string]Error
	if code := call(t, c, "POST", "/api/v1/live/follows", LiveFollowRequest{Input: "随便一句话"}, &bad); code != http.StatusBadRequest || bad["error"].Message == "" {
		t.Fatalf("an unknown link: HTTP %d %+v, want 400 with a reason", code, bad)
	}
}
