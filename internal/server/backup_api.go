package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"kairo/internal/backup"
	"kairo/internal/config"
	"kairo/internal/resolve"
	"kairo/internal/sni"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// maxBackupUpload caps .kbk uploads; connection_logs can make backups large,
// but a cap is still needed to keep a malicious upload from exhausting memory.
const maxBackupUpload = 512 << 20 // 512 MB

// minBackupPassword is the minimum passphrase length for new backups.
const minBackupPassword = 8

// handleBackupCreate builds an encrypted .kbk backup and streams it as a
// download. Body: {"password": "...", "password_confirm": "..."}.
func (s *Server) handleBackupCreate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Password        string `json:"password"`
		PasswordConfirm string `json:"password_confirm"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, apiError("invalid json payload"))
		return
	}

	if len(req.Password) < minBackupPassword {
		writeJSON(w, http.StatusBadRequest, apiError(fmt.Sprintf("password must be at least %d characters", minBackupPassword)))
		return
	}

	if req.Password != req.PasswordConfirm {
		writeJSON(w, http.StatusBadRequest, apiError("passwords do not match"))
		return
	}

	bundle, err := backup.Capture(s.db, s.st, s.cfgPath)
	if err != nil {
		slog.Error("backup capture failed", "error", err)
		writeJSON(w, http.StatusInternalServerError, apiError("backup capture failed"))

		return
	}

	data, err := backup.Seal([]byte(req.Password), bundle)
	if err != nil {
		slog.Error("backup encryption failed", "error", err)
		writeJSON(w, http.StatusInternalServerError, apiError("backup encryption failed"))

		return
	}

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="kairo-backup-%s.kbk"`, time.Now().Format("2006-01-02")))
	w.Header().Set("Content-Length", fmt.Sprint(len(data)))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data)

	slog.Info("backup created", "size", len(data), "users", len(bundle.Tables["users"]), "domains", len(bundle.Domains))
}

// readBackupUpload parses a multipart upload with fields "file" and
// "password" (plus any extra form fields) and decrypts the bundle.
func (s *Server) readBackupUpload(w http.ResponseWriter, r *http.Request) (*backup.Bundle, error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBackupUpload)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		return nil, fmt.Errorf("invalid upload: %w", err)
	}

	password := r.PostFormValue("password")
	if password == "" {
		return nil, errors.New("missing password")
	}

	file, _, err := r.FormFile("file")
	if err != nil {
		return nil, fmt.Errorf("missing backup file: %w", err)
	}
	defer file.Close()

	data, err := io.ReadAll(file)
	if err != nil {
		return nil, fmt.Errorf("read backup file: %w", err)
	}

	bundle, err := backup.Open([]byte(password), data)
	if err != nil {
		return nil, err
	}

	if err := backup.Validate(bundle); err != nil {
		return nil, err
	}

	return bundle, nil
}

// handleBackupPreview decrypts an uploaded backup and returns its summary
// without applying anything. Multipart fields: file, password.
func (s *Server) handleBackupPreview(w http.ResponseWriter, r *http.Request) {
	bundle, err := s.readBackupUpload(w, r)
	if err != nil {
		writeBackupError(w, err)
		return
	}

	summary := backup.Summarize(bundle)
	summary.Warnings = append(summary.Warnings, backupWarnings(bundle)...)
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "summary": summary})
}

