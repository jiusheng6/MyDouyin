package plugin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

const (
	insOwnPK      = "77990" // @g2vv990, shown as "G2vv": the account signed in
	insStrangerPK = "11002" // @g2vv, someone else
)

// insOwnAccountServer has both accounts. Which answers say who is signed in,
// each with the display name and no username, is up to via.
func insOwnAccountServer(t *testing.T, via string) *httptest.Server {
	t.Helper()
	user := func(pk string) map[string]any {
		if pk == insOwnPK {
			return map[string]any{"pk": pk, "username": "g2vv990", "full_name": "G2vv", "biography": "mine"}
		}
		return map[string]any{"pk": pk, "username": "g2vv", "full_name": "Stranger", "biography": "not mine"}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reply := func(v any) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(v)
		}
		path := r.URL.Path
		switch {
		case path == "/api/v1/accounts/edit/web_form_data/" && via == "form":
			reply(map[string]any{"form_data": map[string]any{"first_name": "G2vv"}})
		case path == "/api/v1/accounts/current_user/" && via == "current_user":
			reply(map[string]any{"user": map[string]any{"pk": insOwnPK, "full_name": "G2vv"}})
		case path == "/" || path == "/accounts/onetap/":
			viewer := ""
			if via == "bootstrap" {
				viewer = `{"xdt_viewer":{"user":{"id":"17841400000000000","full_name":"G2vv"}}}`
			}
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<html><script>["LSD",[],{"token":"l"}],["DTSGInitialData",[],{"token":"d"}]` + viewer + `</script></html>`))
		case path == "/api/v1/web/search/topsearch/": // only the near miss
			reply(map[string]any{"users": []any{map[string]any{"user": user(insStrangerPK)}}})
		case path == "/graphql/query":
			_ = r.ParseForm()
			var vars struct{ ID, Username string }
			_ = json.Unmarshal([]byte(r.PostForm.Get("variables")), &vars)
			switch r.PostForm.Get("doc_id") {
			case "29442174885450179":
				reply(map[string]any{"data": map[string]any{"user": user(vars.ID)}})
			case "29449724954648667":
				pk, code := insStrangerPK, "DCstranger1"
				if vars.Username == "g2vv990" {
					pk, code = insOwnPK, "DCmypost001"
				}
				reply(map[string]any{"data": map[string]any{"xdt_api__v1__feed__user_timeline_graphql_connection": map[string]any{
					"edges": []any{map[string]any{"node": map[string]any{
						"pk": insShortcodeToPK(code), "code": code, "media_type": 1, "user": user(pk),
						"caption": map[string]any{"text": "post"},
						"image_versions2": map[string]any{"candidates": []any{
							map[string]any{"url": "https://scontent.cdninstagram.com/p/a.jpg", "width": 640, "height": 640},
						}},
					}}},
					"page_info": map[string]any{"has_next_page": false},
				}}})
			default:
				http.NotFound(w, r)
			}
		case path == "/api/v1/users/web_profile_info/":
			if name := r.URL.Query().Get("username"); strings.EqualFold(name, "g2vv990") {
				reply(map[string]any{"data": map[string]any{"user": user(insOwnPK)}})
			} else {
				reply(map[string]any{"data": map[string]any{"user": user(insStrangerPK)}})
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func insOwnAccountInstance(t *testing.T, via string) Instance {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	srv := insOwnAccountServer(t, via)
	reg, _ := installInsPlugin(t)
	t.Cleanup(func() { reg.Close() })
	inst, err := reg.NewInstance("ins", RuntimeConfig{BaseURL: srv.URL, ProfileDir: t.TempDir(), Direct: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { inst.Close() })
	if err := inst.ImportCookie("sessionid=" + insOwnPK + "%3Aabc; csrftoken=c; ds_user_id=" + insOwnPK); err != nil {
		t.Fatal(err)
	}
	return inst
}

// #1764: @g2vv990 is called "G2vv", which is another account's username. An
// answer that leaves the username out must not make the account that one.
func TestInsSignedInAccountIsNotItsDisplayName1764(t *testing.T) {
	for _, via := range []string{"form", "current_user", "bootstrap"} {
		t.Run(via, func(t *testing.T) {
			inst := insOwnAccountInstance(t, via)
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			auth, err := inst.AuthStatus(ctx)
			if err != nil || !auth.SignedIn || auth.UserID != insOwnPK || auth.Nickname != "g2vv990" {
				t.Fatalf("AuthStatus = %+v, %v; want g2vv990 (%s)", auth, err, insOwnPK)
			}
			for _, id := range []string{"me", auth.UserID, auth.Nickname} {
				prof, err := inst.(Profiler).UserProfile(ctx, id)
				if err != nil || prof.RedID != "@g2vv990" {
					t.Errorf("UserProfile(%q) = %+v, %v; want @g2vv990", id, prof, err)
				}
			}
			page, err := inst.BrowseCatalog(ctx, BrowseQuery{Kind: "me", Filters: map[string]string{"tab": "posts"}, Page: 1})
			if err != nil || len(page.Cards) != 1 || page.Cards[0].AuthorID != "g2vv990" {
				t.Errorf("own posts = %+v, %v; want one by g2vv990", page.Cards, err)
			}
		})
	}
}

// What 0.1.11 cached, on disk too, goes with the update: no new sign-in needed.
func TestInsDropsDisplayNameCachedBefore1764(t *testing.T) {
	inst := insOwnAccountInstance(t, "form")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if _, err := inst.AuthStatus(ctx); err != nil {
		t.Fatal(err)
	}
	si := inst.(*scriptInstance)
	fp, ok := si.kvGet("ins_auth_session_fp")
	if !ok || !strings.HasPrefix(fp, "u1:") {
		t.Fatalf("session fingerprint %q", fp)
	}
	si.kvSet("ins_auth_session_fp", strings.TrimPrefix(fp, "u1:"))
	si.kvSet("ins_auth_nickname", "G2vv")
	old := strings.TrimPrefix(fp, "u1:")
	meta := url.QueryEscape(`{"fp":"` + old + `","uid":"` + insOwnPK + `","nick":"G2vv","authAt":99999999999999}`)
	_, _, baseHost, _ := si.net.snapshotConfig()
	if err := si.net.sessions.importCookie("__ins_meta="+meta, "local-cache.ins.internal", baseHost); err != nil {
		t.Fatal(err)
	}
	auth, err := inst.AuthStatus(ctx)
	if err != nil || auth.Nickname != "g2vv990" {
		t.Fatalf("AuthStatus over the old cache = %+v, %v", auth, err)
	}
}

// A username the search does not have is not the search's first hit.
func TestInsUsernameLookupIsExact1764(t *testing.T) {
	inst := insOwnAccountInstance(t, "form")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	prof, err := inst.(Profiler).UserProfile(ctx, "g2vv990")
	if err != nil || prof.RedID != "@g2vv990" {
		t.Fatalf("UserProfile(g2vv990) = %+v, %v", prof, err)
	}
}
