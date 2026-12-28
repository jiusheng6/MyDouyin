package core

import (
	"context"
	"testing"

	"douyin/internal/plugin"
)

func TestPluginLiveCardRouting(t *testing.T) {
	t.Parallel()
	p := &pluginMode{e: &env{}, inst: &plugin.BaseInstance{}}
	for _, tc := range []struct {
		kind string
		live bool
	}{
		{"tv_live", true}, {"radio", true}, {"live", true}, {"live_audio", true}, {"audio_live", true}, {"live_hls", true},
		{"drama", false}, {"movie", false}, {"audio", false}, {"podcast", false}, {"gallery", false}, {"book", false},
	} {
		card := p.catalogCard(plugin.CatalogCard{ID: "channel", ContentKind: tc.kind, Playable: true, Remarks: "program"})
		if card.IsLive != tc.live || card.Badge != "program" {
			t.Errorf("%s card = %+v", tc.kind, card)
		}
	}
}

type folderPlugin struct{ plugin.BaseInstance }

func (folderPlugin) BrowseCatalog(_ context.Context, q plugin.BrowseQuery) (plugin.BrowsePage, error) {
	if q.Filters["list"] != "d:nas:/剧集" {
		return plugin.BrowsePage{}, errBadRequest("list = " + q.Filters["list"])
	}
	return plugin.BrowsePage{Cards: []plugin.CatalogCard{{ID: "d:nas:/剧集/繁花", ContentKind: plugin.ContentKindList}, {ID: "f:nas:/剧集/a.mkv", ContentKind: "video"}}}, nil
}

func TestPluginFolderChannelListsFolder(t *testing.T) {
	t.Parallel()
	p := &pluginMode{e: &env{}, inst: &folderPlugin{}}
	page, err := p.Feed(context.Background(), FeedQuery{Channel: "folder:d:nas:/剧集"})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 2 || page.Items[0].Extra["folder"] != true || page.Items[1].Extra["folder"] != nil || page.Filters != nil {
		t.Fatalf("page = %+v", page)
	}
}
