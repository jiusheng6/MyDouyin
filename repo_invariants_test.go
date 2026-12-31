package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestPuffinReleaseLinks(t *testing.T) {
	// These surfaces cannot share Go constants. Keep them on the same repository
	// as the signed feed and keep mobile assets separate from desktop latest.
	for _, file := range []string{
		"README.md", "README.en.md", "docs/index.html", "internal/core/diagnostics.html",
		"ios/MyDouyin/Features/Settings/SettingsViewController.swift",
		"tv/android/app/src/main/java/dev/margbug/mydouyin/tv/ui/DiagnosticsDialog.kt",
		"scripts/ops/close-fixed.sh",
	} {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		s := string(raw)
		if !strings.Contains(s, "jiusheng6/MyDouyin") {
			t.Errorf("%s: missing Puffin repository", file)
		}
		for _, retired := range []string{"margbug01/MyDouyin", "dl.imclawd.tech", "mydouyin.pages.dev"} {
			if strings.Contains(s, retired) {
				t.Errorf("%s: links to %s", file, retired)
			}
		}
	}
}

type mygoConfig struct {
	Out              string   `json:"out"`
	ResourcesExclude []string `json:"resourcesExclude"`
	MacOS            struct {
		MinimumSystemVersion string `json:"minimumSystemVersion"`
	} `json:"macos"`
	Updates struct {
		PublicKey string `json:"publicKey"`
		GitHub    string `json:"github"`
		URL       string `json:"url"`
		Deltas    int    `json:"deltas"`
		S3        struct {
			Bucket   string `json:"bucket"`
			Prefix   string `json:"prefix"`
			Endpoint string `json:"endpoint"`
		} `json:"s3"`
	} `json:"updates"`
}

// TestReleaseConfigInvariants enforces Puffin's GitHub Releases update config,
// public key hygiene, pre-flight verification, script key isolation, and
// release retention defaults in code instead of prose.
func TestReleaseConfigInvariants(t *testing.T) {
	raw, err := os.ReadFile("mygo.json")
	if err != nil {
		t.Fatalf("read mygo.json: %v", err)
	}
	var cfg mygoConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatalf("parse mygo.json: %v", err)
	}
	if cfg.Out != "build.noindex" {
		t.Errorf("mygo.json out = %q, want %q", cfg.Out, "build.noindex")
	}
	// Go 1.27 links darwin binaries with minos 13.0; mygo's Info.plist default
	// is 12.0, which let macOS 12 install an app that cannot launch (#248).
	if cfg.MacOS.MinimumSystemVersion != "13.0" {
		t.Errorf("mygo.json macos.minimumSystemVersion = %q, want %q to match the binary's minos", cfg.MacOS.MinimumSystemVersion, "13.0")
	}
	if cfg.Updates.Deltas != 1 {
		t.Errorf("mygo.json updates.deltas = %d, want 1 (avoid fetching many historical full archives)", cfg.Updates.Deltas)
	}
	if cfg.Updates.GitHub != "jiusheng6/MyDouyin" {
		t.Errorf("mygo.json updates.github = %q, want %q", cfg.Updates.GitHub, "jiusheng6/MyDouyin")
	}
	if cfg.Updates.URL != "" || cfg.Updates.S3.Bucket != "" || cfg.Updates.S3.Prefix != "" || cfg.Updates.S3.Endpoint != "" {
		t.Errorf("mygo.json must not configure upstream R2 url/s3: %+v", cfg.Updates)
	}
	const upstreamPubKey = "B7L0fiMl3NgA3GUVbRP8BQpLcQ2dQRgQYgwPjEd2164="
	pubRaw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(cfg.Updates.PublicKey))
	if err != nil || len(pubRaw) != ed25519.PublicKeySize {
		t.Errorf("mygo.json updates.publicKey is not a valid 32-byte Ed25519 key: %q", cfg.Updates.PublicKey)
	}
	if strings.TrimSpace(cfg.Updates.PublicKey) == upstreamPubKey {
		t.Errorf("mygo.json updates.publicKey must use Puffin's own key, not upstream's")
	}

	for _, relScript := range []string{
		filepath.Join("scripts", "publish-release.sh"),
		filepath.Join("scripts", "release-mobile.sh"),
		filepath.Join("scripts", "publish-companion-linux.sh"),
	} {
		b, err := os.ReadFile(relScript)
		if err != nil {
			t.Fatalf("read %s: %v", relScript, err)
		}
		text := string(b)
		if !strings.Contains(text, "${GH_REPO:-jiusheng6/MyDouyin}") {
			t.Errorf("%s must default GH_REPO to jiusheng6/MyDouyin", relScript)
		}
		if strings.Contains(text, "almago-releases") || strings.Contains(text, "https://dl.imclawd.tech") {
			t.Errorf("%s must not hardcode upstream R2 bucket or dl.imclawd.tech defaults", relScript)
		}
		if strings.Contains(text, "margbug01/MyDouyin") {
			t.Errorf("%s must not default to upstream margbug01/MyDouyin", relScript)
		}
	}

	pubRawBytes, err := os.ReadFile(filepath.Join("scripts", "publish-release.sh"))
	if err != nil {
		t.Fatalf("read scripts/publish-release.sh: %v", err)
	}
	if !strings.Contains(string(pubRawBytes), "verify-release.go") {
		t.Errorf("scripts/publish-release.sh must run verify-release.go pre-flight checks before publishing")
	}

	buildSh, err := os.ReadFile(filepath.Join("scripts", "build-release.sh"))
	if err != nil {
		t.Fatalf("read scripts/build-release.sh: %v", err)
	}
	if !strings.Contains(string(buildSh), "keep_releases=${KEEP_RELEASES:-1}") {
		t.Errorf("scripts/build-release.sh must default KEEP_RELEASES to 1")
	}
	if strings.Contains(string(buildSh), "export MYGO_UPDATER_PRIVATE_KEY") {
		t.Errorf("scripts/build-release.sh must never globally export MYGO_UPDATER_PRIVATE_KEY")
	}

	buildPS1, err := os.ReadFile(filepath.Join("scripts", "build-windows.ps1"))
	if err != nil {
		t.Fatalf("read scripts/build-windows.ps1: %v", err)
	}
	if !strings.Contains(string(buildPS1), "$KeepReleases = 1") {
		t.Errorf("scripts/build-windows.ps1 must default $KeepReleases to 1")
	}

	hgPubSh, err := os.ReadFile(filepath.Join("scripts", "publish-hg-config.sh"))
	if err != nil {
		t.Fatalf("read scripts/publish-hg-config.sh: %v", err)
	}
	for _, forbidden := range []string{"MYGO_UPDATER_PRIVATE_KEY", "MYGO_UPDATER_KEY_FILE", "mygo-update.key"} {
		if strings.Contains(string(hgPubSh), forbidden) {
			t.Errorf("scripts/publish-hg-config.sh must be decoupled from desktop updater key (%q)", forbidden)
		}
	}
}

