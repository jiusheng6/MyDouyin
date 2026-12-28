package davsync

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"douyin/internal/atomicfile"
)

// Automatic sync keeps one sealed file per Set in the folder, a table of
// rows: one login, one watched work, one setting. Each row carries when it
// last changed, and the later one wins row by row, so two devices that both
// changed something each take the other's changes and lose none of their own.
// A row this app has no use for, as another platform's setting, stays in the
// file as it is.

const (
	syncFormat   = "mydouyin-sync"
	syncVersion  = 1
	syncMaxBytes = 32 << 20
	// tombstoneLife is how long a deletion is kept for the devices that have
	// not seen it.
	tombstoneLife = 180 * 24 * time.Hour
)

// ErrSyncPassphrase is a folder synced under another passphrase.
var ErrSyncPassphrase = errors.New("账号口令和云端的不一致，请填其他设备上用的同一个口令")

// ErrLater is Apply finding this a bad moment, as with a video playing.
var ErrLater = errors.New("davsync: not now")

func syncName(set string) string { return "mydouyin-sync-" + set + ".json" }

// Row is one row in the folder: V as of T, in Unix milliseconds. An empty V
// is a deletion.
type Row struct {
	T int64           `json:"t"`
	V json.RawMessage `json:"v,omitempty"`
}

// Local is a row as this device has it now. T is when it changed, 0 when the
// row does not tell; Created says T is only when it was made, so a later
// change is as of the sync that finds it.
type Local struct {
	V       json.RawMessage
	T       int64
	Created bool
}

// Set is one kind of data that syncs, in a file of its own.
type Set struct {
	Name string
	// Read is what this device has. deleted picks, of the rows gone since the
	// last sync, those deleted here; nil is none.
	Read func(ctx context.Context) (rows map[string]Local, deleted func(gone []string) []string, err error)
	// Keep has a row nothing dates stay as it is here when the folder holds
	// another version as old; otherwise the folder's wins.
	Keep bool
	// Join is whether a row from the folder joins the one here instead of
	// replacing it, and Adds whether mine, joined with in, has something in
	// lacks, which the folder is still to get. Nil is never.
	Join func(key string) bool
	Adds func(mine, in json.RawMessage) bool
	// Hash tells versions of a row apart.
	Hash func(key string, v json.RawMessage) string
	// Takes is whether a row of the folder has a place on this device.
	Takes func(key string) bool
	// Apply puts rows from the folder in place; an empty one is deleted. With
	// ErrLater the next sync offers them again.
	Apply func(ctx context.Context, rows map[string]json.RawMessage) error
}

// Status is how automatic sync went last, for the settings page.
type Status struct {
	At    time.Time `json:"at,omitzero"` // the last sync that went through
	Up    int       `json:"up"`          // rows it sent
	Down  int       `json:"down"`        // rows it took in
	Error string    `json:"error,omitempty"`
}

type seenRow struct {
	T int64  `json:"t"`
	H string `json:"h,omitempty"` // "" is a deletion
	// Off is a row this device took but does not hold, as a setting it does
	// not know: its absence is no deletion.
	Off bool `json:"off,omitempty"`
}

type seenFile struct {
	Tag  string             `json:"tag"` // the folder's file as last read or written
	Rows map[string]seenRow `json:"rows"`
}

type syncState struct {
	Folder string               `json:"folder"` // which folder this is about
	Files  map[string]*seenFile `json:"files"`
	Status Status               `json:"status"`
}

// Syncer syncs Sets with a folder. StatePath keeps what the last sync left on
// both sides, which is how the next one tells what changed.
type Syncer struct {
	StatePath string
	Now       func() time.Time // nil is time.Now

	run  sync.Mutex // one sync at a time
	keys keyring
	mu   sync.Mutex // guards the state file
}

func (s *Syncer) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Syncer) load() syncState {
	s.mu.Lock()
	defer s.mu.Unlock()
	var st syncState
	if b, err := os.ReadFile(s.StatePath); err == nil {
		_ = json.Unmarshal(b, &st) // a damaged file starts over, as a first sync
	}
	return st
}

func (s *Syncer) save(st syncState) error {
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return atomicfile.Write(s.StatePath, b, 0o600)
}

// Status is how the last sync went.
func (s *Syncer) Status() Status { return s.load().Status }

