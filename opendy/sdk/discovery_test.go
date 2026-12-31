package sdk

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/margbug01/opendy/sdk/model"
)

type testProfileStore struct{ p *model.Profile }

func (s *testProfileStore) Load(context.Context) (*model.Profile, error) {
	if s.p == nil {
		return nil, ErrProfileNotFound
	}
	cp := s.p.Clone()
	return cp, nil
}
func (s *testProfileStore) Save(_ context.Context, p *model.Profile) error {
	s.p = p.Clone()
	return nil
}
func (s *testProfileStore) Reset(context.Context) error { s.p = nil; return nil }

type fakeTransport struct {
	calls []*Request
	fn    func(*Request) (*Response, error)
}

func (t *fakeTransport) Do(_ context.Context, req *Request) (*Response, error) {
	t.calls = append(t.calls, req)
	return t.fn(req)
}

func jsonResponse(body string) *Response {
	return &Response{
		StatusCode: 200,
		Headers:    map[string]string{},
		Body:       []byte(body),
		Cookies:    map[string]string{},
	}
}

func newTestSDKClient(t *testing.T, fn func(*Request) (*Response, error)) (*Client, *fakeTransport) {
	t.Helper()
	tr := &fakeTransport{fn: fn}
	p := &model.Profile{CDID: "cdid-1", OpenUDID: "openudid-1", DeviceID: "1234567890", InstallID: "1234567891"}
	c, err := NewClient(Options{Transport: tr, ProfileStore: &testProfileStore{p: p}})
	if err != nil {
		t.Fatal(err)
	}
	return c, tr
}

func TestHotSearchDecodesNestedData(t *testing.T) {
	c, tr := newTestSDKClient(t, func(req *Request) (*Response, error) {
		return jsonResponse(`{"status_code":0,"data":{"active_time":"2026-12-29 00:41:19","trending_desc":"实时上升","word_list":[{"word":"猫叫","sentence_id":"s1","group_id":"123","hot_value":987654,"position":1,"word_cover":{"url_list":["https://img.example/1.jpeg","https://img.example/2.jpeg"]}}],"trending_list":[{"word":"上升词","sentence_id":"t1","hot_value":12}]}}`), nil
	})
	page, err := c.HotSearch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Words) != 1 || page.Words[0].Word != "猫叫" || page.Words[0].CoverURL != "https://img.example/1.jpeg" || page.Words[0].HotValue != 987654 {
		t.Fatalf("words = %+v", page.Words)
	}
	if len(page.Trending) != 1 || page.Trending[0].Word != "上升词" || page.TrendingDesc != "实时上升" || page.ActiveTime != "2026-12-29 00:41:19" {
		t.Fatalf("page = %+v", page)
	}
	req := tr.calls[0]
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if u.Path != hotSearchPath || q.Get("detail_list") != "1" || q.Get("aid") != "1128" || q.Get("version_name") != "41.7.0" {
		t.Fatalf("url = %s", req.URL)
	}
	if req.Headers["X-Gorgon"] == "" || req.Headers["X-Argus"] == "" {
		t.Fatalf("unsigned headers = %v", req.Headers)
	}
}

func TestSearchSuggestValidationAndDecode(t *testing.T) {
	c, tr := newTestSDKClient(t, func(req *Request) (*Response, error) {
		return jsonResponse(`{"status_code":0,"sug_list":[{"content":"猫叫","word_record":{"group_id":"g1","words_content":"猫叫声","words_position":0}},{"content":"","word_record":{"group_id":"g2","words_content":"猫咪","words_position":1}}]}`), nil
	})
	if _, err := c.SearchSuggest(context.Background(), "  "); !errors.Is(err, ErrInvalidOptions) {
		t.Fatalf("empty keyword err = %v, want ErrInvalidOptions", err)
	}
	if len(tr.calls) != 0 {
		t.Fatalf("empty keyword made %d HTTP calls", len(tr.calls))
	}
	items, err := c.SearchSuggest(context.Background(), "猫 叫")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].Content != "猫叫" || items[1].Content != "猫咪" || items[1].GroupID != "g2" || items[1].WordsPosition != 1 {
		t.Fatalf("sug items = %+v", items)
	}
	u, _ := url.Parse(tr.calls[0].URL)
	if u.Query().Get("keyword") != "猫 叫" || u.Query().Get("source") != "aweme_video" {
		t.Fatalf("sug query = %s", u.RawQuery)
	}
}