// TestNoBundledFFmpegBinaries ensures Windows playback stays on native Media
// Foundation with no FFmpeg executables or DLLs checked into the repo.
func TestNoBundledFFmpegBinaries(t *testing.T) {
	forbidden := regexp.MustCompile(`^(ffmpeg|ffprobe)(\.exe)?$|^(avcodec|avformat|avutil|avfilter|swresample|swscale).*\.dll$`)
	skipDirs := map[string]bool{
		".git":          true,
		"build.noindex": true,
		".gradle":       true,
		".wrangler":     true,
		"build":         true,
	}
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if forbidden.MatchString(strings.ToLower(d.Name())) {
			t.Errorf("forbidden bundled FFmpeg binary/DLL in repo: %s", path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk repo: %v", err)
	}
}

// TestTestsIsolateTempAndCacheDirs checks that Go tests and shell scripts do
// not leak files into ~/Library/Caches or leave uncleaned os.MkdirTemp dirs.
func TestTestsIsolateTempAndCacheDirs(t *testing.T) {
	fset := token.NewFileSet()
	skipDirs := map[string]bool{
		".git":          true,
		"build.noindex": true,
		"tv":            true,
		".wrangler":     true,
		".artideck":     true,
		".alma":         true,
	}
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, "_test.go") || filepath.Clean(path) == "repo_invariants_test.go" {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Errorf("parse %s: %v", path, err)
			return nil
		}
		fileIsolatesHome := astHasEnvIsolation(file)
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			fnName := fn.Name.Name
			isTestMain := fnName == "TestMain"
			hasRemoveAll := astCallsSelector(fn.Body, "os", "RemoveAll")
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.BasicLit:
					if x.Kind == token.STRING && strings.Contains(x.Value, "Library/Caches") {
						pos := fset.Position(x.Pos())
						t.Errorf("%s:%d: test must not write or reference ~/Library/Caches directly; use t.TempDir()", pos.Filename, pos.Line)
					}
				case *ast.CallExpr:
					sel, ok := x.Fun.(*ast.SelectorExpr)
					if !ok {
						return true
					}
					pkg, ok := sel.X.(*ast.Ident)
					if !ok || pkg.Name != "os" {
						return true
					}
					pos := fset.Position(x.Pos())
					switch sel.Sel.Name {
					case "MkdirTemp":
						if !isTestMain || !hasRemoveAll {
							t.Errorf("%s:%d: use t.TempDir() instead of os.MkdirTemp in %s", pos.Filename, pos.Line, fnName)
						}
					case "UserCacheDir":
						if !fileIsolatesHome && !astHasEnvIsolation(fn.Body) {
							t.Errorf("%s:%d: os.UserCacheDir() in test without HOME/XDG_CACHE_HOME isolation", pos.Filename, pos.Line)
						}
					}
				}
				return true
			})
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk Go tests: %v", err)
	}

	scripts, err := filepath.Glob(filepath.Join("scripts", "*.sh"))
	if err != nil {
		t.Fatalf("glob scripts: %v", err)
	}
	for _, s := range scripts {
		b, err := os.ReadFile(s)
		if err != nil {
			t.Fatalf("read %s: %v", s, err)
		}
		if strings.Contains(string(b), "Library/Caches") {
			t.Errorf("%s references Library/Caches; use $TMPDIR instead", s)
		}
	}
}