// Sync brings the folder and this device to the same rows. Unless force, it
// asks the server nothing when nothing changed here and the last sync is
// younger than fresh.
func (s *Syncer) Sync(ctx context.Context, dav Client, passphrase string, sets []Set, force bool, fresh time.Duration) (Status, error) {
	s.run.Lock()
	defer s.run.Unlock()
	st := s.load()
	folder := strings.Join([]string{dav.URL, dav.Dir, dav.User}, "\n")
	sum := sha256.Sum256([]byte(folder))
	if folder = hex.EncodeToString(sum[:8]); st.Folder != folder {
		st = syncState{Folder: folder, Status: Status{}}
	}
	if st.Files == nil {
		st.Files = map[string]*seenFile{}
	}
	up, down, ran, err := s.sync(ctx, dav, passphrase, sets, &st, force, fresh)
	switch {
	case err != nil:
		st.Status.Error = err.Error()
	case ran:
		st.Status = Status{At: s.now(), Up: up, Down: down}
	default:
		return st.Status, nil
	}
	return st.Status, errors.Join(err, s.save(st))
}

func (s *Syncer) sync(ctx context.Context, dav Client, passphrase string, sets []Set, st *syncState, force bool, fresh time.Duration) (up, down int, ran bool, err error) {
	if len([]rune(passphrase)) < MinPassphrase {
		return 0, 0, true, fmt.Errorf("先设一个账号口令（至少 %d 个字符），登录账号要加密后才能同步", MinPassphrase)
	}
	now := s.now()
	mine := make([]map[string]*localRow, len(sets))
	changed := make([]bool, len(sets))
	for i, set := range sets {
		seen := st.Files[set.Name]
		if seen == nil {
			seen = &seenFile{}
			st.Files[set.Name] = seen
		}
		if mine[i], changed[i], err = stamp(ctx, set, seen, now); err != nil {
			return 0, 0, true, err
		}
		force = force || changed[i]
	}
	if !force && st.Status.Error == "" && now.Sub(st.Status.At) < fresh {
		return 0, 0, false, nil
	}
	dir, tags, err := dav.list(ctx)
	if err != nil {
		return 0, 0, true, err
	}
	for i, set := range sets {
		seen, tag := st.Files[set.Name], tags[syncName(set.Name)]
		if !changed[i] && tag == seen.Tag {
			continue
		}
		u, d, err := s.syncSet(ctx, dav, dir, passphrase, set, seen, tag, mine[i], now)
		up, down = up+u, down+d
		if err != nil {
			return up, down, true, err
		}
		if err := s.save(*st); err != nil {
			return up, down, true, err
		}
	}
	return up, down, true, nil
}

type localRow struct {
	Row
	hash    string
	unknown bool // nothing says when it changed: the folder's version wins
}

// stamp dates what this device has by what the last sync left: a row that is
// the same keeps its time, one that differs or is gone changed since.
func stamp(ctx context.Context, set Set, seen *seenFile, now time.Time) (map[string]*localRow, bool, error) {
	rows, deleted, err := set.Read(ctx)
	if err != nil {
		return nil, false, err
	}
	out := make(map[string]*localRow, len(rows))
	changed := false
	nowMS := now.UnixMilli()
	for k, l := range rows {
		r := &localRow{Row: Row{V: l.V, T: min(l.T, nowMS)}, hash: set.Hash(k, l.V)}
		out[k] = r
		was, ok := seen.Rows[k]
		switch {
		case !ok:
			r.unknown, changed = r.T == 0, true
		case was.H == r.hash:
			r.T = was.T
		default:
			if r.T == 0 || l.Created {
				r.T = nowMS
			}
			r.T, changed = max(r.T, was.T+1), true
		}
	}
	var gone []string
	for k, was := range seen.Rows {
		switch {
		case out[k] != nil || was.Off:
		case was.H == "":
			out[k] = &localRow{Row: Row{T: was.T}}
		default:
			gone = append(gone, k)
		}
	}
	if deleted != nil && len(gone) > 0 {
		for _, k := range deleted(gone) {
			out[k], changed = &localRow{Row: Row{T: max(nowMS, seen.Rows[k].T+1)}}, true
		}
	}
	return out, changed, nil
}

