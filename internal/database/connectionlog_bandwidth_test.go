package database

import (
	"path/filepath"
	"testing"
)

func TestConnectionLogBandwidthTracking(t *testing.T) {
	dir := t.TempDir()

	db, err := Open(filepath.Join(dir, "kairo.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	u1, err := db.CreateUser("user1", "secret123", "user")
	if err != nil {
		t.Fatalf("CreateUser 1: %v", err)
	}

	u2, err := db.CreateUser("user2", "secret456", "user")
	if err != nil {
		t.Fatalf("CreateUser 2: %v", err)
	}

	// Log traffic
	if err := db.LogConnection("198.51.100.10", &u1.ID, "docker.com", 1024, 2048); err != nil {
		t.Fatalf("LogConnection 1: %v", err)
	}

	if err := db.LogConnection("198.51.100.10", &u1.ID, "github.com", 2000, 8000); err != nil {
		t.Fatalf("LogConnection 2: %v", err)
	}

	if err := db.LogConnection("2001:db8::55", &u2.ID, "openai.com", 500, 1500); err != nil {
		t.Fatalf("LogConnection 3: %v", err)
	}

	if err := db.LogConnection("127.0.0.1", &u1.ID, "localhost.local", 100, 100); err != nil {
		t.Fatalf("LogConnection loopback: %v", err)
	}

	if err := db.LogConnection("::1", &u1.ID, "localhost.local", 100, 100); err != nil {
		t.Fatalf("LogConnection ipv6 loopback: %v", err)
	}

	// Check TrafficTotals (conns and ips exclude loopback)
	conns, ips, bytesSent, bytesRecv, err := db.TrafficTotals(24)
	if err != nil {
		t.Fatalf("TrafficTotals: %v", err)
	}

	if conns != 3 || ips != 2 {
		t.Errorf("conns=%d, ips=%d, want 3 and 2 (loopback completely ignored)", conns, ips)
	}

	if bytesSent != 3524 || bytesRecv != 11548 {
		t.Errorf("bytesSent=%d, bytesRecv=%d, want 3524 and 11548", bytesSent, bytesRecv)
	}

	// Check TopUsers
	topUsers, err := db.TopUsers(24, 10)
	if err != nil {
		t.Fatalf("TopUsers: %v", err)
	}

	if len(topUsers) < 2 {
		t.Fatalf("len(topUsers)=%d, want >=2", len(topUsers))
	}

	if topUsers[0].Username != "user1" || topUsers[0].TotalBytes != 13072 {
		t.Errorf("top user = %s (%d bytes), want user1 (13072 bytes)", topUsers[0].Username, topUsers[0].TotalBytes)
	}

	// Check TopIPs (loopback 127.0.0.1 and ::1 are excluded)
	topIPs, err := db.TopIPs(24, 10, nil)
	if err != nil {
		t.Fatalf("TopIPs: %v", err)
	}

	if len(topIPs) != 2 {
		t.Fatalf("len(topIPs)=%d, want 2", len(topIPs))
	}

	if topIPs[0].IP != "198.51.100.10" || topIPs[0].TotalBytes != 13072 {
		t.Errorf("top IP = %s (%d bytes), want 198.51.100.10 (13072 bytes)", topIPs[0].IP, topIPs[0].TotalBytes)
	}

	// Check AllUsersTotalDataUsage
	usageMap, err := db.AllUsersTotalDataUsage()
	if err != nil {
		t.Fatalf("AllUsersTotalDataUsage: %v", err)
	}

	if usageMap[u1.ID] != 13072 || usageMap[u2.ID] != 2000 {
		t.Errorf("usage u1=%d, u2=%d, want 13072 and 2000", usageMap[u1.ID], usageMap[u2.ID])
	}
}
