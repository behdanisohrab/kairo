package database

import (
	"path/filepath"
	"testing"
	"time"
)

const gb = int64(1024 * 1024 * 1024)

func TestDataLimitAndRangeUsage(t *testing.T) {
	dir := t.TempDir()

	db, err := Open(filepath.Join(dir, "kairo.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	u, err := db.CreateUser("datalimit", "secret123", "user")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	if u.DataLimit != 0 {
		t.Errorf("u.DataLimit = %d, want 0", u.DataLimit)
	}

	if err := db.UpdateUserDataLimit(u.ID, 5*gb); err != nil {
		t.Fatalf("UpdateUserDataLimit: %v", err)
	}

	got, err := db.GetUserByID(u.ID)
	if err != nil || got == nil {
		t.Fatalf("GetUserByID: %v", err)
	}

	if got.DataLimit != 5*gb {
		t.Errorf("DataLimit = %d, want %d", got.DataLimit, 5*gb)
	}

	rows := []struct {
		userID int
		ip     string
		dom    string
		at     string
	}{
		{u.ID, "198.51.100.1", "a.com", "2026-11-01 10:00:00"},
		{u.ID, "198.51.100.1", "b.com", "2026-11-05 10:00:00"},
		{u.ID, "198.51.100.1", "c.com", "2026-12-01 10:00:00"},
	}
	for _, r := range rows {
		if _, err := db.conn.Exec(
			`INSERT INTO connection_logs (ip, user_id, domain, bytes_sent, bytes_received, created_at)
			 VALUES (?, ?, ?, 1000, 2000, ?)`, r.ip, r.userID, r.dom, r.at,
		); err != nil {
			t.Fatalf("insert log: %v", err)
		}
	}

	from := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 11, 30, 23, 59, 59, 0, time.UTC)

	m, err := db.AllUsersDataUsageRange(from, to)
	if err != nil {
		t.Fatalf("AllUsersDataUsageRange: %v", err)
	}

	if m[u.ID] != 6000 {
		t.Errorf("range usage = %d, want 6000", m[u.ID])
	}

	usage, limit, err := db.UserUsageAndLimit(u.ID)
	if err != nil {
		t.Fatalf("UserUsageAndLimit: %v", err)
	}

	if usage != 9000 || limit != 5*gb {
		t.Errorf("usage=%d, limit=%d, want 9000 and %d", usage, limit, 5*gb)
	}
}
