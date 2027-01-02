package app

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// dlMeter turns the readings of a saving download into its share, speed and
// the time left: the speed is what was got since the first reading over the
// time since it, so what the first reading already held does not read as
// faster than the download is; a changed unit or total, or progress going
// back (a backup line starting over), starts the meter again.
func TestDLMeterSpeedAndETA(t *testing.T) {
	var m dlMeter
	t0 := time.Now()
	p1 := m.read(dlReading{done: 100, total: 1000, unit: dlUnitSegments}, t0)
	if p1.Speed != 0 || p1.ETA != 0 || p1.percent() != 10 || !p1.known() {
		t.Fatalf("first reading: %+v", p1)
	}
	// 100 more segments in 5 s: 20 a second, the 800 left 40 s.
	p2 := m.read(dlReading{done: 200, total: 1000, unit: dlUnitSegments}, t0.Add(5*time.Second))
	if p2.percent() != 20 || p2.Speed != 20 || p2.ETA != 40*time.Second {
		t.Fatalf("second reading: %+v", p2)
	}
	// Bytes instead of segments start the meter over.
	p3 := m.read(dlReading{done: 50, total: 0}, t0.Add(7*time.Second))
	if p3.Speed != 0 || p3.ETA != 0 || p3.known() || p3.percent() != 0 {
		t.Fatalf("unit changed, meter not reset: %+v", p3)
	}
	// A total that turns up later starts it over too.
	p4 := m.read(dlReading{done: 100, total: 400}, t0.Add(11*time.Second))
	if p4.Speed != 0 || p4.ETA != 0 || p4.percent() != 25 {
		t.Fatalf("new total resets the meter: %+v", p4)
	}
	// 60 bytes in 4 s: 15 a second, the 240 left 16 s.
	p5 := m.read(dlReading{done: 160, total: 400}, t0.Add(15*time.Second))
	if p5.percent() != 40 || p5.Speed != 15 || p5.ETA != 16*time.Second {
		t.Fatalf("after the total was known: %+v", p5)
	}
	// A backup line starts over: progress going back resets the meter.
	p6 := m.read(dlReading{done: 10, total: 400}, t0.Add(17*time.Second))
	if p6.Speed != 0 || p6.ETA != 0 || p6.percent() != 2 {
		t.Fatalf("progress went back, meter not reset: %+v", p6)
	}
	// 10 more bytes in 2 s: 5 a second, the 380 left 76 s.
	p7 := m.read(dlReading{done: 20, total: 400}, t0.Add(19*time.Second))
	if p7.percent() != 5 || p7.Speed != 5 || p7.ETA != 76*time.Second {
		t.Fatalf("after the reset: %+v", p7)
	}
}

