package database

import (
	"database/sql"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

const (
	RoleUser  = "user"
	RoleAdmin = "admin"
)

type DB struct {
	conn *sql.DB
}

type User struct {
	ID           int        `json:"id"`
	Username     string     `json:"username"`
	PasswordHash string     `json:"-"`
	APIKey       string     `json:"api_key"`
	Role         string     `json:"role"`
	RateLimit    int        `json:"rate_limit"`
	IpLimit      int        `json:"ip_limit"`
	DataLimit    int64      `json:"data_limit"`
	CreatedAt    time.Time  `json:"created_at"`
	LastLogin    *time.Time `json:"last_login,omitempty"`
}

type UserAllowedIP struct {
	ID        int       `json:"id"`
	UserID    int       `json:"user_id"`
	Username  string    `json:"username,omitempty"`
	IP        string    `json:"ip"`
	IsCIDR    bool      `json:"is_cidr"`
	CreatedAt time.Time `json:"created_at"`
}

type DNSForwardRule struct {
	ID          int       `json:"id"`
	Pattern     string    `json:"pattern"`
	Nameservers []string  `json:"nameservers"`
	Description string    `json:"description,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

type Session struct {
	ID        string
	UserID    int
	IP        string
	UserAgent string
	CreatedAt time.Time
	ExpiresAt time.Time
}

type DomainRequest struct {
	ID        int       `json:"id"`
	UserID    int       `json:"user_id"`
	Username  string    `json:"username"`
	Domain    string    `json:"domain"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}

func Open(path string) (*DB, error) {
	conn, err := sql.Open("sqlite", path+"?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=temp_store(MEMORY)&_pragma=cache_size(-8000)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	conn.SetMaxOpenConns(1)

	db := &DB{conn: conn}
	if err := db.Migrate(); err != nil {
		conn.Close()
		return nil, fmt.Errorf("migrate database: %w", err)
	}

	return db, nil
}

func (db *DB) Close() error {
	return db.conn.Close()
}

func (db *DB) migrate() error {
	return db.Migrate()
}
