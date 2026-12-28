package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	_ "image/png"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const insShortcodeAlphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"

func insShortcodeToPK(code string) string {
	id := big.NewInt(0)
	sixtyFour := big.NewInt(64)
	for i := 0; i < len(code); i++ {
		idx := strings.IndexByte(insShortcodeAlphabet, code[i])
		if idx < 0 {
			return ""
		}
		id.Mul(id, sixtyFour)
		id.Add(id, big.NewInt(int64(idx)))
	}
	return id.String()
}

type insRecordedReq struct {
	Method    string
	Path      string
	CSRFToken string
	AppID     string
	Body      string
}

type insFixtureState struct {
	mu           sync.Mutex
	reqs         []insRecordedReq
	requireAuth  bool
	gqlFailCodes map[string]bool
}

func (s *insFixtureState) record(r *http.Request, body string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reqs = append(s.reqs, insRecordedReq{
		Method:    r.Method,
		Path:      r.URL.Path,
		CSRFToken: r.Header.Get("X-CSRFToken"),
		AppID:     r.Header.Get("X-IG-App-ID"),
		Body:      body,
	})
}

func (s *insFixtureState) findReq(method, path string) (insRecordedReq, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.reqs {
		if r.Method == method && r.Path == path {
			return r, true
		}
	}
	return insRecordedReq{}, false
}

