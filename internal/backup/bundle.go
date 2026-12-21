package backup

import (
	"time"
)

// FormatVersion is the current .kbk bundle schema. Restore code accepts
// bundles of the same or lower format version.
const FormatVersion = 1

// RawRow is one table row captured verbatim: column name -> value. Keeping
// rows schema-agnostic lets a newer binary restore an older backup by
// intersecting columns with its own schema.
type RawRow = map[string]any

// Bundle is the decrypted payload of a .kbk file.
type Bundle struct {
	FormatVersion int                 `json:"format_version"`
	KairoVersion  string              `json:"kairo_version"`
	SchemaVersion int64               `json:"schema_version"`
	CreatedAt     time.Time           `json:"created_at"`
	Tables        map[string][]RawRow `json:"tables"`
	Domains       []string            `json:"domains"`
	Direct        []string            `json:"direct"`
	ConfigYAML    string              `json:"config_yaml,omitempty"`
}

// Summary is the pre-restore preview shown to the admin before anything is
// overwritten.
type Summary struct {
	FormatVersion  int       `json:"format_version"`
	KairoVersion   string    `json:"kairo_version"`
	SchemaVersion  int64     `json:"schema_version"`
	CreatedAt      time.Time `json:"created_at"`
	Users          int       `json:"users"`
	IPs            int       `json:"ips"`
	Domains        int       `json:"domains"`
	Direct         int       `json:"direct"`
	DNSRules       int       `json:"dns_rules"`
	DomainRequests int       `json:"domain_requests"`
	ConnectionLogs int       `json:"connection_logs"`
	HasConfig      bool      `json:"has_config"`
	Warnings       []string  `json:"warnings,omitempty"`
}

// Summarize derives the preview counts from a decrypted bundle.
func Summarize(b *Bundle) Summary {
	s := Summary{
		FormatVersion:  b.FormatVersion,
		KairoVersion:   b.KairoVersion,
		SchemaVersion:  b.SchemaVersion,
		CreatedAt:      b.CreatedAt,
		Domains:        len(b.Domains),
		Direct:         len(b.Direct),
		HasConfig:      b.ConfigYAML != "",
		ConnectionLogs: len(b.Tables["connection_logs"]),
	}
	s.Users = len(b.Tables["users"])
	s.IPs = len(b.Tables["user_allowed_ips"])
	s.DNSRules = len(b.Tables["dns_forward_rules"])
	s.DomainRequests = len(b.Tables["domain_requests"])

	return s
}
