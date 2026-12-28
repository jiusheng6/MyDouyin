package comic

import (
	"bytes"
	"context"
	"fmt"
	"image/color"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// A saved chapter reads after a restart with its site gone, one not saved does
// not, and deleting it leaves nothing behind.
func TestSavedChapterReadsWithoutItsSource(t *testing.T) {
	picture := makeTestPNG(t, 4, 4, color.NRGBA{R: 12, G: 34, B: 56, A: 255})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(picture)
	}))
	defer srv.Close()
	script := fmt.Sprintf(`
class Offline extends ComicSource {
  name = "Offline"
  key = "off"
  version = "1.0.0"
  comic = {
    loadInfo: async (id) => { await Network.get(%[1]q + "/info", {}); return { title: "晴天", cover: %[1]q + "/cover.png", chapters: { e1: "第1话", e2: "第2话" } } },
    loadEp: async (id, ep) => { await Network.get(%[1]q + "/ep", {}); return { images: [%[1]q + "/" + ep + "/1.png", %[1]q + "/" + ep + "/2.png"] } }
  }
}`, srv.URL)
	dir, ctx := t.TempDir(), context.Background()
	m := NewManager(dir, "")
	if _, err := m.InstallSourceScript(script, srv.URL, "", true); err != nil {
		t.Fatal(err)
	}
	var done, total int
	if err := m.SaveChapter(ctx, "off", "c1", "e1", func(d, n int, _ int64) { done, total = d, n }); err != nil {
		t.Fatal(err)
	}
	if done != 2 || total != 2 {
		t.Fatalf("reported %d of %d pages", done, total)
	}
	_ = m.Close()
	srv.Close()

	m = NewManager(dir, "")
	defer m.Close()
	ch, err := m.ChapterPages(ctx, "off", "c1", "e1")
	if err != nil || len(ch.Pages) != 2 || ch.ComicTitle != "晴天" || ch.NextID != "e2" {
		t.Fatalf("saved chapter = %+v, %v", ch, err)
	}
	for _, ticket := range []ImageTicket{
		{SourceKey: "off", ComicID: "c1", ChapterID: "e1", ImageKey: ch.Pages[1].ImageKey},
		{SourceKey: "off", ComicID: "c1", ImageKey: srv.URL + "/cover.png", Thumb: true},
	} {
		if data, ct, err := m.FetchImage(ctx, ticket); err != nil || ct != "image/png" || !bytes.Equal(data, picture) {
			t.Errorf("%s = %q, %d bytes, %v", ticket.ImageKey, ct, len(data), err)
		}
	}
	if d, err := m.Detail(ctx, "off", "c1"); err != nil || d.Title != "晴天" {
		t.Errorf("detail = %+v, %v", d.ComicSummary, err)
	}
	if _, err := m.ChapterPages(ctx, "off", "c1", "e2"); err == nil {
		t.Error("a chapter that was not saved opened without its site")
	}
	if err := m.RemoveSavedChapter("off", "c1", "e1"); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(filepath.Join(dir, offlineDir)); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}
