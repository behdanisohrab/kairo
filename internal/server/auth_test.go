package server

import (
	"context"
	"kairo/internal/database"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLoginAndContextAuthCache(t *testing.T) {
	srv, _, db := setupTestServerWithDB(t)
	srv.cfg.SessionTTL = 24

	user, err := db.CreateUser("alice", "secret123", database.RoleUser)
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	// Unknown user and wrong password must both fail with 401.
	for _, body := range []string{
		`{"username":"nonexistent","password":"wrong"}`,
		`{"username":"alice","password":"wrong"}`,
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(body))
		rr := httptest.NewRecorder()
		srv.handleLogin(rr, req)

		if rr.Code != http.StatusUnauthorized {
			t.Fatalf("login(%s): status = %d, want 401", body, rr.Code)
		}
	}

	// Valid credentials succeed.
	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"username":"alice","password":"secret123"}`))
	rr := httptest.NewRecorder()
	srv.handleLogin(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("valid login: status = %d, want 200; body=%s", rr.Code, rr.Body.String())
	}

	// authenticateRequest returns the user cached in context without headers or cookies.
	ctxReq := httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
	ctxReq = ctxReq.WithContext(context.WithValue(ctxReq.Context(), authUserKey{}, user))

	got := srv.authenticateRequest(ctxReq)
	if got == nil || got.ID != user.ID {
		t.Fatalf("authenticateRequest from context = %+v, want user ID %d", got, user.ID)
	}
}
