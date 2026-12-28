package plugin

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const (
	maxBundleFileBytes    = 8 << 20  // 8 MiB per file inside a plugin bundle
	maxBundleArchiveBytes = 24 << 20 // 24 MiB max archive size
	// MaxArchiveBytes is the largest .zip / .mdp package a client may send.
	MaxArchiveBytes = maxBundleArchiveBytes
)

// SyncDir is where a companion sync carries plugin packages, one directory a
// plugin, under the user's config directory.
const SyncDir = "Douyin/plugins/"

// SyncFiles is every external plugin's package as a companion sync carries
// it, by path.
func (r *Registry) SyncFiles() (map[string][]byte, error) {
	bundles, err := r.ExportExternal()
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{}
	for _, b := range bundles {
		files[SyncDir+b.ID+"/manifest.json"] = b.ManifestJSON
		for name, data := range b.Files {
			files[SyncDir+b.ID+"/"+name] = data
		}
	}
	return files, nil
}

// SyncBundles gathers the plugin packages among a companion sync's files, by
// plugin ID.
func SyncBundles(files map[string][]byte) map[string]Bundle {
	bundles := map[string]Bundle{}
	for rel, data := range files {
		rel, ok := strings.CutPrefix(rel, SyncDir)
		id, name, inDir := strings.Cut(rel, "/")
		if !ok || !inDir || validatePluginID(id) != nil {
			continue
		}
		b := bundles[id]
		if b.Files == nil {
			b = Bundle{ID: id, Files: map[string][]byte{}}
		}
		if name == "manifest.json" {
			b.ManifestJSON = data
		} else {
			b.Files[name] = data
		}
		bundles[id] = b
	}
	return bundles
}

// BundleFromPath reads a plugin Bundle from a directory path, a direct path to
// manifest.json, or a .zip / .mdp archive file.
func BundleFromPath(target string) (Bundle, error) {
	target = strings.TrimSpace(target)
	if target == "" {
		return Bundle{}, errors.New("plugin: empty path")
	}
	info, err := os.Stat(target)
	if err != nil {
		return Bundle{}, err
	}
	if !info.IsDir() {
		if strings.EqualFold(filepath.Base(target), "manifest.json") {
			return bundleFromDir(filepath.Dir(target))
		}
		lower := strings.ToLower(target)
		if strings.HasSuffix(lower, ".zip") || strings.HasSuffix(lower, ".mdp") {
			return bundleFromZip(target)
		}
		return Bundle{}, fmt.Errorf("plugin: unsupported file %q (expected plugin folder, manifest.json, .zip, or .mdp)", filepath.Base(target))
	}
	return bundleFromDir(target)
}

func bundleFromDir(dir string) (Bundle, error) {
	manifestRaw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return Bundle{}, fmt.Errorf("plugin: read manifest.json in %q: %w", dir, err)
	}
	var m Manifest
	if err := json.Unmarshal(manifestRaw, &m); err != nil {
		return Bundle{}, fmt.Errorf("plugin: invalid manifest.json: %w", err)
	}
	m.ID = strings.TrimSpace(m.ID)
	if err := validatePluginID(m.ID); err != nil {
		return Bundle{}, err
	}

	files := map[string][]byte{}
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		name := d.Name()
		if strings.HasPrefix(name, ".") && p != dir {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if name == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == "manifest.json" {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		if fi.Size() > maxBundleFileBytes {
			return fmt.Errorf("plugin: file %q exceeds %d bytes", rel, maxBundleFileBytes)
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		files[rel] = raw
		return nil
	})
	if err != nil {
		return Bundle{}, err
	}
	return Bundle{
		ID:           m.ID,
		ManifestJSON: manifestRaw,
		Files:        files,
	}, nil
}

func bundleFromZip(zipPath string) (Bundle, error) {
	f, err := os.Open(zipPath)
	if err != nil {
		return Bundle{}, fmt.Errorf("plugin: open archive: %w", err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxBundleArchiveBytes+1))
	if err != nil {
		return Bundle{}, fmt.Errorf("plugin: read archive: %w", err)
	}
	if len(data) > maxBundleArchiveBytes {
		return Bundle{}, fmt.Errorf("plugin: archive exceeds %d bytes", maxBundleArchiveBytes)
	}
	return BundleFromZipBytes(data)
}

// BundleFromZipBytes extracts a plugin Bundle from in-memory .zip / .mdp bytes,
// optionally scoped to subdir ("" selects the shallowest manifest.json).
func BundleFromZipBytes(data []byte) (Bundle, error) {
	return bundleFromZipBytesSubdir(data, "")
}

func bundleFromZipBytesSubdir(data []byte, subdir string) (Bundle, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return Bundle{}, fmt.Errorf("plugin: open archive: %w", err)
	}

	subdir = strings.Trim(filepath.ToSlash(strings.TrimSpace(subdir)), "/")
	rawEntries := map[string][]byte{}
	var manifestKeys []string
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		clean := path.Clean(strings.TrimPrefix(filepath.ToSlash(f.Name), "/"))
		if clean == "." || strings.HasPrefix(clean, "../") || strings.Contains(clean, "/.") || strings.HasPrefix(clean, ".") || strings.HasPrefix(clean, "__MACOSX/") {
			continue
		}
		if f.UncompressedSize64 > maxBundleFileBytes {
			return Bundle{}, fmt.Errorf("plugin: archive file %q exceeds %d bytes", clean, maxBundleFileBytes)
		}
		rc, err := f.Open()
		if err != nil {
			return Bundle{}, err
		}
		buf, rerr := io.ReadAll(io.LimitReader(rc, maxBundleFileBytes+1))
		rc.Close()
		if rerr != nil {
			return Bundle{}, rerr
		}
		if len(buf) > maxBundleFileBytes {
			return Bundle{}, fmt.Errorf("plugin: archive file %q exceeds %d bytes", clean, maxBundleFileBytes)
		}
		rawEntries[clean] = buf
		if path.Base(clean) == "manifest.json" {
			if subdir != "" {
				dir := path.Dir(clean)
				if dir != subdir && !strings.HasSuffix(dir, "/"+subdir) {
					continue
				}
			}
			manifestKeys = append(manifestKeys, clean)
		}
	}

	if len(manifestKeys) == 0 {
		return Bundle{}, errors.New("plugin: archive does not contain manifest.json")
	}
	chosenManifest := manifestKeys[0]
	for _, k := range manifestKeys {
		if len(k) < len(chosenManifest) {
			chosenManifest = k
		}
	}
	prefix := ""
	if dir := path.Dir(chosenManifest); dir != "." {
		prefix = dir + "/"
	}

	manifestRaw := rawEntries[chosenManifest]
	var m Manifest
	if err := json.Unmarshal(manifestRaw, &m); err != nil {
		return Bundle{}, fmt.Errorf("plugin: invalid manifest.json: %w", err)
	}
	m.ID = strings.TrimSpace(m.ID)
	if err := validatePluginID(m.ID); err != nil {
		return Bundle{}, err
	}

	files := map[string][]byte{}
	for k, fileBytes := range rawEntries {
		if k == chosenManifest {
			continue
		}
		rel := k
		if prefix != "" {
			var ok bool
			rel, ok = strings.CutPrefix(k, prefix)
			if !ok || rel == "" {
				continue
			}
		}
		files[rel] = fileBytes
	}
	return Bundle{
		ID:           m.ID,
		ManifestJSON: manifestRaw,
		Files:        files,
	}, nil
}
