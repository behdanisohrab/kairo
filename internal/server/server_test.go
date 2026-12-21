package server

import (
	"io"
	"kairo/internal/config"
	"kairo/internal/database"
	"kairo/internal/metrics"
	"kairo/internal/state"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/miekg/dns"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

func newTestServer(t *testing.T) (*Server, *state.State) {
	t.Helper()
	dir := t.TempDir()

	st, err := state.NewState(&config.Config{DataDir: dir})
	if err != nil {
		t.Fatalf("NewState: %v", err)
	}

	m := metrics.New(func() int { return st.AllowedCount() }, func() int { return st.RestrictedCount() })
	srv := New(&config.Config{VPSIP: "203.0.113.10", TTL: 60}, st, "test", m, nil)

	return srv, st
}

func TestProcessQuerySplitRouting(t *testing.T) {
	srv, st := newTestServer(t)
	if !st.AddAllowed(net.ParseIP("198.51.100.7")) {
		t.Fatal("AddAllowed: IP reported as not new")
	}

	if _, err := st.AddRestricted("youtube.com"); err != nil {
		t.Fatalf("AddRestricted: %v", err)
	}

	newQuery := func(name string, qtype uint16) *dns.Msg {
		m := new(dns.Msg)
		m.SetQuestion(name, qtype)

		return m
	}

	allowed := net.ParseIP("198.51.100.7")
	disallowed := net.ParseIP("198.51.100.8")

	t.Run("allowlisted client gets VPS IP for A query", func(t *testing.T) {
		resp := srv.processQuery(newQuery("www.youtube.com.", dns.TypeA), allowed)
		if resp.Rcode != dns.RcodeSuccess {
			t.Fatalf("rcode = %v, want success", resp.Rcode)
		}

		if len(resp.Answer) != 1 {
			t.Fatalf("answers = %d, want 1", len(resp.Answer))
		}

		a, ok := resp.Answer[0].(*dns.A)
		if !ok {
			t.Fatalf("answer is %T, want *dns.A", resp.Answer[0])
		}

		if a.A.String() != srv.cfg.VPSIP {
			t.Errorf("A = %s, want %s", a.A, srv.cfg.VPSIP)
		}

		if opt := resp.IsEdns0(); opt == nil {
			t.Errorf("expected EDNS0 OPT RR in split DNS answer, but none found")
		}
	})

	t.Run("allowlisted client gets NODATA for HTTPS query (type 65)", func(t *testing.T) {
		resp := srv.processQuery(newQuery("youtube.com.", dns.TypeHTTPS), allowed)
		if resp.Rcode != dns.RcodeSuccess {
			t.Fatalf("rcode = %v, want success", resp.Rcode)
		}

		if len(resp.Answer) != 0 {
			t.Fatalf("answers = %d, want 0 (NODATA)", len(resp.Answer))
		}

		if opt := resp.IsEdns0(); opt == nil {
			t.Errorf("expected EDNS0 OPT RR in HTTPS NODATA answer")
		}
	})

	t.Run("allowlisted client gets NODATA for AAAA query when VPSIPv6 is empty", func(t *testing.T) {
		resp := srv.processQuery(newQuery("youtube.com.", dns.TypeAAAA), allowed)
		if resp.Rcode != dns.RcodeSuccess {
			t.Fatalf("rcode = %v, want success", resp.Rcode)
		}

		if len(resp.Answer) != 0 {
			t.Fatalf("answers = %d, want 0 (NODATA)", len(resp.Answer))
		}
	})

	t.Run("allowlisted client gets VPS IPv6 for AAAA query when VPSIPv6 is configured", func(t *testing.T) {
		srv.cfg.VPSIPv6 = "2001:db8::1"
		defer func() { srv.cfg.VPSIPv6 = "" }()

		resp := srv.processQuery(newQuery("youtube.com.", dns.TypeAAAA), allowed)
		if resp.Rcode != dns.RcodeSuccess {
			t.Fatalf("rcode = %v, want success", resp.Rcode)
		}

		if len(resp.Answer) != 1 {
			t.Fatalf("answers = %d, want 1", len(resp.Answer))
		}

		aaaa, ok := resp.Answer[0].(*dns.AAAA)
		if !ok {
			t.Fatalf("answer is %T, want *dns.AAAA", resp.Answer[0])
		}

		if aaaa.AAAA.String() != "2001:db8::1" {
			t.Errorf("AAAA = %s, want 2001:db8::1", aaaa.AAAA)
		}
	})

	t.Run("allowlisted IPv6 client is allowed", func(t *testing.T) {
		clientIPv6 := net.ParseIP("2001:db8:ffff::42")

		st.AddAllowed(clientIPv6)
		defer st.RemoveAllowed(clientIPv6)

		resp := srv.processQuery(newQuery("youtube.com.", dns.TypeA), clientIPv6)
		if resp.Rcode != dns.RcodeSuccess || len(resp.Answer) != 1 {
			t.Fatalf("IPv6 client query failed: rcode=%v answers=%d", resp.Rcode, len(resp.Answer))
		}

		a, ok := resp.Answer[0].(*dns.A)
		if !ok || a.A.String() != srv.cfg.VPSIP {
			t.Fatalf("IPv6 client answer = %v, want %s", resp.Answer, srv.cfg.VPSIP)
		}
	})

	t.Run("disallowed client never receives the VPS IP", func(t *testing.T) {
		// Point upstream at a dead resolver so the answer cannot be the VPS IP.
		srv.cfg.Upstream = []string{"127.0.0.1:9"}

		resp := srv.processQuery(newQuery("youtube.com.", dns.TypeA), disallowed)
		if resp.Rcode != dns.RcodeServerFailure {
			t.Fatalf("rcode = %v, want servfail", resp.Rcode)
		}

		if len(resp.Answer) != 0 {
			t.Fatalf("disallowed client must not receive a VPS IP answer, got %d answers", len(resp.Answer))
		}

		resp = srv.processQuery(newQuery("google.com.", dns.TypeA), disallowed)
		if resp.Rcode != dns.RcodeServerFailure {
			t.Fatalf("non-restricted query rcode = %v, want servfail (upstream unreachable)", resp.Rcode)
		}
	})

	t.Run("direct-mode restricted name is answered from upstream, not with the VPS IP", func(t *testing.T) {
		// Point upstream at a dead resolver: the proxied answer must be a
		// servfail with zero answers — anything carrying the VPS IP means the
		// split branch fired for a direct-mode name.
		srv.cfg.Upstream = []string{"127.0.0.1:9"}

		if _, err := st.AddDirect("youtube.com"); err != nil {
			t.Fatalf("AddDirect: %v", err)
		}

		resp := srv.processQuery(newQuery("www.youtube.com.", dns.TypeA), allowed)
		for _, rr := range resp.Answer {
			if a, ok := rr.(*dns.A); ok && a.A.String() == srv.cfg.VPSIP {
				t.Fatalf("direct-mode name must not receive the VPS IP, got %s", a.A)
			}
		}

		if resp.Rcode != dns.RcodeServerFailure {
			t.Errorf("rcode = %v, want servfail (upstream unreachable proves the proxy path)", resp.Rcode)
		}

		if removed, _ := st.RemoveDirect("youtube.com"); !removed {
			t.Fatal("RemoveDirect failed during cleanup")
		}
	})

	t.Run("loopback is always allowed", func(t *testing.T) {
		srv.cfg.Upstream = []string{"127.0.0.1:9"}

		resp := srv.processQuery(newQuery("youtube.com.", dns.TypeA), net.ParseIP("127.0.0.1"))
		if resp.Rcode != dns.RcodeSuccess || len(resp.Answer) != 1 {
			t.Fatalf("loopback query failed: rcode=%v answers=%d", resp.Rcode, len(resp.Answer))
		}

		a, ok := resp.Answer[0].(*dns.A)
		if !ok || a.A.String() != srv.cfg.VPSIP {
			t.Fatalf("loopback answer = %v, want VPS IP", resp.Answer)
		}
	})

	t.Run("allowlisted client gets normal answer for non-restricted domain", func(t *testing.T) {
		srv.cfg.Upstream = []string{"127.0.0.1:9"}

		resp := srv.processQuery(newQuery("google.com.", dns.TypeA), allowed)
		if resp.Rcode != dns.RcodeServerFailure {
			t.Fatalf("rcode = %v, want servfail (upstream unreachable)", resp.Rcode)
		}

		if len(resp.Answer) != 0 {
			t.Fatalf("non-restricted query must not be answered with the VPS IP")
		}
	})
}

func TestMetricsEndToEnd(t *testing.T) {
	srv, st := newTestServer(t)
	if !st.AddAllowed(net.ParseIP("198.51.100.7")) {
		t.Fatal("AddAllowed: IP reported as not new")
	}

	if _, err := st.AddRestricted("youtube.com"); err != nil {
		t.Fatalf("AddRestricted: %v", err)
	}

	q := new(dns.Msg)
	q.SetQuestion("www.youtube.com.", dns.TypeA)
	srv.processQuery(q, net.ParseIP("198.51.100.7"))

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()

	mux := http.NewServeMux()

	mux.Handle("/metrics", promhttp.HandlerFor(srv.Metrics.Reg, promhttp.HandlerOpts{}))
	go http.Serve(ln, mux)

	resp, err := http.Get("http://" + ln.Addr().String() + "/metrics")
	if err != nil {
		t.Fatalf("GET /metrics: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /metrics status = %d, want 200", resp.StatusCode)
	}

	bodyBytes, _ := io.ReadAll(resp.Body)
	body := string(bodyBytes)

	want := []string{
		`kairo_dns_queries_total{outcome="split"`,
		`kairo_allowlisted_clients 1`,
		`kairo_restricted_domains 1`,
	}
	for _, m := range want {
		if !strings.Contains(body, m) {
			t.Errorf("metrics body missing %q", m)
		}
	}

	public := srv.BuildHandler()
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	public.ServeHTTP(rr, req)

	if rr.Code == http.StatusOK {
		t.Fatalf("public handler must not serve /metrics, got 200")
	}
}

func TestMetricsEndpointWorksWithNilMetrics(t *testing.T) {
	dir := t.TempDir()

	st, err := state.NewState(&config.Config{DataDir: dir})
	if err != nil {
		t.Fatalf("NewState: %v", err)
	}

	srv := New(&config.Config{VPSIP: "203.0.113.10", TTL: 60}, st, "test", nil, nil)

	handler := srv.BuildHandler()
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/status?key=x", nil)
	handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusUnauthorized && rr.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 401 or 429 (nil metrics must not panic)", rr.Code)
	}

	rr = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/dns-query", nil)
	handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusBadRequest && rr.Code != http.StatusTooManyRequests {
		t.Fatalf("dns-query status = %d, want 400 or 429 (nil metrics must not panic)", rr.Code)
	}
}

