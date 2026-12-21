package server

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"kairo/internal/config"
	"kairo/internal/database"
	"kairo/internal/fileutil"
	"kairo/internal/netutil"
	"kairo/internal/resolve"
	"kairo/internal/sni"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type authUserKey struct{}

// handleAPI routes authenticated /api/* requests. Supports both the legacy
// single API key and per-user API keys from the database.
func (s *Server) handleAPI(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/"), "/")

	// Auth routes don't require authentication - use global limiter for login brute force
	if path == "auth/login" {
		if !s.apiLimiter.Allow() {
			if s.Metrics != nil {
				s.Metrics.APIRateLimited.Inc()
			}

			writeJSON(w, http.StatusTooManyRequests, apiError("rate limit exceeded"))

			return
		}

		s.handleLogin(w, r)

		return
	}

	// Check for session auth (cookie) first, then fall back to API key
	user := s.authenticateRequest(r)
	if user == nil {
		writeJSON(w, http.StatusUnauthorized, apiError("invalid or missing authentication"))
		return
	}

	r = r.WithContext(context.WithValue(r.Context(), authUserKey{}, user))

	// Per-user rate limiting; 0 means unlimited
	if !s.allowAPI(user) {
		if s.Metrics != nil {
			s.Metrics.APIRateLimited.Inc()
		}

		writeJSON(w, http.StatusTooManyRequests, apiError("rate limit exceeded"))

		return
	}

	// Route based on path prefix
	switch {
	case path == "auth/logout":
		s.handleLogout(w, r)
	case path == "auth/me":
		s.handleMe(w, r)
	case path == "users" && r.Method == http.MethodGet:
		s.requireAdmin(s.handleListUsers)(w, r)
	case path == "users" && r.Method == http.MethodPost:
		s.requireAdmin(s.handleCreateUser)(w, r)
	case strings.HasPrefix(path, "users/") && strings.HasSuffix(path, "/api-key/regenerate"):
		s.requireAdmin(s.handleRegenerateAPIKey)(w, r)
	case strings.HasPrefix(path, "users/") && strings.HasSuffix(path, "/rate-limit"):
		s.requireAdmin(s.handleUpdateUserRateLimit)(w, r)
	case strings.HasPrefix(path, "users/") && strings.HasSuffix(path, "/ip-limit"):
		s.requireAdmin(s.handleUpdateUserIpLimit)(w, r)
	case strings.HasPrefix(path, "users/") && strings.HasSuffix(path, "/data-limit"):
		s.requireAdmin(s.handleUpdateUserDataLimit)(w, r)
	case strings.HasPrefix(path, "users/") && strings.HasSuffix(path, "/usage") && r.Method == http.MethodGet:
		s.requireAdmin(s.handleUserUsage)(w, r)
	case strings.HasPrefix(path, "users/") && strings.HasSuffix(path, "/ips"):
		s.handleUserIPs(w, r)
	case strings.HasPrefix(path, "users/") && (r.Method == http.MethodPatch || r.Method == http.MethodPut):
		s.requireAdmin(s.handleUpdateUser)(w, r)
	case path == "devices" || path == "me/devices":
		s.handleUserDevices(w, r) // 410: device tracking removed
	case strings.HasPrefix(path, "users/") && strings.HasSuffix(path, "/devices"):
		s.handleUserDevices(w, r) // 410: device tracking removed
	case path == "me/api-key/regenerate":
		s.handleMyRegenerateAPIKey(w, r)
	case path == "me/traffic":
		s.handleMyTraffic(w, r)
	case path == "me/usage":
		s.handleMyUsage(w, r)
	case path == "traffic" && r.Method == http.MethodGet:
		s.requireAdmin(s.handleTraffic)(w, r)
	case path == "public-config":
		s.handlePublicConfig(w, r)
	case path == "domain/check":
		s.handleDomainCheck(w, r)
	case path == "domain/request" && r.Method == http.MethodPost:
		s.handleDomainRequest(w, r)
	case path == "domain/requests" && r.Method == http.MethodGet:
		s.requireAdmin(s.handleListDomainRequests)(w, r)
	case strings.HasPrefix(path, "domain/requests/") && strings.HasSuffix(path, "/approve"):
		s.requireAdmin(s.handleApproveDomainRequest)(w, r)
	case strings.HasPrefix(path, "domain/requests/") && strings.HasSuffix(path, "/reject"):
		s.requireAdmin(s.handleRejectDomainRequest)(w, r)
	case path == "settings" && r.Method == http.MethodGet:
		s.requireAdmin(s.handleGetSettings)(w, r)
	case path == "settings" && (r.Method == http.MethodPost || r.Method == http.MethodPut):
		s.requireAdmin(s.handleUpdateSettings)(w, r)
	case path == "settings/flush-cache" && r.Method == http.MethodPost:
		s.requireAdmin(s.handleFlushCache)(w, r)
	case path == "backup/create" && r.Method == http.MethodPost:
		s.requireAdmin(s.handleBackupCreate)(w, r)
	case path == "backup/preview" && r.Method == http.MethodPost:
		s.requireAdmin(s.handleBackupPreview)(w, r)
	case path == "backup/restore" && r.Method == http.MethodPost:
		s.requireAdmin(s.handleBackupRestore)(w, r)
	case path == "allow":
		s.handleAllow(w, r)
	case path == "me/ip" && r.Method == http.MethodGet:
		s.handleMyIP(w, r)
	case path == "me/ips":
		s.handleMyIPs(w, r)
	case path == "admin/ips" && r.Method == http.MethodGet:
		s.requireAdmin(s.handleAdminListIPs)(w, r)
	case path == "admin/ips" && r.Method == http.MethodPost:
		s.requireAdmin(s.handleAdminAddIP)(w, r)
	case strings.HasPrefix(path, "admin/ips/") && r.Method == http.MethodDelete:
		s.requireAdmin(s.handleAdminDeleteIP)(w, r)
	case path == "dns-forwards" && r.Method == http.MethodGet:
		s.requireAdmin(s.handleListDNSForwards)(w, r)
	case path == "dns-forwards" && r.Method == http.MethodPost:
		s.requireAdmin(s.handleCreateDNSForward)(w, r)
	case strings.HasPrefix(path, "dns-forwards/") && r.Method == http.MethodDelete:
		s.requireAdmin(s.handleDeleteDNSForward)(w, r)
	case strings.HasPrefix(path, "users/"):
		s.requireAdmin(s.handleDeleteUser)(w, r)
	case path == "restricted":
		s.requireAdmin(s.handleRestricted)(w, r)
	case path == "restricted/batch":
		s.requireAdmin(s.handleRestrictedBatch)(w, r)
	case path == "direct":
		s.requireAdmin(s.handleDirect)(w, r)
	case path == "direct/batch":
		s.requireAdmin(s.handleDirectBatch)(w, r)
	case path == "generate":
		s.requireAdmin(s.handleGenerate)(w, r)
	case path == "status":
		s.requireAdmin(s.handleAPIStatus)(w, r)
	default:
		writeJSON(w, http.StatusNotFound, apiError("unknown endpoint"))
	}
}

