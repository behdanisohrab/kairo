package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"kairo/internal/config"
	"kairo/internal/database"
	"kairo/internal/metrics"
	"kairo/internal/state"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/miekg/dns"
)

func setupTestServerWithDB(t *testing.T) (*Server, *state.State, *database.DB) {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "test.db")

	db, err := database.Open(dbPath)
	if err != nil {
		t.Fatalf("database.Open: %v", err)
	}

	t.Cleanup(func() { db.Close() })

	st, err := state.NewState(&config.Config{DataDir: dir})
	if err != nil {
		t.Fatalf("NewState: %v", err)
	}

	m := metrics.New(func() int { return st.AllowedCount() }, func() int { return st.RestrictedCount() })
	cfg := &config.Config{
		VPSIP:  "203.0.113.10",
		TTL:    60,
		APIKey: "supersecretadmin",
	}
	srv := New(cfg, st, "test", m, nil)
	srv.SetDB(db)

	return srv, st, db
}

func TestCIDRAllowlistAndAdminRestriction(t *testing.T) {
	srv, st, db := setupTestServerWithDB(t)

	// Create a regular user and an admin user
	regularUser, err := db.CreateUser("regular", "password123", database.RoleUser)
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	adminUser, err := db.CreateUser("subadmin", "password123", database.RoleAdmin)
	if err != nil {
		t.Fatalf("CreateUser admin: %v", err)
	}

	// 1. Regular user tries to add a CIDR -> 403 Forbidden
	reqBody := `{"ip":"192.168.100.0/24"}`
	req := httptest.NewRequest(http.MethodPost, "/api/me/ips", bytes.NewBufferString(reqBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", regularUser.APIKey)

	w := httptest.NewRecorder()
	srv.handleAPI(w, req)

	if w.Code != http.StatusForbidden {
		t.Errorf("regular user adding CIDR: code = %d, want 403; body=%s", w.Code, w.Body.String())
	}

	// 2. Regular user adds a single IP -> 200 OK
	reqBody = `{"ip":"192.168.100.5"}`
	req = httptest.NewRequest(http.MethodPost, "/api/me/ips", bytes.NewBufferString(reqBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", regularUser.APIKey)

	w = httptest.NewRecorder()
	srv.handleAPI(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("regular user adding single IP: code = %d, want 200; body=%s", w.Code, w.Body.String())
	}

	if !st.IsAllowedIP(net.ParseIP("192.168.100.5")) {
		t.Errorf("IP 192.168.100.5 was not added to state")
	}

	// 3. Admin user adds a CIDR -> 200 OK
	reqBody = `{"ip":"10.200.0.0/16"}`
	req = httptest.NewRequest(http.MethodPost, "/api/me/ips", bytes.NewBufferString(reqBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", adminUser.APIKey)

	w = httptest.NewRecorder()
	srv.handleAPI(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("admin adding CIDR: code = %d, want 200; body=%s", w.Code, w.Body.String())
	}

	// Verify state allowed checks
	if !st.IsAllowedIP(net.ParseIP("10.200.42.1")) {
		t.Errorf("IP 10.200.42.1 within 10.200.0.0/16 should be allowed")
	}

	if st.IsAllowedIP(net.ParseIP("10.201.0.1")) {
		t.Errorf("IP 10.201.0.1 outside 10.200.0.0/16 should NOT be allowed")
	}

	// Verify DNS query behavior for CIDR
	_, _ = st.AddRestricted("vpn.example.com")
	q := new(dns.Msg)
	q.SetQuestion("vpn.example.com.", dns.TypeA)

	resp := srv.processQuery(q, net.ParseIP("10.200.55.99"))
	if len(resp.Answer) == 0 {
		t.Fatalf("expected VPS IP answer for IP in allowed CIDR")
	}

	aRecord, ok := resp.Answer[0].(*dns.A)
	if !ok || aRecord.A.String() != srv.cfg.VPSIP {
		t.Errorf("got answer %v, want VPS IP %s", resp.Answer[0], srv.cfg.VPSIP)
	}

	// Verify user connection attribution from CIDR
	uid, ok, err := db.GetUserIDByAllowedIP("10.200.55.99")
	if err != nil || !ok || uid != adminUser.ID {
		t.Errorf("GetUserIDByAllowedIP for CIDR member: uid=%d, ok=%v, want uid=%d", uid, ok, adminUser.ID)
	}
}

func TestAdminIPsAndDNSForwardsAPI(t *testing.T) {
	srv, _, db := setupTestServerWithDB(t)

	// Admin user
	admin, err := db.CreateUser("mainadmin", "password123", database.RoleAdmin)
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	user1, err := db.CreateUser("client1", "password123", database.RoleUser)
	if err != nil {
		t.Fatalf("CreateUser client1: %v", err)
	}

	// 1. Admin adds IP for client1 via /api/admin/ips
	body := map[string]interface{}{
		"user_id": user1.ID,
		"ip":      "172.16.50.0/24",
	}
	b, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/api/admin/ips", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", admin.APIKey)

	w := httptest.NewRecorder()
	srv.handleAPI(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("admin add IP: %d %s", w.Code, w.Body.String())
	}

	// 2. Admin lists IPs via /api/admin/ips
	req = httptest.NewRequest(http.MethodGet, "/api/admin/ips", nil)
	req.Header.Set("X-API-Key", admin.APIKey)

	w = httptest.NewRecorder()
	srv.handleAPI(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("admin list IPs: %d %s", w.Code, w.Body.String())
	}

	var listResp struct {
		Ok  bool                     `json:"ok"`
		IPs []database.UserAllowedIP `json:"ips"`
	}

	_ = json.Unmarshal(w.Body.Bytes(), &listResp)
	if len(listResp.IPs) != 1 || !listResp.IPs[0].IsCIDR || listResp.IPs[0].IP != "172.16.50.0/24" {
		t.Errorf("unexpected IPs list: %+v", listResp.IPs)
	}

	// 3. Admin deletes IP via /api/admin/ips/:id
	ipID := listResp.IPs[0].ID
	delReq := httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/api/admin/ips/%d", ipID), nil)
	delReq.Header.Set("X-API-Key", admin.APIKey)

	w = httptest.NewRecorder()
	srv.handleAPI(w, delReq)

	if w.Code != http.StatusOK {
		t.Fatalf("admin delete IP: %d %s", w.Code, w.Body.String())
	}

	// 4. DNS Forward rules
	fwdBody := map[string]interface{}{
		"pattern":     "local.negin",
		"nameservers": []string{"192.168.1.1:53", "192.168.1.2:53"},
		"description": "Local test DNS",
	}
	b, _ = json.Marshal(fwdBody)
	req = httptest.NewRequest(http.MethodPost, "/api/dns-forwards", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", admin.APIKey)

	w = httptest.NewRecorder()
	srv.handleAPI(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("create dns forward: %d %s", w.Code, w.Body.String())
	}

	// Test pattern matching
	ns, match := srv.matchDNSForward("server.local.negin")
	if !match || len(ns) != 2 || ns[0] != "192.168.1.1:53" {
		t.Errorf("matchDNSForward failed: match=%v, ns=%v", match, ns)
	}

	_, match = srv.matchDNSForward("local.negin")
	if !match {
		t.Errorf("matchDNSForward exact match failed")
	}

	_, match = srv.matchDNSForward("negin.com")
	if match {
		t.Errorf("matchDNSForward should not have matched negin.com")
	}

	// List DNS forwards
	req = httptest.NewRequest(http.MethodGet, "/api/dns-forwards", nil)
	req.Header.Set("X-API-Key", admin.APIKey)

	w = httptest.NewRecorder()
	srv.handleAPI(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("list dns forwards: %d %s", w.Code, w.Body.String())
	}
}
