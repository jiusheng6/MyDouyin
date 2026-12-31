package plugin

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"
)

// A highlight covers its paragraph as weread.qq.com's reader counts it, in
// characters of the decrypted XHTML, tags inside it included (#1785).
func TestWeReadChapterNotes1785(t *testing.T) {
	t.Parallel()
	plain := `<html><body><p>标题一</p><p class="c">第一段正文<b>加粗</b>内容。</p><p>第二段 &amp; 正文。</p><p><img src="https://res.weread.qq.com/p.jpg" data-w="800"/></p></body></html>`
	at := func(s string) int { return utf8.RuneCountInString(plain[:strings.Index(plain, s)]) }
	start, end := at("第一段"), at("</p><p>第二段")
	frags := wxrEpubFrags(plain)
	var postMu sync.Mutex
	posts := map[string]map[string]any{}
	getPost := func(path string) map[string]any {
		postMu.Lock()
		defer postMu.Unlock()
		return posts[path]
	}
	inst := compileWeRead(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reply := func(v any) { json.NewEncoder(w).Encode(v) }
		if r.Method == http.MethodPost {
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			postMu.Lock()
			posts[r.URL.Path] = body
			postMu.Unlock()
		}
		switch r.URL.Path {
		case "/web/book/chapter/e_0", "/web/book/chapter/e_1", "/web/book/chapter/e_3":
			w.Write([]byte(frags[strings.TrimPrefix(r.URL.Path, "/web/book/chapter/")]))
		case "/web/book/chapter/e_2":
		case "/web/book/info":
			reply(map[string]any{"bookId": "b1", "format": "epub", "version": 42})
		case "/web/book/chapterInfos":
			reply(map[string]any{"data": []any{map[string]any{"bookId": "b1", "updated": []any{map[string]any{"chapterUid": 7, "chapterIdx": 3, "title": "第七章"}}}}})
		case "/web/book/bookmarklist":
			reply(map[string]any{"updated": []any{
				map[string]any{"bookmarkId": "m1", "type": 1, "chapterUid": 7, "range": fmt.Sprintf("%d-%d", start+2, end), "markText": "段正文"},
				map[string]any{"bookmarkId": "corner", "type": 0, "chapterUid": 7, "range": "1-2"},
				map[string]any{"bookmarkId": "other", "type": 1, "chapterUid": 8, "range": "1-2"},
			}})
		case "/web/review/list":
			reply(map[string]any{"reviews": []any{map[string]any{"reviewId": "r1", "review": map[string]any{"chapterUid": 7, "range": "1-2", "abstract": "标题一", "content": "我的想法"}}}})
		case "/web/book/addBookmark":
			reply(map[string]any{"bookmarkId": "new"})
		case "/web/review/add":
			reply(map[string]any{"reviewId": "new"})
		case "/web/book/removeBookmark":
			reply(map[string]any{"succ": 1})
		default:
			reply(map[string]any{"succ": 0})
		}
	}))
	ctx := context.Background()
	notes, err := inst.ChapterNotes(ctx, "b1", "7")
	want := []ChapterNote{{ID: "r1", Thought: true, Text: "标题一", Note: "我的想法"}, {ID: "m1", Paragraph: 1, Text: "段正文"}}
	if err != nil || !slices.Equal(notes, want) {
		t.Fatalf("notes %+v, %v; want %+v", notes, err, want)
	}

	if err := inst.AddChapterNote(ctx, "b1", "7", 1, ""); err != nil {
		t.Fatal(err)
	}
	mark := getPost("/web/book/addBookmark")
	text, _ := base64.StdEncoding.DecodeString(mark["markText"].(string))
	if rng := fmt.Sprintf("%d-%d", start, end); mark["range"] != rng || string(text) != "第一段正文加粗内容。" ||
		mark["chapterIdx"] != 3.0 || mark["bookVersion"] != 42.0 || mark["type"] != 1.0 {
		t.Errorf("highlight %v (%s), want range %s", mark, text, rng)
	}
	if err := inst.AddChapterNote(ctx, "b1", "7", 1, "想法"); err != nil {
		t.Fatal(err)
	}
	if th := getPost("/web/review/add"); th["content"] != "想法" || th["isPrivate"] != 1.0 || th["range"] != mark["range"] {
		t.Errorf("thought %v", th)
	}
	if err := inst.AddChapterNote(ctx, "b1", "7", 2, ""); err != nil {
		t.Fatal(err)
	}
	if got, want := getPost("/web/book/addBookmark")["range"], fmt.Sprintf("%d-%d", at("第二段"), at("</p><p><img")); got != want {
		t.Errorf("after an entity: range %v, want %s", got, want)
	}
	postMu.Lock()
	delete(posts, "/web/book/addBookmark")
	postMu.Unlock()
	if err := inst.AddChapterNote(ctx, "b1", "7", 3, ""); err == nil || getPost("/web/book/addBookmark") != nil {
		t.Errorf("a picture was highlighted: %v, %v", getPost("/web/book/addBookmark"), err)
	}
	if err := inst.RemoveChapterNote(ctx, notes[1]); err != nil {
		t.Error(err)
	}
	if err := inst.RemoveChapterNote(ctx, notes[0]); err == nil {
		t.Error("a delete WeRead refused reads as done")
	}
}
