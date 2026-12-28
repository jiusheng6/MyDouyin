package companion

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

var mdnsGroup = &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353}

const (
	serviceDomain        = ServiceType + ".local."
	unicastFallbackDelay = 350 * time.Millisecond
	maxUnicastSubnets    = 2
)

// ErrProbeTimeout is returned when a direct UDP discovery probe gets no reply.
var ErrProbeTimeout = errors.New("probe timed out")

// responder answers discovery for a desktop: mDNS PTR queries for the
// service, and broadcast or unicast probes on DiscoveryPort.
type responder struct {
	peer  func() Peer // the desktop as found, with the address facing the asker set by the responder
	conns []net.PacketConn
	wg    sync.WaitGroup
}

func startResponder(peer func() Peer) *responder {
	if testing.Testing() {
		return nil // Loopback tests start their own probe responder on a private port.
	}
	r := &responder{peer: peer}
	mdnsBound := 0
	for _, ifc := range multicastInterfaces(LocalInterfaces()) {
		ifc := ifc
		if c, err := net.ListenMulticastUDP("udp4", &ifc, mdnsGroup); err == nil {
			r.conns = append(r.conns, c)
			r.wg.Add(1)
			go r.serveMDNS(c)
			mdnsBound++
		}
	}
	if mdnsBound == 0 {
		if c, err := net.ListenMulticastUDP("udp4", nil, mdnsGroup); err == nil {
			r.conns = append(r.conns, c)
			r.wg.Add(1)
			go r.serveMDNS(c)
		}
	}
	if c, err := net.ListenPacket("udp4", ":"+strconv.Itoa(DiscoveryPort)); err == nil {
		r.conns = append(r.conns, c)
		r.wg.Add(1)
		go r.serveProbe(c)
	}
	return r
}

func multicastInterfaces(ifs []LANInterface) []net.Interface {
	var out []net.Interface
	for _, ifc := range ifs {
		if ifc.Flags&net.FlagMulticast != 0 && ifc.Index > 0 {
			out = append(out, ifc.Interface)
		}
	}
	return out
}

func (r *responder) close() {
	for _, c := range r.conns {
		c.Close()
	}
	r.wg.Wait()
}

func (r *responder) serveProbe(c net.PacketConn) {
	defer r.wg.Done()
	buf := make([]byte, 512)
	for {
		n, from, err := c.ReadFrom(buf)
		if err != nil {
			return
		}
		if strings.TrimSpace(string(buf[:n])) != probeMessage {
			continue
		}
		p := r.peer()
		p.Host = localIPFacing(from)
		b, _ := json.Marshal(p)
		_, _ = c.WriteTo(b, from)
	}
}

func (r *responder) serveMDNS(c *net.UDPConn) {
	defer r.wg.Done()
	buf := make([]byte, 9000)
	for {
		n, from, err := c.ReadFromUDP(buf)
		if err != nil {
			return
		}
		var m dnsmessage.Message
		if m.Unpack(buf[:n]) != nil || m.Header.Response {
			continue
		}
		asked := false
		for _, q := range m.Questions {
			if strings.EqualFold(q.Name.String(), serviceDomain) && (q.Type == dnsmessage.TypePTR || q.Type == dnsmessage.TypeALL) {
				asked = true
			}
		}
		if !asked {
			continue
		}
		p := r.peer()
		p.Host = localIPFacing(from)
		resp, err := mdnsAnswer(m.Header.ID, p)
		if err != nil {
			continue
		}
		// A querier on another port than 5353 is a one-shot (legacy
		// unicast) query: it is answered to its own address, which needs
		// no multicast lock on the TV's side.
		to := mdnsGroup
		if from.Port != 5353 {
			to = from
		}
		_, _ = c.WriteToUDP(resp, to)
	}
}

