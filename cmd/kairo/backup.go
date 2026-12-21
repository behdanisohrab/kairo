package main

import (
	"bufio"
	"errors"
	"fmt"
	"kairo/internal/backup"
	"kairo/internal/config"
	"kairo/internal/fileutil"
	"kairo/internal/resolve"
	"kairo/internal/state"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// resolveBackupPassword prefers the flag, then the KAIRO_BACKUP_PASSWORD
// environment variable (handy for cron), then a visible stdin prompt.
func resolveBackupPassword(flagValue, what string) (string, error) {
	if flagValue != "" {
		return flagValue, nil
	}

	if v := os.Getenv("KAIRO_BACKUP_PASSWORD"); v != "" {
		return v, nil
	}

	fmt.Printf("Backup %s (input is visible, prefer the flag or KAIRO_BACKUP_PASSWORD): ", what)

	reader := bufio.NewReader(os.Stdin)

	line, err := reader.ReadString('\n')
	if err != nil && line == "" {
		return "", fmt.Errorf("read password: %w", err)
	}

	return strings.TrimRight(line, "\r\n"), nil
}

// ---------------------------------------------------------------------------
// backup
// ---------------------------------------------------------------------------

type BackupCmd struct {
	configFlag
	Output   string `short:"o" help:"Output .kbk file path." default:"kairo-backup.kbk" type:"path"`
	Password string `short:"p" optional:"" help:"Encryption passphrase (at least 8 characters; prompted or read from KAIRO_BACKUP_PASSWORD if omitted)."`
}

func (b *BackupCmd) Run() error {
	password, err := resolveBackupPassword(b.Password, "passphrase")
	if err != nil {
		return err
	}

	if len(password) < minBackupPassword {
		return fmt.Errorf("passphrase must be at least %d characters", minBackupPassword)
	}

	cfg, err := config.Load(b.Config)
	if err != nil {
		return err
	}

	db, err := openDB(cfg.DataDir)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer db.Close()

	st, err := state.NewState(cfg)
	if err != nil {
		return err
	}

	bundle, err := backup.Capture(db, st, b.Config)
	if err != nil {
		return fmt.Errorf("capture backup: %w", err)
	}

	data, err := backup.Seal([]byte(password), bundle)
	if err != nil {
		return fmt.Errorf("encrypt backup: %w", err)
	}

	out := b.Output
	if ext := filepath.Ext(out); ext != ".kbk" {
		out = strings.TrimSuffix(out, ext) + ".kbk"
	}

	if err := fileutil.AtomicWrite(out, data); err != nil {
		return fmt.Errorf("write backup: %w", err)
	}

	fmt.Printf("backup written: %s (%d bytes)\n", out, len(data))
	fmt.Printf("  created:      %s\n", bundle.CreatedAt.Format(time.RFC3339))
	fmt.Printf("  kairo:        %s (schema v%d)\n", bundle.KairoVersion, bundle.SchemaVersion)
	fmt.Printf("  users:        %d\n", len(bundle.Tables["users"]))
	fmt.Printf("  allowed IPs:  %d\n", len(bundle.Tables["user_allowed_ips"]))
	fmt.Printf("  domains:      %d restricted / %d direct\n", len(bundle.Domains), len(bundle.Direct))
	fmt.Printf("  dns rules:    %d\n", len(bundle.Tables["dns_forward_rules"]))
	fmt.Printf("  requests:     %d domain\n", len(bundle.Tables["domain_requests"]))
	fmt.Printf("  conn logs:    %d\n", len(bundle.Tables["connection_logs"]))
	fmt.Printf("  config.yaml:  %s\n", map[bool]string{true: "included", false: "missing"}[bundle.ConfigYAML != ""])

	return nil
}

// ---------------------------------------------------------------------------
// restore
// ---------------------------------------------------------------------------

type RestoreCmd struct {
	configFlag
	File       string `arg:"" help:"Path to the .kbk backup file." type:"path"`
	Password   string `short:"p" optional:"" help:"Backup passphrase (prompted or read from KAIRO_BACKUP_PASSWORD if omitted)."`
	WithConfig bool   `help:"Replace the whole config.yaml with the backup's copy (default: keep local config)."`
	Force      bool   `short:"f" help:"Skip the confirmation prompt."`
}

func (r *RestoreCmd) Run() error {
	password, err := resolveBackupPassword(r.Password, "passphrase")
	if err != nil {
		return err
	}

	if password == "" {
		return errors.New("empty passphrase")
	}

	data, err := os.ReadFile(r.File)
	if err != nil {
		return fmt.Errorf("read backup file: %w", err)
	}

	bundle, err := backup.Open([]byte(password), data)
	if err != nil {
		return err
	}

	if err := backup.Validate(bundle); err != nil {
		return err
	}

	fmt.Printf("backup created %s with kairo %s (schema v%d)\n", bundle.CreatedAt.Format(time.RFC3339), bundle.KairoVersion, bundle.SchemaVersion)
	fmt.Printf("contains: %d users, %d IPs, %d restricted / %d direct domains, %d connection logs\n",
		len(bundle.Tables["users"]), len(bundle.Tables["user_allowed_ips"]),
		len(bundle.Domains), len(bundle.Direct), len(bundle.Tables["connection_logs"]))

	if !r.Force {
		fmt.Print("This REPLACES all current users, IPs, domains and logs. Type 'yes' to continue: ")

		reader := bufio.NewReader(os.Stdin)

		line, _ := reader.ReadString('\n')
		if strings.TrimSpace(line) != "yes" {
			fmt.Println("aborted.")
			return nil
		}
	}

	cfg, err := config.Load(r.Config)
	if err != nil {
		return err
	}

	db, err := openDB(cfg.DataDir)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer db.Close()

	st, err := state.NewState(cfg)
	if err != nil {
		return err
	}

	result, err := backup.Apply(db, st, bundle, cfg.AdminPassword)
	if err != nil {
		return fmt.Errorf("restore backup: %w", err)
	}

	// CLI restore runs offline; refresh the derived state so a subsequent
	// `kairo run` starts consistent.
	if ips, err := db.DistinctAllowedIPs(); err == nil {
		st.SeedAllowed(ips)
	}

	resolve.FlushCache()

	if r.WithConfig && bundle.ConfigYAML != "" {
		if err := fileutil.AtomicWrite(r.Config, []byte(bundle.ConfigYAML)); err != nil {
			return fmt.Errorf("replace config: %w", err)
		}

		fmt.Println("config.yaml replaced with the backup copy")
	}

	fmt.Printf("restore complete: %d users, %d IPs, %d restricted / %d direct domains\n",
		result.Users, result.IPs, result.Domains, result.Direct)

	return nil
}

// minBackupPassword mirrors the panel-side minimum passphrase length.
const minBackupPassword = 8
