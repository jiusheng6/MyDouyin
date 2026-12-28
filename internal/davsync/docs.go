package davsync

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// HubDoc is the hub's file. The apps keep it in different folders.
const HubDoc = "hub.json"

// EditDoc hands a data file's content to edit, nil when there is none, and
// keeps what edit returns unless that is nil. A store that has the file open
// does so itself, or it would save over the change.
type EditDoc func(ctx context.Context, path string, edit func([]byte) []byte) error

// docList is one list of a data file, its entries the rows to sync.
type docList struct {
	set   string
	field string   // the member holding the list, "" for the file itself
	key   []string // the members naming an entry, the last never empty; nil for an object's own keys
	plain bool     // a list of strings, each its own key
	time  []string // the members saying when an entry changed, the latest counting
	// created says time is only when an entry was made.
	created bool
	// local are members of this device alone: no change to sync, and kept as
	// they are here when the entry comes from elsewhere.
	local  []string
	union  string               // an object member that adds up over devices
	newest bool                 // kept newest first
	here   func(id string) bool // an entry only this device can use
}

const (
	setHistory = "history"
	setLibrary = "library"
)

var docs = map[string][]docList{
	HubDoc: {
		{set: setHistory, field: "watched", key: []string{"src", "id"}, time: []string{"at"}},
		{set: setLibrary, field: "bookmarks", key: []string{"src", "id"}, time: []string{"savedAt"}, created: true},
		{set: setLibrary, field: "folders", key: []string{"id"}, time: []string{"createdAt"}, created: true},
	},
	"Douyin/tvbox/tvbox-history.json": {
		{set: setHistory, key: []string{"siteKey", "vodId"}, time: []string{"updatedAt"}, newest: true},
	},
	"Douyin/tvbox/tvbox-favorites.json": {
		{set: setLibrary, key: []string{"siteKey", "vodId"}, time: []string{"addedAt"}, created: true, newest: true},
	},
	"Douyin/tvbox/tvbox-state.json": {
		{set: setLibrary, field: "subscriptions", key: []string{"url"}, time: []string{"addedAt"}, created: true, local: []string{"id", "updatedAt"},
			here: func(url string) bool { return !strings.HasPrefix(url, "http") }},
		{set: setLibrary, field: "libraries", key: []string{"username", "rootPath", "baseUrl"}, time: []string{"addedAt"}, created: true, local: []string{"id", "token"}},
		{set: setLibrary, field: "skipRules"},
	},
	"Douyin/live-follows.json": {
		{set: setLibrary, field: "channels", key: []string{"platform", "roomId"}, time: []string{"createdAt"}, created: true, local: []string{"id"}},
		{set: setLibrary, field: "customGroups", plain: true},
	},
	"Douyin/fanqie/fanqie-shelf.json": {
		{set: setLibrary, field: "items", key: []string{"source_id", "book_id"}, time: []string{"updated_at", "last_read_at", "local_read_at"},
			local: []string{"cloud_progress", "has_update", "chapter_total", "score"}},
		{set: setLibrary, field: "bookmarks", key: []string{"id"}, time: []string{"updated_at", "created_at"}},
		{set: setLibrary, field: "video_favorites", key: []string{"series_id"}, time: []string{"updated_at", "collected_at"}},
	},
	"Douyin/ximalaya-subs.json": {
		{set: setLibrary, key: []string{"id"}},
	},
	"Douyin/comic-shelf.json": {
		{set: setLibrary, key: []string{"sourceKey", "comicId"}, time: []string{"updatedAt", "addedAt"},
			local: []string{"hasUpdate", "latestUpdateTime", "totalChapters"}, newest: true},
	},
	"Douyin/comic-progress.json": {
		{set: setLibrary, time: []string{"updatedAt"}},
	},
	// B 站's blacklist and 减少推荐 (#1678). An author known by name alone has
	// mid 0, which names nobody elsewhere.
	"Douyin/dislike-filter.json": {
		{set: setLibrary, field: "blocked_authors", key: []string{"mid"}, time: []string{"blocked_at"}, created: true,
			here: func(mid string) bool { return mid == "0" }},
		{set: setLibrary, field: "muted_topics", plain: true},
	},
}

// pluginHistory is a plugin's plugin.HistoryStore. The hongguo and ximalaya
// files named alike have no variant_id, so nothing of theirs is a row.
var (
	pluginHistoryPath = regexp.MustCompile(`^Douyin/[A-Za-z0-9._-]+-history\.json$`)
	pluginHistory     = []docList{{set: setHistory, key: []string{"variant_id"}, time: []string{"updated_at"}, union: "watched"}}
)

func docLists(path string) []docList {
	if l, ok := docs[path]; ok {
		return l
	}
	if pluginHistoryPath.MatchString(path) {
		return pluginHistory
	}
	return nil
}

