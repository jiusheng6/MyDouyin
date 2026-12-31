package plugin

import (
	"bytes"
	"context"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestScaffoldTemplatesPassVerify(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	schema := manifestSchema(t)
	var names []string
	for _, tpl := range ScaffoldTemplates() {
		names = append(names, tpl.Name)
		t.Run(tpl.Name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "my-site")
			if err := Scaffold("my-site", tpl.Name, dir); err != nil {
				t.Fatal(err)
			}
			inst, err := LoadDir(dir, RuntimeConfig{})
			if err != nil {
				t.Fatal(err)
			}
			defer inst.Close()
			if rep := Verify(ctx, inst, false); !rep.OK {
				t.Fatalf("verify = %+v", rep)
			}
			// The sample data is in the script, so probing stays off the network.
			rep := Verify(ctx, inst, true)
			if step, reason := failedStep(rep); !rep.OK {
				t.Fatalf("verify --probe fails %s: %s", step, reason)
			}
			for _, w := range rep.Warnings {
				if strings.Contains(w, "capabilities") || strings.Contains(w, "allowedHosts") {
					t.Errorf("warning: %s", w)
				}
			}

			read := func(name string) []byte {
				raw, err := os.ReadFile(filepath.Join(dir, name))
				if err != nil {
					t.Fatal(err)
				}
				return raw
			}
			if err := schema.check(read("manifest.json")); err != nil {
				t.Error(err)
			}
			script := string(read("plugin.ts"))
			if !strings.HasPrefix(script, `/// <reference path="./mydouyin-plugin.d.ts" />`) || !strings.Contains(script, "host.env()") || !strings.Contains(script, "host.supports(") || strings.Contains(script, "__") {
				t.Errorf("plugin.ts:\n%s", script)
			}
			read("mydouyin-plugin.d.ts")
			if svg := string(read("icon.svg")); !strings.Contains(svg, `viewBox="64 64 896 896"`) || !strings.Contains(svg, `rx="206"`) || strings.Contains(svg, "<text") {
				t.Errorf("icon.svg:\n%s", svg)
			}
			icon := read("icon.png")
			if err := CheckIconPNGTransparentCorners(icon); err != nil {
				t.Error(err)
			}
			if cfg, err := png.DecodeConfig(bytes.NewReader(icon)); err != nil || cfg.Width != 128 || cfg.Height != 128 {
				t.Errorf("icon.png = %+v, %v", cfg, err)
			}
			useScaffold(t, inst)
		})
	}
	if want := []string{"vod", "short-drama", "video", "masonry", "timeline", "reader", "comic", "audio"}; !slices.Equal(names, want) {
		t.Errorf("templates = %v, want %v", names, want)
	}
}

// useScaffold goes the way a user does: a card, its detail, then what the
// capabilities open.
func useScaffold(t *testing.T, inst Instance) {
	t.Helper()
	ctx := context.Background()
	m := inst.Manifest()
	must := func(what string, ok bool, got any, err error) {
		t.Helper()
		if err != nil || !ok {
			t.Fatalf("%s = %+v, %v", what, got, err)
		}
	}
	next, err := inst.HomeFeed(ctx, "3")
	must("last home page", !next.HasMore && len(next.Sections[0].Cards) > 0, next, err)
	found, err := inst.BrowseCatalog(ctx, BrowseQuery{Query: "36", Page: 1})
	must("search", len(found.Cards) == 1, found, err)

	page, err := inst.BrowseCatalog(ctx, BrowseQuery{Page: 1})
	must("catalog", page.HasMore, page, err)
	for _, card := range page.Cards[:3] {
		d, err := inst.Detail(ctx, card.ID)
		must("detail", d.Card.ID == card.ID, d, err)
		if card.ContentKind == ContentKindGallery {
			must("gallery", len(d.Images) > 0, d, nil)
			continue
		}
		eps, err := inst.AllEpisodes(ctx, card.ID)
		must("episodes", len(eps) > 0, eps, err)
		last := eps[len(eps)-1]
		switch {
		case m.HasCapability(CapReader):
			r := inst.(ChapterReader)
			err := r.SaveChapterProgress(ctx, ChapterProgress{BookID: card.ID, ItemID: last.ID, Paragraph: 2})
			must("save progress", true, nil, err)
			ch, err := r.ReadChapter(ctx, card.ID, "")
			must("chapter", ch.ItemID == last.ID && ch.Paragraph == 2 && ch.Format == "markdown" && ch.Markdown != "" && len(ch.Paragraphs) > 0, ch, err)
		case m.HasCapability(CapComic):
			r := inst.(ComicReader)
			err := r.SaveComicProgress(ctx, ComicProgress{BookID: card.ID, ChapterID: last.ID, PageIndex: 3})
			must("save progress", true, nil, err)
			ch, err := r.ComicChapter(ctx, card.ID, "")
			must("comic chapter", ch.ChapterID == last.ID && ch.PageIndex == 3 && len(ch.Pages) > 0, ch, err)
		default:
			st, err := inst.ResolvePlayable(ctx, eps[0].Token, "backup")
			must("stream", strings.HasPrefix(st.StreamURL, "https://") && st.ProviderID == "backup" && len(st.Lines) == 2, st, err)
			res, err := inst.ResolveEpisode(ctx, eps[0].Token)
			must("lines", len(res.Lines) == 2, res, err)
		}
		if m.HasCapability(CapDanmaku) {
			dm, err := inst.Danmaku(ctx, DanmakuRequest{EpisodeID: eps[0].ID})
			must("danmaku", len(dm) > 0, dm, err)
		}
	}
	if m.HasCapability(CapShortDrama) {
		feed, err := inst.ShortDramaFeed(ctx, "hot", "", 5)
		must("short feed", len(feed.Items) == 5 && feed.HasMore && feed.NextCursor == "5", feed, err)
	}
	if m.HasCapability(CapComments) {
		c := inst.(Commenter)
		root, err := c.Comments(ctx, "w1", "", "", "")
		must("comments", len(root.Comments) > 0, root, err)
		replies, err := c.Comments(ctx, "w1", "", root.Comments[0].ID, "")
		must("replies", len(replies.Replies) > 0, replies, err)
	}
	if m.HasCapability(CapInteract) {
		err := inst.(Interactor).Interact(ctx, "w1", InteractLike, true)
		must("like", true, nil, err)
		d, err := inst.Detail(ctx, "w1")
		must("liked", d.Social != nil && d.Social.Liked, d.Social, err)
	}
}

func TestScaffoldRefuses(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	kept := filepath.Join(dir, "plugin.ts")
	if err := os.WriteFile(kept, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ id, template, dir, want string }{
		{"site", "vod", dir, "不是空的"},
		{"site", "vod", kept, "不能写入"},
		{"../site", "vod", filepath.Join(dir, "a"), "插件 ID"},
		{"xhs", "vod", filepath.Join(dir, "a"), "官方插件"},
		{"site", "movie", filepath.Join(dir, "a"), "short-drama"},
	} {
		if err := Scaffold(tc.id, tc.template, tc.dir); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("Scaffold(%q, %q) = %v, want %q", tc.id, tc.template, err, tc.want)
		}
	}
	if raw, _ := os.ReadFile(kept); string(raw) != "mine" {
		t.Errorf("the existing file became %q", raw)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("a refused scaffold left %d entries", len(entries))
	}
}
