package database

import (
	"database/sql"
	"fmt"
	"net"
	"strings"
)

func (db *DB) ListUserIPs(userID int) ([]UserAllowedIP, error) {
	rows, err := db.conn.Query(`SELECT id, user_id, ip, created_at FROM user_allowed_ips WHERE user_id = ? ORDER BY created_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []UserAllowedIP

	for rows.Next() {
		var r UserAllowedIP
		if err := rows.Scan(&r.ID, &r.UserID, &r.IP, &r.CreatedAt); err != nil {
			return nil, err
		}

		r.IsCIDR = strings.Contains(r.IP, "/")
		out = append(out, r)
	}

	return out, rows.Err()
}

func (db *DB) GetUserIPStrings(userID int) ([]string, error) {
	rows, err := db.conn.Query(`SELECT ip FROM user_allowed_ips WHERE user_id = ?`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []string

	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}

		out = append(out, s)
	}

	return out, rows.Err()
}

func (db *DB) ListAllUserIPs() ([]UserAllowedIP, error) {
	rows, err := db.conn.Query(`
		SELECT uai.id, uai.user_id, u.username, uai.ip, uai.created_at
		FROM user_allowed_ips uai JOIN users u ON u.id = uai.user_id
		ORDER BY uai.created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []UserAllowedIP

	for rows.Next() {
		var r UserAllowedIP
		if err := rows.Scan(&r.ID, &r.UserID, &r.Username, &r.IP, &r.CreatedAt); err != nil {
			return nil, err
		}

		r.IsCIDR = strings.Contains(r.IP, "/")
		out = append(out, r)
	}

	return out, rows.Err()
}

func (db *DB) ListUserIPsFiltered(userID *int, allowedUserIDs []int, search string) ([]UserAllowedIP, error) {
	// If caller is scoped admin with no allowed users, return empty list immediately.
	if userID == nil && allowedUserIDs != nil && len(allowedUserIDs) == 0 {
		return []UserAllowedIP{}, nil
	}

	query := `
		SELECT uai.id, uai.user_id, u.username, uai.ip, uai.created_at
		FROM user_allowed_ips uai JOIN users u ON u.id = uai.user_id
		WHERE 1=1`

	var args []interface{}

	if userID != nil {
		query += ` AND uai.user_id = ?`

		args = append(args, *userID)
	} else if len(allowedUserIDs) > 0 {
		placeholders := make([]string, len(allowedUserIDs))
		for i, uid := range allowedUserIDs {
			placeholders[i] = "?"

			args = append(args, uid)
		}

		query += fmt.Sprintf(` AND uai.user_id IN (%s)`, strings.Join(placeholders, ","))
	}

	if search = strings.TrimSpace(search); search != "" {
		query += ` AND (u.username LIKE ? OR uai.ip LIKE ?)`
		like := "%" + search + "%"
		args = append(args, like, like)
	}

	query += ` ORDER BY uai.created_at DESC`

	rows, err := db.conn.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []UserAllowedIP

	for rows.Next() {
		var r UserAllowedIP
		if err := rows.Scan(&r.ID, &r.UserID, &r.Username, &r.IP, &r.CreatedAt); err != nil {
			return nil, err
		}

		r.IsCIDR = strings.Contains(r.IP, "/")
		out = append(out, r)
	}

	return out, rows.Err()
}

func (db *DB) CountUserIPs(userID int) (int, error) {
	var c int

	err := db.conn.QueryRow(`SELECT COUNT(*) FROM user_allowed_ips WHERE user_id = ?`, userID).Scan(&c)

	return c, err
}

func (db *DB) IsIPAllowlistedForUser(userID int, ip string) (bool, error) {
	var c int

	err := db.conn.QueryRow(`SELECT COUNT(*) FROM user_allowed_ips WHERE user_id = ? AND ip = ?`, userID, ip).Scan(&c)
	if err != nil {
		return false, err
	}

	if c > 0 {
		return true, nil
	}
	// Also check if ip is within a CIDR owned by this user
	parsed := net.ParseIP(ip)
	if parsed == nil {
		return false, nil
	}

	rows, err := db.conn.Query(`SELECT ip FROM user_allowed_ips WHERE user_id = ? AND ip LIKE '%/%'`, userID)
	if err != nil {
		return false, err
	}
	defer rows.Close()

	for rows.Next() {
		var cidr string
		if err := rows.Scan(&cidr); err == nil {
			if _, ipnet, err := net.ParseCIDR(cidr); err == nil && ipnet.Contains(parsed) {
				return true, nil
			}
		}
	}

	return false, rows.Err()
}

func (db *DB) IsIPAllowlistedAny(ip string) (bool, error) {
	var c int

	err := db.conn.QueryRow(`SELECT COUNT(*) FROM user_allowed_ips WHERE ip = ?`, ip).Scan(&c)
	if err != nil {
		return false, err
	}

	if c > 0 {
		return true, nil
	}
	// Check CIDR matches if ip is a single IP address
	parsed := net.ParseIP(ip)
	if parsed == nil {
		return false, nil
	}

	rows, err := db.conn.Query(`SELECT ip FROM user_allowed_ips WHERE ip LIKE '%/%'`)
	if err != nil {
		return false, err
	}
	defer rows.Close()

	for rows.Next() {
		var cidr string
		if err := rows.Scan(&cidr); err == nil {
			if _, ipnet, err := net.ParseCIDR(cidr); err == nil && ipnet.Contains(parsed) {
				return true, nil
			}
		}
	}

	return false, rows.Err()
}

func (db *DB) AddUserIP(userID int, ip string) error {
	_, err := db.conn.Exec(`INSERT INTO user_allowed_ips (user_id, ip) VALUES (?, ?)`, userID, ip)
	if err != nil {
		return fmt.Errorf("add user ip: %w", err)
	}

	return nil
}

func (db *DB) RemoveUserIP(userID int, ip string) (bool, error) {
	res, err := db.conn.Exec(`DELETE FROM user_allowed_ips WHERE user_id = ? AND ip = ?`, userID, ip)
	if err != nil {
		return false, err
	}

	n, _ := res.RowsAffected()

	return n > 0, nil
}

func (db *DB) RemoveUserIPByID(id int) (bool, error) {
	res, err := db.conn.Exec(`DELETE FROM user_allowed_ips WHERE id = ?`, id)
	if err != nil {
		return false, err
	}

	n, _ := res.RowsAffected()

	return n > 0, nil
}

func (db *DB) RemoveUserIPAny(ip string) (bool, error) {
	res, err := db.conn.Exec(`DELETE FROM user_allowed_ips WHERE ip = ?`, ip)
	if err != nil {
		return false, err
	}

	n, _ := res.RowsAffected()

	return n > 0, nil
}

func (db *DB) GetUserIPByID(id int) (*UserAllowedIP, error) {
	var r UserAllowedIP

	err := db.conn.QueryRow(`SELECT id, user_id, ip, created_at FROM user_allowed_ips WHERE id = ?`, id).Scan(&r.ID, &r.UserID, &r.IP, &r.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	r.IsCIDR = strings.Contains(r.IP, "/")

	return &r, nil
}

// AddUserIPIfAbsent inserts the IP for the user unless that (user, ip) pair is
// already stored. It reports whether a row was inserted.
func (db *DB) AddUserIPIfAbsent(userID int, ip string) (bool, error) {
	res, err := db.conn.Exec(
		`INSERT INTO user_allowed_ips (user_id, ip) VALUES (?, ?)
		 ON CONFLICT(user_id, ip) DO NOTHING`, userID, ip,
	)
	if err != nil {
		return false, fmt.Errorf("add user ip if absent: %w", err)
	}

	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("add user ip if absent: %w", err)
	}

	return n > 0, nil
}

// DistinctAllowedIPs returns every allowlisted IP across all users, sorted,
// deduplicated. This union is what DNS and SNI routing gate on.
func (db *DB) DistinctAllowedIPs() ([]string, error) {
	rows, err := db.conn.Query(`SELECT DISTINCT ip FROM user_allowed_ips ORDER BY ip`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []string

	for rows.Next() {
		var ip string
		if err := rows.Scan(&ip); err != nil {
			return nil, err
		}

		out = append(out, ip)
	}

	return out, rows.Err()
}
