//go:build ignore

package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"debug/pe"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const defaultRequiredPlatforms = "darwin-arm64,darwin-amd64,windows-amd64,windows-arm64,linux-amd64"

type mygoConfig struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Updates struct {
		PublicKey string `json:"publicKey"`
		GitHub    string `json:"github"`
		URL       string `json:"url"`
	} `json:"updates"`
}

type updateManifest struct {
	Version   string        `json:"version"`
	URL       string        `json:"url"`
	Size      int64         `json:"size"`
	Signature string        `json:"signature"`
	Deltas    []updateDelta `json:"deltas"`
}

type updateDelta struct {
	From      string `json:"from"`
	URL       string `json:"url"`
	Size      int64  `json:"size"`
	Signature string `json:"signature"`
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "verify-release: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("verify-release", flag.ContinueOnError)
	checkKey := fs.Bool("check-key", false, "validate Ed25519 updater keypair instead of verifying a release directory")
	keyStdin := fs.Bool("key-stdin", false, "read base64 Ed25519 private key from stdin (with -check-key)")
	keyFile := fs.String("key-file", "", "path to Ed25519 private key file (with -check-key)")
	pubFile := fs.String("pub-file", "", "path to Ed25519 public key file (with -check-key)")

	configPath := fs.String("config", "mygo.json", "path to mygo.json")
	releaseDir := fs.String("dir", "", "release directory to verify")
	versionFlag := fs.String("version", "", "expected release version (without leading v)")
	ghRepo := fs.String("gh-repo", "jiusheng6/MyDouyin", "expected GitHub repository owner/name")
	publicURL := fs.String("public-url", "", "optional explicit R2 public base URL")
	platformsCSV := fs.String("platforms", defaultRequiredPlatforms, "comma-separated required desktop platforms")
	prepare := fs.Bool("prepare-libmpv", false, "stage pinned Windows DLLs and notices in a clean build snapshot")

	if err := fs.Parse(args); err != nil {
		return err
	}
	if *checkKey {
		return verifyKeyPair(*keyStdin, *keyFile, *pubFile, *configPath)
	}
	if *prepare {
		return prepareMPV(filepath.Dir(*configPath), *platformsCSV)
	}
	return verifyDesktopRelease(*configPath, *releaseDir, *versionFlag, *ghRepo, *publicURL, *platformsCSV)
}

func decodePublicKey(raw string) (ed25519.PublicKey, error) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(raw))
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil, errors.New("invalid Ed25519 public key (expected base64-encoded 32 bytes)")
	}
	return ed25519.PublicKey(b), nil
}

func decodeAndVerifyPrivateKey(raw string) (ed25519.PrivateKey, ed25519.PublicKey, error) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(raw))
	if err != nil || len(b) != ed25519.PrivateKeySize {
		return nil, nil, errors.New("invalid Ed25519 private key (expected base64-encoded 64 bytes)")
	}
	regen := ed25519.NewKeyFromSeed(b[:ed25519.SeedSize])
	if !bytes.Equal(regen, b) {
		return nil, nil, errors.New("Ed25519 private key public half does not match 32-byte seed")
	}
	pub := regen.Public().(ed25519.PublicKey)
	return regen, pub, nil
}