// mdnsAnswer is the PTR, SRV, TXT and A records of p.
func mdnsAnswer(id uint16, p Peer) ([]byte, error) {
	label := strings.NewReplacer(".", "-", " ", "-").Replace(p.Name)
	if label == "" {
		label = "MyDouyin"
	}
	inst, err := dnsmessage.NewName(label + "." + serviceDomain)
	if err != nil {
		return nil, err
	}
	svc := dnsmessage.MustNewName(serviceDomain)
	host := dnsmessage.MustNewName("mydouyin-" + p.ID + ".local.")
	ip := net.ParseIP(p.Host).To4()
	if ip == nil {
		ip = net.IPv4zero.To4()
	}
	hdr := func(name dnsmessage.Name, t dnsmessage.Type) dnsmessage.ResourceHeader {
		return dnsmessage.ResourceHeader{Name: name, Type: t, Class: dnsmessage.ClassINET, TTL: 120}
	}
	msg := dnsmessage.Message{
		Header: dnsmessage.Header{ID: id, Response: true, Authoritative: true},
		Answers: []dnsmessage.Resource{
			{Header: hdr(svc, dnsmessage.TypePTR), Body: &dnsmessage.PTRResource{PTR: inst}},
		},
		Additionals: []dnsmessage.Resource{
			{Header: hdr(inst, dnsmessage.TypeSRV), Body: &dnsmessage.SRVResource{Port: uint16(p.Port), Target: host}},
			{Header: hdr(inst, dnsmessage.TypeTXT), Body: &dnsmessage.TXTResource{TXT: []string{"id=" + p.ID, "name=" + p.Name, "ver=" + p.Version}}},
			{Header: hdr(host, dnsmessage.TypeA), Body: &dnsmessage.AResource{A: [4]byte(ip)}},
		},
	}
	return msg.Pack()
}

// parseMDNS reads a peer from an mDNS answer, or ok false.
func parseMDNS(b []byte, from *net.UDPAddr) (Peer, bool) {
	var m dnsmessage.Message
	if m.Unpack(b) != nil || !m.Header.Response {
		return Peer{}, false
	}
	var p Peer
	for _, rr := range append(m.Answers, m.Additionals...) {
		switch body := rr.Body.(type) {
		case *dnsmessage.SRVResource:
			p.Port = int(body.Port)
		case *dnsmessage.TXTResource:
			for _, kv := range body.TXT {
				k, v, _ := strings.Cut(kv, "=")
				switch k {
				case "id":
					p.ID = v
				case "name":
					p.Name = v
				case "ver":
					p.Version = v
				}
			}
		case *dnsmessage.AResource:
			if ip := net.IP(body.A[:]); !ip.IsUnspecified() {
				p.Host = ip.String()
			}
		}
	}
	if p.Host == "" && from != nil {
		p.Host = from.IP.String()
	}
	return p, p.ID != "" && p.Port != 0
}

// Discover looks for desktops for wait: an mDNS query and a broadcast
// probe, falling back to a private /24 unicast sweep when multicast and
// broadcast get no reply (such as 5 GHz Wi-Fi routers isolating L2 broadcasts).
func Discover(ctx context.Context, wait time.Duration) ([]Peer, error) {
	if testing.Testing() {
		return []Peer{}, nil
	}
	ifs := LocalInterfaces()
	return discoverWith(ctx, wait, DiscoveryPort, broadcastAddrs(ifs), func() []net.IP { return UnicastTargets(ifs) }, true)
}

func listenProbeUDP() (*net.UDPConn, error) {
	addr := &net.UDPAddr{}
	if testing.Testing() {
		addr.IP = net.IPv4(127, 0, 0, 1)
	}
	return net.ListenUDP("udp4", addr)
}

func discoverWith(ctx context.Context, wait time.Duration, probePort int, bcasts []net.IP, unicastTargets func() []net.IP, sendMDNS bool) ([]Peer, error) {
	c, err := listenProbeUDP()
	if err != nil {
		return nil, err
	}
	defer c.Close()
	stopRead := context.AfterFunc(ctx, func() { _ = c.SetReadDeadline(time.Now()) })
	defer stopRead()

	q := dnsmessage.Message{Questions: []dnsmessage.Question{{
		Name: dnsmessage.MustNewName(serviceDomain), Type: dnsmessage.TypePTR, Class: dnsmessage.ClassINET,
	}}}
	query, _ := q.Pack()
	probe := func(ip net.IP) {
		if !testing.Testing() || ip.IsLoopback() {
			_, _ = c.WriteToUDP([]byte(probeMessage), &net.UDPAddr{IP: ip, Port: probePort})
		}
	}
	send := func() {
		if sendMDNS && !testing.Testing() {
			_, _ = c.WriteToUDP(query, mdnsGroup)
		}
		for _, b := range bcasts {
			probe(b)
		}
	}
	send()

	start := time.Now()
	deadline := start.Add(wait)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	fallbackDelay := unicastFallbackDelay
	if half := wait / 3; half > 0 && half < fallbackDelay {
		fallbackDelay = half
	}
	fallbackAt := start.Add(fallbackDelay)

	found := map[string]Peer{}
	buf := make([]byte, 9000)
	resent := false
	unicastSent := false
	var cachedTargets []net.IP
	sendUnicast := func() {
		if unicastTargets == nil {
			return
		}
		if cachedTargets == nil {
			cachedTargets = unicastTargets()
		}
		for _, ip := range cachedTargets {
			if ctx.Err() != nil {
				return
			}
			probe(ip)
		}
	}

	for time.Now().Before(deadline) && ctx.Err() == nil {
		now := time.Now()
		if len(found) == 0 && !unicastSent && !now.Before(fallbackAt) {
			unicastSent = true
			sendUnicast()
		}
		step := now.Add(100 * time.Millisecond)
		if step.After(deadline) {
			step = deadline
		}
		_ = c.SetReadDeadline(step)
		n, from, err := c.ReadFromUDP(buf)
		if err != nil {
			if !resent && time.Until(deadline) < wait/2 {
				send() // one more round for a lost packet
				if len(found) == 0 && unicastSent {
					sendUnicast()
				}
				resent = true
			}
			continue
		}
		var p Peer
		if json.Unmarshal(buf[:n], &p) == nil && p.ID != "" && p.Port > 0 {
			if p.Host == "" {
				p.Host = from.IP.String()
			}
		} else if mp, ok := parseMDNS(buf[:n], from); ok {
			p = mp
		} else {
			continue
		}
		found[p.ID] = p
	}
	out := make([]Peer, 0, len(found))
	for _, p := range found {
		out = append(out, p)
	}
	return out, nil
}

