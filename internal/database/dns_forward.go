package database

import (
	"database/sql"
	"fmt"
	"strings"
	"time"
)

func (db *DB) ListDNSForwardRules() ([]DNSForwardRule, error) {
	rows, err := db.conn.Query(`SELECT id, pattern, nameservers, description, created_at FROM dns_forward_rules ORDER BY pattern ASC`)
	if err != nil {
		return nil, fmt.Errorf("list dns forward rules: %w", err)
	}
	defer rows.Close()

	var out []DNSForwardRule

	for rows.Next() {
		var (
			r     DNSForwardRule
			nsStr string
		)
		if err := rows.Scan(&r.ID, &r.Pattern, &nsStr, &r.Description, &r.CreatedAt); err != nil {
			return nil, err
		}

		for _, s := range strings.Split(nsStr, ",") {
			s = strings.TrimSpace(s)
			if s != "" {
				r.Nameservers = append(r.Nameservers, s)
			}
		}

		out = append(out, r)
	}

	return out, rows.Err()
}

func (db *DB) AddDNSForwardRule(pattern string, nameservers []string, description string) (*DNSForwardRule, error) {
	pattern = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(pattern, "*.")))

	pattern = strings.TrimSpace(strings.TrimSuffix(pattern, "."))
	if pattern == "" {
		return nil, fmt.Errorf("empty pattern")
	}

	if len(nameservers) == 0 {
		return nil, fmt.Errorf("at least one nameserver is required")
	}

	nsStr := strings.Join(nameservers, ",")
	now := time.Now().UTC()

	res, err := db.conn.Exec(`
		INSERT INTO dns_forward_rules (pattern, nameservers, description, created_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(pattern) DO UPDATE SET nameservers = excluded.nameservers, description = excluded.description
	`, pattern, nsStr, description, now)
	if err != nil {
		return nil, fmt.Errorf("add dns forward rule: %w", err)
	}

	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}

	return &DNSForwardRule{
		ID:          int(id),
		Pattern:     pattern,
		Nameservers: nameservers,
		Description: description,
		CreatedAt:   now,
	}, nil
}

func (db *DB) RemoveDNSForwardRule(id int) (bool, error) {
	res, err := db.conn.Exec(`DELETE FROM dns_forward_rules WHERE id = ?`, id)
	if err != nil {
		return false, fmt.Errorf("remove dns forward rule: %w", err)
	}

	n, err := res.RowsAffected()

	return n > 0, err
}

func (db *DB) GetDNSForwardRuleByID(id int) (*DNSForwardRule, error) {
	var (
		r     DNSForwardRule
		nsStr string
	)

	err := db.conn.QueryRow(`SELECT id, pattern, nameservers, description, created_at FROM dns_forward_rules WHERE id = ?`, id).
		Scan(&r.ID, &r.Pattern, &nsStr, &r.Description, &r.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	for _, s := range strings.Split(nsStr, ",") {
		s = strings.TrimSpace(s)
		if s != "" {
			r.Nameservers = append(r.Nameservers, s)
		}
	}

	return &r, nil
}