// authenticateRequest checks for session cookie first, then falls back to API key.
func (s *Server) authenticateRequest(r *http.Request) *database.User {
	if u, ok := r.Context().Value(authUserKey{}).(*database.User); ok && u != nil {
		return u
	}
	// Try session cookie first (requires DB)
	if s.db != nil {
		if cookie, err := r.Cookie("kairo_session"); err == nil {
			if session, _ := s.db.GetSession(cookie.Value); session != nil {
				if user, _ := s.db.GetUserByID(session.UserID); user != nil {
					return user
				}
			}
		}
	}

	// Fall back to API key (legacy single key or per-user key)
	key := r.URL.Query().Get("key")
	if key == "" {
		key = r.Header.Get("X-API-Key")
	}

	if key == "" {
		if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
			key = strings.TrimPrefix(auth, "Bearer ")
		}
	}

	if key == "" {
		return nil
	}

	// Check legacy single API key - treat as admin (requires cfg)
	if s.cfg != nil && subtle.ConstantTimeCompare([]byte(key), []byte(s.cfg.APIKey)) == 1 {
		// Resolve the real admin account so IP mutations land on an actual
		// user row and show up in the panel, instead of a synthetic ID 0.
		if s.db != nil {
			if admin, _ := s.db.GetUserByUsername("admin"); admin != nil && isAdmin(admin) {
				return admin
			}
		}

		return &database.User{
			ID:       0,
			Username: "admin",
			Role:     "admin",
			APIKey:   key,
		}
	}

	// Check per-user API keys (requires DB)
	if s.db != nil {
		if user, _ := s.db.GetUserByAPIKey(key); user != nil {
			return user
		}
	}

	return nil
}

// handleAllow manages the caller's own allowlist. The IP authenticated by
// session or API key determines which account receives the entry, so panel
// and API stay in sync on the same rows. GET (admin) returns the global
// union of all users' IPs.
func (s *Server) handleAllow(w http.ResponseWriter, r *http.Request) {
	user := s.authenticateRequest(r)
	if user == nil {
		writeJSON(w, http.StatusUnauthorized, apiError("not authenticated"))
		return
	}
	// GET is admin-only (global allowlist is sensitive)
	if r.Method == http.MethodGet {
		if !isAdmin(user) {
			writeJSON(w, http.StatusForbidden, apiError("admin access required"))
			return
		}

		ips, err := s.db.DistinctAllowedIPs()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, apiError(err.Error()))
			return
		}

		writeJSON(w, http.StatusOK, apiData(ips))

		return
	}

	ipParam := r.URL.Query().Get("ip")
	if ipParam == "" {
		var req struct {
			IP string `json:"ip"`
		}
		if r.Body != nil {
			_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req)
		}

		ipParam = req.IP
	}

	if ipParam == "" {
		writeJSON(w, http.StatusBadRequest, apiError("missing 'ip' query parameter"))
		return
	}

	canonical, isCIDR, err := netutil.NormalizeIPOrCIDR(ipParam)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, apiError("invalid IP or CIDR address"))
		return
	}

	if isCIDR && !isAdmin(user) {
		writeJSON(w, http.StatusForbidden, apiError("only admins can define CIDR ranges"))
		return
	}

	if !isCIDR {
		ip := net.ParseIP(canonical)
		if ip != nil && ip.IsLoopback() {
			writeJSON(w, http.StatusBadRequest, apiError("loopback addresses are always allowed"))
			return
		}
	}

	switch r.Method {
	case http.MethodPost:
		// The IP is stored on the calling account; the global gate unions all
		// accounts. Admins are exempt from their own ip_limit.
		if exists, _ := s.db.IsIPAllowlistedForUser(user.ID, canonical); exists {
			writeJSON(w, http.StatusConflict, apiError("IP already allowlisted"))
			return
		}

		if !isAdmin(user) && user.IpLimit != 0 {
			cnt, _ := s.db.CountUserIPs(user.ID)
			if cnt >= user.IpLimit {
				writeJSON(w, http.StatusForbidden, apiError("IP limit reached"))
				return
			}
		}

		if err := s.db.AddUserIP(user.ID, canonical); err != nil && !strings.Contains(err.Error(), "UNIQUE") {
			writeJSON(w, http.StatusInternalServerError, apiError(err.Error()))
			return
		}
		// Hot cache update so DNS/SNI pick it up immediately.
		s.st.AddAllowedString(canonical)
		writeJSON(w, http.StatusOK, apiMessage("IP allowlisted"))
	case http.MethodDelete:
		removedDB, err := s.db.RemoveUserIP(user.ID, canonical)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, apiError(err.Error()))
			return
		}

		if !removedDB {
			writeJSON(w, http.StatusNotFound, apiError("IP is not allowlisted for you"))
			return
		}
		// Drop from the hot cache only when no other account still holds it.
		if ok, _ := s.db.IsIPAllowlistedAny(canonical); !ok {
			s.st.RemoveAllowedString(canonical)
		}

		writeJSON(w, http.StatusOK, apiMessage("IP removed from your allowlist"))
	default:
		writeJSON(w, http.StatusMethodNotAllowed, apiError("method not allowed"))
	}
}

func (s *Server) handleMyIP(w http.ResponseWriter, r *http.Request) {
	ipStr := ""
	if ip := s.clientIP(r); ip != nil {
		ipStr = ip.String()
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "ip": ipStr})
}

func (s *Server) handleMyIPs(w http.ResponseWriter, r *http.Request) {
	user := s.authenticateRequest(r)
	if user == nil {
		writeJSON(w, http.StatusUnauthorized, apiError("not authenticated"))
		return
	}

	switch r.Method {
	case http.MethodGet:
		ips, err := s.db.ListUserIPs(user.ID)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, apiError(err.Error()))
			return
		}

		if ips == nil {
			ips = []database.UserAllowedIP{}
		}

		clientIP := ""
		clientIPCovered := false
		clientIPCoveredBy := ""

		if ip := s.clientIP(r); ip != nil {
			clientIP = ip.String()
			for _, item := range ips {
				if item.IP == clientIP {
					clientIPCovered = true
					clientIPCoveredBy = item.IP

					break
				}

				if item.IsCIDR && netutil.CIDRContainsIP(item.IP, clientIP) {
					clientIPCovered = true
					clientIPCoveredBy = item.IP

					break
				}
			}
		}
		// include limit info and detected client_ip
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"ok":                   true,
			"ips":                  ips,
			"limit":                user.IpLimit,
			"count":                len(ips),
			"at_limit":             user.IpLimit > 0 && len(ips) >= user.IpLimit,
			"client_ip":            clientIP,
			"client_ip_covered":    clientIPCovered,
			"client_ip_covered_by": clientIPCoveredBy,
		})

		return
	case http.MethodPost:
		ipParam := r.URL.Query().Get("ip")
		if ipParam == "" {
			// try JSON body
			var req struct {
				IP string `json:"ip"`
			}

			_ = json.NewDecoder(r.Body).Decode(&req)
			ipParam = req.IP
		}

		if ipParam == "" {
			writeJSON(w, http.StatusBadRequest, apiErrorCode("IP address is required", "missing_ip"))
			return
		}

		canonical, isCIDR, err := netutil.NormalizeIPOrCIDR(ipParam)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, apiErrorCode("Invalid IP or CIDR address", "invalid_ip_or_cidr"))
			return
		}

		if isCIDR && !isAdmin(user) {
			writeJSON(w, http.StatusForbidden, apiErrorCode("Defining CIDR ranges requires admin access", "only_admins_cidr"))
			return
		}

		if !isCIDR {
			ip := net.ParseIP(canonical)
			if ip != nil && ip.IsLoopback() {
				writeJSON(w, http.StatusBadRequest, apiErrorCode("Loopback addresses do not need to be listed", "loopback_not_needed"))
				return
			}
		}

		// Check overlap with existing user IPs
		existing, _ := s.db.GetUserIPStrings(user.ID)

		conflictType, conflictEntry := netutil.FindOverlap(existing, canonical)
		switch conflictType {
		case "exact":
			writeJSON(w, http.StatusConflict, apiErrorCode("This address is already in your allowlist", "ip_already_exists"))
			return
		case "covered_by_cidr":
			writeJSON(w, http.StatusConflict, apiErrorCode(fmt.Sprintf("This address is already covered by CIDR %s", conflictEntry), "ip_covered_by_cidr"))
			return
		}

		// check limit
		if !isAdmin(user) && user.IpLimit != 0 {
			cnt, _ := s.db.CountUserIPs(user.ID)
			if cnt >= user.IpLimit {
				writeJSON(w, http.StatusForbidden, apiErrorCode(fmt.Sprintf("IP limit reached (%d addresses)", user.IpLimit), "ip_limit_reached"))
				return
			}
		}

		if err := s.db.AddUserIP(user.ID, canonical); err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				writeJSON(w, http.StatusConflict, apiErrorCode("This address is already in your allowlist", "ip_already_exists"))
			} else {
				writeJSON(w, http.StatusInternalServerError, apiError(err.Error()))
			}

			return
		}
		// also add to global allowlist for DNS (union)
		s.st.AddAllowedString(canonical)
		writeJSON(w, http.StatusOK, apiMessage("IP added"))

		return
	case http.MethodDelete:
		ipParam := r.URL.Query().Get("ip")
		if ipParam == "" {
			writeJSON(w, http.StatusBadRequest, apiError("missing ip"))
			return
		}

		canonical, _, err := netutil.NormalizeIPOrCIDR(ipParam)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, apiError("invalid IP or CIDR"))
			return
		}

		removed, err := s.db.RemoveUserIP(user.ID, canonical)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, apiError(err.Error()))
			return
		}

		if !removed {
			writeJSON(w, http.StatusNotFound, apiError("IP not found for user"))
			return
		}
		// do not automatically remove from global if other user still has it
		// check if any user still has this IP
		if ok, _ := s.db.IsIPAllowlistedAny(canonical); !ok {
			s.st.RemoveAllowedString(canonical)
		}

		writeJSON(w, http.StatusOK, apiMessage("IP removed"))

		return
	default:
		writeJSON(w, http.StatusMethodNotAllowed, apiError("method not allowed"))
	}
}

