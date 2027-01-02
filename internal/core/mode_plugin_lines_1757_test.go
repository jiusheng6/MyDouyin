package core

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"douyin/internal/plugin"
)

// dongpianLines answers as 懂片帝 does: every line of the episode under an ID
// of that episode's, asked for by ID, label or provider.
type dongpianLines struct {
	*fakeDongpianInstance
	asked []string
}

func (f *dongpianLines) ResolvePlayable(_ context.Context, token, asked string) (plugin.ResolvedStream, error) {
	f.asked = append(f.asked, asked)
	var lines []plugin.LineOption
	add := func(provider, label string) {
		lines = append(lines, plugin.LineOption{
			ID: fmt.Sprintf("%s:%d", token, len(lines)), ProviderID: provider, Label: label,
			URL: "resolve://ticket", ResolveRequired: true,
		})
	}
	add("official-v", "1080P-官方V")
	add("bytevod-cloudflare", "海外-官方C")
	add("bytevod-cloudflare", "4K海外-官方C")
	add("", "备用线路")
	add("mirror", "镜像")
	add("mirror", "镜像")
	for i := range 29 {
		add(fmt.Sprintf("site%d", i), fmt.Sprintf("资源%d", i))
	}
	pick := lines[0]
	if i := slices.IndexFunc(lines, func(l plugin.LineOption) bool { return l.ID == asked || l.Label == asked }); i >= 0 {
		pick = lines[i]
	} else if i := slices.IndexFunc(lines, func(l plugin.LineOption) bool { return asked != "" && l.ProviderID == asked }); i >= 0 {
		pick = lines[i]
	}
	return plugin.ResolvedStream{
		StreamURL: f.cdnBase + "/ok/" + strings.ReplaceAll(pick.ID, ":", "-") + ".mp4", URLKind: "mp4",
		ProviderID: pick.ProviderID, Label: pick.Label, EpisodeToken: token, Lines: lines,
	}, nil
}

// #1757: 懂片帝's 35 lines were folded into one for each provider, and those
// naming no provider were left out.
func TestPluginListsEveryLineAndPlaysTheOnePicked(t *testing.T) {
	c := startCore(t, Config{})
	fake := registerFakeDongpian(t, c, fakeCDN(t).URL)
	inst := &dongpianLines{fakeDongpianInstance: fake}
	dm, _ := c.Plugins().Manifest("dongpian")
	c.Plugins().RegisterCustom(dm, func(m plugin.Manifest, _ plugin.RuntimeConfig, h *plugin.HistoryStore) (plugin.Instance, error) {
		fake.M, fake.Hist = m, h
		return inst, nil
	})
	play := func(episode int, quality string) (PlaySession, Quality) {
		s, _ := playAndFetch(t, c, PlayRequest{Source: ModeDongpian, ID: "av_fanren_s1", EpisodeIndex: episode, Quality: quality})
		var active []Quality
		for _, q := range s.Qualities {
			if q.Active {
				active = append(active, q)
			}
		}
		if len(s.Qualities) != 35 || len(active) != 1 {
			t.Fatalf("play %q: %d lines, active %+v, want 35 and one", quality, len(s.Qualities), active)
		}
		return s, active[0]
	}

	s, active := play(0, "")
	if active.Label != "1080P-官方V" || inst.asked[0] != "" {
		t.Fatalf("by default %+v plays, asked for as %q, want the plugin's own pick", active, inst.asked[0])
	}
	for _, q := range s.Qualities {
		if _, got := play(0, q.ID); got != q {
			q.Active = true
			if got != q {
				t.Errorf("picked %+v, %+v plays", q, got)
			}
		}
	}
	// The pick goes on to the next episode, whose lines have other IDs.
	if _, got := play(1, s.Qualities[2].ID); got.Label != "4K海外-官方C" {
		t.Errorf("the next episode plays %+v, want the line picked", got)
	}
}

// #1949: the manifest's routes are the same for every episode, and one the
// episode has no line for always opened another.
func TestPluginOffersOnlyTheRoutesTheEpisodeHas(t *testing.T) {
	c := startCore(t, Config{})
	fake := registerFakeDongpian(t, c, fakeCDN(t).URL)
	inst := &dongpianLines{fakeDongpianInstance: fake}
	dm, _ := c.Plugins().Manifest("dongpian")
	c.Plugins().RegisterCustom(dm, func(m plugin.Manifest, _ plugin.RuntimeConfig, h *plugin.HistoryStore) (plugin.Instance, error) {
		fake.M, fake.Hist = m, h
		return inst, nil
	})
	s, _ := playAndFetch(t, c, PlayRequest{Source: ModeDongpian, ID: "av_fanren_s1"})
	var got []string
	for _, r := range s.Routes {
		got = append(got, r.ID)
	}
	// Its lines have neither bytevod-lv3 nor bytevod-lv5, and none is direct.
	if want := []string{"auto", "official-v", "bytevod-cloudflare"}; !slices.Equal(got, want) {
		t.Fatalf("routes = %v, want %v", got, want)
	}
}

// A plugin that knows its lines by ID alone, one provider for all of them.
func TestPluginLineAskedForByLabelOpensFromTheList(t *testing.T) {
	c := startCore(t, Config{})
	cdn := fakeCDN(t)
	fake := registerFakeDongpian(t, c, cdn.URL)
	inst := &idOnlyLines{fake}
	dm, _ := c.Plugins().Manifest("dongpian")
	c.Plugins().RegisterCustom(dm, func(m plugin.Manifest, _ plugin.RuntimeConfig, h *plugin.HistoryStore) (plugin.Instance, error) {
		fake.M, fake.Hist = m, h
		return inst, nil
	})
	s, body := playAndFetch(t, c, PlayRequest{Source: ModeDongpian, ID: "av_fanren_s1", Quality: "标清"})
	if body != "FAKE-VIDEO:/ok/sd.mp4" || len(s.Qualities) != 2 || !s.Qualities[1].Active {
		t.Fatalf("picked 标清: %q plays, lines %+v", body, s.Qualities)
	}
}

type idOnlyLines struct{ *fakeDongpianInstance }

func (f *idOnlyLines) ResolvePlayable(context.Context, string, string) (plugin.ResolvedStream, error) {
	return plugin.ResolvedStream{
		StreamURL: f.cdnBase + "/ok/hd.mp4", URLKind: "mp4", ProviderID: "ig_cdn", Label: "高清",
		Lines: []plugin.LineOption{
			{ID: "ig_hd", ProviderID: "ig_cdn", Label: "高清", URL: f.cdnBase + "/ok/hd.mp4", URLKind: "mp4"},
			{ID: "ig_sd", ProviderID: "ig_cdn", Label: "标清", URL: f.cdnBase + "/ok/sd.mp4", URLKind: "mp4"},
		},
	}, nil
}
