package plugin

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
)

var (
	awsIPv6MetadataAddr  = netip.MustParseAddr("fd00:ec2::254")
	alibabaMetadataAddr  = netip.MustParseAddr("100.100.100.200")
	ipv4BroadcastAddr    = netip.MustParseAddr("255.255.255.255")
	tailscaleCGNATPrefix = netip.MustParsePrefix("100.64.0.0/10")
	ipv6ULAPrefix        = netip.MustParsePrefix("fc00::/7")
)

// OriginAuthorizer is optionally implemented by plugin runtimes that manage
// user-authorized dynamic origins (Manifest.Network.AllowConfiguredOrigins).
type OriginAuthorizer interface {
	IsConfiguredOrigin(u *url.URL) bool
}

// IsMetadataOrBlockedAddr reports whether a belongs to the hard SSRF denylist:
// invalid, unspecified, link-local unicast (including 169.254.169.254 and
// fe80::/10), link-local multicast, multicast, AWS IPv6 metadata
// (fd00:ec2::254), Alibaba metadata (100.100.100.200), or IPv4 broadcast
// (255.255.255.255).
func IsMetadataOrBlockedAddr(a netip.Addr) bool {
	if !a.IsValid() {
		return true
	}
	a = a.Unmap()
	if a.IsUnspecified() || a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() || a.IsMulticast() {
		return true
	}
	nz := a.WithZone("")
	return nz == awsIPv6MetadataAddr || nz == alibabaMetadataAddr || nz == ipv4BroadcastAddr
}

// IsLANOrTailscaleHost reports whether host targets loopback, mDNS .local,
// RFC1918 private networks, IPv6 ULA (excluding AWS IPv6 metadata), or
// Tailscale CGNAT (excluding Alibaba metadata) so requests bypass overseas and
// system proxies automatically.
func IsLANOrTailscaleHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	h = strings.TrimPrefix(h, "[")
	h = strings.TrimSuffix(h, "]")
	h = strings.TrimSuffix(h, ".")
	if h == "" {
		return false
	}
	if h == "localhost" || strings.HasSuffix(h, ".localhost") || (len(h) > len(".local") && strings.HasSuffix(h, ".local")) {
		return true
	}
	a, err := netip.ParseAddr(h)
	if err != nil {
		return false
	}
	if IsMetadataOrBlockedAddr(a) {
		return false
	}
	a = a.Unmap()
	if a.IsLoopback() || a.IsPrivate() {
		return true
	}
	if a.Is4() && tailscaleCGNATPrefix.Contains(a) {
		return true
	}
	if a.Is6() && ipv6ULAPrefix.Contains(a.WithZone("")) {
		return true
	}
	return false
}

func normalizeOrigin(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", errors.New("plugin: empty origin")
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", fmt.Errorf("plugin: invalid origin %q: %w", raw, err)
	}
	return normalizeOriginURL(u)
}

func normalizeOriginURL(u *url.URL) (string, error) {
	if u == nil {
		return "", errors.New("plugin: nil url")
	}
	if u.User != nil {
		return "", errors.New("plugin: origin must not contain userinfo")
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("plugin: unsupported origin scheme %q", u.Scheme)
	}
	if strings.TrimSpace(u.Host) == "" {
		return "", errors.New("plugin: origin host is required")
	}
	rawHost := strings.ToLower(strings.TrimSpace(u.Hostname()))
	rawHost = strings.TrimSuffix(rawHost, ".")
	if rawHost == "" {
		return "", errors.New("plugin: origin hostname is empty")
	}
	port := strings.TrimSpace(u.Port())
	if port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return "", fmt.Errorf("plugin: invalid origin port %q", port)
		}
		port = strconv.Itoa(n)
		if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
			port = ""
		}
	}

	host := rawHost
	if ip, err := netip.ParseAddr(rawHost); err == nil {
		if IsMetadataOrBlockedAddr(ip) {
			return "", fmt.Errorf("plugin: origin address %s is blocked", ip.String())
		}
		if ip.Zone() != "" {
			return "", fmt.Errorf("plugin: origin address %s with zone is not allowed", ip.String())
		}
		host = ip.Unmap().String()
	} else if strings.ContainsAny(host, " \t\r\n/\\@") {
		return "", fmt.Errorf("plugin: invalid origin host %q", rawHost)
	}

	if port != "" {
		return scheme + "://" + net.JoinHostPort(host, port), nil
	}
	if strings.Contains(host, ":") {
		return scheme + "://[" + host + "]", nil
	}
	return scheme + "://" + host, nil
}

