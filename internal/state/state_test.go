package state

import (
	"kairo/internal/config"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newTestState(t *testing.T) *State {
	t.Helper()
	dir := t.TempDir()

	s, err := NewState(&config.Config{DataDir: dir})
	if err != nil {
		t.Fatalf("NewState: %v", err)
	}

	return s
}

func TestIsRestricted(t *testing.T) {
	s := newTestState(t)
	if _, err := s.AddRestricted("youtube.com"); err != nil {
		t.Fatalf("AddRestricted: %v", err)
	}

	match := []string{"youtube.com", "www.youtube.com", "a.b.youtube.com"}
	noMatch := []string{"google.com", "notyoutube.com", "youtube.com.evil.net", "evil-youtube.com", ""}

	for _, d := range match {
		if !s.IsRestricted(d) {
			t.Errorf("IsRestricted(%q) = false, want true", d)
		}
	}

	for _, d := range noMatch {
		if s.IsRestricted(d) {
			t.Errorf("IsRestricted(%q) = true, want false", d)
		}
	}
}

func TestIsAllowedIP(t *testing.T) {
	s := newTestState(t)
	s.AddAllowed(net.ParseIP("198.51.100.7"))

	if !s.IsAllowedIP(net.ParseIP("127.0.0.1")) {
		t.Error("loopback must always be allowed")
	}

	if !s.IsAllowedIP(net.ParseIP("::1")) {
		t.Error("loopback must always be allowed")
	}

	if !s.IsAllowedIP(net.ParseIP("198.51.100.7")) {
		t.Error("allowlisted IP must be allowed")
	}

	if s.IsAllowedIP(net.ParseIP("198.51.100.8")) {
		t.Error("non-allowlisted IP must be denied")
	}

	if s.IsAllowedIP(nil) {
		t.Error("nil IP must be denied")
	}
}

func TestDomainsPersistence(t *testing.T) {
	dir := t.TempDir()

	s, err := NewState(&config.Config{DataDir: dir})
	if err != nil {
		t.Fatalf("NewState: %v", err)
	}

	if _, err := s.AddRestricted("youtube.com"); err != nil {
		t.Fatalf("AddRestricted: %v", err)
	}

	raw, err := os.ReadFile(filepath.Join(dir, DomainsFilename))
	if err != nil {
		t.Fatalf("read domains.txt: %v", err)
	}

	if strings.TrimSpace(string(raw)) != "youtube.com" {
		t.Errorf("domains.txt = %q, want youtube.com", string(raw))
	}

	s2, err := NewState(&config.Config{DataDir: dir})
	if err != nil {
		t.Fatalf("reload NewState: %v", err)
	}

	if got := s2.RestrictedList(); len(got) != 1 || got[0] != "youtube.com" {
		t.Errorf("reloaded domains = %v, want [youtube.com]", got)
	}
}

// The 0.2.x-era allowed.txt is retired: it must not be read back into the
// cache, and mutations must not resurrect the file. Persistence now lives in
// the database and reaches the cache through SeedAllowed.
func TestAllowlistFileIsRetired(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "allowed.txt"), []byte("198.51.100.7\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	s, err := NewState(&config.Config{DataDir: dir})
	if err != nil {
		t.Fatalf("NewState: %v", err)
	}

	if s.AllowedCount() != 0 {
		t.Errorf("legacy allowed.txt leaked into the cache: %v", s.AllowedList())
	}

	if _, err := os.Stat(filepath.Join(dir, "allowed.txt")); err != nil {
		t.Errorf("stat allowed.txt: %v", err)
	}
}

func TestSeedAllowed(t *testing.T) {
	s := newTestState(t)
	s.SeedAllowed([]string{"198.51.100.7", "2001:db8::1", "not-an-ip"})

	if got := s.AllowedList(); len(got) != 2 || got[0] != "198.51.100.7" || got[1] != "2001:db8::1" {
		t.Errorf("SeedAllowed cache = %v, want [198.51.100.7 2001:db8::1]", got)
	}

	if !s.IsAllowedIP(net.ParseIP("2001:db8::1")) {
		t.Error("seeded IPv6 address must be allowed")
	}
	// Re-seeding replaces rather than appends.
	s.SeedAllowed(nil)

	if s.AllowedCount() != 0 {
		t.Errorf("cache = %v, want empty after re-seed", s.AllowedList())
	}
}

func TestListFilesIgnoreComments(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, DomainsFilename), []byte("# comment\n\nyoutube.com\n  \n"), 0o644); err != nil {
		t.Fatal(err)
	}

	s, err := NewState(&config.Config{DataDir: dir})
	if err != nil {
		t.Fatalf("NewState: %v", err)
	}

	if got := s.RestrictedList(); len(got) != 1 || got[0] != "youtube.com" {
		t.Errorf("RestrictedList = %v, want [youtube.com]", got)
	}
}

