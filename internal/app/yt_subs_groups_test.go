package app

import (
	"testing"

	"douyin/internal/yt"
)

func TestYTGroupSubsByCreatorKeysAndFallbacks(t *testing.T) {
	items := []yt.Video{
		{ID: "v1", Title: "one", ChannelID: "UCa", Author: "A"},
		{ID: "v2", Title: "two", Author: "ByName"},
		{ID: "v3", Title: "three", ChannelID: "UCa"},
		{ID: "v4", Title: "four", ChannelID: "UCb"},
		{ID: "v5", Title: "five"}, // no id/author -> own fallback row, not merged with unrelated unknowns
	}
	channels := []yt.SubChannel{
		{ID: "UCb", Name: "Fallback B Name", Avatar: "https://img/b.jpg"},
	}
	groups := ytGroupSubsByCreator(items, channels)
	if len(groups) != 4 {
		t.Fatalf("groups = %d, want 4 (UCa, ByName, UCb, fallback)", len(groups))
	}
	if groups[0].id != "UCa" || len(groups[0].videos) != 2 || groups[0].videos[0].ID != "v1" || groups[0].videos[1].ID != "v3" {
		t.Fatalf("UCa group wrong: %+v", groups[0])
	}
	if groups[1].name != "ByName" || groups[1].key != "author:ByName" {
		t.Fatalf("author fallback group wrong: %+v", groups[1])
	}
	if groups[2].name != "Fallback B Name" || groups[2].avatar != "https://img/b.jpg" {
		t.Fatalf("channel fallback metadata not filled: %+v", groups[2])
	}
	if groups[3].key == groups[0].key || groups[3].name == "" {
		t.Fatalf("unknown group not independent/named: %+v", groups[3])
	}
}
