package database

import (
	"database/sql"
	"fmt"
	"net"
	"strings"
	"time"
)

const (
	nonLoopbackWhere   = "(ip NOT LIKE '127.%' AND ip != '::1' AND ip != 'localhost' AND ip NOT LIKE '::ffff:127.%')"
	nonLoopbackClWhere = "(cl.ip NOT LIKE '127.%' AND cl.ip != '::1' AND cl.ip != 'localhost' AND cl.ip NOT LIKE '::ffff:127.%')"
)

func isLoopbackIPString(ipStr string) bool {
	ipStr = strings.TrimSpace(ipStr)
	if ipStr == "" || ipStr == "localhost" || ipStr == "::1" || strings.HasPrefix(ipStr, "127.") || strings.HasPrefix(ipStr, "::ffff:127.") {
		return true
	}

	if parsed := net.ParseIP(ipStr); parsed != nil && parsed.IsLoopback() {
		return true
	}

	return false
}

// ConnectionLog is one tunnelled SNI connection, attributed to the account
// owning the source IP when possible, including byte counts.
type ConnectionLog struct {
	ID            int       `json:"id"`
	IP            string    `json:"ip"`
	UserID        *int      `json:"user_id"`
	Username      string    `json:"username,omitempty"`
	Domain        string    `json:"domain"`
	BytesSent     int64     `json:"bytes_sent"`
	BytesReceived int64     `json:"bytes_received"`
	TotalBytes    int64     `json:"total_bytes"`
	CreatedAt     time.Time `json:"created_at"`
}

// LogConnection records one tunnelled connection with uploaded and downloaded bytes.
func (db *DB) LogConnection(ip string, userID *int, domain string, bytesSent, bytesReceived int64) error {
	if isLoopbackIPString(ip) {
		return nil
	}

	_, err := db.conn.Exec(
		`INSERT INTO connection_logs (ip, user_id, domain, bytes_sent, bytes_received) VALUES (?, ?, ?, ?, ?)`,
		ip, userID, domain, bytesSent, bytesReceived,
	)

	return err
}

// GetUserIDByAllowedIP resolves the account that allowlisted the given
// source IP. When several accounts share an IP the oldest mapping wins, so
// attribution stays stable.
func (db *DB) GetUserIDByAllowedIP(ip string) (int, bool, error) {
	var userID int

	err := db.conn.QueryRow(
		`SELECT user_id FROM user_allowed_ips WHERE ip = ? ORDER BY id LIMIT 1`, ip,
	).Scan(&userID)
	if err == nil {
		return userID, true, nil
	}

	if err != sql.ErrNoRows {
		return 0, false, fmt.Errorf("resolve ip owner: %w", err)
	}

	// Check CIDR matches if clientIP is a valid IP
	parsed := net.ParseIP(ip)
	if parsed == nil {
		return 0, false, nil
	}

	rows, err := db.conn.Query(`SELECT user_id, ip FROM user_allowed_ips WHERE ip LIKE '%/%' ORDER BY id`)
	if err != nil {
		return 0, false, fmt.Errorf("resolve cidr owner: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var (
			uid  int
			cidr string
		)
		if err := rows.Scan(&uid, &cidr); err == nil {
			if _, ipnet, err := net.ParseCIDR(cidr); err == nil && ipnet.Contains(parsed) {
				return uid, true, nil
			}
		}
	}

	return 0, false, rows.Err()
}

// TrafficBucket is one hour of connection volume and bandwidth, UTC-stamped as
// YYYY-MM-DDTHH:00:00Z. Hours without connections are absent.
type TrafficBucket struct {
	Bucket        string `json:"bucket"`
	Count         int64  `json:"count"`
	BytesSent     int64  `json:"bytes_sent"`
	BytesReceived int64  `json:"bytes_received"`
	TotalBytes    int64  `json:"total_bytes"`
}

