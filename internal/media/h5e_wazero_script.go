//go:build (amd64 || arm64) && !ios

package media

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

const (
	h5eScriptName = "cctv_h5e_live.worker.js"
	h5eScriptMax  = 16 << 20
	// A script at hand is asked about again this often, and this soon after
	// an update that could not be had or used.
	h5eScriptRecheck = 24 * time.Hour
	h5eScriptRetry   = time.Hour
	// With a script at hand, CCTV has this long to start answering.
	h5eRecheckWait = 5 * time.Second
	h5eFetchLimit  = 30 * time.Second
	// The wait after a failed start, doubled each time up to the maximum.
	h5eBackoff    = 5 * time.Second
	h5eBackoffMax = 30 * time.Minute
)

// h5eScriptMeta is kept beside the cached script. A script whose SHA256 is
// another one's was cut short or is not ours, and counts as missing.
type h5eScriptMeta struct {
	SHA256       string    `json:"sha256"`
	ETag         string    `json:"etag,omitempty"`
	LastModified string    `json:"lastModified,omitempty"`
	CheckedAt    time.Time `json:"checkedAt"`
}

// due tells whether CCTV is to be asked for a newer script. TV boxes start
// with their clock years off, so a check in the future counts as none.
func (m h5eScriptMeta) due() bool {
	age := time.Since(m.CheckedAt)
	return age < 0 || age >= h5eScriptRecheck
}

func h5eSHA(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func (w *WazeroH5E) scriptPath() string { return filepath.Join(w.cacheDir, h5eScriptName) }

// cachedScript returns the script on disk, or nil when there is none intact.
func (w *WazeroH5E) cachedScript() ([]byte, h5eScriptMeta) {
	if w.cacheDir == "" {
		return nil, h5eScriptMeta{}
	}
	var meta h5eScriptMeta
	raw, err := os.ReadFile(w.scriptPath() + ".json")
	if err != nil || json.Unmarshal(raw, &meta) != nil {
		return nil, h5eScriptMeta{}
	}
	js, err := os.ReadFile(w.scriptPath())
	if err != nil || h5eSHA(js) != meta.SHA256 {
		return nil, h5eScriptMeta{}
	}
	return js, meta
}

// saveScript keeps a script that has run, and drops what was discovered in
// the ones before it.
func (w *WazeroH5E) saveScript(js []byte, meta h5eScriptMeta) {
	if w.cacheDir == "" {
		return
	}
	if err := h5eWriteFile(w.scriptPath(), js); err != nil {
		log.Printf("cctv h5e wazero: keep script: %v", err)
		return
	}
	w.saveScriptMeta(meta)
	old, _ := filepath.Glob(w.discoveryCachePath("*"))
	for _, p := range old {
		if p != w.discoveryCachePath(meta.SHA256) {
			_ = os.Remove(p)
		}
	}
}

func (w *WazeroH5E) saveScriptMeta(meta h5eScriptMeta) {
	raw, err := json.Marshal(meta)
	if err == nil {
		err = h5eWriteFile(w.scriptPath()+".json", raw)
	}
	if err != nil {
		log.Printf("cctv h5e wazero: keep script: %v", err)
	}
}

func (w *WazeroH5E) dropScript() {
	_ = os.Remove(w.scriptPath())
	_ = os.Remove(w.scriptPath() + ".json")
}

func h5eWriteFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// fetchScript downloads the script. It returns none when CCTV answers that
// have is still the newest.
func (w *WazeroH5E) fetchScript(have h5eScriptMeta) ([]byte, h5eScriptMeta, error) {
	ctx, cancel := context.WithTimeout(w.ctx, h5eFetchLimit)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, w.scriptURL, nil)
	if err != nil {
		return nil, h5eScriptMeta{}, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36")
	req.Header.Set("Referer", h5eHostString+"/")
	if have.SHA256 != "" {
		if have.ETag != "" {
			req.Header.Set("If-None-Match", have.ETag)
		}
		if have.LastModified != "" {
			req.Header.Set("If-Modified-Since", have.LastModified)
		}
	}
	answered := time.AfterFunc(h5eFetchLimit, cancel)
	if have.SHA256 != "" {
		answered.Reset(h5eRecheckWait)
	}
	resp, err := w.httpClient.Do(req)
	answered.Stop()
	if err != nil {
		return nil, h5eScriptMeta{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotModified && have.SHA256 != "" {
		return nil, have, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, h5eScriptMeta{}, fmt.Errorf("HTTP %d fetching %s", resp.StatusCode, w.scriptURL)
	}
	js, err := io.ReadAll(io.LimitReader(resp.Body, h5eScriptMax+1))
	if err != nil {
		return nil, h5eScriptMeta{}, err
	}
	if len(js) > h5eScriptMax {
		return nil, h5eScriptMeta{}, errors.New("player script is too large")
	}
	return js, h5eScriptMeta{
		SHA256:       h5eSHA(js),
		ETag:         resp.Header.Get("ETag"),
		LastModified: resp.Header.Get("Last-Modified"),
		CheckedAt:    time.Now(),
	}, nil
}
