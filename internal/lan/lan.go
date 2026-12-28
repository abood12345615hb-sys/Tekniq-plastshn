// Package lan lists this device's local addresses. Android blocks the usual lookup,
// so there the app writes them to a file that is read here: one "192.168.1.5/24" per line,
// and "dns=192.168.1.1" for the name server.
package lan

import (
	"net"
	"os"
	"strings"
)

var File string

func Nets() []*net.IPNet {
	var out []*net.IPNet
	add := func(n *net.IPNet) {
		if ip := n.IP.To4(); ip != nil && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() {
			out = append(out, &net.IPNet{IP: ip, Mask: n.Mask})
		}
	}
	if File != "" {
		b, _ := os.ReadFile(File)
		for _, line := range strings.Fields(string(b)) {
			if ip, n, err := net.ParseCIDR(line); err == nil {
				add(&net.IPNet{IP: ip, Mask: n.Mask})
			}
		}
		return out
	}
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok {
			add(n)
		}
	}
	return out
}

func Broadcasts() []net.IP {
	out := []net.IP{net.IPv4bcast}
	for _, n := range Nets() {
		ip, mask := n.IP.To4(), n.Mask
		if len(mask) == 16 {
			mask = mask[12:]
		}
		if len(mask) != 4 {
			continue
		}
		b := make(net.IP, 4)
		for i := range b {
			b[i] = ip[i] | ^mask[i]
		}
		out = append(out, b)
	}
	return out
}

// DNS is the name server from File, or "" to use the system's own.
func DNS() string {
	b, _ := os.ReadFile(File)
	for _, line := range strings.Fields(string(b)) {
		if ip := net.ParseIP(strings.TrimPrefix(line, "dns=")); strings.HasPrefix(line, "dns=") && ip != nil {
			return ip.String()
		}
	}
	return ""
}
