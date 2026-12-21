package backup

import (
	"fmt"
	"kairo/internal/database"
	"kairo/internal/state"
	"kairo/internal/version"
	"os"
	"time"
)

// Capture builds a full backup bundle from the live database, the in-memory
// domain lists (which mirror domains.txt/direct.txt on disk) and the config
// file at cfgPath.
func Capture(db *database.DB, st *state.State, cfgPath string) (*Bundle, error) {
	tables, err := db.DumpTables(database.BackupTables)
	if err != nil {
		return nil, fmt.Errorf("dump database: %w", err)
	}

	var domains, direct []string
	if st != nil {
		domains = st.RestrictedList()
		direct = st.DirectList()
	}

	schemaVersion := int64(0)

	if applied, err := db.AppliedMigrations(); err == nil {
		for _, m := range applied {
			if int64(m.Version) > schemaVersion {
				schemaVersion = int64(m.Version)
			}
		}
	}

	cfgYAML := ""

	if cfgPath != "" {
		if b, err := os.ReadFile(cfgPath); err == nil {
			cfgYAML = string(b)
		}
		// A missing config file is not fatal: the bundle simply carries no
		// config and restore leaves the local one alone.
	}

	return &Bundle{
		FormatVersion: FormatVersion,
		KairoVersion:  version.Version,
		SchemaVersion: schemaVersion,
		CreatedAt:     time.Now().UTC(),
		Tables:        tables,
		Domains:       domains,
		Direct:        direct,
		ConfigYAML:    cfgYAML,
	}, nil
}
