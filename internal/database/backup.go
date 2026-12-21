package database

import (
	"database/sql"
	"fmt"
	"math"
	"strings"
)

// BackupTables is the ordered list of tables captured in a Kairo backup, in
// FK-safe restore order. Sessions are deliberately excluded so an in-flight
// admin session survives a restore, and schema_migrations is tracked
// separately in the bundle header.
var BackupTables = []string{
	"users",
	"user_allowed_ips",
	"dns_forward_rules",
	"domain_requests",
	"connection_logs",
}

// isBackupTable reports whether table is part of the backup whitelist, which
// guards the dynamic SQL below against injected table names.
func isBackupTable(table string) bool {
	for _, t := range BackupTables {
		if t == table {
			return true
		}
	}

	return false
}

// DumpTables reads every row of the named tables as generic column->value
// maps, ordered by rowid so IDs survive a restore untouched. []byte values
// are converted to strings for stable JSON encoding.
func (db *DB) DumpTables(tables []string) (map[string][]map[string]any, error) {
	out := make(map[string][]map[string]any, len(tables))
	for _, table := range tables {
		if !isBackupTable(table) {
			return nil, fmt.Errorf("dump: table %q is not a backup table", table)
		}

		rows, err := db.conn.Query(`SELECT * FROM ` + table + ` ORDER BY rowid ASC`)
		if err != nil {
			return nil, fmt.Errorf("dump %s: %w", table, err)
		}

		cols, err := rows.Columns()
		if err != nil {
			rows.Close()
			return nil, fmt.Errorf("dump %s: %w", table, err)
		}

		var list []map[string]any

		for rows.Next() {
			vals := make([]any, len(cols))

			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}

			if err := rows.Scan(ptrs...); err != nil {
				rows.Close()
				return nil, fmt.Errorf("dump %s: %w", table, err)
			}

			row := make(map[string]any, len(cols))
			for i, c := range cols {
				if b, ok := vals[i].([]byte); ok {
					row[c] = string(b)
				} else {
					row[c] = vals[i]
				}
			}

			list = append(list, row)
		}

		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, fmt.Errorf("dump %s: %w", table, err)
		}

		rows.Close()

		out[table] = list
	}

	return out, nil
}

// RestoreTables replaces the contents of every whitelisted backup table with
// the given rows inside a single transaction. Only columns present in both
// the current schema and the backup row are inserted, so a backup taken on an
// older schema restores cleanly on a newer one. Tables missing from data are
// simply emptied. Returns the number of rows restored per table.
func (db *DB) RestoreTables(data map[string][]map[string]any) (map[string]int, error) {
	tx, err := db.conn.Begin()
	if err != nil {
		return nil, fmt.Errorf("begin restore transaction: %w", err)
	}
	defer tx.Rollback()

	counts := make(map[string]int, len(BackupTables))
	for _, table := range BackupTables {
		cols, err := tableColumns(tx, table)
		if err != nil {
			return nil, err
		}

		colSet := make(map[string]bool, len(cols))
		for _, c := range cols {
			colSet[c] = true
		}

		if _, err := tx.Exec(`DELETE FROM ` + table); err != nil {
			return nil, fmt.Errorf("clear %s: %w", table, err)
		}

		rows := data[table]
		for _, row := range rows {
			var (
				names, placeholders []string
				values              []any
			)

			for _, c := range cols {
				v, ok := row[c]
				if !ok || v == nil {
					continue
				}

				names = append(names, c)
				placeholders = append(placeholders, "?")
				values = append(values, normalizeSQLValue(v))
			}

			if len(names) == 0 {
				continue
			}

			stmt := `INSERT INTO ` + table + ` (` + strings.Join(names, ", ") + `) VALUES (` + strings.Join(placeholders, ", ") + `)`
			if _, err := tx.Exec(stmt, values...); err != nil {
				return nil, fmt.Errorf("restore %s: %w", table, err)
			}
		}

		counts[table] = len(rows)
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit restore: %w", err)
	}

	return counts, nil
}

// tableColumns lists the columns of a table via PRAGMA table_info.
func tableColumns(tx *sql.Tx, table string) ([]string, error) {
	rows, err := tx.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return nil, fmt.Errorf("inspect %s: %w", table, err)
	}
	defer rows.Close()

	var cols []string

	for rows.Next() {
		var (
			cid         int
			name, ctype string
			notnull, pk int
			dflt        sql.NullString
		)
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return nil, fmt.Errorf("inspect %s: %w", table, err)
		}

		cols = append(cols, name)
	}

	return cols, rows.Err()
}

// normalizeSQLValue converts JSON-decoded values into SQLite-friendly ones:
// integral floats (the JSON number type) become integers so explicit rowids
// are stored as INTEGER, not REAL.
func normalizeSQLValue(v any) any {
	switch t := v.(type) {
	case float64:
		if t == math.Trunc(t) && t >= math.MinInt64 && t <= math.MaxInt64 {
			return int64(t)
		}

		return t
	default:
		return v
	}
}
