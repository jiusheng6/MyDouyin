package plugin

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/MoeForge/moejs/webapi"

	"douyin/internal/media"
)

// APIVersion is the plugin interface this host speaks. Version 1 is every
// manifest without an apiVersion. Version 2 added Manifest.Player and
// WorkDetail.Related. A host goes on taking the manifests of every version
// before its own. What is added since has a name in hostFeatures instead, which
// a plugin asks for by Manifest.Requires or host.supports(); hosts older than
// Requires ignore that field.
const APIVersion = 2

// Platforms a host runs on, as host.env() names them.
const (
	PlatformDesktop   = "desktop"
	PlatformAndroid   = "android"
	PlatformAndroidTV = "android_tv"
	PlatformIOS       = "ios"
	PlatformWeb       = "web"
)

var (
	allPlatforms  = []string{PlatformDesktop, PlatformAndroid, PlatformAndroidTV, PlatformIOS, PlatformWeb}
	platformNames = map[string]string{
		PlatformDesktop:   "桌面端",
		PlatformAndroid:   "安卓手机",
		PlatformAndroidTV: "安卓电视",
		PlatformIOS:       "iOS",
		PlatformWeb:       "网页版",
	}
)

// Host features a plugin can ask for by name.
const (
	FeaturePlayer          = "player.v2"
	FeatureRelated         = "work.related.v1"
	FeatureMediaTransform  = "media_transform.v1"
	FeaturePosterTransform = "poster_transform.v1"
	FeatureToSimplified    = "to_simplified.v1"
	FeatureChapterMarkdown = "chapter_markdown.v1"
	FeatureEpisodeLocked   = "episode_locked.v1"
	FeatureChapterNotes    = "chapter_notes.v1"
	FeatureWebSign         = "auth.web_sign.v1"
	FeatureUserAgent       = "network.user_agent.v1"
	FeatureHomePreload     = "home_preload.v1"
	FeatureUISlots         = "ui_slots.v1"
	FeatureKit             = "kit.v1"
	FeatureH5E             = "media.h5e"
)

// hostFeature is one named addition to the plugin interface.
type hostFeature struct {
	name      string
	since     string   // the desktop version that brought it
	platforms []string // where the app acts on it
	fallback  string   // what a plugin sees, or should do, on the others
	available func() bool
}

var (
	nativeClientPlatforms      = []string{PlatformDesktop, PlatformAndroid, PlatformAndroidTV, PlatformIOS}
	desktopAndAndroidPlatforms = []string{PlatformDesktop, PlatformAndroid, PlatformAndroidTV}
	desktopPlatforms           = []string{PlatformDesktop}
)

var hostFeatures = []hostFeature{
	{name: FeaturePlayer, since: "0.3.40", platforms: nativeClientPlatforms, fallback: "网页版按普通方式播放"},
	{name: FeatureRelated, since: "0.3.40", platforms: nativeClientPlatforms, fallback: "网页版不显示相关推荐"},
	{name: FeatureMediaTransform, since: "0.3.41", platforms: allPlatforms},
	{name: FeaturePosterTransform, since: "0.3.36", platforms: allPlatforms},
	{name: FeatureToSimplified, since: "0.3.41", platforms: allPlatforms},
	{name: FeatureChapterMarkdown, since: "0.3.44", platforms: desktopPlatforms, fallback: "其他端只显示 paragraphs，两种都要填"},
	{name: FeatureEpisodeLocked, since: "0.3.45", platforms: desktopAndAndroidPlatforms, fallback: "iOS 和网页版暂未适配分集锁定；桌面端置灰，手机和电视端会在切集时跳过"},
	{name: FeatureChapterNotes, since: "0.3.44", platforms: desktopPlatforms, fallback: "其他端没有划线和想法入口，正文要能单独阅读"},
	{name: FeatureWebSign, since: "0.3.30", platforms: nativeClientPlatforms, fallback: "网页版没有内置网页登录，靠 cookie_auth 导入 Cookie；手机和电视端还要声明 cookie_auth，并用 auth.sessionCookies 或 requiredCookies 写明登录后的 Cookie 才能自动识别登录"},
	{name: FeatureUserAgent, since: "0.3.38", platforms: allPlatforms},
	{name: FeatureHomePreload, since: "0.3.22", platforms: desktopPlatforms, fallback: "其他端滚动到页尾才加载下一页，homeFeed 仍要正常分页"},
	{name: FeatureUISlots, since: "0.3.30", platforms: desktopPlatforms, fallback: "其他端忽略频道的 view、viewOptions 和图标，按 kind 显示"},
	{name: FeatureKit, since: "0.3.46", platforms: allPlatforms},
	// The desktop window installs the decryptor, so a terminal command has none.
	{name: FeatureH5E, since: "0.3.19", platforms: desktopPlatforms, fallback: "其他端请改用不加密的线路", available: media.H5EAvailable},
}