func astCallsSelector(root ast.Node, pkg, fn string) bool {
	found := false
	ast.Inspect(root, func(n ast.Node) bool {
		if found {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		id, ok := sel.X.(*ast.Ident)
		if ok && id.Name == pkg && sel.Sel.Name == fn {
			found = true
			return false
		}
		return true
	})
	return found
}

func astHasEnvIsolation(root ast.Node) bool {
	found := false
	ast.Inspect(root, func(n ast.Node) bool {
		if found {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) == 0 {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || (sel.Sel.Name != "Setenv") {
			return true
		}
		lit, ok := call.Args[0].(*ast.BasicLit)
		if ok && lit.Kind == token.STRING {
			v := strings.Trim(lit.Value, `"`)
			if v == "HOME" || v == "XDG_CACHE_HOME" || v == "LOCALAPPDATA" {
				found = true
				return false
			}
		}
		return true
	})
	return found
}

// TestWorkflowsRunOnlyOnRequest keeps commits, pull requests, issues and
// schedules from starting GitHub Actions, including workflows a later upstream
// merge brings in. The one automatic start is the push of a release tag.
func TestWorkflowsRunOnlyOnRequest(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(".github", "workflows", "*.y*ml"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no workflows found: %v", err)
	}
	block := regexp.MustCompile(`(?m)^on:\n((?:[ \t#].*\n|\n)+)`)
	event := regexp.MustCompile(`(?m)^  ([a-z_]+):`)
	const tagPush = "  push:\n    tags: ['v[0-9]+.[0-9]+.[0-9]+']\n  workflow_dispatch:\n"
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		on := block.FindStringSubmatch(strings.ReplaceAll(string(raw), "\r\n", "\n"))
		if on == nil {
			t.Errorf("%s: write the triggers as an `on:` block", file)
			continue
		}
		var events []string
		for _, m := range event.FindAllStringSubmatch(on[1], -1) {
			events = append(events, m[1])
		}
		if !slices.Contains(events, "workflow_dispatch") {
			t.Errorf("%s: cannot be run by hand", file)
		}
		for _, name := range events {
			switch {
			case name == "workflow_dispatch", name == "workflow_call":
			case name == "push" && filepath.Base(file) == "release-desktop.yml" && strings.HasPrefix(on[1], tagPush):
			default:
				t.Errorf("%s: %q starts it without a confirmed release", file, name)
			}
		}
	}
}

// TestPRTemplateMatchesCI ensures every required section and checklist item
// enforced by .github/workflows/pr-check.yml exists in .github/pull_request_template.md.
func TestPRTemplateMatchesCI(t *testing.T) {
	ciRaw, err := os.ReadFile(filepath.Join(".github", "workflows", "pr-check.yml"))
	if err != nil {
		t.Fatalf("read pr-check.yml: %v", err)
	}
	tplRaw, err := os.ReadFile(filepath.Join(".github", "pull_request_template.md"))
	if err != nil {
		t.Fatalf("read pull_request_template.md: %v", err)
	}
	ci := string(ciRaw)
	tpl := string(tplRaw)
	tplLower := strings.ToLower(tpl)

	secBlock := regexp.MustCompile(`(?s)required\s*=\s*\[(.*?)\]`).FindStringSubmatch(ci)
	if len(secBlock) < 2 {
		t.Fatal("could not locate required sections list in .github/workflows/pr-check.yml")
	}
	secRe := regexp.MustCompile(`\(\s*"([^"]+)"\s*,\s*\d+\s*\)`)
	secMatches := secRe.FindAllStringSubmatch(secBlock[1], -1)
	if len(secMatches) == 0 {
		t.Fatal("no required section entries parsed from pr-check.yml")
	}
	for _, m := range secMatches {
		header := "## " + m[1]
		if !strings.Contains(tpl, header) {
			t.Errorf("pull_request_template.md missing section %q required by pr-check.yml", header)
		}
	}

	chkBlock := regexp.MustCompile(`(?s)mandatory_checks\s*=\s*\[(.*?)\]`).FindStringSubmatch(ci)
	if len(chkBlock) < 2 {
		t.Fatal("could not locate mandatory_checks list in .github/workflows/pr-check.yml")
	}
	chkRe := regexp.MustCompile(`\(\s*"([^"]+)"\s*,\s*"([^"]+)"\s*\)`)
	chkMatches := chkRe.FindAllStringSubmatch(chkBlock[1], -1)
	if len(chkMatches) == 0 {
		t.Fatal("no mandatory_checks entries parsed from pr-check.yml")
	}
	for _, m := range chkMatches {
		needle := strings.ToLower(m[1])
		if !strings.Contains(tplLower, needle) {
			t.Errorf("pull_request_template.md missing checklist item matching %q (%s) required by pr-check.yml", m[1], m[2])
		}
	}
}

// TestPRCheckMatchesAndroidSDK ensures pr-check.yml runs Android JVM unit
// tests and installs the exact compileSdk platform declared in build.gradle.kts.
func TestPRCheckMatchesAndroidSDK(t *testing.T) {
	ciRaw, err := os.ReadFile(filepath.Join(".github", "workflows", "pr-check.yml"))
	if err != nil {
		t.Fatalf("read pr-check.yml: %v", err)
	}
	gradleRaw, err := os.ReadFile(filepath.Join("tv", "android", "app", "build.gradle.kts"))
	if err != nil {
		t.Fatalf("read tv/android/app/build.gradle.kts: %v", err)
	}
	ci := string(ciRaw)
	if !strings.Contains(ci, "testDebugUnitTest") {
		t.Error("pr-check.yml missing Android JVM unit test command `testDebugUnitTest`")
	}
	m := regexp.MustCompile(`version\s*=\s*release\((\d+)\)\s*\{\s*minorApiLevel\s*=\s*(\d+)\s*\}`).FindStringSubmatch(string(gradleRaw))
	if len(m) != 3 {
		t.Fatal("could not parse compileSdk release/minorApiLevel from tv/android/app/build.gradle.kts")
	}
	wantPlatform := "platforms;android-" + m[1] + "." + m[2]
	if !strings.Contains(ci, wantPlatform) {
		t.Errorf("pr-check.yml missing Android SDK platform %q matching build.gradle.kts", wantPlatform)
	}
}

// TestAndroidPackagesOnlyABIsWithTheCore checks that each ABI AndroidX brings
// libraries for has the Go core built for it or is left out of the APKs: a
// device starts the app as any ABI with a lib/ directory (#1424).
func TestAndroidPackagesOnlyABIsWithTheCore(t *testing.T) {
	script, err := os.ReadFile(filepath.Join("scripts", "build-android-tv-core.sh"))
	if err != nil {
		t.Fatal(err)
	}
	gradle, err := os.ReadFile(filepath.Join("tv", "android", "app", "build.gradle.kts"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`\|\| ABIS=\(([^)]+)\)`).FindSubmatch(script)
	if m == nil {
		t.Fatal("could not parse the default ABIS from build-android-tv-core.sh")
	}
	built := strings.Fields(string(m[1]))
	for _, abi := range []string{"arm64-v8a", "armeabi-v7a", "x86", "x86_64"} {
		hasCore := slices.Contains(built, abi)
		excluded := strings.Contains(string(gradle), `jniLibs.excludes += "lib/`+abi+`/**"`)
		if hasCore == excluded {
			t.Errorf("%s: core built = %v, excluded from the APKs = %v", abi, hasCore, excluded)
		}
	}
}

// TestNoCommittedAgentSkillTooling prevents local agent skill installations
// (e.g. `npx skills add` dumping .agents/skills and skills-lock.json) from
// polluting the repository.
func TestIssueTemplatesMatchTriageWorkflow(t *testing.T) {
	triageRaw, err := os.ReadFile(filepath.Join(".github", "workflows", "issue-triage.yml"))
	if err != nil {
		t.Fatalf("read issue-triage.yml: %v", err)
	}
	triage := string(triageRaw)

	parseSet := func(varName string) map[string]bool {
		t.Helper()
		re := regexp.MustCompile(`(?s)` + regexp.QuoteMeta(varName) + `\s*=\s*new Set\(\[(.*?)\]\)`)
		m := re.FindStringSubmatch(triage)
		if len(m) < 2 {
			t.Fatalf("could not locate %s in issue-triage.yml", varName)
		}
		out := map[string]bool{}
		for _, sm := range regexp.MustCompile(`"([^"]+)"`).FindAllStringSubmatch(m[1], -1) {
			out[sm[1]] = true
		}
		return out
	}

	extractTemplateLabels := func(file string) []string {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(".github", "ISSUE_TEMPLATE", file))
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		var labels []string
		// Top-level form field labels sit at 6-space indentation under attributes.
		re := regexp.MustCompile(`(?m)^ {6}label:\s*(.+?)\s*$`)
		for _, m := range re.FindAllStringSubmatch(string(raw), -1) {
			labels = append(labels, strings.Trim(m[1], `"'`))
		}
		if len(labels) == 0 {
			t.Fatalf("no field labels parsed from %s", file)
		}
		return labels
	}

	bugSet := parseSet("BUG_SECTIONS")
	for _, lbl := range extractTemplateLabels("bug.yml") {
		if !bugSet[lbl] {
			t.Errorf("bug.yml field label %q missing from BUG_SECTIONS in issue-triage.yml", lbl)
		}
	}

	featSet := parseSet("FEATURE_SECTIONS")
	for _, lbl := range extractTemplateLabels("feature.yml") {
		if !featSet[lbl] {
			t.Errorf("feature.yml field label %q missing from FEATURE_SECTIONS in issue-triage.yml", lbl)
		}
	}

	for _, wantLabel := range []string{
		"stale-version",
		"platform:android",
		"platform:android-tv",
		"platform:ios",
		"mode:live",
		"mode:ximalaya",
		"mode:plugin",
		"area:window",
		"lane:isolated-mode",
		"lane:desktop-shell",
		"lane:plugin",
		"lane:media-win",
		"lane:android-tv",
		"lane:ios",
		"lane:feature",
		"wishlist",
		"feature:tweak",
		"approved",
		"triage:deep-dive",
		"P0:critical",
	} {
		if !strings.Contains(triage, `"`+wantLabel+`"`) {
			t.Errorf("issue-triage.yml missing label definition %q", wantLabel)
		}
	}
}

// TestIssueTriageScriptBehavior executes the actual JS embedded in
// .github/workflows/issue-triage.yml against mock GitHub API calls to verify
// stale-version detection, diagnostics gating, and lane routing.
func TestIssueTriageScriptBehavior(t *testing.T) {
	nodeBin, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed; skipping JS execution test for issue-triage.yml")
	}
	raw, err := os.ReadFile(filepath.Join(".github", "workflows", "issue-triage.yml"))
	if err != nil {
		t.Fatalf("read issue-triage.yml: %v", err)
	}
	scriptBlock := extractWorkflowScript(t, string(raw))

	runner := `
const fs = require("fs");
const scriptCode = fs.readFileSync(process.argv[2], "utf8");
const runScript = new Function("github", "context", "return (async () => {\n" + scriptCode + "\n})();");

const releases = [
  {
    tag_name: "v0.3.12",
    html_url: "https://github.com/margbug01/MyDouyin/releases/tag/v0.3.12",
    draft: false,
    prerelease: false,
    body: "- 修复 Windows 直播选流与回环卡死\n- 修复红果封面 HEIF 解码\n- 修复抖音关注入口",
  },
  {
    tag_name: "v0.3.11",
    html_url: "https://github.com/margbug01/MyDouyin/releases/tag/v0.3.11",
    draft: false,
    prerelease: false,
    body: "- 修复 Windows B站音画不同步问题",
  },
  {
    tag_name: "v0.3.13-rc.1",
    html_url: "https://github.com/margbug01/MyDouyin/releases/tag/v0.3.13-rc.1",
    draft: false,
    prerelease: true,
    body: "- prerelease ignored",
  },
];

async function execCase(tc) {
  const added = [];
  const removed = [];
  const createdComments = [];
  const updatedComments = [];
  const github = {
    paginate: async (fn, params) => fn(params),
    rest: {
      repos: {
        listReleases: async () => ({ data: releases }),
      },
      issues: {
        getLabel: async () => ({}),
        createLabel: async () => ({}),
        addLabels: async ({ labels }) => { added.push(...labels); },
        removeLabel: async ({ name }) => { removed.push(name); },
        listComments: async () => tc.comments || [],
        createComment: async ({ body }) => { createdComments.push(body); },
        updateComment: async ({ body }) => { updatedComments.push(body); },
      },
    },
  };
  const issue = {
    number: tc.number || 700,
    title: tc.title,
    body: tc.body,
    author_association: tc.assoc || "NONE",
    labels: (tc.labels || []).map(name => ({ name })),
  };
  github.rest.issues.get = async ({ issue_number }) => ({ data: issue_number === issue.number ? issue : null });
  const context = {
    repo: { owner: "margbug01", repo: "MyDouyin" },
    payload: { inputs: { issue: String(issue.number) } },
  };
  await runScript(github, context);
  return { added, removed, createdComments, updatedComments };
}

(async () => {
  const cases = JSON.parse(fs.readFileSync(process.argv[3], "utf8"));
  const out = {};
  for (const tc of cases) {
    out[tc.name] = await execCase(tc);
  }
  process.stdout.write(JSON.stringify(out));
})().catch(err => {
  console.error(err);
  process.exit(1);
});
`
	type triageComment struct {
		ID   int    `json:"id"`
		Body string `json:"body"`
	}
	type triageCase struct {
		Name     string          `json:"name"`
		Title    string          `json:"title"`
		Body     string          `json:"body"`
		Labels   []string        `json:"labels,omitempty"`
		Assoc    string          `json:"assoc,omitempty"`
		Comments []triageComment `json:"comments,omitempty"`
	}

	validDiag := "```text\n版本：0.3.12\n系统：Windows 11 24H2 (windows/amd64)\n显卡：RTX 4060\n--- 最近日志\ndouyin: start 0.3.12\n```"
	cases := []triageCase{
		{
			Name:  "stale_win_media_with_diag",
			Title: "B站播放一分钟后音画不同步",
			Body: "### 应用版本\n0.3.10\n### 系统\nWindows 10 / 11\n### 出问题的模式\n哔哩哔哩（MyBili）\n" +
				"### 复现步骤\n1. 打开 B 站视频\n2. 连续播放 90 秒\n### 实际发生了什么\n声音落后画面 1 秒\n### 诊断信息\n" + validDiag,
		},
		{
			Name:   "edited_to_latest_clears_stale",
			Title:  "B站播放一分钟后音画不同步",
			Labels: []string{"bug", "stale-version", "platform:windows", "mode:bili", "lane:media-win"},
			Body: "### 应用版本\n0.3.12\n### 系统\nWindows 10 / 11\n### 出问题的模式\n哔哩哔哩（MyBili）\n" +
				"### 复现步骤\n1. 打开 B 站视频\n2. 连续播放 90 秒\n### 实际发生了什么\n声音落后画面 1 秒\n### 诊断信息\n" + validDiag,
			Comments: []triageComment{{ID: 1, Body: "<!-- mydouyin-issue-triage -->\n旧版提醒"}},
		},
		{
			Name:  "missing_diag_empty_fence",
			Title: "Windows 播放红果短剧一直黑屏转圈",
			Body: "### 应用版本\n0.3.12\n### 系统\nWindows 10 / 11\n### 出问题的模式\n红果短剧（MyHongguo）\n" +
				"### 复现步骤\n1. 切到红果\n2. 点任意剧集播放\n### 实际发生了什么\n一直黑屏转圈不加载，本地没找到 app.log\n### 诊断信息\n```text\n\n```",
		},
		{
			Name:  "launch_failure_exempt_from_inapp_diag",
			Title: "Windows 安装 0.3.12 后双击打不开软件",
			Body: "### 应用版本\n0.3.12\n### 系统\nWindows 10 / 11\n### 出问题的模式\n不分模式（窗口、设置、更新、快捷键等）\n" +
				"### 复现步骤\n1. 安装 0.3.12\n2. 双击桌面图标\n### 实际发生了什么\n双击无反应，软件打不开\n### 诊断信息\n```text\n\n```",
		},
		{
			Name:  "isolated_mode_with_source_analysis",
			Title: "抖音评论区的楼中楼加载不出来了",
			Body: "### 应用版本\n0.3.12\n### 系统\nWindows 10 / 11\n### 出问题的模式\n抖音（MyDouyin）\n" +
				"### 复现步骤\n1. 打开抖音任意视频评论区\n2. 点击展开楼中楼回复\n### 实际发生了什么\n楼中楼回复列表一直空白无法加载\n" +
				"### 源码分析（选填）\n定位到 internal/dy/client.go:1280 返回 cursor 未透传导致楼中楼分页请求失败。",
		},
		{
			Name:  "android_tv_screenshot_and_device_passes",
			Title: "当贝盒子播放红果短剧闪退",
			Body: "### 应用版本\n0.3.12\n### 系统\nAndroid TV\n### 系统版本和硬件\n当贝 B3，Android 9\n### 出问题的模式\n红果短剧（MyHongguo）\n" +
				"### 复现步骤\n1. 电视打开红果\n2. 点选剧集播放\n### 实际发生了什么\n直接闪退，拍照截图如下 ![crash](https://example.com/a.png)\n### 诊断信息\n```text\n\n```",
		},
		{
			Name:  "feature_lane_isolated",
			Title: "手机端能否添加复制评论功能",
			Body: "### 系统\nAndroid（手机 / 平板）\n### 涉及的模式\n不分模式（窗口、设置、更新、快捷键等）\n" +
				"### 什么场景下需要它\n手机端想复制热门评论\n### 希望它怎么工作\n长按评论弹出复制菜单",
		},
		{
			Name:   "manual_lane_preserved_on_edit",
			Title:  "抖音评论区的楼中楼加载不出来了",
			Labels: []string{"bug", "lane:media-win"},
			Body: "### 应用版本\n0.3.12\n### 系统\nWindows 10 / 11\n### 出问题的模式\n抖音（MyDouyin）\n" +
				"### 复现步骤\n1. 打开抖音评论区\n2. 展开楼中楼\n### 实际发生了什么\n点击展开后无内容\n### 诊断信息\n" + validDiag,
		},
	}

	dir := t.TempDir()
	scriptPath := filepath.Join(dir, "triage.js")
	casesPath := filepath.Join(dir, "cases.json")
	runnerPath := filepath.Join(dir, "runner.js")
	if err := os.WriteFile(scriptPath, []byte(scriptBlock), 0o600); err != nil {
		t.Fatal(err)
	}
	casesJSON, err := json.Marshal(cases)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(casesPath, casesJSON, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(runnerPath, []byte(runner), 0o600); err != nil {
		t.Fatal(err)
	}

	out, err := exec.Command(nodeBin, runnerPath, scriptPath, casesPath).CombinedOutput()
	if err != nil {
		t.Fatalf("node triage execution failed: %v\n%s", err, out)
	}
	type triageResult struct {
		Added           []string `json:"added"`
		Removed         []string `json:"removed"`
		CreatedComments []string `json:"createdComments"`
		UpdatedComments []string `json:"updatedComments"`
	}
	var got map[string]triageResult
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("parse triage output: %v\n%s", err, out)
	}

	r := got["stale_win_media_with_diag"]
	if !slices.Contains(r.Added, "stale-version") || !slices.Contains(r.Added, "lane:media-win") {
		t.Errorf("stale_win_media_with_diag added = %v, want stale-version and lane:media-win", r.Added)
	}
	if slices.Contains(r.Added, "needs-info") {
		t.Errorf("stale_win_media_with_diag unexpectedly added needs-info: %v", r.Added)
	}
	if len(r.CreatedComments) != 1 || !strings.Contains(r.CreatedComments[0], "v0.3.12") || !strings.Contains(r.CreatedComments[0], "B站音画不同步") {
		t.Errorf("stale_win_media_with_diag comment = %q, want latest tag v0.3.12 and filtered highlight", r.CreatedComments)
	}

	r = got["edited_to_latest_clears_stale"]
	if !slices.Contains(r.Removed, "stale-version") {
		t.Errorf("edited_to_latest_clears_stale removed = %v, want stale-version", r.Removed)
	}
	if len(r.UpdatedComments) != 1 || !strings.Contains(r.UpdatedComments[0], "已通过") {
		t.Errorf("edited_to_latest_clears_stale updatedComments = %q", r.UpdatedComments)
	}

	r = got["missing_diag_empty_fence"]
	if !slices.Contains(r.Added, "needs-info") || !slices.Contains(r.Added, "lane:media-win") {
		t.Errorf("missing_diag_empty_fence added = %v, want needs-info and lane:media-win", r.Added)
	}
	if len(r.CreatedComments) != 1 || !strings.Contains(r.CreatedComments[0], "诊断信息") {
		t.Errorf("missing_diag_empty_fence comment = %q, want diagnostics prompt", r.CreatedComments)
	}

	r = got["launch_failure_exempt_from_inapp_diag"]
	if slices.Contains(r.Added, "needs-info") {
		t.Errorf("launch_failure_exempt_from_inapp_diag should not demand in-app diagnostics: %v", r.Added)
	}

	r = got["isolated_mode_with_source_analysis"]
	if !slices.Contains(r.Added, "lane:isolated-mode") || slices.Contains(r.Added, "needs-info") {
		t.Errorf("isolated_mode_with_source_analysis added = %v, want lane:isolated-mode without needs-info", r.Added)
	}

	r = got["android_tv_screenshot_and_device_passes"]
	if !slices.Contains(r.Added, "lane:android-tv") || slices.Contains(r.Added, "needs-info") {
		t.Errorf("android_tv_screenshot_and_device_passes added = %v, want lane:android-tv without needs-info", r.Added)
	}

	r = got["feature_lane_isolated"]
	if !slices.Contains(r.Added, "lane:feature") || slices.Contains(r.Added, "needs-info") || slices.Contains(r.Added, "stale-version") {
		t.Errorf("feature_lane_isolated added = %v, want lane:feature only", r.Added)
	}

	r = got["manual_lane_preserved_on_edit"]
	for _, lbl := range r.Added {
		if strings.HasPrefix(lbl, "lane:") {
			t.Errorf("manual_lane_preserved_on_edit added extra lane %q when lane:media-win already existed", lbl)
		}
	}

	t.Run("ios_and_ops_labels", func(t *testing.T) {
		opsCases := []triageCase{
			{
				Name:  "ios_platform_field",
				Title: "抖音播放视频画面卡顿",
				Body: "### 应用版本\n0.3.12\n### 系统\niOS\n### 系统版本和硬件\niPhone 16 Pro, iOS 18.2\n### 出问题的模式\n抖音（MyDouyin）\n" +
					"### 复现步骤\n1. 打开抖音推荐页\n2. 连续滑 5 条视频\n### 实际发生了什么\n播放卡顿，截图如下 ![shot](https://example.com/ios.png)\n### 诊断信息\n```text\n\n```",
			},
			{
				Name:  "ios_iphone_title_no_android_false_positive",
				Title: "iPhone 手机端打开红果闪退",
				Body: "### 应用版本\n0.3.12\n### 系统\n其他\n### 系统版本和硬件\niPhone 15, iOS 18.1\n### 出问题的模式\n红果短剧（MyHongguo）\n" +
					"### 复现步骤\n1. 打开红果\n2. 点击播放\n### 实际发生了什么\n直接闪退 ![crash](https://example.com/iphone.png)\n### 诊断信息\n```text\n\n```",
			},
			{
				Name:  "ios_ipad_keyword",
				Title: "iPad 横屏切竖屏导航栏错位",
				Body: "### 应用版本\n0.3.12\n### 系统\n其他\n### 出问题的模式\n抖音（MyDouyin）\n" +
					"### 复现步骤\n1. 打开应用\n2. 旋转屏幕\n### 实际发生了什么\n导航栏重叠",
			},
			{
				Name:   "ops_labels_preserved_on_edit",
				Title:  "Windows 抖音评论加载失败",
				Labels: []string{"bug", "bot:working", "fixed-in-main", "approved", "triage:deep-dive", "P0:critical", "needs-info", "stale-version", "platform:windows", "mode:douyin"},
				Body: "### 应用版本\n0.3.12\n### 系统\nWindows 10 / 11\n### 出问题的模式\n抖音（MyDouyin）\n" +
					"### 复现步骤\n1. 打开评论区\n2. 往下滑动\n### 实际发生了什么\n评论区加载失败\n### 诊断信息\n" + validDiag,
			},
			{
				Name:  "desktop_shell_global_bug_routed",
				Title: "多标签页模式下 Ctrl+Tab 无法切换顶部标签页",
				Body: "### 应用版本\n0.3.12\n### 系统\nWindows 10 / 11\n### 出问题的模式\n不分模式（窗口、设置、更新、快捷键等）\n" +
					"### 复现步骤\n1. 打开两个标签页并展开右侧面板\n2. 按 Ctrl+Tab\n### 实际发生了什么\n顶部标签页没有切换",
			},
			{
				Name:  "desktop_plugin_xhs_routed",
				Title: "小红书扫码登录后提示授权失败",
				Body: "### 应用版本\n0.3.12\n### 系统\nWindows 10 / 11\n### 出问题的模式\n插件市场 / 扩展插件\n" +
					"### 复现步骤\n1. 打开小红书插件\n2. 扫码登录\n### 实际发生了什么\n页面提示授权失败\n### 诊断信息\n" + validDiag,
			},
			{
				Name:  "feature_wishlist_kind",
				Title: "希望插件市场支持接入 Emby",
				Body: "### 系统\nWindows 10 / 11\n### 需求类型\n接入新平台或新插件\n### 涉及的模式\n插件市场 / 扩展插件\n" +
					"### 什么场景下需要它\n想直接连家里的 Emby 服务器看片\n### 希望它怎么工作\n在插件市场安装后填写服务器地址",
			},
			{
				Name:  "win_ui_mentions_playing_not_media_win",
				Title: "抖音「TA的作品」点击「正在播放」无法定位当前视频",
				Body: "### 应用版本\n0.3.12\n### 系统\nWindows 10 / 11\n### 出问题的模式\n抖音（MyDouyin）\n" +
					"### 复现步骤\n1. 打开任意视频右侧 TA 的作品\n2. 点击「正在播放」按钮\n### 实际发生了什么\n提示没找到正在播放的视频",
			},
			{
				Name:  "feature_tweak_kind",
				Title: "希望给老板键增加继续播放开关",
				Body: "### 系统\nmacOS\n### 需求类型\n快捷键、界面微调或细粒度开关\n### 涉及的模式\n不分模式（窗口、设置、更新、快捷键等）\n" +
					"### 什么场景下需要它\n听播客时想隐藏窗口但不断音\n### 希望它怎么工作\n设置里加一个开关控制老板键是否暂停",
			},
		}
		opsCasesPath := filepath.Join(t.TempDir(), "ops_cases.json")
		opsCasesJSON, err := json.Marshal(opsCases)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(opsCasesPath, opsCasesJSON, 0o600); err != nil {
			t.Fatal(err)
		}
		opsOut, err := exec.Command(nodeBin, runnerPath, scriptPath, opsCasesPath).CombinedOutput()
		if err != nil {
			t.Fatalf("node ops triage execution failed: %v\n%s", err, opsOut)
		}
		var opsGot map[string]triageResult
		if err := json.Unmarshal(opsOut, &opsGot); err != nil {
			t.Fatalf("parse ops triage output: %v\n%s", err, opsOut)
		}

		res := opsGot["ios_platform_field"]
		if !slices.Contains(res.Added, "platform:ios") || !slices.Contains(res.Added, "lane:ios") {
			t.Errorf("ios_platform_field added = %v, want platform:ios and lane:ios", res.Added)
		}
		if slices.Contains(res.Added, "platform:android") || slices.Contains(res.Added, "platform:macos") || slices.Contains(res.Added, "lane:android-tv") || slices.Contains(res.Added, "needs-info") {
			t.Errorf("ios_platform_field unexpected labels in %v", res.Added)
		}

		res = opsGot["ios_iphone_title_no_android_false_positive"]
		if !slices.Contains(res.Added, "platform:ios") || !slices.Contains(res.Added, "lane:ios") {
			t.Errorf("ios_iphone_title_no_android_false_positive added = %v, want platform:ios and lane:ios", res.Added)
		}
		if slices.Contains(res.Added, "platform:android") || slices.Contains(res.Added, "needs-info") {
			t.Errorf("ios_iphone_title_no_android_false_positive unexpected labels in %v", res.Added)
		}

		res = opsGot["ios_ipad_keyword"]
		if !slices.Contains(res.Added, "platform:ios") || !slices.Contains(res.Added, "lane:ios") || slices.Contains(res.Added, "platform:android") {
			t.Errorf("ios_ipad_keyword added = %v, want platform:ios and lane:ios without platform:android", res.Added)
		}

		res = opsGot["ops_labels_preserved_on_edit"]
		for _, protected := range []string{"bot:working", "fixed-in-main", "approved", "triage:deep-dive", "P0:critical"} {
			if slices.Contains(res.Removed, protected) {
				t.Errorf("ops_labels_preserved_on_edit stripped protected label %q: removed=%v", protected, res.Removed)
			}
			if slices.Contains(res.Added, protected) {
				t.Errorf("ops_labels_preserved_on_edit re-added existing protected label %q: added=%v", protected, res.Added)
			}
		}
		if !slices.Contains(res.Removed, "needs-info") || !slices.Contains(res.Removed, "stale-version") {
			t.Errorf("ops_labels_preserved_on_edit removed = %v, want needs-info and stale-version cleared", res.Removed)
		}

		res = opsGot["desktop_shell_global_bug_routed"]
		if !slices.Contains(res.Added, "lane:desktop-shell") {
			t.Errorf("desktop_shell_global_bug_routed added = %v, want lane:desktop-shell", res.Added)
		}

		res = opsGot["desktop_plugin_xhs_routed"]
		if !slices.Contains(res.Added, "mode:plugin") || !slices.Contains(res.Added, "lane:plugin") {
			t.Errorf("desktop_plugin_xhs_routed added = %v, want mode:plugin and lane:plugin", res.Added)
		}

		res = opsGot["feature_wishlist_kind"]
		if !slices.Contains(res.Added, "lane:feature") || !slices.Contains(res.Added, "wishlist") || !slices.Contains(res.Added, "platform:windows") {
			t.Errorf("feature_wishlist_kind added = %v, want lane:feature, wishlist, platform:windows", res.Added)
		}

		res = opsGot["win_ui_mentions_playing_not_media_win"]
		if !slices.Contains(res.Added, "lane:isolated-mode") || slices.Contains(res.Added, "lane:media-win") {
			t.Errorf("win_ui_mentions_playing_not_media_win added = %v, want lane:isolated-mode without lane:media-win", res.Added)
		}

		res = opsGot["feature_tweak_kind"]
		if !slices.Contains(res.Added, "lane:feature") || !slices.Contains(res.Added, "feature:tweak") || !slices.Contains(res.Added, "platform:macos") {
			t.Errorf("feature_tweak_kind added = %v, want lane:feature, feature:tweak, platform:macos", res.Added)
		}
	})
}