func TestDirectDomains(t *testing.T) {
	s := newTestState(t)

	added, err := s.AddDirect("YouTube.COM")
	if err != nil || !added {
		t.Fatalf("AddDirect: added=%v err=%v", added, err)
	}

	addedAgain, err := s.AddDirect("youtube.com")
	if err != nil {
		t.Fatalf("duplicate AddDirect: %v", err)
	}

	if addedAgain {
		t.Error("duplicate AddDirect must return added=false")
	}

	match := []string{"youtube.com", "www.youtube.com", "a.b.youtube.com"}
	noMatch := []string{"google.com", "notyoutube.com", ""}

	for _, d := range match {
		if !s.IsDirect(d) {
			t.Errorf("IsDirect(%q) = false, want true (parent walk)", d)
		}
	}

	for _, d := range noMatch {
		if s.IsDirect(d) {
			t.Errorf("IsDirect(%q) = true, want false", d)
		}
	}

	if got := s.DirectList(); len(got) != 1 || got[0] != "youtube.com" {
		t.Errorf("DirectList = %v, want [youtube.com] (normalized)", got)
	}

	// Persisted to direct.txt and reloaded on next start.
	dir := t.TempDir()

	s2, err := NewState(&config.Config{DataDir: dir})
	if err != nil {
		t.Fatalf("NewState: %v", err)
	}

	if _, err := s2.AddDirect("example.org"); err != nil {
		t.Fatalf("AddDirect: %v", err)
	}

	s3, err := NewState(&config.Config{DataDir: dir})
	if err != nil {
		t.Fatalf("reload NewState: %v", err)
	}

	if !s3.IsDirect("www.example.org") {
		t.Errorf("direct list did not survive reload: %v", s3.DirectList())
	}

	removed, err := s.RemoveDirect("youtube.com")
	if err != nil || !removed {
		t.Fatalf("RemoveDirect: removed=%v err=%v", removed, err)
	}

	if s.IsDirect("www.youtube.com") {
		t.Error("IsDirect still true after removal")
	}
}