func newInsFixtureServer(t *testing.T, state *insFixtureState) *httptest.Server {
	t.Helper()
	if state == nil {
		state = &insFixtureState{}
	}

	const (
		carouselCode = "DC1carousel"
		reelCode     = "DC2reelVid1"
		gqlOnlyCode  = "DC3gqlOnly1"
		embedCode    = "DC4embedOn1"
		savedCode    = "DC5savedIt1"
		followCode   = "DC6followT1"
		authorPK     = "1001"
	)
	carouselPK := insShortcodeToPK(carouselCode)
	reelPK := insShortcodeToPK(reelCode)
	savedPK := insShortcodeToPK(savedCode)
	followPK := insShortcodeToPK(followCode)

	carouselRestMedia := map[string]any{
		"pk":               carouselPK,
		"code":             carouselCode,
		"media_type":       8,
		"taken_at":         1797400000,
		"like_count":       4210,
		"comment_count":    88,
		"has_liked":        false,
		"has_viewer_saved": false,
		"caption":          map[string]any{"text": "Sunset over the Alps #photography #travel @natgeo"},
		"location":         map[string]any{"name": "Zermatt, Switzerland"},
		"user": map[string]any{
			"pk":              authorPK,
			"username":        "natgeo",
			"full_name":       "National Geographic",
			"profile_pic_url": "https://scontent.cdninstagram.com/avatar/natgeo.jpg",
		},
		"image_versions2": map[string]any{
			"candidates": []map[string]any{
				{"url": "https://scontent.cdninstagram.com/p/carousel-cover.jpg", "width": 1080, "height": 1350},
			},
		},
		"carousel_media": []map[string]any{
			{
				"media_type": 1,
				"image_versions2": map[string]any{
					"candidates": []map[string]any{
						{"url": "https://scontent.cdninstagram.com/p/carousel-1-low.jpg", "width": 640, "height": 800},
						{"url": "https://scontent.cdninstagram.com/p/carousel-1-hd.jpg", "width": 1080, "height": 1350},
					},
				},
			},
			{
				"media_type": 1,
				"image_versions2": map[string]any{
					"candidates": []map[string]any{
						{"url": "https://scontent.cdninstagram.com/p/carousel-2-hd.jpg", "width": 1080, "height": 1350},
					},
				},
			},
		},
	}

	reelRestMedia := map[string]any{
		"pk":               reelPK,
		"code":             reelCode,
		"media_type":       2,
		"taken_at":         1797450000,
		"like_count":       98200,
		"comment_count":    340,
		"video_duration":   28.5,
		"caption":          map[string]any{"text": "Aurora timelapse reel #nature"},
		"user": map[string]any{
			"pk":              authorPK,
			"username":        "natgeo",
			"full_name":       "National Geographic",
			"profile_pic_url": "https://scontent.cdninstagram.com/avatar/natgeo.jpg",
		},
		"image_versions2": map[string]any{
			"candidates": []map[string]any{
				{"url": "https://scontent.cdninstagram.com/p/reel-cover.jpg", "width": 1080, "height": 1920},
			},
		},
		"video_versions": []map[string]any{
			{"url": "https://scontent.cdninstagram.com/v/reel-720.mp4", "width": 720, "height": 1280},
			{"url": "https://scontent.cdninstagram.com/v/reel-1080-main.mp4", "width": 1080, "height": 1920},
			{"url": "https://scontent.cdninstagram.com/v/reel-1080-backup.mp4", "width": 1080, "height": 1920},
		},
	}

	savedRestMedia := map[string]any{
		"pk":               savedPK,
		"code":             savedCode,
		"media_type":       1,
		"like_count":       512,
		"has_viewer_saved": true,
		"caption":          map[string]any{"text": "Saved photo note"},
		"user": map[string]any{
			"pk":       "2002",
			"username": "nasa",
			"full_name": "NASA",
		},
		"image_versions2": map[string]any{
			"candidates": []map[string]any{
				{"url": "https://scontent.cdninstagram.com/p/saved-1.jpg", "width": 1080, "height": 1080},
			},
		},
	}

	followRestMedia := map[string]any{
		"pk":         followPK,
		"code":       followCode,
		"media_type": 1,
		"like_count": 777,
		"caption":    map[string]any{"text": "Following timeline post"},
		"user": map[string]any{
			"pk":       authorPK,
			"username": "natgeo",
			"full_name": "National Geographic",
		},
		"image_versions2": map[string]any{
			"candidates": []map[string]any{
				{"url": "https://scontent.cdninstagram.com/p/follow-1.jpg", "width": 1080, "height": 1080},
			},
		},
	}

	gqlCarouselNode := map[string]any{
		"__typename": "GraphSidecar",
		"id":         carouselPK,
		"shortcode":  carouselCode,
		"dimensions": map[string]any{"width": 1080, "height": 1350},
		"display_url": "https://scontent.cdninstagram.com/p/carousel-cover.jpg",
		"edge_media_to_caption": map[string]any{
			"edges": []map[string]any{
				{"node": map[string]any{"text": "Sunset over the Alps #photography #travel @natgeo"}},
			},
		},
		"edge_media_preview_like": map[string]any{"count": 4210},
		"edge_media_to_parent_comment": map[string]any{
			"count": 88,
			"edges": []map[string]any{
				{
					"node": map[string]any{
						"id":         "gql_c1",
						"text":       "Guest fallback comment",
						"created_at": 1797400100,
						"owner": map[string]any{
							"id":              "3003",
							"username":        "traveler",
							"profile_pic_url": "https://scontent.cdninstagram.com/avatar/traveler.jpg",
						},
					},
				},
			},
		},
		"owner": map[string]any{
			"id":              authorPK,
			"username":        "natgeo",
			"full_name":       "National Geographic",
			"profile_pic_url": "https://scontent.cdninstagram.com/avatar/natgeo.jpg",
		},
		"edge_sidecar_to_children": map[string]any{
			"edges": []map[string]any{
				{
					"node": map[string]any{
						"__typename":  "GraphImage",
						"display_url": "https://scontent.cdninstagram.com/p/carousel-1-hd.jpg",
						"dimensions":  map[string]any{"width": 1080, "height": 1350},
					},
				},
				{
					"node": map[string]any{
						"__typename":  "GraphImage",
						"display_url": "https://scontent.cdninstagram.com/p/carousel-2-hd.jpg",
						"dimensions":  map[string]any{"width": 1080, "height": 1350},
					},
				},
			},
		},
	}

	gqlReelNode := map[string]any{
		"__typename":     "GraphVideo",
		"id":             reelPK,
		"shortcode":      reelCode,
		"is_video":       true,
		"video_duration": 28.5,
		"dimensions":     map[string]any{"width": 1080, "height": 1920},
		"display_url":    "https://scontent.cdninstagram.com/p/reel-cover.jpg",
		"video_versions": []map[string]any{
			{"url": "https://scontent.cdninstagram.com/v/reel-720.mp4", "width": 720, "height": 1280},
			{"url": "https://scontent.cdninstagram.com/v/reel-1080-main.mp4", "width": 1080, "height": 1920},
			{"url": "https://scontent.cdninstagram.com/v/reel-1080-backup.mp4", "width": 1080, "height": 1920},
		},
		"edge_media_to_caption": map[string]any{
			"edges": []map[string]any{
				{"node": map[string]any{"text": "Aurora timelapse reel #nature"}},
			},
		},
		"edge_media_preview_like": map[string]any{"count": 98200},
		"owner": map[string]any{
			"id":              authorPK,
			"username":        "natgeo",
			"full_name":       "National Geographic",
			"profile_pic_url": "https://scontent.cdninstagram.com/avatar/natgeo.jpg",
		},
	}

	gqlOnlyNode := map[string]any{
		"__typename":  "GraphImage",
		"id":          insShortcodeToPK(gqlOnlyCode),
		"shortcode":   gqlOnlyCode,
		"dimensions":  map[string]any{"width": 1080, "height": 1080},
		"display_url": "https://scontent.cdninstagram.com/p/gql-only.jpg",
		"edge_media_to_caption": map[string]any{
			"edges": []map[string]any{
				{"node": map[string]any{"text": "GraphQL guest fallback photo"}},
			},
		},
		"edge_media_preview_like": map[string]any{"count": 321},
		"edge_media_to_parent_comment": map[string]any{
			"count": 1,
			"edges": []map[string]any{
				{
					"node": map[string]any{
						"id":         "gql_only_c1",
						"text":       "Nice shot via GraphQL",
						"created_at": 1797400200,
						"owner":      map[string]any{"id": "4004", "username": "viewer"},
					},
				},
			},
		},
		"owner": map[string]any{
			"id":        authorPK,
			"username":  "natgeo",
			"full_name": "National Geographic",
		},
	}

	hasSession := func(r *http.Request) bool {
		c, err := r.Cookie("sessionid")
		return err == nil && strings.TrimSpace(c.Value) != ""
	}

	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var bodyBuf bytes.Buffer
		_, _ = bodyBuf.ReadFrom(r.Body)
		state.record(r, bodyBuf.String())

		path := r.URL.Path
		signedIn := hasSession(r)

		switch {
		case path == "/api/v1/users/web_profile_info/":
			username := r.URL.Query().Get("username")
			if username == "" {
				username = "natgeo"
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"user": map[string]any{
						"id":                 authorPK,
						"username":           username,
						"full_name":          "National Geographic",
						"biography":          "Stories from around the globe.",
						"profile_pic_url_hd": "https://scontent.cdninstagram.com/avatar/natgeo-hd.jpg",
						"edge_follow":        map[string]any{"count": 165},
						"edge_followed_by":   map[string]any{"count": 280000000},
						"followed_by_viewer": signedIn,
						"edge_owner_to_timeline_media": map[string]any{
							"page_info": map[string]any{"has_next_page": false, "end_cursor": ""},
							"edges": []map[string]any{
								{"node": gqlCarouselNode},
								{"node": gqlReelNode},
							},
						},
					},
				},
			})

		case path == "/api/v1/accounts/current_user/":
			if !signedIn {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"message":"login_required","require_login":true,"status":"fail"}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("x-ig-set-www-claim", "hmac.AR_TEST_CLAIM")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"user": map[string]any{
					"pk":        "9001",
					"username":  "ig_tester",
					"full_name": "IG Tester",
				},
			})

		case path == "/api/v1/discover/web/explore_grid/":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"sectional_items": []map[string]any{
					{
						"layout_content": map[string]any{
							"medias": []map[string]any{
								{"media": carouselRestMedia},
								{"media": reelRestMedia},
							},
						},
					},
				},
				"more_available": false,
			})

		case path == "/api/v1/feed/timeline/":
			if !signedIn {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"message":"login_required","require_login":true,"status":"fail"}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"feed_items": []map[string]any{
					{"media_or_ad": followRestMedia},
				},
				"more_available": false,
			})

		case path == "/api/v1/clips/home/":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{
					{"media": reelRestMedia},
				},
				"paging_info": map[string]any{"more_available": false},
			})

		case path == "/api/v1/feed/saved/posts/":
			if !signedIn {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"message":"login_required","require_login":true,"status":"fail"}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{
					{"media": savedRestMedia},
				},
				"more_available": false,
			})

		case path == "/api/v1/feed/user/natgeo/username/" || path == "/api/v1/feed/user/"+authorPK+"/":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items":          []map[string]any{carouselRestMedia, reelRestMedia},
				"more_available": false,
			})

		case path == "/api/v1/media/"+carouselPK+"/info/":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []map[string]any{carouselRestMedia}})

		case path == "/api/v1/media/"+reelPK+"/info/":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []map[string]any{reelRestMedia}})

		case path == "/graphql/query":
			var vars struct {
				Shortcode string `json:"shortcode"`
			}
			_ = json.Unmarshal([]byte(r.URL.Query().Get("variables")), &vars)
			state.mu.Lock()
			failGQL := state.gqlFailCodes[vars.Shortcode]
			state.mu.Unlock()
			if failGQL || vars.Shortcode == embedCode {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"message":"login_required","require_login":true,"status":"fail"}`))
				return
			}
			var node any
			switch vars.Shortcode {
			case carouselCode:
				node = gqlCarouselNode
			case reelCode:
				node = gqlReelNode
			case gqlOnlyCode:
				node = gqlOnlyNode
			default:
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{"xdt_shortcode_media": node},
			})

		case path == "/p/"+embedCode+"/embed/captioned/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<!doctype html><html><body>
				<a class="UsernameText">embed_author</a>
				<img class="EmbeddedMediaImage" src="https://scontent.cdninstagram.com/p/embed-photo.jpg" />
				<div class="Caption">Embed fallback caption #alps</div>
			</body></html>`))

		case path == "/api/v1/media/"+carouselPK+"/comments/" || path == "/api/v1/media/"+gqlOnlyCode+"/comments/":
			if !signedIn {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"message":"login_required","require_login":true,"status":"fail"}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"comments": []map[string]any{
					{
						"pk":                  "cm_root_1",
						"text":                "Stunning view! @natgeo",
						"created_at_utc":      1797401000,
						"comment_like_count":  15,
						"child_comment_count": 2,
						"user": map[string]any{
							"pk":              "5001",
							"username":        "alice",
							"full_name":       "Alice",
							"profile_pic_url": "https://scontent.cdninstagram.com/avatar/alice.jpg",
						},
					},
				},
				"next_min_id":       "next_cm_cursor",
				"has_more_comments": true,
			})

		case path == "/api/v1/media/"+carouselPK+"/comments/cm_root_1/child_comments/":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"child_comments": []map[string]any{
					{
						"pk":                 "cm_child_1",
						"text":               "Totally agree!",
						"created_at_utc":     1797402000,
						"comment_like_count": 3,
						"user": map[string]any{
							"pk":        "5002",
							"username":  "bob",
							"full_name": "Bob",
						},
					},
				},
				"has_more_tail_child_comments": false,
			})

		case path == "/api/v1/web/comments/"+carouselPK+"/add/":
			if !signedIn {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"message":"login_required","require_login":true,"status":"fail"}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"comment": map[string]any{
					"pk":             "cm_new_99",
					"text":           "Posted from MyIns",
					"created_at_utc": 1797403000,
					"user": map[string]any{
						"pk":        "9001",
						"username":  "ig_tester",
						"full_name": "IG Tester",
					},
				},
			})

		case path == "/api/v1/web/likes/"+carouselPK+"/like/" ||
			path == "/api/v1/web/likes/"+carouselPK+"/unlike/" ||
			path == "/api/v1/web/save/"+carouselPK+"/save/" ||
			path == "/api/v1/web/save/"+carouselPK+"/unsave/" ||
			path == "/api/v1/friendships/create/"+authorPK+"/" ||
			path == "/api/v1/friendships/destroy/"+authorPK+"/":
			if !signedIn {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"message":"login_required","require_login":true,"status":"fail"}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"ok"}`))

		case path == "/api/v1/web/search/topsearch/":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"users":    []map[string]any{{"user": map[string]any{"username": "natgeo", "full_name": "National Geographic"}}},
				"hashtags": []map[string]any{{"hashtag": map[string]any{"name": "photography", "search_result_subtitle": "1B posts"}}},
			})

		default:
			http.NotFound(w, r)
		}
	}))
}

func installInsPlugin(t *testing.T) (*Registry, Bundle) {
	t.Helper()
	reg, err := NewRegistry(RegistryOptions{
		PluginsDir: filepath.Join(t.TempDir(), "plugins"),
		ProfileDir: filepath.Join(t.TempDir(), "profile"),
	})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	bundle, ok := BuiltinBundle("ins")
	if !ok {
		reg.Close()
		t.Fatal("BuiltinBundle(ins) returned false")
	}
	if _, preMounted := reg.Manifest("ins"); preMounted {
		reg.Close()
		t.Fatal("ins must not be pre-mounted before reg.Install")
	}
	if _, err := reg.Install(bundle); err != nil {
		reg.Close()
		t.Fatalf("Install(ins): %v", err)
	}
	return reg, bundle
}

func TestInsPluginSeedManifestAndMatchOpen(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	var foundSeed *MarketItem
	for _, it := range SeedMarketItems() {
		if it.ID == "ins" {
			cp := it
			foundSeed = &cp
			break
		}
	}
	if foundSeed == nil {
		t.Fatal("SeedMarketItems missing official ins plugin")
	}
	if foundSeed.Name != "MyIns" || foundSeed.Label != "Instagram" || foundSeed.Group != GroupVideoCommunity || !foundSeed.Official {
		t.Fatalf("unexpected ins SeedMarketItem: %+v", *foundSeed)
	}
	if len(foundSeed.IconPNG) == 0 {
		t.Fatal("ins SeedMarketItem IconPNG is empty")
	}
	img, _, err := image.Decode(bytes.NewReader(foundSeed.IconPNG))
	if err != nil {
		t.Fatalf("ins icon PNG failed to decode: %v", err)
	}
	if img.Bounds().Dx() != 128 || img.Bounds().Dy() != 128 {
		t.Fatalf("ins icon size = %dx%d, want 128x128", img.Bounds().Dx(), img.Bounds().Dy())
	}

	reg, bundle := installInsPlugin(t)
	defer reg.Close()

	for _, wantFile := range []string{"plugin.ts", "api.ts", "icon.svg", "icon.png"} {
		if _, ok := bundle.Files[wantFile]; !ok {
			t.Fatalf("ins bundle missing %s", wantFile)
		}
	}

	m, ok := reg.Manifest("ins")
	if !ok {
		t.Fatal("ins manifest missing after install")
	}
	if m.IsAudio() {
		t.Fatal("ins manifest must not be audio")
	}
	if m.Layout != LayoutWaterfall {
		t.Fatalf("ins Layout = %q, want %q", m.Layout, LayoutWaterfall)
	}
	if m.EffectiveGroup() != GroupVideoCommunity {
		t.Fatalf("ins Group = %q, want %q", m.EffectiveGroup(), GroupVideoCommunity)
	}
	if m.HasCapability(CapWebLogin) {
		t.Fatal("ins must not declare web_login capability")
	}

	openCases := []struct {
		input      string
		wantItemID string
		wantOK     bool
	}{
		{"https://www.instagram.com/p/DC1a2b3c4d5/?igsh=xyz", "DC1a2b3c4d5", true},
		{"https://www.instagram.com/p/09_abcDEF12/", "09_abcDEF12", true},
		{"https://www.instagram.com/reel/DC1a2b3c4d5/", "DC1a2b3c4d5", true},
		{"https://www.instagram.com/natgeo/p/DC1a2b3c4d5/", "DC1a2b3c4d5", true},
		{"https://instagr.am/p/DC1a2b3c4d5/", "DC1a2b3c4d5", true},
		{"https://www.instagram.com/natgeo/", "", false},
	}
	for _, tc := range openCases {
		gotID, _, _, gotOK := m.MatchOpen(tc.input)
		if gotOK != tc.wantOK || gotID != tc.wantItemID {
			t.Errorf("MatchOpen(%q) = (itemID=%q, ok=%v), want (itemID=%q, ok=%v)",
				tc.input, gotID, gotOK, tc.wantItemID, tc.wantOK)
		}
	}
}

func TestInsPluginVerifyAndEndToEndContract(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	state := &insFixtureState{}
	srv := newInsFixtureServer(t, state)
	defer srv.Close()

	reg, _ := installInsPlugin(t)
	defer reg.Close()

	inst, err := reg.NewInstance("ins", RuntimeConfig{
		BaseURL:    srv.URL,
		ProfileDir: t.TempDir(),
		Direct:     true,
	})
	if err != nil {
		t.Fatalf("NewInstance(ins): %v", err)
	}
	defer inst.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	rep := Verify(ctx, inst, true)
	if !rep.OK {
		t.Fatalf("Verify(ins) failed: %+v", rep)
	}

	guestChs, err := inst.Channels(ctx)
	if err != nil {
		t.Fatalf("guest Channels: %v", err)
	}
	var sawExplore, sawVideo, sawMe bool
	for _, ch := range guestChs {
		switch ch.ID {
		case "explore":
			sawExplore = true
		case "video":
			sawVideo = true
		case "me":
			sawMe = true
		}
	}
	if !sawExplore || !sawVideo || sawMe {
		t.Fatalf("unexpected guest channels: %+v", guestChs)
	}

	expPage, err := inst.BrowseCatalog(ctx, BrowseQuery{
		Kind:    "explore",
		Filters: map[string]string{"category": "recommend"},
		Page:    1,
		Limit:   12,
	})
	if err != nil || len(expPage.Cards) < 2 {
		t.Fatalf("guest explore BrowseCatalog = %d cards, err=%v", len(expPage.Cards), err)
	}

	reelsPage, err := inst.BrowseCatalog(ctx, BrowseQuery{Kind: "video", Page: 1, Limit: 12})
	if err != nil || len(reelsPage.Cards) == 0 {
		t.Fatalf("guest video BrowseCatalog = %+v, err=%v", reelsPage.Cards, err)
	}
	for _, c := range reelsPage.Cards {
		if !c.Playable {
			t.Fatalf("Reels card %q is not playable", c.ID)
		}
	}

	atPage, err := inst.BrowseCatalog(ctx, BrowseQuery{Query: "@natgeo", Page: 1, Limit: 12})
	if err != nil || len(atPage.Cards) == 0 {
		t.Fatalf("guest @natgeo BrowseCatalog = %+v, err=%v", atPage.Cards, err)
	}

	if _, err := inst.BrowseCatalog(ctx, BrowseQuery{
		Kind:    "explore",
		Filters: map[string]string{"category": "following"},
		Page:    1,
	}); err == nil {
		t.Fatal("guest following feed should fail with login prompt")
	}

	carDet, err := inst.Detail(ctx, "ins:DC1carousel")
	if err != nil {
		t.Fatalf("Detail(carousel): %v", err)
	}
	if carDet.Card.ContentKind != ContentKindGallery {
		t.Fatalf("carousel ContentKind = %q, want %q", carDet.Card.ContentKind, ContentKindGallery)
	}
	if len(carDet.Images) < 2 {
		t.Fatalf("carousel images = %d, want >= 2", len(carDet.Images))
	}
	if carDet.Social == nil || carDet.Social.AuthorName != "National Geographic" || carDet.Social.Likes != 4210 {
		t.Fatalf("carousel Social = %+v", carDet.Social)
	}

	reelDet, err := inst.Detail(ctx, "ins:DC2reelVid1")
	if err != nil {
		t.Fatalf("Detail(reel): %v", err)
	}
	if !reelDet.Card.Playable {
		t.Fatalf("reel Detail Card.Playable = false")
	}
	eps, err := inst.AllEpisodes(ctx, "ins:DC2reelVid1")
	if err != nil || len(eps) != 1 {
		t.Fatalf("AllEpisodes(reel) = %+v, err=%v", eps, err)
	}
	stream, err := inst.ResolvePlayable(ctx, eps[0].Token, "")
	if err != nil {
		t.Fatalf("ResolvePlayable(reel): %v", err)
	}
	if stream.URLKind != "mp4" || stream.Headers["Referer"] != "https://www.instagram.com/" {
		t.Fatalf("unexpected Reel stream metadata: urlKind=%q headers=%+v", stream.URLKind, stream.Headers)
	}
	var saw1080, saw720, sawBackup bool
	for _, ln := range stream.Lines {
		if ln.Quality == "1080p" {
			saw1080 = true
			if len(ln.BackupURLs) > 0 {
				sawBackup = true
			}
		}
		if ln.Quality == "720p" {
			saw720 = true
		}
	}
	if !saw1080 || !saw720 || !sawBackup {
		t.Fatalf("expected 1080p (with backup) and 720p lines, got %+v", stream.Lines)
	}
	if !strings.Contains(stream.StreamURL, "1080") {
		t.Fatalf("default stream should pick highest quality (1080p), got %q", stream.StreamURL)
	}

	gqlDet, err := inst.Detail(ctx, "DC3gqlOnly1")
	if err != nil {
		t.Fatalf("Detail(gql fallback): %v", err)
	}
	if len(gqlDet.Images) != 1 || gqlDet.Images[0].URL != "https://scontent.cdninstagram.com/p/gql-only.jpg" {
		t.Fatalf("unexpected gql fallback detail: %+v", gqlDet)
	}
	cmInst, ok := inst.(Commenter)
	if !ok {
		t.Fatal("ins instance does not implement Commenter")
	}
	gqlComments, err := cmInst.Comments(ctx, "ins:DC3gqlOnly1", "", "", "")
	if err != nil || len(gqlComments.Comments) != 1 || gqlComments.Comments[0].Text != "Nice shot via GraphQL" {
		t.Fatalf("guest GraphQL comment fallback = %+v, err=%v", gqlComments, err)
	}

	embedDet, err := inst.Detail(ctx, "DC4embedOn1")
	if err != nil {
		t.Fatalf("Detail(embed fallback): %v", err)
	}
	if len(embedDet.Images) != 1 || embedDet.Images[0].URL != "https://scontent.cdninstagram.com/p/embed-photo.jpg" {
		t.Fatalf("unexpected embed fallback detail: %+v", embedDet)
	}

	if err := inst.ImportCookie("csrftoken=only_csrf; ds_user_id=9001"); err == nil {
		t.Fatal("ImportCookie without sessionid should return error")
	}

	curlCookie := `curl 'https://www.instagram.com/api/v1/feed/timeline/' -H 'Cookie: sessionid=sess_curl_1; csrftoken=csrf_curl_1; ds_user_id=9001'`
	if err := inst.ImportCookie(curlCookie); err != nil {
		t.Fatalf("ImportCookie(cURL): %v", err)
	}
	jsonCookie := `[{"name":"sessionid","value":"sess_json_2"},{"name":"csrftoken","value":"csrf_json_2"},{"name":"ds_user_id","value":"9001"}]`
	if err := inst.ImportCookie(jsonCookie); err != nil {
		t.Fatalf("ImportCookie(JSON): %v", err)
	}
	const wantCSRF = "csrf_raw_3"
	if err := inst.ImportCookie("Cookie: sessionid=sess_raw_3; csrftoken=" + wantCSRF + "; ds_user_id=9001"); err != nil {
		t.Fatalf("ImportCookie(Cookie header): %v", err)
	}

	auth, err := inst.AuthStatus(ctx)
	if err != nil || !auth.SignedIn || auth.UserID != "9001" || auth.Nickname != "ig_tester" {
		t.Fatalf("AuthStatus signed in = %+v, err=%v", auth, err)
	}

	signedChs, err := inst.Channels(ctx)
	if err != nil {
		t.Fatalf("signed-in Channels: %v", err)
	}
	var meCh *ChannelSpec
	for i := range signedChs {
		if signedChs[i].ID == "me" {
			meCh = &signedChs[i]
			break
		}
	}
	if meCh == nil || len(meCh.Filters) == 0 {
		t.Fatalf("signed-in Channels missing me with tab filters: %+v", signedChs)
	}
	tabs := map[string]bool{}
	for _, opt := range meCh.Filters[0].Options {
		tabs[opt.Value] = true
	}
	for _, wantTab := range []string{"posts", "saved", "liked"} {
		if !tabs[wantTab] {
			t.Fatalf("me channel missing tab %q: %+v", wantTab, meCh.Filters[0].Options)
		}
	}

	followPage, err := inst.BrowseCatalog(ctx, BrowseQuery{
		Kind:    "explore",
		Filters: map[string]string{"category": "following"},
		Page:    1,
	})
	if err != nil || len(followPage.Cards) != 1 || followPage.Cards[0].ID != "ins:DC6followT1" {
		t.Fatalf("following timeline = %+v, err=%v", followPage.Cards, err)
	}

	savedPage, err := inst.BrowseCatalog(ctx, BrowseQuery{
		Kind:    "me",
		Filters: map[string]string{"tab": "saved"},
		Page:    1,
	})
	if err != nil || len(savedPage.Cards) != 1 || savedPage.Cards[0].ID != "ins:DC5savedIt1" {
		t.Fatalf("me saved posts = %+v, err=%v", savedPage.Cards, err)
	}

	authorPage, err := inst.BrowseCatalog(ctx, BrowseQuery{
		Filters: map[string]string{"list": "user:natgeo:1001"},
		Page:    1,
	})
	if err != nil || len(authorPage.Cards) < 2 {
		t.Fatalf("user:natgeo:1001 feed = %+v, err=%v", authorPage.Cards, err)
	}

	profInst, ok := inst.(Profiler)
	if !ok {
		t.Fatal("ins instance does not implement Profiler")
	}
	prof, err := profInst.UserProfile(ctx, "natgeo")
	if err != nil {
		t.Fatalf("UserProfile(natgeo): %v", err)
	}
	if prof.Name != "National Geographic" || prof.RedID != "@natgeo" || prof.Fans != 280000000 {
		t.Fatalf("unexpected UserProfile: %+v", prof)
	}

	cPage, err := cmInst.Comments(ctx, "ins:DC1carousel", "", "", "")
	if err != nil || len(cPage.Comments) != 1 || cPage.Comments[0].ID != "cm_root_1" || !cPage.HasMore {
		t.Fatalf("signed-in root Comments = %+v, err=%v", cPage, err)
	}
	subPage, err := cmInst.Comments(ctx, "ins:DC1carousel", "", "cm_root_1", "")
	if err != nil || len(subPage.Replies) != 1 || subPage.Replies[0].ID != "cm_child_1" {
		t.Fatalf("signed-in child Comments = %+v, err=%v", subPage, err)
	}
	poster, ok := inst.(CommentPoster)
	if !ok {
		t.Fatal("ins instance does not implement CommentPoster")
	}
	posted, err := poster.PostComment(ctx, CommentPostInput{WorkID: "ins:DC1carousel", Text: "Posted from MyIns"})
	if err != nil || posted.ID != "cm_new_99" {
		t.Fatalf("PostComment = %+v, err=%v", posted, err)
	}

	inter, ok := inst.(Interactor)
	if !ok {
		t.Fatal("ins instance does not implement Interactor")
	}
	if err := inter.Interact(ctx, "ins:DC1carousel", InteractLike, true); err != nil {
		t.Fatalf("Interact(like): %v", err)
	}
	if err := inter.Interact(ctx, "ins:DC1carousel", InteractCollect, true); err != nil {
		t.Fatalf("Interact(collect): %v", err)
	}
	if err := inter.Interact(ctx, "ins:DC1carousel", InteractFollow, true); err != nil {
		t.Fatalf("Interact(follow): %v", err)
	}

	carouselPK := insShortcodeToPK("DC1carousel")
	for _, wantPath := range []string{
		"/api/v1/web/likes/" + carouselPK + "/like/",
		"/api/v1/web/save/" + carouselPK + "/save/",
		"/api/v1/friendships/create/1001/",
	} {
		req, found := state.findReq(http.MethodPost, wantPath)
		if !found {
			t.Fatalf("mock server did not receive POST %s", wantPath)
		}
		if req.CSRFToken != wantCSRF {
			t.Errorf("POST %s X-CSRFToken = %q, want %q", wantPath, req.CSRFToken, wantCSRF)
		}
		if req.AppID != "936619743392459" {
			t.Errorf("POST %s X-IG-App-ID = %q, want 936619743392459", wantPath, req.AppID)
		}
	}

	if err := inst.Logout(ctx); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	afterAuth, err := inst.AuthStatus(ctx)
	if err != nil || afterAuth.SignedIn {
		t.Fatalf("AuthStatus after Logout = %+v, err=%v", afterAuth, err)
	}
	afterChs, err := inst.Channels(ctx)
	if err != nil {
		t.Fatalf("Channels after Logout: %v", err)
	}
	for _, ch := range afterChs {
		if ch.ID == "me" {
			t.Fatalf("me channel still present after Logout: %+v", afterChs)
		}
	}
}

func TestInsPluginProxyPolicyAndDefaultDirect(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	reg, _ := installInsPlugin(t)
	defer reg.Close()

	m, ok := reg.Manifest("ins")
	if !ok {
		t.Fatal("ins manifest missing after install")
	}
	if m.Network.ProxyPolicy != "proxy" {
		t.Fatalf("ins Network.ProxyPolicy = %q, want %q", m.Network.ProxyPolicy, "proxy")
	}
	if defaultDirectForManifest(m, "") {
		t.Fatal("defaultDirectForManifest(ins, \"\") = true, want false so OS system proxy is used")
	}
	if defaultDirectForManifest(m, "http://127.0.0.1:7890") {
		t.Fatal("defaultDirectForManifest(ins, proxyURL) = true, want false")
	}
	if defaultDirectForManifest(Manifest{Network: NetworkPolicy{ProxyPolicy: "system"}}, "") {
		t.Fatal("defaultDirectForManifest(system, \"\") = true, want false")
	}
	if !defaultDirectForManifest(Manifest{Network: NetworkPolicy{ProxyPolicy: "direct"}}, "http://127.0.0.1:7890") {
		t.Fatal("defaultDirectForManifest(direct, proxyURL) = false, want true")
	}
	if !defaultDirectForManifest(Manifest{}, "") {
		t.Fatal("defaultDirectForManifest(empty, \"\") = false, want true")
	}
}

func TestInsPluginDec2026SSRAuthAndRelayProtocol(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	const (
		ssrHomeCode     = "DC9ssrHome1"
		relayHome2Code  = "DC9relayHm2"
		exploreP1Code   = "DC9explPg1A"
		exploreP2Code   = "DC9explPg2B"
		reelRelayCode   = "DC9reelRly1"
		profilePostCode = "DC9profPst1"
		detailRelayCode = "DC9detRly1A"
	)
	ssrHomePK := insShortcodeToPK(ssrHomeCode)
	relayHome2PK := insShortcodeToPK(relayHome2Code)
	exploreP1PK := insShortcodeToPK(exploreP1Code)
	exploreP2PK := insShortcodeToPK(exploreP2Code)
	reelRelayPK := insShortcodeToPK(reelRelayCode)
	profilePostPK := insShortcodeToPK(profilePostCode)
	detailRelayPK := insShortcodeToPK(detailRelayCode)

	makePhoto := func(pk, code, caption, username, fullName string) map[string]any {
		return map[string]any{
			"pk":            pk,
			"code":          code,
			"media_type":    1,
			"taken_at":      1797500000,
			"like_count":    320,
			"comment_count": 12,
			"caption":       map[string]any{"text": caption},
			"user": map[string]any{
				"pk":              "1001",
				"username":        username,
				"full_name":       fullName,
				"profile_pic_url": "https://scontent.cdninstagram.com/avatar/" + username + ".jpg",
			},
			"image_versions2": map[string]any{
				"candidates": []map[string]any{
					{"url": "https://scontent.cdninstagram.com/p/" + code + ".jpg", "width": 1080, "height": 1350},
				},
			},
		}
	}

	makeReel := func(pk, code, caption string) map[string]any {
		return map[string]any{
			"pk":             pk,
			"code":           code,
			"media_type":     2,
			"taken_at":       1797500100,
			"like_count":     4100,
			"comment_count":  65,
			"video_duration": 18.0,
			"caption":        map[string]any{"text": caption},
			"user": map[string]any{
				"pk":              "1001",
				"username":        "natgeo",
				"full_name":       "National Geographic",
				"profile_pic_url": "https://scontent.cdninstagram.com/avatar/natgeo.jpg",
			},
			"image_versions2": map[string]any{
				"candidates": []map[string]any{
					{"url": "https://scontent.cdninstagram.com/p/" + code + ".jpg", "width": 1080, "height": 1920},
				},
			},
			"video_versions": []map[string]any{
				{"url": "https://scontent.cdninstagram.com/v/" + code + "-1080.mp4", "width": 1080, "height": 1920},
			},
		}
	}

	var (
		mu              sync.Mutex
		relayDocHits    = map[string]int{}
		exploreMaxIDs   []string
		timelineAfter   string
		likeMediaID     string
		saveMediaID     string
		relayMissingLSD bool
	)

	writeRelayJSON := func(w http.ResponseWriter, payload any) {
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Errorf("marshal relay payload: %v", err)
			http.Error(w, "marshal error", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write([]byte("for (;;);"))
		_, _ = w.Write(raw)
	}

	writeSPAShell := func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`<!DOCTYPE html><html><body>SPA shell</body></html>`))
	}

	ssrConnRaw, err := json.Marshal(map[string]any{
		"edges": []map[string]any{
			{"node": map[string]any{"media": makePhoto(ssrHomePK, ssrHomeCode, "SSR home post #photography @natgeo", "natgeo", "National Geographic")}},
		},
		"page_info": map[string]any{
			"has_next_page": true,
			"end_cursor":    "tl_cur_2",
		},
	})
	if err != nil {
		t.Fatalf("marshal ssrConn: %v", err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, ckErr := r.Cookie("sessionid")
		signedIn := ckErr == nil && strings.TrimSpace(c.Value) != ""
		path := r.URL.Path

		switch {
		case path == "/":
			viewer := `{"user":null}`
			if signedIn {
				viewer = `{"user":{"id":"52103","username":"ig_modern","full_name":"Modern User"}}`
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(
				`<!DOCTYPE html><html><body><script>` +
					`["LSD",[],{"token":"lsd_tok_1"}],` +
					`["DTSGInitialData",[],{"token":"dtsg_tok_1"}],` +
					`{"xdt_viewer":` + viewer + `,"xdt_api__v1__feed__timeline__connection":` + string(ssrConnRaw) + `}` +
					`</script></body></html>`,
			))

		case path == "/natgeo/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<!DOCTYPE html><html><body><script>{"profile_id":"1001"}</script></body></html>`))

		case path == "/ig_modern/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<!DOCTYPE html><html><body><script>{"profile_id":"52103"}</script></body></html>`))

		case path == "/api/v1/accounts/current_user/",
			path == "/api/v1/feed/timeline/",
			path == "/api/v1/clips/home/",
			path == "/api/v1/discover/web/explore_grid/",
			path == "/api/v1/web/search/topsearch/",
			path == "/api/v1/users/web_profile_info/",
			strings.HasPrefix(path, "/api/v1/web/likes/"),
			strings.HasPrefix(path, "/api/v1/web/save/"),
			strings.HasPrefix(path, "/api/v1/media/"),
			strings.HasPrefix(path, "/api/v1/feed/user/"),
			strings.HasPrefix(path, "/api/v1/users/"):
			writeSPAShell(w)

		case path == "/api/v1/discover/topical_explore/":
			maxID := r.URL.Query().Get("max_id")
			mu.Lock()
			exploreMaxIDs = append(exploreMaxIDs, maxID)
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			if maxID == "exp_cur_2" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"sectional_items": []map[string]any{
						{
							"layout_content": map[string]any{
								"medias": []map[string]any{
									{"media": makePhoto(exploreP2PK, exploreP2Code, "Explore page 2", "natgeo", "National Geographic")},
								},
							},
						},
					},
					"more_available": false,
				})
				return
			}
			if maxID != "" {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"status":"fail","message":"unexpected max_id"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"sectional_items": []map[string]any{
					{
						"layout_content": map[string]any{
							"medias": []map[string]any{
								{"media": makePhoto(exploreP1PK, exploreP1Code, "Explore page 1", "natgeo", "National Geographic")},
							},
						},
					},
				},
				"more_available": true,
				"next_max_id":    0,
				"max_id":         "exp_cur_2",
			})

		case path == "/graphql/query" && r.Method == http.MethodPost:
			if err := r.ParseForm(); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			docID := r.PostForm.Get("doc_id")
			if r.PostForm.Get("lsd") != "lsd_tok_1" || r.Header.Get("X-FB-LSD") != "lsd_tok_1" {
				mu.Lock()
				relayMissingLSD = true
				mu.Unlock()
			}
			var vars map[string]any
			_ = json.Unmarshal([]byte(r.PostForm.Get("variables")), &vars)

			mu.Lock()
			relayDocHits[docID]++
			mu.Unlock()

			switch docID {
			case "41037008622611514":
				after, _ := vars["after"].(string)
				mu.Lock()
				timelineAfter = after
				mu.Unlock()
				writeRelayJSON(w, map[string]any{
					"data": map[string]any{
						"xdt_api__v1__feed__timeline__connection": map[string]any{
							"edges": []map[string]any{
								{"node": map[string]any{"media": makePhoto(relayHome2PK, relayHome2Code, "Relay home page 2", "natgeo", "National Geographic")}},
							},
							"page_info": map[string]any{
								"has_next_page": false,
								"end_cursor":    "",
							},
						},
					},
				})

			case "30141411642117599":
				writeRelayJSON(w, map[string]any{
					"data": map[string]any{
						"xdt_api__v1__clips__home__connection_v2": map[string]any{
							"edges": []map[string]any{
								{"node": map[string]any{"media": makeReel(reelRelayPK, reelRelayCode, "Relay reel video #nature")}},
							},
							"page_info": map[string]any{
								"has_next_page": false,
								"end_cursor":    "",
							},
						},
					},
				})

			case "29449724954648667":
				writeRelayJSON(w, map[string]any{
					"data": map[string]any{
						"xdt_api__v1__feed__user_timeline_graphql_connection": map[string]any{
							"edges": []map[string]any{
								{"node": makePhoto(profilePostPK, profilePostCode, "Profile tab relay post", "natgeo", "National Geographic")},
							},
							"page_info": map[string]any{
								"has_next_page": false,
								"end_cursor":    "",
							},
						},
					},
				})

			case "40560838120170065":
				writeRelayJSON(w, map[string]any{
					"data": map[string]any{
						"xdt_api__v1__fbsearch__topsearch_connection": map[string]any{
							"users": []map[string]any{
								{"user": map[string]any{"pk": "1001", "username": "natgeo", "full_name": "National Geographic"}},
							},
							"hashtags": []map[string]any{
								{"hashtag": map[string]any{"name": "photography", "search_result_subtitle": "1B posts"}},
							},
						},
					},
				})

			case "29442174885450179":
				idStr, _ := vars["id"].(string)
				if idStr == "52103" {
					writeRelayJSON(w, map[string]any{
						"data": map[string]any{
							"user": map[string]any{
								"pk":              "52103",
								"username":        "ig_modern",
								"full_name":       "Modern User",
								"biography":       "Modern profile bio",
								"media_count":     14,
								"follower_count":  88,
								"following_count": 22,
							},
						},
					})
					return
				}
				writeRelayJSON(w, map[string]any{
					"data": map[string]any{
						"user": map[string]any{
							"pk":              "1001",
							"username":        "natgeo",
							"full_name":       "National Geographic",
							"biography":       "Further exploration.",
							"media_count":     32000,
							"follower_count":  5000,
							"following_count": 120,
						},
					},
				})

			case "29484480264496033":
				writeRelayJSON(w, map[string]any{
					"data": map[string]any{
						"xdt_api__v1__media__shortcode__web_info": map[string]any{
							"items": []map[string]any{
								makePhoto(detailRelayPK, detailRelayCode, "Relay detail post #photography @natgeo", "natgeo", "National Geographic"),
							},
						},
					},
				})

			case "29239450962377927":
				input, _ := vars["input"].(map[string]any)
				mid, _ := input["media_id"].(string)
				mu.Lock()
				likeMediaID = mid
				mu.Unlock()
				writeRelayJSON(w, map[string]any{"data": map[string]any{"xdt_mark_media_like": map[string]any{"status": "ok"}}})

			case "27365486596441074":
				input, _ := vars["input"].(map[string]any)
				mid, _ := input["media_id"].(string)
				mu.Lock()
				saveMediaID = mid
				mu.Unlock()
				writeRelayJSON(w, map[string]any{"data": map[string]any{"xdt_save_media": map[string]any{"status": "ok"}}})

			default:
				http.NotFound(w, r)
			}

		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	reg, _ := installInsPlugin(t)
	defer reg.Close()

	inst, err := reg.NewInstance("ins", RuntimeConfig{
		BaseURL:    srv.URL,
		ProfileDir: t.TempDir(),
		Direct:     true,
	})
	if err != nil {
		t.Fatalf("NewInstance(ins): %v", err)
	}
	defer inst.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	guestAuth, err := inst.AuthStatus(ctx)
	if err != nil || guestAuth.SignedIn {
		t.Fatalf("guest AuthStatus = %+v, err=%v", guestAuth, err)
	}

	if err := inst.ImportCookie("sessionid=sess_dec2026; csrftoken=csrf_dec2026; ds_user_id=52103"); err != nil {
		t.Fatalf("ImportCookie: %v", err)
	}

	auth, err := inst.AuthStatus(ctx)
	if err != nil || !auth.SignedIn || auth.UserID != "52103" || auth.Nickname != "ig_modern" {
		t.Fatalf("signed-in SSR AuthStatus = %+v, err=%v", auth, err)
	}

	chs, err := inst.Channels(ctx)
	if err != nil {
		t.Fatalf("Channels: %v", err)
	}
	wantChs := []struct {
		id    string
		title string
	}{
		{"home", "首页"},
		{"explore", "探索"},
		{"video", "Reels"},
		{"me", "主页"},
	}
	if len(chs) != len(wantChs) {
		t.Fatalf("Channels count = %d, want %d: %+v", len(chs), len(wantChs), chs)
	}
	for i, w := range wantChs {
		if chs[i].ID != w.id || chs[i].Title != w.title {
			t.Fatalf("Channels[%d] = {%q, %q}, want {%q, %q}", i, chs[i].ID, chs[i].Title, w.id, w.title)
		}
	}

	home1, err := inst.BrowseCatalog(ctx, BrowseQuery{
		Kind:    "home",
		Filters: map[string]string{"feed": "for_you"},
		Page:    1,
	})
	if err != nil || len(home1.Cards) != 1 || home1.Cards[0].ID != "ins:"+ssrHomeCode || !home1.HasMore {
		t.Fatalf("home page 1 (SSR) = %+v, err=%v", home1, err)
	}

	home2, err := inst.BrowseCatalog(ctx, BrowseQuery{
		Kind:    "home",
		Filters: map[string]string{"feed": "for_you"},
		Page:    2,
	})
	if err != nil || len(home2.Cards) != 1 || home2.Cards[0].ID != "ins:"+relayHome2Code || home2.HasMore {
		t.Fatalf("home page 2 (Relay) = %+v, err=%v", home2, err)
	}

	exp1, err := inst.BrowseCatalog(ctx, BrowseQuery{
		Kind:    "explore",
		Filters: map[string]string{"category": "recommend"},
		Page:    1,
	})
	if err != nil || len(exp1.Cards) != 1 || exp1.Cards[0].ID != "ins:"+exploreP1Code || !exp1.HasMore {
		t.Fatalf("explore page 1 = %+v, err=%v", exp1, err)
	}

	exp2, err := inst.BrowseCatalog(ctx, BrowseQuery{
		Kind:    "explore",
		Filters: map[string]string{"category": "recommend"},
		Page:    2,
	})
	if err != nil || len(exp2.Cards) != 1 || exp2.Cards[0].ID != "ins:"+exploreP2Code || exp2.HasMore {
		t.Fatalf("explore page 2 = %+v, err=%v", exp2, err)
	}

	reels, err := inst.BrowseCatalog(ctx, BrowseQuery{Kind: "video", Page: 1})
	if err != nil || len(reels.Cards) != 1 || reels.Cards[0].ID != "ins:"+reelRelayCode || !reels.Cards[0].Playable {
		t.Fatalf("Reels via Relay = %+v, err=%v", reels, err)
	}

	userPosts, err := inst.BrowseCatalog(ctx, BrowseQuery{
		Filters: map[string]string{"list": "user:natgeo:1001"},
		Page:    1,
	})
	if err != nil || len(userPosts.Cards) != 1 || userPosts.Cards[0].ID != "ins:"+profilePostCode {
		t.Fatalf("profile posts via Relay = %+v, err=%v", userPosts, err)
	}

	sugs, err := inst.Suggest(ctx, "nat")
	if err != nil || len(sugs) < 2 || sugs[0].Label != "@natgeo" || sugs[1].Label != "#photography" {
		t.Fatalf("Suggest via Relay = %+v, err=%v", sugs, err)
	}

	profInst, ok := inst.(Profiler)
	if !ok {
		t.Fatal("ins instance does not implement Profiler")
	}
	natgeoProf, err := profInst.UserProfile(ctx, "natgeo")
	if err != nil {
		t.Fatalf("UserProfile(natgeo): %v", err)
	}
	if natgeoProf.Posts != 32000 || natgeoProf.Fans != 5000 || natgeoProf.Follows != 120 || natgeoProf.RedID != "@natgeo" {
		t.Fatalf("UserProfile(natgeo) = %+v", natgeoProf)
	}

	meProf, err := profInst.UserProfile(ctx, "me")
	if err != nil {
		t.Fatalf("UserProfile(me): %v", err)
	}
	if meProf.ID != "ig_modern" || meProf.Name != "Modern User" || meProf.Posts != 14 {
		t.Fatalf("UserProfile(me) = %+v", meProf)
	}

	det, err := inst.Detail(ctx, "ins:"+detailRelayCode)
	if err != nil || det.Card.ID != "ins:"+detailRelayCode || len(det.Images) != 1 {
		t.Fatalf("Detail via Relay = %+v, err=%v", det, err)
	}

	inter, ok := inst.(Interactor)
	if !ok {
		t.Fatal("ins instance does not implement Interactor")
	}
	if err := inter.Interact(ctx, "ins:"+detailRelayCode, InteractLike, true); err != nil {
		t.Fatalf("Interact(like) via Relay: %v", err)
	}
	if err := inter.Interact(ctx, "ins:"+detailRelayCode, InteractCollect, true); err != nil {
		t.Fatalf("Interact(collect) via Relay: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if relayMissingLSD {
		t.Fatal("Relay request missing lsd_tok_1 token or X-FB-LSD header")
	}
	if timelineAfter != "tl_cur_2" {
		t.Fatalf("PolarisFeedRootPaginationCachedQuery_subscribe after = %q, want tl_cur_2", timelineAfter)
	}
	if len(exploreMaxIDs) != 2 || exploreMaxIDs[0] != "" || exploreMaxIDs[1] != "exp_cur_2" {
		t.Fatalf("topical_explore max_id sequence = %v, want [\"\" \"exp_cur_2\"]", exploreMaxIDs)
	}
	if likeMediaID != detailRelayPK || saveMediaID != detailRelayPK {
		t.Fatalf("Relay mutations media_id = (like=%q, save=%q), want %q", likeMediaID, saveMediaID, detailRelayPK)
	}
	for _, docID := range []string{
		"41037008622611514",
		"30141411642117599",
		"29449724954648667",
		"40560838120170065",
		"29442174885450179",
		"29484480264496033",
		"29239450962377927",
		"27365486596441074",
	} {
		if relayDocHits[docID] == 0 {
			t.Errorf("Relay doc_id %s was never called", docID)
		}
	}
}