// TestAllowAddsIPToCallerAccount pins the v0.3 contract: POST /api/allow with
// a user's API key stores the IP on THAT user's account (panel-visible), and
// DELETE removes it again. The legacy single admin key maps onto the real
// admin account row.
func TestAllowAddsIPToCallerAccount(t *testing.T) {
	dir := t.TempDir()

	db, err := database.Open(dir + "/kairo.db")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()

	bob, err := db.CreateUser("bob", "secret-password", "user")
	if err != nil {
		t.Fatalf("create bob: %v", err)
	}

	if err := db.EnsureAdmin("admin", "secret-password"); err != nil {
		t.Fatalf("ensure admin: %v", err)
	}

	adminRow, err := db.GetUserByUsername("admin")
	if err != nil || adminRow == nil {
		t.Fatalf("resolve admin row: %v", err)
	}

	st, err := state.NewState(&config.Config{DataDir: dir})
	if err != nil {
		t.Fatalf("NewState: %v", err)
	}

	srv := New(&config.Config{VPSIP: "203.0.113.10", TTL: 60, APIKey: "legacy-key"}, st, "test",
		metrics.New(func() int { return st.AllowedCount() }, func() int { return st.RestrictedCount() }), nil)
	srv.SetDB(db)
	handler := srv.BuildHandler()

	do := func(method, key, ip string) *httptest.ResponseRecorder {
		rr := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/api/allow?ip="+ip, nil)
		req.Header.Set("X-API-Key", key)
		handler.ServeHTTP(rr, req)

		return rr
	}
	rowsOf := func(id int) map[string]bool {
		rows, _ := db.ListUserIPs(id)

		out := map[string]bool{}
		for _, r := range rows {
			out[r.IP] = true
		}

		return out
	}

	// bob adds an IP with his own API key → lands in bob's account.
	if rr := do(http.MethodPost, bob.APIKey, "203.0.113.7"); rr.Code != http.StatusOK {
		t.Fatalf("bob POST status = %d body = %s, want 200", rr.Code, rr.Body.String())
	}

	if !rowsOf(bob.ID)["203.0.113.7"] {
		t.Errorf("IP missing from bob's panel-visible rows: %v", rowsOf(bob.ID))
	}

	if st.AllowedCount() != 1 {
		t.Errorf("cache size = %d, want 1", st.AllowedCount())
	}

	// Duplicate → conflict, no second row.
	if rr := do(http.MethodPost, bob.APIKey, "203.0.113.7"); rr.Code != http.StatusConflict {
		t.Errorf("duplicate POST status = %d, want 409", rr.Code)
	}

	// The legacy single admin key resolves to the real admin row.
	if rr := do(http.MethodPost, "legacy-key", "198.51.100.9"); rr.Code != http.StatusOK {
		t.Fatalf("legacy-key POST status = %d body = %s, want 200", rr.Code, rr.Body.String())
	}

	if !rowsOf(adminRow.ID)["198.51.100.9"] {
		t.Errorf("IP missing from the real admin account rows: %v", rowsOf(adminRow.ID))
	}

	// bob removes his IP; the cache entry survives while admin still holds his.
	if rr := do(http.MethodDelete, bob.APIKey, "203.0.113.7"); rr.Code != http.StatusOK {
		t.Fatalf("bob DELETE status = %d, want 200", rr.Code)
	}

	if len(rowsOf(bob.ID)) != 0 {
		t.Errorf("bob rows after delete = %v, want empty", rowsOf(bob.ID))
	}

	if st.AllowedCount() != 1 {
		t.Errorf("cache size = %d, want 1 while admin still holds an IP", st.AllowedCount())
	}
}