func TestGenerateIPs(t *testing.T) {
	dir := t.TempDir()

	s, err := NewState(&config.Config{DataDir: dir})
	if err != nil {
		t.Fatalf("NewState: %v", err)
	}

	s.Resolver = func(domain string) []net.IP {
		switch domain {
		case "router.home":
			return []net.IP{net.ParseIP("198.51.100.10"), net.ParseIP("198.51.100.10")}
		case "nas.home":
			return []net.IP{net.ParseIP("198.51.100.11")}
		default:
			return nil
		}
	}
	if err := os.WriteFile(s.IPSourcePath(), []byte("router.home\nnas.home\ndead.domain\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	added, failed, err := s.GenerateIPs()
	if err != nil {
		t.Fatalf("GenerateIPs: %v", err)
	}

	if added != 2 {
		t.Errorf("added = %d, want 2 (deduplicated)", added)
	}

	if failed != 1 {
		t.Errorf("failed = %d, want 1", failed)
	}

	list := s.AllowedList()
	if len(list) != 2 || list[0] != "198.51.100.10" || list[1] != "198.51.100.11" {
		t.Errorf("allowlist = %v, want [198.51.100.10 198.51.100.11]", list)
	}

	added, _, err = s.GenerateIPs()
	if err != nil {
		t.Fatalf("GenerateIPs: %v", err)
	}

	if added != 0 {
		t.Errorf("second run added = %d, want 0", added)
	}
}

func TestGenerateIPsMissingFileIsNoOp(t *testing.T) {
	s := newTestState(t)

	added, failed, err := s.GenerateIPs()
	if err != nil {
		t.Fatalf("GenerateIPs: %v", err)
	}

	if added != 0 || failed != 0 {
		t.Errorf("added = %d, failed = %d, want 0 0", added, failed)
	}
}

func TestGenerateIPsPersistsViaHook(t *testing.T) {
	s := newTestState(t)

	s.Resolver = func(string) []net.IP {
		return []net.IP{net.ParseIP("198.51.100.20")}
	}
	if err := os.WriteFile(s.IPSourcePath(), []byte("router.home\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var persisted []string

	s.PersistIP = func(ip net.IP) error {
		persisted = append(persisted, ip.String())
		return nil
	}

	added, _, err := s.GenerateIPs()
	if err != nil {
		t.Fatalf("GenerateIPs: %v", err)
	}

	if added != 1 {
		t.Errorf("added = %d, want 1", added)
	}

	if len(persisted) != 1 || persisted[0] != "198.51.100.20" {
		t.Errorf("PersistIP calls = %v, want [198.51.100.20]", persisted)
	}

	// Idempotent: a second run neither adds nor persists again.
	persisted = nil

	added, _, err = s.GenerateIPs()
	if err != nil {
		t.Fatalf("second GenerateIPs: %v", err)
	}

	if added != 0 || len(persisted) != 0 {
		t.Errorf("second run: added = %d, persisted = %v, want 0 and none", added, persisted)
	}
}

func TestResolveTunnelAddr(t *testing.T) {
	s := newTestState(t)
	s.vpsIP = net.ParseIP("84.245.19.105")

	s.Resolver = func(domain string) []net.IP {
		if domain == "github.com" {
			// Returns VPS IP, loopback, and real GitHub IP
			return []net.IP{
				net.ParseIP("127.0.0.1"),
				net.ParseIP("84.245.19.105"),
				net.ParseIP("140.82.121.3"),
			}
		}

		if domain == "ipv6only.com" {
			return []net.IP{
				net.ParseIP("2606:4700:4700::1111"),
			}
		}

		return nil
	}

	// github.com should skip loopback and vpsIP, returning the real IPv4
	addr := s.ResolveTunnelAddr("github.com")
	if addr != "140.82.121.3:443" {
		t.Errorf("ResolveTunnelAddr(github.com) = %q, want %q", addr, "140.82.121.3:443")
	}

	// ipv6only.com should return IPv6
	addr6 := s.ResolveTunnelAddr("ipv6only.com")
	if addr6 != "[2606:4700:4700::1111]:443" {
		t.Errorf("ResolveTunnelAddr(ipv6only.com) = %q, want %q", addr6, "[2606:4700:4700::1111]:443")
	}

	// Unresolvable or blocked-only domains must return empty string (no SSRF fallback)
	if got := s.ResolveTunnelAddr("nonexistent.local"); got != "" {
		t.Errorf("ResolveTunnelAddr(nonexistent.local) = %q, want empty string", got)
	}

	if got := s.ResolveTunnelAddrPort("169.254.169.254", "80"); got != "" {
		t.Errorf("ResolveTunnelAddrPort(metadata) = %q, want empty string", got)
	}
}

func TestBatchDomainMethods(t *testing.T) {
	s := newTestState(t)

	// Add batch restricted
	added, err := s.AddRestrictedBatch([]string{"github.com", "api.github.com", "raw.githubusercontent.com"})
	if err != nil {
		t.Fatalf("AddRestrictedBatch: %v", err)
	}

	if added != 3 {
		t.Errorf("added = %d, want 3", added)
	}

	if s.RestrictedCount() != 3 {
		t.Errorf("RestrictedCount = %d, want 3", s.RestrictedCount())
	}

	// Remove batch restricted
	removed, err := s.RemoveRestrictedBatch([]string{"api.github.com", "unknown.com"})
	if err != nil {
		t.Fatalf("RemoveRestrictedBatch: %v", err)
	}

	if removed != 1 {
		t.Errorf("removed = %d, want 1", removed)
	}

	if s.RestrictedCount() != 2 {
		t.Errorf("RestrictedCount = %d, want 2", s.RestrictedCount())
	}

	// Add batch direct
	addedDir, err := s.AddDirectBatch([]string{"cdn.github.com", "assets.github.com"})
	if err != nil {
		t.Fatalf("AddDirectBatch: %v", err)
	}

	if addedDir != 2 {
		t.Errorf("addedDir = %d, want 2", addedDir)
	}

	if s.DirectCount() != 2 {
		t.Errorf("DirectCount = %d, want 2", s.DirectCount())
	}

	// Remove batch direct
	removedDir, err := s.RemoveDirectBatch([]string{"cdn.github.com"})
	if err != nil {
		t.Fatalf("RemoveDirectBatch: %v", err)
	}

	if removedDir != 1 {
		t.Errorf("removedDir = %d, want 1", removedDir)
	}

	if s.DirectCount() != 1 {
		t.Errorf("DirectCount = %d, want 1", s.DirectCount())
	}
}
