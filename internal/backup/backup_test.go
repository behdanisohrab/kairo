package backup

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"kairo/internal/config"
	"kairo/internal/database"
	"kairo/internal/state"
	"path/filepath"
	"testing"
	"time"
)

func sampleBundle() *Bundle {
	return &Bundle{
		FormatVersion: FormatVersion,
		KairoVersion:  "0.3.2",
		SchemaVersion: 6,
		CreatedAt:     time.Now().UTC(),
		Tables: map[string][]RawRow{
			"users": {
				{"id": int64(1), "username": "admin", "password_hash": "$2a$10$abc", "api_key": "k1", "role": "admin", "rate_limit": int64(0), "ip_limit": int64(0)},
				{"id": int64(2), "username": "alice", "password_hash": "$2a$10$def", "api_key": "k2", "role": "user", "rate_limit": int64(50), "ip_limit": int64(2)},
			},
			"connection_logs": {
				{"id": int64(1), "ip": "1.2.3.4", "domain": "example.org", "bytes_sent": int64(100), "bytes_received": int64(200)},
			},
		},
		Domains:    []string{"example.com", "b.com", "a.com"},
		Direct:     []string{"speedtest.net"},
		ConfigYAML: "host: example.com\ndata_dir: /data\n",
	}
}

func TestSealOpenRoundtrip(t *testing.T) {
	orig := sampleBundle()

	data, err := Seal([]byte("correct horse battery"), orig)
	if err != nil {
		t.Fatalf("seal: %v", err)
	}

	if !bytes.HasPrefix(data, []byte(formatMagic)) {
		t.Fatalf("missing magic prefix: %x", data[:4])
	}

	got, err := Open([]byte("correct horse battery"), data)
	if err != nil {
		t.Fatalf("open: %v", err)
	}

	if got.KairoVersion != orig.KairoVersion || got.SchemaVersion != orig.SchemaVersion {
		t.Fatalf("bundle metadata mismatch: %+v", got)
	}

	if len(got.Tables["users"]) != 2 || len(got.Tables["connection_logs"]) != 1 {
		t.Fatalf("table rows mismatch: %+v", got.Tables)
	}

	if len(got.Domains) != 3 || len(got.Direct) != 1 || got.ConfigYAML == "" {
		t.Fatalf("bundle payload mismatch: %+v", got)
	}

	s := Summarize(got)
	if s.Users != 2 || s.IPs != 0 || s.Domains != 3 || s.ConnectionLogs != 1 || !s.HasConfig {
		t.Fatalf("summary mismatch: %+v", s)
	}
}

func TestOpenWrongPassword(t *testing.T) {
	data, err := Seal([]byte("correct password"), sampleBundle())
	if err != nil {
		t.Fatalf("seal: %v", err)
	}

	if _, err := Open([]byte("wrong password"), data); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("want ErrWrongPassword, got %v", err)
	}
}

func TestOpenTamperedHeaderRejected(t *testing.T) {
	data, err := Seal([]byte("correct password"), sampleBundle())
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	// Flip a bit in the salt (part of the authenticated header AAD).
	tampered := append([]byte(nil), data...)

	tampered[len(formatMagic)] ^= 0x01
	if _, err := Open([]byte("correct password"), tampered); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("want ErrWrongPassword for tampered header, got %v", err)
	}
}

func TestOpenLegacyV1Backup(t *testing.T) {
	orig := sampleBundle()

	payload, err := json.Marshal(orig)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	var compressed bytes.Buffer

	zw := gzip.NewWriter(&compressed)
	_, _ = zw.Write(payload)
	_ = zw.Close()

	salt := bytes.Repeat([]byte{0x11}, saltLen)
	nonce := bytes.Repeat([]byte{0x22}, nonceLen)
	// Simulate a legacy v1 backup created on a 2-CPU host (threads=2, nil AAD).
	gcm, err := newGCM(deriveKey([]byte("legacy-pass"), salt, 2))
	if err != nil {
		t.Fatalf("newGCM: %v", err)
	}

	var legacy []byte

	legacy = append(legacy, legacyFormatMagic...)
	legacy = append(legacy, salt...)
	legacy = append(legacy, nonce...)
	legacy = gcm.Seal(legacy, nonce, compressed.Bytes(), nil)

	got, err := Open([]byte("legacy-pass"), legacy)
	if err != nil {
		t.Fatalf("open legacy v1 backup: %v", err)
	}

	if got.KairoVersion != orig.KairoVersion || len(got.Domains) != len(orig.Domains) {
		t.Fatalf("legacy bundle mismatch: %+v", got)
	}
}

