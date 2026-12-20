// Copyright 2026 MyDouyin Authors
// SPDX-License-Identifier: Apache-2.0

package fq

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// corruptShelves are what a power cut leaves of fanqie-shelf.json (#1138):
// a file of NUL bytes, or JSON cut off mid-write.
var corruptShelves = map[string][]byte{
	"nul":       bytes.Repeat([]byte{0}, 4096),
	"truncated": []byte(`{"version":1,"items":[{"book_id":"7","title":"半`),
}

func onlyBackup(t *testing.T, dir, name string) string {
	t.Helper()
	m, err := filepath.Glob(filepath.Join(dir, name+".corrupt-*.bak"))
	if err != nil || len(m) != 1 {
		t.Fatalf("backups of %s: %v, %v", name, m, err)
	}
	return m[0]
}

// #1138: a corrupt shelf no longer stops MyFanqie from opening. It is moved
// aside byte for byte, the shelf opens empty, and the next save writes a
// shelf the next start reads.
func TestCorruptShelfIsMovedAsideAndShelfStartsEmpty(t *testing.T) {
	for name, raw := range corruptShelves {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, shelfFileName)
			if err := os.WriteFile(path, raw, 0o600); err != nil {
				t.Fatal(err)
			}
			now := func() time.Time { return time.Date(2026, 12, 20, 13, 5, 0, 0, time.UTC) }

			st, err := NewStore(dir, now)
			if err != nil {
				t.Fatalf("NewStore on a corrupt shelf: %v", err)
			}
			if got := st.ListRecent(0); len(got) != 0 {
				t.Fatalf("recovered shelf has %d books", len(got))
			}
			bak := onlyBackup(t, dir, shelfFileName)
			if st.recovered != bak {
				t.Fatalf("recovered = %q, want %q", st.recovered, bak)
			}
			if kept, _ := os.ReadFile(bak); !bytes.Equal(kept, raw) {
				t.Fatal("the backup is not the corrupt file as it was")
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("corrupt shelf still in place: %v", err)
			}

			if _, err := st.SetProgress(ShelfItem{BookID: "7", Title: "书", LastItemID: "c1"}); err != nil {
				t.Fatal(err)
			}
			again, err := NewStore(dir, now)
			if err != nil {
				t.Fatalf("reopen: %v", err)
			}
			if it, ok := again.GetShelfItem("", "7"); !ok || it.LastItemID != "c1" {
				t.Fatalf("progress after recovery = %+v, %v", it, ok)
			}
			if again.recovered != "" {
				t.Fatalf("a good shelf was reported recovered: %q", again.recovered)
			}
			ents, _ := os.ReadDir(dir)
			for _, e := range ents {
				if strings.HasSuffix(e.Name(), ".tmp") {
					t.Fatalf("temp file left behind: %s", e.Name())
				}
			}
		})
	}
}

// #1138: the custom book sources file heals the same way.
func TestCorruptSourcesAreMovedAside(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, sourcesFileName), corruptShelves["nul"], 0o600); err != nil {
		t.Fatal(err)
	}
	ss, err := NewSourceStore(dir)
	if err != nil {
		t.Fatalf("NewSourceStore on corrupt sources: %v", err)
	}
	if ss.recovered != onlyBackup(t, dir, sourcesFileName) {
		t.Fatalf("recovered = %q", ss.recovered)
	}
}

// #1138: NewService opens over a corrupt shelf and names the backup, which
// MyFanqie shows in a toast, instead of failing with "parse shelf".
func TestServiceOpensOverCorruptShelf(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, shelfFileName), corruptShelves["nul"], 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := DefaultConfig(dir)
	cfg.DisableOHG = true
	cfg.DisableAppChannel = true
	cfg.Secrets = NewMemorySecretStore()
	svc, err := NewService(cfg)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()
	got := svc.RecoveredFiles()
	if len(got) != 1 || got[0] != onlyBackup(t, dir, shelfFileName) {
		t.Fatalf("RecoveredFiles = %v", got)
	}
}
