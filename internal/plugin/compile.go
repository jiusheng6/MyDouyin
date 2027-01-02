package plugin

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/MoeForge/moejs"
)

type resolvedHook struct {
	hook moejs.Hook
	ok   bool
}

type pluginHooks struct {
	channels           resolvedHook
	homeFeed           resolvedHook
	browseCatalog      resolvedHook
	suggest            resolvedHook
	shortDramaFeed     resolvedHook
	watchCalendar      resolvedHook
	detail             resolvedHook
	episodes           resolvedHook
	allEpisodes        resolvedHook
	resolveEpisode     resolvedHook
	resolveLine        resolvedHook
	resolvePlayable    resolvedHook
	transcript         resolvedHook
	danmaku            resolvedHook
	aiSearch           resolvedHook
	authStatus         resolvedHook
	importCookie       resolvedHook
	logout             resolvedHook
	qrStart            resolvedHook
	qrPoll             resolvedHook
	readChapter        resolvedHook
	chapterNotes       resolvedHook
	addChapterNote     resolvedHook
	removeChapterNote  resolvedHook
	saveProgress       resolvedHook
	comicChapter       resolvedHook
	saveComicProgress  resolvedHook
	comments           resolvedHook
	postComment        resolvedHook
	interact           resolvedHook
	collectionBoards   resolvedHook
	collectToBoard     resolvedHook
	imageHeaders       resolvedHook
	emojis             resolvedHook
	userProfile        resolvedHook
	translate          resolvedHook
	settingsSchema     resolvedHook
	callAction         resolvedHook
	reportPlayProgress resolvedHook
	watchHistory       resolvedHook
}

type compiledPlugin struct {
	fsys     fs.FS
	entry    *moejs.Module
	importer *moejs.Importer
	hooks    pluginHooks
	exported []string // names of the hooks the script exports, for Verify

	mu      sync.Mutex
	modules map[string]*moejs.Module
}

var defaultEntryCandidates = []string{
	"plugin.ts",
	"plugin.js",
	"index.ts",
	"index.js",
}

func compilePluginFS(m Manifest, fsys fs.FS) (*compiledPlugin, error) {
	if fsys == nil {
		return nil, errors.New("plugin: nil plugin filesystem")
	}
	if err := m.CheckHost(); err != nil {
		return nil, err
	}
	cp := &compiledPlugin{
		fsys:    fsys,
		modules: map[string]*moejs.Module{},
	}

	entryPath, err := cp.findEntryPath(m.Entry)
	if err != nil {
		return nil, err
	}
	rawEntry, err := cp.compileFile(entryPath)
	if err != nil {
		return nil, err
	}
	linked, err := moejs.Link(rawEntry, cp.resolveModule)
	if err != nil {
		return nil, err
	}
	cp.entry = linked
	cp.importer = &moejs.Importer{
		Resolve: cp.resolveModule,
	}
	cp.hooks, cp.exported = resolveAllHooks(linked)
	return cp, nil
}

func resolveOneHook(mod *moejs.Module, name string) resolvedHook {
	if h, err := mod.Hook(name); err == nil {
		return resolvedHook{hook: h, ok: true}
	}
	if h, err := mod.Hook("default", name); err == nil {
		return resolvedHook{hook: h, ok: true}
	}
	return resolvedHook{}
}

// hookCaps names the capabilities each hook serves. A hook left out, such as
// episodes or emojis, needs no capability.
var hookCaps = map[string][]string{
	"homeFeed":            {CapHome},
	"browseCatalog":       {CapCatalog, CapSearch},
	"suggest":             {CapSuggest},
	"shortDramaFeed":      {CapShortDrama},
	"watchCalendar":       {CapCalendar},
	"detail":              {CapDetail},
	"transcript":          {CapTranscript},
	"danmaku":             {CapDanmaku},
	"aiSearch":            {CapAISearch},
	"importCookie":        {CapCookieAuth},
	"qrStart":             {CapQRLogin},
	"qrPoll":              {CapQRLogin},
	"readChapter":         {CapReader},
	"saveChapterProgress": {CapReader},
	"chapterNotes":        {CapChapterNotes},
	"addChapterNote":      {CapChapterNotes},
	"removeChapterNote":   {CapChapterNotes},
	"comicChapter":        {CapComic},
	"saveComicProgress":   {CapComic},
	"comments":            {CapComments},
	"postComment":         {CapCommentPost},
	"interact":            {CapInteract},
	"settingsSchema":      {CapSettings},
	"callAction":          {CapSettings},
	"reportPlayProgress":  {CapPlayProgress},
	"watchHistory":        {CapPlayProgress},
}