// NameCount is a generic "top N" row (domain or username plus hits and bytes).
type NameCount struct {
	Name       string `json:"name"`
	Count      int64  `json:"count"`
	TotalBytes int64  `json:"total_bytes"`
}

// UserTrafficStats aggregates connection count and bytes transferred for one user.
type UserTrafficStats struct {
	UserID        *int   `json:"user_id"`
	Username      string `json:"username"`
	Connections   int64  `json:"connections"`
	BytesSent     int64  `json:"bytes_sent"`
	BytesReceived int64  `json:"bytes_received"`
	TotalBytes    int64  `json:"total_bytes"`
}

// IPTrafficStats aggregates connection count and bytes transferred for one client IP.
type IPTrafficStats struct {
	IP            string `json:"ip"`
	UserID        *int   `json:"user_id,omitempty"`
	Username      string `json:"username,omitempty"`
	Connections   int64  `json:"connections"`
	BytesSent     int64  `json:"bytes_sent"`
	BytesReceived int64  `json:"bytes_received"`
	TotalBytes    int64  `json:"total_bytes"`
}

func hoursClause(hours int) string {
	if hours <= 0 {
		hours = 24
	}

	return fmt.Sprintf("-%d hours", hours)
}

// TrafficBuckets returns per-hour connection counts and bandwidth over the window.
func (db *DB) TrafficBuckets(hours int) ([]TrafficBucket, error) {
	rows, err := db.conn.Query(
		`SELECT strftime('%Y-%m-%dT%H:00:00Z', created_at) AS bucket,
		        COUNT(*),
		        COALESCE(SUM(bytes_sent), 0),
		        COALESCE(SUM(bytes_received), 0)
		 FROM connection_logs
		 WHERE created_at >= datetime('now', ?) AND `+nonLoopbackWhere+`
		 GROUP BY bucket ORDER BY bucket`, hoursClause(hours),
	)
	if err != nil {
		return nil, fmt.Errorf("traffic buckets: %w", err)
	}
	defer rows.Close()

	var out []TrafficBucket

	for rows.Next() {
		var b TrafficBucket
		if err := rows.Scan(&b.Bucket, &b.Count, &b.BytesSent, &b.BytesReceived); err != nil {
			return nil, err
		}

		b.TotalBytes = b.BytesSent + b.BytesReceived
		out = append(out, b)
	}

	return out, rows.Err()
}

// UserTrafficBuckets returns per-hour connection counts and bandwidth for one user over the window.
func (db *DB) UserTrafficBuckets(hours, userID int) ([]TrafficBucket, error) {
	rows, err := db.conn.Query(
		`SELECT strftime('%Y-%m-%dT%H:00:00Z', created_at) AS bucket,
		        COUNT(*),
		        COALESCE(SUM(bytes_sent), 0),
		        COALESCE(SUM(bytes_received), 0)
		 FROM connection_logs
		 WHERE user_id = ? AND created_at >= datetime('now', ?) AND `+nonLoopbackWhere+`
		 GROUP BY bucket ORDER BY bucket`, userID, hoursClause(hours),
	)
	if err != nil {
		return nil, fmt.Errorf("user traffic buckets: %w", err)
	}
	defer rows.Close()

	var out []TrafficBucket

	for rows.Next() {
		var b TrafficBucket
		if err := rows.Scan(&b.Bucket, &b.Count, &b.BytesSent, &b.BytesReceived); err != nil {
			return nil, err
		}

		b.TotalBytes = b.BytesSent + b.BytesReceived
		out = append(out, b)
	}

	return out, rows.Err()
}

