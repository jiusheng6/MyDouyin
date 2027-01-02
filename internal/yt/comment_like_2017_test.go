package yt

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The comment is laid out as YouTube's own answer (2027-01-01): its toolbar's
// state and commands are entities of their own. Signed out, the commands
// carry no performCommentActionEndpoint.
const likedCommentPage2017 = `{"commentThreadRenderer":{"commentViewModel":{"commentViewModel":{
	"commentKey":"k","toolbarStateKey":"state","toolbarSurfaceKey":"surface"}}},
	"frameworkUpdates":{"entityBatchUpdate":{"mutations":[
	{"entityKey":"k","payload":{"commentEntityPayload":{"properties":{"commentId":"Ugx1","content":{"content":"hi"}},
		"toolbar":{"likeCountLiked":"631","likeCountNotliked":"630"}}}},
	{"entityKey":"state","payload":{"engagementToolbarStateEntityPayload":{"likeState":"LIKE_STATE"}}},
	{"entityKey":"surface","payload":{"engagementToolbarSurfaceEntityPayload":{
		"likeCommand":{"innertubeCommand":{LIKE}},"unlikeCommand":{"innertubeCommand":{UNLIKE}}}}}]}}}`

func TestCommentLike2017(t *testing.T) {
	var actions []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		signedIn := strings.Contains(r.Header.Get("Cookie"), "SAPISID=")
		if r.URL.Path == "/youtubei/v1/comment/perform_comment_action" {
			var b struct{ Actions []string }
			_ = json.NewDecoder(r.Body).Decode(&b)
			if !signedIn || !strings.HasPrefix(r.Header.Get("Authorization"), "SAPISIDHASH ") {
				t.Error("a comment like went out without the account")
			}
			actions = append(actions, b.Actions...)
			_, _ = io.WriteString(w, `{}`)
			return
		}
		rep := strings.NewReplacer("LIKE_STATE", "TOOLBAR_LIKE_STATE_INDIFFERENT", "{LIKE}", "{}", "{UNLIKE}", "{}")
		if signedIn {
			rep = strings.NewReplacer("LIKE_STATE", "TOOLBAR_LIKE_STATE_LIKED",
				"{LIKE}", `{"performCommentActionEndpoint":{"action":"like-1"}}`, "{UNLIKE}", `{"performCommentActionEndpoint":{"action":"unlike-1"}}`)
		}
		_, _ = rep.WriteString(w, likedCommentPage2017)
	}))
	defer srv.Close()

	in := New(Config{PureWeb: true, ProfileDir: t.TempDir(), BaseURL: srv.URL, HTTPClient: srv.Client(), WebCookies: pureWebCookieFn})
	p, err := in.Comments(t.Context(), "tok")
	if err != nil || len(p.Items) != 1 {
		t.Fatalf("comments = %+v, %v", p, err)
	}
	if c := p.Items[0]; !c.Liked || c.Likes != "631" || c.LikeAction != "like-1" || c.UnlikeAction != "unlike-1" {
		t.Fatalf("signed-in comment = %+v", c)
	}
	if err := in.LikeComment(t.Context(), p.Items[0].UnlikeAction); err != nil || len(actions) != 1 || actions[0] != "unlike-1" {
		t.Fatalf("sent %q, %v", actions, err)
	}

	out := New(Config{ProfileDir: t.TempDir(), BaseURL: srv.URL, HTTPClient: srv.Client()})
	p, err = out.Comments(t.Context(), "tok")
	if err != nil || len(p.Items) != 1 || p.Items[0].Liked || p.Items[0].LikeAction != "" || p.Items[0].Likes != "630" {
		t.Fatalf("signed-out comments = %+v, %v", p, err)
	}
	if err := out.LikeComment(t.Context(), "like-1"); !errors.Is(err, ErrNeedLogin) {
		t.Fatalf("signed-out like = %v, want ErrNeedLogin", err)
	}
}