func (s *Server) handleUserIPs(w http.ResponseWriter, r *http.Request) {
	user := s.authenticateRequest(r)
	if !isAdmin(user) {
		writeJSON(w, http.StatusForbidden, apiError("admin required"))
		return
	}
	// path: /api/users/:id/ips
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	// ["api","users",":id","ips"]
	if len(parts) < 4 {
		writeJSON(w, http.StatusBadRequest, apiError("invalid path"))
		return
	}

	id, err := strconv.Atoi(parts[2])
	if err != nil {
		writeJSON(w, http.StatusBadRequest, apiError("invalid user id"))
		return
	}

	target, err := s.db.GetUserByID(id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, apiError(err.Error()))
		return
	}

	if target == nil {
		writeJSON(w, http.StatusNotFound, apiError("user not found"))
		return
	}

	switch r.Method {
	case http.MethodGet:
		ips, err := s.db.ListUserIPs(id)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, apiError(err.Error()))
			return
		}

		if ips == nil {
			ips = []database.UserAllowedIP{}
		}

		writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "ips": ips, "limit": target.IpLimit, "count": len(ips)})

		return
	case http.MethodPost:
		ipParam := r.URL.Query().Get("ip")
		if ipParam == "" {
			var req struct {
				IP string `json:"ip"`
			}

			_ = json.NewDecoder(r.Body).Decode(&req)
			ipParam = req.IP
		}

		if ipParam == "" {
			writeJSON(w, http.StatusBadRequest, apiError("missing ip"))
			return
		}

		canonical, isCIDR, err := netutil.NormalizeIPOrCIDR(ipParam)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, apiError("invalid IP or CIDR"))
			return
		}

		if !isCIDR {
			ip := net.ParseIP(canonical)
			if ip != nil && ip.IsLoopback() {
				writeJSON(w, http.StatusBadRequest, apiError("loopback not needed"))
				return
			}
		}

		if target.IpLimit != 0 {
			cnt, _ := s.db.CountUserIPs(id)
			if cnt >= target.IpLimit {
				writeJSON(w, http.StatusForbidden, apiError("user IP limit reached"))
				return
			}
		}

		if err := s.db.AddUserIP(id, canonical); err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				writeJSON(w, http.StatusConflict, apiError("IP already exists"))
			} else {
				writeJSON(w, http.StatusInternalServerError, apiError(err.Error()))
			}

			return
		}

		s.st.AddAllowedString(canonical)
		writeJSON(w, http.StatusOK, apiMessage("IP added for user"))

		return
	case http.MethodDelete:
		ipParam := r.URL.Query().Get("ip")
		if ipParam == "" {
			writeJSON(w, http.StatusBadRequest, apiError("missing ip"))
			return
		}

		canonical, _, err := netutil.NormalizeIPOrCIDR(ipParam)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, apiError("invalid IP or CIDR"))
			return
		}

		removed, err := s.db.RemoveUserIP(id, canonical)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, apiError(err.Error()))
			return
		}

		if !removed {
			writeJSON(w, http.StatusNotFound, apiError("IP not found"))
			return
		}

		if ok, _ := s.db.IsIPAllowlistedAny(canonical); !ok {
			s.st.RemoveAllowedString(canonical)
		}

		writeJSON(w, http.StatusOK, apiMessage("IP removed for user"))

		return
	default:
		writeJSON(w, http.StatusMethodNotAllowed, apiError("method not allowed"))
	}
}

func (s *Server) handleAdminListIPs(w http.ResponseWriter, r *http.Request) {
	if s.db == nil {
		writeJSON(w, http.StatusInternalServerError, apiError("database not initialized"))
		return
	}

	caller := s.authenticateRequest(r)
	if caller == nil {
		writeJSON(w, http.StatusUnauthorized, apiError("not authenticated"))
		return
	}

	var targetUserID *int

	if uidStr := r.URL.Query().Get("user_id"); uidStr != "" {
		if uid, err := strconv.Atoi(uidStr); err == nil {
			targetUserID = &uid
		}
	}

	search := r.URL.Query().Get("search")

	ips, err := s.db.ListUserIPsFiltered(targetUserID, nil, search)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, apiError(err.Error()))
		return
	}

	if ips == nil {
		ips = []database.UserAllowedIP{}
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":  true,
		"ips": ips,
	})
}