func normalizeOriginList(raw []string) ([]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	out := make([]string, 0, len(raw))
	seen := make(map[string]bool, len(raw))
	for _, item := range raw {
		norm, err := normalizeOrigin(item)
		if err != nil {
			return nil, err
		}
		if !seen[norm] {
			seen[norm] = true
			out = append(out, norm)
		}
	}
	return out, nil
}

func originsFileName(pluginID string) string {
	id := strings.TrimSpace(pluginID)
	if id == "" {
		return ""
	}
	return id + "-origins.json"
}

func readPersistedOrigins(profileDir, pluginID string) []string {
	dir := strings.TrimSpace(profileDir)
	file := originsFileName(pluginID)
	if dir == "" || file == "" {
		return nil
	}
	raw, err := os.ReadFile(filepath.Join(dir, file))
	if err != nil {
		return nil
	}
	var disk []string
	if json.Unmarshal(raw, &disk) != nil {
		return nil
	}
	out := make([]string, 0, len(disk))
	seen := make(map[string]bool, len(disk))
	for _, item := range disk {
		norm, err := normalizeOrigin(item)
		if err != nil || seen[norm] {
			continue
		}
		seen[norm] = true
		out = append(out, norm)
	}
	return out
}

// originStore manages user-authorized dynamic origins for a plugin instance.
// Committed origins persist at <ProfileDir>/<pluginId>-origins.json (0600);
// pending origins live strictly in memory for transactional test-and-save flows.
type originStore struct {
	mu         sync.Mutex
	pluginID   string
	fileName   string
	profileDir string
	loaded     bool
	committed  []string
	pending    []string
}

func newOriginStore(pluginID, profileDir string) *originStore {
	id := strings.TrimSpace(pluginID)
	return &originStore{
		pluginID:   id,
		fileName:   originsFileName(id),
		profileDir: strings.TrimSpace(profileDir),
	}
}

func (s *originStore) reconfigure(profileDir string) {
	if s == nil {
		return
	}
	newDir := strings.TrimSpace(profileDir)
	s.mu.Lock()
	if newDir != s.profileDir {
		s.profileDir = newDir
		s.loaded = false
		s.committed = nil
		s.pending = nil
	}
	s.mu.Unlock()
}

func (s *originStore) ensureLoadedLocked() {
	if s.loaded {
		return
	}
	s.loaded = true
	if s.profileDir == "" || s.fileName == "" {
		return
	}
	s.committed = readPersistedOrigins(s.profileDir, s.pluginID)
}

func (s *originStore) saveLocked() error {
	if s.profileDir == "" || s.fileName == "" {
		return nil
	}
	path := filepath.Join(s.profileDir, s.fileName)
	if len(s.committed) == 0 {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	raw, err := json.MarshalIndent(s.committed, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic0600(path, raw)
}

func (s *originStore) listCommitted() []string {
	if s == nil {
		return []string{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked()
	out := make([]string, len(s.committed))
	copy(out, s.committed)
	return out
}

func (s *originStore) setCommitted(raw []string) error {
	norm, err := normalizeOriginList(raw)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked()
	s.committed = norm
	return s.saveLocked()
}

func (s *originStore) setPending(raw []string) error {
	norm, err := normalizeOriginList(raw)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.pending = norm
	s.mu.Unlock()
	return nil
}

func (s *originStore) clearPending() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.pending = nil
	s.mu.Unlock()
}

func (s *originStore) contains(origin string) bool {
	if s == nil || origin == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked()
	return slices.Contains(s.committed, origin) || slices.Contains(s.pending, origin)
}

func (s *originStore) allowsURL(u *url.URL) bool {
	origin, err := normalizeOriginURL(u)
	if err != nil {
		return false
	}
	return s.contains(origin)
}

func (s *originStore) allowsRequest(req *http.Request) bool {
	if req == nil || req.URL == nil {
		return false
	}
	if !s.allowsURL(req.URL) {
		return false
	}
	if req.Host != "" && !strings.EqualFold(req.Host, req.URL.Host) {
		hostURL := &url.URL{Scheme: req.URL.Scheme, Host: req.Host}
		if !s.allowsURL(hostURL) {
			return false
		}
	}
	return true
}
