package core

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"

	"douyin/internal/bili"
)

type fakeBiliPhoneDynamic1134 struct {
	bili.CollectionService
	mu         sync.Mutex
	dynQueries []bili.DynamicQuery
	opusRefs   []bili.PostRef
}

func (f *fakeBiliPhoneDynamic1134) LoggedIn() bool { return true }
func (f *fakeBiliPhoneDynamic1134) CurrentAccount() bili.Account {
	return bili.Account{MID: 77, Name: "手机测试号"}
}
func (f *fakeBiliPhoneDynamic1134) MediaClient() *http.Client { return nil }
func (f *fakeBiliPhoneDynamic1134) DanmakuSegment(context.Context, int64, int) ([]bili.Danmaku, error) {
	return nil, nil
}
func (f *fakeBiliPhoneDynamic1134) SpaceProfile(_ context.Context, mid int64) (bili.SpaceProfile, error) {
	return bili.SpaceProfile{MID: mid, Name: "影视飓风", Avatar: "https://i0.hdslb.com/up.jpg", Fans: 1200000, ArchiveCount: 50}, nil
}
func (f *fakeBiliPhoneDynamic1134) SpaceVideos(_ context.Context, _ int64, _ int, _, _ string) ([]bili.Video, bool, bool, error) {
	return []bili.Video{{AID: 1, BVID: "BV1video00001", Title: "普通投稿视频", Owner: bili.Author{MID: 99, Name: "影视飓风"}}}, false, false, nil
}
func (f *fakeBiliPhoneDynamic1134) DynamicVideos(_ context.Context, q bili.DynamicQuery) (bili.DynamicPage, error) {
	f.mu.Lock()
	f.dynQueries = append(f.dynQueries, q)
	f.mu.Unlock()
	return bili.DynamicPage{
		Items: []bili.Video{
			{
				Title:   "无封面图字段但有图片列表的图文动态",
				Desc:    "这是一条图文动态正文",
				PubText: "5分钟前",
				TName:   "图文",
				Link:    "https://t.bilibili.com/555",
				Owner:   bili.Author{MID: 99, Name: "影视飓风", Avatar: "https://i0.hdslb.com/up.jpg"},
				Dynamic: &bili.DynamicPost{
					ID:          "555",
					Kind:        "draw",
					CommentType: 11,
					CommentOID:  555001,
					BodyRef:     bili.PostRef{OpusID: "555"},
					Title:       "图文标题",
					Text:        "这是一条图文动态正文",
					Pictures:    []string{"https://i0.hdslb.com/pic1.jpg", "https://i0.hdslb.com/pic2.jpg"},
				},
			},
			{
				Title:   "纯文字动态",
				Desc:    "纯文字内容",
				PubText: "10分钟前",
				TName:   "动态",
				Link:    "https://t.bilibili.com/556",
				Owner:   bili.Author{MID: 99, Name: "影视飓风"},
				Dynamic: &bili.DynamicPost{
					ID:          "556",
					Kind:        "word",
					CommentType: 17,
					CommentOID:  556,
					Text:        "纯文字内容",
				},
			},
		},
		NextOffset: "space_off_2",
		HasMore:    true,
	}, nil
}
func (f *fakeBiliPhoneDynamic1134) PostBody(_ context.Context, ref bili.PostRef) (bili.PostBody, error) {
	f.mu.Lock()
	f.opusRefs = append(f.opusRefs, ref)
	f.mu.Unlock()
	return bili.PostBody{
		Title:  "图文标题",
		Images: []string{"https://i0.hdslb.com/pic1.jpg"},
		Blocks: []bili.PostBlock{
			{Kind: "paragraph", Runs: []bili.PostRun{{Text: "完整正文"}}},
			{Kind: "image", ImageIndex: 0, Ratio: 1.5},
		},
	}, nil
}

func TestBiliAuthorSpaceDynamicTabAndOpusDetail1134(t *testing.T) {
	fake := &fakeBiliPhoneDynamic1134{}
	swap(t, &newBiliService, func(bili.Config) tvBiliService { return fake })
	c := startCore(t, Config{})

	// 1. Author feed default returns videos AND advertises 投稿视频 / 动态 filter.
	var vidPage FeedPage
	if code := call(t, c, "GET", "/api/v1/modes/bili/feed?channel=author:99", nil, &vidPage); code != http.StatusOK {
		t.Fatalf("author videos HTTP %d", code)
	}
	if len(vidPage.Items) != 1 || vidPage.Items[0].ID != "BV1video00001" {
		t.Fatalf("author videos items = %+v", vidPage.Items)
	}
	if len(vidPage.Filters) != 1 || vidPage.Filters[0].Key != "tab" || len(vidPage.Filters[0].Options) != 2 {
		t.Fatalf("author filters = %+v", vidPage.Filters)
	}

	// 2. Author feed with tab=dynamic fetches UP's space dynamics (draw + word) with cover fallback & dyn: ID.
	var dynPage FeedPage
	if code := call(t, c, "GET", "/api/v1/modes/bili/feed?channel=author:99&filter="+url.QueryEscape("tab=dynamic"), nil, &dynPage); code != http.StatusOK {
		t.Fatalf("author dynamic HTTP %d", code)
	}
	if dynPage.Hero == nil || dynPage.Hero.Title != "影视飓风" {
		t.Fatalf("author dynamic hero = %+v", dynPage.Hero)
	}
	if len(dynPage.Items) != 2 || dynPage.Items[0].ID != "dyn:555" || dynPage.Items[1].ID != "dyn:556" {
		t.Fatalf("author dynamic items = %+v", dynPage.Items)
	}
	if !strings.Contains(dynPage.Items[0].Cover, "/api/v1/image?") || !strings.Contains(dynPage.Items[0].Cover, "pic1.jpg") {
		t.Fatalf("expected draw cover fallback from pictures[0], got %q", dynPage.Items[0].Cover)
	}
	if dynPage.Items[0].Extra["kind"] != "dynamic" || dynPage.Items[0].Extra["opusId"] != "555" {
		t.Fatalf("draw card extra = %+v", dynPage.Items[0].Extra)
	}
	if !dynPage.HasMore || dynPage.NextCursor != "space_off_2" {
		t.Fatalf("author dynamic pagination = %q / %v", dynPage.NextCursor, dynPage.HasMore)
	}

	// 3. Detail accepts opus:<id> as well as dyn:<id>.
	var det Detail
	if code := call(t, c, "GET", "/api/v1/modes/bili/detail?id=opus:555", nil, &det); code != http.StatusOK {
		t.Fatalf("GET detail opus:555 HTTP %d", code)
	}
	if det.PostBody == nil || det.PostBody.Title != "图文标题" || len(det.PostBody.Blocks) != 2 {
		t.Fatalf("opus detail postBody = %+v", det.PostBody)
	}

	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.dynQueries) != 1 || !fake.dynQueries[0].Space || fake.dynQueries[0].MID != 99 || !fake.dynQueries[0].All || !fake.dynQueries[0].IncludeText {
		t.Fatalf("recorded space dynamic query = %+v", fake.dynQueries)
	}
	if len(fake.opusRefs) != 1 || fake.opusRefs[0].OpusID != "555" {
		t.Fatalf("recorded opus refs = %+v", fake.opusRefs)
	}
}
