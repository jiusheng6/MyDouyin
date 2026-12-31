package app

import "testing"

func TestSettingsGitHubHome(t *testing.T) {
	t.Parallel()
	var opened string
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, settingsOpen: true, settingsWasOpen: true, settingsPage: settingsAbout, openExternalURL: func(url string) error { opened = url; return nil }})
	tt := newTester(a)
	tt.Frame()
	if err := tt.Click(tl("GitHub 主页")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if opened != "https://github.com/jiusheng6/MyDouyin" {
		t.Fatalf("opened %q", opened)
	}
	if err := tt.Click(tl("查看正式版")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if opened != "https://github.com/jiusheng6/MyDouyin/releases/latest" {
		t.Fatalf("opened %q", opened)
	}
	if feedbackIssueBaseURL != "https://github.com/jiusheng6/MyDouyin/issues/new" {
		t.Fatalf("feedback points to %q", feedbackIssueBaseURL)
	}
}

func TestSettingsSponsorOpensAfdian(t *testing.T) {
	t.Parallel()
	var opened string
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, settingsOpen: true, settingsWasOpen: true, settingsPage: settingsAbout, openExternalURL: func(url string) error { opened = url; return nil }})
	tt := newTester(a)
	tt.Frame()
	tvClickScrolled(t, a, tt, tl("爱发电"))
	tt.Frame()
	if opened != sponsorURL {
		t.Fatalf("opened %q", opened)
	}
}

func TestSettingsGitHubStarInHeaderOpensRepo(t *testing.T) {
	t.Parallel()
	var opened string
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, settingsOpen: true, settingsWasOpen: true, settingsPage: settingsModes, openExternalURL: func(url string) error { opened = url; return nil }})
	tt := newTester(a)
	tt.Frame()
	if err := tt.Click("Star"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if opened != githubRepoURL {
		t.Fatalf("opened %q", opened)
	}
}

func TestSettingsSearchFindsSponsor(t *testing.T) {
	t.Parallel()
	for _, q := range []string{"赞助", "sponsor"} {
		a := withRoots(&app{pages: []*page{stub("推荐", 1)}, settingsOpen: true, settingsWasOpen: true, settingsQuery: q})
		tt := newTester(a)
		tt.Frame()
		if !tt.HasText(tl("赞助上游开发")) {
			t.Fatalf("search %q did not find the sponsor row: %q", q, tt.Texts())
		}
	}
}
