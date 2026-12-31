package app

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
)

// A newer version shows as a compact pill in the top-right bar (never over the
// video controls), opens a release-notes dialog on click, tracks download
// progress in both dialog and pill, allows retry on failure, and can be
// dismissed with 稍后再说.
func TestUpdatePillAndDialog(t *testing.T) {
	t.Parallel()
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 8)})
	tt := newTester(a)
	pump := func(what string) {
		select {
		case fn := <-a.posted:
			fn()
		case <-time.After(2 * time.Second):
			t.Fatalf("%s: nothing came back", what)
		}
		tt.Frame()
	}

	a.upd.check = func(context.Context) (*release, error) { return nil, nil }
	a.checkUpdate(false)
	pump("the check, up to date")
	if tt.HasText("新版本 v9.9.9") || !a.upd.latest || a.upd.checking {
		t.Fatalf("up to date: latest %v, checking %v", a.upd.latest, a.upd.checking)
	}

	halfway := make(chan bool)
	a.upd.check = func(context.Context) (*release, error) {
		return &release{
			Version: "9.9.9",
			Notes:   "- 评论图片支持点击查看大图\n- 评论区底部新增发评论、表情和图片",
			install: func(_ context.Context, progress func(done, total int64)) error {
				progress(50, 100)
				<-halfway
				return errors.New("boom")
			},
		}, nil
	}
	a.checkUpdate(false)
	pump("the check")

	pillRect, ok := tt.Find("有新版本 v9.9.9")
	if !ok {
		t.Fatalf("missing top-right update pill: %q", tt.Texts())
	}
	if pillRect.Y+pillRect.H > topBarHeight {
		t.Fatalf("update pill must stay in top bar (<= %d), got %+v", topBarHeight, pillRect)
	}
	if searchRect, ok := tt.Find("搜索"); ok && searchRect.X+searchRect.W > pillRect.X {
		t.Fatalf("update pill overlaps search box: search=%+v pill=%+v", searchRect, pillRect)
	}

	if err := tt.Click("有新版本 v9.9.9"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.upd.dialogOpen || !a.mainVideo.off {
		t.Fatalf("dialog did not open or hide native video: open=%v videoOff=%v", a.upd.dialogOpen, a.mainVideo.off)
	}
	if !tt.HasText("发现新版本 v9.9.9") || !tt.HasText("评论图片支持点击查看大图") {
		t.Fatalf("dialog missing version or notes: %q", tt.Texts())
	}

	if err := tt.Click("更新并重启"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	pump("the progress")
	if !tt.HasText("正在下载更新，可以放到后台继续看视频") || !tt.HasText("50%") || !tt.HasText("下载 50%") {
		t.Fatalf("downloading progress missing: %q", tt.Texts())
	}
	a.checkUpdate(false) // a check while it installs does nothing
	if a.upd.checking {
		t.Fatal("a check while installing")
	}

	close(halfway)
	pump("the failure")
	if !tt.HasText("更新没装上：boom") || !tt.HasText("重试更新") || a.upd.busy {
		t.Fatalf("failed state wrong: busy=%v texts=%q", a.upd.busy, tt.Texts())
	}

	if err := tt.Click("稍后再说"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.upd.dialogOpen || !a.upd.dismissed {
		t.Fatalf("later did not dismiss dialog: open=%v dismissed=%v", a.upd.dialogOpen, a.upd.dismissed)
	}
	// Clear error to confirm a dismissed clean update hides the top-right pill.
	a.upd.err = ""
	tt.Frame()
	if _, ok := tt.Find("有新版本 v9.9.9"); ok {
		t.Fatal("dismissed update pill should hide until next check")
	}

	tt.SetTitleBar(ui.TitleBar{Height: 56, Right: 138, Bottom: 56})
	tt.Frame()
	a.upd.dismissed = false
	tt.Frame()
	pillRect, ok = tt.Find("有新版本 v9.9.9")
	if !ok {
		t.Fatalf("missing top-right update pill with right caption buttons: %q", tt.Texts())
	}
	if searchRect, ok := tt.Find("搜索"); ok && searchRect.X+searchRect.W > pillRect.X {
		t.Fatalf("update pill overlaps search box with right caption buttons: search=%+v pill=%+v", searchRect, pillRect)
	}
}

// A download on a slow network is never cut off by a deadline over the whole
// install, which ended a 12 MB update as context deadline exceeded (#286).
func TestUpdateInstallHasNoTotalDeadline(t *testing.T) {
	t.Parallel()
	a := &app{posted: make(chan func(), 8)}
	deadline := make(chan bool, 1)
	a.upd.found = &release{Version: "9.9.9", install: func(ctx context.Context, _ func(done, total int64)) error {
		_, ok := ctx.Deadline()
		deadline <- ok
		return nil
	}}
	a.installUpdate()
	select {
	case ok := <-deadline:
		if ok {
			t.Fatal("installing has a deadline: a slow download that keeps arriving gets cut off")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("install never ran")
	}
}

// 后台下载 puts the dialog away while the download goes on in the pill; once
// installed the app waits to be relaunched instead of cutting the video off
// (#131).
func TestUpdateDownloadsBehindTheVideo(t *testing.T) {
	t.Parallel()
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 8)})
	tt := newTester(a)
	pump := func(what string) {
		select {
		case fn := <-a.posted:
			fn()
		case <-time.After(2 * time.Second):
			t.Fatalf("%s: nothing came back", what)
		}
		tt.Frame()
	}
	halfway := make(chan bool)
	a.upd.check = func(context.Context) (*release, error) {
		return &release{Version: "9.9.9", install: func(_ context.Context, progress func(done, total int64)) error {
			progress(50, 100)
			<-halfway
			return nil
		}}, nil
	}
	a.checkUpdate(false)
	pump("the check")
	a.upd.dialogOpen = true
	tt.Frame()
	if err := tt.Click("更新并重启"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	pump("the progress")
	if err := tt.Click("后台下载"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.upd.dialogOpen || !tt.HasText("下载 50%") {
		t.Fatalf("后台下载 should close the dialog and keep the progress in the pill: open %v, texts %q", a.upd.dialogOpen, tt.Texts())
	}

	close(halfway)
	pump("the install")
	if !a.upd.ready || a.upd.dialogOpen || !tt.HasText("重启更新") {
		t.Fatalf("installed behind the video, it should wait for a relaunch: ready %v, texts %q", a.upd.ready, tt.Texts())
	}
	if err := tt.Click("有新版本 v9.9.9"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("v9.9.9 已下载好") || !tt.HasText("立即重启") || !tt.HasText("稍后重启") {
		t.Fatalf("the dialog should offer the relaunch: %q", tt.Texts())
	}
}

// Older builds relaunch short feeds without a resume argument. The main
// window can still come back fullscreen from mygo's saved window state.
func TestWindowsRelaunchRestoresCaption(t *testing.T) {
	t.Parallel()
	for _, goos := range []string{"windows", "darwin", "linux"} {
		a := withRoots(&app{pages: []*page{stub("推荐", 1)}, winFS: true})
		a.restoreLaunchWindow(goos)
		a.resumeLaunch(nil)
		tt := newTester(a)
		tt.Frame()
		if goos == "windows" {
			if a.fullScreen() || a.theater || a.buttonsHide {
				t.Fatal("relaunch left Windows caption buttons hidden")
			}
		} else if !a.fullScreen() {
			t.Fatalf("%s lost native fullscreen restoration", goos)
		}
	}
}

// #504: relaunch and hideToTray must synchronously flush debounced
// settings before the updated process starts or an installer terminates a
// tray-hidden app.
func TestRelaunchUpdatedAndHideToTrayFlushPendingSettings(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	factory, _ := fakeTrayFactory()
	a := withRoots(&app{
		pages:   []*page{stub("推荐", 1)},
		newTray: factory,
	})
	a.loadSettings(file)

	// Queue a debounced setting change without calling flushSettings manually.
	a.autoNext = true
	a.setVolume(0.65, false)
	a.saveSettings()

	origRelaunch := relaunchApp
	t.Cleanup(func() { relaunchApp = origRelaunch })

	var sawFlushed bool
	relaunchApp = func(_ ...string) {
		raw, err := os.ReadFile(file)
		if err != nil {
			return
		}
		var s settings
		if json.Unmarshal(raw, &s) == nil && s.AutoNext && s.Volume == 0.65 {
			sawFlushed = true
		}
	}
	a.relaunch()
	if !sawFlushed {
		t.Fatal("relaunch did not flush pending debounced settings before relaunching")
	}

	// Queue another debounced setting change and hide to tray.
	a.closeToTray = true
	a.setVolume(0.45, false)
	a.saveSettings()
	if !a.hideToTray() {
		t.Fatal("hideToTray returned false")
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("read settings after hideToTray: %v", err)
	}
	var s settings
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatalf("unmarshal settings after hideToTray: %v", err)
	}
	if !s.CloseToTray || s.Volume != 0.45 {
		t.Fatalf("hideToTray did not flush pending settings: closeToTray=%v volume=%v", s.CloseToTray, s.Volume)
	}
}

func TestInstallUpdateJumpsDirectlyToLatestVersion(t *testing.T) {
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 16)})
	tt := newTester(a)
	drain := func(until func() bool, what string) {
		deadline := time.After(2 * time.Second)
		for !until() {
			select {
			case fn := <-a.posted:
				fn()
				tt.Frame()
			case <-deadline:
				t.Fatalf("timed out waiting for %s", what)
			}
		}
	}

	origRelaunch := relaunchApp
	t.Cleanup(func() { relaunchApp = origRelaunch })
	var relaunched bool
	relaunchApp = func(_ ...string) { relaunched = true }

	var installed []string
	var serverVer = "0.3.11"
	a.upd.check = func(context.Context) (*release, error) {
		v := serverVer
		return &release{
			Version: v,
			Notes:   "- 发布 " + v,
			install: func(_ context.Context, progress func(done, total int64)) error {
				installed = append(installed, v)
				progress(100, 100)
				return nil
			},
		}, nil
	}

	// Earlier check cached 0.3.11, then 0.3.12 was published before the user clicked update.
	a.checkUpdate(false)
	drain(func() bool { return a.upd.found != nil && a.upd.found.Version == "0.3.11" }, "cached 0.3.11")
	serverVer = "0.3.12"

	a.upd.dialogOpen = true
	tt.Frame()
	if err := tt.Click("更新并重启"); err != nil {
		t.Fatal(err)
	}
	drain(func() bool { return relaunched }, "relaunch into 0.3.12")

	if len(installed) != 1 || installed[0] != "0.3.12" {
		t.Fatalf("installed versions = %v, want [0.3.12] directly without hopping through 0.3.11", installed)
	}
	if a.upd.found == nil || a.upd.found.Version != "0.3.12" || !a.upd.ready {
		t.Fatalf("unexpected final update state: found=%+v ready=%v", a.upd.found, a.upd.ready)
	}
}