func extractWorkflowScript(t *testing.T, yamlText string) string {
	t.Helper()
	lines := strings.Split(yamlText, "\n")
	start := -1
	scriptIndent := 0
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "script: |" {
			start = i + 1
			scriptIndent = len(line) - len(strings.TrimLeft(line, " "))
			break
		}
	}
	if start < 0 {
		t.Fatal("could not locate `script: |` in issue-triage.yml")
	}
	var out []string
	bodyIndent := -1
	for _, line := range lines[start:] {
		if strings.TrimSpace(line) == "" {
			out = append(out, "")
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " "))
		if indent <= scriptIndent {
			break
		}
		if bodyIndent < 0 {
			bodyIndent = indent
		}
		if len(line) >= bodyIndent {
			out = append(out, line[bodyIndent:])
		} else {
			out = append(out, strings.TrimLeft(line, " "))
		}
	}
	return strings.Join(out, "\n")
}

func TestNoCommittedAgentSkillTooling(t *testing.T) {
	forbiddenPaths := []string{
		"skills-lock.json",
		filepath.Join(".agents", "skills"),
		filepath.Join(".claude", "skills"),
		filepath.Join(".cursor", "rules"),
	}
	for _, p := range forbiddenPaths {
		if _, err := os.Stat(p); err == nil {
			t.Errorf("forbidden local agent tooling artifact in repo: %s", p)
		}
	}
}

