package companion

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func startProbeResponder(t *testing.T, peer Peer) int {
	t.Helper()
	c, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	r := &responder{
		peer:  func() Peer { return peer },
		conns: []net.PacketConn{c},
	}
	r.wg.Add(1)
	go r.serveProbe(c)
	t.Cleanup(r.close)
	return c.LocalAddr().(*net.UDPAddr).Port
}

// Android denies apps net.Interfaces (#306); the ioctl listing must name the
// same interfaces and IPv4 addresses where both work.
func TestIfconfListsWhatNetInterfacesDoes(t *testing.T) {
	got, err := ifconfIfaces()
	if errors.Is(err, errors.ErrUnsupported) {
		t.Skip("Linux and Android only")
	}
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{}
	all, _ := net.Interfaces()
	for _, iface := range all {
		addrs, _ := iface.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil {
				want[fmt.Sprintf("%s %s index=%d up=%v", iface.Name, n, iface.Index, iface.Flags&net.FlagUp != 0)] = true
			}
		}
	}
	for _, iface := range got {
		for _, a := range iface.IPv4 {
			line := fmt.Sprintf("%s %s index=%d up=%v", iface.Name, a, iface.Index, iface.Flags&net.FlagUp != 0)
			if !want[line] {
				t.Errorf("ifconf %q not in net.Interfaces %v", line, want)
			}
			delete(want, line)
		}
	}
	for line := range want {
		t.Errorf("net.Interfaces %q missing from ifconf", line)
	}
}

func TestDiscoveryWithoutNetlink(t *testing.T) {
	denied := func() ([]net.Interface, error) { return nil, syscall.EACCES }
	wlan := LANInterface{
		Interface: net.Interface{Name: "wlan0", Index: 7, Flags: net.FlagUp | net.FlagBroadcast | net.FlagMulticast},
		IPv4:      []*net.IPNet{{IP: net.ParseIP("192.168.31.42"), Mask: net.CIDRMask(25, 32)}},
	}
	for _, tc := range []struct {
		name                          string
		iface                         []LANInterface
		route, broadcast, first, last string
		count                         int
	}{
		{"ioctl", []LANInterface{wlan}, "10.0.0.3", "192.168.31.127", "192.168.31.1", "192.168.31.126", 125},
		{"route only", nil, "192.168.1.9", "192.168.1.255", "192.168.1.1", "192.168.1.254", 253},
		{"public route", nil, "203.0.113.9", "", "", "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ioctl := func() ([]LANInterface, error) {
				if tc.iface == nil {
					return nil, syscall.EACCES
				}
				return tc.iface, nil
			}
			ifs := localInterfaces(denied, ioctl, func() net.IP { return net.ParseIP(tc.route) })
			b, targets := broadcastAddrs(ifs), lanUnicastTargets(ifs)
			if len(targets) != tc.count || len(b) == 0 || !b[0].Equal(net.IPv4bcast) {
				t.Fatalf("broadcasts %v, %d targets", b, len(targets))
			}
			if tc.count == 0 {
				if len(b) != 1 {
					t.Errorf("public directed broadcast: %v", b)
				}
				return
			}
			if len(b) != 2 || b[1].String() != tc.broadcast || targets[0].String() != tc.first || targets[len(targets)-1].String() != tc.last {
				t.Fatalf("broadcasts %v, target range %v to %v", b, targets[0], targets[len(targets)-1])
			}
			if tc.iface != nil {
				if m := multicastInterfaces(ifs); len(m) != 1 || m[0].Index != 7 {
					t.Errorf("multicast: %v", m)
				}
			}
		})
	}
}

func TestDiscoveryStaysOnLoopback(t *testing.T) {
	c, err := listenProbeUDP()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if addr := c.LocalAddr().(*net.UDPAddr); addr.IP.String() != "127.0.0.1" {
		t.Fatalf("test UDP probe bound to %s, want IPv4 loopback", addr)
	}
	if peers, err := Discover(t.Context(), time.Second); err != nil || len(peers) != 0 {
		t.Fatalf("unexpected LAN discovery: %v, %v", peers, err)
	}
}

