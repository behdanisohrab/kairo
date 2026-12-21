package netutil

import "testing"

func TestCIDRHelpers(t *testing.T) {
	if !CIDRContainsIP("192.168.1.0/24", "192.168.1.50") {
		t.Errorf("expected 192.168.1.50 to be in 192.168.1.0/24")
	}

	if CIDRContainsIP("192.168.1.0/24", "192.168.2.1") {
		t.Errorf("expected 192.168.2.1 NOT to be in 192.168.1.0/24")
	}

	if !CIDRContainsCIDR("10.0.0.0/16", "10.0.5.0/24") {
		t.Errorf("expected 10.0.5.0/24 to be enclosed in 10.0.0.0/16")
	}

	if CIDRContainsCIDR("10.0.5.0/24", "10.0.0.0/16") {
		t.Errorf("expected 10.0.0.0/16 NOT to be enclosed in 10.0.5.0/24")
	}

	count := CIDRHostCount("192.168.1.0/24")
	if count != 256 {
		t.Errorf("got count %d, want 256", count)
	}
}

func TestFindOverlap(t *testing.T) {
	existing := []string{"192.168.1.0/24", "10.0.0.1"}

	// Exact match
	ctype, centry := FindOverlap(existing, "10.0.0.1")
	if ctype != "exact" || centry != "10.0.0.1" {
		t.Errorf("got %s, %s, want exact, 10.0.0.1", ctype, centry)
	}

	// Covered by CIDR
	ctype, centry = FindOverlap(existing, "192.168.1.42")
	if ctype != "covered_by_cidr" || centry != "192.168.1.0/24" {
		t.Errorf("got %s, %s, want covered_by_cidr, 192.168.1.0/24", ctype, centry)
	}

	// Non-overlapping
	ctype, _ = FindOverlap(existing, "172.16.0.1")
	if ctype != "" {
		t.Errorf("expected empty conflict type, got %s", ctype)
	}
}

func TestIsBlockedTargetIP(t *testing.T) {
	cases := []struct {
		ip      string
		blocked bool
	}{
		{"127.0.0.1", true},
		{"127.0.0.5", true},
		{"::1", true},
		{"10.0.1.2", true},
		{"172.16.5.4", true},
		{"192.168.1.1", true},
		{"169.254.169.254", true}, // Cloud metadata
		{"169.254.1.1", true},
		{"100.64.0.1", true}, // CGNAT
		{"224.0.0.1", true},  // Multicast
		{"fe80::1", true},    // IPv6 link-local
		{"1.1.1.1", false},   // Public Cloudflare
		{"8.8.8.8", false},   // Public Google
		{"93.184.216.34", false},
		{"2606:4700:4700::1111", false},
	}

	for _, c := range cases {
		ip := ParseHostIP(c.ip)
		if got := IsBlockedTargetIP(ip); got != c.blocked {
			t.Errorf("IsBlockedTargetIP(%s) = %v, want %v", c.ip, got, c.blocked)
		}
	}
}
