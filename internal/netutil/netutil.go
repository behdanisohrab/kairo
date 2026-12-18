// Package netutil holds small helpers for working with network addresses.
package netutil

import "net"

var blockedTargetNets []*net.IPNet

func init() {
	prefixes := []string{
		"0.0.0.0/8",          // Current network (RFC 1122)
		"10.0.0.0/8",         // Private-use networks (RFC 1918)
		"100.64.0.0/10",      // Shared Address Space / CGNAT (RFC 6598)
		"127.0.0.0/8",        // Loopback (RFC 1122)
		"169.254.0.0/16",     // Link-Local + Cloud Metadata (AWS/GCP/DO/Hetzner)
		"172.16.0.0/12",      // Private-use networks (RFC 1918)
		"192.0.0.0/24",       // IETF Protocol Assignments
		"192.0.2.0/24",       // TEST-NET-1 (RFC 5737)
		"192.168.0.0/16",     // Private-use networks (RFC 1918)
		"198.18.0.0/15",      // Benchmarking (RFC 2544)
		"198.51.100.0/24",    // TEST-NET-2 (RFC 5737)
		"203.0.113.0/24",     // TEST-NET-3 (RFC 5737)
		"224.0.0.0/4",        // Multicast (RFC 5771)
		"240.0.0.0/4",        // Reserved / Broadcast
		"::/128",             // Unspecified
		"::1/128",            // Loopback
		"fc00::/7",           // Unique Local (IPv6 RFC 4193)
		"fe80::/10",          // Link-Local (IPv6)
		"ff00::/8",           // Multicast (IPv6)
	}
	for _, p := range prefixes {
		if _, ipnet, err := net.ParseCIDR(p); err == nil {
			blockedTargetNets = append(blockedTargetNets, ipnet)
		}
	}
}

// IsBlockedTargetIP returns true if ip is a private, loopback, link-local,
// cloud metadata or non-routable address that must never be dialed by the SNI proxy.
func IsBlockedTargetIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		ip = ip4
	}
	for _, ipnet := range blockedTargetNets {
		if ipnet.Contains(ip) {
			return true
		}
	}
	return false
}

// RemoteIPAddr pulls the IP out of an arbitrary net.Addr (typically a remote
// connection address).
func RemoteIPAddr(addr net.Addr) net.IP {
	if addr == nil {
		return nil
	}
	return ParseHostIP(addr.String())
}

// ParseHostIP pulls the IP out of "host" or "host:port".
func ParseHostIP(hostport string) net.IP {
	host, _, err := net.SplitHostPort(hostport)
	if err != nil {
		return net.ParseIP(hostport)
	}
	return net.ParseIP(host)
}

// ParseIPOrCIDR parses s either as a single IP (returning net.IP) or as a CIDR (returning *net.IPNet).
func ParseIPOrCIDR(s string) (net.IP, *net.IPNet, error) {
	if _, ipnet, err := net.ParseCIDR(s); err == nil {
		return nil, ipnet, nil
	}
	if ip := net.ParseIP(s); ip != nil {
		return ip, nil, nil
	}
	return nil, nil, net.InvalidAddrError("invalid IP or CIDR: " + s)
}

// NormalizeIPOrCIDR parses s and returns its canonical string, a boolean indicating if it is a CIDR, and an error if invalid.
func NormalizeIPOrCIDR(s string) (canonical string, isCIDR bool, err error) {
	_, ipnet, err := net.ParseCIDR(s)
	if err == nil {
		return ipnet.String(), true, nil
	}
	ip := net.ParseIP(s)
	if ip != nil {
		return ip.String(), false, nil
	}
	return "", false, net.InvalidAddrError("invalid IP or CIDR: " + s)
}

// IPMatches reports whether clientIP matches target (which may be a single IP or a CIDR).
func IPMatches(clientIP net.IP, target string) bool {
	if clientIP == nil {
		return false
	}
	if _, ipnet, err := net.ParseCIDR(target); err == nil {
		return ipnet.Contains(clientIP)
	}
	if tip := net.ParseIP(target); tip != nil {
		return tip.Equal(clientIP)
	}
	return false
}

// CIDRContainsIP returns true if ipStr is inside the CIDR represented by cidrStr.
func CIDRContainsIP(cidrStr, ipStr string) bool {
	_, ipnet, err := net.ParseCIDR(cidrStr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(ipStr)
	if ip == nil {
		return false
	}
	return ipnet.Contains(ip)
}

// CIDRContainsCIDR returns true if childCIDR is completely enclosed within parentCIDR.
func CIDRContainsCIDR(parentCIDR, childCIDR string) bool {
	_, parentNet, err := net.ParseCIDR(parentCIDR)
	if err != nil {
		return false
	}
	_, childNet, err := net.ParseCIDR(childCIDR)
	if err != nil {
		return false
	}
	// Check if parent contains child's network IP and broadcast IP
	if !parentNet.Contains(childNet.IP) {
		return false
	}
	childOnes, childBits := childNet.Mask.Size()
	parentOnes, parentBits := parentNet.Mask.Size()
	if childBits != parentBits {
		return false
	}
	return childOnes >= parentOnes
}

// CIDRHostCount returns the number of total addresses in the given CIDR (or 1 for a single IP).
func CIDRHostCount(s string) int64 {
	_, ipnet, err := net.ParseCIDR(s)
	if err != nil {
		if ip := net.ParseIP(s); ip != nil {
			return 1
		}
		return 0
	}
	ones, bits := ipnet.Mask.Size()
	if bits-ones >= 62 {
		return 1 << 62 // cap huge IPv6 ranges
	}
	return 1 << uint(bits-ones)
}

// FindOverlap checks whether candidate (IP or CIDR) conflicts with any existing entry.
// Returns conflictType ("exact", "covered_by_cidr", "encompasses_existing") and the conflicting entry.
func FindOverlap(existing []string, candidate string) (conflictType string, conflictingEntry string) {
	candNorm, candIsCIDR, err := NormalizeIPOrCIDR(candidate)
	if err != nil {
		return "", ""
	}

	for _, ex := range existing {
		exNorm, exIsCIDR, err := NormalizeIPOrCIDR(ex)
		if err != nil {
			continue
		}
		if candNorm == exNorm {
			return "exact", exNorm
		}
		if exIsCIDR && !candIsCIDR {
			if CIDRContainsIP(exNorm, candNorm) {
				return "covered_by_cidr", exNorm
			}
		} else if exIsCIDR && candIsCIDR {
			if CIDRContainsCIDR(exNorm, candNorm) {
				return "covered_by_cidr", exNorm
			}
			if CIDRContainsCIDR(candNorm, exNorm) {
				return "encompasses_existing", exNorm
			}
		} else if !exIsCIDR && candIsCIDR {
			if CIDRContainsIP(candNorm, exNorm) {
				return "encompasses_existing", exNorm
			}
		}
	}
	return "", ""
}
