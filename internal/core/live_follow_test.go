package core

import (
	"encoding/binary"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"douyin/internal/live/huya"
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

// #1793: the 虎牙 tab lists the rooms on air the signed-in account follows,
// with nothing followed by hand.
func TestLiveHuyaTabListsAccountFollows1793(t *testing.T) {
	item := huya.TarsWriteStr(nil, 2, "TheShy")
	item = huya.TarsWriteInt(item, 5, 660000)
	item = huya.TarsWriteInt(item, 9, 1)
	rsp := huya.TarsWriteInt(huya.TarsWriteHead(nil, 9, 1), 0, 1)
	rsp = append(append(huya.TarsWriteHead(rsp, 10, 0), item...), 11)
	rsp = append(append(huya.TarsWriteHead(nil, 10, 0), rsp...), 11)
	args := huya.TarsWriteInt(huya.TarsWriteHead(nil, 8, 0), 0, 1)
	args = huya.TarsWriteBytes(huya.TarsWriteStr(args, 0, "tRsp"), 1, rsp)
	pkt := huya.TarsWriteBytes(nil, 7, args)
	frame := string(binary.BigEndian.AppendUint32(nil, uint32(4+len(pkt)))) + string(pkt)
	swap(t, &newLiveHTTPClient, func(*netproxy.Resolver) *http.Client {
		return &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			if req.URL.Host == "wup.huya.com" {
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(frame))}, nil
			}
			return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader(""))}, nil
		})}
	})
	c := startCore(t, Config{})
	if err := os.MkdirAll(c.env.profileDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(c.env.profileDir, "huya-cookies.json"),
		[]byte(`[{"name":"udb_uid","value":"9","domain":".huya.com"},{"name":"udb_biztoken","value":"ok","domain":".huya.com"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	var page FeedPage
	if code := call(t, c, "GET", "/api/v1/modes/live/feed?channel=huya", nil, &page); code != http.StatusOK {
		t.Fatalf("HTTP %d", code)
	}
	if len(page.Items) != 1 || page.Items[0].ID != "huya:660000" || page.Items[0].Author != "TheShy" || !page.Items[0].IsLive {
		t.Fatalf("虎牙 tab = %+v", page.Items)
	}
}