func verifyKeyPair(keyStdin bool, keyFile, pubFile, configPath string) error {
	var rawPriv string
	switch {
	case keyStdin && keyFile != "":
		return errors.New("-key-stdin and -key-file are mutually exclusive")
	case keyStdin:
		b, err := io.ReadAll(io.LimitReader(os.Stdin, 4096))
		if err != nil {
			return fmt.Errorf("read private key from stdin: %w", err)
		}
		rawPriv = string(b)
	case keyFile != "":
		b, err := os.ReadFile(keyFile)
		if err != nil {
			return fmt.Errorf("read private key file %q: %w", keyFile, err)
		}
		rawPriv = string(b)
	default:
		return errors.New("-check-key requires -key-stdin or -key-file")
	}

	_, derivedPub, err := decodeAndVerifyPrivateKey(rawPriv)
	if err != nil {
		return err
	}

	if pubFile != "" {
		b, err := os.ReadFile(pubFile)
		if err != nil {
			return fmt.Errorf("read public key file %q: %w", pubFile, err)
		}
		filePub, err := decodePublicKey(string(b))
		if err != nil {
			return fmt.Errorf("invalid public key in %q: %w", pubFile, err)
		}
		if !bytes.Equal(derivedPub, filePub) {
			return fmt.Errorf("private key does not match public key in %q", pubFile)
		}
	}

	if configPath != "" {
		if rawCfg, err := os.ReadFile(configPath); err == nil {
			var cfg mygoConfig
			if err := json.Unmarshal(rawCfg, &cfg); err != nil {
				return fmt.Errorf("parse %q: %w", configPath, err)
			}
			if strings.TrimSpace(cfg.Updates.PublicKey) != "" {
				cfgPub, err := decodePublicKey(cfg.Updates.PublicKey)
				if err != nil {
					return fmt.Errorf("invalid updates.publicKey in %q: %w", configPath, err)
				}
				if !bytes.Equal(derivedPub, cfgPub) {
					return fmt.Errorf("private key does not match updates.publicKey in %q", configPath)
				}
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("read %q: %w", configPath, err)
		}
	}
	return nil
}

func slugOf(name string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
	}
	s := strings.Trim(b.String(), "-")
	if s == "" {
		return "mydouyin"
	}
	return s
}

func collectReleaseFiles(dir string) (map[string]string, error) {
	files := map[string]string{}
	rootClean := filepath.Clean(dir)
	err := filepath.WalkDir(rootClean, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(rootClean, p)
		if err != nil {
			return err
		}
		depth := 0
		if rel != "." {
			depth = strings.Count(rel, string(os.PathSeparator)) + 1
		}
		if d.IsDir() {
			if depth >= 2 {
				return filepath.SkipDir
			}
			return nil
		}
		if depth > 2 {
			return nil
		}
		base := d.Name()
		// MyGo writes a platform-specific file list next to each executable.
		// Only the copy inside the installer/archive is part of the release.
		if depth == 2 && base == ".mygo-files" {
			return nil
		}
		if base == "SOURCE_COMMIT" || base == ".DS_Store" || strings.HasSuffix(base, ".exe.sig") {
			return nil
		}
		if strings.HasSuffix(base, ".exe") && !hasVersionDigits(base) {
			parent := filepath.Base(filepath.Dir(p))
			if strings.HasPrefix(parent, "windows-") && parent != "windows-amd64" {
				return nil
			}
		}
		if prev, exists := files[base]; exists {
			b1, err := os.ReadFile(prev)
			if err != nil {
				return err
			}
			b2, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			if !bytes.Equal(b1, b2) {
				return fmt.Errorf("%s differs between %s and %s", base, prev, p)
			}
			return nil
		}
		files[base] = p
		return nil
	})
	return files, err
}

func hasVersionDigits(name string) bool {
	for i := 1; i+1 < len(name); i++ {
		if name[i] == '.' && name[i-1] >= '0' && name[i-1] <= '9' && name[i+1] >= '0' && name[i+1] <= '9' {
			return true
		}
	}
	return false
}

func hashAndSize(filePath string) (int64, []byte, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return 0, nil, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return 0, nil, err
	}
	return n, h.Sum(nil), nil
}

func verifyAssetURL(rawURL, wantName, ghRepo, version, publicURL string) error {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Scheme == "" || u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("invalid download URL %q", rawURL)
	}
	if path.Base(u.Path) != wantName {
		return fmt.Errorf("URL %q filename = %q, want %q", rawURL, path.Base(u.Path), wantName)
	}
	wantGH := fmt.Sprintf("https://github.com/%s/releases/download/v%s/%s", ghRepo, version, wantName)
	if rawURL == wantGH {
		return nil
	}
	if publicURL != "" {
		wantR2 := strings.TrimRight(publicURL, "/") + "/" + wantName
		if rawURL == wantR2 {
			return nil
		}
		return fmt.Errorf("URL %q does not match %q or explicit R2 URL %q", rawURL, wantGH, wantR2)
	}
	return fmt.Errorf("URL %q does not match target GitHub release URL %q", rawURL, wantGH)
}

