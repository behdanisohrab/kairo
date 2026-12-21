package database

import (
	"path/filepath"
	"testing"
	"time"
)

// Regression test: UpdateUserLastLogin once stored Go's time.Time.String()
// format, which made the next GetUserByID scan fail and silently 401 every
// session-authenticated request after a login.
func TestSessionFlowSurvivesLastLogin(t *testing.T) {
	dir := t.TempDir()

	db, err := Open(filepath.Join(dir, "kairo.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()

	if err := db.EnsureAdmin("admin", "pw"); err != nil {
		t.Fatalf("ensure admin: %v", err)
	}

	admin, err := db.GetUserByUsername("admin")
	if err != nil || admin == nil {
		t.Fatalf("resolve admin: %v", err)
	}

	sess, err := db.CreateSession(admin.ID, "127.0.0.1", "test", 24*time.Hour)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}

	if err := db.UpdateUserLastLogin(admin.ID); err != nil {
		t.Fatalf("update last login: %v", err)
	}

	got, err := db.GetSession(sess.ID)
	if err != nil || got == nil {
		t.Fatalf("get session: %v", err)
	}

	u, err := db.GetUserByID(got.UserID)
	if err != nil {
		t.Fatalf("get user by id after last_login write: %v", err)
	}

	if u == nil || u.Username != "admin" {
		t.Fatalf("expected admin user, got %+v", u)
	}

	if u.LastLogin == nil {
		t.Fatal("last_login was not persisted as a scannable time")
	}
}