func TestOpenInvalidFormat(t *testing.T) {
	if _, err := Open([]byte("x"), []byte("NOTKAIRO-invalid")); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("want ErrInvalidFormat for bad magic, got %v", err)
	}

	data, err := Seal([]byte("some password"), sampleBundle())
	if err != nil {
		t.Fatalf("seal: %v", err)
	}

	if _, err := Open([]byte("some password"), data[:10]); !errors.Is(err, ErrInvalidFormat) {
		t.Fatalf("want ErrInvalidFormat for truncated file, got %v", err)
	}
}

func captureApplyFixture(t *testing.T) (*database.DB, *state.State) {
	t.Helper()
	dir := t.TempDir()

	db, err := database.Open(filepath.Join(dir, "kairo.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}

	t.Cleanup(func() { db.Close() })

	if err := db.EnsureAdmin("admin", "pw-admin"); err != nil {
		t.Fatalf("ensure admin: %v", err)
	}

	alice, err := db.CreateUserWithRateLimitAndIpLimit("alice", "pw", "user", 50, 2)
	if err != nil {
		t.Fatalf("create user: %v", err)
	}

	if err := db.AddUserIP(alice.ID, "10.0.0.1"); err != nil {
		t.Fatalf("add ip: %v", err)
	}

	if _, err := db.AddDNSForwardRule("example.com", []string{"1.1.1.1"}, ""); err != nil {
		t.Fatalf("add dns rule: %v", err)
	}

	cfg := &config.Config{DataDir: dir}

	st, err := state.NewState(cfg)
	if err != nil {
		t.Fatalf("new state: %v", err)
	}

	if _, err := st.AddRestrictedBatch([]string{"example.com", "test.org"}); err != nil {
		t.Fatalf("add restricted: %v", err)
	}

	if _, err := st.AddDirectBatch([]string{"speedtest.net"}); err != nil {
		t.Fatalf("add direct: %v", err)
	}

	return db, st
}

func TestCaptureApplyRoundtrip(t *testing.T) {
	srcDB, srcState := captureApplyFixture(t)

	bundle, err := Capture(srcDB, srcState, "")
	if err != nil {
		t.Fatalf("capture: %v", err)
	}

	if len(bundle.Tables["users"]) != 2 || len(bundle.Tables["user_allowed_ips"]) != 1 {
		t.Fatalf("capture counts mismatch: users=%d ips=%d", len(bundle.Tables["users"]), len(bundle.Tables["user_allowed_ips"]))
	}

	if len(bundle.Domains) != 2 || len(bundle.Direct) != 1 {
		t.Fatalf("capture lists mismatch: %+v", bundle)
	}

	dstDB, dstState := captureApplyFixture(t)
	if _, err := dstState.AddRestrictedBatch([]string{"leftover.example"}); err != nil {
		t.Fatalf("pollute dst state: %v", err)
	}

	res, err := Apply(dstDB, dstState, bundle, "pw-admin")
	if err != nil {
		t.Fatalf("apply: %v", err)
	}

	if res.Users != 2 || res.IPs != 1 || res.Domains != 2 || res.Direct != 1 {
		t.Fatalf("restore result mismatch: %+v", res)
	}

	if dstState.IsRestricted("leftover.example") {
		t.Fatal("stale domain survived restore")
	}

	if !dstState.IsRestricted("example.com") || !dstState.IsDirect("speedtest.net") {
		t.Fatal("backup domains missing after restore")
	}

	if ips, err := dstDB.DistinctAllowedIPs(); err != nil {
		t.Fatalf("distinct IPs after restore: %v", err)
	} else {
		dstState.SeedAllowed(ips)
	}

	if got := dstState.AllowedCount(); got != 1 {
		t.Fatalf("allowlist not seeded from restored DB: %d", got)
	}

	if _, err := dstDB.GetUserByUsername("admin"); err != nil {
		t.Fatalf("admin missing after restore: %v", err)
	}
}

func TestApplyRejectsNewerFormat(t *testing.T) {
	db, st := captureApplyFixture(t)
	b := sampleBundle()

	b.FormatVersion = FormatVersion + 1
	if _, err := Apply(db, st, b, "pw"); err == nil {
		t.Fatal("expected error for newer format version")
	}

	if err := Validate(b); err == nil {
		t.Fatal("expected Validate to reject newer format version")
	}
}