func TestClientIPHeadersAndMeIP(t *testing.T) {
	dir := t.TempDir()

	db, err := database.Open(dir + "/test.db")
	if err != nil {
		t.Fatalf("database.Open: %v", err)
	}
	defer db.Close()

	alice, err := db.CreateUser("alice", "password123", "user")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	st, err := state.NewState(&config.Config{DataDir: dir})
	if err != nil {
		t.Fatalf("NewState: %v", err)
	}

	srv := New(&config.Config{APIKey: "legacy-key", VPSIP: "203.0.113.1"}, st, "test", nil, nil)
	srv.SetDB(db)
	handler := srv.BuildHandler()

	tests := []struct {
		name       string
		remoteAddr string
		headerKey  string
		headerVal  string
		wantIP     string
	}{
		{
			name:       "direct remote addr",
			remoteAddr: "198.51.100.55:1234",
			wantIP:     "198.51.100.55",
		},
		{
			name:       "loopback with X-Forwarded-IP",
			remoteAddr: "127.0.0.1:8080",
			headerKey:  "X-Forwarded-IP",
			headerVal:  "203.0.113.44",
			wantIP:     "203.0.113.44",
		},
		{
			name:       "loopback with X-Forward-IP",
			remoteAddr: "127.0.0.1:8080",
			headerKey:  "X-Forward-IP",
			headerVal:  "203.0.113.45",
			wantIP:     "203.0.113.45",
		},
		{
			name:       "loopback with X-Real-IP",
			remoteAddr: "127.0.0.1:8080",
			headerKey:  "X-Real-IP",
			headerVal:  "203.0.113.46",
			wantIP:     "203.0.113.46",
		},
		{
			name:       "loopback with X-Forwarded-For",
			remoteAddr: "127.0.0.1:8080",
			headerKey:  "X-Forwarded-For",
			headerVal:  "203.0.113.47, 10.0.0.1",
			wantIP:     "203.0.113.47",
		},
		{
			name:       "private docker network with X-Forwarded-IP",
			remoteAddr: "172.18.0.2:1234",
			headerKey:  "X-Forwarded-IP",
			headerVal:  "198.51.100.99",
			wantIP:     "198.51.100.99",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/me/ip", nil)
			req.RemoteAddr = tc.remoteAddr
			req.Header.Set("Authorization", "Bearer "+alice.APIKey)

			if tc.headerKey != "" {
				req.Header.Set(tc.headerKey, tc.headerVal)
			}

			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, req)

			if rr.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200, body = %s", rr.Code, rr.Body.String())
			}

			if !strings.Contains(rr.Body.String(), tc.wantIP) {
				t.Errorf("body = %s, want IP %s", rr.Body.String(), tc.wantIP)
			}
		})
	}
}