// TopDomains returns the most-tunnelled domains over the window.
func (db *DB) TopDomains(hours, limit int) ([]NameCount, error) {
	if limit <= 0 {
		limit = 10
	}

	rows, err := db.conn.Query(
		`SELECT domain, COUNT(*) AS n, COALESCE(SUM(bytes_sent + bytes_received), 0) AS total_b
		 FROM connection_logs
		 WHERE created_at >= datetime('now', ?) AND `+nonLoopbackWhere+`
		 GROUP BY domain ORDER BY total_b DESC, n DESC LIMIT ?`, hoursClause(hours), limit,
	)
	if err != nil {
		return nil, fmt.Errorf("top domains: %w", err)
	}
	defer rows.Close()

	var out []NameCount

	for rows.Next() {
		var nc NameCount
		if err := rows.Scan(&nc.Name, &nc.Count, &nc.TotalBytes); err != nil {
			return nil, err
		}

		out = append(out, nc)
	}

	return out, rows.Err()
}

// TopUsers returns the most active accounts over the window by bandwidth and connections.
func (db *DB) TopUsers(hours, limit int) ([]UserTrafficStats, error) {
	if limit <= 0 {
		limit = 10
	}

	rows, err := db.conn.Query(
		`SELECT cl.user_id,
		        COALESCE(u.username, 'unattributed') AS name,
		        COUNT(*) AS n,
		        COALESCE(SUM(cl.bytes_sent), 0) AS bs,
		        COALESCE(SUM(cl.bytes_received), 0) AS br
		 FROM connection_logs cl
		 LEFT JOIN users u ON u.id = cl.user_id
		 WHERE cl.created_at >= datetime('now', ?) AND `+nonLoopbackClWhere+`
		 GROUP BY cl.user_id, name ORDER BY (bs + br) DESC, n DESC LIMIT ?`, hoursClause(hours), limit,
	)
	if err != nil {
		return nil, fmt.Errorf("top users: %w", err)
	}
	defer rows.Close()

	var out []UserTrafficStats

	for rows.Next() {
		var st UserTrafficStats
		if err := rows.Scan(&st.UserID, &st.Username, &st.Connections, &st.BytesSent, &st.BytesReceived); err != nil {
			return nil, err
		}

		st.TotalBytes = st.BytesSent + st.BytesReceived
		out = append(out, st)
	}

	return out, rows.Err()
}

// TopIPs returns the most active IP addresses over the window, excluding loopback addresses.
func (db *DB) TopIPs(hours, limit int, userID *int) ([]IPTrafficStats, error) {
	if limit <= 0 {
		limit = 10
	}

	var (
		rows *sql.Rows
		err  error
	)
	if userID != nil {
		rows, err = db.conn.Query(
			`SELECT cl.ip,
			        cl.user_id,
			        COALESCE(u.username, '') AS name,
			        COUNT(*) AS n,
			        COALESCE(SUM(cl.bytes_sent), 0) AS bs,
			        COALESCE(SUM(cl.bytes_received), 0) AS br
			 FROM connection_logs cl
			 LEFT JOIN users u ON u.id = cl.user_id
			 WHERE cl.user_id = ? AND cl.created_at >= datetime('now', ?)
			   AND `+nonLoopbackClWhere+`
			 GROUP BY cl.ip ORDER BY (bs + br) DESC, n DESC LIMIT ?`, *userID, hoursClause(hours), limit,
		)
	} else {
		rows, err = db.conn.Query(
			`SELECT cl.ip,
			        cl.user_id,
			        COALESCE(u.username, 'unattributed') AS name,
			        COUNT(*) AS n,
			        COALESCE(SUM(cl.bytes_sent), 0) AS bs,
			        COALESCE(SUM(cl.bytes_received), 0) AS br
			 FROM connection_logs cl
			 LEFT JOIN users u ON u.id = cl.user_id
			 WHERE cl.created_at >= datetime('now', ?)
			   AND `+nonLoopbackClWhere+`
			 GROUP BY cl.ip ORDER BY (bs + br) DESC, n DESC LIMIT ?`, hoursClause(hours), limit,
		)
	}

	if err != nil {
		return nil, fmt.Errorf("top ips: %w", err)
	}

	defer rows.Close()

	var out []IPTrafficStats

	for rows.Next() {
		var st IPTrafficStats
		if err := rows.Scan(&st.IP, &st.UserID, &st.Username, &st.Connections, &st.BytesSent, &st.BytesReceived); err != nil {
			return nil, err
		}

		st.TotalBytes = st.BytesSent + st.BytesReceived
		out = append(out, st)
	}

	return out, rows.Err()
}