func verifySignature(pub ed25519.PublicKey, filePath string, wantSize int64, sigB64 string) error {
	actualSize, digest, err := hashAndSize(filePath)
	if err != nil {
		return err
	}
	if wantSize <= 0 || actualSize != wantSize {
		return fmt.Errorf("%s size mismatch: manifest=%d actual=%d", filepath.Base(filePath), wantSize, actualSize)
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(sigB64))
	if err != nil || len(sig) != ed25519.SignatureSize {
		return fmt.Errorf("%s has invalid base64 Ed25519 signature", filepath.Base(filePath))
	}
	if !ed25519.Verify(pub, digest, sig) {
		return fmt.Errorf("%s Ed25519 signature verification failed against mygo.json updates.publicKey", filepath.Base(filePath))
	}
	return nil
}

// The NSIS launcher itself is an x86 PE for both targets. Check the installed
// program's machine type and compare its bytes and updater list to the archive
// whose Ed25519 signature has already been verified.
type mpvLock struct {
	Tag     string
	Notices string
	DLL     map[string]string
}

func loadMPVLock(root string) (mpvLock, error) {
	var lock mpvLock
	data, err := os.ReadFile(filepath.Join(root, "scripts", "libmpv", "runtime.json"))
	if err != nil {
		return lock, err
	}
	if err := json.Unmarshal(data, &lock); err != nil {
		return lock, err
	}
	if !strings.HasPrefix(lock.Tag, "libmpv-") || url.PathEscape(lock.Tag) != lock.Tag ||
		len(lock.Notices) != 64 || len(lock.DLL["amd64"]) != 64 || len(lock.DLL["arm64"]) != 64 {
		return lock, errors.New("invalid libmpv lock")
	}
	return lock, nil
}

// Build only from the pinned assets. A developer's optional player, PATH and
// the live installation are never a source of redistributable files.
func (m mpvLock) read(asset, want string) ([]byte, error) {
	var input io.ReadCloser
	if cache := os.Getenv("PUFFIN_LIBMPV_CACHE"); cache != "" {
		f, err := os.Open(filepath.Join(cache, asset))
		if err != nil {
			return nil, err
		}
		input = f
	} else {
		client := http.Client{Timeout: 4 * time.Minute}
		res, err := client.Get("https://github.com/jiusheng6/MyDouyin/releases/download/" + m.Tag + "/" + asset)
		if err != nil {
			return nil, err
		}
		if res.StatusCode != http.StatusOK {
			res.Body.Close()
			return nil, fmt.Errorf("download %s: %s", asset, res.Status)
		}
		input = res.Body
	}
	defer input.Close()
	data, err := io.ReadAll(io.LimitReader(input, 128<<20))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 || fmt.Sprintf("%x", sha256.Sum256(data)) != want {
		return nil, fmt.Errorf("libmpv SHA-256 mismatch for %s", asset)
	}
	return data, nil
}

var winMachines = map[string]uint16{"amd64": pe.IMAGE_FILE_MACHINE_AMD64, "arm64": pe.IMAGE_FILE_MACHINE_ARM64}

func checkDLL(data []byte, machine uint16) error {
	bin, err := pe.NewFile(bytes.NewReader(data))
	if err != nil || bin.Machine != machine || bin.Characteristics&pe.IMAGE_FILE_DLL == 0 {
		return fmt.Errorf("libmpv is not a DLL for machine %#x", machine)
	}
	return nil
}

