package dy

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"douyin/internal/sign"
	omodel "github.com/margbug01/opendy/sdk/model"
)

type stubAppComments struct {
	calls        int
	gotCursors   []int64
	gotAwemeIDs  []string
	gotCommentID []string
	pages        []*omodel.CommentPage
	err          error
}

func (s *stubAppComments) Comments(_ context.Context, awemeID string, cursor int64, _ int) (*omodel.CommentPage, error) {
	s.calls++
	s.gotCursors = append(s.gotCursors, cursor)
	s.gotAwemeIDs = append(s.gotAwemeIDs, awemeID)
	if s.err != nil {
		return nil, s.err
	}
	p := s.pages[0]
	if len(s.pages) > 1 {
		s.pages = s.pages[1:]
	}
	return p, nil
}

func (s *stubAppComments) CommentReplies(_ context.Context, awemeID, commentID string, cursor int64, _ int) (*omodel.CommentPage, error) {
	s.calls++
	s.gotCursors = append(s.gotCursors, cursor)
	s.gotAwemeIDs = append(s.gotAwemeIDs, awemeID)
	s.gotCommentID = append(s.gotCommentID, commentID)
	if s.err != nil {
		return nil, s.err
	}
	p := s.pages[0]
	if len(s.pages) > 1 {
		s.pages = s.pages[1:]
	}
	return p, nil
}

func sampleAppComment(id string) omodel.Comment {
	return omodel.Comment{
		ID:   id,
		Text: "@阿猫 说得对 https://example.com/x",
		User: omodel.User{
			SecUID:     "sec-" + id,
			Nickname:   "用户" + id,
			UniqueID:   "handle-" + id,
			AvatarURL:  "https://p3.douyinpic.com/a.heic?from=1",
			AvatarURLs: []string{"https://p3.douyinpic.com/a.heic?from=1", "https://p3.douyinpic.com/a.jpeg?from=1"},
		},
		DiggCount:     12,
		ReplyTotal:    3,
		CreateTime:    1700000000,
		IPLabel:       "广东",
		ReplyToSecUID: "sec-target",
		Digged:        true,
		ImageURLs:     []string{"https://img.example/1.jpg"},
		ReplyIDs:      []string{"r1", "r2"},
		TextExtras: []omodel.TextExtra{
			{Start: 0, End: 3, Type: 0, SecUID: "sec-mention"},
		},
	}
}

func TestAppCommentFromModelFields(t *testing.T) {
	cm := appCommentFromModel(sampleAppComment("c1"))
	if cm.ID != "c1" || cm.Author != "用户c1" || cm.AuthorID != "sec-c1" || cm.AuthorHandle != "handle-c1" {
		t.Fatalf("basic fields = %+v", cm)
	}
	if cm.Avatar != "https://p3.douyinpic.com/a.jpeg?from=1" {
		t.Errorf("avatar = %q, want non-heic jpeg url", cm.Avatar)
	}
	if cm.Place != "广东" || cm.Likes != 12 || cm.Replies != 3 || !cm.Liked || cm.ReplyToID != "sec-target" || cm.Time.Unix() != 1700000000 {
		t.Errorf("meta fields = %+v", cm)
	}
	if len(cm.Pics) != 1 || cm.Pics[0].Origin != "https://img.example/1.jpg" || len(cm.Shown) != 2 {
		t.Errorf("pics/shown = %+v", cm)
	}
	// "@阿猫" occupies bytes [0,7) in UTF-8, and text_extra [0,3) in UTF-16 must map onto it.
	foundMention := false
	foundURL := false
	for _, l := range cm.Links {
		if l.Kind == CommentMention && cm.Text[l.Start:l.End] == "@阿猫" && l.Target == "sec-mention" {
			foundMention = true
		}
		if l.Kind == CommentURL && cm.Text[l.Start:l.End] == "https://example.com/x" {
			foundURL = true
		}
	}
	if !foundMention || !foundURL {
		t.Fatalf("links = %+v, text=%q", cm.Links, cm.Text)
	}
}

func TestAppCommentsFallbackOnVerifyAndPages(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	n := 0
	c := &Client{http: &http.Client{Transport: verifyRT{&n}}, signer: sign.New(ua), configDir: t.TempDir()}
	c.login.Store(&login{cookie: "sessionid=s"})
	testGuard(t)
	stub := &stubAppComments{pages: []*omodel.CommentPage{
		{Comments: []omodel.Comment{sampleAppComment("c1")}, Cursor: 20, HasMore: true, Total: 2},
		{Comments: []omodel.Comment{sampleAppComment("c2")}, Cursor: 40, HasMore: false, Total: 2},
	}}
	c.appComments = stub
	c.EnableAppCommentFallback()

	p := c.Comments("v1")
	cs, err := p()
	if err != nil || len(cs) != 1 || cs[0].ID != "c1" {
		t.Fatalf("page 1 = %+v, err=%v", cs, err)
	}
	cs2, err := p()
	if err != nil || len(cs2) != 1 || cs2[0].ID != "c2" {
		t.Fatalf("page 2 = %+v, err=%v", cs2, err)
	}
	if len(stub.gotCursors) != 2 || stub.gotCursors[0] != 0 || stub.gotCursors[1] != 20 || stub.gotAwemeIDs[0] != "v1" {
		t.Fatalf("app cursors/ids = %v / %v", stub.gotCursors, stub.gotAwemeIDs)
	}
	// pager stops after the second page (HasMore=false).
	cs3, err := p()
	if err != nil || cs3 != nil || stub.calls != 2 {
		t.Fatalf("end of pager: cs=%v err=%v calls=%d", cs3, err, stub.calls)
	}
}