// TrafficTotals returns total connections, unique client IPs (excluding loopback), and total bytes in-window.
func (db *DB) TrafficTotals(hours int) (connections, uniqueIPs, bytesSent, bytesReceived int64, err error) {
	err = db.conn.QueryRow(
		`SELECT COUNT(*),
		        COUNT(DISTINCT ip),
		        COALESCE(SUM(bytes_sent), 0),
		        COALESCE(SUM(bytes_received), 0)
		 FROM connection_logs
		 WHERE created_at >= datetime('now', ?) AND `+nonLoopbackWhere, hoursClause(hours),
	).Scan(&connections, &uniqueIPs, &bytesSent, &bytesReceived)

	return connections, uniqueIPs, bytesSent, bytesReceived, err
}

// UserTrafficTotals returns one account's connection count, distinct domains, and bytes transferred over the window.
func (db *DB) UserTrafficTotals(hours, userID int) (connections, uniqueDomains, bytesSent, bytesReceived int64, err error) {
	err = db.conn.QueryRow(
		`SELECT COUNT(*), COUNT(DISTINCT domain), COALESCE(SUM(bytes_sent), 0), COALESCE(SUM(bytes_received), 0)
		 FROM connection_logs
		 WHERE user_id = ? AND created_at >= datetime('now', ?) AND `+nonLoopbackWhere,
		userID, hoursClause(hours),
	).Scan(&connections, &uniqueDomains, &bytesSent, &bytesReceived)

	return connections, uniqueDomains, bytesSent, bytesReceived, err
}

