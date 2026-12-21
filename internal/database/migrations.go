package database

import (
	"database/sql"
	"fmt"
	"log/slog"
	"strings"
	"time"
)

// MigrationRecord represents an applied migration from the schema_migrations table.
type MigrationRecord struct {
	Version   int       `json:"version"`
	Name      string    `json:"name"`
	AppliedAt time.Time `json:"applied_at"`
}

// Migration represents a versioned database schema migration.
type Migration struct {
	Version int
	Name    string
	Up      func(tx *sql.Tx) error
}

func txTableExists(tx *sql.Tx, tableName string) (bool, error) {
	var count int

	err := tx.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, tableName).Scan(&count)

	return count > 0, err
}

func txColumnExists(tx *sql.Tx, tableName, columnName string) (bool, error) {
	rows, err := tx.Query(fmt.Sprintf(`PRAGMA table_info(%s)`, tableName))
	if err != nil {
		return false, err
	}
	defer rows.Close()

	for rows.Next() {
		var (
			cid         int
			name, ctype string
			notnull, pk int
			dfltValue   sql.NullString
		)
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dfltValue, &pk); err != nil {
			return false, err
		}

		if strings.EqualFold(name, columnName) {
			return true, nil
		}
	}

	return false, rows.Err()
}

// ensureMigrationTable creates the schema_migrations tracking table if absent.
func (db *DB) ensureMigrationTable() error {
	_, err := db.conn.Exec(`
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version INTEGER PRIMARY KEY,
			name TEXT NOT NULL,
			applied_at DATETIME NOT NULL
		)
	`)

	return err
}