func TestUpdateRecheckSupersedesReadyAndDialogRefresh(t *testing.T) {
	t.Parallel()
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 16)})
	tt := newTester(a)
	drain := func(until func() bool, what string) {
		deadline := time.After(2 * time.Second)
		for !until() {
			select {
			case fn := <-a.posted:
				fn()
				tt.Frame()
			case <-deadline:
				t.Fatalf("timed out waiting for %s", what)
			}
		}
	}

	serverVer := "0.3.11"
	a.upd.check = func(context.Context) (*release, error) {
		v := serverVer
		return &release{Version: v, Notes: "- " + v}, nil
	}
	a.upd.found = &release{Version: "0.3.11", Notes: "- 0.3.11"}
	a.upd.ready = true
	a.upd.checkedAt = time.Now().Add(-updateStaleAfter - time.Minute)
	tt.Frame()

	// Opening the update dialog after the cache goes stale should refresh to 0.3.12 and clear ready.
	serverVer = "0.3.12"
	if err := tt.Click("有新版本 v0.3.11"); err != nil {
		t.Fatal(err)
	}
	drain(func() bool { return a.upd.found != nil && a.upd.found.Version == "0.3.12" && !a.upd.checking }, "stale dialog refresh to 0.3.12")
	if a.upd.ready {
		t.Fatal("ready flag should clear when a newer release supersedes the staged one")
	}
	if !tt.HasText("发现新版本 v0.3.12") || !tt.HasText("更新并重启") {
		t.Fatalf("dialog did not switch to 0.3.12: %q", tt.Texts())
	}
}