func (s *Server) handleAdminAddIP(w http.ResponseWriter, r *http.Request) {
	if s.db == nil {
		writeJSON(w, http.StatusInternalServerError, apiError("database not initialized"))
		return
	}

	caller := s.authenticateRequest(r)
	if caller == nil {
		writeJSON(w, http.StatusUnauthorized, apiError("not authenticated"))
		return
	}

	var req struct {
		UserID int    `json:"user_id"`
		IP     string `json:"ip"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, apiError("invalid request body"))
		return
	}

	if req.UserID <= 0 {
		writeJSON(w, http.StatusBadRequest, apiError("invalid user_id"))
		return
	}

	canonical, isCIDR, err := netutil.NormalizeIPOrCIDR(req.IP)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, apiError("invalid IP or CIDR"))
		return
	}

	if !isCIDR {
		ip := net.ParseIP(canonical)
		if ip != nil && ip.IsLoopback() {
			writeJSON(w, http.StatusBadRequest, apiError("loopback not needed"))
			return
		}
	}

	target, err := s.db.GetUserByID(req.UserID)
	if err != nil || target == nil {
		writeJSON(w, http.StatusNotFound, apiErrorCode("User not found", "user_not_found"))
		return
	}

	// Check overlap with existing target user IPs
	existing, _ := s.db.GetUserIPStrings(req.UserID)

	conflictType, conflictEntry := netutil.FindOverlap(existing, canonical)
	switch conflictType {
	case "exact":
		writeJSON(w, http.StatusConflict, apiErrorCode("This address is already registered for this user", "ip_already_exists"))
		return
	case "covered_by_cidr":
		writeJSON(w, http.StatusConflict, apiErrorCode(fmt.Sprintf("This address is already covered by user CIDR %s", conflictEntry), "ip_covered_by_cidr"))
		return
	}

	if target.IpLimit != 0 {
		cnt, _ := s.db.CountUserIPs(req.UserID)
		if cnt >= target.IpLimit {
			writeJSON(w, http.StatusForbidden, apiErrorCode(fmt.Sprintf("User IP limit reached (%d)", target.IpLimit), "ip_limit_reached"))
			return
		}
	}

	if err := s.db.AddUserIP(req.UserID, canonical); err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			writeJSON(w, http.StatusConflict, apiErrorCode("This address is already registered for this user", "ip_already_exists"))
		} else {
			writeJSON(w, http.StatusInternalServerError, apiError(err.Error()))
		}

		return
	}

	s.st.AddAllowedString(canonical)
	writeJSON(w, http.StatusOK, apiMessage("IP added"))
}

func (s *Server) handleAdminDeleteIP(w http.ResponseWriter, r *http.Request) {
	if s.db == nil {
		writeJSON(w, http.StatusInternalServerError, apiError("database not initialized"))
		return
	}

	caller := s.authenticateRequest(r)
	if caller == nil {
		writeJSON(w, http.StatusUnauthorized, apiError("not authenticated"))
		return
	}

	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(parts) < 4 {
		writeJSON(w, http.StatusBadRequest, apiError("invalid path"))
		return
	}

	id, err := strconv.Atoi(parts[3])
	if err != nil {
		writeJSON(w, http.StatusBadRequest, apiError("invalid ip id"))
		return
	}

	entry, err := s.db.GetUserIPByID(id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, apiError(err.Error()))
		return
	}

	if entry == nil {
		writeJSON(w, http.StatusNotFound, apiError("IP entry not found"))
		return
	}

	removed, err := s.db.RemoveUserIPByID(id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, apiError(err.Error()))
		return
	}

	if !removed {
		writeJSON(w, http.StatusNotFound, apiError("IP not found"))
		return
	}

	if ok, _ := s.db.IsIPAllowlistedAny(entry.IP); !ok {
		s.st.RemoveAllowedString(entry.IP)
	}

	writeJSON(w, http.StatusOK, apiMessage("IP removed"))
}

func (s *Server) handleListDNSForwards(w http.ResponseWriter, r *http.Request) {
	if s.db == nil {
		writeJSON(w, http.StatusInternalServerError, apiError("database not initialized"))
		return
	}

	rules, err := s.db.ListDNSForwardRules()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, apiError(err.Error()))
		return
	}

	if rules == nil {
		rules = []database.DNSForwardRule{}
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":    true,
		"rules": rules,
	})
}

func (s *Server) handleCreateDNSForward(w http.ResponseWriter, r *http.Request) {
	if s.db == nil {
		writeJSON(w, http.StatusInternalServerError, apiError("database not initialized"))
		return
	}

	var req struct {
		Pattern     string   `json:"pattern"`
		Nameservers []string `json:"nameservers"`
		Description string   `json:"description"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, apiError("invalid request body"))
		return
	}

	req.Pattern = strings.TrimSpace(strings.ToLower(req.Pattern))
	if req.Pattern == "" {
		writeJSON(w, http.StatusBadRequest, apiError("pattern is required"))
		return
	}

	if len(req.Nameservers) == 0 {
		writeJSON(w, http.StatusBadRequest, apiError("at least one nameserver is required"))
		return
	}

	var cleanedNS []string

	for _, ns := range req.Nameservers {
		ns = strings.TrimSpace(ns)
		if ns == "" {
			continue
		}

		host, port, err := net.SplitHostPort(ns)
		if err != nil {
			host = ns
			port = "53"
		}

		if host == "" {
			continue
		}

		cleanedNS = append(cleanedNS, net.JoinHostPort(host, port))
	}

	if len(cleanedNS) == 0 {
		writeJSON(w, http.StatusBadRequest, apiError("valid nameservers required"))
		return
	}

	rule, err := s.db.AddDNSForwardRule(req.Pattern, cleanedNS, strings.TrimSpace(req.Description))
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			writeJSON(w, http.StatusConflict, apiError("rule pattern already exists"))
		} else {
			writeJSON(w, http.StatusInternalServerError, apiError(err.Error()))
		}

		return
	}

	_ = s.ReloadDNSForwardRules()

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":   true,
		"rule": rule,
	})
}

func (s *Server) handleDeleteDNSForward(w http.ResponseWriter, r *http.Request) {
	if s.db == nil {
		writeJSON(w, http.StatusInternalServerError, apiError("database not initialized"))
		return
	}

	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(parts) < 3 {
		writeJSON(w, http.StatusBadRequest, apiError("invalid path"))
		return
	}

	id, err := strconv.Atoi(parts[2])
	if err != nil {
		writeJSON(w, http.StatusBadRequest, apiError("invalid id"))
		return
	}

	removed, err := s.db.RemoveDNSForwardRule(id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, apiError(err.Error()))
		return
	}

	if !removed {
		writeJSON(w, http.StatusNotFound, apiError("rule not found"))
		return
	}

	_ = s.ReloadDNSForwardRules()

	writeJSON(w, http.StatusOK, apiMessage("DNS forward rule removed"))
}

func (s *Server) handleRestricted(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, apiData(s.st.RestrictedList()))
		return
	}

	domain := r.URL.Query().Get("domain")
	if domain == "" {
		writeJSON(w, http.StatusBadRequest, apiError("missing 'domain' query parameter"))
		return
	}

	switch r.Method {
	case http.MethodPost:
		added, err := s.st.AddRestricted(domain)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, apiError(err.Error()))
			return
		}

		if !added {
			writeJSON(w, http.StatusConflict, apiError("domain already restricted"))
			return
		}

		writeJSON(w, http.StatusOK, apiMessage("domain restricted"))
	case http.MethodDelete:
		removed, err := s.st.RemoveRestricted(domain)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, apiError(err.Error()))
			return
		}

		if !removed {
			writeJSON(w, http.StatusNotFound, apiError("domain is not restricted"))
			return
		}

		writeJSON(w, http.StatusOK, apiMessage("domain unrestricted"))
	default:
		writeJSON(w, http.StatusMethodNotAllowed, apiError("method not allowed"))
	}
}

// handleDirect manages the direct-mode list: restricted domains whose DNS
// answers pass upstream records through instead of routing via the VPS.
func (s *Server) handleDirect(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, apiData(s.st.DirectList()))
		return
	}

	domain := r.URL.Query().Get("domain")
	if domain == "" {
		writeJSON(w, http.StatusBadRequest, apiError("missing 'domain' query parameter"))
		return
	}

	switch r.Method {
	case http.MethodPost:
		added, err := s.st.AddDirect(domain)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, apiError(err.Error()))
			return
		}

		if !added {
			writeJSON(w, http.StatusConflict, apiError("domain already in direct mode"))
			return
		}

		writeJSON(w, http.StatusOK, apiMessage("domain switched to direct mode"))
	case http.MethodDelete:
		removed, err := s.st.RemoveDirect(domain)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, apiError(err.Error()))
			return
		}

		if !removed {
			writeJSON(w, http.StatusNotFound, apiError("domain is not in direct mode"))
			return
		}

		writeJSON(w, http.StatusOK, apiMessage("domain returned to tunnelled mode"))
	default:
		writeJSON(w, http.StatusMethodNotAllowed, apiError("method not allowed"))
	}
}

type batchDomainsRequest struct {
	Domains []string `json:"domains"`
}