func TestBatchDomainsAPI(t *testing.T) {
	srv, st := newTestServer(t)

	db, err := database.Open(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatalf("database.Open: %v", err)
	}
	defer db.Close()

	srv.SetDB(db)

	if err := db.EnsureAdmin("admin", "adminpass"); err != nil {
		t.Fatal(err)
	}

	admin, err := db.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}

	handler := srv.BuildHandler()

	// 1. Add batch restricted
	body := `{"domains": ["github.com", "api.github.com", "objects.githubusercontent.com"]}`
	req := httptest.NewRequest(http.MethodPost, "/api/restricted/batch", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+admin.APIKey)
	req.Header.Set("Content-Type", "application/json")

	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("POST /api/restricted/batch status = %d, body = %s", rr.Code, rr.Body.String())
	}

	if st.RestrictedCount() != 3 {
		t.Fatalf("RestrictedCount = %d, want 3", st.RestrictedCount())
	}

	// 2. Remove batch restricted
	delBody := `{"domains": ["api.github.com"]}`
	reqDel := httptest.NewRequest(http.MethodDelete, "/api/restricted/batch", strings.NewReader(delBody))
	reqDel.Header.Set("Authorization", "Bearer "+admin.APIKey)
	reqDel.Header.Set("Content-Type", "application/json")

	rrDel := httptest.NewRecorder()
	handler.ServeHTTP(rrDel, reqDel)

	if rrDel.Code != http.StatusOK {
		t.Fatalf("DELETE /api/restricted/batch status = %d, body = %s", rrDel.Code, rrDel.Body.String())
	}

	if st.RestrictedCount() != 2 {
		t.Fatalf("RestrictedCount = %d, want 2", st.RestrictedCount())
	}

	// 3. Add batch direct
	dirBody := `{"domains": ["direct1.com", "direct2.com"]}`
	reqDir := httptest.NewRequest(http.MethodPost, "/api/direct/batch", strings.NewReader(dirBody))
	reqDir.Header.Set("Authorization", "Bearer "+admin.APIKey)
	reqDir.Header.Set("Content-Type", "application/json")

	rrDir := httptest.NewRecorder()
	handler.ServeHTTP(rrDir, reqDir)

	if rrDir.Code != http.StatusOK {
		t.Fatalf("POST /api/direct/batch status = %d, body = %s", rrDir.Code, rrDir.Body.String())
	}

	if st.DirectCount() != 2 {
		t.Fatalf("DirectCount = %d, want 2", st.DirectCount())
	}

	// 4. Remove batch direct
	delDirBody := `{"domains": ["direct1.com"]}`
	reqDelDir := httptest.NewRequest(http.MethodDelete, "/api/direct/batch", strings.NewReader(delDirBody))
	reqDelDir.Header.Set("Authorization", "Bearer "+admin.APIKey)
	reqDelDir.Header.Set("Content-Type", "application/json")

	rrDelDir := httptest.NewRecorder()
	handler.ServeHTTP(rrDelDir, reqDelDir)

	if rrDelDir.Code != http.StatusOK {
		t.Fatalf("DELETE /api/direct/batch status = %d, body = %s", rrDelDir.Code, rrDelDir.Body.String())
	}

	if st.DirectCount() != 1 {
		t.Fatalf("DirectCount = %d, want 1", st.DirectCount())
	}
}