type updateRoundTripFunc func(*http.Request) (*http.Response, error)

func (f updateRoundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func filterEnv(base []string, overrides map[string]string) []string {
	out := make([]string, 0, len(base)+len(overrides))
	for _, kv := range base {
		k, _, _ := strings.Cut(kv, "=")
		if _, drop := overrides[k]; drop {
			continue
		}
		out = append(out, kv)
	}
	for k, v := range overrides {
		out = append(out, k+"="+v)
	}
	return out
}

// TestWatchUpdatesProductionSubprocess compiles the package test binary with
// production mygo linker flags and runs it from an isolated writable bundle/dir
// with isolated HOME/APPDATA/LOCALAPPDATA and a mocked base transport.
func TestWatchUpdatesProductionSubprocess(t *testing.T) {
	if os.Getenv("MYDOUYIN_UPDATE_HELPER") == "1" {
		return
	}
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate ephemeral key: %v", err)
	}
	pubB64 := base64.StdEncoding.EncodeToString(pub)
	wantFeed := fmt.Sprintf("https://github.com/jiusheng6/MyDouyin/releases/latest/download/update-%s-%s.json", runtime.GOOS, runtime.GOARCH)

	root := t.TempDir()
	var binPath string
	switch runtime.GOOS {
	case "darwin":
		binDir := filepath.Join(root, "MyDouyin.app", "Contents", "MacOS")
		if err := os.MkdirAll(binDir, 0o755); err != nil {
			t.Fatalf("mkdir app bundle: %v", err)
		}
		binPath = filepath.Join(binDir, "app.test")
	case "windows":
		binDir := filepath.Join(root, "app")
		if err := os.MkdirAll(binDir, 0o755); err != nil {
			t.Fatalf("mkdir app dir: %v", err)
		}
		binPath = filepath.Join(binDir, "app.test.exe")
	default:
		binDir := filepath.Join(root, "app")
		if err := os.MkdirAll(binDir, 0o755); err != nil {
			t.Fatalf("mkdir app dir: %v", err)
		}
		binPath = filepath.Join(binDir, "app.test")
	}

	ldflags := fmt.Sprintf(
		"-X github.com/egoist/mygo.production=1 "+
			"-X github.com/egoist/mygo.packageName=MyDouyin "+
			"-X github.com/egoist/mygo.packageIdentifier=dev.margbug.mydouyin "+
			"-X github.com/egoist/mygo.packageVersion=0.3.25 "+
			"-X github.com/egoist/mygo.packageUpdateFeed=%s "+
			"-X github.com/egoist/mygo.packageUpdateKey=%s",
		wantFeed, pubB64,
	)
	compileCmd := exec.Command("go", "test", "-c", "-ldflags="+ldflags, "-o", binPath, ".")
	if out, err := compileCmd.CombinedOutput(); err != nil {
		t.Fatalf("go test -c failed: %v\n%s", err, out)
	}

	isoHome := filepath.Join(root, "home")
	isoAppData := filepath.Join(root, "appdata")
	isoLocalAppData := filepath.Join(root, "localappdata")
	isoXDGConfig := filepath.Join(root, "xdg-config")
	isoXDGCache := filepath.Join(root, "xdg-cache")
	for _, d := range []string{isoHome, isoAppData, isoLocalAppData, isoXDGConfig, isoXDGCache} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir isolated dir %s: %v", d, err)
		}
	}

	runCmd := exec.Command(binPath, "-test.v", "-test.run=^TestWatchUpdatesProductionHelper$")
	runCmd.Env = filterEnv(os.Environ(), map[string]string{
		"MYDOUYIN_UPDATE_HELPER":    "1",
		"MYDOUYIN_UPDATE_WANT_FEED": wantFeed,
		"HOME":                      isoHome,
		"APPDATA":                   isoAppData,
		"LOCALAPPDATA":              isoLocalAppData,
		"XDG_CONFIG_HOME":           isoXDGConfig,
		"XDG_CACHE_HOME":            isoXDGCache,
		"MYGO_UPDATER_PRIVATE_KEY":  "",
		"MYGO_UPDATER_KEY_FILE":     "",
	})
	if out, err := runCmd.CombinedOutput(); err != nil {
		t.Fatalf("production updater subprocess failed: %v\n%s", err, out)
	}
}

