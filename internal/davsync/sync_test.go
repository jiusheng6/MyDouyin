package davsync_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/webdav"

	"douyin/internal/davsync"
	"douyin/internal/dy"
)

const syncPass = "correct horse"

// cloud is a WebDAV server two devices share, counting what they ask of it.
type cloud struct {
	client davsync.Client
	fs     webdav.FileSystem
	asked  []string
	busy   bool // answers 503, as 坚果云 past its limit
}

func newCloud(t *testing.T) *cloud {
	c := &cloud{fs: webdav.NewMemFS()}
	h := &webdav.Handler{Prefix: "/dav", FileSystem: c.fs, LockSystem: webdav.NewMemLS()}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.asked = append(c.asked, r.Method)
		if c.busy {
			w.Header().Set("Retry-After", "900")
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	c.client = davsync.Client{Config: davsync.Config{URL: srv.URL + "/dav/", Dir: "MyDouyin", User: "u", Password: "p"}}
	return c
}

// device is an app's data folder and what it syncs from it.
type device struct {
	t      *testing.T
	cloud  *cloud
	root   string
	syncer davsync.Syncer
	now    time.Time
}

func newDevice(t *testing.T, c *cloud) *device {
	root := t.TempDir()
	d := &device{t: t, cloud: c, root: root, now: time.Now().Add(-time.Hour)}
	d.syncer = davsync.Syncer{StatePath: filepath.Join(root, "webdav-sync.json"), Now: func() time.Time { return d.now }}
	return d
}

func (d *device) write(path, data string) {
	d.t.Helper()
	p := filepath.Join(d.root, filepath.FromSlash(path))
	if err := errors.Join(os.MkdirAll(filepath.Dir(p), 0o755), os.WriteFile(p, []byte(data), 0o600)); err != nil {
		d.t.Fatal(err)
	}
}

func (d *device) read(path string) string {
	b, _ := os.ReadFile(filepath.Join(d.root, filepath.FromSlash(path)))
	return string(b)
}

func (d *device) sets() []davsync.Set {
	edit := func(_ context.Context, path string, edit func([]byte) []byte) error {
		if b := edit([]byte(d.read(path))); b != nil {
			d.write(path, string(b))
		}
		return nil
	}
	logins := davsync.LoginSet(func(context.Context) ([]davsync.File, error) {
		var out []davsync.File
		for _, p := range []string{"Douyin/cookies.json", "Douyin/hongguo-session.json", "Douyin/hongguo-device.json"} {
			if b := d.read(p); b != "" {
				out = append(out, davsync.File{Path: p, Data: []byte(b)})
			}
		}
		return out, nil
	}, func(_ context.Context, files []davsync.File) error {
		for _, f := range files {
			d.write(f.Path, string(f.Data))
		}
		return nil
	})
	return append([]davsync.Set{logins}, davsync.DocSets(filepath.Join(d.root, "Douyin"), edit)...)
}

// sync syncs d a minute later and checks what went each way.
func (d *device) sync(up, down int) {
	d.t.Helper()
	d.now = d.now.Add(time.Minute)
	st, err := d.syncer.Sync(d.t.Context(), d.cloud.client, syncPass, d.sets(), true, 0)
	if err != nil || st.Up != up || st.Down != down {
		d.t.Fatalf("sync sent %d and took %d (%v), want %d and %d", st.Up, st.Down, err, up, down)
	}
}

func cookies(session string, issued time.Time) string {
	return fmt.Sprintf(`[{"name":"sessionid","value":%q},{"name":"sid_guard","value":"%s%%7C%d%%7C5184000%%7Cx"},{"name":"ttwid","value":"%d"}]`,
		session, session, issued.Unix(), time.Now().UnixNano())
}

func history(entries ...string) string { return "[" + strings.Join(entries, ",") + "]" }

func played(id string, at time.Time, sec int) string {
	return fmt.Sprintf(`{"variant_id":%q,"title":%q,"position_sec":%d,"updated_at":%q}`, id, id, sec, at.UTC().Format(time.RFC3339Nano))
}

// Each device keeps what it changed and takes what the other did; only the
// rows that differ move, and with none the server is asked once.
func TestSyncMergesBothWays(t *testing.T) {
	c := newCloud(t)
	pc, phone := newDevice(t, c), newDevice(t, c)
	t0 := pc.now
	const hist, follows = "Douyin/emby-history.json", "Douyin/live-follows.json"
	room := func(id string) string {
		return fmt.Sprintf(`{"id":"x-%s","platform":"huya","roomId":%q,"createdAt":1000}`, id, id)
	}
	pc.write(hist, history(played("a", t0.Add(-3*time.Hour), 10), played("b", t0.Add(-time.Hour), 20)))
	pc.write(follows, `{"channels":[`+room("1")+`,`+room("2")+`],"hiddenDefaultGroups":["LOL"]}`)
	phone.write(hist, history(played("a", t0.Add(-2*time.Hour), 99), played("c", t0.Add(-time.Hour), 30)))

	pc.sync(4, 0)
	phone.sync(2, 3) // sends a, watched later, and c; takes b and the rooms
	pc.sync(0, 2)
	for _, d := range []*device{pc, phone} {
		var got []struct {
			ID  string `json:"variant_id"`
			Sec int    `json:"position_sec"`
		}
		if err := json.Unmarshal([]byte(d.read(hist)), &got); err != nil || len(got) != 3 {
			t.Fatalf("history %s: %v", d.read(hist), err)
		}
		for _, e := range got {
			if want := map[string]int{"a": 99, "b": 20, "c": 30}[e.ID]; e.Sec != want {
				t.Errorf("%s is at %d, want %d", e.ID, e.Sec, want)
			}
		}
	}

	c.asked = nil
	pc.sync(0, 0)
	phone.sync(0, 0)
	if got := strings.Join(c.asked, " "); got != "PROPFIND PROPFIND" {
		t.Errorf("two syncs of nothing asked %s", got)
	}

	// A follow dropped on the phone goes from the PC too, which keeps the
	// groups it hid itself.
	phone.write(follows, `{"channels":[`+room("2")+`]}`)
	phone.sync(1, 0)
	pc.sync(0, 1)
	if got := pc.read(follows); strings.Contains(got, "x-1") || !strings.Contains(got, "x-2") || !strings.Contains(got, "LOL") {
		t.Errorf("the PC's follows: %s", got)
	}
	// An uninstalled plugin's history goes from this device alone.
	os.Remove(filepath.Join(phone.root, filepath.FromSlash(hist)))
	phone.sync(0, 0)
	pc.sync(0, 0)
}

// A history that a damaged file left empty stays on the other devices; one
// cleared by hand goes from them.
func TestSyncTakesNoDamageForDeletion(t *testing.T) {
	c := newCloud(t)
	pc, phone := newDevice(t, c), newDevice(t, c)
	var items []string
	for i := range 8 {
		items = append(items, fmt.Sprintf(`{"src":"bili","id":"BV%d","at":%q}`, i, pc.now.Add(-time.Hour).Format(time.RFC3339)))
	}
	full := `{"version":1,"watched":[` + strings.Join(items, ",") + `]}`
	pc.write(davsync.HubDoc, full)
	pc.sync(8, 0)
	phone.sync(0, 8)

	phone.write(davsync.HubDoc, `{"version":1,"watched":[]}`)
	phone.sync(0, 0)
	pc.sync(0, 0)
	phone.write(davsync.HubDoc, `{"version":1,"watched":[],"cleared":{"bili":"2026-12-26T00:00:00Z"}}`)
	phone.sync(8, 0)
	pc.sync(0, 8)
	if got := pc.read(davsync.HubDoc); strings.Contains(got, "BV") {
		t.Fatalf("the PC keeps %s", got)
	}
}

func TestSyncKeepsTheLatestLogin(t *testing.T) {
	c := newCloud(t)
	pc, phone := newDevice(t, c), newDevice(t, c)
	const path = "Douyin/cookies.json"
	stale := cookies("stale-session", pc.now.Add(-50*24*time.Hour))
	fresh := cookies("fresh-session", pc.now.Add(-time.Hour))

	// The phone's old login reaches the folder first and still loses.
	phone.write(path, stale)
	phone.sync(1, 0)
	pc.write(path, fresh)
	pc.write("Douyin/hongguo-session.json", `{"cookie":"sessionid=hg","saved_at":1700000000}`)
	pc.write("Douyin/hongguo-device.json", `{"id":"pc-device"}`)
	pc.sync(2, 0)
	if pc.read(path) != fresh {
		t.Fatal("an old login replaced the PC's")
	}
	phone.sync(0, 2)
	if phone.read(path) != fresh || !strings.Contains(phone.read("Douyin/hongguo-device.json"), "pc-device") {
		t.Fatal("the phone did not get the PC's logins")
	}

	// Cookies that change with use are no new login, nor is signing out one.
	phone.write(path, cookies("fresh-session", pc.now))
	phone.sync(0, 0)
	phone.write(path, "[]")
	phone.sync(0, 0)
	pc.sync(0, 0)
	if phone.read(path) != "[]" {
		t.Fatal("signing out did not last")
	}

	f, err := c.fs.OpenFile(t.Context(), "/MyDouyin/mydouyin-sync-accounts.json", os.O_RDONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	b.ReadFrom(f)
	if s := b.String(); strings.Contains(s, "session") || strings.Contains(s, syncPass) {
		t.Fatalf("the folder tells of logins: %.200s", s)
	}

	// An account list joins, each account with its newer login.
	list := func(id, cookies string) string { return `[{"sec_uid":"` + id + `","cookies":` + cookies + `}]` }
	merged := dy.MergeLogins(dy.ParseLogins([]byte(list("me", fresh))), dy.ParseLogins([]byte(list("me", stale))))
	if len(merged) != 1 || dy.SessionOf(merged[0].Cookies) != "fresh-session" {
		t.Fatalf("the list went back to an old login: %+v", merged)
	}

	tv := newDevice(t, c)
	if _, err := tv.syncer.Sync(t.Context(), c.client, "wrong horse", tv.sets(), true, 0); !errors.Is(err, davsync.ErrSyncPassphrase) {
		t.Fatalf("another passphrase: %v", err)
	}
}

// A set keeps rows it does not take: the phone leaves the desktop's settings
// in the folder.
func TestSyncLeavesOtherPlatformsRows(t *testing.T) {
	c := newCloud(t)
	settings := func(prefix string, m map[string]string) davsync.Set {
		return davsync.Set{
			Name: "settings",
			Read: func(context.Context) (map[string]davsync.Local, func([]string) []string, error) {
				rows := map[string]davsync.Local{}
				for k, v := range m {
					rows[prefix+k] = davsync.Local{V: json.RawMessage(v)}
				}
				return rows, func(gone []string) []string { return gone }, nil
			},
			Hash:  func(_ string, v json.RawMessage) string { return string(v) },
			Takes: func(k string) bool { return strings.HasPrefix(k, prefix) },
			Apply: func(_ context.Context, rows map[string]json.RawMessage) error {
				for k, v := range rows {
					m[strings.TrimPrefix(k, prefix)] = string(v)
				}
				return nil
			},
		}
	}
	sync := func(d *device, set davsync.Set, up, down int) {
		t.Helper()
		d.now = d.now.Add(time.Minute)
		st, err := d.syncer.Sync(t.Context(), c.client, syncPass, []davsync.Set{set}, true, 0)
		if err != nil || st.Up != up || st.Down != down {
			t.Fatalf("sent %d, took %d (%v), want %d and %d", st.Up, st.Down, err, up, down)
		}
	}
	desk, desk2, phone := map[string]string{"speed": "1"}, map[string]string{"speed": "2"}, map[string]string{"speed": "3"}
	a, b, p := newDevice(t, c), newDevice(t, c), newDevice(t, c)
	sync(a, settings("desktop#", desk), 1, 0)
	sync(p, settings("mobile#", phone), 1, 0)
	sync(b, settings("desktop#", desk2), 0, 1) // new here: the folder's settings win
	if desk2["speed"] != "1" || phone["speed"] != "3" {
		t.Fatalf("settings %v and %v", desk2, phone)
	}
	desk2["speed"] = "4"
	sync(b, settings("desktop#", desk2), 1, 0)
	sync(a, settings("desktop#", desk), 0, 1)
	if desk["speed"] != "4" {
		t.Fatalf("a change did not arrive: %v", desk)
	}
}

func TestSyncReportsThrottling(t *testing.T) {
	c := newCloud(t)
	c.busy = true
	d := newDevice(t, c)
	_, err := d.syncer.Sync(t.Context(), c.client, syncPass, d.sets(), true, 0)
	var busy *davsync.ThrottledError
	if !errors.As(err, &busy) || busy.Wait != 15*time.Minute || d.syncer.Status().Error == "" {
		t.Fatalf("%v, status %+v", err, d.syncer.Status())
	}
}
