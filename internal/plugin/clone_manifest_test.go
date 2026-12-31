package plugin

import (
	"reflect"
	"testing"
)

func TestCloneManifestPreservesAllDeclaredFieldsAndIsolatesMutations(t *testing.T) {
	f := false
	tr := true
	orig := Manifest{
		Schema:           "https://example.com/manifest.schema.json",
		ID:               "demo",
		Version:          "0.1.0",
		APIVersion:       2,
		Requires:         []string{FeatureKit},
		OptionalFeatures: []string{FeatureUISlots},
		Name:             "Demo",
		Label:            "示例",
		Layout:           LayoutTimeline,
		Player:           PlayerSpec{Flow: PlayerFlowVertical, Fit: PlayerFitCover, Title: PlayerTitleWrap},
		Timeline: &TimelineSpec{
			HandlePrefix:      "u/",
			ShowDistinctTitle: &tr,
			Composer:          &f,
			ExploreIcon:       "compass",
			ExploreHeading:    "社区",
			ExploreTiles:      []FilterOption{{Value: "all", Label: "全部"}},
			DarkAccentColor:   "#FF7849",
			CommunityPrefix:   "r/",
			PostURLs:          []string{"https://example.com/r/{community}/{id}"},
			PostIDPrefixes:    []string{"t3_"},
			VoteBar:           true,
			ThreadReplies:     true,
			CommentSorts:      []FilterOption{{Value: "top", Label: "最热"}},
			EmbedLinks:        true,
			ProfileStats:      []FilterOption{{Value: "posts", Label: "发帖"}},
			HostTranslate:     true,
		},
		Profile: ProfileSpec{
			IDLabel:       "ID：",
			LocationLabel: "地区：",
		},
		Auth: &AuthSpec{
			WebSign:             true,
			PreferWebQR:         true,
			LoginURL:            "https://example.com/login",
			WarmupURL:           "https://example.com/",
			CookieDomains:       []string{"alt.example.com"},
			ClearCookies:        []string{"sid"},
			VolatileCookies:     []string{"wd"},
			PopupHosts:          []string{"oauth.example.com"},
			SessionCookies:  []string{"sid"},
			RequiredCookies: []string{"sid", "csrf"},
			VisitorSession:  true,
			NativeUserAgent: true,
		},
	}

	got := cloneManifest(orig)
	if !reflect.DeepEqual(got, orig) {
		t.Fatalf("cloneManifest dropped or altered fields:\ngot:  %+v\nwant: %+v", got, orig)
	}

	// Mutating slices and pointer fields on the clone must not affect orig.
	got.Requires[0] = "changed"
	got.OptionalFeatures[0] = "changed"
	*got.Timeline.Composer = true
	got.Timeline.PostURLs[0] = "mutated"
	got.Profile.IDLabel = "mutated"
	got.Auth.SessionCookies[0] = "mutated"
	got.Auth.RequiredCookies[0] = "mutated"
	got.Auth.PopupHosts[0] = "mutated"

	if orig.Requires[0] != FeatureKit || orig.OptionalFeatures[0] != FeatureUISlots {
		t.Fatalf("mutating clone affected Requires/OptionalFeatures: %+v %+v", orig.Requires, orig.OptionalFeatures)
	}
	if *orig.Timeline.Composer != false || orig.Timeline.PostURLs[0] != "https://example.com/r/{community}/{id}" {
		t.Fatalf("mutating clone affected Timeline: %+v", orig.Timeline)
	}
	if orig.Profile.IDLabel != "ID：" {
		t.Fatalf("mutating clone affected Profile: %+v", orig.Profile)
	}
	if orig.Auth.SessionCookies[0] != "sid" || orig.Auth.RequiredCookies[0] != "sid" || orig.Auth.PopupHosts[0] != "oauth.example.com" {
		t.Fatalf("mutating clone affected Auth: %+v", orig.Auth)
	}
}