func TestWatchUpdatesProductionHelper(t *testing.T) {
	if os.Getenv("MYDOUYIN_UPDATE_HELPER") != "1" {
		return
	}
	wantFeed := os.Getenv("MYDOUYIN_UPDATE_WANT_FEED")
	if wantFeed == "" {
		t.Fatal("missing MYDOUYIN_UPDATE_WANT_FEED")
	}

	mygo.App.SetVersion("0.3.25")
	if appVersion() != "0.3.25" {
		t.Fatalf("appVersion() = %q, want 0.3.25", appVersion())
	}
	if !mygo.Updater.Enabled() {
		t.Fatal("mygo.Updater.Enabled() = false, want true in production-flagged writable bundle")
	}

	type reqRecord struct {
		method, url, cc, pragma string
	}
	var (
		mu      sync.Mutex
		reqs    []reqRecord
		handler func(*http.Request) (*http.Response, error)
	)
	resetReqs := func(fn func(*http.Request) (*http.Response, error)) {
		mu.Lock()
		reqs = nil
		handler = fn
		mu.Unlock()
	}
	getReqs := func() []reqRecord {
		mu.Lock()
		defer mu.Unlock()
		return append([]reqRecord(nil), reqs...)
	}

	origBase := updateBaseTransport
	updateBaseTransport = func() http.RoundTripper {
		return updateRoundTripFunc(func(req *http.Request) (*http.Response, error) {
			mu.Lock()
			reqs = append(reqs, reqRecord{
				method: req.Method,
				url:    req.URL.String(),
				cc:     req.Header.Get("Cache-Control"),
				pragma: req.Header.Get("Pragma"),
			})
			fn := handler
			mu.Unlock()
			if fn == nil {
				return nil, errors.New("unexpected request with nil handler")
			}
			return fn(req)
		})
	}
	t.Cleanup(func() {
		updateBaseTransport = origBase
		mygo.Updater.SetHTTPClient(nil)
	})

	manifestJSON := func(ver, notes string) string {
		return fmt.Sprintf(
			`{"version":%q,"notes":%q,"url":"https://github.com/jiusheng6/MyDouyin/releases/download/v%s/mydouyin-%s-%s-%s.tar.gz","size":1024,"signature":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=="}`,
			ver, notes, ver, ver, runtime.GOOS, runtime.GOARCH,
		)
	}
	drain := func(a *app, tt *ui.Tester, until func() bool, timeout time.Duration, what string) {
		t.Helper()
		deadline := time.After(timeout)
		for !until() {
			select {
			case fn := <-a.posted:
				fn()
				if tt != nil {
					tt.Frame()
				}
			case <-deadline:
				t.Fatalf("timed out waiting for %s", what)
			}
		}
	}
	assertOnlyPuffinNoCache := func(got []reqRecord, minCount int, label string) {
		t.Helper()
		if len(got) < minCount {
			t.Fatalf("%s: got %d requests, want >= %d: %+v", label, len(got), minCount, got)
		}
		for i, r := range got {
			if strings.Contains(r.url, "dl.imclawd.tech") || strings.Contains(r.url, "margbug01/MyDouyin") {
				t.Fatalf("%s: req[%d] leaked upstream host/repo: %+v", label, i, r)
			}
			if r.method != http.MethodGet || r.url != wantFeed {
				t.Fatalf("%s: req[%d] = %s %s, want GET %s", label, i, r.method, r.url, wantFeed)
			}
			if r.cc != "no-cache" || r.pragma != "no-cache" {
				t.Fatalf("%s: req[%d] missing no-cache headers: %+v", label, i, r)
			}
		}
	}

	// Case 1 + 4: auto=true at startup issues GET wantFeed with no-cache headers;
	// same version 0.3.25 sets latest=true and hides update pill.
	resetReqs(func(req *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {"application/json"}},
			Body:       io.NopCloser(strings.NewReader(manifestJSON("0.3.25", "- current"))),
			Request:    req,
		}, nil
	})
	aAuto := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 16)})
	aAuto.upd.auto = true
	ttAuto := newTester(aAuto)
	aAuto.watchUpdates()
	drain(aAuto, ttAuto, func() bool { return aAuto.upd.latest && !aAuto.upd.checking }, 5*time.Second, "auto startup check (0.3.25)")
	got := getReqs()
	if len(got) != 1 {
		t.Fatalf("auto startup same version made %d requests, want 1: %+v", len(got), got)
	}
	assertOnlyPuffinNoCache(got, 1, "auto startup same version")
	if aAuto.upd.found != nil || aAuto.showUpdatePill() {
		t.Fatalf("same version 0.3.25 must not show update pill: found=%+v", aAuto.upd.found)
	}
	if _, ok := ttAuto.Find("有新版本 v0.3.25"); ok {
		t.Fatal("same version 0.3.25 unexpectedly rendered update pill")
	}

	// Case 3 + 5: auto=false does NOT request on startup; manual check requests
	// wantFeed and pops up update pill for newer version 0.3.26.
	resetReqs(func(req *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {"application/json"}},
			Body:       io.NopCloser(strings.NewReader(manifestJSON("0.3.26", "- 新版测试"))),
			Request:    req,
		}, nil
	})
	aManual := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 16)})
	aManual.upd.auto = false
	ttManual := newTester(aManual)
	aManual.watchUpdates()
	// Drain the initial startup tick posted by watchUpdates' goroutine.
	select {
	case fn := <-aManual.posted:
		fn()
		ttManual.Frame()
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for watchUpdates startup post")
	}
	time.Sleep(50 * time.Millisecond)
	if gotAutoOff := getReqs(); len(gotAutoOff) != 0 {
		t.Fatalf("auto=false unexpectedly issued startup requests: %+v", gotAutoOff)
	}

	aManual.checkUpdate(true)
	drain(aManual, ttManual, func() bool { return aManual.upd.found != nil && !aManual.upd.checking }, 5*time.Second, "manual check (0.3.26)")
	got = getReqs()
	if len(got) != 1 {
		t.Fatalf("manual check made %d requests, want 1: %+v", len(got), got)
	}
	assertOnlyPuffinNoCache(got, 1, "manual check 0.3.26")
	if aManual.upd.found.Version != "0.3.26" || aManual.upd.latest || !aManual.showUpdatePill() {
		t.Fatalf("newer version 0.3.26 state wrong: found=%+v latest=%v", aManual.upd.found, aManual.upd.latest)
	}
	if _, ok := ttManual.Find("有新版本 v0.3.26"); !ok {
		t.Fatalf("newer version 0.3.26 update pill not rendered: %q", ttManual.Texts())
	}

	// Case 6a: HTTP 404 returns directly with no fallback to dl.imclawd.tech or margbug01/MyDouyin.
	resetReqs(func(req *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusNotFound,
			Status:     "404 Not Found",
			Body:       io.NopCloser(strings.NewReader("not found")),
			Request:    req,
		}, nil
	})
	aManual.checkUpdate(true)
	drain(aManual, ttManual, func() bool { return !aManual.upd.checking && aManual.upd.checkErr != "" }, 5*time.Second, "404 manual check")
	got = getReqs()
	if len(got) != 1 {
		t.Fatalf("404 check made %d requests, want 1 with no fallback: %+v", len(got), got)
	}
	assertOnlyPuffinNoCache(got, 1, "404 check")

	// Case 6b: Timeout returns error with no fallback to dl.imclawd.tech or margbug01/MyDouyin.
	resetReqs(func(req *http.Request) (*http.Response, error) {
		<-req.Context().Done()
		return nil, req.Context().Err()
	})
	shortCtx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if rel, err := aManual.upd.check(shortCtx); err == nil || rel != nil {
		t.Fatalf("blocked timeout check = (%+v, %v), want error", rel, err)
	}
	assertOnlyPuffinNoCache(getReqs(), 1, "blocked timeout check")

	resetReqs(func(req *http.Request) (*http.Response, error) {
		return nil, context.DeadlineExceeded
	})
	aManual.checkUpdate(true)
	drain(aManual, ttManual, func() bool { return !aManual.upd.checking && aManual.upd.checkErr != "" }, 10*time.Second, "deadline exceeded manual check")
	assertOnlyPuffinNoCache(getReqs(), 1, "deadline exceeded manual check")
}

