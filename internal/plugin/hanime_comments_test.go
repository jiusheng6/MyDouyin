package plugin

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

func hanimeCommentsJSON(t *testing.T, fields map[string]any) string {
	t.Helper()
	b, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestHanimeComments(t *testing.T) {
	const item = `<div data-comment-id="23" class="comment-item-block example">
		<a><img class="img-circle" src="/avatar.jpg"></a>
		<div class="report-btn-wrapper">
			<div class="comment-index-text"><a>示例&nbsp;&amp; A<span>昨天</span></a></div>
			<div class="comment-index-text">第一行<br>第二行&#33;<script>anything()</script></div>
		</div>
		<input value="12" name="comment-likes-sum">
		<div class="load-replies-btn">查看 <b>1,234</b> 則回覆</div>
	</div>`
	const reply = `<div class="report-btn-wrapper"><img src="https://untrusted.invalid/img">
		<span data-reportable-id="82" class="report-btn"></span>
		<div class="comment-index-text"><a>乙</a><span>今天</span></div>
		<div class="comment-index-text">@甲 回覆</div>
	</div><div><span>thumb_up</span><span>3</span></div>`
	pages := map[string]string{
		"/loadComment?type=video&id=321": hanimeCommentsJSON(t, map[string]any{
			"comments": `<div id="comment-start">` + item + item +
				`</div><div data-next-offset="100" id="comment-scroll-sentinel" data-has-more="1"></div>`,
		}),
		"/loadComment?type=video&id=321&offset=100": hanimeCommentsJSON(t, map[string]any{
			"items_html": strings.Replace(item, `"23"`, `"24"`, 1), "next_offset": 200, "has_more": true,
		}),
		"/loadComment?type=video&id=321&offset=200": hanimeCommentsJSON(t, map[string]any{
			"items_html": item, "next_offset": 200, "has_more": true,
		}),
		"/loadReplies?id=23": hanimeCommentsJSON(t, map[string]any{
			"comment_id": 23, "replies": `<div id="reply-start-23">` +
				reply + strings.Replace(reply, "82", "83", 1) + "</div>",
		}),
	}
	inst := hanimeInstance(t, func(r *http.Request) (int, string) {
		if r.Header.Get("Accept") != "application/json" {
			t.Errorf("expected a JSON request, got %q", r.Header.Get("Accept"))
		}
		if body, ok := pages[r.URL.RequestURI()]; ok {
			return 200, body
		}
		t.Errorf("unexpected request %v", r.URL)
		return 404, ""
	})
	if !inst.Manifest().HasCapability(CapComments) || inst.Manifest().HasCapability(CapCommentPost) {
		t.Fatal("expected read-only comments")
	}
	if _, err := inst.(CommentPoster).PostComment(t.Context(), CommentPostInput{}); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("posting should not be available: %v", err)
	}
	c := inst.(Commenter)
	first, err := c.Comments(t.Context(), "321", "", "", "")
	if err != nil || len(first.Comments) != 1 || !first.HasMore || first.Cursor != "100" {
		t.Fatalf("first page: %+v %v", first, err)
	}
	got := first.Comments[0]
	if got.ID != "23" || got.Author != "示例 & A" || got.TimeText != "昨天" || got.Text != "第一行\n第二行!" ||
		got.LikeCount != 12 || got.ReplyCount != 1234 || got.Avatar != "https://hanime1.me/avatar.jpg" {
		t.Fatalf("comment: %+v", got)
	}
	next, err := c.Comments(t.Context(), "321", first.Cursor, "", "")
	if err != nil || len(next.Comments) != 1 || next.Comments[0].ID != "24" || !next.HasMore || next.Cursor != "200" {
		t.Fatalf("next page: %+v %v", next, err)
	}
	last, err := c.Comments(t.Context(), "321", next.Cursor, "", "")
	if err != nil || last.HasMore || last.Cursor != "" {
		t.Fatalf("non-advancing offset: %+v %v", last, err)
	}
	replies, err := c.Comments(t.Context(), "321", "", got.ID, "")
	if err != nil || len(replies.Replies) != 2 || len(replies.Comments) != 0 || replies.RootID != "23" || replies.ReplyHasMore {
		t.Fatalf("replies: %+v %v", replies, err)
	}
	if r := replies.Replies[0]; r.ID != "82" || r.Author != "乙" || r.Text != "回覆" || r.ReplyTo != "甲" ||
		r.Avatar != "" || r.LikeCount != 3 || replies.Replies[1].ID != "83" {
		t.Fatalf("reply: %+v", r)
	}
}