// saveHLS reports every segment it has joined as a reading of segments done,
// so a job's download panel can show its share and time left.
func TestSaveHLSReportsSegmentProgress(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v.m3u8":
			fmt.Fprint(w, "#EXTM3U\n#EXTINF:4,\ns0.ts\n#EXTINF:4,\ns1.ts\n#EXTINF:4,\ns2.ts\n#EXT-X-ENDLIST\n")
		case "/s0.ts":
			w.Write([]byte("zero "))
		case "/s1.ts":
			w.Write([]byte("one "))
		case "/s2.ts":
			w.Write([]byte("two"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	dst := filepath.Join(t.TempDir(), "v.mp4")
	var readings []dlReading
	var lastTitle string
	saved, err := saveHLS(context.Background(), srv.Client(), nil, srv.URL+"/v.m3u8", dst, func(status string, r *dlReading) {
		lastTitle = status
		if r != nil {
			readings = append(readings, *r)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	body, _ := os.ReadFile(saved)
	if string(body) != "zero one two" || !strings.HasSuffix(saved, ".ts") {
		t.Fatalf("saved %q at %s", body, saved)
	}
	if len(readings) != 3 {
		t.Fatalf("%d readings, want 3: %+v", len(readings), readings)
	}
	for i, r := range readings {
		if r.done != int64(i+1) || r.total != 3 || r.unit != dlUnitSegments {
			t.Fatalf("reading %d: %+v", i, r)
		}
	}
	if lastTitle != "下载中 100%（3/3 段）" {
		t.Fatalf("last title %q", lastTitle)
	}
}

// With jobs under way the top bar's 下载列表 button carries their count, and
// pressed it opens the panel below it listing them, each with how far it is
// and the time left; a press there cancels it, 收起 folds the panel and
// 打开下载列表 opens the full dialog.
func TestDownloadDockPanelListsJobs(t *testing.T) {
	a := withRoots(&app{pages: []*page{stub("推荐", 3)}})
	ctx1, cancel1 := context.WithCancel(context.Background())
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel1()
	defer cancel2()
	a.dl.jobs = append(a.dl.jobs,
		&dyDownloadJob{Platform: platformPlugin, ID: "jable/one", Series: "jable", Author: "MyJable", Title: "第一集",
			Dst: filepath.Join(t.TempDir(), "one.mp4"), cancel: cancel1, status: "下载中 6%（62/910 段）",
			prog: dlProgress{Done: 62, Total: 910, Unit: dlUnitSegments, ETA: 2 * time.Minute}},
		&dyDownloadJob{Platform: platformPlugin, ID: "jable/two", Series: "jable", Author: "MyJable", Title: "第二集",
			Dst: filepath.Join(t.TempDir(), "two.mp4"), cancel: cancel2, status: "正在解析播放地址…"},
		&dyDownloadJob{Platform: platformPlugin, ID: "jable/three", Series: "jable", Title: "第三集",
			Dst: filepath.Join(t.TempDir(), "three.mp4"), Completed: true},
	)
	if got := activeDownloadCount(a.dls().jobs); got != 2 {
		t.Fatalf("active count %d, want 2", got)
	}
	tt := newTester(a)
	tt.Frame()
	if a.dl.floatOpen {
		t.Fatal("download panel open before 下载列表 was pressed")
	}
	if tt.HasText("第一集") || tt.HasText("下载任务") {
		t.Fatalf("panel shows folded: %q", tt.Texts())
	}
	a.toggleDownloads()
	tt.Frame()
	if !a.dl.floatOpen {
		t.Fatal("下载列表 did not open the download panel")
	}
	for _, want := range []string{"下载任务", "打开下载列表", "第一集", "第二集", "第三集", "6% · 剩余 02:00", "正在解析播放地址…", "已完成"} {
		if !tt.HasText(want) {
			t.Fatalf("panel lacks %q: %q", want, tt.Texts())
		}
	}
	// The latest job's row comes first: its 取消下载 cancels job two.
	if err := tt.Click("取消下载"); err != nil {
		t.Fatalf("click cancel: %v; texts %q", err, tt.Texts())
	}
	tt.Frame()
	select {
	case <-ctx2.Done():
	default:
		t.Fatal("取消下载 did not cancel the job")
	}
	if ctx1.Err() != nil {
		t.Fatal("取消下载 cancelled another job too")
	}
	// 收起 folds the panel back to the top bar's count.
	if err := tt.Click("收起"); err != nil {
		t.Fatalf("click 收起: %v; texts %q", err, tt.Texts())
	}
	tt.Frame()
	if a.dl.floatOpen || tt.HasText("第一集") {
		t.Fatalf("panel did not fold: open=%v texts=%q", a.dl.floatOpen, tt.Texts())
	}
	// 打开下载列表 opens the full dialog instead.
	a.toggleDownloads()
	tt.Frame()
	if err := tt.Click("打开下载列表"); err != nil {
		t.Fatalf("click 打开下载列表: %v; texts %q", err, tt.Texts())
	}
	tt.Frame()
	if !a.dl.open || a.dl.floatOpen {
		t.Fatalf("打开下载列表: dialog %v, panel %v", a.dl.open, a.dl.floatOpen)
	}
}

// The download panel and the top bar's count are away in 网页全屏 and 全屏:
// the controls over the picture stay clear.
func TestDownloadDockHiddenInFullScreen(t *testing.T) {
	a := withRoots(&app{pages: []*page{stub("推荐", 3)}})
	_, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.dl.jobs = append(a.dl.jobs, &dyDownloadJob{Platform: platformPlugin, ID: "jable/one", Series: "jable", Title: "第一集",
		Dst: filepath.Join(t.TempDir(), "one.mp4"), cancel: cancel, status: "下载中 50%（1/2 段）"})
	a.dl.floatOpen = true
	tt := newTester(a)
	tt.Frame()
	if !tt.HasText("第一集") {
		t.Fatalf("panel not open: %q", tt.Texts())
	}
	a.theater = true // 网页全屏
	tt.Frame()
	if a.dl.floatOpen || tt.HasText("第一集") {
		t.Fatalf("panel stayed in 网页全屏: open=%v texts=%q", a.dl.floatOpen, tt.Texts())
	}
	a.theater = false
	a.dl.floatOpen = true
	tt.Frame()
	if !tt.HasText("第一集") {
		t.Fatalf("panel not reopened: %q", tt.Texts())
	}
	a.theater, a.winFS = true, true // 全屏
	tt.Frame()
	if a.dl.floatOpen || tt.HasText("第一集") {
		t.Fatalf("panel stayed in 全屏: open=%v texts=%q", a.dl.floatOpen, tt.Texts())
	}
	// A window the user made full screen keeps its top bar (#1544), whose
	// 下载列表 opens the panel as ever.
	a.theater = false
	tt.Frame()
	for _, n := range tt.AccessAll() {
		if n.Name == "下载列表" && n.Bounds.Y < topBarHeight && n.Bounds.X > 500 { // not the dock's
			tt.ClickAt(n.Bounds.X+n.Bounds.W/2, n.Bounds.Y+n.Bounds.H/2)
			break
		}
	}
	tt.Frame()
	if !a.dl.floatOpen || !tt.HasText("第一集") {
		t.Fatalf("下载列表 dead in the user's full-screen window: texts=%q", tt.Texts())
	}
}

// The download panel speaks English as the rest of the window does.
func TestDownloadFloatEnglish(t *testing.T) {
	preset := uiLang()
	setUILang(langEnglish)
	defer setUILang(preset)
	for zh, want := range map[string]string{
		"下载任务": "Download tasks",
		"取消下载": "Cancel download",
	} {
		if got := tl(zh); got != want {
			t.Fatalf("%q: got %q, want %q", zh, got, want)
		}
	}
	if got := tl(fmt.Sprintf("%d%% · 剩余 %s", 6, "02:00")); got != "6% · 02:00 left" {
		t.Fatalf("share and time left: got %q", got)
	}
}

// Two plugin videos download at the same time — every job saves on its own
// goroutine — and the panel lists both while they run.
func TestPluginDownloadsRunTogetherInFloatDock(t *testing.T) {
	useDownloads(t, t.TempDir())
	started := make(chan string, 4)
	release := make(chan struct{})
	env, pl := pluginDownloadEnv(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/tok_av_fanren_s1_64.mp4", "/tok_av_fanren_s1_65.mp4":
			started <- r.URL.Path
			<-release
			io.WriteString(w, r.URL.Path)
		default:
			http.NotFound(w, r)
		}
	})
	a, tt := env.a, env.tt
	p := a.activePlugin()
	j1, err := a.addPluginDownload(p, pl, "tok_av_fanren_s1_64", 64, "")
	if err != nil || j1 == nil {
		t.Fatalf("first job: %v, %+v", err, j1)
	}
	j2, err := a.addPluginDownload(p, pl, "tok_av_fanren_s1_65", 65, "")
	if err != nil || j2 == nil {
		t.Fatalf("second job: %v, %+v", err, j2)
	}
	a.runDownload(j1)
	a.runDownload(j2)
	for range 2 {
		select {
		case <-started:
		case <-time.After(giveUp):
			t.Fatal("the two downloads did not run together")
		}
	}
	if j1.cancel == nil || j2.cancel == nil {
		t.Fatalf("jobs not both under way: %v, %v", j1.cancel, j2.cancel)
	}
	if a.dl.floatOpen {
		t.Fatal("starting downloads unfolded the panel")
	}
	if got := activeDownloadCount(a.dls().jobs); got != 2 {
		t.Fatalf("active count %d, want 2", got)
	}
	a.toggleDownloads()
	tt.Frame()
	if !a.dl.floatOpen || !tt.HasText(j1.Title) || !tt.HasText(j2.Title) {
		t.Fatalf("panel does not list both: open=%v texts=%q", a.dl.floatOpen, tt.Texts())
	}
	close(release)
	env.wait(t, "both downloads", func() bool { return j1.Completed && j2.Completed })
	for _, j := range []*dyDownloadJob{j1, j2} {
		if body, err := os.ReadFile(j.Dst); err != nil || string(body) == "" {
			t.Fatalf("%s: %q (%v)", j.ID, body, err)
		}
	}
}

// Starting a single download does not unfold the panel: the top bar's icon
// and count show it, and the panel waits until 下载列表 is pressed.
func TestDownloadStartLeavesDockFolded(t *testing.T) {
	a := withRoots(&app{pages: []*page{stub("推荐", 3)}})
	a.posted = make(chan func(), 8)
	j := &dyDownloadJob{Platform: platformPlugin, ID: "xhs/tok", Title: "笔记", Dst: filepath.Join(t.TempDir(), "笔记.mp4")}
	a.dl.jobs = append(a.dl.jobs, j)
	a.runDownload(j)
	if a.dl.floatOpen {
		t.Fatal("starting a download unfolded the panel")
	}
	if got := activeDownloadCount(a.dls().jobs); got != 1 {
		t.Fatalf("active count %d, want 1", got)
	}
	select {
	case fn := <-a.posted:
		fn()
	case <-time.After(giveUp):
		t.Fatal("download goroutine never posted")
	}
}

// With a download running, the plugin player's 全屏 button still takes its
// press: the dock hangs from the top bar and never covers the controls.
func TestFullscreenButtonClickableWithActiveDownload(t *testing.T) {
	env, _ := pluginDownloadEnv(t, func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	})
	a, tt := env.a, env.tt
	_, cancel := context.WithCancel(context.Background())
	defer cancel()
	j := &dyDownloadJob{Platform: platformPlugin, ID: "dongpian/active", Series: "dongpian", Title: "正在下载",
		Dst: filepath.Join(t.TempDir(), "active.mp4"), cancel: cancel, status: "下载中 50%（1/2 段）",
		prog: dlProgress{Done: 1, Total: 2, Unit: dlUnitSegments, ETA: time.Minute}}
	a.dl.jobs = append(a.dl.jobs, j)
	defer func() { j.cancel = nil }()
	tt.Frame()
	bar, ok := tt.Find("进度")
	if !ok {
		t.Fatalf("no progress bar: %q", tt.Texts())
	}
	tt.Move(bar.X+10, bar.Y+bar.H/2) // the controls come up under the pointer
	tt.Frame()
	if err := tt.Click("全屏"); err != nil {
		t.Fatalf("全屏 covered with a download running: %v; texts %q", err, tt.Texts())
	}
	tt.Frame()
	if !a.videoFull() {
		t.Fatalf("全屏 did not take: theater=%v fullScreen=%v", a.theater, a.fullScreen())
	}
}