func findHostFeature(name string) (hostFeature, bool) {
	i := slices.IndexFunc(hostFeatures, func(f hostFeature) bool { return f.name == name })
	if i < 0 {
		return hostFeature{}, false
	}
	return hostFeatures[i], true
}

func hostSupports(name, platform string) bool {
	f, ok := findHostFeature(name)
	if !ok {
		return false
	}
	if f.available != nil {
		return f.available()
	}
	return slices.Contains(f.platforms, platform)
}

// hostFeatureNames lists what the app supports on platform, sorted.
func hostFeatureNames(platform string) []string {
	out := []string{} // never nil, which a script would see as null
	for _, f := range hostFeatures {
		if hostSupports(f.name, platform) {
			out = append(out, f.name)
		}
	}
	slices.Sort(out)
	return out
}

func platformLabels(platforms []string) string {
	labels := make([]string, len(platforms))
	for i, p := range platforms {
		labels[i] = platformNames[p]
	}
	return strings.Join(labels, "、")
}

var processPlatform atomic.Pointer[string]

// SetHostPlatform tells the plugins of this process which platform the app
// runs on, where the build does not: a television and a server's web page
// build as android and desktop do. An unknown name goes back to the build's.
func SetHostPlatform(p string) {
	if !slices.Contains(allPlatforms, p) {
		p = ""
	}
	processPlatform.Store(&p)
}

// buildPlatform is the platform SetHostPlatform gave, or the one this binary
// was built for.
func buildPlatform() string {
	if p := processPlatform.Load(); p != nil && *p != "" {
		return *p
	}
	switch runtime.GOOS {
	case "android":
		return PlatformAndroid
	case "ios":
		return PlatformIOS
	}
	return PlatformDesktop
}

var processHostVersion atomic.Pointer[string]

// SetHostVersion tells the plugins of this process which version the app is.
func SetHostVersion(v string) {
	v = strings.TrimLeft(strings.TrimSpace(v), "vV")
	processHostVersion.Store(&v)
}

func currentHostVersion() string {
	if v := processHostVersion.Load(); v != nil {
		return *v
	}
	return ""
}

// PlayerSpec is what a plugin asks of the player its works open in. The host
// draws and runs the player: a plugin picks among these and no more, and what
// the user chose for the plugin wins.
type PlayerSpec struct {
	// Flow "vertical" plays works one after another as a short-video feed
	// does: the wheel, ↑/↓ or a swipe goes to the next of the list.
	Flow string `json:"flow,omitempty"`
	// Fit "cover" fills the stage and crops the picture, "contain" shows it whole.
	Fit string `json:"fit,omitempty"`
	// Title "wrap" shows a long title in full over the player, "hidden" none.
	Title string `json:"title,omitempty"`
}

const (
	PlayerFlowVertical = "vertical"
	PlayerFitCover     = "cover"
	PlayerFitContain   = "contain"
	PlayerTitleWrap    = "wrap"
	PlayerTitleHidden  = "hidden"
)

// HostGap is a feature a plugin requires and this host lacks.
type HostGap struct {
	Feature string
	// MinVersion is the app version to upgrade to, "" where it is not known
	// or upgrading does not help.
	MinVersion string
	// Platforms are where the feature works, when this version of the app
	// knows it and only the device lacks it.
	Platforms []string
}

