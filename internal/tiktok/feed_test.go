package tiktok

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestFeedEmptyAndFallback(t *testing.T) {
	const empty = `{"status_code":0}`
	const item = `{"id":"11","video":{"downloadAddr":"https://v16.tiktokcdn.com/a.mp4"}}`
	const list = `{"status_code":0,"item_list":[` + item + `]}`
	for _, tc := range []struct {
		name, primary, explore, page string
		want                         int
		wantErr                      error
		errorText                    string
	}{
		{name: "no recommendations", primary: empty, explore: `{"statusCode":0,"itemList":[]}`, page: "[]"},
		{name: "snake case", primary: list, want: 1},
		{name: "explore", primary: empty, explore: list, want: 1},
		{name: "download address on page", primary: empty, explore: empty, page: "[" + item + "]", want: 1},
		{name: "verify stops immediately", primary: `{"statusCode":10000}`, wantErr: ErrVerify},
		{name: "login on explore", primary: empty, explore: `{"status_code":8}`, wantErr: ErrNeedLogin},
		{name: "missing API", primary: empty, explore: `{"status_code":0,"status_msg":"url doesn't match"}`, page: "[]", wantErr: ErrNoSuchAPI},
		{name: "unknown body", primary: `{"unexpected":"private-placeholder"}`, explore: empty, page: "[]", errorText: "数据格式异常"},
		{name: "malformed list", primary: empty, explore: `{"status_code":0,"item_list":"private-placeholder"}`, page: "[]", errorText: "unmarshal"},
		{name: "unplayable", primary: empty, explore: `{"statusCode":0,"itemList":[{"id":"11","desc":"private-placeholder"}]}`, page: "[]", errorText: "没有可播放"},
		{name: "page error", primary: empty, explore: empty, page: "error", wantErr: context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &Client{}
			c.SetWeb(&stubWeb{reply: func(js string) ([]byte, error) {
				var payload string
				switch {
				case strings.Contains(js, "/api/recommend/item_list/"):
					payload = tc.primary
				case strings.Contains(js, "/api/explore/item_list/"):
					payload = tc.explore
				default:
					if tc.page == "" || !strings.Contains(js, "node.video.downloadAddr") {
						t.Fatal("unexpected page query")
					}
					if tc.page == "error" {
						return nil, context.DeadlineExceeded
					}
					return []byte(tc.page), nil
				}
				if payload == "" {
					t.Fatal("unexpected API request")
				}
				return json.Marshal(map[string]any{"status": 200, "text": payload})
			}})
			vs, err := c.Feed()
			if tc.errorText != "" {
				if err == nil || !strings.Contains(err.Error(), tc.errorText) || strings.Contains(err.Error(), "private-placeholder") {
					t.Fatalf("got %v, want safe %q error", err, tc.errorText)
				}
			} else if !errors.Is(err, tc.wantErr) {
				t.Fatalf("got %v, want %v", err, tc.wantErr)
			}
			if len(vs) != tc.want || len(vs) > 0 && (vs[0].ID != "11" || vs[0].PlayURL != "https://v16.tiktokcdn.com/a.mp4") {
				t.Fatalf("unexpected videos: %+v", vs)
			}
		})
	}
}

func TestFeedPagePreviews(t *testing.T) {
	c := &Client{}
	c.SetWeb(&stubWeb{reply: func(js string) ([]byte, error) {
		if !strings.Contains(js, "const previews = true") || strings.Contains(js, "fetch(") {
			t.Fatal("previews should only read the loaded page")
		}
		return []byte(`[
			{"id":"123","author":{"uniqueId":"demo"},"video":{"cover":"https://p16.tiktokcdn.com/cover.jpg","playAddr":"https://v16.tiktokcdn.com/a.mp4"}},
			{"id":"123","desc":"duplicate"},
			{"id":"456","desc":"test","video":{"cover":"https://nottiktokcdn.com/cover.jpg"}},
			{"id":"live:789","desc":"invalid"},
			{"id":"900","video":{"cover":"http://127.0.0.1/example"}}
		]`), nil
	}})
	vs, err := c.PagePreviews(context.Background())
	if err != nil || len(vs) != 2 || vs[0].PlayURL != "" || vs[0].Cover != "https://p16.tiktokcdn.com/cover.jpg" || vs[0].Desc != "demo" || vs[1].Cover != "" {
		t.Fatalf("previews=%+v err=%v", vs, err)
	}
}