func TestInsPluginPersistedSessionHydrationAndCoverSizing(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	const coverCode = "DC9fastCov1"
	coverPK := insShortcodeToPK(coverCode)
	carouselMedia := map[string]any{
		"pk":            coverPK,
		"code":          coverCode,
		"media_type":    8,
		"taken_at":      1797600000,
		"like_count":    910,
		"comment_count": 14,
		"caption":       map[string]any{"text": "Fast cover sizing carousel"},
		"user": map[string]any{
			"pk":              "1001",
			"username":        "natgeo",
			"full_name":       "National Geographic",
			"profile_pic_url": "https://scontent.cdninstagram.com/avatar/natgeo.jpg",
		},
		"image_versions2": map[string]any{
			"candidates": []map[string]any{
				{"url": "https://scontent.cdninstagram.com/p/fast-320.jpg", "width": 320, "height": 400},
				{"url": "https://scontent.cdninstagram.com/p/fast-640.jpg", "width": 640, "height": 800},
				{"url": "https://scontent.cdninstagram.com/p/fast-1080.jpg", "width": 1080, "height": 1350},
			},
		},
		"carousel_media": []map[string]any{
			{
				"media_type": 1,
				"image_versions2": map[string]any{
					"candidates": []map[string]any{
						{"url": "https://scontent.cdninstagram.com/p/fast-slide-640.jpg", "width": 640, "height": 800},
						{"url": "https://scontent.cdninstagram.com/p/fast-slide-1080.jpg", "width": 1080, "height": 1350},
					},
				},
			},
		},
	}

	var (
		mu         sync.Mutex
		hits       = map[string]int{}
		leakedMeta bool
	)
	snapshotHits := func() map[string]int {
		mu.Lock()
		defer mu.Unlock()
		cp := make(map[string]int, len(hits))
		for k, v := range hits {
			cp[k] = v
		}
		return cp
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.Header.Get("Cookie"), "__ins_meta") {
			mu.Lock()
			leakedMeta = true
			mu.Unlock()
			t.Errorf("request to %s leaked __ins_meta in Cookie header", r.URL.Path)
		}
		mu.Lock()
		hits[r.URL.Path]++
		mu.Unlock()

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/accounts/edit/web_form_data/":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"form_data": map[string]any{"username": "ig_fast"},
			})

		case r.Method == http.MethodGet && r.URL.Path == "/accounts/onetap/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<!DOCTYPE html><html><body><script>["LSD",[],{"token":"lsd_fast"}],["DTSGInitialData",[],{"token":"dtsg_fast"}]</script></body></html>`))

		case r.Method == http.MethodPost && r.URL.Path == "/graphql/query":
			if err := r.ParseForm(); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			if r.PostForm.Get("doc_id") != "30166795733008947" {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			_, _ = w.Write([]byte(`for (;;);{"data":{"xdt_api__v1__feed__timeline__connection":{"edges":[],"page_info":{"has_next_page":false,"end_cursor":""}}}}`))

		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/discover/topical_explore/":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"sectional_items": []map[string]any{
					{
						"layout_content": map[string]any{
							"medias": []map[string]any{{"media": carouselMedia}},
						},
					},
				},
				"more_available": false,
			})

		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/media/"+coverPK+"/info/":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{carouselMedia},
			})

		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	reg, _ := installInsPlugin(t)
	defer reg.Close()

	sharedDir := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	inst1, err := reg.NewInstance("ins", RuntimeConfig{
		BaseURL:    srv.URL,
		ProfileDir: sharedDir,
		Direct:     true,
	})
	if err != nil {
		t.Fatalf("NewInstance(inst1): %v", err)
	}
	if err := inst1.ImportCookie("sessionid=sess_fast_1; csrftoken=csrf_fast_1; ds_user_id=77001"); err != nil {
		inst1.Close()
		t.Fatalf("inst1.ImportCookie: %v", err)
	}
	auth1, err := inst1.AuthStatus(ctx)
	if err != nil || !auth1.SignedIn || auth1.UserID != "77001" || auth1.Nickname != "ig_fast" {
		inst1.Close()
		t.Fatalf("inst1.AuthStatus = %+v, err=%v", auth1, err)
	}
	page1, err := inst1.BrowseCatalog(ctx, BrowseQuery{
		Kind:    "home",
		Filters: map[string]string{"feed": "for_you"},
		Page:    1,
	})
	if err != nil || len(page1.Cards) != 1 {
		inst1.Close()
		t.Fatalf("inst1.BrowseCatalog = %+v, err=%v", page1, err)
	}
	if !strings.HasSuffix(page1.Cards[0].PosterURL, "-640.jpg") || strings.HasSuffix(page1.Cards[0].PosterURL, "-1080.jpg") {
		inst1.Close()
		t.Fatalf("inst1 PosterURL = %q, want suffix -640.jpg", page1.Cards[0].PosterURL)
	}
	det1, err := inst1.Detail(ctx, "ins:"+coverCode)
	if err != nil || len(det1.Images) == 0 || !strings.HasSuffix(det1.Images[0].URL, "-slide-1080.jpg") {
		inst1.Close()
		t.Fatalf("inst1.Detail = %+v, err=%v", det1, err)
	}
	if err := inst1.Close(); err != nil {
		t.Fatalf("inst1.Close: %v", err)
	}

	beforeInst2 := snapshotHits()

	inst2, err := reg.NewInstance("ins", RuntimeConfig{
		BaseURL:    srv.URL,
		ProfileDir: sharedDir,
		Direct:     true,
	})
	if err != nil {
		t.Fatalf("NewInstance(inst2): %v", err)
	}
	auth2, err := inst2.AuthStatus(ctx)
	if err != nil || !auth2.SignedIn || auth2.UserID != "77001" || auth2.Nickname != "ig_fast" {
		inst2.Close()
		t.Fatalf("inst2.AuthStatus = %+v, err=%v", auth2, err)
	}
	afterAuth2 := snapshotHits()
	for _, p := range []string{"/api/v1/accounts/edit/web_form_data/", "/api/v1/accounts/current_user/", "/"} {
		if delta := afterAuth2[p] - beforeInst2[p]; delta != 0 {
			inst2.Close()
			t.Fatalf("inst2.AuthStatus hit %s %d times, want 0", p, delta)
		}
	}

	page2, err := inst2.BrowseCatalog(ctx, BrowseQuery{
		Kind:    "home",
		Filters: map[string]string{"feed": "for_you"},
		Page:    1,
	})
	if err != nil || len(page2.Cards) != 1 || !strings.HasSuffix(page2.Cards[0].PosterURL, "-640.jpg") {
		inst2.Close()
		t.Fatalf("inst2.BrowseCatalog = %+v, err=%v", page2, err)
	}
	afterBrowse2 := snapshotHits()
	for _, p := range []string{"/accounts/onetap/", "/graphql/query"} {
		if delta := afterBrowse2[p] - beforeInst2[p]; delta != 0 {
			inst2.Close()
			t.Fatalf("inst2.BrowseCatalog hit %s %d times, want 0", p, delta)
		}
	}
	if delta := afterBrowse2["/api/v1/discover/topical_explore/"] - beforeInst2["/api/v1/discover/topical_explore/"]; delta != 1 {
		inst2.Close()
		t.Fatalf("inst2.BrowseCatalog hit /api/v1/discover/topical_explore/ %d times, want 1", delta)
	}
	if err := inst2.Logout(ctx); err != nil {
		inst2.Close()
		t.Fatalf("inst2.Logout: %v", err)
	}
	if err := inst2.Close(); err != nil {
		t.Fatalf("inst2.Close: %v", err)
	}

	inst3, err := reg.NewInstance("ins", RuntimeConfig{
		BaseURL:    srv.URL,
		ProfileDir: sharedDir,
		Direct:     true,
	})
	if err != nil {
		t.Fatalf("NewInstance(inst3): %v", err)
	}
	defer inst3.Close()
	if si, ok := inst3.(*scriptInstance); ok {
		_, _, baseHost, _ := si.net.snapshotConfig()
		if si.net.sessions.isAuthenticated(baseHost) {
			t.Fatal("inst3.sessions.isAuthenticated = true after Logout, want false")
		}
	}
	auth3, err := inst3.AuthStatus(ctx)
	if err != nil || auth3.SignedIn {
		t.Fatalf("inst3.AuthStatus = %+v, err=%v, want SignedIn=false", auth3, err)
	}

	mu.Lock()
	defer mu.Unlock()
	if leakedMeta {
		t.Fatal("server observed leaked __ins_meta cookie")
	}
}