func (s *Server) handleRestrictedBatch(w http.ResponseWriter, r *http.Request) {
	var req batchDomainsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, apiError("invalid request body: "+err.Error()))
		return
	}

	if len(req.Domains) == 0 {
		writeJSON(w, http.StatusBadRequest, apiError("domains list cannot be empty"))
		return
	}

	switch r.Method {
	case http.MethodPost:
		added, err := s.st.AddRestrictedBatch(req.Domains)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, apiError(err.Error()))
			return
		}

		writeJSON(w, http.StatusOK, map[string]interface{}{
			"ok":      true,
			"added":   added,
			"message": fmt.Sprintf("%d domains added", added),
		})
	case http.MethodDelete:
		removed, err := s.st.RemoveRestrictedBatch(req.Domains)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, apiError(err.Error()))
			return
		}

		writeJSON(w, http.StatusOK, map[string]interface{}{
			"ok":      true,
			"removed": removed,
			"message": fmt.Sprintf("%d domains removed", removed),
		})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, apiError("method not allowed"))
	}
}

func (s *Server) handleDirectBatch(w http.ResponseWriter, r *http.Request) {
	var req batchDomainsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, apiError("invalid request body: "+err.Error()))
		return
	}

	if len(req.Domains) == 0 {
		writeJSON(w, http.StatusBadRequest, apiError("domains list cannot be empty"))
		return
	}

	switch r.Method {
	case http.MethodPost:
		added, err := s.st.AddDirectBatch(req.Domains)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, apiError(err.Error()))
			return
		}

		writeJSON(w, http.StatusOK, map[string]interface{}{
			"ok":      true,
			"added":   added,
			"message": fmt.Sprintf("%d domains switched to direct mode", added),
		})
	case http.MethodDelete:
		removed, err := s.st.RemoveDirectBatch(req.Domains)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, apiError(err.Error()))
			return
		}

		writeJSON(w, http.StatusOK, map[string]interface{}{
			"ok":      true,
			"removed": removed,
			"message": fmt.Sprintf("%d domains returned to tunnelled mode", removed),
		})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, apiError("method not allowed"))
	}
}

func (s *Server) handleGenerate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, apiError("method not allowed"))
		return
	}

	added, failed, err := s.st.GenerateIPs()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, apiError(err.Error()))
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":         true,
		"added":      added,
		"unresolved": failed,
		"total":      s.st.AllowedCount(),
		"message":    "allowlist regenerated",
	})
}