// AllUsersTotalDataUsage returns total data usage (all-time bytes transferred) mapped by user ID.
func (db *DB) AllUsersTotalDataUsage() (map[int]int64, error) {
	rows, err := db.conn.Query(`
		SELECT user_id, COALESCE(SUM(bytes_sent + bytes_received), 0)
		FROM connection_logs
		WHERE user_id IS NOT NULL AND ` + nonLoopbackWhere + `
		GROUP BY user_id
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[int]int64)

	for rows.Next() {
		var (
			uid   int
			total int64
		)
		if err := rows.Scan(&uid, &total); err != nil {
			return nil, err
		}

		out[uid] = total
	}

	return out, rows.Err()
}

// UserTotalDataUsage returns all-time total bytes transferred for one user.
func (db *DB) UserTotalDataUsage(userID int) (int64, error) {
	var total int64

	err := db.conn.QueryRow(
		`SELECT COALESCE(SUM(bytes_sent + bytes_received), 0)
		 FROM connection_logs
		 WHERE user_id = ? AND `+nonLoopbackWhere, userID,
	).Scan(&total)

	return total, err
}

// UserUsageAndLimit returns the user's all-time data usage and their configured
// data limit in one query. Used by the SNI router to enforce quotas.
func (db *DB) UserUsageAndLimit(userID int) (usage, limit int64, err error) {
	err = db.conn.QueryRow(
		`SELECT u.data_limit,
		        COALESCE((SELECT SUM(bytes_sent + bytes_received) FROM connection_logs cl
		                  WHERE cl.user_id = u.id AND `+nonLoopbackClWhere+`), 0)
		 FROM users u WHERE u.id = ?`, userID,
	).Scan(&limit, &usage)
	if err == sql.ErrNoRows {
		return 0, 0, nil
	}

	return usage, limit, err
}

// AllUsersDataUsageRange returns total data usage (bytes transferred) per user
// within an inclusive [from, to] window, keyed by user ID.
func (db *DB) AllUsersDataUsageRange(from, to time.Time) (map[int]int64, error) {
	rows, err := db.conn.Query(`
		SELECT user_id, COALESCE(SUM(bytes_sent + bytes_received), 0)
		FROM connection_logs
		WHERE user_id IS NOT NULL AND created_at >= ? AND created_at <= ?
		  AND `+nonLoopbackWhere+`
		GROUP BY user_id`,
		from.Format(dbTimeFormat), to.Format(dbTimeFormat),
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[int]int64)

	for rows.Next() {
		var (
			uid   int
			total int64
		)
		if err := rows.Scan(&uid, &total); err != nil {
			return nil, err
		}

		out[uid] = total
	}

	return out, rows.Err()
}

// RecentConnections returns the newest connections with usernames and byte counts attached, excluding loopback.
func (db *DB) RecentConnections(limit int) ([]ConnectionLog, error) {
	if limit <= 0 {
		limit = 20
	}

	rows, err := db.conn.Query(
		`SELECT cl.id, cl.ip, cl.user_id, COALESCE(u.username, ''), cl.domain,
		        COALESCE(cl.bytes_sent, 0), COALESCE(cl.bytes_received, 0), cl.created_at
		 FROM connection_logs cl
		 LEFT JOIN users u ON u.id = cl.user_id
		 WHERE `+nonLoopbackClWhere+`
		 ORDER BY cl.id DESC LIMIT ?`, limit,
	)
	if err != nil {
		return nil, fmt.Errorf("recent connections: %w", err)
	}
	defer rows.Close()

	var out []ConnectionLog

	for rows.Next() {
		var l ConnectionLog
		if err := rows.Scan(&l.ID, &l.IP, &l.UserID, &l.Username, &l.Domain, &l.BytesSent, &l.BytesReceived, &l.CreatedAt); err != nil {
			return nil, err
		}

		l.TotalBytes = l.BytesSent + l.BytesReceived
		out = append(out, l)
	}

	return out, rows.Err()
}

// GetConnectionLogsByUser returns a user's newest connections with byte counts attached, excluding loopback.
func (db *DB) GetConnectionLogsByUser(userID, limit int) ([]ConnectionLog, error) {
	if limit <= 0 {
		limit = 20
	}

	rows, err := db.conn.Query(
		`SELECT id, ip, user_id, domain,
		        COALESCE(bytes_sent, 0), COALESCE(bytes_received, 0), created_at
		 FROM connection_logs
		 WHERE user_id = ?
		   AND `+nonLoopbackWhere+`
		 ORDER BY id DESC LIMIT ?`, userID, limit,
	)
	if err != nil {
		return nil, fmt.Errorf("connection logs by user: %w", err)
	}
	defer rows.Close()

	var out []ConnectionLog

	for rows.Next() {
		var l ConnectionLog
		if err := rows.Scan(&l.ID, &l.IP, &l.UserID, &l.Domain, &l.BytesSent, &l.BytesReceived, &l.CreatedAt); err != nil {
			return nil, err
		}

		l.TotalBytes = l.BytesSent + l.BytesReceived
		out = append(out, l)
	}

	return out, rows.Err()
}

// CountConnectionLogs reports the all-time row count (health checks).
func (db *DB) CountConnectionLogs(out *int) error {
	return db.conn.QueryRow(`SELECT COUNT(*) FROM connection_logs WHERE ` + nonLoopbackWhere).Scan(out)
}

// PruneConnectionLogs deletes rows older than the given number of days.
func (db *DB) PruneConnectionLogs(keepDays int) (int64, error) {
	res, err := db.conn.Exec(
		`DELETE FROM connection_logs WHERE created_at < datetime('now', ?)`,
		fmt.Sprintf("-%d days", keepDays),
	)
	if err != nil {
		return 0, fmt.Errorf("prune connection logs: %w", err)
	}

	n, err := res.RowsAffected()

	return n, err
}