func TestProbeHostUnicast(t *testing.T) {
	want := Peer{ID: "desk-1", Name: "书房 PC", Version: Version, Port: 54321}
	probePort := startProbeResponder(t, want)

	got, err := probeHostPort(context.Background(), "127.0.0.1", probePort, time.Second)
	if err != nil {
		t.Fatalf("probeHostPort: %v", err)
	}
	if got.ID != want.ID || got.Name != want.Name || got.Port != want.Port || got.Host != "127.0.0.1" {
		t.Fatalf("got %+v, want %+v on 127.0.0.1", got, want)
	}

	// Unreachable port times out with ErrProbeTimeout.
	unused, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	deadPort := unused.LocalAddr().(*net.UDPAddr).Port
	unused.Close()

	_, err = probeHostPort(context.Background(), "127.0.0.1", deadPort, 150*time.Millisecond)
	if !errors.Is(err, ErrProbeTimeout) {
		t.Fatalf("unreachable probe err = %v, want ErrProbeTimeout", err)
	}
}

func TestDiscoverFallsBackToUnicastWhenBroadcastBlocked(t *testing.T) {
	want := Peer{ID: "desk-5g", Name: "客厅 5G 电脑", Version: Version, Port: 51234}
	probePort := startProbeResponder(t, want)

	var unicastCalls atomic.Int32
	peers, err := discoverWith(
		context.Background(),
		450*time.Millisecond,
		probePort,
		nil, // broadcast dropped by 5G Wi-Fi router
		func() []net.IP {
			unicastCalls.Add(1)
			return []net.IP{net.IPv4(127, 0, 0, 1)}
		},
		false, // mDNS dropped as well
	)
	if err != nil {
		t.Fatalf("discoverWith: %v", err)
	}
	if unicastCalls.Load() == 0 {
		t.Fatal("expected unicast fallback to run when broadcast gets no reply")
	}
	if len(peers) != 1 || peers[0].ID != want.ID || peers[0].Port != want.Port {
		t.Fatalf("peers = %+v, want %+v", peers, want)
	}

	// When broadcast succeeds immediately, unicast fallback must stay idle.
	var fallbackAfterBroadcast atomic.Int32
	peers, err = discoverWith(
		context.Background(),
		350*time.Millisecond,
		probePort,
		[]net.IP{net.IPv4(127, 0, 0, 1)},
		func() []net.IP {
			fallbackAfterBroadcast.Add(1)
			return []net.IP{net.IPv4(127, 0, 0, 1)}
		},
		false,
	)
	if err != nil {
		t.Fatalf("discoverWith broadcast: %v", err)
	}
	if len(peers) != 1 || peers[0].ID != want.ID {
		t.Fatalf("broadcast peers = %+v, want %+v", peers, want)
	}
	if fallbackAfterBroadcast.Load() != 0 {
		t.Fatalf("unicast fallback ran %d times even though broadcast succeeded", fallbackAfterBroadcast.Load())
	}
}

func TestSubnetUnicastTargetsAndRankLANIPs(t *testing.T) {
	mustCIDR := func(s string) *net.IPNet {
		ip, ipNet, err := net.ParseCIDR(s)
		if err != nil {
			t.Fatal(err)
		}
		ipNet.IP = ip
		return ipNet
	}

	nets := []*net.IPNet{
		mustCIDR("127.0.0.1/8"),      // loopback: ignored
		mustCIDR("169.254.10.2/16"),  // link-local: ignored
		mustCIDR("8.8.8.8/24"),       // public: ignored
		mustCIDR("10.0.0.5/16"),      // broader than /24: ignored
		mustCIDR("172.18.0.1/24"),    // 3rd priority
		mustCIDR("10.20.30.4/24"),    // 2nd priority
		mustCIDR("192.168.31.88/24"), // 1st priority
		mustCIDR("192.168.31.99/24"), // duplicate subnet: deduplicated
	}
	targets := subnetUnicastTargets(nets, maxUnicastSubnets)
	// 2 subnets (/24 each) -> (254 - 1 self) * 2 = 506 targets.
	if len(targets) != 506 {
		t.Fatalf("len(targets) = %d, want 506", len(targets))
	}
	has := map[string]bool{}
	for _, ip := range targets {
		has[ip.String()] = true
	}
	if !has["192.168.31.1"] || !has["192.168.31.254"] || has["192.168.31.88"] || has["192.168.31.0"] || has["192.168.31.255"] {
		t.Fatalf("unexpected 192.168.31.0/24 targets")
	}
	if !has["10.20.30.1"] || has["10.20.30.4"] {
		t.Fatalf("expected 10.20.30.0/24 as second subnet")
	}
	if has["172.18.0.2"] {
		t.Fatalf("3rd subnet should be capped by maxUnicastSubnets=%d", maxUnicastSubnets)
	}

	ranked := rankLANIPs([]net.IP{
		net.ParseIP("169.254.1.2"),
		net.ParseIP("127.0.0.1"),
		net.ParseIP("172.24.0.1"),
		net.ParseIP("10.0.0.9"),
		net.ParseIP("192.168.31.88"),
		net.ParseIP("192.168.31.88"),
		net.ParseIP("1.1.1.1"),
	})
	wantRanked := []string{"192.168.31.88", "10.0.0.9", "172.24.0.1"}
	if len(ranked) != len(wantRanked) {
		t.Fatalf("ranked = %v, want %v", ranked, wantRanked)
	}
	for i := range wantRanked {
		if ranked[i] != wantRanked[i] {
			t.Fatalf("ranked = %v, want %v", ranked, wantRanked)
		}
	}
}