func TestDanmakuDecodeAndStatusMapping(t *testing.T) {
	body := `{"status_code":0,"start_time":0,"end_time":32000,"total":2,"danmaku_list":[{"danmaku_id":"d1","item_id":"v1","text":"来了[杀马特]","user_id":"u1","offset_time":850,"digg_count":3,"danmaku_type":0,"status":1}]}`
	c, tr := newTestSDKClient(t, func(req *Request) (*Response, error) {
		return jsonResponse(body), nil
	})
	page, err := c.Danmaku(context.Background(), "v1", -5, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].ID != "d1" || page.Items[0].OffsetMS != 850 || page.Items[0].Likes != 3 || page.Total != 2 || page.EndTime != 32000 {
		t.Fatalf("danmaku page = %+v", page)
	}
	u, _ := url.Parse(tr.calls[0].URL)
	if u.Query().Get("start_time") != "0" || u.Query().Get("end_time") != "32000" {
		t.Fatalf("danmaku window = %s", u.RawQuery)
	}

	c2, _ := newTestSDKClient(t, func(req *Request) (*Response, error) {
		return jsonResponse(`{"status_code":8,"status_msg":"请先登录"}`), nil
	})
	if _, err := c2.Danmaku(context.Background(), "v1", 0, 1000); !errors.Is(err, ErrNeedLogin) {
		t.Fatalf("status 8 err = %v, want ErrNeedLogin", err)
	}

	c3, _ := newTestSDKClient(t, func(req *Request) (*Response, error) {
		return jsonResponse(`{"status_code":0,"verify_check":"1"}`), nil
	})
	if _, err := c3.HotSearch(context.Background()); !errors.Is(err, ErrVerifyRequired) {
		t.Fatalf("verify_check err = %v, want ErrVerifyRequired", err)
	}
}

func TestRemoteSignerReplacesAllSignatureHeaders(t *testing.T) {
	tr2 := &fakeTransport{}
	tr2.fn = func(req *Request) (*Response, error) {
		if strings.HasSuffix(req.URL, "/feature-hash") {
			return jsonResponse(`{"headers":{"X-Medusa":"med","X-Helios":"hel","X-Gorgon":"8404abc","X-Perseus":"per","X-Khronos":"123"}}`), nil
		}
		return jsonResponse(`{"status_code":0,"comments":[],"cursor":0,"has_more":0}`), nil
	}
	cli, err := NewClient(Options{
		Transport:    tr2,
		ProfileStore: &testProfileStore{p: &model.Profile{DeviceID: "1234567890", InstallID: "1234567891"}},
		SignerURL:    "http://signer.local",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = cli.Comments(context.Background(), "v1", 0, 5)
	if err != nil {
		t.Fatal(err)
	}
	var apiReq *Request
	for _, r := range tr2.calls {
		if !strings.HasSuffix(r.URL, "/feature-hash") {
			apiReq = r
		}
	}
	if apiReq == nil {
		t.Fatal("no API request captured")
	}
	if apiReq.Headers["X-Medusa"] != "med" || apiReq.Headers["X-Helios"] != "hel" || apiReq.Headers["X-Gorgon"] != "8404abc" || apiReq.Headers["X-Perseus"] != "per" {
		t.Fatalf("signer headers not applied: %+v", apiReq.Headers)
	}
	if _, ok := apiReq.Headers["X-Argus"]; ok {
		t.Fatalf("stale built-in X-Argus left in headers: %+v", apiReq.Headers)
	}
	if _, ok := apiReq.Headers["X-Ladon"]; ok {
		t.Fatalf("stale built-in X-Ladon left in headers: %+v", apiReq.Headers)
	}

	// POST body stub survives signer replacement.
	_ = cli.ReportSkip(context.Background(), "v1")
	for _, r := range tr2.calls {
		if r.Method == http.MethodPost && strings.Contains(r.URL, "commit/item/skip") {
			if r.Headers["X-SS-STUB"] == "" {
				t.Fatalf("POST X-SS-STUB missing after signer: %+v", r.Headers)
			}
			if len(r.Body) == 0 {
				t.Fatal("POST body empty")
			}
		}
	}
}