func TestUpdateDialogSponsorOpensAfdian(t *testing.T) {
	t.Parallel()
	var opened string
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, openExternalURL: func(url string) error { opened = url; return nil }})
	a.upd.found = &release{Version: "9.9.9", Notes: "- 修复"}
	a.upd.dialogOpen = true
	tt := newTester(a)
	tt.Frame()
	if err := tt.Click(tl("在爱发电赞助上游作者")); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	tt.Frame()
	if opened != sponsorURL {
		t.Fatalf("opened %q", opened)
	}
	if !a.upd.dialogOpen {
		t.Fatal("sponsoring should not close the update dialog")
	}
}

// #1869: 重启并接着播放 in 设置 goes back to the episode on screen, not to the
// one played before it, where it was; and so does another restart at once,
// before the picture has moved on. 红果软件解码 is kept, and opens episodes with
// Source Reader.
func TestRestartReturnsToTheEpisode1869(t *testing.T) { // not parallel: relaunchApp is the package's
	const dur = 100 * time.Second
	eps := []hg.Episode{{ID: "one", Index: 1, Duration: dur}, {ID: "two", Index: 2, Duration: dur}}
	svc := &playerStubHGService{
		episodesFn: func(context.Context, string) ([]hg.Episode, error) { return eps, nil },
		resolveFn: func(_ context.Context, id string) (hg.Playback, error) {
			return hg.Playback{EpisodeID: id, Duration: dur, ExpiresAt: time.Now().Add(time.Hour), Streams: []hg.Stream{
				{Definition: "720p", Codec: "h264", URL: "https://cdn.example/" + id, Height: 720},
			}}, nil
		},
	}
	origRelaunch := relaunchApp
	t.Cleanup(func() { relaunchApp = origRelaunch })
	var args []string
	relaunchApp = func(a ...string) { args = a }
	playing := func(a *app, tt *ui.Tester) *hgPlayer {
		t.Helper()
		waitUntil(t, a, tt, "episode playing", func() bool { return a.hg.player != nil && a.hg.player.pl.vp != nil })
		return a.hg.player
	}

	a, tt, _, _ := newHGPlayerTestEnv(t, svc, dur)
	a.loadSettings(a.settingsFile)
	a.openHubLog()
	a.hgSoftDecode = true
	a.switchMode(modeHongguo)
	a.hgOpenPlayer(hg.Series{ID: "before", EpisodeCount: 2}, eps, 0)
	playing(a, tt)
	a.hgStopPlayer()
	a.hgOpenPlayer(hg.Series{ID: "now", EpisodeCount: 2}, eps, 1)
	playing(a, tt).pl.vp.(*fakeHGVideoPlayer).setPos(42 * time.Second)
	tt.Frame()
	a.settingsOpen, a.settingsWasOpen, a.settingsPage = true, true, settingsAbout
	tt.Frame()
	tvClickScrolled(t, a, tt, "重启海雀")
	if err := a.hg.hist.Flush(); err != nil {
		t.Fatal(err)
	}

	for i := range 2 {
		if !slices.Contains(args, resumeFlag+"hongguo:now") {
			t.Fatalf("restart %d: args %q", i+1, args)
		}
		b, tt, opened, mu := newHGPlayerTestEnv(t, svc, dur)
		flushTestSettings(t, b) // the environment's own, before it takes a's
		b.loadSettings(a.settingsFile)
		b.openHubLog()
		b.resumeLaunch(args)
		hp := playing(b, tt)
		if ep, _ := hp.currentEpisode(); hp.series.ID != "now" || ep.ID != "two" || hp.resumeTo != 42*time.Second {
			t.Fatalf("restart %d opened %s %s at %v", i+1, hp.series.ID, ep.ID, hp.resumeTo)
		}
		mu.Lock()
		if !b.hgSoftDecode || !(*opened)[0].opts.SourceReader {
			t.Fatal("红果软件解码 did not open the episode")
		}
		mu.Unlock()
		b.hg.player.paused = true
		args = nil
		b.relaunch()
	}
}
