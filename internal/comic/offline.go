package comic

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"douyin/internal/atomicfile"
)

// Chapters saved to read without the network (#1652), each comic's under
// comic-offline/<comic>/: the comic as detail.json with its cover, and a
// folder for each chapter, its pictures and then pages.json, which makes it
// whole. Names are hashes, as a source's ids and image keys may be anything.
// Reading takes what is here before it asks the source.
const (
	offlineDir     = "comic-offline"
	offlineWorkers = 3
	offlineTries   = 3
)

type offlineComic struct {
	Detail    ComicDetail `json:"detail"`
	CoverType string      `json:"coverType,omitempty"`
}

type offlinePage struct {
	ComicPage
	ContentType string `json:"contentType"`
}

func offlineName(id string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(id)))[:32] }

func (m *Manager) offlineComicDir(sourceKey, comicID string) string {
	return filepath.Join(m.profileDir, offlineDir, offlineName(EncodeComicID(sourceKey, comicID)))
}

func (m *Manager) offlineChapterDir(sourceKey, comicID, chapterID string) string {
	return filepath.Join(m.offlineComicDir(sourceKey, comicID), offlineName(chapterID))
}

func readOffline(path string, v any) bool {
	data, err := os.ReadFile(path)
	return err == nil && json.Unmarshal(data, v) == nil
}

func (m *Manager) offlinePages(sourceKey, comicID, chapterID string) ([]offlinePage, bool) {
	var pages []offlinePage
	ok := m.profileDir != "" && readOffline(filepath.Join(m.offlineChapterDir(sourceKey, comicID, chapterID), "pages.json"), &pages)
	return pages, ok
}

func (m *Manager) offlineComic(sourceKey, comicID string) (offlineComic, bool) {
	var c offlineComic
	ok := m.profileDir != "" && readOffline(filepath.Join(m.offlineComicDir(sourceKey, comicID), "detail.json"), &c)
	return c, ok
}

// offlineImage is the picture t names when its chapter is saved, or it is the
// cover of a comic with one that is.
func (m *Manager) offlineImage(t ImageTicket) (data []byte, contentType string, ok bool) {
	var file string
	if t.ChapterID == "" {
		c, saved := m.offlineComic(t.SourceKey, t.ComicID)
		if !saved || c.Detail.Cover != t.ImageKey {
			return nil, "", false
		}
		file, contentType = filepath.Join(m.offlineComicDir(t.SourceKey, t.ComicID), "cover"), c.CoverType
	} else {
		pages, _ := m.offlinePages(t.SourceKey, t.ComicID, t.ChapterID)
		for _, p := range pages {
			if p.ImageKey == t.ImageKey {
				file, contentType = filepath.Join(m.offlineChapterDir(t.SourceKey, t.ComicID, t.ChapterID), offlineName(p.ImageKey)), p.ContentType
			}
		}
	}
	if file == "" {
		return nil, "", false
	}
	data, err := os.ReadFile(file)
	return data, contentType, err == nil
}

// SaveChapter saves a chapter's pictures, telling report the pages done, how
// many there are and the bytes so far.
func (m *Manager) SaveChapter(ctx context.Context, sourceKey, comicID, chapterID string, report func(done, total int, bytes int64)) error {
	if m.profileDir == "" || sourceKey == LocalSourceKey {
		return errors.New("这部漫画已经在本机，不用下载")
	}
	detail, err := m.Detail(ctx, sourceKey, comicID)
	if err != nil {
		return err
	}
	ch, err := m.ChapterPages(ctx, sourceKey, comicID, chapterID)
	if err != nil {
		return err
	}
	if len(ch.Pages) == 0 {
		return errors.New("这一话没有图片")
	}
	if err := m.saveOfflineComic(ctx, detail); err != nil {
		return err
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	dir := m.offlineChapterDir(sourceKey, comicID, chapterID)
	pages := make([]offlinePage, len(ch.Pages))
	var (
		mu       sync.Mutex
		done     int
		bytes    int64
		firstErr error
		wg       sync.WaitGroup
		next     = make(chan int)
	)
	for range offlineWorkers {
		wg.Go(func() {
			for i := range next {
				p := ch.Pages[i]
				t := ImageTicket{SourceKey: sourceKey, ComicID: comicID, ChapterID: chapterID, ImageKey: p.ImageKey}
				n, ct, err := m.saveOfflineImage(ctx, t, filepath.Join(dir, offlineName(p.ImageKey)))
				mu.Lock()
				if err != nil {
					firstErr = cmp.Or(firstErr, fmt.Errorf("第 %d 页没有下完：%w", i+1, err))
					cancel()
				} else {
					pages[i] = offlinePage{p, ct}
					done, bytes = done+1, bytes+int64(n)
					report(done, len(pages), bytes)
				}
				mu.Unlock()
			}
		})
	}
feed:
	for i := range ch.Pages {
		select {
		case next <- i:
		case <-ctx.Done():
			break feed
		}
	}
	close(next)
	wg.Wait()
	if err := cmp.Or(firstErr, ctx.Err()); err != nil {
		return err
	}
	return writeOffline(filepath.Join(dir, "pages.json"), pages)
}

func writeOffline(path string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return atomicfile.Write(path, data, 0o600)
}

func (m *Manager) saveOfflineComic(ctx context.Context, d ComicDetail) error {
	dir, saved := m.offlineComicDir(d.SourceKey, d.ID), offlineComic{Detail: d}
	if d.Cover != "" { // a comic reads without its cover
		t := ImageTicket{SourceKey: d.SourceKey, ComicID: d.ID, ImageKey: d.Cover, Thumb: true}
		_, saved.CoverType, _ = m.saveOfflineImage(ctx, t, filepath.Join(dir, "cover"))
	}
	return writeOffline(filepath.Join(dir, "detail.json"), saved)
}

func (m *Manager) saveOfflineImage(ctx context.Context, t ImageTicket, path string) (size int, contentType string, err error) {
	var data []byte
	for range offlineTries {
		data, contentType, err = m.FetchImage(ctx, t)
		if err == nil || ctx.Err() != nil {
			break
		}
	}
	if err != nil {
		return 0, "", err
	}
	return len(data), contentType, atomicfile.Write(path, data, 0o600)
}

// RemoveSavedChapter deletes a chapter SaveChapter saved, whole or not, and
// with the last one of a comic the rest of what is kept of it.
func (m *Manager) RemoveSavedChapter(sourceKey, comicID, chapterID string) error {
	if err := os.RemoveAll(m.offlineChapterDir(sourceKey, comicID, chapterID)); err != nil {
		return err
	}
	dir := m.offlineComicDir(sourceKey, comicID)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	for _, e := range entries {
		if e.IsDir() {
			return nil
		}
	}
	return os.RemoveAll(dir)
}