func (s *Syncer) syncSet(ctx context.Context, dav Client, dir *url.URL, passphrase string, set Set, seen *seenFile, tag string, mine map[string]*localRow, now time.Time) (up, down int, err error) {
	u := dir.JoinPath(syncName(set.Name))
	cloud := map[string]Row{}
	if tag != "" {
		b, ok, err := dav.GetOptional(ctx, u, syncMaxBytes)
		if err != nil {
			return 0, 0, err
		}
		if ok {
			if cloud, err = s.keys.open(b, set.Name, passphrase); err != nil {
				return 0, 0, err
			}
		}
	}
	next := make(map[string]seenRow, len(mine))
	pull := map[string]json.RawMessage{}
	for k, l := range mine {
		r, ok := cloud[k]
		was, known := seen.Rows[k]
		if ok && l.unknown && len(r.V) == 0 {
			l.T = now.UnixMilli() // added here, whatever another device deleted
		}
		join := set.Join != nil && set.Join(k) && (!known || r.T > was.T) && set.Hash(k, r.V) != l.hash
		switch {
		case ok && (join || r.T > l.T || r.T == l.T && !set.Keep && !(known && was.T == r.T) && set.Hash(k, r.V) != l.hash):
			pull[k] = r.V
		case !ok || l.T > r.T:
			cloud[k] = l.Row
			up++
			next[k] = seenRow{T: l.T, H: l.hash}
		default:
			next[k] = seenRow{T: l.T, H: l.hash}
		}
	}
	for k, r := range cloud {
		if mine[k] != nil {
			continue
		}
		was, known := seen.Rows[k]
		switch {
		case !set.Takes(k):
			if known {
				next[k] = was
			}
		case known && was.T >= r.T:
			next[k] = was
		case len(r.V) == 0:
			next[k] = seenRow{T: r.T}
		default:
			pull[k] = r.V
		}
	}
	if up > 0 {
		for k, r := range cloud {
			if len(r.V) == 0 && now.Sub(time.UnixMilli(r.T)) > tombstoneLife {
				delete(cloud, k)
				delete(next, k)
			}
		}
		b, err := s.keys.seal(cloud, set.Name, passphrase)
		if err != nil {
			return 0, 0, err
		}
		if tag, err = dav.putTag(ctx, u, b); err != nil {
			return 0, 0, err
		}
	}
	if len(pull) > 0 {
		if err := set.Apply(ctx, pull); errors.Is(err, ErrLater) {
			for k := range pull {
				if was, ok := seen.Rows[k]; ok {
					next[k] = was
				}
			}
			seen.Tag, seen.Rows = "?", next
			return up, 0, nil
		} else if err != nil {
			return up, 0, err
		}
		// What is here now is the folder's version, as this device keeps it.
		rows, _, err := set.Read(ctx)
		if err != nil {
			return up, 0, err
		}
		for k := range pull {
			row := seenRow{T: cloud[k].T}
			if l, ok := rows[k]; ok {
				row.H = set.Hash(k, l.V)
				if set.Join != nil && set.Join(k) && set.Adds(l.V, pull[k]) {
					row.H = set.Hash(k, pull[k])
				}
			} else {
				row.Off = len(pull[k]) > 0
			}
			next[k] = row
		}
	}
	seen.Tag, seen.Rows = tag, next
	return up, len(pull), nil
}

const listBody = `<?xml version="1.0" encoding="utf-8"?><d:propfind xmlns:d="DAV:"><d:prop><d:getetag/><d:getlastmodified/><d:getcontentlength/></d:prop></d:propfind>`

// list is the folder and a tag for each file in it, which changes as the file
// does. One request, but for a folder that is not made yet.
func (d Client) list(ctx context.Context) (*url.URL, map[string]string, error) {
	dir, segs, err := d.folder()
	if err != nil {
		return nil, nil, err
	}
	for _, s := range segs {
		dir = dir.JoinPath(s + "/")
	}
	resp, err := d.Do(ctx, "PROPFIND", dir, []byte(listBody), http.Header{
		"Depth":        {"1"},
		"Content-Type": {"application/xml; charset=utf-8"},
	})
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusMultiStatus:
	case http.StatusNotFound, http.StatusConflict:
		dir, err := d.Collection(ctx, true)
		return dir, nil, err
	default:
		return nil, nil, throttled(resp, statusError("连接", resp.StatusCode))
	}
	var ms struct {
		Responses []struct {
			Href  string `xml:"DAV: href"`
			Props []struct {
				ETag     string `xml:"DAV: prop>getetag"`
				Modified string `xml:"DAV: prop>getlastmodified"`
				Size     string `xml:"DAV: prop>getcontentlength"`
			} `xml:"DAV: propstat"`
		} `xml:"DAV: response"`
	}
	if err := xml.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&ms); err != nil {
		return nil, nil, errors.New("服务器没有返回 WebDAV 目录，请填写网盘的 WebDAV 文件夹地址")
	}
	tags := map[string]string{}
	for _, r := range ms.Responses {
		tag := ""
		for _, p := range r.Props {
			if p.ETag != "" {
				tag = p.ETag
			} else if tag == "" {
				tag = p.Modified + "/" + p.Size
			}
		}
		tags[path.Base(r.Href)] = tag // the names are ASCII: nothing to unescape
	}
	return resp.Request.URL, tags, nil
}