// ProbeHost sends a unicast UDP discovery probe to host:DiscoveryPort and
// returns the desktop Peer advertising its live HTTP port.
func ProbeHost(ctx context.Context, host string, wait time.Duration) (Peer, error) {
	return probeHostPort(ctx, host, DiscoveryPort, wait)
}

func probeHostPort(ctx context.Context, host string, port int, wait time.Duration) (Peer, error) {
	host = strings.TrimSpace(host)
	if host == "" {
		return Peer{}, errors.New("empty host")
	}
	if wait <= 0 {
		wait = 2 * time.Second
	}
	ip4 := net.ParseIP(host).To4()
	if testing.Testing() {
		if strings.EqualFold(host, "localhost") {
			ip4 = net.IPv4(127, 0, 0, 1)
		}
		if !ip4.IsLoopback() {
			return Peer{}, ErrProbeTimeout
		}
	}
	if ip4 == nil {
		ips, err := net.DefaultResolver.LookupIP(ctx, "ip4", host)
		if err != nil {
			return Peer{}, fmt.Errorf("resolve %s: %w", host, err)
		}
		for _, ip := range ips {
			if v4 := ip.To4(); v4 != nil {
				ip4 = v4
				break
			}
		}
		if ip4 == nil {
			return Peer{}, fmt.Errorf("no IPv4 address for %s", host)
		}
	}

	c, err := listenProbeUDP()
	if err != nil {
		return Peer{}, err
	}
	defer c.Close()
	stopRead := context.AfterFunc(ctx, func() { _ = c.SetReadDeadline(time.Now()) })
	defer stopRead()

	target := &net.UDPAddr{IP: ip4, Port: port}
	deadline := time.Now().Add(wait)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	if _, err := c.WriteToUDP([]byte(probeMessage), target); err != nil {
		return Peer{}, err
	}
	lastSent := time.Now()
	buf := make([]byte, 2048)

	for time.Now().Before(deadline) && ctx.Err() == nil {
		now := time.Now()
		if now.Sub(lastSent) >= 400*time.Millisecond {
			if _, err := c.WriteToUDP([]byte(probeMessage), target); err != nil {
				return Peer{}, err
			}
			lastSent = now
		}
		step := now.Add(200 * time.Millisecond)
		if step.After(deadline) {
			step = deadline
		}
		_ = c.SetReadDeadline(step)
		n, from, err := c.ReadFromUDP(buf)
		if err != nil {
			if errors.Is(err, os.ErrDeadlineExceeded) {
				continue
			}
			return Peer{}, err
		}
		if from == nil || (!from.IP.Equal(ip4) && !(ip4.IsLoopback() && from.IP.IsLoopback())) {
			continue
		}
		var p Peer
		if json.Unmarshal(buf[:n], &p) != nil || p.Port <= 0 {
			continue
		}
		if p.Host == "" {
			p.Host = ip4.String()
		}
		return p, nil
	}
	if ctx.Err() != nil {
		return Peer{}, ctx.Err()
	}
	return Peer{}, ErrProbeTimeout
}

// LANAddr describes one private IPv4 address bound on a local network interface.
type LANAddr struct {
	Addr      string `json:"addr"`
	Interface string `json:"interface"`
	Virtual   bool   `json:"virtual,omitempty"`
}

