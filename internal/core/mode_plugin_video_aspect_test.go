package core

import (
	"testing"

	"douyin/internal/plugin"
)

func TestPluginModeVideoCardAspectAndAuthor(t *testing.T) {
	m := plugin.Manifest{ID: "acfun", Name: "MyAcFun", Group: plugin.GroupVideoCommunity, CardAspect: "16:9", Layout: plugin.LayoutVideo}
	p := &pluginMode{e: &env{}, mode: Mode(m.ID), inst: &plugin.BaseInstance{M: m}}

	card := p.catalogCard(plugin.CatalogCard{
		ID: "ac123", Title: "横版视频", ContentKind: "video", KindLabel: "动画",
		Actors: []string{"UP主甲"}, AuthorID: "u1", Remarks: "1.2万 次播放", DurationSec: 95,
	})
	if card.Aspect != "16:9" || card.Author != "UP主甲" || card.AuthorID != "u1" {
		t.Fatalf("catalogCard aspect/author = %q/%q/%q, want 16:9 / UP主甲 / u1", card.Aspect, card.Author, card.AuthorID)
	}
	if card.DurationSec != 95 {
		t.Fatalf("DurationSec = %d, want 95", card.DurationSec)
	}
	live := p.catalogCard(plugin.CatalogCard{ID: "live:1", Title: "直播间", ContentKind: "live"})
	if live.Aspect != "16:9" || !live.IsLive {
		t.Fatalf("live card aspect=%q IsLive=%v, want 16:9 true", live.Aspect, live.IsLive)
	}
}
