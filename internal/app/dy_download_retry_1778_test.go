package app

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/hg"
)

// #1778: 全部重试 downloads the 红果 episodes that failed or were cut short,
// leaves the saved ones alone, and 全部取消 keeps them in the list.
func TestDownloadsRetryAll(t *testing.T) {
	dir := t.TempDir()
	useDownloads(t, dir)
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "ep.mp4", time.Time{}, strings.NewReader("episode"))
	}))
	defer cdn.Close()
	var asked atomic.Int32
	a, _ := hgDownloadApp(t, &hgDownloadService{pb: func(id string) (hg.Playback, error) {
		asked.Add(1)
		return hg.Playback{Streams: []hg.Stream{{URL: cdn.URL + "/" + id + ".mp4"}}}, nil
	}}, 3)
	job := func(id string) *dyDownloadJob {
		j := &dyDownloadJob{Platform: platformHongguo, ID: id, Series: "s1", Title: id, Dst: filepath.Join(dir, id+".mp4")}
		a.dl.jobs = append(a.dl.jobs, j)
		return j
	}
	saved, failed, cut := job("e1"), job("e2"), job("e3")
	saved.Completed, failed.Error = true, "超时"
	a.dl.open = true
	tt := newTester(a)
	tt.SetSize(1280, 800)
	tt.Frame()

	press := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	press("全部重试")
	if !failed.queued || !cut.queued || saved.queued || tt.HasText("全部重试") {
		t.Fatalf("queued: failed %v, cut short %v, saved %v", failed.queued, cut.queued, saved.queued)
	}
	press("全部取消")
	if len(a.dl.jobs) != 3 || !failed.stopped() || !cut.stopped() {
		t.Fatalf("全部取消 left %d jobs", len(a.dl.jobs))
	}
	press("全部重试")
	shot(t, tt, "1778.png")
	waitFor(t, a, tt, func() bool { return failed.Completed && cut.Completed })
	if asked.Load() != 2 || !onDiskFile(failed.Dst) || !onDiskFile(cut.Dst) || onDiskFile(saved.Dst) {
		t.Fatalf("%d episodes fetched", asked.Load())
	}
	tt.Frame()
	if tt.HasText("全部重试") {
		t.Fatal("全部重试 shows with nothing to retry")
	}
}