// handleBackupRestore applies an uploaded backup: database tables, domain
// lists and (optionally) the sni/dns settings sections. The sessions table is
// preserved, so the caller stays logged in. Multipart fields: file, password,
// restore_config ("1"/"0").
func (s *Server) handleBackupRestore(w http.ResponseWriter, r *http.Request) {
	bundle, err := s.readBackupUpload(w, r)
	if err != nil {
		writeBackupError(w, err)
		return
	}

	s.cfgMu.RLock()
	adminPassword := s.cfg.AdminPassword
	s.cfgMu.RUnlock()

	result, err := backup.Apply(s.db, s.st, bundle, adminPassword)
	if err != nil {
		slog.Error("backup restore failed", "error", err)
		writeJSON(w, http.StatusInternalServerError, apiError("restore failed: "+err.Error()))

		return
	}

	// Hot-reload everything that mirrors the replaced state.
	if ips, err := s.db.DistinctAllowedIPs(); err == nil {
		s.st.SeedAllowed(ips)
	}

	resolve.FlushCache()

	_ = s.ReloadDNSForwardRules()

	configApplied := false

	if restoreConfigRequested(r) && bundle.ConfigYAML != "" {
		if err := s.applyBackupSettings(bundle.ConfigYAML); err != nil {
			slog.Warn("applying backup sni/dns settings failed", "error", err)
		} else {
			configApplied = true
		}
	}

	slog.Info("backup restored", "users", result.Users, "ips", result.IPs, "domains", result.Domains, "direct", result.Direct, "config_applied", configApplied)

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":             true,
		"message":        "backup restored successfully",
		"result":         result,
		"config_applied": configApplied,
		"warnings":       backupWarnings(bundle),
	})
}

// applyBackupSettings takes only the sni and dns sections of the bundled
// config and applies them to the live config, persisting them the same way
// handleUpdateSettings does. Infrastructure keys (host, listen, tls, api_key,
// ...) are never touched.
func (s *Server) applyBackupSettings(cfgYAML string) error {
	var partial struct {
		SNI config.SNIConfig `yaml:"sni"`
		DNS config.DNSConfig `yaml:"dns"`
	}
	if err := yaml.Unmarshal([]byte(cfgYAML), &partial); err != nil {
		return fmt.Errorf("parse bundled config: %w", err)
	}

	sniCfg := partial.SNI
	if sniCfg.EnableFragmentation {
		if sniCfg.FragmentSize <= 0 {
			sniCfg.FragmentSize = 2
		} else if sniCfg.FragmentSize > 64 {
			sniCfg.FragmentSize = 64
		}

		if sniCfg.FragmentDelayMs < 0 {
			sniCfg.FragmentDelayMs = 0
		} else if sniCfg.FragmentDelayMs > 100 {
			sniCfg.FragmentDelayMs = 100
		}
	}

	s.cfgMu.Lock()
	s.cfg.SNI = sniCfg
	s.cfg.DNS = partial.DNS
	s.cfgMu.Unlock()
	sni.Configure(sniCfg)
	resolve.Configure(partial.DNS.FastestRacing, partial.DNS.ServeStale)

	if s.cfgPath != "" {
		if err := s.saveConfigLocked(sniCfg, partial.DNS); err != nil {
			slog.Warn("persisting restored settings failed", "path", s.cfgPath, "error", err)
		}
	}

	return nil
}

// backupWarnings returns pre-restore cautions derived from bundle content.
func backupWarnings(b *backup.Bundle) []string {
	var warnings []string
	if len(b.Tables["users"]) > 0 {
		warnings = append(warnings, "session table is not restored; other users must log in again with the restored credentials")
	}

	if b.ConfigYAML == "" {
		warnings = append(warnings, "backup contains no config file; local settings are kept")
	}

	return warnings
}

// restoreConfigRequested reports whether the multipart form asked for the
// bundled sni/dns settings to be applied.
func restoreConfigRequested(r *http.Request) bool {
	v := strings.TrimSpace(r.PostFormValue("restore_config"))
	return v == "1" || v == "true" || v == "yes"
}

// writeBackupError maps backup package errors onto API responses without
// leaking internals; passwords are never logged or echoed.
func writeBackupError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, backup.ErrInvalidFormat):
		writeJSON(w, http.StatusBadRequest, apiError("not a valid kairo backup file"))
	case errors.Is(err, backup.ErrWrongPassword):
		writeJSON(w, http.StatusUnauthorized, apiError("wrong password or corrupted backup"))
	default:
		writeJSON(w, http.StatusBadRequest, apiError(err.Error()))
	}
}