func TestHanimeCommentsValidation(t *testing.T) {
	inst := hanimeInstance(t, func(*http.Request) (int, string) {
		t.Error("unexpected request with invalid parameters")
		return 500, ""
	})
	for _, args := range [][4]string{
		{"1&x=1", "", "", ""}, {"1", "0", "", ""}, {"1", "1&x=1", "", ""},
		{"1", "", "1#x", ""}, {"1", "", "01", ""}, {"1", "", "2", "1"},
	} {
		if _, err := inst.(Commenter).Comments(t.Context(), args[0], args[1], args[2], args[3]); err == nil {
			t.Errorf("accepted invalid parameters %q", args)
		}
	}
}

func TestHanimeCommentsFullPage(t *testing.T) {
	var html strings.Builder
	html.WriteString(`<div id="comment-start">`)
	for i := 1; i <= 100; i++ {
		html.WriteString(`<div class="comment-item-block" data-comment-id="` + strconv.Itoa(i) + `">
			<a><img class="img-circle" src="/avatar.jpg"></a>
			<div class="report-btn-wrapper">
				<div class="comment-index-text"><a>用户</a><span>昨天</span></div>
				<div class="comment-index-text">第` + strconv.Itoa(i) + `条</div>
			</div>` + strings.Repeat(`<span class="material-icons-sharp">icon</span>`, 50) + "</div>")
	}
	html.WriteString("</div>")
	body := hanimeCommentsJSON(t, map[string]any{"comments": html.String()})
	inst := hanimeInstance(t, func(*http.Request) (int, string) { return 200, body })
	p, err := inst.(Commenter).Comments(t.Context(), "321", "", "", "")
	if err != nil || len(p.Comments) != 100 || p.Comments[99].Text != "第100条" || p.HasMore {
		t.Fatalf("parsed %d comments, has_more=%v, error=%v", len(p.Comments), p.HasMore, err)
	}
}

func TestHanimeCommentsLegacy(t *testing.T) {
	body := hanimeCommentsJSON(t, map[string]any{"comments": `<div id="comment-start">
		<a><img class="img-circle" src="/a.jpg"></a>
		<div class="report-btn-wrapper"><span data-reportable-id="7"></span>
			<div class="comment-index-text"><a>A</a></div><div class="comment-index-text">One</div>
		</div>
		<a><img class="img-circle" src="/b.jpg"></a>
		<div class="report-btn-wrapper">
			<div class="comment-index-text"><a>B</a></div><div class="comment-index-text">Two</div>
		</div><div id="reply-section-wrapper-8"></div>
	</div>`})
	inst := hanimeInstance(t, func(*http.Request) (int, string) { return 200, body })
	p, err := inst.(Commenter).Comments(t.Context(), "321", "", "", "")
	if err != nil || len(p.Comments) != 2 || p.Comments[0].ID != "7" || p.Comments[1].ID != "8" ||
		p.Comments[0].Avatar != "https://hanime1.me/a.jpg" || p.Comments[1].Avatar != "https://hanime1.me/b.jpg" {
		t.Fatalf("legacy comments: %+v %v", p, err)
	}
}

func TestHanimeCommentsEmptyAndErrors(t *testing.T) {
	for _, tc := range []struct {
		status           int
		root, body, want string
	}{
		{200, "", `{"comments":"<div id='comment-start'></div>"}`, ""},
		{200, "2", `{"comment_id":"2","replies":""}`, ""},
		{200, "2", `{"comment_id":"5","replies":""}`, "无法识别"},
		{200, "2", `{"error":"failed"}`, "无法识别"},
		{200, "", `{"comments":"<div>changed</div>"}`, "无法识别"},
		{200, "", `<title>login</title>`, "无法识别"},
		{403, "2", `<title>Just a moment...</title>`, "官网验证"},
		{429, "", "", "请求过多"},
	} {
		inst := hanimeInstance(t, func(*http.Request) (int, string) { return tc.status, tc.body })
		p, err := inst.(Commenter).Comments(t.Context(), "1", "", tc.root, "")
		if tc.want == "" {
			if err != nil || len(p.Comments)+len(p.Replies) != 0 || p.HasMore || p.ReplyHasMore {
				t.Errorf("expected empty page, got %+v %v", p, err)
			}
		} else if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("expected %q for %s, got %v", tc.want, tc.body, err)
		}
	}
}
