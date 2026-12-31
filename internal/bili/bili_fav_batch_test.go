package bili

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

func TestFavResourcesKeepsExpiredItemsAndPagination(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/x/frontend/finger/spi":
			_, _ = w.Write([]byte(`{"code":0,"data":{"b_3":"B3","b_4":"B4"}}`))
		case "/x/v3/fav/resource/list":
			pn := r.URL.Query().Get("pn")
			switch pn {
			case "1":
				// Full page of 20 expired items with has_more=true must still keep all 20 and report hasMore=true.
				var items []string
				for i := 1; i <= 20; i++ {
					items = append(items, fmt.Sprintf(`{"id":%d,"bvid":"","title":"已失效视频","attr":9}`, 1000+i))
				}
				_, _ = fmt.Fprintf(w, `{"code":0,"data":{"has_more":true,"medias":[%s]}}`, strings.Join(items, ","))
			case "2":
				_, _ = w.Write([]byte(`{"code":0,"data":{"has_more":false,"medias":[{"id":2001,"bvid":"BV1attr00001","title":"已失效视频","attr":1},{"id":2002,"bvid":"BV1good00001","title":"正常视频","attr":0,"duration":95,"upper":{"mid":88,"name":"UP甲"},"cnt_info":{"play":123,"danmaku":4,"collect":5}}]}}`))
			default:
				_, _ = w.Write([]byte(`{"code":0,"data":{"has_more":false,"medias":[]}}`))
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := New(Config{HTTPClient: srv.Client(), BaseURL: srv.URL})
	c.SetSession(Session{SESSDATA: "S1", BiliJCT: "CSRF1", Account: Account{MID: 77}})
	ctx := context.Background()

	p1, more1, err := c.FavResources(ctx, 501, 1)
	if err != nil {
		t.Fatalf("FavResources page 1: %v", err)
	}
	if len(p1) != 20 || !more1 {
		t.Fatalf("page 1: len=%d more=%v, want 20 / true", len(p1), more1)
	}
	for i, v := range p1 {
		if !v.Invalid || v.AID != int64(1001+i) || v.Title != "已失效视频" {
			t.Fatalf("p1[%d] = %+v, want Invalid=true AID=%d Title=已失效视频", i, v, 1001+i)
		}
	}

	p2, more2, err := c.FavResources(ctx, 501, 2)
	if err != nil {
		t.Fatalf("FavResources page 2: %v", err)
	}
	if len(p2) != 2 || more2 {
		t.Fatalf("page 2: len=%d more=%v, want 2 / false", len(p2), more2)
	}
	if !p2[0].Invalid || p2[0].AID != 2001 || p2[0].BVID != "BV1attr00001" {
		t.Fatalf("p2[0] = %+v, want Invalid=true for a blanked title", p2[0])
	}
	if p2[1].Invalid || p2[1].AID != 2002 || p2[1].BVID != "BV1good00001" || p2[1].Title != "正常视频" {
		t.Fatalf("p2[1] = %+v, want valid video", p2[1])
	}
}

func TestFavBatchOperationsFormParamsCSRFAndErrors(t *testing.T) {
	var (
		mu       sync.Mutex
		requests = map[string]url.Values{}
		errCode  int
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/x/frontend/finger/spi":
			_, _ = w.Write([]byte(`{"code":0,"data":{"b_3":"B3","b_4":"B4"}}`))
		case "/x/web-interface/nav":
			_, _ = w.Write([]byte(`{"code":0,"data":{"isLogin":true,"mid":777,"uname":"测试用户"}}`))
		case "/x/v3/fav/resource/batch-del", "/x/v3/fav/resource/move", "/x/v3/fav/resource/clean":
			if err := r.ParseForm(); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			mu.Lock()
			requests[r.URL.Path] = r.PostForm
			code := errCode
			mu.Unlock()
			if code != 0 {
				_, _ = fmt.Fprintf(w, `{"code":%d,"message":"csrf 校验失败"}`, code)
				return
			}
			_, _ = w.Write([]byte(`{"code":0,"data":{}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	ctx := context.Background()
	c := New(Config{HTTPClient: srv.Client(), BaseURL: srv.URL})

	// Unauthenticated calls fail before hitting the server.
	if err := c.BatchDeleteFavResources(ctx, 501, []int64{101}); err == nil {
		t.Fatal("expected login error for BatchDeleteFavResources")
	}
	if err := c.MoveFavResources(ctx, 501, 502, []int64{101}); err == nil {
		t.Fatal("expected login error for MoveFavResources")
	}
	if err := c.CleanInvalidFavResources(ctx, 501); err == nil {
		t.Fatal("expected login error for CleanInvalidFavResources")
	}

	// Missing CSRF token fails cleanly.
	c.SetSession(Session{SESSDATA: "S1"})
	if err := c.BatchDeleteFavResources(ctx, 501, []int64{101}); err == nil {
		t.Fatal("expected missing csrf error")
	}

	// Signed in with empty Account.MID exercises NavAccount lookup for MoveFavResources.
	c.SetSession(Session{SESSDATA: "S1", BiliJCT: "CSRF_BATCH"})

	if err := c.BatchDeleteFavResources(ctx, 501, []int64{101, 102, 101, 0}); err != nil {
		t.Fatalf("BatchDeleteFavResources: %v", err)
	}
	if err := c.MoveFavResources(ctx, 501, 502, []int64{201, 202}); err != nil {
		t.Fatalf("MoveFavResources: %v", err)
	}
	if err := c.CleanInvalidFavResources(ctx, 501); err != nil {
		t.Fatalf("CleanInvalidFavResources: %v", err)
	}

	// Parameter validation errors.
	if err := c.BatchDeleteFavResources(ctx, 0, []int64{101}); err == nil {
		t.Fatal("expected folder id error")
	}
	if err := c.BatchDeleteFavResources(ctx, 501, nil); err == nil {
		t.Fatal("expected missing aid error")
	}
	if err := c.MoveFavResources(ctx, 501, 501, []int64{101}); err == nil {
		t.Fatal("expected same folder error")
	}

	mu.Lock()
	delForm := requests["/x/v3/fav/resource/batch-del"]
	moveForm := requests["/x/v3/fav/resource/move"]
	cleanForm := requests["/x/v3/fav/resource/clean"]
	errCode = -111
	mu.Unlock()

	if delForm.Get("media_id") != "501" || delForm.Get("resources") != "101:2,102:2" || delForm.Get("platform") != "web" || delForm.Get("csrf") != "CSRF_BATCH" {
		t.Fatalf("unexpected batch-del form: %+v", delForm)
	}
	if moveForm.Get("src_media_id") != "501" || moveForm.Get("tar_media_id") != "502" || moveForm.Get("mid") != "777" || moveForm.Get("resources") != "201:2,202:2" || moveForm.Get("platform") != "web" || moveForm.Get("csrf") != "CSRF_BATCH" {
		t.Fatalf("unexpected move form: %+v", moveForm)
	}
	if cleanForm.Get("media_id") != "501" || cleanForm.Get("platform") != "web" || cleanForm.Get("csrf") != "CSRF_BATCH" {
		t.Fatalf("unexpected clean form: %+v", cleanForm)
	}

	// API error code propagation.
	if err := c.BatchDeleteFavResources(ctx, 501, []int64{101}); err == nil || !strings.Contains(err.Error(), "-111") {
		t.Fatalf("expected -111 API error, got %v", err)
	}
	if err := c.MoveFavResources(ctx, 501, 502, []int64{201}); err == nil || !strings.Contains(err.Error(), "-111") {
		t.Fatalf("expected -111 API error, got %v", err)
	}
	if err := c.CleanInvalidFavResources(ctx, 501); err == nil || !strings.Contains(err.Error(), "-111") {
		t.Fatalf("expected -111 API error, got %v", err)
	}
}

// #1794: a favorite plays whatever its attr, 仅自己可见 (128) with other bits
// set included; one whose title the server has blanked is gone.
func TestFavPageSelfViewIsPlayable1794(t *testing.T) {
	var p favPage
	if err := json.Unmarshal([]byte(`{"medias":[
		{"id":1,"bvid":"BV1self00001","title":"我的私密视频","attr":130},
		{"id":2,"bvid":"BV1self00002","title":"已失效视频","attr":128},
		{"id":3,"bvid":"BV1gone00001","title":"已失效视频","attr":9},
		{"id":4,"bvid":"BV1gone00002","title":"已失效视频","attr":137}]}`), &p); err != nil {
		t.Fatal(err)
	}
	vs := p.videos()
	if len(vs) != 4 || vs[0].Invalid || vs[0].Title != "我的私密视频" || vs[0].BVID != "BV1self00001" {
		t.Fatalf("self-view = %+v", vs)
	}
	for _, v := range vs[1:] {
		if !v.Invalid {
			t.Errorf("%s should be invalid", v.BVID)
		}
	}
}