// capHooks lists what a declared capability calls. Without a required hook its
// entry in the apps can only fail; the others leave it empty.
var capHooks = []struct {
	capability string
	required   bool
	hooks      []string
}{
	{CapReader, true, []string{"readChapter"}},
	{CapQRLogin, true, []string{"qrStart", "qrPoll"}},
	{CapComments, true, []string{"comments"}},
	{CapCommentPost, true, []string{"postComment"}},
	{CapInteract, true, []string{"interact"}},
	{CapChapterNotes, true, []string{"chapterNotes"}},
	{CapSettings, true, []string{"settingsSchema", "callAction"}},
	{CapComic, true, []string{"comicChapter"}},
	{CapTranscript, true, []string{"transcript"}},
	{CapHome, false, []string{"homeFeed"}},
	{CapCatalog, false, []string{"browseCatalog"}},
	{CapSearch, false, []string{"browseCatalog"}},
	{CapDetail, false, []string{"detail"}},
	{CapShortDrama, false, []string{"shortDramaFeed"}},
	{CapCalendar, false, []string{"watchCalendar"}},
	{CapSuggest, false, []string{"suggest"}},
	{CapDanmaku, false, []string{"danmaku"}},
	{CapAISearch, false, []string{"aiSearch"}},
	{CapPlayProgress, false, []string{"reportPlayProgress"}},
	{CapChapterNotes, false, []string{"addChapterNote", "removeChapterNote"}},
	{CapCookieAuth, false, nil}, // the host keeps the cookies itself
	{CapWebLogin, false, nil},
	{CapAudio, false, nil},
	{CapComicSources, false, nil},
}

// checkHooks compares the declared capabilities with the exported hooks, both
// ways: a missing required hook is the error, the rest are warnings.
func (cp *compiledPlugin) checkHooks(m Manifest) (warnings []string, err error) {
	// As pluginApp.hasCap in internal/app reads a manifest without capabilities.
	if len(m.Capabilities) == 0 {
		m.Capabilities = []string{CapHome, CapCatalog, CapDetail, CapSearch}
	}
	known := map[string]bool{}
	var missing []string
	for _, c := range capHooks {
		known[c.capability] = true
		if !m.HasCapability(c.capability) {
			continue
		}
		for _, h := range c.hooks {
			switch {
			case slices.Contains(cp.exported, h):
			case c.required:
				missing = append(missing, fmt.Sprintf("capabilities 声明了 %s，但脚本没有导出 %s()", c.capability, h))
			default:
				warnings = append(warnings, fmt.Sprintf("capabilities 声明了 %s，但脚本没有导出 %s()，对应入口会是空的", c.capability, h))
			}
		}
	}
	for _, c := range m.Capabilities {
		if !known[strings.ToLower(strings.TrimSpace(c))] {
			warnings = append(warnings, fmt.Sprintf("capabilities 里的 %q 不是主程序认识的能力，请检查拼写", c))
		}
	}
	shortFeed := slices.ContainsFunc(m.Channels, func(ch ChannelSpec) bool { return ch.Kind == ChannelViewShortFeed || ch.ID == "short" })
	for _, h := range cp.exported {
		if h == "shortDramaFeed" && shortFeed {
			continue // reached through the channel
		}
		if caps := hookCaps[h]; len(caps) > 0 && !slices.ContainsFunc(caps, m.HasCapability) {
			warnings = append(warnings, fmt.Sprintf("脚本导出了 %s()，但 capabilities 没有声明 %s：手机和电视按 capabilities 决定显示哪些入口，这个功能不会出现", h, strings.Join(caps, " 或 ")))
		}
	}
	if len(missing) > 0 {
		err = errors.New(strings.Join(missing, "；"))
	}
	return warnings, err
}