// hostGap is the first of requires this host lacks. minVersion is the app
// version the market says they need: a host older than a feature cannot tell.
func hostGap(requires []string, minVersion string) (HostGap, bool) {
	for _, want := range requires {
		want = strings.TrimSpace(want)
		if want == "" || hostSupports(want, buildPlatform()) {
			continue
		}
		if f, ok := findHostFeature(want); ok {
			return HostGap{Feature: want, Platforms: f.platforms}, true
		}
		minVersion = strings.TrimLeft(strings.TrimSpace(minVersion), "vV")
		// The mobile apps count their versions apart from the desktop's.
		if cur := currentHostVersion(); cur != "" && CompareVersions(minVersion, cur) <= 0 {
			minVersion = ""
		}
		return HostGap{Feature: want, MinVersion: minVersion}, true
	}
	return HostGap{}, false
}

func (g HostGap) err(name string) error {
	switch {
	case len(g.Platforms) > 0:
		return fmt.Errorf("插件「%s」需要能力 %s，当前运行的 MyDouyin 没有启用（支持：%s），请升级 MyDouyin 或换到支持的设备上使用", name, g.Feature, platformLabels(g.Platforms))
	case g.MinVersion != "":
		return fmt.Errorf("插件「%s」需要能力 %q，当前版本的 MyDouyin 不支持，请先升级到 v%s 或更高版本", name, g.Feature, g.MinVersion)
	}
	return fmt.Errorf("插件「%s」需要能力 %q，当前版本的 MyDouyin 不支持，请先升级 MyDouyin", name, g.Feature)
}

// CheckHost tells why this host cannot run the plugin, in words for its user.
func (m Manifest) CheckHost() error {
	name := strings.TrimSpace(m.Label)
	if name == "" {
		name = m.ID
	}
	if m.APIVersion > APIVersion {
		return fmt.Errorf("插件「%s」需要插件接口 v%d，当前版本的 MyDouyin 只支持到 v%d，请先升级 MyDouyin", name, m.APIVersion, APIVersion)
	}
	if gap, lacks := hostGap(m.Requires, ""); lacks {
		return gap.err(name)
	}
	for _, f := range []struct {
		key, value string
		known      []string
	}{
		{"flow", m.Player.Flow, []string{PlayerFlowVertical}},
		{"fit", m.Player.Fit, []string{PlayerFitContain, PlayerFitCover}},
		{"title", m.Player.Title, []string{PlayerTitleWrap, PlayerTitleHidden}},
	} {
		if f.value != "" && !slices.Contains(f.known, f.value) {
			return fmt.Errorf("插件「%s」的 player.%s 写的是 %q，可用的值是 %s", name, f.key, f.value, strings.Join(f.known, "、"))
		}
	}
	return nil
}

// manifestFields and networkFields are the manifest without the UnmarshalJSON
// of NetworkPolicy, inside which a decoder's DisallowUnknownFields is lost.
type (
	manifestFields Manifest
	networkFields  NetworkPolicy
)