// The app embeds its icons (internal/app/logo.go) and mygo reads the app
// icon straight from resources/icon.png, so none of resources/ ships: on
// Windows and Linux it would land next to the executable (#264).
func TestDesignIconsExcludedFromAppResources(t *testing.T) {
	raw, err := os.ReadFile("mygo.json")
	if err != nil {
		t.Fatal(err)
	}
	var cfg mygoConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir("resources")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") || slices.ContainsFunc(cfg.ResourcesExclude, func(p string) bool {
			ok, _ := path.Match(p, e.Name())
			return ok
		}) {
			continue
		}
		t.Errorf("resources/%s would ship next to MyDouyin.exe: exclude it in mygo.json, or change this test if the app reads it at run time", e.Name())
	}
}

// TestWebViewsAreMadeInOnePlace: a window's first web view leaves the frame
// before it under the later ones on Windows, which newWebView drops (#1457).
func TestWebViewsAreMadeInOnePlace(t *testing.T) {
	files, err := filepath.Glob("internal/app/*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if filepath.Base(f) == "webview_under.go" {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), ".NewWebView(") {
			t.Errorf("%s makes a web view itself; use newWebView", f)
		}
	}
}

// hostPluginIDRefs is how often each host source file still names an official
// plugin. The numbers only go down: what a plugin needs from the host it
// declares in its manifest.json.
var hostPluginIDRefs = map[string]int{
	"internal/app/browser_tabs_open.go":                                   2,
	"internal/app/hub_ui.go":                                              3,
	"internal/app/link_open.go":                                           1,
	"internal/app/mode.go":                                                2,
	"internal/app/plugin_cookie_web_login.go":                             4,
	"internal/app/plugin_qr.go":                                           3,
	"internal/app/plugin_state.go":                                        7,
	"internal/app/plugin_tracks.go":                                       3,
	"internal/app/plugin_ui.go":                                           2,
	"internal/app/settings.go":                                            3,
	"internal/app/webdav_sync.go":                                         1,
	"internal/companiond/accounts.go":                                     2,
	"internal/core/mode_plugin.go":                                        4,
	"internal/core/model.go":                                              6,
	"internal/core/server.go":                                             2,
	"internal/plugin/cctv_live_bridge.go":                                 1,
	"internal/plugin/hanime.go":                                           1,
	"internal/plugin/host_http.go":                                        2,
	"ios/MyDouyin/Core/MockMediaRepository.swift":                         7,
	"ios/MyDouyin/Core/ModeRegistry.swift":                                6,
	"ios/MyDouyin/Features/Browse/BrowseViewController.swift":             2,
	"ios/MyDouyin/Features/Settings/AuthLoginControllers.swift":           1,
	"tv/android/app/src/main/java/dev/margbug/mydouyin/tv/core/Models.kt": 3,
	"tv/android/app/src/main/java/dev/margbug/mydouyin/tv/player/PlaybackController.kt":      1,
	"tv/android/app/src/main/java/dev/margbug/mydouyin/tv/player/PlayerScreens.kt":           8,
	"tv/android/app/src/main/java/dev/margbug/mydouyin/tv/ui/AppViewModel.kt":                13,
	"tv/android/app/src/main/java/dev/margbug/mydouyin/tv/ui/ContextMenu.kt":                 1,
	"tv/android/app/src/main/java/dev/margbug/mydouyin/tv/ui/ModeGroups.kt":                  1,
	"tv/android/app/src/main/java/dev/margbug/mydouyin/tv/ui/SleepTimer.kt":                  1,
	"tv/android/app/src/main/java/dev/margbug/mydouyin/tv/ui/designsystem/MyDouyinTokens.kt": 2,
	"tv/android/app/src/main/java/dev/margbug/mydouyin/tv/ui/phone/PhoneBrowseScreen.kt":     4,
	"tv/android/app/src/main/java/dev/margbug/mydouyin/tv/ui/phone/PhoneLongOverviewTab.kt":  2,
	"tv/android/app/src/main/java/dev/margbug/mydouyin/tv/ui/phone/PhoneLongPlayerScreen.kt": 1,
	"tv/android/app/src/main/java/dev/margbug/mydouyin/tv/ui/phone/PhoneMediaCards.kt":       3,
	"tv/android/app/src/main/java/dev/margbug/mydouyin/tv/ui/phone/PhoneModeDeckSheet.kt":    1,
	"tv/android/app/src/main/java/dev/margbug/mydouyin/tv/ui/phone/PhoneSettingsSubpages.kt": 1,
}

