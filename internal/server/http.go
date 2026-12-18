package server

import (
	"context"
	"embed"
	"encoding/base64"
	"encoding/json"
	"html/template"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/miekg/dns"

	"kairo/internal/config"
	"kairo/internal/netutil"
)

//go:embed status.tmpl
var statusFiles embed.FS

func (s *Server) BuildHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/dns-query", s.handleDoH)
	mux.HandleFunc("/api/", s.handleAPI)
	mux.HandleFunc("/healthz", s.handleHealth)

	// Serve static files from web/dist/ if it exists
	if webFS, err := s.webFS(); err == nil {
		mux.Handle("/", webFS)
		slog.Info("serving web UI", "dir", s.cfg.WebDir)
	} else {
		slog.Warn("web UI not found, serving status page", "dir", s.cfg.WebDir, "error", err)
		mux.HandleFunc("/", s.handleStatus)
	}

	h := s.httpRouter(mux)
	h = s.securityHeaders(h)
	h = s.corsMiddleware(h)
	return s.logRequests(h)
}

func (s *Server) httpRouter(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		host = strings.ToLower(strings.TrimSpace(host))

		// If the request is for our own host, loopback, or VPS IP: pass to normal handler (UI, API, DoH)
		if host == "" || host == "localhost" || host == "127.0.0.1" || host == "::1" ||
			(s.cfg.Host != "" && host == strings.ToLower(s.cfg.Host)) ||
			(s.cfg.VPSIP != "" && host == s.cfg.VPSIP) ||
			(s.cfg.VPSIPv6 != "" && host == strings.ToLower(s.cfg.VPSIPv6)) {
			next.ServeHTTP(w, r)
			return
		}

		// Check if this domain is a restricted domain
		normHost := config.NormalizeDomain(host)
		if s.st.IsRestricted(normHost) {
			clientIP := netutil.ParseHostIP(r.RemoteAddr)
			if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
				parts := strings.Split(xff, ",")
				if ip := net.ParseIP(strings.TrimSpace(parts[0])); ip != nil {
					clientIP = ip
				}
			} else if xrip := r.Header.Get("X-Real-IP"); xrip != "" {
				if ip := net.ParseIP(strings.TrimSpace(xrip)); ip != nil {
					clientIP = ip
				}
			}

			if !isAllowedForIP(s, clientIP) {
				http.Error(w, "Forbidden: IP not allowlisted", http.StatusForbidden)
				return
			}

			// Proxy HTTP request to the upstream target on port 80
			backendAddr := s.st.ResolveTunnelAddrPort(normHost, "80")
			targetURL, _ := url.Parse("http://" + r.Host)
			proxy := httputil.NewSingleHostReverseProxy(targetURL)
			proxy.Transport = &http.Transport{
				DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
					return net.DialTimeout(network, backendAddr, 5*time.Second)
				},
				ResponseHeaderTimeout: 30 * time.Second,
			}
			proxy.ErrorHandler = func(rw http.ResponseWriter, req *http.Request, err error) {
				slog.Warn("http proxy error", "host", r.Host, "error", err)
				http.Error(rw, "Bad Gateway", http.StatusBadGateway)
			}
			proxy.ServeHTTP(w, r)
			return
		}

		next.ServeHTTP(w, r)
	})
}

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		// CSP: allow self, inline styles, google fonts, and data for favicon
		// Keep permissive for API but strict for UI - API JSON doesn't use CSP
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/dns-query" {
			w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		} else {
			w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline' https://fonts.googleapis.com; font-src 'self' https://fonts.gstatic.com; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.cfg == nil {
			next.ServeHTTP(w, r)
			return
		}
		origin := r.Header.Get("Origin")
		if origin == "" {
			next.ServeHTTP(w, r)
			return
		}
		// Allow same-host and configured admin_url/doh_url origins
		allowed := false
		if s.cfg.AdminURL != "" && isOriginAllowed(origin, s.cfg.AdminURL) {
			allowed = true
		}
		if s.cfg.DoHURL != "" && isOriginAllowed(origin, s.cfg.DoHURL) {
			allowed = true
		}
		// Also allow host itself
		if s.cfg.Host != "" && isOriginAllowed(origin, s.cfg.Host) {
			allowed = true
		}
		if allowed {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-API-Key")
			w.Header().Set("Vary", "Origin")
		}
		if r.Method == http.MethodOptions {
			if allowed {
				w.WriteHeader(http.StatusNoContent)
			} else {
				w.WriteHeader(http.StatusForbidden)
			}
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isOriginAllowed(origin, targetURL string) bool {
	if origin == targetURL {
		return true
	}
	cleanHost := func(u string) string {
		h := u
		if idx := strings.Index(h, "://"); idx >= 0 {
			h = h[idx+3:]
		}
		if idx := strings.IndexByte(h, '/'); idx >= 0 {
			h = h[:idx]
		}
		if host, _, err := net.SplitHostPort(h); err == nil {
			h = host
		}
		return strings.ToLower(h)
	}
	oHost := cleanHost(origin)
	tHost := cleanHost(targetURL)
	return oHost != "" && (oHost == tHost || oHost == strings.TrimPrefix(tHost, "www."))
}

// webFS returns an http.FileSystem that serves the built frontend from web/dist/.
func (s *Server) webFS() (http.Handler, error) {
	info, err := os.Stat(s.cfg.WebDir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, err
	}

	fileServer := http.FileServer(http.Dir(s.cfg.WebDir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Try to serve the file; if not found, serve index.html (SPA fallback)
		path := s.cfg.WebDir + r.URL.Path
		if _, err := os.Stat(path); os.IsNotExist(err) {
			r.URL.Path = "/"
		}
		fileServer.ServeHTTP(w, r)
	}), nil
}

// statusRecorder captures the status code written for metrics and logging.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		elapsed := time.Since(start).Round(time.Millisecond)

		path := r.URL.Path
		if path == "/dns-query" {
			return // too noisy
		}
		if s.Metrics != nil {
			s.Metrics.HTTPRequests.WithLabelValues(path, strconv.Itoa(rec.status)).Inc()
		}
		slog.Info("http request", "method", r.Method, "path", path, "status", rec.status, "duration", elapsed.String(), "remote", r.RemoteAddr)
	})
}