// checkManifestFields refuses a manifest.json field this host does not know,
// which loading leaves alone: most are misspelled.
func checkManifestFields(raw []byte) error {
	var m struct {
		manifestFields
		Network networkFields `json:"network"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	err := dec.Decode(&m)
	if err == nil {
		return nil
	}
	if field, ok := strings.CutPrefix(err.Error(), "json: unknown field "); ok {
		return fmt.Errorf("manifest.json 里有主程序不认识的字段 %s，请检查拼写（字段名用小驼峰，如 cardAspect、allowedHosts、apiVersion）", field)
	}
	return fmt.Errorf("manifest.json 格式不对：%w", err)
}

// checkPolicy checks the manifest's fixed choices and its network policy.
func (m Manifest) checkPolicy() (warnings []string, err error) {
	var errs []string
	if err := m.CheckHost(); err != nil {
		errs = append(errs, err.Error())
	}
	oneOf := func(field, value string, known ...string) {
		if value != "" && !slices.Contains(known, value) {
			errs = append(errs, fmt.Sprintf("%s 写的是 %q，可用的值是 %s", field, value, strings.Join(known, "、")))
		}
	}
	oneOf("group", strings.TrimSpace(m.Group), GroupShortVideo, GroupHongguo, GroupVideoCommunity, GroupVODDrama, GroupLiveHub, GroupReadListen)
	oneOf("layout", m.Layout, LayoutWaterfall, LayoutFeed, LayoutTimeline, LayoutVideo)
	oneOf("network.proxyPolicy", strings.ToLower(strings.TrimSpace(m.Network.ProxyPolicy)), "direct", "proxy", "system")
	for i, ch := range m.Channels {
		at := fmt.Sprintf("channels[%d]", i)
		oneOf(at+".kind", strings.TrimSpace(ch.Kind), "shelves", "grid", "short_feed", "calendar", "live")
		oneOf(at+".view", strings.ToLower(strings.TrimSpace(ch.View)), ChannelViewShelves, ChannelViewGrid, ChannelViewMasonry,
			ChannelViewStream, ChannelViewSplitReader, ChannelViewProfile, ChannelViewShortFeed)
	}
	if m.Timeline != nil {
		oneOf("timeline.exploreIcon", strings.TrimSpace(m.Timeline.ExploreIcon), "search", "compass")
		for i, st := range m.Timeline.ProfileStats {
			oneOf(fmt.Sprintf("timeline.profileStats[%d].value", i), strings.TrimSpace(st.Value), "fans", "follows", "posts", "liked")
		}
	}
	for _, name := range m.OptionalFeatures {
		if _, ok := findHostFeature(strings.TrimSpace(name)); !ok {
			errs = append(errs, fmt.Sprintf("optionalFeatures 里的 %q 不是主程序认识的能力", name))
		}
	}

	var hosts []string
	for _, h := range m.Network.AllowedHosts {
		if h = strings.TrimSpace(h); h == "" {
			continue
		}
		if strings.Contains(h, "/") {
			errs = append(errs, fmt.Sprintf("network.allowedHosts 里的 %q 只能写域名，不带协议和路径", h))
		}
		hosts = append(hosts, h)
	}
	if slices.Contains(hosts, "*") {
		warnings = append(warnings, "network.allowedHosts 含 *，脚本可以访问任何网站，请尽量列出具体域名")
	}
	allow := webapi.AllowHosts(hosts...)
	for _, f := range []struct{ field, value, effect string }{
		{"network.baseUrl", strings.TrimSpace(m.Network.BaseURL), "主程序只会额外放行这一个地址"},
		{"登录地址", m.EffectiveLoginURL(), "登录页能打开，但脚本请求这个域名会被拦下"},
	} {
		if f.value == "" {
			continue
		}
		u, err := url.Parse(f.value)
		if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
			errs = append(errs, fmt.Sprintf("%s %q 不是完整的 http(s) 地址", f.field, f.value))
			continue
		}
		if len(hosts) > 0 && allow(&http.Request{URL: u}) != nil {
			warnings = append(warnings, fmt.Sprintf("%s 的域名 %s 不在 network.allowedHosts 里，%s，请补上", f.field, u.Hostname(), f.effect))
		}
	}
	if len(errs) > 0 {
		return warnings, errors.New(strings.Join(errs, "；"))
	}
	return warnings, nil
}

// platformWarnings names what the manifest uses that some of the apps lack.
func (m Manifest) platformWarnings() []string {
	used := map[string]bool{
		FeaturePlayer:       m.Player != PlayerSpec{},
		FeatureChapterNotes: m.HasCapability(CapChapterNotes),
		FeatureWebSign:      m.Auth != nil && m.Auth.WebSign,
		FeatureHomePreload:  m.HomePreload,
		FeatureUISlots: slices.ContainsFunc(m.Channels, func(ch ChannelSpec) bool {
			return ch.View != "" || ch.ViewOptions != nil || ch.Icon != "" || ch.ActiveIcon != ""
		}),
	}
	for _, name := range m.OptionalFeatures {
		used[strings.TrimSpace(name)] = true
	}
	required := map[string]bool{}
	for _, name := range m.Requires {
		required[strings.TrimSpace(name)] = true
	}
	var out []string
	for _, f := range hostFeatures {
		if len(f.platforms) == len(allPlatforms) || !used[f.name] && !required[f.name] {
			continue
		}
		var without []string
		for _, p := range allPlatforms {
			if !slices.Contains(f.platforms, p) {
				without = append(without, p)
			}
		}
		w := fmt.Sprintf("%s（%s 起）只在%s可用，%s不支持：%s", f.name, f.since, platformLabels(f.platforms), platformLabels(without), f.fallback)
		if required[f.name] {
			w += "；它写在 requires 里，不支持的端会拒绝安装，能降级就改放 optionalFeatures"
		}
		out = append(out, w)
	}
	return out
}
