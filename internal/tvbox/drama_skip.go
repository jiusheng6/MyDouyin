package tvbox

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"douyin/internal/atomicfile"
)

// The skip rules of titles outside MyTV, whose store keeps its own: a file for
// each title in the settings directory, as the desktop and the phones both do.
// source is "renren" or "plugin:<id>".

// LoadDramaSkip is the rule of a title, the zero one when it has none.
func LoadDramaSkip(settingsDir, source, id string) SkipRule {
	var rule SkipRule
	if data, err := os.ReadFile(dramaSkipFile(settingsDir, source, id)); err == nil && json.Unmarshal(data, &rule) != nil {
		return SkipRule{}
	}
	return rule
}

// SaveDramaSkip keeps the rule of a title; the zero one forgets it.
func SaveDramaSkip(settingsDir, source, id string, rule SkipRule) error {
	path := dramaSkipFile(settingsDir, source, id)
	if rule == (SkipRule{}) {
		if err := os.Remove(path); !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	data, err := json.Marshal(rule)
	if err != nil {
		return err
	}
	return atomicfile.Write(path, data, 0o600)
}

func dramaSkipFile(settingsDir, source, id string) string {
	return filepath.Join(settingsDir, "drama-skip", fmt.Sprintf("%x.json", sha256.Sum256([]byte(source+"\x00"+id))))
}