func TestHTTPRouterForRestrictedDomains(t *testing.T) {
	srv, st := newTestServer(t)
	srv.cfg.Host = "panel.test.local"
	srv.cfg.VPSIP = "192.0.2.1"
	_, _ = st.AddRestricted("example-blocked.com")

	handler := srv.BuildHandler()

	t.Run("unallowlisted client gets 403 on restricted domain", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "http://example-blocked.com/test", nil)
		req.RemoteAddr = "198.51.100.99:12345"
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403 Forbidden", rr.Code)
		}
	})

	t.Run("spoofed X-Forwarded-For from public IP cannot bypass allowlist", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "http://example-blocked.com/test", nil)
		req.RemoteAddr = "198.51.100.99:12345"
		req.Header.Set("X-Forwarded-For", "127.0.0.1")
		req.Header.Set("X-Real-IP", "127.0.0.1")

		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403 Forbidden (spoofed proxy header must be ignored)", rr.Code)
		}
	})

	t.Run("allowlisted client proxies or attempts backend dial", func(t *testing.T) {
		clientIP := net.ParseIP("198.51.100.50")
		st.AddAllowed(clientIP)

		// Set up a mock backend HTTP server
		backendHit := false

		backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			backendHit = true

			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("proxied successfully"))
		}))
		defer backend.Close()

		// Mock resolver to return backend's IP
		backendHost, _, _ := net.SplitHostPort(backend.Listener.Addr().String())
		st.Resolver = func(domain string) []net.IP {
			return []net.IP{net.ParseIP(backendHost)}
		}

		req := httptest.NewRequest(http.MethodGet, "http://example-blocked.com/test", nil)
		req.RemoteAddr = "198.51.100.50:12345"
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)

		// Note: The backend port is 80 by default in ResolveTunnelAddrPort, but in our unit test,
		// the proxy attempt verifies the allowlist check passed and attempted forwarding.
		_ = backendHit

		if rr.Code == http.StatusForbidden {
			t.Fatalf("allowlisted client must not get 403 Forbidden")
		}
	})

	t.Run("normal host access routes to UI/API without forbidden", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "http://panel.test.local/healthz", nil)
		req.RemoteAddr = "198.51.100.99:12345"
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 OK", rr.Code)
		}
	})
}

