package livehub

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"douyin/internal/dy"
	"douyin/internal/live"
)

// areaLister is a hotLister that also lists its rooms by area.
type areaLister interface {
	Areas(ctx context.Context) ([]live.Area, error)
	AreaRooms(ctx context.Context, area string, page int) (rooms []live.SearchRoom, more bool, err error)
}

// Areas are the parts platform sorts its rooms into, none for a platform that
// only has the list of the most watched (#1680).
func (h *Hub) Areas(ctx context.Context, platform live.Platform) ([]live.Area, error) {
	if platform == live.PlatformDouyin {
		if h.dy == nil {
			return nil, nil
		}
		return douyinAreas(h.dy.LiveCategories(ctx), ""), nil
	}
	if p, ok := h.providers[platform].(areaLister); ok {
		return p.Areas(ctx)
	}
	return nil, nil
}

// AreaRooms pages through the rooms on air in one of platform's Areas, as Hot
// does.
func (h *Hub) AreaRooms(ctx context.Context, platform live.Platform, area string) dy.Pager[live.SearchRoom] {
	return h.roomsOf(ctx, platform, area, hotBudget)
}

func (p *douyuProvider) Areas(ctx context.Context) ([]live.Area, error) { return p.c.Areas(ctx) }

func (p *douyuProvider) AreaRooms(ctx context.Context, area string, page int) ([]live.SearchRoom, bool, error) {
	return p.c.AreaRooms(ctx, area, page)
}

// A Bilibili area's ID is group/area, area 0 being the whole group.
func (p *biliProvider) Areas(ctx context.Context) ([]live.Area, error) {
	if p.h.bili == nil {
		return nil, nil
	}
	groups, err := p.h.bili.LiveAreas(ctx)
	if err != nil {
		return nil, err
	}
	var out []live.Area
	for _, g := range groups {
		group := live.Area{ID: fmt.Sprintf("%d/0", g.ID), Name: g.Name}
		for _, a := range g.Areas {
			group.Children = append(group.Children, live.Area{ID: fmt.Sprintf("%d/%d", g.ID, a.ID), Name: a.Name})
		}
		out = append(out, group)
	}
	return out, nil
}

func (p *biliProvider) AreaRooms(ctx context.Context, area string, page int) ([]live.SearchRoom, bool, error) {
	var groupID, areaID int64
	if _, err := fmt.Sscanf(area, "%d/%d", &groupID, &areaID); err != nil {
		return nil, false, err
	}
	list, more, err := p.h.bili.LiveAreaRooms(ctx, groupID, areaID, page)
	rooms := make([]live.SearchRoom, len(list))
	for i, r := range list {
		rooms[i] = biliRoom(r)
	}
	return rooms, more, err
}

// douyinAreas names each partition type:id, after its top one's, which
// Douyin's list asks for beside it: 4:103/1:1010014.
func douyinAreas(tree []dy.LiveCategory, top string) []live.Area {
	var out []live.Area
	for _, node := range tree {
		id := fmt.Sprintf("%d:%s", node.Partition.Type, node.Partition.ID)
		under := top
		if under == "" {
			under = id
		} else {
			id = top + "/" + id
		}
		out = append(out, live.Area{ID: id, Name: node.Partition.Title, Children: douyinAreas(node.Children, under)})
	}
	return out
}

func douyinPartitions(area string) (top, sub dy.LivePartition) {
	parse := func(s string) dy.LivePartition {
		typ, id, _ := strings.Cut(s, ":")
		n, _ := strconv.Atoi(typ)
		return dy.LivePartition{ID: id, Type: n}
	}
	first, second, nested := strings.Cut(area, "/")
	if nested {
		sub = parse(second)
	}
	return parse(first), sub
}