// LocalLANAddrDetails returns this machine's non-loopback, non-link-local
// private IPv4 addresses with interface metadata, sorting physical LAN
// interfaces before virtual/container/bridge interfaces and common home LAN
// ranges (192.168.x.x) first within each group.
func LocalLANAddrDetails() []LANAddr {
	var entries []LANAddr
	for _, ifc := range LocalInterfaces() {
		virt := isVirtualInterfaceName(ifc.Name)
		for _, n := range ifc.IPv4 {
			if ip4 := n.IP.To4(); isLANIPv4(ip4) {
				entries = append(entries, LANAddr{
					Addr:      ip4.String(),
					Interface: ifc.Name,
					Virtual:   virt,
				})
			}
		}
	}
	return rankLANAddrDetails(entries)
}

// LocalLANAddrs returns this machine's non-loopback, non-link-local private
// IPv4 addresses sorted with physical LAN interfaces and common home LAN ranges
// (192.168.x.x) first. When at least one physical LAN address exists, virtual
// container/bridge interfaces are omitted; otherwise virtual addresses are
// returned as a fallback.
func LocalLANAddrs() []string {
	return selectLANAddrs(LocalLANAddrDetails())
}

func selectLANAddrs(details []LANAddr) []string {
	if len(details) == 0 {
		return nil
	}
	physical := make([]string, 0, len(details))
	all := make([]string, 0, len(details))
	for _, d := range details {
		if d.Addr == "" {
			continue
		}
		all = append(all, d.Addr)
		if !d.Virtual {
			physical = append(physical, d.Addr)
		}
	}
	if len(physical) > 0 {
		return physical
	}
	return all
}

var virtualInterfacePrefixes = []string{
	"docker",
	"br-",
	"veth",
	"cni",
	"flannel",
	"virbr",
	"vboxnet",
	"vmnet",
	"podman",
	"kube",
	"cali",
	"zt",
	"tailscale",
	"wg",
	"tun",
	"tap",
	"utun",
	"bridge",
	"cilium",
	"weave",
	"lxcbr",
	"lxdbr",
	"incusbr",
	"vxlan",
	"dummy",
	"awdl",
	"llw",
	"anpi",
}

func isVirtualInterfaceName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" || lower == "lo" {
		return true
	}
	for _, p := range virtualInterfacePrefixes {
		if strings.HasPrefix(lower, p) {
			return true
		}
	}
	return false
}

func physicalInterfacePriority(name string) int {
	lower := strings.ToLower(strings.TrimSpace(name))
	for _, p := range []string{"eth", "eno", "enp", "ens", "en", "wlan", "wl", "bond", "em", "team"} {
		if strings.HasPrefix(lower, p) {
			return 0
		}
	}
	return 1
}

func rankLANAddrDetails(entries []LANAddr) []LANAddr {
	type item struct {
		detail LANAddr
		ip4    net.IP
	}
	byAddr := make(map[string]item, len(entries))
	for _, e := range entries {
		ip4 := net.ParseIP(strings.TrimSpace(e.Addr)).To4()
		if !isLANIPv4(ip4) {
			continue
		}
		addr := ip4.String()
		name := strings.TrimSpace(e.Interface)
		virt := e.Virtual || isVirtualInterfaceName(name)
		cand := item{
			detail: LANAddr{
				Addr:      addr,
				Interface: name,
				Virtual:   virt,
			},
			ip4: ip4,
		}
		if prev, exists := byAddr[addr]; exists {
			// Prefer physical over virtual when the same IP appears twice.
			if prev.detail.Virtual && !cand.detail.Virtual {
				byAddr[addr] = cand
			}
			continue
		}
		byAddr[addr] = cand
	}
	list := make([]item, 0, len(byAddr))
	for _, it := range byAddr {
		list = append(list, it)
	}
	sort.Slice(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if a.detail.Virtual != b.detail.Virtual {
			return !a.detail.Virtual
		}
		if !a.detail.Virtual {
			if pa, pb := physicalInterfacePriority(a.detail.Interface), physicalInterfacePriority(b.detail.Interface); pa != pb {
				return pa < pb
			}
		}
		if pi, pj := lanIPPriority(a.ip4), lanIPPriority(b.ip4); pi != pj {
			return pi < pj
		}
		if a.detail.Addr != b.detail.Addr {
			return a.detail.Addr < b.detail.Addr
		}
		return a.detail.Interface < b.detail.Interface
	})
	out := make([]LANAddr, len(list))
	for i, it := range list {
		out[i] = it.detail
	}
	return out
}