func TestInsPluginSignedInSearchSkipsTopSerpAndConcurrentlyFetchesAccounts(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	makePost := func(code, username string) map[string]any {
		return map[string]any{
			"pk":         insShortcodeToPK(code),
			"code":       code,
			"media_type": 1,
			"taken_at":   1797600000,
			"like_count": 100,
			"caption":    map[string]any{"text": "Post by " + username},
			"user": map[string]any{
				"pk":        "1001",
				"username":  username,
				"full_name": username,
			},
			"image_versions2": map[string]any{
				"candidates": []map[string]any{
					{"url": "https://scontent.cdninstagram.com/p/" + code + ".jpg", "width": 640, "height": 800},
				},
			},
		}
	}

	var (
		mu          sync.Mutex
		topSerpHits int
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/accounts/onetap/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<!DOCTYPE html><html><body><script>["LSD",[],{"token":"lsd_s1"}],["DTSGInitialData",[],{"token":"dtsg_s1"}]</script></body></html>`))

		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/fbsearch/web/top_serp/":
			mu.Lock()
			topSerpHits++
			mu.Unlock()
			if r.URL.Query().Get("query") != "onlyserp" {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				_, _ = w.Write([]byte(`<!DOCTYPE html><html><body>SPA shell</body></html>`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"media_grid": map[string]any{
					"sections": []map[string]any{
						{
							"layout_content": map[string]any{
								"medias": []map[string]any{{"media": makePost("DC9serpFb1A", "serp_user")}},
							},
						},
					},
					"has_more": false,
				},
			})

		case r.Method == http.MethodPost && r.URL.Path == "/graphql/query":
			if err := r.ParseForm(); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			docID := r.PostForm.Get("doc_id")
			var vars map[string]any
			_ = json.Unmarshal([]byte(r.PostForm.Get("variables")), &vars)

			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			switch docID {
			case "40560838120170065":
				dataObj, _ := vars["data"].(map[string]any)
				q, _ := dataObj["query"].(string)
				users := []map[string]any{}
				if q == "traveler" {
					users = []map[string]any{
						{"user": map[string]any{"pk": "11", "username": "alpha", "full_name": "Alpha"}},
						{"user": map[string]any{"pk": "12", "username": "beta", "full_name": "Beta"}},
						{"user": map[string]any{"pk": "13", "username": "gamma", "full_name": "Gamma"}},
					}
				}
				raw, _ := json.Marshal(map[string]any{
					"data": map[string]any{
						"xdt_api__v1__fbsearch__topsearch_connection": map[string]any{
							"users":    users,
							"hashtags": []any{},
						},
					},
				})
				_, _ = w.Write([]byte("for (;;);"))
				_, _ = w.Write(raw)

			case "29449724954648667":
				uname, _ := vars["username"].(string)
				after, _ := vars["after"].(string)
				var code string
				var nextCur string
				var hasNext bool
				switch {
				case uname == "alpha" && after == "":
					code, nextCur, hasNext = "DC9srchAlp1", "cur_alpha_2", true
				case uname == "beta" && after == "":
					code, nextCur, hasNext = "DC9srchBet1", "cur_beta_2", true
				case uname == "gamma" && after == "":
					code, nextCur, hasNext = "DC9srchGam1", "cur_gamma_2", true
				case uname == "alpha" && after == "cur_alpha_2":
					code = "DC9srchAlp2"
				case uname == "beta" && after == "cur_beta_2":
					code = "DC9srchBet2"
				case uname == "gamma" && after == "cur_gamma_2":
					code = "DC9srchGam2"
				default:
					http.NotFound(w, r)
					return
				}
				raw, _ := json.Marshal(map[string]any{
					"data": map[string]any{
						"xdt_api__v1__feed__user_timeline_graphql_connection": map[string]any{
							"edges": []map[string]any{
								{"node": makePost(code, uname)},
							},
							"page_info": map[string]any{
								"has_next_page": hasNext,
								"end_cursor":    nextCur,
							},
						},
					},
				})
				_, _ = w.Write([]byte("for (;;);"))
				_, _ = w.Write(raw)

			default:
				http.NotFound(w, r)
			}

		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	reg, _ := installInsPlugin(t)
	defer reg.Close()

	inst, err := reg.NewInstance("ins", RuntimeConfig{
		BaseURL:    srv.URL,
		ProfileDir: t.TempDir(),
		Direct:     true,
	})
	if err != nil {
		t.Fatalf("NewInstance: %v", err)
	}
	defer inst.Close()

	if err := inst.ImportCookie("sessionid=sess_srch_1; csrftoken=csrf_srch_1; ds_user_id=77002"); err != nil {
		t.Fatalf("ImportCookie: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	p1, err := inst.BrowseCatalog(ctx, BrowseQuery{Query: "traveler", Page: 1})
	if err != nil {
		t.Fatalf("search page 1: %v", err)
	}
	wantP1 := []string{"ins:DC9srchAlp1", "ins:DC9srchBet1", "ins:DC9srchGam1"}
	if len(p1.Cards) != len(wantP1) || !p1.HasMore {
		t.Fatalf("search page 1 = %+v, want %v with HasMore=true", p1, wantP1)
	}
	for i, w := range wantP1 {
		if p1.Cards[i].ID != w {
			t.Fatalf("search page 1 Cards[%d].ID = %q, want %q", i, p1.Cards[i].ID, w)
		}
	}

	p2, err := inst.BrowseCatalog(ctx, BrowseQuery{Query: "traveler", Page: 2})
	if err != nil {
		t.Fatalf("search page 2: %v", err)
	}
	wantP2 := []string{"ins:DC9srchAlp2", "ins:DC9srchBet2", "ins:DC9srchGam2"}
	if len(p2.Cards) != len(wantP2) || p2.HasMore {
		t.Fatalf("search page 2 = %+v, want %v with HasMore=false", p2, wantP2)
	}
	for i, w := range wantP2 {
		if p2.Cards[i].ID != w {
			t.Fatalf("search page 2 Cards[%d].ID = %q, want %q", i, p2.Cards[i].ID, w)
		}
	}

	mu.Lock()
	hitsBeforeFallback := topSerpHits
	mu.Unlock()
	if hitsBeforeFallback != 0 {
		t.Fatalf("signed-in topsearch path hit top_serp %d times, want 0", hitsBeforeFallback)
	}

	fb, err := inst.BrowseCatalog(ctx, BrowseQuery{Query: "onlyserp", Page: 1})
	if err != nil || len(fb.Cards) != 1 || fb.Cards[0].ID != "ins:DC9serpFb1A" {
		t.Fatalf("top_serp fallback = %+v, err=%v", fb, err)
	}
	mu.Lock()
	hitsAfterFallback := topSerpHits
	mu.Unlock()
	if hitsAfterFallback != 1 {
		t.Fatalf("top_serp fallback hits = %d, want 1", hitsAfterFallback)
	}
}

func TestInsPluginRelayCommentCreateAndErrorMapping(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	const postCode = "DC9cmtRly1A"
	postPK := insShortcodeToPK(postCode)

	type recordedMutation struct {
		DocID           string
		FriendlyName    string
		MediaID         string
		CommentText     string
		ReplyToFbid     string
		TrackingToken   string
		RootConnections []string
	}

	var (
		mu          sync.Mutex
		mutations   []recordedMutation
		legacyHits  int
	)

	writeRelayJSON := func(w http.ResponseWriter, payload any) {
		raw, _ := json.Marshal(payload)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write([]byte("for (;;);"))
		_, _ = w.Write(raw)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/accounts/onetap/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<!DOCTYPE html><html><body><script>["LSD",[],{"token":"lsd_cmt"}],["DTSGInitialData",[],{"token":"dtsg_cmt"}]</script></body></html>`))

		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/media/"+postPK+"/info/":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{
					{
						"pk":                     postPK,
						"code":                   postCode,
						"media_type":             1,
						"organic_tracking_token": "tok_org_123",
						"caption":                map[string]any{"text": "Relay comment target"},
						"user": map[string]any{
							"pk":        "1001",
							"username":  "natgeo",
							"full_name": "National Geographic",
						},
						"image_versions2": map[string]any{
							"candidates": []map[string]any{
								{"url": "https://scontent.cdninstagram.com/p/cmt.jpg", "width": 640, "height": 800},
							},
						},
					},
				},
			})

		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/web/comments/"+postPK+"/add/":
			mu.Lock()
			legacyHits++
			mu.Unlock()
			http.NotFound(w, r)

		case r.Method == http.MethodPost && r.URL.Path == "/graphql/query":
			if err := r.ParseForm(); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			docID := r.PostForm.Get("doc_id")
			friendly := r.PostForm.Get("fb_api_req_friendly_name")
			var vars map[string]any
			_ = json.Unmarshal([]byte(r.PostForm.Get("variables")), &vars)

			if docID != "39617891021192323" {
				http.NotFound(w, r)
				return
			}
			dataObj, _ := vars["data"].(map[string]any)
			var conns []string
			if rawConns, ok := vars["root_connections"].([]any); ok {
				for _, c := range rawConns {
					if s, ok := c.(string); ok {
						conns = append(conns, s)
					}
				}
			}
			rec := recordedMutation{
				DocID:           docID,
				FriendlyName:    friendly,
				MediaID:         asStr(dataObj["media_id"]),
				CommentText:     asStr(dataObj["comment_text"]),
				ReplyToFbid:     asStr(dataObj["replied_to_comment_fbid"]),
				TrackingToken:   asStr(dataObj["tracking_token"]),
				RootConnections: conns,
			}
			mu.Lock()
			mutations = append(mutations, rec)
			mu.Unlock()

			if rec.CommentText == "blocked comment" {
				writeRelayJSON(w, map[string]any{
					"data": map[string]any{
						"xig_comment_create": nil,
					},
					"errors": []map[string]any{
						{
							"message": "Comments are disabled",
							"extensions": map[string]any{
								"code": "COMMENTS_DISABLED",
							},
						},
					},
				})
				return
			}

			id := "cmt_root_101"
			if rec.ReplyToFbid != "" {
				id = "cmt_reply_202"
			}
			writeRelayJSON(w, map[string]any{
				"data": map[string]any{
					"xig_comment_create": map[string]any{
						"comment": map[string]any{
							"pk":   id,
							"text": rec.CommentText,
							"user": map[string]any{
								"pk":        "9009",
								"username":  "tester_ig",
								"full_name": "Tester IG",
							},
						},
					},
				},
			})

		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	reg, _ := installInsPlugin(t)
	defer reg.Close()

	inst, err := reg.NewInstance("ins", RuntimeConfig{
		BaseURL:    srv.URL,
		ProfileDir: t.TempDir(),
		Direct:     true,
	})
	if err != nil {
		t.Fatalf("NewInstance: %v", err)
	}
	defer inst.Close()

	if err := inst.ImportCookie("sessionid=sess_cmt_1; csrftoken=csrf_cmt_1; ds_user_id=9009"); err != nil {
		t.Fatalf("ImportCookie: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	if _, err := inst.Detail(ctx, "ins:"+postCode); err != nil {
		t.Fatalf("Detail: %v", err)
	}

	poster, ok := inst.(CommentPoster)
	if !ok {
		t.Fatal("ins instance does not implement CommentPoster")
	}

	rootItem, err := poster.PostComment(ctx, CommentPostInput{
		WorkID: "ins:" + postCode,
		Text:   "Great photo",
	})
	if err != nil || rootItem.ID != "cmt_root_101" || rootItem.TimeText != "刚刚" {
		t.Fatalf("PostComment root = %+v, err=%v", rootItem, err)
	}

	replyItem, err := poster.PostComment(ctx, CommentPostInput{
		WorkID:          "ins:" + postCode,
		Text:            "Thanks!",
		TargetCommentID: "cmt_root_101",
	})
	if err != nil || replyItem.ID != "cmt_reply_202" {
		t.Fatalf("PostComment reply = %+v, err=%v", replyItem, err)
	}

	_, err = poster.PostComment(ctx, CommentPostInput{
		WorkID: "ins:" + postCode,
		Text:   "blocked comment",
	})
	if err == nil || !strings.Contains(err.Error(), "ins: 该帖子已关闭评论") {
		t.Fatalf("COMMENTS_DISABLED error = %v, want ins: 该帖子已关闭评论", err)
	}

	mu.Lock()
	gotMutations := append([]recordedMutation(nil), mutations...)
	gotLegacyHits := legacyHits
	mu.Unlock()

	if gotLegacyHits != 0 {
		t.Fatalf("legacy comment endpoint hit %d times, want 0", gotLegacyHits)
	}
	if len(gotMutations) != 3 {
		t.Fatalf("mutation count = %d, want 3", len(gotMutations))
	}
	wantConn := `client:POLARIS_` + postPK + `:__PolarisPostComments__comments_connection(input:{"sort_order":"popular"})`
	if gotMutations[0].DocID != "39617891021192323" ||
		gotMutations[0].FriendlyName != "usePolarisCommentCreateMutation" ||
		gotMutations[0].MediaID != postPK ||
		gotMutations[0].CommentText != "Great photo" ||
		gotMutations[0].TrackingToken != "tok_org_123" ||
		len(gotMutations[0].RootConnections) != 1 ||
		gotMutations[0].RootConnections[0] != wantConn {
		t.Fatalf("unexpected root mutation: %+v", gotMutations[0])
	}
	if gotMutations[1].MediaID != postPK ||
		gotMutations[1].CommentText != "Thanks!" ||
		gotMutations[1].ReplyToFbid != "cmt_root_101" ||
		len(gotMutations[1].RootConnections) != 0 {
		t.Fatalf("unexpected reply mutation: %+v", gotMutations[1])
	}

	store := newSessionStore(Manifest{ID: "ins"}, t.TempDir(), nil)
	if err := store.importCookie("sessionid=old_www_sess; csrftoken=csrf_1; ds_user_id=9009", "www.instagram.com", "www.instagram.com"); err != nil {
		t.Fatalf("store.importCookie: %v", err)
	}
	reqURL, _ := url.Parse("https://www.instagram.com/graphql/query")
	resp := &http.Response{
		Request: &http.Request{URL: reqURL},
		Header: http.Header{
			"Set-Cookie": []string{"sessionid=rotated_parent_sess; Domain=.instagram.com; Path=/; Secure; HttpOnly"},
		},
	}
	store.captureResponse(resp, "www.instagram.com")

	hdr := store.cookieHeader(reqURL, "www.instagram.com")
	if strings.Count(hdr, "sessionid=") != 1 {
		t.Fatalf("Cookie header has duplicate sessionid: %q", hdr)
	}
	if !strings.Contains(hdr, "sessionid=rotated_parent_sess") || strings.Contains(hdr, "old_www_sess") {
		t.Fatalf("Cookie header did not supersede old sessionid: %q", hdr)
	}

	store.mu.Lock()
	store.data.Cookies = append(store.data.Cookies, persistedCookie{
		Name:   "csrftoken",
		Value:  "csrf_newer",
		Domain: "instagram.com",
		Path:   "/",
	})
	store.mu.Unlock()
	dedupHdr := store.cookieHeader(reqURL, "www.instagram.com")
	if strings.Count(dedupHdr, "csrftoken=") != 1 || !strings.Contains(dedupHdr, "csrftoken=csrf_newer") {
		t.Fatalf("cookieHeader failed to deduplicate csrftoken: %q", dedupHdr)
	}
}