// hostPluginIDFree are files whose plugin IDs were all replaced by what the
// manifests declare. They never get an entry in hostPluginIDRefs again.
var hostPluginIDFree = []string{
	"internal/app/plugin_ins_ui.go",
	"internal/app/plugin_people.go",
	"internal/app/plugin_timeline.go",
	"internal/companion/plugin_auth.go",
	"internal/plugin/auth_spec.go",
	"tv/android/app/src/main/java/dev/margbug/mydouyin/tv/core/NativeReverseBridge.kt",
}

// pluginIDPattern matches the code that names one of ids: any string that is an
// ID, and the constants the apps have for some. radio, comic and webdav are
// everyday words of the host too (a content kind, a route, a disk type), so
// those count only where an ID or a mode is compared or looked up.
func pluginIDPattern(ids []string) *regexp.Regexp {
	var own, words []string
	for _, id := range ids {
		switch id {
		case "radio", "comic", "webdav":
			words = append(words, id)
		default:
			own = append(own, id)
		}
	}
	word := `"(?:` + strings.Join(words, "|") + `)"`
	idExpr := `(?i:\bid|\w*id|mode|source|rawvalue)\)*`
	return regexp.MustCompile(strings.Join([]string{
		`"(?:` + strings.Join(own, "|") + `)"`,
		idExpr + `\s*[!=]=\s*` + word,
		word + `\s*[!=]=\s*(?:\w+\.)*` + idExpr + `\b`,
		`EqualFold\([^"\n]*` + idExpr + `,\s*` + word,
		`\b(?:Mode\.of|ModeID|ModeID\(rawValue:|Loaded|Manifest|Open|ensurePlugin|pluginMode)\s*\(?\s*` + word,
		`\bMode(?:Weread|Dongpian)\b|\bhub\.(?:Weread|Dongpian)\b`,               // Go
		`\bMode\.(?:WEREAD|DONGPIAN)\b`,                                          // Kotlin
		`(?:[!=]=|\bcase|,)\s*(?:ModeID)?\.(?:` + strings.Join(own, "|") + `)\b`, // Swift
	}, "|"))
}