// AppliedMigrations returns all applied migrations recorded in schema_migrations.
func (db *DB) AppliedMigrations() ([]MigrationRecord, error) {
	if err := db.ensureMigrationTable(); err != nil {
		return nil, err
	}

	rows, err := db.conn.Query(`SELECT version, name, applied_at FROM schema_migrations ORDER BY version ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []MigrationRecord

	for rows.Next() {
		var r MigrationRecord
		if err := rows.Scan(&r.Version, &r.Name, &r.AppliedAt); err != nil {
			return nil, err
		}

		list = append(list, r)
	}

	return list, rows.Err()
}

// getMigrations returns the complete ordered list of database migrations.
// The list starts from the 0.3.x schema and is safe to run against an existing
// Kairo database: every step checks before adding tables or columns.
func (db *DB) getMigrations() []Migration {
	return []Migration{
		{
			Version: 1,
			Name:    "001_initial_schema",
			Up: func(tx *sql.Tx) error {
				queries := []string{
					`CREATE TABLE IF NOT EXISTS users (
						id            INTEGER PRIMARY KEY AUTOINCREMENT,
						username      TEXT UNIQUE NOT NULL,
						password_hash TEXT NOT NULL,
						api_key       TEXT UNIQUE NOT NULL,
						role          TEXT NOT NULL DEFAULT 'user',
						rate_limit    INTEGER NOT NULL DEFAULT 100,
						ip_limit      INTEGER NOT NULL DEFAULT 3,
						data_limit    INTEGER NOT NULL DEFAULT 0,
						created_at    DATETIME DEFAULT CURRENT_TIMESTAMP,
						last_login    DATETIME
					)`,
					`CREATE TABLE IF NOT EXISTS sessions (
						id         TEXT PRIMARY KEY,
						user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
						ip         TEXT NOT NULL,
						user_agent TEXT,
						created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
						expires_at DATETIME NOT NULL
					)`,
					`CREATE INDEX IF NOT EXISTS idx_sessions_user ON sessions(user_id)`,
					`CREATE INDEX IF NOT EXISTS idx_sessions_expires ON sessions(expires_at)`,
					`CREATE TABLE IF NOT EXISTS domain_requests (
						id INTEGER PRIMARY KEY AUTOINCREMENT,
						user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
						domain TEXT NOT NULL,
						status TEXT NOT NULL DEFAULT 'pending',
						created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
						UNIQUE(user_id, domain)
					)`,
					`CREATE INDEX IF NOT EXISTS idx_domain_requests_status ON domain_requests(status)`,
					`CREATE INDEX IF NOT EXISTS idx_domain_requests_user ON domain_requests(user_id)`,
					`CREATE TABLE IF NOT EXISTS user_allowed_ips (
						id INTEGER PRIMARY KEY AUTOINCREMENT,
						user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
						ip TEXT NOT NULL,
						created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
						UNIQUE(user_id, ip)
					)`,
					`CREATE INDEX IF NOT EXISTS idx_user_allowed_ips_user ON user_allowed_ips(user_id)`,
					`CREATE INDEX IF NOT EXISTS idx_user_allowed_ips_ip ON user_allowed_ips(ip)`,
					`CREATE TABLE IF NOT EXISTS connection_logs (
						id             INTEGER PRIMARY KEY AUTOINCREMENT,
						ip             TEXT NOT NULL,
						user_id        INTEGER REFERENCES users(id) ON DELETE SET NULL,
						domain         TEXT NOT NULL,
						bytes_sent     INTEGER NOT NULL DEFAULT 0,
						bytes_received INTEGER NOT NULL DEFAULT 0,
						created_at     DATETIME DEFAULT CURRENT_TIMESTAMP
					)`,
					`CREATE INDEX IF NOT EXISTS idx_connection_logs_created ON connection_logs(created_at)`,
					`CREATE INDEX IF NOT EXISTS idx_connection_logs_user ON connection_logs(user_id)`,
					`CREATE INDEX IF NOT EXISTS idx_connection_logs_ip ON connection_logs(ip)`,
				}
				for _, q := range queries {
					if _, err := tx.Exec(q); err != nil {
						return fmt.Errorf("exec initial schema query: %w", err)
					}
				}

				return nil
			},
		},
		{
			Version: 2,
			Name:    "002_drop_legacy_devices",
			Up: func(tx *sql.Tx) error {
				exists, err := txTableExists(tx, "devices")
				if err != nil {
					return fmt.Errorf("check devices table: %w", err)
				}

				if !exists {
					return nil
				}

				slog.Info("migrating away legacy device tracking")

				if _, err := tx.Exec(`DROP TABLE IF EXISTS connection_logs`); err != nil {
					return fmt.Errorf("drop legacy connection_logs: %w", err)
				}

				if _, err := tx.Exec(`DROP TABLE IF EXISTS devices`); err != nil {
					return fmt.Errorf("drop legacy devices: %w", err)
				}

				if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS connection_logs (
					id             INTEGER PRIMARY KEY AUTOINCREMENT,
					ip             TEXT NOT NULL,
					user_id        INTEGER REFERENCES users(id) ON DELETE SET NULL,
					domain         TEXT NOT NULL,
					bytes_sent     INTEGER NOT NULL DEFAULT 0,
					bytes_received INTEGER NOT NULL DEFAULT 0,
					created_at     DATETIME DEFAULT CURRENT_TIMESTAMP
				)`); err != nil {
					return fmt.Errorf("recreate connection_logs: %w", err)
				}

				if _, err := tx.Exec(`CREATE INDEX IF NOT EXISTS idx_connection_logs_created ON connection_logs(created_at)`); err != nil {
					return fmt.Errorf("index connection_logs: %w", err)
				}

				return nil
			},
		},
		{
			Version: 3,
			Name:    "003_add_user_columns",
			Up: func(tx *sql.Tx) error {
				columns := []struct {
					name string
					ddl  string
				}{
					{"ip_limit", `ALTER TABLE users ADD COLUMN ip_limit INTEGER NOT NULL DEFAULT 3`},
					{"last_login", `ALTER TABLE users ADD COLUMN last_login DATETIME`},
					{"data_limit", `ALTER TABLE users ADD COLUMN data_limit INTEGER NOT NULL DEFAULT 0`},
				}
				for _, col := range columns {
					has, err := txColumnExists(tx, "users", col.name)
					if err != nil {
						return fmt.Errorf("inspect users.%s: %w", col.name, err)
					}

					if has {
						continue
					}

					if _, err := tx.Exec(col.ddl); err != nil && !strings.Contains(err.Error(), "duplicate column") {
						return fmt.Errorf("add column users.%s: %w", col.name, err)
					}
				}

				return nil
			},
		},
		{
			Version: 4,
			Name:    "004_add_bandwidth_to_connection_logs",
			Up: func(tx *sql.Tx) error {
				columns := []struct {
					name string
					ddl  string
				}{
					{"bytes_sent", `ALTER TABLE connection_logs ADD COLUMN bytes_sent INTEGER NOT NULL DEFAULT 0`},
					{"bytes_received", `ALTER TABLE connection_logs ADD COLUMN bytes_received INTEGER NOT NULL DEFAULT 0`},
				}
				for _, col := range columns {
					has, err := txColumnExists(tx, "connection_logs", col.name)
					if err != nil {
						return fmt.Errorf("inspect connection_logs.%s: %w", col.name, err)
					}

					if has {
						continue
					}

					if _, err := tx.Exec(col.ddl); err != nil && !strings.Contains(err.Error(), "duplicate column") {
						return fmt.Errorf("add column connection_logs.%s: %w", col.name, err)
					}
				}

				return nil
			},
		},
		{
			Version: 5,
			Name:    "005_dns_forward_rules",
			Up: func(tx *sql.Tx) error {
				if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS dns_forward_rules (
					id INTEGER PRIMARY KEY AUTOINCREMENT,
					pattern TEXT UNIQUE NOT NULL,
					nameservers TEXT NOT NULL,
					description TEXT NOT NULL DEFAULT '',
					created_at DATETIME DEFAULT CURRENT_TIMESTAMP
				)`); err != nil {
					return fmt.Errorf("create dns_forward_rules: %w", err)
				}

				if _, err := tx.Exec(`CREATE INDEX IF NOT EXISTS idx_dns_forward_rules_pattern ON dns_forward_rules(pattern)`); err != nil {
					return err
				}

				return nil
			},
		},
		{
			Version: 6,
			Name:    "006_cleanup_loopback_connection_logs",
			Up: func(tx *sql.Tx) error {
				_, err := tx.Exec(`DELETE FROM connection_logs WHERE ip LIKE '127.%' OR ip = '::1' OR ip = 'localhost' OR ip LIKE '::ffff:127.%'`)
				if err != nil {
					slog.Debug("cleanup loopback connection logs", "err", err)
				}

				return nil
			},
		},
	}
}

// Migrate executes all unapplied migrations in sequential order.
// Each migration runs within an atomic transaction and records its completion
// in the schema_migrations table.
func (db *DB) Migrate() error {
	if err := db.ensureMigrationTable(); err != nil {
		return fmt.Errorf("ensure schema_migrations table: %w", err)
	}

	appliedMap := make(map[int]bool)

	applied, err := db.AppliedMigrations()
	if err != nil {
		return fmt.Errorf("query applied migrations: %w", err)
	}

	for _, a := range applied {
		appliedMap[a.Version] = true
	}

	migrations := db.getMigrations()
	newlyApplied := 0

	for _, m := range migrations {
		if appliedMap[m.Version] {
			continue
		}

		slog.Info("applying database migration", "version", m.Version, "name", m.Name)

		tx, err := db.conn.Begin()
		if err != nil {
			return fmt.Errorf("begin migration %d transaction: %w", m.Version, err)
		}

		if err := m.Up(tx); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("migration %d (%s) failed: %w", m.Version, m.Name, err)
		}

		now := time.Now().UTC()
		if _, err := tx.Exec(`INSERT INTO schema_migrations (version, name, applied_at) VALUES (?, ?, ?)`, m.Version, m.Name, now); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record migration %d (%s): %w", m.Version, m.Name, err)
		}

		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %d (%s): %w", m.Version, m.Name, err)
		}

		newlyApplied++

		slog.Info("database migration applied", "version", m.Version, "name", m.Name)
	}

	if newlyApplied > 0 {
		slog.Info("database migrations completed", "applied_count", newlyApplied)
	} else {
		slog.Debug("database migrations up to date")
	}

	return nil
}
