package plugin

import (
	"context"
	"hash/fnv"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	defaultDevWatchInterval = 350 * time.Millisecond
	devWatchMaxHashBytes    = 512 << 10
)

type devFileSig struct {
	modUnixNano int64
	size        int64
	hash        uint64
}

func isDevWatchedFile(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "manifest.json" {
		return true
	}
	switch filepath.Ext(lower) {
	case ".ts", ".mts", ".js", ".mjs", ".json", ".svg", ".png":
		return true
	default:
		return false
	}
}

func snapshotDevDir(dir string) map[string]devFileSig {
	out := map[string]devFileSig{}
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != dir && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") || !isDevWatchedFile(d.Name()) {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		sig := devFileSig{
			modUnixNano: info.ModTime().UnixNano(),
			size:        info.Size(),
		}
		if info.Size() <= devWatchMaxHashBytes {
			if raw, rerr := os.ReadFile(path); rerr == nil {
				h := fnv.New64a()
				_, _ = h.Write(raw)
				sig.hash = h.Sum64()
			}
		}
		out[filepath.ToSlash(rel)] = sig
		return nil
	})
	return out
}

func devSnapshotsEqual(a, b map[string]devFileSig) bool {
	if len(a) != len(b) {
		return false
	}
	for k, va := range a {
		if vb, ok := b[k]; !ok || va != vb {
			return false
		}
	}
	return true
}

// WatchDevDirs polls each directory in dirs at interval (defaulting to 350ms)
// and invokes onChange(dir) whenever any manifest.json, *.ts, *.js, *.json,
// *.svg (or *.png/*.mts/*.mjs) file is added, removed, or modified. It blocks
// until ctx is canceled.
func WatchDevDirs(ctx context.Context, dirs []string, interval time.Duration, onChange func(dir string)) {
	clean := normalizeDevDirs(dirs)
	if len(clean) == 0 || onChange == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if interval <= 0 {
		interval = defaultDevWatchInterval
	}

	snapshots := make(map[string]map[string]devFileSig, len(clean))
	for _, dir := range clean {
		snapshots[dir] = snapshotDevDir(dir)
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			for _, dir := range clean {
				next := snapshotDevDir(dir)
				if !devSnapshotsEqual(snapshots[dir], next) {
					snapshots[dir] = next
					onChange(dir)
				}
			}
		}
	}
}