// listOf is the list a row's key belongs to, and the rest of the key.
func listOf(key string) (path string, list docList, id string, ok bool) {
	parts := strings.SplitN(key, "#", 3)
	if len(parts) != 3 {
		return "", docList{}, "", false
	}
	for _, l := range docLists(parts[0]) {
		if l.field == parts[1] {
			return parts[0], l, parts[2], true
		}
	}
	return "", docList{}, "", false
}

// wipedRows is how many entries a list may lose at once and end up empty for
// that to be somebody taking them out.
const wipedRows = 5

func listKey(key string) string {
	path, l, _, _ := listOf(key)
	return path + "#" + l.field
}

// DocSets are the watch history and the library, favourites, follows and
// shelves, of the data files in profileDir, which a companion File's path has
// as Douyin.
func DocSets(profileDir string, edit EditDoc) []Set {
	return []Set{docSet(setHistory, profileDir, edit), docSet(setLibrary, profileDir, edit)}
}

func docSet(name, profileDir string, edit EditDoc) Set {
	return Set{
		Name: name,
		Read: func(ctx context.Context) (map[string]Local, func([]string) []string, error) {
			paths := slices.Collect(maps.Keys(docs))
			found, _ := filepath.Glob(filepath.Join(profileDir, "*-history.json"))
			for _, f := range found {
				paths = append(paths, "Douyin/"+filepath.Base(f))
			}
			rows, here := map[string]Local{}, map[string]bool{}
			var cleared map[string]time.Time // the hub's sources whose history was cleared by hand
			for _, path := range paths {
				lists := slices.DeleteFunc(slices.Clone(docLists(path)), func(l docList) bool { return l.set != name })
				if len(lists) == 0 {
					continue
				}
				err := edit(ctx, path, func(b []byte) []byte {
					d, ok := parseDoc(b)
					if !ok {
						return nil
					}
					here[path] = true
					if path == HubDoc {
						_ = json.Unmarshal(d["cleared"], &cleared)
					}
					for _, l := range lists {
						for _, e := range d.entries(l) {
							if e.id != "" && (l.here == nil || !l.here(e.id)) {
								rows[path+"#"+l.field+"#"+e.id] = Local{V: e.v, T: l.at(e.v), Created: l.created}
							}
						}
					}
					return nil
				})
				if err != nil {
					return nil, nil, err
				}
			}
			return rows, func(gone []string) []string {
				left, lost := map[string]int{}, map[string]int{}
				for k := range rows {
					left[listKey(k)]++
				}
				for _, k := range gone {
					lost[listKey(k)]++
				}
				return slices.DeleteFunc(gone, func(k string) bool {
					path, _, id, _ := listOf(k)
					src, _, _ := strings.Cut(id, "|")
					_, byHand := cleared[src]
					// A file that is gone, as an uninstalled plugin's, deletes
					// nothing. Nor does a list empty all at once: a file damaged
					// by a power cut opens so, and would empty every device.
					list := listKey(k)
					return !here[path] || left[list] == 0 && lost[list] > wipedRows && !(path == HubDoc && byHand)
				})
			}, nil
		},
		Hash: func(key string, v json.RawMessage) string {
			_, l, _, _ := listOf(key)
			return hashJSON(v, l.local)
		},
		Takes: func(key string) bool { _, l, _, ok := listOf(key); return ok && l.set == name },
		Apply: func(ctx context.Context, rows map[string]json.RawMessage) error {
			byPath := map[string][]string{}
			for k := range rows {
				path, _, _, _ := listOf(k)
				byPath[path] = append(byPath[path], k)
			}
			for path, keys := range byPath {
				err := edit(ctx, path, func(b []byte) []byte {
					d, ok := parseDoc(b)
					if !ok {
						d = doc{}
					}
					for _, l := range docLists(path) {
						in := map[string]json.RawMessage{}
						for _, k := range keys {
							if _, kl, id, _ := listOf(k); kl.field == l.field {
								in[id] = rows[k]
							}
						}
						if len(in) > 0 {
							d.merge(l, in)
						}
					}
					return d.bytes()
				})
				if err != nil {
					return err
				}
			}
			return nil
		},
	}
}

// doc is a data file taken apart one level: its members, or the file itself
// under "" when it is a list.
type doc map[string]json.RawMessage

func parseDoc(b []byte) (doc, bool) {
	b = bytes.TrimSpace(b)
	if len(b) == 0 {
		return nil, false
	}
	if b[0] == '[' {
		return doc{"": slices.Clone(b)}, json.Valid(b)
	}
	var d doc
	if json.Unmarshal(b, &d) != nil || d == nil {
		return nil, false
	}
	return d, true
}

func (d doc) bytes() []byte {
	if l, ok := d[""]; ok {
		return l
	}
	b, _ := json.MarshalIndent(d, "", "  ")
	return b
}