func (s *Server) handleAPIStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":                 true,
		"version":            s.Version,
		"host":               s.cfg.Host,
		"admin_url":          s.cfg.EffectiveAdminURL(),
		"doh_url":            s.cfg.EffectiveDoHURL(),
		"vps_ip":             s.cfg.VPSIP,
		"vps_ipv6":           s.cfg.VPSIPv6,
		"uptime_seconds":     int64(time.Since(s.start).Seconds()),
		"allowlisted":        s.st.AllowedList(),
		"direct":             s.st.DirectList(),
		"restricted":         s.st.RestrictedList(),
		"upstream_dns":       s.cfg.Upstream,
		"ip_source":          s.st.IPSourcePath(),
		"ip_source_interval": s.cfg.IPSource.Interval,
	})
}

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.db.ListUsers()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, apiError(err.Error()))
		return
	}

	var usageMap map[int]int64
	if from, to, ok := parseDateRange(r); ok {
		usageMap, _ = s.db.AllUsersDataUsageRange(from, to)
	} else {
		usageMap, _ = s.db.AllUsersTotalDataUsage()
	}

	type userJSON struct {
		ID        int        `json:"id"`
		Username  string     `json:"username"`
		APIKey    string     `json:"api_key"`
		Role      string     `json:"role"`
		RateLimit int        `json:"rate_limit"`
		IpLimit   int        `json:"ip_limit"`
		DataLimit int64      `json:"data_limit"`
		BytesUsed int64      `json:"bytes_used"`
		CreatedAt time.Time  `json:"created_at"`
		LastLogin *time.Time `json:"last_login,omitempty"`
	}

	var result []userJSON
	for _, u := range users {
		result = append(result, userJSON{
			ID:        u.ID,
			Username:  u.Username,
			APIKey:    u.APIKey,
			Role:      u.Role,
			RateLimit: u.RateLimit,
			IpLimit:   u.IpLimit,
			DataLimit: u.DataLimit,
			BytesUsed: usageMap[u.ID],
			CreatedAt: u.CreatedAt,
			LastLogin: u.LastLogin,
		})
	}

	if result == nil {
		result = []userJSON{}
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":    true,
		"users": result,
	})
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, apiError("method not allowed"))
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 4096)

	var req struct {
		Username  string `json:"username"`
		Password  string `json:"password"`
		RateLimit *int   `json:"rate_limit"`
		IpLimit   *int   `json:"ip_limit"`
		DataLimit *int64 `json:"data_limit"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, apiError("invalid request body"))
		return
	}

	req.Username = strings.TrimSpace(req.Username)
	if len(req.Username) < 3 || len(req.Username) > 32 {
		writeJSON(w, http.StatusBadRequest, apiError("username must be 3-32 characters"))
		return
	}

	if len(req.Password) < 6 || len(req.Password) > 128 {
		writeJSON(w, http.StatusBadRequest, apiError("password must be 6-128 characters"))
		return
	}

	for _, ch := range req.Username {
		if (ch < 'a' || ch > 'z') && (ch < 'A' || ch > 'Z') && (ch < '0' || ch > '9') && ch != '.' && ch != '_' && ch != '-' {
			writeJSON(w, http.StatusBadRequest, apiError("username contains invalid characters"))
			return
		}
	}

	rateLimit := 100
	if req.RateLimit != nil {
		rateLimit = *req.RateLimit
		if rateLimit < 0 {
			writeJSON(w, http.StatusBadRequest, apiError("rate_limit cannot be negative"))
			return
		}

		if rateLimit > 10000 {
			writeJSON(w, http.StatusBadRequest, apiError("rate_limit too large (max 10000, 0 for unlimited)"))
			return
		}
	}

	ipLimit := 3
	if req.IpLimit != nil {
		ipLimit = *req.IpLimit
		if ipLimit < 0 || ipLimit > 100 {
			writeJSON(w, http.StatusBadRequest, apiError("ip_limit must be 0-100 (0 for unlimited)"))
			return
		}
	}

	if req.DataLimit != nil && *req.DataLimit < 0 {
		writeJSON(w, http.StatusBadRequest, apiError("data_limit cannot be negative"))
		return
	}

	user, err := s.db.CreateUserWithRateLimitAndIpLimit(req.Username, req.Password, "user", rateLimit, ipLimit)
	if err != nil {
		writeJSON(w, http.StatusConflict, apiError(err.Error()))
		return
	}

	if req.DataLimit != nil {
		if err := s.db.UpdateUserDataLimit(user.ID, *req.DataLimit); err != nil {
			writeJSON(w, http.StatusInternalServerError, apiError(err.Error()))
			return
		}

		user.DataLimit = *req.DataLimit
	}

	writeJSON(w, http.StatusCreated, map[string]interface{}{
		"ok": true,
		"user": map[string]interface{}{
			"id":         user.ID,
			"username":   user.Username,
			"api_key":    user.APIKey,
			"role":       user.Role,
			"rate_limit": user.RateLimit,
			"ip_limit":   user.IpLimit,
			"data_limit": user.DataLimit,
		},
	})
}

func (s *Server) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		writeJSON(w, http.StatusMethodNotAllowed, apiError("method not allowed"))
		return
	}

	idStr := strings.TrimPrefix(strings.TrimSuffix(r.URL.Path, "/"), "/api/users/")

	id, err := strconv.Atoi(idStr)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, apiError("invalid user id"))
		return
	}

	target, err := s.db.GetUserByID(id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, apiError(err.Error()))
		return
	}

	if target == nil {
		writeJSON(w, http.StatusNotFound, apiError("user not found"))
		return
	}

	if target.Role == "admin" {
		writeJSON(w, http.StatusForbidden, apiError("cannot delete admin user"))
		return
	}

	userIPs, _ := s.db.GetUserIPStrings(id)
	if err := s.db.DeleteUserAtomic(id); err != nil {
		writeJSON(w, http.StatusInternalServerError, apiError(err.Error()))
		return
	}

	for _, ip := range userIPs {
		if ok, _ := s.db.IsIPAllowlistedAny(ip); !ok {
			s.st.RemoveAllowedString(ip)
		}
	}

	writeJSON(w, http.StatusOK, apiMessage("user deleted"))
}

// handleUpdateUser updates a user's username and/or password (PATCH /api/users/:id).
func (s *Server) handleUpdateUser(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPatch && r.Method != http.MethodPut {
		writeJSON(w, http.StatusMethodNotAllowed, apiError("method not allowed"))
		return
	}

	idStr := strings.TrimPrefix(strings.TrimSuffix(r.URL.Path, "/"), "/api/users/")

	id, err := strconv.Atoi(idStr)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, apiError("invalid user id"))
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1024)

	var req struct {
		Username *string `json:"username"`
		Password *string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, apiError("invalid request body"))
		return
	}

	target, err := s.db.GetUserByID(id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, apiError(err.Error()))
		return
	}

	if target == nil {
		writeJSON(w, http.StatusNotFound, apiError("user not found"))
		return
	}

	username := ""
	if req.Username != nil {
		username = strings.TrimSpace(*req.Username)
	}

	if username != "" && username != target.Username {
		if len(username) < 3 || len(username) > 32 {
			writeJSON(w, http.StatusBadRequest, apiError("username must be 3-32 characters"))
			return
		}

		for _, ch := range username {
			if (ch < 'a' || ch > 'z') && (ch < 'A' || ch > 'Z') && (ch < '0' || ch > '9') && ch != '.' && ch != '_' && ch != '-' {
				writeJSON(w, http.StatusBadRequest, apiError("username contains invalid characters"))
				return
			}
		}
	}

	password := ""
	if req.Password != nil {
		password = *req.Password
	}

	if password != "" && (len(password) < 6 || len(password) > 128) {
		writeJSON(w, http.StatusBadRequest, apiError("password must be 6-128 characters"))
		return
	}

	if err := s.db.UpdateUserCredentials(id, username, password); err != nil {
		writeJSON(w, http.StatusConflict, apiError(err.Error()))
		return
	}

	updated, err := s.db.GetUserByID(id)
	if err != nil || updated == nil {
		writeJSON(w, http.StatusInternalServerError, apiError("failed to load updated user"))
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok": true,
		"user": map[string]interface{}{
			"id":         updated.ID,
			"username":   updated.Username,
			"api_key":    updated.APIKey,
			"role":       updated.Role,
			"rate_limit": updated.RateLimit,
			"ip_limit":   updated.IpLimit,
			"data_limit": updated.DataLimit,
		},
	})
}

func (s *Server) handleUserDevices(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusGone, apiError("device tracking was removed; use /api/traffic for connection analytics"))
}

func (s *Server) handleRegenerateAPIKey(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, apiError("method not allowed"))
		return
	}

	path := strings.TrimPrefix(r.URL.Path, "/api/users/")
	path = strings.TrimSuffix(path, "/api-key/regenerate")
	path = strings.TrimSuffix(path, "/")

	id, err := strconv.Atoi(path)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, apiError("invalid user id"))
		return
	}

	target, err := s.db.GetUserByID(id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, apiError(err.Error()))
		return
	}

	if target == nil {
		writeJSON(w, http.StatusNotFound, apiError("user not found"))
		return
	}

	newKey, err := s.db.UpdateUserAPIKey(id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, apiError(err.Error()))
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":      true,
		"api_key": newKey,
	})
}

func (s *Server) handleMyRegenerateAPIKey(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, apiError("method not allowed"))
		return
	}

	user := s.authenticateRequest(r)
	if user == nil {
		writeJSON(w, http.StatusUnauthorized, apiError("not authenticated"))
		return
	}

	newKey, err := s.db.UpdateUserAPIKey(user.ID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, apiError(err.Error()))
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":      true,
		"api_key": newKey,
	})
}

// parseDateRange reads optional ?from= and ?to= query parameters (YYYY-MM-DD)
// and returns an inclusive UTC [from 00:00:00, to 23:59:59] window. ok is false
// when either parameter is absent or malformed.
func parseDateRange(r *http.Request) (from, to time.Time, ok bool) {
	fromStr := strings.TrimSpace(r.URL.Query().Get("from"))

	toStr := strings.TrimSpace(r.URL.Query().Get("to"))
	if fromStr == "" || toStr == "" {
		return time.Time{}, time.Time{}, false
	}

	f, err := time.Parse("2006-01-02", fromStr)
	if err != nil {
		return time.Time{}, time.Time{}, false
	}

	t, err := time.Parse("2006-01-02", toStr)
	if err != nil {
		return time.Time{}, time.Time{}, false
	}

	from = time.Date(f.Year(), f.Month(), f.Day(), 0, 0, 0, 0, time.UTC)
	to = time.Date(t.Year(), t.Month(), t.Day(), 23, 59, 59, 0, time.UTC)

	return from, to, true
}

// rangeHours parses the ?range= query parameter ("1h", "24h", "7d") into a
// hour count, clamped to 1..720. Default is 24.
func rangeHours(r *http.Request) int {
	switch r.URL.Query().Get("range") {
	case "1h":
		return 1
	case "7d":
		return 168
	case "30d":
		return 720
	default:
		return 24
	}
}

// buildUsageResponse assembles the quota summary for one user: data used/limit,
// request rate limit, and IP slots, each with a remaining value where it applies.
func (s *Server) buildUsageResponse(u *database.User) (map[string]interface{}, error) {
	dataUsed, err := s.db.UserTotalDataUsage(u.ID)
	if err != nil {
		return nil, err
	}

	ipUsed, err := s.db.CountUserIPs(u.ID)
	if err != nil {
		return nil, err
	}

	dataRemaining := int64(0)
	if u.DataLimit > 0 {
		dataRemaining = u.DataLimit - dataUsed
		if dataRemaining < 0 {
			dataRemaining = 0
		}
	}

	ipRemaining := 0
	if u.IpLimit > 0 {
		ipRemaining = u.IpLimit - ipUsed
		if ipRemaining < 0 {
			ipRemaining = 0
		}
	}

	return map[string]interface{}{
		"ok":       true,
		"user_id":  u.ID,
		"username": u.Username,
		"data": map[string]interface{}{
			"used":      dataUsed,
			"limit":     u.DataLimit,
			"remaining": dataRemaining,
			"unlimited": u.DataLimit == 0,
		},
		"requests": map[string]interface{}{
			"rate_limit": u.RateLimit,
			"unlimited":  u.RateLimit == 0,
		},
		"ips": map[string]interface{}{
			"used":      ipUsed,
			"limit":     u.IpLimit,
			"remaining": ipRemaining,
			"unlimited": u.IpLimit == 0,
		},
	}, nil
}

// handleMyUsage returns the authenticated user's own quota usage/remaining.
func (s *Server) handleMyUsage(w http.ResponseWriter, r *http.Request) {
	user := s.authenticateRequest(r)
	if user == nil {
		writeJSON(w, http.StatusUnauthorized, apiError("not authenticated"))
		return
	}

	resp, err := s.buildUsageResponse(user)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, apiError(err.Error()))
		return
	}

	writeJSON(w, http.StatusOK, resp)
}

// handleUserUsage returns one user's quota usage/remaining (admin only).
func (s *Server) handleUserUsage(w http.ResponseWriter, r *http.Request) {
	idStr := strings.TrimPrefix(strings.TrimSuffix(r.URL.Path, "/"), "/api/users/")
	idStr = strings.TrimSuffix(idStr, "/usage")
	idStr = strings.TrimSuffix(idStr, "/")

	id, err := strconv.Atoi(idStr)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, apiError("invalid user id"))
		return
	}

	target, err := s.db.GetUserByID(id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, apiError(err.Error()))
		return
	}

	if target == nil {
		writeJSON(w, http.StatusNotFound, apiError("user not found"))
		return
	}

	resp, err := s.buildUsageResponse(target)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, apiError(err.Error()))
		return
	}

	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleMyTraffic(w http.ResponseWriter, r *http.Request) {
	user := s.authenticateRequest(r)
	if user == nil {
		writeJSON(w, http.StatusUnauthorized, apiError("not authenticated"))
		return
	}

	hours := rangeHours(r)
	buckets, _ := s.db.UserTrafficBuckets(hours, user.ID)
	connections, uniqueDomains, bytesSent, bytesReceived, _ := s.db.UserTrafficTotals(hours, user.ID)
	topIPs, _ := s.db.TopIPs(hours, 10, &user.ID)

	recent, _ := s.db.GetConnectionLogsByUser(user.ID, 30)
	if recent == nil {
		recent = []database.ConnectionLog{}
	}

	if topIPs == nil {
		topIPs = []database.IPTrafficStats{}
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":             true,
		"user_id":        user.ID,
		"range_hours":    hours,
		"total_requests": connections,
		"unique_domains": uniqueDomains,
		"bytes_sent":     bytesSent,
		"bytes_received": bytesReceived,
		"total_bytes":    bytesSent + bytesReceived,
		"top_ips":        topIPs,
		"buckets":        buckets,
		"recent":         recent,
		"rate_limit":     user.RateLimit,
		"unlimited":      user.RateLimit == 0,
	})
}

func (s *Server) handleTraffic(w http.ResponseWriter, r *http.Request) {
	hours := rangeHours(r)
	users, _ := s.db.ListUsers()
	buckets, _ := s.db.TrafficBuckets(hours)
	topDomains, _ := s.db.TopDomains(hours, 10)
	topUsers, _ := s.db.TopUsers(hours, 10)
	topIPs, _ := s.db.TopIPs(hours, 10, nil)
	connections, uniqueIPs, bytesSent, bytesReceived, _ := s.db.TrafficTotals(hours)

	recent, _ := s.db.RecentConnections(30)
	if recent == nil {
		recent = []database.ConnectionLog{}
	}

	if topUsers == nil {
		topUsers = []database.UserTrafficStats{}
	}

	if topIPs == nil {
		topIPs = []database.IPTrafficStats{}
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":             true,
		"range_hours":    hours,
		"total_users":    len(users),
		"connections":    connections,
		"unique_ips":     uniqueIPs,
		"bytes_sent":     bytesSent,
		"bytes_received": bytesReceived,
		"total_bytes":    bytesSent + bytesReceived,
		"allowlisted":    s.st.AllowedCount(),
		"restricted":     s.st.RestrictedCount(),
		"direct":         s.st.DirectCount(),
		"uptime_seconds": int64(time.Since(s.start).Seconds()),
		"version":        s.Version,
		"buckets":        buckets,
		"top_domains":    topDomains,
		"top_users":      topUsers,
		"top_ips":        topIPs,
		"recent":         recent,
	})
}

func (s *Server) handleUpdateUserRateLimit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost && r.Method != http.MethodPatch {
		writeJSON(w, http.StatusMethodNotAllowed, apiError("method not allowed"))
		return
	}
	// path: /api/users/:id/rate-limit
	prefix := "/api/users/"
	suffix := "/rate-limit"
	idStr := strings.TrimPrefix(strings.TrimSuffix(r.URL.Path, suffix), prefix)
	idStr = strings.TrimSuffix(idStr, "/")

	id, err := strconv.Atoi(idStr)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, apiError("invalid user id"))
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1024)

	var req struct {
		RateLimit *int `json:"rate_limit"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.RateLimit == nil {
		writeJSON(w, http.StatusBadRequest, apiError("rate_limit is required"))
		return
	}

	rl := *req.RateLimit
	if rl < 0 || rl > 10000 {
		writeJSON(w, http.StatusBadRequest, apiError("rate_limit must be 0 (unlimited) to 10000"))
		return
	}

	target, err := s.db.GetUserByID(id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, apiError(err.Error()))
		return
	}

	if target == nil {
		writeJSON(w, http.StatusNotFound, apiError("user not found"))
		return
	}

	if err := s.db.UpdateUserRateLimit(id, rl); err != nil {
		writeJSON(w, http.StatusInternalServerError, apiError(err.Error()))
		return
	}
	// clear cached limiter so new limit takes effect
	s.userLimiters.Delete(id)
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "rate_limit": rl, "unlimited": rl == 0})
}