func isLANIPv4(ip net.IP) bool {
	ip4 := ip.To4()
	return ip4 != nil && !ip4.IsLoopback() && !ip4.IsLinkLocalUnicast() && ip4.IsPrivate()
}

func lanIPPriority(ip4 net.IP) int {
	switch {
	case ip4[0] == 192 && ip4[1] == 168:
		return 0
	case ip4[0] == 10:
		return 1
	default:
		return 2
	}
}

func rankLANIPs(ips []net.IP) []string {
	seen := map[string]struct{}{}
	unique := make([]net.IP, 0, len(ips))
	for _, ip := range ips {
		ip4 := ip.To4()
		if !isLANIPv4(ip4) {
			continue
		}
		s := ip4.String()
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		unique = append(unique, ip4)
	}
	sort.Slice(unique, func(i, j int) bool {
		pi, pj := lanIPPriority(unique[i]), lanIPPriority(unique[j])
		if pi != pj {
			return pi < pj
		}
		return unique[i].String() < unique[j].String()
	})
	out := make([]string, len(unique))
	for i, ip := range unique {
		out[i] = ip.String()
	}
	return out
}

// UnicastTargets are the other hosts of the LAN's /24s, for a sweep where
// multicast and broadcast do not go through.
func UnicastTargets(ifs []LANInterface) []net.IP {
	var nets []*net.IPNet
	for _, ifc := range ifs {
		nets = append(nets, ifc.IPv4...)
	}
	return subnetUnicastTargets(nets, maxUnicastSubnets)
}

func subnetUnicastTargets(nets []*net.IPNet, maxSubnets int) []net.IP {
	if maxSubnets <= 0 {
		return nil
	}
	type cand struct {
		ip4   net.IP
		mask  net.IPMask
		base  uint32
		bcast uint32
	}
	var cands []cand
	for _, n := range nets {
		if n == nil {
			continue
		}
		ip4 := n.IP.To4()
		if !isLANIPv4(ip4) {
			continue
		}
		ones, bits := n.Mask.Size()
		if bits != 32 || ones < 24 || ones >= 32 {
			continue
		}
		mask := n.Mask
		if len(mask) == 16 {
			mask = mask[12:]
		}
		m32 := binary.BigEndian.Uint32(mask)
		ip32 := binary.BigEndian.Uint32(ip4)
		base := ip32 & m32
		bcast := base | ^m32
		cands = append(cands, cand{ip4: ip4, mask: mask, base: base, bcast: bcast})
	}
	sort.Slice(cands, func(i, j int) bool {
		pi, pj := lanIPPriority(cands[i].ip4), lanIPPriority(cands[j].ip4)
		if pi != pj {
			return pi < pj
		}
		return cands[i].base < cands[j].base
	})

	type subnetKey struct{ base, bcast uint32 }
	seenSubnet := map[subnetKey]struct{}{}
	var out []net.IP
	subnets := 0
	for _, c := range cands {
		key := subnetKey{base: c.base, bcast: c.bcast}
		if _, dup := seenSubnet[key]; dup {
			continue
		}
		seenSubnet[key] = struct{}{}
		self := binary.BigEndian.Uint32(c.ip4)
		for cur := c.base + 1; cur < c.bcast; cur++ {
			if cur == self {
				continue
			}
			ip := make(net.IP, 4)
			binary.BigEndian.PutUint32(ip, cur)
			out = append(out, ip)
		}
		subnets++
		if subnets >= maxSubnets {
			break
		}
	}
	return out
}

// broadcastAddrs is the limited broadcast and each IPv4 interface's
// directed broadcast.
func broadcastAddrs(ifs []LANInterface) []net.IP {
	out := []net.IP{net.IPv4bcast}
	for _, ifc := range ifs {
		if ifc.Flags&net.FlagBroadcast == 0 {
			continue
		}
		for _, n := range ifc.IPv4 {
			if !n.IP.IsGlobalUnicast() {
				continue
			}
			ip, mask := n.IP.To4(), n.Mask
			if len(mask) == 16 {
				mask = mask[12:]
			}
			b := make(net.IP, 4)
			for i := range b {
				b[i] = ip[i] | ^mask[i]
			}
			out = append(out, b)
		}
	}
	return out
}

// localIPFacing is this machine's address on the route to from.
func localIPFacing(from net.Addr) string {
	ua, ok := from.(*net.UDPAddr)
	if !ok {
		return ""
	}
	c, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: ua.IP, Port: 9})
	if err != nil {
		return ""
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).IP.String()
}