// putTag writes data to u and returns the file's new tag, one no file has
// when the server does not say.
func (d Client) putTag(ctx context.Context, u *url.URL, data []byte) (string, error) {
	resp, err := d.Do(ctx, http.MethodPut, u, data, http.Header{"Content-Type": {"application/json"}})
	if err != nil {
		return "", err
	}
	resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK, http.StatusCreated, http.StatusNoContent:
		if tag := resp.Header.Get("ETag"); tag != "" {
			return tag, nil
		}
		return "?", nil
	}
	return "", throttled(resp, statusError("上传", resp.StatusCode))
}

// keyring keeps the keys derived for a passphrase: PBKDF2 takes seconds on a
// TV box, so a file is sealed with the salt of the one opened before it, and
// all devices come to share one key.
type keyring struct {
	pass string
	salt string
	keys map[string]cipher.AEAD
}

func (k *keyring) key(passphrase, salt string, iter int) (cipher.AEAD, error) {
	if k.pass != passphrase || k.keys == nil {
		*k = keyring{pass: passphrase, keys: map[string]cipher.AEAD{}}
	}
	id := fmt.Sprintf("%d/%x", iter, salt)
	if a := k.keys[id]; a != nil {
		return a, nil
	}
	a, err := gcm(passphrase, []byte(salt), iter)
	if err != nil {
		return nil, err
	}
	k.keys[id] = a
	return a, nil
}

func (k *keyring) seal(rows map[string]Row, set, passphrase string) ([]byte, error) {
	var plain bytes.Buffer
	zw := gzip.NewWriter(&plain)
	if err := json.NewEncoder(zw).Encode(rows); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	salt := k.salt
	if k.pass != passphrase || salt == "" {
		b := make([]byte, 16)
		rand.Read(b)
		salt = string(b)
	}
	aead, err := k.key(passphrase, salt, accountsIter)
	if err != nil {
		return nil, err
	}
	k.salt = salt
	s := sealed{Format: syncFormat, Version: syncVersion, KDF: accountsKDF, Iterations: accountsIter, Salt: []byte(salt), Nonce: make([]byte, aead.NonceSize())}
	rand.Read(s.Nonce)
	s.Data = aead.Seal(nil, s.Nonce, plain.Bytes(), append(s.header(), set...))
	return json.Marshal(s)
}

func (k *keyring) open(b []byte, set, passphrase string) (map[string]Row, error) {
	damaged := fmt.Errorf("云端的同步文件 %s 读不出来，可能损坏了；在网盘里删掉它，下次同步会重建", syncName(set))
	var s sealed
	if err := json.Unmarshal(b, &s); err != nil || s.Format != syncFormat || s.Iterations < 1 || s.Iterations > accountsMaxIter || len(s.Salt) == 0 {
		return nil, damaged
	}
	if s.Version > syncVersion || s.KDF != accountsKDF {
		return nil, errors.New("云端的同步数据来自更新版本的 MyDouyin，请先更新")
	}
	aead, err := k.key(passphrase, string(s.Salt), s.Iterations)
	if err != nil {
		return nil, err
	}
	if len(s.Nonce) != aead.NonceSize() {
		return nil, damaged
	}
	plain, err := aead.Open(nil, s.Nonce, s.Data, append(s.header(), set...))
	if err != nil {
		return nil, ErrSyncPassphrase
	}
	if s.Iterations == accountsIter {
		k.salt = string(s.Salt)
	}
	zr, err := gzip.NewReader(bytes.NewReader(plain))
	if err != nil {
		return nil, damaged
	}
	var rows map[string]Row
	if err := json.NewDecoder(zr).Decode(&rows); err != nil || rows == nil {
		return nil, damaged
	}
	return rows, nil
}