func (s *Server) handleUpdateUserIpLimit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost && r.Method != http.MethodPatch {
		writeJSON(w, http.StatusMethodNotAllowed, apiError("method not allowed"))
		return
	}

	prefix := "/api/users/"
	suffix := "/ip-limit"
	idStr := strings.TrimPrefix(strings.TrimSuffix(r.URL.Path, suffix), prefix)
	idStr = strings.TrimSuffix(idStr, "/")

	id, err := strconv.Atoi(idStr)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, apiError("invalid user id"))
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1024)

	var req struct {
		IpLimit *int `json:"ip_limit"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.IpLimit == nil {
		writeJSON(w, http.StatusBadRequest, apiError("ip_limit is required"))
		return
	}

	il := *req.IpLimit
	if il < 0 || il > 100 {
		writeJSON(w, http.StatusBadRequest, apiError("ip_limit must be 0 (unlimited) to 100"))
		return
	}

	target, err := s.db.GetUserByID(id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, apiError(err.Error()))
		return
	}

	if target == nil {
		writeJSON(w, http.StatusNotFound, apiError("user not found"))
		return
	}

	if err := s.db.UpdateUserIpLimit(id, il); err != nil {
		writeJSON(w, http.StatusInternalServerError, apiError(err.Error()))
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "ip_limit": il, "unlimited": il == 0})
}

func (s *Server) handleUpdateUserDataLimit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost && r.Method != http.MethodPatch {
		writeJSON(w, http.StatusMethodNotAllowed, apiError("method not allowed"))
		return
	}

	prefix := "/api/users/"
	suffix := "/data-limit"
	idStr := strings.TrimPrefix(strings.TrimSuffix(r.URL.Path, suffix), prefix)
	idStr = strings.TrimSuffix(idStr, "/")

	id, err := strconv.Atoi(idStr)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, apiError("invalid user id"))
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1024)

	var req struct {
		DataLimit *int64 `json:"data_limit"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.DataLimit == nil {
		writeJSON(w, http.StatusBadRequest, apiError("data_limit is required"))
		return
	}

	dl := *req.DataLimit
	if dl < 0 {
		writeJSON(w, http.StatusBadRequest, apiError("data_limit must be 0 (unlimited) or greater"))
		return
	}

	target, err := s.db.GetUserByID(id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, apiError(err.Error()))
		return
	}

	if target == nil {
		writeJSON(w, http.StatusNotFound, apiError("user not found"))
		return
	}

	if err := s.db.UpdateUserDataLimit(id, dl); err != nil {
		writeJSON(w, http.StatusInternalServerError, apiError(err.Error()))
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "data_limit": dl, "unlimited": dl == 0})
}

func (s *Server) handlePublicConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":        true,
		"admin_url": s.cfg.EffectiveAdminURL(),
		"doh_url":   s.cfg.EffectiveDoHURL(),
		"host":      s.cfg.Host,
		"vps_ip":    s.cfg.VPSIP,
		"vps_ipv6":  s.cfg.VPSIPv6,
	})
}