type docEntry struct {
	id string // "" for one without a name, which stays but does not sync
	v  json.RawMessage
}

func (d doc) entries(l docList) []docEntry {
	var out []docEntry
	if l.key == nil && !l.plain { // an object, by its own keys
		m := map[string]json.RawMessage(d)
		if l.field != "" {
			m = nil
			_ = json.Unmarshal(d[l.field], &m)
		}
		for _, k := range slices.Sorted(maps.Keys(m)) {
			out = append(out, docEntry{id: k, v: m[k]})
		}
		return out
	}
	var list []json.RawMessage
	_ = json.Unmarshal(d[l.field], &list)
	for _, v := range list {
		e := docEntry{v: v}
		if l.plain {
			_ = json.Unmarshal(v, &e.id)
		} else {
			e.id = l.idOf(v)
		}
		out = append(out, e)
	}
	return out
}

func (l docList) idOf(v json.RawMessage) string {
	var m map[string]any
	if json.Unmarshal(v, &m) != nil {
		return ""
	}
	parts := make([]string, len(l.key))
	for i, k := range l.key {
		if s := m[k]; s != nil {
			parts[i] = fmt.Sprint(s)
		}
	}
	if parts[len(parts)-1] == "" {
		return ""
	}
	return strings.Join(parts, "|")
}

// at is when the entry v changed, in Unix milliseconds.
func (l docList) at(v json.RawMessage) int64 {
	if len(l.time) == 0 {
		return 0
	}
	var m map[string]json.RawMessage
	_ = json.Unmarshal(v, &m)
	var out int64
	for _, k := range l.time {
		var t time.Time
		var ms int64
		if json.Unmarshal(m[k], &t) == nil && t.Year() > 1970 {
			out = max(out, t.UnixMilli())
		} else if json.Unmarshal(m[k], &ms) == nil {
			out = max(out, ms)
		}
	}
	return out
}

// merge puts in's entries into the list l of d, by their ids; an empty one is
// taken out.
func (d doc) merge(l docList, in map[string]json.RawMessage) {
	had := d.entries(l)
	out := make([]docEntry, 0, len(had)+len(in))
	for _, e := range had {
		v, ok := in[e.id]
		if !ok || e.id == "" {
			out = append(out, e)
			continue
		}
		delete(in, e.id)
		if len(v) > 0 {
			out = append(out, docEntry{id: e.id, v: l.over(e.v, v)})
		}
	}
	for _, id := range slices.Sorted(maps.Keys(in)) {
		if v := in[id]; len(v) > 0 {
			out = append(out, docEntry{id: id, v: v})
		}
	}
	if l.newest {
		slices.SortStableFunc(out, func(a, b docEntry) int { return int(max(-1, min(1, l.at(b.v)-l.at(a.v)))) })
	}
	if l.key == nil && !l.plain {
		m := make(map[string]json.RawMessage, len(out))
		for _, e := range out {
			m[e.id] = e.v
		}
		if l.field == "" {
			clear(d)
			maps.Copy(d, m)
			return
		}
		d[l.field], _ = json.Marshal(m)
		return
	}
	list := make([]json.RawMessage, len(out))
	for i, e := range out {
		list[i] = e.v
	}
	d[l.field], _ = json.MarshalIndent(list, "", "  ")
}

// over is the entry in as it goes over mine: this device's own members stay,
// and what adds up does.
func (l docList) over(mine, in json.RawMessage) json.RawMessage {
	if len(l.local) == 0 && l.union == "" {
		return in
	}
	var a, b map[string]json.RawMessage
	if json.Unmarshal(mine, &a) != nil || json.Unmarshal(in, &b) != nil {
		return in
	}
	for _, k := range l.local {
		if v, ok := a[k]; ok {
			b[k] = v
		} else {
			delete(b, k)
		}
	}
	if l.union != "" && a[l.union] != nil {
		both := map[string]json.RawMessage{}
		_ = json.Unmarshal(a[l.union], &both)
		_ = json.Unmarshal(b[l.union], &both)
		b[l.union], _ = json.Marshal(both)
	}
	out, _ := json.Marshal(b)
	return out
}

// HashJSON is a Set's Hash for rows of plain JSON.
func HashJSON(_ string, v json.RawMessage) string { return hashJSON(v, nil) }

// hashJSON is a digest of v that its layout and the order of its members do
// not change, without the members skip; "" for nothing.
func hashJSON(v json.RawMessage, skip []string) string {
	if len(v) == 0 {
		return ""
	}
	dec := json.NewDecoder(bytes.NewReader(v))
	dec.UseNumber() // an id past 2^53 is not its neighbour
	var x any
	_ = dec.Decode(&x)
	if m, ok := x.(map[string]any); ok {
		for _, k := range skip {
			delete(m, k)
		}
	}
	b, _ := json.Marshal(x)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}
