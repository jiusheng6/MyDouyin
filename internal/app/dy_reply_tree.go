package app

import "douyin/internal/dy"

// orderReplyTree arranges flat replies so a reply follows the reply it answers,
// and reports each reply's nesting depth alongside it. Douyin's reply endpoint
// returns a root comment's replies as one flat list, but gives each reply the
// ID of the reply it answered in reply_to_reply_id: the parent chain is already
// there, no extra request is needed. Replies whose parent is not in the loaded
// pages (or forms a cycle) stay at the top level, and no reply is ever dropped.
func orderReplyTree(items []dy.Comment) ([]dy.Comment, []int) {
	n := len(items)
	out := make([]dy.Comment, 0, n)
	depths := make([]int, 0, n)
	if n == 0 {
		return out, depths
	}
	index := make(map[string]int, n)
	for i, c := range items {
		if c.ID != "" {
			if _, exists := index[c.ID]; !exists {
				index[c.ID] = i
			}
		}
	}
	children := make([][]int, n)
	parent := make([]int, n)
	for i := range parent {
		parent[i] = -1
	}
	for i, c := range items {
		if c.ReplyToReplyID == "" || c.ReplyToReplyID == c.ID {
			continue
		}
		if p, ok := index[c.ReplyToReplyID]; ok {
			parent[i] = p
			children[p] = append(children[p], i)
		}
	}
	visited := make([]bool, n)
	var walk func(i, depth int)
	walk = func(i, depth int) {
		visited[i] = true
		out = append(out, items[i])
		depths = append(depths, depth)
		for _, c := range children[i] {
			if !visited[c] {
				walk(c, depth+1)
			}
		}
	}
	for i := range items {
		if parent[i] < 0 && !visited[i] {
			walk(i, 0)
		}
	}
	// Any unvisited reply sits on a malformed cycle; break it at each remaining
	// index so the list still shows every reply the server sent.
	for i := range items {
		if !visited[i] {
			walk(i, 0)
		}
	}
	return out, depths
}