func asStr(v any) string {
	s, _ := v.(string)
	return s
}

func TestInsPluginDistinctHomeExploreAndCursorRefresh(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	makePhoto := func(code, caption string) map[string]any {
		return map[string]any{
			"pk":            insShortcodeToPK(code),
			"code":          code,
			"media_type":    1,
			"taken_at":      1797700000,
			"like_count":    200,
			"comment_count": 5,
			"caption":       map[string]any{"text": caption},
			"user": map[string]any{
				"pk":        "1001",
				"username":  "natgeo",
				"full_name": "National Geographic",
			},
			"image_versions2": map[string]any{
				"candidates": []map[string]any{
					{"url": "https://scontent.cdninstagram.com/p/" + code + ".jpg", "width": 640, "height": 800},
				},
			},
		}
	}

	makeReel := func(code, caption string) map[string]any {
		return map[string]any{
			"pk":             insShortcodeToPK(code),
			"code":           code,
			"media_type":     2,
			"taken_at":       1797700100,
			"like_count":     1500,
			"comment_count":  20,
			"video_duration": 15.0,
			"caption":        map[string]any{"text": caption},
			"user": map[string]any{
				"pk":        "1001",
				"username":  "natgeo",
				"full_name": "National Geographic",
			},
			"image_versions2": map[string]any{
				"candidates": []map[string]any{
					{"url": "https://scontent.cdninstagram.com/p/" + code + ".jpg", "width": 640, "height": 1138},
				},
			},
			"video_versions": []map[string]any{
				{"url": "https://scontent.cdninstagram.com/v/" + code + ".mp4", "width": 1080, "height": 1920},
			},
		}
	}

	wrapExplore := func(codes []string, maxID any, pagingToken string, more bool) map[string]any {
		medias := make([]map[string]any, 0, len(codes))
		for _, c := range codes {
			medias = append(medias, map[string]any{"media": makePhoto(c, "Explore "+c)})
		}
		return map[string]any{
			"sectional_items": []map[string]any{
				{
					"layout_content": map[string]any{
						"medias": medias,
					},
				},
			},
			"max_id":               maxID,
			"session_paging_token": pagingToken,
			"more_available":       more,
		}
	}

	type exploreReq struct {
		MaxID           string
		PagingToken     string
		NonPersonalized string
	}

	var (
		mu          sync.Mutex
		exploreReqs []exploreReq
		reelAfters  []string
	)

	writeRelayJSON := func(w http.ResponseWriter, payload any) {
		raw, _ := json.Marshal(payload)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write([]byte("for (;;);"))
		_, _ = w.Write(raw)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/accounts/onetap/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<!DOCTYPE html><html><body><script>["LSD",[],{"token":"lsd_ref"}],["DTSGInitialData",[],{"token":"dtsg_ref"}]</script></body></html>`))

		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/discover/topical_explore/":
			q := r.URL.Query()
			req := exploreReq{
				MaxID:           q.Get("max_id"),
				PagingToken:     q.Get("session_paging_token"),
				NonPersonalized: q.Get("is_nonpersonalized_explore"),
			}
			mu.Lock()
			exploreReqs = append(exploreReqs, req)
			mu.Unlock()

			w.Header().Set("Content-Type", "application/json")
			switch {
			case req.NonPersonalized == "" && req.MaxID == "":
				_ = json.NewEncoder(w).Encode(wrapExplore([]string{"DC9homeP0A", "DC9homeP0B"}, "0", "tok_home_1", true))
			case req.NonPersonalized == "" && req.MaxID == "1" && req.PagingToken == "tok_home_1":
				_ = json.NewEncoder(w).Encode(wrapExplore([]string{"DC9homeP1A", "DC9homeP1B"}, "1", "tok_home_2", true))
			case req.NonPersonalized == "" && req.MaxID == "2" && req.PagingToken == "tok_home_2":
				_ = json.NewEncoder(w).Encode(wrapExplore([]string{"DC9homeP2A", "DC9homeP2B"}, "2", "tok_home_3", false))
			case req.NonPersonalized == "true" && req.MaxID == "1" && req.PagingToken == "":
				_ = json.NewEncoder(w).Encode(wrapExplore([]string{"DC9explP1A", "DC9explP1B"}, "1", "tok_exp_2", true))
			case req.NonPersonalized == "true" && req.MaxID == "2" && req.PagingToken == "tok_exp_2":
				_ = json.NewEncoder(w).Encode(wrapExplore([]string{"DC9explP2A", "DC9explP2B"}, "2", "tok_exp_3", true))
			default:
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"status":"fail","message":"unexpected explore params"}`))
			}

		case r.Method == http.MethodPost && r.URL.Path == "/graphql/query":
			if err := r.ParseForm(); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			docID := r.PostForm.Get("doc_id")
			var vars map[string]any
			_ = json.Unmarshal([]byte(r.PostForm.Get("variables")), &vars)

			switch docID {
			case "30166795733008947":
				writeRelayJSON(w, map[string]any{
					"data": map[string]any{
						"xdt_api__v1__feed__timeline__connection": map[string]any{
							"edges":     []any{},
							"page_info": map[string]any{"has_next_page": false, "end_cursor": ""},
						},
					},
				})

			case "30141411642117599":
				writeRelayJSON(w, map[string]any{
					"data": map[string]any{
						"xdt_api__v1__clips__home__connection_v2": map[string]any{
							"edges": []map[string]any{
								{"node": map[string]any{"media": makeReel("DC9reelP1A", "Reel initial")}},
							},
							"page_info": map[string]any{"has_next_page": true, "end_cursor": "reel_cur_2"},
						},
					},
				})

			case "28847797918230734":
				after := asStr(vars["after"])
				mu.Lock()
				reelAfters = append(reelAfters, after)
				mu.Unlock()
				switch after {
				case "reel_cur_2":
					writeRelayJSON(w, map[string]any{
						"data": map[string]any{
							"xdt_api__v1__clips__home__connection_v2": map[string]any{
								"edges": []map[string]any{
									{"node": map[string]any{"media": makeReel("DC9reelP2A", "Reel refresh 1")}},
								},
								"page_info": map[string]any{"has_next_page": true, "end_cursor": "reel_cur_3"},
							},
						},
					})
				case "reel_cur_3":
					writeRelayJSON(w, map[string]any{
						"data": map[string]any{
							"xdt_api__v1__clips__home__connection_v2": map[string]any{
								"edges": []map[string]any{
									{"node": map[string]any{"media": makeReel("DC9reelP3A", "Reel refresh 2")}},
								},
								"page_info": map[string]any{"has_next_page": false, "end_cursor": ""},
							},
						},
					})
				default:
					http.NotFound(w, r)
				}

			default:
				http.NotFound(w, r)
			}

		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	reg, _ := installInsPlugin(t)
	defer reg.Close()

	inst, err := reg.NewInstance("ins", RuntimeConfig{
		BaseURL:    srv.URL,
		ProfileDir: t.TempDir(),
		Direct:     true,
	})
	if err != nil {
		t.Fatalf("NewInstance: %v", err)
	}
	defer inst.Close()

	if err := inst.ImportCookie("sessionid=sess_ref_1; csrftoken=csrf_ref_1; ds_user_id=88001"); err != nil {
		t.Fatalf("ImportCookie: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	home1, err := inst.BrowseCatalog(ctx, BrowseQuery{
		Kind:    "home",
		Filters: map[string]string{"feed": "for_you"},
		Page:    1,
	})
	if err != nil || len(home1.Cards) != 2 || home1.Cards[0].ID != "ins:DC9homeP0A" {
		t.Fatalf("home initial = %+v, err=%v", home1, err)
	}

	exp1, err := inst.BrowseCatalog(ctx, BrowseQuery{
		Kind:    "explore",
		Filters: map[string]string{"category": "recommend"},
		Page:    1,
	})
	if err != nil || len(exp1.Cards) != 2 || exp1.Cards[0].ID != "ins:DC9explP1A" {
		t.Fatalf("explore initial = %+v, err=%v", exp1, err)
	}

	homeIDs := map[string]bool{}
	for _, c := range home1.Cards {
		homeIDs[c.ID] = true
	}
	for _, c := range exp1.Cards {
		if homeIDs[c.ID] {
			t.Fatalf("explore overlapped home on card %q", c.ID)
		}
	}

	homeRef1, err := inst.BrowseCatalog(ctx, BrowseQuery{
		Kind:    "home",
		Filters: map[string]string{"feed": "for_you", "refresh": "1"},
		Page:    1,
	})
	if err != nil || len(homeRef1.Cards) != 2 || homeRef1.Cards[0].ID != "ins:DC9homeP1A" {
		t.Fatalf("home refresh 1 = %+v, err=%v", homeRef1, err)
	}

	homeRef2, err := inst.BrowseCatalog(ctx, BrowseQuery{
		Kind:    "home",
		Filters: map[string]string{"feed": "for_you", "refresh": "1"},
		Page:    1,
	})
	if err != nil || len(homeRef2.Cards) != 2 || homeRef2.Cards[0].ID != "ins:DC9homeP2A" {
		t.Fatalf("home refresh 2 = %+v, err=%v", homeRef2, err)
	}

	expRef1, err := inst.BrowseCatalog(ctx, BrowseQuery{
		Kind:    "explore",
		Filters: map[string]string{"category": "recommend", "refresh": "1"},
		Page:    1,
	})
	if err != nil || len(expRef1.Cards) != 2 || expRef1.Cards[0].ID != "ins:DC9explP2A" {
		t.Fatalf("explore refresh 1 = %+v, err=%v", expRef1, err)
	}

	reels1, err := inst.BrowseCatalog(ctx, BrowseQuery{Kind: "video", Page: 1})
	if err != nil || len(reels1.Cards) != 1 || reels1.Cards[0].ID != "ins:DC9reelP1A" {
		t.Fatalf("reels initial = %+v, err=%v", reels1, err)
	}

	reelsRef1, err := inst.BrowseCatalog(ctx, BrowseQuery{
		Kind:    "video",
		Filters: map[string]string{"refresh": "1"},
		Page:    1,
	})
	if err != nil || len(reelsRef1.Cards) != 1 || reelsRef1.Cards[0].ID != "ins:DC9reelP2A" {
		t.Fatalf("reels refresh 1 = %+v, err=%v", reelsRef1, err)
	}

	reelsRef2, err := inst.BrowseCatalog(ctx, BrowseQuery{
		Kind:    "video",
		Filters: map[string]string{"refresh": "1"},
		Page:    1,
	})
	if err != nil || len(reelsRef2.Cards) != 1 || reelsRef2.Cards[0].ID != "ins:DC9reelP3A" {
		t.Fatalf("reels refresh 2 = %+v, err=%v", reelsRef2, err)
	}

	mu.Lock()
	gotExploreReqs := append([]exploreReq(nil), exploreReqs...)
	gotReelAfters := append([]string(nil), reelAfters...)
	mu.Unlock()

	if len(gotExploreReqs) != 5 {
		t.Fatalf("explore requests = %+v, want 5", gotExploreReqs)
	}
	if len(gotReelAfters) != 2 || gotReelAfters[0] != "reel_cur_2" || gotReelAfters[1] != "reel_cur_3" {
		t.Fatalf("reel refresh afters = %v, want [reel_cur_2 reel_cur_3]", gotReelAfters)
	}
}