func TestVirtualInterfaceClassificationAndMultiNICRanking(t *testing.T) {
	virtualNames := []string{
		"docker0", "br-a1b2c3d4e5f6", "veth9f8e7d", "cni0", "flannel.1",
		"virbr0", "vboxnet0", "vmnet8", "podman0", "kube-ipvs0",
		"cali1234", "zt3j9abc", "tailscale0", "wg0", "tun0", "tap0",
		"utun3", "bridge100",
	}
	for _, name := range virtualNames {
		if !isVirtualInterfaceName(name) {
			t.Errorf("isVirtualInterfaceName(%q) = false, want true", name)
		}
	}

	physicalNames := []string{
		"eth0", "en0", "eno1", "enp3s0", "ens18", "wlan0", "wlp2s0", "bond0",
	}
	for _, name := range physicalNames {
		if isVirtualInterfaceName(name) {
			t.Errorf("isVirtualInterfaceName(%q) = true, want false", name)
		}
	}

	details := rankLANAddrDetails([]LANAddr{
		{Addr: "172.17.0.1", Interface: "docker0"},
		{Addr: "172.18.0.1", Interface: "br-1234567890ab"},
		{Addr: "192.168.122.1", Interface: "virbr0"},
		{Addr: "192.168.99.1", Interface: "veth0a1b2c"},
		{Addr: "10.0.0.50", Interface: "en0"},
		{Addr: "192.168.1.10", Interface: "eth0"},
		{Addr: "192.168.1.10", Interface: "br-dup"}, // duplicate IP on virtual NIC ignored
		{Addr: "127.0.0.1", Interface: "lo"},        // loopback ignored
		{Addr: "8.8.8.8", Interface: "eth1"},        // public IP ignored
	})

	if len(details) != 6 {
		t.Fatalf("len(details) = %d, want 6: %+v", len(details), details)
	}
	// Physical NICs come first (192.168 before 10.x), then virtual NICs.
	if details[0].Addr != "192.168.1.10" || details[0].Interface != "eth0" || details[0].Virtual {
		t.Fatalf("details[0] = %+v, want physical eth0 192.168.1.10", details[0])
	}
	if details[1].Addr != "10.0.0.50" || details[1].Interface != "en0" || details[1].Virtual {
		t.Fatalf("details[1] = %+v, want physical en0 10.0.0.50", details[1])
	}
	for i := 2; i < len(details); i++ {
		if !details[i].Virtual {
			t.Fatalf("details[%d] = %+v, want virtual=true", i, details[i])
		}
	}

	// selectLANAddrs returns physical-only when physical NICs exist.
	gotPhys := selectLANAddrs(details)
	wantPhys := []string{"192.168.1.10", "10.0.0.50"}
	if len(gotPhys) != len(wantPhys) || gotPhys[0] != wantPhys[0] || gotPhys[1] != wantPhys[1] {
		t.Fatalf("selectLANAddrs(mixed) = %v, want %v", gotPhys, wantPhys)
	}

	// When only virtual NICs exist (e.g. Docker bridge container), fallback to virtual.
	onlyVirt := rankLANAddrDetails([]LANAddr{
		{Addr: "172.17.0.2", Interface: "docker0"},
		{Addr: "192.168.100.2", Interface: "br-9876"},
	})
	gotVirt := selectLANAddrs(onlyVirt)
	wantVirt := []string{"192.168.100.2", "172.17.0.2"}
	if len(gotVirt) != len(wantVirt) || gotVirt[0] != wantVirt[0] || gotVirt[1] != wantVirt[1] {
		t.Fatalf("selectLANAddrs(virtual-only) = %v, want %v", gotVirt, wantVirt)
	}
}