// resolveAllHooks finds the hooks mod exports, and their names.
func resolveAllHooks(mod *moejs.Module) (pluginHooks, []string) {
	var exported []string
	hook := func(name string) resolvedHook {
		h := resolveOneHook(mod, name)
		if h.ok {
			exported = append(exported, name)
		}
		return h
	}
	hooks := pluginHooks{
		channels:           hook("channels"),
		homeFeed:           hook("homeFeed"),
		browseCatalog:      hook("browseCatalog"),
		suggest:            hook("suggest"),
		shortDramaFeed:     hook("shortDramaFeed"),
		watchCalendar:      hook("watchCalendar"),
		detail:             hook("detail"),
		episodes:           hook("episodes"),
		allEpisodes:        hook("allEpisodes"),
		resolveEpisode:     hook("resolveEpisode"),
		resolveLine:        hook("resolveLine"),
		resolvePlayable:    hook("resolvePlayable"),
		transcript:         hook("transcript"),
		danmaku:            hook("danmaku"),
		aiSearch:           hook("aiSearch"),
		authStatus:         hook("authStatus"),
		importCookie:       hook("importCookie"),
		logout:             hook("logout"),
		qrStart:            hook("qrStart"),
		qrPoll:             hook("qrPoll"),
		readChapter:        hook("readChapter"),
		saveProgress:       hook("saveChapterProgress"),
		chapterNotes:       hook("chapterNotes"),
		addChapterNote:     hook("addChapterNote"),
		removeChapterNote:  hook("removeChapterNote"),
		comicChapter:       hook("comicChapter"),
		saveComicProgress:  hook("saveComicProgress"),
		comments:           hook("comments"),
		postComment:        hook("postComment"),
		interact:           hook("interact"),
		collectionBoards:   hook("collectionBoards"),
		collectToBoard:     hook("collectToBoard"),
		imageHeaders:       hook("imageHeaders"),
		emojis:             hook("emojis"),
		userProfile:        hook("userProfile"),
		translate:          hook("translate"),
		settingsSchema:     hook("settingsSchema"),
		callAction:         hook("callAction"),
		reportPlayProgress: hook("reportPlayProgress"),
		watchHistory:       hook("watchHistory"),
	}
	return hooks, exported
}

func (cp *compiledPlugin) findEntryPath(manifestEntry string) (string, error) {
	if raw := strings.TrimSpace(manifestEntry); raw != "" {
		clean, err := cleanPluginRelPath(raw)
		if err != nil {
			return "", err
		}
		if _, err := fs.Stat(cp.fsys, clean); err != nil {
			return "", fmt.Errorf("plugin: entry %q not found: %w", raw, err)
		}
		return clean, nil
	}
	for _, cand := range defaultEntryCandidates {
		if _, err := fs.Stat(cp.fsys, cand); err == nil {
			return cand, nil
		}
	}
	return "", errors.New("plugin: no entry script found (expected plugin.ts or plugin.js)")
}

func cleanPluginRelPath(p string) (string, error) {
	s := strings.ReplaceAll(strings.TrimSpace(p), "\\", "/")
	s = strings.TrimPrefix(s, "./")
	clean := path.Clean(s)
	if clean == "." || clean == "" || clean == ".." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") {
		return "", fmt.Errorf("plugin: illegal module path %q", p)
	}
	return clean, nil
}

func (cp *compiledPlugin) resolveModule(referrer moejs.Referrer, specifier string) (*moejs.Module, error) {
	spec := strings.TrimSpace(specifier)
	if name, ok := strings.CutPrefix(spec, kitPrefix); ok {
		return kitModule(name)
	}
	if !strings.HasPrefix(spec, "./") && !strings.HasPrefix(spec, "../") {
		return nil, fmt.Errorf("plugin: unsupported non-relative module import %q", specifier)
	}
	baseDir := "."
	if referrer != nil && referrer.Name() != "" {
		baseDir = path.Dir(referrer.Name())
	}
	joined := path.Clean(path.Join(baseDir, spec))
	if joined == "." || joined == ".." || strings.HasPrefix(joined, "../") || strings.HasPrefix(joined, "/") {
		return nil, fmt.Errorf("plugin: import %q escapes plugin directory", specifier)
	}

	resolved, err := cp.resolveFileCandidate(joined)
	if err != nil {
		return nil, err
	}
	return cp.compileFile(resolved)
}