func prepareMPV(root, platforms string) error {
	lock, err := loadMPVLock(root)
	if err != nil {
		return err
	}
	notices, err := lock.read("libmpv-LICENSES.txt", lock.Notices)
	if err != nil {
		return err
	}
	for _, p := range strings.Split(platforms, ",") {
		arch, ok := strings.CutPrefix(strings.TrimSpace(p), "windows/")
		if !ok {
			continue
		}
		if winMachines[arch] == 0 {
			return fmt.Errorf("unknown Windows architecture %q", arch)
		}
		dll, err := lock.read("libmpv-2-"+arch+".dll", lock.DLL[arch])
		if err != nil {
			return err
		}
		if err := checkDLL(dll, winMachines[arch]); err != nil {
			return err
		}
		dir := filepath.Join(root, "resources", "windows-"+arch, "libmpv")
		if err := os.MkdirAll(filepath.Dir(dir), 0755); err != nil {
			return err
		}
		if err := os.Mkdir(dir, 0755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, "LICENSES.txt"), notices, 0644); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, "libmpv-2.dll"), dll, 0644); err != nil {
			return err
		}
		fmt.Printf("Staged %s for %s\n", lock.Tag, p)
	}
	return nil
}

func verifyInstallerPayload(tool, setup, archive, exe string, machine uint16, dllHash, noticesHash string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer z.Close()
	tr := tar.NewReader(z)
	found := map[string]bool{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		name := strings.TrimPrefix(h.Name, "./")
		if name != exe && name != ".mygo-files" && name != "libmpv/libmpv-2.dll" && name != "libmpv/LICENSES.txt" {
			if strings.HasPrefix(strings.ToLower(name), "libmpv/") && !h.FileInfo().IsDir() {
				return fmt.Errorf("unexpected libmpv file %s", name)
			}
			continue
		}
		if found[name] || !h.FileInfo().Mode().IsRegular() || h.Size <= 0 || h.Size > 256<<20 {
			return fmt.Errorf("invalid archive entry %s", name)
		}
		found[name] = true
		data, err := io.ReadAll(tr)
		if err != nil {
			return err
		}
		switch name {
		case exe:
			bin, err := pe.NewFile(bytes.NewReader(data))
			if err != nil || bin.Machine != machine {
				return fmt.Errorf("%s is not a Windows executable for machine %#x", exe, machine)
			}
		case ".mygo-files":
			entries := strings.Split(strings.TrimSpace(string(data)), "\n")
			if !slices.Contains(entries, exe) || !slices.Contains(entries, "libmpv") {
				return fmt.Errorf(".mygo-files must list %s and libmpv", exe)
			}
		case "libmpv/libmpv-2.dll":
			if err := checkDLL(data, machine); err != nil {
				return err
			}
			if fmt.Sprintf("%x", sha256.Sum256(data)) != dllHash {
				return errors.New("unapproved libmpv DLL")
			}
		case "libmpv/LICENSES.txt":
			if fmt.Sprintf("%x", sha256.Sum256(data)) != noticesHash {
				return errors.New("unexpected libmpv notices")
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		cmd := exec.CommandContext(ctx, tool, "x", "-so", "-tNSIS", setup, filepath.FromSlash(name))
		got := sha256.New()
		cmd.Stdout = got
		err = cmd.Run()
		cancel()
		if err != nil {
			return fmt.Errorf("extract %s with 7-Zip: %w", name, err)
		}
		want := sha256.Sum256(data)
		if !bytes.Equal(got.Sum(nil), want[:]) {
			return fmt.Errorf("%s differs from signed archive", name)
		}
	}
	for _, entry := range []string{exe, ".mygo-files", "libmpv/libmpv-2.dll", "libmpv/LICENSES.txt"} {
		if !found[entry] {
			return fmt.Errorf("signed archive missing %s", entry)
		}
	}
	return nil
}

func verifyWindowsInstallers(files map[string]string, platforms []string, name, version, root string) error {
	var arches []string
	for _, plat := range platforms {
		if arch, ok := strings.CutPrefix(plat, "windows-"); ok && winMachines[arch] != 0 {
			arches = append(arches, arch)
		}
	}
	if len(arches) == 0 {
		return nil
	}
	lock, err := loadMPVLock(root)
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(files["SHA256SUMS"])
	if err != nil {
		return fmt.Errorf("Windows installers require SHA256SUMS: %w", err)
	}
	sums := map[string]string{}
	for _, line := range strings.Split(string(raw), "\n") {
		if sum, base, ok := strings.Cut(strings.TrimSpace(line), "  "); ok {
			if _, dup := sums[base]; dup {
				return fmt.Errorf("duplicate SHA256SUMS entry for %s", base)
			}
			sums[base] = sum
		}
	}
	check := func(base string) error {
		if files[base] == "" {
			return fmt.Errorf("missing required Windows asset %s", base)
		}
		size, digest, err := hashAndSize(files[base])
		if err != nil || size == 0 || sums[base] != fmt.Sprintf("%x", digest) {
			return fmt.Errorf("missing or invalid SHA256SUMS entry for %s", base)
		}
		return nil
	}
	if err := check("install.ps1"); err != nil {
		return err
	}
	tool, err := exec.LookPath("7zz")
	if err != nil {
		if tool, err = exec.LookPath("7z"); err != nil {
			return errors.New("install 7-Zip (7zz or 7z) to verify Windows installers")
		}
	}
	for _, arch := range arches {
		setup := fmt.Sprintf("%s-setup-%s-%s.exe", slugOf(name), version, arch)
		if err := check(setup); err != nil {
			return err
		}
		archive := fmt.Sprintf("%s-%s-windows-%s.tar.gz", slugOf(name), version, arch)
		if err := verifyInstallerPayload(tool, files[setup], files[archive], name+".exe", winMachines[arch], lock.DLL[arch], lock.Notices); err != nil {
			return fmt.Errorf("%s: %w", setup, err)
		}
		fmt.Printf("Verified %s against SHA256SUMS and %s\n", setup, archive)
	}
	return nil
}

func verifyDesktopRelease(configPath, releaseDir, versionFlag, ghRepo, publicURL, platformsCSV string) error {
	if releaseDir == "" {
		return errors.New("-dir is required")
	}
	cfgBytes, err := os.ReadFile(configPath)
	if err != nil {
		return fmt.Errorf("read %s: %w", configPath, err)
	}
	var cfg mygoConfig
	if err := json.Unmarshal(cfgBytes, &cfg); err != nil {
		return fmt.Errorf("parse %s: %w", configPath, err)
	}
	cfgVersion := strings.TrimPrefix(strings.TrimSpace(cfg.Version), "v")
	if cfgVersion == "" {
		return fmt.Errorf("%s missing version", configPath)
	}
	targetVersion := strings.TrimPrefix(strings.TrimSpace(versionFlag), "v")
	if targetVersion == "" {
		targetVersion = cfgVersion
	}
	if targetVersion != cfgVersion {
		return fmt.Errorf("target version %q does not match %s version %q", targetVersion, configPath, cfgVersion)
	}
	if strings.TrimSpace(cfg.Updates.PublicKey) == "" {
		return fmt.Errorf("%s missing updates.publicKey", configPath)
	}
	pub, err := decodePublicKey(cfg.Updates.PublicKey)
	if err != nil {
		return fmt.Errorf("%s updates.publicKey: %w", configPath, err)
	}
	ghRepo = strings.TrimSpace(ghRepo)
	if ghRepo == "" || strings.Count(ghRepo, "/") != 1 {
		return fmt.Errorf("invalid target GitHub repository %q", ghRepo)
	}
	publicURL = strings.TrimSpace(publicURL)
	slug := slugOf(cfg.Name)

	files, err := collectReleaseFiles(releaseDir)
	if err != nil {
		return fmt.Errorf("scan release dir %s: %w", releaseDir, err)
	}

	requiredPlatforms := []string{}
	seenPlat := map[string]bool{}
	for _, p := range strings.Split(platformsCSV, ",") {
		p = strings.TrimSpace(p)
		if p == "" || seenPlat[p] {
			continue
		}
		seenPlat[p] = true
		requiredPlatforms = append(requiredPlatforms, p)
	}
	if len(requiredPlatforms) == 0 {
		return errors.New("required platforms list is empty")
	}

	// Include all required platforms plus any extra update-<plat>.json present.
	allPlatforms := slices.Clone(requiredPlatforms)
	for base := range files {
		if strings.HasPrefix(base, "update-") && strings.HasSuffix(base, ".json") {
			plat := strings.TrimSuffix(strings.TrimPrefix(base, "update-"), ".json")
			if plat != "" && !seenPlat[plat] {
				seenPlat[plat] = true
				allPlatforms = append(allPlatforms, plat)
			}
		}
	}
	slices.Sort(allPlatforms)

	verifiedDeltas := map[string]bool{}
	verifiedArchives := 0
	for _, plat := range allPlatforms {
		manifestName := "update-" + plat + ".json"
		manifestPath, ok := files[manifestName]
		if !ok {
			return fmt.Errorf("missing required platform manifest %s in %s", manifestName, releaseDir)
		}
		raw, err := os.ReadFile(manifestPath)
		if err != nil {
			return fmt.Errorf("read %s: %w", manifestName, err)
		}
		var m updateManifest
		if err := json.Unmarshal(raw, &m); err != nil {
			return fmt.Errorf("parse %s: %w", manifestName, err)
		}
		mVer := strings.TrimPrefix(strings.TrimSpace(m.Version), "v")
		if mVer != targetVersion {
			return fmt.Errorf("%s version = %q, want %q (tag v%s)", manifestName, m.Version, targetVersion, targetVersion)
		}
		archiveName := fmt.Sprintf("%s-%s-%s.tar.gz", slug, targetVersion, plat)
		if err := verifyAssetURL(m.URL, archiveName, ghRepo, targetVersion, publicURL); err != nil {
			return fmt.Errorf("%s: %w", manifestName, err)
		}
		archivePath, ok := files[archiveName]
		if !ok {
			return fmt.Errorf("%s references missing archive %s", manifestName, archiveName)
		}
		if err := verifySignature(pub, archivePath, m.Size, m.Signature); err != nil {
			return fmt.Errorf("%s: %w", manifestName, err)
		}
		verifiedArchives++

		for i, d := range m.Deltas {
			if strings.TrimSpace(d.From) == "" {
				return fmt.Errorf("%s delta[%d] missing 'from' version", manifestName, i)
			}
			deltaName := fmt.Sprintf("%s-%s-to-%s-%s.delta", slug, strings.TrimSpace(d.From), targetVersion, plat)
			if err := verifyAssetURL(d.URL, deltaName, ghRepo, targetVersion, publicURL); err != nil {
				return fmt.Errorf("%s delta[%d]: %w", manifestName, i, err)
			}
			deltaPath, ok := files[deltaName]
			if !ok {
				return fmt.Errorf("%s delta[%d] references missing file %s", manifestName, i, deltaName)
			}
			if err := verifySignature(pub, deltaPath, d.Size, d.Signature); err != nil {
				return fmt.Errorf("%s delta[%d]: %w", manifestName, i, err)
			}
			verifiedDeltas[deltaName] = true
		}
	}

	for base := range files {
		if strings.HasSuffix(base, ".delta") && !verifiedDeltas[base] {
			return fmt.Errorf("unreferenced delta artifact %s is not listed in any verified manifest", base)
		}
	}

	if err := verifyWindowsInstallers(files, allPlatforms, cfg.Name, targetVersion, filepath.Dir(configPath)); err != nil {
		return err
	}
	fmt.Printf("Verified desktop release v%s: %d platform manifests/archives and %d deltas passed Ed25519 verification\n",
		targetVersion, verifiedArchives, len(verifiedDeltas))
	return nil
}