func (s *Server) handleDomainCheck(w http.ResponseWriter, r *http.Request) {
	domain := strings.TrimSpace(r.URL.Query().Get("domain"))
	if domain == "" {
		writeJSON(w, http.StatusBadRequest, apiError("missing domain"))
		return
	}

	if len(domain) > 253 {
		writeJSON(w, http.StatusBadRequest, apiError("domain too long"))
		return
	}

	restricted := s.st.IsRestricted(domain)
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "restricted": restricted, "domain": domain})
}

func (s *Server) handleDomainRequest(w http.ResponseWriter, r *http.Request) {
	user := s.authenticateRequest(r)
	if user == nil {
		writeJSON(w, http.StatusUnauthorized, apiError("not authenticated"))
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1024)

	var req struct {
		Domain string `json:"domain"`
	}
	// Try JSON body first, then query param fallback
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		req.Domain = r.URL.Query().Get("domain")
	}

	domain := strings.TrimSpace(req.Domain)

	domain = strings.ToLower(domain)
	if domain == "" {
		writeJSON(w, http.StatusBadRequest, apiError("domain is required"))
		return
	}

	if len(domain) < 3 || len(domain) > 253 {
		writeJSON(w, http.StatusBadRequest, apiError("invalid domain length"))
		return
	}

	if strings.Contains(domain, " ") || strings.Contains(domain, "/") {
		writeJSON(w, http.StatusBadRequest, apiError("invalid domain format"))
		return
	}

	if s.st.IsRestricted(domain) {
		writeJSON(w, http.StatusConflict, apiError("domain already proxied"))
		return
	}

	dr, err := s.db.CreateDomainRequest(user.ID, domain)
	if err != nil {
		writeJSON(w, http.StatusConflict, apiError(err.Error()))
		return
	}

	writeJSON(w, http.StatusCreated, map[string]interface{}{"ok": true, "request": dr})
}

func (s *Server) handleListDomainRequests(w http.ResponseWriter, r *http.Request) {
	reqs, err := s.db.ListDomainRequests()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, apiError(err.Error()))
		return
	}

	if reqs == nil {
		reqs = []database.DomainRequest{}
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "requests": reqs})
}

func (s *Server) handleApproveDomainRequest(w http.ResponseWriter, r *http.Request) {
	// path: /api/domain/requests/:id/approve
	prefix := "/api/domain/requests/"
	suffix := "/approve"
	idStr := strings.TrimPrefix(strings.TrimSuffix(r.URL.Path, suffix), prefix)
	idStr = strings.TrimSuffix(idStr, "/")

	id, err := strconv.Atoi(idStr)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, apiError("invalid request id"))
		return
	}

	dr, err := s.db.GetDomainRequest(id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, apiError(err.Error()))
		return
	}

	if dr == nil {
		writeJSON(w, http.StatusNotFound, apiError("request not found"))
		return
	}

	if _, err := s.st.AddRestricted(dr.Domain); err != nil {
		// if already exists, still approve
		if !strings.Contains(err.Error(), "already") {
			writeJSON(w, http.StatusBadRequest, apiError(err.Error()))
			return
		}
	}

	_ = s.db.UpdateDomainRequestStatus(id, "approved")

	writeJSON(w, http.StatusOK, apiMessage("domain approved and proxied"))
}

func (s *Server) handleRejectDomainRequest(w http.ResponseWriter, r *http.Request) {
	prefix := "/api/domain/requests/"
	suffix := "/reject"
	idStr := strings.TrimPrefix(strings.TrimSuffix(r.URL.Path, suffix), prefix)
	idStr = strings.TrimSuffix(idStr, "/")

	id, err := strconv.Atoi(idStr)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, apiError("invalid request id"))
		return
	}

	dr, err := s.db.GetDomainRequest(id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, apiError(err.Error()))
		return
	}

	if dr == nil {
		writeJSON(w, http.StatusNotFound, apiError("request not found"))
		return
	}

	_ = s.db.UpdateDomainRequestStatus(id, "rejected")

	writeJSON(w, http.StatusOK, apiMessage("request rejected"))
}

func isAdmin(u *database.User) bool {
	return u != nil && (u.Role == "admin" || u.ID == 0)
}

// requireAdmin wraps a handler with admin role check. The user must already
// be authenticated via the session/API key check above.
func (s *Server) requireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := s.authenticateRequest(r)
		if !isAdmin(user) {
			writeJSON(w, http.StatusForbidden, apiError("admin access required"))
			return
		}

		next(w, r)
	}
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	s.cfgMu.RLock()
	sniCfg := s.cfg.SNI
	dnsCfg := s.cfg.DNS
	s.cfgMu.RUnlock()

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":  true,
		"sni": sniCfg,
		"dns": dnsCfg,
	})
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SNI config.SNIConfig `json:"sni"`
		DNS config.DNSConfig `json:"dns"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, apiError("invalid json payload"))
		return
	}

	if req.SNI.EnableFragmentation {
		if req.SNI.FragmentSize <= 0 {
			req.SNI.FragmentSize = 2
		} else if req.SNI.FragmentSize > 64 {
			req.SNI.FragmentSize = 64
		}

		if req.SNI.FragmentDelayMs < 0 {
			req.SNI.FragmentDelayMs = 0
		} else if req.SNI.FragmentDelayMs > 100 {
			req.SNI.FragmentDelayMs = 100
		}
	}

	s.cfgMu.Lock()
	s.cfg.SNI = req.SNI
	s.cfg.DNS = req.DNS
	s.cfgMu.Unlock()

	resolve.Configure(req.DNS.FastestRacing, req.DNS.ServeStale)
	sni.Configure(req.SNI)

	if s.cfgPath != "" {
		if err := s.saveConfigLocked(req.SNI, req.DNS); err != nil {
			slog.Warn("persisting settings to config file failed", "path", s.cfgPath, "error", err)
		}
	}

	slog.Info("admin updated settings", "sni_frag", req.SNI.EnableFragmentation, "dns_racing", req.DNS.FastestRacing, "serve_stale", req.DNS.ServeStale)

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":      true,
		"message": "settings updated successfully",
		"sni":     req.SNI,
		"dns":     req.DNS,
	})
}

func (s *Server) saveConfigLocked(sniCfg config.SNIConfig, dnsCfg config.DNSConfig) error {
	b, err := os.ReadFile(s.cfgPath)
	if err != nil {
		return err
	}

	var root map[string]interface{}
	if err := yaml.Unmarshal(b, &root); err != nil {
		return err
	}

	if root == nil {
		root = make(map[string]interface{})
	}

	root["sni"] = map[string]interface{}{
		"enable_fragmentation": sniCfg.EnableFragmentation,
		"fragment_size":        sniCfg.FragmentSize,
		"fragment_delay_ms":    sniCfg.FragmentDelayMs,
	}
	root["dns"] = map[string]interface{}{
		"fastest_racing": dnsCfg.FastestRacing,
		"serve_stale":    dnsCfg.ServeStale,
	}

	out, err := yaml.Marshal(root)
	if err != nil {
		return err
	}

	return fileutil.AtomicWrite(s.cfgPath, out)
}

func (s *Server) handleFlushCache(w http.ResponseWriter, r *http.Request) {
	resolve.FlushCache()
	slog.Info("admin flushed DNS cache")
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":      true,
		"message": "DNS cache flushed successfully",
	})
}

func apiError(msg string) map[string]interface{} {
	return map[string]interface{}{"ok": false, "error": msg}
}

func apiErrorCode(msg, code string) map[string]interface{} {
	return map[string]interface{}{"ok": false, "error": msg, "code": code}
}

func apiMessage(msg string) map[string]interface{} {
	return map[string]interface{}{"ok": true, "message": msg}
}

func apiData(data []string) map[string]interface{} {
	return map[string]interface{}{"ok": true, "data": data}
}

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