func TestInsPluginForYouPersonalizedExploreStoryAndFallbacks(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	makePost := func(code, username, caption string) map[string]any {
		return map[string]any{
			"pk":            insShortcodeToPK(code),
			"code":          code,
			"media_type":    1,
			"taken_at":      1797800000,
			"like_count":    320,
			"comment_count": 9,
			"caption":       map[string]any{"text": caption},
			"user": map[string]any{
				"pk":        "500" + username,
				"username":  username,
				"full_name": username,
			},
			"image_versions2": map[string]any{
				"candidates": []map[string]any{
					{"url": "https://scontent.cdninstagram.com/p/" + code + ".jpg", "width": 640, "height": 800},
				},
			},
		}
	}

	writeRelayJSON := func(w http.ResponseWriter, payload any) {
		raw, _ := json.Marshal(payload)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write([]byte("for (;;);"))
		_, _ = w.Write(raw)
	}

	t.Run("extracts_relay_explore_story_and_skips_ads", func(t *testing.T) {
		var exploreHits int
		var mu sync.Mutex
		adPost := makePost("DC9adSkip1A", "sponsor_brand", "Sponsored post")
		adPost["ad_id"] = "ad_999"

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/accounts/onetap/":
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				_, _ = w.Write([]byte(`<!DOCTYPE html><html><body><script>["LSD",[],{"token":"lsd_es1"}],["DTSGInitialData",[],{"token":"dtsg_es1"}]</script></body></html>`))
			case r.Method == http.MethodPost && r.URL.Path == "/graphql/query":
				writeRelayJSON(w, map[string]any{
					"data": map[string]any{
						"xdt_api__v1__feed__timeline__connection": map[string]any{
							"edges": []map[string]any{
								{"node": map[string]any{"explore_story": map[string]any{"media": makePost("DC9sugA1111", "alice_photo", "Suggested A")}}},
								{"node": map[string]any{"explore_story": map[string]any{"media": adPost}}},
								{"node": map[string]any{"explore_story": map[string]any{"title": "Suggested header without media"}}},
								{"node": map[string]any{"explore_story": map[string]any{"media": makePost("DC9sugB2222", "bob_travel", "Suggested B")}}},
							},
							"page_info": map[string]any{"has_next_page": true, "end_cursor": "tl_es_2"},
						},
					},
				})
			case r.URL.Path == "/api/v1/discover/topical_explore/",
				r.URL.Path == "/api/v1/discover/web/explore_grid/":
				mu.Lock()
				exploreHits++
				mu.Unlock()
				http.NotFound(w, r)
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		reg, _ := installInsPlugin(t)
		defer reg.Close()
		inst, err := reg.NewInstance("ins", RuntimeConfig{BaseURL: srv.URL, ProfileDir: t.TempDir(), Direct: true})
		if err != nil {
			t.Fatalf("NewInstance: %v", err)
		}
		defer inst.Close()
		if err := inst.ImportCookie("sessionid=sess_es_1; csrftoken=csrf_es_1; ds_user_id=91001"); err != nil {
			t.Fatalf("ImportCookie: %v", err)
		}

		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		page, err := inst.BrowseCatalog(ctx, BrowseQuery{Kind: "home", Filters: map[string]string{"feed": "for_you"}, Page: 1})
		if err != nil {
			t.Fatalf("BrowseCatalog: %v", err)
		}
		if len(page.Cards) != 2 || page.Cards[0].ID != "ins:DC9sugA1111" || page.Cards[1].ID != "ins:DC9sugB2222" {
			t.Fatalf("got cards = %+v, want [DC9sugA1111 DC9sugB2222] (excluding ads)", page.Cards)
		}
		mu.Lock()
		gotExploreHits := exploreHits
		mu.Unlock()
		if gotExploreHits != 0 {
			t.Fatalf("explore fallback hit %d times, want 0", gotExploreHits)
		}
	})

	t.Run("missing_relay_connection_falls_back_to_rest_timeline_without_poisoning_home_empty", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/accounts/onetap/":
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				_, _ = w.Write([]byte(`<!DOCTYPE html><html><body><script>["LSD",[],{"token":"lsd_es2"}],["DTSGInitialData",[],{"token":"dtsg_es2"}]</script></body></html>`))
			case r.Method == http.MethodPost && r.URL.Path == "/graphql/query":
				writeRelayJSON(w, map[string]any{"data": map[string]any{}})
			case r.Method == http.MethodGet && r.URL.Path == "/":
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				_, _ = w.Write([]byte(`<!DOCTYPE html><html><body>SPA shell</body></html>`))
			case r.Method == http.MethodPost && r.URL.Path == "/api/v1/feed/timeline/":
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"feed_items": []map[string]any{
						{"explore_story": map[string]any{"media_or_ad": makePost("DC9restEs1A", "carol_art", "REST suggested post")}},
					},
					"more_available": false,
				})
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		reg, _ := installInsPlugin(t)
		defer reg.Close()
		inst, err := reg.NewInstance("ins", RuntimeConfig{BaseURL: srv.URL, ProfileDir: t.TempDir(), Direct: true})
		if err != nil {
			t.Fatalf("NewInstance: %v", err)
		}
		defer inst.Close()
		if err := inst.ImportCookie("sessionid=sess_es_2; csrftoken=csrf_es_2; ds_user_id=91002"); err != nil {
			t.Fatalf("ImportCookie: %v", err)
		}

		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		page, err := inst.BrowseCatalog(ctx, BrowseQuery{Kind: "home", Filters: map[string]string{"feed": "for_you"}, Page: 1})
		if err != nil {
			t.Fatalf("BrowseCatalog: %v", err)
		}
		if len(page.Cards) != 1 || page.Cards[0].ID != "ins:DC9restEs1A" {
			t.Fatalf("got cards = %+v, want [DC9restEs1A]", page.Cards)
		}
	})

	t.Run("signed_in_fallback_uses_explore_grid_and_never_injects_curated_on_page2_error", func(t *testing.T) {
		var profileHits int
		var mu sync.Mutex

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/accounts/onetap/":
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				_, _ = w.Write([]byte(`<!DOCTYPE html><html><body><script>["LSD",[],{"token":"lsd_eg1"}],["DTSGInitialData",[],{"token":"dtsg_eg1"}]</script></body></html>`))
			case r.Method == http.MethodPost && r.URL.Path == "/graphql/query":
				if err := r.ParseForm(); err == nil && r.PostForm.Get("doc_id") == "29449724954648667" {
					mu.Lock()
					profileHits++
					mu.Unlock()
					http.NotFound(w, r)
					return
				}
				writeRelayJSON(w, map[string]any{
					"data": map[string]any{
						"xdt_api__v1__feed__timeline__connection": map[string]any{
							"edges":     []any{},
							"page_info": map[string]any{"has_next_page": false, "end_cursor": ""},
						},
					},
				})
			case r.Method == http.MethodGet && r.URL.Path == "/api/v1/discover/topical_explore/":
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"status":"fail","message":"deprecated"}`))
			case r.Method == http.MethodGet && r.URL.Path == "/api/v1/discover/web/explore_grid/":
				if r.URL.Query().Get("max_id") == "grid_cur_2" {
					w.WriteHeader(http.StatusInternalServerError)
					_, _ = w.Write([]byte(`{"status":"fail","message":"transient"}`))
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"sectional_items": []map[string]any{
						{
							"layout_content": map[string]any{
								"medias": []map[string]any{
									{"media": makePost("DC9gridA111", "dave_design", "Grid A")},
									{"media": makePost("DC9gridB222", "erin_music", "Grid B")},
								},
							},
						},
					},
					"next_max_id":    "grid_cur_2",
					"more_available": true,
				})
			case r.URL.Path == "/api/v1/users/web_profile_info/":
				mu.Lock()
				profileHits++
				mu.Unlock()
				http.NotFound(w, r)
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		reg, _ := installInsPlugin(t)
		defer reg.Close()
		inst, err := reg.NewInstance("ins", RuntimeConfig{BaseURL: srv.URL, ProfileDir: t.TempDir(), Direct: true})
		if err != nil {
			t.Fatalf("NewInstance: %v", err)
		}
		defer inst.Close()
		if err := inst.ImportCookie("sessionid=sess_eg_1; csrftoken=csrf_eg_1; ds_user_id=91003"); err != nil {
			t.Fatalf("ImportCookie: %v", err)
		}

		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		p1, err := inst.BrowseCatalog(ctx, BrowseQuery{Kind: "home", Filters: map[string]string{"feed": "for_you"}, Page: 1})
		if err != nil {
			t.Fatalf("BrowseCatalog page 1: %v", err)
		}
		if len(p1.Cards) != 2 || p1.Cards[0].ID != "ins:DC9gridA111" || p1.Cards[1].ID != "ins:DC9gridB222" || !p1.HasMore {
			t.Fatalf("page 1 = %+v, want [DC9gridA111 DC9gridB222] with HasMore=true", p1)
		}

		p2, err := inst.BrowseCatalog(ctx, BrowseQuery{Kind: "home", Filters: map[string]string{"feed": "for_you"}, Page: 2})
		if err != nil {
			t.Fatalf("BrowseCatalog page 2: %v", err)
		}
		if len(p2.Cards) != 0 || p2.HasMore {
			t.Fatalf("page 2 on explore_grid error = %+v, want empty with HasMore=false (no curated leak)", p2)
		}
		mu.Lock()
		gotProfileHits := profileHits
		mu.Unlock()
		if gotProfileHits != 0 {
			t.Fatalf("curated profile endpoints hit %d times, want 0", gotProfileHits)
		}
	})

	t.Run("curated_fallback_interleaves_multiple_creators", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet && r.URL.Path == "/api/v1/users/web_profile_info/" {
				uname := r.URL.Query().Get("username")
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"data": map[string]any{
						"user": map[string]any{
							"id":       "7001",
							"username": uname,
							"edge_owner_to_timeline_media": map[string]any{
								"page_info": map[string]any{"has_next_page": false, "end_cursor": ""},
								"edges": []map[string]any{
									{"node": makePost("DC9"+uname[:3]+"111", uname, uname+" post 1")},
									{"node": makePost("DC9"+uname[:3]+"222", uname, uname+" post 2")},
								},
							},
						},
					},
				})
				return
			}
			http.NotFound(w, r)
		}))
		defer srv.Close()

		reg, _ := installInsPlugin(t)
		defer reg.Close()
		inst, err := reg.NewInstance("ins", RuntimeConfig{BaseURL: srv.URL, ProfileDir: t.TempDir(), Direct: true})
		if err != nil {
			t.Fatalf("NewInstance: %v", err)
		}
		defer inst.Close()

		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		p1, err := inst.BrowseCatalog(ctx, BrowseQuery{Kind: "home", Filters: map[string]string{"feed": "for_you"}, Page: 1})
		if err != nil {
			t.Fatalf("guest BrowseCatalog page 1: %v", err)
		}
		if len(p1.Cards) < 6 {
			t.Fatalf("guest curated page 1 returned %d cards, want >= 6 from multiple creators", len(p1.Cards))
		}
		firstThree := map[string]bool{
			p1.Cards[0].AuthorID: true,
			p1.Cards[1].AuthorID: true,
			p1.Cards[2].AuthorID: true,
		}
		if len(firstThree) != 3 {
			t.Fatalf("first 3 curated cards authors = [%s %s %s], want 3 distinct interleaved creators",
				p1.Cards[0].AuthorID, p1.Cards[1].AuthorID, p1.Cards[2].AuthorID)
		}
		if !p1.HasMore {
			t.Fatalf("guest curated page 1 HasMore = false, want true")
		}
	})

	t.Run("ignores_stale_legacy_home_empty_and_uses_preloaded_explore_ssr_without_retrying_dead_rest", func(t *testing.T) {
		var (
			mu            sync.Mutex
			topicalHits   int
			gridHits      int
			exploreSSRHits int
			profileHits   int
		)

		wrapExploreSSR := func(posts ...map[string]any) string {
			medias := make([]map[string]any, 0, len(posts))
			for _, p := range posts {
				medias = append(medias, map[string]any{"media": p})
			}
			inner, _ := json.Marshal(map[string]any{
				"sectional_items": []map[string]any{
					{
						"layout_type": "media_grid",
						"layout_content": map[string]any{
							"medias": medias,
						},
					},
				},
				"more_available":       true,
				"next_max_id":          "0",
				"session_paging_token": "tok_ssr_1",
			})
			outer, _ := json.Marshal(map[string]any{
				"require": [][]any{
					{
						"PolarisExplorePreloader",
						"init",
						[]any{},
						[]any{
							map[string]any{
								"result": map[string]any{
									"response": string(inner),
								},
							},
						},
					},
				},
			})
			return `<!DOCTYPE html><html><body><script type="application/json">` + string(outer) + `</script></body></html>`
		}

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/accounts/onetap/":
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				_, _ = w.Write([]byte(`<!DOCTYPE html><html><body><script>["LSD",[],{"token":"lsd_live"}],["DTSGInitialData",[],{"token":"dtsg_live"}]</script></body></html>`))

			case r.Method == http.MethodPost && r.URL.Path == "/graphql/query":
				if err := r.ParseForm(); err == nil {
					docID := r.PostForm.Get("doc_id")
					if docID == "29449724954648667" {
						mu.Lock()
						profileHits++
						mu.Unlock()
						http.NotFound(w, r)
						return
					}
					if docID == "41037008622611514" {
						var vars map[string]any
						_ = json.Unmarshal([]byte(r.PostForm.Get("variables")), &vars)
						dataObj, _ := vars["data"].(map[string]any)
						afterStr := asStr(vars["after"])
						if asStr(dataObj["pagination_source"]) != "feed_recs" {
							writeRelayJSON(w, map[string]any{
								"data": map[string]any{
									"xdt_api__v1__feed__timeline__connection": map[string]any{
										"pagination_source": nil,
										"edges":             []any{},
										"page_info":         map[string]any{"has_next_page": false, "end_cursor": nil},
									},
								},
							})
							return
						}
						if afterStr == "home_cur_2" {
							writeRelayJSON(w, map[string]any{
								"data": map[string]any{
									"xdt_api__v1__feed__timeline__connection": map[string]any{
										"pagination_source": "feed_recs",
										"edges": []map[string]any{
											{"node": map[string]any{"explore_story": map[string]any{"media": makePost("DC9homeRef1", "dr_mhangwa_", "Home refresh 1")}}},
											{"node": map[string]any{"explore_story": map[string]any{"media": makePost("DC9homeRef2", "aneh.oppa", "Home refresh 2")}}},
										},
										"page_info": map[string]any{"has_next_page": true, "end_cursor": "home_cur_3"},
									},
								},
							})
							return
						}
						if afterStr == "home_cur_3" {
							writeRelayJSON(w, map[string]any{
								"data": map[string]any{
									"xdt_api__v1__feed__timeline__connection": map[string]any{
										"pagination_source": "feed_recs",
										"edges": []map[string]any{
											{"node": map[string]any{"explore_story": map[string]any{"media": makePost("DC9homeP2A1", "k.j_037", "Home page 2")}}},
										},
										"page_info": map[string]any{"has_next_page": false, "end_cursor": ""},
									},
								},
							})
							return
						}
					}
				}
				writeRelayJSON(w, map[string]any{
					"data": map[string]any{
						"xdt_api__v1__feed__timeline__connection": map[string]any{
							"pagination_source": "feed_recs",
							"edges": []map[string]any{
								{"node": map[string]any{"suggested_users": map[string]any{"id": "1"}}},
								{"node": map[string]any{"explore_story": map[string]any{"media": makePost("DC9homeRec1", "andrewrafaelkim", "Home rec 1")}}},
								{"node": map[string]any{"explore_story": map[string]any{"media": makePost("DC9homeRec2", "joelroac", "Home rec 2")}}},
							},
							"page_info": map[string]any{"has_next_page": true, "end_cursor": "home_cur_2"},
						},
					},
				})

			case r.Method == http.MethodGet && r.URL.Path == "/api/v1/discover/topical_explore/":
				mu.Lock()
				topicalHits++
				mu.Unlock()
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				_, _ = w.Write([]byte(`<!DOCTYPE html><html><body>SPA shell</body></html>`))

			case r.Method == http.MethodGet && r.URL.Path == "/api/v1/discover/web/explore_grid/":
				mu.Lock()
				gridHits++
				mu.Unlock()
				http.NotFound(w, r)

			case r.Method == http.MethodGet && r.URL.Path == "/explore/":
				mu.Lock()
				exploreSSRHits++
				hit := exploreSSRHits
				mu.Unlock()
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				if hit == 1 {
					_, _ = w.Write([]byte(wrapExploreSSR(
						makePost("DC9expSsr1A", "xiexuanff", "Explore SSR 1A"),
						makePost("DC9expSsr1B", "qqyz9x", "Explore SSR 1B"),
					)))
				} else {
					_, _ = w.Write([]byte(wrapExploreSSR(
						makePost("DC9expSsr2A", "dabechen", "Explore SSR 2A"),
						makePost("DC9expSsr2B", "aljvd", "Explore SSR 2B"),
					)))
				}

			case r.URL.Path == "/api/v1/users/web_profile_info/":
				mu.Lock()
				profileHits++
				mu.Unlock()
				http.NotFound(w, r)

			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		reg, _ := installInsPlugin(t)
		defer reg.Close()

		profileDir := t.TempDir()
		inst, err := reg.NewInstance("ins", RuntimeConfig{BaseURL: srv.URL, ProfileDir: profileDir, Direct: true})
		if err != nil {
			t.Fatalf("NewInstance: %v", err)
		}
		defer inst.Close()

		if err := inst.ImportCookie("sessionid=sess_live_1; csrftoken=csrf_live_1; ds_user_id=91009"); err != nil {
			t.Fatalf("ImportCookie: %v", err)
		}

		// Simulate a poisoned legacy v0.1.4 __ins_meta cookie (homeEmpty:true, no homeEmptyVer).
		if si, ok := inst.(*scriptInstance); ok {
			fp := func(sid string) string {
				var h1 uint32 = 0x811c9dc5
				var h2 uint32 = 0x01000193
				for i := 0; i < len(sid); i++ {
					ch := uint32(sid[i])
					h1 = (h1 ^ ch) * 0x01000193
					h2 = (h2 ^ (ch + uint32(i))) * 0x85ebca6b
				}
				return strings.Join([]string{
					"11",
					strings.TrimLeft(strings.ToLower(new(big.Int).SetUint64(uint64(h1)).Text(16)), ""),
					strings.TrimLeft(strings.ToLower(new(big.Int).SetUint64(uint64(h2)).Text(16)), ""),
				}, ":")
			}("sess_live_1")
			metaRaw, _ := json.Marshal(map[string]any{
				"fp":          fp,
				"uid":         "91009",
				"nick":        "margbug",
				"homeEmpty":   true,
				"homeEmptyAt": time.Now().UnixMilli(),
			})
			_ = si.net.sessions.importCookie("__ins_meta="+url.QueryEscape(string(metaRaw)), "local-cache.ins.internal", "local-cache.ins.internal")
		}

		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()

		home1, err := inst.BrowseCatalog(ctx, BrowseQuery{Kind: "home", Filters: map[string]string{"feed": "for_you"}, Page: 1})
		if err != nil {
			t.Fatalf("home page 1: %v", err)
		}
		if len(home1.Cards) != 2 || home1.Cards[0].AuthorID != "andrewrafaelkim" || home1.Cards[1].AuthorID != "joelroac" {
			t.Fatalf("home page 1 = %+v, want [andrewrafaelkim joelroac] (ignoring legacy homeEmpty)", home1.Cards)
		}

		homeRef, err := inst.BrowseCatalog(ctx, BrowseQuery{Kind: "home", Filters: map[string]string{"feed": "for_you", "refresh": "1"}, Page: 1})
		if err != nil {
			t.Fatalf("home refresh: %v", err)
		}
		if len(homeRef.Cards) != 2 || homeRef.Cards[0].AuthorID != "dr_mhangwa_" || homeRef.Cards[1].AuthorID != "aneh.oppa" {
			t.Fatalf("home refresh = %+v, want fresh batch [dr_mhangwa_ aneh.oppa] using pagination_source", homeRef.Cards)
		}

		homeP2, err := inst.BrowseCatalog(ctx, BrowseQuery{Kind: "home", Filters: map[string]string{"feed": "for_you"}, Page: 2})
		if err != nil {
			t.Fatalf("home page 2: %v", err)
		}
		if len(homeP2.Cards) != 1 || homeP2.Cards[0].AuthorID != "k.j_037" {
			t.Fatalf("home page 2 = %+v, want [k.j_037]", homeP2.Cards)
		}

		exp1, err := inst.BrowseCatalog(ctx, BrowseQuery{Kind: "explore", Filters: map[string]string{"category": "recommend"}, Page: 1})
		if err != nil {
			t.Fatalf("explore page 1: %v", err)
		}
		if len(exp1.Cards) != 2 || exp1.Cards[0].AuthorID != "xiexuanff" || exp1.Cards[1].AuthorID != "qqyz9x" || !exp1.HasMore {
			t.Fatalf("explore page 1 = %+v, want [xiexuanff qqyz9x] with HasMore=true", exp1)
		}

		mu.Lock()
		topicalAfterP1 := topicalHits
		gridAfterP1 := gridHits
		mu.Unlock()

		exp2, err := inst.BrowseCatalog(ctx, BrowseQuery{Kind: "explore", Filters: map[string]string{"category": "recommend"}, Page: 2})
		if err != nil {
			t.Fatalf("explore page 2: %v", err)
		}
		if len(exp2.Cards) != 2 || exp2.Cards[0].AuthorID != "dabechen" || exp2.Cards[1].AuthorID != "aljvd" {
			t.Fatalf("explore page 2 = %+v, want [dabechen aljvd]", exp2)
		}

		mu.Lock()
		gotTopical := topicalHits
		gotGrid := gridHits
		gotProfiles := profileHits
		mu.Unlock()

		if gotTopical != 0 || topicalAfterP1 != 0 {
			t.Fatalf("topical_explore hits = %d (after p1=%d), want 0 when /explore/ SSR already succeeded", gotTopical, topicalAfterP1)
		}
		if gotGrid != 0 || gridAfterP1 != 0 {
			t.Fatalf("explore_grid hits = %d, want 0 when /explore/ SSR already succeeded", gotGrid)
		}
		if gotProfiles != 0 {
			t.Fatalf("curated profile endpoints hit %d times, want 0", gotProfiles)
		}
	})

	t.Run("handles_real_sized_1_7mb_explore_ssr_within_moejs_memory_and_time_limits", func(t *testing.T) {
		var medias []map[string]any
		pad := strings.Repeat("x", 35000)
		for i := 0; i < 20; i++ {
			code := fmt.Sprintf("DC9bigE%04d", i)
			p := makePost(code, fmt.Sprintf("creator_%02d", i), fmt.Sprintf("Explore post %d", i))
			p["dash_manifest_pad"] = pad
			medias = append(medias, map[string]any{"media": p})
		}
		inner, _ := json.Marshal(map[string]any{
			"sectional_items": []map[string]any{
				{
					"layout_type": "media_grid",
					"layout_content": map[string]any{
						"medias": medias,
					},
				},
			},
			"more_available": true,
			"next_max_id":    "0",
		})
		respField, _ := json.Marshal(string(inner))
		bigExploreHTML := `<!DOCTYPE html><html><head>` + strings.Repeat("a", 400000) +
			`</head><body><script type="application/json">{"result":{"response":` +
			string(respField) + `,"status_code":200}}</script>` +
			strings.Repeat("b", 300000) + `</body></html>`
		spaShell := `<!DOCTYPE html><html><body>` + strings.Repeat("s", 850000) + `</body></html>`

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/api/v1/discover/topical_explore/":
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				_, _ = w.Write([]byte(spaShell))
			case r.Method == http.MethodGet && r.URL.Path == "/explore/":
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				_, _ = w.Write([]byte(bigExploreHTML))
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		reg, _ := installInsPlugin(t)
		defer reg.Close()
		inst, err := reg.NewInstance("ins", RuntimeConfig{BaseURL: srv.URL, ProfileDir: t.TempDir(), Direct: true})
		if err != nil {
			t.Fatalf("NewInstance: %v", err)
		}
		defer inst.Close()
		if err := inst.ImportCookie("sessionid=sess_big_1; csrftoken=csrf_big_1; ds_user_id=91099"); err != nil {
			t.Fatalf("ImportCookie: %v", err)
		}

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		t0 := time.Now()
		page, err := inst.BrowseCatalog(ctx, BrowseQuery{Kind: "explore", Filters: map[string]string{"category": "recommend"}, Page: 1})
		elapsed := time.Since(t0)
		if err != nil {
			t.Fatalf("Explore 1.7MB SSR failed after %v: %v", elapsed, err)
		}
		if len(page.Cards) != 20 {
			t.Fatalf("Explore 1.7MB SSR returned %d cards in %v, want 20", len(page.Cards), elapsed)
		}
		t.Logf("Explore 1.7MB SSR parsed %d cards in %v", len(page.Cards), elapsed)
	})
}

// 已关注 shows only what the account follows: Instagram answers the
// following feed's first page without pagination_source with its
// recommendations, so an account that follows no one saw strangers' posts
// there; the site shows it empty.
func TestInsPluginFollowingFeedShowsNoRecommendations(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	stranger := map[string]any{
		"pk": insShortcodeToPK("DC9stranger"), "code": "DC9stranger", "media_type": 1, "taken_at": 1797800000,
		"caption": map[string]any{"text": "a stranger's post"},
		"user":    map[string]any{"pk": "5001", "username": "stranger", "friendship_status": map[string]any{"following": false}},
		"image_versions2": map[string]any{"candidates": []map[string]any{
			{"url": "https://scontent.cdninstagram.com/p/DC9stranger.jpg", "width": 640, "height": 800}}},
	}
	relay := func(w http.ResponseWriter, edges []map[string]any) {
		raw, _ := json.Marshal(map[string]any{"data": map[string]any{"xdt_api__v1__feed__timeline__connection": map[string]any{
			"edges": edges, "page_info": map[string]any{"has_next_page": false, "end_cursor": ""}}}})
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write(append([]byte("for (;;);"), raw...))
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/accounts/onetap/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<html><body><script>["LSD",[],{"token":"lsd_f1"}],["DTSGInitialData",[],{"token":"dtsg_f1"}]</script></body></html>`))
		case r.URL.Path == "/graphql/query":
			_ = r.ParseForm()
			var vars struct {
				Variant string            `json:"variant"`
				Data    map[string]string `json:"data"`
			}
			_ = json.Unmarshal([]byte(r.PostForm.Get("variables")), &vars)
			if vars.Variant == "following" && vars.Data["pagination_source"] == "following" {
				relay(w, []map[string]any{})
				return
			}
			relay(w, []map[string]any{{"node": map[string]any{"media": stranger}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	reg, _ := installInsPlugin(t)
	defer reg.Close()
	inst, err := reg.NewInstance("ins", RuntimeConfig{BaseURL: srv.URL, ProfileDir: t.TempDir(), Direct: true})
	if err != nil {
		t.Fatalf("NewInstance: %v", err)
	}
	defer inst.Close()
	if err := inst.ImportCookie("sessionid=sess_f1; csrftoken=csrf_f1; ds_user_id=91009"); err != nil {
		t.Fatalf("ImportCookie: %v", err)
	}
	for _, q := range []BrowseQuery{
		{Kind: "home", Filters: map[string]string{"feed": "following"}, Page: 1},
		{Kind: "explore", Filters: map[string]string{"category": "following"}, Page: 1},
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		page, err := inst.BrowseCatalog(ctx, q)
		cancel()
		if err != nil || len(page.Cards) != 0 {
			t.Fatalf("%s %v = %+v, %v; want no posts", q.Kind, q.Filters, page.Cards, err)
		}
	}
}