// stripComments blanks the comments and the multi-line strings of Go, Kotlin or
// Swift source, and keeps its line breaks.
func stripComments(src string) string {
	var out strings.Builder
	blank := func(s string) {
		for range strings.Count(s, "\n") {
			out.WriteByte('\n')
		}
	}
	// until is the end of the token at i that end closes, looked for from i+skip.
	until := func(i, skip int, end string) int {
		if n := strings.Index(src[i+skip:], end); n >= 0 {
			return i + skip + n + len(end)
		}
		return len(src)
	}
	for i := 0; i < len(src); {
		end := i + 1
		switch rest := src[i:]; {
		case strings.HasPrefix(rest, "//"):
			if end = strings.IndexByte(rest, '\n'); end < 0 {
				return out.String()
			}
			end += i
			blank(src[i:end])
		case strings.HasPrefix(rest, "/*"):
			end = until(i, 2, "*/")
			blank(src[i:end])
		case strings.HasPrefix(rest, `"""`):
			end = until(i, 3, `"""`)
			blank(src[i:end])
		case rest[0] == '`':
			end = until(i, 1, "`")
			blank(src[i:end])
		case strings.HasPrefix(rest, `'"'`), strings.HasPrefix(rest, "'`'"):
			end = i + 3
		case strings.HasPrefix(rest, `'\`):
			end = until(i, 3, "'")
		case rest[0] == '"':
			for end < len(src) && src[end] != '"' && src[end] != '\n' {
				if src[end] == '\\' {
					end++
				}
				end++
			}
			end = min(end+1, len(src))
			out.WriteString(src[i:end])
		default:
			out.WriteByte(rest[0])
		}
		i = end
	}
	return out.String()
}

// TestNoNewHardcodedPluginIDBranches keeps the host from growing new code for
// one plugin by its ID.
func TestNoNewHardcodedPluginIDBranches(t *testing.T) {
	dirs, err := os.ReadDir("internal/plugin/builtin")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, d := range dirs {
		if _, err := os.Stat(filepath.Join("internal/plugin/builtin", d.Name(), "manifest.json")); err == nil {
			ids = append(ids, d.Name())
		}
	}
	if len(ids) < 14 {
		t.Fatalf("found only these official plugins: %v", ids)
	}
	re := pluginIDPattern(ids)

	// The pattern itself: what counts, and what does not.
	for code, want := range map[string]int{
		`if p.id == "twitter" {`:                              1,
		`case "zhihu", "ins":`:                                2,
		`strings.EqualFold(strings.TrimSpace(m.ID), "radio")`: 1,
		`if p.mode == "radio" {`:                              1,
		`if (mode.id == "comic") {`:                           1,
		`a.pluginReg.Loaded("comic")`:                         1,
		`if source == Mode.WEREAD {`:                          1,
		`guard mode == .xhs else { return }`:                  1,
		`x := '"' + "ins"`:                                    1,
		"x := '`' + \"ins\"":                                  1,
		`// like "twitter"`:                                   0,
		`/* "ins" */ f()`:                                     0,
		"js := `id == \"xhs\"`":                               0,
		`ContentKind: "radio",`:                               0,
		`v1("modes", mode.id, "comic", "shelf")`:              0,
		`url := "https://x.com" // "twitter"`:                 0,
		`mode == .xhsPercent`:                                 0,
	} {
		if got := len(re.FindAllString(stripComments(code), -1)); got != want {
			t.Errorf("%s counts %d plugin IDs, want %d", code, got, want)
		}
	}

	// Lists of what the app ships, not branches.
	skip := map[string]bool{"internal/plugin/market.go": true, "internal/plugin/registry.go": true}
	seen := map[string]bool{}
	for _, root := range []string{
		"internal/plugin", "internal/app", "internal/core", "internal/companion", "internal/companiond",
		"tv/android/app/src/main", "ios/MyDouyin",
	} {
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			p = filepath.ToSlash(p)
			if d.IsDir() {
				if p == "internal/plugin/builtin" {
					return filepath.SkipDir
				}
				return nil
			}
			if !slices.Contains([]string{".go", ".kt", ".java", ".swift"}, path.Ext(p)) || strings.HasSuffix(p, "_test.go") ||
				strings.Contains(strings.ToLower(d.Name()), "i18n") || skip[p] {
				return nil
			}
			raw, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			seen[p] = true
			code := stripComments(string(raw))
			found := re.FindAllStringIndex(code, -1)
			allowed := hostPluginIDRefs[p]
			if len(found) < allowed {
				t.Errorf("%s names official plugins %d times, hostPluginIDRefs allows %d: lower it to %d so they cannot come back",
					p, len(found), allowed, len(found))
			}
			if len(found) > allowed {
				var at []string
				for _, m := range found {
					at = append(at, fmt.Sprintf("  %s:%d: %s", p, 1+strings.Count(code[:m[0]], "\n"), strings.TrimSpace(code[m[0]:m[1]])))
				}
				t.Errorf("%s names official plugins %d times, %d allowed. 主程序不要按插件 ID 写特判，改用 manifest.json 的声明："+
					"Manifest 字段、Capabilities、AuthSpec（auth）、TimelineSpec（timeline）、ProfileSpec（profile）或 ui_slots（channels[].view / viewOptions）。\n%s",
					p, len(found), allowed, strings.Join(at, "\n"))
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for p := range hostPluginIDRefs {
		if !seen[p] {
			t.Errorf("hostPluginIDRefs lists %s, which is gone: remove it", p)
		}
	}
	for _, p := range hostPluginIDFree {
		if !seen[p] {
			t.Errorf("hostPluginIDFree lists %s, which is gone: point it at the file that replaced it", p)
		}
		if n, ok := hostPluginIDRefs[p]; ok {
			t.Errorf("hostPluginIDRefs allows %s %d plugin IDs, but it must stay free of them", p, n)
		}
	}
}