func TestAppRepliesFallbackWhenWebVerifyAndNoGuard(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	n := 0
	c := &Client{http: &http.Client{Transport: verifyRT{&n}}, signer: sign.New(ua), configDir: t.TempDir()}
	c.login.Store(&login{cookie: "sessionid=s"})
	// No local guard material and no WebView page: Replies would fail outright.
	stub := &stubAppComments{pages: []*omodel.CommentPage{{
		Comments: []omodel.Comment{sampleAppComment("r1")}, Cursor: 20, HasMore: false,
	}}}
	c.appComments = stub
	c.EnableAppCommentFallback()

	rs, err := c.Replies("v9", "c8")()
	if err != nil || len(rs) != 1 || rs[0].ID != "r1" {
		t.Fatalf("app replies = %+v err=%v", rs, err)
	}
	if len(stub.gotCommentID) != 1 || stub.gotCommentID[0] != "c8" || stub.gotAwemeIDs[0] != "v9" {
		t.Fatalf("app reply args = %v %v", stub.gotAwemeIDs, stub.gotCommentID)
	}
}

func TestAppRepliesFallbackAfterPageAlsoVerify(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	n := 0
	c := &Client{http: &http.Client{Transport: verifyRT{&n}}, signer: sign.New(ua), configDir: dir}
	c.login.Store(&login{cookie: "sessionid=s"})
	testGuard(t)
	w := &fakeWeb{replies: []string{`{"http":200,"text":"","verify":true}`}}
	c.SetWeb(w)
	stub := &stubAppComments{pages: []*omodel.CommentPage{{
		Comments: []omodel.Comment{sampleAppComment("r-app")}, Cursor: 20, HasMore: false,
	}}}
	c.appComments = stub
	c.EnableAppCommentFallback()

	rs, err := c.Replies("1", "2")()
	if err != nil || len(rs) != 1 || rs[0].ID != "r-app" {
		t.Fatalf("app fallback after page verify: rs=%+v err=%v", rs, err)
	}
	if len(w.scripts) != 0 {
		t.Fatalf("expected anonymous App replies to avoid spawning WebView pageGet, got %d WebView calls", len(w.scripts))
	}
}

func TestAppCommentFallbackErrorPassthroughAndOptOut(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	// Disabled by default: App stub is never consulted.
	n := 0
	c := &Client{http: &http.Client{Transport: verifyRT{&n}}, signer: sign.New(ua), configDir: t.TempDir()}
	c.login.Store(&login{cookie: "sessionid=s"})
	stub := &stubAppComments{err: errors.New("should not be called")}
	c.appComments = stub
	if _, err := c.Comments("v1")(); !errors.Is(err, ErrVerify) || stub.calls != 0 {
		t.Fatalf("disabled fallback: err=%v calls=%d", err, stub.calls)
	}

	// Enabled, but App also fails -> original VerifyError (with URL) preserved.
	c.EnableAppCommentFallback()
	stub.err = errors.New("app network down")
	_, err := c.Comments("v1")()
	if !errors.Is(err, ErrVerify) {
		t.Fatalf("want original ErrVerify, got %v", err)
	}
	ve, ok := errors.AsType[*VerifyError](err)
	if !ok || !strings.Contains(ve.URL, "/aweme/v1/web/comment/list/") {
		t.Fatalf("VerifyError lost: %#v", err)
	}

	// target != "" is never replaced by an anonymous App list.
	stub = &stubAppComments{pages: []*omodel.CommentPage{{Comments: []omodel.Comment{sampleAppComment("x")}}}}
	c.appComments = stub
	stub.pages[0].Cursor = 20
	if _, err := c.CommentsAt("v1", "insert-this")(); !errors.Is(err, ErrVerify) || stub.calls != 0 {
		t.Fatalf("target read should keep ErrVerify: err=%v calls=%d", err, stub.calls)
	}
	if _, err := c.RepliesAt("v1", "c1", "target-r")(); err == nil || stub.calls != 0 {
		t.Fatalf("target replies should keep original web error: err=%v calls=%d", err, stub.calls)
	}
}