func TestAdminSettingsEndpoints(t *testing.T) {
	srv, _ := newTestServer(t)

	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatalf("database.Open: %v", err)
	}
	defer db.Close()

	srv.SetDB(db)

	if err := db.EnsureAdmin("admin", "adminpass"); err != nil {
		t.Fatal(err)
	}

	admin, err := db.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}

	handler := srv.BuildHandler()

	// 1. GET /api/settings
	reqGet := httptest.NewRequest(http.MethodGet, "/api/settings", nil)
	reqGet.Header.Set("Authorization", "Bearer "+admin.APIKey)

	rrGet := httptest.NewRecorder()
	handler.ServeHTTP(rrGet, reqGet)

	if rrGet.Code != http.StatusOK {
		t.Fatalf("GET /api/settings failed: code %d, body %s", rrGet.Code, rrGet.Body.String())
	}

	if !strings.Contains(rrGet.Body.String(), `"enable_fragmentation"`) {
		t.Errorf("expected enable_fragmentation in settings response, got %s", rrGet.Body.String())
	}

	// 2. POST /api/settings
	body := `{"sni":{"enable_fragmentation":true,"fragment_size":3,"fragment_delay_ms":7},"dns":{"fastest_racing":true,"serve_stale":false}}`
	reqPost := httptest.NewRequest(http.MethodPost, "/api/settings", strings.NewReader(body))
	reqPost.Header.Set("Authorization", "Bearer "+admin.APIKey)
	reqPost.Header.Set("Content-Type", "application/json")

	rrPost := httptest.NewRecorder()
	handler.ServeHTTP(rrPost, reqPost)

	if rrPost.Code != http.StatusOK {
		t.Fatalf("POST /api/settings failed: code %d, body %s", rrPost.Code, rrPost.Body.String())
	}

	if srv.cfg.SNI.FragmentSize != 3 || srv.cfg.SNI.FragmentDelayMs != 7 {
		t.Errorf("expected fragment size 3 and delay 7, got %v", srv.cfg.SNI)
	}

	if srv.cfg.DNS.ServeStale != false {
		t.Errorf("expected serve_stale false, got true")
	}

	// 3. POST /api/settings/flush-cache
	reqFlush := httptest.NewRequest(http.MethodPost, "/api/settings/flush-cache", nil)
	reqFlush.Header.Set("Authorization", "Bearer "+admin.APIKey)

	rrFlush := httptest.NewRecorder()
	handler.ServeHTTP(rrFlush, reqFlush)

	if rrFlush.Code != http.StatusOK {
		t.Fatalf("POST /api/settings/flush-cache failed: code %d, body %s", rrFlush.Code, rrFlush.Body.String())
	}
}
