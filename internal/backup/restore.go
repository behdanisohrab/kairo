package backup

import (
	"errors"
	"fmt"
	"kairo/internal/database"
	"kairo/internal/state"
)

// RestoreResult reports what a restore replaced.
type RestoreResult struct {
	Tables  map[string]int `json:"tables"` // table -> restored row count
	Users   int            `json:"users"`
	IPs     int            `json:"ips"`
	Domains int            `json:"domains"`
	Direct  int            `json:"direct"`
}

// Apply replaces the live database tables and the domain lists with the
// bundle's contents. The sessions table is untouched, so the admin performing
// the restore stays logged in. After the database swap the admin user is
// re-ensured so a bundle missing the admin row cannot lock the instance out.
//
// The caller is responsible for the remaining hot-reload hooks (allowlist
// re-seed, DNS caches and forward rules) and any config application.
func Apply(db *database.DB, st *state.State, b *Bundle, adminPassword string) (*RestoreResult, error) {
	if b.FormatVersion > FormatVersion {
		return nil, fmt.Errorf("backup format version %d is newer than supported version %d", b.FormatVersion, FormatVersion)
	}

	counts, err := db.RestoreTables(b.Tables)
	if err != nil {
		return nil, err
	}

	if err := db.EnsureAdmin("admin", adminPassword); err != nil {
		return nil, fmt.Errorf("ensure admin after restore: %w", err)
	}

	if st != nil {
		if err := st.SetAll(b.Domains, b.Direct); err != nil {
			return nil, fmt.Errorf("replace domain lists: %w", err)
		}
	}

	res := &RestoreResult{Tables: counts}
	if st != nil {
		res.Domains = st.RestrictedCount()
		res.Direct = st.DirectCount()
	}

	res.Users = counts["users"]
	res.IPs = counts["user_allowed_ips"]

	return res, nil
}

// Validate checks a decrypted bundle without touching anything, for the
// preview step.
func Validate(b *Bundle) error {
	if b == nil {
		return errors.New("empty bundle")
	}

	if b.FormatVersion > FormatVersion {
		return fmt.Errorf("backup format version %d is newer than supported version %d", b.FormatVersion, FormatVersion)
	}

	return nil
}