func (cp *compiledPlugin) resolveFileCandidate(clean string) (string, error) {
	candidates := []string{clean}
	switch {
	case strings.HasSuffix(clean, ".js"):
		candidates = append(candidates, strings.TrimSuffix(clean, ".js")+".ts")
	case !strings.HasSuffix(clean, ".ts") && !strings.HasSuffix(clean, ".mts") && !strings.HasSuffix(clean, ".mjs"):
		candidates = append(candidates, clean+".ts", clean+".js", path.Join(clean, "index.ts"), path.Join(clean, "index.js"))
	}
	for _, c := range candidates {
		info, err := fs.Stat(cp.fsys, c)
		if err == nil && !info.IsDir() {
			return c, nil
		}
	}
	return "", fmt.Errorf("plugin: module %q not found", clean)
}

func (cp *compiledPlugin) compileFile(relPath string) (*moejs.Module, error) {
	cp.mu.Lock()
	if existing, ok := cp.modules[relPath]; ok {
		cp.mu.Unlock()
		return existing, nil
	}
	cp.mu.Unlock()

	srcBytes, err := fs.ReadFile(cp.fsys, relPath)
	if err != nil {
		return nil, err
	}
	var mod *moejs.Module
	lower := strings.ToLower(relPath)
	if strings.HasSuffix(lower, ".ts") || strings.HasSuffix(lower, ".mts") {
		mod, err = moejs.CompileTS(relPath, string(srcBytes))
	} else {
		mod, err = moejs.Compile(relPath, string(srcBytes))
	}
	if err != nil {
		return nil, err
	}

	cp.mu.Lock()
	if existing, ok := cp.modules[relPath]; ok {
		cp.mu.Unlock()
		return existing, nil
	}
	cp.modules[relPath] = mod
	cp.mu.Unlock()
	return mod, nil
}

// bundleMemFS adapts Bundle.Files into an in-memory fs.FS so Registry.Install
// compiles and links all plugin scripts before touching disk.
type bundleMemFS struct {
	files map[string][]byte
}

func newBundleMemFS(b Bundle) (*bundleMemFS, error) {
	m := make(map[string][]byte, len(b.Files)+1)
	if len(b.ManifestJSON) > 0 {
		m["manifest.json"] = b.ManifestJSON
	}
	for name, content := range b.Files {
		clean, err := cleanPluginRelPath(name)
		if err != nil {
			return nil, err
		}
		m[clean] = content
	}
	return &bundleMemFS{files: m}, nil
}

func (b *bundleMemFS) Open(name string) (fs.File, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
	}
	if data, ok := b.files[name]; ok {
		return &memFile{name: path.Base(name), Reader: bytes.NewReader(data), size: int64(len(data))}, nil
	}
	prefix := name + "/"
	if name == "." {
		prefix = ""
	}
	for k := range b.files {
		if prefix == "" || strings.HasPrefix(k, prefix) {
			return &memDir{name: path.Base(name)}, nil
		}
	}
	return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
}

type memFile struct {
	name string
	*bytes.Reader
	size int64
}

func (f *memFile) Stat() (fs.FileInfo, error) { return memFileInfo{name: f.name, size: f.size}, nil }
func (f *memFile) Close() error               { return nil }

type memDir struct {
	name string
}

func (d *memDir) Stat() (fs.FileInfo, error) { return memFileInfo{name: d.name, dir: true}, nil }
func (d *memDir) Read([]byte) (int, error)   { return 0, io.EOF }
func (d *memDir) Close() error               { return nil }

type memFileInfo struct {
	name string
	size int64
	dir  bool
}

func (fi memFileInfo) Name() string { return fi.name }
func (fi memFileInfo) Size() int64  { return fi.size }
func (fi memFileInfo) Mode() fs.FileMode {
	if fi.dir {
		return fs.ModeDir | 0o555
	}
	return 0o444
}
func (fi memFileInfo) ModTime() time.Time { return time.Time{} }
func (fi memFileInfo) IsDir() bool        { return fi.dir }
func (fi memFileInfo) Sys() any           { return nil }
