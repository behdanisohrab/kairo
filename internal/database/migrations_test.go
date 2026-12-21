package database

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func TestMigrationsFreshDatabase(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "fresh.db")

	db, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	applied, err := db.AppliedMigrations()
	if err != nil {
		t.Fatalf("AppliedMigrations: %v", err)
	}

	if len(applied) < 6 {
		t.Errorf("expected at least 6 applied migrations, got %d", len(applied))
	}

	for i, m := range applied {
		if m.Version != i+1 {
			t.Errorf("migration at index %d has version %d, want %d", i, m.Version, i+1)
		}

		if m.Name == "" || m.AppliedAt.IsZero() {
			t.Errorf("migration %d has incomplete metadata", m.Version)
		}
	}

	if err := db.Migrate(); err != nil {
		t.Fatalf("second Migrate() call failed: %v", err)
	}

	applied2, err := db.AppliedMigrations()
	if err != nil || len(applied2) != len(applied) {
		t.Fatalf("after second migrate: count = %d, want %d", len(applied2), len(applied))
	}
}

func TestMigrationsOnLegacyDatabaseWithoutTracking(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "legacy.db")

	conn, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}

	legacyQueries := []string{
		`CREATE TABLE users (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			username TEXT UNIQUE NOT NULL,
			password_hash TEXT NOT NULL,
			api_key TEXT UNIQUE NOT NULL,
			role TEXT NOT NULL DEFAULT 'user',
			rate_limit INTEGER NOT NULL DEFAULT 100,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			last_login DATETIME
		)`,
		`CREATE TABLE sessions (
			id TEXT PRIMARY KEY,
			user_id INTEGER NOT NULL,
			ip TEXT NOT NULL,
			user_agent TEXT,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			expires_at DATETIME NOT NULL
		)`,
		`CREATE TABLE user_allowed_ips (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			user_id INTEGER NOT NULL,
			ip TEXT NOT NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE connection_logs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			ip TEXT NOT NULL,
			user_id INTEGER,
			domain TEXT NOT NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`INSERT INTO users (id, username, password_hash, api_key, role) VALUES (1, 'legacyuser', 'hash123', 'key123', 'admin')`,
		`INSERT INTO user_allowed_ips (user_id, ip) VALUES (1, '10.0.0.1')`,
		`INSERT INTO connection_logs (ip, user_id, domain) VALUES ('198.51.100.2', 1, 'old.example')`,
	}
	for _, q := range legacyQueries {
		if _, err := conn.Exec(q); err != nil {
			t.Fatalf("exec legacy setup: %v", err)
		}
	}

	conn.Close()

	db, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open legacy DB: %v", err)
	}
	defer db.Close()

	u, err := db.GetUserByUsername("legacyuser")
	if err != nil || u == nil {
		t.Fatalf("legacyuser not found: %v", err)
	}

	if u.IpLimit != 3 {
		t.Errorf("u.IpLimit = %d, want 3", u.IpLimit)
	}

	if u.DataLimit != 0 {
		t.Errorf("u.DataLimit = %d, want 0", u.DataLimit)
	}

	ips, err := db.ListUserIPs(u.ID)
	if err != nil || len(ips) != 1 || ips[0].IP != "10.0.0.1" {
		t.Errorf("ListUserIPs: %+v, err: %v", ips, err)
	}

	rules, err := db.ListDNSForwardRules()
	if err != nil {
		t.Errorf("ListDNSForwardRules: %v", err)
	}

	_ = rules

	conns, err := db.RecentConnections(10)
	if err != nil || len(conns) != 1 {
		t.Errorf("RecentConnections: %+v err=%v", conns, err)
	}

	applied, err := db.AppliedMigrations()
	if err != nil {
		t.Fatalf("AppliedMigrations: %v", err)
	}

	if len(applied) < 6 {
		t.Errorf("expected at least 6 applied migrations, got %d", len(applied))
	}
}