// ---------------------------------------------------------------------------
// DNS-over-HTTPS
// ---------------------------------------------------------------------------

// handleDoH implements RFC 8484: GET ?dns= or POST with an application/dns-message body.
func (s *Server) handleDoH(w http.ResponseWriter, r *http.Request) {
	if !s.dnsLimiter.Allow() {
		if s.Metrics != nil {
			s.Metrics.DNSRateLimited.Inc()
		}
		http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
		return
	}

	var body []byte
	var err error
	switch r.Method {
	case http.MethodGet:
		q := r.URL.Query().Get("dns")
		if q == "" {
			http.Error(w, "missing 'dns' query parameter", http.StatusBadRequest)
			return
		}
		body, err = base64.RawURLEncoding.DecodeString(q)
	case http.MethodPost:
		body, err = io.ReadAll(io.LimitReader(r.Body, 65536))
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	var req dns.Msg
	if err := req.Unpack(body); err != nil {
		http.Error(w, "invalid DNS message", http.StatusBadRequest)
		return
	}

	resp := s.processQuery(&req, s.clientIP(r))
	out, err := resp.Pack()
	if err != nil {
		http.Error(w, "failed to pack response", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/dns-message")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(out)
}

// clientIP gets the real client, trusting proxy headers (X-Forwarded-IP,
// X-Forward-IP, X-Real-IP, X-Forwarded-For, X-Client-IP) when behind a local
// or private reverse proxy. Anywhere else a spoofed header gets ignored.
func (s *Server) clientIP(r *http.Request) net.IP {
	ip := netutil.ParseHostIP(r.RemoteAddr)
	if ip == nil {
		return nil
	}
	if ip.IsLoopback() || ip.IsPrivate() {
		headers := []string{"X-Forwarded-IP", "X-Forward-IP", "X-Real-IP", "X-Forwarded-For", "X-Client-IP"}
		for _, h := range headers {
			if val := r.Header.Get(h); val != "" {
				first := strings.TrimSpace(strings.SplitN(val, ",", 2)[0])
				if fwd := net.ParseIP(first); fwd != nil {
					return fwd
				}
			}
		}
	}
	return ip
}

// ---------------------------------------------------------------------------
// Health + status
// ---------------------------------------------------------------------------

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	// Detailed JSON if requested via ?detailed=1 or Accept: application/json
	if r.URL.Query().Get("detailed") == "1" || r.URL.Query().Get("format") == "json" || strings.Contains(r.Header.Get("Accept"), "application/json") {
		dbOk := true
		dbErr := ""
		if s.db != nil {
			var dummy int
			if err := s.db.CountConnectionLogs(&dummy); err != nil {
				dbOk = false
				dbErr = err.Error()
			}
		}
		host := ""
		vpsIP := ""
		vpsIPv6 := ""
		adminURL := ""
		dohURL := ""
		if s.cfg != nil {
			host = s.cfg.Host
			vpsIP = s.cfg.VPSIP
			vpsIPv6 = s.cfg.VPSIPv6
			adminURL = s.cfg.EffectiveAdminURL()
			dohURL = s.cfg.EffectiveDoHURL()
		}
		allowlisted := 0
		restricted := 0
		direct := 0
		if s.st != nil {
			allowlisted = s.st.AllowedCount()
			restricted = s.st.RestrictedCount()
			direct = s.st.DirectCount()
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"ok":             dbOk,
			"status":         map[string]string{"overall": map[bool]string{true: "ok", false: "degraded"}[dbOk]},
			"version":        s.Version,
			"uptime":         time.Since(s.start).String(),
			"uptime_seconds": int64(time.Since(s.start).Seconds()),
			"host":           host,
			"vps_ip":         vpsIP,
			"vps_ipv6":       vpsIPv6,
			"admin_url":      adminURL,
			"doh_url":        dohURL,
			"checks": map[string]interface{}{
				"database":    map[string]interface{}{"ok": dbOk, "error": dbErr},
				"allowlisted": allowlisted,
				"restricted":  restricted,
				"direct":      direct,
			},
		})
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("ok\n"))
}

type statusData struct {
	Version          string
	Host             string
	VPSIP            string
	VPSIPv6          string
	AdminURL         string
	DoHURL           string
	Uptime           string
	AllowedCount     int
	RestrictedCount  int
	DoHEndpoint      string
	PlainDNSEndpoint string
	DoTEndpoint      string
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}

	// Support ?format=json for API-like health
	if r.URL.Query().Get("format") == "json" || strings.Contains(r.Header.Get("Accept"), "application/json") {
		s.handleHealth(w, r)
		return
	}

	data := statusData{
		Version:          s.Version,
		Host:             s.cfg.Host,
		VPSIP:            s.cfg.VPSIP,
		VPSIPv6:          s.cfg.VPSIPv6,
		AdminURL:         s.cfg.EffectiveAdminURL(),
		DoHURL:           s.cfg.EffectiveDoHURL(),
		Uptime:           time.Since(s.start).Round(time.Second).String(),
		AllowedCount:     s.st.AllowedCount(),
		RestrictedCount:  s.st.RestrictedCount(),
		DoHEndpoint:      s.cfg.EffectiveDoHURL(),
		PlainDNSEndpoint: s.cfg.VPSIP + ":" + portOf(s.cfg.Listen.DNS),
		DoTEndpoint:      "tls://" + s.cfg.Host + ":" + portOf(s.cfg.Listen.DoT),
	}
	if data.DoHEndpoint == "" {
		data.DoHEndpoint = "https://" + s.cfg.Host + "/dns-query"
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = statusTemplate.Execute(w, data)
}

func portOf(addr string) string {
	if i := strings.LastIndexByte(addr, ':'); i >= 0 {
		return addr[i+1:]
	}
	return addr
}

var statusTemplate = template.Must(template.New("status").ParseFS(statusFiles, "status.tmpl"))
